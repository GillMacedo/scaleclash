# scaleclash plugin

This plugin adds the `checking-pinned-replicas` skill to Claude Code. When you ask why a Deployment drops to a few pods on every deploy although it has a HorizontalPodAutoscaler, why `kubectl apply --server-side` or Helm 4 fails with a conflict on `.spec.replicas`, or ask for a review of manifests or a chart that adds an HPA or a KEDA ScaledObject, Claude runs the bundled `scripts/run.sh`, which builds scaleclash from the Go files next to it. scaleclash reads rendered manifests, never a cluster, and reports workloads that set `spec.replicas` while an autoscaler scales them. It needs Go 1.22 or newer. See the repository README for examples and limits.

Install it with:

    claude plugin marketplace add GillMacedo/scaleclash
    claude plugin install scaleclash@scaleclash-marketplace
