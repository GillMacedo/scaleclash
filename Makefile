.PHONY: test lint demo cluster

test:
	test -z "$$(gofmt -l plugin tests)"
	go vet ./...
	go test -race -count=1 ./...

lint:
	claude plugin validate ./plugin --strict
	claude plugin validate . --strict

# shop has findings, so -fail exits 1 there. fixed must stay quiet under
# -fail. A failed render and a cut file must be refused with exit 3.
demo:
	go run ./plugin/scripts examples/shop
	sh plugin/scripts/run.sh -fail examples/shop > /dev/null || test $$? -eq 1
	sh plugin/scripts/run.sh -fail -before examples/shop examples/fixed > /dev/null || test $$? -eq 1
	sh plugin/scripts/run.sh -fail examples/fixed
	sh plugin/scripts/run.sh -fail examples/testdata/failed-render.yaml 2> /dev/null || test $$? -eq 3
	sh plugin/scripts/run.sh -fail examples/testdata/cut.yaml 2> /dev/null || test $$? -eq 3

# Needs KUBEBIN with etcd, kube-apiserver, kube-controller-manager, kubectl,
# helm3 and helm4. See tests/cluster/verify.sh.
cluster:
	sh tests/cluster/verify.sh
