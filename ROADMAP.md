# Roadmap

## 0.1.0 (done)
- `PINNED` for workloads that set `spec.replicas` under an HPA or KEDA ScaledObject.
- `REMOVED` with `-before`, for a removal that drops a workload to 1 replica on a client-side apply or Helm 3 upgrade.
- Exit 3 for input that can't be trusted, and a Claude Code skill.

## Next
- Read live objects: use the `kubectl.kubernetes.io/last-applied-configuration` annotation and `managedFields` from `kubectl get -o yaml` to say what the next apply will do, instead of refusing live input.
- Read Argo CD `Application` `ignoreDifferences` for `/spec/replicas`, once its behavior is shown on a real Argo CD.
- Test KEDA's own HPA and Flux's server-side apply on a real controller.
- Custom resources with a scale subresource: read `specReplicasPath` from the CRD.
- A GitHub Action example that renders a chart and runs scaleclash with `-fail`.

## Not planned
- Changing manifests or talking to a cluster.
