# Invitation Flow Threat Model

This model covers inviting a user into an organization unit in ThunderID: the `INVITATION` flow type and the **Invite into Organization** template, who may author, share and start an invitation flow, the admin's half (finding the invitee, authorizing the share, picking roles), the invite link and its email, the invitee's half on the Gate (verify, accept or decline, create an account), the share and role assignment applied at acceptance, and what a pending, expired or re-sent invitation can still do.

All eight interactions are built on main; the Appendix lists the pull requests, and the Gate runs `@thunderid/react` 1.26.0. Two changes are still in open pull requests: the SDK's `InviteToOrganizationUnit` and its docs (javascript-sdks#186, #6983), and a change to the template's Permission Validator (#6752, see 02.3).

Every claim below is about upstream main at `68b8668c3` (2026-12-01). `Materializable` describes the system as delivered there. #6339 merged into `feature/ou-authz-and-projects` on 2026-11-04 and reached main through #6453 on 2026-11-05.

## Overview

An invitation is one flow execution in two halves. An administrator, or the customer's backend acting for one, starts an `INVITATION` flow by its ID on `POST /flow/execute` with an access token that names an organization unit in its `ouId` claim. The flow acts for that unit and records the token's subject as the inviter. In the admin's half the flow finds an account by the email the admin types, checks as the inviter that the account may be shared into the unit (**Validate Share**), lets the admin pick roles (**Select Roles**), generates an invite token and emails a link carrying the execution ID and the token. In the invitee's half the person opens the link on the Gate, the flow checks the token, and the person accepts or declines. Accepting for an existing account shares it into the unit; accepting for a new person first creates the account in the user type's unit. The flow then assigns the picked roles as the recorded admin, when that admin still holds the permissions they were picked with (07.4).

What is new for security is that one execution changes hands. The start checks (02) run once, on the first request. On later requests two steps check who is calling: **Validate Share** and **Select Roles** accept only the inviter's own token (`isInviter`). The invitee's requests carry no token. In the template, what the invitee's steps write is limited by what the admin's half recorded: the share **Validate Share** authorized, the roles and the admin who picked them, and the email the admin typed. *Authority of each step* under Architecture lists every step. Possession of the link is the invitee's only proof, as in recovery. The inviting administrator is shown the link only when the email step cannot send it (05.6).

Tenancy: a deployment is the hard boundary; each table involved carries `DEPLOYMENT_ID`, and nothing here crosses it. Inside a deployment, organization units form trees. A flow definition belongs to one unit (`FLOW.OU_ID`) and reaches others only through sharing policies (`RESOURCE_SHARING_POLICY`). An account belongs to one unit (`ENTITY.OU_ID`), and the invitation shares it one level down only, into a direct child of that unit (03.2). A role assignment is made in one unit (`ROLE_ASSIGNMENT.ASSIGNMENT_OU_ID`). An execution is not partitioned by unit: `RUNTIME_STORE` is keyed by deployment, namespace and execution ID, with the unit only inside the encrypted context, so whoever holds the execution ID and its tokens continues it from anywhere. `TRANSLATION` has no unit column either. Identify searches accounts in every unit and tree (03.4), and an email template is resolved by its handle, both deployment-wide. The invitation lifetime is one value for the deployment (08.5), and audit events go to one stream. So an administrator of one unit cannot start an invitation with a flow another unit keeps to itself (02.2), or share an account into a unit that is not a direct child of its owner (03.2), but can learn whether an email has an account in another unit (03.4).

Entry points: `POST /flow/execute` with `flowId` (start and every continuation), the flow management API (`POST /flows`, `PUT /flows/{flowId}`, `POST /flows/{flowId}/restore`, `DELETE /flows/{flowId}`, `/flows/{flowId}/sharing-policies`), the Console flow builder, the MCP `update_flow` tool, `POST /import` and declarative flow files, and the Gate page `/gate/invite`. Identifiers are server-generated: the execution ID and the invite token are UUIDv7 values (`GenerateUUIDv7` in `backend/internal/system/utils/uuidutil.go`), and the challenge token is `cryptolib.GenerateSecureToken`. There is no `spec.md`; the design is in #6339 and issue #1329, and the integrator guide is `docs/content/use-cases/b2b/journeys/invite-members.mdx`.

Cross-cutting concerns covered elsewhere: the SDK's client-side behaviour in the merged [SDK development threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/threat-model.md), and the tokens the invitee gets at a later sign-in in the merged [OAuth 2.0 Authorization and Core Grants threat model](https://github.com/thunder-id/thunderid/blob/main/docs-internals/oauth/authorization-and-core-grants/threat-model.md). Models in review that this one relies on, as trust inputs and not re-analysed:

| Model in review | PR | Rows here that rely on it |
| --- | --- | --- |
| Flow sharing and variable overrides | #7049 | 02.2 |
| Email provider configuration | #5524 | 05.3 |
| Notification templates | #5857 | 04.3, 05.2 |
| Attribute verification | #6258 | None; see *Out-of-scope interactions and risks* |
| Account lock and suspension | #5701 | 07.5, 07.9 |
| Eventing and audit logs | #6297 | 01.5, 02.7, 07.8 |
| Extension calls and HTTP request steps | #5746 | 01.4 |
| M2M access across organization units, which issues the customer backend's unit token | #5729 | 02.4 |
| Hierarchical permissions, which define how `org:*` permissions nest | #7094 | 02.3 |

Three models are raised together with this one: the User sharing threat model (#7282: sharing policies, the Share executor outside the invitation, unshare revocation), the OU-bounded sign-in and org switch threat model (#7283: signing in to the unit afterwards) and the App-native SSO threat model (#7285: the invitation creates no SSO session).

No companion model covers the following yet, so this model states what it relies on from each:
- The flow engine: challenge-token rotation (`challengeTokenInterceptor`), the request input filter (`onlyRequestedInputs`), the start checks by flow type, and the flow context store. Rows 02.1, 03.1, 04.2, 06.6, 07.1, 07.6 and 08.1 rely on them as read at the pin.
- Flow management: which steps an author may place in a flow, the values they may name, and the prompts and inputs a flow may put on a Gate page. Rows 01.3, 01.4 and 06.3 rely on it.
- The `USER_ONBOARDING` flow and the SDK's `InviteUser`, which share `InviteExecutor`, `EmailExecutor` and the expiry setting with this flow. Rows 05.1, 06.1 and 08.2 apply to them too.
- `RoleExecutor`'s `role_assignment` mode in registration flows is rated for the B2B templates in the OU-bounded sign-in and org switch threat model (11.2); other registration flows are not analysed in any of these models.

## Scope

This model covers:
- The `INVITATION` flow type, the flow-type limits on the Share and Role executors' modes, the **Invite into Organization** template in `frontend/packages/configure-flows/src/data/templates.json`, and authoring, sharing and binding an invitation flow through the API, the Console, MCP, import and declarative files (01).
- Starting by flow ID: the start check, the token's unit, the flow's visibility to that unit, the recorded inviter and the template's Permission Validator (02).
- The admin's half: `IdentifyingExecutor`, `SharingExecutor` in `validate` mode, `RoleExecutor` in `role_selection` mode (03, 04).
- The invite token and link (`InviteExecutor`), the `invitation` email (`EmailExecutor`) and abuse of it (05).
- The invitee's half: verify, Accept and Decline on the Gate, the new-account details, `ProvisioningExecutor`, the share and the role assignment at acceptance (06, 07).
- Expiry, completion, re-sending and withdrawal of a pending invitation (08).

Out of scope (see the referenced companion models or the owning area):
- The Share executor outside the invitation, including its `share` mode in sign-in and registration flows, and the user sharing API (`/users/{id}/sharing-policies`), the other writer of the same state, which an administrator of the owner unit uses. See the User sharing threat model. This model covers only how the invitation uses the executor; the invitation is the one path by which an administrator of the child unit brings in a parent unit's account.
- Who may write a flow's sharing policies, how resharing and per-unit variables work, and what `IsVisible` evaluates. Owned by the flow sharing model in review (#7049); this model relies on "a unit sees a flow only when it owns it or a policy reaches it".
- Signing in to the unit once the invitee has joined. Owned by the OU-bounded sign-in and org switch threat model.
- Which email providers and templates exist, who may manage them, and how a template renders. Owned by the email provider (#5524) and notification template (#5857) models in review.
- The SDK components' internals (`AcceptInvite`, and `InviteToOrganizationUnit`, unbuilt at the pin). Owned by the SDK development model; from the server's view the SDK is one more caller of `POST /flow/execute`.
- The Console's "Add user", which runs `USER_ONBOARDING`, not this flow. The Console and MCP start no invitation (02.9).
- The embedded engine (`pkg/thunderidengine`), which exposes no start by flow ID.
- The email provider's own security and the recipient's mailbox. Trust inputs; the link's exposure in transit is 05.3.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    ADM["Inviting administrator"]
    BE["Customer backend<br/>holds the starting token"]
    INV["Invitee browser<br/>or any link holder"]
    MBX["Invitee mailbox"]
    ACC["Accept page at inviteBaseURL<br/>when an author sets one"]
    RS["Remote service<br/>an author's HTTP step calls"]
    SCA["Server configuration<br/>administrator"]
  end
  subgraph Operator ["Operator controlled"]
    DECL["Declarative flow files<br/>POST /import"]
    CFG["Startup config: gate_client, cache,<br/>audience, runtime crypto key"]
    EP["Email provider"]
  end
  subgraph Trusted ["Trust boundary: ThunderID data plane"]
    GATE["Gate /gate/invite<br/>SDK AcceptInvite"]
    CON["Console flow builder<br/>MCP update_flow"]
    GW["API gate<br/>/flow/execute is public"]
    FES["flowexec service<br/>start checks"]
    ENG["Flow engine<br/>challenge token, input filter"]
    EXE["Executors: Permission Validator,<br/>User Type Resolver, Identify,<br/>Share, Role, Invite, Email,<br/>Provisioning"]
    FM["Flow management<br/>validator, sharing policies"]
    SH["Sharing service<br/>visibility cache"]
    RA["Role assignment service"]
    US["User service"]
    NS["Notification sender"]
    RTS[("Runtime store<br/>encrypted flow contexts")]
    DB[("Config and identity stores")]
    AUD["Event bus<br/>audit sink to stdout"]
    SC["Server config API<br/>flow section: invitation lifetime"]
  end
  ADM -->|"HTTPS: POST /flow/execute flowId, bearer token"| GW
  ADM -.->|"uses the customer application"| BE
  BE -->|"HTTPS: POST /flow/execute flowId, unit token"| GW
  INV -->|"HTTPS: GET /gate/invite?executionId&inviteToken"| GATE
  GATE -->|"HTTPS: POST /flow/execute, no token"| GW
  INV -.->|"link, when inviteBaseURL is set"| ACC
  ACC -.->|"HTTPS: POST /flow/execute, no token"| GW
  GW --> FES --> ENG --> EXE
  CON -->|"flow API, update_flow"| FM
  DECL --> FM
  FM --> DB
  FES -->|"IsFlowVisible"| FM
  FM --> SH
  ENG --> RTS
  EXE --> SH
  EXE --> RA
  EXE --> US
  EXE --> NS
  EXE -.->|"HTTP request step, author configured"| RS
  NS -->|"SMTP: invite link"| EP
  EP --> MBX
  MBX -.-> INV
  SH --> DB
  RA --> DB
  US --> DB
  FM --> AUD
  RA --> AUD
  US --> AUD
  CFG -.-> FES
  SCA -->|"HTTPS: PUT /server-config/flow, ServerConfigUpdate"| SC
  SC -.-> FES
  SC --> AUD
```

The boundary sits at the deployment edge, with one hop that is new: the execution crosses from an authenticated administrator to an unauthenticated browser through a link that travels by email. In the template, everything the invitee's half does rests on what the admin's half wrote into the execution's runtime data, which no request input can write (`prepareContext` in `backend/internal/flow/flowexec/service.go` writes inputs to `UserInputs` only). The operator zone holds the flow files and import, the startup configuration (the link base `gate_client`, the runtime crypto key) and the email provider; the invitation's lifetime is runtime server configuration (08.5). A flow author decides which steps run in each half, may set the link's base (`inviteBaseURL`) and may add an HTTP request step whose response writes runtime data (01.4).

### Components

| Component | Task |
| --- | --- |
| API gate (`backend/internal/system/security/service.go`) | `/flow/execute` is a public path: the gate attaches a valid token's context and lets a missing, invalid or revoked token through with no subject (`handleAuthError`), so the service decides |
| `flowexec` service (`backend/internal/flow/flowexec/service.go`) | Starts by ID only for administration and invitation flows (`loadNewContext`); applies the start check (`validateFlowCaller`), the token's unit (`validateInvitationCaller`) and the flow's visibility (`validateFlowSharedWithCaller`); writes `ouId` and `inviter` into runtime data |
| Flow engine (`engine.go`, `model.go`) | Rotates a challenge token on every incomplete step and checks it on the admin's continuations (`challengeTokenInterceptor`, `ICS-1002`, 03.1); `verify` takes the invite token in its place; keeps only the inputs the paused step asks for (`onlyRequestedInputs`); rebuilds the graph from the flow's active version on each continuation |
| Flow context store (`store.go`, runtime store) | Holds the execution encrypted with AES-GCM (`encryptEngineContext`) under an absolute TTL that updates preserve (`UpdateFlowContext`); deletes it when the flow completes; an update carries no version check (07.7) |
| Flow management (`backend/internal/flow/mgt`) | Authorizes writes in the flow's unit (`authorizeFlowAction`); validates the definition on each path (`ValidateFlowDefinition`, `modeFlowTypes`); attempts to publish `flow.*` audit events; answers `IsFlowVisible` through the sharing service |
| `UserTypeResolver` | In an invitation, refuses unless `allowedUserTypes` names exactly one type (`FET-1135`); records the type and its unit (`defaultOUID`) |
| `IdentifyingExecutor` (`identify`) | Looks the typed email up across the deployment; `boundToUserType` refuses an account of another type (`FET-1054`); `continueOnNoMatch` turns no match into the new-person branch |
| `SharingExecutor` | `validate`: as the inviter only (`isInviter`), `ValidateShareIntoChildOU`, records `authorizedShare`. `share`: in an invitation, applies only that recorded share, on the owner's authority (`ShareIntoChildOU`). See the User sharing threat model, Interaction 09 |
| `RoleExecutor` | `role_selection`: as the inviter only, offers `ListAssignableRoles`, records `selectedRoles` and `rolesSelectedBy`. `role_assignment`: assigns as the recorded admin with the recorded permissions they still hold (`heldPermissions`, 07.4), all or none |
| `InviteExecutor`, `EmailExecutor` | `generate` reuses or creates the invite token and builds the link from `inviteBaseURL` or `gate_client`; `verify` compares the submitted token with the stored one. `EmailExecutor` sends the `invitation` template to the known account's email or the typed one, through the node's `senderId` |
| `ProvisioningExecutor` | With `provisioningOU: userType`, creates the account in the user type's unit after a deployment-wide existence check |
| Gate (`frontend/apps/gate/src/pages/AcceptInvitePage.tsx`, `components/AcceptInvite/AcceptInviteBox.tsx`) | Renders the SDK's `AcceptInvite`, which reads `executionId` and `inviteToken` from the URL and draws the steps the server returns |
| Event bus (`backend/internal/system/eventbus`) | Carries audit events; `audit.enabled` ships true and subscribes the stdout sink. Publication is best effort (`eventbus.TryPublish`): a 1024-event queue drops when full. Observability (`FLOW_STARTED`, `FLOW_COMPLETED`, node events) ships off |

### Authority of each step

Three terms are used in this model. A flow *acts for its caller* when only a caller who passes the start check can start it, as with invitation and administration flows. A sign-in or registration flow runs *with the server's authority*, since anyone may drive it. A write *on the owner's authority* is one the sharing service makes for the unit that owns the account.

| Step (template node) | Half | Accepts only the inviter's own token | Checks the step itself makes |
| --- | --- | --- | --- |
| Start (`loadNewContext`) | Admin's | Needs a token with a subject and a `system` or `org` permission (02) | `ouId`, visibility; writes `ouId` and `inviter` |
| Permission Validator | Admin's | No; checks the request's permissions | `system` or `org` (`FET-1027`) |
| Email prompt, Identify | Admin's | No; the challenge token is checked first | None of its own |
| Validate Share | Admin's | Yes (`isInviter`, `FET-1136`) | `ValidateShareIntoChildOU` as that token |
| Select Roles | Admin's | Yes (`isInviter`) | `ListAssignableRoles` as that token |
| Generate Invite, Send Email | Admin's | No; same request as Select Roles | None of their own |
| Verify Invite | Invitee's | No | The invite token (`FET-1073`) |
| Accept or Decline prompt | Invitee's | No | None of its own |
| Provisioning (new person) | Invitee's | No | Email kept from the admin's step (07.1), deployment-wide existence check (07.2) |
| Share | Invitee's | No; writes on the owner's authority inside `ShareIntoChildOU` | `authorizedShare` equals `user:<ouId>`; direct child of the owner |
| Assign Roles | Invitee's | No; assigns as the recorded admin (`WithRecordedCaller`) | Permissions still held, grant check (07.4) |

Two bindings follow from the code and are relied on here:
- `isInviter` compares the subject only, not the token's `ouId` (`backend/internal/flow/executor/utils.go`). An inviter who continues with a token issued for another unit is checked in the flow's unit with that token. For an `org` token both steps fail closed: **Validate Share** refuses for lack of `ActionCreateUser` there and **Select Roles** offers no role. A root `system` token passes them whatever unit it names (02.4).
- `authorizedShare` records `user:<targetOuId>`, not the account. In the template nothing between **Validate Share** and **Share** writes `userID` except Provisioning on the new-person branch, and no edge leads back to Identify; steps an author adds are 01.4 and 01.7.

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Inviting administrator | Starts an invitation for the unit their token names, types the email, picks roles | A token with a subject, an `ouId` claim, and the organization root `org` (data plane, bounded to that unit) or root `system`; the template also requires `system` or `org` |
| Customer backend | The integration the guide recommends: requests a client credentials token for the admin's unit and starts the flow for the admin | Root `system` through a role in its own unit, per the guide |
| Flow author | Creates or edits an invitation flow, including `inviteBaseURL`, `senderId`, HTTP request steps; may be an MCP agent using `update_flow` | `FlowCreate` / `FlowUpdate` in the flow's unit: `org` on the data plane, `system:flow:*` on the control plane |
| Flow sharer | Shares the flow with the units allowed to invite | `FlowUpdate` in the issuing unit (#7049) |
| Invitee | The owner of the mailbox the invitation goes to; an existing account holder or a new person | None; the link |
| Link holder | Anyone else who holds the link: a forwardee, a reader of browser history or proxy logs, an email scanner | The link |
| Execution-ID holder | Holds an execution ID without the invite token, such as a reader of server logs, which record it on failures | None by design |
| Holder of a stolen or mis-scoped token | A token for another audience, a delegated `act` token, a token of an external trusted issuer, a token revoked moments ago | What the token carries |
| Narrow permission holder | Holds only `org:user:view`, or another single permission under `system` or `org` | Passes the start check (02.3) |
| Server configuration administrator | Sets the `flow` server-config section, and so the lifetime of every invitation started afterwards | `ServerConfigUpdate`: root `system` on the data plane, `system:serverconfig:update` on the control plane |
| Remote service | A service an author's HTTP request step calls; its response can write runtime data | Whatever the author's `responseMapping` names |
| Operator | Server configuration, declarative files, import, the email provider, cache mode, log retention | Deployment configuration; import needs root `system` or the management API key |
| Database reader | Reads the runtime store directly | Database access |
| Anonymous caller | Any internet client of `/flow/execute` | None |

#### Entitlement matrix

Every cell states what the design entitles the actor to. A cell that cites a row marks a path that does not enforce the design today, or a detail the row gives.

| Actor | Author or edit an invitation flow | Share it with a unit | Start an invitation | Drive the admin's half | Pick roles | Accept or decline | Choose the new account's email | Set the invitation lifetime | Withdraw a pending invitation |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Inviting administrator (`org`) | [Yes], in their own unit | [No], unless they own the flow | [Yes], for their token's unit, when it owns the flow or a policy reaches it | [Yes], their own executions | [Yes], roles they may assign there | Not entitled; the link goes to the invitee, and is shown to the administrator when the send fails for a missing sender or recipient (05.6) | [Yes], by typing it | [No] | [No] (08.2) |
| Narrow permission holder (`org:user:view` only) | [No] | [No] | [No]; the start check admits them and the template's Permission Validator refuses (02.3) | [No] (02.3) | [No], `ActionUpdateRole` needed | Not entitled | [No] (02.3) | [No] | [No] |
| Customer backend (root `system`) | [Yes] | [Yes] | [Yes], for any unit; visibility is not checked for root (02.4) | [Yes], its own executions | [Yes], every role | Not entitled | [Yes] | [Yes], root covers it | [No] |
| Holder of another audience's token or an `act` token | [No] (02.5) | [No] (02.5) | [No] (02.5) | [No] (02.5) | [No] (02.5) | Not entitled | [No] (02.5) | [No] | [No] |
| Flow author | [Yes] | [Yes], in the owner unit | Only as an inviter | [No] | [No] | Not entitled | [No] | [No] | [No]; editing or deleting the flow makes every pending invitation of that flow fail with a server error until it expires, and a restore revives them (01.3) |
| Server configuration administrator | [No] | [No] | [No] | [No] | [No] | Not entitled | [No] | [Yes], for invitations started afterwards (08.5) | [No] |
| Invitee | [No] | [No] | [No] | [No] | [No] | [Yes], with the link | [No]; they set the password and the other attributes asked | [No] | [No]; Decline ends the invitation |
| Link holder | [No] | [No] | [No] | [No] | [No] | [No]; the link is all the proof asked, so a holder accepts as the invitee (06.1) | [No] | [No] | [No] |
| Execution-ID holder, anonymous caller | [No] | [No] | [No] | [No] | [No] | Not entitled | [No] | [No] | [No] |
| Remote service an author's step calls | [No] | [No] | [No] | [No]; it writes the runtime keys its mapping names (01.4) | [No]; it can rewrite `rolesSelectedBy` (01.4) | Not entitled | [No] | [No] | [No] |
| MCP agent with flow scopes | Edit only (`update_flow`) | [No], no tool | [No] | [No] | [No] | Not entitled | [No] | [No] | [No]; as a flow author (01.3) |
| Operator | [Yes], files and import | [Yes], import | [No] | [No] | [No] | Not entitled | [No] | [Yes], declared `flow` section | [No]; see 08.2 for what an operator can do |
| Database reader | [No] | [No] | [No] | [No] | [No] | [No] without the runtime crypto key (08.4) | [No] | [No] | [No] |

A stolen token carries the cells of its holder until revocation reaches the gate (60 s, 02.6). On the data plane the `org` permission that lets an administrator invite also lets them author flows in their unit.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Email provider and mail path | Carries the invite link to the mailbox. Transport security and provider authentication are the email provider model's (#5524). Whoever reads the message, scanners included, holds the link |
| Invitee's browser | Holds the link in the address bar and history. ThunderID sets `X-Frame-Options: DENY` on every response and no `Referrer-Policy`; the CSP is report-only unless configured (`backend/internal/system/csp/policy.go`) |
| `@thunderid/react` 1.26.0 | The Gate's `AcceptInvite` component, pinned in the root `pnpm-workspace.yaml` and not in this checkout. Its handling of the URL is the SDK development model's |
| Customer backend | Holds a root token and is the only check on which admin invites into which unit with which roles when it starts the flow (02.4) |
| Sharing framework, user service, role assignment service | `ShareIntoChildOU`, `authorizeShareInto`, `ListAssignableRoles` and `AddAssigneesToRoles`. See the User sharing threat model and the role area |

## Threats and mitigations

### Out-of-scope interactions and risks

- Compromise of the email provider or the mailbox. Whoever controls the mailbox controls acceptance, by design (05.3, 06.1).
- A compromised customer backend, which holds a root token by the guide's design (02.4).
- Who may write or reshare a flow's sharing policies (#7049). This model takes "the unit sees the flow" as a trust input at the start.
- Rendering of template content and which runtime keys a template may read (#5857). 04.3 records what an invitation puts into runtime data.
- The prompts and inputs a flow author may place on a Gate page. The template's texts come from translations the flow definition references, and an author can write other prompts, which the deployment's own Gate renders under its domain. Owned by flow management, which has no model yet.
- Rate limiting. ThunderID ships no rate limiter; the operator limits `/flow/execute` at the ingress, which is the compensating control for 05.1. It is not one for 06.2: an ingress cannot count failed `verify` attempts per execution.
- The **Generate Invite** step's link generation, including its `inviteBaseURL` property. It is the flow engine's and is shared with onboarding and recovery flows; it is not rated here.
- Which unit may use a notification sender. It is the notification service's to decide (#5524); it is not rated here.
- Recording that an invited email address was proven. It belongs to attribute verification.
- Normalizing email addresses before lookup and storage. It belongs to the user store.
- Response hardening headers for the Gate's pages (`Referrer-Policy`, an enforced CSP). They are #1979's.
- Visibility of shared resources is cached per node, so a change reaches other nodes after the cache period. Owned by #5462.

### Interactions

#### 01: Authoring, binding and sharing an invitation flow

**Description**

An invitation flow is a flow of type `INVITATION`. Creating, updating, restoring and deleting one need `FlowCreate`, `FlowUpdate` or `FlowDelete` in the flow's unit (`authorizeFlowAction` in `backend/internal/flow/mgt/service.go`): `org` on the data plane, bounded to the token's unit, and `system:flow:*` on the control plane. A flow a control plane deployed or a file declared is read-only. The Console offers the **Invite into Organization** template (`templates.json`); bootstrap ships no invitation flow, only the `invitation` email template. MCP `update_flow` can change an invitation flow's nodes. `POST /import` and declarative files run `ValidateFlowDefinition` too.

The validator limits `role_selection` and `validate` to invitation flows, `role_assignment` to invitation and registration flows, and `share` to invitation, sign-in and registration flows (`modeFlowTypes`); the executors check the same at run. `requiredExecutorsByFlowType` has no entry for invitation flows, so a flow saves without a Permission Validator, a User Type Resolver or **Validate Share**. An invitation flow binds to no application, cannot be started by type, and a flow running with the server's authority cannot `CALL` it (`FES-1031`). Each continuation rebuilds the graph from the flow's active version (`loadContextFromStore`).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Flow author, MCP agent, operator | Flow management service, validator, sharing service | Flow definition and versions, sharing policies, `invitation` email template |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Flow author or MCP agent
  participant G as API gate
  participant M as Flow management
  participant V as Validator
  participant DB as Config store
  A->>G: POST /flows or PUT /flows/{id} (INVITATION)
  G->>M: create or update
  alt no FlowCreate or FlowUpdate in the flow's unit
    M->>A: 403
  else flow declared or control plane managed
    M->>A: read-only refusal
  else
    M->>V: ValidateFlowDefinition
    alt a mode outside its flow types, or a missing role ID
      V->>A: FLM error
    else
      M->>DB: store version, publish flow.create or flow.update
      M->>A: 201 or 200
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | A flow definition names executors, roles, a sender ID and URLs, not secrets |
| Communication medium | [M-NT], [M-DB], [M-FS] | API over the network; declarative files and import on the file system |
| Transport security | [TLS] | Minimum TLS version from server configuration |
| Authentication | Management API bearer token; management API key for import | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `FlowCreate`, `FlowUpdate`, `FlowDelete` in the flow's unit; root or the API key for import | Sharing policies need `FlowUpdate` in the issuing unit (#7049) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 01.1 | [Elevation of Privilege] | An author places `validate` or `role_selection` in a user onboarding, administration or recovery flow, or `role_assignment` in a sign-in flow, so a mode built for an inviter's token runs where nobody started it as one | [No] | `modeFlowTypes` in `backend/internal/flow/mgt/validator.go` refuses the node at save on each path, declarative files included, and `roleModeFlowTypes` and `sharingModeFlowTypes` refuse it at run |
| 01.2 | [Elevation of Privilege] | A sign-in or registration flow `CALL`s an invitation flow, lending the server's authority to its steps | [No] | `handleCallResponse` in `backend/internal/flow/flowexec/engine.go` refuses the call when the calling flow runs on the server's authority and the called flow acts for its caller (`FES-1031`). Refusing such a flow at save is #6765 (PR #6766, open) |
| 01.3 | [Tampering] | An edit, restore or delete of the flow changes what every pending invitation does, because each continuation runs the flow's current version, not the one the admin started | [Yes] | **Bounded.** `loadContextFromStore` rebuilds the graph from the active version. Only holders of `FlowUpdate` in the owner unit can edit, and a pending invitation lasts at most its lifetime (08.5). A deleted flow or a removed node answers each continuation with a server error until the invitation expires; a restore revives it. The execution should pin its version (tracking: #2076). Recorded as a residual |
| 01.4 | [Tampering] | A step the author adds writes a recorded key, `inviter`, `ouId`, `authorizedShare`, `selectedRoles`, `rolesSelectedBy` or `userID`, so a remote service chooses the unit, the share or the admin the roles are assigned as | [Yes] | **Deferred.** Request inputs cannot write runtime data (`prepareContext`), but an HTTP request step's `responseMapping` stores a remote service's value under any key it names, and the flow engine reserves no runtime keys for any feature. The author must not map a response to these names (tracking: #6176). Recorded as a residual |
| 01.5 | [Repudiation] | A change to an invitation flow, or to who may run it, leaves no record of who made it | [Yes] | **Bounded.** For a write that reaches the service, `publishFlowEvent` in `backend/internal/flow/mgt/service.go` attempts to publish `flow.create`, `flow.update`, `flow.delete`, `flow.restore` or `flow.sharing_policy.*` with the actor, the flow ID and the outcome, while `audit.enabled` is true (the default). Publication is best effort: the 1024-event queue drops when full (`eventbus.TryPublish`) and the change still succeeds. A declarative file edit publishes nothing and is the operator's change control. The event holds no diff; the flow's last 10 versions show what changed, not who changed it (tracking: #5591). Recorded as a residual |
| 01.6 | [Elevation of Privilege] | A declarative file or an import carries an invitation flow the API would refuse | [No] | Both paths run `ValidateFlowDefinition`; import also runs `authorizeFlowAction` and needs root or the management API key. Declarative files are the operator's, and a declared flow is read-only at runtime |
| 01.7 | [Elevation of Privilege] | **Share** applies to another account than the one the admin approved: an author sets `userID` again after **Validate Share**, such as with a second Identify in the invitee's half where the invitee types the email, or gives **Share** a `resourceId` of its own | [Yes] | **Accepted.** `authorizedShare` records `user:<targetOuId>`, not the account, and **Share** resolves `resourceId` when it runs (`backend/internal/flow/executor/sharing_executor.go`). `ShareIntoChildOU` still requires the account's owner to be the target's parent, so the reach is an account the parent owns, shared into a unit the inviter was authorized for. It needs a flow its author built this way; the template identifies the account once, before **Validate Share**, and is not affected. Binding the account means recording it at **Validate Share** for an existing account and, on the new-person branch, where no account exists yet, accepting only the one this run's Provisioning created |

#### 02: Starting an invitation

**Description**

The caller posts `{"flowId": ...}` to `POST /flow/execute` on the data plane, optionally with `email` and `roles` inputs to skip the prompts. The gate lets the request through with or without a valid token. `loadNewContext` then checks, in order:

1. `validateFlowCaller`, the start check: a subject, not a runtime context, and any permission under `system` or `org`; else `FES-1017` or `FES-1019`. It runs before the flow is resolved.
2. The flow, read as the server, is an administration or invitation flow; else `FES-1018`.
3. `validateInvitationCaller`: the token names a unit (`ouId`); else `FES-1027`.
4. `validateFlowSharedWithCaller`: root `system` skips it; otherwise `IsFlowVisible` must hold for the token's unit; else `FES-1029`.

`loadNewContext` then writes the token's unit as `ouId` and its subject as `inviter`, and the flow runs with the caller's own context. The template's first step is a Permission Validator requiring `system` or `org` (`FET-1027`). The Console starts no invitation, and MCP neither starts nor continues one (02.9).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Inviting administrator, customer backend | API gate, `flowexec` service, flow management (`IsFlowVisible`), Permission Validator | A new execution with `ouId` and `inviter` in its runtime data |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Admin or backend
  participant G as API gate
  participant S as flowexec service
  participant F as Flow management
  participant E as Flow engine
  C->>G: POST /flow/execute {flowId}
  G->>S: request, as the token or as runtime
  alt runtime context, no subject, or no system or org permission
    S->>C: 401 FES-1017 or 403 FES-1019
  else flow not administration or invitation
    S->>C: 403 FES-1018
  else token names no unit
    S->>C: 403 FES-1027
  else
    opt caller lacks root system
      S->>F: IsFlowVisible(flowId, ouId)
    end
    alt unit neither owns nor sees the flow
      S->>C: 403 FES-1029
    else
      S->>E: run with ouId and inviter from the token
      alt template Permission Validator lacks system or org
        E->>C: FET-1027
      else
        E->>C: email prompt, executionId, challengeToken
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | The response carries the execution ID and a challenge token, which together drive the admin's next step |
| Communication medium | [M-NT], [M-DB] | HTTPS, then the runtime store |
| Transport security | [TLS] | |
| Authentication | Bearer access token with a subject | Revoked and invalid tokens degrade to a runtime context and are refused |
| Accessibility | [Public] path, [Restricted] by the service | |
| Authorization and Access Control | Any `system` or `org` permission, an `ouId`, flow visibility; the template adds `system` or `org` | Root `system` skips the visibility check |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 02.1 | [Spoofing] | An anonymous caller, or one presenting an expired, invalid or revoked token, starts an invitation and sends an email from the deployment | [No] | `validateFlowCaller` in `backend/internal/flow/flowexec/service.go` refuses a runtime context or a missing subject before the flow is resolved (`FES-1017`). A revoked token arrives with no subject (#7011) once the revocation has reached the gate (02.6), while `server.security.token_revocation.enabled` is true, as shipped |
| 02.2 | [Elevation of Privilege] | A caller invites into a unit other than their own: by a token naming no unit, by an `ouId` input, or through a unit that neither owns nor was shared the flow | [No] | `validateInvitationCaller` (`FES-1027`) and `validateFlowSharedWithCaller` (`FES-1029`) in `service.go`. `ouId` comes from the token; inputs land in `UserInputs`, which no executor in the template reads for the unit. Author-added steps are 01.4 |
| 02.3 | [Elevation of Privilege] | A holder of one narrow permission, such as `org:user:view`, starts an invitation flow whose author left out the Permission Validator and drives its admin steps | [No]; placing the validator is the flow author's choice | The template refuses the holder at its first step (`FET-1027`). Without the validator the server still enforces each step's own permission: **Validate Share** requires `ActionCreateUser` in the unit (`authorizeShareInto` in `backend/internal/user/service.go`), and **Select Roles** offers nothing without `ActionUpdateRole` (`ListAssignableRoles`). What the holder learns at **Identify** is 03.4. Open #6752 lowers the template's validator to `user:create`; re-rate this row when it merges |
| 02.4 | [Elevation of Privilege] | The guide's customer backend holds root `system`, so its token starts invitations for any unit with no visibility check and passes every share and role check; a compromised backend, or a bug in its per-admin checks, invites anyone into any unit with any role | [No]; giving the backend root `system` is the deployer's choice | Root `system` is trusted in every model, and the guide (`invite-members.mdx`) makes the backend's own checks the control. The server still enforces `requireDirectChild` in `backend/internal/sharing/service.go` for root (03.2). The Production Deployment Guidelines say to keep the token server-side, check the admin's unit and role IDs, and prefer a client that holds `org` in the unit |
| 02.5 | [Spoofing] | A token issued for another application or resource server, or a delegated `act` token, with the right permission and `ouId`, starts an invitation, and the inviter recorded is the token's `sub`, not the acting agent | [Yes] | **Bounded.** The REST gate checks a self-issued token's audience only when `server.security.rest.audience` is set (`jwt_authenticator.go`), and it ships unset. The token must still carry a `system` or `org` permission and an `ouId`. Operators should set the audience; today it cannot differ from the MCP server's (tracking: #4262). Recorded as a residual |
| 02.6 | [Spoofing] | A suspended or removed administrator's token keeps starting invitations until revocation reaches the gate | [Yes] | **Bounded.** The gate syncs revocations every 60 s (`server.security.token_revocation.sync_interval_seconds`); after that the token is refused as in 02.1. A trusted issuer's token (02.11) carries no revocation subject, so ThunderID stops it only by `jti` or token family; otherwise it lasts until that issuer's expiry. Recorded as a residual |
| 02.7 | [Repudiation] | An invitation's start and send leave no audit record, and through the customer backend the recorded inviter is the backend's client ID, not the human admin | [Yes] | **Accepted.** Not yet implemented: the flow publishes only observability events (`FLOW_STARTED`, `FLOW_COMPLETED`, node events), which ship off, and no audit event names the inviter, the unit, the email or the roles (tracking: #5591). Recorded as a residual with 07.8 |
| 02.8 | [Information Disclosure] | A `/flow/execute` response carrying an execution ID and a challenge token is kept by a cache between the server and the caller | [Yes] | **Open.** `WriteSuccessResponse` in `http_util.go` sets no `Cache-Control`. A POST response is cacheable only with explicit freshness (RFC 9110 §9.3.3), so the exposure is small. Mark the responses `no-store` (tracking: to file; one issue with the App-native SSO threat model's 01.7). Recorded as a residual with 02.10 |
| 02.9 | [Elevation of Privilege] | An MCP agent or a Console user starts or continues an invitation without the checks above | [No] | `onboard_users` runs `USER_ONBOARDING` by type, and `checkOnboardingExecution` in `backend/internal/flow/flowexec/tools.go` refuses an execution ID that belongs to another flow. The Console has no launcher for invitation flows: "Add user" renders the SDK's `InviteUser` |
| 02.10 | [Denial of Service] | Any caller sends a very large body, such as an `inputs` map with thousands of role IDs, and the server decodes it whole | [Yes] | **Open.** `DecodeJSONBody` reads the body with no size cap, and the server sets no `ReadTimeout` (`cmd/server/main.go`). `uniqueFields` in `role_executor.go` is quadratic in the number of role IDs; only the inviter's own token reaches it. Cap bodies at the ingress until the server does (tracking: to file; one issue with the App-native SSO threat model's 01.6). Recorded as a residual with 02.8 |
| 02.11 | [Spoofing] | A token from an external trusted issuer, carrying the right permission and an `ouId`, starts an invitation, and that issuer decides who the inviter is and for which unit | [No] by default; configuring a trusted issuer is the operator's choice | `verifyToken` in `backend/internal/system/security/jwt_authenticator.go` accepts only this server's issuer and the one in `server.security.trusted_issuer.issuer`, which ships empty. When an operator sets it, that issuer's tokens are verified against its JWKS, audience and `required_claims`, and their `sub`, `ouId` and `scope` are taken as given; configure only an issuer trusted to set all three. Roles such an inviter selects are assigned only if its subject is also a local account holding the permissions (`heldPermissions` in `role_executor.go` reads stored assignments); otherwise the invitee joins without roles (07.6) |
| 02.12 | [Information Disclosure] | A caller holding any permission under `system` or `org` in one unit sends flow IDs to `POST /flow/execute` and learns which exist, which are invitation flows, and which another unit keeps to itself | [Yes] | **Bounded.** `loadNewContext` answers `FLM-1003` for a missing flow, `FES-1018` for another type and `FES-1029` for a flow of another unit. Flow IDs are server-generated UUIDv7 values, so the caller must already hold one, and must pass the start check. The cases should answer alike. Recorded as a residual |

#### 03: Finding the invitee and authorizing the share

**Description**

The admin submits an email. `IdentifyingExecutor` looks it up across the deployment, as typed (`executeIdentify`). With `boundToUserType`, an account of another type fails with `FET-1054`; several matches fail with `FET-1003`; with `continueOnNoMatch`, no match shows **No Account Found**, and **Invite** continues for a new person. **Validate Share** then runs for the account, or for the user type's unit as the future owner, and refuses unless the caller is the inviter with their own token (`isInviter`, `FET-1136`). `ValidateShareIntoChildOU` then requires the target to be a direct child of the owner (`requireDirectChild`, `SHR-1030`) and calls `authorizeShareInto`: `ActionCreateUser` in the target unit (`SSE-4030`), no declarative mode, and a mutable account. A refusal returns to the email prompt with the service's own code (`refusalResponse`). On success the step records `authorizedShare` as `user:<unit>`. Each continuation needs the challenge token the previous response carried (`ICS-1002`).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Inviting administrator | `IdentifyingExecutor`, `SharingExecutor`, sharing service, user service | The invitee's account or its absence, `authorizedShare` in runtime data |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Admin
  participant E as Flow engine
  participant I as Identify
  participant X as Validate Share
  participant S as Sharing service
  A->>E: email, challengeToken
  alt challenge token wrong or missing
    E->>A: ICS-1002
  else
    E->>I: identify(email) across the deployment
    alt account of another type, or several
      I->>A: FET-1054 or FET-1003, back to the email prompt
    else no account
      I->>A: No Account Found, Invite or Use Another Email
      A->>E: Invite, challengeToken
    end
    opt one account of the type, or Invite chosen
      E->>X: validate(user, account or the type's unit, ouId)
      alt caller is not the inviter with their own token
        X->>A: FET-1136
      else
        X->>S: ValidateShareIntoChildOU
        alt target not a direct child, or no ActionCreateUser there
          S->>A: SHR-1030 or SSE-4030, back to the email prompt
        else
          X->>E: authorizedShare = user:ouId
        end
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | An email and whether an account holds it |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | The challenge token on every step; the inviter's own token on **Validate Share** | |
| Accessibility | [Public] path; [Restricted] at **Validate Share** | |
| Authorization and Access Control | `isInviter`; `ActionCreateUser` in the target unit; direct child of the owner | Identify runs before any of these and is not bounded to a unit |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 03.1 | [Spoofing] | Another administrator of the unit, an anonymous caller or a holder of the execution ID sends the admin's next step and authorizes a share or picks roles in the inviter's name | [No] | `validate` and `role_selection` require `isInviter` in `backend/internal/flow/executor/utils.go`: the request's own token, with the subject recorded at start (`FET-1136`; `TestAnotherAdmin_CannotContinueTheInvitersSteps`). The admin's steps also need the rotating challenge token (`ICS-1002`), which a node's `skipInterceptors` cannot remove (`shouldApplyToNode`); no test sends a wrong one here |
| 03.2 | [Elevation of Privilege] | The admin shares an account into a unit that is not a direct child of its owner, such as a grandchild or another tree | [No] | `requireDirectChild` in `ValidateShareIntoChildOU` and again in `ShareIntoChildOU` (`SHR-1030`), for every caller, root included. Test `TestGrandchildAdmin_Refused` |
| 03.3 | [Elevation of Privilege] | An admin who may not create users in the unit, or a deployment in declarative mode, authorizes a share; or an immutable account is shared | [No] | `authorizeShareInto` requires `ActionCreateUser` in the target through `IsActionAllowed`, refuses in declarative mode and checks `checkUserMutable` (`backend/internal/user/service.go`) |
| 03.4 | [Information Disclosure] | An administrator learns whether an email belongs to an account anywhere in the deployment, including people in sibling organizations: the existing-user path, **No Account Found**, `FET-1054`, `FET-1003` and a share refusal (`SHR-1030`, `SSE-4030`) each answer differently | [Yes] | **Accepted.** For now: closing it needs conditional branching in flows (#5145), and it is looked at again when that lands. `IdentifyEntity` is deployment-wide and runs before **Validate Share**; `boundToUserType` narrows by type, not by unit. Bounded to callers who pass the start checks, and to the flow's user type. Recorded as a residual |
| 03.5 | [Process Risk] | The admin mistypes the email, and a stranger who reads that mailbox accepts with the roles the admin picked | [Yes] | **Accepted.** On the new-person branch the admin confirms the address on **No Account Found**; the existing-account branch has no confirmation. Nothing lists or withdraws a sent invitation (tracking: #3880). Recorded as a residual with 08.2 |

#### 04: Picking the roles

**Description**

`RoleExecutor` in `role_selection` mode refuses unless the caller is the inviter (`FET-1136`), then lists the roles the caller may assign in the flow's unit (`ListAssignableRoles` in `backend/internal/role/assignment_service.go`): nothing unless the caller may update roles there (`ActionUpdateRole`), else the unit's own roles and shared roles the unit may assign (`requireAssignableInOU`), limited to roles granting nothing the caller lacks (`GrantableMemberships`). Roles the node fixes in its `roles` property must all be assignable (`FET-1133`); otherwise the step prompts with a `ROLE_SELECT` input and accepts `roles` as space-separated IDs. With nothing assignable it completes without roles (`TestAdminWhoMayNotAssignRoles_InvitesWithoutARole`). `recordSelection` writes `selectedRoles` and `rolesSelectedBy`: the caller's subject, unit and token permissions, as JSON.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Inviting administrator | `RoleExecutor`, role assignment service, authorization service | `selectedRoles` and `rolesSelectedBy` in runtime data |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Admin
  participant R as Select Roles
  participant RA as Role assignment service
  A->>R: roles, challengeToken
  alt caller is not the inviter
    R->>A: FET-1136
  else
    R->>RA: ListAssignableRoles(ouId) as the caller
    alt a picked role is not assignable
      R->>A: role prompt with FET-1133
    else
      R->>R: record selectedRoles and rolesSelectedBy
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Role IDs and names; the admin's permission list in `rolesSelectedBy` |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | The inviter's bearer token and the challenge token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `ActionUpdateRole` in the unit; the grant check | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 04.1 | [Elevation of Privilege] | The admin picks a role of another unit, a shared role the unit may not assign, or a role granting permissions the admin lacks | [No] | Every picked or fixed role must be in `ListAssignableRoles` for the flow's unit as the caller (`FET-1133`), which applies `requireAssignableInOU` and `GrantableMemberships`. Test `TestRoleNotAssignable_NotOffered`. The role service checks again at acceptance (07.4) |
| 04.2 | [Tampering] | The invitee, or anyone continuing later, sends `roles` and changes what is assigned | [No] | In the template only `role_selection`, behind `isInviter`, writes `selectedRoles`, which lives in runtime data that inputs cannot write. A later request keeps only the inputs its paused step asks for (`onlyRequestedInputs` in `backend/internal/flow/flowexec/model.go`). Author-added steps are 01.4 |
| 04.3 | [Information Disclosure] | The admin's whole token permission list (`rolesSelectedBy`), the inviter's subject and the stored invite token sit in runtime data, which an email template can print into the message | [No] for the shipped template; another template is its author's choice | The shipped `invitation` template (`01-default-resources.yaml`) renders translations, design tokens and `inviteLink`, and the context is encrypted at rest (08.4). `resolveTemplateData` in `email_executor.go` passes all runtime data to the renderer, so another template, or a translation that embeds `{{ctx(...)}}`, can print any key. Template, translation and theme writers are trusted for the message and owned by the notification template model (#5857) |

#### 05: Generating and emailing the invite link

**Description**

`InviteExecutor` in `generate` mode reuses the stored invite token or creates one with `GenerateUUIDv7`: a 48-bit millisecond timestamp and 74 random bits from `crypto/rand`. It builds the link (`generateInviteLink`) from the node's `inviteBaseURL` if set, else from `gate_client` plus `/invite`, with `executionId` and `inviteToken` in the query. `EmailExecutor` sends the `invitation` template: translated text, design tokens and `{{ctx(inviteLink)}}`, with no inviter, unit or role. The recipient is the known account's stored email, else the typed one; the sender is the node's `senderId`, which the template leaves unset. A send with no sender, or an unknown one, fails with `FET-1038`, and one with no recipient with `FET-1037`; both show the link to the administrator (05.6). A server-side failure (the provider is down, the template does not render, or the typed address is invalid) answers 500, and on a continuation `execute` then removes the execution. The email leaves before the execution is stored (05.5). The recipient is logged masked.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Admin's request | `InviteExecutor`, `EmailExecutor`, notification sender | The email provider, the invitee's mailbox |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant E as Flow engine
  participant G as Generate Invite
  participant M as Send Email
  participant N as Notification sender
  participant P as Email provider
  E->>G: generate
  G->>G: token = UUIDv7, link = inviteBaseURL or gate_client
  E->>M: send(template invitation)
  alt no recipient or no sender
    M->>E: FET-1037 or FET-1038, with the link for the admin
  else
    M->>N: SendEmail(senderId, recipient, rendered)
    alt rendering or provider failure, or an invalid address
      N-->>M: server error
      M->>E: 500, execution removed on a continuation
    else
      N->>P: SMTP
      P-->>M: accepted
      M->>E: Invitation Sent, pause at verify
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The link carries a credential that accepts the invitation |
| Communication medium | [M-IN], [M-DB], [M-NT] | In process, the runtime store, then SMTP |
| Transport security | [TLS] as the provider is configured | The provider's TLS settings are the email provider model's (#5524) |
| Authentication | The provider's credentials | |
| Accessibility | [Public] | The destination is the address the admin typed or the account's email |
| Authorization and Access Control | Runs only after `validate` and `role_selection` passed in the same branch | In the template; a flow without them sends to whoever drives it |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 05.1 | [Denial of Service] | An administrator sends invitation emails to any addresses, at any volume, from the deployment's provider, spamming people from the deployment's domain and using up a provider quota that OTP and recovery emails share | [Yes] | **Bounded.** One email per execution for requests sent in turn: `getOrGenerateToken` reuses the stored token and each branch has one send step, so another email needs another start, which passes 02's checks. The same continuation sent twice at once can send twice, since continuations are not serialized (07.7). ThunderID does not rate-limit, and nothing stops an admin from inviting again an address whose owner declined. Limit `/flow/execute` at the ingress and sends per sender at the provider. Recorded as a residual with 06.2 |
| 05.2 | [Spoofing] | An administrator puts their own text, a name or a link, into a message sent from the deployment's domain, for phishing | [No] for the shipped template; another template is its author's choice | No admin input reaches the shipped `invitation` template, which renders translations, design tokens and `inviteLink` (`01-default-resources.yaml`). A flow that names another template can print typed values (04.3) |
| 05.3 | [Information Disclosure] | The link, a bearer credential, crosses the provider and sits in the mailbox, where a relay, a mailbox reader or a link scanner reads it | [Yes] | **Accepted.** Email is the delivery channel by design; what a holder of the link can do is 06.1. Use TLS to the provider (#5524) and shorten the lifetime (08.5). Recorded as a residual with 06.1 |
| 05.4 | [Spoofing] | The invite token is predictable or repeats across invitations | [No] | Each execution gets its own token from `GenerateUUIDv7`, whose 74 non-time bits come from `crypto/rand` (`backend/internal/system/utils/uuidutil.go`). The timestamp part reveals when the invitation was made. Guessing, and a UUID used as a bearer token, are 06.2 |
| 05.5 | [Operational Risk] | The invitation email leaves before the execution is stored, so a failed store write or a crash in between leaves the invitee with a link that opens nothing and the admin with a server error | [Yes] | **Bounded.** `execute` in `backend/internal/flow/flowexec/service.go` runs the engine, which sends, and stores the context afterwards. The link then opens nothing (`FES-1004` when no context was stored), so the failure is closed; the admin starts again, which sends another email. The send should follow the store write. Recorded as a residual with 07.6 |
| 05.6 | [Elevation of Privilege] | The send fails because its step names no sender, as in the shipped template, or an unknown one (`FET-1038`), or finds no recipient (`FET-1037`), and the response shows the invite link to the inviting administrator, who opens it and accepts in the invitee's place (06.1) without the mailbox owner | [Yes] | **Accepted.** By design the administrator gets the link to pass on when no email can be sent: `withUndeliveredInviteLink` in `backend/internal/flow/executor/email_executor.go` adds it on these two failures only (test `TestUndeliveredInvite_LinkGoesToTheAdmin`). A server-side failure and a `bestEffort` step return no link. The reach is what this administrator could invite: the unit **Validate Share** authorized (03.2) and the roles they may assign (04.1). Name a working provider in `senderId` on each send step. Recorded as a residual with 06.1 |

#### 06: Opening the link and accepting or declining on the Gate

**Description**

The link opens `/gate/invite`, where the Gate renders the SDK's `AcceptInvite`, which reads `executionId` and `inviteToken` from the URL and posts them to `/flow/execute` with no bearer token. `InviteExecutor` in `verify` mode takes the invite token in place of the challenge token and compares it with the stored one; a mismatch fails with `FET-1073` and leaves the execution at verify. On a match the flow shows **Join the Organization** with **Accept** and **Decline**. **Decline** ends the flow and writes nothing (`TestDecline_WritesNothing`); the inviter is not told. The template has no sign-in, session or assertion step. These requests carry no cookie or other ambient credential, so a forged cross-site request has nothing to ride on, and the server allows no CORS origin by default; an accept page at `inviteBaseURL` needs its origin in the CORS list. ThunderID's access log skips `/gate/` and records paths without query strings.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Invitee or link holder | Gate, SDK `AcceptInvite`, `InviteExecutor`, flow engine | The execution's position, the invitee's decision |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Invitee browser
  participant GT as Gate /gate/invite
  participant E as Flow engine
  participant V as Verify Invite
  B->>GT: GET ?executionId&inviteToken
  GT->>E: POST /flow/execute {executionId, inputs.inviteToken}
  alt execution expired or completed
    E->>GT: FES-1004
  else
    E->>V: verify
    alt token does not match
      V->>GT: FET-1073, execution stays at verify
    else
      E->>GT: Join the Organization, Accept or Decline
      alt Decline
        GT->>E: action decline
        E->>GT: Invitation Declined, execution removed
      else Accept
        GT->>E: action accept
        E->>GT: continues in Interaction 07
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The execution ID and invite token in the URL accept the invitation |
| Communication medium | [M-NT] | Browser to the Gate and `/flow/execute` |
| Transport security | [TLS] | |
| Authentication | Possession of the invite token | No sign-in by design |
| Accessibility | [Public] | |
| Authorization and Access Control | The token match; the inputs the paused step asks for | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 06.1 | [Spoofing] | Someone other than the addressee holds the link (a forwardee, a reader of browser history or proxy logs, a link scanner) and accepts: an existing account is shared without its owner's choice, and a new account is created under the invited email with a password the holder picks | [Yes] | **Accepted.** Possession of the link stands for control of the mailbox by design, as in recovery, and an existing account accepts with no sign-in; a failed send shows it to the admin too (05.6). Bounded to one completion (08.1; requests sent together can both run, 07.7), the lifetime (08.5), and the unit and roles the admin authorized. An administrator of the owner unit can unshare an account whose owner did not accept (User sharing threat model, Interaction 07). A sign-in for existing accounts would close it (tracking: #6214 for the lifetime). Recorded as a residual with 05.3 |
| 06.2 | [Spoofing] | An attacker who has an execution ID guesses the invite token | [Yes] | **Bounded.** 74 random bits, an absolute lifetime (08.5) and an execution ID to know first. Deviations from NIST SP 800-63A-3 §4.4.1.6 and OWASP ASVS 5.0 V6.4.1: `verify` has no attempt cap and compares with `!=`; the token is valid for one completion, not one use, so the link verifies repeatedly until someone accepts or declines; and it is a UUIDv7 used as a bearer capability, which RFC 9562's security considerations advise against. `verify` should take a `cryptolib.GenerateSecureToken` value, compare in constant time and void it after a few failures. Recorded as a residual with 05.1 |
| 06.3 | [Privacy Risk] | The invitee accepts without being told which organization, which administrator or which roles: neither the email nor the prompt names them, so they cannot tell a wanted invitation from an unwanted one | [Yes] | **Open.** The prompt and the `invitation` email carry fixed text only. The prompt should name the unit and the roles, as attributed plain text with a length cap and no bidirectional or control characters (tracking: to file). Recorded as a residual |
| 06.4 | [Elevation of Privilege] | Accepting signs the link holder in, or returns a token or an SSO session, so the link becomes a sign-in credential | [No] | The template (`templates.json`) has no session, assertion or authentication step; the last screen tells the invitee to sign in. Signing in to the unit is the OU-bounded sign-in and org switch threat model's |
| 06.5 | [Tampering] | Merely opening the link, by the invitee by mistake or by a scanner that runs scripts, shares the account or creates one | [No] | `verify` writes nothing: it moves the execution to the **Accept** prompt, and in the template the share and the account are written only by the steps after an **Accept** action (`prompt_accept_*`) |
| 06.6 | [Denial of Service] | A holder of the execution ID alone blocks the invitation by submitting wrong tokens to `verify` | [Yes] | **Bounded.** A failed `verify` answers `FET-1073` and leaves the execution at the verify step, so the correct token still passes. But `execute` in `backend/internal/flow/flowexec/service.go` writes the context back after a failed step too, with no version check, so a wrong-token request that overlaps the invitee's own can return the execution to verify; the invitee reopens the link. Recorded as a residual with 07.7 |
| 06.7 | [Tampering] | A page on another origin loads `/gate/invite` in a frame and tricks the invitee into clicking **Accept** | [No] for the Gate ThunderID serves | `SecurityHeadersMiddleware` in `backend/internal/system/middleware/securityheaders.go` sets `X-Frame-Options: DENY` on every response, whatever the CSP mode; the CSP's `frame-ancestors 'none'` ships report-only. A page named in `inviteBaseURL`, or a Gate hosted elsewhere, sets its own headers |

#### 07: Applying the acceptance: account, share and roles

**Description**

For a new person, **Accept** runs `ProvisioningExecutor` with `provisioningOU: userType`: it asks for the attributes and credentials the user type's schema lacks, with the email kept from the admin's input, checks deployment-wide that no account matches (`resolveExistingEntity`; a match fails with `FET-1007`), creates the account in the user type's unit and records `userID`. The invitee's steps carry no token. **Share** refuses unless `authorizedShare` equals `user:<ouId>` (`FET-1137`), then `ShareIntoChildOU` applies the share on the owner's authority, rechecking `requireDirectChild` (User sharing threat model, Interaction 09). **Assign Roles** reads `rolesSelectedBy`, keeps the recorded permissions the admin still holds (`heldPermissions`), assigns nothing when none remain (`FET-1134`, **You Have Joined** without roles), and otherwise calls `AddAssigneesToRoles` as that admin (`WithRecordedCaller`), all or none, with the role service's grant check. Each executor writes as it runs and nothing undoes an earlier step (07.6).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Invitee or link holder | `ProvisioningExecutor`, `SharingExecutor`, `RoleExecutor`, user, sharing and role assignment services | A new account in the user type's unit, the owner's sharing policy, role assignments in the flow's unit |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Invitee
  participant P as Provisioning
  participant X as Share
  participant R as Assign Roles
  participant RA as Role assignment service
  alt existing account
    B->>X: Accept, share(user, userID from Identify, ouId)
  else new person
    B->>P: Accept, then details and password
    alt an account already has the email
      P->>B: FET-1007, flow error
    else
      P->>P: create in the user type's unit, userID
      P->>X: share(user, userID, ouId)
    end
  end
  opt Share reached
    alt authorizedShare differs, or the sharing service refuses
      X->>B: FET-1137 or the service's own code
    else
      X->>X: ShareIntoChildOU on the owner's authority
      X->>R: assign
      alt recorded admin holds none of the recorded permissions
        R->>B: FET-1134, You Have Joined without roles
      else
        R->>RA: AddAssigneesToRoles as the recorded admin
        alt grant check refuses any role
          RA->>B: FET-1134, You Have Joined without roles, nothing assigned
        else server error from a store or service
          RA->>B: 500, execution removed
        else
          RA->>B: You Have Joined
        end
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The new account's password and attributes |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | None at this step; the invite token was checked in 06 | |
| Accessibility | [Public] | |
| Authorization and Access Control | The share on the owner's authority; roles as the recorded admin with the permissions still held | In the template, what the admin's half recorded bounds each write |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 07.1 | [Tampering] | The invitee replaces the email the admin invited when entering their details, creating an account under another address with the unit and roles meant for the invited one | [No] | The email is kept in `UserInputs` from the admin's step, so Provisioning does not ask for it (`isAttrSatisfied` in `provisioning_executor.go`) and `onlyRequestedInputs` drops an `email` the invitee sends |
| 07.2 | [Elevation of Privilege] | An account registered with the email after the invitation, by the person or by someone else, is shared into the unit at acceptance without the admin having approved that account | [No] | The new-person branch never re-identifies to share: `resolveExistingEntity` in `provisioning_executor.go` runs a deployment-wide existence check and refuses a match (`FET-1007`); **Share** then shares only the `userID` the branch created |
| 07.3 | [Elevation of Privilege] | The share applies although, since the invitation, the inviter lost the permission to share into the unit, or the flow was unshared from the unit | [Yes] | **Accepted.** The share was authorized at invite time and applies on the owner's authority with no re-check, by design. Bounded by the lifetime (08.5) and by the unit and account `validate` authorized. The owner unit can unshare. Recorded as a residual |
| 07.4 | [Elevation of Privilege] | Roles are assigned as an admin who no longer holds the permissions they picked them with | [No] when the admin lost the permission in every unit; [Yes] when they lost it only in the flow's unit | **Accepted.** The roles were assignable when the admin picked them, and the invitation lasts at most its lifetime (08.5). `heldPermissions` in `role_executor.go` keeps a recorded permission the admin still holds through a role in any unit (`ResolveForEntity`), and `AddAssigneesToRoles` then runs the grant check as that admin, all roles or none. So an admin removed from the flow's unit who holds the permission elsewhere still has the picked roles assigned. Recorded as a residual with 07.5 |
| 07.5 | [Elevation of Privilege] | An inviter is suspended or removed after sending an invitation, and the invitation is still accepted: the account is shared and the roles the inviter picked are assigned | [Yes] | **Accepted.** The invitation applies only what was authorized before, for at most its lifetime (08.5). Nothing in `share` or `assign` asks identity governance about the recorded subject, and suspension leaves role assignments in place, so `heldPermissions` still finds them. A deleted subject was not traced. Recorded as a residual with 07.4 |
| 07.6 | [Operational Risk] | A step fails after an earlier one wrote, leaving a shared account without roles, or a created account in no organization, behind a link that no longer works | [Yes] | **Bounded.** A client refusal (`FET-1137` or the sharing service's own code from **Share**, `FET-1134` from **Assign Roles**) keeps the execution; a server error removes it (`execute` in `service.go`). So a role-service failure after the share leaves the account shared without roles, and a failed share after the create leaves an account in no organization. Re-inviting takes the existing-account branch and completes both. The flow should undo or resume the writes (related: #5194; User sharing threat model, 09.6). Recorded as a residual |
| 07.7 | [Tampering] | Two concurrent details requests on one execution both run and create two accounts for one invitation | [Yes] | **Bounded.** The runtime store updates without a version check (`queryUpdateRuntimeStore`), so both run; a second account needs both creates to pass the existence check before either commits. The default `person` type declares `email` unique; whether that holds across the race was not traced. A second share returns early when the unit already sees the account. An Accept and a Decline sent together can likewise both run, and the share the Accept applied stands. Continuations should be serialized per execution. Recorded as a residual with 06.6 |
| 07.8 | [Repudiation] | Nothing ties the created account, the share and the role assignments to the invitation or its inviter: `user.create` has an anonymous actor, the share is unrecorded, and a decline leaves no trace | [Yes] | **Accepted.** Not yet implemented: only `role.assignment.add`, attributed to the recorded admin, names the inviter; the share's gap is the User sharing threat model's 09.4 (tracking: #5591). Recorded as a residual with 02.7 |
| 07.9 | [Elevation of Privilege] | An invitation shares a suspended or locked account and assigns it roles | [Yes] | **Accepted.** Nothing here reads the account's state, but such an account cannot sign in anywhere: `refuseSignInIfHeld` in `access_guard.go` asks identity governance on each completing sign-in (App-native SSO threat model, 02.5, which holds with the default identity governance provider). The share and roles take effect when the suspension or lock ends. Recorded as a residual |
| 07.10 | [Operational Risk] | The target unit, the invited account, a picked role or the user type is deleted while the invitation is pending, and acceptance writes into what no longer exists or silently drops the roles | [Yes] | **Bounded.** The share fails closed: a deleted unit or account makes `ShareIntoChildOU` refuse (`requireDirectChild`, `ownerOf`), and a deleted user type fails Provisioning. Two effects remain: one deleted or unshared role drops all picked roles, since the assignment is all or none (`FET-1134`), and on the new-person branch the account is created before the share is refused (07.6). Recorded as a residual with 07.6 |

#### 08: What a pending, expired or re-sent invitation can still do

**Description**

The execution lives in the runtime store (the database's `RUNTIME_STORE` or Redis), encrypted with AES-GCM, under an absolute TTL set when it is first stored: `userOnboardingFlow.expirySeconds` in the `flow` server-config section, which invitation and user onboarding flows share (`getFlowExpirySeconds`), else the built-in 86400 s. A holder of `ServerConfigUpdate` sets the section through `PUT /server-config/**`. Updates keep the TTL. An expired execution answers `FES-1004`. Completing the flow, by **Decline** or by the last screen after **Accept**, deletes it (`removeContext`), so the link answers `FES-1004` afterwards. Nothing lists, withdraws or re-sends a pending invitation; inviting again starts another execution with another token, and the first link stays valid (08.2). Flow visibility, used only at the start, is cached per node (`cache.ttl` 3600 s, in memory by default).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Link holder, inviting administrator, server configuration administrator, operator | Flow context store, server configuration, sharing visibility cache | Pending executions and their tokens |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Link holder
  participant S as flowexec service
  participant RT as Runtime store
  B->>S: POST /flow/execute {executionId, ...}
  S->>RT: Get(executionId)
  alt expired, completed or never existed
    RT-->>S: nil
    S->>B: FES-1004
  else
    RT-->>S: encrypted context
    S->>S: decrypt, rebuild the flow's current graph
    S->>B: next step
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Pending contexts hold invite tokens, emails and `rolesSelectedBy` |
| Communication medium | [M-DB] | |
| Transport security | [TLS] to the database or Redis where the operator configures it; [Not Encrypted] otherwise | The context itself is encrypted before it is stored (08.4) |
| Authentication | As 06 | |
| Accessibility | [Internal] for the store, [Public] for the link | |
| Authorization and Access Control | Possession of the execution and the invite token | No API reads pending invitations |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 08.1 | [Spoofing] | A used link is replayed after acceptance or decline to accept again or to change the outcome | [No] | Completion deletes the context (`removeContext` in `execute`, `service.go`), and the runtime store refuses an update of a deleted entry, so the link answers `FES-1004`, as an unknown execution ID does. Two requests sent together before either completes are not a replay, and both can run (07.7) |
| 08.2 | [Elevation of Privilege] | A pending invitation outlives the admin's intent: it cannot be listed or withdrawn, and inviting again, as after a partial acceptance (07.6), leaves the first link valid | [Yes] | **Accepted.** Planned as invitation management (tracking: #3880). A sent link lives for the lifetime configured when it was sent; lowering the setting does not shorten it. Meanwhile an operator can delete the flow, which fails its pending invitations until they expire or a restore revives them (01.3), though a declared flow refuses the delete (`FLM-1017`) and is removed from its file; clear the flow namespace of the runtime store (`flow:state`), which ends every pending flow of every type; or, after an acceptance, unshare the account and remove the roles. The first two do not stop an Accept already running. Recorded as a residual with 03.5 |
| 08.3 | [Denial of Service] | Abandoned invitations accumulate in the runtime store | [Yes] | **Bounded.** One row per start, each refused after its TTL; rows stay until the operator's cleanup removes them (tracking: #1777), and starting needs 02's checks. Recorded as a residual |
| 08.4 | [Information Disclosure] | A database reader collects pending invite tokens and emails and accepts invitations | [No] without the runtime crypto key | The whole context is encrypted with AES-GCM before it is stored (`encryptEngineContext` in `service.go`); a reader without the key sees ciphertext. A reader who also holds the key reads everything; that is the operator's key management |
| 08.5 | [Tampering] | A server configuration administrator lengthens the lifetime of every invitation started afterwards, to months, through `PUT /server-config/**`; the same value sets user onboarding's | [Yes] | **Bounded.** The path needs `ServerConfigUpdate`; import and declarative documents can set the section too. The service attempts to publish `server_config.update` for an API change, and a change applies only to executions stored afterwards. `firstPositiveExpiry` in `backend/internal/flow/flowexec/service.go` applies no maximum. Add a maximum, such as NIST SP 800-63A-3's 24 hours for an emailed code, and a per-flow expiry (tracking: #6214). Recorded as a residual |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/). `[No]` means this review has not established the complete requirement; it is not evidence that the repository or a deployment lacks the practice.

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Partial] | Role IDs are checked against the assignable set (04.1), the invite token against the stored one, and later requests keep only requested inputs (07.1). Not validated: the body's size (02.10) |
| 2 | Are rate limits in place where necessary? | [No] | ThunderID does not rate-limit `/flow/execute`, the invite token check or the email send. Structural bounds: one email per execution (05.1) and one completion per link (08.1), both for requests sent in turn, since continuations are not serialized (07.7), and the token's entropy and expiry (06.2). The production guidelines' rate-limiting section does not list `/flow/execute` yet |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Starting needs a `system` or `org` permission and the flow's visibility; the share needs `ActionCreateUser` in the unit; roles are limited to what the inviter may grant. The guide's backend holds root `system` (02.4), and the start check accepts any permission under `system` or `org` (02.3) |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Partial] | The start check, the token's unit and the flow's visibility are enforced in `flowexec`; the Console has no invitation launcher, and the Gate only renders the steps the server returns. The Permission Validator, User Type Resolver and **Validate Share** are nodes an author places or leaves out (02.3), and an author's step can rewrite the recorded keys (01.4) |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | In the template the invitee's half writes only what the admin's half recorded, and the share stays one level below the owner (03.2). Identify searches the whole deployment (03.4), and an author's step can write the recorded keys (01.4) |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and introduces no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Partial] | Compared with the OWASP Forgot Password Cheat Sheet, NIST SP 800-63A-3 §4.4.1.6 and OWASP ASVS 5.0 V6.4.1 (see the Appendix). Met by default: server-generated random tokens, a 24-hour lifetime, one completion per link for requests sent in turn (08.1), server-side authorization. Deviations: the link is valid for one completion, not one use; no attempt cap or constant-time compare; a UUIDv7 used as a bearer capability (06.2); no maximum lifetime (08.5); the token in the URL without `Referrer-Policy` (#1979) |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature adds no secret to the source tree; the template and the bootstrap email template hold none |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | The merged pull requests are listed in the Appendix. Open: #6752 (changes the template's Permission Validator; re-rate 02.3 when it merges), #6766 (save-time call target check), #6983 and javascript-sdks#186 (SDK). Points to verify: `isInviter`, `heldPermissions`, the authorized-share comparison, and the residuals here |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Go dependency changes are reviewed on pull requests that touch `go.mod`; no continuous scan of the full dependency set. The feature adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. `tests/integration/flow/execution/invitation_test.go` covers the start refusals, the inviter binding, role limits, decline, the new-person path and a permission lost in one unit |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Audit events on the event bus (stdout sink, on by default, best effort): `flow.*` and `flow.sharing_policy.*` (01.5), `user.create` (anonymous actor for the invitee), `role.assignment.add` (the recorded admin), `server_config.update` (08.5). Not audited: the start, the send, the decline and the share (02.7, 07.8). Observability ships off. Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | `flow.update` carries no diff; the flow keeps its last 10 versions (`flow.max_version_history`), from which an edit can be reconstructed (01.5) |
| 15 | Are data in transit and at rest encrypted? | [Partial] | TLS on every listener; the flow context, with the invite token, is encrypted with AES-GCM (08.4). The email's transport is the provider's (05.3); database encryption at rest is the operator's |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [Partial] | The invite token is stored inside the encrypted flow context, under the runtime crypto key from server configuration, not a vault; the new account's password goes to the user service's credential store |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Partial] | The invite token and the typed email are not logged, and the recipient is logged masked. Execution IDs, half of what an invite link carries, are logged at error level on failures (06.2), and the Permission Validator logs permission names at debug level |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | `invite-members.mdx` and `advanced-configurations.mdx` describe the flow. They say the start needs root `system` while the code and template accept `org` (02.4), and do not yet cover link exposure or expiry |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Owned by the deployer. An email provider outage stops new invitations; pending ones work until they expire. Losing the runtime store loses pending invitations, which admins re-send |

Resilience details for this area:

- High availability: executions live in the shared runtime store, so any node can continue one; flow visibility is cached per node (#5462).
- Disaster recovery: pending invitations are transient by design and are re-sent, not restored.
- Backups and retention: no new table; runtime store rows follow the TTL and the operator's cleanup (08.3).
- Health checks: none specific; failed sends (`FET-1038`, or a server error) in the flow's responses are the signal.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11 |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | None; the feature adds no component |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The production guidelines' rate-limiting section does not list `/flow/execute` yet, and the guidance below on audience, expiry, `Referrer-Policy` and invitation flow review is not published |

### Privacy considerations

The feature processes the invitee's email, the account's attributes and credentials entered at acceptance, the inviter's subject and permissions, and the fact that a person was invited into an organization.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | The purpose is bringing a person into an organization at an administrator's request; the legal basis is the deployer's. The invitee is not told which organization invites them (06.3) |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Partial] | The email carries only the link; the context holds the email and the admin's full permission list (04.3) for the lifetime (08.5); Identify discloses account existence across units (03.4). One account keeps one `sub` in each unit it is shared into, so organizations can correlate the person (User sharing threat model) |
| 3 | Is personal data stored securely? | [Yes] | The context is encrypted at rest (08.4); account data goes to the user service |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | Only the inviter drives the admin's half and no API reads pending invitations; any invite-capable admin learns whether an email has an account (03.4) |
| 6 | Are data retention requirements considered? | [Partial] | Pending contexts expire after 86400 s by default; rows remain until cleanup (08.3); a declined or unaccepted invitation creates no account, a failed share can leave one (07.6) |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Partial] | Account data is the user area's. A pending invitation holds the invitee's email and cannot be withdrawn before it expires (08.2), and the person cannot see or leave a membership themselves; an administrator of the owner unit can unshare |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Production Deployment Guidelines

The general guidance is in the [Production Deployment Guidelines](../../../docs/content/deployment/production-guidelines.mdx). For invitations:

- Set `senderId` to a working email provider on both **Send Email** steps of each invitation flow. The template ships with none, and until it is set every invitation fails with `FET-1038` and shows its link to the administrator (05.6).
- Keep the Permission Validator as the first step of each invitation flow (02.3).
- Keep the customer backend's token server-side, check the admin's unit and every role ID in the backend, and request a token for that admin's unit per invitation. Prefer a client that holds `org` in the unit over root `system`, which the published guide still names (02.4).
- Use the shipped `invitation` template, or review any template, translation or theme a **Send Email** step uses: a template can print any runtime key (04.3, 05.2).
- Do not map an HTTP request step's response to the runtime keys `inviter`, `ouId`, `authorizedShare`, `selectedRoles`, `rolesSelectedBy` or `userID` (01.4).
- In an invitation flow, identify the account before **Validate Share** and nowhere after it, and leave **Share**'s `resourceId` as the identified account (01.7).
- List `ouId` in the access token attributes of the application administrators sign in to, and in the client attributes of the customer backend's client; a token without it is refused (02.2).
- Set `server.security.rest.audience` so tokens for other audiences cannot start invitations (02.5), and configure `server.security.trusted_issuer.issuer` only for an issuer trusted to set `sub`, `ouId` and `scope` (02.11).
- Keep token revocation enabled and its sync interval low (02.1, 02.6).
- Set `userOnboardingFlow.expirySeconds` to what invitations need; it also sets user onboarding's expiry. Restrict `ServerConfigUpdate` and review `server_config.update` events (05.3, 06.1, 08.5).
- Add `Referrer-Policy: no-referrer` at the ingress for `/gate/`, enforce the CSP, and keep query strings out of proxy logs (06.1, #1979).
- Rate-limit `/flow/execute` and cap request bodies at the ingress, and limit sends per sender at the email provider (02.10, 05.1). An ingress limit slows guessing but cannot count failed `verify` attempts per execution (06.2).
- On several replicas run with `cache.disabled: true`, as the Helm chart does, or a low `cache.ttl`, so a change to a flow's visibility reaches every node sooner (#5462).
- Collect the audit sink's stdout into a retained store, and enable observability if flow events are needed (01.5, 02.7, 07.8).
- Schedule the runtime database cleanup for expired executions (08.3).
- To stop pending invitations in an emergency, use the actions in 08.2.

Defaults to review before production:

| Setting | Default |
| --- | --- |
| `userOnboardingFlow.expirySeconds` (server-config `flow` section) | Unset; the built-in 86400 s applies, and no maximum exists |
| `server.security.rest.audience` | Unset; a self-issued token's audience is not checked |
| `server.security.trusted_issuer.issuer` | Empty; no external token authenticates |
| `server.security.token_revocation.enabled` | `true` |
| `server.security.token_revocation.sync_interval_seconds` | 60 |
| `reportOnly` (server-config `csp` section) | Unset; the CSP is report-only |
| `X-Frame-Options` | `DENY` on every response; not configurable |
| CORS origins (server-config `cors` section) | None allowed |
| `cache.type`, `cache.ttl`, `cache.disabled` | `inmemory`, 3600, `false`; the Helm chart sets `cache.disabled: true` |
| `audit.enabled` | `true` |
| `observability.enabled` | `false` |
| `flow.max_version_history` | 10 |
| `gate_client.path` | `/gate` |
| `server.timeouts` | `read_header_seconds` 10, `write_seconds` 10, `idle_seconds` 120; no timeout for reading a body |
| `senderId` on the template's **Send Email** steps | Unset |
| `allowedUserTypes` on the template's User Type Resolver | Empty; the flow refuses with `FET-1135` until an author names one type |
| `requiredScopes` on the template's Permission Validator | `system`, `org` |

## Residual risks (open items)

Every threat marked Materializable `[Yes]` appears here once, with the disposition its row gives. Bounded means a control in this feature limits the risk; Accepted means the risk is a deliberate trade-off; Deferred means a fix is planned under the issue named. Open marks a gap that is not fixed yet; each is to be fixed, or tracked under an issue, before this model merges.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Pending invitations run the current flow | An edit changes or breaks pending invitations (01.3) | Bounded | Pin the version an execution started (tracking: [#2076](https://github.com/thunder-id/thunderid/issues/2076)) |
| Runtime keys are not reserved | A step an author adds can rewrite the recorded keys (01.4) | Deferred; the flow engine reserves no runtime keys for any feature | Do not map responses to these names (tracking: [#6176](https://github.com/thunder-id/thunderid/issues/6176)) |
| Flow changes audited best effort | A change to a flow or its sharing succeeds unrecorded when the audit queue is full or `audit.enabled` is off, and a file edit publishes nothing (01.5) | Bounded | Keep `audit.enabled` on and collect the sink's output; put declarative files under change control (tracking: [#5591](https://github.com/thunder-id/thunderid/issues/5591)) |
| Share applies to another account | A flow its author built that way shares an account other than the one the admin approved (01.7) | Accepted; it needs a flow built this way, and the reach is an account the target's parent owns | Record the account at **Validate Share**; on the new-person branch, accept only the account this run's Provisioning created |
| Any-audience and delegated tokens | Audience is unchecked by default, and an `act` token records the user as inviter (02.5) | Bounded | Set `server.security.rest.audience` (tracking: [#4262](https://github.com/thunder-id/thunderid/issues/4262)) |
| Revocation window | A revoked admin token starts invitations for up to 60 s (02.6) | Bounded | Keep the sync interval low |
| Invitations not audited | Start, send, acceptance, decline and the share leave no audit event (02.7, 07.8) | Accepted; not yet implemented | Publish invitation lifecycle events naming the execution, inviter and invitee (tracking: [#5591](https://github.com/thunder-id/thunderid/issues/5591)) |
| Response caching and body size | No `no-store` on responses, and no body cap or read timeout (02.8, 02.10) | Open | Mark responses `no-store` and cap bodies; cap at the ingress meanwhile (tracking: to file, with the App-native SSO threat model's 01.6 and 01.7) |
| Start answers tell flows apart | Different answers reveal whether a flow ID exists, its type and its unit (02.12) | Bounded | Answer the cases alike |
| Account existence across units | Identify answers differently for accounts anywhere in the deployment (03.4) | Accepted; for now, closing it needs conditional branching in flows | Look at it again when conditional branching lands (tracking: [#5145](https://github.com/thunder-id/thunderid/issues/5145)) |
| No invitation management | A sent invitation cannot be listed, withdrawn or re-sent (03.5, 08.2) | Accepted; planned | Use the emergency actions in 08.2 meanwhile (tracking: [#3880](https://github.com/thunder-id/thunderid/issues/3880)) |
| No rate limit or attempt cap | No cap on emails per admin or recipient, or on failed `verify` attempts, and a continuation sent twice at once can send twice (05.1, 06.2) | Bounded | Rate-limit at the ingress and the provider; add a failure cap, a constant-time compare and a non-UUID token |
| The link is a bearer credential | Whoever reads the mailbox or holds the link can accept, and a send that fails for a missing sender or recipient shows the link to the inviting administrator (05.3, 05.6, 06.1) | Accepted; by design, as in recovery | Set a sender on each send step; shorten the lifetime; consider a sign-in for existing accounts (tracking: [#6214](https://github.com/thunder-id/thunderid/issues/6214)) |
| Steps are not atomic | The email leaves before the execution is stored, and a later failure or a deleted party leaves an account unshared or without roles (05.5, 07.6, 07.10) | Bounded | Send after the store write; undo or resume the writes (related: [#5194](https://github.com/thunder-id/thunderid/issues/5194)) |
| Uninformed acceptance | The prompt and email name no unit, inviter or roles (06.3) | Open | Name the unit and the roles (tracking: to file) |
| Concurrent continuations | Context updates carry no version check, so requests sent together on one execution can both run (06.6, 07.7) | Bounded | Serialize continuations per execution |
| Share not re-authorized at acceptance | The share applies after the inviter lost the permission (07.3) | Accepted; by design | Shorten the lifetime; owner units can unshare |
| Inviter not re-checked in the flow's unit | Roles are assigned, and the share applies, after the inviter lost the permission in the flow's unit only, or was suspended or removed (07.4, 07.5) | Accepted; limited to what was authorized at invite time and to the lifetime | Shorten the lifetime; after an unwanted acceptance, use the actions in 08.2 |
| Suspended or locked account invited | The share and roles take effect when the suspension or lock ends (07.9) | Accepted; the account cannot sign in meanwhile | Read the account's state before the share |
| Runtime store growth | Abandoned executions stay until cleanup (08.3) | Bounded | Schedule cleanup (tracking: [#1777](https://github.com/thunder-id/thunderid/issues/1777)) |
| Unbounded invitation lifetime | `ServerConfigUpdate` sets any lifetime (08.5) | Bounded | Add a maximum and a per-flow expiry (tracking: [#6214](https://github.com/thunder-id/thunderid/issues/6214)) |

## Appendix

Sample start request (from `invite-members.mdx`):

```http
POST /flow/execute HTTP/1.1
Authorization: Bearer <access token whose ouId claim names the unit>
Content-Type: application/json

{"flowId": "<invitation-flow-id>", "action": "action_submit_email", "inputs": {"email": "new.teammate@example.com", "roles": "<role-id>"}}
```

- References: [RFC 9110 HTTP Semantics](https://datatracker.ietf.org/doc/html/rfc9110) (§9.3.3, caching POST responses), [RFC 9562 UUIDs](https://datatracker.ietf.org/doc/html/rfc9562) (§5.7, UUIDv7; security considerations, UUIDs as capabilities), [NIST SP 800-63A-3](https://pages.nist.gov/800-63-3/sp800-63a.html) (§4.4.1.6, enrollment codes: at most 24 hours by email), [OWASP ASVS 5.0](https://github.com/OWASP/ASVS) (V6.4.1, activation codes), [OWASP Forgot Password Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) (emailed tokens), [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Design and implementation: feature issue [#1329](https://github.com/thunder-id/thunderid/issues/1329), B2B identity issue [#5625](https://github.com/thunder-id/thunderid/issues/5625), SDK issue [#6839](https://github.com/thunder-id/thunderid/issues/6839). Merged pull requests: #6339 (the flow type), #6453 (to main), #6524 (authority by flow type), #6634 (control and data plane permissions), #6658 (`LacksOrganizationUnit`), #6147 and #6155 (`RoleExecutor` modes), #7011 (revoked tokens), #7021 (input handling), #6932 (the event bus). Open: #6752, #6766, #6983, javascript-sdks#186.
- Companion models: merged [SDK development](https://github.com/thunder-id/thunderid/blob/main/docs-internals/sdk-development/threat-model.md) and [OAuth 2.0 Authorization and Core Grants](https://github.com/thunder-id/thunderid/blob/main/docs-internals/oauth/authorization-and-core-grants/threat-model.md); in review, the nine models the Overview lists with their pull requests; raised together with this one, the User sharing threat model, the OU-bounded sign-in and org switch threat model and the App-native SSO threat model.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial threat model. |
