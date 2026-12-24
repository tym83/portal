# Threat model

This model covers what the program has today: the public pages, the sign-in with a code, the internal listener, the store, the letters and the installation in Kubernetes. A change that adds a route, a kind of record or a connection adds its rows here.

- Last reviewed: 2026-12-24
- Next review: with the change that shows documents and takes questions

## What we protect

Guests of one organization must not see the data of another one, or anything the company has not published. A break-in at the portal must not lead into the CRM, into finance or into the cluster. The portal does not protect against an administrator of the cluster or of its volume.

The actors are a visitor without an account, a guest of an organization, an owner application (the CRM, finance) and the administrator who installs the portal. The assets are the published copies, the guests' addresses, the keys of the owner applications and the trust in the company's name.

```mermaid
flowchart LR
  visitor[Visitor's browser] -- HTTPS --> ingress[Ingress controller]
  ingress -- port 8080 --> portal[Portal, one face]
  crm[CRM] -- TLS and key, port 8443 --> portal
  finance[Finance] -- TLS and key, port 8443 --> portal
  portal -- STARTTLS, port 587 --> mail[Mail server]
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
| Visitor to portal | Guesses a code | Eight digits, ten minutes, one use, five tries that are counted before the comparison, one browser; the codes a network enters are limited | `TestCode`, `TestTriesAtOnce` in `internal/store` |
| Visitor to portal | Learns from the sign-in who the clients are | The answer for every address is the same and comes after the same work; the guest is looked for only when the letter is written | `TestSameAnswer`, `TestLetterAfterAnswer`, `TestSameTime`, `TestUninvited` |
| Visitor to portal | Learns who the clients are from how long a letter to their own address takes behind the ones they asked for | Letters go side by side, and a code holds its place for a full second whether or not there is somebody to write to | `TestWaitTellsNothing`, `TestSlowLetter`, `TestLettersAreBounded` in `internal/letters` |
| Visitor to portal | Uses up the codes of a guest to lock them out | Requests count for the pair of an address and a browser, for an address together with a network, and for a network, in the database; a browser the guest used before has a reserve of its own; a refused request leaves the code sent before as it was, and others in the network do not use up its tries | `TestStrangersCannotLockOut`, `TestNewGuestIsNotLockedOut`, `TestMailboxCap`, `TestNetworkKeepsTries`, `TestCountersAreCapped` |
| Visitor to portal | Floods a guest's mailbox from many networks | Sixty letters an hour for an address, whoever asks | `TestMailboxCap` |
| Visitor to portal | Hides behind many addresses | IPv6 addresses count as networks of /64; `X-Forwarded-For` is believed only from our own proxies; the chart refuses an installation that does not name them, since all visitors would then count as one | `TestNetwork`, `hack/check-chart.sh` |
| Visitor to portal | Puts a session into a guest's browser, or takes one from a copy of the database | A sign-in always makes a new session and ends the old one; the database has hashes of the cookies; the key of the codes never leaves the memory | `TestCookies`, `TestSessions`, `TestCodeIsSealed` |
| Guest to portal | Keeps reading after the access was closed or has expired | Every read checks the membership and its revocation; closing deletes the guest with the sessions | `TestClosedWithOpenTab`, `TestRevoke`, `TestInvariants` |
| Guest to portal | Asks for another organization by its key | The space comes from the guest's own membership; a foreign key and a missing one get the same 404 | `TestTwoOrganizations` goes through every route that names an organization |
| Portal to guest | Lets in somebody whose access was closed in the CRM while the two could not talk | Without a complete reconciliation in the last 15 minutes, and since the start of the program, nobody is let in | `TestOutOfDate`, `TestRestart`, `TestUnavailable` |
| Volume | A loss of power brings back an access whose closing was confirmed | Every commit is synced to the disk before the answer | `TestEveryCommitIsSynced`, `TestSuddenStop` |
| Application to portal | A delayed message or a restored copy opens an access again | A revocation keeps its version and is never lowered; a delivery applies only on top of the state it was made for; sessions are dropped when old data is opened | `TestReconcileRefusals`, `TestRevoke`, `TestRestart`, `TestInvariants` |
| Application to portal | One record that does not fit, such as a name with a line break somebody typed into a form, keeps the list of guests from being renewed, and after 15 minutes nobody gets in | The record is left out and named in the answer, the others are applied, and closings go first; the CRM makes every text fit before it sends it | `TestRefusedRecords`, `TestRefusalsOverHTTP`, `TestContract`, which reads what the CRM's program made of strange names |
| Application to portal | A field nobody approved reaches a guest | Records are read strictly; the structures equal `projections.yaml`; the browser gets no service field | `TestFieldLists`, `TestParse`, `TestGuest` |
| Letters | Somebody forwards a letter, or a mail scanner opens its links | A letter has no link but the portal's plain address; whoever opens it must sign in | `TestLinks` |
| Letters | A letter carries text a stranger wrote | It names our own company and employee only, not the guest or the guest's organization | `TestLinks` in `internal/letters` |
| Application to portal | Calls without a key or guesses it | Keys of 32 random bytes, compared in constant time at every request | `TestKeys`, `TestMatch` |
| Application to portal | A key stolen from one face is used on the other | The face is a part of the key, and each face has its own Secret | `TestKeys`, `TestOpenRefusals` |
| Application to portal | Finance's key lists the CRM's records or touches the guests | Each application has its own list of kinds on each face | `TestKinds`, `TestKeys`, `TestGuestsOverHTTP` |
| Application to portal | Somebody in the cluster listens to the portal or answers in its place | TLS 1.3 only; the application verifies the certificate; the policy admits only the named pods, and the port does not open without the keys and the certificate, whether the policy is enforced or not | `TestTLS`, `hack/check-chart.sh` |
| Portal to cluster | A broken-in portal reaches the CRM, finance or the Kubernetes API | The policy denies everything but the name server, mail and sign-in providers; the pod has no API token | `hack/check-network.sh` on an installation, `hack/check-chart.sh` |
| Volume | The volume of one face is attached to the other | The database names its face and the program refuses another one | `TestOpenRefusals` in `internal/store` |
| Volume | A revoked record stays readable in the file | Deleted rows are overwritten, and closing an access empties the write-ahead log before it answers | `TestDeletedLeavesNoTrace`, `TestRevoke` |
| Log | The log names a customer or shows a code | It has the route's pattern, not the address; no letter's address is logged, and of the mail server's answer only the code | `TestPanicAndLimits`, `TestLogNamesNobody`, `TestLogHasNoAnswer` |
| Supply chain | A dependency or an action is replaced | Pinned versions and commits, a seven-day delay for updates | The security job of the CI |

## Accepted risks

- On a cluster that does not enforce NetworkPolicy nothing keeps a broken-in portal from opening connections. The README makes `hack/check-network.sh` a required step of every installation.
- A broken-in portal can still ask the cluster's name server, so data can leave slowly inside the names it asks for. Closing this needs a name server that filters, which Kubernetes policies cannot express.
- A code can be coaxed out of a guest on a page that imitates the portal. The letter warns about it; a passkey, which a later version adds, closes this way.
- Somebody with at least five networks, a /64 of IPv6 being one, can use up the sixty letters an hour of an address. A guest in a browser that has neither a code nor an earlier sign-in must then ask again after the minute the portal names, and competes for that letter with the attacker. A code sent before still works, and the browsers the guest used before are not affected. Without this limit the same attacker could send a mailbox any number of letters.
- When the mail server takes more than six seconds for a letter, a flood of requests can fill the 48 places for letters under way. The wait behind them then depends on how many of the addresses are guests'.
- An address somebody typed is kept for ten minutes, a guest's or not, because the code belongs to it.
- A backup keeps what was deleted after it was made. How long backups are kept is the installation's decision.
