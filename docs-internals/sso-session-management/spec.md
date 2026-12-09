# SSO Session Management Specification

- **Status:** Draft
- **Version:** 0.19
- **Related documents:** [Feature issue #3400: Self-service and admin session management](https://github.com/thunder-id/thunderid/issues/3400), [Design discussion #4130: Session visibility](https://github.com/thunder-id/thunderid/discussions/4130), [Revised design: session visibility and revocation](https://github.com/thunder-id/thunderid/discussions/4130#discussioncomment-18580774), [Client IP design](https://github.com/thunder-id/thunderid/discussions/4130#discussioncomment-18771408), [Design discussion #6322: Session tracking, token lifecycle and session management](https://github.com/thunder-id/thunderid/discussions/6322), [OIDC back-channel logout specification](../back-channel-logout/spec.md), [Issue #5202: Reduce what the SSO session context stores](https://github.com/thunder-id/thunderid/issues/5202)

## Summary

ThunderID keeps an SSO session for every sign-in through a flow with a session step, but gives nobody a way to see those sessions or end one on purpose. A user who signed in on a shared or lost device can't sign it out, and an administrator responding to a compromised account can't answer "where is this user signed in" or end those sessions without deleting the user. Session visibility and revocation are part of the session management epic (#3394).

This specification adds session management on top of the existing SSO session:

- Each session records the device and network it was used from: the User-Agent that created it, the IP it was created from, and the IP it was last used from.
- Administrators list the live sessions of a user, of an agent or of an application, and revoke one session or all of a user's or an agent's sessions. An agent's own sessions are those it signed in to as itself.
- A signed-in user lists their own live sessions, sees which one they are using, and revokes one, all, or all but the current one.
- The Console shows a Sessions tab on a user and an agent.

Three decisions govern the rest:

> 1. Revoking a session ends it the same way sign-out does: the token families of its applications are revoked, the session is deleted, and the participating applications are notified through back-channel logout.
> 2. The current session is identified from the caller's access token, never from a value the client sends.
> 3. The recorded client IP is for display and logging only. No authentication, authorization, or rate limiting decision reads it.

Out of scope:

- Approximate location from the IP, which needs a GeoIP dependency. It can be added later as a new key in `PROPERTIES`.
- Revoking an application's earlier grants in a session, and tracking access token use, which belong to the session and token policy in #3403.
- The SDK components that call the self-service API. They follow the [SDK development specification](../sdk-development/spec.md).
- Self-service for an agent's owner under `/users/me/agents/{id}/sessions`, which a later version specifies, as the session tracking specification (#6931) sets out. Until then only an administrator lists and revokes an agent's sessions.
- A Console view of the sessions an agent joined for users. They are listed through the administrator API, by `appId`.
- A Console view of an application's sessions. The panel's list of session cards suits one user's or agent's sessions, not an application with many users, so they are listed through the administrator API, by `appId`.

## Architecture

| Component | Responsibility |
|---|---|
| `clientip` package | Parses the trusted proxies once at startup and resolves the client IP of a request |
| `RequestMetadataMiddleware` | Runs right after `CorrelationIDMiddleware` on every request and puts the request metadata on the context: the resolved client IP and the User-Agent. The session and the access log read the same value on every path |
| Session step | Reads the client IP and the User-Agent from the request metadata, and passes both to the session service |
| Session service | Writes the client metadata, lists live sessions with their participants, and revokes sessions through the termination path that sign-out uses |
| Session store | Persists the metadata in `SESSION.PROPERTIES`, and pages and counts live sessions by subject or by application |
| Session management API | Part of the session package (`backend/internal/flow/session`): the handler and routes, and the session service's listing and revocation methods, which validate the request, scope it to an organization unit, mark the current session, and resolve names. `Initialize` registers the routes. The application service and the actor provider are injected afterwards with `SetApplicationProvider` and `SetActorProvider`, since the application package depends on the session package and the actor provider is built later |
| Security middleware | Requires `org:session:view` or `org:session:delete` on the administrator routes, and only a signed-in user on the `/users/me/sessions` routes |
| `configure-sessions` package | The Sessions panel the Console and the Admin Console show on the user and agent edit pages |
| Access log | Adds the resolved client IP as the last field of each line |

Ownership boundary: the session area owns sessions, their metadata, and termination. The session management handler owns only the HTTP surface, and reaches sessions only through the session service's listing methods. Token revocation and back-channel logout are reached through seams the session service already has, so the management API depends on the OAuth layer only for the name of the `tfid` claim it reads from the access token.

The feature uses these existing seams without changing their contracts:

| Seam | Use |
|---|---|
| Middleware chain in `createHTTPServer` | Hosts `RequestMetadataMiddleware` |
| Request context values in `internal/system/context` | `RequestMetadata` rides on `context.Context` next to the trace ID, and is never persisted with the flow context |
| Session participant record | Names the applications and agents in a session and holds each one's current token family, which identifies the current session and the grants to revoke |
| Criteria revoker | Revokes the token families of a revoked session's participants |
| Termination topic | Notifies listeners, such as back-channel logout, after a revocation commits |
| Entity, entity type and application services, and the actor provider | Resolve whether each session's subject is a user or an agent, with its display name, and the names and logos of the participating applications and agents, shown in a listing |

```mermaid
flowchart LR
    C[Browser or app] --> P[Reverse proxy, optional]
    P --> CIP[RequestMetadataMiddleware]
    CIP --> FE[Flow execution and authorize endpoints]
    CIP --> API[Session management API]
    FE --> SS[Session service]
    API --> SS
    SS --> DB[(SESSION, SESSION_PARTICIPANT)]
    SS --> REV[Criteria revoker]
    SS --> BCL[Termination listeners<br/>back-channel logout]
    CON[Console Sessions tab] --> API
```

## Detailed design

### Client IP resolution

The resolver takes the request's connecting address (`RemoteAddr`) and the trusted proxy list.

- When the connecting address is not in any trusted range, it is the client IP.
- When it is in a trusted range, the header of the first matching entry is read.
  - `X-Forwarded-For` is read from right to left, with all header lines joined. The first address not in a trusted range is the client IP. Anything to its left could have been written by the client and is never read. An invalid address reached first rejects the header. When every address is trusted, the leftmost one is used.
  - Any other header is read as one IP. A header sent more than once is rejected, since only one line can have come from the proxy.
- When the header gives no valid IP, the connecting address is used, and the fallback is logged at debug level. Not a warning, since a client can send such a header and must not be able to fill the log.
- Addresses are stored in canonical form: an IPv4-mapped IPv6 address becomes IPv4, and an IPv6 zone is dropped.

The session reads the IP only from the request metadata, never from `RemoteAddr`, so a request that misses the middleware records no IP rather than a proxy's.

### Session metadata

The session step builds a `ClientInfo` from the request metadata, so every path that reaches it records the same values, the flow execution endpoint and a `prompt=none` authorization request alike. Invalid UTF-8 is dropped from the User-Agent, and it is cut to its first 512 characters. A direct session reads the same request metadata when it is recorded, so it carries the same properties.

In CIBA and the device grant, the client that starts the sign-in is not the device that approves it. `/oauth2/bc-authorize` and `/oauth2/device-authorize` record that client's IP and User-Agent in the flow's runtime data (`initiatorClientIp` and `initiatorUserAgent`), and the session step and a direct session use those values in place of the approving request's. They are left out of the checkpoint snapshot, so a later sign-in that reuses the session records its own client.

| Property | Written |
|---|---|
| `userAgent` | Once, when the session is created |
| `creationIp` | Once, when the session is created |
| `lastActiveIp` | When the session is created, and again when a login flow reuses the session and refreshes `LAST_ACTIVE_AT`, or the subject authenticates again inside it |

When a login flow reuses the session with no client IP, the stored `lastActiveIp` is kept, so a reuse never erases a known address. A `refresh_token` grant also slides `LAST_ACTIVE_AT`, but leaves `PROPERTIES` as it is: that request reaches the token endpoint from the application, usually its backend, so its IP is not the user's.

The properties are display metadata. A `PROPERTIES` value that cannot be decoded loads as empty properties, so SSO reuse and sign-out keep working.

### Checkpoint snapshot

The session step saves the flow's runtime data with its checkpoint. A sign-in that reuses the session skips the steps before the checkpoint, and the session step writes each saved key over that sign-in's own runtime data. So the snapshot keeps only what outlives the request that signed in:

- Session keys, which record the subject or its completed authentication: `userID`, `selected_auth_class`, `externalIdentity`, `session_attributes`, `session_group_ids`, `session_direct_group_ids`, `session_role_ids` and `mapped_permissions`.
- Keys the flow names at run time, such as an attribute value a step writes under the attribute's name, or an HTTP request output.

It drops request keys, which belong to one request, one step, or flow control:

- The authorization request's parameters, such as `acr_values`, `prompt=consent` and a CIBA binding message.
- Consent and authorization results, which each application's own nodes decide after the checkpoint.
- Step state, such as nonces and attempt counts, and the SSO control keys.
- Extension data.

The organization unit is left out too, and the session service sets the one a reuse follows. Every runtime data key the code names is listed as a session key or a request key, and a unit test fails on a key in `flow/common` that is in neither list.

### Listing live sessions

A session is live when its state is `ACTIVE` and neither its idle nor its absolute deadline has passed. Only live sessions are listed, so an expired row that has not been cleaned up never appears. SSO and direct sessions are both listed, each with its `type`. A direct session, which a sign-in through a flow without a session step records ([#6985](https://github.com/thunder-id/thunderid/pull/6985)), has one participant, the application of that sign-in, and no later sign-in reuses it.

- Sessions are ordered by `LAST_ACTIVE_AT` descending, then `SESSION_ID`, so the most recent session comes first and the order is the same on every request. Each page is read fresh, so a session that expires or becomes active between two requests can shift later pages by one.
- Paging uses `offset` and `limit`. `limit` is 1 to 100 and defaults to 30. The response carries `totalResults`, `startIndex` (the 1-based position of the first session on the page), `count`, and `first`, `prev`, `next` and `last` links.
- The participants of a page are read in one query for the whole page.
- An administrator listing resolves each user's display name and each application's name, once per page. The display names are read through the entity service in one read, so a session of a user or an agent gets one. Applications are read as the runtime, since the session permission doesn't let the caller read applications. A name that can't be resolved is left out rather than failing the listing, except under a `userId` or `agentId` filter, below.
- A participant can be an agent that signed the user in with its own OAuth client, such as a delegated agent through the authorization code or device grant, with the agent's ID as its `appId`. Every participant on the page is read in one entity read, whose category says which is an application and which an agent, and only the applications are read through the application service. An agent is named by its agent type's display attribute, or by its ID when the type has none, and its logo is read from its inbound client through the actor provider. A participant's `type` says which it is, `app` or `agent`, the values the group members API uses. A participant that is neither keeps only its `appId`.
- Every session in a listing or a revocation response carries its `subjectType`, `user` or `agent`, read from the subject's entity in the same read as the display names, since users and agents share one ID space and the session records no subject type. A `userId` or `agentId` filter reuses the read that checks the subject's kind. The self-service routes read only the caller's type. A subject that can't be found, such as one deleted since, gets no `subjectType`.
- `userId` and `agentId` each name one kind of subject. Before listing or revoking, the subject is read by its ID, and an ID that names another kind of entity lists and revokes no session. An ID that names no entity still lists and revokes by subject. Deleting a user or an agent ends its sessions, so this finds only a session started while the deletion ran, when revoking after it failed. A failed read of the subject answers `500`, since its kind can't be checked without it.
- An offset at or past the total is answered from the count alone, without reading a page.
- A session in the response never carries its handle, its checkpoint contexts, or its token family ids.
- `lastActiveAt` moves with the sign-ins the session backs and with `refresh_token` grants issued under it. Both writes are throttled, so it can lag the latest use by up to the activity refresh interval, 60 seconds by default. Access token use doesn't move it.

### The current session

The access token carries the token family id (`tfid`) of the grant it was issued from. A session is the caller's current session when one of its participants holds that token family.

- The self-service listing sets `isCurrent` on each session. The administrator listing leaves it out.
- `DELETE /users/me/sessions?excludeCurrent=true` keeps the session holding the token family. When no session of the caller holds it, for example a token issued without a session, nothing is revoked and the request fails with `SSM-1006`, so a caller asking to stay signed in is never signed out. When that session has expired but is not cleaned up yet, there is nothing left to keep, so the caller's other sessions are revoked. Once cleanup removes it, the request fails with `SSM-1006`.

### Revoking sessions

A revocation runs the same termination as sign-out, in one transaction per call. Only the sessions the listing shows are revoked: active and within both stored deadlines. Its response lists the participants the delete returns, so a revocation whose participant read or delete fails revokes nothing and fails. A session past a timeout lowered since is still listed and revoked, since its tokens may still work. An expired session is already over, so it is left for cleanup and its applications are not notified again.

1. Under an organization unit, read the participants of every session the call ends, in one query, and skip a session with no participant signed in under it.
2. Delete the session row, its checkpoint contexts, and its participants. The participant delete returns the rows it removed.
3. Revoke the current token family of each participant the delete returned, through the criteria revoker.

A participant that joins after the session was read is among the rows the delete returns, so it is revoked and notified too. After commit, termination listeners are notified with the reason `session_revocation` and the participants the delete returned, only for sessions this call removed. Back-channel logout uses this to notify each participating application that registered an endpoint. Because revocation shares the sign-out path, Single Logout (#3399) and the session and token policy (#3403) apply to it once they land.

**Response.** A revocation that revokes none answers `204`, as a `DELETE` of a missing resource does. Otherwise it answers `200` with the sessions this call revoked, in the listing's shape and as the caller's listing shows them: an administrator confined to an organization unit, and a user, see only the participants of that unit, and only the self-service routes carry `isCurrent`. Each participant adds what revoking did for it:

| Field | Values | Meaning |
|---|---|---|
| `credentials` | `revoked`, `none_held` | The participant's token family was revoked and its tokens are refused, or it held none, or token revocation is turned off: the family is still revoked, but its tokens stay valid until they expire or token revocation is turned back on |
| `notification` | `requested`, `not_supported`, `failed` | A sign-out request was queued for the application, it takes none, or the application no longer exists or the request couldn't be queued |
| `channel` | `backchannel_logout` | The mechanism the application is asked through, given with `requested` and with `failed`, also when the queue refused the request, and left out for `not_supported` |

The back-channel logout listener reports `notification` while the termination is announced. It reads each application's client then, so an application with no back-channel logout URI, or with no OAuth client to register one, reports `not_supported`, and so does every application when back-channel logout is turned off, since the listener that stands in for it records none. `requested` means queued, not delivered: delivery doesn't wait for the response, and its outcome is published as an observability event and audited as `session.participant.notify`. Revoking every session of a user hands its requests to the back-channel dispatcher's backlog instead of its queue, so none is dropped for a full queue and the revocation doesn't wait for room. Only a revocation of one session reports `failed` for a full queue. A revocation by ID that finds no such session, gone, expired or out of reach, answers `204`, as a `DELETE` of a missing resource does.

- Revoking a session signs it out: the next sign-in to its applications asks for credentials again.
- A direct session is revoked the same way. Sign-out never ends one, since it has no handle for the sign-out flow to send, so a revocation is the way to end it on purpose.
- Every session a revocation ends is audited as `session.terminate`, one event for each participant with its `credentials`, under the caller as actor. The event names the session by its id, never its handle or device data.
- Revoking every session of a user, by an administrator or by the user, ends only the sessions' grants. It does not revoke every token the user holds.
- A self-service revocation of one session checks that the session belongs to the caller and that the caller's own listing shows it. Any other session is left as it is and the call answers `204`, as for a session that doesn't exist, so session ids can't be probed.
- A revocation is idempotent: revoking a session that is already gone answers `204`.
- A delegated token, issued to a client acting for the user, can't revoke the user's sessions. It is refused with `403` and `SSM-1007`.

### Access log

Each access log line gets the resolved client IP as a new last field, or `-` when there is none. The connecting address stays the first field, since it cannot be spoofed and the client IP is only as reliable as the trusted proxy configuration.

```text
host - - [timestamp] method uri protocol status size elapsed_ms correlation_id client_ip
```

### Data model

The feature reuses `SESSION` and `SESSION_PARTICIPANT` and adds one nullable column:

| Column | PostgreSQL | SQLite | Content |
|---|---|---|---|
| `SESSION.PROPERTIES` | `JSONB` | `TEXT` | `{"userAgent": "...", "creationIp": "...", "lastActiveIp": "..."}`, with empty fields omitted. `NULL` when no property is set |

The column follows other JSON columns in ThunderID, such as `CONSENT.PURPOSES`, so a new property is a new key and needs no schema change. Listing by subject uses `idx_session_subject`, and listing by application uses `idx_session_participant_app`.

ThunderID does not migrate schemas on upgrade. The column is added to the `SESSION` table that [#6331](https://github.com/thunder-id/thunderid/pull/6331) introduced, so an existing installation applies that rename first, then adds the column before starting the new version:

```sql
-- PostgreSQL
ALTER TABLE "SESSION" ADD COLUMN PROPERTIES JSONB;

-- SQLite
ALTER TABLE "SESSION" ADD COLUMN PROPERTIES TEXT;
```

### API

| Specification | Change |
|---|---|
| `api/session.yaml` | New. The administrator and self-service session routes, the `Session`, `SessionListResponse` and `SessionRevocationResponse` schemas, and the error responses |

| Method and path | Caller | Behavior |
|---|---|---|
| `GET /sessions?userId=`, `?agentId=` or `?appId=` | Administrator, `org:session:view` | One page of the user's or the agent's own live sessions, or of the live sessions the application or agent named by `appId` has joined. Exactly one filter is required. An administrator confined to an organization unit gets, by user or agent, only the sessions with a participant signed in under it, and, by `appId`, only the sessions that participant signed in to under it. Either way only the participants of that unit are shown |
| `DELETE /sessions?userId=` or `?agentId=` | Administrator, `org:session:delete` | Revokes every live session of the user or the agent, SSO and direct. Exactly one filter is required. An administrator confined to an organization unit revokes only those with a participant signed in under it. `200` with the sessions revoked, or `204` when there were none |
| `DELETE /sessions/{sessionId}` | Administrator, `org:session:delete` | Revokes the session. An administrator confined to an organization unit revokes it only when a participant signed in to it under that unit. `200` with the session revoked, or `204` when it was already gone, expired or out of reach |
| `GET /users/me/sessions` | Any signed-in user | One page of the caller's live sessions, each with `isCurrent`. Only the sessions with a participant signed in under the organization unit of the sign-in that issued the token, and only those participants. User names are not resolved |
| `DELETE /users/me/sessions` | Any signed-in user, not a delegated token | Revokes the caller's sessions that `GET /users/me/sessions` lists for the same token. `excludeCurrent=true` keeps the current one. `200` with the sessions revoked |
| `DELETE /users/me/sessions/{sessionId}` | Any signed-in user, not a delegated token | Revokes one of the caller's sessions that `GET /users/me/sessions` lists for the same token. `200` with the session revoked, or `204` when there is no such session, so session IDs can't be probed |

The administrator routes have their own permissions, as `/applications` and `/roles` do. A `session` resource is added under `org` on the System resource server, with the action `view`, giving `org:session:view`, and the action `delete`, giving `org:session:delete`. Listing requires `org:session:view` and revoking requires `org:session:delete`. Each reaches the organization unit the token names: the sessions with a participant signed in under it, and only those participants. Revoking ends such a session whole, so the user is also signed out of its applications and agents in other units. A token that holds one of them but names no organization unit is refused with `403`. Only the `system` permission reaches past one organization unit, as it does on every other route, so a role that holds `system`, such as the Administrator role, lists and revokes every session. There is no `system:session` permission, so there is one rule for what reaches every organization unit. Only the Data Plane serves sessions, so the Control Plane declares no session permission and its routes require `system`. The self-service routes take the user from the access token and accept no user id. The revoking ones refuse a delegated token, issued to a client acting for the user, with `403` and `SSM-1007`, as `/users/me/update-credentials` does. `GET /capabilities` reports the `session` resource with its `view` action, answered by whether the caller's token holds the permission the server requires for `GET /sessions`, and its `delete` action, answered the same way for `GET /sessions` and the two `DELETE /sessions` routes together, since every action beyond `view` includes it. A route a plane doesn't serve reports `false`, so the Control Plane reports `session.view` and `session.delete` as `false` even to a `system` token. The permission table maps `GET /users/me/**` and the two `DELETE /users/me/sessions` routes to no permission, and the `DELETE` entries are narrow so they don't open `DELETE /users/me`.

Each session in a response carries `id`, `type` (`SSO` or `DIRECT`), `subjectType` (`user` or `agent`), `subjectId`, `subjectDisplayName` (administrator listings and revocations only), `userAgent`, `creationIp`, `lastActiveIp`, `authenticatedAt`, `createdAt`, `lastActiveAt`, `idleExpiresAt`, `absoluteExpiresAt`, `isCurrent` (self-service listings and revocations only), and `participants`, each with `appId`, `ouId`, `type`, `appName`, `appLogoUrl`, `firstJoinedAt` and `lastActiveAt`. A session's subject is the user or the agent it belongs to, as `subjectType` says. A participant is an application or an agent, as its `type` says, and an agent's `appId`, `appName` and `appLogoUrl` are its ID, display name and logo. An application signed in under two organization units, such as after an organization switch, is two participants of the same session. A value that wasn't recorded or can't be resolved is left out. `userAgent` is supplied by the client and not checked, so a client renders it as text only. The session's own fields, such as `lastActiveAt`, `lastActiveIp` and `userAgent`, describe the whole session, so a listing confined to one organization unit can show activity under another.

The self-service listing reads the organization unit from the participant that holds the access token's token family (`tfid`), which the server recorded at sign-in, and never from the token's `ouId` claim, which the application's token configuration decides. A participant recorded under no organization unit lists the sessions with a participant under none. A token with no token family, or one no participant of the caller's sessions holds, lists no session.

Error codes, in the standard error envelope:

| Code | Status | Message key | When |
|---|---|---|---|
| `SSM-1001` | 400 | `error.sessionmgt.invalid_filter` | Not exactly one of `userId`, `agentId` and `appId` given to `GET /sessions` |
| `SSM-1002` | 400 | `error.sessionmgt.invalid_limit` | `limit` is not an integer from 1 to 100 |
| `SSM-1003` | 400 | `error.sessionmgt.invalid_offset` | `offset` is not a non-negative integer |
| `SSM-1004` | 400 | `error.sessionmgt.invalid_revoke_filter` | Neither or both of `userId` and `agentId` given to `DELETE /sessions` |
| `SSM-1005` | 400 | `error.sessionmgt.invalid_exclude_current` | `excludeCurrent` is not `true` or `false` |
| `SSM-1006` | 400 | `error.sessionmgt.current_session_unknown` | `excludeCurrent=true`, and the access token identifies no session of the caller |
| `SSM-1007` | 403 | `error.sessionmgt.delegated_token_not_allowed` | A delegated token calls `DELETE /users/me/sessions` or `DELETE /users/me/sessions/{sessionId}` |

### UI

The `configure-sessions` package provides a Sessions panel, shown as a tab on the user and agent edit pages.

| Page | Shows | Actions |
|---|---|---|
| User edit page | The user's live sessions | Revoke a session, Revoke all |
| Agent edit page | The live sessions the agent signed in to as itself | Revoke a session, Revoke all |

![Sessions tab on the user edit page in the Console](assets/sessions-console-user-tab.png)

![Sessions tab on the user edit page in the Admin Console](assets/sessions-user-tab.png)

- The edit pages show the tab only when the host app passes the panel, so it appears only where sessions exist. The Console of a standalone server and the Admin Console show it on the user and agent pages. An application's page shows none, and its sessions are listed through the API. The Control Plane console shows no Sessions tab.
- Each session shows the browser, operating system and device described from its User-Agent, its last-active IP, when it was last active, and its applications and agents. The User-Agent the mobile SDKs send is recognized as a native app. A User-Agent that names no recognized browser, operating system or device, such as a command-line client's, is shown as it is.
- A session's applications and agents are shown together under Participants, each by its logo. Its tooltip and accessible name give its name with `(application)` or `(agent)`, as its `type` says, so an agent with a logo is told apart from an application. One with no logo is shown by the application icon, or by the agent icon when its `type` is `agent`.
- The creation IP is shown as well when it differs from the last-active IP.
- The list is re-read every 30 seconds, because use moves a session's last activity. It stops after a `403`, which a retry won't change.
- Revoking is offered only to an administrator whose `session.delete` capability is true: **Revoke session** in each session's details, and **Revoke all** in the panel's header on the user and agent pages while there are sessions. A revocation asks for confirmation first, and the list refreshes after it.
- The confirmation says the session ends and its participants lose their access, naming the session's device. It says the user, or for an agent's sessions the agent, can sign in again. On the administrator's own user page, it also warns that the Console loses its access if the session it runs on is among those revoked.
- Once revoked, the dialog reports the response. One line says for how many participants access was revoked, or that it was revoked for none, and a participant whose access wasn't revoked is marked so. Then each participant is listed once, an agent with `(agent)` after its name and by the agent icon when it has no logo, with how it was asked to sign the user or agent out: **Sign-out request sent**, **Not supported** or **Sign-out request failed**. The last two carry a hint, shown on hover or keyboard focus, that the participant may keep the user, or for an agent's sessions the agent, signed in until its own session ends. **Revoke all** groups the participants across the sessions, with how many sessions each was in. The dialog never says "signed out", since each participant decides how to act on a sign-out request. A session that had already ended is answered as nothing to revoke.
- An administrator without `org:session:view` sees a message that they don't have permission to view the sessions, with no retry. A revocation refused for want of `org:session:delete` shows the same kind of message in the confirmation dialog.

![Confirming Revoke all on the administrator's own user page](assets/sessions-revoke-all-confirm-own.png)

![The result of revoking a session, with the hint for Not supported](assets/sessions-revoke-result.png)

![The result of Revoke all, grouped by participant](assets/sessions-revoke-all-result.png)

### Configuration

| Key | Default | Level | Description |
|---|---|---|---|
| `server.trusted_proxies` | `[]` | Deployment | Reverse proxies allowed to report the client IP |
| `server.trusted_proxies[].cidr` | Required | Deployment | The range the proxy connects from, such as `10.0.1.0/24` |
| `server.trusted_proxies[].header` | `x-forwarded-for` | Deployment | The header the proxy sets the client IP in |

Validation runs at startup, and an invalid entry stops the server:

- `cidr` must parse as a CIDR range. An IPv4-mapped range shorter than `/96` is rejected, since it could never match.
- `header`, when set, must be a valid header field name.
- `header: forwarded` (RFC 7239) is rejected. Its value is not a plain IP, so reading it would fall back on every request.

The key is also exposed through the Helm chart as `configuration.server.trustedProxies`. The session timeouts that decide whether a session is live are unchanged.

## Requirements

### R1. Record the device and network a session was created from

**Requirement:** As a user reviewing my sessions, I want each one to show the device and network it started on, so that I can recognize the ones that are mine.

**Acceptance criteria:**

- **AC1.1:** Given a client with a User-Agent, when a login flow creates an SSO session, then `PROPERTIES` holds that `userAgent`, and `creationIp` and `lastActiveIp` equal the resolved client IP.
- **AC1.2:** Given a User-Agent longer than 512 characters, when a session is created, then the recorded value is its first 512 characters and is valid UTF-8.
- **AC1.3:** Given a request with no User-Agent and no client IP, when a session is created, then `PROPERTIES` is `NULL`.
- **AC1.4:** Given a CIBA or device grant sign-in, when the user approves it on another device, then the session's `userAgent`, `creationIp` and `lastActiveIp` are those of the client that started the sign-in.

### R2. Keep the last-active IP on the user's own sign-ins

**Requirement:** As a user, I want a session's last-active IP to be where I last signed in with it, not where an application refreshed its tokens, so that an unfamiliar address means something.

**Acceptance criteria:**

- **AC2.1:** Given an existing session, when a login flow reuses it from a new IP and `LAST_ACTIVE_AT` is refreshed, then `lastActiveIp` is the new IP and `userAgent` and `creationIp` are unchanged.
- **AC2.2:** Given an existing session, when the subject authenticates again inside it, then `lastActiveIp` is the IP of that request.
- **AC2.3:** Given an existing session, when a login flow reuses it with no client IP, then the stored `lastActiveIp` is kept.
- **AC2.4:** Given an existing session, when a `refresh_token` grant slides its idle deadline, then `PROPERTIES` is unchanged.
- **AC2.5:** Given an existing session, when a `prompt=none` authorization request reuses it from a new IP and `LAST_ACTIVE_AT` is refreshed, then `lastActiveIp` is the new IP.

### R3. Record the user's IP behind a reverse proxy

**Requirement:** As an operator running ThunderID behind a reverse proxy, I want the user's address recorded rather than the proxy's, and a forwarded header from anyone else ignored.

**Acceptance criteria:**

- **AC3.1:** Given no trusted proxies, when a request carries `X-Forwarded-For`, then the client IP is the connecting address.
- **AC3.2:** Given a trusted proxy range, when a request from that range carries `X-Forwarded-For: <client>, <proxy>`, then the client IP is the rightmost address outside the trusted ranges.
- **AC3.3:** Given a trusted proxy with a custom header, when the request from that proxy carries the header once with a valid IP, then that IP is the client IP.
- **AC3.4:** Given a trusted proxy, when its header is missing or invalid, then the client IP is the connecting address, and the fallback is logged at debug level only.
- **AC3.5:** Given an invalid `server.trusted_proxies` entry, when the server starts, then it exits with an error naming the entry.

### R4. Metadata never blocks a sign-in or a sign-out

**Requirement:** As a user, I want SSO and sign-out to keep working even if a session's metadata is damaged, since it is only there to be displayed.

**Acceptance criteria:**

- **AC4.1:** Given a session whose `PROPERTIES` cannot be decoded, when it is loaded, then it loads with empty properties and SSO reuse and sign-out succeed.

### R5. Trace a request to the user's IP

**Requirement:** As an operator investigating an incident, I want each access log line to show the user's IP next to the connecting address.

**Acceptance criteria:**

- **AC5.1:** Given any request, when it is logged, then the last field of the line is the resolved client IP, or `-` when there is none.

### R6. See where a user, an agent or an application has live sessions

**Requirement:** As an administrator, I want to list the live sessions of a user, of an agent or of an application, so that I can answer where a user or an agent is signed in and who is using an application.

**Acceptance criteria:**

- **AC6.1:** Given a caller with the `system` permission, when they call `GET /sessions?userId=<id>`, then the response holds that user's live sessions, most recently active first, each with its participants and the resolved user and application names.
- **AC6.2:** Given an application that has joined sessions, when an administrator calls `GET /sessions?appId=<id>`, then the response holds only the live sessions that application has joined.
- **AC6.3:** Given a session past its idle or absolute deadline, when sessions are listed, then it is not in the response.
- **AC6.4:** Given none, or more than one, of `userId`, `agentId` and `appId`, when `GET /sessions` is called, then it returns `400` with `SSM-1001`.
- **AC6.5:** Given a caller without `org:session:view` or `system`, when they call `GET /sessions`, then it returns `403`.
- **AC6.6:** Given a user signed in to an application shared into two organization units, under both, and a caller with `org:session:view` whose token names one of them, when the caller calls `GET /sessions?userId=<id>`, then the session is listed with only the participant of that unit, each participant carrying its `ouId`.
- **AC6.7:** Given a caller with `org:session:view` whose token names an organization unit no application of the user's sessions signed in under, when they call `GET /sessions?userId=<id>`, then the response holds no sessions.
- **AC6.8:** Given a session with application A signed in under organization unit X and application B signed in under unit Y, and a caller with `org:session:view` whose token names X, when the caller calls `GET /sessions?appId=<A>`, then the session is listed with only A's participant under X, and when they call `GET /sessions?appId=<B>`, then the response holds no sessions.
- **AC6.9:** Given an application signed in to one session under two organization units, when a caller with `system` calls `GET /sessions?appId=<id>`, then the session is listed once, with both participants.
- **AC6.10:** Given a Control Plane, when a caller with `system` calls `GET /capabilities`, then `session.view` and `session.delete` are `false`. On the Data Plane `session.view` is `true` for a token with `org:session:view` or `system`, and `session.delete` is `true` for a token with `org:session:view` and `org:session:delete`, or `system`.
- **AC6.11:** Given a user with an SSO session and a direct session, when an administrator calls `GET /sessions?userId=<id>`, then both are listed, each with its `type`, and `GET /sessions?appId=<id>` for the direct session's application lists the direct session.
- **AC6.12:** Given a user signed in to a delegated agent through the authorization code grant, when an administrator calls `GET /sessions?userId=<id>` or `GET /sessions?appId=<agent id>`, then the session lists the agent as a participant, with `agent` as its `type`, its display name as `appName` and its logo as `appLogoUrl`.
- **AC6.13:** Given an agent that signed in to an application as itself, when an administrator calls `GET /sessions?agentId=<id>`, then the agent's sessions are listed with `subjectType` `agent`, and `GET /sessions?appId=<id>` for the application lists them with `subjectType` `agent` too.
- **AC6.14:** Given an agent's ID, when an administrator calls `GET /sessions?userId=<id>`, then the response holds no sessions, and the same holds for a user's ID given as `agentId`.
- **AC6.15:** Given an agent whose sessions have no application signed in under an organization unit, and a caller with `org:session:view` whose token names that unit, when they call `GET /sessions?agentId=<id>`, then the response holds no sessions.

### R7. See my own sessions

**Requirement:** As a signed-in user, I want to list my own live sessions and see which one I'm using, so that I can tell which others to end.

**Acceptance criteria:**

- **AC7.1:** Given a signed-in user with sessions on two devices, when they call `GET /users/me/sessions`, then the response holds both sessions and no session of another user.
- **AC7.2:** Given the access token was issued in the latest grant of one of those sessions, when the user lists their sessions, then that session has `isCurrent: true` and the others `false`.
- **AC7.3:** Given a user signed in to an application shared into two organization units, under both, when they call `GET /users/me/sessions` with the token of one of those sign-ins, then the session is listed with only the participant of that unit, whether or not the token carries an `ouId` claim.
- **AC7.4:** Given an access token whose token family no participant of the caller's sessions holds, such as one from a sign-in with session tracking off, when the caller calls `GET /users/me/sessions`, then the response holds no sessions.
- **AC7.5:** Given a user signed in through a flow without a session step, when they call `GET /users/me/sessions` with that sign-in's token, then their sessions are listed, each with its `type`, and the direct session has `isCurrent: true`.
- **AC7.6:** Given a user who signed in to an application and then to a delegated agent over SSO, under the same organization unit, when they call `GET /users/me/sessions`, then the agent is listed with `agent` as its `type`, its display name and its logo.

### R8. End a user's or an agent's sessions as an administrator

**Requirement:** As an administrator responding to a lost device or a compromised account, I want to revoke one session or every session of a user or an agent.

**Acceptance criteria:**

- **AC8.1:** Given a live session and token revocation turned on, when an administrator calls `DELETE /sessions/{id}`, then it returns `200` with the session, each participant reporting `credentials: revoked`, or `none_held` for one that held no token family, the session no longer appears in a listing, and the next sign-in to its applications asks for credentials.
- **AC8.2:** Given a user with several sessions, when an administrator calls `DELETE /sessions?userId=<id>`, then every session of the user is revoked.
- **AC8.3:** Given a session that is already gone or past its stored deadlines, when an administrator revokes it, then it returns `204`, and nothing is revoked or notified.
- **AC8.4:** Given a caller with `org:session:view` but without `org:session:delete`, when they call `DELETE /sessions/{id}` or `DELETE /sessions?userId=<id>`, then it returns `403` and nothing is revoked.
- **AC8.5:** Given a session with an application signed in under two organization units and a caller with `org:session:delete` whose token names one of them, when they call `DELETE /sessions/{id}`, then the whole session is revoked and the response lists only the participant under the token's unit. When the token names a unit none of its applications signed in under, it returns `204` and nothing is revoked.
- **AC8.6:** Given a listed session past an idle or absolute timeout lowered since it started, when an administrator revokes it, then it is revoked and its applications' grants are revoked.
- **AC8.7:** Given a user with no live session in the caller's reach, when an administrator calls `DELETE /sessions?userId=<id>`, then it returns `204` and nothing is revoked.
- **AC8.8:** Given an agent with several sessions, when an administrator calls `DELETE /sessions?agentId=<id>`, then every session of the agent is revoked and the response lists them with `subjectType` `agent`.
- **AC8.9:** Given a caller with `org:session:delete` whose token names an organization unit none of an agent's sessions has an application signed in under, when they call `DELETE /sessions?agentId=<id>`, then it returns `204` and nothing is revoked.
- **AC8.10:** Given none, or both, of `userId` and `agentId`, when `DELETE /sessions` is called, then it returns `400` with `SSM-1004` and nothing is revoked.

### R9. End my own sessions

**Requirement:** As a signed-in user, I want to sign out one of my sessions, all of them, or all but the one I'm using, without being able to touch anyone else's.

**Acceptance criteria:**

- **AC9.1:** Given one of the caller's sessions, when they call `DELETE /users/me/sessions/{id}`, then that session is revoked.
- **AC9.2:** Given another user's session id, when the caller calls `DELETE /users/me/sessions/{id}`, then it returns `204` and the session is not revoked.
- **AC9.3:** Given a caller with several sessions, when they call `DELETE /users/me/sessions?excludeCurrent=true`, then every session but the current one is revoked and the caller stays signed in.
- **AC9.4:** Given an access token that identifies no session of the caller, when they call `DELETE /users/me/sessions?excludeCurrent=true`, then it returns `400` with `SSM-1006` and nothing is revoked.
- **AC9.5:** Given a caller whose access token was issued by a sign-in recorded under an organization unit, when they call `DELETE /users/me/sessions/{id}` for one of their sessions with no application signed in under that unit, then it returns `204` and the session is not revoked.
- **AC9.6:** Given a delegated token, issued to a client acting for the user, when it calls `DELETE /users/me/sessions` or `DELETE /users/me/sessions/{id}`, then it returns `403` with `SSM-1007` and nothing is revoked.
- **AC9.7:** Given an access token whose session has expired but is not cleaned up yet, when the caller calls `DELETE /users/me/sessions?excludeCurrent=true`, then the caller's other live sessions are revoked and it returns `200`.
- **AC9.8:** Given a caller whose only session is the current one, when they call `DELETE /users/me/sessions?excludeCurrent=true`, then it returns `204` and the caller stays signed in.

### R10. A revoked session is over everywhere

**Requirement:** As a user or an administrator, I want a revoked session to stop backing SSO, stop keeping the tokens of each application's latest grant in it alive, and its applications to be told, so that revoking means signed out.

**Acceptance criteria:**

- **AC10.1:** Given a session revoked while token revocation is on, when one of its applications refreshes a token from its latest grant in that session, then the refresh fails.
- **AC10.2:** Given a participating application that registered a back-channel logout endpoint, when the session is revoked, then the application receives a logout token for that session.
- **AC10.3:** Given token revocation turned on and a session with two applications that each hold a token family, one that registered a back-channel logout endpoint and one that didn't, when it is revoked, then the response reports `credentials: revoked` for both, `notification: requested` with `channel: backchannel_logout` for the first when the queue took its delivery, or `notification: failed` with that channel when the queue refused it, and `notification: not_supported` for the second.
- **AC10.4:** Given back-channel logout turned off, when a session is revoked, then every participant reports `notification: not_supported`.
- **AC10.5:** Given token revocation turned off, when a session is revoked, then it is deleted and its token families are revoked, but every participant reports `credentials: none_held`, since its tokens stay valid until they expire or token revocation is turned back on.

### R11. Manage sessions from the Console

**Requirement:** As an administrator, I want to view and revoke sessions from a user's and an agent's page, without calling the API myself.

**Acceptance criteria:**

- **AC11.1:** Given a user with live sessions, when an administrator opens the user's Sessions tab, then each session shows its device, last-active IP, last-active time, and applications and agents, with actions to revoke it and to revoke all.
- **AC11.4:** Given the Control Plane console, when an administrator opens a user, an agent or an application, then there is no Sessions tab.
- **AC11.16:** Given the Console of a standalone server, when an administrator opens an application, then there is no Sessions tab.
- **AC11.5:** Given a session a delegated agent with no logo has joined, when an administrator opens it on the user's Sessions tab, then the agent is shown with the agent icon under Participants, and its tooltip names it as an agent.
- **AC11.6:** Given a session a delegated agent with a logo has joined, when an administrator opens it on the user's Sessions tab, then the agent is shown with its logo under Participants, and its tooltip names it as an agent.
- **AC11.7:** Given an administrator whose token can't revoke sessions, when they open a Sessions tab, then it offers no revoke action.
- **AC11.8:** Given a session with an application that registered a back-channel logout endpoint and one that didn't, when an administrator revokes it from the Sessions tab, then the dialog reports the access of both as revoked, the first as sign-out request sent and the second as not supported with its hint, and neither as signed out.
- **AC11.9:** Given a user with several sessions, when an administrator revokes all of them, then the dialog lists each participant once, with how many of the sessions it was in.
- **AC11.10:** Given an administrator on their own user page, when they choose to revoke a session or all of them, then the confirmation warns that the Console loses its access if the session it runs on is revoked.
- **AC11.11:** Given an administrator whose revocation the server refuses with `403`, when they confirm it, then the dialog says they don't have permission to revoke the sessions.
- **AC11.12:** Given a session a delegated agent with no logo has joined, when an administrator revokes it, then the dialog lists the agent by the agent icon, with `(agent)` after its name.
- **AC11.13:** Given an agent that signed in to an application as itself, when an administrator opens the agent's Sessions tab, then its sessions are listed with actions to revoke each and to revoke all, and confirming **Revoke all** says that every session of the agent ends and that the agent can sign in again.
- **AC11.15:** Given an agent's session with an application that registered no back-channel logout endpoint, when an administrator revokes it, then the hint of **Not supported** says the application may keep the agent signed in.

### R12. A reused session answers its own request

**Requirement:** As an application owner, I want a sign-in that reuses a session to be checked against its own request, not against the request that signed the user in.

**Acceptance criteria:**

- **AC12.1:** Given a session signed in with the password class, when a later request asks for another class in `acr_values` and reuses it, then the flow fails with `FET-1082` instead of completing.
- **AC12.2:** Given a session signed in through a request with `prompt=consent` or a CIBA binding message, when a later request without them reuses it, then neither applies to that request.

## Known limitations

- A revocation revokes only each application's latest grant in the session. Tokens from an earlier grant of the same application stay valid until they expire. Tracked in #3403.
- A sign-in that resolved the session before it ended and records its participant after the delete is neither revoked nor notified, since its row names a session that no longer exists.
- An access token from an earlier grant matches no session, so no session is marked current and `excludeCurrent=true` returns `SSM-1006` without revoking anything. Tracked in #3403.
- Access token use doesn't move `lastActiveAt`, so a session whose application only calls APIs with an unexpired access token looks idle until its next refresh or sign-in.
- Expired sessions stay in the database until they are cleaned up. On PostgreSQL, the cleanup procedure removes sessions past their absolute deadline when the operator schedules it.

## Open questions

- **App-native flows run from a backend.** When an application's server calls `/flow/execute` with a Flow-Secret, the connecting address and User-Agent are the application server's. Options are to record nothing for such requests, or to let the operator list the application server as a trusted proxy so it can forward the user's IP. Raised in [#4130](https://github.com/thunder-id/thunderid/discussions/4130#discussioncomment-19390574). The same applies to a CIBA client that calls `/oauth2/bc-authorize` from its backend: the session records that backend's address and User-Agent.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-04 | Initial specification, from design discussion #4130 and the session table in #6322, as built in #5575, #6150, #6152 and #6159. |
| 0.2 | 2026-11-16 | Participants carry the application's logo URL, and both listings resolve names and logos regardless of the caller's user and application permissions. |
| 0.3 | 2026-11-24 | Session listing by organization unit: `org:session:view` and `org:session:delete`, with only `system` reaching every unit, the self-service listing confined to the unit its own participant was recorded under, the participant's `ouId`, `userDisplayName` in place of `userName`, display names resolved for users and agents, only SSO sessions listed, the management API made part of the session service, with its routes registered in `Initialize`, the `?appId=` listing under an organization unit and the `session` capability made explicit. |
| 0.4 | 2026-11-26 | The application page shows the Sessions tab whatever its grant types, and the Console re-reads the list every 30 seconds until a `403`. |
| 0.5 | 2026-11-26 | Direct sessions are listed with SSO sessions, each with its `type`, a token from a direct session's sign-in finds its own session, except a CIBA or device grant token until #7072, and a direct session is revoked the same way. |
| 0.6 | 2026-11-27 | A CIBA or device grant token finds its own session too, since it carries the session's token family. |
| 0.7 | 2026-12-01 | A CIBA or device grant session records the client that started the sign-in, not the approving device, the Console shows an unrecognized User-Agent as it is, and a CIBA request from the client's backend joins the app-native open question. |
| 0.8 | 2026-12-02 | Sign-out and revocation delete first and revoke the token families of the participants their delete returns, so one that joins after the session was read is revoked too. Only the call that removes the session row notifies them. |
| 0.9 | 2026-12-02 | Session revocation ported onto the session service: the revocation routes confined as the listings are, the self-service revocations reaching only the sessions the caller's own listing shows, the sessions within their stored deadlines revoked, as the listing shows them, a delegated token refused with `SSM-1007`, and the `session.delete` capability. The revocation routes answer `200` with the sessions revoked, or `204` when they end none, each participant reporting `credentials`, `notification` and `channel`, and back-channel logout reports whether it queued a sign-out request for each application. |
| 0.10 | 2026-12-03 | A participant can be an agent that signed the user in with its own OAuth client. The listings name it by its agent type's display attribute, show its logo, and say with `type` whether a participant is an application or an agent. The Console shows a session's applications and agents together under Participants, names each in its tooltip as an application or an agent, and shows an agent with no logo by the agent icon. |
| 0.11 | 2026-12-03 | An agent's own sessions, those it signed in to as itself, are listed and revoked with `agentId` on `GET` and `DELETE /sessions`, confined as `userId` is. Each session carries `subjectType`, `user` or `agent`, read from the subject's entity, and `userId` and `agentId` each reach only their own kind of subject. `SSM-1004` now covers neither or both of `userId` and `agentId`. Console screens and owner self-service for an agent's sessions follow in a later version. |
| 0.12 | 2026-12-03 | The Console offers revoking a session, and all of a user's sessions, only with the `session.delete` capability, warns an administrator revoking their own, and reports the response per participant, naming an agent as one: access revoked once, then sign-out request sent, not supported or sign-out request failed, with hints on hover or focus. |
| 0.14 | 2026-12-03 | A session's `userId` and `userDisplayName` are now `subjectId` and `subjectDisplayName`, since its subject can be a user or an agent. The `userId` filter stays. |
| 0.15 | 2026-12-03 | An agent's edit page has a Sessions tab in the Console and the Admin Console, listing the sessions it signed in to as itself, with Revoke session and Revoke all. On an application's panel, a session whose subject is an agent names the agent under Agent. Revoking an agent's sessions says the agent can sign in again, and the result's hints say an application may keep the agent signed in. The sessions an agent joined stay API-only. |
| 0.16 | 2026-12-03 | Revoking every session of a user queues its sign-out requests without dropping one for a full queue. Each revoked session is audited, and each notification outcome too. |
| 0.18 | 2026-12-07 | The Console shows no Sessions tab on an application's page, since the panel's list of session cards doesn't suit an application with many users. An application's sessions are listed through the API. AC11.2, AC11.3 and AC11.14 are out of scope, and AC11.16 checks the tab is absent. |
| 0.19 | 2026-12-08 | The checkpoint snapshot keeps the session keys and the keys a flow names at run time, and drops every request key, so a reused session is checked against its own `acr_values`, as built for #5202. |
