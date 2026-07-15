# RCA: broken-app deployment failed due to invalid container image tag

**Date:** 2026-04-22
**Cluster:** rca-test
**Severity:** high

## Summary
The `broken-app` workload in the `demo` namespace on EKS cluster `rca-test` failed to start because its Pod template referenced an invalid container image tag, `nginx:doesnotexist`. On Kubernetes, this caused kubelet/containerd on the worker node to repeatedly attempt to pull the image from Docker Hub and fail with `ErrImagePull` followed by `ImagePullBackOff`, preventing the Deployment from becoming healthy. The operator corrected the image reference to `nginx:latest` through the ArgoCD-managed application (`guestbook app` per operator description), after which ArgoCD reported the application as `Synced` and `Healthy`.

## Timeline
- 2026-04-22T04:30:38Z — Kubernetes warning event: Pod `demo/broken-app-658cc85f8c-9l7q2` failed to pull image `nginx:doesnotexist`; `ErrImagePull`
- 2026-04-22T04:31:04Z — Kubernetes warning event: Pod `demo/broken-app-658cc85f8c-9l7q2` entered `ImagePullBackOff`
- 2026-04-22T04:47:43Z — Kubernetes warning event: Pod `demo/broken-app-658cc85f8c-2z7fw` failed to pull image `nginx:doesnotexist`; `ErrImagePull`
- 2026-04-22T04:47:54Z — Kubernetes warning event: Pod `demo/broken-app-658cc85f8c-2z7fw` entered `ImagePullBackOff`
- 2026-04-22T04:55:27Z — ArgoCD sync history shows `broken-app` as `Synced` and `Healthy` at revision `723b86e`

## Root Cause
The most likely root cause was an invalid container image reference in the Kubernetes Deployment manifest for `broken-app`: `nginx:doesnotexist`. In Kubernetes on EKS, the Deployment controller created Pods from the Deployment's Pod template, and each Pod was scheduled to a worker node. The node's kubelet, using the container runtime, attempted to resolve and pull `docker.io/library/nginx:doesnotexist`. Docker Hub returned `NotFound`, which is consistent with a nonexistent tag rather than an authentication, IAM, or network problem.

This failure mode is specific to image resolution at container startup time:
- `ErrImagePull` indicates the runtime could not pull the specified image.
- `ImagePullBackOff` indicates Kubernetes backed off repeated pull attempts after continued failure.

Based on the gathered context, there is no evidence that IAM, EKS access entries, IAM Roles for Service Accounts (IRSA), node instance profile permissions, or Kubernetes RBAC caused this incident. Those controls are relevant in EKS when pulling from private registries such as ECR or when ArgoCD lacks permission to apply manifests, but the error here explicitly shows a public Docker Hub image tag that does not exist. Likewise, no gathered context indicates an ArgoCD authorization or sync failure; instead, ArgoCD ultimately converged the application to a healthy state. If the invalid tag originated from Git, Helm values, Kustomize overlays, or an ArgoCD parameter override, that source is [UNKNOWN — operator to fill in].

## Fix Applied
The operator updated the image tag for `broken-app` from `nginx:doesnotexist` to `nginx:latest` via the ArgoCD-managed application described as the `guestbook app`. Technically, this most likely changed the `spec.template.spec.containers[].image` field on the `Deployment` resource in the `demo` namespace, either by:
- updating the Git-tracked manifest or Helm values consumed by ArgoCD, or
- changing an ArgoCD application parameter/override that rendered the Deployment manifest differently  
[INFERRED — operator to verify]

Once ArgoCD reconciled the desired state, Kubernetes created a new ReplicaSet/Pod set from the updated Pod template [INFERRED — operator to verify]. The new Pods were then able to pull `nginx:latest`, allowing the Deployment to progress to available state. The ArgoCD sync history confirms the application reached `Synced` and `Healthy` at `2026-04-22T04:55:27Z` on revision `723b86e`.

## Prevention
1. **Add an admission policy to block invalid or unapproved image references before they reach the cluster.**  
   Implement an OPA Gatekeeper or Kyverno policy that validates `Deployment`, `StatefulSet`, `DaemonSet`, `Job`, and `CronJob` resources so `spec.template.spec.containers[*].image` must match an approved registry/tag pattern. At minimum, deny obviously invalid tags and require images to come from an allowlisted registry. For example, use a Kyverno `validate` rule on Pod controllers in the `apps` API group.

2. **Add a CI preflight that verifies image tags exist in the target registry before merge.**  
   In the Git pipeline that feeds ArgoCD, run a registry check such as `crane manifest`, `skopeo inspect`, or `docker manifest inspect` against every image reference rendered from Helm/Kustomize. Fail the pipeline if a tag like `nginx:doesnotexist` cannot be resolved. This catches bad image references before ArgoCD syncs them into EKS.

3. **Configure ArgoCD with image automation or digest pinning instead of manual free-form tags.**  
   Use Argo CD Image Updater or a controlled promotion process so application manifests reference vetted tags or immutable digests rather than ad hoc tag strings. Prefer `image@sha256:...` for production-like environments to avoid both nonexistent tags and mutable tag drift. If using Helm values, restrict the image tag input to a validated list in the pipeline.

4. **Alert on Kubernetes image pull failures in the affected namespace/app.**  
   Create Prometheus/Alertmanager rules or EventRouter-based alerts for `ErrImagePull` and `ImagePullBackOff` on Pods labeled for the ArgoCD application. For example, alert on `kube_pod_container_status_waiting_reason{reason=~"ErrImagePull|ImagePullBackOff",namespace="demo"}` and include the container image in the alert payload. This provides fast detection of bad image references immediately after ArgoCD sync.

5. **Add an ArgoCD post-sync health gate or rollout verification step for Deployments.**  
   Require `argocd app wait` or a rollout check in the delivery workflow so a sync is not considered operationally complete until the `Deployment` reports available replicas. This is especially useful when ArgoCD successfully applies manifests but the workload still fails at runtime due to image pull errors.
