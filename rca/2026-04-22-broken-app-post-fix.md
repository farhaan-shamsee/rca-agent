# RCA: broken-app deployment failed due to invalid container image tag

**Date:** 2026-04-22
**Cluster:** rca-test
**Severity:** high

## Summary
The `broken-app` workload in the `demo` namespace on EKS cluster `rca-test` failed to start because its container image was configured with the invalid tag `nginx:doesnotexist`. Kubernetes scheduled Pods, but the kubelet/container runtime on the worker node could not resolve and pull the image from Docker Hub, resulting in `ErrImagePull` followed by `ImagePullBackOff`. The operator corrected the image reference to `nginx:latest`, after which the Deployment rollout succeeded. Gathered cluster events directly support this as an image resolution failure, not an EKS IAM, IRSA, RBAC, or ArgoCD control-plane access issue.

## Timeline
- 2026-04-22T04:30:38Z — Kubernetes event recorded `Failed to pull image "nginx:doesnotexist"` for Pod `demo/broken-app-658cc85f8c-9l7q2`
- 2026-04-22T04:30:38Z — Kubernetes event recorded `ErrImagePull` for Pod `demo/broken-app-658cc85f8c-9l7q2`
- 2026-04-22T04:31:04Z — Kubernetes event recorded `ImagePullBackOff` for Pod `demo/broken-app-658cc85f8c-9l7q2`
- 2026-04-22T04:47:43Z — Kubernetes event recorded `Failed to pull image "nginx:doesnotexist"` for Pod `demo/broken-app-658cc85f8c-2z7fw`
- 2026-04-22T04:47:43Z — Kubernetes event recorded `ErrImagePull` for Pod `demo/broken-app-658cc85f8c-2z7fw`
- 2026-04-22T04:47:54Z — Kubernetes event recorded `ImagePullBackOff` for Pod `demo/broken-app-658cc85f8c-2z7fw`
- 2026-04-22 — Fix applied

## Root Cause
The most likely root cause was an invalid container image reference in the `broken-app` Deployment spec, specifically the tag `nginx:doesnotexist`. In Kubernetes terms, this would have been set under `spec.template.spec.containers[].image` on a `Deployment` in the `demo` namespace. When the Deployment controller created Pods from that template, the Pods were accepted by the API server and scheduled normally, but the node-level container runtime failed during image pull because the referenced tag did not exist in the upstream registry (`docker.io/library/nginx`).

The gathered warning events confirm this exact failure mode: `failed to resolve reference "docker.io/library/nginx:doesnotexist": ... not found`. This indicates a registry-side object-not-found condition, not an authentication or authorization problem. In EKS, image pull failures can also be caused by IAM issues when pulling from Amazon ECR, such as missing node IAM permissions or misconfigured IAM Roles for Service Accounts (IRSA), but that does not apply here because the image was pulled from Docker Hub and the error is explicitly `not found`, not `access denied`, `unauthorized`, or token retrieval failure. Likewise, Kubernetes RBAC would not block a node from pulling a container image, and no evidence in the gathered context suggests an ArgoCD sync failure, EKS access entry problem, OIDC provider issue, or service account/IAM binding problem. If ArgoCD was the delivery mechanism, its role would likely have been limited to applying the invalid manifest [ASSUMED], not causing the runtime failure itself.

## Fix Applied
The operator updated the `broken-app` workload in the `demo` namespace to use `nginx:latest` instead of `nginx:doesnotexist`, and the rollout then succeeded. Technically, this means the Pod template on the owning workload resource—most likely a `Deployment` in API group `apps/v1`—was modified so that `spec.template.spec.containers[].image` referenced a valid image tag. Once that template changed, the Deployment controller created a new ReplicaSet [INFERRED — operator to verify], and new Pods were launched with the corrected image reference. The kubelet on the EKS worker node was then able to resolve and pull `docker.io/library/nginx:latest`, allowing the containers to start and the Deployment rollout to complete successfully.

If this change was applied through GitOps, ArgoCD likely reconciled the updated manifest into the cluster [INFERRED — operator to verify]. If it was applied directly with `kubectl set image` or a manifest update, the effect would still be the same: a new Pod template hash, replacement Pods, and a successful rollout once the image became pullable.

## Prevention
1. Add an admission control policy with **OPA Gatekeeper** or **Kyverno** to validate `Deployment`, `StatefulSet`, `DaemonSet`, `Job`, and `CronJob` image fields against an approved image/tag pattern or registry allowlist. For example, reject images using unapproved tags and optionally block mutable tags like `latest` in production namespaces while allowing them only in designated demo/test namespaces.

2. Add a **CI pre-deployment image validation step** that runs `crane manifest`, `docker manifest inspect`, or `skopeo inspect docker://docker.io/library/nginx:<tag>` against every image reference found in Kubernetes manifests or Helm values before ArgoCD sync or manual apply. Fail the pipeline if the registry returns `not found`.

3. Configure **ArgoCD** to surface rollout failures quickly by enabling notifications for degraded applications and failed health checks, and ensure the application health assessment includes Deployment rollout status. This makes `ErrImagePull`/`ImagePullBackOff` visible immediately after sync rather than waiting for manual inspection.

4. Create a **Prometheus/Alertmanager** alert on Kubernetes events or kube-state-metrics signals associated with `ErrImagePull` and `ImagePullBackOff`, scoped to high-priority namespaces such as `demo` [INFERRED — operator to verify if `demo` is considered high-priority]. Alert on repeated image pull failures for the same workload within a short window to catch bad image references early.

5. If manifests are managed through **Helm or Kustomize**, add schema validation for image values so invalid or placeholder tags cannot be promoted. For Helm, enforce `values.schema.json` constraints on image repository/tag fields; for Kustomize, validate generated manifests in CI with `kubeconform` plus a custom image existence check before ArgoCD or `kubectl apply` is allowed.
