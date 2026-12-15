# Security

Report vulnerabilities through [GitHub's private vulnerability reporting](https://github.com/GillMacedo/scaleclash/security/advisories/new), not in a public issue.

A wrong result from `scaleclash` is a normal bug unless it could mislead someone into an unsafe change, such as reporting manifests as fine that would drop a workload to 1 replica. If it could, report it privately. `scaleclash` is a diagnostic aid and doesn't enforce anything.
