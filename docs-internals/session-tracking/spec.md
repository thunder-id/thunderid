# Session Tracking and Token Lifecycle Specification

- **Status:** Draft
- **Version:** 0.17
- **Related documents:** [threat-model.md](threat-model.md), [Feature issue #3403: Session and token lifecycle dependencies](https://github.com/thunder-id/thunderid/issues/3403), [Design discussion #6322: Session tracking, token lifecycle and session management](https://github.com/thunder-id/thunderid/discussions/6322), [Requirements: Proposal V4 in #5587](https://github.com/thunder-id/thunderid/discussions/5587#discussioncomment-19367566), [SSO session management specification](../sso-session-management/spec.md) (#3400), [Session expiry and token lifetimes #6919](https://github.com/thunder-id/thunderid/issues/6919), [Stable token family #6780](https://github.com/thunder-id/thunderid/issues/6780), [RFC 8693: OAuth 2.0 Token Exchange](https://www.rfc-editor.org/rfc/rfc8693), [RFC 7009: OAuth 2.0 Token Revocation](https://www.rfc-editor.org/rfc/rfc7009)

## Summary

Before this specification, a session existed only when a login flow ran the Session node. Every other login had none: a flow without that node, the atomic authentication APIs, and CIBA or the device grant when their flow had no Session node. Their tokens carried no `sid`, and most carried no token family, so nothing could list them, end them or tie them to a logout. Where a session did exist, its tokens outlived it: a refresh recorded activity on the session but never checked that it was still live, so a refresh token kept working for up to 16 hours after an 8 hour session expired. Tokens from token exchange got no token family by default, so ending the user's session didn't stop an agent acting for the user.

This specification gives every tracked login a session and binds every grant to it:

- **One session model.** A session is `SSO` (reusable), `DIRECT` (never reused), or `OFFLINE` (a separately consented grant that survives its interactive origin). All live in `SESSION`, have a `sid` and participants, and are listed and ended by the same code, including the #3400 APIs.
- **A session belongs to its subject, a user or an agent.** Users and agents share one ID space, so an agent that signs in as itself owns a session exactly as a user does.
- **A participant is a client the subject signed in to.** It is recorded when the login completes, as the Session node already does for SSO sessions. Token exchange adds no participant. An exchanged token inherits the subject token's token family, so it ends whenever the grant it came from ends, including when the session ends. Who acted is in the token: the requesting client in `client_id`, and the actor in `act` when the request or the client supplies one.
- **Refresh checks the binding.** A refresh needs a live session and a live participant.
- **Tokens stop at the absolute deadline.** Access and refresh tokens are capped at the session's absolute deadline when they are issued.
- **One termination path.** Logout, the #3400 revocation APIs, app removal and account events all go through `session.Service`, which ends the sessions and triggers back-channel logout. Logout, the #3400 APIs and app removal revoke the participants' token families, and an account event's flow writes a subject criterion first.

One decision governs the rest:

> Every grant belongs to exactly one participant, and the participant's token family is the only handle needed to end it. Nothing that derives from a grant, including an exchanged token, is recorded separately.

Out of scope:
- How access tokens, and the tokens exchanged from them, end at the idle deadline (V4 R2.5, R2.7). This is decided in [#6919](https://github.com/thunder-id/thunderid/issues/6919). This specification caps access and refresh tokens at the session's absolute deadline, a token exchanged from an access token at that token's `exp` (V4 R8.3), and one exchanged from an ID token at the deadline of the session its `sid` names. A refresh token stops working as soon as its session expires.
- SAML (#6843), detached delegation, expiry notifications, SSF and CAEP, a session extend API (V4 R3.6), SDK presence detection (V4 R3.7), and self-service for an agent's owner. They are later phases of #6322.
- Atomic authentication API logins, a later phase of #6322. Until then they get no session, and their tokens carry no `sid` or `tfid`. They aren't flows and don't know the app until it redeems the assertion, so tracking them means a direct session created at redemption, with `FLOW_ID` nullable. AC1.3 moves with them.
- Removing one app from a live SSO session (V4 R10.12). The app could sign in again silently through the same session, so removal wouldn't end its access. A removal that sticks needs the app's consent withdrawn, which belongs to the authorized apps work.
- My Account screens for agents' sessions. The Console's Sessions tab on an agent's page lists and revokes the agent's own sessions, as the [SSO session management specification](../sso-session-management/spec.md) specifies (#7207).
- Consent. None of the actions here withdraws an app's stored consent.
- Ending every session and revoking every grant after a credential compromise, with the administrator route or inbound signal (SSF or CAEP) that reports one. AC7.4 moves with it.
- Keeping the session a self-service credential change is made from, so the user isn't asked to sign in again there. Until then, a credential change ends every session, the one it was made from included. AC7.2 moves with it.
- An agent its owner suspends through `/users/me/agents/{id}/suspend`. The owner's suspension revokes what was issued through the agent's client, but doesn't yet detach the agent from sessions or end its own sessions, as an administrator's suspension does.

## Offline sessions (`OFFLINE`)

An offline grant is a separate session, not a longer lifetime for the browser's SSO or direct session.

- A client must be explicitly allowed by the administrator (`allowOfflineAccess`), request `offline_access` on an authorization-code response, and obtain a fresh interactive consent decision (`prompt=consent`). Silent `prompt=none` and SSO-session authorization never establish offline access. A client without the administrator policy, or a request without a code response, has the scope ignored.
- The grant gets its own `OFFLINE` row and its own token-family ID. Reusing the interactive session's family would let browser logout revoke the offline grant, so the family is deliberately independent.
- `ORIGIN_SESSION_ID` records the interactive session that established the grant for provenance only. It is not a foreign key and is never consulted for offline liveness; ending or expiring the origin cannot end the offline session.
- Offline sessions have independent `offlineIdleTimeoutSeconds` and `offlineAbsoluteTimeoutSeconds` limits in the existing `session` configuration. Defaults are 30 days idle and 90 days absolute, subject to the deployment's existing maximum idle and absolute limits. The grant is additionally capped at the persisted consent's validity deadline when that consent expires sooner. Refresh activity slides only the offline idle deadline and never beyond the consent/absolute deadline. Access, ID and refresh tokens are capped at that deadline.
- A refresh requires a live offline session and the application participant that holds the grant's family. Refresh rotation and replay detection remain unchanged. Revoking the family removes its participant and ends an empty offline session.
- Sign-out of the origin session does not revoke the offline family and does not send back-channel logout for the offline session. Sign-out-everywhere, explicit grant revocation, consent withdrawal, application removal, credential reset and account disable/delete must still end offline access through the existing session/revocation lifecycle. Consent withdrawal records a time-bounded `consent_id` criterion retained for the configured offline absolute lifetime, rejects authorization codes created before the withdrawal cutoff, and allows a later explicit re-consent to establish a fresh grant with a new token family.
- Offline sessions appear in the existing subject/application session lists and are revocable through the existing session-management API. The Console labels them as “Offline access”; they are never considered by the SSO resolver.

The existing runtime-persistent database needs an explicit upgrade before deploying code that reads `ORIGIN_SESSION_ID`. Run `bash backend/scripts/upgrade_runtime_persistent_offline_sessions.sh` with the matching database type (supply PostgreSQL credentials through `PGPASSWORD`, not a command-line argument); it upgrades the existing `SESSION` table and preserves existing SSO/DIRECT rows. The command is not run automatically and must be applied to the target database as a separately controlled migration.

## Architecture

The feature extends existing components. It adds no package.

| Component | Responsibility |
|---|---|
| `session.Service` (`internal/flow/session`) | Owns `SESSION` and `SESSION_PARTICIPANT`. Gains `CreateDirect` and `CreateOffline`, consent-scoped offline termination, an internal `RemoveParticipant` and type-specific live checks used by refresh. `TerminateBySubject` ends every session of a subject, after its caller has written a subject criterion bounded at the change. |
| Session node (`SessionExecutor`) | Creates or joins an SSO session, as today. Fails the login when it can't generate a token family. |
| Auth assert executor | When the flow established no session, generates a `sid` and `tfid`, puts them on the assertion, then records the direct session with the app as its participant. |
| Binding resolver (`internal/oauth/oauth2/tokenservice`) | Decides every grant's binding from its grant type and what the grant presented. Every grant takes its binding from it instead of deciding on its own. |
| Grant handlers (`internal/oauth/oauth2/granthandlers`) | Code exchange, CIBA and device code put the binding's `tfid` on the tokens. Refresh checks the session and participant. Token exchange inherits the subject token's family, caps a token exchanged from an access token at that token's `exp`, and caps one exchanged from an ID token, an ID-JAG included, at its session's absolute deadline. Access and refresh tokens are capped at the session's absolute deadline. |
| Session management (`internal/flow/session`, `api/session.yaml`) | The #3400 APIs, extended with an agent filter, session type and subject type. |
| Back-channel logout (`internal/oauth/oauth2/logout/backchannel`) | Gains a bulk path that doesn't drop notifications. A suspended client detached from a session is notified like a participant of an ended one. |

```mermaid
flowchart TB
    subgraph Login["Login"]
        SN["Session node<br/>SSO session"]
        AA["Auth assert executor<br/>direct session when none"]
    end
    subgraph Issue["Token issuance"]
        BR["Binding resolver"]
        GH["Grant handlers<br/>code, CIBA, device, refresh, exchange"]
    end
    subgraph Store["session.Service"]
        S[("SESSION")]
        P[("SESSION_PARTICIPANT<br/>one tfid per participant")]
    end
    subgraph End["Ending"]
        MGT["#3400 APIs"]
        TRG["Logout, app removal"]
        AE["Account events"]
        DL[("Deny list<br/>token_family, subject, consent_id")]
        BCL["Back-channel logout"]
    end
    SN --> S
    AA --> S
    GH --> BR
    GH -->|"add participant"| P
    GH -->|"refresh: live check"| P
    MGT --> Store
    TRG --> Store
    AE -->|"subject criterion first"| DL
    AE --> Store
    Store -->|"revoke families"| DL
    Store -->|"TerminatedSession"| BCL
```

The feature uses these existing seams without changing their contracts:

| Seam | Use |
|---|---|
| Criteria revoker | Writes `token_family` criteria to the deny list for the participants that logout, the #3400 APIs and app removal end. An account event's flow writes a `subject` criterion through it before its sessions end. |
| Token validator and the Resource Server cache | Check the deny list by `tfid`; the Authorization Server token validator also checks the consent ID carried by offline access and refresh tokens. Consent criteria are time-bounded at withdrawal and retained for the maximum offline token lifetime. |
| Session termination topic | `TerminatedSession` events drive back-channel logout, as specified in [the back-channel logout specification](../back-channel-logout/spec.md). |
| Revocation executors (`CriteriaRevocationExecutor`, `SessionRevocationExecutor`) | Run the non-session triggers as system flows. |
| `ENTITY` | Resolves a `SUBJECT_ID` to a user or an agent, and an `APP_ID` to an application or an agent. |

## Detailed design

### Session types and ownership

A session is `SSO` or `DIRECT`:

| Type | Created by | Reusable | Handle and checkpoints |
|---|---|---|---|
| `SSO` | The Session node | Yes, through its cookie or `device_secret` handle | Yes |
| `DIRECT` | The auth assert executor | No. `Resolve` returns SSO sessions only. | No |

`SUBJECT_ID` is the entity that authenticated: a user, or an agent that signed in as itself. Users and agents share the `ENTITY` ID space, so the session stores no subject category; a view that needs it reads it from `ENTITY`.

A participant is a client the subject signed in to: one row per session, client and organization unit, holding the participant's token family. `APP_ID` is an application or an agent's OAuth client.

### Creating the session

Every tracked login has a session before any token is issued.

| Login | Session created by | Type |
|---|---|---|
| Flow with the Session node | Session node (create or join) | SSO, as today |
| Flow without the Session node | Auth assert executor, when no `sid` is in the flow's runtime data | Direct |
| CIBA, device grant | As for any flow: the Session node when the flow has one, otherwise the auth assert executor | SSO with a Session node, otherwise direct |
| Native SSO, `prompt=none` | Session node (join) | SSO, as today |
| Atomic authentication APIs | None yet (see Out of scope) | Not tracked |

When the flow's runtime data has no `sid`, the auth assert executor generates the session's `sid` and a new `tfid`, builds the assertion with them, and only then calls `session.Service.CreateDirect(sid, subject, client, tfid, ou)`. That writes the session row and the client's participant row in one transaction. A login whose assertion fails records nothing. The ids never enter the runtime data, so a retry or a later assertion in the same execution records its own. The participant is recorded when the login completes, as the Session node already does for SSO sessions. The code exchange, the CIBA and device token responses, and the token exchange of an app-native flow's assertion then only carry the assertion's `tfid` onto the tokens; none of them writes a participant.

A Session node save skipped because the session belongs to another subject leaves no `sid`, so that login gets a direct session too. Its `tfid` is always new: the family the Session node offered may already be the other subject's. Like `sid`, `tfid` is a reserved assertion claim, so a user attribute with that name can't replace it in an app-native assertion.

A login whose tokens are never issued, for example an abandoned redirect or an app that never redeems its assertion, leaves the app listed in the session until the idle deadline, when the session expires and leaves the list, as SSO sessions do today. No credential exists for it, and cleanup removes the session at its absolute deadline.

For CIBA and the device grant, the flow runs in the browser where the user approves, under the requesting client's application, so the polling client is recorded as the participant like any other login: of the SSO session when the flow has a Session node, otherwise of a direct session. Signing out in that browser therefore also ends the polling client's tokens. When `device_sso` is authorized, the device grant also returns a device secret carrying the approving browser's SSO session (#6906). The device can later exchange it through Native SSO, which joins it to that session as a participant like any other Native SSO login.

```mermaid
sequenceDiagram
  participant G as Gate or app
  participant F as Flow engine
  participant S as session.Service
  participant O as OAuth (authorize, token)
  G->>F: run login flow (no Session node)
  F->>F: authenticate subject
  F->>F: generate sid and tfid, build the assertion
  F->>S: CreateDirect(sid, subject, client, tfid, ou)
  S-->>F: session and participant written
  F-->>G: assertion (sub, sid, tfid)
  G->>O: callback with assertion
  O->>O: authorization code keeps sid, tfid
  G->>O: code exchange
  O-->>G: tokens (tfid; sid on ID and refresh tokens)
```

A failure to generate a `tfid`, in the Session node or the auth assert executor, or to record the direct session, fails the login. A grant without a family or a session couldn't be ended on its own.

### Binding decision at issuance

One resolver, `tokenservice.ResolveBinding`, decides every grant's binding. It decides from the grant type and what the grant presented: the login's assertion, or the token being refreshed or exchanged. Each rule maps to a grant type:

```
ResolveBinding(grantType, from) -> binding
  authorization code, CIBA, device code -> from (the assertion's sid and tfid); no tfid: a new one, keeping any sid
  refresh, token exchange               -> from (the refresh token's sid and tfid, or the subject token's tfid)
  client credentials, JWT bearer        -> none
  any other grant type                  -> error
```

Each caller passes what its grant presented, never a decision, and client credentials and JWT bearer pass nothing. The code, CIBA and device grants call the resolver when the code is created or the approval is recorded, and the other grants when they issue tokens. Every grant takes its binding from the resolver, even where the rule passes it through or gives none, so a grant type without a rule fails instead of issuing tokens that no session or family covers.

Native SSO runs the code grant's silent authorization, so it takes the code rule. An app-native flow's assertion is redeemed through token exchange, so its access token inherits the assertion's `tfid`. An atomic API assertion carries no `tfid`, so its tokens get none (not tracked yet). A JWT bearer subject is asserted by another issuer, which holds its session.

**A login without a token family.** A code, CIBA or device login whose assertion carries no `tfid` gets a new family when its grant is created, and keeps the assertion's `sid` if it has one. A failure to generate the family fails the grant. Every assertion that names a session carries its participant's `tfid`, so in practice this is a login that recorded no session, with tracking off and no Session node. Its grant can still be revoked on its own (RFC 7009, refresh or code replay), but no session governs it. An app-native login with tracking off gets no family: token exchange only inherits one, and the flow puts none on the assertion. No session or family revocation reaches its access token; RFC 7009 still revokes it by itself. Giving it a family needs the auth assert executor to put a new `tfid` on an assertion that records no session.

The binding (`sid` and `tfid`) is fixed at issuance. Changing configuration never rebinds tokens already issued.

| Subject / Client | App | Agent |
|---|---|---|
| **User** | Login: participant of the user's session. Token exchange: inherits the subject token's family. | Token exchange: inherits the subject token's family, with `act` naming the agent. |
| **Agent** | Login: participant of the agent's session (the agent signed in to the app). | Itself: not tracked. Another agent acting for it: inherits the subject token's family. |
| **App** | Not tracked (machine to machine) | Not tracked |

**Listing and revoking, by app type.** Every session is listed, whichever protocol created it. A revoke always runs the same termination (see [Ending sessions](#ending-sessions)); how far it reaches the client depends on the protocol.

| App type | Listed | Revoked | Why |
|---|---|---|---|
| OAuth 2.0 and OIDC, redirect-based | Yes | Yes | The flow records the session and the app as a participant. A revoke revokes the participant's token family, so its tokens stop at ThunderID, and back-channel logout tells the app. |
| App-native | Yes | No | The same flow records the same session, so the login is listed. A revoke ends SSO reuse and revokes the family behind the exchanged access token, so introspection refuses it. But there is no refresh token to refuse, a native app can't receive back-channel logout, and a resource server that validates locally accepts the token until its `exp`. A revoke can't end the app's access on its own, so it is list-only in this phase. |
| SAML (later phase) | Yes | No | The service provider is a participant, but SAML issues no token to revoke. Its session can only be asked to end, through Single Logout. |
| Atomic authentication APIs (later phase) | No | No | No session is recorded, and their tokens carry no `sid` or `tfid`. They work until `exp`. |

What a termination reaches in this phase:

| App type | Stops at once | App is told | Keeps working until `exp` |
|---|---|---|---|
| Redirect-based | The refresh token; access tokens at introspection and userinfo; SSO reuse | Back-channel logout, to its registered URI | Access tokens at resource servers that validate locally |
| App-native | SSO reuse with the handle; the access token at introspection | Nothing it can receive; it finds out at its next flow run | The access token at resource servers that validate locally, and the app's own session |

A UI reports the result as "access revoked", "asked to sign out" or "couldn't reach", never "signed out".

**Tracking switch.** With `session.tracking.enabled: false`, no direct session is recorded. A flow with a Session node still records its SSO session, since the admin added the node to get one, so SSO keeps working. The switch applies to new logins only. The configuration documentation says what is given up: a login through a flow without a Session node gets no session, so it can't be listed or ended, and its tokens carry no `sid`. It isn't held to the session timeouts either: a refresh has no session to check, and no absolute deadline caps its tokens' `exp`.

### Stable token families

Each participant has one token family while that family is live. A rejoin of the same client in the same session reuses it, so logout covers every grant the client holds in the session. If the stored family was already revoked (RFC 7009, refresh replay or code replay), the rejoin takes the new `tfid` with a compare-and-swap; the revoked family's tokens are already dead, so nothing is lost. This lands as the fix for [#6780](https://github.com/thunder-id/thunderid/issues/6780) in #6786 and is a prerequisite here.

CIBA and device-code tokens get a `tfid`.

### Refresh enforcement

| Step | Behaviour |
|---|---|
| Live check | Refresh loads the session by `sid`, and the participant by `sid` and the client from the refresh token's claims, under any OU, using the deadlines from before this request. A session that has ended, expired or is missing, or a missing participant, returns `invalid_grant`. |
| Activity | Only a refresh of a participant's own grant moves the session's idle deadline, at most once per activity refresh interval. Exchanged tokens get no refresh token, so an agent acting for the user can't keep the session alive. |
| Activity write failure | The refresh proceeds when `RecordActivity` fails, as today. A lost write can only make the session expire early, never late. |
| Expiry cap | The new access token's `exp` is capped at the absolute deadline the live check loaded. A rotated refresh token keeps its `exp`, capped at that deadline too. |
| Store outage | If the session store can't be reached, the refresh fails with `server_error`. The deny list is in the same database, so there is no deny-list-only fallback. |
| Introspection | No session lookup. Deny list and `exp`, as today. The cap covers absolute expiry. |

The participant is looked up by `sid` and client, not by `tfid` or OU. A refresh token whose family was overwritten before the upgrade (#6780) has a `tfid` no row holds, and tokens issued before the upgrade keep working until they expire. A refresh token carries its OU only when the app asks for the `ouId` attribute, so the lookup can't match on it.

```mermaid
sequenceDiagram
  participant C as Client
  participant T as Token endpoint
  participant S as session.Service
  participant D as Deny list
  C->>T: grant_type=refresh_token
  T->>D: tfid or jti revoked?
  D-->>T: no
  T->>S: live check (sid, client)
  alt session or participant ended, expired or missing
    S-->>T: not live
    T-->>C: 400 invalid_grant
  else live
    S-->>T: deadlines
    T->>S: RecordActivity
    T-->>C: tokens, exp capped
  end
```

Ended, expired and unknown sessions all return the same `invalid_grant`, so the response reveals nothing about the session.

### Session expiry

A session ends at whichever deadline comes first. Expiry fires no event; it is enforced where a deadline is checked.

| Rule | Default | Set or moved by | What happens then |
|---|---|---|---|
| Idle deadline (`IDLE_EXPIRES_AT`) | 2 h after the last activity | Set at login. Moved by a sign-in through the session (SSO reuse) and by a refresh of a participant's own grant, at most once per activity refresh interval (60 s). Not moved by access token use, token exchange, or a refresh whose activity write fails. | The session is expired: refresh returns `invalid_grant`, SSO reuse asks for credentials, and the session leaves the list. Cleanup deletes the row at the absolute deadline. |
| Absolute deadline (`ABSOLUTE_EXPIRES_AT`) | 24 h after login, from #6796 | Set at login. Never moved. | Same as idle. No access or refresh token outlives it. |
| Access token `exp` | 1 h | Set at issuance: the app's lifetime, capped at the absolute deadline. | Rejected once `exp` passes. A token issued before the idle deadline stays valid until its `exp`, even after its session expires ([#6919](https://github.com/thunder-id/thunderid/issues/6919)). |
| Refresh token `exp` | 24 h, kept on rotation | Set at login, capped at the absolute deadline. A rotated refresh token keeps the original `exp`, or the deadline when a shorter timeout has moved it earlier. | `invalid_grant`. The refresh check also rejects it as soon as the session expires. |
| Exchanged token `exp` | The client's access token lifetime | Set at issuance, with no refresh token. A token exchanged from an access token this server issued is capped at that token's `exp`, so it ends by the session's absolute deadline too, however often it is exchanged again. An app-native login's assertion is exchanged as a login, so its access token is capped like any login's. A token exchanged from an ID token this server issued is capped at the absolute deadline of the session its `sid` names, and so is an ID-JAG issued for one. A token exchanged from another issuer's token keeps the client's lifetime. | Rejected once `exp` passes. |

Access and refresh tokens get `exp = min(now + lifetime, absolute deadline)` when they are issued, so none outlives the session's absolute deadline, even at a resource server that validates tokens locally. `now` is the instant the builder stamps as `iat`, so a token built as the deadline passes comes back already expired rather than outliving the session. At login, the deadline is read from the session; on refresh, the live check has already loaded it. If the session store can't be reached at login, the grant fails with `server_error` and issues nothing. The authorization code or the assertion is spent by then; a CIBA or device request isn't, so its client can poll again. A login whose session has ended or expired by then gets no tokens: the code, CIBA and device grants answer `invalid_grant`, and the exchange of an app-native login's assertion answers `invalid_request`, as RFC 8693 does for an unacceptable subject token. An app-native login's access token, from the exchange of its assertion, is capped as a login's is. A token exchanged from an access token this server issued gets `exp = min(now + lifetime, subject token's exp)`, so a chain of exchanges never outlives the first access token, or its session, and a subject token with no whole second left answers `invalid_request`. A token exchanged from an ID token this server issued is capped at the absolute deadline of the session its `sid` names, read as an assertion's is: an ID token whose session has ended or expired answers `invalid_request`, and one whose session can't be read answers `server_error`. An ID token with no `sid`, from a login that recorded no session, isn't capped. A token exchanged from another issuer's token keeps the client's lifetime, and the ID token itself isn't capped, since no resource server accepts it as an access credential.

A refresh near the absolute deadline gets a shorter access token. With the absolute deadline at 8:00 PM:
- a refresh at 7:30 PM issues an access token that expires at 8:00 PM, not 8:30 PM;
- the refresh token's own `exp` was capped at 8:00 PM when it was issued;
- after 8:00 PM, a refresh returns `invalid_grant`, SSO reuse asks for credentials, and the user signs in again.

Idle expiry isn't capped: an access token issued before the idle deadline works until its own `exp`. Choose an idle timeout longer than the access token lifetime plus the activity refresh interval (#6919).

Ending a session early doesn't wait for a deadline. Logout and the #3400 APIs revoke the participants' token families at once, which also stops the tokens exchanged from them. An account event's flow writes its subject criterion before the sessions end.

Each session keeps the deadlines it was given at login, and a longer timeout set later doesn't stretch them. A shorter timeout, including one set through the server configuration API, applies to existing sessions too: a session past it has ended, and its tokens are capped at its start plus that timeout.

### Token exchange

Token exchange never adds a participant and never creates a session. An exchanged token stays inside the grant it came from: it inherits the subject token's token family, gets no refresh token, and, when exchanged from an access token, expires no later than that token. A token exchanged from an ID token, an ID-JAG included, expires no later than its session's absolute deadline, and none is issued once that session has ended. The requesting client, and whether the request carries an `actor_token`, decide only what goes in `act`, not how the token is bound. A client can't choose its way out of the user's session.

`oauth.token_exchange.token_family` is removed. Every exchange of a subject token that carries a `tfid` inherits it. With `none`, an exchanged token kept working after logout or after the app's grant was revoked, until its own `exp`. No use case needs that, and RFC 8693 leaves revocation propagation to the implementation (section 2.1). Configuration keys are decoded strictly, so a configuration that still sets it fails to start with an unknown key error. The release notes list the removal as a breaking change.

| Case | Detected by | Binding |
|---|---|---|
| Native SSO | Subject token is a `device_secret` | A login: participant of the SSO session, with a refresh token |
| Exchange of a tracked token (the app's own backend, another app, or an agent acting for the subject) | Subject token carries a `tfid` | Inherits the subject token's `tfid`. No refresh token. An agent gets `act` naming it, as does an application with `includeActClaim` on. |
| No session behind the subject token | External issuer, or a token with no `tfid` | Not tracked. No refresh token. An ID token's `sid` still caps it at that session's absolute deadline. |
| Atomic API assertion | Self-issued, with an `assurance` claim and no `sid` | Not tracked yet (see Out of scope). No `sid` or `tfid`. |

An app-native flow's assertion falls in the second row: it carries the participant's `tfid`, which the exchanged token inherits, and the flow already recorded the participant. With tracking off and no Session node, the assertion carries no `tfid`, so it falls in the third row.

V4 R8.0 detects delegation by the `actor_token` to decide the binding. That is amended: every exchange of a tracked token is bound the same way, and the actor is recorded only in `act`.

An exchanged token ends with everything that revokes the source grant's family:
- ending the session (logout, the #3400 APIs, sign out everywhere);
- deleting or suspending the app the user signed in through;
- the app revoking its own token (RFC 7009), or a refresh or code replay on its grant.

That is V4 R2.10's cascade, with no link to store. To keep acting, an agent needs a fresh subject token, which only the app can get by refreshing its own grant.

An agent acting for the user isn't listed on its own. Its access is contained in the app's grant, so the app's entry in the session list covers it, and ending the session stops the agent.

**Scopes.** Exchange keeps or reduces scopes, as today: a requested scope outside the subject token's, or outside the subject's authorization when the app maps it, is left out of the exchanged token. The resolver adds no path that widens them. Up-scoping needs step-up, which is a new login.

### Ending sessions

Every entry point goes through `session.Service`, the same path #3400's revoke API and sign-out use: revoke the participants' token families (reason `session_logout`), delete the rows, then publish `TerminatedSession` for back-channel logout. Termination fails if the deny list can't be written. `TerminateBySubject`, which account events call, revokes nothing itself: its caller writes a subject criterion bounded at the change first.

**A sign-in that joins a session as it ends.** A sign-in records its participant in a transaction that first locks the session row: a key share lock in PostgreSQL, which a delete waits for and an activity update doesn't, and in SQLite, which locks the database rather than a row, a write that changes nothing. A termination's delete then either waits for the participant write and deletes, revokes and notifies that participant with the rest, or has already removed the session, and the sign-in finds it gone and fails. Since the lock can wait, the sign-in judges expiry on the row it locked, and fails for a session that expired meanwhile too. No participant is left that no termination reaches. An app's removal locks each session against every writer (`FOR UPDATE` in PostgreSQL) before it deletes the app's participant, so a sign-in rejoining the session waits for the removal: the removal can't hold the participant row while the sign-in holds the key share lock its session delete would wait for. An RFC 7009 revocation takes the same lock before it deletes its participant, so a second revocation of the grant, such as of its access and refresh tokens at once, waits for the first and then finds the participant gone or the session ended.

| Action | Service call | Sessions |
|---|---|---|
| Logout, end one session | `Terminate` | That one ends |
| Sign out everywhere (else) | The #3400 bulk revoke, optionally keeping the session the caller's token was issued in. It ends each session as `Terminate` does, and revokes the families itself instead of relying on a subject criterion, which would also kill the kept session. | All (others) end |
| App or agent deleted | `DetachApplication` (exists). A session it leaves with no participant ends, and a sign-in that joined it meanwhile is notified. The deleted client isn't, since its registration is gone. | Continue without it |
| App or agent suspended | `DetachApplication`, new for suspend. A session it leaves with no participant ends, as on a deletion. The suspended client keeps its registration, so it is notified for each session it leaves, with the reason `application_suspended`. | Continue without it |
| Agent's own sessions, agent suspended or deleted | `TerminateBySubject` for the agent | End |
| Last grant revoked (RFC 7009) in a direct session | The family is revoked (as today) and the participant removed through the internal `RemoveParticipant`. A direct session with no participant left ends. | Direct: may end. SSO: continues, and the app can sign in again through it with a new family. |

**Removing the participant of a revoked grant.** `RemoveParticipant` finds the participant by the revoked token family alone, through an index on `TFID`: an access token names no session, a token names its OU only when the app asks for `ouId`, and its `sub` is the attribute the app maps the subject to, when it maps one, which no session records, so the family is the one key every token of the grant carries. The session row is locked before the participant is deleted, in the order a termination takes them, and the participant is deleted only while it still holds the family, so one that took a new family since keeps its row. A direct session it ends is announced like any other termination: the session delete returns a sign-in that joined meanwhile, whose family is revoked and which is notified. Only an RFC 7009 revocation that revokes the family removes the participant; one that revokes the single token (`on_explicit_revoke: false`) leaves it. Only a participant of the revoking client's own app is removed: a token exchange gives the token it issues the subject token's family, so another client's revocation of that token leaves the subject token's participant, and its session, as they are. The family is revoked before the participant is looked up, so a failed removal doesn't fail the revocation: it is logged, nothing retries it, and the participant stays listed, a direct session included, until the session is ended or expires.

**Non-session triggers.** They run as system flows for user and agent deletion and credential update, and as administration flows for user, agent and app suspension. Each writes a subject criterion bounded at the change, then calls `TerminateBySubject`, which ends the subject's sessions and announces each one that had not expired. Flow validation requires the criteria revocation step in any flow with the session revocation step. The criterion reaches no grant issued after its cutoff, such as one whose sign-in completed before the change but whose authorization code is created after it. That code is refused anyway, since its session has ended (AC13.4), which keeps AC7.5:

| Trigger | Effect | Wired through |
|---|---|---|
| Forgotten password | End all sessions | Credential update system flows |
| Voluntary credential change | End all sessions, the one the change was made from included | Credential update system flows |
| Account disabled (suspended) or deleted | `TerminateBySubject`, after the subject criterion | Suspend and delete flows, for users and agents. A suspended or deleted app or agent is also detached. |

**Results.** Every session created and ended, and every participant removed, is recorded in the audit trail, one event per participant:

| Event | When | Actor | Details |
|---|---|---|---|
| `session.create` | A sign-in records a direct session, or establishes an SSO session | The subject who signed in, also the event's subject | `session_type`, `participant`, `participant_ou` |
| `session.terminate` | A session ends, once for each participant it had, or once for a session with none | Whoever the request names. For an RFC 7009 revocation, the client | `trigger`, `participant`, `participant_ou`, `credentials` |
| `session.participant.remove` | A participant leaves a session that continues, or that ends without it | As for `session.terminate` | `trigger`, `participant`, `participant_ou`, `credentials` |
| `session.participant.notify` | Back-channel logout settles a participant of an ended session, or the session ends while back-channel logout is off | The deployment | `trigger`, `participant`, `notification`, `channel` |

- `trigger` is `sign_out`, `session_revocation`, `subject_revocation`, `grant_revoked` (an RFC 7009 revocation), `application_removed` or `application_suspended`.
- `credentials` is `revoked` or `none_held`.
- `notification` is `delivered`, `failed` with the reason code as the outcome's reason, or `not_supported` when the client has no back-channel logout URI, or back-channel logout is off. Delivery is asynchronous, so the outcome is recorded when it finishes, under the terminating request's trace id.
- Every event names the session by its `sid` as its target. Only `session.create` names the subject; the later events are found through the session id, so a deleted subject's sessions are still traced.
- No event carries the session's handle, its device data, a token or a token family. None records the request's client either, since a sign-in or sign-out comes from the session's own device; the access log keeps the request's peer under the same trace id.

A revocation through the API also returns a result per participant, as #7138 does: `credentials`, and `notification` as `requested` when a sign-out request was queued, `not_supported`, or `failed` when it couldn't be queued, with the `channel` it went by. A termination that couldn't revoke the credentials fails, so the response never reports access that is still live. The delivery outcome isn't known when the response is sent, so the response says what was asked, and the audit trail records what was delivered.

**Bulk termination.** The back-channel queue drops a notification when it is full, and `TerminateBySubject` enqueues one per live session, so a large bulk termination can overflow it (#7061). Bulk calls, `TerminateBySubject`, the #3400 bulk revoke (`DELETE /sessions?userId=` and `DELETE /users/me/sessions`) and an app's removal or suspension, mark their terminations bulk, and back-channel logout holds them in a backlog of its own instead of its queue. Its workers take from the backlog only once the queue is empty, so a bulk call never waits for queue space and never takes a sign-out's place. The one drop that still happens is at shutdown, recorded as `failed` with reason `shutdown`.

Expiry sends no notification, and a session that had already expired when it is ended is deleted without one. Token-based clients find out at their next refresh.

### Data model

SSO and direct sessions share one table, so storage, the refresh check, termination and listing each have one code path. The participant table keeps its shape: no role, no link between participants.

```sql
CREATE TABLE "SESSION" (
    SESSION_ID VARCHAR(36) NOT NULL,         -- the sid
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    TYPE VARCHAR(10) NOT NULL CHECK (TYPE IN ('SSO', 'DIRECT')),
    SUBJECT_ID VARCHAR(36) NOT NULL,         -- a user or an agent (one ENTITY id space)
    FLOW_ID VARCHAR(36) NOT NULL,
    FLOW_VERSION INTEGER NOT NULL,
    FLOW_EXECUTION_ID VARCHAR(255),          -- SSO only
    HANDLE_ID VARCHAR(255),                  -- SSO only: the cookie or device_secret handle
    AUTHENTICATED_AT TIMESTAMP NOT NULL,
    CREATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    LAST_ACTIVE_AT TIMESTAMP NOT NULL,
    IDLE_EXPIRES_AT TIMESTAMP NOT NULL,
    ABSOLUTE_EXPIRES_AT TIMESTAMP NOT NULL,
    PROPERTIES JSONB,                        -- user agent and IPs (#3400)
    STATE VARCHAR(50) NOT NULL,
    VERSION INTEGER NOT NULL,
    UPDATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID),
    CHECK (TYPE <> 'SSO' OR (FLOW_EXECUTION_ID IS NOT NULL AND HANDLE_ID IS NOT NULL))
);

CREATE TABLE "SESSION_PARTICIPANT" (
    SESSION_ID VARCHAR(36) NOT NULL,
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    APP_ID VARCHAR(36) NOT NULL,             -- the client: an app, or an agent
    OU_ID VARCHAR(36) NOT NULL DEFAULT '',
    TFID VARCHAR(36) NOT NULL,               -- stable while the family is live (#6786)
    FIRST_JOINED_AT TIMESTAMP NOT NULL,
    LAST_ACTIVE_AT TIMESTAMP NOT NULL,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID)
);
```

| Table | Change | Why |
|---|---|---|
| `SESSION` | `HANDLE_ID` and `FLOW_EXECUTION_ID` nullable, with a CHECK | A direct session has no handle and no checkpoints. It records no flow execution, since one execution can sign in more than one subject, as a linking flow does. The CHECK keeps both required for `SSO`. |
| `SESSION` | `FLOW_ID` and `FLOW_VERSION` stay `NOT NULL` | Every tracked login runs a flow, direct ones too. `FLOW_ID` becomes nullable when atomic API logins are tracked. |
| `SESSION` | `IDLE_EXPIRES_AT` and `ABSOLUTE_EXPIRES_AT` `NOT NULL` | The service already sets both on every write. A row without one would never be cleaned up. The `IS NULL` guards in the slide query go. |
| `SESSION_PARTICIPANT` | `TFID` `NOT NULL` | Every participant can be revoked on its own. A row without a `tfid` is deleted on upgrade, since its tokens carry none either. |
| `SESSION_PARTICIPANT` | Index `idx_session_participant_tfid` on `(DEPLOYMENT_ID, TFID)` | An RFC 7009 revocation finds the participant by the revoked family alone (see [Ending sessions](#ending-sessions)). |
| `SSO_SESSION_CONTEXT` | No change | Checkpoints belong to SSO sessions only |

**Migration.**
- ThunderID doesn't migrate schemas, so the release notes carry the SQL. Existing rows are kept, so live sessions survive the upgrade.
- **Before the change:** delete sessions without both deadlines, with their checkpoints and participants, and participants without a `TFID`. Current versions write neither, so this only removes leftovers.
- **Postgres:** drop `NOT NULL` from `FLOW_EXECUTION_ID` and `HANDLE_ID`, set it on the deadlines and `TFID`, and add the CHECK.
- **Both:** create `idx_session_participant_tfid`.
- **SQLite:** can't change `NOT NULL` in place, so it rebuilds both tables (create, copy, drop). There are no foreign keys, so the rebuild is self-contained.
- **Full-stop upgrade.** Mixed versions can't share the schema. A cluster stops every node, applies the SQL, then starts the new version. v1 deployments also apply the `SSO_*` rename from #6331 first, and replace any copy of `postgres-cleanup.sql` they schedule themselves.

**Cleanup** keeps removing sessions past their absolute deadline, with their checkpoints and participants. An idle-expired session is already rejected by refresh and SSO reuse and left out of the session list, so its rows can wait for that sweep. `IDLE_EXPIRES_AT` stays unindexed, so the activity update remains an in-place (HOT) update in PostgreSQL.

**Row volume.** Every tracked login writes a session row, kept until its absolute deadline. Size the table as logins per day times the absolute timeout.

**Device data.** `PROPERTIES` stays as the #3400 specification defines it. Direct sessions record it the same way, so they show the same details in the session list.

### API

The #3400 endpoints stay as that specification defines them and cover direct sessions and agents' sessions without a new route. This specification adds an agent filter.

| Endpoint | Purpose | Status |
|---|---|---|
| `GET /sessions?userId=` or `?appId=` | Admin: a user's sessions, or the sessions an app or agent participates in | #3400 |
| `GET /sessions?agentId=` | Admin: an agent's own sessions | New filter |
| `DELETE /sessions/{sessionId}`, `DELETE /sessions?userId=` or `?agentId=` | Admin: end one session, or all of a subject's | #3400, plus the agent filter |
| `GET /users/me/sessions`, `DELETE /users/me/sessions[/{sessionId}]` (`excludeCurrent=true`) | Self-service: list and end the caller's sessions | #3400 |

- **What's listed.** Every live session, whichever protocol created it: SSO and direct, redirect-based and app-native (see [Listing and revoking, by app type](#binding-decision-at-issuance)). An expired session awaiting cleanup isn't listed.
- **Session response.** #3400's `Session` gains `type` (`SSO` or `DIRECT`) and `subjectType` (`user` or `agent`). The handle and token family IDs are never returned.
- **Current session.** Found from the caller's access token `tfid`, as #3400 does. With stable families, a token from an earlier grant now finds its session.
- **Permissions.** The admin routes use `org:session:view` and `org:session:delete`, confined to the organization unit the token names, and `system` reaches every unit. The self-service routes act only on the caller's own sessions, and answer another user's session as they answer a missing one, revoking nothing and returning `204`, so session IDs can't be probed.
- **Responses.** The `DELETE` routes return `200` with the sessions they ended, in the listing's shape, each participant carrying `credentials`, `notification` and `channel`, as #7138 does (see [Ending sessions](#ending-sessions)). When they end none, they return `204`.
- **Agent owners.** An agent's sessions are admin-only until owner self-service is added in a later phase.

### Configuration

```yaml
session:
  tracking:
    enabled: true          # deployment-wide; false = no direct sessions, SSO unaffected
  activity_refresh_interval_seconds: 60
  max_idle_timeout_seconds: 2592000
  max_absolute_timeout_seconds: 31536000
```

| Key | Default | Level | Notes |
|---|---|---|---|
| `session.tracking.enabled` | `true` | Deployment | New. `false` records no direct sessions; a flow with a Session node still records its SSO session. Applies to new logins only. There is no per-app setting. |
| `session.activity_refresh_interval_seconds`, `session.max_idle_timeout_seconds`, `session.max_absolute_timeout_seconds` | 60, 2592000, 31536000 | Deployment | The shortest time between two writes of a session's activity, which an idle timeout must exceed, and the longest idle and absolute timeouts the `session` server config section may set (30 and 365 days). |
| `idleTimeoutSeconds`, `absoluteTimeoutSeconds` in the `session` server config section | 7200, 86400 | Server config | Runtime settings since #6796, changed without a restart. The absolute default rose from 8 h to 24 h in #6796, matching the 24 h refresh token, so the cap doesn't cut refresh tokens to 8 h and the refresh check doesn't force a sign-in at 8 h. A shorter timeout applies to existing sessions too, and a longer one to new sessions only. |
| `oauth.token_exchange.token_family` | n/a | n/a | Removed, as a breaking change. Exchanged tokens always inherit the subject token's family. A configuration that still sets it fails to start. |

## Requirements

### R1. Every tracked login has a session

**Requirement:** As an administrator, I want every login a subject makes through a flow to have a session, so that I can see and end all of the subject's access, not only SSO logins.

**Acceptance criteria:**

- **AC1.1:** Given a login flow without a Session node, when the flow completes, then a `DIRECT` session exists for the subject with the app as its participant, and the assertion carries the `sid` and the participant's `tfid`.
- **AC1.2:** Given a flow with a Session node, when the flow completes, then the session is `SSO`, as today.
- **AC1.3:** Moved to a later phase with atomic API logins (see Out of scope).
- **AC1.4:** Given a CIBA or device grant whose flow has no Session node, when the client receives its tokens, then a `DIRECT` session exists with that client as its participant.
- **AC1.5:** Given a CIBA or device grant whose flow has a Session node, when the client receives its tokens, then the client is a participant of the SSO session in the approving browser, and its tokens carry a `tfid`.
- **AC1.6:** Given a direct session, when a later login presents its `sid`, then `Resolve` doesn't return it and the login doesn't reuse it.
- **AC1.7:** Given the Session node or the auth assert executor can't generate a `tfid`, or the direct session can't be recorded, when the login runs, then the login fails and no token is issued.
- **AC1.8:** Given a login whose tokens are never issued, when the idle timeout passes, then the session leaves the list, and cleanup removes it at the absolute deadline; until the idle timeout the session lists the app.
- **AC1.9:** Given an app-native login through a flow without a Session node, when the app exchanges its assertion and the session is later ended, then the exchanged tokens carry the participant's `tfid` and are rejected at introspection.
- **AC1.10:** Given a Session node save skipped because the session belongs to another subject, when the login completes, then a `DIRECT` session exists for the subject who signed in, with a `tfid` of its own.
- **AC1.11:** Given a login through a flow without a Session node whose assertion can't be built, when the login fails, then no session is recorded.
- **AC1.12:** Given an app-native login whose subject has an attribute named `tfid`, when the assertion is built, then its `tfid` claim is the participant's.

### R2. A session belongs to its subject, user or agent

**Requirement:** As an administrator, I want an agent that signs in as itself to own a session like a user does, so that I can list and end an agent's sessions the same way.

**Acceptance criteria:**

- **AC2.1:** Given an agent that signs in to an app as itself, when the login completes, then the session's subject is the agent and the app is its participant.
- **AC2.2:** Given an agent with sessions, when an administrator calls `GET /sessions?agentId=<id>`, then the response lists the agent's sessions with `subjectType` `agent`.
- **AC2.3:** Given an agent is suspended or deleted, when the change commits, then every session the agent owns ends.
- **AC2.4:** Given a client authenticating as itself (`client_credentials`), when it gets a token, then no session or participant is written.

### R3. Refresh needs a live session and participant

**Requirement:** As an end user, I want my refresh tokens to stop working when my session ends or expires, so that a session I left can't be continued.

**Acceptance criteria:**

- **AC3.1:** Given a session past its idle or absolute deadline, when a participant refreshes, then the response is `invalid_grant`.
- **AC3.2:** Given a terminated session, or a participant detached from a live session because its app was deleted or suspended, when that participant refreshes, then the response is `invalid_grant`.
- **AC3.3:** Given a live session, when a participant refreshes, then tokens are issued and the idle deadline moves, at most once per activity refresh interval.
- **AC3.4:** Given a refresh after the idle deadline, when it is checked, then it fails, and the late refresh doesn't move the deadline.
- **AC3.5:** Given the session store can't be reached, when a client refreshes, then the response is `server_error` and no token is issued.
- **AC3.6:** Given an ended session, an expired session and an unknown `sid`, when each is refreshed, then all three responses are identical.
- **AC3.7:** Given a refresh token issued before the upgrade whose family was overwritten (#6780), when it is refreshed while its session and participant are live, then tokens are issued.

### R4. Every grant can be revoked on its own

**Requirement:** As an end user signed in to several apps, I want each app's grant to be revocable without signing me out of the others, and every grant to be covered when my session ends.

**Acceptance criteria:**

- **AC4.1:** Given an app that signs in twice in the same session, when the session ends, then the tokens from both grants are rejected.
- **AC4.2:** Given an app whose family was revoked by RFC 7009, a refresh replay or a code replay, when the app signs in again through the session, then it gets a new family and the login succeeds.
- **AC4.3:** Given two apps in one session, when one app's refresh token is replayed, then only that app's tokens are rejected.
- **AC4.4:** Given any participant, when it is read, then it holds a `tfid`.
- **AC4.5:** Given a code, CIBA or device login whose assertion carries no `tfid`, such as one with tracking off and no Session node, when its grant is created, then its tokens carry a new `tfid`, and the assertion's `sid` if it has one.
- **AC4.6:** Given a grant type the resolver has no rule for, when tokens would be issued for it, then the request fails and no token is issued.

### R5. Exchanged tokens end with the grant they came from

**Requirement:** As an end user, I want an agent or service acting for me through token exchange to lose access when I sign out, or when the app it acts through is deleted or suspended, so that no access outlives my session.

**Acceptance criteria:**

- **AC5.1:** Given a subject token carrying a `tfid`, when it is exchanged, then the exchanged token carries the same `tfid`, whether or not the request has an `actor_token`.
- **AC5.2:** Given an exchanged token, when the session it came from is terminated, then the token is rejected at introspection.
- **AC5.3:** Given an exchanged token, when the app whose grant it came from is deleted or suspended, revokes its own token through RFC 7009, or has its refresh token replayed, then the exchanged token is rejected at introspection.
- **AC5.4:** Given any exchange of a tracked token, when the response is issued, then it has no refresh token and no participant row is written.
- **AC5.5:** Given an exchange with no `actor_token` by an agent, or by an application with `includeActClaim` on, when the token is issued, then `act` names the requesting client.
- **AC5.6:** Given a configuration that sets `oauth.token_exchange.token_family`, when the server starts, then startup fails with an error naming the unknown key.
- **AC5.7:** Given an exchange that requests scopes beyond the subject token's, when it is processed, then the exchanged token carries none of them.
- **AC5.8:** Given a subject token with no `tfid`, when it is exchanged, then the exchanged token has no `tfid`.

### R6. One termination path

**Requirement:** As an administrator, I want every way of ending a session to revoke the same credentials and notify the same apps, so that the outcome doesn't depend on how the session was ended.

**Acceptance criteria:**

- **AC6.1:** Given logout or a #3400 revoke call, when it ends a session, then every participant's family is revoked and `TerminatedSession` is published.
- **AC6.2:** Given a user with three sessions, when they sign out everywhere else from one of them, then the other two end, their families are revoked, and the current session keeps working.
- **AC6.3:** Given the deny list can't be written, when a termination runs, then the termination fails and no session row is deleted.
- **AC6.4:** Given a direct session whose last grant is revoked through RFC 7009, when the revocation commits, then the session ends. Given the participant can't be removed, when the revocation runs, then it still succeeds, the failure is logged, and the session keeps the participant until it is ended or expires.
- **AC6.5:** Given an app or agent is suspended, when the change commits, then it is detached from every session, each session continues for its other participants, one it was the only participant of ends, and the detached client is notified for each.
- **AC6.6:** Given a subject with a live session and an expired one, when all of the subject's sessions are ended, then both are deleted and only the live one is notified.
- **AC6.7:** Given an SSO session whose app revokes its grant through RFC 7009, when the revocation commits, then the session continues without that app's participant, and the app's next sign-in through the session joins it with a new token family.
- **AC6.8:** Given a sign-in that resolved a session before a termination, when it records its participant, then either the termination deletes, revokes and notifies that participant with the rest, or the sign-in finds the session gone and fails, and no participant is left for a session that no longer exists.
- **AC6.9:** Given a token that token exchange issued to another client, which carries the subject token's family, when that client revokes it through RFC 7009, then no participant is removed from the subject token's session.
- **AC6.10:** Given an app being removed while a sign-in to it rejoins one of its sessions, when both run at once on PostgreSQL, then neither fails with a deadlock: the sign-in waits for the removal, and joins the session if it continues, or finds it ended.
- **AC6.11:** Given two RFC 7009 revocations of the same grant, such as of its access and refresh tokens, when both run at once on PostgreSQL, then neither fails with a deadlock: the second waits for the first, and finds the participant gone or the session ended.

### R7. Account events end sessions

**Requirement:** As a security administrator, I want account events to end the right sessions, so that changed credentials and disabled accounts can't keep old sessions alive.

**Acceptance criteria:**

- **AC7.1:** Given a user resets a forgotten password, when the reset completes, then all of the user's sessions end.
- **AC7.2:** Moved to a later phase with keeping the session a credential change was made from (see Out of scope).
- **AC7.3:** Given a user or agent is disabled or deleted, when the change commits, then all of its sessions end and every grant is revoked.
- **AC7.4:** Moved to a later phase with the route or signal that reports a credential compromise (see Out of scope).
- **AC7.5:** Given a sign-in that completed its flow before an account event ended its session, when its authorization code is created and redeemed after the event, then no token is issued.

### R8. Report what each termination did

**Requirement:** As an administrator, I want to see, per app, whether access was revoked and whether the app was told, so that I know what "ended" means for each one.

**Acceptance criteria:**

- **AC8.1:** Given a session with two participants, one with a back-channel logout URI and one without, when it is ended through the API, then the response is `200` and reports `credentials: revoked` for both, `notification: requested` with `channel: backchannel_logout` for the first and `notification: not_supported` for the second, and the audit trail records `credentials: revoked` for both and `notification: not_supported` for the second.
- **AC8.2:** Given a queued notification, when delivery finishes, then the audit trail records `delivered` or `failed` for that participant.
- **AC8.3:** Given a subject with many sessions, when they are all ended at once, then no notification is dropped for a full queue, and any drop that still happens is recorded as `failed`.
- **AC8.4:** Given back-channel logout is turned off, when a session with participants is ended through the API, then the response reports `notification: not_supported` for each, and the audit trail records `session.participant.notify` as `not_supported` for each app.

### R9. List direct and agent sessions with the #3400 APIs

**Requirement:** As an administrator or end user, I want the existing session APIs to show every session, so that direct sessions and agents' sessions aren't invisible.

**Acceptance criteria:**

- **AC9.1:** Given a user with an SSO session and a direct session, when the sessions are listed, then both appear, each with its `type`.
- **AC9.2:** Given any session response, when it is returned, then it holds no handle and no token family ID.
- **AC9.3:** Given a caller whose access token comes from an earlier grant of the same app in the session, when they list their sessions, then the current session is identified.
- **AC9.4:** Given an app-native login, when the subject's sessions are listed, then its session appears with the app as a participant.

### R10. Tracking can be switched off

**Requirement:** As an operator, I want to switch tracking off for the deployment, knowing what it costs.

**Acceptance criteria:**

- **AC10.1:** Given `session.tracking.enabled: false`, when a login through a flow without a Session node completes, then no session or participant is written.
- **AC10.2:** Given tracking is switched off, when existing sessions are used, then they keep working until they end; the switch applies to new logins.
- **AC10.3:** Given `session.tracking.enabled: false`, when a login through a flow with a Session node completes, then its SSO session is recorded and later logins reuse it, as with tracking on.
- **AC10.4:** Given `session.tracking.enabled: false`, when a login through a flow without a Session node gets tokens, then their `exp` is the configured lifetime, and its refresh token keeps working past the session timeouts until its own `exp`.

### R11. Upgrade keeps live sessions

**Requirement:** As an operator, I want to upgrade without signing every user out.

**Acceptance criteria:**

- **AC11.1:** Given a deployment with live SSO sessions, when the release SQL is applied and the new version starts, then those sessions keep working.
- **AC11.2:** Given a participant row without a `tfid`, when the release SQL is applied, then the row is deleted.

### R12. Every session change is audited

**Requirement:** As a security administrator, I want every session creation, termination and participant change recorded, so that I can trace who ended what and why.

**Acceptance criteria:**

- **AC12.1:** Given a session is created, when the change commits, then `session.create` records the subject who signed in, as actor and subject, and the participant. Given a session ends or loses a participant, when the change commits, then an audit event records the trigger, the actor, and each participant with its `credentials`.
- **AC12.2:** Given any session audit event, when it is written, then it holds no device data, handle or token.
- **AC12.3:** Given a terminated session, when back-channel logout settles a participant, then a `session.participant.notify` event records `delivered`, `failed` or `not_supported` under the terminating request's trace id.
- **AC12.4:** Given an RFC 7009 revocation that removes a participant, when it is audited, then the revoking client is the actor.

### R13. No token outlives the session's absolute deadline

**Requirement:** As a security administrator, I want no access or refresh token to outlive its session's absolute deadline, so that a resource server that validates tokens locally stops accepting them once the session can't continue.

**Acceptance criteria:**

- **AC13.1:** Given a session whose absolute deadline is 8:00 PM and a 1 h access token lifetime, when a participant refreshes at 7:30 PM, then the new access token expires at 8:00 PM.
- **AC13.2:** Given a login whose refresh token lifetime would end after the session's absolute deadline, when its tokens are issued, then the refresh token expires at the absolute deadline, and a rotated refresh token keeps that `exp`, or the earlier deadline a shorter timeout sets.
- **AC13.3:** Given a CIBA, device or app-native login near the session's absolute deadline, when its tokens are issued, then neither the access token's nor the refresh token's `exp` is later than the deadline.
- **AC13.4:** Given a code, CIBA or device grant, or an app-native login's assertion, whose session has ended or expired, when the client redeems it, then no token is issued: `invalid_grant`, or `invalid_request` for the assertion's exchange.
- **AC13.5:** Given the session store can't be reached, when a client redeems a code, polls a CIBA or device grant, or exchanges an app-native login's assertion or an ID token with a `sid`, an ID-JAG request included, then the response is `server_error` and no token is issued.
- **AC13.6:** Given an access token this server issued, when it is exchanged and the exchanged token is exchanged again, then neither exchanged token's `exp` is later than the first access token's, so none outlives its session's absolute deadline.
- **AC13.7:** Given an ID token this server issued with a `sid`, when it is exchanged, for an access token or an ID-JAG, then the issued token's `exp` is no later than that session's absolute deadline, and once the session has ended or expired, the exchange gets `invalid_request` and no token is issued.

## Open questions

1. When SAML is added, does a `SessionIndex` column on `SESSION_PARTICIPANT` cover its single logout needs?
2. A revoke of an app-native login is list-only in this phase: it revokes the family behind the exchanged access token, so introspection refuses it, but the app can't be told, keeps its own session, and a resource server that validates locally accepts the token until `exp`. Is that enough, or should a revoke do more for app-native logins?

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-18 | Initial specification, from design discussion #6322. |
| 0.2 | 2026-11-25 | Aligned with #6985: `FLOW_ID` and `FLOW_VERSION` stay `NOT NULL`, and a direct session is recorded once its assertion is built. Atomic API logins move to a later phase, and the tracking switch no longer stops SSO. |
| 0.3 | 2026-11-29 | Aligned with the 2026-11-22 design of #6322 and with #7072: access and refresh tokens are capped at the absolute deadline, listing and revoking by app type, `ResolveBinding` decides from the grant type and what the grant presented, a code, CIBA or device login without a token family gets a new one, and a sign-in with tracking off isn't held to the session timeouts. |
| 0.4 | 2026-11-30 | Aligned with #6956: refresh looks the participant up by `sid` and client under any OU, since a refresh token carries its OU only when the app asks for `ouId`. |
| 0.5 | 2026-11-30 | Aligned with #7138: the `DELETE` routes return `200` with the sessions ended and each participant's `credentials`, `notification` (`requested`, `not_supported` or `failed`) and `channel`, instead of `204`, the admin routes use `org:session:view` and `org:session:delete`, and the self-service routes answer another user's session as a missing one. The delivery outcome stays in the audit trail. |
| 0.6 | 2026-12-03 | Aligned with #7149: a shorter timeout applies to existing sessions, as the live check does since #6956, a rotated refresh token is capped at the deadline too, the ID token isn't capped, and a login whose session has ended or expired gets no tokens. |
| 0.7 | 2026-12-03 | Aligned with #7197 and #7221, which end sessions through one path (PR 3 of #6322): the audit events and their details, with AC12.3 and AC12.4, and AC12.1 matching them. With back-channel logout off, each app of an ended session is audited as `not_supported`, with AC8.4. The bulk calls, whose notifications back-channel logout holds in a backlog rather than its queue, are `TerminateBySubject`, the bulk revoke and an app's removal. `RemoveParticipant` finds the participant by its revoked token family alone, through a new index on `TFID`, since a token's `sub` may be a mapped attribute, and an SSO session continues, with AC6.7. A sign-in records its participant under the session row's lock, so one joining during a termination is no longer left, with AC6.8. An RFC 7009 revocation removes only a participant of the revoking client's own app, with AC6.9, and a failed removal leaves it, with AC6.4. An app's removal and an RFC 7009 revocation lock the session against every writer before deleting the participant, with AC6.10 and AC6.11. |
| 0.8 | 2026-12-04 | Aligned with #7149: a code, CIBA, device or assertion grant fails with `server_error` when the session store can't be reached (AC13.5), the expiry table caps an app-native login's exchanged token, the configuration table says a shorter timeout applies to existing sessions, a rotated refresh token takes the earlier deadline a shorter timeout sets (AC13.2), and a token built as the deadline passes comes back already expired. |
| 0.9 | 2026-12-04 | Aligned with #7226, which ends the right sessions on account events (PR 4 of #6322). `TerminateBySubject` revokes the families of the sessions it ends, so a grant whose code is created after a subject criterion's cutoff ends too, with AC7.5, and keeps the session a credential change was made from, with AC7.2. A suspended app or agent is detached and notified, and a session it was the only participant of ends, with AC6.5; a deleted one is detached without a notification. Ending everything after a credential compromise moves to a later phase with its administrator route and inbound signal, and AC7.4 with it, and an owner's suspension of an agent is out of scope. New trigger `application_suspended`. |
| 0.10 | 2026-12-04 | Aligned with #7149: a token exchanged from an access token this server issued is capped at that token's `exp` (V4 R8.3), so it ends by the session's absolute deadline too, with AC13.6. A token exchanged from an ID token or another issuer's token keeps the client's lifetime, and idle expiry stays with #6919. |
| 0.11 | 2026-12-04 | Aligned with #7149: a token exchanged from an ID token this server issued is capped at the absolute deadline of the session its `sid` names, and refused with `invalid_request` once that session has ended or expired, with AC13.7, or with `server_error` when the session store can't be reached (AC13.5). A token exchanged from another issuer's token keeps the client's lifetime. |
| 0.12 | 2026-12-06 | Aligned with #7149: an ID-JAG requested with an ID token this server issued is capped at the absolute deadline of the session its `sid` names, and refused with `invalid_request` once that session has ended or expired (AC13.7), or with `server_error` when the session store can't be reached (AC13.5), as any exchange of that ID token is. |
| 0.13 | 2026-12-08 | Aligned with #7221: a sign-in judges expiry on the session row it locked, so one that waited for the lock past the session's deadline fails instead of joining it. |
| 0.14 | 2026-12-15 | Aligned with #7226 as merged, which detaches and notifies a suspended app or agent (AC6.5). The rest of the account event changes 0.9 describes, keeping the session a credential change was made from (AC7.2) among them, follow in a separate PR. Sign out everywhere else is the #3400 bulk revoke, and the Console's Sessions tab on an agent's page is specified in the #3400 specification (#7207). |
| 0.15 | 2026-12-16 | Review: account events are described as shipped. Their subject criterion revokes the subject's grants, `TerminateBySubject` ends the sessions and keeps none, and a code created after the event is refused because its session has ended (AC13.4), which keeps AC7.5. Keeping the session a credential change was made from moves to a later phase, and AC7.2 with it. The configuration lists the deployment keys and the `session` server config section, the self-service routes take `excludeCurrent`, the `DELETE` routes return `204` when they end none, CIBA and device-code tokens already carry a `tfid`, and the session management code is in `internal/flow/session`. |
| 0.16 | 2026-12-17 | Review follow-up, so the rest of the text matches account events as shipped. Ending a session early, the architecture diagram, the criteria revoker and an exchanged token's endings say that logout, the #3400 APIs and app removal revoke families, while an account event's flow writes a subject criterion first, and AC6.1 covers only the former. The Summary describes the state before this specification in the past tense, `TerminateBySubject` announces only the sessions that had not expired, and the self-service routes answer another user's session with `204`. |
