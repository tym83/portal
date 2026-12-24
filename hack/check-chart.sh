#!/usr/bin/env bash
# Checks the Helm chart: it renders, an incomplete installation is refused,
# and the network policy lets out only what the values name.
set -euo pipefail
cd "$(dirname "$0")/.."

chart=charts/portal
values=$chart/ci/both-values.yaml
failed=0

render() { helm template demo "$chart" --namespace portals -f "$values" "$@"; }

check() { # what, then a command that must succeed
  local what=$1
  shift
  if "$@"; then echo "ok: $what"; else
    echo "FAIL: $what"
    failed=1
  fi
}

refuses() { # text of the refusal, then helm arguments
  local want=$1 out
  shift
  if out=$(render "$@" 2>&1); then return 1; fi
  grep -qF "$want" <<<"$out"
}

policy() { render --show-only templates/networkpolicy.yaml "$@"; }
egress() { policy "$@" | sed -n '/^  egress:/,$p'; }
fits() { render | kubeconform -strict -ignore-missing-schemas; }
count() { grep -cF -- "$1" || true; }

helm lint --quiet "$chart" -f "$values"
check "a face without a host is refused" refuses "faces.client.host is required" --set faces.client.host=
check "a face without keys is refused" refuses "faces.client.keysSecret is required" --set faces.client.keysSecret=
check "an unnamed ingress controller is refused" refuses "ingressFrom is required" --set-json 'networkPolicy.ingressFrom=[]'
check "an Ingress without the proxies' networks is refused" refuses "trustedProxies is required" --set-json 'trustedProxies=[]'
check "believing every address is refused" refuses "is every address" --set-json 'trustedProxies=["0.0.0.0/0"]'
check "a whole namespace at the internal port is refused" refuses "internalFrom: name" \
  --set-json 'networkPolicy.internalFrom=[{"namespaceSelector":{}}]'
check "a face without an address for its letters is refused" refuses "faces.client.mail.from is required" --set faces.client.mail.from=
check "each face has its own account at the mail server" test "$(render | grep -cE 'secretKeyRef: \{name: (client|partner)-mail,')" = 4
check "both faces have a process each" test "$(render | count 'kind: Deployment')" = 2
check "the partner face can be left out" test "$(render --set faces.partner.enabled=false | count 'kind: Deployment')" = 1
check "no pod has a token of the Kubernetes API" test "$(render | count 'automountServiceAccountToken: false')" = 2
check "no Ingress leads to the internal port" test "$(render --show-only templates/faces.yaml | sed -n '/^kind: Ingress/,/^---/p' | count internal)" = 0
check "the policy covers both directions" grep -qF 'policyTypes: [Ingress, Egress]' <(policy)
check "the pods go out to DNS and mail" test "$(egress | count '- to:')" = 2
check "without a mail server they go out to DNS only" test "$(egress --set-json 'networkPolicy.mail.to=[]' | count '- to:')" = 1
check "a sign-in provider opens one more way" test \
  "$(egress --set-json 'networkPolicy.signIn.to=[{"ipBlock":{"cidr":"198.51.100.0/24"}}]' | count '- to:')" = 3
check "without applications the internal port is closed" test "$(policy --set-json 'networkPolicy.internalFrom=[]' | count 'port: internal')" = 0
if command -v kubeconform >/dev/null; then
  check "the manifests fit the Kubernetes schemas" fits
fi
exit "$failed"
