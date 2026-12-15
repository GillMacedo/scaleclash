# 0001: A skill with Go source, not an MCP server

**Decision:** ship scaleclash as a Claude Code skill whose `run.sh` builds a standard-library Go program, also usable as a CLI.

**Why:** the agent needs one command it can run on rendered manifests and read the result of. A skill with a script does that. An MCP server would add a process, an npm package and platform binaries without giving the agent anything it can't get from the script. Go matches the other tools in this series and the Kubernetes users it is for.

**Alternatives:** Python (no YAML parser in the standard library), a kube-linter custom check (its template checks look at one object at a time, and this needs the HPA and the workload together), or a Kyverno policy (needs a cluster or the Kyverno CLI, and can't compare with the previous manifests).
