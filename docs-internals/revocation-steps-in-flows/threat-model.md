# Revocation Steps in Flows Threat Model

This model covers the two revocation steps a flow author places in a flow, `CriteriaRevocationExecutor` (Revoke Tokens) and `SessionRevocationExecutor` (Revoke Sessions), in self, administrator-initiated, sign-in and recovery flows: how a flow with the steps is accepted, how each step finds the user it acts on, and what it writes.

## Overview

The two steps sign a user out. Revoke Tokens writes a subject entry to the deny list, which refuses every token issued to that user up to a cutoff. Revoke Sessions ends the user's sessions and revokes the tokens issued through them. Both are destructive for the user they act on, so the security question is who that user is and who can cause the steps to run.

The entry points are the flow management API, where a flow with the steps is saved, and the flow execution API, where a caller drives such a flow. The steps take their subject only from what the server established: the user bound to a self flow from the caller's own access token, the user an administrator-initiated flow was started for once the administrator's authority over that user is checked, the user a sign-in authenticated, or the user a recovery step proved. A flow input never names the subject.

Cross-cutting concerns covered elsewhere: token issuance, token validation and the enforcement of the deny list; the notification of applications when a session ends; the establishment of SSO sessions; the flow engine's handling of execution IDs, prompts and links; the authentication of callers and the permission model behind the flow management API. These are trust inputs here, not re-analysed.

## Scope

This model covers:

- Saving a flow that contains the steps: the flow types that accept them, the mode rule and the rule that pairs them.
- The flow engine's record of how the user of a self or administrator-initiated flow was bound.
- How each step finds its subject in `SELF`, `ADMIN_INITIATED`, `AUTHENTICATION` and `RECOVERY` flows, and the checks on an administrator.
- What the steps write: the subject entry in the deny list with its cutoff, the deleted sessions and the token family entries.
- What a sign-in keeps when its own flow revokes.

Out of scope (see the referenced companion models or the owning area):

- Enforcement of the deny list at token validation, introspection and resource servers. Owned by the token revocation area and the [OAuth authorization and core grants threat model](../oauth/authorization-and-core-grants/threat-model.md).
- Delivery of logout tokens to applications after a session ends. Owned by the [OIDC Back-Channel Logout threat model](../back-channel-logout/threat-model.md).
- The two steps in `ADMINISTRATION` and `SYSTEM` flows, which this design does not change.
- The flow in which a user changes an email or mobile number, and the step that stores the new value ([#5750](https://github.com/thunder-id/thunderid/issues/5750)).
- Revocation when an attribute is replaced without a flow ([#7304](https://github.com/thunder-id/thunderid/issues/7304)).
- The session management API, which the session step shares a code path with.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    AUTHOR[Flow author]
    USER[Signed-in user]
    CLIENT[Client with a delegated token]
    ADMIN[Administrator]
    ANON[Caller of a sign-in<br/>or recovery flow]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    MGT[Flow management API<br/>flow validator]
    EXEC[Flow execution API<br/>flow engine]
    RT[Revoke Tokens step]
    RS[Revoke Sessions step]
    USVC[User service<br/>administrator checks]
    SSVC[Session service]
    REV[Revocation service]
    FLOWS[(Flow definitions)]
    CTX[(Flow context)]
    DENY[(REVOCATION_CRITERIA)]
    SESS[(SESSION<br/>SESSION_PARTICIPANT)]
  end
  AUTHOR -->|HTTPS: save a flow| MGT
  MGT --> FLOWS
  USER -->|HTTPS: start a self flow, own token| EXEC
  CLIENT -->|HTTPS: start a self flow, delegated token| EXEC
  ADMIN -->|HTTPS: start a flow for a user| EXEC
  ANON -->|HTTPS: sign in or recover| EXEC
  EXEC --> CTX
  EXEC --> RT
  EXEC --> RS
  RT --> USVC
  RS --> USVC
  RT --> REV
  RS --> SSVC
  SSVC --> SESS
  SSVC --> REV
  REV --> DENY
```

### Components

Both steps run inside the flow engine, as executors. They reach the deny list and the session tables only through the revocation service and the session service.

| Component | Task |
| --- | --- |
| Flow validator | Accepts a flow definition when it is saved, imported or loaded from a declarative resource. Allows each executor only in the flow types listed for it, limits `advance_cutoff` to administration and system flows, and requires Revoke Tokens beside Revoke Sessions in those two flow types |
| Flow engine | Binds a user to a self or administrator-initiated execution at its start and records how: from the caller's own access token, from a delegated token, or named by an administrator. Executors read the record and cannot write it. Runs an administrator-initiated flow with its administrator's authority |
| Revoke Tokens step | Finds the flow's user, then writes one subject entry with a cutoff and the reason `flow_revocation` |
| Revoke Sessions step | Finds the flow's user the same way, then asks the session service to end that user's sessions, leaving out the session a sign-in is using |
| User service | Answers whether an administrator may update a user and holds every permission that user holds, without writing anything |
| Session service | Deletes each session with its participants and revokes their token families in one transaction, then audits and announces each ended session |
| Revocation service | Writes deny-list entries. Keeps one row for each criterion type and value, never moves a cutoff back and never weakens a terminal entry |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Flow author | Creates and updates flows through the Console or the flow management API | The permission that guards flow management |
| Signed-in user | Starts a self flow with an access token this deployment issued to them | Their own access token |
| Client with a delegated token | Acts for a user with a token that carries the client in an `act` claim | The delegated token |
| Administrator | Starts an administrator-initiated flow for a user they name | A system permission, and a flow shared with them |
| User continuing from a link | Finishes an administrator-initiated flow without a token | The execution the link names. The steps run with the permissions the administrator still holds |
| Caller of a sign-in or recovery flow | Drives the flow, unauthenticated until a step authenticates them or records proof | None |

#### Entitlement matrix

| Actor | Place the steps in a flow | Revoke their own tokens and sessions | Revoke another user's tokens and sessions |
| --- | --- | --- | --- |
| Flow author | [Yes] | [No] | [No] |
| Signed-in user | [No] | [Yes], through a self flow that has the steps | [No] |
| Client with a delegated token | [No] | [No] | [No] |
| Administrator | [No] | [No] | [Yes], through an administrator-initiated flow that has the steps, for a user they may update and control |
| User continuing from a link | [No] | [Yes], only as the user the flow was started for and only while the administrator's authority holds | [No] |
| Caller of a sign-in flow | [No] | [Yes], after the flow authenticated them | [No] |
| Caller of a recovery flow | [No] | [Yes], after a step recorded proof of control | [No] |

A flow author who also holds one of the other roles has that role's entitlements when running a flow.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Token validation and the resource server cache | Token validation at the OAuth endpoints refuses what the deny list covers while `oauth.token_revocation.enabled` is on. The resource server cache, which ThunderID's protected APIs check, refuses it while `server.security.token_revocation.enabled` is on. The cache reloads the deny list every `server.security.token_revocation.sync_interval_seconds`, 60 by default, where 0 means one minute, so a refusal there can trail a step by up to that long while reloads succeed. A failed reload keeps the previous copy, so the delay lasts until a later reload succeeds. Owned by the token revocation area |
| Back-channel logout dispatcher | Tells each participating application that a session ended. Owned by the back-channel logout area |
| Authentication provider manager | Resolves the user a sign-in authenticated to an entity ID. Trust input |
| System authorization service | Decides the update permission and control of an entity. Trust input |
| Runtime database | Holds the deny list, the sessions and the flow context. Trust input |

## Threats and mitigations

### Out-of-scope interactions and risks

- A token that is refused, or not refused, after its deny-list entry is written. Owned by the token revocation area.
- A logout token that is lost or replayed after a session ends. Owned by the back-channel logout model.
- An execution ID or a link that is guessed or stolen. Owned by the flow engine area. This model records only what its holder can make the steps do.
- An author who edits or removes other steps of a flow, including its authentication steps. Owned by the flow management permission model.

### Interactions

#### 01: Saving a flow that contains a revocation step

**Description**

A flow author creates or updates a flow through the Console flow builder or the flow management API. A flow that is imported or loaded from a declarative resource passes the same validator. The validator checks three things for the two steps: the flow's type is listed for the executor, the mode is allowed in that flow type, and in an administration or system flow Revoke Sessions has Revoke Tokens beside it. In an administration flow, that Revoke Tokens step must run in revoke mode. A system flow also accepts `advance_cutoff` mode, because a service runs a system post flow only after its pre flow revoked. In self, administrator-initiated, authentication and recovery flows it accepts either step without the other and refuses `advance_cutoff`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Flow author | Console, flow management API, flow validator | Flow definitions |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Flow author
  participant M as Flow management API
  participant V as Flow validator
  participant D as Flow definitions
  A->>M: create or update a flow with the steps
  M->>V: validate the definition
  V->>M: accept, or name the executor, mode or missing companion
  M->>D: store the flow
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | A flow definition is configuration, not a secret |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Management API authentication | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The permission that guards flow management | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Security Risk] | An author places Revoke Sessions without Revoke Tokens in an administration flow. There the session step deletes sessions and revokes no token, so the tokens issued through those sessions stay valid after the user appears signed out | [No] | The pairing rule stays for administration and system flows. In the four new flow types the session step revokes the token families in the same transaction that deletes each session, so no combination of the steps leaves behind the tokens of a session the step ends. A sign-in keeps the session it creates or reuses, with that session's tokens, as the specification's R4 requires |
| 2 | [Security Risk] | An author uses `advance_cutoff` in a new flow type and expects it to revoke. No plan exists there for it to advance, so the flow would revoke nothing | [No] | Validation refuses the mode in those flow types with the existing error for a mode a flow type cannot run, and the step refuses it at run time |
| 3 | [Security Risk] | In a sign-in flow an author places the steps before authentication is complete, for example between the password and a second factor. Someone who knows only the password can then end the user's sessions and revoke their tokens | [Yes] | The step refuses to run before any user is authenticated, which closes the unauthenticated case. Validation cannot tell which step completes authentication, so the partial case is covered by a documented authoring rule: the steps go after the last authentication step. The effect is bounded to signing the user out. Residual below |
| 4 | [Security Risk] | An author guards the steps with a node condition whose value a caller can supply as a flow input, so a caller skips the revocation the flow was built to perform | [Yes] | A condition reads a flow input when no step wrote a non-empty value. The documented rule is that a guarding condition expects a non-empty value a step writes when revocation is needed. An input can then make the steps run, which revokes only the caller's own subject, and cannot skip them. A condition written the other way round is an authoring error the validator cannot see. Residual below |
| 5 | [Tampering] | An actor who can edit flows adds the steps to a sign-in flow so every sign-in signs the user out elsewhere, or removes them from a flow that relied on them | [No] | Both need the permission that guards flow management, which already lets its holder change or remove the authentication steps of the same flow |
| 6 | [Operational Risk] | A flow that uses Revoke Sessions alone is imported into a deployment where sign-ins record no session, because session tracking is off or the Direct API is in use. The step then reaches nothing for those sign-ins | [Yes] | Validation runs when a flow is saved and cannot see deployment settings, which can also change later. The documentation recommends both steps for a change to an account. Residual below |

#### 02: A self flow revokes for the signed-in user

**Description**

A signed-in user starts a self flow by its handle with their access token. The engine accepts only a token this deployment issued that names a subject, binds that subject to the execution, and records whether the token was the user's own or a delegated one. When the flow reaches a revocation step, the step reads the bound user and that record, and acts only when the user's own token bound them. Revoke Tokens writes a subject entry whose cutoff is the time the step runs. Revoke Sessions ends every session of the user and revokes the token families of their participants. The flow's later requests need no token, so it continues after the token that started it is revoked.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Signed-in user | Flow engine, the two steps, revocation service, session service | `REVOCATION_CRITERIA`, `SESSION`, `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as Signed-in user
  participant E as Flow engine
  participant T as Revoke Tokens
  participant S as Revoke Sessions
  participant X as Session service
  participant R as Revocation service
  U->>E: start a self flow with their own access token
  E->>E: bind the subject and record how it was bound
  E->>T: run the step
  T->>R: subject entry, cutoff now, reason flow_revocation
  E->>S: run the step
  S->>X: end the subject's sessions
  X->>R: token family entry for each participant
  E->>U: the flow continues or completes
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Subject, session and token family identifiers |
| Communication medium | [M-NT], [M-DB], [M-IN] | |
| Transport security | [TLS] | |
| Authentication | The user's own access token at the start. Later requests carry the execution ID | |
| Accessibility | [Public] | The flow execution API is public. A self flow starts only with a token |
| Authorization and Access Control | The steps act only on the user the engine bound from the caller's own token | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A caller names another user in a flow input and signs that user out | [No] | The steps read no flow input in this flow type. The subject is the user the engine bound from the verified token, and executors cannot change it |
| 2 | [Elevation of Privilege] | A client holding a delegated token starts a self flow and signs the user out of every application, which the sessions API refuses to such a token | [No] | The engine records a delegated start from the verified token's actor claim, which a request cannot supply or hide. A step acts only when the user's own token bound them, so each step fails and nothing is revoked |
| 3 | [Elevation of Privilege] | An administrator-initiated flow calls a self flow that has the steps. The bound user is one the administrator named, and a self flow makes no check on the administrator, so an administrator signs out a user they may not manage | [No] | The engine's record says the user was named by an administrator, and a step in a self flow refuses that. Steps for an administrator's action belong in the administrator-initiated flow, which checks the administrator (interaction 03) |
| 4 | [Security Risk] | An execution stored before the upgrade, or one whose stored context lacks the record, is treated as bound from the caller's own token | [No] | A missing record counts as none of the three, so the steps fail closed |
| 5 | [Spoofing] | Someone who holds a stolen access token of the user starts a self flow that has the steps and signs the user out everywhere | [Yes] | A self flow acts for whoever holds the token, as the self-service routes of the sessions API do. The effect is bounded to signing the user out, and it also cuts off the stolen token. A flow that needs more proof places a step that proves the bound user before the revocation steps. A called sign-in flow is not such proof: it can authenticate another user, and the steps still act on the bound user. Residual below |
| 6 | [Denial of Service] | A caller starts the flow again and again to fill the deny list | [No] | The deny list holds one row for each criterion type and value. A repeated subject write refreshes the same row, and token family rows are bounded by the sessions the user actually holds. Rows expire |
| 7 | [Security Risk] | The flow follows a change to the user's account, and a session that stays open goes on releasing the attribute values captured before the change | [Partial] | A self flow with Revoke Sessions keeps no session, the one it was started from included, and the tokens issued through each session are revoked with it. Validation also accepts Revoke Tokens alone, which leaves every session open, so those sessions can still release the old values. Residual below |
| 8 | [Security Risk] | One step succeeds and the other fails, so the user is half signed out: tokens revoked with sessions still open, or sessions ended with other tokens still valid | [Yes] | Each step succeeds or fails on its own, and a failed step ends the flow with an error unless the author routes it elsewhere. In a flow that changes an attribute the steps run after the write, so a failure leaves the new value stored. Residual below |
| 9 | [Repudiation] | A user is signed out by a flow and nothing records what did it | [Yes] | Each session the step ends is audited with its trigger and its participants, and the engine publishes an event for each step it runs. The subject entry carries the reason `flow_revocation` and its time, but writing it raises no audit event of its own, as in administration and system flows. Residual below |
| 10 | [Security Risk] | A token outlives the subject entry that covers it and is accepted again, because its application's token validity is longer than the entry's lifetime | [Yes] | The entry lives for the deployment's refresh-token validity plus the validation leeway, as for every subject revocation, and no maximum token lifetime is enforced. The step cannot size the entry itself, because the entry covers tokens from every application. Residual below |
| 11 | [Elevation of Privilege] | A self flow calls a sign-in flow in which someone signs in as another user, and then a self flow with the steps, so the steps sign out the user who signed in | [No] | The steps act on the user the engine bound when the execution started, the holder of the token that started it. A sign-in in a called flow does not change the bound user |

#### 03: An administrator-initiated flow revokes for the user it was started for

**Description**

An administrator starts an administrator-initiated flow by its handle for a user they name. The engine binds the named user to the execution, records that an administrator named them, and records the administrator's authority. The user usually finishes the flow from a link, without a token, and those requests run with the permissions the administrator still holds. Before a revocation step does anything, it checks as that administrator that they may update the user in the user's organization unit and that they hold every permission the user holds, and, on a request without a token, that they still belong to the organization unit they started the flow in or are shared into it. Only then does it write the subject entry or end the user's sessions.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator, then the user continuing from a link | Flow engine, the two steps, user service, revocation service, session service | `REVOCATION_CRITERIA`, `SESSION`, `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator
  participant U as User with the link
  participant E as Flow engine
  participant T as Revocation step
  participant C as User service
  participant W as Revocation or session service
  A->>E: start the flow for a named user
  E->>E: bind the user, record the administrator's authority
  U->>E: continue the flow
  E->>T: run the step as the administrator
  T->>C: may the administrator update and control the user
  C->>T: allowed, or refused
  T->>W: revoke, only when allowed
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Subject, session and token family identifiers |
| Communication medium | [M-NT], [M-DB], [M-IN] | |
| Transport security | [TLS] | |
| Authentication | The administrator's token at the start. The user's requests carry the execution ID | |
| Accessibility | [Restricted] to start, [Public] to continue | |
| Authorization and Access Control | A system permission and a flow shared with the administrator to start. The update permission and control of the user before a step acts | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | An administrator starts the flow for a user in an organization unit they do not manage, or for a user more privileged than themselves, and signs that user out | [No] | Each step checks that the administrator may update the user in the user's organization unit and holds every permission the user holds. An administrator-started credential reset runs the same two checks before it invalidates a credential |
| 2 | [Elevation of Privilege] | An administrator starts the flow, then loses the permission or leaves the user's organization unit, and the flow still revokes when the user continues it | [No] | The check runs when the step runs, with the permissions the administrator still holds. The engine restores the organization unit recorded at the start, so the step also checks that the administrator still belongs to that unit or is shared into it. A step that runs with no administrator's authority fails |
| 3 | [Elevation of Privilege] | Whoever continues the flow submits an input that names another user | [No] | The user was bound in the request that started the flow, and the steps read no flow input |
| 4 | [Spoofing] | Someone who obtains the link continues the flow and triggers the revocation | [No] | The revocation acts only on the user the administrator named and was authorized by that administrator. The link holder cannot redirect it to another user |
| 5 | [Elevation of Privilege] | An administrator who may update and control a user, but lacks the session delete permission the sessions API asks for, ends that user's sessions through a flow | [No] | The same administrator can already reset the user's credential, which revokes the user's tokens and ends their sessions, so the steps add no capability. Whether to require the session delete permission as well is an open question in the specification |
| 6 | [Security Risk] | The administrator's own tokens and sessions are revoked instead of the user's | [No] | The subject is the bound user. The administrator appears only as the authority the check is made for |

#### 04: A sign-in flow revokes the user's earlier tokens and sessions

**Description**

A caller signs in through an authentication flow that has the steps after its sign-in steps. A revocation step takes the user the execution has authenticated and resolves them to an entity ID. Revoke Tokens writes a subject entry whose cutoff is one microsecond before the current second began, so the code and tokens this sign-in is about to issue stay valid. Revoke Sessions ends the user's other sessions and leaves out the one this sign-in is using.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Caller of the sign-in flow | Flow engine, the two steps, authentication provider manager, revocation service, session service | `REVOCATION_CRITERIA`, `SESSION`, `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as Caller
  participant E as Flow engine
  participant T as Revoke Tokens
  participant S as Revoke Sessions
  participant X as Session service
  participant R as Revocation service
  U->>E: complete the sign-in steps
  E->>T: run the step
  T->>R: subject entry, cutoff before the current second
  E->>S: run the step
  S->>X: end the subject's sessions except the one in use
  X->>R: token family entry for each participant
  E->>U: the sign-in completes with its own session and tokens
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Subject, session and token family identifiers |
| Communication medium | [M-NT], [M-DB], [M-IN] | |
| Transport security | [TLS] | |
| Authentication | The flow's own authentication steps | |
| Accessibility | [Public] | |
| Authorization and Access Control | The steps act only on the user the execution authenticated | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | The steps run for a user the caller only named, by a username or another input, before anything authenticated them | [No] | The subject is the authenticated user. A step that runs when no user is authenticated fails, and the steps read no flow input |
| 2 | [Denial of Service] | The steps sit before the last authentication step, so a caller with the first factor only signs the user out | [Yes] | As interaction 01 threat 3. The documented authoring rule places the steps after the last authentication step. Residual below |
| 3 | [Security Risk] | The revocation covers the code, tokens or session of the sign-in that performs it, so the sign-in fails or signs itself out | [No] | The cutoff keeps the current second, and the session step leaves out the session the execution is using, whether it reused one or established one. Another revocation of the same user that already covers that second, such as a self flow's, keeps its later cutoff, and the sign-in is then repeated |
| 4 | [Security Risk] | A token issued to the user earlier in the same second, before the step ran, survives Revoke Tokens | [Yes] | Issue times are compared in whole seconds, and the sign-in must keep what it issues next. The window is under one second. Revoke Sessions has no cutoff, so a flow with both steps closes the window for the tokens issued through the sessions it ends. A token issued in that second through the session the sign-in keeps, or by a sign-in that recorded no session, survives both steps. Residual below |
| 5 | [Denial of Service] | Someone who can complete the user's sign-in uses a flow that allows one active session to keep evicting the user | [No] | It takes a complete authentication as the user. Someone who can do that already controls the account |
| 6 | [Security Risk] | An application that maps `sub` to another attribute keeps accepting the user's earlier tokens after Revoke Tokens, because a subject entry matches a token by its `sub` claim | [Yes] | Revoke Sessions revokes the token family of each participant of a session it ends, so it covers these tokens for every session that ends. A token of the session the sign-in keeps, and a token whose sign-in recorded no session, stay valid until they expire. The token revocation guide states the limit. Residual below |
| 7 | [Security Risk] | A flow allows one active session per user, and two sign-ins of the same user run at the same time. Each ends the sessions it finds, and neither sees the other's | [Yes] | The session step is not serialized with the creation of a session. Depending on where the step sits, both sessions remain or each sign-in ends the other's. The limit holds for sign-ins that follow one another, and a later sign-in ends what remains. Residual below |

#### 05: A recovery flow revokes after proof of control

**Description**

A caller recovers an account through a recovery flow that has the steps after `CredentialSetter`. That step records the identity whose control was proven once it has written a credential. A revocation step takes its subject from that record and nowhere else, the way the recovery unlock step does. The cutoff and the rest follow the sign-in case, and no session is left out, because a recovery flow uses none.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Caller of the recovery flow | Flow engine, `CredentialSetter`, the two steps, revocation service, session service | `REVOCATION_CRITERIA`, `SESSION`, `SESSION_PARTICIPANT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as Caller
  participant E as Flow engine
  participant C as CredentialSetter
  participant T as Revocation step
  participant W as Revocation or session service
  U->>E: identify the account and prove control
  E->>C: write the credential
  C->>E: record the proven identity
  E->>T: run the step
  T->>W: revoke for the proven identity
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Subject, session and token family identifiers |
| Communication medium | [M-NT], [M-DB], [M-IN] | |
| Transport security | [TLS] | |
| Authentication | The proof the recovery flow demands, such as a link or a code sent to a verified contact | |
| Accessibility | [Public] | |
| Authorization and Access Control | The steps act only on the identity recorded as proven in the same execution | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Denial of Service] | A caller types another user's username into a recovery flow, reaches the steps and signs that user out without proving anything | [No] | A user who was only identified is not a proven one. The steps act only when a step has recorded proof, so a step placed before `CredentialSetter` fails |
| 2 | [Elevation of Privilege] | A caller supplies the subject as a flow input | [No] | The steps read no flow input. The record of proof is runtime data only executors write |
| 3 | [Security Risk] | A token issued to the user earlier in the same second survives Revoke Tokens | [Yes] | As interaction 04 threat 4. Residual below |
| 4 | [Elevation of Privilege] | An author builds a recovery flow that identifies a user and writes a credential with no proof step. `CredentialSetter` records the identity after the write, so the steps revoke for a user the caller only named | [No] | The record says a credential was written, and the recovery flow decides what proof it demands before that write. A flow that demands none has already let the caller set the user's credential, which gives them the account. The steps ask for no more than the write did, so they add nothing to what that caller can do |

## Security Review Checklist

A review aid that complements the threat model. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | A flow definition is validated on every path that stores one: the flow type for each executor, the mode for each flow type, and the pairing rule. At run time the steps read no flow input in the four new flow types |
| 2 | Are rate limits in place where necessary? | [Partial] | The repository has no rate limiting framework. The steps add no endpoint, and what a caller can write is bounded structurally: one deny-list row for each criterion type and value, and token family rows only for sessions the user holds |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Yes] | A step acts only on the user of its own flow. An administrator-initiated flow adds the two checks a credential reset runs. A delegated token cannot revoke |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The flow builder lists the steps for every flow type and enforces nothing. The server validates a flow when it is saved and checks the subject when a step runs |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | The steps reach the deny list and the sessions only through the revocation and session services. The record of how a user was bound belongs to the engine, and executors cannot write it |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and introduces no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | Revocation is off unless an author places a step, the subject never comes from a request, and every check fails closed |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature introduces no secret material |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | Applies to the implementation pull requests. The points to verify are the engine's record of how a user was bound, the refusal of a delegated token and of a called self flow, the administrator checks, the two cutoffs and the session a sign-in keeps |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Go dependency changes are validated against the dependency registry on every pull request that touches `go.mod`. This feature adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. Each implementation pull request adds integration tests for its acceptance criteria. They drive the flows over HTTP and read the result through introspection and the sessions API |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Each session a step ends is audited through the existing session events, and the engine publishes an event for each step it runs. A subject entry written by Revoke Tokens raises no audit event of its own. Retention is the operator's. See the residual risks |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [N/A] | The feature adds no configuration. A flow that gains or loses the steps is a flow change, which the flow management area records |
| 15 | Are data in transit and at rest encrypted? | [Partial] | In transit, the APIs the feature is reached through are served over TLS. At rest, the deny list and the flow context live in the runtime database, whose encryption is the operator's. The feature stores no secret and no new kind of data |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The feature introduces no key or secret |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | The steps add no log line. The services they call log counts and reasons, not tokens, attributes or user identifiers |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | The flow documentation is part of the deliverable. It must state the authoring rules: the steps after the last authentication step, after the write that changes an account, a guarding condition that expects a non-empty value a step writes, and both steps for a change to an account |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Owned by the deployer. A failed revocation step ends its flow with an error unless the author routes the failure, so the design favors a visible failure over a silent miss |

Resilience details for this area:

- High availability: the steps hold no state of their own. The deny list and the sessions are in the runtime database every replica shares.
- Disaster recovery: nothing new to recover. A deny-list row lost with the database stops refusing tokens it covered, which is the token revocation area's existing exposure.
- Backups and retention: no new table and no new retention requirement.
- Health checks: none specific to the steps.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11. This feature adds no dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The authoring rules in the flow documentation are the guidance this feature needs. See checklist item 18 |

### Privacy considerations

The feature processes identifiers the server already holds: the subject's entity ID, session IDs and token family IDs. It collects nothing new.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Yes] | The purpose is to end a user's access after an event the deployment chose, such as a change to the account. The controller is the deployer |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | A deny-list row holds the subject's entity ID, a reason and two times. Session rows are deleted, not added |
| 3 | Is personal data stored securely? | [Yes] | Nothing new is stored. The identifiers live in tables the revocation and session areas already own |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | The steps return nothing about the user to the caller |
| 6 | Are data retention requirements considered? | [Yes] | A subject row expires with the revocation service's default lifetime, as a credential update's row does |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [N/A] | Owned by the user and revocation areas. Nothing new is retained |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Steps placed before authentication is complete | In a sign-in flow, steps placed before the last authentication step let a caller with one factor sign the user out. Validation cannot tell which step completes authentication | Accepted. A step refuses to run before any user is authenticated | The flow documentation states the rule. A validator rule that knows which steps complete authentication would close it |
| A guarding condition a caller can satisfy | A node condition that skips the steps on a value a caller can supply as a flow input lets the caller skip the revocation | Accepted, as an authoring error | The flow documentation states that a guarding condition expects a non-empty value a step writes |
| Under one second in a sign-in or recovery flow | A token issued to the user earlier in the same second as the step survives Revoke Tokens, because the sign-in must keep what it issues in that second. With both steps it still survives when it was issued through the session a sign-in keeps, or by a sign-in that recorded no session | Accepted | Use both steps. Revoke Sessions has no cutoff for the tokens issued through the sessions it ends |
| Applications that map the subject | Revoke Tokens does not match a token whose `sub` is another attribute's value (`subjectAttribute`). It matters most when that attribute is the one that changed | Accepted. Revoke Sessions covers these tokens for every session it ends | Use both steps. The token revocation guide states the limit. A token of a kept session, or of a sign-in that recorded no session, stays valid until it expires |
| Tokens of a sign-in that recorded no session | Revoke Sessions alone does not reach them. A sign-in records no session when session tracking is off and the flow has no session nodes, or when it used the Direct API. The token that starts a self flow can be one of them | Accepted. Revoke Tokens reaches them, except a token whose `sub` is another attribute's value, which neither step reaches, as in the row above | The documentation recommends both steps for a change to an account. Validation cannot require it, because it cannot see deployment settings |
| Tokens issued by another authorization server | An identity assertion already exchanged at another authorization server produced tokens outside this deny list. Neither step reaches them | Accepted, bounded by that server's token lifetimes | None in this design |
| A token that outlives its subject entry | A subject entry lives for the deployment's refresh-token validity plus the validation leeway. No maximum token lifetime is enforced, so a token issued through an application with a longer validity is accepted again once the entry expires | Accepted, as for every subject revocation. The account locks and suspensions specification records the same limit for a suspension | Keep application token validities within the deployment's refresh-token validity where this matters. Sizing subject entries by the longest token validity in the deployment belongs to the token revocation area |
| Concurrent sign-ins under a one-session rule | Two sign-ins of the same user that run at the same time are not serialized, so a flow that allows one active session can leave two, or end both | Accepted. The next sign-in ends what remains | A strict limit needs the session step and the creation of a session to run under one lock, which this design does not add |
| A self flow acts for the token holder | Whoever holds a user's access token can start a self flow that has the steps and sign the user out | Accepted. The self-service sessions routes give the same token the same effect | A flow that needs more proof places a step that proves the bound user before the revocation steps. A called sign-in flow can authenticate another user, so it is not such proof |
| A self flow with Revoke Tokens alone | The user's sessions stay open, so a later single sign-on can still release attribute values captured before a change | Accepted. Each step works alone by design, and Revoke Tokens alone suits a flow that only needs tokens refused | A flow that changes an attribute places Revoke Sessions too |
| One step fails after the other succeeded, or after the write | The user is half signed out, or an attribute is changed without the revocation the flow intended | Accepted. A failed step ends the flow with an error unless the author routes it | Revocation at the write ([#7304](https://github.com/thunder-id/thunderid/issues/7304)) revokes before the write and again after it, as a credential update does, and reports a failure after the write instead of hiding it |
| No audit event for a subject entry | Revoke Tokens leaves a deny-list row with its reason and a step event, not an audit event of its own | Open. Session terminations by Revoke Sessions are audited | Publish an audit event when a flow step writes a subject entry |
| Deny list enforcement switched off | With `oauth.token_revocation.enabled` off, the steps still write and sessions still end, and the OAuth endpoints refuse no covered token. ThunderID's protected APIs still refuse covered tokens until `server.security.token_revocation.enabled` is off too, and with that switch off they accept them even while the OAuth switch is on | Accepted, operator settings that are on by default | The configuration reference states what each switch disables |

## Appendix

- Sample configuration: a flow that revokes places the two steps after the step that changes the account, with no prompt in between.

  ```yaml
  - id: revoke_tokens
    type: TASK_EXECUTION
    executor:
      name: CriteriaRevocationExecutor
      mode: revoke
    onSuccess: revoke_sessions
  - id: revoke_sessions
    type: TASK_EXECUTION
    executor:
      name: SessionRevocationExecutor
    onSuccess: end
  ```

- References: [spec.md](spec.md); issue [#7355](https://github.com/thunder-id/thunderid/issues/7355) and design discussion [#7356](https://github.com/thunder-id/thunderid/discussions/7356); [RFC 8693 section 4.1](https://datatracker.ietf.org/doc/html/rfc8693#section-4.1) for the actor claim of a delegated token; the [OAuth authorization and core grants threat model](../oauth/authorization-and-core-grants/threat-model.md) and the [OIDC Back-Channel Logout threat model](../back-channel-logout/threat-model.md).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-13 | Initial threat model. |
