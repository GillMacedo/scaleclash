# scaleclash

Claude Code skill and Go CLI that reads rendered Kubernetes manifests and reports workloads (Deployment, StatefulSet, ReplicaSet, ReplicationController, Argo Rollout) that set `spec.replicas` while a HorizontalPodAutoscaler or KEDA ScaledObject scales them, and, with `-before`, workloads whose `spec.replicas` was just removed.

## Architecture
`plugin/scripts/` holds the tool, standard library only, built by `run.sh` or `go run ./plugin/scripts`. `yaml_*.go` is go.yaml.in/yaml/v2 copied in (see `docs/decisions/0002-copy-yaml-parser.md`), and `yamlnode.go` turns its nodes into values with line numbers. `load.go` lists files, parses them and refuses input that can't be trusted. `check.go` reads autoscalers and workloads, matches `scaleTargetRef` to workloads and builds findings. `main.go` has flags, exit codes and text output. `plugin/skills/checking-pinned-replicas/SKILL.md` tells Claude how to use it. See `docs/architecture.md`.

## Commands
- `make test`: gofmt, vet, unit tests and integration tests in `tests/` (with `-race`). The README's `$ ` lines are run by `tests/readme_test.go`.
- `make lint`: plugin and marketplace validation
- `make demo`: run on the examples
- `make cluster`: replays every claim in the messages on a real kube-apiserver and HPA controller (needs `KUBEBIN`, see `tests/cluster/verify.sh`)

## Conventions
- Standard library only. The tool reads files and never talks to a cluster.
- Every claim a message makes about kubectl, Helm or the API server is shown first by `tests/cluster/verify.sh`. Don't add a claim about Argo CD, Flux or KEDA without running it.
- Unknown is never clean: input that can't be trusted exits 3 with no result. Every new input or field needs tests for its empty, garbage, cut-off and failed-render versions, on each side of `-before`.
- Exit codes are part of the interface: 0, 1 with `-fail`, 2 usage, 3 untrusted.

## Do and don't
- Do say in each message what happens on apply and how to fix it.
- Don't claim a finding on a real chart in the README without reading its template.

## Definition of done
`make test` and `make lint` pass, and `ROADMAP.md`, `CHANGELOG.md` and docs are updated when relevant.
