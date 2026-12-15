Add this workload or autoscaler kind to what scaleclash reads: $ARGUMENTS

1. Find the kind's documented replica field and defaults, and link them in the pull request.
2. If the claim depends on how a controller writes the field, show it with a step in `tests/cluster/verify.sh` or the same kind of run with that controller.
3. Change `workloadKinds` or `readAutoscaler` in `plugin/scripts/check.go`, and validate the fields the API requires so a cut-off object exits 3.
4. Add unit tests in `plugin/scripts/scaleclash_test.go`: a finding, a quiet version and the broken versions (empty, cut off, missing fields), on each side of `-before`.
5. Update the README table and `CHANGELOG.md`, then run `make test`.
