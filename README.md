# Portal

[Русская версия](README.ru.md)

Portal shows a company's clients and its partners what the company has published for them. It is one program with two faces. The client face is for documents and questions, the partner face is for price lists and deal registration. Each face runs as a process of its own, with its own address, data volume and keys, so a break-in on one side does not open the other.

The records themselves stay in the company's CRM and finance applications, which the portal calls owner applications. They deliver copies of what an employee has published, and the CRM collects what guests send back. The portal never opens a connection to them, holds no key to them and has no route to them.

In this version an invited person signs in with a code from the mail and sees the first screen of their organization, in English or Russian. The CRM decides who is invited and can close an access at any moment. Documents, questions and deal registration come with the next versions.

## Try it

You need Go 1.27, Node 24 and pnpm 12.

```sh
make build
PORTAL_DATA_DIR=./data ./portal --face=client
```

Open http://127.0.0.1:8080. The page has the neutral look, because no brand file is set, and it says that the portal is not available: no CRM has told it who may enter.

To see the screens of a guest, run the demo with an invented organization:

```sh
go run ./hack/demo --face=client --listen=127.0.0.1:4173
```

The first page at http://127.0.0.1:4173 is the one a stranger sees, and http://127.0.0.1:4173/w/demo is the one of a signed-in guest.

## Settings

The face is chosen with `--face=client` or `--face=partner`. Everything else comes from the environment.

| Variable | Meaning |
|---|---|
| `PORTAL_DATA_DIR` | Directory for the database and the files. Required. The data of one face is refused by the other. |
| `PORTAL_PUBLIC_URL` | Address guests open, for example `https://clients.example.com`. Outside your own machine it must use HTTPS. |
| `PORTAL_LISTEN` | Address of the guests' listener, `127.0.0.1:8080` by default. |
| `PORTAL_BRAND_FILE` | Brand file of the installation. |
| `PORTAL_INTERNAL_LISTEN` | Address of the internal listener. Without it there is none. |
| `PORTAL_KEYS_DIR` | Directory with the keys of the owner applications. |
| `PORTAL_TLS_DIR` | Directory with `tls.crt` and `tls.key` of the internal listener. |
| `PORTAL_SMTP_HOST`, `PORTAL_SMTP_PORT` | Mail server for the sign-in codes, port 587 by default. The connection is always encrypted. Without a server nobody can sign in. |
| `PORTAL_SMTP_USER`, `PORTAL_SMTP_PASSWORD` | Account at the mail server. Give each face its own. |
| `PORTAL_MAIL_FROM` | Address the letters come from. Required with a mail server. |
| `PORTAL_TRUSTED_PROXIES` | Networks of your own proxies, for example `10.244.0.0/16`. The portal counts requests by the visitor's address and believes `X-Forwarded-For` only from these. The chart requires them (`trustedProxies`): without them all visitors would share one limit. |

## How a guest signs in

An employee invites a person in the CRM. The CRM delivers the invitation over the internal port, and the portal sends a letter that names the address to sign in with. Neither this letter nor any other has a secret link.

The guest enters the address and gets a code of eight digits. It works once, for ten minutes, for five tries and only in the browser that asked for it. For an address nobody invited the answer is the same and takes the same time, because the portal looks for the guest only after it has answered. A session lasts 14 days.

The number of codes is limited for each pair of an address and a browser, for an address together with the network that asks, and for a network. So requests from other networks do not use up the guest's. An address gets at most sixty letters an hour, whoever asks. When a limit is reached, a code that was sent before still works in the browser that asked for it. A browser from which the guest signed in before has a limit of its own.

When the CRM closes an access, the portal deletes the guest's data and sessions and answers after that, so an open page stops at its next request. The CRM compares its list of guests with the portal's every minute. If the last complete comparison is older than 15 minutes, or there was none since the portal started, the portal lets nobody in and says that it is not available. What the portal has confirmed is on the disk, so a loss of power does not bring a closed access back.

## Brand

An installation gives the portal its names, logos and colours in a YAML file. Pictures are SVG or PNG files beside it, and every key is optional.

```yaml
company: Fernhill
names:
  client-portal: {en: Fernhill for clients, ru: Fernhill для клиентов}
  partner-portal: {en: Fernhill for partners, ru: Fernhill для партнёров}
logo: {light: logo.svg, dark: logo-dark.svg}
icon: icon.svg
accent: {light: "#0b6e4f", dark: "#5fd3ac"}
mail: {sender_name: Fernhill}
```

The portal does not start with a colour that text cannot be read in. The error names the nearest shade that can.

## Install in Kubernetes

The chart is in `charts/portal`. It needs cert-manager, unless you bring your own certificates for the internal port, and a network plugin that enforces NetworkPolicy.

Make the keys first. Each pair of an application and a face has a key of its own:

```sh
kubectl create secret generic client-keys \
  --from-file=crm.current=<(./portal key --face=client --app=crm) \
  --from-file=finance.current=<(./portal key --face=client --app=finance)
```

Then name the address, the Secret, the mail server, the ingress controller with its network and the pods of the owner applications in the values. [values.yaml](charts/portal/values.yaml) describes each of them, and [ci/both-values.yaml](charts/portal/ci/both-values.yaml) is a complete example.

```sh
helm install portal charts/portal --namespace portals --create-namespace -f my-values.yaml
```

An owner application calls `https://<release>-<face>-internal.<namespace>.svc/internal/v1/` with its key in the `Authorization: Bearer` header. It must verify the certificate with `ca.crt` from the Secret `<release>-internal-ca`.

| Request | What it does |
|---|---|
| `GET status` | Names the face, the application and the kinds of records it may write. |
| `GET projections/<kind>`, `GET projections/<kind>/<key>` | Lists the records the application wrote, with their hashes, and reads one of them. |
| `GET reconciliations` | Tells which state of the CRM's records the portal has, and since when. |
| `GET members`, `GET revocations` | Lists the open and the closed accesses. |
| `POST reconciliations` | Applies the differences as a whole or not at all, then compares a digest of the result. |
| `POST revocations` | Closes one access and answers when the guest is out. |

[projections.yaml](internal/projection/projections.yaml) lists every field the portal accepts. It refuses a record with any other field.

To replace a key, add the new one to the Secret as `crm.next`. The portal accepts both keys while you give the new one to the application. Then store it as `crm.current` and remove `crm.next`, and the old key stops working. No restart is needed, but Kubernetes takes a minute or two to bring a changed Secret to the pod.

### Check the network: a required step

The chart denies every connection from the portal except those to the name server, to the mail server and to the sign-in providers you list. Some clusters accept a NetworkPolicy and do not enforce it, and nothing in the cluster tells you so. Therefore an installation is complete only when this check has passed, and it has to be repeated after a change of the network plugin or a move to another cluster:

```sh
DEBUG_IMAGE=busybox:1.37 hack/check-network.sh my-context portals portal-client \
  crm.crm.svc:80 finance.finance.svc:80 kubernetes.default.svc:443
```

The script tries each address from inside the portal's pod, where it must fail, and from an ordinary pod of the same namespace, where it must succeed. If an address opens from the portal's pod, the policy is not enforced: install a network plugin that enforces it before you invite guests.

The policy is not the only protection of the internal port. The portal does not start this port without the keys and the certificate, every request there needs a key, and the connection is TLS 1.3 in any case.

## Development

```sh
make test    # Go tests with the race detector, tests of the interface
make lint    # linters and the checks described below
make chart   # the Helm chart
```

Besides the usual linters there are two checks of our own. `hack/check-borders.sh` proves that the linter keeps the borders between the packages: only `internal/store` opens the database, and a guest's data can be read only through a `store.Space`, which exists only for a membership. `hack/check-names` refuses the name of any product or company in the code and the texts, because the installation names the portal.

### Browser scenarios

[spec/scenarios/guest-access.md](spec/scenarios/guest-access.md) describes what a guest and an employee go through, and `e2e/` plays it in a browser. The scenarios need an installation with a real CRM, a sign-in provider with the employees `tim@seller.example` and `vera@seller.example`, and Mailpit as the mail server. Every run makes its own company and people.

```sh
cd e2e && pnpm install && pnpm exec playwright install chromium
export PORTAL_URL=https://clients.example.com CRM_URL=https://crm.example.com MAIL_URL=http://mail.example.com:8025
export STAND_PASSWORD=... # of both employees
pnpm test guests.spec.ts
pnpm test slow.spec.ts -g @expired      # ten minutes
pnpm test slow.spec.ts -g @out-of-date  # says when to stop and start the CRM
```

[docs/threat-model.md](docs/threat-model.md) lists the threats, the protection and the test for each. Pull requests are judged by [agent-proof](https://github.com/tym83/agent-proof).

## License

Apache License 2.0, see [LICENSE](LICENSE). The Lato font in `web/src/shared/fonts` is under the SIL Open Font License 1.1, see [OFL.txt](web/src/shared/fonts/OFL.txt).
