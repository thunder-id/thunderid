# App-Native SSO Threat Model

This model covers single sign-on between applications without a browser redirect in ThunderID: the SSO session carried in the `/flow/execute` request and response bodies, the device secret returned with the authorization code grant, its exchange at the token endpoint for another application's tokens, how an existing session decides whether a sign-in skips its prompt, and what ends each of these.

| Interaction | Built | Where |
| --- | --- | --- |
| 01 Carrying the SSO session in the `/flow/execute` body | On main | #6182, #6884 |
| 02 Deciding whether an existing session skips the prompt | On main | #6182, #6884, #7072 |
| 03 Posting sessions with the callback and keeping them with the grant | On main | #6227, #6245 |
| 04 Issuing the device secret | On main | #6227, #6884 |
| 05 Exchanging the device secret for another application's tokens | On main | #6227, #7072 |
| 06 Ending the session and what that does to the device secret | On main | #6227, #7072 |
| 07 Configuring timeouts, flows and applications for SSO | On main | #6182, #6227 |

## Overview

ThunderID's SSO lives in the flow engine. An SSO-Check node resolves a session handle to a live session for the running authentication flow, and the Session node it guards either saves a checkpoint of the authenticated state (fresh sign-in) or loads it (reuse) and records the application as a participant with a token family. Until #6182 the handle travelled only in the per-flow `tid_sso_<flow identifier>` cookie. App-native SSO adds three ways to carry it:

- **The flow API body.** `POST /flow/execute` accepts `sessionData: [{flowIdentifier, sessionHandle}]` on any step and returns it, with `expiresIn`, whenever a step starts or reuses a session, and `clearedSessions` when a sign-out ends one (#6182, #6884). The flow identifier is the first 16 hex characters of SHA-256 of the flow ID; the handle is 32 random bytes in hex.
- **The device secret.** A client that asks for the `device_sso` scope gets a `device_secret` in the code exchange (#6227): a JWT typed `sso-session+jwt` whose `session_data` claim lists the handles the Gate posted with the callback and whose `sub` is the user's entity ID.
- **Token exchange.** Another client presents the device secret as `subject_token`. Its own authentication flow runs silently on the session for that flow, as `prompt=none` does, and it receives the tokens a sign-in would give it, joined to the same session.

The security-relevant shift is that the session handle, which the cookie kept from page scripts with `HttpOnly`, now travels as a JSON field and inside a token that applications hold. Whoever holds a handle resumes the session at every application whose authentication flow is the session's flow (01.2), and nothing binds the handle or the device secret to the application that received it. The controls that follow (per-flow keying, the subject check at the exchange, the liveness check on every use, the type header that keeps the device secret from being taken as an access, refresh or ID token) limit what a holder can do; none limits who can become one. Those trade-offs were chosen in design discussion #6145, stated on #6227, and kept in the review of #6884; they are the Accepted residuals at the end of this document.

**Tenancy.** A session belongs to one deployment, one user and one authentication flow, not to a tree or an organization unit: a handle is honoured by every application on its flow whichever unit the application sits in, and confinement to a unit is decided per sign-in by the OU-bounded sign-in and org switch threat model. `SESSION` and `SSO_SESSION_CONTEXT` are partitioned by `DEPLOYMENT_ID` and have no unit column. `SESSION_PARTICIPANT` adds `OU_ID`, the unit an application signed in under, which records the unit and isolates nothing. Authorization code records and paused flow contexts (`RUNTIME_STORE`) and the deny list (`REVOCATION_CRITERIA`) are partitioned by `DEPLOYMENT_ID` and have no unit column.

Every claim describes the code at `68b8668c3` (main, 2026-12-01), and `Materializable` describes the system as delivered at that commit: #6182, #6227, #6245, #6884 and #7072 are merged there, and no row depends on an open PR. Five pull requests merged after the pin change what some rows say: #6956, #7083, #7138 (with its Console side, #7131), #7149 and #7221. Each place they touch says so; those statements were read at `23f0e5bc8` (main, 2026-12-08), and #7221's at `ba00d9c5f` (main, 2026-12-10). The feature has no `spec.md`, so no row cites an acceptance criterion: the contract is `api/flow-execution.yaml`, `api/oauth2.yaml`, the SSO guide (`docs/content/guides/flows/single-sign-on.mdx`) and the PRs above.

Cross-cutting concerns covered elsewhere, taken here as trust inputs and not re-analysed:

- Back-channel logout delivery: the [OIDC Back-Channel Logout threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/back-channel-logout/threat-model.md).
- Client authentication, the authorization code grant, PKCE and the generic token exchange: the [OAuth 2.0 Authorization and Core Grants threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/oauth/authorization-and-core-grants/threat-model.md).
- The SDKs that store and present sessions and device secrets: the [SDK development threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/threat-model.md).
- Session listing and revocation through the session management API: SSO session management threat model, in review in #6364.
- Direct sessions and token families: session tracking threat model, in review in #6960.
- The Device Code grant: Device Grant threat model, in review in #6430.
- Three models raised together with this one: the OU-bounded sign-in and org switch threat model (#7283), which owns the per-unit token endpoint, device secret exchange at `/ou/{ouId}/oauth2/token` and SSO reuse checked per organization unit; the User sharing threat model (#7282); and the Invitation flow threat model (#7284).

No companion model covers the following yet, so this model states what it relies on from each:

- **The session area** (establishment, the cookie transport, deadlines, cleanup). Relied on: a handle names exactly one session, `resolver.Resolve` refuses an inactive or expired one, and `Terminate` deletes the session, its checkpoints and participants in one transaction. Rows 02.1, 05.3, 06.3.
- **The flow engine.** Relied on: a loaded checkpoint continues from the Session node, so every node after it runs again. Rows 02.3, 07.4.
- **Token revocation.** Relied on: while `oauth.token_revocation.enabled` is true, the refresh grant, introspection, UserInfo and token exchange refuse a token of a revoked family. Where that does not reach is row 06.1.

## Scope

This model covers:

- `sessionData` and `clearedSessions` on `POST /flow/execute`, their selection by flow identifier, and their precedence over the cookie (Interaction 01).
- The SSO reuse decision: the SSO-Check node, the Session node's load path, and the assurance and account-state checks on a reused session (Interaction 02).
- `sessionData` on `POST /oauth2/auth/callback` for the authorization code callback, and the `device_sso` scope (Interaction 03).
- Building the device secret at the code exchange (Interaction 04).
- Exchanging a device secret at `POST /oauth2/token` (Interaction 05).
- What ends a session and what that does to a device secret and the tokens minted from it (Interaction 06).
- The settings that govern these: session timeouts, flow wiring, application grants and the per-node caches (Interaction 07).

Out of scope (see the referenced companion models or the owning area):

- Anything scoped to an organization unit: `ouId` on `/flow/execute`, the `/ou/{ouId}/oauth2/` endpoints, the reuse check against the sign-in unit (`reuseOU`), and the sign-in boundary refusal. Owned by the OU-bounded sign-in and org switch threat model.
- The device secret the Device Code grant returns (#6906). Not covered in this version of the model. The grant itself is the Device Grant threat model's (#6430).
- The cookie's own attributes. Owned by the session area; analysed here only where the body differs from the cookie (01.1, 01.5).
- The session management API (`GET /sessions`, `GET /users/me/sessions`, and the revoke routes #7138 added after the pin: `DELETE /sessions`, `DELETE /sessions/{id}`, `DELETE /users/me/sessions`, `DELETE /users/me/sessions/{id}`). Owned by #6364. The pinned commit has no revoke route; what the routes do for a session behind a device secret is a row here (06.2).
- Delivery of logout tokens when a session ends. Owned by the back-channel logout model.
- CIBA. A CIBA grant keeps no posted sessions and returns no device secret.
- MCP tools. The flow tools in `backend/internal/flow/flowexec/tools.go` run only onboarding flows and pass no `sessionData`.
- Import, export and declarative files. Sessions and device secrets are runtime state, never configuration; the settings that govern them are covered in Interaction 07.
- The embedded engine. It has no session service, so it keeps no SSO session and the code grant issues no device secret (07.7). #6055, open against `feature/1.1.0/oidc-native-sso`, would change that.
- How a native application stores its device secret, and theft of an unlocked device. The SDK side is the SDK development model.
- The Backend for Frontend that would move the cookie out of the flow engine (#5698). Not built.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    BR["Browser on the Gate page<br/>scripts, extensions"]
    EMB["Origin listed in CORS<br/>or app embedding sign-in"]
    NAT["App-native client<br/>Flow Secret or attestation"]
    RP["OAuth client asking device_sso<br/>DCR or CIMD clients included"]
    EXC["Exchanging client<br/>public or confidential"]
    HOLD["Holder of a stolen handle<br/>or device secret"]
  end
  subgraph Operator ["Operator and administrator controlled"]
    CFG["session server-config section<br/>deployment.yaml limits"]
    ADM["Application config and flow design<br/>Console or management API"]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    FE["POST /flow/execute<br/>applyInboundSSO, applyOutboundSSO"]
    ENG["Flow engine<br/>SSO-Check, Session node, AuthAssert,<br/>sign-out and session revocation nodes"]
    SS["session.Service<br/>Resolve, Load/SaveCheckpoint,<br/>Terminate, TerminateBySubject"]
    CB["POST /oauth2/auth/callback<br/>KeepDeviceSessions"]
    LO["/oauth2/logout<br/>sign-out flow in the Gate"]
    FCS[("Flow context store<br/>runtime data, flow TTL")]
    AZ["authz service<br/>AuthorizeWithSSOSession"]
    TOK["POST /oauth2/token<br/>code exchange,<br/>device secret exchange"]
    TS["tokenservice<br/>BuildDeviceSecret,<br/>ValidateDeviceSecret"]
    JOSE["System JOSE layer<br/>sign and verify"]
    SMA["Session management API<br/>list sessions, companion"]
    GOV["Identity governance<br/>AdmitSignIn"]
    REV["Criteria revoker"]
    BCL["Termination listeners<br/>back-channel logout"]
    AUD["Event bus, audit sink,<br/>observability"]
    CACHE["Per-node caches<br/>apps, OAuth profiles, flows"]
    DB[("SESSION, SSO_SESSION_CONTEXT,<br/>SESSION_PARTICIPANT,<br/>authorization code store")]
  end
  BR -->|HTTPS: sessionData in, out| FE
  EMB -.->|credentialed CORS, same-site cookie| FE
  NAT -->|HTTPS: Flow-Secret, sessionData| FE
  BR -->|HTTPS: assertion, sessionData| CB
  RP -->|HTTPS: code exchange| TOK
  EXC -->|HTTPS: subject_token device secret| TOK
  HOLD -.->|cookie or sessionData| FE
  HOLD -.->|device secret| TOK
  BR -->|HTTPS: RP-initiated logout| LO
  LO --> ENG
  FE --> ENG
  ENG -->|paused execution| FCS
  ENG --> SS
  ENG --> GOV
  SS --> DB
  SS --> REV
  SS -->|after commit| BCL
  CB --> DB
  TOK --> TS
  TS --> JOSE
  SMA --> SS
  TOK --> AZ
  AZ --> ENG
  TOK --> AUD
  ADM --> CACHE
  CFG --> SS
  CACHE --> AZ
```

The trust boundary sits at the deployment edge. What crosses it that is new is the handle: it leaves in `/flow/execute` response bodies and in device secrets, and comes back in request bodies and as a token exchange `subject_token`, from callers ThunderID identifies only by a Flow Secret, a platform attestation, a client credential, or for a public client by its `client_id` alone. The cookie path is unchanged and still sets `HttpOnly`, `SameSite=Lax` and, behind TLS, `Secure` (`cookieTransport.Write` in `backend/internal/flow/session/transport.go`).

### Components

| Component | Task |
| --- | --- |
| `flowExecutionHandler.HandleFlowExecutionRequest` | Decodes the body and refuses a `sessionData` entry missing a field with `FES-1021`. Writes the cookie for a new handle only. Sets no `Cache-Control`; caps no body size |
| `applyInboundSSO` and `applyOutboundSSO` | Select the first body entry for the session's flow, ahead of the cookie; return the started or reused session with its time left |
| `ssoCheckExecutor` | Resolves the handle for the flow and version, refuses it under `prompt=login`, an exceeded `max_age`, or a personal agent's required subject, and routes to Skip only when the checkpoint exists |
| `sessionExecutor` | Saves a checkpoint after a fresh sign-in, or loads one on reuse, replaying the snapshot without the keys in `requestScopedSnapshotDenyList` and recording the application as a participant with a token family |
| `session.Service` | Owns liveness (`resolver.Resolve`), checkpoints, participants and termination (`Terminate`, `TerminateBySubject`, `DetachApplication`) |
| `authAssertExecutor` | On every completing sign-in checks requested ACR and `max_age` (`checkAssurance`) and the account state (`refuseSignInIfHeld`) before it signs the assertion |
| Callback dispatcher | Caps the body at 1 MiB and passes posted `sessionData` to the code handler, which keeps at most ten entries when `device_sso` was granted (`KeepDeviceSessions`) |
| Code grant handler | Builds the device secret after the access and ID tokens and before the refresh token; it lasts until the last posted session ends (`deviceSecretLifetime`) |
| `tokenBuilder.BuildDeviceSecret` | Signs `sub` (entity ID), `aud` and `iss` (the issuer) and `session_data`, typed `sso-session+jwt`. Not encrypted |
| `tokenExchangeGrantHandler.handleDeviceSecretGrant` | Validates the device secret, runs the client's flow silently through `AuthorizeWithSSOSession`, refuses a session of another subject, and issues through the code grant's `issueTokens` |
| Sign-out and session revocation executors | End the session the presented handle names (`sessionSignOutExecutor`) or every session of a subject after a criteria revocation (`sessionRevocationExecutor`) |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Signs in and out; owns the sessions | None beyond their own sign-in |
| App-native client | A backend holding a Flow Secret, or a mobile app with attestation, that runs flows itself and holds handles | Direct initiation of authentication and sign-out flows |
| Device secret client | An OAuth client that asks for `device_sso` in an authorization code grant | Any registered client; `device_sso` needs no per-application allowance |
| Exchanging client | A client presenting a device secret at the token endpoint | The token-exchange grant; a public client is identified by `client_id` only |
| Holder of a stolen handle or device secret | Anyone who copied one from a response, a log or a client's store | Whatever the session allows, at every application on its flow |
| Script on the Gate page or a CORS-listed origin | Injected script, a compromised dependency or extension, or an application on a listed origin that embeds sign-in | Reads every `/flow/execute` response it can make |
| Malicious or compromised relying party | A registered application on an authentication flow shared with other applications | Its own registration, plus any device secret it requests |
| Holder of a public client's `client_id` | Anyone: a public client's `client_id` is not a secret | Starts that client's sign-ins and exchanges as that client |
| Client registered from a metadata document | A third-party client admitted through CIMD (`oauth.cimd.enabled` ships true) | Token exchange refuses it except for ID-JAG requests, but it may ask for `device_sso` |
| DCR registrant | Registers a client through `POST /oauth2/dcr/register` | System permission, unless `oauth.dcr.insecure` is set (ships false) |
| Administrator | Configures applications: grants, public or confidential, authentication flow, `acrValues`, attestation dev mode | Application management permission |
| Flow designer | Places SSO-Check and Session nodes and what follows them | Flow management permission |
| Operator | Sets the `session` section and its limits, CORS, CSP, cache, token revocation | `system` on the Data Plane; `system:serverconfig:update` on the Control Plane; deployment files |
| Network observer | Between a client and ThunderID | Observation, defeated by TLS |

#### Entitlement matrix

| Actor | Receive a session handle | Present a handle | Receive a device secret | Exchange a device secret | End a session | Change timeouts or SSO wiring |
| --- | --- | --- | --- | --- | --- | --- |
| End user | [Yes], through the client they sign in with | [Yes], through that client | [No] | [No] | [Yes], by signing out where the handle is presented | [No] |
| App-native client | [Yes], in every response that starts or reuses a session | [Yes], on any step of its own flows | [No] | [Yes] when it is an OAuth client: a profile-based one holds the token-exchange grant by definition (`IsFlowNativeGrantSet`). [No] for an embedded application with no OAuth profile | [Yes], with a sign-out flow it may initiate | [No] |
| Device secret client | [Yes], inside the device secret | [Yes], since the handle is readable | [Yes], when it asked for `device_sso` and its grant kept a session | [Yes], when it also holds the token-exchange grant | [Yes] when it can present the handle to a sign-out flow (06.2) | [No] |
| Exchanging client | [No] | [No] | [No] | [Yes], for a session of its own authentication flow, as the device secret's subject | [No] | [No] |
| Holder of a stolen handle or device secret | [Yes] | [Yes] | [Yes] | [Yes], as any token-exchange client on the flow | [Yes], with any sign-out it can initiate | [No] |
| Script on the Gate page or a CORS-listed origin | [Yes], from response bodies | [Yes] | [No] | [No] | [Yes], the session of the browser it runs in, through RP-initiated logout | [No] |
| Holder of a public client's `client_id` | [No] | [Yes] when it also holds a handle | [No], the code grant redirects only to registered URIs | [Yes] when it holds a device secret and the client has the grant | [No] | [No] |
| Client registered from a metadata document | [Yes], inside a device secret it asks for | [Yes] | [Yes] | [No], refused unless the request is for an ID-JAG | [No] | [No] |
| DCR registrant | [No] | [No] | [Yes], for a client it registered | [Yes], when that client holds the grant | [No] | [Yes], its own client's grants |
| Administrator | [No] | [No] | [No] | [No] | [Yes], through the suspend and delete flows | [Yes], application grants, flow, `acrValues` and dev mode |
| Flow designer | [No] | [No] | [No] | [No] | [No] | [Yes], node placement |
| Operator | [No] | [No] | [No] | [No] | [Yes], every session older than a shortened timeout (02.1) | [Yes], timeouts within the deployment limits |

A handle is a bearer credential. Whoever presents one is signed in as the user at every application on that flow, redirect-based ones included, until the session ends (01.2). Every `[Yes]` in the "Present a handle" column means this. Which application a handle was issued to is never checked (01.2, 04.2).

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Gate and `@thunderid/react` | Runs browser sign-ins and posts the `sessionData` each flow response returned with the callback (#6245; `pnpm-workspace.yaml` pins 1.26.0). The server does not trust the posting: the subject check at the exchange is the control (03.1) |
| System JOSE layer | `GenerateJWT` signs the device secret with the server key selected by the client's ID token algorithm, the keys that sign every other self-issued JWT; `VerifyJWT` checks signature, `exp`, `nbf`, `aud` and `iss` |
| Runtime databases | Persistent: `SESSION` (handle in `HANDLE_ID`), `SSO_SESSION_CONTEXT`, `SESSION_PARTICIPANT` (no foreign key to `SESSION`) and the deny list. Transient (`RUNTIME_STORE`): authorization code records, which hold the sessions the grant stored as JSON, and paused flow contexts, encrypted (`encryptEngineContext`) |
| Criteria revoker and deny list | Revokes participant token families on termination and the subject criterion before `TerminateBySubject`. Enforced only while `oauth.token_revocation.enabled` is true (06.1) |
| Identity governance | `AdmitSignIn` refuses a suspended identity, one past its lifespan, and a locked one, on every completing sign-in. `identity_governance_provider.type: disabled` turns it off (02.5) |
| Termination listeners | Back-channel logout after `Terminate` and `TerminateBySubject` commit. Owned by the back-channel logout model |
| `session` server-config section | Idle and absolute timeouts (defaults in `backend/internal/flow/session/state.go`), authored on the Control Plane and exported, within the deployment's maximums. Each node reads it through a 30 s cache (`serverConfigCacheTTL`) |
| Cache manager | Per-node in-memory caches of inbound clients, OAuth profiles and flow definitions (3600 s TTL by default; the Helm chart sets `cache.disabled: true`) |

## Threats and mitigations

### Out-of-scope interactions and risks

- A compromised Gate build, SDK release or host. It reads every handle as the injected script of 01.1 does, and is owned by the release process.
- Theft of a device secret from a client's own storage. The integrator's obligation, stated in `api/oauth2.yaml` and the SSO guide; this model rates what a stolen one can do (04.2).
- A reader of the runtime databases or their backups. Out of scope at the infrastructure layer, as in the OAuth 2.0 Authorization and Core Grants model. Handles are stored unhashed: in `SESSION.HANDLE_ID` until the session is cleaned up after its deadlines, and in authorization code records for at most 600 s or until the code is redeemed. A paused flow context holds the handle encrypted, for the flow's lifetime (3600 s for authentication as bootstrapped). Operators protect these stores and their backups as credential stores.
- Cookie tossing into `tid_sso_*` from a sibling subdomain. Owned by the session area's cookie transport, which predates this feature.
- Rate limiting at the edge. ThunderID ships no rate limiter; the deployment's ingress applies one, as the Production Deployment Guidelines say. Rows that rest on this are still rated (01.6, 05.5).

### Interactions

#### 01: Carrying the SSO session in the `/flow/execute` body

**Description**

`POST /flow/execute` is a public path (`publicPaths` in `backend/internal/system/security/permissions.go`), so its own service decides what a caller may do. Every step may send `sessionData: [{flowIdentifier, sessionHandle}]`; an entry missing either field is refused with `FES-1021`. `applyInboundSSO` takes the first entry whose `flowIdentifier` names the flow the execution acts on and falls back to the cookie. When a Session node starts, joins or reuses a session, the response carries the handle with `expiresIn`, also on an `INCOMPLETE` response, and the cookie is written for a new handle only. A sign-out that ends a session returns `clearedSessions` and clears the cookie. Every caller gets these fields, the Gate included.

A paused flow keeps the handle in its runtime data, encrypted, until the flow expires. Starting an authentication or sign-out flow directly needs a Flow Secret, a valid attestation, or attestation dev mode (`checkDirectFlowInitiationAllowed`).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| App-native client, or the Gate in the user's browser | `flowExecutionHandler`, `applyInboundSSO`, flow engine, `applyOutboundSSO` | Session handle in the request and response body; `SESSION` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client or Gate
  participant H as flowExecutionHandler
  participant S as flowExecService
  participant E as Flow engine
  participant SS as session.Service
  C->>H: POST /flow/execute {sessionData[], ...}
  alt an entry misses flowIdentifier or sessionHandle
    H-->>C: 400 FES-1021
  else entries well formed
    H->>S: Execute(..., sessionData)
    S->>S: applyInboundSSO: first entry for FlowIdentifier(flow), else cookie
    S->>E: Execute(engineCtx with SSOHandleIn)
    E->>SS: Resolve, Load or SaveCheckpoint
    SS-->>E: handle, session end
    E-->>S: FlowStep{SSOHandleOut, SSOHandleReused}
    S->>S: applyOutboundSSO: sessionData[{flowIdentifier, sessionHandle, expiresIn}]
    alt handle is new
      H-->>C: 200 sessionData, Set-Cookie tid_sso_<id>
    else handle was presented
      H-->>C: 200 sessionData, no Set-Cookie
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The handle resumes the session without authentication |
| Communication medium | [M-NT], [M-IN], [M-DB] | Over the network both ways, in process to the engine, against `SESSION` |
| Transport security | [TLS] | The deployment's own listener; minimum TLS version from server configuration |
| Authentication | Flow Secret or attestation to start an app-native flow; execution ID and challenge token to continue one | The handle itself is the session credential |
| Accessibility | [Public] | Public path; the gate does not authorize it |
| Authorization and Access Control | Possession of the handle, for the flow it was issued under | No check of which application received it |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 01.1 | [Information Disclosure] | A script that can read `/flow/execute` responses, injected into the Gate page or running on an origin the `cors` section lists, reads the session handle and resumes the session elsewhere. On reuse the response repeats the handle the `HttpOnly` cookie holds | [Yes] | **Accepted.** Chosen in #6145; repeating the cookie's handle was raised on #6884 and kept, so a reused sign-in can carry it into a device secret. The Gate's CSP is report-only until the `csp` section enforces it (`EffectiveReportOnly`), and no CORS origin matches unless listed. A Gate backend holding the cookie would restore `HttpOnly` (tracking: #5698). Recorded as a residual |
| 01.2 | [Spoofing] | Whoever holds a handle another application received signs the user in to any application on the session's flow without a prompt, or signs the user out of all of them | [Yes] | **Accepted.** Chosen in #6145: sessions are per flow, which is what lets applications share SSO. A redirect-based application needs no credential: the holder sets the cookie in their own browser, or starts `/oauth2/authorize` and sends the handle as `sessionData`. An app-native one needs its Flow Secret, an attestation, or dev mode (07.6). Limited to one flow and the session's absolute timeout (02.13). Recorded as a residual |
| 01.3 | [Tampering] | A request carries entries for several flows, or two for one flow, so the authorization pre-check passes on one session and the flow runs on another | [No] | `applyInboundSSO` (`backend/internal/flow/flowexec/service.go`) and `presentedSessionHandle` in the authorization service both take the first entry for the same flow identifier, ahead of the cookie, so both resolve the same handle |
| 01.4 | [Elevation of Privilege] | An attacker plants their own handle in a victim's execution, so the victim's fresh authentication is saved into the attacker's session, which the attacker then reuses as the victim | [No] | `targetSession` in `backend/internal/flow/session/service.go` attaches no checkpoint when the session's subject differs from the one just authenticated; the sign-in completes without SSO |
| 01.5 | [Spoofing] | An attacker plants their own live handle in the victim's request, so the victim's sign-in reuses the attacker's session and the victim works in the attacker's account (login CSRF) | [Yes] | **Accepted.** Planting a body entry needs the script of 01.1; planting a cookie is the cookie transport's exposure. The server cannot tell a planted session from the user's own; a client can compare the assertion's subject with the user it expects. Recorded as a residual |
| 01.6 | [Denial of Service] | An anonymous caller sends a multi-megabyte body with a large `sessionData` array, which the handler decodes and sanitizes in full | [Yes] | **Open.** `HandleFlowExecutionRequest` sets no `http.MaxBytesReader`, `sessionData` has no entry or field limit, and the server sets no `ReadTimeout` (`cmd/server/main.go`), so nothing bounds the body. Pre-existing for the route. The callback's limits should apply: 1 MiB, ten entries, 128 characters a field. Operators cap bodies at ingress (tracking: to file, one issue for the JSON body cap). Recorded as a residual |
| 01.7 | [Information Disclosure] | A response carrying `sessionData` is stored by a cache and served to another client | [Yes] | **Open.** The handler sets no `Cache-Control`, unlike the token endpoint. A conforming cache stores no POST response without explicit freshness (RFC 9110 section 9.3.3); a misconfigured one remains. The callback response, which carries the code, sets none either. Both should send `no-store` (tracking: to file, one issue for `no-store`). Recorded as a residual |
| 01.8 | [Information Disclosure] | A failed step's response echoes the submitted handle or internal detail | [No] | A malformed entry gets the fixed `FES-1021` message, and `handleFlowError` (`backend/internal/flow/flowexec/handler.go`) answers an engine failure with the service error's code and message, generic for a server fault. No response repeats a submitted handle |

#### 02: Deciding whether an existing session skips the prompt

**Description**

The request that created the session is the establishing request; a later one that reuses it is the joining request. The SSO-Check node calls `session.Service.Resolve`, which returns the session only when it is active, inside the deadlines stored with it and the timeouts in effect now, and of the running flow's ID and version. `ssoCheckExecutor` drops it under `prompt=login`, an exceeded `max_age` (or the `maxAge` an app-native caller sends when starting a sign-in), or a personal agent's required subject. A silent request (`prompt=none`, the device secret exchange) has already passed `checkPromptNone`. Skip is taken only when the session holds this node's checkpoint.

On Skip, the Session node loads the checkpoint (`LoadCheckpoint`): it replays the snapshot without the keys in `requestScopedSnapshotDenyList`, records the joining application as a participant with a token family, and slides the idle deadline at most once per 60 s. The assertion node then runs as on any sign-in: `checkAssurance` compares the completed class with the requested classes and the authentication's age with `max_age`, and `refuseSignInIfHeld` asks identity governance to admit the subject.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Any sign-in that presents a handle | `ssoCheckExecutor`, `sessionExecutor`, `session.Service`, `authAssertExecutor`, identity governance | The checkpoint snapshot, `SESSION_PARTICIPANT`, the signed assertion |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant CK as SSO-Check node
  participant SS as session.Service
  participant SN as Session node
  participant AA as AuthAssert node
  participant G as Identity governance
  CK->>SS: Resolve(handle, flowID, flowVersion, now)
  alt no live session for this flow and version
    SS-->>CK: nil
    CK->>CK: Authenticate outcome, prompt
  else live session
    SS-->>CK: session
    alt prompt=login, max_age exceeded, or required subject differs
      CK->>CK: Authenticate outcome, prompt
    else checkpoint missing
      CK->>CK: Authenticate outcome, handle shared for the save
    else checkpoint present
      CK->>SN: Skip, forward session and checkpoint
      SN->>SS: LoadCheckpoint(handle, appID, new tfid)
      SS-->>SN: snapshot without request-scoped keys, participant tfid
      SN->>AA: authenticated subject, then the nodes after the Session node
      AA->>AA: checkAssurance(acr_values, max_age)
      AA->>G: AdmitSignIn(entity)
      alt refused or assurance unmet
        AA-->>CK: flow fails, ErrInteractionRequired or refusal
      else admitted
        AA-->>CK: assertion with sid and tfid
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The snapshot holds the authenticated subject and its resolved attributes |
| Communication medium | [M-IN], [M-DB] | In process, against the session tables |
| Transport security | [Not Encrypted] | In-process calls inside the trust boundary; the database connection is the operator's |
| Authentication | The handle, then the checks above | The handle is the only credential presented |
| Accessibility | [Internal] | Reached only through a flow |
| Authorization and Access Control | The flow graph decides which checkpoint a node guards; the assertion re-checks assurance and account state | Assurance is checked against the classes in runtime data (02.12) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 02.1 | [Spoofing] | A handle of a signed-out or expired session is reused, or a shortened timeout is ignored for sessions created before | [No] | `resolver.Resolve` (`backend/internal/flow/session/resolver.go`) requires an active session inside its stored deadlines and inside the timeouts in effect now, which a node reads within 30 s of a change; `Terminate` deletes a signed-out session |
| 02.2 | [Elevation of Privilege] | A session established through one flow, or an older version of the same flow with weaker steps, is reused to skip the steps of the flow now running | [No] | `session.Service.Resolve` (`backend/internal/flow/session/service.go`) returns nil when `FlowID` or `FlowVersion` differ, and handles are selected per flow identifier (01.3) |
| 02.3 | [Elevation of Privilege] | Reuse satisfies a request that demanded fresh authentication (`prompt=login`, an exceeded `max_age` or app-native `maxAge`), or the establishing request's demand is replayed onto a later one | [No] | `reauthRequired` in `backend/internal/flow/executor/sso_check_executor.go` refuses reuse for both, and `checkAssurance` re-checks `max_age` at the assertion. `requestScopedSnapshotDenyList` keeps both keys out of the snapshot. `acr_values` is 02.12 |
| 02.4 | [Elevation of Privilege] | An app-native client configured for a stronger class reuses a session established at a weaker one, or signs in afresh at a weaker one, and still gets an assertion | [Yes] | **Accepted.** App-native starts apply no `acr_values`: only `startAuthorizationFlow` and the CIBA service set `RuntimeKeyRequestedAuthClasses`, and an app-native start sets none, so nothing compares the completed class with the client's `acrValues`. Recorded as a residual |
| 02.5 | [Elevation of Privilege] | A user suspended, past their lifespan, or locked after the session began keeps signing in to applications through SSO | [No] with the default identity governance provider | `authAssertExecutor.Execute` (`backend/internal/flow/executor/auth_assert_executor.go`) calls `refuseSignInIfHeld` on every completing sign-in, reused ones included, and `AdmitSignIn` refuses a suspension, an ended lifespan and a lock under the lockout policy. `identity_governance_provider.type: disabled` (ships `default`) turns the check off, which is the operator's choice. The bootstrapped suspend flows also end the user's sessions |
| 02.6 | [Tampering] | A replayed snapshot carries the establishing request's permissions, resource server, required attributes, client id, consent token, authorization details, `sid` or token family into the joining application | [No] | `sanitizeSnapshotRuntimeData` (`backend/internal/flow/executor/session_executor.go`) drops every key in `requestScopedSnapshotDenyList`, and `loadCheckpoint` writes the session id, `auth_time` and token family from the live session. A key the list omits is replayed: `acr_values` is 02.12, and a replayed `prompt=consent` re-prompts consent, which fails a silent join closed |
| 02.7 | [Elevation of Privilege] | A personal agent that may act only for its owner reuses a session of another user signed in on the same flow | [No] | `sessionSubjectPermitted` (`backend/internal/flow/executor/sso_check_executor.go`) drops a session whose subject is not the client's required subject before any checkpoint is read |
| 02.8 | [Elevation of Privilege] | A user signs out while another application is completing a silent sign-in on the same session. That application's tokens keep working after the sign-out | [Yes] | **Mitigated on main by #7221.** At the pinned commit `LoadCheckpoint` does not re-read a session the check node forwarded, and `queryUpsertParticipant` inserts with no reference to `SESSION`, so a participant written during a sign-out holds a token family no termination revokes, refresh token included. Merged after the pin, #7083 revokes every participant the delete returns (`terminateSessions`), narrowing this to one written after the session row is gone, and #6956 and #7149 refuse its refresh token and any token request with no live session. One request wide, repeatable by a device secret holder (05.5). #7221, merged after the pin, closes the rest: a participant write locks the session row first (`lockSession`), so a termination's delete waits for the write and removes that participant too, and a write that finds the session gone or expired fails with `errSessionEnded`, after which Save continues without the session and Load fails |
| 02.9 | [Repudiation] | No audit event says whether a sign-in reused a session, which application joined it, which token request presented a device secret, or who ended it, so a responder cannot reconstruct where a stolen handle went | [Yes] | **Accepted.** Not yet implemented: the session service and the SSO nodes publish nothing, and a device secret exchange appears only as `token.issue` with `grant_type` token-exchange (`publishTokenIssue`), best effort. `SESSION_PARTICIPANT` keeps first and last join per application while the session lives. The one audit row for interactions 02, 05 and 06 (tracking: #5591, #5205). Recorded as a residual |
| 02.10 | [Spoofing] | A handle copied before a re-authentication (`prompt=login`, an exceeded `max_age`) stays valid afterwards, so a step-up does not shed an earlier theft | [Yes] | **Accepted.** #6884's behaviour; #6777 stays open. When a fresh authentication joins an existing session, `SaveCheckpoint` moves `AuthenticatedAt` forward and returns the same `HandleID`; OWASP's Session Management Cheat Sheet asks for a new identifier. Limited by the absolute timeout. Recorded as a residual |
| 02.11 | [Security Risk] | A session store failure is read as success, so a reuse skips its checks, a grant carries a family no participant holds, or a sign-out leaves tokens unrevoked | [No] | `ssoCheckExecutor.Execute` and `sessionExecutor.Execute` return a `Resolve` or load error and fail the flow; `LoadCheckpoint` fails when it cannot write the participant holding the token family; `Terminate` revokes and deletes inside one `Transact`, so a failure changes nothing. A failed save is 06.5 |
| 02.12 | [Elevation of Privilege] | Application B requires a stronger `acr_values` than application A on the same authentication flow. After a sign-in at A, B's authorization request, `prompt=none` request or device secret exchange completes at A's class, and B's step-up never runs | [Yes] | **Open.** When A's request carried, or A is configured with, `acr_values`, `loadCheckpoint` replays A's `RuntimeKeyRequestedAuthClasses` over B's, since `requestScopedSnapshotDenyList` lacks that key, and `checkAssurance` compares against A's request. When A had none, B's requirement survives and the reuse is refused. The fix is to add the key to the list; until then such applications use separate flows (tracking: #4910). Recorded as a residual |
| 02.13 | [Elevation of Privilege] | An application, or a holder of a stolen device secret or refresh token, exchanges or refreshes on a timer, so the idle timeout never fires and the session stays reusable with no user present | [Yes] | **Accepted.** `LoadCheckpoint` slides the idle deadline on each reuse and `recordSessionActivity` (`backend/internal/oauth/oauth2/granthandlers/refresh_token.go`) on each refresh, as #6217 chose; neither moves the absolute deadline. The idle timeout measures application activity, not user presence (NIST SP 800-63B-4 section 5.2), so only the absolute timeout, 24 h by default, bounds a holder. Recorded as a residual |
| 02.14 | [Tampering] | A user's profile attributes change after the session began, and later reuses and exchanges issue tokens with the old values | [Yes] | **Accepted.** `loadCheckpoint` replays the saved `AuthUser` and runtime data, so an attribute resolved at save is released as it was (`GetUserAttributes` fetches only pending ones). Groups and roles are computed at each assertion, and account state is read live (02.5). Limited by the absolute timeout. Recorded as a residual |

#### 03: Posting sessions with the callback and keeping them with the grant

**Description**

`POST /oauth2/auth/callback` takes `{authId, assertion, type, sessionData}`, capped at 1 MiB. `HandleAuthorizationCallback` verifies the assertion, binds it to the request, spends it and mints the code. `KeepDeviceSessions` then keeps the posted entries only when the granted scopes include `device_sso`, dropping an entry with an empty field or a field over 128 characters and keeping at most ten. Nothing looks the entries up: a dead or foreign handle is caught by the exchange. On the authorization endpoint's own silent path the server passes the sessions the flow step returned. `device_sso` is a standard scope that releases no claims, so any client may ask for it. The entries it keeps are stored with the code (600 s) until it is redeemed or expires. The response returns the redirect URI with the code as JSON, over credentialed CORS, with no `Cache-Control` (01.7).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Gate in the user's browser | Callback dispatcher, `authorizeService`, `KeepDeviceSessions` | Authorization code record |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Gate
  participant CB as Callback dispatcher
  participant AZ as authorizeService
  participant ST as Code store
  B->>CB: POST /oauth2/auth/callback {authId, assertion, sessionData[]}
  alt body over 1 MiB or malformed
    CB-->>B: 400 invalid_request
  else body accepted
    CB->>AZ: HandleAuthorizationCallback(authId, assertion, sessionData)
    alt signature, binding or spend fails
      AZ-->>B: error redirect or error page
    else assertion spent
      AZ->>AZ: mint code from the assertion
      alt device_sso granted
        AZ->>AZ: KeepDeviceSessions: well-formed entries, at most ten
      else not granted
        AZ->>AZ: keep none
      end
      AZ->>ST: InsertAuthorizationCode(code with SessionData)
      AZ-->>B: redirect_uri with code
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The stored entries are live handles |
| Communication medium | [M-NT], [M-DB] | Browser to callback; JSON in the runtime store |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | The signed assertion, bound to the request | The posted entries themselves are not authenticated |
| Accessibility | [Public] | Under `/oauth2/**`; credentialed CORS for listed origins |
| Authorization and Access Control | `device_sso` in the granted scopes | Any client may request the scope |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 03.1 | [Tampering] | A poster (a script on the Gate page, or anyone with their own `authId` and assertion) posts another user's handle, so the device secret carries someone else's session and a silent sign-in lands in the wrong account | [No] | The device secret's `sub` is the assertion's entity ID, and `handleDeviceSecretGrant` (`backend/internal/oauth/oauth2/granthandlers/token_exchange.go`) answers `invalid_grant` unless the flow that ran on the presented session asserts that entity |
| 03.2 | [Denial of Service] | A caller inflates the code record and the device secret with a large or long-fielded `sessionData` | [No] | The body is capped at 1 MiB before decoding (`maxCallbackBodyBytes` in `backend/internal/oauth/oauth2/callback/callback.go`), and `KeepDeviceSessions` keeps at most ten entries of at most 128 characters per field |
| 03.3 | [Elevation of Privilege] | A relying party on an authentication flow it shares with other applications asks for `device_sso`. It receives the user's session handle in its device secret, with no prompt when the browser already holds a session, and can sign in as the user at every application on that flow until the session ends | [Yes] | **Accepted.** `device_sso` needs no per-application allowance, and a reused session is returned so its code carries a device secret; both were raised in #6884's review and kept. A compromised relying party, a metadata-document client (refused at the exchange, but able to read the handle, 04.1) and an insecure-DCR client all qualify. Limited to the session's flow and absolute timeout. Recorded as a residual |
| 03.4 | [Privacy Risk] | A user signs in to an application that asked for `device_sso` and is never told that it now holds a credential for the other applications on the flow, and cannot decline that part alone | [Yes] | **Open.** `device_sso` releases no attribute, so a consent step has nothing to show for it, and a `prompt=none` request or a flow without consent (the shipped `console-app-flow`) issues the device secret with no page at all. Consent should name `device_sso` and let the user decline it, or the scope should need the allowance of 03.3 (tracking: to file). Recorded as a residual |
| 03.5 | [Elevation of Privilege] | A designer adds SSO-Check and Session nodes to the default authentication flow, and every client created without a flow of its own, DCR and metadata-document clients included, shares one session | [No]; the flow designer decides which flows hold a Session node | Sessions are keyed per flow (`session.Service.Resolve` in `backend/internal/flow/session/service.go`), and as shipped only `console-app-flow` has a Session node. A client created without a flow gets the default one (`resolveFlowDefaults`), so placing the nodes there is a decision to let those clients share a session; the guidelines advise against it |

#### 04: Issuing the device secret

**Description**

At the code exchange, `authorizationCodeGrantHandler.HandleGrant` issues the access and ID tokens and then calls `deviceSecret`; the token service adds the refresh token afterwards. With no session service or no stored sessions it returns nothing. Otherwise `deviceSecretLifetime` makes the device secret last until the last posted session ends, from each entry's `expiresIn` clamped to the session absolute timeout; when every entry has ended none is issued. `BuildDeviceSecret` signs `sub` (the entity ID), `aud` and `iss` (both the issuer), `session_data: [{flow_identifier, session_handle}]` and the JWT service's `iat`, `nbf`, `exp` and `jti`, typed `sso-session+jwt`. It carries no client identifier and is not encrypted. A build failure is logged and the response goes out without it. The token response carries `Cache-Control: no-store`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Device secret client at `/oauth2/token` | Code grant handler, `buildDeviceSecret`, `BuildDeviceSecret`, JOSE layer | `device_secret` in the token response |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Device secret client
  participant T as Token endpoint
  participant G as Code grant handler
  participant B as tokenBuilder
  C->>T: grant_type=authorization_code
  T->>G: HandleGrant
  alt code invalid or PKCE fails
    G-->>C: invalid_grant
  else grant valid
    G->>G: issue access and ID tokens
    alt no kept session, no session service, or every session ended
      G-->>C: tokens without device_secret
    else sessions kept
      G->>B: BuildDeviceSecret(sub = entity ID, session_data, validity)
      alt build fails
        B-->>G: error, logged
        G-->>C: tokens without device_secret
      else built
        B-->>G: JWT typ sso-session+jwt
        G-->>C: tokens and device_secret, Cache-Control no-store
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Carries live handles readable by the holder |
| Communication medium | [M-NT], [M-IN] | In process to the token builder, then in the token response |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | Client authentication and the code, with PKCE for public clients | Owned by the core grants model |
| Accessibility | [Restricted] | Delivered only to the client that redeemed the grant |
| Authorization and Access Control | `device_sso` granted and at least one session kept | No per-application allowance (03.3) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 04.1 | [Information Disclosure] | A leaked device secret is decoded: the holder lifts the raw handle and uses it as a cookie or a `sessionData` entry, reaching every application on the flow, token-exchange grant or not | [Yes] | **Accepted.** The device secret is signed with the server's key and not encrypted, as #6227 states; the same handle already travels in the flow body. Encrypting it to the server's own key, or issuing an opaque value as Native SSO draft 07 expects, would hide the handle without changing the exchange; neither is built. Recorded as a residual |
| 04.2 | [Spoofing] | A leaked device secret is exchanged by whoever holds it, as any token-exchange client on the session's flow; a public client needs only its `client_id` | [Yes] | **Accepted.** It names no client and is bound to no key, as #6227 states, because exchange by another application is the feature. Limited to its subject (03.1), the exchanging client's own flow (05.2) and a live session (05.3). It is reusable until `exp` with no rotation, which RFC 9700 section 2.2.2 does not allow a public client's refresh token; binding it to the issuing client or an allow list is not built. Clients store it as carefully as a refresh token. Recorded as a residual |
| 04.3 | [Elevation of Privilege] | A posted `expiresIn` stretches the device secret beyond the sessions it carries | [No] | `deviceSecretLifetime` in `backend/internal/oauth/oauth2/granthandlers/authorization_code.go` clamps each posted value to the session absolute timeout in effect. An `exp` later than the session's end mints nothing: every exchange resolves the session again (05.3) |
| 04.4 | [Privacy Risk] | Every device secret carries the user's entity ID as `sub`, the same for every application, so applications that hold device secrets can match the user across each other and learn an internal identifier | [Yes] | **Accepted.** The exchange compares entity IDs because a token subject may be mapped to another attribute (`SubjectAttribute`); #6227 states that `sub` is the resource ID. The recipients already share one session. Pairwise identifiers (NIST SP 800-63C-4 section 3.4.1.1) are not supported yet (tracking: #5114). Recorded as a residual |
| 04.5 | [Tampering] | A device secret is accepted as an access token at the API gate, a refresh token, a generic exchange subject, an `id_token_hint` or an introspected token, or another server-signed token is taken as a device secret | [No] | The same server keys sign every self-issued JWT, so `typ` separates them: `requireAccessTokenType` (`backend/internal/system/security/jwt_authenticator.go`) at the gate, `isExchangeableSelfIssuedType` on exchange, `validateOAuth2RefreshClaims` on refresh, `typ` `JWT` for hints, `validateByType` on introspection. `ValidateDeviceSecret` requires `sso-session+jwt`, which only `BuildDeviceSecret` mints |
| 04.6 | [Information Disclosure] | A cache between the client and ThunderID stores the token response holding the device secret | [No] | `tokenHandler.HandleTokenRequest` (`backend/internal/oauth/oauth2/token/handler.go`) sets `Cache-Control: no-store` and `Pragma: no-cache` on every successful token response |
| 04.7 | [Elevation of Privilege] | A device secret is exchanged, or a refresh token redeemed, for a new device secret, chaining past the original's lifetime | [No] | `handleDeviceSecretGrant` issues through the code grant's `issueTokens`, not `HandleGrant` (`backend/internal/oauth/oauth2/granthandlers/authorization_code.go`), so it never reaches `deviceSecret`; the refresh, CIBA, client credentials and JWT bearer handlers build none |
| 04.8 | [Spoofing] | An authorization code is redeemed twice, which RFC 6749 section 4.1.2 treats as theft. The device secret issued on the first redemption keeps signing the user in | [Yes] | **Open.** `revokeTokenFamilyOnCodeReplay` revokes the code's token family (`oauth.revocation.token_family.on_code_replay`, true by default), but the device secret is on no deny list, its session stays live, and the next join gets a new family. Limited by PKCE, the client secret and the absolute timeout. A replay should also end the sessions the code kept (tracking: to file). Recorded as a residual |

#### 05: Exchanging the device secret for another application's tokens

**Description**

The client calls `POST /oauth2/token` with the token-exchange grant type, the device secret as `subject_token`, `subject_token_type=urn:ietf:params:oauth:token-type:jwt`, and optionally `scope` and one `resource`; `r.ParseForm` caps the form at Go's 10 MB default. The endpoint authenticates the client, or identifies a public one, and routes by the `typ` header (`isDeviceSecretSubjectToken`). `handleDeviceSecretGrant` calls `ValidateDeviceSecret`, then `AuthorizeWithSSOSession`, which runs the client's own flow as `prompt=none` on the presented sessions: no live session, or a flow that needs the user, is `login_required` from the authorization service, with nothing stored for the first, and the handler answers the client `interaction_required` in both cases. The handler answers `invalid_grant` unless the flow's subject is the device secret's `sub`, and issues through the code grant's `issueTokens`; the token service adds a refresh token when the client allows that grant.

The exchange makes the client a participant of the session, with a token family, and its ID token carries `sid`. A termination therefore revokes its tokens and notifies it through back-channel logout like any other participant; expiry notifies nobody.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Exchanging client | Token endpoint, `tokenExchangeGrantHandler`, `tokenValidator`, `authorizeService`, flow engine | Access, ID and refresh tokens for the exchanging client; `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant X as Exchanging client
  participant T as Token endpoint
  participant H as Device secret path
  participant A as authorizeService
  participant E as Flow engine
  X->>T: token-exchange, subject_token=device secret
  alt client not authenticated or lacks the grant
    T-->>X: invalid_client or unauthorized_client
  else allowed
    T->>H: handleDeviceSecretGrant, ValidateDeviceSecret
    alt actor_token, another requested_token_type, or invalid device secret
      H-->>X: invalid_request
    else valid
      H->>A: AuthorizeWithSSOSession(sessions, scope, resource)
      A->>A: checkPromptNone on the client's own flow
      alt no live session for that flow
        H-->>X: interaction_required
      else live
        A->>E: InitiateFlow, Execute(sessions)
        alt flow needs the user
          H-->>X: interaction_required
        else SubjectID differs from the device secret's sub
          H-->>X: invalid_grant
        else same subject
          H-->>X: tokens, Cache-Control no-store
        end
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Device secret in; tokens out |
| Communication medium | [M-NT], [M-IN], [M-DB] | Request and response over the network; flow and session store in process |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | Client authentication, or `client_id` for a public client; the device secret's signature | Public clients are identified, not authenticated |
| Accessibility | [Public] | Under `/oauth2/**` |
| Authorization and Access Control | The token-exchange grant on the client; the client's own authentication flow, authorization and consent nodes | The device secret names no client (04.2) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 05.1 | [Spoofing] | A forged, tampered, expired or wrongly addressed device secret is exchanged | [No] | `ValidateDeviceSecret` (`backend/internal/oauth/oauth2/tokenservice/validator.go`) refuses any `typ` but `sso-session+jwt`, then calls `VerifyJWT` with the issuer as both `aud` and `iss`, which checks the server's signature, a required `exp` and any `nbf` |
| 05.2 | [Elevation of Privilege] | The exchange signs the user in past the exchanging application's own consent or authorization, or carries the issuing application's scopes into it | [No] | The exchanging client's own flow runs, so its consent and authorization nodes apply and one that needs the user answers `interaction_required`. `mintAuthorizationCode` (`backend/internal/oauth/oauth2/authz/service.go`) takes permissions from that flow's assertion (02.6). Step-up is 02.12 |
| 05.3 | [Elevation of Privilege] | A device secret is exchanged after the user signed out, an administrator ended the session, or the session expired | [No] | `checkPromptNone` and the SSO-Check node resolve the handle with `resolver.Resolve` (`backend/internal/flow/session/resolver.go`) on every exchange, whatever the token revocation settings, and `Terminate` deletes the session row, so the device secret needs no revocation of its own. Tokens issued earlier are 06.1 |
| 05.4 | [Information Disclosure] | A holder learns whether a handle is a live session of another user: posted on their own callback, it yields `invalid_grant` when live and someone else's, `interaction_required` otherwise | [Yes] | **Accepted.** A session swap must be refused as a grant error. A handle is 256 random bits, so none can be guessed, and a holder can already test one at `/flow/execute`. No change is proposed. Recorded as a residual |
| 05.5 | [Denial of Service] | A holder repeats exchanges without limit; each starts a flow and stores an authorization request | [Yes] | **Accepted.** The device secret is reusable until `exp` by design, and ThunderID ships no rate limiter. Each exchange leaves little: a dead session is refused in `checkPromptNone` before anything is stored, a refused or paused one clears its request (`clearAuthRequest`), and a paused execution expires with its flow. Operators rate-limit `/oauth2/token` per client. Recorded as a residual |
| 05.6 | [Elevation of Privilege] | A refresh token issued on an exchange keeps the user signed in to the exchanging application after the session expires | [Yes] | **Bounded.** Sign-out and every termination revoke its family (06.1). At the pinned commit expiry revokes nothing, so it lives to `oauth.refresh_token.validity_period` (86400 s by default). #6956, merged after the pin, refuses a refresh token that carries a session once that session ends or expires or its client leaves it (`liveSessionDeadline` in `backend/internal/oauth/oauth2/granthandlers/refresh_token.go`), and #7149, also merged after it, caps the access and refresh tokens of the code grant, the device secret exchange and a refresh at the session's absolute deadline. An access token already issued still runs past an idle expiry. #6919 stays open (tracking: #6919). Recorded as a residual |
| 05.7 | [Tampering] | Validation, the flow and issuance read different occurrences of a repeated `subject_token`, `subject_token_type`, `scope` or `resource` | [No] | `tokenHandler.HandleTokenRequest` parses the form once and reads each single-valued parameter with `r.FormValue` into the one request every step uses; `AuthorizeWithSSOSession` refuses more than one `resource` with `invalid_target` |
| 05.8 | [Tampering] | An exchange refused by the subject check has already run the flow on another user's session, recorded the client as its participant and slid its idle deadline | [Yes] | **Open.** The subject is compared after the flow, because only the flow resolves whose session it ran on. It needs the other user's handle already (03.1); no token is issued, but the session management API lists the client in that session. The subject should be compared before the participant is written (tracking: to file). Recorded as a residual |
| 05.9 | [Information Disclosure] | A server failure on the exchange returns internal detail | [No] | `handleDeviceSecretGrant` maps every server failure from `AuthorizeWithSSOSession` to `server_error` with a fixed description, and the token builders' failures go through `tokenBuildErrorResponse`, which also returns one; the cause is logged, not returned |
| 05.10 | [Information Disclosure] | A client sends the device secret in the URL query, the token endpoint accepts it, and it reaches proxy and load balancer logs | [Yes] | **Open.** `r.ParseForm` merges the query string into the form and nothing refuses it, while RFC 8693 section 2.1 puts parameters in the body. Pre-existing for every token endpoint parameter; ThunderID's own access log holds only the path. The endpoint should refuse query parameters (tracking: to file). Recorded as a residual |
| 05.11 | [Elevation of Privilege] | A suspended application keeps exchanging device secrets, or keeps running flows on a held handle | [No] with the default identity governance provider | Client authentication refuses a held client, public ones included (`IsClientHeld`, called in `backend/internal/oauth/oauth2/clientauth/clientauth.go`), and `refuseHeldApplication` refuses every flow step; both read a fresh runtime row. A deleted application falls under 07.5; what it collected is 06.6 |

#### 06: Ending the session and what that does to the device secret

**Description**

A device secret stops working when every session it carries has ended, since nothing else checks it. Three things end a session on main at the pinned commit:

- **Sign-out flow.** `sessionSignOutExecutor` calls `Terminate` with the handle selected for the authentication flow: one transaction revokes each participant's token family and deletes the session, its checkpoints and participants, then termination listeners are notified. With nothing to end, the flow still completes. An app-native client reaches it through `/flow/execute` with a `SIGNOUT` flow; a redirect-based client through RP-initiated `/oauth2/logout`, whose sign-out flow finds the session only through that browser's cookie.
- **System and administration flows.** `sessionRevocationExecutor` calls `TerminateBySubject` after the subject criterion is revoked, a pairing the flow validator requires (`companionExecutors`). The table lists which change runs which flow.
- **Expiry.** `resolver.Resolve` refuses the session; no hook runs, no token is revoked and no logout token is sent.

| Trigger | Flow | Editable | Sessions ended | Tokens revoked |
| --- | --- | --- | --- | --- |
| Credential update or removal | `system-entity-credential-update-pre` and `-post` | No | Every session of the subject | Subject criterion |
| User or agent deletion | `system-entity-delete-pre` | No | Every session of the subject | Subject criterion |
| User or agent suspension | Default User and Agent Suspend Flows | Yes | Every session of the subject, as bootstrapped | Subject criterion |
| Application deletion | `system-inbound-client-delete-pre` | No | That application's participation (`DetachApplication`); a session with no participant left | That application's families |
| Application suspension | Default Application Suspend Flow | Yes | None | The application's tokens |
| Secret rotation, unshare | `system-entity-secret-rotate-pre`, `system-entity-unshare-pre` | No | None; an unshare is rated in the User sharing threat model | Tokens only |

`/oauth2/revoke` does not reach a device secret: `RevokeToken` refuses it as not owned by the client, and `ValidateDeviceSecret` consults no deny list. At the pinned commit the session management API lists sessions only. #7138, merged after the pin, adds a fourth way to end a session, by its ID: a signed-in user ends their own (`DELETE /users/me/sessions`, `DELETE /users/me/sessions/{id}`), and an administrator holding `org:session:delete` or `system` ends one session or every session of a user (`DELETE /sessions/{id}`, `DELETE /sessions?userId=`); `GET /sessions?appId=` lists the sessions an application joined. Each revokes the participants' token families and deletes the session as a sign-out does (`terminateSessions` in `backend/internal/flow/session/service.go`), so a device secret no longer resolves it. #7131, also merged after the pin, adds the revoke to the Console's Sessions tabs.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user, app-native client, administrator, system flow | Sign-out executor, session revocation executor, `session.Service`, criteria revoker | `SESSION` and its rows; participant token families |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant I as Sign-out or system flow
  participant SS as session.Service
  participant R as Criteria revoker
  participant D as Session tables
  participant L as Termination listeners
  alt sign-out with a handle
    I->>SS: Terminate(handle, flowID)
    alt no session for the handle
      SS-->>I: nothing to end, sign-out still completes
    else session of another flow
      SS-->>I: error, server error to the caller
    else session found
      SS->>D: read participants
      SS->>R: revoke each participant's token family
      SS->>D: delete session, checkpoints, participants
      SS->>L: notify after commit
      SS-->>I: ended, clearedSessions
    end
  else subject revocation
    I->>R: revoke subject criterion
    I->>SS: TerminateBySubject(subject)
    SS->>D: delete every session of the subject
    SS->>L: notify per removed session
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Session ids and participant lists; the handle only as input |
| Communication medium | [M-NT], [M-IN], [M-DB] | Sign-out over the network; termination in process against the session tables |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | Flow Secret or attestation for an app-native sign-out; the browser's cookie for RP-initiated logout; administrator authorization for system flows | A device secret does not authenticate a sign-out (06.2) |
| Accessibility | [Public] for the sign-out routes, [Restricted] for administration | The system flows cannot be started through any API |
| Authorization and Access Control | Possession of the handle ends its session | No route ends a session by its `sid` at the pinned commit; the revoke routes of #7138, merged after the pin, do (06.2) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 06.1 | [Elevation of Privilege] | Tokens minted from a device secret, or by an app-native sign-in on the session, keep working after a termination ended the session | [Yes] | **Bounded.** Each grant carries the participant's token family (`ResolveBinding`), which `Terminate` and `DetachApplication` revoke; `TerminateBySubject` follows the subject criterion. The refresh grant, introspection, UserInfo and token exchange then refuse the token at once, ThunderID's gate within 60 s, and a resource server that validates locally only at expiry (3600 s by default). With `oauth.token_revocation.enabled` false the authorization server reads no deny list; with `server.security.token_revocation.enabled` false the gate reads none. Recorded as a residual |
| 06.2 | [Elevation of Privilege] | A user cannot end the session behind a native application's device secret, so it stays usable until it expires | [Yes] | **Bounded.** At the pinned commit no route ends it: `/oauth2/revoke` refuses a device secret and RP-initiated logout ends only the session the browser's cookie names, so it lasts until its absolute timeout (02.13) or a credential change, suspension or deletion (06.3). #7138, merged after the pin, lets the user end it with `DELETE /users/me/sessions/{id}` (`RevokeOwnSession` in `backend/internal/flow/session/service.go`) and an administrator with `DELETE /sessions/{id}` or the Console (#7131); the device secret then resolves nothing (05.3). The user's route needs a token a session issued, reaches only sessions with a participant under that sign-in's unit, and refuses a delegated token (tracking: #6235). Recorded as a residual |
| 06.3 | [Elevation of Privilege] | After a password change or the user's deletion, a device secret or a copied handle keeps signing the user in | [No] | The entity service runs built-in system flows, which cannot be edited, around a credential update and a deletion (`revokeAround` in `backend/internal/entity/systemflow.go`); their `sessionRevocationExecutor` calls `TerminateBySubject`, so each handle resolves to nothing (05.3). Suspension and lock are 02.5; tokens already issued are 06.1 |
| 06.4 | [Operational Risk] | A sign-out presents a handle under another authentication flow's identifier. The caller gets a server error and the session stays live | [Yes] | **Accepted.** `Terminate` treats a handle of another flow as an error on purpose: with per-flow selection it means tampering or a client bug. The named session is untouched, and reaching it needs a client that may start a sign-out flow. Recorded as a residual |
| 06.5 | [Elevation of Privilege] | A fresh sign-in into an existing session fails to save its checkpoint, so its grant is bound outside that session and a later sign-out leaves those tokens working | [Yes] | **Bounded.** The failure is logged and the sign-in completes (`sessionExecutor.Execute`); the grant gets a direct session with a new family when `session.tracking.enabled` is true (the default), or none. Its tokens end with a subject-wide revocation, an explicit `/oauth2/revoke`, or the refresh token's 86400 s, not with the SSO session. Recorded as a residual |
| 06.6 | [Elevation of Privilege] | An administrator deletes or suspends the malicious relying party of 03.3, and the device secrets and handles it collected keep signing users in at the other applications on the flow | [Yes] | **Open.** Deletion runs `DetachApplication`, which removes only that application's participation; suspension detaches nothing; and the device secret is not bound to its client (04.2). Contain by suspending the affected users or resetting their credentials, or, since #7138 merged after the pin, by ending each session the application joined (`GET /sessions?appId=` lists them while it still participates, `DELETE /sessions/{id}` ends one). Deleting or suspending an application should offer to end the sessions it joined (tracking: to file). Recorded as a residual |
| 06.7 | [Spoofing] | A user signs out of an application that signed in with a device secret. Its RP-initiated logout finds no cookie, ends no session, and still redirects as a completed sign-out, while the session, the device secret and the application's refresh token keep working | [Yes] | **Open.** `sessionSignOutExecutor` completes when there is nothing to end, and `/oauth2/logout` neither reads the hint's `sid` nor revokes the caller's tokens. The application is a session participant, so a termination that does happen revokes its tokens and sends it a logout token; expiry sends none. Until logout by `sid` exists it revokes its refresh token at `/oauth2/revoke` (tracking: #6235). Recorded as a residual |
| 06.8 | [Operational Risk] | A relying party has collected device secrets from many users, and no single action invalidates them all | [Yes] | **Open.** No route lists or revokes device secrets, and `device_sso` is a standard scope with no switch. Since #7138 merged after the pin, an administrator can end the sessions the application joined, which `GET /sessions?appId=` lists, one session or one user per call (`DELETE /sessions/{id}`, `DELETE /sessions?userId=`); no call ends them all. Other partial levers: shortening the `session` timeouts ends older sessions at their next use but revokes no token (05.6); removing token exchange from `oauth.allowed_grant_types` stops every exchange, app-native sign-in included, but not a decoded handle; replacing the signing key fails every self-issued JWT. A way to end every session of a flow is needed (tracking: to file). Recorded as a residual |

#### 07: Configuring timeouts, flows and applications for SSO

**Description**

Four kinds of setting decide what the mechanisms above can do:

- **Session timeouts.** The `session` server-config section sets `idleTimeoutSeconds` and `absoluteTimeoutSeconds` within the maximums in `deployment.yaml`. `PUT /server-config/session` needs `system` on the Data Plane and `system:serverconfig:update` on the Control Plane; a declarative document that sets the section locks it. Each write through the API attempts a `server_config.update` audit event.
- **Flow wiring.** The validator requires SSO-Check and Session nodes to be paired, but not where they sit among other steps.
- **Application settings.** The token-exchange and refresh token grants, the authentication flow (a client created without one gets the default), public or confidential, `acrValues`, and `attestation.devMode`.
- **Caches.** Inbound clients, OAuth profiles and flow definitions are cached per node; an update invalidates only the node that served it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator, administrator, flow designer | Server-config service, application service, flow management service, caches | Session timeouts, grants, authentication flows, node placement |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator or administrator
  participant API as Management API
  participant SVC as Config, application or flow service
  participant C as Node cache
  participant AU as Event bus
  O->>API: PUT /server-config/session, application or flow update
  alt lacks the permission
    API-->>O: 403
  else permitted
    API->>SVC: validate
    alt over a deployment limit or invalid wiring
      SVC-->>O: 400
    else valid
      SVC->>SVC: store
      SVC->>C: invalidate on this node only
      SVC->>AU: TryPublish server_config.update, application.update or flow.update
      SVC-->>O: 200
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Configuration, not credentials |
| Communication medium | [M-NT], [M-DB], [M-FS] | Management API; configuration store; `deployment.yaml` |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | Management API authentication | File edits need access to the deployment's files |
| Accessibility | [Restricted] | Permission-gated management routes |
| Authorization and Access Control | `system` or `system:serverconfig:update` for the section; application and flow management permissions | A DCR registrant sets its own client's grants |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 07.1 | [Elevation of Privilege] | An operator raises the absolute timeout toward its limit, so a stolen handle or device secret stays usable for months | [No]; the operator may raise it up to the deployment's maximum | `configHandler.Validate` in `backend/internal/flow/session/config.go` refuses a value over `session.max_absolute_timeout_seconds` (365 days by default), and `newTimeouts` cuts a stored one to it. The guidelines say to keep the defaults where device secrets are issued |
| 07.2 | [Repudiation] | A session timeout change is made without a record of who made it | [Yes] | **Accepted.** A write through the API attempts one `server_config.update` event with actor, section and outcome (`publishServerConfigEvent` in `backend/internal/serverconfig/service.go`); it is lost when the audit sink's queue is full or `audit.enabled` is false. A declarative document, or an edit to the limits in `deployment.yaml`, leaves no event (tracking: #5591). Recorded as a residual |
| 07.3 | [Process Risk] | An application update widens who can present handles or exchange device secrets: it changes the authentication flow, adds the token-exchange or refresh grant, makes the client public, lowers `acrValues`, or turns on dev mode | [No]; the administrator's decision | Which applications share a flow, and with what grants, is the administrator's to decide. The service attempts an `application.update` audit event for each update that reaches it (`publishApplicationEvent` in `backend/internal/application/service.go`), without old and new values, a gap the application area owns. The guidelines say to review these fields on each change |
| 07.4 | [Elevation of Privilege] | A designer places a Session node before a later factor and routes the SSO path around it, so a session saved after the first factor skips the second on reuse | [No]; the flow designer's node order | A loaded checkpoint continues from its Session node, so the nodes after it run again on reuse. The validator checks that SSO-Check and Session nodes are paired (`validateSSOCheckExecutor`, `validateSessionExecutor`); where they sit is flow authoring. The guidelines say to place the Session node after the last factor it covers |
| 07.5 | [Operational Risk] | After an administrator removes the token-exchange grant from an application or moves it to another flow, other nodes keep honouring the old configuration | [Yes] | **Bounded.** Multi-node deployments with caching on keep the old entry for up to the 3600 s TTL; the Helm chart sets `cache.disabled: true`, which removes the window. Operators who rely on removing a grant disable caching or wait out the TTL. Recorded as a residual |
| 07.6 | [Elevation of Privilege] | A mobile client with attestation dev mode on lets anyone start its flows without attestation and present a stolen handle | [No]; the administrator's per-application setting, which ships off | `resolveFlowInitiationMode` (`backend/internal/flow/flowexec/service.go`) skips attestation only when an administrator set `attestation.devMode`. A handle already works at any redirect-based client on the flow with no credential (01.2), so dev mode reaches nothing new. The guidelines say to leave it off outside development |
| 07.7 | [Security Risk] | An embedded host without a session service silently issues device secrets or reuses sessions without the liveness checks | [No] | With no session service the code grant returns no device secret (the `h.ssoSession` guard in `backend/internal/oauth/oauth2/granthandlers/authorization_code.go`) and `resolveSSOSession` resolves nothing, so the feature is off, not unchecked. #6055 would change this row if it merges |

## Security Review Checklist

A review aid that complements the threat model. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/). `[No]` means this review has not established the complete requirement; it is not evidence that the repository or a deployment lacks the practice.

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Partial] | The callback caps its body at 1 MiB and keeps at most ten entries of at most 128 characters; the device secret is validated for type, signature, issuer, audience, time and entries. `/flow/execute` has no body, entry or field limit (01.6), the token endpoint reads parameters from the query string (05.10), and posted sessions are kept unverified by design, with the subject check at the exchange as the control (03.1) |
| 2 | Are rate limits in place where necessary? | [No] | ThunderID does not rate-limit its endpoints. Structural bounds only: ten stored sessions per grant, a session refused before any storage when not live, the device secret's `exp`. Operators apply the [production guidelines](https://thunderid.dev/docs/deployment/production-guidelines/#configure-rate-limiting) (01.6, 05.5) |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Exchange needs the token-exchange grant and works only on the client's own authentication flow, as the device secret's subject. `device_sso` is open to every client (03.3), and neither handles nor device secrets are bound to the client that received them (01.2, 04.2), all accepted |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Partial] | The server enforces selection by flow identifier, liveness, the subject check and the type checks, and does not trust the Gate's posting of sessions (03.1). Only a client can notice a planted session (01.5), and no consent step covers `device_sso` (03.4). The Console has no device secret setting |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | The OAuth packages use their own session type and add no flow imports (#6227); the device secret's `typ` keeps it from being taken as another token (04.5). By design a handle reaches every application on its flow, which is the blast radius of one theft (01.2, 03.3) |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and introduces no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Partial] | RFC 8693 token exchange with the registered JWT token type; OIDC Core section 3.1.2.1 `prompt` and `max_age` on reuse (02.3), but not `acr_values` (02.12). Deviations from Native SSO draft 07: the device secret is a JWT carrying the session handles, not an opaque value (04.1); it is presented alone as `subject_token`, not as `actor_token` beside an ID token; and it is not bound to a device. For a public client it is neither sender-constrained nor rotated (RFC 9700 section 2.2.2, 04.2), and code replay does not reach it (RFC 6749 section 4.1.2, 04.8). The handle loses `HttpOnly` in bodies (01.1), is not renewed on re-authentication (02.10), and its idle timeout follows application activity (NIST SP 800-63B-4 section 5.2, 02.13) |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature introduces no secret material into the tree. Handles are generated at runtime and signing keys stay with the JOSE layer |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | The implementation PRs are merged and were reviewed: #6182, #6227, #6245, #6884, #7072. Review threads on #6884 about repeating the cookie handle and a per-application `device_sso` allowance were closed by keeping the design (01.1, 03.3). Pending: #4910, #6235, #6777, and the rows marked Open in the residuals. #6956, #7083, #7138, #7131 and #7149 merged after the pin; the rows they change say so |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Go dependency changes are reviewed on pull requests that touch `go.mod`, and npm advisories have a remediation workflow; there is no continuous scan of the full dependency set. The feature adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. Integration tests cover the paths instead: `tests/integration/oauth/sso/session_data_test.go`, `device_secret_test.go`, `token_exchange_device_secret_test.go`, `sso_reuse_test.go` and `session_termination_test.go` |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Audit events go on the event bus; its audit sink ships on (`audit.enabled`), writes to stdout and drops events when its 1024-event queue is full. A `token.issue` event is attempted for each token request that reaches an outcome, with client, user and `grant_type`; `server_config.update` for timeout changes made through the API (07.2); `application.update` and `flow.update` for wiring. Not audited: session establishment, reuse and termination, and which session an exchange ran on (02.9). Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | `server_config.update` carries the section, not the values, because a section may hold secrets; `application.update` carries no difference (07.3) |
| 15 | Are data in transit and at rest encrypted? | [Partial] | All transports use the deployment's TLS. The device secret is signed, not encrypted (04.1). Handles are stored unhashed in `SESSION` and in authorization code records; paused flow contexts are encrypted. At-rest encryption of the databases is the operator's |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [No] | Session handles are credentials and are stored in the runtime databases, not in a secret store. The device secret's signing keys are held by the existing JOSE layer |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | No handle, device secret or `sessionData` body is logged; a failed device secret validation logs the validation error at debug, which names no token |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | The SSO guide says a handle is a credential that `HttpOnly` does not protect in a body and that is not bound to the application that received it; `api/oauth2.yaml` tells clients to keep the device secret as a credential. Not yet in the product docs: the guidance in *Production Deployment Guidelines* below |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Owned by the deployer. The blast radius is sign-in convenience: when the session store cannot be read, a sign-in that presents a handle fails (02.11) and an exchange answers `interaction_required`; a sign-in that presents none completes without SSO |

Resilience details for this area:

- High availability: sessions live in the runtime database, shared by every node; the per-node caches of applications and flows are the only node-local state (07.5).
- Disaster recovery: restoring an older copy of the runtime database revives sessions that had been signed out, so a restore should be followed by a subject-wide termination where that matters.
- Backups and retention: backups hold live handles in session rows and authorization code records; the device secret is never stored server side.
- Health checks: none specific. A rise in `interaction_required` on token exchange signals sessions ending under device secrets.
- Upgrades: no schema change comes with this feature. Do not let v1.1.x and later nodes serve one deployment together, and do not roll back to v1.1.x while device secrets are still valid: v1.1.1's token exchange accepts any self-issued type but an ID-JAG or a refresh token as a subject token, so it would take a device secret as an ordinary one. Replace the signing key when rolling back. Waiting out the absolute timeout does not clear them while the newer build serves: any client may ask for `device_sso`, and no setting turns issuance off.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11. The feature adds no dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | The feature uses no component that is past its end of life |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The production guidelines cover rate limiting; the guidance in *Production Deployment Guidelines* below is not yet in the product docs (checklist item 18) |

### Privacy considerations

The feature processes one personal identifier, the user's entity ID carried as the device secret's `sub`, and identifiers that are personal by association: the session handle, the session id, and the list of applications that joined a session.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | The purpose is to sign the user in to their applications without asking again, which is the user's own sign-in; the controller is the deployer. The user is not told that an application received a device secret (03.4), and an internal identifier is shared with every application that holds one (04.4) |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Partial] | The device secret carries only `sub`, the session handles and flow identifiers, and standard JWT claims. `sub` is the entity ID shared across applications, not each application's subject (04.4) |
| 3 | Is personal data stored securely? | [Partial] | Nothing new is stored beyond the posted entries in the code record, deleted on redemption or expiry, and the handle in a paused flow context, encrypted; handles are unhashed in `SESSION` |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer. No consent prompt names `device_sso` (03.4), so a deployer that wants users told must say so in its own notice |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | A device secret goes only to the client that asked for it, but any client may ask (03.3) |
| 6 | Are data retention requirements considered? | [Yes] | Posted entries live at most 600 s with their code; the device secret is never stored and lasts at most the absolute timeout (24 h by default); session rows follow the session area's cleanup |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Partial] | Deleting the user ends every session (06.3). A device secret already held by a client cannot be recalled, but resolves to nothing once its sessions end |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Production Deployment Guidelines

The general guidance is in the [Production Deployment Guidelines](../../docs/content/deployment/production-guidelines.mdx). For app-native SSO:

- Give applications that must not share a session their own authentication flow, and keep SSO-Check and Session nodes off any flow that untrusted clients default to. Rows 01.2, 03.3, 03.5, 04.2.
- Give applications with different assurance needs separate authentication flows until #4910 is fixed (row 02.12). An app-native start applies no `acr_values`, so build an app-native client's flow to offer only steps that meet the class it needs (row 02.4).
- Place the Session node after the last factor it should cover. Row 07.4.
- Enforce CSP on the Gate; the `csp` section ships report-only, which blocks nothing. Rows 01.1, 01.5.
- List in the `cors` section only origins you would trust with the session. Row 01.1.
- Rate-limit and cap bodies at ingress for `/flow/execute`, `/oauth2/auth/callback` and `/oauth2/token`. ThunderID caps the callback body at 1 MiB and the token form at Go's 10 MB default; `/flow/execute` has no cap. Rows 01.6, 02.8, 05.5.
- Treat the absolute session timeout as the limit on a stolen handle or device secret, and keep it at or near the default where device secrets are issued. The idle timeout slides on every reuse and refresh. Rows 02.13, 05.6, 06.2, 07.1.
- Keep both token revocation switches on. Resource servers that need a sign-out to take effect at once introspect; otherwise keep access tokens short. Row 06.1.
- Keep the default identity governance provider where suspension and lock must stop SSO reuse. Rows 02.5, 05.11.
- Leave each application's attestation dev mode off outside development. Row 07.6.
- Review the authentication flow, grants, public or confidential setting, `acrValues` and dev mode on every change to an application that issues or accepts device secrets. Row 07.3.
- Protect the runtime databases and their backups as credential stores (see *Out-of-scope interactions and risks*).
- Contain a stolen device secret, or the device secrets a compromised application collected, by suspending the affected users or resetting their credentials, or, on a build that has #7138 (merged after the pin), by revoking the affected sessions through `DELETE /sessions/{id}`, `DELETE /sessions?userId=` or the Console; no sign-out, token revocation or application deletion reaches them. Rows 04.8, 06.2, 06.6, 06.8.
- Applications that sign in with a device secret revoke their refresh token at `/oauth2/revoke` when the user signs out. Row 06.7.
- Run multi-node deployments with caching off, or wait out the cache TTL after removing a grant. Row 07.5.
- Watch `token.issue` events with `grant_type` token-exchange; they are the only trace of device secret exchanges. Rows 02.9, 07.2.
- Send token endpoint parameters in the request body. Row 05.10.

Defaults to review before production:

| Setting | Default |
| --- | --- |
| `session` section, `idleTimeoutSeconds` | 7200 (2 h) |
| `session` section, `absoluteTimeoutSeconds` | 86400 (24 h) |
| `session.max_idle_timeout_seconds` | 2592000 (30 days) |
| `session.max_absolute_timeout_seconds` | 31536000 (365 days) |
| `session.activity_refresh_interval_seconds` | 60 |
| `session.tracking.enabled` | `true` |
| `oauth.token_revocation.enabled` | `true` |
| `server.security.token_revocation.enabled` and `sync_interval_seconds` | `true`, 60 |
| `jwt.validity_period` (access token lifetime) | 3600 |
| `oauth.refresh_token.validity_period` | 86400 |
| `oauth.authorization_code.validity_period` | 600 |
| `oauth.revocation.token_family.on_code_replay` | `true` |
| `oauth.allowed_grant_types` | Includes token exchange |
| `oauth.cimd.enabled` | `true` |
| `oauth.dcr.insecure` | `false` |
| `identity_governance_provider.type` | `default` |
| `csp` section | Report-only |
| `cors` section | No origin listed |
| `cache.disabled` and `cache.ttl` | `false`, 3600; the Helm chart sets `cache.disabled: true` |
| `audit.enabled` | `true` |
| `observability.enabled` | `false` |
| `flow` section, authentication flow expiry | 3600, as bootstrapped |
| An application's `attestation.devMode` | `false` |

## Residual risks (open items)

Every threat marked Materializable `[Yes]` appears here once, with the disposition its row gives. Bounded means a control in this feature limits the risk; Accepted means the risk is a deliberate trade-off; Deferred means a fix is planned under the issue named. Open marks a gap that is not fixed yet; each is to be fixed, or tracked under an issue, before this model merges.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Handle readable in flow responses | Scripts on the Gate page and on CORS-listed origins read handles from `/flow/execute` bodies, and can plant one (01.1, 01.5) | Accepted; chosen in #6145 and kept in the review of #6884 | Enforce CSP on `/gate/` and list only trusted CORS origins. A Gate backend that holds the cookie restores `HttpOnly` (tracking: #5698) |
| Handles and device secrets are bearer credentials | Any application on the flow honours a handle; a leaked device secret is exchanged by any token-exchange client on the flow, or decoded for its handle; its `sub` is the same for every application (01.2, 04.1, 04.2, 04.4) | Accepted; chosen in #6145 and stated on #6227 | Separate authentication flows for applications that must not share a session. An encrypted or opaque device secret, and one bound to its client, are not built. Pairwise subjects are tracked in #5114 |
| Any client can obtain the session through `device_sso` | A relying party on a shared flow gets the user's session, silently when the browser holds one (03.3) | Accepted; kept in the review of #6884 | Separate authentication flows for relying parties that do not trust each other; revisiting the decision means a per-application allowance |
| Users are not told about `device_sso` | No consent names it, and the user cannot decline it alone (03.4) | Open | Name `device_sso` at consent and let the user decline it (tracking: to file) |
| Public endpoints lack request caps, `no-store` and a body-only rule | No body, entry or field limit on `/flow/execute`; no `Cache-Control` on responses holding handles or codes; token parameters accepted in the query string (01.6, 01.7, 05.10) | Open | Apply the callback's limits and `no-store`, and refuse query parameters on the token endpoint (tracking: to file, one issue each for the JSON body cap, `no-store` and query parameters) |
| Assurance class not applied on reuse | A reuse is checked against the establishing request's `acr_values` (02.12) | Open | Keep the requested classes out of the replayed snapshot, with a two-application test (tracking: #4910) |
| Client assurance class not applied on app-native starts | An app-native start sets no requested classes, so the client's `acrValues` are not compared with the completed class (02.4) | Accepted; app-native starts apply no `acr_values` | Give applications with different assurance needs separate authentication flows |
| Participant recorded without re-checking the subject | A refused exchange leaves a participant in another user's session (05.8). At the pinned commit a participant written after a concurrent sign-out also held a family no termination revokes (02.8), which #7221, merged after the pin, closes | Open | Compare the subject before the participant write (tracking: to file) |
| Session and device secret use is not audited | Reuse, joins, termination and device secret use leave no event, and timeout changes outside the API leave none either (02.9, 07.2) | Accepted; not yet implemented | Session lifecycle events (tracking: #5205) and the product-wide audit work (tracking: #5591) |
| Handle not renewed on re-authentication | A handle stolen before a step-up stays valid after it (02.10) | Accepted; #6884's behaviour | No change proposed here; replacing the handle is #6777, which stays open upstream |
| Only the absolute timeout bounds a reuse | Timed exchanges and refreshes keep the idle timeout from firing, and a reuse releases attributes as saved (02.13, 02.14) | Accepted; a refresh counts as activity by #6217, and a reuse replays the saved state by design | Size the absolute timeout as the limit on a session |
| Tokens can outlive their session | Revocation does not reach locally validated access tokens or a deployment with it switched off, and a failed save binds a grant outside the session. At the pinned commit expiry revokes nothing; since #6956 and #7149, merged after the pin, a refresh token is refused once its session ends or expires and access and refresh tokens are capped at the session's absolute deadline, so an access token already issued is what outlives an idle expiry (05.6, 06.1, 06.5) | Bounded | Keep both revocation switches on; introspect or keep access tokens short; decide how tokens end on expiry (tracking: #6919) |
| Exchanges are unlimited and tell a live handle from a dead one | A reusable device secret with no rate limiter, and `invalid_grant` versus `interaction_required` (05.4, 05.5) | Accepted; rate limiting is the deployment's, and a handle cannot be guessed | Rate-limit `/oauth2/token` per client |
| Sessions behind a device secret outlive logout, code replay and application removal | A device secret application's own logout ends nothing, code replay and deleting or suspending the application leave the sessions working, and no single action ends them all; the session revoke API (#7138, merged after the pin) ends them one session or one user at a time (04.8, 06.6, 06.7, 06.8) | Open | Logout by validated `sid` (tracking: #6235). End the code's sessions on code replay and on deleting or suspending an application, and add a way to end every session of a flow (tracking: to file) |
| Ending the session behind a device secret | The pinned commit has no route that ends it without the browser cookie. The revoke routes of #7138, merged after the pin, end it, but the user's own route needs a token a session issued and reaches only sessions with a participant under that sign-in's unit (06.2) | Bounded; the session revoke API (#7138) and the Console revoke (#7131) merged after the pin | Revoke the session through the API or the Console; treat the absolute timeout as the limit where they are not used |
| Sign-out with a mismatched handle | A server error for a handle under another flow's identifier (06.4) | Accepted; an error by design | No change proposed |
| Per-node caches | A removed grant or a flow change reaches other nodes after the cache TTL (07.5) | Bounded | Disable caching in multi-node deployments, as the Helm chart does |

## Appendix

- References:
  - [OpenID Connect Native SSO for Mobile Apps 1.0, draft 07](https://openid.net/specs/openid-connect-native-sso-1_0-07.html), the profile this design departs from.
  - [RFC 8693: OAuth 2.0 Token Exchange](https://datatracker.ietf.org/doc/html/rfc8693), section 2.1 request parameters and section 3 token type identifiers.
  - [RFC 6749: The OAuth 2.0 Authorization Framework](https://datatracker.ietf.org/doc/html/rfc6749), section 4.1.2 on authorization code reuse.
  - [RFC 9700: Best Current Practice for OAuth 2.0 Security](https://datatracker.ietf.org/doc/html/rfc9700), section 2.2.2 on refresh tokens for public clients.
  - [RFC 9110: HTTP Semantics](https://datatracker.ietf.org/doc/html/rfc9110), section 9.3.3 on caching responses to POST.
  - [RFC 7009: OAuth 2.0 Token Revocation](https://datatracker.ietf.org/doc/html/rfc7009).
  - [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html), section 3.1.2.1 `prompt`, `max_age` and `acr_values`.
  - [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html), section 5.2 on session timeouts and reauthentication, and [NIST SP 800-63C-4](https://pages.nist.gov/800-63-4/sp800-63c.html), section 3.4.1.1 on pairwise identifiers.
  - [OWASP Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html), on `HttpOnly` and renewing the session identifier after a privilege change.
  - [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Design and issues: design discussion [#6145](https://github.com/thunder-id/thunderid/discussions/6145), feature issue [#6144](https://github.com/thunder-id/thunderid/issues/6144), App-native SSO [#3402](https://github.com/thunder-id/thunderid/issues/3402); the open reuse bug [#4910](https://github.com/thunder-id/thunderid/issues/4910); the open issue for session lifecycle events [#5205](https://github.com/thunder-id/thunderid/issues/5205); merged after the pin, #6956 (a refresh token refused once its session ends), #7083 (sign-out revokes every participant it deletes), #7138 (session revoke API), #7131 (Console revoke) and #7149 (tokens capped at the session's absolute deadline); open PR #6055 (embedded Native SSO).
- Specifications: [sso-session-management/spec.md](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sso-session-management/spec.md).
- Implementation: #6182 (`sessionData` on `/flow/execute`), #6227 (device secret and its exchange), #6245 (Gate SDK posting sessions), #6884 (reused sessions returned, device secret lifetime), #7072 (token family on every login grant).
- API: `api/flow-execution.yaml` (`sessionData`, `clearedSessions`, `FES-1021`), `api/oauth2.yaml` (callback `sessionData`, `device_secret`, the device secret exchange).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial threat model. |
| 0.2 | 2026-12-10 | 02.8 is closed on main by #7221, merged after the pin. |
