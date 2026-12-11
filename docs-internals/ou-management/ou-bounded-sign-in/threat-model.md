# OU-Bounded Sign-In and Org Switch Threat Model

This model covers signing in to one organization unit in ThunderID and switching a signed-in user between units: how a sign-in's unit is decided (`GET /ou/{ouId}/oauth2/authorize`, `ouId` on `POST /flow/execute`, the Resolve OU executor), how lookups, authorization and SSO reuse are held to that unit, and how the unit token endpoint `POST /ou/{ouId}/oauth2/token`, the `ouId` claim and the B2B flow templates use it.

| Interaction | Built | Where |
| --- | --- | --- |
| 01 Starting a sign-in and fixing its unit | On main | #6303 (merged into the feature branch, then main by #6453) |
| 02 Deciding the unit with Resolve OU | On main | #6303 |
| 03 Finding the user inside the boundary | On main; custom providers receive no unit | #6303, #6200, #6358 (groups) |
| 04 Completing the sign-in and writing the `ouId` claim | On main | #6303 |
| 05 Reusing an SSO session across units | On main | #6303 |
| 06 Creating a user through an application | JIT inside a sign-in on main; placing registrations in the application's unit is design only | #6303; follow-up in #6302 |
| 07 Redeeming a code at the unit token endpoint | On main | #6303; unshare criteria #7087 |
| 08 Switching units with a device secret | On main; device secret issuance is #6227 | #6303 |
| 09 Refreshing a token issued in a unit | Eligibility re-check on main; refresh on the unit endpoint is design only and refused | #6303 |
| 10 Direct authentication APIs and grants that run no flow | Binding to a unit is design only | follow-up in #6302 |
| 11 B2B flow templates | On main | #6647 |

Every claim describes the code at `68b8668c3` (main, 2026-12-01), and `Materializable` describes the system as delivered at that commit. Design that is not merged is named as design and rated nothing `[No]`.

## Overview

A user lives in one organization unit and may be shared into other units; an application lives in one unit and may be shared with others. The rule is that a sign-in lands in exactly one unit where both hold; rows 01.7 and 03.5 record two providers that do not yet see the unit. The unit is decided before or during the sign-in: an unshared application fixes its own unit, a request can name one (the unit path on the authorize or token endpoint, `ouId` when a flow-native application starts a sign-in), and otherwise a Resolve OU node asks for a unit handle before sign-in or offers the units the signed-in user can use. Once the unit is fixed, user lookups return only users the unit owns or is shared with, as the sharing cache reads (03.8), and authorization counts only role assignments made in it when the `Authorization` step runs after the unit is decided (03.4). Before the assertion is issued, the sign-in is refused if it decided no unit or if its user cannot sign in to the one it decided. An SSO session is reused only if its subject may sign in to the unit the new sign-in decided; a sign-in that decided none takes the unit the subject last signed in to, if still eligible there. Switching units runs the client's sign-in flow again: a client redeems a code from the unit's authorize endpoint at the unit's token endpoint, or exchanges a device secret there and the flow runs silently, held to that unit (08.5 records when the tokens do not name it).

The security-relevant shift is that the deployment stops being one pool of users for every application. Before #6303 any user of any unit could sign in to any application, and the organization claims named the user's own unit. Now the unit is a security decision made on every sign-in, from inputs that anonymous callers send (a unit path, a typed handle), and later consumers trust it: the `ouId` claim decides which unit an administrator acts in at the API gate, which role assignments a token's permissions come from, and which tokens unshare revocation reaches. Three things matter most: every path that issues a sign-in must apply the boundary, refusals must not tell anonymous callers which units exist, and anything that skips the sign-in (SSO reuse, device secrets, refresh) must re-check the unit.

Terms. The decided unit is the unit a sign-in lands in; it is fixed when the request or an unshared application set it before the flow ran. The unit endpoints are `/ou/{ouId}/oauth2/authorize` and `/ou/{ouId}/oauth2/token`. The code records the unit when any attribute list the request draws on names `ouId`: the access token's user attributes, or, with `openid`, the ID token and userinfo attributes the scopes or `claims` select (`getRequiredAttributes`). The token names the unit only when the access token's user attributes list `ouId`, and the gate reads nothing else. A refresh token takes its unit from that claim when it is first issued and from the refresh token it replaces on each rotation (`issuingOUID`), so it keeps its unit whatever the new access token names.

Tenancy. Every table is partitioned by `DEPLOYMENT_ID`, so a deployment is the hard line. Inside one, the unit tree is a single namespace: each record has an owning unit (`ENTITY.OU_ID`, `GROUP.OU_ID`, `FLOW.OU_ID`, `IDP.OU_ID`), a role counts where it is assigned (`ROLE_ASSIGNMENT.ASSIGNMENT_OU_ID`), and sharing policies decide what other units see. The SSO session belongs to the subject and the flow, not to a unit: `SESSION` and `SSO_SESSION_CONTEXT` have no unit column, and `SESSION_PARTICIPANT.OU_ID` records the unit each participating application signed in under. Authorization requests, codes and attribute caches in `RUNTIME_STORE` have no unit column; the unit is the `ouId` attribute inside the entry.

The entry points are `GET /oauth2/authorize` and `GET /ou/{ouId}/oauth2/authorize`, `POST /flow/execute` (`ouId` only on a request that starts a sign-in), `POST /oauth2/token` and `POST /ou/{ouId}/oauth2/token`, CIBA and device authorization starts, `GET /flow/meta`, the direct authentication APIs under `/auth/**` and `/register/passkey/**`, and the flow management paths that place a Resolve OU node (API, Console flow builder, import, declarative files, MCP flow tools). Unit IDs on the API are UUIDs, except those a resource file declares; handles are unique among siblings only. The settings the rows cite are listed with their defaults under Production Deployment Guidelines. The feature has no `spec.md`; issue #6302 and pull request #6303 are the design record.

Cross-cutting concerns covered elsewhere: authorization code, refresh and token exchange mechanics in the [OAuth 2.0 Authorization and Core Grants threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/oauth/authorization-and-core-grants/threat-model.md); the logout notification each session participant receives in the [OIDC Back-Channel Logout threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/back-channel-logout/threat-model.md); the SDK contract in the [SDK development threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/threat-model.md), which predates the SDK unit switcher; and, in models under review, client credentials at the unit token endpoint and client admission (M2M access across organization units, #5729), flow sharing and per-unit variables (#7049), permission matching (#7094), roles and token issuance for a unit (#7099), the account-hold check (#5701), device authorization (#6430), SSO session lifecycle (#6364) and tracking (#6960), eventing and audit logs (#6297) and federated account linking (#5565). Three models are raised together with this one: the User sharing threat model (#7282: sharing policies, shares written by flows, the user's unit list, unshare token revocation), the App-native SSO threat model (#7285: device secret issuance and exchange in general; this model owns only the exchange on the unit path) and the Invitation flow threat model (#7284). Rows cite them in short form (user sharing, app-native SSO, invitation). These are trust inputs here, not re-analysed.

No companion model covers the **resource sharing framework** yet, so this model states what it relies on from it: its [visibility resolution](https://github.com/thunder-id/thunderid/blob/main/docs-internals/ou-management/resource-sharing/spec.md#visibility-resolution), which `IsVisible` implements, decides whether a user is shared into a unit (03.1, 04.1). The **SDK unit switcher** (`switchOrganizationUnit` in thunder-id/javascript-sdks#160 and #167) is specified in the [SDK specification](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/spec.md) and analysed in the [SDK threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/threat-model.md), interaction 14; this model relies only on the server's checks, since nothing in an SDK is enforcement (08.1).

## Scope

This model covers:
- Where a sign-in's unit comes from and the refusal of one the application cannot be used from: `boundSignIn` and `unsharedAppOUID` in `flowexec/service.go`, `withPathOU` in `oauth2/authz/init.go`, `ouId` in `flowexec/handler.go` (Interaction 01); the Resolve OU executor and the flow validator's placement rules (Interaction 02).
- Lookups held to the unit, eligibility, unit-scoped authorization and custom providers (Interaction 03); the check before the assertion, the claims a sign-in carries, and how the API gate reads `ouId` (Interaction 04); SSO reuse per unit and participant records (Interaction 05); the unit a user created by a flow lands in (Interaction 06).
- The unit token endpoint for the authorization code (Interaction 07) and the device secret (Interaction 08), and refresh of a token issued in a unit (Interaction 09).
- The direct authentication APIs and the grants that run no flow (Interaction 10), and the three B2B templates of #6647 (Interaction 11).

Out of scope (see the referenced companion models or the owning area):
- Client credentials at `/ou/{ouId}/oauth2/token`, application sharing policies, the unit lookup and client admission refusals on that route, and the `ouId` an M2M token carries. Owned by #5729; this model reuses its middlewares for the user grants.
- Who may share a user, reshare or mandate roles, the user's unit list, unshare revocation, and shares written by flows. Owned by the User sharing threat model.
- Device secret issuance, storage in clients and exchange on `/oauth2/token`, and posted session data. Owned by the App-native SSO threat model.
- Recovery and onboarding flows, and the invitation flow (Invitation flow threat model). Holding them to a unit is a follow-up in #6302.
- Which flow an application binds and which flows a unit may use. Owned by application management and flow sharing (#7049); the bound flow is a trust input here. Changes carried only in the cloud distribution's repositories are out of scope.
- Publication of flows and applications from the control plane to the data plane, where sign-in runs, and unit creation, moves and deletion outside a flow. Owned by the control plane specification and unit management.
- AuthZEN evaluation at `/access/**`, gated by the direct auth secret and not narrowed per unit. Owned by #7099.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    USER[End user and browser]
    APP[Client application<br/>redirect, flow-native, SDK switcher]
    ANON[Anonymous caller<br/>public client_id]
    IDP[Unit's federated IdP]
    EXTISS[External token-exchange issuer]
    RS[Resource server reading ouId]
  end
  subgraph Deployer ["Deployer controlled"]
    DECL[Declarative files and import]
    CUSTOM[Custom REST authn provider]
    CFG[Deployment configuration]
    HOST[Embedded host OU provider]
    TRUST[Trusted issuer]
  end
  subgraph Trusted ["Trust boundary: ThunderID data plane"]
    GATE[Gate sign-in pages]
    META["/flow/meta"]
    VERS[Flow version history<br/>restore skips the validator]
    BUILDER[Console flow builder<br/>B2B templates, MCP flow tools]
    AZ["/oauth2/authorize and /ou/ouId/oauth2/authorize"]
    FX["/flow/execute"]
    TOK["/ou/ouId/oauth2/token<br/>client auth, unit lookup, admission, grant gate"]
    BARE["/oauth2/token"]
    DIRECT["/auth/** direct APIs<br/>direct auth secret"]
    AUTHN[Authentication service]
    FES[Flow execution service<br/>boundSignIn]
    ENG[Flow engine<br/>boundary per node]
    EXE[Executors<br/>Resolve OU, credentials, OIDC,<br/>Authorization, Session, AuthAssert,<br/>Provisioning, OU, Role]
    OUP[OU provider<br/>IsEligibleOU]
    ENT[Entity service<br/>keepInOU]
    SHR[Sharing service<br/>visibility cache]
    SSO[SSO session service<br/>reuseOU, participants]
    AUTHZ[Authorization and role service]
    VAL[Flow validator]
    GATEAPI[API gate<br/>ouId from token]
    REV[Revocation deny list]
    BUS[Event bus with audit sink,<br/>observability]
    DB[(Entity, session, participant,<br/>code and attribute cache stores)]
  end
  USER --> AZ
  USER --> GATE --> FX
  GATE --> META --> DB
  ANON --> AZ & META
  APP --> FX & TOK & BARE & DIRECT
  AZ & FX & TOK & BARE --> FES
  FES --> ENG --> EXE
  EXE --> OUP --> ENT --> SHR
  EXE --> SSO & AUTHZ
  EXE -->|federated sign-in| IDP
  EXE -.->|users the store does not hold| CUSTOM
  DIRECT --> AUTHN --> ENT
  DECL & BUILDER --> VAL
  BUILDER --> VERS
  BARE -->|refresh re-check| OUP
  TOK & BARE --> REV
  GATEAPI --> REV
  EXTISS -->|subject token| BARE
  TRUST -.->|tokens carrying ouId| GATEAPI
  OUP -.->|embedder supplies its own| HOST
  VAL & ENT & SSO & VERS --> DB
  TOK & BARE --> BUS
  CFG -.-> TOK
  APP -->|token with ouId| GATEAPI & RS
```

The trust boundary sits at the data plane's edge. What crosses it that is new for this feature is the unit a caller asks for: a path segment, a start-request field, a typed handle or a pick, all from parties that hold at most a public `client_id`. Inside, the flow execution service turns that into the runtime value `ouId` and a sign-in boundary on each node's context, which the OU provider, entity service, session service and authorization services read. The custom REST provider and declarative files sit with the deployer. A resource server that reads `ouId` is outside the boundary and trusts the claim.

### Components

| Component | Task |
| --- | --- |
| `withPathOU` (`oauth2/authz/init.go`), `HandleFlowExecutionRequest` (`flowexec/handler.go`) | The first puts the sanitized `ouId` path value on the request context without looking it up, so a missing unit is refused exactly like one the application cannot be used from. The second accepts `ouId` only on a request that starts a sign-in by application (`FES-1026` otherwise) |
| `boundSignIn` (`flowexec/service.go`) | Runs at every sign-in start (authorize, CIBA, device authorization, `/flow/execute`, silent device secret flow). Checks a named unit with `IsEligibleOU` (`FES-1028` for a unit that is missing or not usable), else fixes an unshared application's own unit, and writes `ouId` with the `ouFixed` mark |
| Flow engine (`engine.go`), `ouResolverExecutor` | The engine puts the sign-in boundary (unit, application, signed-in subject) on each node's context, and `dropRefusedSignIn` drops the user, assertion and session handle of a sign-in the boundary refused. Resolve OU skips when the sign-in already decided a unit, else resolves one by strategy (02) |
| OU provider (`ou/provider.go`), entity service (`entity/service.go`) | `IsEligibleOU`: with a signed-in user the store holds, the user's own unit or a unit it is shared into, kept where the application is usable; otherwise only whether the application is usable there. `GetEligibleOUs` lists only for a signed-in user (`OU-1020` otherwise). With a fixed unit, `IdentifyEntity`, `ResolveLinkedAccounts`, `GetLinkedEntities` and `GetTransitiveEntityGroups` keep only what the unit owns or is shared with; without one they run deployment-wide |
| `refuseOutsideSignInBoundary` (`auth_assert_executor.go`) | Refuses the assertion of a sign-in that decided no unit (`FET-1124`) or whose user cannot sign in to it (`FET-1122`), after the account-hold check |
| SSO session service (`flow/session/service.go`) | `reuseOU` decides whether a sign-in may reuse a session and which unit it follows; participant rows record the unit; snapshots never store `ouId`; `Terminate` ends the session for every participant |
| Unit token endpoint chain (`oauth2/token/init.go`) and grant handlers | Client authentication, `AccessingOUMiddleware` (unit lookup), `ClientOUAdmissionMiddleware` (client usable from the unit), then the grant gate: client credentials, authorization code and device secret token exchange only. `issueTokens` redeems there only a code that recorded that unit; `verifyStillInIssuingOU` re-checks a refresh token's unit on `/oauth2/token` |
| Flow validator (`flow/mgt/validator.go`) | Refuses a Resolve OU reachable from a Session node inside the same flow (`FLM-1044`), a `prompt` node without `parentOuId` in a sign-in flow, and a `VARIABLES` node no Resolve OU precedes; same validator for API, import, declarative and MCP saves; restoring a version skips it (02.5) |
| API gate (`system/security`) | Takes `ouId` from a self-issued access token of any audience (an ID token or a flow assertion does not pass), or from a configured trusted issuer's token, as the caller's unit, and refuses a self-issued token carrying an `idp` claim. On the data plane it refuses a token that names no unit (`LacksOrganizationUnit`) on any non-public route that needs a permission, unless the token carries root `system`. A route that needs no permission, such as `/users/me/**`, returns before the check, and a public path such as `/flow/execute` leaves the decision to its service |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| User in a unit | A user the unit owns or that is shared into it, signing in or switching | None over this feature; signs in |
| User of another unit | Holds a valid account somewhere in the deployment but is neither owned by nor shared into the target unit | Its own credentials only |
| Anonymous caller | Holds a public `client_id`; sends unit paths, start requests and typed handles | None |
| Client application | Redirect, flow-native or public SPA with the SDK switcher; chooses the unit a request names; may join a session another application started | Its client credentials, if confidential; identified only, if public |
| Holder of a stolen device secret, code or refresh token | Presents it at the token endpoints | Whatever the artifact carries |
| Unit administrator | Administers its unit's applications, flows, sharing and variables | `org` permissions in its unit |
| Flow designer | Places Resolve OU, picks strategies, `provisioningOU`, CALL nodes and where `Authorization` sits; through the Console, the API, import, declarative files or MCP flow tools | `FlowCreate` and `FlowUpdate` in the flow's unit: `org` on the data plane, `system:flow:*` on the control plane |
| Unit's federated IdP or custom authentication provider | The IdP authenticates users for a unit through a connection its variable selects; a REST provider answers for users the entity store does not hold | Trusted by that unit's flow; deployment configuration |
| Direct API caller | Backend holding the deployment's direct auth secret | The secret |
| External or trusted token issuer | An issuer registered for token exchange, or the configured trusted issuer whose tokens the gate accepts | Registration for token exchange; operator configuration for the trusted issuer |
| Resource server reading `ouId` | Serves a tenant by the token's `ouId` claim, validated locally or by introspection | None in ThunderID; trusts the claim |
| Operator or embedding host | Deployment configuration, declarative files, schema upgrades, the direct auth secret; a host running the engine as a library may supply its own providers | Deployment access or the host process |

#### Entitlement matrix

| Actor | Sign in to X's unshared application | Sign in to a shared application in X | Name the unit | Switch into X | Refresh in X after losing X | Change where sign-ins land |
| --- | --- | --- | --- | --- | --- | --- |
| User in X | [Yes] | [Yes] | [Yes], refused where not eligible | [Yes], through a client usable from X | [No] when the refresh token records X; [Yes] otherwise (09.1) | [No] |
| User of another unit | [No] | [No] | [Yes], refused (`FES-1028`, `FET-1122`) | [No] | [No] | [No] |
| Anonymous caller | [No] | [No] | [Yes], refused without an account there (01.2) | [No] | [No] | [No] |
| Client usable from X | [No] | [No] | [Yes], for its own requests | [Yes], for its signed-in users who are in X | [No] | [No] |
| Client not usable from X | [No] | [No] | [Yes], refused (`unauthorized_client`) | [No] | [No] | [No] |
| Holder of a stolen device secret | [No] | [No] | [Yes], in the switch path | [Yes], every unit the user is in where the client is usable, until the session ends (08.2) | [Yes], as the user would (09.1) | [No] |
| Unit administrator of X | As a user in X | As a user in X | As a user in X | As a user in X | As a user in X | [Yes], X's own applications, flows and variables |
| Flow designer | [No] | [No] | [Yes], among units the user and the application are eligible for (01.3, 02.3) | [No] | [No] | [Yes], by where Resolve OU and `Authorization` sit (02.4, 03.4) |
| Operator | [No] | [No] | [No] | [No] | [No] | [Yes], configuration and declarative files |
| Direct API caller | [No]; its calls are not held to a unit | [No] | [No] | [No] | [No] | [No] |
| Unit's federated IdP | [Yes], as an account of X that holds its link, or a new one (11.3) | [Yes], the same | [No] | [No] | [No] | [No] |
| User of a custom REST provider | [Yes], wherever the application is usable (03.5) | [Yes], wherever the application is usable (03.5) | [Yes] | [Yes] (03.5) | [Yes] (03.5, 09.1) | [No] |
| Trusted issuer, when configured | [No] | [No] | [Yes], at the API gate, for its own tokens (04.7) | [No] | [No] | [No] |
| External token-exchange issuer | [No] | [No] | [Yes], at resource servers that read `ouId` (10.2) | [No] | [No] | [No] |

A stolen access token carries the unit's entitlements until it expires, and the gate learns of a revocation within 60 s. The cells for a token that names no unit follow the gate rule in the Components table (04.4).

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Resource sharing framework | `IsVisible` and `IsSharedWith` answer whether a user is shared into a unit and whether an application is usable from it. Answers are cached per node in `SharingVisibilityCache` and cleared only by a policy write on that node (#5462). Specified in the framework's [Visibility resolution](https://github.com/thunder-id/thunderid/blob/main/docs-internals/ou-management/resource-sharing/spec.md#visibility-resolution) and [Listing by OU](https://github.com/thunder-id/thunderid/blob/main/docs-internals/ou-management/resource-sharing/spec.md#listing-by-ou) |
| Application admission | `IsClientAccessibleFromOUByEntityID`, `IsClientShared` and `IsOAuthClientAccessibleFromOU` in the inbound client service. Owned by #5729 |
| SSO session store | Sessions, checkpoints and `SESSION_PARTICIPANT` rows, whose `OU_ID` is part of the primary key. Owned by #6364 and #6960 |
| Device secret; SDKs | A JWT typed `sso-session+jwt` carrying `sub` and session handles, validated by `ValidateDeviceSecret`, owned by the App-native SSO threat model. The SDKs' `switchOrganizationUnit` and unit switcher (JavaScript, iOS, Android) are not enforcement |
| Unit's federated IdP; custom REST authentication provider | The IdP is selected per unit by a `VARIABLES` node (#7049) and authenticated by the OIDC connection. The REST provider answers for users the store does not hold and receives no unit |
| Token revocation | The deny list and the unit criteria an unshare writes (#7087), read at redemption and refresh while `oauth.token_revocation.enabled` is true. Owned by the OAuth core model and the User sharing threat model |
| Event bus and observability | `token.issue` goes on the event bus (`internal/system/eventbus`), where `audit.enabled`, true by default, subscribes the stdout sink. Publication is best effort (`eventbus.TryPublish`). Token events with `accessing_ou_id` go to observability, off by default. Owned by #6297 |

## Threats and mitigations

### Out-of-scope interactions and risks

- Theft of a device secret, session handle, code or refresh token as such. Owned by the App-native SSO threat model and the OAuth core model; this model rates only what the unit path adds (08.2).
- The sharing framework's own correctness: "the user is shared into the unit" is taken from `IsVisible` as given.
- A malicious operator, database writer or embedded host, who can change units, shares or flows directly.
- The client's handling of `state` and PKCE; 01.6 relies on it and does not analyse it.
- Visibility of shared resources, including the applications and flows a unit can use, is cached per node, so a change reaches other nodes after the cache period. Owned by #5462.
- Where a registration flow places a new account (the `promptAll`, `prompt` and `caller` placement modes). It is the flow designer's choice and predates this feature; holding registration to a unit is planned under #6302.
- The direct authentication APIs, which authenticate a user with no flow, so the unit boundary does not apply to them. The holder of the deployment's direct auth secret is trusted for every unit.

### Interactions

#### 01: Starting a sign-in and fixing its unit

**Description**

Every sign-in start runs `boundSignIn`: the authorize endpoints, CIBA, device authorization, `/flow/execute`, `prompt=none` and the silent flow behind a device secret. The unit comes from the request context (`GetAccessingOUID`), set by `withPathOU` on `/ou/{ouId}/oauth2/authorize`, by `ouId` on a `/flow/execute` request that starts a sign-in by application (`FES-1026` on any other request), or by `AccessingOUMiddleware` on the unit token route (08). A named unit is checked with `IsEligibleOU` before any step runs; a missing unit is refused like an unusable one, with `FES-1028`, which the authorize endpoints return as `unauthorized_client` with `OUAccessRefusal` to the validated redirect URI. With nothing named, `unsharedAppOUID` fixes an unshared application's own unit, and a shared application starts undecided. On CIBA and device authorization the person who approves decides the unit, not the device that asked (#6430 owns those starts).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| User agent, client application, anonymous caller | `withPathOU`, `HandleFlowExecutionRequest`, `boundSignIn`, OU provider | Flow runtime `ouId`, `ouFixed`, the authorization request |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Browser or client
  participant A as Authorize or flow handler
  participant F as flowexec boundSignIn
  participant P as OU provider
  C->>A: GET /ou/X/oauth2/authorize, or POST /flow/execute with ouId X
  A->>F: start the sign-in flow, accessing unit X on context
  F->>P: IsEligibleOU(application, X)
  alt X missing or application not usable from X
    P-->>F: false or client error
    F-->>A: FES-1028
    A-->>C: unauthorized_client to the redirect URI, or FES-1028
  else usable
    F->>F: runtime ouId X, ouFixed
    A-->>C: sign-in page or first step
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | A unit ID and the fact that an application can be used there |
| Communication medium | [M-NT], [M-IN] | Request over the network, then in process |
| Transport security | [TLS] | Deployment listener |
| Authentication | None at this step; client identification by `client_id`, flow secret or attestation on `/flow/execute` | |
| Accessibility | [Public] | Both routes are public paths |
| Authorization and Access Control | `IsEligibleOU` before any step; `FES-1026` refuses a unit outside a sign-in start | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 01.1 | [Elevation of Privilege] | A caller names a unit the application is not shared with, and the sign-in lands there, giving tokens that name a customer unit the application has no standing in | [No] | `boundSignIn` (`flowexec/service.go`) asks `IsEligibleOU` (`ou/provider.go`), which answers from client admission, before any step runs; refusal is `FES-1028`. The assertion checks again (04.1) (#6303) |
| 01.2 | [Information Disclosure] | An anonymous caller holding a unit ID reads the unit's name, handle, description, logo and policy links from `GET /flow/meta?type=OU`, learns from `FM-1003` that an ID names no unit, and reads an application's owning unit from `type=APP` | [Yes] | **Accepted.** Whether a unit exists, and its display metadata, are a low-impact disclosure, bounded by knowing a UUID. `populateOUMetadata` (`flowmeta/service.go`) answers on a public path for any existing unit, which undoes the equal refusal the unit endpoints give; the default unit's ID is the same in every deployment |
| 01.3 | [Tampering] | A later request in the flow, or a header or query parameter, replaces the unit the start fixed | [No] | No request input reaches runtime `ouId` after the start: `HandleFlowExecutionRequest` (`flowexec/handler.go`) accepts `ouId` only on a request that starts a sign-in by application (`FES-1026`), and Resolve OU skips when a unit is decided. A flow step can still overwrite it (an HTTP request step's `responseMapping`, `OUExecutor`, a replayed checkpoint saved before #6303); the assertion then admits only an eligible unit (04.1) |
| 01.4 | [Elevation of Privilege] | A shared application's sign-in names no unit and its flow never decides one, so it signs a user in with no unit and deployment-wide authorization | [No] | `refuseOutsideSignInBoundary` (`auth_assert_executor.go`) refuses the assertion of a sign-in that decided no unit (`FET-1124`) (#6303) |
| 01.5 | [Operational Risk] | Upgrading to #6303 breaks working sign-ins: a shared application on the shipped `default-flow`, which has no Resolve OU, fails with `FET-1124`, child-unit administrators cannot sign in to the Console, which is not shared with them, and a flow with Resolve OU reachable from a Session node is refused on save, import and declarative load | [Yes] | **Accepted.** Breaking changes chosen in #6303 and documented in the sign-in guide (#6465 was one such failure). Operators follow the upgrade steps in the guidelines (tracking: #6302, "Sharing the Console with child units") |
| 01.6 | [Security Risk] | A link sends a victim who belongs to several units to `/ou/{ouId}/oauth2/authorize` for a real client, steering the sign-in into a unit the link's author chose | [Yes] | **Accepted.** It lands only where the victim is eligible, and a client that checks `state` and holds the PKCE verifier rejects a response it did not ask for (RFC 6749 §10.12, RFC 9700 §4.7). The Gate does not show the decided unit (05.2); applications show it from `ouId` |
| 01.7 | [Security Risk] | An embedder supplies its own OU provider, which cannot read the sign-in boundary because it is carried under an internal context key, so its eligibility answers ignore the user or the unit | [Yes] | **Open.** `boundSignIn` and the assertion call the host's `IsEligibleOU` as they would the built-in one; the unit endpoints are off for an embedder by default (`server.enable_ou_qualified_endpoints`). Pass the boundary through the provider interface; until then embedders keep the built-in provider (tracking: to file) |
| 01.8 | [Denial of Service] | Cheap requests cost work with no limit: an oversized `ouId` or start body, each Resolve OU pick, each device secret switch (a silent flow), and direct API calls | [Yes] | **Bounded.** A pick costs one child query and one cached eligibility check, a switch needs a valid device secret, direct calls need the secret, and the token endpoint's form parse stops at Go's 10 MB limit. The missing `/flow/execute` body cap is app-native SSO 01.6. There is no rate limiter: cap bodies and limit these routes at the ingress or gateway |
| 01.9 | [Information Disclosure] | An anonymous user at a Resolve OU prompt learns which units exist and where they sit from the answer to a typed handle (`FET-1029` or `FET-1123`), a typed ID (`FET-1029`, `FET-1121` under another parent, `FET-1075` outside the parent) or `promptAll` (`FET-1030`) | [Yes] | **Accepted.** Whether a unit exists is a low-impact disclosure, bounded by guessing a direct child's handle or knowing a UUID; nothing is listed before sign-in (02.1). The clear message for a typed handle was chosen in #6303, and the distinct answers for typed IDs are accepted with it |
| 01.10 | [Denial of Service] | Anonymous authorize requests that name a unit the application cannot be used from each leave a stored authorization request behind | [Yes] | **Open.** `startAuthorizationFlow` (`oauth2/authz/service.go`) stores the request before the flow starts, and the `FES-1028` branch does not clear it, so each refused probe holds one entry for `oauth.authorization_request.validity_period` (3600 s). Clear the request on the refusal (tracking: to file) |

#### 02: Deciding the unit with Resolve OU

**Description**

`Execute` on `ouResolverExecutor` skips when the sign-in already has `ouId`; otherwise it follows `resolveFrom`. **prompt** needs `parentOuId` in sign-in flows (validator). Before sign-in it accepts a unit ID below the parent (`IsParent`) or, with `directChildrenOnly`, a typed `ouId` or `ouHandle` of a direct child (`selectDirectChild`); either pick must pass `applicationUsableFromOU`. After sign-in it offers only the units the user is eligible for (`GetEligibleOUs`) at or below `parentOuId`: one candidate is taken, several are offered as handle paths, none ends the sign-in with `FET-1122`, and a pick must match an offered label. **promptAll** accepts any existing unit ID with no application check. **caller** takes the unit of the caller's token. Before sign-in no list is returned, and no public route lists a unit's children. The validator refuses a Resolve OU reachable from a Session node (`validateOUResolverPlacement`) and a `VARIABLES` node that no Resolve OU precedes.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user, flow designer | `ouResolverExecutor`, OU provider, flow validator | Runtime `ouId`; the unit tree's names |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as End user
  participant R as Resolve OU executor
  participant P as OU provider
  alt before sign-in, typed handle h
    U->>R: handle h
    R->>P: direct child of parentOuId with handle h, IsEligibleOU(application, child)
    alt no such child
      R-->>U: FET-1029, ask again
    else application not usable there
      R-->>U: FET-1123, ask again
    else usable
      R->>R: runtime ouId child
    end
  else after sign-in
    R->>P: GetEligibleOUs(application, subject)
    alt none within parentOuId
      R-->>U: FET-1122
    else one
      R->>R: runtime ouId decided
    else several
      R-->>U: SELECT of handle paths
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Unit handles and handle paths; a signed-in user sees only units it is eligible for |
| Communication medium | [M-NT], [M-IN] | Flow step over the network |
| Transport security | [TLS] | Deployment listener |
| Authentication | None before sign-in; the signed-in subject after | |
| Accessibility | [Public] | `/flow/execute` |
| Authorization and Access Control | Pick checked against the parent and the application; post-sign-in options from eligibility only | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 02.1 | [Information Disclosure] | A pre-sign-in prompt lists the units an application can be used from, revealing customers to anyone | [No] | `GetEligibleOUs` (`ou/provider.go`) returns `OU-1020` without a signed-in user, so `eligibleOUs` offers nothing before sign-in; the tree mode returns only `parentOuId`; `/organization-units/**` is not a public path (`permissions.go`) |
| 02.2 | [Elevation of Privilege] | The user picks a unit outside the parent, or one the application cannot be used from, and the sign-in proceeds there | [No] | `IsParent` or `selectDirectChild` (`FET-1075`, `FET-1121`) and `applicationUsableFromOU` (`FET-1123`) in `ou_resolver_executor.go` run before credentials; after sign-in only labels built from `GetEligibleOUs` are accepted (`FET-1029`); the assertion checks again (04.1) |
| 02.3 | [Elevation of Privilege] | A flow designer places `promptAll` or `caller` in a sign-in, letting the user name any unit or taking the unit from a token on the request | [No] | The strategy decides only where the sign-in tries to land. `refuseOutsideSignInBoundary` (`auth_assert_executor.go`) admits only a unit the application is usable from and the user is in, as membership reads when the assertion runs (04.1). Shares written by flows are owned by the User sharing threat model |
| 02.4 | [Tampering] | A flow is saved with a Resolve OU after Save or Load Session, which a reused session skips, so the sign-in ends with no unit or a stale one | [No] | `validateOUResolverPlacement` (`flow/mgt/validator.go`) refuses a Resolve OU reachable from a Session node inside the same flow definition (`FLM-1044`) on every save path. A CALL target is not followed, and a sign-in that reaches the assertion with no unit that way is refused (`FET-1124`). Restoring a stored version is not a save (02.5) |
| 02.5 | [Tampering] | Restoring a flow version brings back a definition the validator now refuses, such as Resolve OU after a Session node, a `prompt` without `parentOuId`, or a registration role node without `roles` | [Yes] | **Accepted.** Restore predates the flow validator and has never called it, and what it can bring back stays inside the run-time checks. A `prompt` resolver without `parentOuId` errors in a sign-in flow before the user is known; after sign-in it offers every unit the user is eligible for, not only those under a parent (`withinParentOU`), which widens the choice and not the access. `assignNamed` errors without `roles`, and the assertion refuses a sign-in with no eligible unit. `restoreFlowVersion` (`flow/mgt/service.go`) does not run `ValidateFlowDefinition`; up to `flow.max_version_history` (10) versions are kept |

#### 03: Finding the user inside the boundary

**Description**

With a fixed unit (`signInOU`), `IdentifyEntity` searches the store (`SearchEntities`, at most `MaxPageSize` 100 matches) and `keepInOU` keeps entities the unit owns or, for a shareable category, is shared with (`IsVisible`); agents count in their own unit only. `ResolveLinkedAccounts` and `GetLinkedEntities` filter link holders the same way, and `GetTransitiveEntityGroups` keeps only groups the unit owns. Without a fixed unit the lookups are deployment-wide, and the unit is checked after sign-in. Attributes a user type marks unique are checked against every entity in the deployment (`ValidateEntityUniqueness` with `store.IdentifyEntity` in `entity/service.go`); the shipped `person` type marks `username` and `email`. The `Authorization` step passes runtime `ouId` to the evaluation, so only role assignments made there count; with no unit it counts every unit. A connection's authorization mapping adds session-only grants (03.7). The REST provider is given no unit (03.5).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Credentials and federated executors | Entity service, sharing service, OU provider, authorization engine | Which account signs in; which roles count |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant X as Credentials executor
  participant E as Entity service
  participant S as Sharing service
  X->>E: IdentifyEntity(username), boundary unit X, up to 100 store matches
  E->>S: IsVisible(user, X) for each match not owned by X
  alt no match in X
    E-->>X: not found, FET-1001 before the password
  else several matches in X
    E-->>X: ambiguous, refused before the password
  else one match in X
    E-->>X: entity ID, credential checked
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Credentials are checked here |
| Communication medium | [M-IN], [M-DB] | In process and to the entity and sharing stores |
| Transport security | [Not Encrypted] | In-process calls inside the trust boundary |
| Authentication | The credentials or federated assertion of the step | |
| Accessibility | [Internal] | |
| Authorization and Access Control | `keepInOU`; unit-scoped role assignment counting | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 03.1 | [Spoofing] | In a sign-in fixed to unit X, an account of another unit with the same username is found and authenticated | [No] | `IdentifyEntity` with a fixed unit keeps only entities X owns or is shared with (`keepInOU` in `entity/service.go`), before any credential check, so a username used in another unit still identifies one user in X |
| 03.2 | [Information Disclosure] | Without a fixed unit, a user of another unit is found, the password is checked, and only then refused (`FET-1122`, or `FET-1124` when the flow decides no unit), so the refusal confirms the account and its password to whoever typed them | [Yes] | **Accepted.** Deployment-wide lookup without a fixed unit was chosen in #6303. Account lockout limits guessing per identity; there is no rate limiter. Flows that name the unit or pick it before sign-in avoid it |
| 03.3 | [Operational Risk] | A lookup in a fixed unit reads at most 100 deployment-wide matches before filtering, so a user of X is missed when more than 100 users share an identifying attribute their user types leave non-unique | [Yes] | **Open.** `searchInOU` (`entity/service.go`) filters after the store's page, and a miss fails closed as "not found". Filter by unit in the store query (tracking: to file) |
| 03.4 | [Elevation of Privilege] | Role assignments and groups the user holds in other units count toward the token's permissions and its `roles` and `groups` claims | [No] when `Authorization` runs after the unit is decided | The evaluation carries runtime `ouId` (`buildAccessEvaluationsRequest` in `authz_executor.go`), `GetUserRoles` falls back to the sign-in's unit, and `GetTransitiveEntityGroups` (`entity/service.go`) keeps only groups the decided unit owns (#6358). A step before Resolve OU counts every unit, and one before a Session node does not run again on reuse. Its place is the flow designer's choice; the shipped SSO template puts it after both |
| 03.5 | [Elevation of Privilege] | A user of a custom REST provider, which the entity store does not hold, lands in any unit the application can be used from, because the provider is not told the unit and eligibility falls back to the application | [Yes] | **Open.** The REST provider receives no unit (`restprovider`), and `IsEligibleOU` (`ou/provider.go`) checks only the application for such a user. `authn_provider.rest.enabled` ships false. Pass the unit to the provider (tracking: to file) |
| 03.6 | [Spoofing] | A unit's federated IdP asserts the subject or email of another unit's user, and the sign-in links to or becomes that user | [No] | Link holders are filtered to the fixed unit (`ResolveLinkedAccounts` in `entity/service.go`), and provisioning resolves a federated identity only through its link (`resolveExistingEntity` in `provisioning_executor.go`), so JIT creates a new holder in the unit instead (#5565 owns linking) |
| 03.7 | [Elevation of Privilege] | A federated connection's authorization mapping grants session-only groups, roles and permissions that come from the connection's unit, and a sign-in that lands in another unit carries them | [Yes] | **Open.** `ResolveDirectAuthorizationTargets` (`idp/service.go`) resolves a mapping only to roles the connection's unit owns or is shared, and groups and resource servers it owns; `FilterRolesAssignableInOU` keeps mapped roles only where assignable in the decided unit. Mapped groups reach the `groups` claim, and mapped permissions the scopes, without a comparison to the decided unit. Limit mapped roles, groups and permissions to the decided unit (tracking: #6302, "IdP-mapped roles") |
| 03.8 | [Elevation of Privilege] | After a user's share into X is removed, a node with stale cached visibility still completes the user's sign-in, reuse or refresh in X | [No] | The units a user is shared into are read from the stored policies on every check (`EntityOUs` in `entity/service.go`), so the assertion, `reuseOU` and the refresh grant refuse at once (user sharing 04.4). A fixed-unit lookup (`keepInOU`) reads the cache, so a stale node still checks the credential first |

#### 04: Completing the sign-in and writing the `ouId` claim

**Description**

`AuthAssertExecutor` runs `refuseOutsideSignInBoundary` after the account-hold check: no `ouId` is `FET-1124`, and `IsEligibleOU` with the subject set must admit the unit, else `FET-1122`. On either refusal `dropRefusedSignIn` drops the user, assertion and session handle. `appendOUDetailsToClaims` writes `ouId`, `ouName` and `ouHandle` of the decided unit (not the user's home unit) into the assertion and the attribute cache the code points to, for the names the requested attribute lists hold (Overview); a profile attribute of the same name is never copied. Userinfo returns the claims from that cache when its attributes list them; introspection returns a fixed field set with no unit (`IntrospectResponse`). The server attempts to publish `token.issue` with the client, subject and grant type but no unit, for requests that reach the token service; the event is dropped when the 1024-event queue is full and unread when `audit.enabled` is off. Observability, off by default, adds `accessing_ou_id` for unit endpoint requests.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Sign-in flow | `AuthAssertExecutor`, OU provider, token builder | Assertion, code attributes, `ouId` claim, gate security context |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as AuthAssertExecutor
  participant P as OU provider
  participant G as Engine
  A->>A: hold check
  alt no runtime ouId
    A-->>G: FET-1124
    G->>G: dropRefusedSignIn
  else ouId X
    A->>P: IsEligibleOU(X, application, subject)
    alt not eligible
      A-->>G: FET-1122
      G->>G: dropRefusedSignIn
    else eligible
      A-->>G: assertion with ouId X when listed
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The assertion is a credential for a code |
| Communication medium | [M-IN], [M-NT] | In process, then to the client in the code response |
| Transport security | [TLS] | |
| Authentication | The steps of the flow | |
| Accessibility | [Restricted] | Delivered to the client that started the request |
| Authorization and Access Control | `refuseOutsideSignInBoundary`; reserved `ouId` claims | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 04.1 | [Elevation of Privilege] | A user who is in none of the units a sign-in may land in reaches its assertion step and receives an assertion | [No] | `refuseOutsideSignInBoundary` (`auth_assert_executor.go`) runs before the assertion is built: the user must be owned by or shared into the decided unit and the application usable from it (`entityEligibleOUs` in `ou/provider.go`), else `FET-1122` (#6303) |
| 04.2 | [Elevation of Privilege] | A share removed between Resolve OU and the assertion still lets the sign-in complete in the old unit | [No] | Eligibility is not carried from earlier steps: `refuseOutsideSignInBoundary` (`auth_assert_executor.go`) calls `IsEligibleOU` again at completion, which reads the user's shared units from the stored policies (03.8). Application admission is read through the per-node visibility cache (#5462), and a user moved between units is subject to 04.8 |
| 04.3 | [Information Disclosure] | A refused sign-in still returns the user, assertion or session handle to the client or to a calling flow | [No] | `dropRefusedSignIn` (`engine.go`) clears them for `FET-1122` and `FET-1124`, so the authorize callback and the device secret exchange receive only the error. A session already saved in the same execution stays until it expires and is reused only where its subject is eligible (05.1) |
| 04.4 | [Spoofing] | A token names the user's home unit, or no unit, so the gate or a resource server acts in the wrong tenant | [Yes] | **Accepted.** When listed, the claim is the decided unit (`appendOUDetailsToClaims`); token exchange (10.2) and a trusted issuer (04.7) are other sources. A token names the unit only if the application's access token attributes list `ouId`; the default list does not, the Console's does. Without it the gate refuses the token on permissioned routes unless it carries root `system` (Components), and a resource server that introspects never sees a unit. The optional claim was accepted in #6303; its consequences (07.4, 08.5, 09.1) are accepted with it until it is mandatory (tracking: #6302, "Making `ouId` a mandatory access token claim") |
| 04.5 | [Repudiation] | A sign-in or switch refused at the boundary or by the unit token endpoint's unit lookup and client admission, and the unit a successful sign-in landed in, leave no audit record | [Yes] | **Accepted.** Not yet implemented. No sign-in event exists, `token.issue` carries no unit and is published best effort (Description), and the middlewares and the boundary log at debug. Observability token events carry `accessing_ou_id` when enabled. Add the unit to `token.issue` and audit the refusals (tracking: #5591; #5205 for session events) |
| 04.6 | [Security Risk] | A store or sharing lookup fails during an eligibility check and the sign-in, reuse, refresh or switch is admitted | [No] | Every caller treats a server error as a refusal: `boundSignIn` returns `InternalServerError`, `refuseOutsideSignInBoundary` and `reuseOU` return a fault, `verifyStillInIssuingOU` answers `server_error`, `ClientOUAdmissionMiddleware` answers `errOUAccessUnresolved`, each with a generic description |
| 04.7 | [Spoofing] | A configured trusted issuer's tokens supply the gate's unit through their `ouId` claim, so whoever runs that issuer chooses which unit its callers act in | [No]; an operator who configures a trusted issuer trusts it for every unit | `server.security.trusted_issuer.issuer` ships empty. When set, `authenticateToken` (`jwt_authenticator.go`) reads `ouId` only from tokens that verify against that issuer's JWKS and configured audience, and takes their `sub` and `scope` as given too. Such a token carries no revocation unit, so an unshare's unit criteria never refuse it: cutting it off from a unit is the issuer's to do. Naming the issuer is the operator's choice (guidelines) |
| 04.8 | [Elevation of Privilege] | An administrator moves a user who holds no sharing policy from unit A to unit B, and the user's access tokens naming A keep acting in A at the API gate and A's resource servers | [Yes] | **Bounded.** `updateUser` (`user/service.go`) runs no revocation on a move; it refuses only a user holding policies (user sharing 01.11). The assertion, `reuseOU` and `verifyStillInIssuingOU` then refuse A: at once on the node that wrote the move, and elsewhere, with the in-memory cache on several nodes, once the cached entity expires (`cache.ttl`, 3600 s). Access tokens live to `jwt.validity_period` (3600 s). A move should revoke in the old unit as an unshare does |
| 04.9 | [Privacy Risk] | Tokens issued in the units of different customers carry the same `sub` for a shared user, with `ouName` and `ouHandle` in clear, so their applications can correlate the person and learn which organizations they act in | [Yes] | **Accepted.** `sub` is the entity ID in every unit unless the application maps it; one identity across units is the feature (#5625). Pairwise identifiers are not built (NIST SP 800-63C-4 §3.4.1.1). List `ouName` and `ouHandle` only where needed (tracking: #5114) |

#### 05: Reusing an SSO session across units

**Description**

One session serves every application whose login flow it is, in any unit; the session row has no unit, and each participant row records the unit its application signed in under. `FindCheckpoint` and `LoadCheckpoint` both call `reuseOU`: a sign-in with a decided unit reuses the session only when `IsEligibleOU` admits its subject there; one with no unit follows `lastUsedOUID` (the participant row with a unit and the latest `LastActiveAt`) when the subject is eligible there; otherwise it authenticates, and `prompt=none` gets `login_required` and a device secret exchange `interaction_required`. `participantOU` records a participant under the unit only while the subject may sign in there. `snapshotRuntimeData` drops `ouId` and `ouFixed` from every checkpoint; on load the Session executor replays the snapshot's runtime data verbatim. `Terminate`, the user's sign-out, deletes the session and revokes and notifies every participant. With a Consent node (`consent.enabled`, false by default), consent is recorded per application and user under one fixed unit, so an approval given in one unit is reused in another.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Browser cookie or device secret holder | SSO check and Session executors, `reuseOU` | Session reuse, participant `OU_ID` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant L as Session executor Load
  participant S as Session service
  participant P as OU provider
  L->>S: LoadCheckpoint(handle), boundary on context
  alt sign-in decided unit X
    S->>P: IsEligibleOU(X, session subject)
  else no unit decided
    S->>S: lastUsedOUID
    S->>P: IsEligibleOU(last-used, session subject)
  end
  alt not eligible or none recorded
    S-->>L: not reusable, authenticate
  else eligible
    S-->>L: participant row under the unit, snapshot, ouId when followed
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Session handle and checkpoint |
| Communication medium | [M-IN], [M-DB] | |
| Transport security | [Not Encrypted] | In process and to the runtime store |
| Authentication | The session handle | |
| Accessibility | [Internal] | |
| Authorization and Access Control | `reuseOU` eligibility per reuse | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 05.1 | [Elevation of Privilege] | A session started in unit A signs its subject in silently to an application in unit B, where the subject is not a member | [No] | `reuseOU` (`flow/session/service.go`) admits a reuse only when the subject is eligible for the decided or followed unit; otherwise the sign-in authenticates, and silent paths get `login_required` or `interaction_required` (#6303) |
| 05.2 | [Security Risk] | A sign-in that names no unit silently follows the unit the user last used with another application, so the user acts in a tenant they did not choose here | [Yes] | **Accepted.** Chosen in #6303 over asking every time. It follows only a unit where the user and this application are eligible; naming the unit or `prompt=login` overrides. The Gate shows the application's branding and its owning unit, never the decided unit, so the user learns it from the application, which reads `ouId` from the token |
| 05.3 | [Elevation of Privilege] | A reused session skips the steps before the Session node, such as the unit's own federated IdP chosen by a `VARIABLES` node, so a unit that expects its own sign-in steps receives a session authenticated elsewhere | [Yes] | **Accepted.** Sessions are per flow by design (#6364), and an application binds one sign-in flow (`AuthFlowID`), so a unit that needs its own steps needs its own application. A client asks for a fresh sign-in with `prompt=login` or `max_age` on the unit's authorize endpoint. The requested class comparison is 05.5 |
| 05.4 | [Security Risk] | A sign-out from an application in unit A, or a session revoke by an administrator of unit A, ends the whole session, revokes the token family of every participant and notifies each, including applications that joined under units B and C | [Yes] | **Accepted.** It removes access only. One session per subject and flow serves every unit by design, and the session is the user's: `Terminate` (`flow/session/service.go`) revokes each participant's family and notifies all, whatever unit it joined under. #7138, merged after the pin, adds `DELETE /sessions` and `DELETE /sessions/{id}`: an administrator holding `org:session:delete` in a unit can end any session in which an application signed in under that unit, and the whole session ends, which signs the user out of applications in other units too. `GET /sessions` shows such a caller only its own unit's participants |
| 05.5 | [Elevation of Privilege] | A sign-in that asks for a stronger `acr_values` reuses a session and is answered with the first sign-in's authentication classes | [Yes] | **Open.** `requestScopedSnapshotDenyList` (`session_executor.go`) does not hold the requested classes, so a reuse replays the first sign-in's request over the joining one and `checkAssurance` passes. Owned by app-native SSO 02.12; listed here because a unit switch reuses the session the same way (tracking: #4910) |

#### 06: Creating a user through an application

**Description**

Inside a sign-in, JIT provisioning places the user in runtime `ouId` (`getOUID`: Resolve OU's or the start's unit before the user type's default), unless the node sets `provisioningOU: userType`, which uses the user type's unit; the assertion then admits the new user only if eligible. A federated identity resolves an existing user only through its link. In a registration flow the account lands in the unit Resolve OU picks or in the user type's unit, and `entity_type_resolver.go` requires the user type to sit at or above a picked unit. Placing every account created through an application in that application's unit, and refusing other choices there, is design only (#6302). The provisioning existence lookup runs deployment-wide, so a duplicate is not created in another unit unless the node sets `allowCrossOUProvisioning` (false in the shipped templates), which creates a second account in the target unit where the user type leaves the identifier non-unique.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Registrant or federated sign-in | Provisioning, Resolve OU, user type resolver | New account and its owning unit |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant F as Flow
  participant V as Provisioning executor
  participant E as Entity service
  F->>V: attributes, runtime ouId X
  V->>E: deployment-wide existence lookup
  alt already exists
    V-->>F: existing-user rules
  else new
    V->>E: create in X, or the user type's unit with provisioningOU userType
    V-->>F: user ID
    F->>F: assertion check, FET-1122 when the account is not eligible in X
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | New credentials and profile |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | None for self-registration; the IdP for JIT | |
| Accessibility | [Public] | |
| Authorization and Access Control | User type at or above the picked unit; assertion eligibility for JIT | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 06.1 | [Elevation of Privilege] | JIT inside a sign-in fixed to X creates the user in another unit and signs it in to X's application | [No] | `getOUID` (`provisioning_executor.go`) places the user in runtime `ouId`; with `provisioningOU: userType` it lands in the user type's unit and `refuseOutsideSignInBoundary` refuses the sign-in unless that unit is eligible (`FET-1122`) |
| 06.2 | [Information Disclosure] | A registrant in X learns that an identifier is taken in another unit from the deployment-wide uniqueness check | [Yes] | **Accepted.** Attributes a user type marks unique (the shipped `person` type marks `username` and `email`) are checked against every entity in the deployment (`ValidateEntityUniqueness`), so a duplicate is refused wherever it lives. One identity across units needs deployment-wide uniqueness; there is no rate limiter |
| 06.3 | [Operational Risk] | A JIT user created with `provisioningOU: userType` and then refused at the assertion stays in the store | [Yes] | **Open.** One account per federated identity and unit; a later sign-in links to it instead of creating another. Create only after the boundary check, or remove the account on refusal (tracking: to file) |

#### 07: Redeeming a code at the unit token endpoint

**Description**

`POST /ou/{ouId}/oauth2/token` runs client authentication, `AccessingOUMiddleware` (a missing unit is `unauthorized_client` with `OUAccessRefusal`), `ClientOUAdmissionMiddleware` (`IsOAuthClientAccessibleFromOU`), then the handler's grant gate: only client credentials, authorization code and token exchange of a device secret (`ValidateGrant`) are served, and any other grant, refresh included, is `invalid_request` with `OUScopedGrantRefusal`. `retrieveAndValidateAuthCode` consumes the code (`GetAuthorizationCodeDetails`), then checks PKCE; `issueTokens` compares the code's attribute cache `ouId` with the path and refuses a mismatch or an absent one with `invalid_grant` and `OUCodeRefusal`. A code that records no unit therefore cannot be redeemed at a unit endpoint, as `api/oauth2.yaml` states: the application lists `ouId`, or redeems at `/oauth2/token`, which redeems any code. The unit endpoints are not advertised in discovery (RFC 8414) and share the deployment's issuer.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client application | Unit token middlewares, authorization code grant | Tokens for the unit |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant M as Unit token middlewares
  participant H as Code grant
  C->>M: POST /ou/X/oauth2/token, code, verifier
  alt client not authenticated, X missing, or client not usable from X
    M-->>C: invalid_client or unauthorized_client
  else admitted
    M->>H: grant gate passes authorization_code
    H->>H: consume code, check PKCE
    alt code attribute ouId is not X
      H-->>C: invalid_grant, code spent
    else ouId X
      H-->>C: tokens, with ouId X when the access token lists it, no-store
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Code, verifier, tokens |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Client authentication; public clients identified by `client_id` and bound by PKCE | |
| Accessibility | [Public] | Public path; refusals before issuance |
| Authorization and Access Control | Client admission to the unit; code issued for the unit | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 07.1 | [Elevation of Privilege] | A client redeems at `/ou/B/oauth2/token` a code whose sign-in landed in A, presenting the result as B's | [No] | `issueTokens` (`authorization_code.go`) refuses unless the code's `ouId` attribute equals the path unit (`invalid_grant`, `OUCodeRefusal`); a token's `ouId` comes from the code in any case (#6303) |
| 07.2 | [Tampering] | A code refused at one unit endpoint is retried at another, or at the bare endpoint | [No] | `GetAuthorizationCodeDetails` (`oauth2/authz/service.go`) consumes the code before the unit check, so any retry is refused as already used (RFC 6749 §4.1.2). With `oauth.revocation.token_family.on_code_replay` (true in `default.json`, off for an embedder that does not set it) a replay also revokes the token family, best effort |
| 07.3 | [Elevation of Privilege] | Another grant (refresh, JWT bearer, device code, CIBA, a non-device-secret token exchange) is served on the unit path and acts for the unit without a sign-in held to it | [No] | `HandleTokenRequest` (`token/handler.go`) admits only three grants (`OUScopedGrantRefusal`), and `ValidateGrant` in `token_exchange.go` admits only a device secret there |
| 07.4 | [Elevation of Privilege] | A code minted before the user's share into X was removed is redeemed afterwards for tokens in X | [No] when the code records the unit and `oauth.token_revocation.enabled` is true (the default); [Yes] otherwise | **Accepted.** A code of an application that does not list `ouId` names no unit and runs to its expiry, one use within 600 s; listing `ouId` is the application administrator's choice, and turning token revocation off the operator's. `issueTokens` does not ask `IsEligibleOU` again; `excludeRevokedScopes` (`granthandlers/utils.go`) checks the code, by its creation time, against the unit criteria an unshare writes (#7087; user sharing 07.9) and refuses with `invalid_grant`. With token revocation off the check is skipped, and a code that records no unit matches no unit criterion (user sharing 07.2) |

#### 08: Switching units with a device secret

**Description**

The SDK switcher (or any client) posts the device secret as `subject_token` to `/ou/{X}/oauth2/token`. After the chain in 07, `handleDeviceSecretGrant` validates the secret, and `AuthorizeWithSSOSession` starts the client's login flow as `prompt=none` with the unit on the context, so `boundSignIn` fixes X. `reuseOU` reuses the session only if its subject may sign in to X; otherwise the flow needs the user and the answer is `interaction_required`. A boundary refusal at the start or the assertion is `invalid_grant` with `OUSignInRefusal`. The session the flow ran on must belong to the secret's `sub`. Tokens are then issued by the code grant's `issueTokens`, without its path comparison (08.5), with a refresh token when the client allows it, and the participant is recorded under X, which becomes the last-used unit. A switch may target any unit the user is owned by or shared into and the client can be used from.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client holding a device secret | Unit token middlewares, token exchange, silent sign-in flow | Tokens in unit X |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant T as Token exchange
  participant Z as AuthorizeWithSSOSession
  participant F as Silent sign-in flow
  C->>T: POST /ou/X/oauth2/token, device secret
  T->>Z: sessions from the secret, unit X on context
  Z->>F: start, boundSignIn fixes X
  alt subject not eligible for X
    F-->>Z: needs the user
    Z-->>C: interaction_required
  else boundary refuses at the start or the assertion
    F-->>Z: FES-1028, FET-1122 or FET-1124
    Z-->>C: invalid_grant, OUSignInRefusal
  else eligible and session subject is the secret's sub
    F-->>Z: assertion, ouId X when listed
    Z-->>C: tokens, participant under X
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Device secret and tokens |
| Communication medium | [M-NT], [M-IN] | |
| Transport security | [TLS] | |
| Authentication | Client authentication (public clients identified only); the device secret's signature and `typ` | |
| Accessibility | [Public] | |
| Authorization and Access Control | Client admission to X; subject eligibility for X; subject match | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 08.1 | [Elevation of Privilege] | A switch moves a user into a unit they are not in, or through a client that cannot be used there, for example by an SDK listing a unit it should not | [No] | Server-side only: `ClientOUAdmissionMiddleware`, `boundSignIn`, `reuseOU` and `refuseOutsideSignInBoundary` all apply; the SDK list is a convenience (#6303) |
| 08.2 | [Lateral Movement] | Whoever holds a user's device secret and a public `client_id` mints tokens in every unit the user is in, not only the unit it was issued in | [Yes] | **Bounded.** Only units where the user is eligible and the client is usable, and only until the secret's expiry, which never exceeds the session's absolute lifetime (`deviceSecretLifetime`); ending the session stops it. Theft of the secret and its binding to a client are owned by the App-native SSO threat model |
| 08.3 | [Information Disclosure] | The answer tells a client whether the secret's user is in unit X (`interaction_required` versus tokens) | [Yes] | **Accepted.** The client already holds the user's session, and `GET /users/me/ous` gives the same list to a token of that user |
| 08.4 | [Spoofing] | A session handle of another user, posted with the secret's sessions, lets a switch sign the secret's user in as someone else | [No] | `handleDeviceSecretGrant` (`token_exchange.go`) refuses unless the flow's subject equals the secret's `sub` (entity IDs, not mapped subjects) |
| 08.5 | [Spoofing] | A device secret switch at `/ou/X/oauth2/token` returns tokens that name no unit, because the application's access token attributes do not list `ouId`, so the client treats them as X's while the refresh re-check and unshare revocation miss them | [No] when the access token attributes list `ouId`, [Yes] otherwise | **Accepted.** Not listing `ouId` is the application administrator's choice. `issueTokens` (`authorization_code.go`) compares the sign-in's unit with the path only for the authorization code grant; the device secret path issues whatever the assertion carries |
| 08.6 | [Elevation of Privilege] | A switch into unit X is issued at the assurance and authentication time of the first sign-in, however old, so a unit that expects a second factor or a recent sign-in receives neither | [Yes] | **Accepted.** `AuthorizeWithSSOSession` (`oauth2/authz/service.go`) runs the client's flow as `prompt=none` and takes no `max_age` or `acr_values` from the request. Bounded by the session's absolute timeout; `auth_time` is the original. A client that needs a fresh sign-in for X uses `/ou/X/oauth2/authorize` with `prompt=login` or `max_age` (NIST SP 800-63B-4 §5.2) |

#### 09: Refreshing a token issued in a unit

**Description**

On `/oauth2/token`, a refresh token carries `access_token_ou_id` (`issuingOUID`: the response's unit, else the access token's `ouId` claim), kept across rotation. `verifyStillInIssuingOU` asks `IsEligibleOU` with the application and subject and refuses with `invalid_grant` once the subject cannot sign in there; `reauthorizeScopes` re-evaluates the kept scopes in that unit, and `validateAndApplyScopes` never widens them. A refresh token with no unit recorded is not re-checked and is re-evaluated in every unit. On `/ou/{ouId}/oauth2/token` refresh is refused (`OUScopedGrantRefusal`). A design to admit there a refresh token issued in that same unit is not merged; this model rates nothing on it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Client | Refresh grant, OU provider, authorization engine | New tokens |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant R as Refresh grant
  participant P as OU provider
  C->>R: POST /oauth2/token refresh_token
  alt no unit recorded, or a sub that resolves to no entity
    R-->>C: tokens, not re-checked
  else unit X recorded
    R->>P: IsEligibleOU(X, application, subject)
    alt not eligible
      R-->>C: invalid_grant
    else eligible
      R-->>C: tokens, scopes re-authorized in X
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Refresh and access tokens |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Client authentication; the refresh token | |
| Accessibility | [Restricted] | The client the token was issued to |
| Authorization and Access Control | Eligibility in the recorded unit; scopes re-evaluated there | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 09.1 | [Elevation of Privilege] | A refresh token issued in X keeps issuing access tokens after the user's share into X is removed, or keeps a permission alive from role assignments in other units | [No] when the refresh token records X and `sub` is not mapped to a user attribute, [Yes] otherwise | **Accepted.** Listing `ouId` is the application administrator's choice: a refresh token without it names no unit and runs to its expiry, 86400 s from the original grant. `verifyStillInIssuingOU` (`refresh_token.go`) refuses once the subject is not eligible, and `reauthorizeScopes` re-evaluates the kept scopes in the recorded unit. With no unit recorded the first is skipped and the second counts every unit. Both are skipped when `resolveSubjectEntity` finds no entity for a mapped `sub`, which needs an embedder whose client provider sets `SubjectAttribute`, since no API or resource file can |
| 09.2 | [Elevation of Privilege] | A refresh token moves to another unit, switching without a sign-in | [No] | `HandleTokenRequest` (`token/handler.go`) refuses `refresh_token` on the unit endpoint (`OUScopedGrantRefusal`), and rotation keeps the recorded unit on `/oauth2/token`; a switch goes through a code or a device secret, which run the flow |

#### 10: Direct authentication APIs and grants that run no flow

**Description**

`POST /auth/credentials/authenticate`, the OTP, OAuth and passkey routes under `/auth/**` and `/register/passkey/**` are registered when `direct_api.enabled` (true in `default.json`) and gated by `server.security.direct_auth_secret`, which ships empty in `default.json` and so blocks them until set; the packaged setup generates one into `config/secrets/direct_auth_secret`. The same secret gates `/access/**` (AuthZEN, #7099). The design binds them to a unit: a required `ouId`, the user looked up in that unit only, and token exchange requiring the assertion's unit to match the client's. That is not built. At this commit `AuthenticateWithCredentials` takes no unit, lookups run deployment-wide, and the assertion carries the user's own `ouId`. The grants that run no flow apply no unit check either: token exchange of a self-issued assertion (`ValidateSubjectToken`, single use through `consumeAuthAssertion`) or access token, and the JWT bearer grant.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Direct API caller | Authentication service, entity service | Assertion naming the user and its own unit |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Backend with the secret
  participant D as Direct API
  participant E as Entity service
  participant T as Token endpoint
  B->>D: POST /auth/credentials/authenticate
  alt secret missing or wrong
    D-->>B: 401
  else secret valid
    D->>E: identify, no unit on context
    D-->>B: assertion with the user's own ouId
    B->>T: token exchange, subject_token the assertion
    T-->>B: tokens, no unit check
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Credentials and assertion |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Direct auth secret | One secret for the deployment |
| Accessibility | [Restricted] | Holders of the secret |
| Authorization and Access Control | None per unit | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 10.1 | [Elevation of Privilege] | A client of another unit exchanges a direct-API assertion or a user's access token (or presents a JWT bearer assertion), and obtains tokens for a user who cannot sign in to its application | [Yes] | **Open.** These grants apply no unit check; on the unit endpoint they are refused (07.3). Bounded: the caller must already hold the subject token (only the secret's holder receives a direct-API assertion, and an assertion is single use) and the client must be allowed the grant (tracking: #6302, "grants that run no flow") |
| 10.2 | [Spoofing] | Token exchange puts a unit in the issued token that the requesting client has no standing in: a self-issued subject token's `ouId` carries over to a client not usable from that unit, and an external issuer's own `ouId` is imported as is, so a resource server reading `ouId` serves that unit | [Yes] | **Open.** The exchange copies the subject's attributes (`FilterAttributesByAllowList` in `token_exchange.go`; `ExtractUserAttributes` drops only standard JWT claims), and the client's allow-list keeps `ouId` when it lists it. External subjects do not act at ThunderID's own APIs (Components); resource servers that read `ouId` do serve them. Bounded: the external issuer must be registered for token exchange, and a self-issued subject token must already be held. Drop external unit claims and re-derive the unit for the requesting client (tracking: to file) |

#### 11: B2B flow templates

**Description**

#6647 adds three templates to `templates.json` in `@thunderid/configure-flows`; a template becomes a flow only when an administrator creates one from it. `ORGANIZATION_SIGNUP` (registration): user type, credentials, organization name, `OUExecutor` creating a unit under `parentOuId` or the user type's unit, provisioning into that unit, and `RoleExecutor` assigning the node's `roles` there (`assignNamed` uses runtime `ouId`). `ORGANIZATION_SIGNUP_SHARED_ACCOUNT` provisions in the user type's unit (`provisioningOU: userType`), shares the user into the new unit (Share executor, owned by user sharing) and assigns roles there. `BASIC_ENTERPRISE_SSO` (sign-in): a password branch with Resolve OU after sign-in, and an enterprise branch with a typed direct-child handle before sign-in, a `VARIABLES` node, `OIDCAuthExecutor` on `{{var(enterpriseIdp)}}` with `allowAuthenticationWithoutLocalUser`, and JIT provisioning; its `parentOuId` is empty, so the validator refuses it until set. None has Session nodes.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator creating a flow; registrant; enterprise user | Flow builder, validator, OU, provisioning, role and OIDC executors | New units, accounts and role assignments |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant R as Registrant
  participant F as Organization sign-up flow
  participant O as OU executor
  participant L as Role executor
  R->>F: credentials, organization name
  F->>O: create unit under parentOuId or the user type's unit
  O-->>F: runtime ouId new unit, account provisioned there
  F->>L: assign the node's roles in the new unit
  alt roles cannot be assigned
    L-->>R: FET-1134
  else assigned
    L-->>R: sign-up complete
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Credentials; the new unit's administrator roles |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | None for sign-up; password or the unit's IdP for the SSO template | |
| Accessibility | [Public] | Once bound to an application with registration enabled |
| Authorization and Access Control | Roles only in the created unit; enterprise sign-in held to the typed unit | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 11.1 | [Denial of Service] | Anyone creates units and administrator accounts through the organization sign-up templates, without limit, filling the tree and the stores | [Yes] | **Accepted.** Creating an organization is the template's purpose; the server enforces nothing against volume, and the template has no verification step. Operators add email verification or a CAPTCHA step and ingress limits before enabling registration (user sharing 09.5 refers here) |
| 11.2 | [Elevation of Privilege] | The template's roles are assigned outside the unit the registrant created | [No] | `assignNamed` (`role_executor.go`) assigns in runtime `ouId`, which `OUExecutor` set to the created unit, and `requireAssignableInOU` (`role/assignment_service.go`) refuses a role not assignable there (`FET-1134` in the flow). `validateRoleExecutor` checks only that `roles` is set; which assignable role the author names, and what it confers, is the author's choice (#7099) |
| 11.3 | [Spoofing] | A unit's enterprise IdP, chosen by that unit's own variable, signs in as any linked account of the unit and creates any identity there | [No]; the unit chooses the IdP it trusts for its users | `ResolveLinkedAccounts` (`entity/service.go`) keeps only link holders in the typed unit, and provisioning matches a federated identity by its link only (03.6), so the IdP reaches no other unit's users. Which connection the unit's variable names is that unit's choice; variable writes are owned by #7049 |
| 11.4 | [Security Risk] | A template saved as shipped runs with an empty parent or no roles, prompting across the whole tree or creating administrators with nothing assigned | [No] | `validateOUResolverExecutor` (`flow/mgt/validator.go`) requires `parentOuId` for `prompt` in sign-in flows, and `validateRoleExecutor` requires `roles` in a registration role node, on every save path; a restored version is 02.5 |
| 11.5 | [Elevation of Privilege] | In the shared-account template the account is owned by the user type's unit, so it can also sign in to that unit's applications | [No]; the administrator chooses the user type, and with it the owning unit | `getOUID` (`provisioning_executor.go`) places the account in the user type's unit when the node sets `provisioningOU: userType`, as this template does by design (#6647). A sign-in there still needs an application usable from that unit (04.1) (guidelines) |
| 11.6 | [Repudiation] | Units, accounts and role assignments made by an anonymous sign-up cannot be traced to the registration that made them | [Yes] | **Accepted.** Not yet implemented. The server attempts to publish `ou.create`, `user.create` and `role.assignment.add`; the Share executor's share publishes nothing (user sharing 09.4), and a flow on the server's authority records the request's bearer subject or anonymous (`resolveActor` in `eventbus/audit/actor.go`), with no execution ID or client. Record the flow execution and application with the actor (tracking: #6820) |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/). `[No]` means this review has not established the complete requirement; it is not evidence that the repository or a deployment lacks the practice.

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Partial] | Unit IDs are resolved against the store, picks against the parent and the application, and codes against the unit (01.1, 02.2, 07.1). Not validated: body size (01.8), restored flow versions (02.5), token exchange (10.2) |
| 2 | Are rate limits in place where necessary? | [No] | ThunderID does not rate-limit its endpoints. Structural bounds: one eligibility check per pick, a device secret before a switch flow, the direct auth secret. See the guidelines below and rows 01.8, 01.10, 11.1 |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Authorization counts only the decided unit's assignments when the step runs after the unit is decided (03.4); connection-mapped grants are not narrowed to it (03.7), nor is a refresh without a unit (09.1); the direct auth secret spans every unit |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Partial] | Every check is server-side; the Gate and the SDK switcher render choices only (08.1). The user learns the unit only from the application (01.6, 05.2), and a custom REST provider decides membership itself (03.5) |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | The boundary rides on the context to each provider; an embedder's own OU provider cannot read it (01.7); one device secret reaches every unit of its user (08.2), and one session serves every unit (05.4) |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and adds no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Partial] | RFC 6749 §5.2 error codes and §4.1.2 code replay handling (07.2); OIDC Core §3.1.2.6 `login_required` and `interaction_required` (05.1, 08); RFC 8693 for the device secret exchange. Deviations: unit endpoints not in discovery (RFC 8414); answers that distinguish units and accounts (01.2, 01.9, 03.2), against the OWASP Authentication Cheat Sheet; a switch cannot ask for a fresh authentication (08.6, NIST SP 800-63B-4 §5.2); no pairwise subject (04.9, NIST SP 800-63C-4 §3.4.1.1); `api/oauth2.yaml` answers a switch by a user who cannot sign in to the unit with `invalid_grant` in its grant list and `interaction_required` in its response description, and the code gives the second |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature adds no secret material; templates carry no credentials |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | No security-focused review was done. #6303, #6358 and #6647 had a code review and approval; #6355 and #6453 were merge syncs. The follow-ups listed in #6302 are pending |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | The feature adds no dependency; there is no continuous scan of the full Go dependency set |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline. Integration suites in #6303 cover sign-in per unit, SSO reuse per unit, the unit token endpoint and linked accounts; #6647 adds `TestOrganizationTemplatesTestSuite` |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Published best effort to the event bus and read by the stdout audit sink while `audit.enabled` is true: `token.issue` with client, subject and grant type but no unit; the sign-up templates' `ou.create`, `user.create` and `role.assignment.add` (11.6); `flow.update` and `flow.restore`. `accessing_ou_id` only on observability token events (off by default); no sign-in or boundary refusal event (04.5). Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | `flow.update` names the flow, not the change; `flow.restore` records neither the definition nor the version restored (`publishFlowEvent`). Earlier versions stay in the flow's history (`flow.max_version_history` 10) |
| 15 | Are data in transit and at rest encrypted? | [Partial] | TLS on the listener with the minimum version from configuration; participant rows, checkpoints and attribute caches at rest are the operator's to encrypt |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The feature stores no new key or secret. The direct auth secret is the operator's, generated by setup into `config/secrets/direct_auth_secret` |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | On the boundary paths, refusals log unit and application IDs at debug, client IDs are masked (`MaskedString`), and no credential, token or user attribute is logged |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | `guides/organization-units/sign-in-to-organization-units.mdx`, the B2B journeys (organization sign-up, enterprise SSO, switch organizations) and the SDK switcher pages (#6744). Missing: which attribute list must name `ouId` for cross-unit applications, and the upgrade steps in the guidelines below |

### Business impact and resilience

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [Partial] | Owned by the deployer. The upgrade is not drop-in and not rolling-safe: the participant column and moved Resolve OU nodes must exist before the new version starts (01.5, and the upgrade note under Production Deployment Guidelines) |

- High availability: a user's shares are read from the store on every check, while application admission and the user's own unit are cached per node; on several nodes, disable the cache (04.8; #5462 for cached visibility).
- Disaster recovery: restore the configuration and runtime databases together, or participant units and shares disagree.
- Backups and retention: participant rows and checkpoints live as long as their sessions, and cleanup follows #6364.
- Health checks: a rising rate of `FET-1124` after sharing an application shows a flow that decides no unit (01.5).
- User banners: none.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11 |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | None introduced |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The production deployment guidelines exist; the items under Production Deployment Guidelines below are not yet in them |

### Privacy considerations

The feature processes the user's unit memberships, the unit each sign-in landed in (participant rows), and the profile a JIT or sign-up flow stores.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [N/A] | Owned by the deployer |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Partial] | Tokens carry the unit only when listed, and the `groups` claim only the decided unit's stored groups (03.4). A joining application learns the last-used unit (05.2); every unit's applications see the same `sub`, with `ouName` and `ouHandle` when listed (04.9); a connection's mapped groups are not narrowed (03.7) |
| 3 | Is personal data stored securely? | [Partial] | As checklist item 15 |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | The post-sign-in pick lists only the user's eligible units, and nothing is listed before sign-in (02.1); a client holding the session learns whether its user is in a unit (08.3) |
| 6 | Are data retention requirements considered? | [Partial] | Participant units go with their session; JIT accounts refused at the assertion stay (06.3) |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Partial] | User deletion removes the account; participant rows follow session cleanup (#6364, #6776) |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Production Deployment Guidelines

The general guidance is in the [Production Deployment Guidelines](https://thunderid.dev/docs/deployment/production-guidelines/). For signing in to organization units:

- Rate-limit, and cap the request bodies of, the authorize, token, `/flow/execute`, `/flow/meta` and direct API routes at the ingress or gateway; ThunderID ships no limiter. Rows 01.2, 01.8, 01.9, 01.10, 03.2, 06.2, 11.1.
- List `ouId` in the access token's user attributes of every application used across units. Listing it only for the ID token or userinfo lets a code redeem at a unit endpoint but leaves the access and refresh tokens without a unit. Rows 04.4, 07.4, 08.5, 09.1.
- Give every shared application a way to decide the unit (name it, or add Resolve OU; `default-flow` has none), and share the Console with child units only if their administrators should use it. Row 01.5.
- Place the `Authorization` step after the unit is decided and after any Session node. Row 03.4.
- Applications that span units show the user the unit from the token's `ouId`; the Gate does not. Rows 01.6, 05.2.
- On several nodes, disable the cache, as the Helm chart does: the in-memory cache is cleared only on the node that wrote, and Redis never clears the sharing cache (#5462). Row 04.8.
- Embedders keep the built-in OU provider, and a custom REST authentication provider decides unit membership itself. Rows 01.7, 03.5.
- Review a connection's authorization mapping before a unit other than its owner selects that connection. Row 03.7.
- Configure `server.security.trusted_issuer` only for an issuer that sets `ouId` from its own boundary, and register token-exchange issuers only if resource servers do not read `ouId` from their subjects. Rows 04.7, 10.2.
- Keep `oauth.token_revocation.enabled` on. Rows 07.2, 07.4.
- Enable observability to see `accessing_ou_id` on token events; audit events carry no unit. Rows 04.5, 11.6.
- Before upgrading to a build with #6303, add `SESSION_PARTICIPANT.OU_ID` and rebuild that table's primary key as `(SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID)`, keeping its rows (an installation from v1.x first applies #6331's rename of `SSO_SESSION_PARTICIPANT`), move any Resolve OU that follows a Session node, upgrade every node together, and do not restore flow versions saved before #6303 or #6647. Rows 01.5, 02.5.
- Upgrade note: after an upgrade across #6303, checkpoints written before it may replay their stored unit until they expire, so a sign-in asked for one unit can complete in another the user is eligible in (01.3). Session participant writes fail until `OU_ID` exists and is part of the primary key, which the participant upsert names in its conflict clause. Participant rows kept from before the upgrade carry an empty `OU_ID`, the column's default, so an administrator confined to a unit cannot list or revoke a session that has only such participants until an application joins it under that unit; a holder of the `system` permission can, and sign-out and the session's lifetime still end it (05.4). No migration scripts ship (#5452).
- Keep the direct auth secret with one trusted backend; the direct APIs are not held to a unit. Row 10.1.
- Give a unit that needs its own sign-in steps its own application; a client that needs a fresh sign-in for a unit uses `/ou/{ouId}/oauth2/authorize` with `prompt=login` or `max_age`. Rows 05.3, 05.5, 08.6.
- List `ouName` and `ouHandle` only for applications that need them. Row 04.9.
- Before enabling organization sign-up, add email verification or a CAPTCHA step; for the shared-account template pick a user type whose unit has no applications the registrant should reach; a unit configures only an IdP it trusts for all its users. Rows 11.1, 11.3, 11.5.

Containment. Unsharing a user or an application from a unit revokes the tokens issued there that name the unit (#7087, User sharing threat model), and new sign-ins through a removed application share stop after the cache window (#5462). The user's sign-out stops device secret switches (08.2) and revokes every participant's token family (05.4). At this commit there is no administrator session revoke route; #7138, merged after the pin, adds one (`DELETE /sessions`, `DELETE /sessions/{id}`), with which an administrator holding `org:session:delete` in a unit can end any session in which an application signed in under that unit, and the whole session ends. The rest lives to the lifetimes below. The unit endpoints cannot be turned off on the server.

Defaults to review before production:

| Setting | Default |
| --- | --- |
| `server.enable_ou_qualified_endpoints` | Forced `true` on the server (`config.go`); `false` for an engine embedder |
| `oauth.authorization_request.validity_period` | 3600 seconds |
| `oauth.authorization_code.validity_period` | 600 seconds |
| `jwt.validity_period` | 3600 seconds |
| `oauth.refresh_token.validity_period` | 86400 seconds |
| `oauth.token_revocation.enabled` | `true` |
| `oauth.revocation.token_family.on_code_replay` | `true` in `default.json`; off for an embedder that does not set it |
| `server.security.token_revocation.sync_interval_seconds` | 60 |
| `cache.type`, `cache.ttl`, `cache.disabled` | `inmemory`, 3600 seconds, `false`; the Helm chart sets `cache.disabled: true` |
| `server.security.trusted_issuer.issuer` | Empty |
| `direct_api.enabled` | `true` |
| `server.security.direct_auth_secret` | Empty in `default.json`, which blocks the direct APIs; setup generates one |
| `authn_provider.rest.enabled` | `false` |
| `consent.enabled` | `false` |
| `flow.max_version_history` | 10 |
| `audit.enabled` | `true` |
| `observability.enabled` | `false` |
| An application's access token user attributes | `ouId` not listed; the Console lists it |

## Residual risks (open items)

Every threat marked Materializable `[Yes]` appears here once, with the disposition its row gives. Bounded means a control in this feature limits the risk; Accepted means the risk is a deliberate trade-off; Deferred means a fix is planned under the issue named. Open marks a gap that is not fixed yet; each is to be fixed, or tracked under an issue, before this model merges.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Unit existence and names to anonymous callers | `/flow/meta` returns a unit's metadata by ID (01.2), and the Resolve OU codes tell units apart (01.9) | Accepted; a low-impact disclosure, bounded by knowing a UUID or guessing a direct child's handle | Rate-limit `/flow/meta` and `/flow/execute` at the ingress or gateway |
| No rate limiting on the unit paths | Uncapped bodies, picks, switches and direct calls cost work per request (01.8) | Bounded; each costs one lookup or needs a credential first | Cap bodies and rate-limit at the ingress or gateway |
| State a refusal leaves behind | A refused authorize start keeps its stored request (01.10); a JIT account refused at the assertion stays (06.3) | Open | Clear the request on the refusal; create JIT accounts after the boundary check (tracking: to file) |
| Breaking changes of #6303 | Shared applications on the default flow, child administrators at the Console, and flows with Resolve OU after a Session node stop working until changed (01.5) | Accepted; chosen in #6303 and documented | Follow the upgrade steps (tracking: [#6302](https://github.com/thunder-id/thunderid/issues/6302)) |
| A unit the user did not choose | A link steers the sign-in (01.6) or reuse follows the last-used unit (05.2), and the Gate does not show the unit | Accepted; only among units the user is in | Applications show the unit from the token's `ouId` |
| Lookups and providers that do not take the unit | An embedder's OU provider (01.7), a custom REST provider (03.5), and the store page a fixed-unit lookup filters (03.3) | Open | Pass the unit through the provider interfaces and into the store query (tracking: to file) |
| Identity and membership revealed | A refusal after a correct password (03.2); an identifier taken elsewhere (06.2); a switch's answer (08.3); the same `sub` in every unit's tokens (04.9) | Accepted; one identity across units is the feature | Decide the unit before sign-in where possible; pairwise subjects (tracking: [#5114](https://github.com/thunder-id/thunderid/issues/5114)) |
| Exposure bounded by a lifetime | A moved user's tokens, and stale nodes' admission, for up to 3600 s (04.8); a stolen device secret until the session ends (08.2) | Bounded | Disable the cache on several nodes; revoke on a move; end the session |
| Claims not tied to the decided unit | `ouId` is optional (04.4) | Accepted; a follow-up of #6303 | Make `ouId` mandatory (tracking: [#6302](https://github.com/thunder-id/thunderid/issues/6302)) |
| Mapped grants from a federated connection | A connection's mapped groups and permissions are not narrowed to the unit (03.7) | Open | Limit mapped roles, groups and permissions to the decided unit (tracking: [#6302](https://github.com/thunder-id/thunderid/issues/6302), "IdP-mapped roles") |
| Membership loss missed | A code redeemed after an unshare when it records no unit or revocation is off (07.4); a switch that returns tokens naming no unit (08.5); a refresh token without a unit or with a mapped `sub` (09.1) | Accepted; listing `ouId` is the application administrator's choice | List `ouId` in the access token's user attributes of every application used across units; keep token revocation on |
| Unit and sign-up not in the audit trail | No unit on `token.issue` and no refusal events (04.5); sign-up events name no flow execution (11.6) | Accepted; not yet implemented | Add them to the audit events (tracking: [#5591](https://github.com/thunder-id/thunderid/issues/5591), [#5205](https://github.com/thunder-id/thunderid/issues/5205), [#6820](https://github.com/thunder-id/thunderid/issues/6820)) |
| Restored flow versions | A restored version skips the validator (02.5) | Accepted; restore predates the validator, and what it brings back fails closed at run time | Do not restore flow versions saved before #6303 or #6647 |
| Reuse ignores requested assurance | A reuse answers a stronger `acr_values` with the first sign-in's classes (05.5) | Open | Add the requested classes to the snapshot deny list (tracking: [#4910](https://github.com/thunder-id/thunderid/issues/4910)) |
| One session across units | A reuse skips a unit's own steps (05.3); a switch keeps the first sign-in's assurance and age (08.6); a sign-out, or a unit administrator's revoke, ends the session in every unit (05.4) | Accepted; sessions are per subject and flow by design | Own application for a unit with its own steps; ask for a fresh sign-in on the unit's authorize endpoint |
| Paths not yet held to a unit | The grants that run no flow (10.1); `ouId` carried or imported by token exchange (10.2) | Open | Hold them to the unit (tracking: [#6302](https://github.com/thunder-id/thunderid/issues/6302)); drop external unit claims (tracking: to file) |
| Anonymous organization sign-up | Units and administrator accounts are created without limit (11.1) | Accepted; creating an organization is the template's purpose | Verification and ingress limits before enabling sign-up |

## Appendix

- Sample request: `GET /ou/{ouId}/oauth2/authorize?response_type=code&client_id=portal&...`, then `POST /ou/{ouId}/oauth2/token` with `grant_type=authorization_code`; a device secret switch posts `grant_type=urn:ietf:params:oauth:grant-type:token-exchange`, `subject_token=<device_secret>`, `subject_token_type=urn:ietf:params:oauth:token-type:jwt` to the same path.
- References:
  - [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749) §4.1.2 code reuse, §5.2 error responses, §10.12 CSRF; [RFC 7662](https://www.rfc-editor.org/rfc/rfc7662) §2.2 introspection response; [RFC 8693](https://www.rfc-editor.org/rfc/rfc8693) Token Exchange; [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700) §4.7 CSRF; [RFC 8414](https://www.rfc-editor.org/rfc/rfc8414) metadata.
  - [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html) §3.1.2.6 error responses; [OpenID Connect Native SSO for Mobile Apps 1.0](https://openid.net/specs/openid-connect-native-sso-1_0.html) for `device_secret`.
  - [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html) §5.1 session bindings and §5.2 reauthentication; [NIST SP 800-63C-4](https://pages.nist.gov/800-63-4/sp800-63c.html) §3.4.1.1 pairwise pseudonymous identifiers.
  - [OWASP Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html), generic error messages; [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
  - Feature issues [#5625](https://github.com/thunder-id/thunderid/issues/5625) and [#6302](https://github.com/thunder-id/thunderid/issues/6302); implementation #6303, #6355, #6358, #6453, #6647, #7087; companion models #5729, #7049, #7094, #7099, #6364, #6960, #6297, #5565, #5701, #6430; raised together: User sharing threat model, App-native SSO threat model, Invitation flow threat model.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial threat model. |
