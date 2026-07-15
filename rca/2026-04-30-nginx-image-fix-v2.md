# RCA: NGINX deployment failed after invalid image tag upgrade

**Date:** 2026-04-30
**Cluster:** rca-test
**Severity:** medium

## Summary
A workload using the `nginx` container image in the `rca-test` k3d/k3s cluster failed after an upgrade changed the image reference to a broken or invalid tag, resulting in Kubernetes reporting `ImagePullBackOff`. On k3d/k3s, container image pulls are performed by the k3s-managed container runtime on each node; when the referenced tag does not exist or cannot be resolved in the registry, Pods remain stuck in a non-running state and repeatedly retry image pulls with backoff. The issue was resolved by reverting the image to the valid `nginx:1.27` tag, allowing Pods to pull successfully and start normally.

## Timeline
- [UNKNOWN — operator to fill in] — Issue detected / reported
- [UNKNOWN — operator to fill in] — Root cause identified
- 2026-04-30 — Fix applied

## Root Cause
The most likely root cause was deployment of a Kubernetes workload definition that referenced an invalid or unavailable `nginx` image tag during an upgrade, which caused Pod startup to fail with `ImagePullBackOff`. In Kubernetes, `ImagePullBackOff` means the kubelet repeatedly attempted to pull the configured container image through the node runtime and entered exponential backoff after pull failures. In k3d/k3s, this behavior is the same core Kubernetes pattern, with k3s using its lightweight node stack and embedded components while still relying on the node container runtime to fetch images from the configured registry.

Based on the fix description, the broken upgrade changed the image away from a valid `nginx:1.27` tag and the rollback restored a known-good tag. The failure mode is consistent with one of the following [ASSUMED]: a typographical error in the tag, promotion of a tag that did not exist in the upstream or mirrored registry, or a GitOps/manifests change that referenced an image version before it was actually available. The gathered context includes only the cluster server version (`v1.31.5+k3s1`) and no warning events, so there is no additional cluster evidence to correlate beyond the stated `ImagePullBackOff`.

## Fix Applied
The applied fix was to revert the affected Kubernetes workload to use the valid `nginx:1.27` image tag. In practice, this would typically mean updating the `spec.template.spec.containers[].image` field on a controller such as a `Deployment` in the `apps/v1` API [INFERRED — operator to verify], then applying the manifest or allowing the GitOps controller to reconcile the corrected state [INFERRED — operator to verify]. Once the Pod template was updated, Kubernetes would create a new ReplicaSet or replacement Pods [INFERRED — operator to verify], and the k3s nodes in the k3d cluster would retry image pulls using the corrected tag. Because `1.27` was valid, the image pull succeeded and the workload could transition from pending/backoff into running state.

## Prevention
1. Add a CI image validation step using `crane manifest` or `skopeo inspect` against every image reference in Kubernetes manifests or Helm values before merge, and fail the pipeline if a referenced tag does not exist in the target registry.
2. Enforce an admission policy with Kyverno or OPA Gatekeeper that only allows approved image patterns for critical workloads, such as `nginx:1.27` or a controlled semver range, and blocks unapproved or malformed tags at admission time.
3. If GitOps is used [UNKNOWN — operator to fill in], add a pre-sync validation hook in Argo CD or Flux automation that resolves all container image tags in rendered manifests before sync, preventing bad image references from being applied to the k3d/k3s cluster.
4. Configure Prometheus alerting on kube-state-metrics metrics such as `kube_pod_container_status_waiting_reason{reason="ImagePullBackOff"}` or `ErrImagePull` so operators are notified quickly when Pods in the cluster cannot pull images.
5. Prefer immutable image digests (`nginx@sha256:...`) or a controlled internal registry mirror [UNKNOWN — operator to fill in] for production-like deployments in k3d/k3s, so upgrades reference verified artifacts rather than mutable or potentially missing tags.
