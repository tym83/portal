# Threat model

This model covers what the program has today: the public pages, the internal listener, the store and the installation in Kubernetes. A change that adds a route, a kind of record or a connection adds its rows here.

- Last reviewed: 2026-12-24
- Next review: with the change that lets guests sign in

## What we protect

Guests of one organization must not see the data of another one, or anything the company has not published. A break-in at the portal must not lead into the CRM, into finance or into the cluster. The portal does not protect against an administrator of the cluster or of its volume.

The actors are a visitor without an account, a guest of an organization, an owner application (the CRM, finance) and the administrator who installs the portal. The assets are the published copies, the guests' addresses, the keys of the owner applications and the trust in the company's name.

```mermaid
flowchart LR
  visitor[Visitor's browser] -- HTTPS --> ingress[Ingress controller]
  ingress -- port 8080 --> portal[Portal, one face]
  crm[CRM] -- TLS and key, port 8443 --> portal
  finance[Finance] -- TLS and key, port 8443 --> portal
  portal --> volume[(Volume: database, files)]
  portal -. denied .-> crm
  portal -. denied .-> api[Kubernetes API]
```

## Threats

| Boundary | Threat | Protection | Test |
|---|---|---|---|
| Visitor to portal | Reads the data of an organization by its key | `store.Space` exists only for a membership and checks it at every read; a foreign record and a missing one give the same error | `TestIsolation`, `TestMembershipEnds`, `TestZeroSpace` in `internal/store` |
| Visitor to portal | A new handler goes around `store.Space` | The linter allows the database only in `internal/store`; the store's methods are listed in a test | `hack/check-borders.sh`, `TestNoRawDatabase` |
| Visitor to portal | Reaches the internal routes at the public address | They are on another listener; the public one answers 404 as for any unknown address | `TestUnknownAddresses`, `TestServe` |
| Visitor to portal | Runs a script in a page | The policy allows only the portal's own files, no inline scripts and no strings as markup; the brand's text is escaped and its pictures are served with a sandbox | `TestSecurityHeaders`, `TestBrandCannotEscape`, `TestBrandRoutes` |
| Visitor to portal | Another site, or an assistant with a token, sends a change for a guest | A write needs the exact `Origin` and no token; the session cookie is `SameSite=Lax` with the prefix `__Host-` | `TestWritesNeedOrigin`, `TestSessionCookie` |
| Visitor to portal | Exhausts the process with large or slow requests | Limits of the body, of the headers and of time | `TestPanicAndLimits` for the body |
| Application to portal | Calls without a key or guesses it | Keys of 32 random bytes, compared in constant time at every request | `TestKeys`, `TestMatch` |
| Application to portal | A key stolen from one face is used on the other | The face is a part of the key, and each face has its own Secret | `TestKeys`, `TestOpenRefusals` |
| Application to portal | Finance's key lists the CRM's records | Each application has its own list of kinds on each face | `TestKinds`, `TestKeys` |
| Application to portal | Somebody in the cluster listens to the portal or answers in its place | TLS 1.3 only; the application verifies the certificate; the policy admits only the named pods | `TestTLS`, `hack/check-chart.sh` |
| Portal to cluster | A broken-in portal reaches the CRM, finance or the Kubernetes API | The policy denies everything but the name server, mail and sign-in providers; the pod has no API token | `hack/check-network.sh` on an installation, `hack/check-chart.sh` |
| Volume | The volume of one face is attached to the other | The database names its face and the program refuses another one | `TestOpenRefusals` in `internal/store` |
| Volume | A revoked record stays readable in the file | Deleted rows are overwritten | `TestDeletedLeavesNoTrace` |
| Log | The log names a customer | It has the route's pattern, not the address | `TestPanicAndLimits` |
| Supply chain | A dependency or an action is replaced | Pinned versions and commits, a seven-day delay for updates | The security job of the CI |

## Accepted risks

- A broken-in portal can still ask the cluster's name server, so data can leave slowly inside the names it asks for. Closing this needs a name server that filters, which Kubernetes policies cannot express.
- Deleted rows stay in the write-ahead log until SQLite moves it into the database. The revocation of a published record, when it is added, must do this at once.
- A backup keeps what was deleted after it was made. How long backups are kept is the installation's decision.
