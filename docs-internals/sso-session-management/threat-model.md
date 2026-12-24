# SSO Session Management Threat Model

This model covers SSO session management in ThunderID, as specified in [spec.md](spec.md): the device and IP recorded on each session, the resolution of the client IP behind trusted proxies, the session management API for administrators and for signed-in users, and the Console Sessions views.

## Overview

Session management lets people see and end sessions. Every session, SSO or direct, records the User-Agent and IP it was used from. Administrators list and revoke the sessions of users and agents through `/sessions`, and a signed-in user lists and revokes their own through `/users/me/sessions`. A revocation runs the same termination as sign-out, so it deletes the session, revokes its participants' grants, and triggers back-channel logout.

The security-relevant shift is that sessions, which no API exposed before, can now be read and ended by id. The self-service routes must never let one user see or end another user's session. The administrator routes must stay behind `org:session:view` and `org:session:delete`, within the organization unit the caller's token names. A revocation must leave nothing that can still back SSO or refresh a token. Access tokens already issued are refused where token revocation is enforced, and otherwise run to their expiry (threat 28). The IP and User-Agent are stored on the session, and the IP is also written to the access log. Both are client supplied and personal data, so nothing may trust them, they must not be able to inject content into the database or the log, and the stored copy must go with the session.

Cross-cutting concerns covered elsewhere: access token validation and the permission check in the security middleware, the login flow that creates and reuses sessions, the session cookie transport, the binding of grants to a session's participants, token family revocation, and back-channel logout delivery. These are trust inputs here, not re-analysed.

## Scope

This model covers:

- Client IP resolution in `RequestMetadataMiddleware` and the `clientip` package, and validation of `server.trusted_proxies` at startup.
- Recording `userAgent`, `creationIp`, and `lastActiveIp` on a session, including the initiating client's on a CIBA or device grant session.
- The client IP added to the access log.
- `GET /sessions`, `DELETE /sessions`, and `DELETE /sessions/{sessionId}` for administrators, by user, agent or application.
- `GET /users/me/sessions`, `DELETE /users/me/sessions`, and `DELETE /users/me/sessions/{sessionId}` for signed-in users.
- The Console Sessions tab on the user and agent pages.

Out of scope (see the referenced companion models or the owning area):

- Delivery of the logout token after a revocation. Owned by [back-channel-logout/threat-model.md](../back-channel-logout/threat-model.md), whose scope names the sign-out (`Terminate`), subject revocation (`TerminateBySubject`) and session management API (`RevokeSession`, `RevokeSubjectSessions`, `RevokeOwnSession` and `RevokeOwnSessions`) paths. Revocation through this API reaches the same listener with the reason `session_revocation`.
- Session establishment, the binding of each grant to a participant's token family, and what a termination revokes. Owned by the session tracking threat model (#6960). The session cookie handle, the idle and absolute deadlines, and the cleanup procedures are owned by the session area.
- The other paths that end sessions. Sign-out runs the same termination as a revocation through this API, so it leaves the same state. User suspension and user delete first revoke every token issued to the subject, then delete the sessions, SSO and direct, with `TerminateBySubject`, so nothing is left for a later revoke-all to end, and a suspended user is refused at session reuse and at the refresh grant as well. A credential update, of the password or any other credential the user's type declares, revokes the tokens issued before it and ends every session of the user, the one that made a self-service change included. An automatic lock after failed sign-ins is different: it refuses new authentication only and ends no session or token, so that failed guesses cannot sign a user out. It applies to the authentication method that failed, lasts 5 minutes at first and up to an hour by default, and by default emails the user. The live sessions of a locked user stay listed, and revoke-all is the way to end them. Application delete revokes that application's token families and removes its participation with `DetachApplication`. An application that revokes its own grant's token family through RFC 7009 leaves its session, and a direct session it was the last grant of ends.
- Token family revocation itself. Owned by the token revocation area, and used here unchanged through the criteria revoker.
- Access token validation and the permission table. Trust inputs here.
- The SDK components that call the self-service API. Owned by [sdk-development/threat-model.md](../sdk-development/threat-model.md).
- Self-service for an agent's owner, which a later version of the specification adds. Until then only an administrator lists and revokes an agent's sessions.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    U["User's<br/>browser or app"]
    A["Administrator<br/>client or Console"]
  end
  subgraph Operator ["Operator network"]
    P["Reverse proxy<br/>listed as trusted"]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    MW["Request<br/>Metadata<br/>Middleware"]
    SEC["Security<br/>middleware<br/>token and<br/>permission"]
    FE["Flow execution<br/>and authorize<br/>endpoints"]
    API["Session<br/>management<br/>API"]
    SS["session.<br/>Service"]
    AL["Access<br/>log"]
    DB[("SESSION<br/>SESSION_<br/>PARTICIPANT")]
    REV["Criteria<br/>revoker"]
    BCL["Termination<br/>listeners"]
    AUD["Audit<br/>events"]
  end
  U -->|"HTTPS,<br/>headers set<br/>by client"| P
  A -->|"HTTPS,<br/>bearer token"| P
  P -->|"adds<br/>X-Forwarded-For"| MW
  U -.->|"direct,<br/>no proxy"| MW
  MW --> AL
  MW --> FE
  MW --> SEC
  SEC --> API
  FE --> SS
  API --> SS
  SS --> DB
  SS --> REV
  SS -->|after commit| BCL
  SS --> AUD
```

The trust boundary sits at the deployment edge. Two things cross it that matter here. Request headers come from the client and are untrusted. The one exception is the forwarding header set for a trusted proxy, which is read only when the request comes from that proxy's range. The User-Agent is always the client's, so it is cleaned and capped whatever the source. Session ids leave through the API and come back in revocation requests, so every self-service call is bound to the subject in the access token rather than to the id it names, and every administrator call to the organization unit its token names.

### Components

| Component | Task |
| --- | --- |
| `clientip` resolver | Matches the connecting address against the parsed trusted ranges in configuration order, and reads the header of the first entry whose range contains it. Walks `X-Forwarded-For` right to left over all of its lines, and keeps every address in canonical form |
| `RequestMetadataMiddleware` | Puts the request metadata, the resolved IP and the User-Agent, on the request context for every request |
| Session step | Builds `ClientInfo` from the request metadata, dropping invalid UTF-8 and capping the User-Agent at 512 characters. A direct session reads the same metadata. A CIBA or device grant sign-in uses the initiating client's IP and User-Agent, which `/oauth2/bc-authorize` and `/oauth2/device-authorize` keep in the flow's runtime data |
| Security middleware | Validates the access token, requires `org:session:view` on `GET /sessions` and `org:session:delete` on the `DELETE /sessions` routes, and lets any signed-in user reach `/users/me/sessions`. The Control Plane registers no session management routes, and the middleware requires `system` for any route without a permission entry |
| Session management API | Part of the session package. Validates the request, confines an administrator without `system` to the organization unit its token names and refuses a token that names none, takes the self-service user from the token and confines it to the unit of the sign-in that issued the token, refuses a delegated token on the self-service revocations, marks the current session from the token's `tfid`, and resolves the subject's kind and the names |
| `session.Service` and store | List live sessions with parameterized queries, and revoke sessions in one transaction: delete each session, then revoke the token families of the participants the delete returned |
| Criteria revoker | Revokes the token families of a revoked session's participants |
| Termination listeners | Called after a revocation commits, with the session id, subject id, the participants the delete returned, and a recorder. Back-channel logout is one, and records whether it queued a sign-out request for each application |
| Audit events | `session.terminate` for each participant of each session a revocation ends, under the caller as actor, and `session.participant.notify` for each notification outcome |
| Console Sessions panel | Shown on the user and agent pages. Calls the administrator API with the signed-in administrator's token, and offers revoking only with the `session.delete` capability |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Signs in through a login flow, and manages their own sessions | A valid access token. Revoking refuses a delegated one |
| Administrator | Lists and revokes the sessions of users and agents, through the API or the Console | `org:session:view` to list and `org:session:delete` to revoke, within the organization unit the token names. A role that holds `system`, such as the Administrator role, reaches every unit |
| Agent | Signs in to applications as itself, so it has sessions of its own, and can take part in a user's session | None over sessions. Only an administrator lists and revokes an agent's sessions |
| Relying party | An application the user signed in to, or a resource server it passes the user's token to | Holds the user's ID token, whose `sid` claim is the session id, and an access token for the user |
| Delegated client | A client acting for the user with a delegated token: one whose verified claims carry an `act` claim (RFC 8693 §4.1) | The user's delegated access token |
| Attacker | Any caller able to reach ThunderID or a proxy, able to set any header. May hold a valid token for their own account | None, or their own access token |
| Trusted reverse proxy | Forwards requests and reports the client IP in a header | Listed in `server.trusted_proxies` |
| Operator | Configures `server.trusted_proxies`, and reads the access log and database. Direct database access is a trust assumption: a session row deleted there revokes no token and notifies no application | Deployment configuration and database access |

#### Entitlement matrix

| Actor | Set the recorded client IP | Set the recorded User-Agent | List own sessions | List any user's sessions | Revoke own sessions | Revoke any user's sessions | Change trusted proxies |
| --- | --- | --- | --- | --- | --- | --- | --- |
| End user | [No] | [Yes], on their own sessions | [Yes], in the unit of the sign-in that issued the token | [No] | [Yes], the sessions their listing shows | [No] | [No] |
| Administrator with `system` | [No] | [No] | [Yes] | [Yes], in every unit | [Yes] | [Yes], in every unit | [No] |
| Administrator with `org:session:view` and `org:session:delete` | [No] | [No] | [Yes] | [Yes], the sessions with a participant signed in under the token's unit, showing only that unit's participants (threat 18) | [Yes] | [Yes], the same sessions, each ended whole (threat 27) | [No] |
| Administrator with only `org:session:view` | [No] | [No] | [Yes] | [Yes], in the token's unit | [Yes] | [No] | [No] |
| Administrator with only `org:session:delete` | [No] | [No] | [Yes] | [No] | [Yes] | [Yes], in the token's unit | [No] |
| Relying party | [No] | [Yes], when it runs an app-native flow from its backend (threat 12) | [Yes], the user's, with the user's access token (threat 46) | [No] | [Yes], the user's, with an access token for the user that is not delegated (threat 40) | [No] | [No] |
| Delegated client | [No] | [No] | [Yes], the user's (threat 46) | [No] | [No], refused with `SSM-1007` (threat 37) | [No] | [No] |
| Attacker | [No], unless a trusted range covers the address they connect from (threat 4) | [Yes], on their own sessions | [Yes], their own account only | [No] | [Yes], their own account only | [No] | [No] |
| Trusted reverse proxy | [Yes] | [No] | [No] | [No] | [No] | [No] | [No] |
| Operator | [No] | [No] | [No] | [Yes], in the database, outside this API's checks | [No] | [No] | [Yes] |

An access token whose token family no participant holds, such as one from a sign-in with session tracking off, lists no sessions and revokes none on the self-service routes.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Reverse proxy | Operator owned. Must overwrite or append to the forwarding header so a client cannot place an address to the right of its own. ThunderID trusts it only by its connecting address |
| Runtime persistent database | Stores `SESSION` and `SESSION_PARTICIPANT`. Access control, encryption at rest, and scheduling the PostgreSQL cleanup procedure are the operator's |
| Entity, application and actor services | Resolve the subject's kind and display name, and the names and logos of the applications and agents, for a listing or a revocation response. A name that can't be resolved is left out. A failed read of the subject a `userId` or `agentId` filter names fails the request with `500`, since its kind can't be checked without it |

## Threats and mitigations

### Out-of-scope interactions and risks

- Session hijacking through a stolen session cookie. Owned by the session transport. The recorded IP is not used to bind a session, so it neither helps nor hurts here.
- Session fixation through the session cookie. Owned by the session area. The server generates the handle only when a user's first authentication is saved, so there is no handle before authentication to fix. A cookie value the server did not generate resolves to no session and is replaced by a new handle. An authentication by a different user is not attached to an existing session. A re-authentication by the same user keeps the handle and moves the authentication time forward. Replacing the handle at that point is tracked in #6777.
- Theft of an access token. Owned by the token's holder and its transport. What a stolen token can do on these routes is threats 36, 40 and 46.
- An upstream identity provider's own session after a federated sign-in. A revocation does not end it, so the next sign-in through that provider may not ask for its credentials. ThunderID keeps no remember-me or trusted-device artifact of its own, and a native SSO device secret signs in on the session it names, so after a revocation it gets `interaction_required`.
- Failure or delay of logout token delivery after a revocation. Owned by the back-channel logout model.
- The deployment's network path between the client and a trusted proxy, and between the proxy and ThunderID.

### Interactions

#### 01: Resolving the client IP

**Description**

`RequestMetadataMiddleware` resolves the client IP for every request. A forwarding header is read only when the connecting address is in a trusted range, and the first trusted entry in configuration order whose range contains it decides which header. `X-Forwarded-For` is walked right to left to the first untrusted address, over all of its header lines joined in the order received. A single-IP header must be sent exactly once. Every address is parsed into canonical form before it is matched or recorded: an IPv6 zone is dropped and an IPv4-mapped address becomes IPv4. A missing header, or an invalid address reached before the first untrusted one, falls back to the connecting address. Addresses further left are never read, and if every address is trusted the leftmost one is used.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client | Trusted reverse proxy, optional | `RequestMetadataMiddleware` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant P as Trusted proxy
  participant M as RequestMetadataMiddleware
  C->>P: request, X-Forwarded-For: spoofed
  P->>M: X-Forwarded-For: spoofed, client
  M->>M: connecting address in trusted range?
  M->>M: walk right to left, first untrusted = client
  M->>M: put client IP and User-Agent on context
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | An IP address is personal data |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | TLS ends at the proxy or at ThunderID, as deployed |
| Authentication | None | Applies to every request |
| Accessibility | [Public] | |
| Authorization and Access Control | Trusted ranges | Only a trusted connecting address may report a client IP |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Spoofing] | A client connecting directly sends `X-Forwarded-For` to record a chosen IP | [No] | Headers are read only when the connecting address is in a configured trusted range. The default list is empty |
| 2 | [Spoofing] | A client behind a trusted proxy prepends a fake address to `X-Forwarded-For` | [No] | The header is walked right to left and stops at the first untrusted address, which the proxy appended. Addresses to its left are never read. The header's lines are joined in the order received first, so a proxy that adds its own line, as HAProxy's `option forwardfor` does, is still read before the client's line |
| 3 | [Spoofing] | A client sends a single-IP header such as `X-Real-IP` twice, hoping its line is read | [No] | A single-IP header sent more than once is rejected, and the connecting address is used |
| 4 | [Security Risk] | An operator trusts a range that untrusted callers can connect from, such as `0.0.0.0/0` or a private range that also holds internal users, or a proxy that passes the client's header through unchanged. With the default empty list every session behind a proxy records the proxy's address, which pushes operators to widen the list | [Yes] | Bounded: the IP is for display and logging only, so a spoofed value cannot grant access. Startup does not refuse a wide range, since a proxy inside a wide private range is a valid setup. The configuration reference asks for the narrowest ranges and for the proxy to set the header itself. Recorded as a residual |
| 5 | [Denial of Service] | A long `X-Forwarded-For` header costs parsing time on every request | [No] | The whole header is split, which is linear in a header Go has already read and capped at 1 MB, since the server does not set `MaxHeaderBytes`. Only the hops from the right up to the first untrusted or invalid address are parsed and matched against the trusted entries, so a client outside the trusted ranges cannot make the walk longer than the hops its proxies append. Only a caller inside a trusted range (threat 4) can make every hop trusted, costing at most the 1 MB of hops times the number of trusted entries |
| 6 | [Operational Risk] | A trusted proxy is misconfigured and sends no header, so every request records the proxy's IP. Logging each fallback as a warning would let a client behind the proxy fill the log with headers that give no valid IP | [No] | The fallback is logged at debug level only, so a client cannot raise warnings, and an operator finds the proxy by turning on debug logging |
| 7 | [Operational Risk] | An invalid trusted proxy entry is ignored, so the operator believes a proxy is trusted when it is not | [No] | Invalid CIDRs, IPv4-mapped ranges shorter than `/96`, invalid header names, and `forwarded` fail at startup |

#### 02: Recording client metadata on a session

**Description**

The session step reads the client IP and the User-Agent from the request metadata and passes them to the session service, on every path that reaches it: the flow execution endpoint and a `prompt=none` authorization request. A direct session, which a sign-in through a flow without a session step records, reads the same request metadata. In CIBA and the device grant, the client that starts the sign-in is not the device that approves it, so `/oauth2/bc-authorize` and `/oauth2/device-authorize` keep the initiating client's IP and User-Agent in the flow's runtime data, and the session records those in place of the approving request's. They are left out of the checkpoint snapshot, so a later sign-in that reuses the session records its own client. The session service writes `userAgent` and `creationIp` once on creation, and refreshes `lastActiveIp` when a login flow reuses the session and refreshes `LAST_ACTIVE_AT`, or the user authenticates again inside it. A `refresh_token` grant leaves the properties as they are.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client | `RequestMetadataMiddleware`, session step, session service | `SESSION.PROPERTIES` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant M as RequestMetadataMiddleware
  participant F as Session step
  participant S as Session service
  participant D as Database
  C->>M: POST /flow/execute or GET /oauth2/authorize, User-Agent
  M->>F: request metadata on context
  F->>F: drop invalid UTF-8, cap at 512 characters
  F->>S: ClientInfo
  S->>D: INSERT or UPDATE PROPERTIES (parameterized)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | IP addresses and User-Agent strings are personal data |
| Communication medium | [M-DB] | |
| Transport security | [TLS] | To the database, as configured by the operator |
| Authentication | Login flow | Metadata is written only by a flow that creates or reuses a session |
| Accessibility | [Internal] | Read back through the session management API, and by operators with database access |
| Authorization and Access Control | N/A | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 8 | [Tampering] | A crafted User-Agent injects SQL into the session write | [No] | All writes use parameterized queries, and the value is JSON encoded |
| 9 | [Denial of Service] | A very large User-Agent grows the session row on every login | [No] | The User-Agent is capped at 512 characters |
| 10 | [Tampering] | Invalid UTF-8 in the User-Agent breaks JSON encoding or a later display | [No] | Invalid UTF-8 is dropped before the value is recorded |
| 11 | [Denial of Service] | A corrupted `PROPERTIES` value stops a session from loading, blocking SSO or sign-out | [No] | An unreadable value decodes to empty properties and the session loads normally |
| 12 | [Spoofing] | An app-native flow run from the application's backend records the application server's IP and User-Agent instead of the user's, and so does a CIBA client that calls `/oauth2/bc-authorize` from its backend | [Yes] | Bounded: a display inaccuracy only. Recorded as an open question in the specification and as a residual |
| 13 | [Privacy Risk] | IP and User-Agent are kept longer than needed | [Yes] | Partly bounded: they are deleted with the session row on sign-out or revocation, and with every session of the user, expired ones included, when the user is suspended or deleted. A revocation ends only live sessions, so it leaves expired rows behind. There is no bounded default for those. On PostgreSQL the cleanup procedure removes them only when the operator schedules it, and SQLite has no cleanup, so with nothing scheduled every sign-in that is never ended leaves two IPs and a User-Agent in the database. Recorded as a residual |
| 47 | [Security Risk] | A session used from a second device, such as with a stolen cookie, keeps showing the first device, so the listing cannot reveal it | [Yes] | Bounded: the listing helps people recognize their sessions and is not a hijack detector. The User-Agent and creation IP are written once. The last active IP follows whichever device last reused the session, and a `refresh_token` grant moves neither, since it comes from the application's backend. Recorded as a residual |

#### 03: Writing the client IP to the access log

**Description**

The access log adds the resolved client IP as the last field of each line, or `-` when there is none. The connecting address stays the first field.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client | `RequestMetadataMiddleware` | Access log |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant M as RequestMetadataMiddleware
  participant L as Access log
  C->>M: request
  M->>L: connecting address, ..., correlation ID, client IP
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The connecting address was already logged. Behind a trusted proxy, the new field adds the client's own IP |
| Communication medium | [M-FS] | |
| Transport security | N/A | |
| Authentication | None | |
| Accessibility | [Restricted] | Operator only |
| Authorization and Access Control | Operator log access | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 14 | [Tampering] | A forged header injects text or new lines into the access log | [No] | Only a value that parses as an IP is logged, in canonical form with any IPv6 zone dropped, so no header text reaches the log or the session |
| 15 | [Repudiation] | A spoofed client IP misleads an investigation | [Yes] | Bounded: only when threat 4 applies, since otherwise the recorded IP is the one a trusted proxy appended. The connecting address, which cannot be spoofed, stays the first field, but behind a proxy it is the proxy's, so the proxy's own log is the record of the client to rely on |
| 16 | [Repudiation] | The audit log and the session name different addresses for one request, so an investigator does not know which to rely on | [Yes] | The audit `client` (#6580) is recorded only when the connecting address is public, while the session and the access log's last field use the address from a trusted proxy's header. Behind a proxy the two can differ. The access log has both the connecting address and the client IP, so it is the record to correlate them. Using one rule for both is recorded as a residual |

#### 04: Listing sessions as an administrator

**Description**

An administrator calls `GET /sessions` with exactly one of `userId`, `agentId` and `appId`, directly or from the Console Sessions tab. The security middleware requires `org:session:view`. A caller without `system` is confined to the organization unit its token names: by user or agent it gets only the sessions with a participant signed in under that unit, by `appId` only the sessions that application signed in to under it, and either way only that unit's participants. The service returns one page of live sessions, SSO and direct, with their participants, and resolves the subject's kind and display name and the names and logos of the applications and agents.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator | Security middleware, session management API | `SESSION`, `SESSION_PARTICIPANT`, entity, application and actor services |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator
  participant M as Security middleware
  participant S as Session management API
  A->>M: GET /sessions?userId=..., bearer token
  M->>M: validate token, require org:session:view
  M->>S: ListSessions(userId, limit, offset)
  S->>S: validate, confine to the token's unit unless system
  S->>S: page of live sessions with the unit's participants
  S->>S: resolve the subject's kind, names and logos
  S->>A: 200, sessions without handles or tfids
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Display names, IPs, User-Agents, and application and agent names |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Bearer access token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `org:session:view` permission, within the token's organization unit | The security middleware enforces the permission before the handler runs, and the queries enforce the unit. Only `system` reaches every unit |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 17 | [Elevation of Privilege] | A user without `org:session:view` lists another user's sessions through `/sessions` | [No] | `GET /sessions` has its own permission entry, so the security middleware requires `org:session:view` or `system` and returns `403`. A token that holds `org:session:view` but names no organization unit is refused with `403` too. A holder of `system` reads the sessions of every user and agent, which is the intended reach |
| 18 | [Information Disclosure] | An administrator confined to one organization unit learns about another unit's applications or activity | [Yes] | Bounded: the queries return only the sessions with a participant signed in under the token's unit, and only that unit's participants. A session's own fields, `lastActiveAt`, `lastActiveIp` and `userAgent`, describe the whole session, so they can show use under another unit. Accepted, as the specification records, since they describe the sign-in the unit's application shares |
| 19 | [Information Disclosure] | A listing leaks a value that lets the reader take over a session, such as its handle or token family id | [No] | The response model carries no handle, checkpoint context, or token family id. The session `id` is the internal `SESSION_ID`, the same value as the `sid` claim. No flow or SSO lookup accepts it, so it can name a session but not resume one |
| 20 | [Denial of Service] | A large page or a deep offset makes each listing expensive | [No] | `limit` is capped at 100, and the queries are backed by `idx_session_subject` and `idx_session_participant_app`. Each page runs a count first, and an `offset` at or past that count is answered from the count alone, so an offset past the end costs no scan. An `offset` inside the count has no upper bound, as on the other listing APIs, so the database skips at most the live sessions the filter matches. Participants for a page are read in one query, and the names are resolved once per page. Request volume is left to the front door (checklist 2) |
| 21 | [Information Disclosure] | An expired session is shown as live, or a session's kind is hidden, so an administrator misjudges what can still be used | [No] | Only `ACTIVE` sessions within both deadlines are listed. SSO and direct sessions are both listed since #7089, each with its `type`, and both are revoked the same way, so a direct session, which no sign-out ends, can be found and ended. Each session carries `subjectType`, and `userId` and `agentId` each reach only their own kind of subject |
| 22 | [Repudiation] | An administrator reads a user's sessions, with their IPs and devices, without a record of who did it | [Yes] | Not mitigated: listings are not audited, and the access log line has the path without the query string and no caller. Recorded as a residual |
| 48 | [Information Disclosure] | An administrator with only `org:session:view` learns who uses the unit's applications, with each user's display name, IPs and devices | [Yes] | By design: `org:session:view` implies this read within the token's unit. The subject's display name, the display attribute its type sets, is resolved by an internal read whatever user view permission the caller holds, and an `appId` listing shows every user signed in to that application under the unit. Grant it with that in mind |

#### 05: Listing my own sessions

**Description**

A signed-in user calls `GET /users/me/sessions`. The user is taken from the access token, and no user id is accepted from the request. The listing is confined to the organization unit recorded on the participant that holds the token's family (`tfid`), never the token's `ouId` claim, and shows only that unit's participants. A token with no token family, or one no participant of the caller's sessions holds, lists no session. Each session is marked `isCurrent` when one of its participants holds the token's family.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user | Security middleware, session management API | The caller's rows in `SESSION` and `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as End user
  participant M as Security middleware
  participant S as Session management API
  U->>M: GET /users/me/sessions, bearer token
  M->>M: validate token
  M->>S: ListOwnSessions(limit, offset), subject and tfid from token
  S->>S: unit of the participant holding tfid
  S->>S: page of the caller's live sessions in that unit
  S->>S: isCurrent = a participant holds tfid
  S->>U: 200
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The caller's own IPs, User-Agents, and applications |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Bearer access token | |
| Accessibility | [Public] | Any signed-in user |
| Authorization and Access Control | Subject and unit from the token | The route accepts no user id |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 23 | [Information Disclosure] | A user lists another user's sessions by passing a user id | [No] | The subject comes from the access token, and any user id is ignored. The query filters on that subject, and on the unit of the participant that holds the token's family. Any access token the REST gate accepts reaches the listing, including one issued to another application or a delegated token, and it shows only that subject's sessions in that unit |
| 24 | [Spoofing] | A client marks a session of its choice as current, to steer a later `excludeCurrent` revocation | [No] | `isCurrent` comes from the token's `tfid` claim, which is signed into the token. The request carries no session id for it |
| 25 | [Information Disclosure] | The self-service listing reveals the names of other users or internal ids | [No] | User names are not resolved on this route, and the response carries no handle or token family id |
| 46 | [Information Disclosure] | A relying party, or anyone holding an access token it got for the user, reads the user's sessions: devices, IPs, sign-in times and the other applications signed in | [Yes] | Bounded: while `server.security.rest.audience` is unset, as it is by default, the REST gate accepts the user's access token from any application, and the listing takes a delegated token too, since only the revocations refuse one. It shows the sessions with a participant under the unit of the token's sign-in, and a token whose family no participant holds lists none. Setting the audience limits the route to tokens issued for ThunderID's own API. Recorded as a residual, with threat 40 |

#### 06: Revoking sessions as an administrator

**Description**

An administrator calls `DELETE /sessions/{sessionId}`, or `DELETE /sessions` with `userId` or `agentId`, directly or from the Console. A caller without `system` reaches only the sessions with a participant signed in under the organization unit its token names, as the listing does. Only live sessions are revoked. The service ends each session the way sign-out does, in one transaction: it deletes the session, its contexts and its participants, and revokes the token families of the participants the delete returned. After commit it notifies termination listeners with the reason `session_revocation`, and audits each ended participation. It answers `200` with the sessions it ended, each participant reporting `credentials`, `notification` and `channel`, or `204` when it ended none.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator | Security middleware, session management API | `SESSION`, `SESSION_PARTICIPANT`, token families, termination listeners, audit events |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator
  participant M as Security middleware
  participant S as Session management API
  participant D as Database
  participant R as Criteria revoker
  participant L as Termination listeners
  A->>M: DELETE /sessions/{id}, bearer token
  M->>M: validate token, require org:session:delete
  M->>S: RevokeSession(id)
  S->>D: read the live session, and under a unit its participants
  S->>D: begin, delete session, contexts and participants, returning the participants
  S->>R: revoke each returned participant's token family
  S->>D: commit
  S->>L: notify, reason session_revocation, with a recorder
  S->>A: 200 with each participant's outcome, or 204
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The response lists the sessions ended, as the caller's listing shows them |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer access token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `org:session:delete` permission, within the token's organization unit | Only `system` reaches every unit |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 26 | [Elevation of Privilege] | A user without `org:session:delete` revokes another user's sessions through `/sessions` | [No] | The security middleware requires `org:session:delete` or `system` on `DELETE /sessions` and `DELETE /sessions/{id}`, so an administrator who can only view sessions can't revoke them. A token that names no organization unit is refused with `403`, and one that names a unit reaches only the sessions with a participant signed in under it |
| 27 | [Security Risk] | An administrator confined to one organization unit ends a session that also holds applications or agents signed in under other units, so the user is signed out of those too | [Yes] | By design: a session is one sign-in, and ending only the unit's participants would leave it backing SSO for the rest, so a compromised session would stay usable. The whole session ends, every participant's token family is revoked, and every participant is notified, whatever its unit. The response lists only the caller's unit's participants, so the caller learns nothing about the others, and each ended participation is audited as `session.terminate` under the caller. A user's own revocation ends a session whole the same way. Accepted, as the specification records |
| 28 | [Security Risk] | A revoked session keeps working because its tokens stay valid, or a crash between steps leaves live tokens for a deleted session | [Yes] | Bounded: the session is deleted and the token families of the participants the delete returned are revoked in one transaction, so either both happen or neither does. The refresh grant and introspection read the database, so they refuse the tokens at once, and the refresh grant also refuses a refresh token whose session is gone. The REST gate reads a revocation snapshot that syncs every `server.security.token_revocation.sync_interval_seconds`, 60 by default, so it can accept an access token for up to that long (threat 38). A relying party that validates access tokens itself accepts them until they expire, which since #7149 is no later than the session's absolute deadline. With `oauth.token_revocation.enabled` off, the families are still written to the deny list but OAuth does not enforce them, and every participant reports `credentials: none_held`. Their refresh tokens are still refused, since the session is gone. The REST gate enforces the deny list under its own setting, `server.security.token_revocation.enabled`, on by default, so ThunderID's own APIs refuse the access tokens after its next sync, while a relying party that validates them itself accepts them until they expire |
| 29 | [Security Risk] | An application keeps a local session or live tokens after its session is revoked | [Yes] | Bounded: termination listeners are notified after commit with the participants the delete returned, and back-channel logout queues a logout token for each that registered an endpoint. A sign-in records its participant under the session row's lock, so a participant that joins while the revocation runs is either among the rows the delete returns, and is revoked and notified with the rest, or finds the session gone. Only the call whose delete removed the session notifies. The response reports for each participant whether a sign-out request was queued, the application takes none, or the request couldn't be queued, and each outcome is audited as `session.participant.notify`. Revoking every session of a user hands its requests to the dispatcher's backlog, so none is dropped for a full queue, while a revocation of one session reports `failed` when the queue is full. A failed or lost delivery, and an application with no endpoint, leave its local session until it ends on its own, as the back-channel logout threat model records |
| 30 | [Security Risk] | Tokens the session's applications received survive the revocation | [Yes] | Bounded, and analysed in the session tracking threat model (#6960). An application that signs in again in the same session keeps its participant's token family (#6786), so a revocation reaches every grant it received there, a silent `prompt=none` sign-in included. CIBA and device grant tokens carry the family of the session their sign-in recorded (#7072), and an exchanged token always inherits its subject token's family. A sign-in through a flow without a session step records a direct session while `session.tracking.enabled` is on, the default. With it off, such a sign-in records no session, so its tokens are neither listed nor reached: its access tokens run to their expiry, an hour by default, and its refresh token keeps rotating while it is used within a day of each refresh, by default, unless user suspension, user delete, a credential update or the token revocation endpoint ends it. Client credentials tokens belong to the application, not the user. Revoking a user's sessions ends only the sessions' grants, not every token the user holds, which user suspension, user delete and the token revocation endpoint reach. Tracked in #3403 |
| 31 | [Repudiation] | An administrator revokes a user's sessions without a record of who did it | [No] | Every session a revocation ends is audited as `session.terminate`, one event for each participant with its `credentials`, under the caller as actor, and each notification outcome as `session.participant.notify`. The events name the session by its id, never its handle or device data. The access log line still has neither the caller nor the query string |
| 49 | [Denial of Service] | An administrator with only `org:session:delete`, or whoever holds that account, signs other administrators out repeatedly, holders of `system` included | [Yes] | Bounded: the caller reaches only the sessions with a participant signed in under its token's unit, each ended whole (threat 27), and each ended participation is audited as `session.terminate` under the caller, so the actor is known. Nothing ranks the target's permissions above the caller's, and rate limits are the front door's (checklist 2). Recorded as a residual |
| 50 | [Denial of Service] | A subject with a very large number of live sessions makes revoking all of them one long transaction that fails and revokes nothing | [Yes] | Bounded: each session needs a full sign-in and ends after two hours idle by default, so their number is bounded by the sign-ins that fit in that time. A revoke-all ends them in one transaction per call, so a timeout rolls it back and reports an error, leaving nothing half revoked. Its sign-out requests go to the dispatcher's backlog, so none is dropped for a full queue (threat 29). No cap limits live sessions per subject. Recorded as a residual |

#### 07: Revoking my own sessions

**Description**

A signed-in user calls `DELETE /users/me/sessions/{sessionId}`, or `DELETE /users/me/sessions` with an optional `excludeCurrent=true`. The user is taken from the access token, and a delegated token is refused. Only the sessions the caller's own listing shows for the same token are revoked, so a revocation stays within the organization unit of the sign-in that issued the token, and ends each session whole, as an administrator's does. Keeping the current session uses the token's `tfid`, and when no session of the caller holds it, nothing is revoked.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user | Security middleware, session management API | The caller's sessions, their token families, termination listeners, audit events |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as End user
  participant H as Session management handler
  participant S as Session service
  U->>H: DELETE /users/me/sessions?excludeCurrent=true, bearer token
  H->>H: refuse a delegated token
  H->>S: RevokeOwnSessions(excludeCurrent), subject and tfid from token
  S->>S: find the session holding tfid
  alt no session holds tfid
    S->>H: ErrorCurrentSessionUnknown
    H->>U: 400 SSM-1006, nothing revoked
  else found
    S->>S: terminate every other session the caller's listing shows
    H->>U: 200 with the sessions revoked, or 204 when there were none
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The response lists the caller's sessions it revoked, as their listing shows them |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer access token | |
| Accessibility | [Public] | Any signed-in user |
| Authorization and Access Control | Ownership and unit | The session must belong to the subject in the token, with a participant under the unit of the sign-in that issued it |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 32 | [Elevation of Privilege] | A user revokes another user's session by guessing or reusing its id | [No] | The service revokes only a session the caller's own listing shows for the same token: its subject is the token's subject, and it has a participant under the unit of the token's sign-in. Knowing an id is not enough (threat 39) |
| 33 | [Information Disclosure] | The response to revoking another user's session reveals that it exists | [No] | A session of another user, one out of the caller's reach, and one that doesn't exist all answer `204`, so session ids can't be probed |
| 34 | [Elevation of Privilege] | The self-service permission entries open a broader route, such as `DELETE /users/me` | [No] | This API's entries match only `DELETE /users/me/sessions` and `DELETE /users/me/sessions/**`, and map them to no permission. Tests confirm `DELETE /users/me` still needs the user permission |
| 35 | [Denial of Service] | A user asking to stay signed in is signed out of every session, because their token identifies no session | [No] | When no session holds the token's `tfid`, the request fails with `SSM-1006` and nothing is revoked. When the current session has expired but is not cleaned up yet, the caller's other sessions are revoked, since there is nothing left to keep |
| 36 | [Security Risk] | A stolen or left-behind access token is used to sign the real user out of their other sessions while keeping its own | [Yes] | Bounded: a stolen access token that is not delegated reaches every self-service route until it expires, and here it can end the user's other sessions, which the end session endpoint, needing the user's browser, cannot (threat 40). The real user can sign in again, and revoking the stolen token's session ends its grant. The routes ask for no recent authentication, which ASVS 5.0 V7.5.2 asks for at level 2. Access tokens carry `auth_time` since #7086, and changing the user's email address or mobile number already checks it, but these routes do not. Recorded as a residual |
| 37 | [Elevation of Privilege] | A delegated token, issued to a client acting for the user, ends the user's sessions | [No] | `DELETE /users/me/sessions` and `DELETE /users/me/sessions/{id}` refuse a delegated token with `403` and `SSM-1007`, as `/users/me/update-credentials` does since #6702 |
| 38 | [Security Risk] | An access token whose session was just revoked still calls the REST API until the gate's revocation view refreshes | [Yes] | Bounded: for up to the cache sync interval, 60 seconds by default, the token reaches every route its permissions allow, including `/users/me/sessions`, `/users/me/update-credentials` and, for an administrator's token, `/sessions`. In that window the person who was signed out can list and end the user's other sessions. `excludeCurrent=true` revokes nothing, since no session holds the token's family any more. The token cannot be refreshed. Each node syncs on its own. A failed sync keeps the last snapshot and logs an error, so the window lasts until a sync succeeds, and a node whose first load fails starts with an empty snapshot. With the gate's own check off, `server.security.token_revocation.enabled`, the window lasts until the token expires. Recorded as a residual |
| 39 | [Elevation of Privilege] | A relying party learns the session id from the `sid` claim in its ID token, which equals the session `id` these routes accept, and uses it to end the user's session | [No] | The id alone authorizes nothing: `DELETE /sessions/{id}` needs `org:session:delete` in the session's unit, and `/users/me/sessions/{id}` needs the user's own access token and revokes only a session the caller's listing shows. What a relying party can do with the user's access token is threat 40 |
| 40 | [Elevation of Privilege] | A relying party, or anyone holding an access token it got for the user, ends the user's other sessions, including ones it never joined | [Yes] | Bounded: while `server.security.rest.audience` is unset, as it is by default, the REST gate accepts the user's access token from any application, and one that is not delegated can call `DELETE /users/me/sessions`. That revokes every session the token's listing shows, each session with a participant under the unit of the token's sign-in, not only the ones the relying party joined. It reaches further than the end session endpoint, which ends only the session the browser's cookie names, but no further than the token already reaches through the rest of `/users/me`. An operator who sets `server.security.rest.audience` limits these routes to tokens issued for ThunderID's own API. Recorded as a residual |

#### 08: Managing sessions in the Console

**Description**

The Sessions tab on a user or agent page calls the administrator API with the signed-in administrator's token. The Console of a server shows it on both pages. An application's page shows none, and the Control Plane console shows no Sessions tab. It describes each session's device from its User-Agent, offers revoking only when the `session.delete` capability is true, asks for confirmation before a revocation, and then reports the response for each participant.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator | Console | Session management API |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator
  participant C as Console Sessions tab
  participant API as Session management API
  A->>C: open the user's Sessions tab
  C->>API: GET /sessions?userId=..., Console token
  API->>C: page of sessions
  A->>C: Revoke session, then confirm
  C->>API: DELETE /sessions/{id}
  API->>C: 200 with each participant's outcome
  C->>A: result for each participant, list refreshed
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Shows display names, IPs, and devices |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | The Console's access token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `org:session:view` to list and `org:session:delete` to revoke, enforced by the API | The Console grants no access of its own |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 41 | [Tampering] | A crafted User-Agent injects markup or script into the Console, or into another client that shows sessions | [No] | The Console parses the User-Agent into fixed browser, OS, and device names, and React renders every value as text. The API returns the raw `userAgent`, which the API reference marks as client supplied and to be rendered as text only. SDK components are covered by the SDK threat model |
| 42 | [Spoofing] | A user copies the victim's User-Agent, so a session that is not the victim's looks like their own device | [Yes] | Bounded: the device name is a hint, not proof. The sign-in IP, the last active IP, the sign-in time and the applications are shown with it. The IPs are harder to copy only while trusted proxies are configured correctly: under threat 4 they can be the client's choice, and behind a proxy with the default empty list, or for app-native flows (threat 12), every session shows the same address. Recorded as a residual |
| 43 | [Elevation of Privilege] | Hiding the tab or the revoke actions is relied on to keep sessions from an administrator without the permissions | [No] | The API enforces the permissions on every call. The tab shows a no-permission message when the listing is refused, offers the revoke actions only with the `session.delete` capability, and says so in the dialog when a revocation is refused. An application's page shows no tab because the panel doesn't suit an application with many users, not for access control |
| 44 | [Process Risk] | An administrator revokes the wrong sessions by mistake | [No] | Each revocation asks for confirmation first, naming the session's device, and says the session ends and its participants lose their access. **Revoke all** is offered on the user and agent pages, and on the administrator's own user page the confirmation warns that the Console loses its access if the session it runs on is revoked |
| 45 | [Process Risk] | An administrator believes the user was signed out of every application when one took no sign-out request | [No] | The result lists each participant once, with how it was asked to sign the user out: sign-out request sent, not supported, or sign-out request failed. The last two carry a hint that the participant may keep the user signed in until its own session ends, and the dialog never says signed out |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | IPs are parsed, the User-Agent is sanitized and capped, config is validated at startup, and the filter, `limit`, `offset` and `excludeCurrent` are validated. `userId` and `agentId` each reach only their own kind of subject |
| 2 | Are rate limits in place where necessary? | [No] | ThunderID applies no rate limit to its APIs, and the production guidelines place route-specific limits at the API gateway, ingress or front door. Listing is paged and capped, and an `offset` past the total costs only the count (threat 20). Revocation is idempotent |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Listing needs `org:session:view` and revoking needs `org:session:delete`, each within the organization unit the token names, so a role can view sessions without revoking them, and a unit's administrator reaches only that unit's sessions. Only `system` reaches every unit. Users reach only their own sessions, in the unit of their sign-in. While `server.security.rest.audience` is unset, though, any application's access token for the user reaches the self-service routes (threats 40 and 46) |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The API enforces them on every call. The Console relies on the API |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | The client IP is never read by a security decision. Self-service routes take the subject only from the token, and administrator routes take the organization unit only from the token |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | Right-to-left `X-Forwarded-For` parsing with a trusted proxy list, and object-level authorization on the self-service routes |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Yes] | Reviewed and merged in #5575, #6150, #7079, #7089, #7138 and #7131, and in the later changes the specification's change log lists |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | Repository CI |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Yes] | Repository CI. No new dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | Covered by integration tests only |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Every session a revocation ends is audited as `session.terminate`, one event for each participant, under the caller as actor, and each notification outcome as `session.participant.notify` (threat 31). Listings are not audited, and the access log has neither the caller nor the query string (threat 22). Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [N/A] | Deployment config only |
| 15 | Are data in transit and at rest encrypted? | [Partial] | In transit with TLS. The properties are stored in plain text, so at rest depends on the operator's database encryption |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Partial] | The access log gets the resolved client IP as a new field. Behind a proxy that is the client's own IP, which was not logged before. Its retention and access are the operator's. No User-Agent is logged |
| 18 | Have users been given clear instructions for secure usage? | [Yes] | The configuration reference and the Docker production guide cover `server.trusted_proxies`, and the Manage Sessions guide covers listing and revoking sessions and their permissions |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [Partial] | No new availability requirement, but the upgrade has a window. The renamed `SESSION` tables with the required `TYPE` column (#6331) and the `PROPERTIES` column must exist before the new version starts. A node on the old version fails to write to the new schema, and a node on the new version fails on the old one. Either way every session query fails, the default Console sign-in included, until the schema and every node match. The schema change and the version switch must happen together, with no mixed versions serving traffic |

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Yes] | Uses the standard library and the existing `golang.org/x/net` |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Yes] | Docker production guide |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | The purpose is defined: letting users and administrators recognize and end sessions. The legal basis is for the deploying organization to assess, and security is a possible legitimate interest (GDPR Recital 49) |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | Only the User-Agent and two IPs. No geolocation |
| 3 | Is personal data stored securely? | [Partial] | In the runtime persistent database, with the operator's access control, in plain text unless the operator encrypts the database (security item 15) |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | The deploying organization's notice |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | Users see only their own sessions. Administrators need `org:session:view`, and see only the sessions of their organization unit unless they hold `system` |
| 6 | Are data retention requirements considered? | [Partial] | Deleted with the session on sign-out or revocation, and with every session of the user, expired ones included, when the user is suspended or deleted. A revocation ends only live sessions, so other expired rows are removed only by the PostgreSQL cleanup procedure, when the operator schedules it. SQLite has none |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Yes] | Deleting the user removes every session row and the metadata on it. Revoking the user's sessions removes the live ones, though it is a sign-out, not a disposal request. The access log's copy of the IP follows the operator's log retention |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | The deploying organization's records |

## Residual risks (open items)

- **A trusted range that is too wide lets a client choose the recorded IP (threats 4 and 15).** So does a proxy that passes the client's header through. Bounded to display and logging, since no decision reads the IP. The configuration reference asks for the narrowest ranges. A startup warning for `0.0.0.0/0` and `::/0` is tracked in #6774.
- **The audit log and the session can name different addresses for one request (threat 16).** The access log has both. One rule for both is tracked in #6775.
- **App-native flows called from an application backend, and CIBA requests from a client's backend, record the backend's IP and User-Agent (threat 12).** A display inaccuracy only, recorded as an open question in the specification (tracking: [#4130](https://github.com/thunder-id/thunderid/discussions/4130#discussioncomment-19390574)).
- **Expired sessions keep their metadata until they are cleaned up (threat 13).** There is no bounded default. On PostgreSQL, the cleanup procedure removes sessions past their absolute deadline only when the operator schedules it. SQLite has no cleanup procedure, and an idle-expired session on either database waits for its absolute deadline. Expired sessions are never listed or revoked. Cleanup runs outside the server by design, so the gap is a cleanup for SQLite and guidance on scheduling the procedure, tracked in #6776.
- **A revocation may not stop every token at once (threats 28, 30 and 38).** The REST gate can accept an access token for up to the cache sync interval, or until a failed sync succeeds, on every route the token's permissions allow, and a relying party that validates tokens itself accepts them until they expire, no later than the session's absolute deadline. With `oauth.token_revocation.enabled` off, OAuth enforces none of the revoked families, though refresh tokens are still refused once the session is gone. With `session.tracking.enabled` off, a sign-in through a flow without a session step records no session, so its tokens are not reached. Shared with sign-out, analysed in the session tracking threat model (#6960), and tracked in #3403.
- **No audit event records who listed a user's sessions (threat 22).** Revocations are audited, listings are not, and the access log has neither the caller nor the target user. Tracked under the audit log work in #5591.
- **A stolen access token can sign the user out of their other sessions (threat 36).** No recent authentication is asked for before a self-service revocation. Since #7086, access tokens carry `auth_time`, and changing the user's email address or mobile number answers a sign-in older than `user.self_service.max_authentication_age_seconds` with the RFC 9470 step-up challenge. The revocation routes could use the same check, tracked in #5846.
- **Any application's access token for the user can list and end the user's sessions in that unit (threats 40 and 46).** With `server.security.rest.audience` unset, the default, the REST gate takes the user's access token from any application, so a relying party can read the user's sessions and end the ones it never joined. The listing takes a delegated token too. The self-service routes need no permission, so the token's scope does not limit them, and the self-service permissions proposed in #7060 were not adopted. Setting the audience is the deployment control. The missing audience check on ThunderID's own tokens is reported in #5139.
- **An organization unit's administrator can end another unit's sign-ins (threat 27).** A revocation ends the whole session, so the user is signed out of the other units' applications too. Accepted, since ending part of a session would leave it backing SSO. Each ended participation is audited under the caller.
- **An application that takes no sign-out request keeps its own session (threats 29 and 45).** The response and the Console report `not_supported` or `failed` for it, with a hint that it may keep the user signed in until its own session ends.
- **A copied User-Agent makes a session look like the victim's device (threat 42).** The IPs, the sign-in time and the applications shown with it help tell sessions apart, while trusted proxies are configured correctly.
- **The listing cannot reveal a session used from a second device (threat 47).** Its device data describes the device that created it. Recording the last active User-Agent would narrow this.
- **What `org:session:view` reads (threat 48).** Within its unit, it reads who uses the unit's applications, by display name, with their IPs and devices. Accepted by design.
- **A holder of only `org:session:delete` can sign other administrators out (threat 49).** Detected through the `session.terminate` audit events, not prevented.
- **Revoking all of a subject's sessions is one transaction (threat 50).** A subject with very many live sessions can make it time out and revoke nothing. No cap limits live sessions per subject.

## Appendix

- Sample configuration:

  ```yaml
  server:
    trusted_proxies:
      - cidr: "10.0.1.0/24"
        header: "x-real-ip"
      - cidr: "172.28.0.10/32"
  ```

- References: [MDN X-Forwarded-For](https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/X-Forwarded-For), [RFC 7239](https://www.rfc-editor.org/rfc/rfc7239), [OWASP API Security Top 10, API1 Broken Object Level Authorization](https://owasp.org/API-Security/editions/2023/en/0xa1-broken-object-level-authorization/), [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/), the [specification](spec.md), and the companion models [back-channel-logout/threat-model.md](../back-channel-logout/threat-model.md) and the session tracking threat model (#6960).
- Design discussions: [Session visibility](https://github.com/thunder-id/thunderid/discussions/4130), and [Session tracking, token lifecycle and session management](https://github.com/thunder-id/thunderid/discussions/6322).
- Feature issue [#3400](https://github.com/thunder-id/thunderid/issues/3400).

Defaults that size the residual risks:

| Setting | Default |
| --- | --- |
| `oauth.token_revocation.enabled` | `true` |
| `server.security.token_revocation` | Enabled, synced from the database every 60 seconds |
| `server.security.rest.audience` | Unset, so any application's access token for the user reaches the self-service routes |
| `user.self_service.max_authentication_age_seconds` | 180 seconds, checked when the user changes their email address or mobile number, not on a session revocation |
| Access token lifetime, `jwt.validity_period` | 3600 seconds |
| Refresh token lifetime, `oauth.refresh_token.validity_period` | 86400 seconds, renewed on each refresh, which revokes the previous one |
| Authorization code lifetime, `oauth.authorization_code.validity_period` | 600 seconds |
| Session idle and absolute timeouts | 2 hours and 24 hours, changeable at runtime up to 30 days and 365 days |
| `session.tracking.enabled` | `true` |
| Token exchange | An exchanged token always inherits its subject token's family. There is no setting |
| Account lock | Per authentication method, after 5 failures in an hour, for 5 minutes at first and up to an hour |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-04 | Initial threat model, from design discussion #4130, as built in #5575, #6150, #6152 and #6159. |
| 0.2 | 2026-12-15 | Brought up to the specification at 0.20: `org:session:view` and `org:session:delete` within the token's organization unit, with threats 18 and 27 for what reaches across units; direct and agent sessions listed and revoked; a revocation that deletes first, answers `200` or `204`, and is audited, so threat 31 is mitigated and threat 22 covers listings; later grants and CIBA, device and exchanged tokens reached (threat 30); `204` for another user's session and `SSM-1007` for a delegated token; threat 40 for a relying party's access token; the Console on the user and agent pages only; tracking issues filled in, and threats renumbered. |
| 0.3 | 2026-12-15 | Answers the security team's gap review. New threats 46 to 50, numbered after the existing ones so earlier numbers stay: a relying party's token reading the user's sessions, a session used from a second device, what `org:session:view` reads, a holder of only `org:session:delete`, and revoking very many sessions. Joined header lines and dropped IPv6 zones stated (threats 2 and 14), and threat 15 rated [Yes] when threat 4 applies. What OAuth and the REST gate each refuse with token revocation off, and the gate's failed syncs (threats 28 and 38). The bound on an untracked sign-in's tokens (threat 30). Credential updates, the account lock and upstream identity provider sessions in the scope. A delegated client, the operator's database access and a table of defaults. Security item 3 and privacy item 3 at [Partial]. |
| 0.4 | 2026-12-16 | Access tokens carry `auth_time` since #7086, so threat 36 and its residual now say the revocation routes skip the recent sign-in check that an email or mobile change uses. Threat 34 names only this API's permission entries. The residual for threats 40 and 46 adds that the self-service routes need no permission, and cites #5139. |
