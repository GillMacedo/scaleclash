#!/bin/sh
# Shows, on a real kube-apiserver with a real HorizontalPodAutoscaler
# controller, what scaleclash reports. It isn't part of make test, because
# it needs Kubernetes binaries that CI doesn't download.
#
# KUBEBIN must hold etcd, kube-apiserver and kube-controller-manager (the
# envtest bundle from kubernetes-sigs/controller-tools has the first two,
# dl.k8s.io has the third), kubectl, and helm3 and helm4 binaries.
# There is no kubelet, so pods never start and the HPA can't read metrics;
# it still raises a Deployment below minReplicas to the minimum, which is
# the write these scenarios need.
#
# Usage: KUBEBIN=/path/to/bin sh tests/cluster/verify.sh
set -u
: "${KUBEBIN:?set KUBEBIN to a directory with the binaries}"
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/scaleclash-cluster.XXXXXX")
pids=""
cleanup() {
	for p in $pids; do kill "$p" 2>/dev/null; done
	sleep 1
	rm -rf "$work"
}
trap cleanup EXIT

openssl genrsa -out "$work/sa.key" 2048 2>/dev/null
openssl rsa -in "$work/sa.key" -pubout -out "$work/sa.pub" 2>/dev/null
echo "admintoken,admin,admin,system:masters" > "$work/tokens.csv"
"$KUBEBIN/etcd" --data-dir "$work/etcd" --listen-client-urls http://127.0.0.1:12379 \
	--advertise-client-urls http://127.0.0.1:12379 --listen-peer-urls http://127.0.0.1:12380 > "$work/etcd.log" 2>&1 &
pids="$pids $!"
sleep 3
"$KUBEBIN/kube-apiserver" --etcd-servers http://127.0.0.1:12379 --cert-dir "$work" --secure-port 16443 \
	--bind-address 127.0.0.1 --service-account-issuer https://scaleclash.test --service-account-key-file "$work/sa.pub" \
	--service-account-signing-key-file "$work/sa.key" --token-auth-file "$work/tokens.csv" \
	--authorization-mode AlwaysAllow --service-cluster-ip-range 10.0.0.0/24 > "$work/apiserver.log" 2>&1 &
pids="$pids $!"
export KUBECONFIG="$work/kubeconfig"
k() { "$KUBEBIN/kubectl" "$@"; }
k config set-cluster t --server https://127.0.0.1:16443 --insecure-skip-tls-verify > /dev/null
k config set-credentials a --token admintoken > /dev/null
k config set-context c --cluster t --user a --namespace default > /dev/null
k config use-context c > /dev/null
i=0
until k get ns default > /dev/null 2>&1; do
	i=$((i + 1))
	[ $i -gt 60 ] && { echo "kube-apiserver didn't start"; tail "$work/apiserver.log"; exit 1; }
	sleep 1
done
"$KUBEBIN/kube-controller-manager" --kubeconfig "$KUBECONFIG" --controllers=horizontalpodautoscaling \
	--horizontal-pod-autoscaler-sync-period=1s --leader-elect=false > "$work/kcm.log" 2>&1 &
pids="$pids $!"

replicas() { k get deploy "$1" -o jsonpath='{.spec.replicas}'; }
# wait_for NAME N waits until the Deployment has N replicas.
wait_for() {
	i=0
	while [ "$(replicas "$1")" != "$2" ]; do
		i=$((i + 1))
		[ $i -gt 30 ] && { echo "  timed out waiting for $1 to have $2 replicas (has $(replicas "$1"))"; return 1; }
		sleep 1
	done
}
fresh() { k delete deploy,hpa --all > /dev/null 2>&1; sleep 1; }

echo "kubectl $(k version --client -o json | sed -n 's/.*"gitVersion": "\(.*\)".*/\1/p' | head -1), kube-apiserver and kube-controller-manager $("$KUBEBIN/kube-controller-manager" --version | cut -d' ' -f2)"
echo

echo "1. kubectl apply (client-side) with replicas: 3, HPA min 5"
fresh
k apply -f "$here/web.yaml" > /dev/null
wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
k apply -f "$here/web.yaml" > /dev/null
echo "  right after the same kubectl apply again: $(replicas web)"
wait_for web 5 && echo "  then the HPA raised it to $(replicas web) again"

echo "2. kubectl apply --server-side with replicas: 3"
fresh
k apply --server-side -f "$here/web.yaml" > /dev/null
wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
out=$(k apply --server-side -f "$here/web.yaml" 2>&1)
echo "  the same apply again: exit $?, $(echo "$out" | grep -o 'conflict with .*replicas' | head -1)"
k apply --server-side --force-conflicts -f "$here/web.yaml" > /dev/null
echo "  with --force-conflicts: $(replicas web)"

echo "3. kubectl apply (client-side) after removing replicas"
fresh
k apply -f "$here/web.yaml" > /dev/null
wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
k apply -f "$here/web-noreplicas.yaml" > /dev/null
echo "  right after applying the manifest without replicas: $(replicas web)"

echo "4. kubectl apply set-last-applied, then apply without replicas"
fresh
k apply -f "$here/web.yaml" > /dev/null
wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
k apply set-last-applied -f "$here/web-noreplicas.yaml" > /dev/null
k apply -f "$here/web-noreplicas.yaml" > /dev/null
echo "  after set-last-applied and apply: $(replicas web)"

echo "5. kubectl apply --server-side after removing replicas"
fresh
k apply --server-side -f "$here/web.yaml" > /dev/null
wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
k apply --server-side -f "$here/web-noreplicas.yaml" > /dev/null
echo "  after applying the manifest without replicas: $(replicas web)"

echo "6. HPA with min = max = replicas: 3 (scaleclash stays quiet)"
fresh
k apply --server-side -f "$here/web-fixed-range.yaml" > /dev/null
sleep 4
echo "  after 4s: $(replicas web)"
out=$(k apply --server-side -f "$here/web-fixed-range.yaml" 2>&1)
echo "  server-side apply again: exit $?"
k delete hpa web > /dev/null

for h in helm3 helm4; do
	echo "7. $h install and upgrade with replicas: 3"
	fresh
	"$KUBEBIN/$h" uninstall web > /dev/null 2>&1
	"$KUBEBIN/$h" install web "$here/chart" > /dev/null
	wait_for web 5 && echo "  the HPA raised it to $(replicas web)"
	out=$("$KUBEBIN/$h" upgrade web "$here/chart" --set unused=1 2>&1)
	code=$?
	echo "  helm upgrade with the same replicas: exit $code, replicas $(replicas web)"
	[ $code -ne 0 ] && echo "  $(echo "$out" | grep -o 'conflict with .*replicas' | head -1)"
	[ "$(replicas web)" = 5 ] || wait_for web 5
	"$KUBEBIN/$h" upgrade web "$here/chart" --set setReplicas=false > /dev/null 2>&1
	echo "  helm upgrade that removes replicas: exit $?, replicas $(replicas web)"
	"$KUBEBIN/$h" uninstall web > /dev/null 2>&1
done

echo
echo "8. scaleclash on the same manifests"
cd "$here/../.."
for args in "tests/cluster/web.yaml" "tests/cluster/web-fixed-range.yaml" "-before tests/cluster/web.yaml tests/cluster/web-noreplicas.yaml"; do
	echo "  \$ scaleclash -fail $args"
	go run ./plugin/scripts -fail $args > "$work/out" 2>&1
	code=$?
	head -3 "$work/out" | sed 's/^/  /'
	echo "  exit $code"
done
