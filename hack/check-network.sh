#!/usr/bin/env bash
# Proves on a running installation that the portal cannot open a connection
# to the applications behind it: it tries every address from inside the
# portal's container, where all must fail, and from an ordinary pod of the
# same namespace, where all must succeed. The second half shows that the
# addresses are alive and that the test can fail.
#
#   hack/check-network.sh <context> <namespace> <release>-<face> <host:port>...
#
# The probe is nc of BusyBox, so the portal's container needs a shell image;
# with the published image, which has none, set DEBUG_IMAGE=busybox to probe
# from a debug container in the network of the same pod.
set -euo pipefail
context=$1 namespace=$2 deployment=$3
shift 3
kube() { kubectl --context "$context" --namespace "$namespace" "$@"; }

pod=$(kube get pod -l "app.kubernetes.io/name=portal,app.kubernetes.io/component=${deployment##*-}" \
  --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}')
ordinary=network-probe-$$
trap 'kube delete pod "$ordinary" --wait=false >/dev/null 2>&1 || true' EXIT
kube apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: {name: $ordinary}
spec:
  automountServiceAccountToken: false
  restartPolicy: Never
  securityContext: {runAsNonRoot: true, runAsUser: 65532, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: probe
      image: busybox:1.37
      command: [sleep, "600"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
EOF
kube wait --for=condition=Ready "pod/$ordinary" --timeout=120s >/dev/null

# A name that does not resolve is told apart from a closed way: the portal may
# ask the name server, so "unresolved" is a mistake in the address.
# shellcheck disable=SC2016 # the shell in the container expands it
probe='for a in "$@"; do
  host=${a%:*}
  if ! ping -c 1 -W 1 "$host" 2>&1 | grep -q "^PING"; then echo "$a unresolved"
  elif nc -z -w 5 "$host" "${a##*:}" >/dev/null 2>&1; then echo "$a open"
  else echo "$a closed"; fi
done'
if [ -n "${DEBUG_IMAGE:-}" ]; then
  inside=$(kube debug "$pod" --image="$DEBUG_IMAGE" --quiet --attach --profile=restricted -- sh -c "$probe" sh "$@")
else
  inside=$(kube exec "$pod" -c portal -- sh -c "$probe" sh "$@")
fi
outside=$(kube exec "$ordinary" -- sh -c "$probe" sh "$@")

failed=0
for a in "$@"; do
  from_portal=$(awk -v a="$a" '$1 == a {print $2}' <<<"$inside")
  from_pod=$(awk -v a="$a" '$1 == a {print $2}' <<<"$outside")
  verdict=ok
  if [ "$from_portal" != closed ] || [ "$from_pod" != open ]; then verdict=FAIL failed=1; fi
  printf '%-4s %-55s from the portal: %-10s from an ordinary pod: %s\n' "$verdict" "$a" "$from_portal" "$from_pod"
done
exit "$failed"
