# Changelog

All notable changes are documented here, in [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format. This project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-15

### Added
- `PINNED`: Deployments, StatefulSets, ReplicaSets, ReplicationControllers and Argo Rollouts that set `spec.replicas` while a HorizontalPodAutoscaler (`autoscaling/v1` or `v2`) or KEDA ScaledObject in the same namespace scales them.
- `REMOVED` with `-before`: workloads whose `spec.replicas` was removed, which drops them to 1 replica on the next client-side `kubectl apply` or Helm 3 upgrade.
- Notes for autoscalers whose target isn't in the input or isn't a kind scaleclash reads, and for workloads scaled by two autoscalers.
- Exit code 3, with no result, for input that can't be trusted: empty, cut-off, unrendered or unparsable files, failed render output, live objects, duplicates, missing required fields, no autoscaler, or no target in the input.
- `-fail`, `-json` and `-n` flags, stdin input, and the `checking-pinned-replicas` Claude Code skill.
