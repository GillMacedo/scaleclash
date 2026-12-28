# scaleclash: find Kubernetes Deployments whose replicas fight their HPA

[![CI](https://github.com/GillMacedo/scaleclash/actions/workflows/ci.yml/badge.svg)](https://github.com/GillMacedo/scaleclash/actions/workflows/ci.yml) [![MIT license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**A Claude Code skill and Go CLI for teams that deploy to Kubernetes with kubectl, Helm or GitOps. It reads rendered manifests and reports Deployments, StatefulSets, ReplicaSets and Argo Rollouts that set `spec.replicas` while a HorizontalPodAutoscaler or KEDA ScaledObject scales them, and changes that remove `spec.replicas` in a way that drops a workload to 1 replica.**

The HPA controller owns a scaled workload's `spec.replicas`. When the manifest sets it too, every `kubectl apply` and every Helm 3 upgrade writes the manifest's number back. If the HPA has scaled `api` to 12 pods for peak traffic and the manifest says 3, a deploy terminates 9 pods, and the HPA needs its next sync and new pods to recover. Server-side apply (`kubectl apply --server-side`, Helm 4) fails instead with `conflict with "kube-controller-manager" with subresource "scale" ... .spec.replicas`. The [Kubernetes HPA docs](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/#migrating-deployments-and-statefulsets-to-horizontal-autoscaling) say to remove `spec.replicas`, and removing it has its own trap: the next client-side apply or Helm 3 upgrade deletes the field and the workload drops to 1 replica. It shows up in charts that render `replicas:` without an `autoscaling.enabled` guard and in kustomize overlays that add an HPA to a base that sets `replicas`. Recent reports include envoyproxy/gateway issue 10598 (a rate limit Deployment dropped from 3 to 1 replica when its HPA was enabled) and akto-api-security/helm-charts issue 347 (two charts render `replicas` next to an autoscaler).

scaleclash reads the YAML or JSON that `helm template`, `kubectl kustomize` or your repo produce, matches each autoscaler's `scaleTargetRef` to the workload in the same namespace, and reports the ones that set `spec.replicas`. With `-before` it compares with the manifests as they were last applied and reports removals. It reads files only, never a cluster, and refuses to give a result when it can't trust the input.

## What you can ask Claude

- "Every deploy drops our api to 3 pods although the HPA has it at 12. Why?"
- "Helm 4 upgrade fails with a conflict on `.spec.replicas`. What owns it?"
- "Review this chart before we enable autoscaling."
- "Is it safe to remove `replicas:` from this Deployment now that it has an HPA?"
- "Check the rendered manifests in this PR for replica counts the autoscaler owns."

## Install

As a Claude Code plugin:

    claude plugin marketplace add GillMacedo/scaleclash
    claude plugin install scaleclash@scaleclash-marketplace

Or as a CLI with Go 1.22 or newer. It has no dependencies:

    go run github.com/GillMacedo/scaleclash/plugin/scripts@v0.1.0 rendered.yaml

From a clone, use `go run ./plugin/scripts`, or `sh plugin/scripts/run.sh` from any folder.

## Example

`examples/shop/app.yaml` is a made-up shop with three Deployments: `api` sets `replicas: 3` under an HPA with a minimum of 5, `worker` sets `replicas: 2` under a KEDA ScaledObject, and `web` leaves the count to its HPA.

    $ go run ./plugin/scripts examples/shop
    scaleclash: read 1 file and 6 objects. Found 2 HorizontalPodAutoscalers and 1
    ScaledObject scaling 3 workloads. 2 problems.

    PINNED  examples/shop/app.yaml:10  Deployment/api
      Deployment api sets spec.replicas: 3 and HorizontalPodAutoscaler api
      (examples/shop/app.yaml:23) scales it from 5 to 20 replicas. Every kubectl
      apply or Helm 3 upgrade sets it back to 3, below the autoscaler's minimum, and
      removes the pods above 3 until the autoscaler scales up again. Server-side
      apply (kubectl apply --server-side, Helm 4) fails with a conflict on
      .spec.replicas instead, once the autoscaler has changed the count. Fix: remove
      spec.replicas (in a chart, render it only when autoscaling is off). The first
      client-side apply or Helm 3 upgrade without it drops the workload to 1
      replica, unless you run kubectl apply set-last-applied first.

    PINNED  examples/shop/app.yaml:47  Deployment/worker
      Deployment worker sets spec.replicas: 2 and ScaledObject worker
      (examples/shop/app.yaml:58) scales it from 1 to 10 replicas. Every kubectl
      apply or Helm 3 upgrade sets it back to 2, whatever the autoscaler chose, so a
      deploy at peak load removes pods until the autoscaler scales up again.
      Server-side apply (kubectl apply --server-side, Helm 4) fails with a conflict
      on .spec.replicas instead, once the autoscaler has changed the count. Fix:
      remove spec.replicas (in a chart, render it only when autoscaling is off). The
      first client-side apply or Helm 3 upgrade without it drops the workload to 1
      replica, unless you run kubectl apply set-last-applied first.

### Removing spec.replicas

`examples/fixed` is the same shop without `spec.replicas`. Comparing it with the old version shows what the first apply of the fix does:

    $ go run ./plugin/scripts -before examples/shop examples/fixed
    scaleclash: read 1 file and 6 objects. Found 2 HorizontalPodAutoscalers and 1
    ScaledObject scaling 3 workloads. Compared with 1 file from -before. 2 problems.

    REMOVED  examples/fixed/app.yaml:4  Deployment/api
      Deployment api no longer sets spec.replicas (it was 3 at
      examples/shop/app.yaml:10), and HorizontalPodAutoscaler api
      (examples/fixed/app.yaml:22) scales it from 5 to 20 replicas. kubectl apply
      (client-side) and Helm 3 delete the field on the next apply, so the API server
      sets it to 1 and every pod but one is removed until the autoscaler scales up
      again. Server-side apply and Helm 4 keep the current count once the autoscaler
      has changed it. Fix: with kubectl, run kubectl apply set-last-applied -f with
      the new manifest before applying it; with Helm 3, there is no such step, so
      roll it out when load is low.

    REMOVED  examples/fixed/app.yaml:40  Deployment/worker
      Deployment worker no longer sets spec.replicas (it was 2 at
      examples/shop/app.yaml:47), and ScaledObject worker
      (examples/fixed/app.yaml:56) scales it from 1 to 10 replicas. kubectl apply
      (client-side) and Helm 3 delete the field on the next apply, so the API server
      sets it to 1 and every pod but one is removed until the autoscaler scales up
      again. Server-side apply and Helm 4 keep the current count once the autoscaler
      has changed it. Fix: with kubectl, run kubectl apply set-last-applied -f with
      the new manifest before applying it; with Helm 3, there is no such step, so
      roll it out when load is low.

### Healthy manifests stay quiet

On its own, the fixed version has nothing to report. `go run` turns every failing exit code into 1, so these use `run.sh` to show the real one:

    $ sh plugin/scripts/run.sh -fail examples/fixed; echo "exit $?"
    scaleclash: read 1 file and 6 objects. Found 2 HorizontalPodAutoscalers and 1
    ScaledObject scaling 3 workloads. No workload sets a replica count that an
    autoscaler owns.
    exit 0

### A real chart

The akto-mini-testing chart 1.47.8, rendered with KEDA autoscaling on (the command is at the top of the file), sets `replicas: 1` on the Deployment its ScaledObject scales. akto-api-security/helm-charts issue 347 reports the same problem:

    $ go run ./plugin/scripts tests/testdata/real/akto-mini-testing-keda.yaml
    scaleclash: read 1 file and 9 objects. Found 1 ScaledObject scaling 1 workload.
    1 problem.

    PINNED  tests/testdata/real/akto-mini-testing-keda.yaml:234  Deployment/t-akto-mini-testing
      Deployment t-akto-mini-testing sets spec.replicas: 1 and ScaledObject
      t-akto-mini-testing-scaled-object
      (tests/testdata/real/akto-mini-testing-keda.yaml:416) scales it from 1 to 10
      replicas. Every kubectl apply or Helm 3 upgrade sets it back to 1, whatever
      the autoscaler chose, so a deploy at peak load removes pods until the
      autoscaler scales up again. Server-side apply (kubectl apply --server-side,
      Helm 4) fails with a conflict on .spec.replicas instead, once the autoscaler
      has changed the count. Fix: remove spec.replicas (in a chart, render it only
      when autoscaling is off). The first client-side apply or Helm 3 upgrade
      without it drops the workload to 1 replica, unless you run kubectl apply
      set-last-applied first.

### Input it can't trust

A failed `helm template ... > rendered.yaml 2>&1` leaves an error message instead of manifests. scaleclash gives no result and exits 3, with or without `-fail`, and does the same for a file cut off partway:

    $ sh plugin/scripts/run.sh -fail examples/testdata/failed-render.yaml 2>&1; echo "exit $?"
    scaleclash: can't check examples/testdata/failed-render.yaml. No result:
      examples/testdata/failed-render.yaml: yaml: mapping values are not allowed in this context; the file starts with "Error: template: web/templates/web.yaml:17:60: executing \"web/template ...", which looks like command output or an error message, not manifests
    exit 3

    $ sh plugin/scripts/run.sh -fail examples/testdata/cut.yaml 2>&1; echo "exit $?"
    scaleclash: can't check examples/testdata/cut.yaml. No result:
      examples/testdata/cut.yaml doesn't end with a newline, so it may be cut off
    exit 3

## Usage

    scaleclash [-fail] [-json | -format github] [-n NAMESPACE] [-before PATH] FILE_OR_DIR...

- Pass rendered manifests: files, directories (their `.yaml`, `.yml` and `.json` files) or `-` for stdin. Multi-document YAML, JSON and `kind: List` work.
- `-n` is the namespace of objects that don't set one, as `kubectl apply -n` would use. The default is `default`.
- `-before PATH` (repeatable) is the manifests as they were last applied, to find a removed `spec.replicas`. Render the old commit or the previous chart version the same way.
- `-fail` exits 1 when there are findings. Notes never fail the run.
- `-json` prints the counts, every finding with its kind, file, line, workload, namespace, replicas, autoscaler, minimum, maximum, message and evidence, and the notes.
- `-format github` prints only GitHub Actions warning annotations, one per finding, pointing to its input file and line (use a repository-relative file path to annotate the PR diff). It cannot be combined with `-json` and preserves `-fail` and the untrusted-input exit behavior.
- Exit code 2 means bad usage. **Exit code 3 means the input can't be trusted**, with or without `-fail`: a missing path, a directory with no manifests, an unrendered Helm chart or kustomization, an empty file, a file that isn't UTF-8, doesn't parse, starts like an error message, doesn't end with a newline or ends with a field scaleclash reads and no value, an object without `apiVersion`, `kind` or `metadata.name`, an object defined twice, live objects from `kubectl get` (where `spec.replicas` is always set), a workload missing its selector, template or container images, an HPA without `scaleTargetRef` or `maxReplicas`, a ScaledObject without triggers, a replica count that isn't a whole number, no HPA or ScaledObject at all, autoscalers none of whose targets are in the input, or `-before` files that share no scaled workload with the current ones. It prints why and no result.

## What it reports

| Kind | Meaning |
|---|---|
| PINNED | A Deployment, StatefulSet, ReplicaSet, ReplicationController or Argo Rollout sets `spec.replicas`, and an HPA (`autoscaling/v1` or `v2`) or KEDA ScaledObject in the same namespace scales it. Not reported when the autoscaler's minimum and maximum both equal `spec.replicas`, because then the autoscaler never changes it |
| REMOVED | With `-before`: the old manifest set `spec.replicas`, the new one doesn't, and an autoscaler scales the workload |
| NOTE | An autoscaler whose target isn't in the input or is a kind scaleclash doesn't read (it wasn't checked), or a workload scaled by two autoscalers |

## What happens on each apply

`tests/cluster/verify.sh` runs these steps on a real kube-apiserver with the real HPA controller (Kubernetes 1.34.1, envtest binaries plus kube-controller-manager; there is no kubelet, so the HPA raises the Deployment to its minimum of 5 without metrics). The output is in `tests/cluster/output.txt`.

| Deployed with | Manifest keeps `replicas: 3` | Manifest drops `replicas` |
|---|---|---|
| `kubectl apply` (client-side) | Reset to 3, HPA raises it to 5 again a moment later | Drops to 1 |
| `kubectl apply set-last-applied`, then `kubectl apply` | | Stays at 5 |
| `kubectl apply --server-side` | Fails: conflict on `.spec.replicas`; `--force-conflicts` resets to 3 | Stays at 5 |
| Helm 3.19.0 `upgrade` | Reset to 3, even with unchanged values | Drops to 1 |
| Helm 4.0.0 `upgrade` | Fails: conflict on `.spec.replicas` | Stays at 5 |

An HPA whose minimum and maximum are both 3 never wrote the field, and a second server-side apply of `replicas: 3` succeeded.

## Limits

- **Only what it is given.** Autoscalers created outside the files (by an operator, by hand, or KEDA's HPA for a ScaledObject in another repo) aren't seen. With no HPA or ScaledObject at all, scaleclash exits 3.
- **Argo CD and Flux weren't tested.** Argo CD's `ignoreDifferences` on `/spec/replicas` or `RespectIgnoreDifferences=true` may stop the reset; scaleclash doesn't read those settings and reports the manifest as it is. KEDA itself wasn't run: a ScaledObject is treated as the HPA KEDA creates for it, with KEDA's defaults (Deployment target, 0 to 100 replicas).
- **Only `spec.replicas`.** Custom resources with a scale subresource, such as a CRD the HPA targets, are listed as notes and not checked.
- **A file cut exactly between two documents can't be detected.** YAML has no end marker. scaleclash refuses a file that doesn't end with a newline, ends with a field it reads and no value, or has an object missing a required field, which catches most cut-off files. The header shows how many autoscalers and workloads were read, so you can check the counts.
- **Live objects are refused.** `kubectl get -o yaml` output always has `spec.replicas`, so it can't tell what your manifest sets.

## FAQ

**Should a Deployment with an HPA set replicas?** No. The Kubernetes docs say to remove `spec.replicas` from the manifest once an HPA scales it, or every apply resets the count. In a Helm chart, render it only when autoscaling is off, as `helm create` does with `{{- if not .Values.autoscaling.enabled }}`.

**Why does my Deployment scale down on every deploy?** If it has an HPA and the manifest sets `replicas`, kubectl and Helm 3 set the count back to that number on each apply. scaleclash finds these.

**How do I remove replicas without dropping to 1 pod?** With client-side kubectl, run `kubectl apply set-last-applied -f new.yaml` and then `kubectl apply -f new.yaml`; the count stayed at 5 in the test above. With server-side apply or Helm 4, just apply: the HPA owns the field once it has changed it. With Helm 3 the first upgrade without the field dropped it to 1, so roll it out when load is low.

**What does "conflict with kube-controller-manager with subresource scale .spec.replicas" mean?** Server-side apply found that the HPA controller owns `spec.replicas` and your manifest sets it. Remove the field from the manifest rather than forcing the conflict.

**Does kube-linter catch this?** Not as of its current check list. It has `dangling-horizontalpodautoscaler` and replica minimums, but no check for a workload that sets `spec.replicas` under an HPA.

**Is it an MCP server?** No. It's a skill with Go source and a CLI, so Go is all it needs.

## Tested on

- **A real API server and HPA controller,** as above, with kubectl 1.34.1, Helm 3.19.0 and Helm 4.0.0 on Linux arm64. `tests/cluster/verify.sh` reruns it with `KUBEBIN` pointing at the binaries; CI doesn't run it.
- **Real charts, 2026-12-15,** rendered with Helm 3.19.0 and autoscaling turned on. Two report a `PINNED`, both already described in akto-api-security/helm-charts issue 347, and I checked both templates by reading them: akto-mini-testing 1.47.8 with KEDA (`templates/deployment.yaml` renders `replicas: {{ .Values.testing.replicas }}` with no guard) and akto-mini-runtime 0.7.27 (always renders `replicas: 1` and an HPA from 1 to 2). These stay quiet, because the workloads their autoscalers scale don't set `replicas`: podinfo 7.0.0, ingress-nginx 4.15.1, grafana 10.5.15, argo-cd 10.20.12 (server and repo server HPAs), oauth2-proxy 10.7.4, keycloakx 7.4.0 (a StatefulSet), superset 0.23.1, airflow 1.22.0 (KEDA workers) and mimir-distributed 6.2.3 (KEDA distributor and querier). A loki render that failed left an empty file, which exits 3. Four of these renders are in `tests/testdata/real/` and tested.
- **Bad input exits 3:** each side of a comparison (current and `-before`), with the other side real, replaced in turn by an empty file, binary garbage, plain text, its first half, a cut at a line break, and the output of a failed `helm template`, `kubectl kustomize`, `kubectl apply`, `go build` and an HTML error page, with and without `-fail`. Also missing paths, empty directories, unrendered charts and templates, kustomizations, live objects, duplicates and every missing required field listed above.
- The unit and integration tests pass with Go 1.27.4 (with `-race`) and Go 1.22.12 on Linux arm64.

Not tested: Argo CD, Flux and the KEDA operator, Kubernetes versions other than 1.34.1, Windows and macOS, a fresh Claude session using the skill, and `go run ...@v0.1.0`, which needs the published tag.

## Contributing

Contributions are welcome, from people and from people working with AI agents. See [CONTRIBUTING.md](CONTRIBUTING.md). Good first issues are [listed here](https://github.com/GillMacedo/scaleclash/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22).

### How pull requests work

1. **Open a PR.** Fork the repo, work on a branch, and keep it to one change. Write a title that says what changes for users, because it becomes the changelog line: `feat:` goes under Added and `fix:` under Fixed.
2. **Automatic check.** Code changes need tests, and `make test` must pass. Changes over 30 lines need a linked open issue (`Closes #<number>`), and a PR can have at most 800 changed lines. If something is missing, a comment tells you what to fix.
3. **Review.** Claude reviews each PR automatically. Code PRs also get a security review and are tested in a sandbox. The review then merges the PR or asks for changes, and a small problem may become a follow-up issue instead. A PR with no new commit 14 days after a change request is closed, and you can reopen it. PRs that change CI, agent settings, npm or Python dependencies, vendored code or build files can't be merged this way, and a comment says so. The same goes for anything the security review doesn't clear.
4. **Release.** A merge that changes what users install becomes a new version within about two hours, with a GitHub Release and, if the project has one, its npm package. Docs and CI changes wait for the next release.

## AI disclosure

This project was largely generated with Claude Code and reviewed by its maintainer.

## About me

I'm Giulliano Macedo, and I build developer tools at GoTech Solutions. Follow along or get in touch:

- GitHub: [GillMacedo](https://github.com/GillMacedo)
- LinkedIn: [giulliano](https://www.linkedin.com/in/giulliano/)
- X: [@giumacedo](https://x.com/giumacedo)

If `scaleclash` saved you some prompts, a star helps others find it.

---

Built by [Giulliano Macedo](https://github.com/GillMacedo), GoTech Solutions · [LinkedIn](https://www.linkedin.com/in/giulliano/) · [X](https://x.com/giumacedo)
