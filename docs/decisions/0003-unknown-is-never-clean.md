# 0003: Input that can't be trusted exits 3 with no result

**Decision:** scaleclash prints why and exits 3, with or without `-fail`, when the input is empty, cut off, unrendered, not manifests, the output of a failed command, live cluster objects, has an object twice or missing a field the API requires, has no autoscaler, or has no autoscaler whose target is in the input. The same applies to `-before` input. Notes (a missing target among others) never fail the run.

**Why:** a CI step like `helm template ... > rendered.yaml; scaleclash -fail rendered.yaml` must not pass when the render failed. A run that read no autoscaler, or matched none to a workload, checked nothing, and "no problems" has to mean the workloads were read.

**Limit:** YAML has no end marker, so a file cut exactly between two documents is valid and shorter. Most cuts happen mid-line, which the final-newline check catches, and the required-field checks catch most cuts at a line break. The header prints the counts for the rest.
