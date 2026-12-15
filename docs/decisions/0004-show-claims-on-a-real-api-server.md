# 0004: Every claim about apply behavior is shown on a real API server

**Decision:** each sentence in a finding about what kubectl, server-side apply or Helm do is replayed by `tests/cluster/verify.sh` on a real kube-apiserver with the real HPA controller, and its output is kept in `tests/cluster/output.txt`. Claims about Argo CD, Flux and KEDA are left out until they are run the same way.

**Why:** the fixes differ by deploy method (client-side apply resets the count, server-side apply conflicts, removing the field drops to 1 for client-side apply and Helm 3 but not for server-side apply and Helm 4). Advice that is wrong for the user's method could cause the outage it is meant to prevent.

**How:** envtest's etcd and kube-apiserver plus kube-controller-manager with only the HPA controller run without Docker or a kubelet. With no pods there are no metrics, but the HPA still raises a workload below `minReplicas` to the minimum, which is the write the scenarios need.
