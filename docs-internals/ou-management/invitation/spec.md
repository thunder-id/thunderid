# Invitation Flow Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [Feature issue #1329: OU User Invitation](https://github.com/thunder-id/thunderid/issues/1329), [Feature issue #5625: A single user identity with access to multiple organization units](https://github.com/thunder-id/thunderid/issues/5625), [SDK issue #6839: Inviting users into organizations in the SDKs](https://github.com/thunder-id/thunderid/issues/6839), Invitation flow threat model (#7284, in review), [User sharing specification](../user-sharing/spec.md), OU-bounded sign-in and org switch specification (#7211, in review), [M2M access across organization units specification](../m2m-access-across-ous/spec.md), flow sharing specification: #6854, in review, SDK specification change for `InviteToOrganizationUnit`: #6983, in review

## Summary

An administrator of an organization unit can create an account in that unit, but cannot bring in a person whose account belongs to another unit: only an administrator of the unit that owns the account can share it, and the person is never asked. A new person is in the same position when their account is to belong to the user type's unit, so that one identity can join other units too (#5625).

This specification adds invitations:

- A flow type, `INVITATION`, started by its flow ID with an access token whose `ouId` claim names the unit the invitation is for. The flow acts for that unit and records who started it.
- A flow builder template, **Invite into Organization**, with two branches: an existing account, and a new person.
- The modes the invitation uses on two executors: **Validate Share** on the Sharing executor, and **Select Roles** and **Assign Roles** on the Role executor. Two properties on Identify (`boundToUserType`, `continueOnNoMatch`) and one on Provisioning (`provisioningOU`).
- An `invitation` email template, and the invitee's half on the Gate's invite page: verify the link, then accept or decline.

One decision governs the rest:

> An invitation is one flow execution in two halves. The unit and the roles are authorized in the admin's half, as the caller who started it, and recorded in the execution. The invitee's half starts from the emailed link and applies what was recorded and nothing else.

So the share is authorized when the admin invites and written on the authority of the unit that owns the account when the invitee accepts. The roles are picked from what the inviter may assign and assigned as the inviter at acceptance, with the permissions they still hold. In the template, nothing is shared, created or assigned before **Accept**, and declining writes nothing.

In scope: the flow type, authoring, sharing and binding an invitation flow, the start, the admin's half, the link and its email, the invitee's half, the share and roles applied at acceptance, and the invitation's lifetime. Out of scope:

- The Sharing executor's modes outside the invitation, the user sharing policies API and what a share grants: the [User sharing specification](../user-sharing/spec.md).
- Signing in to the unit after joining, the `ouId` claim and `RoleExecutor` `role_assignment` in registration flows: the [OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211).
- Who may write a flow's sharing policies, resharing and per-unit flow variables: the flow sharing specification (#6854).
- The SDK's `InviteToOrganizationUnit` component (D88): the SDK specification change (#6983). The SDK's `AcceptInvite` is unchanged.
- The client credentials token a customer backend requests for a unit: the [M2M access across organization units specification](../m2m-access-across-ous/spec.md).
- Listing, withdrawing and re-sending pending invitations, which nothing builds yet (#3880).

## Architecture

```mermaid
flowchart LR
  subgraph Callers ["Callers"]
    ADM["Inviting administrator<br/>or customer backend<br/>token with ouId"]
    INV["Invitee browser"]
  end
  subgraph Builder ["Console flow builder"]
    FB["Invite into Organization<br/>template"]
  end
  subgraph DP ["Data Plane"]
    GATE["Gate /gate/invite<br/>SDK AcceptInvite"]
    FE["flowexec service<br/>start checks, authority per step"]
    ENG["Flow engine"]
    EX["Executors"]
    FM["Flow management<br/>validator, IsFlowVisible"]
    SH["Sharing service"]
    RA["Role assignment service"]
    US["User service"]
    NS["Notification sender"]
    RT[("RUNTIME_STORE<br/>flow:state")]
  end
  ADM -->|"POST /flow/execute flowId"| FE
  INV --> GATE -->|"POST /flow/execute, no token"| FE
  FB -->|"POST /flows, sharing policies"| FM
  FE -->|"IsFlowVisible"| FM
  FE --> ENG --> EX
  ENG --> RT
  EX -->|"ValidateShareIntoChildOU, ShareIntoChildOU"| SH
  EX -->|"ListAssignableRoles, AddAssigneesToRoles"| RA
  EX -->|"identify, create user"| US
  EX -->|"SendEmail, invitation template"| NS
  NS -.->|"invite link"| INV
```

| Component | Responsibility |
|---|---|
| `flowexec` service (`backend/internal/flow/flowexec`) | Starts an `INVITATION` flow only by its ID. Checks the caller, the token's unit and the flow's visibility to that unit (`loadNewContext`), and writes the token's unit as `ouId` and its subject as `inviter` into the execution's runtime data. Runs every step of an invitation with the request's own context (`continuationAuthority`) |
| Flow engine | Keeps only the inputs the paused step asks for, and stores the execution encrypted in the runtime store |
| Flow management (`backend/internal/flow/mgt`) | Saves invitation flows. The validator limits each executor mode to its flow types (`modeFlowTypes`). Answers `IsFlowVisible` through the sharing service |
| User Type Resolver | In an invitation, refuses unless `allowedUserTypes` names exactly one type, and records the type and its unit as `defaultOUID` |
| Identifying executor | Finds the account by the typed email. `boundToUserType` and `continueOnNoMatch` shape the outcome for the invitation's branches |
| Sharing executor (`sharing_executor.go`) | `validate` authorizes the share as the inviter and records it. `share` applies only the recorded share, on the owner's authority. The executor and its `share` mode elsewhere are the User sharing specification's |
| Role executor (`role_executor.go`) | `role_selection` offers and records the roles the inviter may assign. `role_assignment` assigns them as the recorded inviter at acceptance |
| Invite and Email executors | Generate the invite token and link, send the `invitation` email, and verify the token the invitee brings back |
| Provisioning executor | With `provisioningOU: userType`, creates the new person's account in the user type's unit at acceptance and records `userID` |
| Sharing service (`backend/internal/sharing`) | `ValidateShareIntoChildOU` and `ShareIntoChildOU`, with the `user` resource type's `ShareAuthorizer` (`backend/internal/user/sharing.go`) |
| Role assignment service (`backend/internal/role/assignment_service.go`) | `ListAssignableRoles` and `AddAssigneesToRoles` |
| Gate (`frontend/apps/gate/src/pages/AcceptInvitePage.tsx` and `components/AcceptInvite/AcceptInviteBox.tsx`) | Renders `@thunderid/react` 1.30.0's `AcceptInvite`, which reads `executionId` and `inviteToken` from the link and draws the steps the server returns |
| Console flow builder (`frontend/packages/configure-flows`) | Offers the **Invitation** flow type, the template, and the property panels of the executors above |
| Bootstrap bundle (`backend/cmd/server/bootstrap/01-default-resources.yaml`) | Seeds the `invitation` email template and the `invitation` translation namespace. No invitation flow is seeded |

Ownership boundary: the invitation owns the flow type, its start, the template, the two Role executor modes, **Validate Share** as the invitation uses it, and the order in which the halves record and apply. The sharing service owns what a share writes and refuses, and the role assignment service owns which roles may be assigned and the grant check. The invitation never writes a sharing policy or a role assignment itself.

The feature uses these seams without changing their contracts:

| Seam | Use |
|---|---|
| `security.GetOUID`, the token's `ouId` claim | The unit the invitation acts for. The claim is the OU-bounded sign-in and org switch specification's |
| `/flows/{flowId}/sharing-policies` and the sharing service's visibility | Which units may start a flow (#6854) |
| `security.WithRecordedCaller` | Rebuilds the recorded inviter's security context for **Assign Roles** |
| Permission resolver (`ResolveForEntity`) | The recorded inviter's current permissions at acceptance |
| Notification sender and template renderer | Deliver the `invitation` email through the node's `senderId` |
| Runtime store, namespace `flow:state` | Holds the execution between the halves |
| Server configuration, `flow` section | The invitation's lifetime |

The feature adds no package, no table and no endpoint.

## Detailed design

### The INVITATION flow type

`INVITATION` (`providers.FlowTypeInvitation`) is a flow type that acts for its caller (`actsForCaller`), like administration and user onboarding flows. It differs from them in three ways:

- It runs in one organization unit, the one the starting token names, and records that unit and the starting subject. A request input cannot set either.
- It records no authority to continue with (`recordsAuthority` is false). Each step runs with the request's own context: the admin's token on the admin's steps, and, on a request without a token, the context the API gate gives a request on a public path, which carries the server's authority. The steps that must be the inviter's check for it themselves (`isInviter`, see [Authorizing the share](#authorizing-the-share-validate-share)).
- It binds to no application. Applications name authentication, registration, recovery, sign-out and device grant flows only, and the engine loads no application for an invitation.

An invitation flow runs on the Data Plane, which serves `POST /flow/execute`. The Control Plane serves flow management only, so it authors, shares and deploys invitation flows but runs none.

A flow that runs with the server's authority (authentication, registration, recovery, sign-out, device grant, self and system flows) cannot `CALL` an invitation flow: the call fails with `FES-1031`, so the called flow cannot borrow that authority.

### Authoring, sharing and binding an invitation flow

An invitation flow is created, updated, restored and deleted through the flow management API, the Console flow builder, the MCP flow tools, `POST /import` and declarative flow files, with the same permissions as any flow:

| Plane | Create, update, delete | Read |
|---|---|---|
| Data Plane | `org`, in the flow's unit (`authorizeFlowAction`) | `org` |
| Control Plane | `system:flow:create`, `system:flow:update`, `system:flow:delete` | `system:flow:view` |

A flow declared in a file or deployed by a Control Plane is read-only on the Data Plane. Bootstrap seeds no invitation flow (D85): an author creates one from the template.

**Who may start it.** A flow is owned by one organization unit (`FLOW.OU_ID`) and reaches others through its sharing policies (`/flows/{flowId}/sharing-policies`, specified in #6854). An invitation flow starts only for a unit that owns it or that a policy reaches, except for a caller whose token holds the root `system` permission, which reaches every unit (see [Starting an invitation](#starting-an-invitation)). The usual shape is a flow owned by the unit that owns the user type and shared with the child units allowed to invite.

**Save-time rules.** The server refuses these on create and update through the API and imports, with `400` and `FLM-1023`, and in declarative files at startup, where a refused flow stops the server; the Console's mode lists follow the same rules, and it adds no invitation-specific warning.

| Rule | Where it is checked |
|---|---|
| `RoleExecutor` `role_selection` only in `INVITATION`; `role_assignment` only in `INVITATION` or `REGISTRATION` | `modeFlowTypes` in `validator.go`, and again at run (`roleModeFlowTypes`) |
| `SharingExecutor` `validate` only in `INVITATION`; where each of its modes runs is the User sharing specification's | `modeFlowTypes`, and again at run (`sharingModeFlowTypes`) |
| A `RoleExecutor` or `SharingExecutor` node names its mode; neither has a default | `validateExecutorMode` |
| A `SharingExecutor` node sets `resourceType` and `targetOuId` | `validateExecutorProperties` |
| No property an executor does not declare, for an executor that declares any | `validateExecutorProperties` |

A mode run outside its flow types at run, which only a definition that skipped validation could reach, fails the flow with a server error.

**Pending invitations and flow changes.** Each continuation reads the flow with the server's authority and rebuilds the graph from its active version, so an edit applies to invitations already sent. Deleting the flow makes its continuations fail with a server error until it expires. Pinning an execution to the version it started under is #2076.

### Starting an invitation

The caller posts the flow's ID to `POST /flow/execute`. The route has an empty permission entry, so any valid token reaches the service as itself, and a missing, invalid or revoked token reaches it as an unauthenticated runtime caller (#7011). `loadNewContext` then checks, in order:

| Check | Refusal |
|---|---|
| The caller presented a token with a subject (`validateFlowCaller`). Runs before the flow is read | `401` `FES-1017` |
| The token holds the root `system` permission, or any permission under `system` or, on the Data Plane, `org` (`HasAnySystemPermission`) | `403` `FES-1019` |
| The flow, read with the server's authority, is an `ADMINISTRATION` or `INVITATION` flow | `403` `FES-1018`; `400` `FLM-1003` when no flow has the ID |
| The token names a unit in its `ouId` claim (`validateInvitationCaller`). Applies to root `system` too | `403` `FES-1027` |
| The token's unit owns the flow or a sharing policy reaches it (`IsFlowVisible`). A root `system` caller reaches every unit and skips this check | `403` `FES-1029` |

An invitation cannot be started by flow type: `flowType: INVITATION` without a `flowId` is refused with `400` `FES-1005`.

Once the checks pass, the flow writes the token's `ouId` into runtime data as `ouId` and the token's subject as `inviter`, after the request's inputs are merged, so an `ouId` input lands among the inputs and changes neither. The flow then runs with the caller's context.

**The customer backend.** An integrator's backend usually starts invitations for its admins: it checks the signed-in admin and the role IDs in its own application, requests a client credentials token for the admin's unit from `POST /ou/{ouId}/oauth2/token`, and starts the flow with that token. The token's `ouId` pins the unit, and its subject, the application, is the `inviter`, so the steps that act as the inviter use the application's permissions, not the admin's. `invite-members.mdx` describes this.

**The template's own check.** The template's first step is a Permission Validator whose `requiredScopes` are `system` and `org`; it passes when the token holds either, and otherwise fails the flow with `FET-1027` before any email is asked for. The start check admits any permission under `system` or `org`, so the validator is what keeps a holder of a narrower permission, such as `org:user`, from inviting. Open #6752 changes the template's required permission; this specification records the template on main.

### The Invite into Organization template

The template (`frontend/packages/configure-flows/src/data/templates.json`, type `DEFAULT`, flow type `INVITATION`, handle `invitation-flow`) branches only on edges the flow builder draws, with no node conditions, and keeps the two branches apart until acceptance, so only the new-person branch creates an account (D85).

```mermaid
flowchart TD
  S([Start]) --> PV[Permission Validator<br/>system or org]
  PV --> UTR[User Type Resolver<br/>one type]
  UTR --> PE[/Invite a User: email/]
  PE --> ID[Identify<br/>boundToUserType, continueOnNoMatch]
  ID -->|onSuccess| VE[Validate Share<br/>existing account]
  ID -->|onIncomplete| NA[/No Account Found/]
  ID -->|onFailure| PE
  NA -->|Use Another Email| PE
  NA -->|Invite| VN[Validate Share<br/>owningOuId = user type's unit]
  VE -->|onFailure| PE
  VN -->|onFailure| PE
  VE --> RE[Select Roles]
  VN --> RN[Select Roles]
  RE & RN --> GI[Generate Invite]
  GI --> SE[Send Email: invitation]
  SE --> SENT[/Invitation Sent/]
  SENT --> VI[Verify Invite]
  VI --> AC[/Join the Organization/]
  AC -->|Decline| DEC[/Invitation Declined/]
  AC -->|Accept, existing| SH[Share]
  AC -->|Accept, new| PR[Provisioning<br/>provisioningOU: userType]
  PR <-->|details| CD[/Complete Your Account/]
  PR --> SH
  SH --> AR[Assign Roles]
  AR -->|onSuccess| J[/You Have Joined/]
  AR -->|onFailure| JW[/You Have Joined, without roles/]
```

The diagram draws once the steps from **Select Roles** to **Join the Organization**, of which the template holds one copy per branch (`_existing` and `_new` node IDs and action refs). A failed send follows **Send Email**'s failure edge to **Email Delivery Failed** instead of **Invitation Sent**, which shows the admin the link to share by hand.

An author sets two things before the flow can send an invitation: the one user type in the User Type Resolver's `allowedUserTypes`, which ships empty (`FET-1135` until set), and the email provider in each **Send Email** step's `senderId`, which ships unset (`FET-1038` until set).

### Finding the invitee

**The user type.** In an invitation, the User Type Resolver refuses with `FET-1135` unless `allowedUserTypes` names exactly one type. The flow's `ouId` narrows the candidates to a type owned by that unit or one of its ancestors, so a type of another tree, or an allowed handle that names no type, fails with `FET-1053`, or with `FET-1056` when no user type exists. A `userType` input other than the allowed type fails with `FET-1054`, whether or not a type has that handle. The allowed type submitted as the input fails with `FET-1055` when no type has that handle, and with `FET-1058` when it is not owned by the flow's unit or an ancestor. The resolver records the type in `categoryType` and the type's unit in `defaultOUID`. A new person's account is created in that unit.

**Identify.** The email prompt asks for `email`. The Identifying executor in `identify` mode finds the account with that email. Two node properties, both off by default and both on in the template, shape what follows:

| Outcome | Without the properties | With `boundToUserType` and `continueOnNoMatch` |
|---|---|---|
| One account of the flow's user type | `onSuccess` | `onSuccess`, the existing-account branch, with `userID` recorded |
| One account of another type | `onSuccess` | `onFailure` with `FET-1054`, back to the email prompt |
| No account | `onIncomplete`, or the node's own prompt, with `FET-1001` | `onIncomplete` with no error and the email kept: **No Account Found**, the new-person branch |
| Several accounts | `onFailure` with `FET-1003` | The same |

`boundToUserType` needs a resolved type; without one, a matched account fails the step with a server error. On **No Account Found**, **Invite** continues the new-person branch and **Use Another Email** returns to the email prompt.

### Authorizing the share (Validate Share)

**Validate Share** is the Sharing executor in `validate` mode. It runs only in an invitation flow and writes nothing.

1. It refuses with `FET-1136` unless the request carries a token whose subject equals the recorded `inviter`, and is neither a runtime context nor a recorded caller (`isInviter` in `executor/utils.go`). Another administrator of the same unit, an unauthenticated caller and the invitee are refused.
2. It reads `resourceType`, `resourceId`, `owningOuId` and `targetOuId`, each resolved from runtime data only; a `{{ctx(...)}}` placeholder never reads a request input, and one that does not resolve fails the flow with a server error. The template sets `resourceType` `user`, `targetOuId` `{{ctx(ouId)}}`, and either `resourceId` `{{ctx(userID)}}` (existing account) or `owningOuId` `{{ctx(defaultOUID)}}` (new person, whose account does not exist yet).
3. It calls `ValidateShareIntoChildOU` as the inviter. For an existing account the owner is the account's own unit; for a new person it is `owningOuId`. The service refuses unless the target is a direct child of the owner (`SHR-1030`), and then asks the `user` resource type's `ShareAuthorizer`, which requires `ActionCreateUser` in the target unit (`SSE-4030`), refuses in declarative mode (`USR-1025`), and refuses an account declared in a file (`USR-1025`) or deployed by a Control Plane (`USR-1044`).
4. On success it records `authorizedShare` as `user:<targetOuId>`.

A refusal follows `onFailure` back to the email prompt with the refusing service's own code. Every admin continuation also carries the challenge token the previous response returned, or the step fails with `ICS-1002`, as it does for a token other than that one.

Concrete cases, for a unit C under P and a grandchild G under C, with the user type in P:

| Inviter's token | Account | Outcome |
|---|---|---|
| `org`, `ouId` C | Owned by P | Authorized: C is P's direct child |
| `org`, `ouId` G | Owned by P | `SHR-1030`: G is not P's direct child |
| `org`, `ouId` C | Owned by C itself | `SHR-1030`: C is not its own child |
| `org:user:view`, `ouId` C | Owned by P | Refused at the template's Permission Validator (`FET-1027`) |
| `org`, `ouId` C | None; new person in P | Authorized against `owningOuId` P |
| `org`, `ouId` G | None; new person in P | `SHR-1030` |

### Choosing the roles (Select Roles)

**Select Roles** is the Role executor in `role_selection` mode. It runs only in an invitation flow.

1. It refuses with `FET-1136` unless `isInviter` holds.
2. It lists the roles the inviter may assign in the flow's unit (`ListAssignableRoles(ouId)`, as the inviter): none unless the inviter may update roles there (`ActionUpdateRole`); otherwise the roles the unit owns, and roles shared into it whose sharing lets the unit change their assignments, limited to roles that grant nothing the inviter lacks (`GrantableMemberships`). A client error from the role service while listing fails the step with that error's code, such as `ROL-1017`.
3. When the node's `roles` property names role IDs, every one must be in that list, or the step fails with `FET-1133`; the inviter is not asked.
4. Otherwise, with nothing assignable, the step completes and records nothing, so the invitation goes out without roles. With roles to offer, it prompts with a `ROLE_SELECT` input named `roles` and puts the choices in `additionalData.roleOptions` as a JSON array of `{"id", "name"}`. The inviter submits role IDs separated by spaces; a repeat counts once. An ID outside the list prompts again with `FET-1133`.
5. It records `selectedRoles` (the IDs, space-separated) and `rolesSelectedBy`, a JSON object with the inviter's `subject`, `ouId` and token `permissions`.

The roles are a direct assignment in the flow's unit, not roles a share mandates (D85), so the unit can remove them later.

### The invite link and the invitation email

**Generate Invite** (Invite executor, `generate`) reuses the execution's stored invite token or creates one with `GenerateUUIDv7`, stores it as `storedInviteToken`, and builds the link. With no `inviteBaseURL` property, as in the template, the link is the Gate's invite page: `<gate_client scheme>://<hostname>:<port><path>/invite?executionId=<id>&inviteToken=<token>`, with `path` `/gate` by default. When an author sets `inviteBaseURL`, the same two parameters are added to that URL. In an invitation flow **Generate Invite** does not return the link to the admin (D85); only a failed send without `bestEffort` does, below.

**Send Email** (Email executor, `send`) renders the template the node's `emailTemplate` names, `invitation` in the template, and sends it through the node's `senderId`:

- The recipient is the existing account's stored email, or else the email the admin typed.
- The seeded `invitation` template renders translated text, design tokens and the link; it names no inviter, unit or role.
- Unless the node sets `bestEffort`, no recipient fails with `FET-1037`, no usable sender with `FET-1038`, and a provider that cannot deliver with `FET-1146`; each follows the node's failure edge and returns the link in `additionalData` as `inviteLink`, which the template's **Email Delivery Failed** screen shows the admin to share by hand (D85). A rendering failure, or any other failure from the notification service, is a server error.
- With `bestEffort` set, which the template leaves unset, any send failure completes the step with `emailSent` `false`, no error and no link, and the admin's half ends on **Invitation Sent**.
- The recipient is logged masked, and neither executor logs the invite token or the link. The token is kept inside the encrypted execution (see [Data model](#data-model)), and leaves it only in the email or, when the email cannot be sent and the node does not set `bestEffort`, in the admin's step response.

Each branch has one send. After a send, the admin's half ends on **Invitation Sent**, which leaves the execution paused at **Verify Invite**. The email leaves before the request stores the execution's new state; if that store fails, the admin gets a server error and the sent link does not lead to acceptance. When the failed request started the flow, nothing was stored and the admin invites again. Otherwise the execution keeps its earlier state until it expires, and sending the same step again before then can send the invitee a second email with a new token.

### The invitee's half on the Gate

The link opens `/gate/invite`. The Gate's `AcceptInvite` component reads `executionId` and `inviteToken` from the URL and posts them to `POST /flow/execute` with no bearer token. The same page serves user onboarding invitations; the server takes the flow type from the stored execution.

1. **Verify Invite** (Invite executor, `verify`) takes the invite token in place of the challenge token and compares it with the stored one. A mismatch, or no stored token, answers `FET-1073` and does not advance the execution. A link whose execution expired or completed answers `FES-1004`.
2. **Join the Organization** offers **Accept** and **Decline**.
3. **Decline** shows **Invitation Declined** and completes the flow. Nothing is shared, created or assigned, and the inviter is not told.
4. **Accept** continues with [Applying the acceptance](#applying-the-acceptance).

The invitee opens the link and continues the execution, as in recovery (D85). An existing account accepts with no sign-in, and the template has no session, assertion or authentication step: accepting issues no token and starts no SSO session. The last screen tells the invitee to sign in, which the [OU-bounded sign-in and org switch specification](https://github.com/thunder-id/thunderid/pull/7211) covers. **Verify Invite** writes nothing, so opening the link changes nothing; in the template only the steps after **Accept** write.

A request that continues the flow keeps only the inputs its paused step asks for (#7021), and the recorded keys live in runtime data, which no request input can write. So an invitee who sends `roles`, `ouId` or any other input changes neither the unit nor the roles. They go to the account `userID` holds when **Share** and **Assign Roles** run: in the template, the account the admin's half identified or the one this run's Provisioning created, as **No re-check of the share** below says.

### Applying the acceptance

The invitee's requests carry no token, so these steps run with the server's authority, bounded by what the admin's half recorded.

**A new person.** Provisioning with `provisioningOU: userType` asks, on **Complete Your Account**, for the attributes and credentials the user type's schema needs (the template sets `includeOptional` and `includeOptionalCredentials`). The email the admin typed is already among the flow's inputs, so it is not asked for again. Provisioning then checks that no account matches the attributes (`FET-1007` if one does), creates the account in the user type's unit (`defaultOUID`), and records its ID as `userID`. The branch never re-identifies to share, so an account someone registered with the email after the invitation is not shared by it.

**The share.** **Share** (Sharing executor, `share`) in an invitation flow refuses with `FET-1137` unless `authorizedShare` equals `user:<targetOuId>` for the target its properties resolve. It then reads the account from `userID` as it stands at that step, which `authorizedShare` does not name, and calls `ShareIntoChildOU(user, userID, ouId)`, which checks again that the unit is a direct child of the account's owner and writes the share on the owner's authority: it adds the unit to the owner's sharing policy for the account, or creates that policy. It refuses with `SHR-1029` when that policy reaches the owner's child units as a whole and leaves the unit out; **Validate Share** does not check that policy, so such an invitation is sent and fails at acceptance. An account the unit already sees is not shared again. What the share writes and refuses is the User sharing specification's.

**The roles.** **Assign Roles** (Role executor, `role_assignment`):

1. With no `selectedRoles`, completes without assigning.
2. Reads `rolesSelectedBy`; a record that does not decode or names no subject fails with `FET-1134`.
3. Resolves the recorded inviter's current permissions and keeps the recorded permissions they still hold on some resource server (`heldPermissions`). A permission revoked since the invitation, or a scope no resource server holds such as `openid`, is left out. With none left, fails with `FET-1134`.
4. Calls `AddAssigneesToRoles` for the account in the flow's unit with the recorded inviter's context (`WithRecordedCaller`) and the held permissions, so the role service checks the grant and the assignable rule as the inviter. Every role is assigned or none is.
5. A refusal fails with `FET-1134`; a server error fails the flow.

The template sends `FET-1134` to **You Have Joined** with "Your roles could not be assigned. Contact your administrator.": the share stays (D73).

**No re-check of the share.** The share was authorized when the admin invited and is applied at acceptance without asking again (D85), bounded by the invitation's lifetime and by the unit **Validate Share** authorized. The record names the unit, not the account. In the template the account is the one the admin's half identified, or on the new-person branch the one this run's Provisioning created; a flow that sets `userID` again after **Validate Share** shares that account instead, provided its owner is the target unit's parent.

**Failures by stage.**

| Stage | Failure | Outcome |
|---|---|---|
| Provisioning | An account matches | `FET-1007` with `flowStatus` `ERROR`, since the template's Provisioning step has no failure edge; nothing created or shared |
| Share | No matching `authorizedShare` | `FET-1137`; nothing shared; the execution is kept |
| Share | The owner's policy for the account reaches its child units as a whole and leaves the unit out | `SHR-1029`; nothing shared. **Validate Share** does not check that policy, so the invitation was sent |
| Share | The sharing service refuses, such as a deleted unit or account | The service's code; on the new-person branch the account created just before stays |
| Assign Roles | Grant refused, a role gone, or no permission held | `FET-1134`, **You Have Joined** without roles; the share stays |
| Any step | Server error from a store or service the step calls, except the User Type Resolver, which reports a failed list as `FET-1057`, and **Send Email**, which reports an email the provider could not deliver as `FET-1146` | `500`; the execution is removed, so the link then answers as an expired one |
| Before the step runs | Server error loading the execution or its flow, such as a deleted flow | `500`; the execution is kept, and each continuation fails the same way until it expires |

### Lifetime, completion, re-sending and withdrawal

An invitation lives as long as its execution. The execution is stored when the admin's first request pauses or ends in a step error, with a lifetime from the server configuration's `flow` section, `userOnboardingFlow.expirySeconds`, which invitation and user onboarding flows share (`getFlowExpirySeconds`); unset or not positive, it is 86400 seconds. The deadline is fixed when the execution is first stored, by the server's clock: continuations keep it, and a later change to the setting applies only to executions stored afterwards.

- Completing the flow, by **Decline** or by the last screen after **Accept**, deletes the execution, so the link then answers `FES-1004`, as it does once the lifetime has passed. Until then the execution, and so the link, stays.
- Inviting the same person again starts a new execution with a new token and sends a new email. The earlier link stays usable until it completes or expires.
- Nothing lists, withdraws or re-sends a pending invitation (#3880).

The flow's visibility to the unit is checked only at the start. A pending invitation completes after the flow is unshared from the unit, within its lifetime.

### Things an invitation names, changed while it is pending

| Change while pending | Effect at acceptance |
|---|---|
| The flow is edited | The continuation runs the active version (#2076) |
| The flow is deleted | Each continuation fails with a server error until the invitation expires |
| The target unit or the invited account is deleted | **Share** is refused |
| The owner's policy for the account comes to reach its child units as a whole and leave the unit out | **Share** is refused with `SHR-1029` |
| A picked role is deleted, or no longer assignable in the unit | **Assign Roles** assigns none of the roles (`FET-1134`) |
| The inviter lost every permission they picked the roles with | No roles are assigned; the share applies |
| The user type is deleted | Provisioning fails on the new-person branch |

### Entity types

Invitations cover users only. The User Type Resolver resolves a user type, and the sharing framework shares from a flow only a type that declares a `ShareAuthorizer`, which only users do. Agents and applications cannot be invited.

### Events

The invitation publishes no audit event of its own. The writes it makes publish their services' events on the event bus, which the audit sink reads (`audit.enabled` ships `true`): `role.assignment.add` for **Assign Roles**, published in the recorded inviter's context, and `user.create` for an account created at acceptance. The start, the send, the decline and the share publish no audit event (#5591). The engine's `FLOW_STARTED`, `FLOW_COMPLETED` and node events are observability events and need `observability.enabled`, which ships `false`.

### Data model

This feature adds no table and no column.

- An invitation flow is a `FLOW` row in the `config` database with `FLOW_TYPE` `INVITATION`; the column is `VARCHAR(50)` with no check constraint.
- A pending invitation is one entry in the runtime store, namespace `flow:state`, keyed by execution ID: a `RUNTIME_STORE` row in the `runtime_transient` database, or a Redis key when that database is configured as Redis. The whole engine context is encrypted with AES-GCM under the runtime crypto key before it is stored, and the entry expires with the invitation. Nodes that share the store continue each other's invitations.
- The share writes the owner's user sharing policy through the sharing framework, and the roles write `ROLE_ASSIGNMENT` rows in the flow's unit, as the User sharing specification and the role area describe.

Runtime keys the invitation writes and reads:

| Key | Written by | Value |
|---|---|---|
| `ouId` | The start | The token's `ouId` |
| `inviter` | The start | The token's subject |
| `categoryType`, `defaultOUID` | User Type Resolver | The user type's handle and its unit |
| `userID` | Identify, or Provisioning on the new-person branch | The account's ID |
| `authorizedShare` | **Validate Share** | `user:<targetOuId>` |
| `selectedRoles` | **Select Roles** | Role IDs, space-separated |
| `rolesSelectedBy` | **Select Roles** | `{"subject", "ouId", "permissions"}` |
| `storedInviteToken`, `inviteLink` | **Generate Invite** | The invite token and the link |

Bootstrap seeds the `invitation` email template (`resource_type: notification_template`, ID `01900000-0000-7000-8000-0000000000b1`, handle `invitation`) and the `invitation` translation namespace for the template's prompts, in `01-default-resources.yaml`. Bootstrap runs the importer with upsert, so a re-run overwrites an administrator's edits to both. The feature first ships in `v2.0.0-m2`; no earlier release has the flow type, so there is nothing to migrate.

### API

No new endpoints. The changes are to existing contracts:

| Specification | Change |
|---|---|
| `api/flow-execution.yaml` | `POST /flow/execute` starts an `INVITATION` flow by `flowId`, with the token and unit rules above and the codes `FES-1027` and `FES-1029` |
| `api/flow-management.yaml` | `INVITATION` added to the flow type enumerations |

| Method and path | Caller | Behavior |
|---|---|---|
| `POST /flow/execute` with `flowId` | Administrator or backend: a token with a subject, `ouId`, and a permission under `system` or `org` | Starts the invitation for the token's unit |
| `POST /flow/execute` with `executionId` | The inviter, with their token, for the admin's steps; without a token, for the invitee's steps, which start from the link | Continues the invitation |
| `/flows`, `/flows/{flowId}`, `/flows/{flowId}/sharing-policies` | Flow authors and sharers, as in [Authoring](#authoring-sharing-and-binding-an-invitation-flow) | Unchanged |

A start that supplies the email and the action skips the email prompt; a start that also supplies `roles` skips the role prompt when the account exists. A request keeps a start input only for the steps that run before the flow first pauses (#7021), so for a new person the roles are asked for after **No Account Found**.

```http
POST /flow/execute HTTP/1.1
Authorization: Bearer <access token whose ouId claim names the unit>
Content-Type: application/json

{"flowId": "019a1b2c-0000-7000-8000-00000000f001", "action": "action_submit_email", "inputs": {"email": "new.teammate@example.com"}}
```

For an existing account with roles to offer, the response asks for the roles:

```json
{
  "executionId": "019a1b2c-0000-7000-8000-00000000e001",
  "flowStatus": "INCOMPLETE",
  "type": "VIEW",
  "challengeToken": "<challenge token>",
  "data": {
    "inputs": [{"ref": "roles_input_existing", "identifier": "roles", "type": "ROLE_SELECT", "required": true}],
    "actions": [{"ref": "action_roles_existing", "nextNode": "select_roles_existing"}],
    "additionalData": {"roleOptions": "[{\"id\":\"019a1b2c-0000-7000-8000-00000000a001\",\"name\":\"Member\"}]"}
  }
}
```

The admin continues with `{"executionId": "...", "challengeToken": "...", "action": "action_roles_existing", "inputs": {"roles": "019a1b2c-0000-7000-8000-00000000a001"}}`, and the invitee's first request is `{"executionId": "...", "inputs": {"inviteToken": "..."}}`.

Refusals of the request itself:

| Code | Status | When |
|---|---|---|
| `FES-1017` | `401` | No token, or an invalid, expired or revoked one |
| `FES-1019` | `403` | The token holds no permission under `system` or `org` |
| `FES-1018` | `403` | The flow is not an administration or invitation flow |
| `FLM-1003` | `400` | The `flowId` names no flow |
| `FES-1027` | `403` | The token names no unit |
| `FES-1029` | `403` | The token's unit neither owns the flow nor is reached by its sharing policies, and the token does not hold root `system` |
| `FES-1005` | `400` | `INVITATION` named as a flow type to start by type |
| `FES-1026` | `400` | The body names a top-level `ouId` with `flowId` or `executionId`; the unit comes from the token |
| `FES-1004` | `400` | The execution expired, completed or never existed |
| `FES-1031` | `400` | A flow that runs with the server's authority `CALL`s an invitation flow |
| `FLM-1023` | `400` | Saving a flow that breaks a [save-time rule](#authoring-sharing-and-binding-an-invitation-flow) |

Refusals inside the flow, returned in the step's `error` (a prompt shown again when the node has a failure edge, otherwise `flowStatus` `ERROR`):

| Code | Step | When |
|---|---|---|
| `ICS-1002` | Any admin step | The request lacks the challenge token the previous response returned, or sends another |
| `FET-1027` | Permission Validator | The token holds none of `requiredScopes` |
| `FET-1135` | User Type Resolver | `allowedUserTypes` does not name exactly one type |
| `FET-1053`, `FET-1056`, `FET-1057` | User Type Resolver | The allowed type does not exist, or is not owned by the flow's unit or an ancestor; no user type exists; the user types could not be listed |
| `FET-1054`, `FET-1055`, `FET-1058` | User Type Resolver | A `userType` input names a type other than the allowed one; the input names the allowed type and no type has that handle; the input names the allowed type and it is not owned by the flow's unit or an ancestor |
| `FET-1054`, `FET-1003` | Identify | An account of another type; several accounts |
| `FET-1136` | **Validate Share**, **Select Roles** | The request is not the inviter's own token |
| `SHR-1030`, `SSE-4030`, `USR-1025`, `USR-1044`, `SHR-1031`, `SHR-1001` | **Validate Share** | Not a direct child of the owner; no `ActionCreateUser` in the unit; declarative mode or an account declared in a file; an account a Control Plane deployed; a `resourceType` that cannot be shared from a flow; an account with no owning unit |
| `FET-1133`, or the role service's code | **Select Roles** | A role the inviter may not assign there; the role service could not list the roles, such as `ROL-1017` |
| `FET-1037`, `FET-1038`, `FET-1146` | **Send Email** | No recipient; no usable sender; the provider could not deliver. None when the node sets `bestEffort` |
| `FET-1073` | **Verify Invite** | The invite token does not match |
| `FET-1007` | Provisioning | An account matches the new person's attributes |
| `FET-1137` | **Share** | No matching recorded share |
| `SHR-1029` | **Share** | The owner's policy for the account reaches its child units as a whole and leaves the unit out |
| `FET-1134` | **Assign Roles** | The roles could not be assigned |

MCP: the flow management tools (`create_flow`, `update_flow`) create and change invitation flows like any other. No MCP tool starts or continues an invitation: `onboard_users` runs user onboarding only and refuses an execution that belongs to another flow.

### UI

**Choosing the flow type.** **Flows**, **Create new flow** offers **Invitation**:

![The flow type step of Create a flow with Invitation selected](assets/flow-create-type-invitation.png)

**The template.** The Invitation type has one starter template:

![The template step for an Invitation flow, offering Invite into Organization](assets/flow-create-template-invitation.png)

**The executor panels.** In an invitation flow, the Sharing executor's panel offers **Validate Share** and **Share**, and shows **Owning organization unit** only in **Validate Share**:

![The Sharing executor's panel in Validate share mode, with the owning and target organization units](assets/flow-builder-invitation-sharing-executor.png)

The Role executor's panel offers **Select Roles** and **Assign Roles** in an invitation flow, and the **Roles** field only on **Select Roles**:

![The Role executor's panel in Select roles mode with the Roles field](assets/flow-builder-invitation-role-executor.png)

The Identifying executor's panel adds two checkboxes in `identify` mode, and the Provisioning panel adds **Create the user in**:

![The Identify User panel's Bound to the user type and Continue when no user matches checkboxes](assets/flow-builder-invitation-identify-user.png)

![The Provisioning panel's Create the user in choice, open on its two options](assets/flow-builder-invitation-provisioning.png)

**The admin's half.** The template's prompts, as a client renders them (the Console has no invitation launcher; an integrator's application or, once #6983 merges, the SDK's `InviteToOrganizationUnit` renders them):

```text
┌ Invite a User ─────────────────┐  ┌ No Account Found ──────────────┐
│ Enter the email of the user to │  │ No user has this email. Invite │
│ bring into your organization.  │  │ them to create an account?     │
│ Email [ Enter email          ] │  │ [ Invite ] ( Use Another Email)│
│                       [ Next ] │  │                                │
└────────────────────────────────┘  └────────────────────────────────┘
┌ Select Roles ──────────────────┐  ┌ Invitation Sent ───────────────┐
│ Choose the roles the user gets │  │ ✅                             │
│ in your organization once they │  │ The user can accept the        │
│ accept.                        │  │ invitation using the link in   │
│ Roles [x] Member  [ ] Admin    │  │ the email.                     │
│                 [ Send Invite ]│  │                                │
└────────────────────────────────┘  └────────────────────────────────┘
┌ Email Delivery Failed ─────────┐
│ ⚠️                             │
│ The invitation email could not │
│ be delivered. Share the link   │
│ below with the user.           │
│ Invite Link [ <link>         ] │
└────────────────────────────────┘
```

**The email.** The seeded `invitation` template. Without a theme its `{{design(...)}}` colors render empty, as in this capture:

![The invitation email: subject, the View Invitation link, the plain link and the ignore notice](assets/invitation-email.png)

**The invitee's half on the Gate.** `/gate/invite` shows "Checking your link..." while it verifies, then the template's prompts:

![The Gate invite page asking the invitee to accept or decline](assets/gate-invite-join.png)

![Complete Your Account, the account form for a new invitee](assets/gate-invite-complete-account.png)

![You Have Joined, after the invitee accepts](assets/gate-invite-joined.png)

![Invitation Declined, after the invitee declines](assets/gate-invite-declined.png)

When the roles cannot be assigned, the last page warns "Your roles could not be assigned. Contact your administrator." **Complete Your Account** shows the inputs the user type's schema asks for; the form above is the quickstart's person type. A link the server refuses shows the Gate's error:

![The Gate's error for a refused link: This link can't be used](assets/gate-invite-link-refused.png)

### Configuration

| Key | Default | Level | Description |
|---|---|---|---|
| `userOnboardingFlow.expirySeconds`, server configuration `flow` section | Unset: 86400 | Deployment | Lifetime of every invitation and user onboarding execution stored afterwards. Not positive means the default. Set through `PUT /server-config/flow` (root `system` on the Data Plane), import or a declarative document |
| `gate_client.scheme`, `hostname`, `port`, `path` | `path` `/gate` | Deployment | The base of the invite link when the node sets no `inviteBaseURL` |
| Permission Validator `requiredScopes` | `system`, `org` in the template | Flow node | The flow continues when the token holds any one. Open #6752 changes the template's value |
| User Type Resolver `allowedUserTypes` | Empty in the template | Flow node | Exactly one user type, or `FET-1135` |
| Identify `boundToUserType`, `continueOnNoMatch` | `false`; `true` in the template | Flow node | See [Finding the invitee](#finding-the-invitee) |
| Sharing `resourceType`, `resourceId`, `owningOuId`, `targetOuId` | As in the template | Flow node | Resolved from runtime data only. `resourceType` and `targetOuId` are required at save |
| Role `roles` | Unset | Flow node | On **Select Roles**, fixed roles the inviter must be able to assign. **Assign Roles** in an invitation reads `selectedRoles`, not this property |
| Invite `inviteBaseURL` | Unset | Flow node | The base of the link instead of the Gate's invite page |
| Invite `exposeInviteLink` | Unset | Flow node | Ignored in an invitation flow, which never returns the link from **Generate Invite**; the Console offers it only in registration flows |
| Email `emailTemplate` | `invitation` in the template | Flow node | Required at save |
| Email `senderId` | Unset in the template | Flow node | The email provider; without one the send fails with `FET-1038`, unless the node sets `bestEffort` |
| Email `bestEffort` | Unset | Flow node | A failed send completes the step with no error and without the link |
| Provisioning `provisioningOU` | `resolved`; `userType` in the template | Flow node | Unset or `resolved` creates the account in the flow's unit (`ouId`, here the inviting unit), or in the user type's unit when none is set; `userType` always uses the user type's unit. Any other value fails provisioning |

## Requirements

Each acceptance criterion names the test that covers it on main where one exists. `invitation_test.go` is `tests/integration/flow/execution/invitation_test.go`, which runs the shipped template.

### R1. Author an invitation flow and choose who may run it

**Requirement:** As a flow author, I want to create an invitation flow from a template and share it with the organization units allowed to invite, so that their administrators can invite people into their own units.

**Acceptance criteria:**

- **AC1.1:** Given the Console flow builder, when an author creates a flow and selects **Invitation**, then the **Invite into Organization** template is offered, and it creates an `INVITATION` flow whose branches are edges with no node conditions. Verified by `invitationTemplate.test.ts` for the template data: it is the `INVITATION` flow type's default template and branches only on edges.
- **AC1.2:** Given a flow of a type other than `INVITATION`, when it is saved with a `RoleExecutor` node in `role_selection`, then the save returns `400` with `FLM-1023` and nothing is stored. Verified by `TestValidateModeFlowTypes_RoleExecutor` for the refusal; `createFlow` and `updateFlow` validate before they write.
- **AC1.3:** Given an invitation flow with a `RoleExecutor` node that names no mode, when it is saved, then it returns `400` with `FLM-1023`. Verified by `TestValidateExecutorMode_RoleExecutorRequiresAMode` for the refusal; `createFlow` and `updateFlow` validate before they write.
- **AC1.4:** Given a flow owned by unit P and shared with the subtree of P's child C, when an administrator of C's sibling S starts it, then it returns `403` with `FES-1029`. Verified by `TestAdminOfAUnitTheFlowIsNotSharedWith_Refused` in `invitation_test.go`.
- **AC1.5:** Given an authentication or registration flow with a `CALL` to an invitation flow, when the call runs, then the flow fails with `FES-1031`. Verified by `TestCallTargetMustNotActForTheCallerOfASystemAuthorityFlow` for a system flow; by code: `handleCallResponse` refuses the call under any root flow type that `actsForCaller` reports false, authentication and registration included.

### R2. Start an invitation only for the unit the token names

**Requirement:** As an administrator of a unit, or a backend acting for one, I want to start an invitation with a token issued for my unit, so that the invitation acts for that unit and no other.

**Acceptance criteria:**

- **AC2.1:** Given no access token, when a caller starts an invitation flow by ID, then it returns `401` with `FES-1017`. Verified by `TestAnonymousStart_Refused` in `invitation_test.go`.
- **AC2.2:** Given a token that holds no permission under `system` or `org`, when it starts an invitation flow by ID, then it returns `403` with `FES-1019`. Verified by `TestLoadNewContext_ByIDRefusesCallerWithoutASystemPermission` for the code; by code: `handleFlowError` maps `FES-1019` to `403`.
- **AC2.3:** Given a token with `org` and no `ouId` claim, when it starts an invitation flow, then it returns `403` with `FES-1027`. Verified by `TestTokenWithoutAnOU_Refused` in `invitation_test.go`.
- **AC2.4:** Given a token whose unit neither owns the flow nor is reached by its sharing policies, and which does not hold root `system`, when it starts the flow, then it returns `403` with `FES-1029`. Verified by `TestFlowNotSharedWithTheAdminsUnit_Refused` in `invitation_test.go`.
- **AC2.5:** Given a token holding root `system` whose unit the flow is not shared with, when it starts the flow, then the visibility check is skipped. Verified by `TestValidateFlowSharedWithCaller_RootSkipsTheShareCheck`.
- **AC2.6:** Given a request with `flowType` `INVITATION` and no `flowId`, when it starts a flow, then it returns `400` with `FES-1005`. Verified by `TestLoadNewContext_ByTypeRefusesInvitationFlow` for the code; by code: `handleFlowError` maps `FES-1005` to `400`.
- **AC2.7:** Given a valid start whose inputs include an `ouId`, when the flow starts, then runtime data holds the token's `ouId` and the token's subject as `inviter`. Verified by `TestLoadNewContext_ByIDLoadsInvitationFlowInTheTokensOU`.
- **AC2.8:** Given the template and a token holding only `org:user` with `ouId` C, when it starts the flow with an email, then the step fails with `FET-1027` and no email is sent. Verified by `TestNarrowAdmin_RefusedByTheTemplatesValidator` in `invitation_test.go`.

### R3. Find the invitee, bound to the flow's user type

**Requirement:** As an inviting administrator, I want to name the person by email and have the flow tell an existing account of the flow's user type from no account, so that the right branch runs.

**Acceptance criteria:**

- **AC3.1:** Given an invitation flow whose User Type Resolver names no type or two, when it runs, then it fails with `FET-1135`. Verified by `TestExecute_UserInvitationFlow_MustNameOneType`.
- **AC3.2:** Given the template and an email held by an account of another user type, when the admin submits it, then the step returns to the email prompt with `FET-1054` and no email is sent. Verified by `TestUserOfAnotherType_Refused` in `invitation_test.go`, and by `invitationTemplate.test.ts` for the return to the email prompt.
- **AC3.3:** Given an Identify node with `continueOnNoMatch` and an email no account holds, when it runs, then it follows `onIncomplete` with no error and the email kept. Verified by `TestExecute_ContinueOnNoMatchRaisesNoError` for the executor's response; by code: `taskExecutionNode` forwards an incomplete response to `onIncomplete`.
- **AC3.4:** Given an Identify node with `boundToUserType` and an account of the flow's type, when it runs, then it follows `onSuccess` with `userID` recorded. Verified by `TestExecute_BoundToUserTypeIdentifiesAUserOfTheType` for the executor's response; by code: `taskExecutionNode` forwards a complete response to `onSuccess`.

### R4. Authorize the share as the inviter

**Requirement:** As the owner of an account's unit, I want an invitation's share to be authorized by the administrator who started it, for a direct child of my unit they may add users to, so that no one else can bring my accounts into a unit.

**Acceptance criteria:**

- **AC4.1:** Given an invitation started by administrator A of C, when another administrator of C sends its next step with their own token, then the step fails with `FET-1136` and no email is sent. Verified by `TestAnotherAdmin_CannotContinueTheInvitersSteps` in `invitation_test.go`.
- **AC4.2:** Given an account owned by P and an administrator of P's grandchild G, when the admin invites it, then the step returns to the email prompt with `SHR-1030` and no email is sent. Verified by `TestGrandchildAdmin_Refused` in `invitation_test.go`.
- **AC4.3:** Given **Validate Share** for an existing account and a target the sharing service accepts, when it runs, then runtime data holds `authorizedShare` `user:<targetOuId>` and no sharing policy is written. Verified by `TestValidate_RecordsTheAuthorizedTarget` and `TestValidateShareIntoChildOU_AuthorizesAndWritesNothing`.
- **AC4.4:** Given a new person, when **Validate Share** runs with `owningOuId` set to the user type's unit, then the direct-child check uses that unit as the owner. Verified by `TestValidate_ANewUserNamesItsOwningUnit`.
- **AC4.5:** Given the sharing service refuses, such as `SSE-4030` for a caller without `ActionCreateUser` in the target, when **Validate Share** runs, then the step fails with that code and records nothing. Verified by `TestValidate_RefusalCarriesTheProvidersErrorAndRecordsNothing`.

### R5. Pick only roles the inviter may assign

**Requirement:** As an inviting administrator, I want to pick the roles the person gets in my unit from the ones I may assign there, so that an invitation grants nothing I could not grant myself.

**Acceptance criteria:**

- **AC5.1:** Given a role shared into C whose assignments C may not change, when the admin of C reaches **Select Roles**, then `roleOptions` leaves it out, and submitting its ID prompts again with `FET-1133` and sends no email. Verified by `TestRoleNotAssignable_NotOffered` in `invitation_test.go`.
- **AC5.2:** Given an inviter who may not update roles in the unit, when the flow reaches **Select Roles**, then no role is offered and the invitation is emailed without roles. Verified by `TestAdminWhoMayNotAssignRoles_InvitesWithoutARole` in `invitation_test.go`.
- **AC5.3:** Given the inviter submits assignable role IDs, when **Select Roles** completes, then `selectedRoles` holds the IDs and `rolesSelectedBy` the inviter's subject, `ouId` and permissions. Verified by `TestSelect_RecordsTheRolesAndTheAdmin`.
- **AC5.4:** Given a **Select Roles** node whose `roles` property names a role the inviter may not assign, when it runs, then it fails with `FET-1133` without prompting. Verified by `TestSelect_AConfiguredRoleTheAdminCannotAssignFails`.

### R6. Deliver the invitation as a link

**Requirement:** As an inviting administrator, I want the person to receive an email with a link to accept or decline, so that they decide whether to join.

**Acceptance criteria:**

- **AC6.1:** Given an existing account and an admin of C, when the admin's half completes, then one email is sent to the account's email, and no sharing policy names C. Verified by `TestExistingUser_AcceptSharesIntoAAndAssignsRoles` in `invitation_test.go`.
- **AC6.2:** Given no `inviteBaseURL`, when **Generate Invite** runs, then the link is the Gate's `/invite` page with `executionId` and `inviteToken`. Verified by `TestGenerateInviteLink_FallsBackToGateConfigWhenPropertyAbsent` for the page; by code: `generateInviteLink` adds `executionId` and `inviteToken`.
- **AC6.3:** Given an invitation flow, when **Generate Invite** runs, then the step's response does not carry the link. Verified by `TestExecute_GenerateMode_InvitationKeepsTheInviteLinkFromTheAdmin`, and by `TestExposeInviteLink_IgnoredInInvitation` in `invitation_test.go` for a step that sets `exposeInviteLink`.
- **AC6.4:** Given **Generate Invite** runs again in the same execution, when it completes, then it reuses the stored token. Verified by `TestExecute_GenerateMode_Idempotency`.
- **AC6.5:** Given an invitation flow whose **Send Email** names no usable email provider, or one that cannot deliver, and does not set `bestEffort`, when the admin's half reaches it, then no email is sent and the step's response carries the link in `additionalData.inviteLink`. Verified by `TestUndeliveredInvite_LinkGoesToTheAdmin` in `invitation_test.go` and `TestExecute_SendMode_NoProviderConfigured_UndeliveredLink` for no provider, and by `TestExecute_SendMode_DeliveryFailureFailsTheStep` for a provider that cannot deliver; that test runs as a user onboarding flow, and `withUndeliveredInviteLink` gives an invitation flow the same link.

### R7. Accept or decline with the link

**Requirement:** As an invited person, I want to open the link and accept or decline, so that I can join the organization or turn the invitation down.

**Acceptance criteria:**

- **AC7.1:** Given a pending invitation, when the invitee submits a different invite token, then **Verify Invite** fails with `FET-1073` and nothing is written. Verified by `TestExecute_VerifyMode_ValidationFailure_Mismatch` for the refusal; the mismatch branch of `executeVerify` returns before it records verification evidence or runtime data.
- **AC7.2:** Given a pending invitation for an existing account, when the invitee declines, then the flow reaches **Invitation Declined**, no sharing policy names the unit and no role is assigned. Verified by `TestDecline_WritesNothing` in `invitation_test.go`.
- **AC7.3:** Given a pending invitation, when the invitee accepts and sends `roles` and `ouId` inputs naming another role and another unit, then the account is shared only into the recorded unit with only the recorded role. Verified by `TestInviteeInputs_CannotChooseRolesOrUnit` in `invitation_test.go`.
- **AC7.4:** Given an invitation that completed, when its link is opened again, then the request answers `FES-1004`. By code: completion removes the execution (`removeContext` in `execute`), and `getFlowContext` answers `FES-1004` for a missing one (`TestGetFlowContext_NilDbModel`).

### R8. Apply the share and the roles at acceptance

**Requirement:** As an inviting administrator, I want an accepted invitation to share the person's account into my unit and assign the roles I picked, as I picked them, so that they can work in my unit.

**Acceptance criteria:**

- **AC8.1:** Given an existing account owned by P and an invitation from C with a role C owns, when the invitee accepts, then the account's sharing policy names C and the account holds the role in C. Verified by `TestExistingUser_AcceptSharesIntoAAndAssignsRoles` in `invitation_test.go`.
- **AC8.2:** Given an email no account holds, a user type owned by P and an inviter whose token holds `system`, when the invitee accepts and submits their details, then an account is created in P, shared into C and given the role in C, and no account existed before acceptance. Verified by `TestNewUser_CreatedAtAcceptanceInTheRoot` in `invitation_test.go`.
- **AC8.3:** Given **Share** in an invitation flow with no `authorizedShare` matching its target, when it runs, then it fails with `FET-1137` and nothing is shared. Verified by `TestShare_RefusesWithoutAMatchingRecord`.
- **AC8.4:** Given the inviter lost the permission they picked the roles with after inviting, when the invitee accepts, then the account is shared and no role is assigned. Verified by `TestAdminWhoLostTheOrgPermission_AssignsNoRoles` in `invitation_test.go`.
- **AC8.5:** Given the role service refuses one of the recorded roles, when **Assign Roles** runs, then none is assigned and the step fails with `FET-1134`, which the template shows as **You Have Joined** without roles. Verified by `TestAssign_AFailureIsReported` for the refusal; `AddAssigneesToRoles` assigns the roles in one transaction, and the template routes `assign_roles`'s failure to `joined_without_roles`.
- **AC8.6:** Given the roles are assigned at acceptance, when **Assign Roles** runs, then it assigns with the recorded inviter's context and the permissions they still hold. Verified by `TestAssign_AssignsAsTheRecordedAdmin` and `TestAssign_ARevokedPermissionIsLeftOutOfTheGrant`.

### R9. Bound the invitation's lifetime

**Requirement:** As an operator, I want a pending invitation to expire, so that a link does not work forever.

**Acceptance criteria:**

- **AC9.1:** Given `userOnboardingFlow.expirySeconds` is unset, when an invitation is stored, then its lifetime is 86400 seconds. Verified by `TestGetFlowExpirySeconds`.
- **AC9.2:** Given `userOnboardingFlow.expirySeconds` is set to a positive value, when an invitation is stored afterwards, then it lives that long, and an invitation stored before keeps its deadline. Verified by `TestGetFlowExpirySeconds_UserOnboardingFlowServerConfigOverridesDefault` for user onboarding, whose case in `getFlowExpirySeconds` invitations share, and `TestExecute_ExistingFlow_KeepsStoredExpiry` for any stored execution.
- **AC9.3:** Given an invitation whose lifetime has passed, when its link is opened, then the request answers `FES-1004` and nothing is written. By code: the runtime store reads no expired entry, and `getFlowContext` answers `FES-1004` (`TestGetFlowContext_NilDbModel`).

## Known limitations

| Limitation | Effect |
|---|---|
| No invitation management (#3880) | A pending invitation cannot be listed, withdrawn or re-sent |
| No version pinning (#2076) | A pending invitation runs the flow's current version, and a deleted flow fails it |
| One lifetime (#6214) | Invitations share user onboarding's lifetime; a flow cannot set its own |
| No invitation audit events (#5591) | The start, the send, the decline and the share publish no audit event |
| Acceptance is not atomic (related: #5194) | A failed role assignment leaves the share, and a refused share leaves a just-created account in the user type's unit |
| Runtime store cleanup (#1777) | Expired executions stay in `RUNTIME_STORE` until the operator's cleanup |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-02 | Initial specification, as built in #6339, #6453, #6524, #6634, #6658, #6147, #6155, #7011 and #7021. |
| 0.2 | 2026-12-09 | Adjusted to #7141: the Invite executor's `exposeInviteLink` is ignored in an invitation flow, and AC6.3 cites its test. |
| 0.3 | 2026-12-18 | Adjusted to #7331: a provider that cannot deliver fails **Send Email** with `FET-1146` and returns the link, as a missing provider does. |
