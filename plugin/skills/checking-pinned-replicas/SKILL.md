---
name: checking-pinned-replicas
description: Finds Kubernetes workloads whose spec.replicas fights their autoscaler. Use when the user asks why a Deployment or StatefulSet drops to a fixed number of pods (or to 1) on every deploy, kubectl apply, Helm upgrade or Argo CD or Flux sync although it has a HorizontalPodAutoscaler or KEDA ScaledObject, why kubectl apply --server-side or a Helm 4 upgrade fails with "conflict with kube-controller-manager with subresource scale ... .spec.replicas", or asks for a review of Kubernetes manifests, a Helm chart, a kustomization or a pull request that adds an HPA or ScaledObject, enables autoscaling, or removes spec.replicas.
---

# Checking replica counts that an autoscaler owns

When a HorizontalPodAutoscaler (or a KEDA ScaledObject, which creates one) scales a Deployment, the HPA controller writes `spec.replicas`. If the manifest also sets `spec.replicas`, every `kubectl apply` and every Helm 3 upgrade writes the manifest's number back, and pods above it are removed until the HPA scales up again, so a deploy at peak load cuts capacity. Server-side apply (`kubectl apply --server-side`, Helm 4) fails with a conflict on `.spec.replicas` instead, and `--force-conflicts` resets the count. Removing `spec.replicas` has its own trap: the next client-side apply or Helm 3 upgrade deletes the field and the workload drops to 1 replica.

## Run the tool

scaleclash reads rendered manifests, so render first:

    helm template RELEASE CHART -f values.yaml > /tmp/rendered.yaml
    sh "${CLAUDE_PLUGIN_ROOT}/scripts/run.sh" /tmp/rendered.yaml

Use `kubectl kustomize DIR` for a kustomization. Plain YAML files and directories can be passed as they are, and `-` reads stdin. If the objects have no namespace, pass the one they are applied to with `-n NAMESPACE`. To check a change that removes `spec.replicas`, render the old version too and pass it with `-before OLD.yaml`. Add `-json` for structured output.

Exit codes: 0 done, 1 with `-fail` when there are findings, 2 bad usage, 3 the input can't be trusted. With exit 3, show the user the reason (an empty, cut-off or unrendered file, the output of a failed helm template, live objects from a cluster, no HPA or ScaledObject at all, or autoscalers whose targets aren't in the input) and stop. Never report a clean result from an exit 3 run.

## Read the result

- `PINNED`: the workload sets `spec.replicas` and an autoscaler scales it. The message says whether the number is below the autoscaler's minimum, above its maximum or inside the range.
- `REMOVED` (only with `-before`): the old manifest set `spec.replicas` and the new one doesn't. The next client-side `kubectl apply` or Helm 3 upgrade drops the workload to 1 replica.
- `NOTE`: an autoscaler whose target isn't in the input or is a kind scaleclash doesn't read, or a workload scaled by two autoscalers. Say so to the user.

## Then

1. Ask how the manifests are applied (kubectl client-side, `--server-side`, Helm 3, Helm 4, Argo CD, Flux), because the effect and the safe fix depend on it.
2. Suggest removing `spec.replicas` from the workload, or in a chart rendering it only when autoscaling is off (`{{- if not .Values.autoscaling.enabled }}`).
3. For the rollout of that change: with client-side kubectl, run `kubectl apply set-last-applied -f NEW.yaml` before `kubectl apply -f NEW.yaml`, so the field isn't deleted. With server-side apply and Helm 4 the count is kept once the HPA has changed it. With Helm 3 the first upgrade drops it to 1, so roll it out when load is low.

## Don't

- Don't edit manifests or run kubectl or helm against a cluster unless the user asks.
- Don't say the setup is safe because scaleclash found nothing. It reads only what it is given: autoscalers created outside these files, Argo CD or Flux settings that ignore `spec.replicas`, and controllers that write Deployments themselves aren't seen.
- Don't claim what Argo CD or Flux do without checking their settings: scaleclash's messages were checked with kubectl and Helm only.
