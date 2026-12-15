# 0002: Copy the YAML parser and keep line numbers

**Decision:** copy go.yaml.in/yaml/v2 v2.4.2 into `plugin/scripts` (Apache-2.0 and MIT, notices kept in `YAML_LICENSE` and `YAML_NOTICE`) and walk its node tree in `yamlnode.go`. The copy and `yamlnode.go` come from GillMacedo/keygap (MIT), which made the same choice.

**Why:** the plugin is built from its `.go` files without a module, so it can't import a package. Walking nodes gives each value its line, so findings point at the `replicas:` line. The v2 parser resolves booleans and numbers the way sigs.k8s.io/yaml, which kubectl uses, does.

**Alternatives:** decoding into maps (no line numbers), or a YAML subset parser (too easy to get wrong on real Helm output).
