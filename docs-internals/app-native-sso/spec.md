# App-Native SSO Specification

- **Status:** Draft
- **Version:** 0.4
- **Related documents:** [Feature issue #6144](https://github.com/thunder-id/thunderid/issues/6144), [App-native SSO issue #3402](https://github.com/thunder-id/thunderid/issues/3402), [Design discussion #6145](https://github.com/thunder-id/thunderid/discussions/6145), [Outcome of the design review](https://github.com/thunder-id/thunderid/discussions/6145#discussioncomment-19234245), [OpenID Connect Native SSO for Mobile Apps 1.0, draft 07](https://openid.net/specs/openid-connect-native-sso-1_0-07.html), [RFC 8693](https://www.rfc-editor.org/rfc/rfc8693), [OAuth 2.0 Device Authorization Grant specification](../device-authorization-grant/spec.md), [SSO session management specification](../sso-session-management/spec.md), OU-bounded sign-in and org switch specification (#7211, in review), App-native SSO threat model (#7285, in review)

## Summary

ThunderID's single sign-on lives in the flow engine: a Check SSO Session node finds a live session for the running authentication flow, and the Save / Load Session node it guards either saves the authenticated state into the session or loads it. Until this feature the only carrier of a session was the per-flow `tid_sso_<flow identifier>` cookie, which only a browser on ThunderID's own origin sends. An application that runs `POST /flow/execute` itself had no SSO and could not sign the user out, and one application could not sign the user in to another without a browser redirect.

This specification adds three carriers for the same session:

- **The flow execution API body.** `POST /flow/execute` returns the session a step started or reused in `sessionData`, accepts the sessions a caller holds in `sessionData`, and lists the sessions a sign-out ended in `clearedSessions`.
- **The device secret.** An authorization code grant that asked for the `device_sso` scope returns a `device_secret` with its tokens: a server-signed JWT carrying the sessions the sign-in returned, which the Gate posts with the authorization callback.
- **Token exchange.** Another application presents the device secret as the `subject_token` at `POST /oauth2/token`. Its own authentication flow runs silently on the session, as `prompt=none` does, and it receives the tokens a sign-in would give it, joined to the same session.

One decision governs the rest:

> One SSO core, many carriers. The flow engine returns and accepts a session in one generic shape, a flow identifier and a session handle, and each client carries it its own way: a browser in the per-flow cookie, an app-native client in the request body, another application inside a device secret. How a session is created, checked, reused and ended does not change.

In scope: `sessionData` and `clearedSessions` on `POST /flow/execute` and their precedence over the cookie; the reuse decision; `sessionData` on `POST /oauth2/auth/callback` and the `device_sso` scope; issuing the device secret; exchanging it at `POST /oauth2/token`; what ends a session and what that does to a device secret; the settings that govern these.

Out of scope:

- Anything scoped to an organization unit: `ouId` on `POST /flow/execute`, `/ou/{ouId}/oauth2/authorize`, the device secret exchange at `/ou/{ouId}/oauth2/token`, and reuse checked against the sign-in's unit or the last-used unit. These are in the [OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211).
- The device secret the Device Code grant returns, in the [OAuth 2.0 Device Authorization Grant specification](../device-authorization-grant/spec.md).
- Listing and revoking sessions, in the [SSO session management specification](../sso-session-management/spec.md).
- How the SDKs collect, store and post sessions (javascript-sdks#147 and #182). This specification states only what the server expects from them.
- Follow-ups named in #6144: moving cookie handling out of the flow engine into a Gate backend (#5698), resuming a flow at `/oauth2/authorize` after `interaction_required`, and secure storage for sharing a device secret between mobile apps.
- The embedded engine (`pkg/thunderidengine`), which has no session service, so it keeps no SSO session and issues no device secret. Open PR #6055, against a feature branch, would change that.

## Architecture

```mermaid
flowchart LR
    subgraph Clients["Clients, each carrying the session its own way"]
        GATE["Gate in the browser<br/>cookie, posts sessionData"]
        NAT["App-native client<br/>sessionData in the body"]
        A["OAuth client A<br/>asks for device_sso"]
        B["OAuth client B<br/>presents the device secret"]
    end
    subgraph Flow["internal/flow"]
        FEH["flowexec handler<br/>decode, cookie write and clear"]
        FES["flowexec service<br/>applyInboundSSO, applyOutboundSSO"]
        ENG["Flow engine<br/>Check SSO Session, Save / Load Session,<br/>session sign-out nodes"]
        SS["session.Service<br/>Resolve, Save/LoadCheckpoint, Terminate"]
    end
    subgraph OAuth["internal/oauth/oauth2"]
        CB["callback<br/>1 MiB body"]
        AZ["authz service<br/>KeepDeviceSessions, AuthorizeWithSSOSession"]
        CG["code grant handler<br/>deviceSecret"]
        TX["token exchange handler<br/>handleDeviceSecretGrant"]
        TS["tokenservice<br/>BuildDeviceSecret, ValidateDeviceSecret"]
    end
    DB[("SESSION, SSO_SESSION_CONTEXT,<br/>SESSION_PARTICIPANT")]
    CODE[("RUNTIME_STORE authz:code")]
    GATE -->|"POST /flow/execute"| FEH
    NAT -->|"POST /flow/execute"| FEH
    FEH --> FES --> ENG --> SS --> DB
    GATE -->|"assertion, sessionData"| CB --> AZ --> CODE
    A -->|"code exchange"| CG --> TS
    B -->|"token exchange, subject_token"| TX --> TS
    TX -->|"AuthorizeWithSSOSession"| AZ -->|"Execute, sessionData"| FES
```

| Component | Responsibility |
|---|---|
| Flow execution handler (`internal/flow/flowexec/handler.go`) | Decodes `sessionData` from the request and refuses an entry missing either field with `FES-1021`. Writes the per-flow cookie for a session the step started, never for the handle the request presented, and clears it when the sign-out node ends the session, also when no session matched. Copies `sessionData` and `clearedSessions` from the step onto the response |
| Flow execution service (`internal/flow/flowexec/service.go`) | `applyInboundSSO` selects the handle for the flow the execution acts on, from the body ahead of the cookie. `applyOutboundSSO` builds the response fields, and `handleExpiresIn` computes the time a returned session has left |
| Flow engine (`internal/flow/flowexec/engine.go`) | Lifts the handle and the session's end that the Save / Load Session node emits on its engine-only channel onto the flow step as each node completes, marks the handle reused when it is the one the request presented, and raises the cookie clear when the session sign-out node (`SessionSignOutExecutor`) has run |
| SSO executors (`internal/flow/executor`) | `SSOCheckExecutor` decides reuse; `SessionExecutor` saves or loads a checkpoint and emits the session's handle and end on each save or load it completes (a skipped save emits nothing); `SessionSignOutExecutor` ends the session the handle names |
| Session service (`internal/flow/session`) | Owns liveness (`Resolve`), checkpoints, participants with their token families, termination, `AbsoluteTimeout`, the longest a session started now lasts, and `AbsoluteDeadline`, when a given session ends (#7149). `FlowIdentifier` derives the flow identifier, and the cookie transport stays cookie-only |
| Callback dispatcher (`internal/oauth/oauth2/callback`) | Caps the callback body at 1 MiB and passes the posted `sessionData` to the authorization code and Device Code handlers |
| Authorization service (`internal/oauth/oauth2/authz`) | Keeps the posted sessions with the code when `device_sso` was granted (`KeepDeviceSessions` in `internal/oauth/oauth2/utils`), passes a silent sign-in's own sessions on the `prompt=none` path, and runs a client's flow silently on presented sessions (`AuthorizeWithSSOSession`) |
| Authorization code grant handler (`internal/oauth/oauth2/granthandlers/authorization_code.go`) | Issues the access and ID tokens, then the device secret (`deviceSecret`, `deviceSecretLifetime`); the token service adds the refresh token |
| Token exchange grant handler (`internal/oauth/oauth2/granthandlers/token_exchange.go`) | Routes a device secret by its `typ` (`isDeviceSecretSubjectToken`), validates it, runs the silent sign-in, checks the subject, and issues through the code grant's `issueTokens` |
| Token builder and validator (`internal/oauth/oauth2/tokenservice`) | `BuildDeviceSecret` signs the device secret; `ValidateDeviceSecret` verifies it and returns its subject and sessions |
| Gate (`frontend/apps/gate`, through `@thunderid/react`) | Collects the `sessionData` every flow response returns and posts it with the assertion to `POST /oauth2/auth/callback` (javascript-sdks#147, brought in by #6245; 1.30.0 is pinned at this revision) |

Ownership boundary: the session area owns sessions, their liveness and their termination, and the flow packages own which handle a request presents. The OAuth packages resolve a handle themselves only to pre-check a silent request (`checkPromptNone`). They keep their own session type (`model.SessionData` in `internal/oauth/oauth2/model/token.go`) and convert it to the flow's only where `authz` calls `flowexec.Execute` (`toFlowSessionData`, `fromFlowSessionData`), so the posted sessions, the code and the device secret never depend on a flow type (#6227). The code and Device Code grant handlers read from `session.Service` the absolute timeout and, through `loginSessionDeadline`, the deadline of the session the login was recorded under (`AbsoluteDeadline`, #7149). The body sessions are a parameter of `Execute` and `ExecuteByID`, handled in the flow service rather than in the cookie transport, so the transport can move out of the engine without touching the body (#6182).

The feature uses these existing seams without changing their contracts:

| Seam | Use |
|---|---|
| Direct flow initiation guard (`checkDirectFlowInitiationAllowed`) | An app-native client starts an authentication or sign-out flow with its Flow Secret, a platform attestation, or attestation dev mode, as before |
| Silent sign-in (`checkPromptNone`, `startAuthorizationFlow`) | The device secret exchange runs the client's flow as a `prompt=none` authorization request does |
| Code grant issuance (`issueTokens`) | The device secret exchange issues the same tokens a code exchange would |
| JWT service (`GenerateJWT`, `VerifyJWT` in `internal/system/jose/jwt`) | Signs and verifies the device secret with the server's keys |
| Session binding (`tokenservice.ResolveBinding`, #7072) | A login grant's tokens carry the session's `sid` and the participant's token family when the sign-in recorded a session; termination revokes them |
| Criteria revoker and termination listeners | Revoke the participants' token families when a session ends, and notify back-channel logout after commit |

## Detailed design

### Session data on the flow execution API

**Shape.** A session is carried as `{flowIdentifier, sessionHandle}`. `flowIdentifier` is the first 16 hex characters of the SHA-256 of the flow ID (`session.FlowIdentifier`), the same value that suffixes the `tid_sso_` cookie name. `sessionHandle` is the session's handle, 32 random bytes in hex, the same value the cookie carries. Both directions use an array, because a browser holds one cookie per flow and a caller may hold sessions for several flows (design review on #6145).

**Request.** Every request to `POST /flow/execute`, one that starts a flow and one that continues it, may carry `sessionData: [{flowIdentifier, sessionHandle}]`. The handler sanitizes each entry and refuses the request with `400` and `FES-1021` when an entry has an empty `flowIdentifier` or `sessionHandle`. `applyInboundSSO` then picks the handle:

1. The flow the execution acts on is the running flow, or, for a `SIGNOUT` flow, the application's authentication flow (`SessionFlowID`).
2. The first `sessionData` entry whose `flowIdentifier` is that flow's identifier wins.
3. With no such entry, the per-flow cookie for that flow is used.
4. With neither, the request presents no session.

The presented handle is read afresh on each request (`SSOHandleIn` is transient on the engine context), so a caller sends its sessions on every request of a flow, and a Check SSO Session node reached after a prompt step uses the one sent with that request. Entries for other flows are ignored, so a caller sends every session it holds, as a browser sends every cookie.

**Response.** When a Save / Load Session node starts, joins or reuses a session during a request, the response carries it once in `sessionData`, as `{flowIdentifier, sessionHandle, expiresIn}`. The node need not be the last step, so `sessionData` may arrive on an `INCOMPLETE` response. `expiresIn` is the whole seconds until the absolute deadline stored with the session, rounded up, never more than the absolute timeout in effect (`handleExpiresIn`): a new session reports the full absolute timeout. It is relative, so a client measures it on its own clock. A response that carries no session omits the field.

**Cookie.** The cookie stays in the flow engine until the Gate has a backend of its own (design review on #6145). The handler sets the per-flow cookie, `HttpOnly`, `SameSite=Lax`, `Secure` behind TLS, with a `Max-Age` of the absolute timeout, for every caller that receives a new session, app-native callers included. It does not set it again when the returned handle is the one the request presented, so a reused session leaves the browser's cookie as it was.

**Sign-out.** A `SIGNOUT` flow ends the session its handle names (`SessionSignOutExecutor` calling `session.Service.Terminate` under the application's authentication flow). The response lists that flow's identifier in `clearedSessions` and the cookie is cleared, so a client drops the entry it holds. The identifier is listed whenever the sign-out node ends the session, also when no session matched, so the listing does not confirm that a session was live; a node with `promptOnSignOut` that first asks the user lists nothing until it ends it. A handle presented under the authentication flow's identifier that belongs to another flow's session fails the sign-out as a server error and leaves that session as it is: with per-flow selection only a faulty client sends one, so it is not answered as a client error (#6182).

**Every caller.** The fields are returned to every caller, the Gate included: the body is the generic shape and each client keeps the carrier it needs (alternative 2 of #6145). Clients store a returned handle as they store a credential. The MCP flow tools pass no `sessionData`.

### The reuse decision

The request that created a session is the establishing request; a later one that presents it is the joining request. The decision is made in the flow, the same for every carrier.

1. `SSOCheckExecutor` resolves the presented handle with `session.Service.Resolve`. A session is returned only when it is active, inside the idle and absolute deadlines stored with it and inside the timeouts in effect now, and of the running flow's ID and active version. A session of another flow, or of another version of the same flow, is not reused.
2. A live session is shared with the paired Save / Load Session node even when it will not be reused, so a fresh authentication joins it rather than starting a second one.
3. Reuse is refused, and the flow takes the Authenticate path, when the request asks for a fresh sign-in (OpenID Connect Core 1.0 section 3.1.2.1): `prompt=login`, an OAuth `max_age` the session's authentication is older than, `max_age=0`, or the `maxAge` an app-native caller sends when starting a sign-in (added in #7086). A silent request has already passed the authorization endpoint's `max_age` check, so the node does not decide it again.
4. Reuse is refused when the client accepts only one subject and the session is another's, as for a personal agent.
5. The session's organization unit check is part of `FindCheckpoint` and `LoadCheckpoint` and is specified in the [OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211).
6. Skip is taken only when the session holds this node's checkpoint. The Save / Load Session node then loads it: it restores the saved subject, replays the saved runtime data without the request-scoped keys in `requestScopedSnapshotDenyList` (such as the establishing request's requested permissions and resource server, required attributes, client, `prompt=login` and `max_age`), records the joining application as a participant with a token family, and slides the idle deadline at most once per activity refresh interval. The session id, `auth_time` and token family come from the live session, never from the replay.

**Fresh authentication inside a live session.** When the user authenticates while a live session of the same subject is presented (`prompt=login`, an exceeded `max_age`, or a checkpoint the session did not hold), the save joins that session: the checkpoint is written into it and its authentication time moves forward (#6884). When the authenticated subject differs from the session's subject, nothing is saved into that session and the sign-in completes without SSO and without `sessionData` (`SaveCheckpoint`, which declines another subject's session with `belongsToAnother`, in `internal/flow/session/service.go`).

**After the load.** Every node after the Save / Load Session node runs again on reuse, as on a fresh sign-in, and the assertion node applies its account checks to a reused sign-in as to any other: identity governance refuses a held identity, and a held application is refused on every flow step. A reused sign-in therefore gets the authorization, consent and attribute release of the joining application's nodes that follow the Save / Load Session node.

**Concurrency.** All checkpoints of one flow execution share one session. The first save establishes it with an insert keyed by the flow execution id, so two concurrent saves in one execution attach to the same session and both return its handle.

**Failure.** A failure to resolve or load a session fails the flow, since Skip already committed to not authenticating. A failure to save a checkpoint after a fresh authentication is logged and the sign-in completes without SSO, so no handle is returned.

### Sessions on the authorization callback and the `device_sso` scope

**The scope.** A client asks for a device secret by adding `device_sso` to the authorization request's `scope`. It is one of ThunderID's standard OpenID Connect scopes (`StandardOIDCScopes`), releases no claim, is listed in discovery's `scopes_supported`, and is not seeded into a new application's scope mapping (`DefaultScopeClaims`). A device secret is returned only on request, as a separate token, so an application on an SSO-enabled flow that does not ask never receives one (design review on #6145).

**Posting.** The session is created while the Gate runs the flow, but the token endpoint returns it, so the Gate posts it with the callback, settling question 5 of #6145 (#6227). `POST /oauth2/auth/callback` takes `{authId, assertion, type, sessionData}`. Each entry is `{flowIdentifier, sessionHandle}` with an optional `expiresIn`, the seconds the session has left when it is posted. The server expects the Gate to post every session the flow's responses returned, from every response and not only the last, on every callback; it ignores them unless `device_sso` was granted.

**Keeping.** After the assertion is verified, bound to the request and spent, and the code is minted, `KeepDeviceSessions` keeps the posted entries only when the granted scopes include `device_sso`:

| Rule | Value | Outcome |
|---|---|---|
| Body size | 1 MiB (`maxCallbackBodyBytes`) | A larger body is refused with `400` `invalid_request` before the assertion is read, so the request is not spent |
| Entries kept | At most 10 (`maxDeviceSessions`) | Once ten are kept, the rest are dropped; an entry left out does not count |
| Field length | 1 to 128 bytes per field (`maxDeviceSessionFieldLength`) | An entry with an empty or longer field is left out, and the sign-in completes |
| Lookup | None | Entries are kept as posted; the exchange checks them (see [Exchanging the device secret](#exchanging-the-device-secret)) |

Entries are lenient on purpose: the Gate posts them on every callback, and a refusal there would fail a sign-in over a field only `device_sso` uses (#6227). The kept entries are stored with the authorization code for its lifetime, until it is redeemed or expires.

**Silent path.** A `prompt=none` authorization request that the server completes on the browser's session, with no Gate page, passes the sessions its own flow step returned, with their `expiresIn`, to the same callback logic (`tryCompleteWithSSOSession`), so its code keeps them too (#6884).

**Other callbacks.** The Device Code callback keeps posted sessions under the same rules, as its [specification](../device-authorization-grant/spec.md) describes. A CIBA callback keeps none.

### The device secret

**When.** The authorization code grant handler issues the access token and, when `openid` was granted, the ID token, then calls `deviceSecret`. A device secret is returned when all of these hold:

- the deployment has a session service;
- the code kept at least one session;
- at least one kept session posted no `expiresIn`, or has not ended by the one it posted.

A code whose session has ended by the exchange is refused with `invalid_grant` before any token is built (`loginSessionDeadline`, `ErrSessionEnded`, #7149), so these conditions decide only whether the tokens come with a device secret.

A sign-in returns its session whether it started it, reused it, or authenticated afresh inside it, so in each case a sign-in that asked for `device_sso` gets a device secret when the conditions above hold (#6884). A refresh token grant, a device secret exchange, CIBA, client credentials and JWT bearer grants never return one.

**Format.** A JWS, typed `sso-session+jwt` in its header (`jwt.TokenTypeDeviceSecret`), signed with the server's key for the client's ID token signing algorithm (design review on #6145). The session handles are in its claims, so the server keeps no record of a device secret and needs no lookup to use one (alternative 4 of #6145):

| Claim | Value |
|---|---|
| `iss` | The server's issuer |
| `aud` | The server's issuer, since it is only presented back to this server |
| `sub` | The entity ID of the user who signed in (the assertion's subject ID), the same for every application, not the client's token subject, which an application may map to another attribute |
| `session_data` | `[{flow_identifier, session_handle}]`, every kept session in the order posted |
| `iat`, `nbf` | When it was issued |
| `exp` | See lifetime below |
| `jti` | A UUIDv7 |

**Lifetime.** `deviceSecretLifetime` sets the validity from the kept entries' posted `expiresIn` values, counted from when the code was minted, which is the callback that posted them. `buildDeviceSecret` rounds the validity up to a whole second and `exp` is `iat` plus it, so `exp` is within a second of the end the table gives:

| Kept entries | Validity |
|---|---|
| Any entry without `expiresIn` | The session absolute timeout in effect |
| Every entry with `expiresIn` | Until the last of them ends, each value cut to the absolute timeout first, and never more than the absolute timeout from now |
| Every entry with `expiresIn` of zero or less, or every one ended by the time of the exchange while the code's session is still live | No device secret |

`exp` bounds the token only. Each exchange resolves the session again, so a device secret signs nobody in once its sessions have ended, whatever its `exp`.

**Storage and failure.** The device secret itself is never stored server side or written to a log. The token response carries `Cache-Control: no-store` and `Pragma: no-cache`. A failure to build it is logged and the token response goes out without it, since the code is already spent.

**Type isolation.** Its own `typ` keeps it off every other path: the API gate accepts only access token types (`requireAccessTokenType`), generic token exchange accepts only the `JWT` and access token types as self-issued subject tokens (`isExchangeableSelfIssuedType`), and `id_token_hint` must be typed `JWT`. Only `ValidateDeviceSecret` accepts `sso-session+jwt`, and only `BuildDeviceSecret` mints it.

### Exchanging the device secret

```mermaid
sequenceDiagram
    autonumber
    participant A as Client A
    participant G as Gate
    participant T as ThunderID
    participant B as Client B
    A->>T: GET /oauth2/authorize scope=openid device_sso
    T-->>G: Authentication flow
    G->>T: POST /flow/execute
    T-->>G: assertion, sessionData
    G->>T: POST /oauth2/auth/callback assertion, sessionData
    T-->>A: redirect with code
    A->>T: POST /oauth2/token grant_type=authorization_code
    T-->>A: access_token, id_token, refresh_token, device_secret
    A-->>B: device_secret, carried by the applications
    B->>T: POST /oauth2/token grant_type=token-exchange, subject_token=device_secret
    T->>T: ValidateDeviceSecret, then B's flow runs silently on the session for B's flow
    alt flow completes as the device secret's subject
        T-->>B: access_token, id_token, refresh_token, same sid
    else no live session for B's flow, or the flow needs the user or fails
        T-->>B: 400 interaction_required
    else the session is another user's
        T-->>B: 400 invalid_grant
    end
```

How the device secret moves from client A to client B is the applications' concern and out of scope.

**Request.** `POST /oauth2/token` with `grant_type=urn:ietf:params:oauth:grant-type:token-exchange`, the device secret as `subject_token`, `subject_token_type=urn:ietf:params:oauth:token-type:jwt` (RFC 8693 section 3), and optionally `scope` and one `resource`. The device secret alone is the subject token, with no actor token, so no ID token is handed to another application and one token proves the session (design review on #6145, which rejected the draft's model as its alternative 1). The client authenticates as on any token request, or a public client sends its `client_id`, and must hold the token exchange grant.

**Routing.** A request whose `subject_token_type` is the JWT type and whose subject token's header `typ` is `sso-session+jwt` takes this path (`isDeviceSecretSubjectToken`); every other token exchange is unchanged.

**Processing.** `handleDeviceSecretGrant`, in order:

1. Refuses an `actor_token`, and a `requested_token_type` other than the access token type, with `invalid_request`.
2. Validates the device secret (`ValidateDeviceSecret`): the `typ`, then the signature, `iss` and `aud` (both the server's issuer), `exp` and `nbf`, then a non-empty `sub` and a non-empty `session_data` whose every entry has both fields. Any failure is `invalid_request` with `Invalid subject_token`, and the cause is logged at debug level without the token.
3. Runs the client's own authentication flow silently on the carried sessions (`AuthorizeWithSSOSession`), as an authorization request with `prompt=none`. More than one `resource` is `invalid_target`. The pre-check and the flow select the same entry, the first whose flow identifier is the client's authentication flow's, so a device secret carrying sessions for several flows signs the client in on the one for its flow. With no live session for that flow, the request ends before anything is stored; a flow that stops for the user (a consent prompt, a later factor) has its stored authorization request cleared, and the paused flow is left to expire; and a flow that fails for a reason other than the organization unit boundary, such as identity governance refusing the user, ends the request. All three are answered with `interaction_required`.
4. Compares the entity the flow asserted with the device secret's `sub` and answers `invalid_grant` unless they are the same and not empty. The callback keeps posted sessions without looking them up, so this comparison is what ties the sessions to the device secret's user (#6227). Entity IDs are compared, not token subjects, which each application may map differently.
5. Issues through the code grant's `issueTokens`: an access token with `issued_token_type` `urn:ietf:params:oauth:token-type:access_token`, an ID token when `openid` is in the granted scopes, and a refresh token when the client holds the refresh token grant. The tokens carry the session's `sid` and the joining participant's token family, so they belong to the same session as client A's. The access and refresh tokens expire no later than the session's absolute deadline as computed at issuance (`capAtDeadline`, #7149); the ID token is not capped.

The exchanging client's flow decides everything a sign-in decides: its authorization and consent nodes after the Save / Load Session node, its attribute release and its permissions, read from that flow's assertion. A client registered from a metadata document may use token exchange only for ID-JAG requests, so it is refused with `unauthorized_client`.

**Failure.** A server failure in the silent sign-in or in issuance is `server_error` with a fixed description for each failure. A sign-in refused by the organization unit boundary is described in the [OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211).

### Ending a session

A device secret has no state of its own on the server, and presenting one consults no deny list. It stops signing anyone in when every session it carries has ended, because each exchange resolves the session again. These end a session:

| Trigger | Sessions ended | Tokens |
|---|---|---|
| A sign-out flow presenting the handle: an app-native `SIGNOUT` with `sessionData`, or RP-initiated logout (`/oauth2/logout`), which runs the application's sign-out flow in the Gate with the browser's cookie | That session | Every participant's token family is revoked in the same transaction (`Terminate`) |
| A revocation through the session management API, by an administrator or by the user, as the [SSO session management specification](../sso-session-management/spec.md) describes | The revoked session, or every live session of the user or agent the caller reaches | Every participant's token family is revoked in the same transaction, as on sign-out |
| A flow that runs the session revocation executor with a subject: the built-in system flows around a credential update or removal and an entity deletion, and the bootstrapped user and agent suspend flows | Every session of the subject (`TerminateBySubject`) | The subject's grants are revoked first |
| The idle or absolute timeout | The session stops resolving | None revoked: access tokens stay valid until they expire, which is never after the session's absolute deadline as computed at issuance (#7149), and a refresh token issued in the session is refused (#6956) |
| An application deletion | Only that application's participation, and the session when it was the last participant (`DetachApplication`) | That participation's token family |
| An application's own revocation of a token of its grant through `/oauth2/revoke`, while `oauth.revocation.token_family.on_explicit_revoke` (default `true`) revokes the token family | None: only that application's participation (`RemoveParticipant`) | That family |

Every login grant's tokens are bound to the session they were issued in through `tokenservice.ResolveBinding` (#7072): the code grant and the device secret exchange keep the session id and token family the assertion names, and a login that recorded no session gets a family of its own. So a sign-out or a revocation that ends the session also revokes the tokens client B obtained by exchange, and OAuth refuses them while token revocation is enabled (`oauth.token_revocation.enabled`, default `true`). Whatever that setting, the refresh token grant refuses a refresh token whose session has ended or expired, or no longer includes its client, with `invalid_grant` (#6956). Termination listeners, such as back-channel logout, are notified after the termination commits.

### Protocol deviations

The design follows the shape of [OpenID Connect Native SSO for Mobile Apps 1.0, draft 07](https://openid.net/specs/openid-connect-native-sso-1_0-07.html) and keeps its names (`device_sso`, `device_secret`), and departs from it as follows.

| Draft 07 | ThunderID | Decision |
|---|---|---|
| Section 3.2: the device secret's construction is the server's and it is opaque to the client, so the server must protect it adequately, for example as a JWE when it keeps no state; section 6.1 adds that it should be encrypted | A JWS typed `sso-session+jwt` whose `session_data` claim carries the sessions, so the server stores nothing; it is signed, not encrypted | #6145, #6227 |
| Section 3.3: the client sends its `device_secret` in authorization code and refresh token requests | The token endpoint takes no `device_secret` parameter | #6227 |
| Section 3.4 and 3.4.2: the device secret and the ID token are issued together, and a code exchange that asked for `device_sso` must return one | Returned independently of `openid`, and only when the conditions in [The device secret](#the-device-secret) hold | #6227, #6884 |
| Section 3.4.1: the ID token carries `ds_hash`, binding it to the device secret | No `ds_hash`; the ID token is not part of the exchange | Deferred at the 2026-10-27 design review; the exchange takes no ID token |
| Section 3.4.3: the refresh token grant returns a device secret when `device_sso` is in scope | The refresh token grant returns none | #6227 |
| Sections 4.1 and 4.2: the ID token is the `subject_token` (`urn:ietf:params:oauth:token-type:id_token`), the device secret the `actor_token` (`urn:openid:params:token-type:device-secret`), `audience` is required and `scope`, when sent, must include `openid` | The device secret alone is the `subject_token` with `urn:ietf:params:oauth:token-type:jwt`; `actor_token` is refused; `audience` is ignored, and the access token's audience follows `resource` and the permission scopes as on the authorization code grant; without `openid` no ID token is issued | Design review on #6145 |
| Section 4.3 step 4: a session that is no longer valid is `invalid_grant` | `interaction_required`, as for any flow that cannot complete without the user; `invalid_grant` is kept for a session of another user | #6227 |
| Section 4.3 step 5: the server keeps a list of clients that may share authentications | The clients that share a session are those whose authentication flow is the session's flow, as in browser SSO | #6145 |
| Section 4.4: the exchange may return an updated device secret | It returns none | #6227 |
| Section 5: `native_sso_supported` in discovery | Not published; `device_sso` is listed in `scopes_supported` | #6227 |
| Section 3.3: the device secret is defined for the authorization code and refresh token grants only | The Device Code grant returns one too, a ThunderID extension in its [specification](../device-authorization-grant/spec.md) | N/A |

### Events

The feature publishes no event of its own. A code exchange and a device secret exchange each publish the token endpoint's `token.issue` audit event with the request's grant type. A session the feature starts or ends is audited as any other session, with `session.create` and `session.terminate` (#7197); joining a session, by reuse or by exchange, publishes no session event. Observability events for sessions are tracked in #5205.

### Data model

This feature adds no table and no column.

- `SESSION`, `SSO_SESSION_CONTEXT` and `SESSION_PARTICIPANT` in the `runtime_persistent` database are reused unchanged. The handle a body carries is `SESSION.HANDLE_ID`, the same value the cookie carries.
- The authorization code record, JSON in the runtime store under the `authz:code` namespace (the `RUNTIME_STORE` table of the `runtime_transient` database, or Redis when that datasource is Redis), gains a `SessionData` field holding the kept entries with their posted `expiresIn`. It lives as long as the code (`oauth.authorization_code.validity_period`, 600 seconds by default) or until the code is redeemed.
- A paused flow keeps the handle of a session it resolved, started or joined in its runtime data, encrypted with the rest of the flow context, until the flow completes or expires.

ThunderID does not migrate schemas, and none is needed. A code minted before an upgrade carries no sessions and returns no device secret, and a session created before the upgrade is returned and reused like any other.

### API

| Specification | Change |
|---|---|
| `api/flow-execution.yaml` | `sessionData` on the request (`FlowRequestSessionData`, `FlowSessionData`), `sessionData` and `clearedSessions` on the response (`FlowResponseSessionData`, `FlowIssuedSessionData`, `FlowClearedSessions`), and `FES-1021` |
| `api/oauth2.yaml` | `sessionData` on `AuthCallbackRequest` and the 1 MiB body limit, `device_secret` on `TokenResponse`, and the device secret exchange on `POST /oauth2/token` |

| Method and path | Caller | Behavior |
|---|---|---|
| `POST /flow/execute` | Public path. Starting an authentication or sign-out flow directly needs the application's Flow Secret, a platform attestation, or attestation dev mode; continuing one needs the execution ID and challenge token | Accepts `sessionData`; returns `sessionData` and `clearedSessions` |
| `POST /oauth2/auth/callback` | Public path. The signed assertion, bound to the authorization request | Accepts `sessionData`; keeps it with the code for `device_sso` |
| `POST /oauth2/token`, `authorization_code` | The client that redeems the code | Returns `device_secret` |
| `POST /oauth2/token`, token exchange with a device secret | A client holding the token exchange grant; client authentication, or `client_id` for a public client | Returns the tokens a sign-in would |

An app-native sign-in that completes and starts a session:

```json
{
  "executionId": "01a17bb9-4fd5-7979-afda-9760afc83397",
  "flowStatus": "COMPLETE",
  "assertion": "<jwt>",
  "sessionData": [
    {"flowIdentifier": "f51bdb0f22d906bb", "sessionHandle": "<session_handle>", "expiresIn": 86400}
  ]
}
```

A later sign-in and a sign-out present every session the client holds:

```json
{
  "applicationId": "01a17b81-f398-754c-9bc6-2eb2802e1e02",
  "flowType": "SIGNOUT",
  "sessionData": [
    {"flowIdentifier": "f51bdb0f22d906bb", "sessionHandle": "<session_handle>"}
  ]
}
```

```json
{
  "executionId": "01a17ba1-3f39-7254-a019-6fb375318567",
  "flowStatus": "COMPLETE",
  "clearedSessions": ["f51bdb0f22d906bb"]
}
```

The Gate's callback:

```json
{
  "authId": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "assertion": "<jwt>",
  "sessionData": [
    {"flowIdentifier": "f51bdb0f22d906bb", "sessionHandle": "<session_handle>", "expiresIn": 86012}
  ]
}
```

A code exchange that asked for `openid device_sso` returns `device_secret` beside the other tokens. Its decoded header and payload:

```json
{"alg": "RS256", "typ": "sso-session+jwt", "kid": "<kid>"}
```

```json
{
  "iss": "https://localhost:8090",
  "aud": "https://localhost:8090",
  "sub": "01a17b7f-2c41-7c3e-9d0f-5e2a4b6c8d90",
  "session_data": [{"flow_identifier": "f51bdb0f22d906bb", "session_handle": "<session_handle>"}],
  "iat": 1796198400,
  "nbf": 1796198400,
  "exp": 1796284412,
  "jti": "01a17b80-0b5e-7a21-8c34-7d9e1f2a3b4c"
}
```

The exchange:

```http
POST /oauth2/token
Authorization: Basic <client_b_credentials>
Content-Type: application/x-www-form-urlencoded

grant_type=urn:ietf:params:oauth:grant-type:token-exchange
&subject_token=<device_secret>
&subject_token_type=urn:ietf:params:oauth:token-type:jwt
&scope=openid
```

```json
{
  "access_token": "<jwt>",
  "issued_token_type": "urn:ietf:params:oauth:token-type:access_token",
  "token_type": "Bearer",
  "expires_in": 3600,
  "refresh_token": "<jwt>",
  "id_token": "<jwt>",
  "scope": "openid"
}
```

Errors, each with its status. Client authentication at `POST /oauth2/token` answers first: credentials or a client assertion that fail, or none from a client that must authenticate, get `401` `invalid_client`, with `WWW-Authenticate: Basic` when they came in the `Authorization` header; several methods at once, no `client_id`, or a `client_id` that differs from the credentials get `400` `invalid_request`; and a method the client may not use gets `400` `unauthorized_client`. After it:

| Endpoint | Code | Status | When |
|---|---|---|---|
| `POST /flow/execute` | `FES-1021` | 400 | A `sessionData` entry has an empty `flowIdentifier` or `sessionHandle` |
| `POST /oauth2/auth/callback` | `invalid_request` | 400 | The body is over 1 MiB or is not valid JSON, `authId` or `assertion` is missing, or `type` is not supported |
| `POST /oauth2/token` | `unauthorized_client` | 400 | The client does not hold the token exchange grant, or was registered from a metadata document |
| `POST /oauth2/token` | `invalid_request` | 400 | An `actor_token` is sent with a device secret, `requested_token_type` is not the access token type, or the device secret fails validation (`Invalid subject_token`) |
| `POST /oauth2/token` | `invalid_target` | 400 | More than one `resource`, a `resource` that is not an absolute URI or matches no resource server, or permission scopes with no `resource` and no default resource server |
| `POST /oauth2/token` | `interaction_required` | 400 | No carried session is live for the client's authentication flow, the flow cannot complete without the user, or the flow fails for a reason other than the organization unit boundary, such as identity governance refusing the user |
| `POST /oauth2/token` | `invalid_grant` | 400 | The flow completed on a session that belongs to another entity than the device secret's `sub`; the session ended between the flow and issuance (`ErrSessionEnded`, #7149); the token builder refuses issuance for an entity in the token (`ErrIssuanceRefused`); or the organization unit boundary refuses the sign-in ([OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211)) |
| `POST /oauth2/token` | `access_denied` | 400 | Minting the code refused the sign-in (`mintAuthorizationCode`, passed through): its assertion is not bound to this request or was already used |
| `POST /oauth2/token` | `unsupported_grant_type` | 400 | Token exchange is not in `oauth.allowed_grant_types` |
| `POST /oauth2/token` | `invalid_authorization_details` | 400 | `authorization_details` is sent |
| `POST /oauth2/token` | `server_error` | 500 | The silent sign-in or issuance failed on the server |

No MCP tool exposes these operations.

### Configuration

The feature adds no setting. These existing settings decide what it does:

| Setting | Default | Level | Effect |
|---|---|---|---|
| `session` server-config section, `absoluteTimeoutSeconds` | 86400 | Deployment | Bounds `expiresIn`, the cookie's `Max-Age` and the device secret's validity. A shorter value also ends existing sessions past it at their next use; a longer one applies to sessions started after the change |
| `session` server-config section, `idleTimeoutSeconds` | 7200 | Deployment | A session idle past it no longer resolves, so it is neither reused nor exchanged. A reuse, or a refresh token grant issued in the session, slides it, at most once per activity refresh interval |
| `session.max_absolute_timeout_seconds` and `session.max_idle_timeout_seconds` | 31536000 and 2592000 | Deployment (`deployment.yaml`) | The largest values the section may set; a larger one is refused with `SCF-1003` |
| `oauth.authorization_code.validity_period` | 600 | Deployment | How long the kept sessions wait with an unredeemed code |
| `oauth.allowed_grant_types` | Includes token exchange | Deployment | Without token exchange no device secret can be exchanged |
| `oauth.token_revocation.enabled` | `true` | Deployment | Whether OAuth refuses the tokens of a revoked token family, the device secret exchange's included; ending a session records the revocation either way |
| Application authentication flow (`authFlowId`) | The default authentication flow | Application | Applications on the same flow share its sessions. As bootstrapped, only `console-app-flow` holds Check SSO Session and Save / Load Session nodes |
| Application grant types | N/A | Application | The authorization code grant to receive a device secret, the token exchange grant to exchange one, and the refresh token grant for a refresh token on the exchange |
| `device_sso` in the authorization request's `scope` | Not requested | Request | Whether the code keeps posted sessions and returns a device secret |

The `session` section is read through the server-config cache, so another node applies a change once its cached copy expires, after 30 seconds unless `cache.properties` sets a `ttl` for `ServerConfigByNameCache`. How to set it is in the SSO guide (`docs/content/guides/flows/single-sign-on.mdx`).

## Requirements

Each acceptance criterion names the test that covers it at this revision, under `tests/integration/oauth/sso/` unless a backend package is named, or the code path where no test exercises it end to end.

### R1. Hold and reuse SSO sessions in an app-native client

**Requirement:** As an application that runs flows itself through `POST /flow/execute`, I want the sessions my sign-ins start returned to me and accepted back, so that the user signs in once across the applications on a flow without a browser cookie.

**Acceptance criteria:**

- **AC1.1:** Given an app-native client on an authentication flow with Check SSO Session and Save / Load Session nodes, when the user completes a first sign-in, then the response carries one `sessionData` entry with the flow's `flowIdentifier`, a `sessionHandle` and `expiresIn`, and the `tid_sso_<flowIdentifier>` cookie carries the same handle. `session_data_test.go` `TestAppNativeFlow_ReturnsSessionData`.
- **AC1.2:** Given that session, when a new sign-in on the same flow sends `sessionData` holding an entry for another flow and the held entry, then the first step returns `COMPLETE` with an assertion and no prompt. `TestAppNativeFlow_ReusesSessionDataFromRequestBody`.
- **AC1.3:** Given a request that carries both a `tid_sso_*` cookie and a `sessionData` entry for the flow, when the flow resolves its session, then the entry's handle is used. `internal/flow/flowexec` `TestApplyInboundSSO_PrefersTheRequestBody`.
- **AC1.4:** Given a `sessionData` entry with an empty `flowIdentifier` or `sessionHandle`, when it is sent to `POST /flow/execute`, then the response is `400` with `FES-1021` and the flow does not start or advance. `internal/flow/flowexec` `handler_test.go`, the `FES-1021` cases.
- **AC1.5:** Given a sign-in that presents a live session and completes by reusing it, when the response is returned, then `sessionData` holds the presented handle with `expiresIn` no more than the time until the absolute deadline stored with the session, rounded up to a whole second, and no cookie is set. `TestBrowserFlow_AcceptsSessionDataInRequestBody`; the `expiresIn` bound by `internal/flow/flowexec` `TestHandleExpiresIn` and `TestApplyOutboundSSO`.
- **AC1.6:** Given a browser sign-in started at `/oauth2/authorize`, when it completes and starts a session, then the response carries `sessionData` with the same identifier and handle as the cookie it sets. `TestBrowserFlow_ReturnsSessionData`.
- **AC1.7:** Given a flow whose Save / Load Session node is followed by a prompt step, when the request that runs the node returns `INCOMPLETE`, then that response carries the session in `sessionData`. By code: `processNodeResponse` stamps the handle on the step as the node completes, before the prompt pauses the flow; `internal/flow/flowexec` `TestProcessNodeResponse_LiftsSessionHandleOntoStep` covers the stamping.

### R2. Sign out an app-native session

**Requirement:** As an app-native client, I want to end the session I hold and be told which one ended, so that I drop it and the user is signed out of every application on the flow.

**Acceptance criteria:**

- **AC2.1:** Given a held session, when the client runs a `SIGNOUT` flow with that `sessionData`, then the flow completes, `clearedSessions` lists the authentication flow's identifier, and a later sign-in presenting the same entry prompts for credentials. `TestAppNativeSignOut_ClearsSession`.
- **AC2.2:** Given a `SIGNOUT` flow that presents no live session, when it completes, then `clearedSessions` still lists the authentication flow's identifier. `internal/flow/executor` `TestClearsWhenNoSession` covers the node's signal; the listing on the response is by code (`flowexec` sets `clearedSessions` from that signal).
- **AC2.3:** Given applications that joined a session, when it is signed out, then each one's token family is revoked and a refresh with any of their refresh tokens fails. By code: ending the session revokes every participant's token family (`revokeFamilies`); `token_family_test.go` `TestSignOut_RevokesEveryGrantOfARejoinedApplication` covers one application signed out through `/oauth2/logout`.

### R3. Reuse a session only when the request allows it

**Requirement:** As a relying party, I want a session reused only on my flow and only when my request does not ask for a fresh sign-in, so that reuse never answers a demand for recent authentication.

**Acceptance criteria:**

- **AC3.1:** Given a live session, when a sign-in on the same flow is made with `prompt=login`, then the user is asked for credentials, and once they authenticate the sign-in joins that session. `prompt_test.go` `TestPromptLogin_ForcesReauthentication`, `device_secret_test.go` `TestCodeExchange_ReturnsDeviceSecretOnReauthentication`.
- **AC3.2:** Given a session authenticated longer ago than a request's `max_age`, or a request with `max_age=0`, when the sign-in runs, then it asks for credentials. `max_age_test.go`.
- **AC3.3:** Given a held session, when an app-native sign-in starts with `maxAge: 0`, then the first step is `INCOMPLETE`, and when it starts with a `maxAge` the session is within, then it completes without a prompt. `TestAppNativeFlow_MaxAgeAsksForAFreshSignIn`.
- **AC3.4:** Given a session that was signed out or has passed its idle or absolute timeout, when a sign-in presents it, then the user is asked for credentials, and a `prompt=none` authorization request presenting it is answered with `login_required`. `session_timeout_test.go` `TestSSOSession_IdleTimeoutForcesReauthentication`, `TestSSOSession_AbsoluteTimeoutForcesReauthentication`; the `prompt=none` answer by code (`checkPromptNone` resolves the session first).
- **AC3.5:** Given a live session of one user presented while another user authenticates, when the sign-in completes, then nothing is saved into that session and the response carries no `sessionData`. `internal/flow/session` `TestSaveCheckpoint_SubjectMismatchSkips`; the Save / Load Session node emits no handle for a skipped save.
- **AC3.6:** Given a session established by a request bound to one resource server, when a later request bound to another resource server reuses it, then the later token carries no permission granted only on the first resource server. `sso_reuse_test.go` `TestSSOReuse_ScopesPermissionsToRequestedResourceServer`.

### R4. Receive a device secret with the authorization code

**Requirement:** As a relying party that signs in through the browser, I want a device secret from the code exchange when I ask for `device_sso`, so that another application of mine can sign the user in without a redirect.

**Acceptance criteria:**

- **AC4.1:** Given an authorization request with `device_sso` and a callback that posted the session the flow started, when the code is exchanged before any posted `expiresIn` runs out, then the response holds `device_secret`, a JWT typed `sso-session+jwt` whose `aud` equals its `iss`, whose `sub` names the user and whose `session_data` lists the posted session. `device_secret_test.go` `TestCodeExchange_ReturnsDeviceSecret`.
- **AC4.2:** Given an authorization request without `device_sso`, or a callback that posted no session, when the code is exchanged, then the response has no `device_secret`. `TestCodeExchange_NoDeviceSecret`.
- **AC4.3:** Given an authorization request with `device_sso` and a callback that posted several sessions, when the code is exchanged before any posted `expiresIn` runs out, then the device secret carries, in the order posted, each entry the callback kept: the first ten whose fields are each 1 to 128 bytes. `TestCodeExchange_CarriesEveryPostedSession`, `internal/oauth/oauth2/utils` `TestKeepDeviceSessions`; that the ten counts kept entries is by code (`KeepDeviceSessions`).
- **AC4.4:** Given a posted entry with a field longer than 128 bytes, when the callback is processed, then the sign-in completes and the entry is not in the device secret. `TestCodeExchange_IgnoresAnOverLongSession`.
- **AC4.5:** Given a callback body over 1 MiB, when it is posted, then it is refused with `400` `invalid_request`, and the same sign-in then completes with a normal callback. `TestCallback_OversizedBodyRefused`.
- **AC4.6:** Given a sign-in with `device_sso` that reuses the browser's session, completes through `prompt=none`, or authenticates again with `prompt=login` or `max_age=0`, when the code is exchanged before any posted `expiresIn` runs out, then the device secret carries that session. `TestCodeExchange_ReturnsDeviceSecretOnSSOReuse`, `TestCodeExchange_ReturnsDeviceSecretOnPromptNone`, `TestCodeExchange_ReturnsDeviceSecretOnReauthentication`, `TestCodeExchange_ReturnsDeviceSecretToAnotherApp`.
- **AC4.7:** Given kept entries that each carry `expiresIn`, when the code is exchanged, then the device secret's `exp` is its `iat` plus the time until the last of them ends, counted from the callback and rounded up to a whole second, and at most the absolute timeout after `iat`, and when every entry has ended while the code's session is still live, no device secret is returned. `TestCodeExchange_DeviceSecretExpiresWithItsSession`, `internal/oauth/oauth2/granthandlers` `TestDeviceSecret_NoneWhenItsSessionsHaveEnded`, and `TestDeviceSecretLifetime` for the absolute-timeout cap.
- **AC4.8:** Given a live session and a device secret, when the device secret is sent as the `id_token_hint` of a `prompt=none` authorization request, then the request is answered with `invalid_request`, since a hint must be typed `JWT`. `internal/oauth/oauth2/authz` `TestCheckPromptNone_IDTokenHintNotAnIDToken`, for other self-issued types.

### R5. Sign in to another application with the device secret

**Requirement:** As a second application on the same authentication flow, I want to exchange the device secret for my own tokens, so that the user is signed in to me without a redirect, in the same session.

**Acceptance criteria:**

- **AC5.1:** Given a confidential client on the session's flow holding the token exchange and refresh token grants, when it exchanges the device secret with `scope=openid`, then the response is `200` with an access token, a refresh token and an ID token whose `aud` is that client and whose `sid` equals the first application's. `token_exchange_device_secret_test.go` `TestTokenExchange_DeviceSecretSignsInAnotherApp`.
- **AC5.2:** Given the same exchange without `openid`, when it succeeds, then no ID token is returned. `TestTokenExchange_NoIDTokenWithoutOpenID`.
- **AC5.3:** Given a public client on the session's flow holding the token exchange grant, when it exchanges the device secret with its `client_id`, then it receives tokens. `TestTokenExchange_DeviceSecretPublicClient`.
- **AC5.4:** Given a client whose authentication flow is not one the device secret carries a session for, when it exchanges the device secret, then the answer is `400` `interaction_required`. `TestTokenExchange_DeviceSecretOfAnotherFlowNeedsInteraction`.
- **AC5.5:** Given a device secret carrying sessions for several flows, when a client exchanges it, then the session for that client's flow is used. `TestTokenExchange_PicksTheSessionOfTheAppsFlow`.
- **AC5.6:** Given a device secret whose callback posted another user's session for the client's authentication flow, when the client exchanges it and the silent flow completes, then the answer is `400` `invalid_grant`. `TestTokenExchange_SessionOfAnotherUserRefused`, `internal/oauth/oauth2/granthandlers` `TestHandleGrant_DeviceSecretMatchesTheUserNotTheTokenSubject`.
- **AC5.7:** Given a device secret exchange that also sends an `actor_token`, or a `requested_token_type` other than the access token type, or a device secret whose signature, issuer, audience or expiry fails, when it is processed, then the answer is `400` `invalid_request` and no flow runs. `internal/oauth/oauth2/granthandlers` `TestHandleGrant_DeviceSecretRequestRefused`, `TestHandleGrant_DeviceSecretInvalidToken`, `internal/oauth/oauth2/tokenservice` `TestValidateDeviceSecret_Rejected`.
- **AC5.8:** Given a client on the session's flow whose flow needs the user after the Save / Load Session node, when it exchanges the device secret, then the answer is `400` `interaction_required`. By code: a flow that returns `INCOMPLETE` is `login_required` from `AuthorizeWithSSOSession` (`internal/oauth/oauth2/authz` `TestAuthorizeWithSSOSession_FlowNeedsUser`), which the handler answers `interaction_required` (`internal/oauth/oauth2/granthandlers` `TestHandleGrant_DeviceSecretAuthorizationErrors`).
- **AC5.9:** Given a client without the token exchange grant, when it presents a device secret, then the answer is `400` `unauthorized_client`. By code: the token service refuses a grant the client does not hold, which `internal/oauth/oauth2/token` `TestProcessTokenRequest_UnauthorizedClient` shows for client credentials.

### R6. Ending a session ends the device secret for its flow

**Requirement:** As a user or an administrator, I want a device secret to stop signing a client in once the session it carries for that client's authentication flow has ended, so that a sign-out, a revocation or removing the user is final for the sessions it ends.

**Acceptance criteria:**

- **AC6.1:** Given a device secret, when the session it carries for the client's authentication flow is signed out and the client exchanges the device secret before its `exp`, then the answer is `400` `interaction_required`. `TestTokenExchange_EndedSessionNeedsInteraction`.
- **AC6.2:** Given a user whose sessions back a device secret, when the user is deleted, then every session of the user ends, so when the session the device secret carries for the client's authentication flow is the deleted user's, the client's exchange before its `exp` is answered with `interaction_required`; when it is another user's live session, the client's exchange before its `exp` is answered with `invalid_grant` if the silent flow completes and `interaction_required` if the flow needs the user. By code: deleting the user ends its sessions, each exchange resolves the session before the flow runs (`checkPromptNone`), and `handleDeviceSecretGrant` answers `interaction_required` when the flow cannot complete without the user and compares subjects when it completes; `session_termination_test.go` `TestTerminateBySubject_UserDeletionEndsSSOSessions` checks that the cookie no longer signs in.
- **AC6.3:** Given tokens a client obtained by exchanging a device secret, with token revocation enabled, when the session is signed out, then a refresh with that client's refresh token fails. By code: the exchange's code carries the token family of the participant the exchange recorded (`mintAuthorizationCode`, `ResolveBinding`), and `Terminate` revokes every participant's family; `token_family_test.go` `TestSignOut_RevokesEveryGrantOfARejoinedApplication` covers the revocation for code grants.
- **AC6.4:** Given a device secret whose `exp` is later than the end of the session it carries for the client's authentication flow, when the client exchanges it after that session passed its idle or absolute deadline and before its `exp`, then the answer is `interaction_required`, and a refresh with a refresh token an earlier exchange issued in that session is answered with `invalid_grant`. By code: every exchange resolves the session with the session service's `Resolve` (`checkPromptNone`) before the flow runs, and the refresh token grant checks the session with `AbsoluteDeadlineForApp` (`liveSessionDeadline`, #7149); `session_timeout_test.go` covers the session ending at each deadline and the refresh refused for a code grant's refresh token.
- **AC6.5:** Given a device secret, when the session it carries for the client's authentication flow is revoked through the session management API and the client exchanges the device secret before its `exp`, then the answer is `400` `interaction_required`. By code: a revocation deletes the session as sign-out does (`terminateSessions`), so the exchange resolves no session; `tests/integration/session/session_revoke_test.go` `TestAdminRevokesSession` covers a revoked session no longer backing SSO.

## Known limitations

| Limitation | Effect |
|---|---|
| The cookie stays in the flow engine | The handler still sets the cookie for app-native callers that receive a new session. Moving it to a Gate backend is tracked in #5698 |
| `interaction_required` starts over | A client answered `interaction_required` starts a new sign-in at `/oauth2/authorize`; resuming the paused flow is a follow-up named in #6144 |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-02 | Initial specification, as built in #6182, #6227, #6245, #6884, #6956, #7072 and #7138. |
| 0.2 | 2026-12-07 | Adjusted to #7149: access and refresh tokens from the code grant and the device secret exchange expire no later than the session's absolute deadline, a code whose session has ended, or an exchange whose session ends between the flow and issuance, is refused with `invalid_grant`, and the refresh grant's session check is `AbsoluteDeadlineForApp`. |
| 0.3 | 2026-12-09 | Adjusted to #7197 and #7183: the subject check on save is `belongsToAnother` in `SaveCheckpoint`, a session the feature starts or ends is audited with `session.create` and `session.terminate`, and a revocation through the session management API may name an agent. |
| 0.4 | 2026-12-10 | Adjusted to #7221: an application's own RFC 7009 revocation of its grant's token family takes it out of the session, which continues. |
