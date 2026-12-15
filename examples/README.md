# Examples

All names, images and registries here are made up.

- `shop/app.yaml`: three Deployments with autoscalers. `api` sets `replicas: 3` under an HPA from 5 to 20, `worker` sets `replicas: 2` under a KEDA ScaledObject from 1 to 10, and `web` leaves the count to its HPA. scaleclash reports `api` and `worker`.
- `fixed/app.yaml`: the same shop without `spec.replicas`. It stays quiet on its own, and with `-before shop` it reports the two removals.
- `testdata/failed-render.yaml`: the real output of a `helm template` that failed on a missing value, written to the file with `2>&1`. Exit 3.
- `testdata/cut.yaml`: the first 1400 bytes of `shop/app.yaml`. Exit 3.

The manifests that `tests/cluster/verify.sh` applies to a real API server are in `tests/cluster/`, and real chart output is in `tests/testdata/real/`.
