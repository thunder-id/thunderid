# Token Revocation Publishing Specification

- **Status:** Draft
- **Version:** 0.23
- **Related documents:** #6932 (the event bus, built outside audit), [RFC 8417 Security Event Token](https://www.rfc-editor.org/rfc/rfc8417), [RFC 8935 Push-Based SET Delivery](https://www.rfc-editor.org/rfc/rfc8935), [RFC 7009 Token Revocation](https://www.rfc-editor.org/rfc/rfc7009), [RFC 9068 JWT Access Tokens](https://www.rfc-editor.org/rfc/rfc9068)

## Summary

ThunderID records revocations in two deny lists in the runtime persistent database: `REVOKED_TOKEN` (one row per revoked `jti`) and `REVOCATION_CRITERIA` (one row per criterion, such as a token family, a subject or a scope on a resource server). Only components that read that database enforce them. A gateway or resource server that validates ThunderID access tokens locally checks only the signature and expiry, so a revoked token keeps working there until it expires.

This specification adds two things:

- **A token revocation event.** After the transaction that wrote a revocation commits, the revocation service publishes one `token.revocation` event on the in-process event bus, in a new `security` category. It carries every deny-list entry that call wrote and that a receiver can enforce.
- **Event dispatch.** A generic part of the event bus that sends selected events to HTTP receivers outside ThunderID. An operator configures **dispatchers** under `event_dispatch` in `deployment.yaml`. Each dispatcher sends one event to one receiver URL through an **adapter**, which builds the requests that kind of receiver expects. One adapter is compiled in: `set` sends the generic contract, a signed Security Event Token (SET) whose entries each name the token claim they match.

One decision governs the rest:

> Event dispatch knows nothing about revocation, and the revocation service knows nothing about receivers. The producer owns the event; an adapter owns the request body; event dispatch owns only the HTTP call.

Delivery is fire and forget: one attempt per request, no retry, nothing kept across a restart. ThunderID is an IAM product, not a messaging system; a receiver that must not miss events while it is down puts a broker or hub, such as Kafka or a WebSub hub, behind a dispatcher. The broker guarantees delivery only of what it accepts; an event lost before it reaches the broker is still lost. Only the data plane dispatches, because only the data plane issues and revokes tokens. There is no management API or UI; dispatchers are server configuration, off by default.

## Architecture

| Component | Responsibility |
|---|---|
| Revocation service (`internal/oauth/oauth2/revocation`) | Writes the deny lists, as today. After commit, builds the `token.revocation` payload from what it wrote and publishes it |
| Transaction commit hook (`internal/system/transaction`, `OnTransactionCommit`) | Runs a function only after the outer transaction commits; never after a rollback or a failed commit. Outside a transaction it runs at once |
| `security` category (`internal/system/eventbus/security`) | `CategorySecurity = "security"`, `EventTokenRevocation = "token.revocation"`, and the `TokenRevocation` payload |
| Event bus (`internal/system/eventbus`) | Built in the composition root, independent of audit. Fans events out by category; one queue (1,024) and one worker per subscription; drops and warns when a queue is full |
| Event dispatch (`internal/system/eventbus/dispatch`) | Validates `event_dispatch` at startup, builds one renderer per dispatcher, registers one bus subscription per dispatcher, and makes the HTTP calls with the dispatcher's credentials |
| Adapter `set` (`dispatch/set`) | Renders `token.revocation` as one or more signed SETs |

Ownership boundaries:

- The revocation service takes no dependency on event dispatch, adapters or HTTP. Publishing never fails or delays a revocation.
- Event dispatch takes no dependency on any payload. Adapters import `dispatch` and the payload packages they render; `dispatch` imports neither. The composition root imports all of them.
- A dispatcher is a bus subscriber beside the audit sink, not a layer above it. Event dispatch starts no goroutines of its own.

```
writers (revoke endpoint, refresh and code replay, session sign-out, user, app, role and group changes)
   │
   ▼
revocation service ── writes REVOKED_TOKEN, REVOCATION_CRITERIA in the caller's transaction
   │ after commit: TryPublish(NewEvent("token.revocation").With(security.TokenRevocation{...}))
   ▼
event bus ── category "security" ──────────────────────────────┐ category "audit"
   │ one subscription per dispatcher: own queue and worker      ▼
   ▼                                                        audit sink
dispatcher "gw-a"                 dispatcher "gw-b"
 skip other events                 skip other events
 renderer(set).Build               renderer(set).Build
 send each request once            send each request once
   │ HTTPS + credentials             │ HTTPS + credentials
   ▼                                 ▼
gateway A                         gateway B
```

Existing seams, used without changing their contracts:

| Seam | Use |
|---|---|
| Revocation service `RevokeToken`, `RevokeRefreshToken`, `RevokeTokenFamily`, `RevokeCriteriaBatch` | The only writers of the deny lists. Publishing here covers every writer: the revoke endpoint, refresh and code replay, session sign-out, and the admin flows |
| `outboundauth` and `httpauth` (`internal/system/outboundauth`) | Dispatcher credentials (`none`, `basic`, `bearer`, `api_key`), URL checks (`ParseEndpointURL`, `IsLoopbackHost`) and credential transport, as HTTP connections and notification senders use them |
| Shared HTTP client (`internal/system/http`) | `NewHTTPClientWithoutRedirects`, or `NewHTTPClientWithRootCAs` when a dispatcher sets a CA file |
| JWT service | `GenerateSecurityEventToken` signs the SET with the token signing key |
| Configuration loader (`config/config.go`) | Substitutes `{{.ENV_VAR}}` and `file://path` across `deployment.yaml`, so dispatcher secrets need no new mechanism |

## Detailed design

### What is revoked

The deny-list semantics are unchanged. Each row is **terminal** or **boundary**, from `revocation.IsBoundaryReason`, the same classification the deny-list query and the resource server cache use:

| Effect | Meaning |
|---|---|
| Terminal | Every matching token is rejected until the row expires |
| Boundary | A matching token is rejected only when its `iat` is at or before the cutoff (`REVOKED_AT`). A token without `iat` is rejected (`revocationcache/cache.go`, `revocation/store_constants.go`) |

Writers and what they revoke:

| Deny-list entry | Written by | Effect |
|---|---|---|
| Access token `jti` | RFC 7009 revoke endpoint | Terminal |
| Refresh token `jti` | Refresh token rotation; the revoke endpoint when given a refresh token | Terminal. Not published |
| `token_family` (`tfid`) | Revoke endpoint cascade, refresh token replay, authorization code replay, session sign-out and application detach | Terminal |
| `subject` | User or agent deleted, identity suspended, credential updated | Boundary |
| `app.key` (client id) | Application deleted, secret regenerated, application or agent suspended (boundary); agents of a deleted owner (terminal) | Either |
| `entity.scope`, `entity.scope.subtree` | Role assignment removed, role deleted, role permission removed, group deleted, group membership removed | Boundary |
| `scope` | Permission deleted, for every principal | Boundary |
| `subject.ou`, `app.key.ou` | An entity, such as an application, unshared from organization units: its subject and its OAuth client within each unit it left | Boundary |
| `entity.scope.ou`, `entity.scope.subtree.ou` | A role unshared from an organization unit, or a role mandated in a unit dropped: what the role granted each holder within that unit | Boundary |

Bounded admin changes write their criteria twice: once before the change and again after it with a later cutoff. Both writes are published. Every row expires (`EXPIRY_TIME`); after that it no longer matters.

Defined in the model but not enforced by ThunderID: `app.id`, `ou.id`, `role.id`, `group.id`, `consent.id`, `credential.version`. They are never published. Nothing is published while `oauth.token_revocation.enabled` is `false`: the rows are still written, but OAuth does not enforce them, and a receiver must not reject a token ThunderID accepts.

Organization unit criteria revoke within one organization unit, matched against the unit a token states it was issued in (its `ouId` claim); a token that states no unit is not affected by them. A user, application or agent unshared from a unit writes `subject.ou` and `app.key.ou` for each unit it loses (boundary). A role unshared from a unit, or a mandated role dropped, writes `entity.scope.ou` and `entity.scope.subtree.ou`. All four are published as their plain kind with the unit in `OUID`.

### The token revocation event

Name `token.revocation`, category `security`. One event per revocation call, whatever the writer, so the event does not say why tokens were revoked. The payload is a value type with exported fields, so a later durable queue can store it.

```go
type TokenRevocation struct {
	TransactionID string // one per revocation call
	Entries       []RevocationEntry
}

type RevocationEntry struct {
	Kind           EntryKind // token, token_family, subject, client, subject_scope, subject_scope_subtree, scope
	JTI            string
	TokenFamily    string    // the tfid claim
	Subject        string    // the sub claim, where known
	ClientID       string    // the client_id claim, where known
	Audience       string    // scope kinds
	Scope          string    // scope kinds; the subtree root for subject_scope_subtree
	ScopeDelimiter string    // subject_scope_subtree
	OUID           string    // when set, only tokens whose ouId claim is this unit
	Cutoff         time.Time // zero: every matching token; set: only tokens with iat at or before it
	ExpiresAt      time.Time // when a receiver may forget the entry
}
```

| Deny-list entry | Kind | Fields |
|---|---|---|
| Access token `jti` | `token` | `JTI`, `ClientID` and `Subject` from the token |
| `token_family` | `token_family` | `TokenFamily`; `Subject` and `ClientID` when the caller passes them |
| `subject` | `subject` | `Subject` |
| `app.key` | `client` | `ClientID` |
| `entity.scope` | `subject_scope` | `Subject`, `Audience`, `Scope` |
| `entity.scope.subtree` | `subject_scope_subtree` | `Subject`, `Audience`, `Scope` (the subtree root), `ScopeDelimiter` |
| `scope` | `scope` | `Audience`, `Scope` |
| `subject.ou` | `subject` | `Subject`, `OUID` |
| `app.key.ou` | `client` | `ClientID`, `OUID` |
| `entity.scope.ou` | `subject_scope` | `Subject`, `Audience`, `Scope`, `OUID` |
| `entity.scope.subtree.ou` | `subject_scope_subtree` | `Subject`, `Audience`, `Scope`, `ScopeDelimiter`, `OUID` |

Rules for the producer:

- **After commit only.** The service registers the publish with `OnTransactionCommit`. A revocation written inside a transaction that rolls back, or whose commit fails, is never announced. Outside a transaction it publishes at once.
- **Only enforced entries.** Access token `jti`s and the ten enforced criterion types above. A refresh token `jti` is never published, whether it was written by rotation or by the revoke endpoint; the refresh token's family entry carries its effect. A call with nothing to publish publishes no event.
- **No repeats.** `InsertRevokedToken` reports whether it wrote the `jti`. Revoking a token already on the deny list announces neither the token nor a family already revoked, so a client cannot fill the dispatchers' queues by revoking one token over and over. `RevokeTokenFamily` applies the same rule to a family: a replayed refresh token or authorization code reaches it on every attempt, so it reads whether the family is already revoked and, if so, writes it again without announcing it. On the revocation endpoint the family is still announced when nothing revoked the family before: refresh rotation puts the old refresh token's `jti` on the deny list without announcing anything, and a later revocation of that token is the one that revokes the family. Before writing the family, `RevokeToken` reads whether it is already revoked; a failed read counts as not revoked, since a repeated entry is harmless to receivers.
- **Refresh tokens by their claim.** A token is a refresh token when it carries `access_token_sub`, as token validation recognises it. Its `jti` is not announced, and its family entry carries that user as the subject.
- **Clear parts, not digests.** A scope or organization unit criterion is stored as a one-way digest, so its entry cannot be built from the row. The writer hands the parts over with the write: the change plan keeps the subject, client id, audience, scope, subtree delimiter and organization unit behind each such criterion, keyed by the criterion value (`revocationPlan.Claims`), and passes them as `CriteriaRevocation.Claims`. They are never part of the criterion's identity, and the deny list and enforcement never read them. A criterion written without them is enforced but not published, and the batch logs a warning naming its types, since a writer that leaves them out is a bug.
- **Subject and client where known.** `RevokeToken` takes both from the token. Other `RevokeTokenFamily` callers leave them empty.
- **As written.** Entries are announced as the call wrote them, not as the merged stored row. Receivers merge (see the `set` contract).
- **Never blocks.** Publishing uses `TryPublish`: a full queue or a stopped bus drops the event and logs it; the revocation succeeds.
- **Outlives the request.** The commit hook can run after the request has ended, so the publish keeps the request's context values but not its cancellation (`context.WithoutCancel`).

### Event dispatch

A **dispatcher** is one configured entry: one event, one adapter, one receiver URL, its credentials and the adapter's settings. Several dispatchers can name the same event. An **adapter** is stateless code compiled into the server that turns one event into the HTTP requests one kind of receiver expects. At startup it builds a **renderer** per dispatcher, holding that dispatcher's parsed settings.

```go
type AdapterInterface interface {
	Name() string                                  // the dispatcher's adapter value, for example "set"
	Events() map[string]eventbus.Category          // the events it can render, each with its category
	CreateRenderer(receiver Receiver, settings map[string]interface{}) (RendererInterface, error)
}

// Receiver is what an adapter may know about the receiver a renderer builds for.
type Receiver struct {
	DispatcherID string
	URL          string // the set adapter puts it in the SET's aud
}

type RendererInterface interface {
	// Zero requests: nothing in this event for the receiver. Many: the adapter split it.
	Build(ctx context.Context, env eventbus.Envelope, payload eventbus.Payload) ([]Request, error)
}

type Request struct { // POSTed to the dispatcher's URL; credentials are added by the dispatcher
	ContentType string
	Body        []byte
	Key         string // names the request in logs, for example "<envelope id>/2"; never user data
}
```

An adapter type-switches on the payload types of its events and returns an error for anything else. Each adapter lives in its own sub-package of `dispatch` (`set`) with an `Initialize` that returns a `dispatch.AdapterInterface`. Adapters import `dispatch` and the payload packages they render; `dispatch` imports neither.

**Wiring.** In `cmd/server`, `initEventBus` builds the bus and returns its registry to the composition root only, so only it decides who receives events. `registerServices` builds the revocation service with the bus, then calls:

```go
err = dispatch.Initialize(runtime.Config.EventDispatch, busRegistry, httpservice.Initialize(true),
	set.Initialize(jwtService, runtime.Config.EventDispatch.TokenRevocationEventType,
		runtime.Config.JWT.Issuer))
```

A returned error stops startup. `httpservice.Initialize(true)` is the outbound client factory each dispatcher's HTTP client comes from; `true` lets it reach private addresses, since receivers usually sit on private networks.

**Startup.** `dispatch.Initialize` runs on the data plane server after the JWT service exists and before the HTTP server starts. It validates the whole configuration first (see Configuration). Then, for each dispatcher, it registers one bus subscription in the category the adapter's `Events()` gives for the dispatcher's event, with the stable id `dispatch.<dispatcher id>`.

**Isolation.** Each subscription has its own queue of 1,024 events and its own worker. A slow or failing receiver delays only its own dispatcher. A full queue drops that dispatcher's events, and the bus warns once per episode.

**Runtime.** For each event the bus delivers to a dispatcher:

1. Skip it unless the event name is the dispatcher's event. The bus delivers the whole category, so this is deny by default.
2. Call `renderer.Build`. An error is returned to the bus, which logs it with the subscriber id and event id.
3. For each request, in order: build an HTTP POST to the dispatcher URL with the adapter's content type and body; add credentials with the dispatcher's authenticator; send it once; read at most 4 KB of the response and discard it. Any 2xx is delivered. Any other status or a redirect is failed but answered: log it and continue with the next request. A timeout, a network error, or a request that could not be built or authenticated got no answer: log it, log how many of the event's requests are skipped, and stop the event. A receiver that is down then costs one timeout per event, not one per request.
4. Return nil. Request failures are logged, not returned to the bus.

**HTTP client.** One per dispatcher, with the configured timeout, redirects refused, and the dispatcher's CA pool when `tls.ca_file` is set. There is no private address guard: URLs are operator configuration, and gateways usually sit on private networks.

**Logging.** Logger component `EventDispatch`.

| When | Level | Fields |
|---|---|---|
| Startup, per dispatcher | Debug | Dispatcher id, event, adapter |
| Request delivered | Debug | Dispatcher id, event id, request key, status, duration |
| Request failed | Warn | Dispatcher id, event id, request key, status or error, duration |
| Entries the adapter cannot express, skipped | Debug | Dispatcher id, event id, how many (one line per event) |

Bodies, headers, credentials, user ids and client ids are never logged.

**Shutdown.** Nothing to stop. The bus stops after the HTTP server: it lets queues drain for up to 5 seconds, then cancels the context, which aborts a request in progress. Events still queued are dropped.

**Control plane.** The control plane server and the embedded engine never call `dispatch.Initialize`. The control plane issues no tokens, so it has no revocations to send.

### Adapter `set`: the generic contract

The contract for any receiver that is written for it, such as a gateway plugin or a small decision service. One POST per request:

```
POST <dispatcher url>
Content-Type: application/secevent+jwt
<credential header from the dispatcher authentication>

<signed SET>
```

The SET is a JWS with header `typ: secevent+jwt`, signed by the JWT service with the token signing key, so a receiver verifies it with the JWKS it already uses for access tokens. ThunderID refuses it as an access token, since access token validation requires `typ: at+jwt`.

```json
{
  "iss": "https://idp.example.com",
  "aud": "https://gw-a.example.com/revocations",
  "iat": 1793754000,
  "jti": "0193f1d2-7c4e-7a10-9a55-3b1f0e2d4c6a",
  "txn": "0193f1d2-7b20-7d31-8f0e-6a2c5d9e1b77",
  "events": {
    "urn:thunderid:secevent:token-revocation:v1": {
      "revoked": [
        {"format": "jwt_id", "iss": "https://idp.example.com", "jti": "6f1c...",
         "expires_at": 1793757600},
        {"format": "token_family", "iss": "https://idp.example.com", "tfid": "0193f1c0-...",
         "expires_at": 1793836830},
        {"format": "subject", "iss": "https://idp.example.com", "sub": "0193f0aa-...",
         "revoked_at": 1793754000, "expires_at": 1793840430},
        {"format": "client_id", "iss": "https://idp.example.com", "client_id": "orders-app",
         "revoked_at": 1793754000, "expires_at": 1793840430},
        {"format": "client_id", "iss": "https://idp.example.com", "client_id": "orders-app",
         "ou_id": "0193e9b4-...", "revoked_at": 1793754000, "expires_at": 1793840430},
        {"format": "subject_scope", "iss": "https://idp.example.com", "sub": "0193f0aa-...",
         "aud": "https://orders.example.com", "scope": "write",
         "revoked_at": 1793754000, "expires_at": 1793840430},
        {"format": "subject_scope_tree", "iss": "https://idp.example.com", "sub": "0193f0aa-...",
         "aud": "https://orders.example.com", "scope": "orders", "scope_delimiter": ":",
         "revoked_at": 1793754000, "expires_at": 1793840430},
        {"format": "scope", "iss": "https://idp.example.com", "aud": "https://orders.example.com",
         "scope": "orders:delete", "revoked_at": 1793754000, "expires_at": 1793840430}
      ]
    }
  }
}
```

| Claim or field | Rule |
|---|---|
| `iss` | The issuer identifier from the JWT configuration |
| `aud` | The dispatcher URL, so a receiver can reject an event meant for another receiver |
| `iat`, `jti` | Set by the JWT service; a new `jti` per request. No `exp` or `nbf`: a SET states that something happened (RFC 8417 section 2.2) |
| `txn` | The payload's `TransactionID`. The same in every request split from one revocation call |
| Event type | `event_dispatch.token_revocation_event_type`, default `urn:thunderid:secevent:token-revocation:v1`. The URI carries the contract version; there is no separate version field. Receivers match on it, so every deployment that feeds a receiver must use the same value |
| `events` | Exactly one key, the event type |
| `revoked[].format` | Names the token claims the entry matches. See the mapping below |
| `revoked[].iss` | The issuer of the revoked tokens, the same as the SET's `iss` |
| `revoked[].jti`, `tfid`, `sub`, `client_id`, `aud`, `scope`, `scope_delimiter` | The values of the claims the format names, as in the mapping below; the others are absent |
| `revoked[].revoked_at` | Present only for a boundary entry. Epoch seconds, rounded down |
| `revoked[].ou_id` | Present when the revocation is limited to one organization unit, on any format: the entry then matches only tokens whose `ouId` claim is that unit. Absent, the entry matches in every unit |
| `revoked[].expires_at` | Epoch seconds. The receiver may forget the entry after this time |

Entry mapping:

| Kind | `format` | Fields | Matches a token whose |
|---|---|---|---|
| `token` | `jwt_id` | `jti` | `jti` equals it |
| `token_family` | `token_family` | `tfid` | `tfid` equals it |
| `subject` | `subject` | `sub` | `sub` equals it |
| `client` | `client_id` | `client_id` | `client_id` equals it |
| `subject_scope` | `subject_scope` | `sub`, `aud`, `scope` | `sub` equals it, `aud` contains `aud`, and `scope` contains `scope` |
| `subject_scope_subtree` | `subject_scope_tree` | `sub`, `aud`, `scope`, `scope_delimiter` | `sub` equals it, `aud` contains `aud`, and `scope` contains `scope` or a scope starting with `scope` followed by `scope_delimiter` |
| `scope` | `scope` | `aud`, `scope` | `aud` contains `aud` and `scope` contains `scope`, whatever its subject |

The scope formats match a token as ThunderID's own enforcement does: a token carrying a revoked scope for its subject and audience is rejected whole, not stripped of the scope. A token's `aud` may be a string or a list, and its `scope` is space separated. An entry missing a field its format needs is left out.

**Receiver rule** (also in the user documentation, under Event Dispatch Configuration):

1. Apply an entry only to tokens whose `iss` equals the entry's `iss`, and only when the entry's `iss` equals the `iss` of the verified SET that carried it, so a receiver trusting several issuers never lets one revoke another's tokens.
2. Reject a token when, for some entry, the token matches the entry's format as in the mapping above, the entry has no `ou_id` or the token's `ouId` claim equals it (a token without `ouId` does not match an entry with one), and the entry has no `revoked_at` or the token's `iat` is at or before `revoked_at`.
3. A token without `iat` matches an entry with a `revoked_at`.
4. Forget an entry after `expires_at`.
5. Entries with the same `format`, `iss`, field values and `ou_id` merge: terminal (no `revoked_at`) wins over boundary, the later `revoked_at` wins, the later `expires_at` wins. This is the deny-list upsert rule, so duplicate and out-of-order delivery give the same result.
6. Ignore an entry whose `format` is unknown, so formats can be added without a new event type.

The cutoff rule is `iat <= revoked_at`, ThunderID's own rule. Token `iat` is in whole seconds, so rounding the cutoff down to whole seconds keeps it exact, while a strict `<` on a rounded cutoff would let a token issued earlier in the same second pass. A sign-in in the same second as the change is also rejected; this is intended, since bounded changes write a second cutoff after commit.

`revoked_at` can be later than the SET's `iat`, by up to `jwt.leeway`. Suspending a user or agent sets its cutoff to the time of the change plus the leeway, so a token minted while the suspension is being applied is rejected too. A receiver uses `revoked_at` as sent: rejecting or clamping a cutoff in the future would let those tokens through. One bounded change can also send the same entry twice, once before the change and once after it with a later cutoff (see What is revoked); within the same second the two entries are identical, and rule 5 merges them.

**Settings.**

| Setting | Default | Rule |
|---|---|---|
| `chunk_size` | 1000 | Entries per SET, 1 to 1,000. A larger event is split into several requests, in order, each its own SET with the same `txn` |

The success response is any 2xx (RFC 8935 uses 202). An RFC 8935 error body is not parsed; the request is logged as failed.

### Configuration

Deployment-level settings in `deployment.yaml`, with defaults in `default.json`, the Helm chart and the configuration documentation. There are no organization-level settings.

```yaml
event_dispatch:
  enabled: false
  request_timeout: 10
  token_revocation_event_type: urn:thunderid:secevent:token-revocation:v1
  dispatchers:
    - id: gw-a
      event: token.revocation
      adapter: set
      url: https://gw-a.example.com/revocations
      authentication:
        type: api_key
        properties:
          X-Revocation-Key: "{{.GW_A_KEY}}"
      tls:
        ca_file: config/certs/gw-a-ca.pem
      settings: {}
```

| Key | Default | Rule |
|---|---|---|
| `event_dispatch.enabled` | false | Global switch. Off: nothing is validated or registered |
| `event_dispatch.request_timeout` | 10 | Seconds per request, 1 to 30 |
| `event_dispatch.token_revocation_event_type` | `urn:thunderid:secevent:token-revocation:v1` | The event type URI in the SETs of the `set` adapter. An absolute URI |
| `dispatchers[].id` | | Required, unique, lowercase letters, digits, `-` and `_`, at most 64 characters |
| `dispatchers[].event` | | Required, exactly one event the adapter can render |
| `dispatchers[].adapter` | | Required: `set` |
| `dispatchers[].url` | | Required, absolute. `https`, or `http` only to a loopback host |
| `dispatchers[].authentication` | `none` | Optional `{type, properties}`: `none`, `basic`, `bearer` or `api_key` |
| `dispatchers[].tls.ca_file` | | Optional PEM file of CA certificates the receiver's certificate must chain to |
| `dispatchers[].settings` | `{}` | The adapter's own settings. Unknown keys are refused |

Any value can be `{{.ENV_VAR}}` or `file://path`, so credentials need not sit in the file.

Startup validation runs before anything is registered. Any failure returns an error and the server does not start, because a silently missing dispatcher would quietly stop revocations reaching a receiver.

| Check | Fails when |
|---|---|
| `request_timeout` | Outside 1 to 30 |
| `id` | Missing, repeated, or not matching the pattern |
| `adapter` | Not a registered adapter |
| Adapters | Two registered adapters share a name |
| `event` | Not in the adapter's `Events()` |
| `url` | Not absolute, or `http` to a host that is not loopback (`httpauth.ParseEndpointURL`, `httpauth.IsLoopbackHost`) |
| `authentication` | Refused by `httpauth.New` |
| `tls.ca_file` | Unreadable, or holds no PEM certificate |
| `settings` | Refused by the adapter's `CreateRenderer`, for example `chunk_size` out of range |
| `token_revocation_event_type` | Not an absolute URI, when a `set` dispatcher is configured (checked by its `CreateRenderer`) |

### Extending

| To | Change | Event dispatch core |
|---|---|---|
| Send a new event | Its name and payload in its category package; publish it; a case in each adapter that renders it, listed in `Events()` | Unchanged |
| Support a new kind of receiver | A new adapter sub-package with `Initialize`, added to the adapter list at the composition root | Unchanged |
| Point a receiver at ThunderID | A dispatcher in `deployment.yaml` | Unchanged |

### Design decisions

| Decision | Alternatives not taken |
|---|---|
| Adapters declare their events with categories (`Events()`); this is the only place event names meet categories in event dispatch | A separate event catalogue passed at the composition root |
| An adapter builds a renderer per dispatcher from its settings at startup, so a bad setting stops startup | Settings parsed on every `Build` |
| Adapters live in sub-packages of `dispatch`, one per adapter, each with `Initialize` | One package holding every adapter |
| Request failures are logged, not returned to the bus; a `Build` error is returned | Returning every failure to the bus |
| An optional `tls.ca_file` per dispatcher, since a receiver on a private network often serves a certificate from a private authority | The system trust store only |
| Entries are announced as written, with the merge rule in the contract | Announcing the merged stored row |
| A `set` entry names its claim with `format` and carries `iss`, so one receiver can hold entries of several issuers and new formats can be added | A `match` object of claims, all of which must match |
| Scope entries are sent in their own formats (`subject_scope`, `subject_scope_tree`, `scope`), matching exactly what ThunderID rejects | Not sending them, so a gateway keeps accepting the tokens until they expire; widening them to `{sub, aud}` and `{aud}` |
| `ou_id` is an optional field on every format that narrows the entry to one unit, sent only when the revocation is limited to one | Separate unit formats (`subject_in_ou`, `client_id_in_ou`); a unit sent as information only, which a receiver could mistake for a match condition |
| One global `enabled` switch, off by default | No switch |
| The first unanswered request ends the event, so a receiver that is down costs one timeout per event and a large event cannot hold the queue for minutes | Sending every request regardless; a deadline per event; a circuit breaker across events |
| Delivery is fire and forget. A receiver that needs guaranteed delivery puts a broker or hub behind a dispatcher | Retries, durable delivery and replay in ThunderID |
| Tokens stay standard (RFC 9068). ThunderID adds no claim so that a gateway can apply a revocation; a gateway's gap is closed on the gateway side | Gateway-specific claims in access tokens |

### Known gaps

- **Lost events.** An event is lost if the server stops with it queued, the dispatcher's queue is full, or its one attempt fails. Nothing replays it, and a receiver that starts or restarts gets only later events. Revoking the same token again does not repair it either, since what the first call wrote is already on the deny list and is not announced again. The gateway keeps accepting those tokens until they expire. Catch-up through a signed snapshot of active entries is future work. Guaranteed delivery is not planned in ThunderID: a receiver that needs it consumes from a broker or hub placed behind a dispatcher, which covers the receiver being down but not an event lost before it reaches the broker.
- **A client can fill a queue with fresh tokens.** The no-repeats rule stops replays of one token, not a confidential client that keeps issuing itself new tokens and revoking them: each is a new `jti` and a new event. While a receiver is slow or down, such a loop can fill that dispatcher's queue, and an administrator's revocation made then is dropped and, since it is already on the deny list, never sent again. Limit the rate of the token and revocation endpoints at the edge; giving administrative revocations their own queue is later work.
- **Replicas behind one URL.** One request reaches one receiver replica. A receiver running as several replicas needs one dispatcher each, or its own fan-out.
- **Accepted is not applied.** A 2xx says the receiver accepted the request, not that it enforces it.
- **Actors are not named.** A token from token exchange names an acting agent only in `act.sub`, while `sub` and `client_id` name the user and the exchanging client. Suspending or deleting that agent publishes `subject` and `client_id` entries for the agent, which match no such token, and no format names an actor. ThunderID's own deny-list check has the same gap, since it builds criteria from `sub`, `client_id`, `tfid`, scopes and `ouId`, never from `act`; the receiver rule mirrors it.

### Out of scope

Moved out of this specification, or not planned:

| Item | Status |
|---|---|
| The webhook management resource: REST API, Console pages, store modes, declarative files, export and import, deployment from the control plane to data planes, webhooks provisioned with a data plane (v0.6 R1 and R6) | Removed. A management API for dispatchers is a later specification |
| Retries with backoff, RFC 8935 error classification, durable delivery, replay (v0.6 AC4.2, AC4.3) | Not planned. Delivery is fire and forget; a receiver that needs guaranteed delivery uses a broker or hub behind a dispatcher |
| Private address guard for receiver URLs (v0.6 AC4.5) | Dropped. URLs are operator configuration; HTTPS is required instead |
| A receiver for the control plane | Not built here. A receiver implements the `set` contract |
| Filtering a dispatcher by organization unit | Open question 2 |
| Provisioning dispatchers for cloud data planes, possibly one receiver endpoint shared by several products | Later |
| Catch-up snapshot of active entries | Next |
| Further adapters (KrakenD Enterprise, WSO2 APK, NGINX Plus, HAProxy) and a decision service for `ext_authz` and `forwardAuth` gateways | Later |
| An adapter for classic WSO2 API Manager (`wso2-apim`, sending its own notify requests to the traffic manager) | Later, in its own change |
| CAEP, RISC, Shared Signals Framework streams, RFC 8936 poll delivery, Token Status List | Not now. No receiver on the gateway path consumes them |
| Templates, plugins, transports other than HTTP, wildcard or expression filters | Not planned |

## Requirements

### R1. Publish after commit

**Requirement:** The revocation service publishes one `token.revocation` event per revocation call, only after the write is durable, and publishing never affects the revocation.

**Acceptance criteria:**

- **AC1.1:** Given a revocation written inside a transaction, when the transaction commits, then exactly one `token.revocation` event is published in category `security`.
- **AC1.2:** Given a revocation written inside a transaction, when the transaction rolls back or its commit fails, then no event is published.
- **AC1.3:** Given a revocation written outside a transaction, when the write succeeds, then the event is published at once.
- **AC1.4:** Given every receiver is unreachable or every dispatcher queue is full, when a revocation is recorded, then the revocation succeeds and its response time is not affected.

### R2. Event content

**Requirement:** The event carries every entry the call wrote that ThunderID enforces, with the claim values a receiver needs, and nothing else.

**Acceptance criteria:**

- **AC2.1:** Given token family revocation is on, when an access token is revoked through the revocation endpoint, then the event has a `token` entry with its `jti`, client id and subject, and a `token_family` entry, with no cutoff.
- **AC2.2:** Given a refresh token, when it is rotated or revoked through the revocation endpoint, then no entry carries its `jti`.
- **AC2.3:** Given a role is removed from a user, when the change completes, then two events are published with the same `subject_scope` and `subject_scope_subtree` entries, each carrying the subject, audience and scope in clear, and the second with a later cutoff.
- **AC2.4:** Given a criterion with a boundary reason, when it is published, then its entry has a cutoff equal to `REVOKED_AT`; given a terminal reason, then it has no cutoff. No entry carries the internal reason.
- **AC2.5:** Given a call that writes only entries that are not published, when it commits, then no event is published.
- **AC2.6:** Given a user, application or agent unshared from an organization unit, when the change completes, then the events carry a `subject` entry for it, and a `client` entry when it has an OAuth client, each with that unit in `OUID` and a cutoff, and no entry for a unit it keeps. Given a role unshared from a unit, then its holders' `subject_scope` and `subject_scope_subtree` entries carry that unit.
- **AC2.7:** Given a token whose `jti` is already on the deny list, when it is revoked through the revocation endpoint, then its family is announced if the family was not revoked before, and nothing is announced if it was.
- **AC2.8:** Given a token family already on the deny list, when a replayed refresh token or authorization code revokes it again, then no event is published.

### R3. Dispatchers

**Requirement:** Each configured dispatcher receives its one event on its own bus subscription, isolated from every other dispatcher.

**Acceptance criteria:**

- **AC3.1:** Given two dispatchers, when the server starts, then the bus has two subscriptions in the `security` category with ids `dispatch.<id>`.
- **AC3.2:** Given two dispatchers for `token.revocation` with different adapters, when a revocation is published, then each sends its own requests to its own URL.
- **AC3.3:** Given one receiver that never answers until the timeout, when revocations are published, then the other dispatcher's requests are sent without waiting for it.
- **AC3.4:** Given another event in the `security` category, when it is published, then a `token.revocation` dispatcher sends nothing.

### R4. Configuration and startup validation

**Requirement:** Event dispatch is off by default, and an invalid configuration stops the server.

**Acceptance criteria:**

- **AC4.1:** Given the default configuration, when the server starts, then no dispatcher is registered and no request is ever sent.
- **AC4.2:** Given `enabled: true` and a dispatcher with a repeated id, an unknown adapter, an event the adapter cannot render, a `request_timeout` outside 1 to 30, invalid authentication, an unreadable CA file or invalid adapter settings, when the server starts, then startup fails with an error and no dispatcher is registered.
- **AC4.3:** Given a dispatcher URL with `http` to a host that is not loopback, when the server starts, then startup fails; with `http://localhost` or `http://127.0.0.1`, it succeeds.
- **AC4.4:** Given a dispatcher credential written as `{{.ENV_VAR}}` or `file://path`, when the server starts, then the dispatcher uses the substituted value.

### R5. Delivery

**Requirement:** Each request is authenticated, sent once, bounded in time, and logged without its content.

**Acceptance criteria:**

- **AC5.1:** Given a dispatcher with `api_key`, `basic` or `bearer` authentication, when a request is sent, then it carries the configured credential.
- **AC5.2:** Given the receiver returns 503, when a request is sent, then it is attempted once, logged at warn as failed, and the next request of the event is still sent.
- **AC5.3:** Given the receiver responds with a redirect, when a request is sent, then the redirect is not followed and the request is logged as failed.
- **AC5.4:** Given a receiver with a certificate from a private CA, when the dispatcher sets `tls.ca_file` to that CA, then the request succeeds; without it, it fails.
- **AC5.5:** Given any request, delivered or failed, when it is logged, then the log holds the dispatcher id, event id, request key, outcome and duration, and no body, header, credential, user id or client id.
- **AC5.6:** Given an event with several requests and a receiver that times out or is unreachable, when the first request is sent, then it is attempted once, logged at warn as failed, the rest of that event's requests are skipped with one warn that counts them, and the next event is sent as usual.

### R6. Adapter `set`

**Requirement:** The `set` adapter sends a signed SET that any receiver can verify and apply with the documented rule.

**Acceptance criteria:**

- **AC6.1:** Given a request from the `set` adapter, when a receiver verifies it with the issuer's JWKS, then the signature is valid, `typ` is `secevent+jwt`, `iss` is the issuer, `aud` is the dispatcher URL, `txn` is the revocation call's id, and `events` has the one event type key.
- **AC6.2:** Given an event with `token`, `token_family`, `subject` and `client` entries, when it is rendered, then each is sent with `format` `jwt_id`, `token_family`, `subject` and `client_id`, the issuer as `iss`, and its one claim value; given `subject_scope`, `subject_scope_subtree` and `scope` entries, then they are sent as `subject_scope`, `subject_scope_tree` and `scope` with `sub`, `aud`, `scope` and `scope_delimiter` as the format needs; given any entry with an `OUID`, then it carries `ou_id`, and otherwise no `ou_id`.
- **AC6.3:** Given a boundary entry whose cutoff has a fraction of a second, when it is rendered, then `revoked_at` is the whole second at or before it; given a terminal entry, then it has no `revoked_at`.
- **AC6.4:** Given an event with 2,500 entries and the default `chunk_size`, when it is rendered, then three SETs are sent in order, with 1,000, 1,000 and 500 entries, different `jti`s and the same `txn`.
- **AC6.5:** Given a reference receiver that applies the receiver rule, when it applies the entries of an event, then it rejects exactly the access tokens ThunderID's resource server cache rejects for every entry kind, with and without a unit.
- **AC6.6:** Given the same SET twice, or two SETs with entries of the same `format`, `iss` and value in either order, when the receiver merges them, then the result is the same as one in-order delivery.
- **AC6.7:** Given a SET, when it is presented to a ThunderID API as a bearer token, then it is rejected.

### R7. Control plane

**Requirement:** Only the data plane dispatches.

**Acceptance criteria:**

- **AC7.1:** Given the control plane server with `event_dispatch` configured, when it starts, then no dispatcher subscription is registered and no request is sent.

## Open questions

1. **Event type URI.** Kept as `urn:thunderid:secevent:token-revocation:v1` for now, configurable with `event_dispatch.token_revocation_event_type`. `thunderid` is not a registered URN namespace (RFC 8141), so the name may still change to an `https` or `tag:` URI.
2. **Organization unit filter.** Whether a dispatcher can be limited to revocations of one organization unit, for a multi-tenant data plane. Proposed: later.
3. **Mapped subjects.** Later. An application can map the `sub` claim to another attribute (`SubjectAttribute`). `subject` and subject scope entries carry the entity id, so for such an application they match no token at a receiver, and they show the receiver the entity id the mapping keeps off its tokens. ThunderID's own enforcement has the same gap today: the token validator compares the token's `sub` with the entity id row. Token and token family entries are unaffected, since they match on `jti` and `tfid`. To decide: publish the mapped `sub` per application, or leave such applications out of `sub` entries.
4. **Batching.** Whether `chunk_size` and its limit of 1,000 entries per SET suit the receivers, or a SET should carry one entry, or the limit should be in bytes. With scope entries sent, a role change reaches every holder and scope, up to `oauth.revocation.criteria.max_entries_per_change` (10,000 by default; a change over it is refused whole), so up to ten SETs; a receiver that does not answer one of them loses the rest of that event.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-03 | Initial draft. |
| 0.2 | 2026-11-03 | Aligned with the implementation: webhook resource (handle, display name, OU owner), event `exp` and type URI, delivery configuration. |
| 0.3 | 2026-11-12 | Control plane and data plane: store modes (`webhook.store`), read-only declared webhooks, export and import, CP to DP deployment through the managed import with deployed webhooks read only on the DP, provisioned webhooks (R6), audit events and root permission. Webhook scope resolved as OU owned. |
| 0.4 | 2026-11-12 | Webhook URL exported as a variable, so each environment sets its own receiver; Console hides edit and delete on read-only webhooks. Deploy dry run validates webhooks as the apply does; project-scoped deploys, older DP releases, and the owner and handle a provisioned webhook needs. |
| 0.5 | 2026-11-12 | Event carries no `exp` or `nbf` (`webhook.delivery.event_validity_period` removed); signing key, criterion values and issuer tag questions settled. |
| 0.6 | 2026-11-12 | Matching contract: issuer scoping, `entity.scope.subtree`, `app.key` by `client_id`, missing `iat` fails closed. AC2.2 expects the before and after events. Event format proposal linked. |
| 0.7 | 2026-11-19 | Redesigned after the 2026-11-17 review: revocations are published on the event bus and sent by configured dispatchers through adapters; the webhook resource is removed. |
| 0.8 | 2026-11-19 | The first unanswered request ends the event (AC5.6). Delivery is fire and forget; guaranteed delivery belongs to a broker or hub behind a dispatcher, so retries and replay are not planned. |
| 0.9 | 2026-11-19 | Review fixes: a repeat revocation of a token already on the deny list publishes nothing; the WSO2 API Manager limits are stated in the user docs; open question 3 (mapped subjects) confirmed and widened to the entity id the entries expose. |
| 0.10 | 2026-11-20 | `azp` and `entity_id` are not added to tokens for WSO2 API Manager: tokens stay standard, and the gap is API Manager's to close. |
| 0.11 | 2026-11-23 | The architecture notes are folded in: the `Receiver` given to adapters, wiring at the composition root, extending, design decisions, how scope criteria carry their claims, refresh token recognition, the API Manager event type name guard, and the family-on-retry gap. Related documents list only #6932 and the RFCs. |
| 0.12 | 2026-11-25 | The `set` example: the token entry's `expires_at` is after the SET's `iat`. |
| 0.13 | 2026-11-25 | The `set` event type defaults to `urn:thunderid:secevent:token-revocation:v1` and is configurable with `event_dispatch.token_revocation_event_type`. |
| 0.14 | 2026-11-30 | The `set` body agreed with the API gateway team: a `revoked` list whose entries carry `format`, `iss`, one claim value, `revoked_at` for a boundary entry and `expires_at`. Scope entries are no longer widened and not sent. The event type URI is kept for now. Open questions on scope entries and batching. |
| 0.15 | 2026-12-01 | Rebased on `main`: the organization unit criteria are enforced but not published (known gap, open question 6). Event dispatch receivers keep reaching private addresses, since their URLs are deployment configuration. |
| 0.16 | 2026-12-01 | Organization unit revocations are published: `subject.ou` and `app.key.ou` as the `set` formats `subject_in_ou` and `client_id_in_ou`, carrying `ou_id`, with the writer handing over the clear parts. The receiver rule matches them on the token's `ouId` claim. Organization unit scope criteria are not published. AC2.6; open question 6 closed. |
| 0.17 | 2026-12-01 | The `wso2-apim` adapter is taken out of this change: `set` is the only adapter, and an adapter for classic WSO2 API Manager is later work. Requirement R7 (that adapter) is removed and the control plane requirement becomes R7. |
| 0.18 | 2026-12-01 | Review fixes: revoking a token already on the deny list still announces its family when the family was not revoked before, such as a refresh token rotation deny-listed (AC2.7); the family-on-retry gap is closed by the same rule. The receiver rule is stated here only. `Request` loses `Method`, `Path` and `Header`, which only the removed adapter used. The organization unit formats are marked proposed (a new open question 6). A repeat revocation does not repair a lost event. |
| 0.19 | 2026-12-01 | Review fixes: `RevokeTokenFamily` announces a family only when it was not revoked yet, so replayed refresh tokens and authorization codes cannot flood the dispatchers (AC2.8). Dispatch step 3 matches the POST-only `Request`; skipped entries are logged once per event with a count. Known gap: actors named only in `act.sub`. The user documentation describes the `set` requests and the receiver rule. A deleted user or agent's `subject` entry is a boundary, as `identity_deleted` is a boundary reason. |
| 0.20 | 2026-12-02 | The receiver rule says `revoked_at` can be ahead of the SET's `iat` by up to `jwt.leeway` (a suspension's cutoff includes it) and must be used as sent, and that one bounded change can send the same entry twice. Both are also in the user documentation. Found by the live receiver run. Drift fixed: the writers table lists `subject.ou` and `app.key.ou` (eight published types, not six), the wiring passes the outbound client factory, and startup refuses two adapters with one name. |
| 0.21 | 2026-12-02 | Scope entries are sent: `subject_scope`, `subject_scope_tree` and `scope` carry `sub`, `aud`, `scope` and `scope_delimiter`, and match as ThunderID's enforcement does (open question 4 closed). `ou_id` becomes an optional field on every format that limits the entry to one unit; `subject_in_ou` and `client_id_in_ou` are replaced by `subject` and `client_id` with `ou_id`, and the organization unit scope criteria are published with their unit (open question 6 closed). Mapped subjects are later; cloud provisioning of dispatchers is out of scope for now. Batching (now open question 4) notes the entry cap. |
| 0.22 | 2026-12-02 | Review fixes: receiver rule 1 also requires the entry's `iss` to equal the SET's `iss`; known gap for a client filling a queue with fresh tokens; a criterion written without its claims logs a warning. |
| 0.23 | 2026-12-03 | Review fixes: nothing is published while token revocation is disabled; a broker behind a dispatcher guarantees only what it accepts; `request_timeout` is checked before it becomes a duration. |
