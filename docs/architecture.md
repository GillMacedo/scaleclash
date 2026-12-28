# Architecture

scaleclash is one Go program in `plugin/scripts/`, package `main`, standard library only. The plugin folder has no go.mod, so `run.sh` builds it from its `.go` files by name; the repository's go.mod lets `go run ./plugin/scripts` and the tests build it too.

## Flow

1. **List files** (`load.go`, `listFiles`). Directories are walked for `.yaml`, `.yml` and `.json` files, skipping hidden folders. A folder with a `Chart.yaml` is refused as an unrendered chart.
2. **Read each file** (`readFile`). It refuses empty files, files that aren't UTF-8 or hold NUL bytes, files without a final newline, files whose last line is a field scaleclash reads with no value, kustomizations, and anything that doesn't parse. When parsing fails, the first line is checked for the shape of an error message or log, so the reason says "this is command output". YAML goes through the copied go-yaml v2 parser (`yaml_*.go`), and `yamlnode.go` turns nodes into `val` trees that keep line numbers. JSON is read with `encoding/json` tokens, also with line numbers. `kind: List` is expanded.
3. **Refuse what it can't judge** (`check.go`, `loadInput`). Live objects (with `uid`, `resourceVersion`, `managedFields` or `creationTimestamp`) are refused, because the API server always fills `spec.replicas`. An object defined twice is refused.
4. **Validate** every workload of a known kind (selector, template, containers with name and image, a whole-number `spec.replicas`) in both the current and `-before` input, and every autoscaler (`scaleTargetRef` with a name, `maxReplicas` for an HPA, triggers for a ScaledObject). These are fields the API requires, so a missing one means a cut-off or broken file.
5. **Match** each autoscaler's `scaleTargetRef` (kind, name, the autoscaler's namespace, and API group when given, with `extensions` and `apps` treated as one) to a workload. Unknown kinds and missing targets become notes. If no autoscaler matched anything, the run exits 3.
6. **Report** `PINNED` for a matched workload with `spec.replicas`, unless the autoscaler's minimum and maximum both equal it. With `-before`, find the same workload (kind, namespace, name) in the old input and report `REMOVED` when it had `spec.replicas` and no longer does. If no matched workload is in the old input, the run exits 3.

## Output and exit codes

`main.go` prints a header with counts, the findings and the notes, wrapped at 80 columns, JSON with `-json`, or one escaped GitHub Actions warning annotation per finding with `-format github`. Exit 0 means done, 1 means findings with `-fail`, 2 bad usage, 3 input that can't be trusted (with the reason on stderr and nothing on stdout).

## Tests

- `plugin/scripts/scaleclash_test.go`: unit tests through `run`, including every refusal on each side of `-before`.
- `tests/`: builds the binary and runs it on the examples, real chart output, broken copies of the examples, the installed plugin layout and every `$ ` line of the README.
- `tests/cluster/verify.sh`: not run by CI. It starts etcd, kube-apiserver and kube-controller-manager (HPA controller only) and replays each apply path the messages describe with kubectl and Helm 3 and 4. Its last output is `tests/cluster/output.txt`.
