# RCA: Invalid container image tag caused broken-app ImagePull failure

**Date:** 2026-04-22
**Cluster:** rca-test
**Severity:** high

## Summary
The `broken-app` workload in the `demo` namespace on EKS cluster `rca-test` failed to start because its Pod template referenced an invalid container image tag, `nginx:doesnotexist`. On Kubernetes, the kubelet on the worker node attempted to pull the image from the upstream registry (`docker.io/library/nginx`) and received a `NotFound` response, which resulted in `ErrImagePull` followed by `ImagePullBackOff`. The operator corrected the Deployment to use `nginx:latest`, which resolved the image pull failure and allowed Pods for the application to start. Based on the gathered context, this was an application manifest/configuration issue rather than an IAM, EKS access entry, IRSA, or Kubernetes RBAC problem.

## Timeline
- 2026-04-22T04:30:38Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-9l7q2`: failed to pull image `nginx:doesnotexist` with registry `NotFound`
- 2026-04-22T04:30:38Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-9l7q2`: `ErrImagePull`
- 2026-04-22T04:31:04Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-9l7q2`: `ImagePullBackOff`
- 2026-04-22T04:46:49Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-2z7fw`: failed to pull image `nginx:doesnotexist` with registry `NotFound`
- 2026-04-22T04:46:49Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-2z7fw`: `ErrImagePull`
- 2026-04-22T04:47:27Z — Kubernetes event recorded for `demo/broken-app-658cc85f8c-2z7fw`: `ImagePullBackOff`
- 2026-04-22 — Fix applied

## Root Cause
The most likely root cause was a misconfigured Kubernetes Deployment in the `demo` namespace whose Pod spec referenced a non-existent image tag: `nginx:doesnotexist`. In Kubernetes terms, this means the container image field under `spec.template.spec.containers[].image` pointed to an image reference that could not be resolved by the container runtime on the node.

The gathered warning events strongly support this conclusion:
- `Failed to pull image "nginx:doesnotexist"`
- `failed to resolve reference "docker.io/library/nginx:doesnotexist"`
- `docker.io/library/nginx:doesnotexist: not found`
- subsequent `ErrImagePull` and `ImagePullBackOff`

This indicates the registry request succeeded far enough to determine that the repository existed but the requested tag did not. That pattern is different from:
- IAM or IRSA issues, which would more commonly affect AWS API access from Pods rather than public Docker Hub image pulls
- EKS node IAM permission issues, which are more relevant for pulling from private ECR repositories
- Kubernetes RBAC issues, which control API authorization and would not cause kubelet image resolution failures
- ArgoCD authorization/sync issues, which could affect whether a bad manifest was applied, but do not explain the runtime `NotFound` image pull error itself

[ASSUMED] The invalid tag was introduced through a Deployment manifest change, Helm values, Kustomize overlay, or ArgoCD-managed application source. However, no gathered context explicitly identifies the delivery path, so that should be confirmed by the operator.

## Fix Applied
The operator updated the image reference for the `broken-app` deployment in the `demo` namespace from `nginx:doesnotexist` to `nginx:latest`.

In Kubernetes terms, this most likely means the Deployment resource under `apps/v1` was modified so that:
- `spec.template.spec.containers[].image` changed from `nginx:doesnotexist` to `nginx:latest`
- the Deployment controller generated a new ReplicaSet revision [INFERRED — operator to verify]
- new Pods were created using the corrected image reference [INFERRED — operator to verify]

If this workload was managed by ArgoCD, the fix was likely applied in Git and then synchronized to the cluster, or applied directly to the live Deployment and later reconciled back to Git [INFERRED — operator to verify]. If ArgoCD was involved, the relevant object would likely be an `Application` resource pointing to the manifest source for the `demo` namespace workload [INFERRED — operator to verify].

No evidence in the gathered context suggests any IAM role mapping, EKS access entry, OIDC provider binding, IRSA annotation, or Kubernetes RBAC binding change was required for the fix. The failure mode was specific to container image resolution.

## Prevention
1. Add an admission control policy with OPA Gatekeeper or Kyverno to validate allowed image references before Deployment creation/update. For example, require images to match an approved registry/tag pattern and deny obviously invalid tags in `Deployment`, `StatefulSet`, `DaemonSet`, `Job`, and `CronJob` Pod templates.

2. Add a CI validation step that performs image existence checks against the referenced registry before merge or ArgoCD sync. For public images, use a tool such as `crane manifest`, `skopeo inspect`, or `docker manifest inspect` against the exact image string from the rendered manifest to fail the pipeline if the tag does not exist.

3. If ArgoCD manages this application, add a pre-sync validation hook or pipeline stage that renders the final manifests (`helm template` / `kustomize build`) and verifies every `spec.template.spec.containers[].image` and `initContainers[].image` reference is resolvable before sync to the cluster.

4. Configure alerting on Kubernetes warning events for `ErrImagePull`, `ImagePullBackOff`, and `Failed to pull image` in the `demo` namespace and cluster-wide. Concretely, route Event data through `eventrouter`, `kube-event-exporter`, or your existing observability stack so repeated image pull failures generate an actionable alert tied to the affected Deployment.

5. Replace mutable tags like `latest` with immutable image digests in manifests once the correct image is identified. In practice, pin `nginx` to a tested digest in the Deployment spec so ArgoCD and Kubernetes always deploy the exact artifact that was validated in CI, preventing both nonexistent tags and unintended image drift.
