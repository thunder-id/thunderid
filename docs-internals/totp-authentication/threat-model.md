# TOTP Authentication Threat Model

This model covers authenticator app codes (TOTP, RFC 6238) as a sign-in factor in ThunderID: enrollment and verification inside sign-in flows, the Self APIs under `/users/me/totp`, the Direct API `POST /auth/totp/verify`, administrator removal, and the storage of the TOTP secret.

## Overview

TOTP adds a possession factor that works with any standard authenticator app. A user holds one TOTP secret, shared by every application, and proves possession by entering the six-digit code the app derives from that secret and the current time. The entry points are the flow engine (Redirect-Based through Gate, App-Native through the SDKs), the Self APIs, which act on the user in the access token, and the Direct API, which verifies only, is off by default (`direct_api.enabled`), and is gated by the Direct Auth Secret.

The security-relevant property is that the TOTP secret is a shared symmetric secret, not a hash. ThunderID must be able to read it to compute codes, so it is encrypted at rest instead of hashed, and anyone who obtains it can generate valid codes indefinitely. Most of what follows protects that secret: it is shown only while it is being enrolled, to the user enrolling it, and never returned after enrollment. Enrollment needs the first factor in a sign-in flow, or a recent sign-in through the Self APIs; removal needs a recent sign-in through the Self APIs, or an administrator. The rest bounds what a stolen code or a guessing attacker can do: replay prevention, the accepted time window, and the per-method lockout.

Cross-cutting concerns covered elsewhere: token issuance and the `auth_time` claim (the OAuth 2.0 Authorization and Core Grants model); the lockout engine, its thresholds and lock notification (the Account Lock and Suspension model); key custody for the server encryption key (the production guidelines). Flow execution has no companion model yet; the flow engine is a trust input here. These are referenced as trust inputs.

## Scope

This model covers:

- Enrollment during sign-in: the `TOTPAuthExecutor` `challenge` mode generating a secret for a user who has none and showing it as a QR code and manual key, and the `register` mode confirming it with the first code.
- Self API enrollment: `POST /users/me/totp/register/start` and `POST /users/me/totp/register/finish`.
- Verification during sign-in through the `TOTPAuthExecutor`, in Redirect-Based and App-Native flows.
- Verification through the Direct API, `POST /auth/totp/verify`.
- Reading enrollment status: `GET /users/me/totp`, and the enrollment field on user API responses.
- Self-service removal: `DELETE /users/me/totp`.
- Administrator removal through an `ADMINISTRATION` flow and the `TOTPAuthExecutor` `remove` mode.
- Storage and use of the secret: encryption, the pending secret during enrollment, and the last used time step.

Implementation status: enrollment and verification during sign-in (01, 03) and the storage of the secret (08) are implemented. The Self APIs and self-service removal (02, 06, and `GET /users/me/totp` in 05) are implemented but not yet merged. The Direct API (04), the enrollment field on user API responses (05), administrator removal (07), and the enrollment and removal emails are designed but not yet implemented. In an interaction that is not yet merged, a `[No]` names a control the design requires, not one in the code today.

Out of scope (see the referenced companion models or the owning area):

- Issuance of access tokens and the `auth_time` claim the recent sign-in check reads. Owned by the OAuth 2.0 Authorization and Core Grants model.
- The first factor (password, passkey, or another method) that precedes the TOTP step. Owned by each authentication method.
- The lockout engine, lock durations, and the lock email. Owned by the Account Lock and Suspension model. TOTP registers a `totp` method, lockable and held at the recovery plane as a password is, since codes come from a long-lived secret; the engine's logic is unchanged.
- Session and token revocation, including the revocation cache's propagation delay, when an administrator or the user ends sessions after a removal. Removal itself revokes nothing. Owned by the session and token revocation areas.
- Custody, backup, and replacement of the server encryption key (`crypto.encryption.key`). Owned by the operator, as the production guidelines describe.
- Account recovery when a user loses both the device and access to an administrator.
- Declarative users. Their credentials come from operator-controlled resource files, and TOTP enrollment and removal do not apply to them. A resource file that declares a `totp` credential is refused when the server loads it.
- Agents. The flows, Self APIs and UIs this model covers serve users. The TOTP service takes any entity and does not check its category, so an agent flow that places a TOTP step after a first factor is outside this model. Nothing refuses an agent; the exclusion rests on agents not reaching the user-facing flows, Self APIs and UIs above. If an agent can reach a sign-in flow that holds the TOTP step, this exclusion needs another look.
- Direct writes to the `config`, `entity`, `runtime_transient` or `runtime_persistent` datasource by a holder of write access to any one of them. The model assumes no party outside ThunderID can write any of them, including when a deployment gives each its own credentials or database:
  - `config`: the holder can rewrite a sign-in flow, or change which flow an application uses, when either is stored in the database rather than a declarative resource, and so take the TOTP step out of it without the permission to manage flows. A flow author reaches the same outcome with that permission (Flow author; 03.7, 03.10, 06.2).
  - `entity`: the holder can set a password or remove the TOTP credential, so writing a TOTP credential directly gives them nothing more. The stored ciphertext is not bound to the entity or credential type of the row it sits in.
  - `runtime_transient`: the holder can write a flow context, which carries the authenticated user and the step the flow resumes from, and so complete a sign-in as another user without any factor. The stored flow context is a trust input of this model (01.3).
  - `runtime_persistent`: the holder can reset the user's last used time step, so a code they already hold is accepted once more while it is still valid (03.2).

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    U[User's browser or app]
    PH[User's phone<br/>authenticator app]
    DAC[Direct API client<br/>holds the Direct Auth Secret]
    ADM[Administrator in the Console]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    FX[Flow execution endpoint]
    SELF[Self APIs<br/>/users/me/totp]
    ATOM[Direct API<br/>/auth/totp/verify]
    FE[Flow engine]
    TX[TOTPAuthExecutor]
    AP[Authn provider manager<br/>and default provider]
    TS[TOTP authn service]
    IG[Identity governance]
    US[User service]
    ES[Entity service]
    KM[Runtime crypto provider]
    EC[(ENTITY.SYSTEM_CREDENTIALS)]
    RD[(ENTITY_RUNTIME_DATA)]
    RT[(RUNTIME_STORE)]
  end
  U -->|HTTPS: flow execution| FX
  U -->|HTTPS: user access token| SELF
  DAC -->|HTTPS: Direct-Auth-Secret, assertion| ATOM
  ADM -->|HTTPS: administration flow| FX
  PH -.->|code, typed by the user| U
  FX --> FE --> TX --> AP
  SELF -->|enroll| AP
  ATOM --> AP
  AP --> TS
  AP --> IG
  SELF -->|remove| US
  TX -->|remove| US
  US --> ES
  TS --> ES --> EC
  TS --> RD
  TS --> RT
  TS --> KM
```

The trust boundary sits at the deployment edge. Three things cross it inward: a six-digit code typed by the user, the user's access token on the Self APIs, and the Direct Auth Secret with a first-factor assertion on the Direct API. One thing crosses it outward, and only during enrollment: the secret, as an `otpauth` URI and manual key. The user's phone is outside the boundary and never talks to ThunderID; the only link between them is the user reading a code from it.

### Design baseline

| Area | Design position |
| --- | --- |
| Meaning of TOTP | Proof of possession of the enrolled authenticator app at sign-in. It is a second factor only: the TOTP step fails unless an earlier step in the same flow authenticated the user, and the Direct API requires the first-factor assertion. |
| One secret per user | One TOTP secret per user, shared by every application. A code accepted at one application cannot be accepted again at another. |
| Secret custody | The secret is encrypted with the server encryption key (AES-GCM) and stored as the system-managed `totp` credential in `ENTITY.SYSTEM_CREDENTIALS`. It leaves ThunderID only while it is being enrolled, to the user enrolling it, and no API, export, declarative resource, or log returns it after enrollment. |
| Code parameters | HMAC-SHA1, 6 digits, 30 seconds, not configurable. A code is accepted for the current and the previous time step (RFC 6238 section 5.2). The algorithm, digits, and period are stored with each secret as a record only; verification always uses the fixed values. |
| Replay | Always on. A code is accepted only for a time step later than the last accepted one, and never with the same value as the last accepted code, written with a compare-and-set on the last accepted time step. |
| Guessing | Wrong codes count toward the `totp` method lockout, through flows and the Direct API alike. Wrong enrollment codes are limited per enrollment session (`totp.enrollment.max_attempts`). ThunderID adds no request rate limiter. |
| Who may change the credential | Enrollment: the flow engine after the first factor, or the user through the Self APIs with a recent sign-in. Removal: the user through the Self APIs with a recent sign-in, or an administrator through an `ADMINISTRATION` flow. The Direct API never changes it, and `update-credentials` keeps rejecting system-managed types. |
| Recent sign-in | `register/start` and `DELETE /users/me/totp` require the access token's `auth_time` within `user.self_service.max_authentication_age_seconds` (180 by default), with any factor, and answer `401` with `AUTH-4011` and an RFC 9470 challenge otherwise. Removal asks for no current code, so a user who lost the device can remove it. |
| Removal | Goes through the user service's `RemoveUserSystemCredential`, which calls the entity service's `RemoveSystemCredential`. It signs no one out: the user's sessions and tokens keep working, and ending them is a separate action (`DELETE /users/me/sessions`, or `DELETE /sessions?userId=` for an administrator). The user enrolls a new app at their next sign-in. |
| Notice | Designed, not yet implemented. Until it is, the rows that cite the email (01.1, 02.1, 06.1, 06.2, 06.3, 07.4) have no notice to rely on, and in each of them the actor already holds the first factor. After an enrollment and after a removal, the user is emailed that an authenticator app was added to or removed from their account. Best effort: it is skipped when the user has no email address or no default email sender is configured, and a failed send does not fail the enrollment or removal. It carries no secret, code, or URI. |
| Audit | Enrollment publishes the existing `user.credential.enroll` event, as passkey enrollment does, and removal publishes `user.credential.invalidate`. Audit events are written as JSON lines to the stdout audit log, which is enabled by default (`audit.enabled`) and independent of observability. With `audit.enabled` set to false these events are not written, so the repudiation rows (01.7, 06.4, 07.3) hold only while the audit log is enabled and collected. |

### Components

| Component | Task |
| --- | --- |
| Flow execution endpoint | Runs sign-in and administration flows. Public for `AUTHENTICATION` flows; an `ADMINISTRATION` flow starts with a permission check |
| `TOTPAuthExecutor` | Flow step with four modes. `challenge` decides which way the sign-in goes and checks no code, so it does not count as a factor: it completes for a user who has an app, and for one who has none starts an enrollment and shows its QR code. `verify` checks a code. `register` finishes the enrollment with its first code. `remove` removes the secret in the administrator flow, for the user the `subject` input names. The sign-in modes fail unless an earlier step in the same flow authenticated the user |
| TOTP authn service | Generates secrets, builds the `otpauth` URI, checks codes for the current and previous time step, records the last used time step with a compare-and-set, and encrypts and decrypts the secret |
| Self APIs | `GET`, `register/start`, `register/finish`, and `DELETE` under `/users/me/totp`. Act only on the user in the access token, refuse delegated tokens, and run the recent sign-in check on `register/start` and `DELETE` |
| Direct API | `POST /auth/totp/verify`. Behind the Direct Auth Secret guard, which compares the `Direct-Auth-Secret` header in constant time. Requires a first-factor assertion and returns an updated assertion |
| Authn provider manager and default provider | Every TOTP enrollment and verification, from flows, the Self APIs, and the Direct API, goes through the manager, which routes the `totp` credential to the default provider. The default provider calls the TOTP authn service and identity governance with the result. The manager publishes `user.credential.enroll` after the provider stores an enrollment (`publishEnrollment`), as for passkeys |
| Identity governance | Admits a correct code (refused when the `totp` method or the account is locked) and records a wrong one as a failure of the `totp` method. The `totp` method is lockable and stays held at the recovery plane, as a password does |
| Entity service | Writes the encrypted credential to `ENTITY.SYSTEM_CREDENTIALS` with a conditional write under the entity lock, only when no `totp` credential exists, in stored form so it is not hashed. `RemoveSystemCredential` removes it under the same lock and stamps the system credential removal marker (`systemCredentialRemovedAt`), which the conditional write checks so an enrollment started before a removal cannot store a secret after it. It runs no revocation system flows and leaves the credential update marker, which the refresh grant checks, unchanged. |
| Runtime crypto provider | AES-GCM encryption and decryption with the server encryption key, for the secret and for the pending secret during enrollment |
| Gate and SDK components | `QR_CODE` renders the `otpauth` URI client-side; `COPYABLE_TEXT` shows the manual key; the code is entered in an `OTP_INPUT`, which the flow engine treats as sensitive |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Enrolls an authenticator app, signs in with codes, and removes the app | Their own access token for the Self APIs |
| Application (Redirect-Based or App-Native) | Runs sign-in flows that include the TOTP step | Its registered flows |
| Direct API client | A server-side application that authenticates users through the Direct API | Holds the Direct Auth Secret |
| Administrator | Views enrollment status and removes a user's authenticator app from the Console | The existing user read permission to view status; `system:user:update` or `org:user:update` to remove |
| Flow author | Builds and edits sign-in flows in the Console or through the flow management API, and so decides whether an application's sign-in flow contains the TOTP step and how it is wired (03.7, 03.10, 06.2) | Permission to manage flows |
| Holder of database write access | Can write the `config`, `entity`, `runtime_transient` or `runtime_persistent` datasource directly. Out of scope (see Scope); a database dump or backup is covered by 08.1 | Outside ThunderID's controls |
| Operator | Deploys ThunderID and owns the encryption key, server clock, lockout settings, TOTP enrollment limits (`totp.enrollment`), audit log collection, and `user.self_service.max_authentication_age_seconds` | Deployment configuration |
| Attacker with the user's password | Knows or has phished the first factor | None |
| Attacker with a stolen access token | Holds a valid, non-delegated access token for the user | Whatever the token's scopes grant |
| Attacker observing codes | Sees or relays a code the user typed, for example through a phishing page | None |

#### Entitlement matrix

| Actor | Enroll | Verify a code | Read enrollment status | Remove own app | Remove another user's app |
| --- | --- | --- | --- | --- | --- |
| End user | [Yes], at sign-in when none is enrolled, or through the Self APIs with a recent sign-in | [Yes] | [Yes], their own | [Yes], with a recent sign-in | [No] |
| Application | [Yes], through its sign-in flow | [Yes], through its sign-in flow | [No] | [No] | [No] |
| Direct API client | [No] | [Yes], with a first-factor assertion | [No] | [No] | [No] |
| Administrator | [No] | [No] | [Yes], in the Console | [No] | [Yes], with `system:user:update` or `org:user:update` |
| Operator | [No] | [No] | [No] | [No] | [No] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Authenticator app on the user's phone | Stores the secret and shows codes. Outside ThunderID's control: the app may back the secret up to a cloud account, and only SHA-1, 6 digits, and 30 seconds work reliably across apps, which is why those parameters are fixed |
| Server encryption key | `crypto.encryption.key`, a single symmetric key read from a file. The production guidelines require a unique key per deployment, persisted outside the workload and backed up through secrets management. If it is lost or changed, encrypted data cannot be decrypted |
| Identity governance | Lockout thresholds, durations, and lock notifications for the `totp` method. Owned by the Account Lock and Suspension model |
| OAuth token issuance | Supplies `auth_time` on access tokens, kept through refresh, which the recent sign-in check reads |
| Server clock | Codes are time-based. The operator keeps the server clock synchronized (NTP) |
| Audit log | The stdout audit log receives the enrollment and removal events as JSON lines marked `"log_type":"AUDIT"`. Enabled by default; collection, retention, and access are the operator's |
| Email sender | Delivers the enrollment and removal notices through the default email sender of the `notification` server configuration, to the user's primary email address. Best effort; without a sender or an address, no notice is sent |
| Runtime and entity databases | `ENTITY.SYSTEM_CREDENTIALS`, `ENTITY_RUNTIME_DATA`, and `RUNTIME_STORE`, with no column change. On PostgreSQL, pending enrollments get their own `RUNTIME_STORE` partition, `RUNTIME_STORE_TOTP_ENROLL` |

## Threats and mitigations

### Out-of-scope interactions and risks

- Compromise of the first factor. TOTP is the control that limits its impact; the first factor's own threats are owned by its method.
- Forgery of access tokens or assertions, and theft of the signing keys. Owned by the token and JOSE areas.
- Compromise of the server encryption key. With the key and a database copy, every secret can be decrypted; key custody is the operator's.
- Malware on the user's phone that reads the authenticator app's storage.
- Bypass of the permission check that gates `ADMINISTRATION` flows. Trust input here.
- Request rate limiting at the deployment's front door, which the production guidelines describe.

### Interactions

#### [01]: Enrollment during sign-in

**Description**

After the first factor, the `challenge` mode finds no `totp` credential for the user and starts an enrollment through the authn provider manager, which routes it to the default provider. The TOTP service generates a 160-bit secret from `crypto/rand`, stores it encrypted in `RUNTIME_STORE` under a random session key with an expiry, and returns the `otpauth` URI and manual key. The executor keeps the session key in flow runtime data, which stays on the server, and puts the URI and key in additional data for Gate or the SDK to show. The user scans the QR code and submits the first code to the `register` mode; the service checks it against the pending secret, stores the encrypted secret as the user's `totp` credential, and records the time step. After a wrong code, the executor shows the same QR code and manual key again, rebuilt from the pending secret for the user and session that started the enrollment, so the entry the user already scanned keeps working. The enrollment session's lifetime and wrong-code limit (`totp.enrollment`) still apply, and a new enrollment with a new secret starts when either runs out.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User's browser or app | Flow engine, `TOTPAuthExecutor`, default authn provider, TOTP authn service | `RUNTIME_STORE`, `ENTITY.SYSTEM_CREDENTIALS`, the user's authenticator app |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User (Gate or app)
  participant F as Flow engine
  participant X as TOTPAuthExecutor
  participant P as Authn provider manager and default provider
  participant S as TOTP authn service
  participant D as Storage
  U->>F: first factor
  F->>X: challenge
  X->>P: enrolled?
  P->>S: read credential
  S->>D: read ENTITY.SYSTEM_CREDENTIALS
  X->>P: start enrollment (totp)
  P->>S: start
  S->>D: pending secret, encrypted, session key, expiry (RUNTIME_STORE)
  X-->>F: session key in runtime data, URI and key in additional data
  F-->>U: QR code and manual key
  U->>F: first code
  F->>X: register (code)
  X->>P: enroll (session key, code)
  P->>S: finish
  alt correct code
    S->>D: store encrypted credential, record time step
    P->>P: manager publishes user.credential.enroll
  else wrong code
    S->>D: count the attempt (RUNTIME_STORE)
    X->>P: resume (session key)
    P->>S: resume
    S->>D: read pending secret (RUNTIME_STORE)
    X-->>F: same URI and key in additional data
    F-->>U: same QR code and manual key
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The secret is the factor itself |
| Communication medium | [M-NT], [M-IN], [M-DB] | Flow response over the network; pending secret and credential in the database |
| Transport security | [TLS] | |
| Authentication | First factor from an earlier step in the same flow | |
| Accessibility | [Public] | The flow execution endpoint, reached only after the first factor |
| Authorization and Access Control | The step fails unless an earlier step authenticated the user, and enrolls only when the user has no `totp` credential | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 01.1 | [Spoofing] | An attacker with the user's password signs in before the user ever enrolls and enrolls their own authenticator app. The attacker then holds the second factor and the real user is asked for codes they cannot produce | [Yes] | Accepted: inherent to enrolling at first sign-in. Before enrollment the account was password-only, so the attacker already had equivalent access. Administrator removal together with a password reset recovers: the password reset revokes the attacker's sessions and tokens, while the removal itself signs no one out (07). The user is emailed when an app is enrolled (best effort), so they can notice an enrollment they did not make |
| 01.2 | [Information Disclosure] | The secret leaks after enrollment through an API response, log line, export, or declarative resource, letting anyone generate codes | [No] | The URI and key are returned only during the enrollment session, to the user who started it (01.8). No API returns the secret or URI after enrollment; system credentials are skipped by export and declarative resources; the secret is never logged |
| 01.3 | [Information Disclosure] | The pending secret is read from flow runtime data, which is persisted with the flow context | [No] | Runtime data holds only the random session key. The secret itself is in `RUNTIME_STORE`, encrypted, and expires. This rests on the stored flow context being what the flow engine wrote, a trust input of this model (see Overview) |
| 01.4 | [Spoofing] | The enrollment code is guessed to confirm a pending secret | [No] | Wrong codes are limited per enrollment session (`totp.enrollment.max_attempts`, 5 by default, at most 20); after the limit the pending secret is discarded and enrollment starts again. Guessing only confirms a secret the attacker does not hold, so it gains nothing |
| 01.5 | [Information Disclosure] | The QR code or manual key is seen by someone near the screen while it is shown, or the `otpauth` link is handed to another app on the device | [Yes] | Accepted: inherent to showing a secret during enrollment. After a wrong code the same QR code is shown again, still only until the enrollment session ends (01.8). When the countdown ends, the Gate asks for a new QR code with no user action, so a screen left open keeps showing a fresh QR code and manual key, each with a new secret, until the user leaves the page or the flow ends. Each new secret has its own enrollment session and attempt limit (01.8), and none is stored unless it is confirmed with a code. The QR is rendered client-side from additional data, never as an image URL a proxy could cache or log. User documentation tells users to enroll privately |
| 01.6 | [Tampering] | A replayed flow snapshot restores an old session key, binding the flow to another enrollment | [No] | The session key is valid only for the user who started the enrollment, and only until the enrollment finishes, runs out of attempts, or expires. The pending secret is deleted when the enrollment finishes or runs out of attempts, and otherwise expires. A snapshot that restores a key still within its lifetime only resumes the same user's own enrollment |
| 01.7 | [Repudiation] | An authenticator app is enrolled with no record of when, or for whom | [No] | The authn provider manager publishes the existing `user.credential.enroll` audit event after the provider stores an enrollment (`publishEnrollment`), as for passkeys. Enrollment in a flow and through the Self APIs both go through the manager, so both publish it. It names the user and the credential type `totp`, and carries no secret |
| 01.8 | [Information Disclosure] | The pending secret is shown again to someone other than the enrolling user | [No] | It is shown again only through the flow that started the enrollment, for the user the session is bound to, and only while the session is valid. Showing it again counts no attempt and does not extend the session. It is never shown after the enrollment finishes or expires, and no API resumes an enrollment |
| 01.9 | [Denial of Service] | A sign-in flow restarts enrollment again and again, storing a new pending secret each time | [Yes] | Bounded: each restart needs the first factor in the same flow, and each pending secret expires after `totp.enrollment.validity_period_seconds` (300 by default). No count of restarts per flow or per user is kept; a pending secret replaced by a restart stays stored, unusable, until it expires, and the flow itself ends at its own expiry |

#### [02]: Self API enrollment

**Description**

A signed-in user calls `POST /users/me/totp/register/start` with their access token. The server refuses a delegated token or a suspended account, and runs the existing recent sign-in check: the access token's `auth_time` must be within `user.self_service.max_authentication_age_seconds` (180 by default), otherwise it answers `401` with `AUTH-4011` and an RFC 9470 step-up challenge, as for setting any credential the user does not hold yet. It returns `409` when a `totp` credential already exists. Otherwise it starts an enrollment through the authn provider manager, as in Interaction 01, so the enrollment publishes the same audit event, and returns the `otpauth` URI, the manual key, a one-time `sessionToken`, and `expiresIn`. The user then calls `register/finish` with the `sessionToken` and the first code.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User's browser or app with an access token | Self API handler, default authn provider, TOTP authn service | `RUNTIME_STORE`, `ENTITY.SYSTEM_CREDENTIALS` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User's app
  participant H as Self API handler
  participant P as Authn provider manager and default provider
  participant S as TOTP authn service
  participant D as Storage
  U->>H: POST register/start (access token)
  H->>H: refuse delegated token, check auth_time
  H->>P: start enrollment (totp) for the token's user
  P->>S: start
  S->>D: pending secret, encrypted (RUNTIME_STORE)
  H-->>U: otpauthUri, manualEntryKey, sessionToken, expiresIn
  U->>H: POST register/finish (sessionToken, code)
  H->>P: enroll for the token's user
  P->>S: finish
  S->>D: store encrypted credential, record time step
  P->>P: manager publishes user.credential.enroll
  H-->>U: 201 enrolled
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | The user's access token, with a recent `auth_time` for `register/start` | Delegated tokens refused; any factor |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The user comes from the token; no user ID is accepted | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 02.1 | [Spoofing] | An attacker with a stolen or long-refreshed access token enrolls their own authenticator app on an account that has none, then holds the second factor and locks the real user out of TOTP sign-in | [Yes] | Bounded: `register/start` runs the recent sign-in check, as setting any credential the user does not hold yet does, so a token works only within `user.self_service.max_authentication_age_seconds` (180 seconds by default) after the user signed in. `auth_time` is kept unchanged through refresh, so refreshing does not extend that window. A token stolen within it can enroll an app on an account that has none. Delegated tokens are refused, and the user is emailed on enrollment (best effort). A shorter maximum age narrows the window. `register/finish` needs no check of its own: it completes only an enrollment that `register/start` began, and the `sessionToken` expires |
| 02.2 | [Elevation of Privilege] | A user enrolls or replaces another user's authenticator app | [No] | The Self APIs take the user only from the token and accept no user ID |
| 02.3 | [Tampering] | A `sessionToken` from another user's enrollment is used to finish enrollment, binding that user's pending secret to the caller | [No] | The session is bound to the user who started it, works once, and expires after `expiresIn` |
| 02.4 | [Tampering] | An existing app is silently replaced by starting a new enrollment, without proving the old one works | [No] | `register/start` returns `409` while a `totp` credential exists; changing devices is remove, then enroll |
| 02.5 | [Tampering] | Two enrollment sessions finish concurrently and both pass the "not enrolled" check, so the stored secret is not the one the user confirmed | [No] | `register/finish` writes only when no `totp` credential exists at write time, and returns `409` otherwise |
| 02.6 | [Elevation of Privilege] | A delegated token, issued to an agent acting for the user, enrolls an app | [No] | Delegated tokens are refused with `403` |

#### [03]: Verification during sign-in

**Description**

The step runs only after an earlier authentication step in the same flow completed a factor (`AuthUser` is authenticated), and takes the user from that step, never from an identified user ID in runtime data. For an enrolled user, the `challenge` mode moves the sign-in to the code prompt without counting as a factor, and the `verify` mode asks for a code, decrypts the secret, and checks the code for the current and previous time step with a constant-time comparison. A correct code is accepted only if its time step is later than the last accepted one, recorded with a compare-and-set on the last accepted time step. The executor passes the code through the default authn provider, which then has identity governance admit a correct code, refusing it when the `totp` method or the account is locked, or record a wrong or reused one as a failure. A hold that names its reason, such as a lock, fails the step with that reason. A code submitted while a hold that names no reason lasts is answered exactly as a wrong code, without being checked, so the answer does not reveal the hold.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User's browser or app | Flow engine, `TOTPAuthExecutor`, default authn provider, TOTP authn service, identity governance | `ENTITY.SYSTEM_CREDENTIALS`, `ENTITY_RUNTIME_DATA` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User (Gate or app)
  participant F as Flow engine
  participant X as TOTPAuthExecutor
  participant P as Default authn provider
  participant S as TOTP authn service
  participant G as Identity governance
  U->>F: code
  F->>X: verify (code)
  X->>P: authenticate (totp)
  P->>S: check code
  S->>S: decrypt, compare, compare-and-set time step
  alt correct
    P->>G: admit step (refused if locked)
  else wrong or reused
    P->>G: record failure
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | A code is valid for at most about 60 seconds and only once |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | First factor from an earlier step | |
| Accessibility | [Public] | |
| Authorization and Access Control | The step fails unless an earlier step authenticated the user | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 03.1 | [Spoofing] | An attacker with the password guesses codes, pacing failures to stay under the lockout window | [Yes] | Bounded: each guess has about a 2 in 1,000,000 chance (two accepted time steps). Wrong codes count toward the `totp` method lockout, 5 failures by default, each less than an hour after the previous one, and the consecutive-failure ceiling of 50 forms a lock that does not expire, which only recovery or an unlock ends. A successful TOTP sign-in before that resets the count. The lock forms only when the 50th code is also wrong, so that is at most 50 guesses, about a 1 in 10,000 chance, per period between the user's successful sign-ins. ThunderID adds no request rate limiter; operations rate-limit flow execution as the production guidelines describe |
| 03.2 | [Spoofing] | A code observed or phished from the user is replayed, at the same or a second application | [No] | Replay prevention is always on: a code is accepted only for a time step later than the last accepted one, and never with the same value as the last accepted code, so a later step that happens to produce the same six digits does not accept it again. This holds across all applications, since the secret is shared. It holds while the runtime database keeps the last accepted time step: restoring it to a point older than the entity database loses recent time steps, so a code from that window could be accepted once more. Operators restore the two to consistent points |
| 03.3 | [Spoofing] | Two requests with the same code race and both succeed | [No] | The time step is recorded with a compare-and-set on the last accepted time step; only one write wins |
| 03.4 | [Spoofing] | A phishing page relays the user's live code to ThunderID within its validity | [Yes] | Accepted: inherent to TOTP, which is not phishing-resistant. Replay prevention limits each code to one session. Passkeys are the phishing-resistant option |
| 03.5 | [Information Disclosure] | Response timing or error messages reveal how close a guess was, or whether a code was wrong rather than reused | [No] | Constant-time comparison; one error for wrong and reused codes |
| 03.6 | [Denial of Service] | An attacker with the password enters wrong codes on purpose to lock the user's TOTP sign-in | [Yes] | Bounded: the lock applies to the `totp` method only, with the default `authentication_method` granularity, lasts 5 to 60 minutes, and needs the first factor. The 50th consecutive failure locks the method until recovery or an unlock. The user is emailed on lock when they have an email address and an email provider is configured |
| 03.7 | [Spoofing] | The TOTP step runs as the only factor, for example first in a flow | [No] | The step requires an earlier authentication step in the same flow to have completed a factor (`AuthUser` is authenticated), and takes the user from it. A user who was only identified, for example by `IdentifyingExecutor` from a username, fails the step. The `challenge` mode checks no code, so neither the sign-in assertion nor the SSO session counts it as a factor |
| 03.8 | [Information Disclosure] | The code is kept in the flow context or logs after the step | [No] | The step declares the code input one-time use and consumes it, so the flow engine clears it once the step runs; the code is never logged |
| 03.9 | [Operational Risk] | Clock drift on the server or the phone makes valid codes fail | [Yes] | Accepted: the current and previous time steps are accepted, not the next one. A phone behind the server by up to one step works. A phone ahead of the server, by any amount, shows the next step's code during the last part of each server step, by as much as it is ahead, and that code fails: 10 seconds ahead fails for 10 seconds of every 30. The user succeeds by entering the following code. The operator keeps the server clock synchronized; user documentation tells users to set their phone's time automatically |
| 03.10 | [Spoofing] | A flow takes the `challenge` step, which completes for a user who has an app without checking a code, as the second factor, for example by sending its success exit straight to the assertion | [No] | `challenge` is not counted as a factor: neither the sign-in assertion nor the SSO session records it, so such a flow signs the user in with the first factor's assurance only. The flow validator does not require `challenge` to be followed by `verify` or `register`, so such a flow can be saved, imported, or loaded from a declarative resource; it shows a TOTP step without taking a code, and grants no second factor |

#### [04]: Verification through the Direct API

**Description**

A Direct API client calls `POST /auth/totp/verify` with the `Direct-Auth-Secret` header, the first-factor `assertion`, and the `code`. The Direct API routes exist only when `direct_api.enabled` is set, which it is not by default. The guard compares the secret in constant time, and refuses every request when no secret is configured. The assertion is validated as the other Direct API verify endpoints validate it, and identifies the user. The code is checked through the default authn provider as in Interaction 03, with the same lockout calls, and a correct code returns an updated assertion that includes the TOTP factor.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Direct API client | Direct Auth Secret guard, default authn provider, TOTP authn service, identity governance | Updated assertion |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Direct API client
  participant A as Direct API
  participant P as Default authn provider
  participant S as TOTP authn service
  participant G as Identity governance
  C->>A: POST /auth/totp/verify (Direct-Auth-Secret, assertion, code)
  A->>A: check secret, validate assertion
  A->>P: authenticate (totp) for the assertion's user
  P->>S: check code
  P->>G: admit step or record failure
  A-->>C: 200 updated assertion, or 401
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Direct Auth Secret, plus the first-factor assertion | |
| Accessibility | [Restricted] | Off unless `direct_api.enabled` is set; refused when no Direct Auth Secret is configured |
| Authorization and Access Control | Verify only; no enrollment or removal through the Direct API | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 04.1 | [Spoofing] | A TOTP code is used as the only factor, by calling verify without a first factor | [No] | The `assertion` is required, unlike the other Direct API verify endpoints where it is optional |
| 04.2 | [Elevation of Privilege] | A holder of the Direct Auth Secret enrolls or removes a user's app | [No] | The Direct API only verifies. Enrollment and removal need the flow engine, the user's token, or an administrator |
| 04.3 | [Spoofing] | A leaked Direct Auth Secret is used to guess codes | [Yes] | Bounded: each guess also needs a valid first-factor assertion for the user, and Direct API failures share the `totp` lockout count with sign-in flows, so the leak adds no guesses beyond the bound in 03.1 |
| 04.4 | [Spoofing] | A code is replayed between the Direct API and a sign-in flow | [No] | The last used time step is per user, shared by every entry point |
| 04.5 | [Information Disclosure] | The `400` for "no authenticator app enrolled" reveals enrollment status | [No] | The caller already holds a valid first-factor assertion for that user, so it learns nothing about another user |

#### [05]: Reading enrollment status

**Description**

`GET /users/me/totp` returns `enrolled` and `enrolledAt` for the user in the token. User API responses read by the Console carry the enrollment time.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User, or administrator in the Console | Self API handler, user API | Enrollment status |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User or Console
  participant H as API handler
  participant S as TOTP authn service
  U->>H: GET /users/me/totp, or GET /users/{id}
  H->>S: enrollment status
  H-->>U: enrolled, enrolledAt
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Whether an app is enrolled, and when |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | User's access token, or the administrator's token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | Self API: the token's user only. User API: the existing user read permissions | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 05.1 | [Information Disclosure] | The read returns the secret or the QR URL, so a stolen token copies the factor | [No] | Only `enrolled` and `enrolledAt` are returned. There is no secret or QR retrieval endpoint |
| 05.2 | [Information Disclosure] | A user reads another user's enrollment status | [No] | The Self API takes the user from the token; the user API applies its existing read permissions |

#### [06]: Self-service removal

**Description**

`DELETE /users/me/totp` removes the user's `totp` credential. The handler refuses a delegated token and runs the recent sign-in check, as in Interaction 02. Removal goes through the user service, which calls the entity service's `RemoveSystemCredential` and publishes a `user.credential.invalidate` audit event, and the user is emailed that the app was removed (best effort). The removal signs no one out; the user's sessions and tokens, including the one used for the call, keep working.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User's app with an access token | Self API handler, user service, entity service | `ENTITY.SYSTEM_CREDENTIALS`, the user's sessions and tokens |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User's app
  participant H as Self API handler
  participant S as User service
  participant E as Entity service
  U->>H: DELETE /users/me/totp (access token)
  H->>H: refuse delegated token, check auth_time
  alt sign-in too old
    H-->>U: 401 insufficient_user_authentication, max_age
  else recent
    H->>S: remove totp
    S->>E: RemoveSystemCredential(totp)
    E->>E: remove under the entity lock, stamp the removal marker
    S->>S: publish user.credential.invalidate
    H-->>U: 204
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | User's access token with a recent `auth_time` | Any factor; no current code |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The token's user only; delegated tokens refused | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 06.1 | [Spoofing] | An attacker with a stolen or long-refreshed access token removes the second factor | [Yes] | Bounded: the recent sign-in check refuses a token whose sign-in is older than `user.self_service.max_authentication_age_seconds` (180 seconds by default). `auth_time` is kept unchanged through refresh, so refreshing does not count as a new sign-in. A token stolen within that window after the user signed in can remove the app. Removal does not revoke the stolen token; the user is emailed (best effort) and can end the attacker's session from their sessions list, or an administrator ends it. Delegated tokens are refused. A shorter maximum age narrows the window |
| 06.2 | [Spoofing] | An attacker with only the password signs in to an application whose sign-in flow has no TOTP step, and uses that application's access token, which passes the recent sign-in check, to remove the user's app. They then sign in to an application that requires TOTP and enroll their own app | [Yes] | Accepted: a known limitation of the Self APIs, which accept a user access token from any application of the deployment; access tokens also do not record the factors used. A planned change restricts the Self APIs to access tokens that carry a dedicated scope, so only applications granted it can remove the app. Removal asks for no current code, so a user who lost the device can remove it without an administrator. Removal signs no one out (06.3), but it is audited (06.4) and emails the user (best effort), so they can notice a removal they did not ask for. The same holds for an application itself: any application the user signs in to receives the user's access token with a fresh `auth_time`, and could enroll or remove the app with it, with nothing stolen. The dedicated scope closes this too. Until the scope change, deployments that need to close this require the TOTP step in every application's sign-in flow. Such a deployment loses self-service recovery: a user who has lost the device cannot complete a sign-in to get a recent token, so every lost device needs an administrator removal (07.4) |
| 06.3 | [Spoofing] | A stolen device stays signed in after the user removes its app | [Yes] | Accepted: removal signs no one out, so changing devices does not sign the user out. The user ends that device's session from their sessions list (`DELETE /users/me/sessions/{id}`), or every other one (`DELETE /users/me/sessions?excludeCurrent=true`), or an administrator ends them (`DELETE /sessions?userId=` or the Console's sessions page). The removal email (best effort) prompts it. Propagation of revocation is owned by the token revocation area |
| 06.4 | [Repudiation] | No record shows who removed the app | [No] | Removal publishes `user.credential.invalidate` with the credential type to the audit log, enabled by default. Collection and retention are the operator's |
| 06.5 | [Elevation of Privilege] | A delegated token removes the user's app | [No] | Refused with `403` |
| 06.6 | [Tampering] | An enrollment started before a removal finishes after it and stores a secret the user did not just confirm | [No] | The removal stamps the system credential removal marker under the entity lock, and the conditional write refuses an enrollment that started before it, under the same lock: `USR-1052` through the Self API, or a new QR code with `FET-1150` in a flow. The comparison depends on the marker's precision: it is written in RFC 3339 with nanoseconds and only moves forward. A writer that truncated it to whole seconds could move it before a later enrollment's start and weaken this check |

#### [07]: Administrator removal

**Description**

An administrator removes a user's authenticator app from the Credentials tab of the Console user page. This runs an `ADMINISTRATION` flow, like the user unlock flow: a permission check for `system:user:update` or `org:user:update`, then the `TOTPAuthExecutor` `remove` mode. It calls the user service's `RemoveUserSystemCredential` with the administrator's own context, never the runtime context. The user service's `checkCredentialWrite` requires that the administrator may update users in the target user's organization unit and may control the user, and refuses a declarative or Control Plane owned user. Only then does it call the entity service's `RemoveSystemCredential`, which neither authorizes nor audits, and publish the `user.credential.invalidate` audit event. The user is emailed that the app was removed (best effort), and enrolls a new app at their next sign-in.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator in the Console | Flow engine, permission validator, `TOTPAuthExecutor`, user service, entity service | The user's `totp` credential, sessions, and tokens |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator (Console)
  participant F as Flow engine
  participant P as Permission validator
  participant X as TOTPAuthExecutor
  participant S as User service
  participant E as Entity service
  A->>F: start administration flow (user id)
  F->>P: check system:user:update or org:user:update
  F->>X: remove
  X->>S: remove totp for the subject (administrator's context)
  S->>S: checkCredentialWrite (organization unit, control, declarative)
  S->>E: RemoveSystemCredential(totp)
  E->>E: remove under the entity lock, stamp the removal marker
  S->>S: publish user.credential.invalidate
  F-->>A: removed
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | No secret is read or returned |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Administrator's access token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:user:update` or `org:user:update`, checked as for user unlock, then the target user's organization unit, control, and mutability through `checkCredentialWrite` | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 07.1 | [Elevation of Privilege] | A user without user-update permission removes another user's app | [No] | The flow starts with the same permission check as user unlock |
| 07.2 | [Elevation of Privilege] | The `remove` mode runs in a flow type other than `ADMINISTRATION`, so a non-administrator reaches it | [No] | The flow validator's per-mode flow types (`modeFlowTypes`) allow `remove` only in `ADMINISTRATION` flows, as they do for the identity governance `suspend` mode, so a flow placing it elsewhere is refused |
| 07.3 | [Repudiation] | An administrator removes a user's second factor without a record | [No] | As 06.4, `user.credential.invalidate` is written to the audit log, naming the administrator as the actor and the user as the target |
| 07.4 | [Process Risk] | Social engineering: an attacker convinces an administrator that they lost their device, then enrolls their own app at the next sign-in | [Yes] | Accepted: a process risk. Administrator guidance requires verifying the user's identity before removal; the attacker still needs the first factor. The user is emailed that the app was removed (best effort), so they can notice a removal they did not ask for |
| 07.5 | [Elevation of Privilege] | An administrator with `org:user:update` in one organization unit removes the app of a user in another, or of a declarative user | [No] | The `remove` mode calls the user service with the administrator's context. `checkCredentialWrite` refuses a user outside the organization units the administrator may update, a user they may not control, and a declarative or Control Plane owned user. The entity service's `RemoveSystemCredential` is never called directly, since it neither authorizes nor audits |

#### [08]: Storing and using the secret

**Description**

The TOTP service encrypts the secret with the runtime crypto provider (AES-GCM, server encryption key) and stores it, with its fixed parameters, as the `totp` entry in `ENTITY.SYSTEM_CREDENTIALS`, with a conditional write under the entity lock that succeeds only when no `totp` credential exists (02.5). It is passed to the entity service in stored form, so it is not hashed. It is decrypted in memory to check a code. The last used time step is kept in `ENTITY_RUNTIME_DATA.RUNTIME_ATTRIBUTES`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| TOTP authn service | Runtime crypto provider, entity service | `ENTITY.SYSTEM_CREDENTIALS`, `ENTITY_RUNTIME_DATA` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as TOTP authn service
  participant K as Runtime crypto provider
  participant E as Entity service
  participant D as Database
  S->>K: encrypt secret
  S->>E: conditional write (totp, stored form)
  E->>D: ENTITY.SYSTEM_CREDENTIALS
  S->>D: read credential
  S->>K: decrypt secret
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | |
| Communication medium | [M-IN], [M-DB] | |
| Transport security | [TLS] | The database connection, as the operator configures it |
| Authentication | Internal | |
| Accessibility | [Internal] | |
| Authorization and Access Control | Only the TOTP service reads or writes the `totp` entry; the generic credential update endpoints reject system-managed types | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 08.1 | [Information Disclosure] | A database dump or backup exposes the secrets | [No] | Secrets are encrypted with AES-GCM; the key is held outside the database, as the production guidelines require. The separation has to hold in backups too: the key is backed up apart from the databases, since a backup set that holds both exposes the secrets |
| 08.2 | [Tampering] | The entity service hashes the secret, so codes can never be checked | [No] | The secret is passed already in stored form, which the entity service keeps as is |
| 08.3 | [Tampering] | The secret is changed through `update-credentials` | [No] | The generic credential update endpoints reject system-managed types |
| 08.4 | [Security Risk] | A weak or predictable secret lets an attacker compute codes | [No] | 160 random bits from `crypto/rand`, as RFC 4226 recommends |
| 08.5 | [Operational Risk] | The server encryption key is lost or replaced, so stored secrets cannot be decrypted and every enrolled user is locked out of TOTP sign-in | [Yes] | Accepted: the same holds for all data this key protects, and the production guidelines tell operators to persist and back up the key and never change it. The [Generate a Unique Encryption Key](https://thunderid.dev/docs/deployment/production-guidelines/#generate-a-unique-encryption-key) section of the production guidelines will name TOTP secrets among the data the key protects, and state that losing or changing it means every enrolled user's app must be removed by an administrator and enrolled again. A secret that cannot be decrypted surfaces as a server error on every sign-in attempt for that user, with the error log line "Failed to decrypt a secret"; it does not count toward the lockout, since only a wrong code does, so operators watch for that log line |
| 08.6 | [Privacy Risk] | The `otpauth` label carries the user's display attribute, as the user type defines it, which the authenticator app stores and may sync to a cloud backup | [Yes] | Accepted: needed so the user can tell entries apart |

## Security Review Checklist

A review aid that complements this model and the self-assessment, following the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/). `[No]` means this review has not established the complete requirement; it is not evidence that the repository or a deployment lacks the practice. This review does not replace release scanning or deployment assessment.

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | Codes are six-digit strings; `sessionToken`, `assertion`, and the access token are validated server side before use. Outputs never carry the secret after enrollment (01.2, 05.1) |
| 2 | Are rate limits in place where necessary? | [No] | This feature adds no request rate limiter, and ThunderID does not rate-limit its endpoints. The `totp` method lockout and the enrollment attempt limit bound guessing (03.1); the [production guidelines](https://thunderid.dev/docs/deployment/production-guidelines/#configure-rate-limiting) list the routes a deployment limits in front of ThunderID |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Yes] | Self APIs act only on the token's user; administrator removal needs user-update permission; the Direct API only verifies (02.2, 04.2, 07.1) |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | Every check runs on the server. The Console only starts the administration flow, which checks permission itself |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | Only the TOTP service handles the decrypted secret; the entity service stores it in encrypted form |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | No third-party component or credential introduced |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | RFC 6238, RFC 4226, NIST SP 800-63B-4, and the OWASP Multifactor Authentication Cheat Sheet |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | This feature introduces no secrets or credentials into public source or history |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [No] | Review is in progress on the implementation pull requests; findings that change the design are recorded here |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | Backend `golangci-lint` enables `gosec`, and `make pr_checks` includes that lint gate |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Pull requests run `pnpm audit` and dependency review; the feature plans no new dependency, computing codes with the Go standard library. A continuous scan of the full Go dependency set is not established |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | Release-process obligation |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Yes] | Enrollment publishes `user.credential.enroll` and removal publishes `user.credential.invalidate`, as JSON lines on the stdout audit log, enabled by default (01.7, 06.4, 07.3); with `audit.enabled` set to false nothing is recorded. Collection and retention are the operator's; the project sets no fixed retention period |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [N/A] | The feature's settings are the `totp` deployment configuration, read at startup and changed only by redeploying, so there is no runtime change to audit |
| 15 | Are data in transit and at rest encrypted? | [Partial] | The secret is encrypted at rest by ThunderID (08.1). Public TLS is required but deployment-dependent; database and disk encryption are operator controls |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [Partial] | The secret is encrypted with the server encryption key, which is read from a file. The production guidelines direct operators to persist it outside the workload and back it up through secrets management |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | The secret and codes are never logged, and the code input is cleared after an authentication step (03.8). Identifiers follow the existing masked logging |
| 18 | Have users been given clear instructions for secure usage? | [Yes] | The TOTP guide covers enrolling privately, phone time settings, losing the device, and the recent sign-in prompt |

### Business impact and resilience

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [Yes] | This assessment identifies the encryption key, the entity and runtime databases, and the server clock as what TOTP sign-in depends on. Numeric targets depend on each deployment |

Deployment resilience requirements:

- **Availability:** TOTP sign-in needs the entity database for the secret, the runtime database for the last used time step, the encryption key, and a synchronized clock. No new service is added.
- **Recovery:** restore the entity and runtime databases to consistent points. A runtime restore older than the entity restore loses recent time steps, so a code from that window could be accepted once more (03.2). Losing or changing the encryption key makes every secret undecryptable (08.5).
- **Backups:** the deployer backs up the databases and the encryption key, each with its own schedule, encryption, and retention, and never in the same backup set, since a set that holds both exposes the secrets (08.1).
- **Health:** no new endpoint. A clock out of sync shows as a rise in wrong-code failures for the `totp` method.
- **Banners:** none. A locked `totp` method is reported to the user by the existing lock handling.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [N/A] | This feature plans no new dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | This feature introduces no component |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Yes] | The production guidelines cover the encryption key and rate limiting, and their encryption key section will add the TOTP secrets' dependency on the key (08.5); the TOTP guide will add clock synchronization |

### Privacy considerations

This feature stores, for each enrolled user, an encrypted TOTP secret with its fixed parameters and enrollment time in `ENTITY.SYSTEM_CREDENTIALS`, and the last used time step in `ENTITY_RUNTIME_DATA`. It adds no profile attribute. The enrollment QR code labels the entry with the user's display attribute, which the user's authenticator app stores outside ThunderID (08.6).

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Yes] | Authentication of the user. The deployer establishes the legal basis for its use |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | Only the secret, its enrollment time, and the last used time step are stored |
| 3 | Is personal data stored securely? | [Yes] | The secret is encrypted; the time step and enrollment time are not sensitive |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | The deployer owns privacy notices |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | No API returns the secret; enrollment status follows the existing user read permissions |
| 6 | Are data retention requirements considered? | [Yes] | The secret is deleted on removal and with the user; the time step is deleted with the user's runtime row |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Yes] | Self-service removal, administrator removal, and user deletion |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | The deployer owns its processing inventory |

## Residual risks (open items)

Each Materializable `[Yes]` row appears once below. Bounded means a control in this feature limits the risk; accepted means the risk is a deliberate trade-off. Neither is an unfixed exploitable defect. Where a deployment control closes the rest, the item names it.

- 01.1 (accepted, enrollment at first sign-in): an attacker with the password who signs in before the user enrolls can enroll their own app. Administrator removal together with a password reset recovers. The enrollment email (best effort) lets the user notice it; it reaches only users with an email address in a deployment with an email sender.
- 01.5 (accepted, secret shown during enrollment): the QR code and manual key can be seen while shown, including when they are shown again after a wrong code within the enrollment session, and when a new one is shown after each expiry while the screen stays open. Users enroll privately, as the TOTP guide says.
- 01.9 (bounded, repeated enrollment restarts): a flow that keeps restarting enrollment stores a pending secret each time, each expiring after the enrollment validity period. It needs the first factor. No action.
- 02.1 (bounded, recently stolen token, enrollment): a token stolen within `user.self_service.max_authentication_age_seconds` (180 seconds by default) after the user signed in can enroll an app on an account that has none. The enrollment email (best effort) lets the user notice it. Operations can shorten the maximum age.
- 03.1 (bounded, paced guessing): at most 50 guesses, about a 1 in 10,000 chance, between the user's successful TOTP sign-ins. Operations rate-limit flow execution and the Direct API, as the [production guidelines](https://thunderid.dev/docs/deployment/production-guidelines/#configure-rate-limiting) describe.
- 03.4 (accepted, real-time phishing): TOTP is not phishing-resistant. Deployments that need phishing resistance use passkeys.
- 03.6 (bounded, TOTP lockout): an attacker with the password can lock the user's TOTP sign-in. The lock is per method and lasts 5 to 60 minutes, but the 50th consecutive failure locks the method until recovery or an unlock. The user is emailed on lock when they have an email address and an email provider is configured. Operations tune the lockout policy and keep an unlock procedure.
- 03.9 (accepted, clock drift): codes fail when the phone is more than one step behind the server, and during the last part of each step when the phone is ahead of it. Operations synchronize the server clock; users set their phone's time automatically.
- 04.3 (bounded, Direct API guessing): with a leaked Direct Auth Secret and a first-factor assertion, an attacker can guess codes through the Direct API, within the same lockout count and bound as 03.1. Operations keep the Direct Auth Secret confidential, and leave `direct_api.enabled` off where the Direct API is not used.
- 06.1 (bounded, recently stolen token, removal): a token stolen within the same window can remove the user's app. Removal does not revoke the stolen token; the removal email (best effort) lets the user notice it and end the session. Operations can shorten the maximum age.
- 06.2 (accepted, removal from another application's sign-in): an attacker with the password can remove the user's app with an access token from an application whose sign-in flow has no TOTP step, then enroll their own. An application the user signs in to could do the same with the token it receives. A known limitation of the Self APIs; a planned change restricts them to access tokens that carry a dedicated scope. Until then, deployments that need to close this require the TOTP step in every application's sign-in flow. The removal email (best effort) lets the user notice it.
- 06.3 (accepted, device stays signed in): removing an app does not end the sessions of the device it was on. The user or an administrator ends them separately; the removal email prompts it.
- 07.4 (accepted, administrator social engineering): an administrator can remove an app for an impostor. Administrators verify identity before removal, and the removal email (best effort) lets the real user notice it.
- 08.5 (accepted, encryption key loss): losing or changing the server encryption key makes every secret undecryptable. Operations persist and back up the key, as the production guidelines require. The encryption key section of the production guidelines will document this dependency and the recovery: administrator removal, then enrollment again.
- 08.6 (accepted, identifier in the app label): the authenticator app stores the user's display attribute and may sync it. No action.

Deployment obligations from non-materializable rows: operations keep TLS on the public listener and the database connection.

## Appendix

### Sample requests and configurations

- Enrollment through the Self APIs: `POST /users/me/totp/register/start` with the user's bearer token and no body returns `otpauthUri`, `manualEntryKey`, `sessionToken`, and `expiresIn: 300`; `POST /users/me/totp/register/finish` with `{"sessionToken": "...", "code": "492039"}` returns `201` with `enrolled` and `enrolledAt`.
- A sign-in that is too old, on `register/start` or `DELETE /users/me/totp`: `401` with `WWW-Authenticate: Bearer error="insufficient_user_authentication", error_description="A more recent authentication is required", max_age="180"`.
- Direct API: `POST /auth/totp/verify` with the `Direct-Auth-Secret` header and `{"assertion": "...", "code": "492039"}`.

#### Default trade-offs

| Setting or control | Shipped value | Security trade-off |
| --- | --- | --- |
| `account_access.user.lock_granularity` | `authentication_method` | Wrong codes lock only the `totp` method, leaving other methods available (03.6) |
| `account_access.user.default.threshold`, `failure_window_seconds` | 5 failures, 3600 seconds | Bounds bursts of guessing, not paced guessing (03.1) |
| `account_access.user.default.lock_durations_seconds` | `[300, 900, 1800, 3600]` | Locks last 5 to 60 minutes; repeated attacks cause repeated locks (03.6) |
| `account_access.user.default.max_consecutive_failures` | 50 | Stops paced guessing at the 50th failure with a lock that only recovery or an unlock ends; a successful sign-in before that resets the count (03.1) |
| `user.self_service.max_authentication_age_seconds` | 180 | How old a sign-in may be for enrollment and removal through the Self APIs. Longer values widen the window a stolen token can use (02.1, 06.1) |
| Code parameters and accepted window | SHA-1, 6 digits, 30 seconds; current and previous step | Fixed for compatibility with authenticator apps. The previous step covers delay and adds one accepted code per guess (03.1, 03.9) |
| `totp.enrollment.validity_period_seconds` | 300 (1 to 3600 accepted) | How long a pending secret can be confirmed and its QR code shown again; when it ends, an open enrollment screen shows a new secret. Longer values keep an unconfirmed secret usable longer (01.5, 02.3) |
| `totp.enrollment.max_attempts` | 5 (1 to 20 accepted) | Wrong codes per enrollment session before the pending secret is discarded; each wrong code shows the same QR code again (01.4, 01.8) |
| `audit.enabled` | true | Enrollment and removal events go to the stdout audit log; turning it off leaves no record (01.7, 06.4, 07.3) |
| `crypto.encryption.key` | A file; must be unique per deployment | Protects every secret at rest; losing or changing it makes them undecryptable (08.5) |

### Source areas and references

- Source areas: `backend/internal/authn/totp` (new TOTP authn service), `backend/internal/flow/executor` (`TOTPAuthExecutor`), `backend/internal/authn/selftotp` (Self APIs), `backend/internal/user` (`RemoveUserSystemCredential`), `backend/internal/authn` (Direct API and the Direct Auth Secret guard), `backend/internal/authnprovider/defaultprovider` (routing of the `totp` credential and the lockout calls), `backend/internal/identitygovernance` (the `totp` lockable method), `backend/internal/entity` (the conditional credential write, `RemoveSystemCredential` and the removal marker), `backend/internal/system/security` (the recent sign-in check), `backend/internal/system/kmprovider/defaultkm` (runtime crypto provider).
- References: feature issue [#2017](https://github.com/thunder-id/thunderid/issues/2017); design discussion [#7032](https://github.com/thunder-id/thunderid/discussions/7032); [RFC 6238](https://www.rfc-editor.org/rfc/rfc6238.html) (TOTP); [RFC 4226](https://www.rfc-editor.org/rfc/rfc4226.html) (HOTP); [RFC 9470](https://www.rfc-editor.org/rfc/rfc9470.html) (step-up authentication challenge); [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html); [OWASP Multifactor Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-30 | Initial threat model. |
