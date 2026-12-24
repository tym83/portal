# Portal

[Русская версия](README.ru.md)

Portal shows a company's clients and its partners what the company has published for them. It is one program with two faces. The client face is for documents and questions, the partner face is for price lists and deal registration. Each face runs as a process of its own, with its own address, data volume and keys, so a break-in on one side does not open the other.

The records themselves stay in the company's CRM and finance applications, which the portal calls owner applications. They deliver copies of what an employee has published, and the CRM collects what guests send back. The portal never opens a connection to them, holds no key to them and has no route to them.

This version is the foundation. It serves the first page of each face in English and Russian, keeps a database ready for guests and published records, and answers owner applications on a separate internal port. Guests cannot sign in yet.

## Try it

You need Go 1.27, Node 24 and pnpm 12.

```sh
make build
PORTAL_DATA_DIR=./data ./portal --face=client
```

Open http://127.0.0.1:8080. The page has the neutral look, because no brand file is set, and there is no internal port.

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

Then name the address, the Secret, the ingress controller and the pods of the owner applications in the values. [values.yaml](charts/portal/values.yaml) describes each of them, and [ci/both-values.yaml](charts/portal/ci/both-values.yaml) is a complete example.

```sh
helm install portal charts/portal --namespace portals --create-namespace -f my-values.yaml
```

An owner application calls `https://<release>-<face>-internal.<namespace>.svc/internal/v1/` with its key in the `Authorization: Bearer` header. It must verify the certificate with `ca.crt` from the Secret `<release>-internal-ca`.

To replace a key, add the new one to the Secret as `crm.next`. The portal accepts both keys while you give the new one to the application. Then store it as `crm.current` and remove `crm.next`, and the old key stops working. No restart is needed, but Kubernetes takes a minute or two to bring a changed Secret to the pod.

### Check the network

The chart denies every connection from the portal except those to the name server, to the mail server and to the sign-in providers you list. Whether the policy works depends on the cluster, so check it after the installation:

```sh
DEBUG_IMAGE=busybox:1.37 hack/check-network.sh my-context portals portal-client \
  crm.crm.svc:80 finance.finance.svc:80 kubernetes.default.svc:443
```

The script tries each address from inside the portal's pod, where it must fail, and from an ordinary pod of the same namespace, where it must succeed.

## Development

```sh
make test    # Go tests with the race detector, tests of the interface
make lint    # linters and the checks described below
make chart   # the Helm chart
```

Besides the usual linters there are two checks of our own. `hack/check-borders.sh` proves that the linter keeps the borders between the packages: only `internal/store` opens the database, and a guest's data can be read only through a `store.Space`, which exists only for a membership. `hack/check-names` refuses the name of any product or company in the code and the texts, because the installation names the portal.

[docs/threat-model.md](docs/threat-model.md) lists the threats, the protection and the test for each. Pull requests are judged by [agent-proof](https://github.com/tym83/agent-proof).

## License

Apache License 2.0, see [LICENSE](LICENSE). The Lato font in `web/src/shared/fonts` is under the SIL Open Font License 1.1, see [OFL.txt](web/src/shared/fonts/OFL.txt).
