# OIDC Back-Channel Logout Threat Model

This model covers OpenID Connect Back-Channel Logout 1.0 in ThunderID: the `sid` claim carried on ID and refresh tokens, the `backchannel_logout_uri` registered by an application, the listener that observes SSO session termination, and the outbound delivery of logout tokens to relying parties.

## Overview

Back-channel logout turns a session termination at ThunderID into a server-to-server notification at every application that joined the session. Three mechanisms make it up. The SSO session's `SESSION_ID` is published as the `sid` claim so a relying party can name the session that ended. A listener registered through the session service's termination hook is called after the terminating transaction commits, carrying the session id, the subject id, and the participant list. For a revocation through the session management API, the listener reads each participant's client, queues a delivery for each application that registered a `backchannel_logout_uri`, and records how it asked each application, which the revocation returns to its caller. Any other termination is queued whole, and the worker reads each client. A bounded in-process queue and worker pool then mint one logout token per queued delivery, POST it, and record the outcome. An application signed in under several organization units has a participant row for each, and is still notified once.

The security-relevant shift is direction. The OAuth surface a relying party touches today is inbound: a client calls, the server answers. This one is outbound. ThunderID dials a host named in a client's own registration, from inside the deployment's network, on a schedule an end user triggers. That single fact drives most of what follows: the address policy for the registered URI, the refusal to follow redirects, the bounds on concurrency and retry, and the residual risks at the end of this document.

Cross-cutting concerns covered elsewhere: JWT signing, key management, and JWE encryption at the system JOSE layer; client authentication and the authorization code flow; token family issuance and revocation; RP-Initiated Logout's client resolution and post-logout redirect validation; the permission model behind the application management API and Dynamic Client Registration. These are trust inputs here, not re-analysed.

## Scope

This model covers:

- Publication of the SSO session id as the `sid` claim on ID tokens and refresh tokens.
- Registration and validation of `backchannel_logout_uri` through the Console, the application management API, and Dynamic Client Registration.
- Observation of session termination through `session.TerminationListener`, on the sign-out path (`Terminate`), the administrative subject-revocation path (`TerminateBySubject`), an application's removal or suspension (`DetachApplication`), and the session management API (`RevokeSession`, `RevokeSubjectSessions`, `RevokeOwnSession`, and `RevokeOwnSessions`).
- Queueing, dispatch, retry, and graceful-shutdown drain in the back-channel dispatcher.
- Minting of the logout token, including its signing and optional encryption.
- The outbound HTTP POST to the relying party's registered endpoint and the handling of its response.
- The audit and observability records produced per delivery attempt.
- The `backchannel_logout_supported` and `backchannel_logout_session_supported` discovery metadata.

Out of scope (see the referenced companion models or the owning area):

- Signature generation, key rotation, and JWE primitives. Owned by the system JOSE layer; used here unchanged through `jwtService.GenerateJWT` and `jweService.Encrypt`.
- Session establishment, the session cookie handle, idle and absolute deadlines, and the cleanup procedures. Owned by the session area.
- Token family revocation on logout, and criteria revocation on subject-wide termination. Owned by the token revocation area. Back-channel delivery neither performs nor depends on revocation.
- End session endpoint client resolution, `id_token_hint` verification, and post-logout redirect URI validation. Owned by RP-Initiated Logout, which shipped earlier.
- The permission check that gates application configuration changes and Dynamic Client Registration. Trust input here.
- What a relying party does with a logout token after validating it. Covered by the adopter guide, not defensible from the OP.
- Front-Channel Logout 1.0, Session Management 1.0, and SAML Single Logout.
- Notification on session expiry, which this design does not implement.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    ADMIN[Administrator or DCR registrant]
    RPA[Initiating RP]
    USER[Signed-in user<br/>own sessions]
    RPB[Participating RP<br/>backchannel_logout_uri]
    HOST[Any host the registrant names<br/>internal hosts only when allow_private_addresses is true]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    ES[end_session_endpoint<br/>flow sign-out]
    ADMFLOW[Administration flow<br/>subject revocation]
    SMAPI[Session management API<br/>session revocation]
    SESSVC[session.Service<br/>Terminate / TerminateBySubject / revocations]
    TL[TerminationListener]
    Q[bounded queue and bulk backlog<br/>worker pool]
    MINT[logout token builder<br/>token service]
    DEL[delivery client<br/>timeout, no redirects, retry]
    CFG[(OAUTH_INBOUND_PROFILE)]
    SESS[(SESSION<br/>SESSION_PARTICIPANT)]
    OBS[observability bus and logs]
  end
  ADMIN -->|HTTPS: register backchannel_logout_uri| CFG
  RPA -->|HTTPS: end_session| ES
  ES --> SESSVC
  ADMFLOW --> SESSVC
  ADMIN -->|HTTPS: DELETE /sessions| SMAPI
  USER -->|HTTPS: DELETE /users/me/sessions| SMAPI
  SMAPI --> SESSVC
  SESSVC --> SESS
  SESSVC -->|after commit| TL
  TL --> Q --> MINT
  MINT --> CFG
  MINT --> DEL
  DEL -->|HTTPS or HTTP: POST logout_token| RPB
  DEL -.->|same POST, private only if allow_private_addresses is true| HOST
  DEL --> OBS
```

The trust boundary sits at the deployment edge. Everything inside it is ThunderID code and storage. Two things cross it in the direction that is new for this feature: the registered URI comes in from a registrant, and the logout token goes out to whatever that URI names. Other outbound calls exist, to federated identity providers, but their destinations are set by an administrator configuring a connection. This one can also be set by a client registering itself. By default it is guarded like `jwks_uri` on the same profile: `server.allow_private_addresses` is false, so private hosts are rejected at registration and refused at connect time by the SSRF-safe dialer. Operators whose relying parties sit on internal networks can disable the guard by setting `server.allow_private_addresses` to `true`. That decision is recorded in alternative A6 of the design, and the guard-off case is carried as a residual risk here.

### Components

| Component | Task |
| --- | --- |
| `sessionExecutor` | Publishes the SSO session id on flow runtime data, so it can reach the auth assertion. Adds the key to `requestScopedSnapshotDenyList` so a replayed snapshot cannot carry a stale session id |
| `authAssertExecutor` and the authorization code | Carry `sid` from the flow to the OAuth layer beside the token family id |
| ID token builder and refresh token grant | Stamp `sid` into the ID token, and carry it on the refresh token so a refreshed ID token keeps the same value |
| `session.Service` | Owns the terminating transaction and the participant list. Calls the listener after commit, never inside the transaction, and never with I/O of its own |
| `TerminationListener` | For a revocation, reads each participant's OAuth profile, offers a delivery for each one with a registered URI to the queue without blocking, and records on the event how it asked each application. Any other termination is offered to the queue whole. Its only I/O is a revocation's read |
| Dispatcher | Bounded channel plus fixed worker pool. Runs the queued deliveries, reads each profile before the first attempt and again after a failed read, bounds concurrency with a global semaphore of which each relying party may hold a quarter, and drains on graceful shutdown |
| Logout token builder | `BuildLogoutToken` in the token service. Builds the claim set with `sub` set to the subject id, signs with the client's ID token algorithm, and encrypts through the same helper as the ID token when the client negotiated ID token encryption |
| Delivery client | One POST per attempt with a per-attempt timeout, a redirect policy that refuses to follow 3xx, a capped response drain, and classified retry with backoff |
| Client configuration validation | Rejects a relative URI, a URI with no host, userinfo, a fragment, a wildcard, plain HTTP for a public client, and, while `server.allow_private_addresses` is off, a private host |
| Observability and logging | One event per participant with a registered URI, unless the URI is removed before the first attempt, and one structured warning line for each delivery that fails, carrying no token and no subject attributes. Retries and successful deliveries log only at debug |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Signs out of one application, revokes their own sessions through the session management API, or has their sessions revoked by an administrator | None over this feature; the trigger only |
| Participating relying party | An application that joined the SSO session and may have registered a back-channel logout URI | Receives a logout token scoped to itself |
| Administrator | Configures `backchannelLogoutUri` through the Console or the application management API, revokes sessions through the session management API, and suspends applications and agents | Application configuration permission; `org:session:delete` or `system` to revoke sessions; `system:app:update` or `org` to suspend an application, and `system:agent:update` or `org:agent:update` to suspend an agent |
| DCR registrant | Registers a client through `POST /oauth2/dcr/register`, supplying `backchannel_logout_uri` | System permission, unless the deployment set `oauth.dcr.insecure` |
| Operator | Deploys ThunderID and owns `oauth.logout.backchannel` configuration, network egress policy, and log retention | Deployment configuration |
| Network observer | Positioned between ThunderID and a relying party's endpoint | Observation, and modification absent TLS |
| Malicious or compromised relying party | A registered application whose endpoint is attacker controlled, or whose configuration an attacker can edit | Whatever its own registration grants |

#### Entitlement matrix

| Actor | Register a back-channel logout URI | Receive a logout token | Trigger a notification | Read delivery outcomes |
| --- | --- | --- | --- | --- |
| End user | [No] | [No] | [Yes], by signing out or revoking their own sessions | [No] |
| Participating relying party | [Yes], for itself through DCR | [Yes], only tokens with its own `aud` | [Yes], by calling the end session endpoint | [No] |
| Administrator | [Yes] | [No] | [Yes], by revoking a subject's sessions, a session or a user's or an agent's sessions through the session management API, or by suspending an application or an agent | [Yes], through observability events and logs |
| DCR registrant | [Yes], for the client it registers | [Yes], for that client | [No] | [No] |
| Operator | [Yes] | [No] | [No] | [Yes] |
| Network observer | [No] | [Yes], only where the endpoint is plain HTTP | [No] | [No] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Relying party back-channel endpoint | The host named by `backchannel_logout_uri`. ThunderID authenticates itself to it only by the signature on the logout token. It does not authenticate the endpoint beyond TLS, and where the registrant chose HTTP there is no authentication of the peer at all. Whether the logout token is validated correctly is the relying party's obligation, documented in the adopter guide |
| System JOSE layer | `jwtService.GenerateJWT` for signing and `jweService.Encrypt` for encryption, including key selection and rotation. Owned by the JWT and key management area |
| `syshttp` HTTP client | `NewHTTPClientWithoutRedirects` on the injected `OutboundClientFactoryInterface`: transport, TLS minimum version from server configuration, the caller's timeout, and a redirect policy that returns 3xx instead of following it. While `server.allow_private_addresses` is off, which is the default, delivery dials through the package's SSRF-safe dialer, which refuses any loopback, link-local, private (RFC 1918 and IPv6 unique-local), shared (`100.64.0.0/10`), "this network" (`0.0.0.0/8`), IETF protocol assignment (`192.0.0.0/24`), benchmarking (`198.18.0.0/15`), multicast, reserved (`240.0.0.0/4`, including `255.255.255.255`), local-use NAT64 (`64:ff9b:1::/48`) or unspecified address, or a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`) address that embeds one of those IPv4 addresses; `IsPrivateHost` shares that check with the dialer for the registration check |
| Observability bus | Delivery of `BACKCHANNEL_LOGOUT_DELIVERED` and `BACKCHANNEL_LOGOUT_FAILED` events to whatever sink the operator configured. Retention and access control are the operator's |
| Runtime persistent database | `SESSION_PARTICIPANT` is the notification set and `OAUTH_INBOUND_PROFILE` holds the registered URI. Both are reused without schema change |

## Threats and mitigations

### Out-of-scope interactions and risks

- Forgery or misuse of the signing key, and failure of key rotation. Owned by the JWT and key management area; the logout token uses that layer without extension beyond caller-supplied JWE protected headers, which cannot replace the computed ones.
- Bypass of the permission check on application update or Dynamic Client Registration. Owned by the application management and DCR areas. This model takes "the registrant is authorized" as a trust input and analyses what an authorized registrant can then cause.
- Revocation of access and refresh tokens on logout. Owned by the token revocation area. No control here depends on it, and no failure here affects it.
- Compromise of the relying party itself, or of the network between ThunderID and a relying party that registered an HTTPS endpoint with a valid certificate.
- The deployment's own egress policy. Where a deployment needs the delivery client confined to a set of destinations, that is a network control the operator applies, and this model records it as the compensating control for the address policy rather than implementing it.

### Interactions

#### 01: Publishing the SSO session id as `sid`

**Description**

The SSO session's `SESSION_ID` is published on flow runtime data by the session executor, copied onto the auth assertion beside the token family id, carried on the authorization code, stamped into the ID token, and carried on the refresh token so a refreshed ID token keeps the same value. The value is the internal `SESSION_ID`, not the session `HANDLE_ID`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user's login flow | Session executor, auth assertion, authorization code | ID token and refresh token held by the relying party |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant SE as Session executor
  participant AA as Auth assertion executor
  participant AZ as Authorization service
  participant TS as Token service
  participant RP as Relying party
  SE->>AA: RuntimeData[ssoSessionId]
  AA->>AZ: assertion with sid beside tfid
  AZ->>TS: authorization code carrying SessionID
  TS->>RP: ID token with sid, refresh token carrying sid
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | An opaque session identifier. It names a session but confers no ability to use one |
| Communication medium | [M-NT], [M-IN] | In process to the token service, then over the network inside the token response |
| Transport security | [TLS] | The token endpoint response, on the deployment's own listener |
| Authentication | The client authentication and code exchange that precede issuance | |
| Accessibility | [Restricted] | Delivered only to the client that redeemed the code |
| Authorization and Access Control | Only session-bearing flows produce a `sid`; token exchange and client credentials produce none, and CIBA produces one only when its flow ran a session step | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | The claim carries the session `HANDLE_ID`, which is the cookie value and a bearer credential, so every relying party that receives an ID token can resume the user's SSO session and impersonate them at every other application | [No] | `sid` is the internal `SESSION_ID`, a UUIDv7 that confers nothing. Sessions are resolved only by the handle from the cookie transport. The session management API's revoke routes take a session id to name a session, but only for a caller already allowed to revoke it, and no flow input or sign-in lookup takes one. The three places that read the `sid` claim, the auth assertion, the CIBA assertion, and the refresh token, all tokens ThunderID issued and verified, only copy it onto the next ID token. The choice is recorded in alternative A3, and the comment on `Session.SessionID` is updated to say the value is published |
| 2 | [Tampering] | A `sid` copied out of a replayed flow snapshot names a session other than the one now in force, so a later termination notifies relying parties about a session they were never part of, or fails to notify about the one they were | [No] | The runtime key is added to `requestScopedSnapshotDenyList`, the same treatment the token family id already receives, so the value is republished after replay rather than restored from the snapshot |
| 3 | [Information Disclosure] | A session identifier reaches a resource server through the access token, widening the set of parties that can correlate a user's activity to one session | [No] | Access tokens deliberately carry no `sid`. The token family design keeps session identifiers off resource-server-facing tokens, and nothing in delivery needs one there |
| 4 | [Privacy Risk] | Every application in a session receives the same `sid`, so two relying parties that compare notes can establish that a given user's sessions at both are the same session, which is a correlation handle beyond the individual application | [Yes] | The same parties already share `sub`, since discovery advertises only the `public` subject type, so `sid` adds no new linkage today. It would become the residual linkage if pairwise subject identifiers were introduced. both token builders in the token service would need the same pairwise derivation, and a per-participant `sid` is the mitigation available at that point. Recorded as a residual |
| 5 | [Operational Risk] | An ID token issued before this feature shipped carries no `sid`, so a relying party holding such a token cannot match the logout token it later receives and ignores a legitimate logout | [No] | Every session has a `SESSION_ID`, so the logout token always carries `sid` and always carries `sub`. A relying party with a pre-upgrade token matches on `sub` or ignores the notification, which is exactly today's behaviour for that session and no worse |
| 6 | [Security Risk] | A synthetic `sid` is issued for an authorization with no SSO session, promising a notification that no termination can ever produce | [No] | A flow with no session nodes publishes no `sid`. Only sessions that can be terminated are named |

#### 02: Registering the back-channel logout URI

**Description**

An administrator sets `backchannelLogoutUri` on an application through the Console or the management API, or a client supplies `backchannel_logout_uri` during Dynamic Client Registration. `validateBackchannelLogoutURI` runs inside `validateOAuthProfile` for every path. The URI must parse, carry a scheme and a host, and carry no userinfo, no fragment (not even an empty one), and no wildcard. Plain HTTP is accepted only for confidential clients. While `server.allow_private_addresses` is off, which is the default, `localhost`, `*.localhost`, and IP literals the SSRF-safe dialer refuses (any loopback, link-local, private (RFC 1918 and IPv6 unique-local), shared (`100.64.0.0/10`), "this network" (`0.0.0.0/8`), IETF protocol assignment (`192.0.0.0/24`), benchmarking (`198.18.0.0/15`), multicast, reserved (`240.0.0.0/4`, including `255.255.255.255`), local-use NAT64 (`64:ff9b:1::/48`) or unspecified address, or a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`) address that embeds one of those IPv4 addresses) are rejected. The check runs on create and update for every path.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator or DCR registrant | Console, application service, inbound client validation | `OAUTH_INBOUND_PROFILE` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator or registrant
  participant S as Application or DCR service
  participant V as validateBackchannelLogoutURI
  participant D as OAUTH_INBOUND_PROFILE
  A->>S: create or update with backchannelLogoutUri
  S->>V: validate OAuth profile
  V->>S: accept, or APP-1024 naming the failed rule
  S->>D: persist profile JSON
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | The URI is configuration, not a secret |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | On the management API and Console listener |
| Authentication | Management API authentication; DCR requires a system permission unless `oauth.dcr.insecure` is set | |
| Accessibility | [Restricted] for the management API and Console; [Public] for the DCR endpoint when `oauth.dcr.insecure` is set | |
| Authorization and Access Control | Application configuration permission, or the DCR system permission | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Security Risk] | A registrant names an address inside the deployment's network, and ThunderID performs a POST against it from a network position the registrant does not have, reaching a metadata service, an admin port, or a neighbouring service | [No] by default, [Yes] when `server.allow_private_addresses` is `true` | `server.allow_private_addresses` is false by default: registration rejects `localhost` and IP literals the SSRF-safe dialer refuses, and delivery dials through the SSRF-safe dialer, so a hostname resolving to a private address is refused at connect time too. An operator with relying parties on internal networks may set `server.allow_private_addresses` to `true`, which disables the guard, accepting the exposure recorded in alternative A6. The setting is server-wide, so an operator who turns it on for another reason, such as an internal SMTP relay or identity provider, also opens back-channel logout URIs to private hosts, including those Dynamic Client Registration accepts. It is then bounded: the request is a fixed `application/x-www-form-urlencoded` body holding a signed JWT the registrant cannot shape, the response is drained to a small cap and discarded so nothing is read back, redirects are never followed, and the request only fires when a real session terminates. Registration requires an authorized principal unless `oauth.dcr.insecure` is set. Residual below |
| 2 | [Denial of Service] | A registrant names a third party's address, making ThunderID an unwitting source of POST traffic at a victim it has no relationship with | [Yes] | Bounded by construction rather than by filtering: one POST per participating application per termination, at most `max_attempts` attempts with exponential backoff from `retry_delay`, and a global `max_in_flight` semaphore across the dispatcher. The volume is therefore capped by real logout volume, not by anything the registrant controls: one termination yields at most participants times `max_attempts` POSTs, and to raise the participant count an attacker has to sign in to that many applications, each with its own registered URI, so the fan-out cannot be grown cheaply. `queue_size` bounds pending terminations. Every attempt is recorded with the client id and app id, so the source of the traffic is attributable. Residual below |
| 3 | [Information Disclosure] | A plain HTTP endpoint is registered, so the logout token, which carries `sub` and `sid`, crosses the network in the clear and a network observer learns the subject identifier and that their session ended | [Yes] | Accepted for confidential clients only, the condition section 2.2 of the specification attaches to HTTP, and enforced at registration: a client whose `PublicClient` flag is set must register HTTPS. The token is signed, so what HTTP costs is confidentiality, not integrity. The guide recommends HTTPS for anything outside a private network. Residual below |
| 4 | [Tampering] | An actor who can edit an application's configuration repoints `backchannelLogoutUri` at a host they control and starts receiving logout tokens for that application's sessions, learning which subjects use the application and when they sign out | [No] | The change requires the application configuration permission, the same permission that already controls redirect URIs and client secrets, so this actor has strictly greater capabilities by other means. Each token is minted with `aud` set to that client, so nothing belonging to another application is disclosed. Detection depends on the change being audited; see threat 5 |
| 5 | [Repudiation] | An endpoint is repointed and later repointed back, and the audit trail records that the application was updated without recording what the URI was before, so the interval cannot be reconstructed during an investigation | [Yes] | Application configuration changes are audited as events but do not record an old-to-new difference. This is a pre-existing gap in the application service rather than something introduced here, but a back-channel endpoint is a high-value field to repoint. Recorded as a residual with a pointer to checklist item 14 |
| 6 | [Security Risk] | A wildcard or a fragment in the registered URI causes ThunderID to dial a host the registrant did not pin, or to send a request whose target differs from what was reviewed | [No] | Any `*` anywhere is rejected, a fragment is rejected, and the URI must be absolute with a scheme and a host. A wildcard in a URI that ThunderID dials is either meaningless or a request to post tokens somewhere unpinned |
| 7 | [Security Risk] | A relying party registers `backchannel_logout_session_required` and concludes that setting it changes what ThunderID sends | [No] | The parameter is not accepted: every logout token carries `sid`, so it could never change delivery. It is ignored at registration, as RFC 7591 section 2 permits, so relying party libraries that send it still register |

#### 03: Observing session termination

**Description**

`Terminate`, `TerminateBySubject`, and the session management API's revocations notify the listeners registered through the session service's termination hook after their transaction commits, passing the session id, subject id, participant list, and termination reason, and, for a termination that reports what it did, a recorder. For a revocation, the listener reads each participant's OAuth profile, records on the recorder whether it queued a sign-out request for the application, the application takes none, or the request couldn't be queued, and offers the deliveries to the queue. A sign-out or subject revocation carries no recorder, so the listener only offers each application to the queue, and the worker reads the profiles. Its only I/O is a revocation's profile read. All three take the participant list from the rows their participant deletes return inside the transaction, so none reads the participants separately, except that a revocation confined to an organization unit first reads them in one query to check the unit. `Terminate` and the revocations revoke the token families of the same rows, and the revocations notify with the reason `session_revocation`. An application's suspension detaches it from each session it took part in and calls the listener for each, naming only its participation, with the reason `application_suspended`. A session continues for the others, and one it was the only participant of ends, which is announced like any other termination.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Sign-out flow or administration flow | `session.Service`, `SESSION_PARTICIPANT` | `TerminationListener` and the dispatch queue |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant F as Sign-out flow, administration flow, or session management API
  participant S as session.Service
  participant D as Runtime persistent store
  participant L as TerminationListener
  participant Q as Dispatch queue
  F->>S: Terminate / TerminateBySubject / session revocation
  S->>D: delete session rows, returning the participants, then revoke their families (not TerminateBySubject)
  D->>S: commit
  S->>L: OnEvent(TerminatedSession{sid, sub, participants, reason, recorder on a revocation})
  L->>L: on a revocation, read each participant's OAuth profile
  L->>Q: non-blocking offer of the deliveries
  L->>S: on a revocation, record requested, not_supported or failed for each application#59; then return
  S->>F: termination result
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The participant list and subject id describe which applications a user was signed in to |
| Communication medium | [M-IN] | In process only |
| Transport security | [Not Encrypted] | In-process call inside the trust boundary |
| Authentication | The termination path that reached the service is already authenticated | |
| Accessibility | [Internal] | Not reachable from outside the process |
| Authorization and Access Control | Registered through the termination hook at the composition root; no registered listener means the feature is off | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Denial of Service] | A notification problem, such as a saturated queue or a slow endpoint, blocks or fails the user's logout, so a user who wants to sign out cannot | [No] | The listener is called after commit and never waits on the queue: it offers a termination without blocking, and hands a bulk termination, from a call that ends many sessions, such as the user's own `DELETE /users/me/sessions`, to a backlog of the dispatcher's own. Only a revocation reads each participant's profile first, from the same configuration store sign-in reads, so a slow store delays a revocation's response by up to `request_timeout` for each revoked session, while a sign-out reads nothing. Nothing outbound is waited on. The session is already gone before anything outbound happens, so a failed read or a dropped notification cannot fail a logout: a failed read still queues the delivery, and a dropped one is recorded. A panic in the listener is recovered and logged, leaving the logout result untouched |
| 2 | [Spoofing] | Relying parties are told a session ended when the terminating transaction actually rolled back, so they tear down live sessions and users are signed out of applications they never left | [No] | The listener runs only after `Transact` returns successfully. A failed transaction deletes nothing, revokes nothing, and produces no listener call |
| 3 | [Repudiation] | Administrative subject revocation is not observed, so revoking a user's sessions leaves every relying party's local session alive and the administrator believes the user was signed out everywhere | [No] | `TerminateBySubject` calls the listener once for each session it removed, so a session that a concurrent termination already deleted is not notified a second time. That path revokes no token families, because a subject criterion already covers the tokens, but no token revocation touches a relying party's local session, so it must notify, and it does |
| 4 | [Operational Risk] | A participant that joins while the session is being terminated is never notified, so one application keeps a session that ThunderID considers ended | [No] | Every whole-session termination takes the participant list from the rows its participant delete returns, so the call that removes a live session notifies every participant still in the session when its delete runs, including one that joins after the session was read. A sign-in records its participant in a transaction that first locks the session row, so such a delete either waits for that write and then deletes and notifies the participant with the rest, and revokes its family where it revokes theirs, or has already removed the session, and the sign-in finds it gone and writes no row there, as it does for a session that expired while it waited, judged on the row it locked: one that reused the session fails, and one that authenticated goes on as a sign-in without SSO, with a token family of its own. An application's removal or suspension and an RFC 7009 revocation lock the session against every writer before they read its participants, so a racing sign-in either joined first, and the session continues while any participant is left, or waits, and then finds the session gone if it ended, or joins it if it continues. A sign-in of a suspended application that joins this way before the hold is written is a residual risk. `TerminateBySubject`, an application's removal or suspension and an RFC 7009 revocation notify nothing for a session that had already expired, judged on the row they delete, since expiry never notifies |
| 5 | [Information Disclosure] | The session package takes a dependency on the OAuth layer to build the notification, spreading protocol and client knowledge into the session core and widening what a defect there can reach | [No] | The listener is the generic `Listener[T]` from the system `eventlistener` package, which the session package only aliases, and every protocol-shaped concern sits behind it in `oauth2/logout/backchannel`. The session package learns nothing about clients, tokens, or HTTP: the listener reports only a status and a channel name per application, through a recorder interface the session package defines |
| 6 | [Denial of Service] | A subject holding a large number of sessions makes collecting their participants expensive enough to slow the revocation path | [No] | The participants come back from the participant delete each session already runs, so collecting them adds no query. A revocation confined to an organization unit reads them once first, in one query keyed by the set of session ids, to check the unit |
| 7 | [Spoofing] | Two nodes terminate the same session at the same moment, for example a sign-out racing a subject revocation, and both notify, sending each relying party two logout tokens | [No] | The listener is called only when the terminating transaction's delete actually removed the session row; the node whose delete affected no row stays silent. A duplicate that slipped through would still be harmless, because a relying party ignores a logout for a session it has already ended |
| 8 | [Information Disclosure] | A revocation's response tells its caller which applications registered a back-channel logout URI, revealing client configuration to a user or an administrator who can't read applications | [No] | The response carries only whether a request was made, per application the caller's own listing already shows by name and logo, never the URI or any other client setting. The user needs exactly this to know which applications to sign out of themselves, and an administrator needs it to follow up with an application's owner |
| 9 | [Repudiation] | A suspended application keeps its local sessions, so users stay signed in to it while the administrator believes its access ended | [No] | A suspension detaches the application from every session it took part in, revokes the token family of each participant it takes out, and calls the listener for each session it left, naming only its participation, so the application is asked to sign each subject out. It reads the rows under the session's lock, so it takes out every row the application holds there, including one a sign-in recorded just before. A sign-in that records after the detachment, before the hold is written, can rejoin a session that continues, and a token it gets after the suspension's cutoff stays valid (see Residual risks). An application that registered no URI isn't asked, which the audit records as `not_supported`, and a lost notification is covered under Lost notifications. A removed application isn't asked, since its registration is gone when the worker reads it |

#### 04: Minting the logout token

**Description**

For each participant with a registered URI, a worker mints a fresh logout token per attempt: `aud` set to the client id, `sid` set to the terminated session id, `sub` set to the subject id, an `events` member carrying the back-channel logout event URI, a UUIDv7 `jti`, and `typ` of `logout+jwt`. Issuer and signing algorithm come from the same `ResolveTokenConfig` the ID token builder uses. If the client negotiated ID token encryption, the signed token goes through the JWE step with `iss` replicated in the JWE header.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Dispatcher worker | Actor provider, token service, JWT service, JWE service | Logout token for one client |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant W as Dispatcher worker
  participant C as Actor provider
  participant T as Token service
  participant J as JWT service
  participant E as JWE service
  W->>C: GetOAuthClientByID(appID)
  C->>W: client with URI, algorithm, encryption settings
  W->>T: BuildLogoutToken(client, sub, sid)
  T->>J: GenerateJWT(sub, iss, validity, claims, logout+jwt, alg)
  J->>T: signed logout token
  T->>E: Encrypt with iss in header, only if negotiated
  E->>T: encrypted logout token
  T->>W: logout token
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The token names a subject and a session, and is a valid credential for causing a logout at the relying party |
| Communication medium | [M-IN] | Minting is in process; transmission is interaction 05 |
| Transport security | [Not Encrypted] | In process. Transport protection is interaction 05; JWE, where negotiated, is end-to-end |
| Authentication | The signature is how ThunderID authenticates itself to the relying party | |
| Accessibility | [Restricted] | One token per client, audience scoped |
| Authorization and Access Control | `aud` is the single client id; profile resolution is by participant app id | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Spoofing] | A logout token captured at a relying party is replayed to ThunderID as an `id_token_hint`, suppressing the end-user sign-out confirmation and driving a logout the user did not ask for | [No] | Every `id_token_hint` check accepts only `typ: JWT`, and the logout token carries `typ: logout+jwt`, so it is rejected before its claims are used. The end session endpoint checks this in `clientIDFromIDTokenHint` (`backend/internal/oauth/oauth2/logout/service.go`). The authorization endpoint applies the same check to a `prompt=none` hint in `subjectFromIDTokenHint` (`authz/service.go`), and CIBA in `validateIDTokenHint` (`ciba/service.go`), so a logout token cannot name the subject of a silent authorization or a CIBA request either. All three also refuse a refresh token minted before `rt+jwt`, which shares the generic type, by its `access_token_sub` claim |
| 2 | [Spoofing] | A logout token is accepted by a relying party as an ID token, letting an attacker who can deliver one establish a session rather than end one | [No] | The specification forbids `nonce` in a logout token precisely so a lax relying party cannot mistake one for an ID token. A `nonce` is never added, and a test asserts its absence rather than relying on inspection. `typ` and the `events` member distinguish the two for any relying party that checks them |
| 3 | [Information Disclosure] | A token minted for one application is delivered to another, disclosing that a subject used an application to a party with no relationship to it | [No] | One token is minted per participant, with `aud` set to that client id and the token sent only to that client's registered URI. A relying party validating `aud`, as the specification requires, rejects anything else |
| 4 | [Tampering] | The logout token's `sub` differs from the `sub` that relying party saw in its ID token, so it cannot match the notification to a local session and silently ignores every logout | [No] | Both tokens carry the subject id unchanged, and discovery advertises only the `public` subject type. If pairwise subject identifiers are introduced, both builders in the token service must derive `sub` the same way |
| 5 | [Spoofing] | A relying party accepts an unsigned or weakly signed logout token, so anyone who can reach its endpoint can force logouts for arbitrary subjects | [No] | The algorithm comes from the same `ResolveTokenConfig` the ID token builder uses, so a client that selected its own `id_token_signed_response_alg` receives logout tokens it can verify with the key it already trusts, and the algorithm policy is the ID token's policy. Validation obligations on the relying party side are stated in the adopter guide |
| 6 | [Information Disclosure] | A client that negotiated ID token encryption receives an unencrypted logout token, so `sub` and `sid` travel in the clear against that client's explicit configuration | [No] | The signed token goes through the same JWE step the ID token builder applies whenever encryption is configured, with `iss` replicated in the JWE header as section 2.4 recommends. The specification says such a relying party should reject an unencrypted logout token, so signing only would break exactly the clients that asked for more |
| 7 | [Denial of Service] | A retry carries a token that expired during backoff, or one signed with a key that has since rotated, so every retry fails validation and the retry budget is spent achieving nothing | [No] | A fresh token is minted per attempt, with a new `jti` and a new validity window. That also avoids a relying party tracking `jti` rejecting the retry as a replay, which minting once would cause |
| 8 | [Security Risk] | A long-lived logout token captured in transit stays usable, so an attacker can force a logout well after the fact | [No] | Default validity is 120 seconds, the maximum the specification recommends, and is deployment configurable. The worst outcome of a successful replay inside that window is a forced sign-out at one relying party, which is a nuisance rather than an access gain. Inside the window, detecting a replay is the relying party's obligation: every token carries a unique `jti`, and section 2.6 of the specification requires the relying party to reject one it has already seen. Replay at a different relying party is not possible, because `aud` is the single client id the token was minted for |
| 9 | [Elevation of Privilege] | A logout token captured at a relying party is presented to the token exchange endpoint as a `subject_token` of type `jwt` or `id_token`, and ThunderID exchanges it for a new token about that subject | [No] | Token exchange checks the `typ` of a subject or actor token before any signature work. An ID-JAG or a logout token is refused whatever its issuer. A token ThunderID issued itself must also be on an allowlist (`JWT`, `at+jwt`, `application/at+jwt`), so a token type added later is refused by default rather than needing its own rejection. Access token validation and refresh token validation reject a logout token on type already, and the `id_token_hint` checks are threat 1. The logout token is therefore accepted nowhere ThunderID expects an ID, access, or refresh token |

#### 05: Delivering the logout token

**Description**

The worker POSTs `logout_token=<JWT>` as `application/x-www-form-urlencoded` to the registered URI, with a per-attempt timeout, a redirect policy returning `http.ErrUseLastResponse`, and a capped response drain. 200 and 204 are success. Connection errors, timeouts, 5xx, and 429 are retryable with exponential backoff from `retry_delay`, honouring a `Retry-After` on 429 up to the longest wait of that schedule. While `server.allow_private_addresses` is off, the connection goes through the SSRF-safe dialer. Any other status, including a 2xx other than 200 and 204, any 3xx and any other 4xx, fails immediately. Concurrency across the dispatcher is bounded by `max_in_flight`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Dispatcher worker | `syshttp` client, network | Relying party back-channel logout endpoint |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant W as Dispatcher worker
  participant H as HTTP client
  participant RP as Relying party endpoint
  W->>H: POST logout_token, per-attempt timeout
  H->>RP: application/x-www-form-urlencoded
  RP->>H: 2xx, 4xx, 5xx, 429, or 3xx
  H->>W: status, body drained to a cap and discarded
  W->>W: classify, back off and retry, or settle
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The token in transit carries `sub` and `sid` |
| Communication medium | [M-NT] | Outbound from inside the trust boundary |
| Transport security | [TLS] where the registrant chose HTTPS, [Not Encrypted] where a confidential client chose HTTP | Minimum TLS version comes from server configuration. The HTTP case is the accepted deviation in interaction 02 threat 3 |
| Authentication | ThunderID authenticates to the relying party by the token signature. The peer is authenticated only by TLS, and not at all over HTTP | |
| Accessibility | [Public] | The destination is whatever the registrant named |
| Authorization and Access Control | Destination fixed by registration; no per-request destination input exists | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Lateral Movement] | The endpoint answers 3xx and the client follows it, turning the POST into a GET at a host that was never registered and placing the request at an address outside the registrant's pinned destination | [No] | The redirect policy returns `http.ErrUseLastResponse`, so a 3xx is never followed and is classified as a terminal failure. This closes the redirect path to both an unregistered host and the method downgrade that would carry the request into a URL |
| 2 | [Information Disclosure] | The relying party's response body is read into the dispatcher, so a hostile endpoint can return an unbounded or crafted body and either exhaust memory or feed data into ThunderID's processing | [No] | The response body is drained up to a small cap and discarded without parsing. Only the status code influences behaviour, and `Retry-After` on a 429 only within a cap |
| 3 | [Denial of Service] | A hostile or hung endpoint holds worker slots open, starving delivery for every other relying party and, under a mass revocation, for every other session | [No] | The HTTP client's `request_timeout` bounds every attempt, the worker pool is fixed, and `max_in_flight` caps attempts across the dispatcher. Each relying party may hold at most a quarter of those permits, at least one; a job over its share waits on a timer without holding a worker. So a hung endpoint holds at most its share of the permits, each for at most the timeout, while deliveries to every other relying party proceed |
| 4 | [Denial of Service] | A relying party returns 429 with a `Retry-After` of many minutes, holding a delivery slot and starving other deliveries | [No] | `Retry-After` is honoured only up to the longest wait of the backoff schedule, `retry_delay` doubled `max_attempts` minus two times (4 seconds with the defaults), so a hostile or misconfigured value cannot hold a delivery longer than ThunderID would have waited anyway |
| 5 | [Denial of Service] | A mass termination, such as subject-wide revocation across many sessions, floods the queue and delivery collapses or the process exhausts memory, or its notifications are dropped | [Yes] for memory under bulk load and for a sign-out under overload, [No] for a bulk notification dropped for room | The queue is bounded by `queue_size`. The backlog isn't, since a bound would drop bulk notifications again: it holds a job, a few identifiers, for each application of each session a bulk call ended until its deliveries settle, so a call that ends many sessions at once, sessions with many applications, or slow relying parties behind them, can grow it without a fixed limit. `TerminateBySubject`, the session management API's bulk revocation and an application's removal mark their terminations bulk, and a bulk termination goes to the backlog instead of the queue, so each session it ends keeps its delivery attempts and the call that ended them never waits. The workers take from the backlog only when the queues are empty and a permit is free, and a bulk job that waits for a retry or its share comes back to the backlog, as do the jobs of a bulk termination a worker hasn't launched when a sign-out or a retry is waiting or every permit is taken, so a bulk call can't take the queues' room or a worker from a sign-out. A sign-out's delivery can still wait behind a bulk job: a worker finishes reading a bulk job's client before it looks at the queues again, and a bulk job that takes the last free permit while a sign-out is being read leaves the sign-out waiting for a permit to be released. Stop records what the backlog still holds with reason `shutdown`. A sign-out never waits: on a full queue it is dropped and recorded as failed with reason `queue_full`, which is a lost notification rather than a lost logout. Both are recorded as residuals |
| 6 | [Security Risk] | The host resolves to a public address at validation time and to a private one at connection time, so what was dialled is not what was reviewed | [No] by default | While `server.allow_private_addresses` is off, delivery dials through the SSRF-safe dialer, which resolves the host, refuses any private address, and connects to the address it checked, so a rebinding answer cannot slip past. With `server.allow_private_addresses` set to `true`, naming a private address directly is already permitted, so there is nothing to bypass; that is interaction 02 threat 1, not an additional exposure |
| 7 | [Information Disclosure] | Anything the registrant controls reaches an internal service as request content, turning the blind POST into a usable request forgery primitive | [No] | The body is exactly `logout_token=<JWT>` and the token's every claim is server derived. The registrant chooses the destination and nothing else. The content type is fixed and no header carries registrant input |
| 8 | [Operational Risk] | Deliveries in flight when the process stops are lost, so relying parties keep sessions that ThunderID has already terminated | [Yes] | On graceful shutdown the dispatcher closes intake and drains queued and in-flight work within the shutdown deadline, recording anything abandoned at the deadline as failed with reason `shutdown`. A hard kill loses pending deliveries with no record, which alternative A1 accepts: the outcome is today's behaviour for those sessions, bounded by each relying party's own session lifetime. Recorded as a residual |
| 9 | [Repudiation] | The initiating relying party's post-logout redirect completes before its own logout token arrives, and a user or operator concludes from the browser that every application was notified | [No] for correctness, noted as a deviation | ThunderID does not wait for notifications before redirecting, which deviates from the non-normative ordering in RP-Initiated Logout sections 2 and 3, as the design records. The session is terminated before the first byte is sent, so the redirect never overstates the state of the session itself, and the initiator cleared its own session before calling the end session endpoint. What the redirect does not prove is that other relying parties were reached, and the audit events are the authoritative record of that |
| 10 | [Denial of Service] | Delivery is disabled or misconfigured deployment-wide and nobody notices, so logouts silently stop propagating | [No] | `oauth.logout.backchannel.enabled` drives the discovery flags as well as delivery, so a deployment with delivery off advertises `backchannel_logout_supported: false` rather than claiming a capability it will not honour. Every failure is recorded as an event and a log line |

#### 06: Recording delivery outcomes

**Description**

Every participant with a registered URI ends in exactly one observability event, unless its URI is removed before the first attempt or a hard kill stops the server first, `BACKCHANNEL_LOGOUT_DELIVERED` on a 200 or 204 or `BACKCHANNEL_LOGOUT_FAILED` on a terminal failure; a revocation dropped before a worker takes it records each participant it would have delivered to, and a dropped sign-out records every participant, unresolved. A delivery that fails also writes one structured warning line with the same fields and the cause; retries and successful deliveries are logged only at debug. Fields are `client_id`, `app_id`, `session_id`, `attempt_number`, `http_status`, `duration_ms`, and on failure a reason code. Every participating application, one with no URI included, also ends in one audit event, unless a hard kill stops the server first, `session.participant.notify`, under the terminating request's trace id: `delivered`, `failed` with the reason code, or `not_supported`, naming the session, the application and the termination's trigger, with the deployment as actor. The event bus delivers audit events best effort: while the audit sink's queue is full, it drops them, and logs a warning when it starts to.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Dispatcher worker | Observability bus, logger | Operator's sink and log store |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant W as Dispatcher worker
  participant O as Observability bus
  participant L as Structured logger
  participant OP as Operator sink
  W->>O: BACKCHANNEL_LOGOUT_DELIVERED or _FAILED
  W->>L: warning line with the same fields, on failure only
  O->>OP: event
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The records associate an application with a session identifier and a time |
| Communication medium | [M-NT], [M-FS] | Depends on the sink the operator configured |
| Transport security | [TLS] | Owned by the sink configuration |
| Authentication | Sink authentication, owned by the operator | |
| Accessibility | [Restricted] | Operator access to logs and events |
| Authorization and Access Control | Owned by the observability area and the deployment | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Repudiation] | A logout that never reached a relying party leaves no trace, so an incident responder cannot tell which applications were notified and which kept a live session | [No] | Every participant with a registered URI ends in one recorded outcome, unless its URI is removed before the first attempt, including terminal failures and events dropped for `queue_full` or abandoned at `shutdown`, each with a reason code. The reason codes are the enumeration in the design's failure-mode table. The audit trail also records every participating application's outcome, `not_supported` for one that takes no request, unless its termination was dropped before a worker read its client, for `queue_full` or at `shutdown`, which records it as `failed`, linked by the session id and the trace id to the termination that ended the session, best effort, since the event bus drops audit events while the audit sink's queue is full, and logs a warning when it starts to |
| 2 | [Information Disclosure] | The logout token, or the registered URI's query string, reaches the log store, so anyone with log access holds a replayable credential or a secret embedded in the endpoint URL | [No] | Nothing records the token, the URI's query string, request or response bodies, or subject attributes. The recorded fields are identifiers, counters, and status codes |
| 3 | [Privacy Risk] | `session_id` in an operator's log store links an application to a user's session for the life of the log retention, beyond what the operational purpose needs | [No] | `sid` is opaque and confers nothing, `sub` is not recorded, and the field is what makes a failed delivery traceable to the session it belonged to. Retention is the operator's, as it is for every other event this bus carries |
| 4 | [Operational Risk] | No observability sink is configured, so the only record of a failed notification is lost | [No] | A delivery that fails also writes a structured warning line, so the failure is on record at the logger without any sink. Successful deliveries are then visible only at debug level, which loses nothing an investigation needs: it is the failures that leave a session live |

## Security Review Checklist

A review aid that complements the threat model. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | `backchannel_logout_uri` is validated syntactically and semantically at registration on every path, including DCR, which delegates to `CreateApplication`. The only input from an untrusted peer at runtime is the relying party's HTTP response, and only its status code and a capped `Retry-After` are used; the body is drained and discarded |
| 2 | Are rate limits in place where necessary? | [Partial] | The repository has no rate limiting framework, so there is none in the request-count sense. Outbound volume is bounded structurally instead: `max_in_flight` caps concurrency across the dispatcher, `queue_size` caps pending work, `max_attempts` caps retries per delivery, and a relying party supplied `Retry-After` is bounded by the longest wait of the backoff schedule. Delivery volume is driven by real termination volume, which no external party can inflate beyond its own logout rate |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Yes] | Registering a URI requires the application configuration permission, or the DCR system permission. Each relying party receives only tokens with its own `aud`. The dispatcher reads the OAuth profile and nothing else, and the session package gains no OAuth dependency |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The Console field writes through the same application service the API uses, and `validateOAuthProfile` runs server side on every path. Console-side validation is for feedback only and is not the enforcement point |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | Within the process the seam is clean: the session package declares an interface, the OAuth layer implements it, and no protocol knowledge crosses. At the network layer the dispatcher shares the server's egress with every other outbound call and applies no destination restriction of its own, which is the accepted decision in alternative A6. Confining that egress is available to the operator as a deployment control and is recommended in the residual risks |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and introduces no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | OpenID Connect Back-Channel Logout 1.0 is followed, including the `typ`, `events`, and absent `nonce` requirements, the 120 second validity ceiling, the section 2.2 condition on HTTP, and the section 2.4 recommendation to replicate `iss` in the JWE header. The one deviation, not waiting for notifications before the post-logout redirect, is from a non-normative sentence in RP-Initiated Logout and is documented with its rationale and its precedent |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature introduces no secret material. Signing keys stay with the existing JOSE layer |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | Applies to the implementation pull requests (#5409, #5448, #5539, #5596, and those that follow), where the redirect policy, the response drain cap, the `typ` value, and the absence of `nonce` are the points to verify |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Go dependency changes are validated against the dependency registry on every pull request that touches `go.mod`, and npm advisories have a documented remediation workflow. There is no continuous vulnerability scan of the full dependency set. This feature adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. The outbound direction of this feature is in any case not what an inbound scanner exercises; the delivery client is best covered by integration tests against a controlled endpoint that returns each classified response |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Yes] | `BACKCHANNEL_LOGOUT_DELIVERED` and `BACKCHANNEL_LOGOUT_FAILED` are published once per participant through the existing observability bus, and a failed delivery also writes a structured warning line so the failure survives an unconfigured sink. Retention is the operator's and is not set by the project |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | Application configuration changes are recorded without an old-to-new difference. Repointing a back-channel logout URI is a change worth diffing, since it redirects where logout tokens go. Pre-existing gap in the application service, recorded as a residual rather than fixed here |
| 15 | Are data in transit and at rest encrypted? | [Partial] | Delivery is over TLS wherever the registrant chose HTTPS, with the minimum version from server configuration, and end-to-end under JWE for clients that negotiated ID token encryption. Plain HTTP is accepted for confidential clients by the decision in alternative A6, and that path is not encrypted. At rest, the registered URI is configuration rather than a secret, and nothing new is persisted |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The feature introduces no new key or secret. Signing and encryption keys are held by the existing JOSE layer |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | No token, no URI query string, no request or response body, and no subject attribute is recorded. `sub` is not among the recorded fields |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | A back-channel logout guide is part of the deliverable, along with updates to the RP-Initiated Logout, Sessions, and Server Metadata pages. It must state the relying party's validation obligations, that HTTPS is recommended for anything leaving a private network, and that an endpoint should be idempotent under retry. Operator guidance on confining delivery egress belongs there too and does not exist yet |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Owned by the deployer. What this design fixes is the blast radius: back-channel delivery is not on the user's logout path, so its unavailability degrades notification only and never authentication or sign-out |

Resilience details for this area:

- High availability: the dispatcher is per replica and holds no shared state, so replicas need no coordination and adding one adds delivery capacity. A termination is notified by the replica that handled it.
- Disaster recovery: there is nothing to recover. Delivery state is in memory by the decision in alternative A1, and a lost notification degrades that session to pre-feature behaviour, bounded by the relying party's own session lifetime.
- Backups and retention: no new table and no new retention requirement. Event retention is the operator's.
- Health checks: none specific to the dispatcher. Sustained `queue_full` or `unreachable` reasons in the event stream are the operational signal, and the guide should say so.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11. This feature adds no dependency and uses only the standard library HTTP client through `syshttp` |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [No] | The egress guidance this feature warrants does not exist yet. See checklist item 18 and the residual risks |

### Privacy considerations

The feature processes one personal identifier, the subject id, and one identifier that is personal by association, the session id.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Yes] | The purpose is to tell an application that a session it participated in has ended, which is the user's own sign-out being carried out. The controller is the deployer |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | The logout token carries `sub`, `sid`, `aud`, `iss`, `iat`, `exp`, `jti`, and the `events` member, and nothing else. No user attribute, no email, no name. Audit records carry no `sub` at all |
| 3 | Is personal data stored securely? | [Yes] | Nothing new is stored. The identifiers exist in the session tables the session area already owns |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer. The disclosure to the relying party is disclosure to a party that already holds the user's tokens |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | A relying party is told about a session it joined and no other, and receives a token audience scoped to itself |
| 6 | Are data retention requirements considered? | [Yes] | The logout token lives 120 seconds by default and is never persisted. Audit retention is the operator's |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [N/A] | Owned by the session and user areas; nothing new is retained here |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Residual risks (open items)

- **Outbound POST to a private address when an operator sets `server.allow_private_addresses` to `true`.** `server.allow_private_addresses` is off by default, so private hosts are refused at registration and at connect time. Setting it to `true`, which disables the guard, for relying parties on internal networks is accepted in alternative A6. The switch is server-wide: turning it on for an internal SMTP relay, identity provider or other administrator-configured destination also opens back-channel logout URIs to private hosts, including those Dynamic Client Registration accepts, with no separate setting to keep them closed. The request is then blind: a fixed body the registrant cannot shape, a response that is drained and discarded, and redirects refused. Registration requires an authorized principal unless `oauth.dcr.insecure` is set, so operator guidance is to keep the guard on whenever DCR is insecure, and to confine the deployment's egress where the network holds services that a fixed-body POST could disturb.
- **ThunderID as a source of POST traffic at a third party named by a registrant.** Bounded by real logout volume, `max_attempts`, `max_in_flight`, and capped backoff, and attributable through the per-attempt audit events. No amplification factor is under the registrant's control.
- **Plain HTTP accepted for confidential clients.** Costs confidentiality of `sub` and `sid` and of the fact that a session ended, not integrity, since the token is signed. Accepted in alternative A6, with the guide recommending HTTPS for anything outside a private network.
- **A captured logout token is replayable at the relying party within its validity window**, which matters only on the HTTP path above. The worst outcome is a forced sign-out at one application. Bounded by the 120 second default validity.
- **Lost notifications.** A sign-out dropped under `queue_full` (a bulk termination goes to the backlog instead), a delivery waiting for a retry when shutdown starts, or failing an attempt after it, which isn't attempted again even with time left before the deadline, deliveries and bulk terminations abandoned at the shutdown deadline, and everything pending at a hard kill. Each but the last is recorded with a reason code, `shutdown` for whatever shutdown abandons; the last is not recorded at all. Accepted in alternative A1: the outcome is pre-feature behaviour for that session, bounded by the relying party's own session lifetime. The durable delivery table remains the option if operational evidence shows the loss rate matters.
- **The bulk backlog has no fixed bound.** It holds a job, a few identifiers, for each application of each session a bulk call ended until its deliveries settle, so it grows with the sessions a call ends and the applications in each, and slow relying parties keep it large until the workers catch up. A bound would drop bulk notifications under load again (#7061). Stop records what it still holds one termination at a time, so a large backlog also keeps Stop past its budget and holds up the rest of shutdown.
- **A suspended application can rejoin a session, and keep a token, before its hold is written.** A suspension detaches the application before it writes the hold, so a sign-in of the application that records its participant in between, in a session that continues, stays in that session until it ends. A token issued through the application before the suspension's cutoff, the pre-check time plus `jwt.leeway`, is revoked, and the token builder refuses a held application once the hold is written. Detaching takes a transaction per session, though, so for an application in many sessions the hold can be written after the cutoff, and a token issued in between, to this sign-in or through any other grant, stays valid until it expires, except at endpoints that refuse a held client, such as userinfo. Running the suspension again revokes them, since it re-runs containment with a new cutoff. Closing it needs the suspend flows to move the cutoff past the hold write, and a sign-in to check the hold under the session lock.
- **No notification on session expiry.** An idle or absolute timeout deletes the session through a database sweep with no hook, so relying parties are never told. The specification does not require it, and relying parties bound their own sessions by ID token lifetime. Explicitly out of scope in the design.
- **Application configuration changes are audited without an old-to-new difference**, so a back-channel logout URI that is repointed and repointed back leaves no reconstructable interval. Pre-existing in the application service, surfaced here because this field is worth diffing.
- **Shared `sid` across every participant in a session** is a correlation handle between relying parties. Inert today, because `sub` is already shared under the `public` subject type. It becomes the residual linkage if pairwise subject identifiers are introduced, and the token service's two builders are where both would be addressed.
- **Relying party validation is unenforceable from the OP.** A relying party that ignores `aud`, `iss`, `typ`, or the signature can be driven by a forged token from anyone who can reach its endpoint. The mitigation available here is documentation, in the adopter guide.

## Appendix

- References: [OpenID Connect Back-Channel Logout 1.0](https://openid.net/specs/openid-connect-backchannel-1_0.html), [OpenID Connect RP-Initiated Logout 1.0](https://openid.net/specs/openid-connect-rpinitiated-1_0.html), [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html), [OpenID Connect Discovery 1.0](https://openid.net/specs/openid-connect-discovery-1_0.html), [RFC 7519](https://datatracker.ietf.org/doc/html/rfc7519), [RFC 7591](https://datatracker.ietf.org/doc/html/rfc7591), [OAuth 2.0 Security Best Current Practice](https://datatracker.ietf.org/doc/html/rfc9700), [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Design discussion: [Support OIDC Back-Channel Logout](https://github.com/thunder-id/thunderid/discussions/5258), and the feature issue [#5233](https://github.com/thunder-id/thunderid/issues/5233).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-09-16 | Initial threat model, from design discussion #5258 version 0.3. |
| 0.2 | 2026-10-26 | Delivery classifies a 2xx other than 200 and 204 as rejected, as reviewed in #5777. |
| 0.3 | 2026-10-31 | One logout token per participating application, now that participants are recorded per organization unit. |
| 0.4 | 2026-11-25 | The private address guard follows the server-wide `server.allow_private_addresses`, which also opens back-channel logout URIs when turned on for another destination; recorded as a residual. |
| 0.5 | 2026-11-26 | Termination notifies the participants its participant delete returns, so one that joins before the delete is notified; one recorded after the delete stays a residual. |
| 0.6 | 2026-12-02 | The session management API's revocations added as a termination path, in the diagrams, the actors and the entitlement matrix, as reviewed in #6152. When a session is revoked, the listener reads each participant's profile and records how it asked each application, which the revocation returns to its caller, and other terminations still leave the reads to the worker: interaction 03 threats 1, 5 and 6 updated, and threat 8 added for what the response reveals. |
| 0.7 | 2026-12-03 | The session management API also revokes an agent's own sessions, by `agentId`, through `RevokeSubjectSessions`, which replaces `RevokeUserSessions`. |
| 0.8 | 2026-12-03 | A bulk termination goes to a backlog the workers take from once the queues are empty, instead of being dropped for a full queue (#7061), so neither the terminating request nor a sign-out waits for it: interaction 03 threat 1, interaction 05 threat 5 and the lost notifications residual updated, and a residual added for the backlog, which has no fixed bound. An application's removal notifies a sign-in that joined a session it ends: interaction 03 threat 4. A bulk job that waits comes back to the backlog, and so do the jobs a worker hasn't launched when a sign-out or a retry is waiting or every permit is taken: interaction 05 threat 5. Every participating application's outcome is audited, one with no URI included, best effort: interaction 06 updated. An application's removal takes each session in a transaction of its own, and it and `TerminateBySubject` judge expiry on the row they delete: interaction 03 threat 4. The backlog's size is given per application: interaction 05 threat 5 and its residual. A delivery waiting for a retry when shutdown starts is not attempted again: the lost notifications residual updated. A sign-out's delivery can wait for a bulk job's client read or for a permit: interaction 05 threat 5. A hard kill loses audit events too: interaction 06. Stop takes longer the more the backlog holds: the backlog's residual. |
| 0.9 | 2026-12-04 | A sign-in records its participant under the session row's lock, so one that joins during a whole-session termination is deleted and notified with the rest, its family revoked where the termination revokes theirs, or finds the session gone, or expired while it waited, and records nothing there: interaction 03 threat 4 closed and its residual removed. An RFC 7009 revocation, like an application's removal, locks the session before it reads the participants, so a racing sign-in either joined first, and the session continues while any participant is left, or finds it gone, and neither notifies a session that had already expired: interaction 03 threat 4. |
| 0.10 | 2026-12-04 | A suspended application is detached from each session, every row it holds there read under the session's lock, and notified for it, while a removed one isn't (interaction 03, threats 4 and 9). The suspension of an application or an agent added as a notification trigger to the scope, the actors, with the permissions it needs, and the entitlement matrix. A sign-in of a suspended application that joins a session before the hold is written, and a token issued through it after the cutoff, when detaching it from many sessions delays the hold past it, added to the residual risks. |
