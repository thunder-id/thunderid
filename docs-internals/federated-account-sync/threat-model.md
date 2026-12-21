# Federated Account Sync Threat Model

This model covers federated account sync in ThunderID. A wallet sign-in through a connection (OpenID4VP) is a federated sign-in here and syncs the same way, with the credential's issuer as the provider. That includes the per-connection sync modes, when a federated sign-in settles an account, the check that the account holds the sign-in's link, the attribute, group, and role writes the sync makes, and the values it keeps to the session and the issued tokens.

## Overview

On a federated sign-in, the provider's claims decide what the local account holds. Each connection sets two modes. The attributes mode is `override_received` by default, `no_sync`, or `session_only`. The groups and roles mode is `no_sync` by default, `override_all`, or `session_only`. When a sign-in settles the account that holds its link, the sync writes the provider's mapped attributes, adds or replaces the account's direct groups and roles with what the authorization mapping resolves, or keeps them to the session and the tokens.

The security-relevant shift is who writes the account. Every other write to an account's attributes, groups, and roles comes from a caller the management API authorizes: an administrator, an application, or the user. The sync writes with the runtime's authority, during a sign-in that has no authorized caller, based on claims an external identity provider asserted. Under `override_all` it also removes access. Most of this model follows from that. The link check bounds which account a sign-in can change, the candidate filter bounds which attributes it can change, and the partial-mapping rule stops it from removing access the provider still grants. The audit residuals at the end of this document follow from it too.

Cross-cutting concerns covered elsewhere: the federated sign-in itself (token and signature validation of the provider's response, the authorization code exchange, nonce and state); the authorization mapping that resolves groups, roles, and permissions from claims, and its use at token issuance, refresh, and token exchange, which the [federated entity authorization specification](../federated-entity-authorization/spec.md) defines; account linking, which records the link the sync relies on; the connection management API's permission model; and the flow engine's storage of flow state. These are trust inputs here, not re-analysed.

## Scope

This model covers:

- The `attributeConfiguration.sync` modes on a connection, their validation on the connection API, and their validation in a declarative connection file at server start.
- The authentication provider manager's decision to sync a verified federated sign-in at once or defer it, the pending identity it keeps on the provider's state, and its release when the flow authenticates the account by ID.
- The federated sync service's check that the account holds the sign-in's link (connection and subject).
- The attribute sync: the candidate attributes, type conversion, the write under `override_received`, the per-attribute retry after a refusal, and the session attributes under `session_only`.
- The group and role sync: additions at creation, replacement under `override_all`, the memberships it keeps, the partial-mapping failure, and the session groups and roles.
- The session values the sync returns (attributes, groups with their ancestors, roles, and permissions), and what the direct federated authentication API drops.
- The sync's failure codes, its write order, and its logging.

Out of scope (see the referenced companion models or the owning area):

- Verification of the provider's response: ID token signature, `iss`, `aud`, nonce, the authorization code exchange, and the userinfo call. The federated authentication area owns it. Verification of a wallet presentation (OpenID4VP) belongs to the wallet sign-in area. This model takes "the claims are the provider's" as a trust input, and analyses what a provider, honest or malicious, can then cause.
- The authorization mapping, including direct mappings by name and rule-based mappings, and the carrying of session groups, roles, and permissions through refresh and token exchange. The federated entity authorization specification owns it. Its threat model is not yet written; *Out-of-scope interactions and risks* lists the threats it would own.
- Account linking: how a link is recorded, the account-linking attributes, and candidate verification. The account linking area owns it.
- Provisioning's own write of the received attributes when a sign-in creates the account, and its existing-user rules.
- The permission check that gates connection create and update, and the integrity of declarative connection files. Trust input here.
- Storage, encryption, and lifetime of flow state, which holds the pending identity's claims while a deferred sync waits.
- Account lock and suspension. The default authentication provider refuses a locked or suspended account before the sync runs. An external authentication provider, such as the REST provider, has to enforce this itself.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    USER[End user<br/>browser or app]
    IDP[External identity provider<br/>or credential issuer<br/>claims about the user]
  end
  subgraph Admin ["Trusted callers"]
    ADMIN[Administrator<br/>Console or connection API]
    OP[Operator<br/>declarative connection file]
  end
  subgraph Trusted ["Trust boundary: ThunderID deployment"]
    CONN[(Connection<br/>attributeConfiguration.sync)]
    EXEC[Flow executors<br/>authentication, linking, provisioning]
    FAPI[Direct federated<br/>authentication API]
    FP[Federated authentication provider<br/>verifies the response]
    MGR[Authentication provider manager<br/>sync now or defer]
    PEND[(Flow state<br/>pending identity)]
    SYNC[Federated sync service<br/>link check, modes]
    MAP[Authorization mapping<br/>owned elsewhere]
    EP[Entity provider<br/>runtime authority]
    GS[Group service]
    RS[Role assignment service]
    DB[(Accounts, memberships,<br/>role assignments)]
    TOK[Session values<br/>and issued tokens]
    LOG[Logs and audit events]
  end
  ADMIN -->|HTTPS: set sync modes| CONN
  OP -->|file: sync modes, checked at start| CONN
  USER -->|HTTPS: sign in| EXEC
  USER -->|HTTPS: /auth/oauth/.../finish| FAPI
  IDP -->|HTTPS: tokens and claims| FP
  EXEC --> MGR
  FAPI --> MGR
  FP --> MGR
  MGR <--> PEND
  MGR --> SYNC
  SYNC --> CONN
  SYNC --> MAP
  SYNC -->|GetLinkedEntities, UpdateAttributes| EP
  SYNC --> GS
  SYNC --> RS
  EP --> DB
  GS --> DB
  RS --> DB
  SYNC --> TOK
  SYNC --> LOG
  GS --> LOG
  RS --> LOG
```

Two inputs cross the trust boundary into the sync. The provider's claims come from an external identity provider; the federated provider verifies them, but a party the deployment does not control writes them. The sync modes come from an administrator or an operator, who are trusted callers. The sync then writes to the account store with the runtime's authority, so the controls that bound it sit in the sync service, not at the management API.

### Components

| Component | Task |
| --- | --- |
| Connection (identity provider) | Holds `attributeConfiguration.sync.attributes` and `attributeConfiguration.sync.groupsAndRoles` next to the attribute mappings, account linking, and authorization mapping. Saving it rejects a mode its setting does not support, and an unknown mode. A declarative connection with such a mode stops the server at start |
| Federated authentication provider | Verifies the provider's response and returns the federated identity (connection ID, subject, claims) with the account it names. The default provider refuses a locked or suspended account before the sync runs; an external one has to do so itself |
| Authentication provider manager | Checks that the subject is allowed for the application, then runs the sync at once. In a registration or onboarding flow it defers instead, keeping the identity as the pending identity on the provider's state. Runs a deferred sync when the flow authenticates the account by its ID, and clears the identity after the sync |
| Federated sync service | Loads the connection's modes and mappings, resolves the authorization mapping, checks that the account holds the link, and applies the modes. Writes attributes, then groups, then roles, with the runtime's authority |
| Entity provider | `GetLinkedEntities` reports the accounts that hold the link for a connection and subject. `UpdateAttributes` validates against the user type, refuses a value another user holds, and clears the verification of a changed email or mobile attribute |
| Group service and role assignment service | Add the mapped groups and roles that exist and are assignable in the account's organization units, and skip the rest. Refuse to remove a control plane's membership, a declarative group's listing, or a mandated or unshared role assignment. Publish an audit event per membership change |
| Flow executors | Authentication, account linking, resolve user, and provisioning decide when an account is settled, and signal it by authenticating the account by its ID. Registration and onboarding ask the manager to defer |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| End user | Signs in through a federated connection. The data subject of the synced attributes | None over the sync; the trigger only |
| Identity provider administrator | Controls the external provider's user directory and the claims it asserts: attribute values, group names, role names | None in ThunderID, but its claims decide what the sync writes |
| ThunderID administrator | Configures the connection's sync modes, attribute mappings, and authorization mapping; assigns groups and roles to accounts by hand | Connection management permission; group and role management permissions |
| Operator | Deploys ThunderID, owns declarative connection files, store modes, and log retention | Deployment configuration |
| Malicious or compromised identity provider | A provider whose signing key, directory, or administrator a malicious actor controls, or a provider that lets its own users edit asserted attributes | Asserts any claim value for any subject it federates |
| Malicious end user at the provider | A user who can edit their own profile at the provider (display name, email, a free-text attribute that a mapping reads) | Their own provider profile |
| Malicious local administrator | An administrator who sets a weak mode or a broad mapping on purpose | Connection management permission |

#### Entitlement matrix

| Actor | Set sync modes | Change a linked account's attributes | Add groups or roles to a linked account | Remove groups or roles from a linked account | Grant session-only groups, roles, or permissions |
| --- | --- | --- | --- | --- | --- |
| End user | [No] | [No], only by signing in under the configured mode | [No], only by signing in under the configured mode | [No], only by signing in under `override_all` | [No], only by signing in |
| Identity provider administrator | [No] | [Yes], for mapped attributes of linked accounts under `override_received` | [Yes], for targets the mapping resolves | [Yes], under `override_all`, by no longer asserting the claim | [Yes], through the mapping |
| ThunderID administrator | [Yes] | [Yes], through the management API | [Yes] | [Yes] | [Yes], through the mapping it configures |
| Operator | [Yes], through declarative files | [No] | [No] | [No] | [No] |
| Malicious or compromised identity provider | [No] | [Yes], as the identity provider administrator | [Yes], as the identity provider administrator | [Yes], as the identity provider administrator | [Yes], as the identity provider administrator |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| External identity provider | Asserts the subject and the claims. The federated provider authenticates its response, but nothing authenticates the truth of a claim's value. Owned by the federated authentication area |
| Authorization mapping | `idp.ResolveAuthorizationMapping` resolves groups, roles, and permissions from the mapped claims, through rules and through direct mappings by name scoped to the connection's organization unit. Owned by the federated entity authorization specification |
| Account linking | Records the link (connection and subject) on an account. That link is the sync's only authority to write an account. Owned by the account linking area |
| Entity, group, and role stores | Database or declarative stores. A declarative-only group or role store holds no writable memberships, so the sync sends that kind to the session |
| Flow state | Holds the pending identity, claims included, until a deferred sync settles. The flow engine owns its storage and lifetime |

## Threats and mitigations

### Out-of-scope interactions and risks

- Forgery of the provider's response, replay of an authorization code, or a mix-up between providers. Owned by the federated authentication area. The sync trusts the federated identity it receives.
- A direct mapping that lets a provider pick any group or role by name in the connection's organization unit, a privileged one included, and the carrying of session-only groups, roles, and permissions through refresh and token exchange. Owned by the federated entity authorization specification, whose threat model is not yet written. This model analyses only how the sync stores a mapping's result or removes it.
- Linking a federated identity to the wrong account, for example through an account-linking attribute that the provider lets its users edit. Owned by account linking. Once the link is recorded, the sync follows it.
- Provisioning's handling of the received attributes, and of a received value that fails the schema, when a sign-in creates the account.
- Bypass of the permission check on connection create and update, and tampering with a declarative connection file on disk.
- Exposure of the pending identity's claims in stored flow state.

### Interactions

#### 01: Configuring the sync modes

**Description**

An administrator sets the two modes on a connection through the Console or the connection API, or an operator sets them in a declarative connection file. A mode that is not set takes its default: `override_received` for attributes, `no_sync` for groups and roles. The connection API rejects `override_all` for attributes, `override_received` for groups and roles, and an unknown mode, with the connection's attribute configuration error. A declarative connection with such a mode stops the server at start. The modes apply to every user type the connection resolves.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator or operator | Connection API or declarative loader | Connection's attribute configuration |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Administrator
  participant API as Connection API
  participant V as Attribute configuration validation
  participant S as Connection store
  A->>API: PUT connection with attributeConfiguration.sync
  API->>V: validate modes per setting
  V-->>API: reject unsupported or unknown mode
  API->>S: store connection
  API->>A: connection with sync modes
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Mode names, no secrets or personal data |
| Communication medium | [M-NT], [M-FS] | The connection API over the network, or a declarative file on disk |
| Transport security | [TLS] | The deployment's own listener |
| Authentication | The management API's authentication | |
| Accessibility | [Restricted] | Administrators with connection management permission, and operators |
| Authorization and Access Control | The connection API's permission check, unchanged by this feature | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | The store accepts a mode meant for the other setting, such as `override_all` for attributes, or an unknown value, and the sign-in reads it in a way the administrator did not intend, writing or removing data the administrator meant to keep | [No] | The API and the declarative loader both reject a mode its setting does not support, and an unknown mode (spec R6, AC6.2 and AC6.3). The sync reads modes through accessors that return the default for a mode that is not set |
| 2 | [Security Risk] | The attributes default, `override_received`, makes the provider authoritative for every mapped attribute on every returning sign-in. A connection created without thought for sync lets a provider overwrite values an administrator or the user maintained locally | [No] | Only attributes with an explicit mapping are candidates, and credentials, the subject, and token metadata claims never are (interaction 03). A changed email or mobile loses its verification. The default matches what an administrator configures a federated provider for. Recorded as a production guideline: review the mappings, and choose `no_sync` where local values must win |
| 3 | [Security Risk] | Changing a connection from `no_sync` to `override_all` for groups and roles removes, on each account's next sign-in, every direct group and role the mapping does not list, including ones an administrator assigned by hand. Nothing previews the effect | [No] | This is the defined behaviour of `override_all`, and only an administrator with connection management permission can choose it. The user guide states that under `override_all` the sync matches the account's groups and roles to the mapping, removals included. It does not say that hand-assigned ones are among them. Recorded as a production guideline |
| 4 | [Repudiation] | An administrator changes a connection's sync modes and later denies it, after accounts lost groups or roles under `override_all` | [No] | The connection service audits connection updates, this field included. The audit record carries no old-to-new difference, a limitation of the connection service that predates this field |
| 5 | [Process Risk] | Sync modes and mappings are set per connection with no review step, so one administrator can make a provider authoritative for roles across every account linked to that connection | [No] | Connection management is a privileged permission. Approval of privileged configuration changes is the deployer's process. Recorded as a production guideline |

#### 02: Settling the account and checking the link

**Description**

After a federated provider verifies a sign-in, the manager checks that the resolved subject is allowed for the application. It then runs the sync at once, or, in a registration or onboarding flow, defers it by keeping the identity as the pending identity on the provider's state. A deferred sync runs when the flow authenticates the account by its ID. That happens after the account picker, after account linking records a link, after provisioning creates the account, or when a registration completes as an existing account. The sync service then reads the accounts that hold the link for the connection and the provider's subject, and proceeds only when the account the sign-in names is among them. It takes the account's ID, category, type, and organization unit from the stored account, not from the sign-in.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user and external identity provider | Federated provider, manager, flow executors | The account that holds the link |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as End user
  participant IDP as Identity provider
  participant FP as Federated provider
  participant M as Manager
  participant F as Flow state
  participant S as Sync service
  participant EP as Entity provider
  U->>IDP: authenticate
  IDP->>FP: tokens and claims
  FP->>M: federated identity, account it names
  M->>M: subject allowed for the application
  alt registration or onboarding
    M->>F: keep pending identity
    Note over M,F: later, the flow authenticates the account by ID
    F->>M: pending identity
  end
  M->>S: SyncAccount(account, identity, created)
  S->>EP: GetLinkedEntities(connection, subject)
  EP->>S: accounts holding the link
  S->>M: synced, or not held and nothing written
  M->>F: clear pending identity after the sync
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The claims carry personal data, and the decision selects which account the sync writes |
| Communication medium | [M-NT], [M-IN], [M-DB] | The provider's response over the network, then in process, then the link lookup in the database |
| Transport security | [TLS] | To the provider, as the connection configures; database transport is the deployment's |
| Authentication | The federated provider's verification of the response | |
| Accessibility | [Public] | Any user who can start a federated sign-in |
| Authorization and Access Control | The link (connection and subject) is the only authority for the write | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A flow signs in an account that a different identity was verified against, for example an account the user picked or a candidate that account linking offered, and the sync writes one provider subject's attributes, groups, and roles to an account that does not belong to it | [No] | The sync writes only when the account is among those `GetLinkedEntities` reports for the connection and subject. Otherwise it writes nothing and keeps the pending identity (`backend/internal/authnprovider/federatedsync/service.go`, `readLinkedAccount`; spec R4, AC4.1). A subject is unique only within its connection, so the link needs both |
| 2 | [Tampering] | A malicious actor uses a registration flow configured to reject existing users to change an existing user's attributes or roles, by signing in with a provider identity already linked to that user before the flow rejects them | [No] | Registration and onboarding defer the sync (`backend/internal/flow/executor/utils.go`, `federatedSignInMetadata`). The deferred sync runs only when the flow authenticates the account by ID, which follows provisioning's existing-user rules (spec R5, AC5.2) |
| 3 | [Tampering] | In an authentication flow the sync runs as soon as the provider names the account, before the flow's later steps. A malicious actor who controls the user's provider account but cannot complete a later step, such as a second factor, still changes the local account's attributes and, under `override_all`, its groups and roles | [Yes] | The write is limited to what the provider's claims already decide for that account, and the next successful sign-in writes the same. The default provider refuses a locked or suspended account before the sync, and the manager checks the subject against the application before it (`backend/internal/authnprovider/manager/manager.go`). The full mitigation is to run the sync after the flow's last step. Recorded as a residual |
| 4 | [Spoofing] | A pending identity left on the provider's state after a deferred sync is synced again to a different account that a later step authenticates | [No] | The manager clears the pending identity from the provider's state after the sync (spec AC5.4), and a later account must also hold the link for the sync to write |
| 5 | [Elevation of Privilege] | An app or agent account that holds a link gets groups and roles from a provider's claims, giving a non-human principal access an administrator did not assign | [No] | By design, the sync applies groups and roles to app and agent accounts too, under the same link check. A sign-in that creates an agent never signs it in, so the sync never runs for its identity. The sync writes attributes only for user accounts |
| 6 | [Operational Risk] | The entity provider is disabled or absent, and the administrator expects the configured mode to store attributes, groups, and roles, but nothing is stored | [No] | With no stored account, the mapped groups, roles, and permissions go to the session, and attributes go to the session under `session_only`. The result is less stored data, not more access. The spec documents it (AC4.4) |

#### 03: Syncing attributes

**Description**

For a user account, and only when the entity type service is available, the sync builds the candidate attributes. These are the local attributes whose connection mapping found its external attribute in the claims, limited to the non-credential attributes of the account's user type, without the subject and the claims that describe the token. The sync converts each value to the attribute's type. It skips and logs a value of the wrong shape, and skips a null or an empty string. Under `override_received`, the sync writes the candidates whose value differs to a returning, writable account, on top of the stored profile, with the runtime's authority. The account can refuse the whole set because a value fails the schema or another user holds it. The sync then tries each changed attribute on its own and leaves out only the values the account refuses. Under `session_only` the candidates go to the session and nothing is stored. Under `no_sync` the sync writes nothing after creation.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| External identity provider's claims | Federated sync service, entity type service | The account's stored attributes, or the session |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as Sync service
  participant ET as Entity type service
  participant EP as Entity provider
  participant E as Entity service
  S->>ET: non-credential attributes of the user type
  ET->>S: schema attributes
  S->>S: candidates: mapped, typed, not sub or token metadata
  alt override_received, returning account
    S->>EP: UpdateAttributes(merged) with runtime authority
    EP->>E: validate schema, uniqueness
    E->>E: clear verification of a changed email or mobile
    E-->>S: refused: retry each change alone
  else session_only
    S->>S: candidates to the session
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Personal data such as names, email addresses, and mobile numbers |
| Communication medium | [M-IN], [M-DB] | In process, then the account store |
| Transport security | [N/A] in process | Database transport is the deployment's |
| Authentication | None of its own; follows from interaction 02 | |
| Accessibility | [Internal] | Reached only through a settled federated sign-in |
| Authorization and Access Control | Runtime authority, bounded by the link check and the candidate filter | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A provider asserts a claim that a mapping sends to a credential attribute, such as a password. A malicious provider then sets a credential that lets someone sign in to the account locally without the provider | [No] | Candidates come only from the user type's non-credential attributes (`AllowNonCredential` filter in `syncAttributes`), and the spec requires that the sync never change credentials (AC1.8) |
| 2 | [Tampering] | A provider asserts `sub`, or a token metadata claim such as `iss` or `exp`, under a mapping to a local attribute of the same name. This changes the account's identifier, or a value that later appears in issued tokens | [No] | The sync excludes the subject and `oauth2const.TokenMetadataClaims` from the candidates (`syncAttributes`). The sync never changes the account's linked identities (AC1.8) |
| 3 | [Spoofing] | A malicious or compromised provider changes a linked account's email or mobile to an address the malicious actor controls. The malicious actor then uses it to recover the account, receive its notifications, or link it to another provider by that attribute | [No] | A changed email or mobile attribute loses its verification in the same transaction (`entity/service.go`, `UpdateAttributes` and `invalidateVerification`), so a flow that requires a verified contact does not trust the new value. The entity service refuses a value another user holds. Whether every recovery and linking path requires a verified contact is for those areas. Recorded as a production guideline: map contact attributes only from providers trusted to assert them |
| 4 | [Tampering] | A provider asserts a value of the wrong type or shape, such as an object for a string attribute, to corrupt the stored profile or break later reads of it | [No] | The sync converts each value to the attribute's type, and skips and logs a value that does not convert (AC1.6). The entity service validates the write against the user type's schema, and the sync leaves out a refused value without failing the others (AC1.5) |
| 5 | [Denial of Service] | A provider asserts a value another user holds for a unique attribute, so every sign-in of the linked account fails or the other user's value is displaced | [No] | A conflict refusal does not fail the sign-in. The sync retries each change on its own and leaves out only the refused value (`writeAttributes`; AC1.5). The other user's value never changes |
| 6 | [Denial of Service] | A provider sends many mapped attributes that each fail validation, so the per-attribute retry issues one write per attribute on every sign-in | [No] | The retry runs only over the changed candidates. The connection's attribute mappings bound those, not the claims the provider sends |
| 7 | [Tampering] | A provider's claim with the name of a local attribute, but no mapping, is written to the account on a returning sign-in, so a provider changes attributes the administrator never mapped | [No] | The sync's candidates are only attributes with an explicit mapping (`resolvedMappedAttributes` in `syncAttributes`; AC1.4). The same claim can still reach a token, which interaction 05, threat 5 covers |
| 8 | [Tampering] | A provider changes a read-only (declarative) account's attributes, overriding what the operator declared | [No] | The sync never writes a read-only account's attributes (`account.IsReadOnly` in `syncAttributes`; AC1.7) |
| 9 | [Privacy Risk] | Under `override_received` the account stores every mapped attribute the provider sends, including ones the deployment does not need, and keeps them after the provider stops sending them | [No] | The sync stores only mapped attributes of the user type, so the administrator's mapping is the minimization control. A value the provider stops sending is kept by design, since the sync only overwrites. Under `session_only`, provisioning stores nothing beyond what the user type or provisioning requires (AC1.3). Recorded as a production guideline |

#### 04: Syncing groups and roles

**Description**

The sync takes the authorization mapping's result: the resolved groups and roles, the targets a direct mapping matched by name more than once (ambiguous), whether the mapping has a group target and a role target, and the permissions. When a sign-in creates the account, the sync adds the mapped groups and roles and never removes any. It skips those that no longer exist or lie outside the account's organization units. On a later sign-in under `override_all`, it reads the account's direct groups, and its direct roles in its organization unit. It adds the missing ones and removes those the mapping no longer lists, for each target kind the mapping has. It keeps ambiguous targets, a control plane's memberships and assignments, a declarative group's listing, a mandated assignment, a role no longer shared with the unit, and a target that no longer exists. All writes use the runtime's authority. If the mapping did not fully resolve and the sync would replace a stored kind with the partial result, the sync fails before writing anything.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| External identity provider's claims | Authorization mapping, federated sync service | The account's direct group memberships and role assignments |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as Sync service
  participant MAP as Authorization mapping
  participant G as Group service
  participant R as Role assignment service
  S->>MAP: resolve targets from mapped claims
  MAP->>S: groups, roles, ambiguous, permissions, or partial with error
  alt partial and override_all would replace a stored kind
    S-->>S: fail, write nothing
  end
  S->>G: read direct groups (override_all)
  S->>G: add missing groups in the account's units
  S->>G: remove unlisted groups, keep the ones it cannot remove
  S->>R: read direct roles in the unit (override_all)
  S->>R: add assignable roles
  S->>R: remove unlisted roles, keep the ones it cannot remove
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Group and role membership, which decides access |
| Communication medium | [M-IN], [M-DB] | In process, then the group and role stores |
| Transport security | [N/A] in process | Database transport is the deployment's |
| Authentication | None of its own; follows from interaction 02 | |
| Accessibility | [Internal] | Reached only through a settled federated sign-in |
| Authorization and Access Control | Runtime authority, bounded by the link check, the mapping, and the account's organization units | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A malicious or compromised provider asserts a group or role name that a direct mapping resolves to a privileged group or role. The sync stores the assignment on the account, so the access outlives the provider's compromise and any session | [Yes] | The mapping is the administrator's configuration, and the federated entity authorization specification owns its resolution. The sync limits what it stores. Targets must exist and be assignable in the account's organization units (`AddMemberToExistingGroups` and `FilterRolesAssignableInOU`), direct lookups are scoped to the connection's organization unit, and the sync never assigns an ambiguous name. Under `override_all` the next sign-in removes the assignment once the provider stops asserting it, and `session_only` keeps such grants out of the store. Under `no_sync`, the default, an assignment made when the account is created is never re-evaluated, so it stays until an administrator removes it. Recorded as a residual and as a production guideline |
| 2 | [Elevation of Privilege] | A sign-in assigns a group or role outside the account's organization units, giving the account access in a unit it does not belong to | [No] | The sync skips groups outside the account's units and roles not assignable in its unit (AC2.10) |
| 3 | [Denial of Service] | The mapping's direct lookup fails, the mapping resolves only partly, and `override_all` replaces the account's groups or roles with the partial result, removing access the provider still grants | [No] | A returning `override_all` sign-in fails before anything is written when it would replace a stored kind with a partial result (`partialMappingFailure`; R3, AC3.1). The sync does not track the failed lookup per target kind, so a group lookup failure also fails a sign-in that would replace only roles. That case fails closed |
| 4 | [Tampering] | Under `override_all` the sync removes a membership or assignment it should not control: one a control plane deployed, a declarative group's listing, an assignment a sharing policy mandates, or an ambiguous name's target | [No] | The sync skips ambiguous targets. The group and role services refuse the others with codes the sync treats as "keep" (`syncGroups` and `syncRoles`; AC2.7, AC2.8) |
| 5 | [Tampering] | Under `override_all` the account's next sign-in removes groups and roles an administrator assigned by hand, or that the provisioning step assigned at creation | [No] | This is the defined behaviour of `override_all` (AC2.3), which an administrator chooses per connection. `no_sync`, the default, never re-evaluates (AC2.2). Recorded as a production guideline |
| 6 | [Tampering] | Two concurrent sign-ins of the same account under `override_all` read the direct groups before either writes. Their adds and removes interleave, leaving a set of memberships that neither mapping result lists | [Yes] | The sync takes no lock around the read and the writes (`syncGroups` and `syncRoles`). Through one connection, the results differ only when the provider's answer changed between the sign-ins. Through two connections linked to the same account, they can differ without any change, and the targets of both can remain. The next `override_all` sign-in sets the account to that connection's mapping. Recorded as a residual |
| 7 | [Operational Risk] | A group or role write fails partway and the sign-in fails. The account keeps the attribute and group writes made before the failure, so its access matches neither the old mapping nor the new one | [Yes] | The sync writes attributes, then groups, then roles, and is not atomic (spec, *Failure handling*; AC3.5). Under `override_received` and `override_all` the next successful sign-in corrects the account. Under `no_sync`, groups and roles the sync could not add at creation are not added later. Recorded as a residual |
| 8 | [Lateral Movement] | A compromised provider federated to one organization unit uses the sync to grant access in another unit's applications | [No] | Direct lookups resolve names in the connection's organization unit, and the sync writes only targets assignable in the account's units. A connection reaches only accounts that hold its link |
| 9 | [Denial of Service] | A provider sends a claim with a very large number of group or role names, so each sign-in performs a large lookup and many writes | [Yes] | Each direct mapping resolves its names in one batched lookup per target kind, but neither the sync nor the mapping limits the number of names a claim carries. The provider's own token size limits are the only bound. Recorded as a residual, with a cap on names per claim as the mitigation |
| 10 | [Tampering] | An account is linked to more than one connection under `override_all`. Each sign-in sets the account's groups and roles to that connection's mapping, so it removes what the other connection granted. A malicious or compromised provider linked to the account can remove access another provider granted | [No] | The sync treats every direct membership alike and does not record which connection added it. This is the defined behaviour: the account matches the connection the user last signed in through ([#5745](https://github.com/thunder-id/thunderid/issues/5745), UC-13). It needs a link to the account for each connection. The memberships in AC2.7 and AC2.8 are kept. Recorded as a production guideline |

#### 05: Session values and issued tokens

**Description**

What the sync keeps to the session travels with the sign-in as session values: the attributes under `session_only`, the groups with their ancestors, the roles, and the permissions, which are always session only. In a flow they go to the flow's runtime data, and into the issued tokens as the application's configuration allows. Groups go to the session when the groups mode is `session_only`, when there is no stored account, or when the group store is declarative-only; roles follow the same rule with the role store. The direct federated authentication API (`/auth/oauth/{google,github,standard}/finish`) does not carry session values. Its assertion holds only the subject, user type, organization unit, and assurance.

When a flow saves an SSO session, the session values and the sign-in's external identity are saved in the session's snapshot. A later sign-in that reuses the session replays them, for the same application or another one, and does not run the sync (AC5.7).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Federated sync service | Manager, flow runtime data, token service | The session and the tokens issued to the application |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as Sync service
  participant M as Manager
  participant F as Flow runtime data
  participant T as Token service
  participant APP as Application
  S->>M: session values
  M->>F: attributes, groups with ancestors, roles, permissions
  F->>T: authorization decision and claims
  T->>APP: tokens, as the application's configuration allows
  opt the flow saves an SSO session
    F->>F: save the session values and the external identity in the snapshot
    Note over F,T: a later sign-in that reuses the session replays them, without a sync
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Personal data and authorization decisions |
| Communication medium | [M-IN], then [M-NT] | In process, then the token response |
| Transport security | [TLS] | The token endpoint response |
| Authentication | The application's client authentication at the token endpoint | |
| Accessibility | [Restricted] | The application the user signed in to |
| Authorization and Access Control | The application's token configuration decides which values reach a token | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | Under `session_only` attributes, a provider's value for a mapped attribute overrides the stored value in the session and tokens. An application that trusts a token claim, such as an email, acts on a value the provider asserted and no one verified | [No] | By design, the provider's mapped value wins under `session_only` (spec, *Attributes*), and only mapped attributes are candidates. The server issues the verification claims from stored verification state, not from the provider's value. Recorded as a production guideline: applications rely on the verification claim, not on the contact value alone |
| 2 | [Elevation of Privilege] | Session-only groups, roles, and permissions survive in a refresh token after the provider stops granting them, so access outlives the provider's decision | [Yes] | The sign-in's grants are cached with the refresh token. Renewal re-checks scopes against the cached grants and does not ask the provider again, so access the provider removed lasts until the refresh token expires or is revoked. A scope is dropped earlier when its role or group is deleted or no longer grants the permission. The sync stores no assignment for these, so nothing survives beyond that. The federated entity authorization specification owns the renewal. Recorded as a residual |
| 3 | [Security Risk] | Through the direct federated authentication API, the sync computes the `session_only` values, the mapped groups or roles of a declarative-only store, and the mapped permissions, and the API drops them without reporting it. An administrator who relies on them for authorization sees users without that access | [No] | The result is less access, not more (spec AC5.5). The spec and the user guide document it. Carrying the values through that API's assertion to token exchange is out of scope |
| 4 | [Information Disclosure] | Session attributes the sync returns reach tokens for applications that do not need them | [No] | The application's token configuration decides which attributes reach its tokens, as it does for stored attributes. The sync adds no claim of its own |
| 5 | [Tampering] | A provider's claim that no mapping names, but that has the name of an attribute the application requests, reaches the issued token whenever the account holds no value for that attribute. The provider then sets a token claim the administrator never mapped. Under `session_only` attributes the account stores few attributes, so this can fill most requested attributes, and an application that bases a decision on such a claim acts on a value no mapping admitted | [Yes] | The sign-in's external identity keeps every claim the provider sends, except the subject and token metadata (`setExternalIdentity` in `backend/internal/flow/executor/utils.go`). The auth assertion reads that record last for each requested attribute, after runtime data, the session attributes, and the stored profile (`resolveUserAttributes` in `backend/internal/flow/executor/auth_assert_executor.go`). The fallback never replaces a stored or session value, and fills only attributes the application requests. It skips standard JWT claims and the groups, roles, user type, and organization unit claims. The server recomputes the verification claims, so a provider cannot assert one. The actor is the provider, which the deployment already trusts for the sign-in. Recorded as a residual, with limiting the fallback to mapped attributes as the mitigation, and as a production guideline |
| 6 | [Elevation of Privilege] | A sign-in that reuses an SSO session gets the session values saved when the session was created, so attributes, groups, roles, and permissions the provider has since changed or removed reach new tokens, including tokens for another application | [Yes] | The session executor replays the snapshot's runtime data, and the session values are not among the keys it drops (`requestScopedSnapshotDenyList` in `backend/internal/flow/executor/session_executor.go`). The session's lifetime bounds it, and the next federated sign-in brings current values. An application can ask for a new sign-in with `max_age` or `prompt=login`. Recorded as a residual and as a production guideline |
| 7 | [Privacy Risk] | An administrator chooses `session_only` attributes so that the provider's personal data is not stored, but the SSO session's snapshot in the database holds the provider's claims for as long as the session's record is kept | [Yes] | `session_only` keeps the attributes out of the account, not out of session storage. The snapshot holds the session attributes and the external identity's claims, unmapped ones included (`backend/internal/flow/session/session_context.go`). The session code adds no encryption of its own, so protection at rest is the deployment's database configuration. Recorded as a residual and as a production guideline |

#### 06: Failures, logs, and audit records

**Description**

A refusal from a group or role read or write, or from the mapping lookup, fails the sign-in with `AUTHN-SYNC-1001`. The manager maps it to `AUTHN-MGR-1015`, a flow reports it as `FET-1120`, and the direct API as `AUTHN-FED-1002`. Any other failure is a server error. The sync skips an attribute the account refuses, and logs the attribute name and the reason with the account ID masked, never the value. The group and role services publish an audit event for each membership change the sync makes. The entity service publishes an event when a changed contact attribute loses its verification.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Federated sync service | Logger, group and role services, observability bus | Logs, audit events, and the error the user sees |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as Sync service
  participant L as Logger
  participant G as Group and role services
  participant B as Observability bus
  participant M as Manager
  participant U as User
  S->>L: skipped attribute: name, reason, masked account ID
  S->>G: membership changes
  G->>B: audit event per change
  S->>M: AUTHN-SYNC-1001 on a refused group or role read or write, or mapping lookup
  M->>U: FET-1120 in a flow, AUTHN-FED-1002 on the direct API
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Attribute names, masked account IDs, group and role IDs |
| Communication medium | [M-IN], [M-FS] | In process, then the configured log and event sinks |
| Transport security | Operator's | Sinks are the operator's |
| Authentication | N/A | |
| Accessibility | [Restricted] | Operators and audit readers |
| Authorization and Access Control | Log and audit sink access is the operator's | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Repudiation] | The sync overwrites a user's attributes and no audit record shows the change, when it happened, or which connection caused it, so no one can resolve a dispute over a changed email or name | [Yes] | The sync writes through `entityProvider.UpdateAttributes`. The entity service publishes no audit event for an attribute update, only one for a cleared verification (`entity/service.go`, `UpdateAttributes`). This path never reaches the user service's `user.update` event. Recorded as a residual; the mitigation is an audit event for the sync's attribute write that names the connection |
| 2 | [Repudiation] | The audit events for the sync's group and role changes do not say they came from a federated sync, or which connection's claims caused them, so an investigator cannot tell a sync removal from an administrator's | [Yes] | The group and role services publish an event per change. The event takes its actor from the security context, which a sign-in does not carry, so it records an anonymous actor and no connection (`system/eventbus/audit/actor.go`, `resolveActor`). Recorded as a residual |
| 3 | [Information Disclosure] | The sync logs a skipped or refused attribute with its value, writing personal data into logs | [No] | The sync logs only the attribute name and the reason, and masks the account ID (`logSkippedSyncAttribute`; R7, AC7.1) |
| 4 | [Information Disclosure] | The error a failed sync returns tells the user which group or role lookup failed, or that an account exists and holds a link | [No] | The user sees one sync failure code, or a server error. The detail stays in the server log at debug level |
| 5 | [Denial of Service] | A connection whose mapping lookup keeps failing, or whose store keeps refusing, fails every returning sign-in under `override_all`, locking users out until an administrator acts | [No] | Intended. Failing closed protects access the provider still grants (R3). The failure's log entry holds the reason and an error code, but not the connection. Recorded as a production guideline: monitor the overall sync failure rate |
| 6 | [Operational Risk] | A partial mapping under `no_sync` or `session_only` silently grants less access, and only a warning log shows it | [No] | The partial result only grants less (AC3.3), and the warning names the connection. Monitoring is the operator's |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | The connection API and the declarative loader validate modes. The sync converts received values to their types, and the entity service validates them against the user type's schema |
| 2 | Are rate limits in place where necessary? | [N/A] | The sync runs once per federated sign-in; sign-in rate limiting belongs to the authentication area. Nothing limits the number of names a claim carries (interaction 04, threat 9) |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | The sync writes with the runtime's authority, bounded by the link, the candidate filter, the mapping, and the account's organization units |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The connection API checks permissions on the modes. The sync runs only after the federated provider verifies the response and the manager allows the subject for the application |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | A connection writes only accounts that hold its link, and only targets in the relevant organization units |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | The code changes were reviewed in their pull requests, such as [#7066](https://github.com/thunder-id/thunderid/pull/7066). No separate security review is recorded |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | The repository's CI |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Yes] | The repository's CI. The sync adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Group and role changes are audited without naming the sync or the connection, and attribute writes are not audited (interaction 06, threats 1 and 2). Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | Connection update audits carry no difference, a limitation that predates this feature |
| 15 | Are data in transit and at rest encrypted? | [Yes] | TLS to the provider and on the deployment's listener. Encryption at rest is the deployment's database configuration, including for SSO session snapshots (interaction 05, threat 7) |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The sync handles no secrets and never writes credentials |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | The sync logs no attribute value, and masks account IDs (R7) |
| 18 | Have users been given clear instructions for secure usage? | [Yes] | The user guide describes each mode; see *Production Deployment Guidelines* |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it. Capture the project's defaults and recommendations here, and note what is left to the deployer.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Left to the deployer. The sync adds no store or service of its own |

Resilience details to record:
- High availability requirements: none beyond the account, group, and role stores.
- Disaster recovery requirements: the sync's writes are ordinary account data, covered by the deployment's database backups.
- Backups, frequency, and retention: the deployer's.
- Health checks: none specific to the sync.
- User banners: N/A.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Yes] | The repository's dependency scanning |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Yes] | See *Production Deployment Guidelines* |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | The purpose is to keep the account in line with the provider. The legal basis is the deployer's |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | The sync stores only mapped attributes of the user type, and under `session_only` the account stores only what the user type or provisioning requires. SSO session storage still holds the provider's claims (interaction 05, threat 7) |
| 3 | Is personal data stored securely? | [Yes] | In the account store, like any other attribute |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | The deployer's notice |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | The management API's permissions and the application's token configuration are unchanged |
| 6 | Are data retention requirements considered? | [Partial] | A value the provider stops sending stays until something overwrites it or the account is deleted |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Yes] | Account deletion removes synced attributes. The link is deleted with the account, so a later sign-in through the provider is treated as a new user, and provisions a new account when the flow allows it |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | The deployer's |

## Production Deployment Guidelines

The general guidance is in the [Production Deployment Guidelines](../../docs/content/deployment/production-guidelines.mdx). For federated account sync:

- Map only the attributes the deployment needs from each provider. The mapping is the minimization control (interaction 03, threat 9).
- Map email, mobile, and other contact attributes only from providers trusted to assert them, and have applications rely on the `<attribute>_verified` claim rather than on the contact value alone (interaction 03, threat 3; interaction 05, threat 1).
- Choose `no_sync` for attributes where local edits by the user or an administrator must win over the provider (interaction 01, threat 2).
- Do not map a provider's claim to a privileged group or role. Where a provider must grant one, prefer `session_only`, so the grant is not stored. After a provider's compromise, review the stored groups and roles of the accounts it created (interaction 04, threat 1).
- Before switching a connection to `override_all`, review the accounts linked to it. Their next sign-in removes every direct group and role the mapping does not list, including ones assigned by hand (interaction 01, threat 3; interaction 04, threat 5).
- Restrict connection management permission, and review changes to sync modes and authorization mappings as privileged changes (interaction 01, threat 5).
- Map every provider claim an application needs. Do not add an attribute to an application's token configuration and expect it to stay empty for federated users, because a claim of the same name from the provider fills it when the account holds no value (interaction 05, threat 5).
- Link an account to more than one `override_all` connection only when the last sign-in's provider should decide its groups and roles (interaction 04, threat 10).
- Set the lifetimes of refresh tokens and SSO sessions to how long access may outlive the provider's decision (interaction 05, threats 2 and 6).
- Encrypt the database that holds SSO sessions. `session_only` keeps the provider's attributes out of the account, but the session's snapshot holds them (interaction 05, threat 7).
- Monitor the overall sync failure rate, since the failure log does not name the connection, and the partial-mapping warning, which does (interaction 06, threats 5 and 6).

Defaults to review before production:

| Setting | Default | Secure and privacy-preserving? |
| --- | --- | --- |
| `attributeConfiguration.sync.attributes` | `override_received` | Yes, for mapped attributes only; the provider is authoritative for what the administrator mapped |
| `attributeConfiguration.sync.groupsAndRoles` | `no_sync` | Yes; the sync removes nothing, and later administrative changes stand |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Sync before the flow's last step | In an authentication flow the sync writes as soon as the provider names the account, so a sign-in that fails a later step, such as a second factor, has already written to the account (interaction 02, threat 3) | Accepted. Limited to what the provider's claims already decide for that account. Disallowed subjects are refused before the sync, and so are locked and suspended accounts under the default authentication provider | Revisit if a flow needs its later steps to complete before the account changes. The sync would then run when the flow completes, as the deferred path already does for registration |
| Unmapped claim reaching a token | A claim with the name of a requested attribute and no mapping reaches the token when the account holds no value for it, through the sign-in's external identity (interaction 05, threat 5) | Open. Limited to attributes the application requests and the account does not hold. It never replaces a stored or session value, and the server issues the verification claims | Limit the external identity fallback to attributes with a mapping on the connection (tracking: [#7583](https://github.com/thunder-id/thunderid/issues/7583)) |
| Attribute writes not audited | The sync's attribute writes publish no audit event (interaction 06, threat 1) | Open | Publish an audit event for the sync's attribute write that names the connection and the changed attribute names, without values (tracking: [#7582](https://github.com/thunder-id/thunderid/issues/7582)) |
| Group and role audit events do not name the sync | The events record an anonymous actor and no connection (interaction 06, threat 2) | Open | Carry the connection as the actor, or as the reason, on the sync's writes (tracking: [#7582](https://github.com/thunder-id/thunderid/issues/7582)) |
| Non-atomic writes | A failure partway keeps the writes made before it (interaction 04, threat 7) | Accepted in the spec. The next sign-in corrects the account under `override_received` and `override_all` | Under `no_sync`, an administrator assigns what the sync could not add at creation |
| Concurrent `override_all` sign-ins | The sync takes no lock around its reads and writes, so two sign-ins can interleave, through one connection or two (interaction 04, threat 6) | Accepted. The next `override_all` sign-in sets the account to its connection's mapping | Revisit if accounts linked to several `override_all` connections become common |
| Privileged grants stored at creation | Under `no_sync`, a privileged group or role a compromised provider asserted at creation stays after the compromise ends (interaction 04, threat 1) | Accepted. The administrator's mapping decides the targets, limited to those the mapping resolves in the organization unit | Do not map a provider's claim to a privileged group or role, or use `session_only` for it |
| Session grants outliving the provider's decision | Refresh tokens and reused SSO sessions carry the grants of the original sign-in (interaction 05, threats 2 and 6) | Accepted. The design discussion accepts it for refresh tokens, and a reused SSO session makes the same trade-off. Bounded by the refresh token's and the session's lifetime | Set those lifetimes to the delay the deployment accepts |
| Provider claims in SSO session storage | The session's snapshot holds the provider's claims, also under `session_only` (interaction 05, threat 7) | Open | Keep only the claims later steps need in the snapshot, or encrypt it (tracking: [#7583](https://github.com/thunder-id/thunderid/issues/7583)) |
| Unbounded names per claim | Nothing limits the number of group or role names a claim carries (interaction 04, threat 9) | Open | Cap the names per direct mapping claim, together with the authorization mapping's owners (tracking: [#7584](https://github.com/thunder-id/thunderid/issues/7584)) |
| Companion model missing | The authorization mapping's threats, including direct mappings to privileged targets and refresh carrying session values, have no threat model yet | Open | Write the federated entity authorization threat model |

## Appendix

- References: [federated account sync specification](spec.md), [federated entity authorization specification](../federated-entity-authorization/spec.md), [Add an OIDC provider, Sync](../../docs/content/guides/identity-providers/add-oidc-provider.mdx), [connection API](../../api/connections.yaml), [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html), [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Design discussion: [#5902](https://github.com/thunder-id/thunderid/discussions/5902), and the feature issue [#5741](https://github.com/thunder-id/thunderid/issues/5741).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-17 | Initial threat model, from specification version 0.1. |
| 0.2 | 2026-12-22 | Aligned with specification version 0.2. Added threats for several `override_all` connections on one account, SSO session reuse, and provider claims in session storage. Rated privileged grants stored at creation and session grants at renewal as materializable, and labelled the accepted residual risks. Covered wallet sign-ins, and corrected the concurrent sign-in, account lock, and failure log descriptions. |
