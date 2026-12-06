# Session Tracking and Token Lifecycle Threat Model

This model covers session creation for every tracked login, the binding of grants to sessions, the refresh check, the cap on token lifetimes, token exchange binding, and the paths that end sessions or remove participants, as specified in [spec.md](spec.md).

## Overview

Every tracked login gets a session, and every grant issued in it belongs to one participant with one token family. That binding is what lets ThunderID end a subject's access: a refresh token stops when its session or participant is gone, and ending a session revokes the participants' token families, which also stops the tokens exchanged from them. A gap in the binding is access the user and the administrator can't see or end.

Entry points: the login flows (Session node and auth assert executor), the token endpoint (code exchange, CIBA, device code, refresh, token exchange), the session management APIs from #3400 with the additions here, and the revocation flows for account events.

Cross-cutting concerns covered elsewhere: client authentication at the token endpoint, token signing and validation, the deny list and its Resource Server cache, the login flow engine, back-channel logout delivery ([back-channel logout threat model](../back-channel-logout/threat-model.md)), and session listing and device data (#3400 and its threat model in #6364). These are trust inputs here, not re-analysed.

## Scope

This model covers:
- creating an SSO or direct session at login, and carrying `sid` and `tfid` on the assertion;
- recording the client as a participant when the login completes, and binding the issued tokens to it;
- the refresh check against the session and participant;
- capping access and refresh token `exp` at the session's absolute deadline;
- binding an exchanged token to its subject token's family;
- ending sessions: logout, the #3400 revoke APIs, sign out everywhere and account events;
- listing sessions with the session type and subject type.

Out of scope (see the referenced companion models):
- delivering logout tokens, owned by the [back-channel logout threat model](../back-channel-logout/threat-model.md);
- client IP resolution, device data and the listing permissions, owned by the #3400 threat model (#6364);
- token signature, `exp` and deny-list enforcement in the validator, owned by the token service;
- how access tokens, and the tokens exchanged from them, end at the idle deadline, decided in [#6919](https://github.com/thunder-id/thunderid/issues/6919) and recorded here as a residual.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted
    UA[User agent]
    CL[Client app or agent]
    RS[Resource server]
  end
  subgraph Trusted [ThunderID trust boundary]
    FL[Login flows<br/>Session node, auth assert]
    TE[Token endpoint<br/>grant handlers, binding resolver]
    MG[Session management API]
    RV[Revocation flows<br/>account events]
    SS[session.Service]
    ST[(SESSION<br/>SESSION_PARTICIPANT)]
    DL[(Deny list)]
    IN[Introspection]
  end
  UA -->|HTTPS| FL
  CL -->|HTTPS, client auth| TE
  UA -->|HTTPS, bearer token| MG
  RS -->|HTTPS, client auth| IN
  FL --> SS
  TE --> SS
  MG --> SS
  RV --> SS
  RV -->|subject criterion| DL
  SS --> ST
  SS --> DL
  IN --> DL
```

### Components

| Component | Task |
| --- | --- |
| Session node | Creates or joins an SSO session and records the participant with a stable token family. Fails the login when it can't generate a family. |
| Auth assert executor | When the flow established no session, generates a `sid` and a new `tfid`, puts them on the assertion, then records the direct session with the app as its participant. |
| Binding resolver | Decides every grant's binding from its grant type and what the grant presented: the login's assertion, the refresh token or the subject token. A grant type without a rule is an error. The single place that decides, so grant handlers can't diverge. |
| Grant handlers | Carry the binding's `tfid` onto the tokens at code exchange, CIBA and device code. Check the session and participant on refresh. Copy the subject token's `tfid` on token exchange, cap a token exchanged from an access token at that token's `exp`, and cap one exchanged from an ID token at its session's absolute deadline. Cap access and refresh token `exp` at the session's absolute deadline. |
| `session.Service` | Owns the session tables. Every termination and participant detach revokes token families through the criteria revoker before deleting rows. |
| Deny list | Holds revoked token families. Checked by the validator, introspection and the Resource Server cache. |
| Session management API | The #3400 routes plus the agent filter, under `system:session:view` and `system:session:delete`, and self-service routes scoped to the caller. |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Signs in, lists and ends their own sessions | Authenticated; self-service routes only |
| Administrator | Lists and ends any subject's sessions in their OU scope | `system:session:view`, `system:session:delete` |
| Client app | Gets tokens for a subject, refreshes, exchanges, revokes its own tokens | Client authentication; its own grants only |
| Agent | Signs in as itself (owns a session), or acts for a user through token exchange | As a subject: like a user. As an actor: like a client app |
| Resource server | Validates access tokens locally or by introspection | Introspection needs client authentication |
| Attacker | Holds a stolen refresh, access or subject token, or a user's session handle | None |

#### Entitlement matrix

| Actor | Create a session | Refresh a grant | Exchange a token | End own sessions | End another subject's sessions |
| --- | --- | --- | --- | --- | --- |
| End user | [Yes] by signing in | [No] | [No] | [Yes] | [No] |
| Administrator | [No] | [No] | [No] | [Yes] | [Yes] in OU scope |
| Client app | [No] | [Yes] own grant | [Yes] with the grant type | [No] | [No] |
| Agent (as actor) | [No] | [No] | [Yes] with the grant type | [No] | [No] |
| Resource server | [No] | [No] | [No] | [No] | [No] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Runtime persistent database | Holds the session tables and the deny list in one database, so termination writes both in one transaction. Reached over the deployment's database connection. |
| Back-channel logout dispatcher | Receives `TerminatedSession` and delivers logout tokens. Owned by the [back-channel logout threat model](../back-channel-logout/threat-model.md). |
| Token validator and Resource Server cache | Enforce the deny list by `tfid`. Owned by the token service. |

## Threats and mitigations

### Out-of-scope interactions and risks

- Logout token forgery, delivery failures and SSRF through the back-channel logout URI: [back-channel logout threat model](../back-channel-logout/threat-model.md).
- Spoofed client IPs in the session's device data, and who may list sessions: the #3400 threat model (#6364).
- Access tokens, and the tokens exchanged from them, accepted after the idle deadline until their own `exp`: [#6919](https://github.com/thunder-id/thunderid/issues/6919). Recorded below as a residual.
- Atomic API assertions taken for logins, or redeemed twice (threats 02-5 and 02-6 of version 0.1): they move with atomic API tracking to a later phase. Until then those logins are untracked, recorded below as a residual.

### Interactions

#### 01: Creating a session and its participant at login

**Description**

When a login flow completes, the Session node creates or joins an SSO session. When the flow has no Session node, or its save was skipped because the session belongs to another subject, the auth assert executor generates a `sid` and a new `tfid`, builds the auth assertion with them, then calls `CreateDirect(sid, subject, client, tfid, ou)`, which writes the session and the app's participant row in one transaction. Either path records the app the flow runs under as a participant with a `tfid`, and puts `sid` and `tfid` on the auth assertion. A failure to generate the `tfid` or to record the session fails the login, and a login whose assertion fails records nothing. A direct session has no handle, so it can never be resumed. With the tracking switch off, a flow without a Session node records no session, and its assertion carries no `sid` or `tfid`; a flow with one still records its SSO session.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User agent through a login flow | Session node or auth assert executor | `SESSION`, `SESSION_PARTICIPANT`, the auth assertion |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User agent
  participant F as Flow engine
  participant S as session.Service
  participant D as Database
  U->>F: complete login steps
  alt flow with a Session node
    F->>S: create or join the SSO session
    S->>D: write SESSION and SESSION_PARTICIPANT
    S->>F: sid, tfid
  else no Session node, or the save was skipped
    F->>F: generate sid and tfid, build the assertion
    F->>S: CreateDirect(sid, subject, client, tfid, ou)
    S->>D: insert SESSION and SESSION_PARTICIPANT
  end
  F->>U: auth assertion (sub, sid, tfid)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | `sid` and `tfid` are opaque identifiers, not credentials |
| Communication medium | [M-NT] | The assertion travels to the client through the user agent |
| Transport security | [TLS] | |
| Authentication | The flow's own authentication steps | |
| Accessibility | [Public] | Login endpoints |
| Authorization and Access Control | The session belongs to the subject the flow authenticated | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Spoofing] | A direct session is resumed by a later login that presents its `sid`, so another login reuses a session that was never meant to be shared | [No] | Direct sessions have no handle, and `Resolve` returns SSO sessions only. A `sid` alone never resumes a session |
| 2 | [Security Risk] | A login completes without a `tfid`, so its grant can't be revoked on its own and survives logout | [No] | A `tfid` generation failure fails the login. `TFID` is `NOT NULL` on the participant |
| 3 | [Denial of Service] | Logins whose tokens are never issued pile up session and participant rows, and list an app the user never got tokens for | [No] | Each leaves one session and one participant row, which leave the session list at the idle deadline and are deleted by cleanup at the absolute deadline. No credential exists for that participant, and ending the session revokes a family with no tokens. Row volume is sized in the specification |
| 4 | [Tampering] | The assertion's `sid` or `tfid` is altered on its way through the user agent, binding the grant to another session | [No] | The assertion is signed by ThunderID, so a changed claim fails signature validation |
| 5 | [Spoofing] | A Session node save skipped for another subject leaves that subject's family in the flow, so the new subject's grant joins it, and either subject's logout ends the other's tokens | [No] | A direct session always gets a new `tfid`. It never takes the family the Session node offered |
| 6 | [Tampering] | An app-native assertion embeds the subject's attributes, and an attribute named `tfid` replaces the server's, binding the grant to a family the participant doesn't hold | [No] | `tfid`, like `sid`, is a reserved claim, so an attribute with that name is never copied onto the assertion |
| 7 | [Security Risk] | A login whose assertion fails leaves a session behind, or a retry in the same execution reuses its `sid`, binding another user's grant to it | [No] | The session is recorded only once the assertion is built, and its ids never enter the flow's runtime data, so each assertion records its own |

#### 02: Binding tokens at issuance

**Description**

When tokens are issued for a login (code exchange, the CIBA or device token response, or token exchange of an app-native flow's assertion), the binding resolver decides the binding from the grant type and what the grant presented, and the tokens carry its `tfid`; the flow already recorded the participant. Code, CIBA and device keep the assertion's `sid` and `tfid`. An assertion with no `tfid`, from a login that recorded no session, gets a new family and keeps any `sid`. Token exchange keeps the subject token's `tfid`, so an app-native login inherits its assertion's, and gets none when the assertion has none. Client credentials and JWT bearer get none, and a grant type without a rule is an error. Atomic API assertions aren't tracked in this phase, so their tokens carry no `sid` or `tfid`. A rejoin keeps the stored family while it is live, and takes a new one with a compare-and-swap when it was revoked. Access and refresh tokens get `exp = min(now + lifetime, absolute deadline)`, with the deadline read from the session: a session that has ended or expired gets no tokens, with `invalid_grant`, or `invalid_request` for the assertion's exchange, and a session store that can't be reached fails the grant with `server_error`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client app or agent | Grant handler, binding resolver, session.Service | Issued tokens, `SESSION` (read) |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant T as Token endpoint
  participant B as Binding resolver
  participant S as session.Service
  C->>T: code, CIBA, device or assertion grant
  T->>B: ResolveBinding(grant type, the assertion's sid and tfid)
  B->>T: that binding, a new tfid when it has none, or none
  T->>S: AbsoluteDeadline(sid)
  S->>T: the deadline, or the session has ended
  T->>C: tokens carrying tfid (sid on ID and refresh tokens), exp capped, or an error
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Issued tokens are credentials |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Client authentication at the token endpoint | |
| Accessibility | [Public] | Token endpoint |
| Authorization and Access Control | The client must hold the grant (code, `auth_req_id`, device code, assertion) issued to it | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Security Risk] | A CIBA or device client's tokens carry a `sid` but no `tfid`, so signing out in the approving browser leaves them alive | [No] | The flow records the polling client as a participant, and the token response stamps the participant's `tfid` on its tokens. This closes a gap on `main` |
| 2 | [Repudiation] | An app that signs in twice in one session overwrites its first family, so logout revokes only the second grant (#6780) | [No] | The family stays stable while it is live (#6786). A revoked family is replaced only through compare-and-swap, so a live family is never lost |
| 3 | [Elevation of Privilege] | A client classifies its own grant as untracked, for example by how it shapes the request, to keep access hidden from the user | [No] | One resolver decides from the grant type and what the grant presented, and a signed assertion or token can't be altered to drop its binding. The only grant types it leaves unbound are client credentials, whose subject is the client, and JWT bearer, whose subject another issuer asserts. Nothing else in the request selects the binding |
| 4 | [Security Risk] | A revoked family is reused for a new grant, so the new grant's tokens are rejected at once or an old grant comes back | [No] | A rejoin over a revoked family takes a new `tfid`. A revoked family is never reused |
| 5 | [Security Risk] | A code, CIBA or device login whose assertion carries no `tfid`, such as one with tracking off, gets tokens that can't be revoked on their own | [No] | The resolver gives the grant a new family, keeping any `sid`, so RFC 7009 and refresh or code replay revoke it. A failure to generate the family fails the grant |
| 6 | [Security Risk] | An app-native login with tracking off gets an access token with no `tfid`, so no family revocation reaches it | [Yes] | Token exchange only inherits a family, and the flow puts none on the assertion. RFC 7009 still revokes the token by itself, and it has no refresh token. Bounded by the access token lifetime; recorded as a residual |
| 7 | [Elevation of Privilege] | A grant type added without a binding rule issues tokens that no session or family covers | [No] | The resolver returns an error for a grant type without a rule, and every grant takes its binding from it, even where the rule passes the binding through or gives none, so the grant fails instead |
| 8 | [Elevation of Privilege] | A login near the session's absolute deadline gets tokens that outlive the session, and a resource server that validates locally keeps accepting them | [No] | Access and refresh token `exp` is capped at the absolute deadline at issuance, and a rotated refresh token keeps its `exp`, or takes the earlier deadline a shorter timeout sets |
| 9 | [Elevation of Privilege] | A code, CIBA or device grant, or an app-native login's assertion, is redeemed after its session ended or expired, so the client gets tokens for a session the user has left | [No] | The grant reads the session before it issues, and refuses with `invalid_grant`, or `invalid_request` for the assertion's exchange. A session that ends while the token is built refuses it too |
| 10 | [Denial of Service] | The session store is unreachable at sign-in, so the grant issues tokens without the session's deadline | [No] | The grant fails closed with `server_error`. The authorization code or the assertion is spent by then; a CIBA or device request isn't, so its client can poll again |

#### 03: Refreshing a token

**Description**

A refresh checks the deny list, then loads the session by `sid` and the participant by `sid` and client, under any OU, using the deadlines from before the request. An ended, expired or missing session, or a missing participant, returns `invalid_grant`. A live one records activity, throttled, and issues tokens whose `exp` is capped at the absolute deadline the check loaded; a rotated refresh token keeps its `exp`, or takes the earlier deadline a shorter timeout sets. A refresh token with no `sid`, from a login that recorded no session, has no session to check.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client app | Refresh grant handler | `SESSION`, `SESSION_PARTICIPANT`, deny list |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant T as Token endpoint
  participant D as Deny list
  participant S as session.Service
  C->>T: grant_type=refresh_token
  T->>D: tfid or jti revoked?
  D->>T: no
  T->>S: live check (sid, client)
  S->>T: live with deadlines, or not live
  T->>C: tokens with exp capped, or invalid_grant
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Refresh tokens are long-lived credentials |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Client authentication, and the refresh token itself | |
| Accessibility | [Public] | Token endpoint |
| Authorization and Access Control | The refresh token must belong to the authenticated client | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A refresh token keeps issuing tokens after its session expired or ended, so access continues for up to the refresh token's lifetime after the user left | [No] | Every refresh checks the session and participant and fails with `invalid_grant`. This closes a gap on `main` |
| 2 | [Tampering] | A late refresh moves the idle deadline of an expired session, reviving it | [No] | The check reads the deadlines from before the request, and a refresh after the deadline fails before activity is written |
| 3 | [Denial of Service] | The session store is unreachable, and refresh falls back to the deny list only, so ended sessions keep refreshing | [No] | Refresh fails closed with `server_error`. The deny list is in the same database, so there is no partial fallback |
| 4 | [Information Disclosure] | The refresh response tells an attacker holding a stolen refresh token whether the session ended, expired or never existed | [No] | All three return the same `invalid_grant` |
| 5 | [Elevation of Privilege] | An agent acting for the user keeps the user's session alive through its own activity | [No] | Exchanged tokens get no refresh token, and only a refresh of a participant's own grant moves the session |
| 6 | [Security Risk] | A refresh token whose family was overwritten before the upgrade can't be revoked by family | [Yes] | The participant is looked up by `sid` and client, so the refresh check still stops it when the session ends or the client leaves it. Its access tokens already issued live until `exp`. Bounded by the refresh token lifetime of tokens issued before the upgrade; recorded as a residual |
| 7 | [Elevation of Privilege] | A refresh near the absolute deadline issues a full-lifetime access token, which works past the session's end wherever it's validated locally | [No] | The new access token's `exp` is capped at the absolute deadline the live check loaded |
| 8 | [Elevation of Privilege] | A refresh token from a login that recorded no session keeps refreshing past the session timeouts | [Yes] | With tracking off there is no session to check and no deadline to cap at. That is what switching tracking off gives up, and the configuration docs say so. The refresh token's own `exp`, rotation and family revocation still apply; recorded as a residual |
| 9 | [Security Risk] | A client that leaves a session under one OU but takes part under another still passes the participant check | [Yes] | A refresh token carries its OU only when the app asks for `ouId`, so the check matches the client under any OU. Every path that removes a participant today removes all of the client's participations or revokes the family, which the deny list enforces; recorded as a residual |

#### 04: Exchanging a token

**Description**

A token exchange whose subject token carries a `tfid` issues a token with the same `tfid`, no refresh token, and `act` naming the actor (the `actor_token`'s subject, or the requesting client). No participant row is written. Scopes are kept or reduced. A token exchanged from an access token this server issued expires no later than that token. One exchanged from an ID token this server issued expires no later than the absolute deadline of the session its `sid` names, and an ID token whose session has ended or expired is refused with `invalid_request`. An ID-JAG requested with an ID token is capped and refused the same way. `oauth.token_exchange.token_family` is removed.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client app or agent | Token exchange grant handler, session.Service | Exchanged access token or ID-JAG, `SESSION` (read) |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Agent or client
  participant T as Token endpoint
  participant V as Token validator
  participant S as session.Service
  A->>T: token exchange (subject_token, optional actor_token)
  T->>V: validate subject token, check deny list by tfid
  V->>T: subject claims with tfid, and sid for an assertion or ID token
  T->>S: AbsoluteDeadline(sid), when the subject token names a session
  S->>T: the deadline, or the session has ended
  T->>A: access token (sub, act, tfid), exp capped, no refresh token
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The exchanged token is a credential for the user |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Client authentication, the subject token, and the actor token when present | |
| Accessibility | [Public] | Token endpoint |
| Authorization and Access Control | The client must be allowed the token exchange grant. Scopes never widen | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | An agent's exchanged token keeps working after the user signs out or the app is deleted, so delegated access outlives the user's consent to it | [No] | The exchanged token inherits the source grant's family, so every revocation of that family rejects it at introspection and in the Resource Server cache |
| 2 | [Elevation of Privilege] | A client leaves out `actor_token` to get an exchanged token that isn't bound | [No] | `actor_token` changes only `act`. Every exchange of a token with a `tfid` inherits it |
| 3 | [Security Risk] | An operator's `token_family: none` keeps exchanged tokens alive after logout | [No] | The setting is removed as a breaking change. A configuration that still sets it fails to start, so it can't silently keep the old behaviour |
| 4 | [Elevation of Privilege] | An exchange widens the scopes of the subject token | [No] | Requested scopes must be within the subject token's, or within the subject's authorization when the app maps it |
| 5 | [Elevation of Privilege] | An agent chains exchanges to stay active after the app's grant ends | [No] | Each exchange needs a live subject token, and every token in the chain carries the same family, so revoking it stops the whole chain |
| 6 | [Security Risk] | An exchanged token outlives the session's expiry, or its subject token, because its `exp` is the client's own lifetime | [Yes] | A token exchanged from an access token this server issued is capped at that token's `exp`, so it ends by the session's absolute deadline, and exchanging it again can't extend it. One exchanged from an ID token this server issued is capped at the deadline of the session its `sid` names. A token exchanged from another issuer's token keeps the client's lifetime, bounded by it; recorded as a residual |
| 7 | [Elevation of Privilege] | A backend exchanges a user's ID token after the user signed out, and gets a fresh access token or ID-JAG for a session that has ended | [No] | The exchange, an ID-JAG request included, reads the session the ID token's `sid` names and refuses it with `invalid_request` once it has ended or expired. A session store that can't be reached fails the exchange with `server_error` |

#### 05: Ending sessions

**Description**

Logout, the #3400 revoke APIs, sign out everywhere, and account events (forgotten password, credential change, disable, delete, suspend) all end sessions through `session.Service`, which deletes the rows in one transaction and then publishes `TerminatedSession` for back-channel logout. Logout, the #3400 revoke APIs and sign out everywhere also revoke every participant's token family (reason `session_logout`) in that transaction. A session that had already expired is deleted without one, as expiry sends none. `TerminateBySubject`, which account events call, revokes nothing itself: its flow writes a subject criterion first, and a code created after the criterion's cutoff is refused because its session has ended. It keeps no session. A suspended app or agent is detached from every session and told through back-channel logout. The API returns `200` with each participant's result, and the audit trail records one event per participant, with back-channel logout's outcome for each recorded when delivery settles. A sign-in records its participant under the session row's lock, so it can't join a session a termination is deleting without being deleted too. An RFC 7009 revocation that revokes a grant's family removes its participant, and ends a direct session left with none. How far a termination reaches the client depends on the app type: a redirect-based app is told through back-channel logout, while an app-native app can't be told, so its login is listed but not revoked in this phase.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user, administrator, or a revocation flow | `session.Service`, criteria revoker | `SESSION`, `SESSION_PARTICIPANT`, deny list, back-channel logout |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant I as Initiator
  participant S as session.Service
  participant D as Database
  participant L as Back-channel logout
  I->>S: Terminate or TerminateBySubject
  S->>D: read participants, revoke families (not for TerminateBySubject), delete rows (one transaction)
  D->>S: commit
  S->>L: TerminatedSession per session
  S->>I: done (204 for the API)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Results name the apps a subject was signed in to |
| Communication medium | [M-NT] | API calls; [M-IN] for revocation flows |
| Transport security | [TLS] | |
| Authentication | Bearer token for the APIs; the triggering flow for account events | |
| Accessibility | [Restricted] | Admin routes need `system:session:delete`; self-service routes act on the caller's sessions only |
| Authorization and Access Control | OU confinement for administrators | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Security Risk] | Sign out everywhere else relies on a subject criterion, which also kills the session the user kept, or doesn't revoke families at all, leaving the other sessions' tokens alive | [No] | The #3400 bulk revoke revokes each ended session's families itself and writes no subject criterion for this action |
| 2 | [Repudiation] | A session is reported as ended while its tokens still work, because the deny list write failed | [No] | Termination fails when the deny list can't be written, and no row is deleted |
| 3 | [Security Risk] | A flow or extension skips the revocation step on a session event, leaving tokens alive after it | [No] | Flow validation requires the criteria revocation step in any flow with the session revocation step, so the subject criterion is written before `TerminateBySubject` ends the sessions. Ending everything after a credential compromise comes in a later phase, with its route or signal |
| 4 | [Denial of Service] | A bulk termination overflows the back-channel queue and drops notifications, so some apps keep their local sessions | [No] | `TerminateBySubject`, the bulk revoke and an app's removal or suspension hand their terminations to the back-channel dispatcher's backlog instead of its queue, and expired sessions aren't queued. Nothing waits on the queue: the call returns at once, and the workers take from the backlog only when the queue is empty, so a sign-out keeps its place. A bulk job that waits for a retry comes back to the backlog, not the retry queue. Each termination, and each of its jobs, is in the backlog at most once at a time. The one drop that still happens, a bulk termination still in the backlog at shutdown, is recorded as `failed` in the audit trail |
| 5 | [Repudiation] | The UI tells the user "signed out" for an app that was never reached | [No] | Results separate `credentials` from `notification`, and the UI wording follows them |
| 6 | [Elevation of Privilege] | An administrator ends sessions of subjects outside their OU | [No] | The #3400 routes apply OU confinement; the agent filter uses the same check |
| 7 | [Operational Risk] | A participant joins between the participant read and the delete, so its family isn't revoked | [No] | The participant delete returns the rows it removes, and their families are revoked, so a participant that commits before the delete is revoked and notified. A sign-in records its participant in a transaction that first locks the session row, so one still being written either commits first and is deleted with the rest, or finds the session gone, or expired while it waited, judged on the row it locked, and fails. An app's removal and an RFC 7009 revocation that end a session once its last participant leaves revoke and notify a sign-in their session delete returns too. An app's removal and an RFC 7009 revocation lock the session against every writer before they delete the participant, so a sign-in rejoining the session, or a second revocation of the grant, waits for them instead of deadlocking with the session's delete |
| 8 | [Security Risk] | A revoke of an app-native login is taken to end the app's access, while the app keeps its own session and its access token still works at resource servers that validate locally | [Yes] | A revoke ends SSO reuse and revokes the family behind the exchanged access token, so introspection refuses it, and the cap bounds the token at the absolute deadline. A native app can't receive back-channel logout, so the specification marks app-native logins as listed, not revoked, and a UI reports "access revoked", never "signed out". Recorded as a residual |
| 9 | [Denial of Service] | A client ends a direct session by revoking a token through RFC 7009, cutting the subject off from a session it still uses | [No] | RFC 7009 accepts only a token issued to the authenticated client. Revoking it revokes the family the token carries, which already ends that grant, and the participant holding the family is removed. The participant is found by that family alone, never by the token's `sub`, which an app may map to an attribute, and only a participant of the revoking client's own app is removed: a token exchange gives the token it issues the subject token's family, and that client's revocation leaves the subject token's session as it is. A direct session ends only once it has no participant left, so no other grant is affected, and an SSO session continues |
| 10 | [Repudiation] | The audit event of a participant removed through RFC 7009 names a bearer token's subject sent to the endpoint, rather than the client that revoked | [No] | The endpoint authenticates a client, and the removal is audited with that client as the actor, never with the request's bearer token |
| 11 | [Security Risk] | A sign-in completes before an account event, but its authorization code is created after the subject criterion's cutoff, so its grant outlives the event | [No] | The account event ends the session, and the code exchange reads the session before it issues, so it refuses a code whose session has ended (interaction 02 threat 9). A sign-in that records its participant after the delete finds the session gone and fails (threat 7) |
| 12 | [Elevation of Privilege] | Someone who changes a user's credential with the user's stolen token keeps the session they made the change from, while the user's other sessions end | [No] | No session is kept: a credential change ends every session, the one it was made from included. Keeping it moves to a later phase with the specification's AC7.2 |
| 13 | [Repudiation] | A suspended app keeps its local sessions, so users stay signed in to it while the administrator believes its access ended | [No] | A suspension detaches the app from every session, revokes the family of each participant it takes out, and notifies it through back-channel logout for each session it left. A deleted app isn't notified, since its registration is gone |

#### 06: Listing sessions

**Description**

The #3400 listing routes return direct sessions and agents' sessions as well, with `type` and `subjectType`. Every session is listed, whichever protocol created it: redirect-based and app-native logins alike. `GET /sessions?agentId=` lists an agent's own sessions. Sessions with no participant yet are hidden.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user or administrator | Session management API | `SESSION`, `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User or administrator
  participant M as Session management API
  participant S as session.Service
  U->>M: GET /sessions?agentId= or /users/me/sessions
  M->>S: list live sessions with participants
  S->>M: sessions
  M->>U: sessions with type and subjectType
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The apps a subject is signed in to |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Bearer token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:session:view` with OU confinement, or the caller's own sessions | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Information Disclosure] | A session response exposes the SSO handle or a token family ID, which an attacker could use to resume a session or target revocation | [No] | Neither is ever returned, as in #3400 |
| 2 | [Information Disclosure] | An administrator lists an agent's sessions outside their OU | [No] | The agent filter applies the same OU confinement as the user filter |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | Path IDs are validated by the #3400 routes. Assertions are checked by signature and type |
| 2 | Are rate limits in place where necessary? | [N/A] | No new public endpoint beyond the token endpoint and the authenticated session APIs, which follow the deployment's existing limits |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Yes] | Reuses `system:session:view` and `system:session:delete`; self-service is limited to the caller |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | Enforced in the API; the UI only calls it |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | Session code has no dependency on OAuth; binding is decided in one resolver |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | RFC 7009 and RFC 8693 |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [N/A] | Design stage; applies to the implementation PRs |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [N/A] | Design stage |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [N/A] | No new dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [N/A] | Design stage |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Yes] | Session creation, termination and participant removal are audited with trigger, actor and per-participant result, and each back-channel logout outcome under the terminating request's trace id. No event carries device data, the handle, a token or the request's client. Retention follows the deployment's audit configuration |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [N/A] | No new configuration change path |
| 15 | Are data in transit and at rest encrypted? | [Yes] | TLS in transit; at rest follows the deployment's database |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | No new secret |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | Audit events hold no device data, handle or token |
| 18 | Have users been given clear instructions for secure usage? | [Yes] | Docs cover the tracking switch, including that a sign-in with tracking off isn't held to the session timeouts, the full-stop upgrade, and that tokens validated locally stay usable until `exp` |

### Business impact and resilience

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Left to the deployer |

Resilience details to record:
- High availability: refresh, the code, CIBA and device grants, and the exchange of an assertion or ID token that names a session now depend on the session store and fail closed when it is unreachable, so the runtime database's availability bounds sign-in and refresh availability.
- Disaster recovery: restoring the runtime database restores sessions and the deny list together.
- Backups: as for the runtime database.
- Health checks: unchanged.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Yes] | Repository-wide scanning; no new dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Yes] | The configuration docs say what switching tracking off gives up |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Yes] | Sessions record which apps a subject signed in to, so access can be shown and ended |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | No new personal data beyond #3400's device data; direct sessions record the same fields |
| 3 | Is personal data stored securely? | [Yes] | Runtime database |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Same purpose as #3400 |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | Permissions and OU confinement |
| 6 | Are data retention requirements considered? | [Yes] | Rows are deleted at session end and by cleanup at the absolute deadline |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Yes] | Ending a subject's sessions or deleting the subject removes the rows |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Tokens after session expiry | Expiry fires no event. The cap stops access and refresh tokens, and the tokens exchanged from those access tokens, at the absolute deadline, but an access token issued before the idle deadline stays valid until its own `exp` (1 h by default), and so does a token exchanged from it. Refresh tokens stop at once. | Accepted for this specification | Decide idle expiry for access tokens, through an introspection check or a sweeper (tracking: [#6919](https://github.com/thunder-id/thunderid/issues/6919)). Keep the idle timeout longer than the access token lifetime plus the activity refresh interval |
| Exchanged token outlives its subject token | A token exchanged from another issuer's token gets the client's own lifetime, not capped at the subject token's, so it can outlive the subject token. One exchanged from an ID token can outlive the ID token, but not its session's absolute deadline, and one exchanged from an access token this server issued is capped at that token's `exp`. | Accepted for this specification | Decide whether another issuer's token's `exp` caps a token exchanged from it, allowing for clock skew (tracking: [#6919](https://github.com/thunder-id/thunderid/issues/6919)) |
| Locally validated tokens after termination | A resource server that validates tokens locally without the deny-list cache accepts a revoked token until its `exp`. | Documented | Resource servers use introspection or the Resource Server cache; keep access token lifetimes short |
| Families overwritten before the upgrade | Grants whose family was overwritten before #6786 can't be revoked by family. | Bounded | The refresh check stops their refresh tokens when the session or participant ends. Their access tokens expire within one lifetime |
| Participant matched under any OU | The refresh check matches the client's participant under any OU, since a refresh token carries its OU only when the app asks for `ouId`. A client that left the session under one OU but still takes part under another would pass it. | Bounded | Every path that removes a participant today removes all of the client's participations or revokes the family. Match on the OU once tokens always carry it. |
| Atomic API logins | Atomic authentication API logins get no session in this phase, so they can't be listed or ended, and their tokens carry no `sid` or `tfid` and live until `exp`. | Accepted for this phase | Track them in the later phase the specification names, with a direct session created at redemption |
| Tracking switched off | With `session.tracking.enabled: false`, a login through a flow without a Session node gets no session, so it can't be listed or ended, and it isn't held to the session timeouts: its refresh token isn't checked against a session, and no deadline caps its tokens. A code, CIBA or device grant still gets a family of its own. Flows with a Session node still record SSO sessions. | Operator's choice | The configuration docs say what is given up |
| App-native login without a family | With tracking off and no Session node, an app-native login's access token carries no `tfid`: the flow puts none on its assertion, and token exchange only inherits one. No session or family revocation reaches it; RFC 7009 revokes it by itself, and it lives until `exp`. | Open | The auth assert executor puts a new `tfid` on an assertion that records no session |
| App-native revoke | A revoke can't end an app-native app's access on its own: the app can't receive back-channel logout, keeps its own session, and a resource server that validates locally accepts its access token until `exp`. Introspection refuses it at once, and the cap bounds it at the absolute deadline. | Accepted for this phase (listed, not revoked) | Revisit with the specification's open question on app-native revoke |
| ID tokens carry no `tfid` | An ID token isn't revoked with its participant's family, so after logout it stays valid wherever an ID token is accepted until it expires. Token exchange, an ID-JAG request included, refuses it once its session has ended, but a token or ID-JAG exchanged from it earlier carries no family, so logout doesn't revoke it; it ends by the session's absolute deadline. | Open | Put the participant's `tfid` on ID tokens in a follow-up |
| Owner's suspension of an agent | An owner who suspends their agent through `/users/me/agents/{id}/suspend` revokes what was issued through its client, but the agent isn't detached from sessions and its own sessions don't end. | Open | Detach the agent and end its sessions on that path too |

## Appendix

- References: [RFC 7009](https://www.rfc-editor.org/rfc/rfc7009), [RFC 8693](https://www.rfc-editor.org/rfc/rfc8693), [OpenID Connect Back-Channel Logout 1.0](https://openid.net/specs/openid-connect-backchannel-1_0.html), the [back-channel logout threat model](../back-channel-logout/threat-model.md), the [SSO session management specification](../sso-session-management/spec.md).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-18 | Initial threat model, from design discussion #6322. |
| 0.2 | 2026-11-25 | Aligned with spec 0.2 (#6985): a direct session is recorded once its assertion is built, with a family of its own, and `tfid` is a reserved claim. Atomic API logins move to a later phase, and the tracking switch leaves SSO sessions alone. |
| 0.3 | 2026-11-29 | Aligned with spec 0.3 (#7072 and the 2026-11-22 design): the resolver decides from the grant type and what the grant presented, a login without a token family gets a new one while an app-native login with tracking off gets none, access and refresh tokens are capped at the absolute deadline, a sign-in with tracking off isn't held to the session timeouts, and app-native logins are listed but not revoked. |
| 0.4 | 2026-11-30 | Aligned with spec 0.4 (#6956): the refresh check matches the participant by `sid` and client under any OU, recorded with its residual. |
| 0.5 | 2026-12-03 | Aligned with spec 0.7 (#7197 and #7221): the bulk path is `TerminateBySubject`, the bulk revoke and an app's removal, held in a backlog that never makes the call wait (interaction 05 threat 4), a sign-in records its participant under the session row's lock, and a session an app's removal or an RFC 7009 revocation ends revokes and notifies a sign-in that joined it (threat 7 closed and its residual removed), an RFC 7009 revocation finds the participant by its family alone, removes only one of the revoking client's own app, and ends a direct session left without participants (threat 9) and names the revoking client (threat 10), an app's removal and an RFC 7009 revocation lock the session before deleting the participant (threat 7), a bulk job that waits comes back to the backlog (interaction 05 threat 4), and the audit events, which carry no client. |
| 0.6 | 2026-12-04 | Aligned with spec 0.9 (#7226): `TerminateBySubject` revokes the families of the sessions it ends (interaction 05 threat 11) and keeps the session a voluntary credential change was made from (threat 12, residual), a suspended app or agent is detached and notified (threat 13), through the backlog (threat 4), and ending everything after a compromise moves to a later phase (threat 3). An owner's suspension of an agent doesn't detach it yet (residual). |
| 0.7 | 2026-12-04 | Aligned with spec 0.10 (#7149): a token exchanged from an access token this server issued is capped at that token's `exp`, so it ends by the session's absolute deadline (interaction 04 threat 6). Tokens exchanged from an ID token or another issuer's token stay a residual. |
| 0.8 | 2026-12-04 | Aligned with spec 0.11 (#7149): interaction 02 reads the session before it issues, with threats 9 (a grant redeemed after its session ended) and 10 (the session store unreachable at sign-in), and a rotated refresh token takes the earlier deadline a shorter timeout sets (threat 8 and interaction 03). A token exchanged from an ID token is capped at its session's absolute deadline and refused once that session has ended (interaction 04 threats 6 and 7), so only other issuers' tokens stay a residual. Resilience names the sign-in grants' dependency on the session store. |
| 0.9 | 2026-12-06 | Aligned with spec 0.12 (#7149): an ID-JAG requested with an ID token is capped at its session's absolute deadline and refused once that session has ended, like any exchange of that ID token (interaction 04 threat 7), so the residual on ID tokens no longer names the ID-JAG request. |
| 0.10 | 2026-12-08 | Aligned with spec 0.13 (#7221): a sign-in that waited for the session row's lock past the session's deadline fails instead of joining it, judged on the row it locked: interaction 05 threat 7. |
| 0.11 | 2026-12-15 | Aligned with spec 0.14 (#7226 as merged): a suspended app or agent is detached and notified (threat 13). The rest of the account event changes 0.6 describes, the session kept on a credential change (threat 12 and its residual) among them, follow in a separate PR. Sign out everywhere else is the #3400 bulk revoke (threat 1). |
| 0.12 | 2026-12-16 | Aligned with spec 0.15: account events are described as shipped. Their subject criterion revokes the subject's grants before `TerminateBySubject` ends the sessions (interaction 05, threat 3), a code created after the event is refused because its session has ended (threat 11), and no session is kept on a credential change (threat 12), so its residual is removed. |
| 0.13 | 2026-12-17 | Aligned with spec 0.16: the architecture diagram shows the subject criterion an account event's flow writes, and interaction 05 says only logout, the #3400 APIs and sign out everywhere revoke families, both in its description and its data flow. |
