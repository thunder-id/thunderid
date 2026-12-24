# User Sharing and Mandatory Access Delegation Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [Issue #5625: Support a single user identity with access to multiple organization units](https://github.com/thunder-id/thunderid/issues/5625), [Issue #5926: Share users into organization units through a management API](https://github.com/thunder-id/thunderid/issues/5926), [Issue #5985: Manage a user's organization access from the Console](https://github.com/thunder-id/thunderid/issues/5985), [Issue #6256: Mandate roles on a shared user's organization units](https://github.com/thunder-id/thunderid/issues/6256), [Issue #6617: List the organization units a user can access, for root administrators](https://github.com/thunder-id/thunderid/issues/6617), [Discussion #3310: Architectural First Principles for Resource Modeling in B2B Context](https://github.com/thunder-id/thunderid/discussions/3310), [Resource sharing across OUs](../resource-sharing/spec.md), the OU-bounded sign-in and org switch specification (#7211, in review), the Invitation flow specification (#7212, in review), [the M2M access across organization units specification](../m2m-access-across-ous/spec.md), [the Hierarchical permissions specification](../../hierarchical-permissions/spec.md), User sharing threat model (#7282, in review)

## Summary

A user in a business-to-business deployment often works for more than one organization unit: an employee of a parent company who works in several divisions, or a member of a SaaS customer who joins other customers' organizations. Before this feature a user was bound to the one organization unit that owns it, so working elsewhere meant a second account, a second credential and a second offboarding.

This feature lets the organization unit that owns a user share it into other organization units. The user is not copied: the same identity, with the same ID, profile and credentials, becomes visible in the units a sharing policy reaches. It adds:

- the user sharing policies API (`/users/{id}/sharing-policies`, `/users/{id}/overlay-rules`) and the Console's **Affiliations** tab on the user page;
- reshares, through which a unit the share stopped at passes the user one level on;
- roles a share mandates in a child unit it names, written as role assignments that the child cannot remove;
- reads of a shared user in a unit it reaches (`GET /users/{id}?ouId=`, the `ouId` user filter), and the refusal of writes there;
- listings of the units a user reaches (`GET /users/{id}/ous` for root administrators, `GET /users/me/ous` for the user);
- sharing carried by user resource files, export, import and Control Plane publication;
- revocation of the tokens issued to the user in a unit that loses it, when the token states the unit;
- audit events for sharing writes, and the Sharing executor, which applies a share from a flow.

One decision governs the rest:

> A share is the decision of the organization unit that issued it, and it delegates access without asking: neither the unit that receives the user nor the user consents. A receiving unit reads the user and builds on it, but the identity stays the owner's to change, and nothing a receiving unit does widens its own access.

This is mandatory access delegation. Its counterpart, where a child unit invites a user and the user accepts, is the Invitation flow specification; both end in the same policy.

The [resource sharing framework](../resource-sharing/spec.md) defines policies, sections, reach, frontier units, rule narrowing, edits and cleanup for every resource type. This specification states only the rules that are specific to users, and names the framework where a rule is its own.

Out of scope:
- Deciding which organization unit a sign-in is for, sign-in eligibility, the `ouId` claim and organization switching: the OU-bounded sign-in and org switch specification.
- The `INVITATION` flow type and the Sharing executor's `validate` mode as an invitation uses it: the Invitation flow specification.
- Application and resource server sharing: the M2M access across organization units specification.
- Sharing agents, which is declared in agent resource files only (#6626, #6636).
- Account lock and suspension of a shared user, which act in the owning unit: the [account lock and suspension specification](../../account-lock-and-suspension/spec.md).

## Architecture

```mermaid
flowchart LR
    CON([Console, Affiliations tab]) -->|"sharing-policies"| UH
    ADM([Administrator]) -->|"sharing-policies, reads"| UH
    SELF([Signed-in user]) -->|"GET /users/me/ous"| UH
    UH[User handler] --> US[User service]
    US -->|"CreatePolicy, UpdatePolicy, DeletePolicy"| SH[Sharing framework]
    US -->|"ListResourceSharedOUIDs"| SH
    SH -->|"OnPolicyWritten, OnPolicyRemoved"| DECL[User sharing declaration]
    DECL -->|"ApplyMandatedAssignments"| RA[Role assignment service]
    RA --> RAT[(ROLE_ASSIGNMENT)]
    SH --> POL[(Sharing policy tables)]
    SH -->|"revokeAround: pre and post system flows"| FLOW[Flow engine]
    FLOW -->|"subject.ou, entity.scope.ou"| REV[(REVOCATION_CRITERIA)]
    FILES([User resource files]) --> LOAD[Declarative loader] --> SH
    IMP([Import, Control Plane publish]) --> IMS[Importer] --> SH
    EXEC[SharingExecutor in a flow] -->|"ShareIntoChildOU"| SH
    US -->|"user.sharing_policy.*"| BUS[Event bus]
```

| Component | Responsibility |
|---|---|
| User handler (`internal/user/handler.go`) | Mounts the sharing routes under `/users/{id}`. Decodes policy bodies strictly through the framework's `DecodePolicyBody`, and refuses a deployment-wide reach on create, before the service runs |
| User service (`internal/user/service.go`) | Reads the user as the runtime to find its owner, authorizes each sharing call against the initiating organization unit, refuses writes to declared and deployed users, translates framework errors into the user's own codes, reads a shared user in a reached unit, refuses writes there, lists a user's units, and publishes the sharing audit events |
| User sharing declaration (`internal/user/sharing.go`) | Registers users with the framework as the resource type `user`: owner resolution, the one field `roles`, the placement rules of a roles rule, the hooks that apply and remove mandated assignments, the unshare revocation flow, and the authorization of a share into a child unit from a flow |
| Sharing framework (`internal/sharing`) | Owns policies, reach, the frontier rule, narrowing, version-checked edits, cleanup that cascades to reshares, declared and stored policies, replay, and `revokeAround` (`systemflow.go`), which runs the revocation flows around a change that takes a resource from a unit |
| Role assignment service (`internal/role/assignment_service.go`) | Writes and removes the rows a policy mandates, refuses the removal of a mandated row, and drops orphaned mandated rows at startup |
| System flows (`internal/flow/mgt/system/*.json`) | `system-entity-unshare-pre` and `system-mandated-role-removal-pre` write revocation criteria before a change; `system-revocation-post` moves their cutoff past the commit. They are compiled into the binary |
| Importer and exporter (`internal/system/importer`, `internal/user/declarative_resource.go`) | Write a user's policies into its exported document, replay them on import, and apply `sharingRemovals` and forced edits |
| Gateway publication (`internal/gateway`) | On a Control Plane, works out the sharing policies a configuration version dropped and sends them to a Data Plane as `sharingRemovals`, with forced edits on |
| `SharingExecutor` (`internal/flow/executor/sharing_executor.go`) | Applies a share from an invitation, sign-in or registration flow through `ShareIntoChildOU` |
| Console (`frontend/packages/configure-resource-sharing`, `frontend/packages/configure-users`) | The Affiliations tab, which edits the owner's policy through the same API, with a mandated roles picker |

**Ownership boundary.** The framework decides what a policy may say and which units it reaches, for every resource type. The user package decides who may write a user's policy, what a reached unit may do with the user, and what a roles rule may say; it reaches into no framework table. The role package owns every `ROLE_ASSIGNMENT` row, including the mandated ones, and the user package writes them only through `RoleAssignmentServiceInterface`. The revocation service owns the criteria; the framework only decides when the flows that write them run.

The feature uses these seams without changing their contract:

| Seam | Use |
|---|---|
| Framework registry and capabilities (`OwnerResolver`, `PolicyWriteHooks`, `UnshareRevoker`, `ShareAuthorizer`, `MemberValidator`) | The user declaration implements each and declares its fields through `Fields()`; the framework detects them on the declaration |
| System authorization (`internal/system/sysauthz`) | `IsActionAllowed` confines a caller to the organization unit its token names; `CanGrantMembership` is the grant check for a mandated role |
| Entity service `GetEntityPageInOU` | Lists the users a unit owns, then those shared into it, in one page |
| Resource dependency registry | A unit that issued a policy cannot be deleted while the policy stands (`OU-1006`) |
| Revocation service and token validation | Hold and enforce the criteria the unshare flows write |
| Event bus (`internal/system/eventbus`) | Carries the sharing audit events to the audit sink |
| Managed resource store (`internal/system/managedresource`) | Marks users a Control Plane deployed, whose owner policy a Data Plane refuses to change |

## Detailed design

### What sharing a user grants

A user lives in one organization unit, its owner, and its record carries that unit only. No row is written per reached unit. A sharing policy makes the user visible in the units it reaches, and visibility is all it grants by itself:

| A unit the user is shared into can | A unit the user is shared into cannot |
|---|---|
| Read the user, which is returned under that unit with `isOwnedByOU: false` | Change the user's attributes or credentials, or delete it (`USR-1045`) |
| List the user among its users, after the ones it owns | Remove a role assignment a share mandates there (`ROL-1036`) |
| Add the user to its own groups and assign it its own roles | Share the user past its own direct children, or into another tree |
| Admit the user to sign in to its applications (the OU-bounded sign-in and org switch specification) | Change the owner's policy |
| Pass the user one level on with a reshare, when the policy that reaches it stops there | N/A |

A user declares one field to the framework, `roles`, as a reference set of role IDs. None of the user's own attributes is a field a reached unit may override, so every unit reads the same profile.

### Policies for users

The framework's [core rules](../resource-sharing/spec.md#core-rules) apply to users unchanged: one policy per user per initiating organization unit (the framework's issuing OU), the sections `childUnits`, `otherTreeRoots` and `allUnits`, targets that are the initiating unit's direct children or another tree's root, the frontier rule, terms that only narrow, version-checked edits, blanket sections that cannot change kind, and cleanup that removes the reshares of a unit that loses the user. Users add these rules:

- **Deployment-wide reach comes from files and imports.** `allUnits`, and `otherTreeRoots` with `mode: all`, reach units the issuer has no position over, including units created later, so a create through the API that states either is refused with `USR-1037`. A resource file or an import may state them, and a policy that already holds one may restate it in an edit to change its exclusions.
- **Other trees are the owner's.** Only the owner's policy may name roots of other trees, and only from a root unit unless `resource_sharing.allow_child_ou_cross_tree_sharing` is on. A named root is reached and nothing below it.
- **The owner is the user's own unit.** The framework resolves it through the user declaration, which reads the user as the runtime.
- **A roles rule has one place.** See [Roles a share mandates](#roles-a-share-mandates).

A policy's ID is a UUIDv7 the server generates; a declared policy carries the ID its file states. A policy carries `stage` (`share` for the owner's, `reshare` otherwise), `parentPolicyId` on a reshare, `isReadOnly` (true for a declared policy) and `version`, which every edit increments.

### The user sharing policies API

Every route is mounted under the user it governs, because a policy has no life of its own: it is one unit's decision about one user.

**Authorization.** A policy is authorized against its initiating organization unit: the owner for a share, the reached unit for a reshare. Creating, editing and deleting a policy needs `org:user:sharing:manage` in that unit on a Data Plane, with a token naming the unit; `org:user` covers it and the read permission, and root `system` reaches every unit. Reading a policy needs `org:user:sharing:view`. `org:user:update` and `org:user:view` don't reach sharing policies. Reading the overlay rules reads the user, so it needs `org:user:view`. The service authorizes with no resource ID, so the rule that lets a user act on its own record never grants a sharing call: sharing a user is an administrator's decision, never the user's own. An edit or a delete is authorized against the stored policy's initiating unit, not against anything in the body.

The service reads the user as the runtime, because the unit to authorize against is found from the user. A user that does not exist answers `404` `USR-1003`.

**Create.** `POST /users/{id}/sharing-policies` runs these checks in order, and stops at the first refusal:

| Order | Check | Refusal |
|---|---|---|
| 1 | The body decodes strictly: a field the schema does not declare, at any level, is refused | `400` `USR-1001` |
| 2 | The body states no deployment-wide section | `400` `USR-1037` |
| 3 | The user exists | `404` `USR-1003` |
| 4 | The caller holds `org:user:sharing:manage` in the initiating unit (`initiatingOuId`, or the owner when absent) | `403` `SSE-4030` |
| 5 | Users do not load from resource files only (`user.store: declarative`) | `400` `USR-1025` |
| 6 | For the owner's policy: the user is not declared in a file, and a Control Plane did not deploy it | `400` `USR-1025`, `400` `USR-1044` |
| 7 | The framework accepts the policy: one policy per unit, one-hop targets, owner-only sections, the frontier rule, cross-tree reach, exclusions, narrowing | `409` `USR-1031` for a second policy from the unit; `400` `USR-1029` otherwise |
| 8 | The user declaration accepts the roles rule and the role service writes its rows | `USR-1039`, `USR-1040`, `ROL-1035`, `ROL-1038` (`400`), `SAZ-4030` (`403`) |

A `version` in a create body is ignored, and the policy starts at version 1. The response is `201` with the policy.

**Edit.** `PUT /users/{id}/sharing-policies/{policyId}` replaces the policy's sections. The body carries the sections and the `version` it was read at, and no `initiatingOuId`, since whose decision a policy is cannot change; one that states it is refused by strict decoding (`USR-1001`). Once the body's sections are built, a version other than the current one is refused with `409` `USR-1032`, and so is a body without one. A section left out of the body is removed, except one that reaches a whole group, which an edit cannot drop (`USR-1029`): an edit that stops naming a unit takes the user from it, and the cleanup removes the reshares that unit wrote. The service refuses, in order: a policy of another user or none (`404` `USR-1030`), a caller without `org:user:sharing:manage` in the policy's initiating unit (`403` `SSE-4030`), the `declarative` store mode (`USR-1025`), the owner's policy of a deployed user (`USR-1044`), and a declared policy (`400` `USR-1033`).

**Delete.** `DELETE /users/{id}/sharing-policies/{policyId}` removes the policy, the reshares that stood on it, and the roles it mandated, in one config database transaction, with the unshare revocation run [around it](../resource-sharing/spec.md#revoking-around-a-change). It runs the same checks as an edit, without the version. A policy ID the user does not hold, including one that exists for another user, answers `204` and removes nothing, so a delete is idempotent.

**Error translation.** The framework's client errors reach the caller in the user's codes, carrying the framework's description of what is wrong:

| Framework code | User code | Status |
|---|---|---|
| `SHR-1003` policy not found | `USR-1030` | `404` |
| `SHR-1013` policy already exists for the unit | `USR-1031` | `409` |
| `SHR-1015` version mismatch, `SHR-1032` sharing changed during revocation | `USR-1032` | `409` |
| `SHR-1007` declared policy | `USR-1033` | `400` |
| `SHR-1025`, `SHR-1026` paging | `USR-1011`, `USR-1012` | `400` |
| Any other framework client error | `USR-1029` | `400` |

The refusals the user's own hooks raise keep their codes: `USR-1039`, `USR-1040`, `ROL-1035`, `ROL-1038` and `SAZ-4030`.

### Reshares

A unit a policy reaches and stops at is a frontier unit: a child named with reach `unit`, or the root of another tree. That unit may pass the user one level on, with a policy of its own whose `initiatingOuId` is itself:

- The administrator must hold the `org:user:sharing:manage` permission in that unit.
- The framework requires that the unit sees the user and is a frontier unit. A unit reached through reach `subtree`, `childUnits` with `mode: all` or `allUnits` already has everything beneath it reached, and a reshare from it is refused with `USR-1029`.
- A reshare states `childUnits` only, naming the unit's own direct children. `allUnits` and `otherTreeRoots` are the owner's.
- When the unit holds a mandate, the roles its reshare mandates must be among the roles mandated to it (`USR-1029`). A later narrowing of the owner's policy narrows the reshare's stored terms again, and the reshare's mandated rows follow.
- The reshare records the policy that reached its unit as `parentPolicyId`.

A reshare is the reached unit's own decision, so the owner's policy is unchanged by it, and only the reached unit, or a root administrator, edits or deletes it through the API. The owner's lever over a reshare is its own policy: an edit or delete that takes the user from the frontier unit removes that unit's reshare in the same transaction. The Console does not show or edit reshares; each unit manages its own through the API.

### Reading policies and overlay rules

`GET /users/{id}/sharing-policies` returns every policy of the user, reshares included, to a caller holding `org:user:sharing:view` in the owning unit. Any other caller gets the policies its own units issued, filtered and paged in memory. A caller holding `org:user:sharing:view` in none of them gets `403` `SSE-4030`. `limit` is 1 to 100 and defaults to 30 (`USR-1011`); `offset` is non-negative, and one so large that it would overflow the page is refused (`USR-1012`). A caller holding `org:user:sharing:view` in the owning unit cannot list a user with more than 1000 policies across both stores (`400` `USR-1029`).

`GET /users/{id}/sharing-policies/{policyId}` returns one policy to a caller holding `org:user:sharing:view` in the owning unit or in the policy's initiating unit. A policy of another user answers `404` `USR-1030`.

`GET /users/{id}/overlay-rules?ouId={ouId}` answers the terms one unit holds the user on: whether it owns the user, whether it sees it, the policies that reached it, and, when a share mandates roles there, the `roles` rule. The caller must be able to read users in the owning unit or in the named unit. A user that does not exist answers `404` `USR-1003` whether or not `ouId` is present; a missing `ouId` is refused with `400` `USR-1035`. After the read check, a unit that does not exist, or that no policy reaches, answers `404` `USR-1034`.

### Roles a share mandates

A share can give the user roles in a child unit it names, at the time of the share. The receiving unit holds these roles for the user and cannot remove them: that is what makes the delegation mandatory. The decision is that a mandate is written as real role assignments, linked to the policy, so tokens, the role APIs and organization-unit-scoped authorization read mandated roles exactly as they read direct ones, with no merge path.

**The rule.** A roles rule is an overlay rule on the `roles` field, `{"editable": false, "value": [roleIds]}`:

| Placement or shape | Result |
|---|---|
| On a unit listed under `childUnits` with `mode: selected` and reach `unit` | Accepted |
| On `childUnits` with `mode: all`, on `allUnits`, on `otherTreeRoots` or a root it names, or on a unit with reach `subtree` | `400` `USR-1039`, because a blanket or cascading reach would hand the roles to units nobody named, including units created later |
| `value` absent or empty, or `excludedValues` present | `400` `USR-1040` |
| `editable: true`, or `allowedValues` | `400` `USR-1029`, refused by the framework: a mandate offers the child no choice |

**Which roles.** Each role must be one the initiating unit can see, owned by it or shared with it; otherwise the framework refuses the rule (`USR-1029`). Each role must also be owned by or shared with the receiving unit (`400` `ROL-1035`); ThunderID never shares the role on the caller's behalf. Each role a write adds passes the grant check, so an administrator mandates no role that grants a permission it does not hold (`403` `SAZ-4030`); the check is skipped for the runtime and for a root administrator. When roles load only from resource files, a mandate is refused with `400` `ROL-1038`, since there is nowhere to write its rows. A mandate is written whatever the role's own sharing rule says about assignments in the receiving unit: the role's `assignments` rule governs the unit's own direct assignments only.

**Writing.** The framework calls `OnPolicyWritten` and `OnPolicyRemoved` inside the policy's own config database transaction on every write path: create, edit, delete, the narrowing of a reshare beneath an edited policy, cleanup, and import replay and removal. A declared load has no policy row, so it calls `OnPolicyWritten` in a transaction of its own and loads the policy only when that succeeds. The user declaration checks the rule's placement and calls `ApplyMandatedAssignments` with the policy ID, the user and the roles per named unit. The role service brings the policy's rows in line: for each unit, it adds the roles newly named and removes the ones dropped. A refusal from any of these rolls back the whole write, policy included.

**Rows.** A mandated row is an ordinary `ROLE_ASSIGNMENT` row in the receiving unit whose `SHARING_POLICY_ID` is the policy's ID. A direct assignment stores an empty `SHARING_POLICY_ID`. Because the policy ID is part of the key, a direct assignment and a mandated one of the same role, unit and user coexist, and removing either leaves the other.

**Removal.** Dropping a role from the rule, taking the unit out of the policy, or deleting the policy deletes the policy's rows for it (`OnPolicyRemoved` calls `RemoveMandatedAssignments`). A reshare removed by cleanup removes its own rows the same way. Dropping a role revokes its permissions in that unit from the tokens that state the unit, as [Unshare revocation](#unshare-revocation) describes.

**Protection.** In the receiving unit:

- Removing an assignment the user holds only through a mandate is refused: the role API answers `400` `ROL-1036`, and the MCP `update_role_assignments` tool refuses it too. A direct assignment of the same role stays removable.
- Unsharing the role from a unit where a share mandates it is refused with `409` `ROL-1037`, until the role is removed from that share.
- Deleting a role a share mandates is refused with `409` `ROL-1039`.

Role assignment responses carry `isReadOnly: true` on a mandated row and `false` on a direct one, unless a Control Plane deployed it; the policy ID is not exposed. A direct and a mandated row of the same assignee appear as two entries. A role export leaves mandated rows out, because they follow the share and would import back as direct assignments.

**Startup.** After the declared roles and role sharing policies load, `role.Initialize` reconciles mandated rows: a row whose policy no longer exists, or whose role no longer reaches its unit, is deleted, with a warning naming the policy, the role and the unit. A server error during the reconcile stops startup. Declared mandates are applied after that, once the role service is wired into the user service (`SetRoleAssignmentService`), as the runtime.

**Authority.** Mandating needs only `org:user:sharing:manage` in the initiating unit, not the right to manage roles in the receiving unit. The grant check is what bounds it.

### A shared user in a reached unit

**Reading.** `GET /users/{id}?ouId={ouId}` reads the user as the named unit sees it. The service first checks that the caller may read users in that unit, naming no user, then reads the user. A user the unit owns is returned with `isOwnedByOU: true`. Otherwise the framework is asked, as the runtime, whether the user is visible there, since the caller may not read the units above its own. For a caller allowed to read users in the named unit, a unit that does not exist, a user the unit does not see and a user that does not exist all answer `404` `USR-1003`. A shared user is returned with `ouId` set to the reading unit and `isOwnedByOU: false`.

Whether a unit sees the user is the framework's [visibility answer](../resource-sharing/spec.md#visibility-resolution), whose evaluation and caching the framework owns.

`GET /users/{id}` without `ouId` reads the user in its owning unit. When that read is refused and the caller is confined to another unit the user is shared into, the user is returned as that unit sees it, as with `?ouId=`; otherwise the refusal stands. `isOwnedByOU` is always present.

**Listing.** `GET /users?filter=ouId eq "{ouId}"` lists the users the unit owns, then the users shared into it, in one paged list whose `totalResults` counts both. Shared users are listed under the unit, with `isOwnedByOU: false`. A filter that combines `ouId` with another condition is refused with `400` `USR-1020`, because no other condition can match a shared user yet. A unit the caller may not list users in has none to show, and the answer is an empty list. Without the filter, a caller confined to one unit lists what that unit sees, owned users first; a list narrowed by other conditions holds owned users only. With `projectId`, the `ouId` filter selects only the project's users that unit owns.

**Writing.** A write refused in the owning unit is answered with `403` `USR-1045` when the user is shared into the unit the caller is confined to, and with the plain refusal otherwise. This covers attribute updates, credential updates and deletion. Lifecycle actions such as suspension authorize against the owning unit. The SCIM user routes and the MCP `update_user` tool call the same service: a read returns the shared user, and a write is refused (SCIM answers `400` with `scimType` `invalidSyntax`).

**What the unit builds.** The unit may add the user to its groups and assign it its roles. The group service refuses a member the group's unit neither owns nor sees (`400` `GRP-1019`), and the role service an assignee the assignment's unit neither owns nor sees (`400` `ROL-1030`).

**MCP.** No MCP tool edits a sharing policy directly; `import_configuration`, which replays the policies a document carries as `POST /import` does, and `export_configuration` need the root permission. `list_users` lists users as `GET /users` does, `get_user` reads through the same fallback as `GET /users/{id}`, `update_user` is refused for a shared user, and `update_role_assignments` refuses to remove a mandated row.

### Listing a user's organization units

Two routes list the units a user can reach: the one it lives in, first, then every unit it is shared into, directly or through a reshare, ordered by ID. A unit deleted since it was shared is left out. Each item carries `id`, `handle`, `name` and, when set, `logoUrl`, in the standard list envelope (`totalResults`, `startIndex`, `count`, `organizationUnits`, `links`), paged with `limit` (1 to 100, default 30) and `offset`.

The reach comes from `ListResourceSharedOUIDs`: every grant of every policy of the user yields its candidate units, and each candidate is confirmed by the same chain walk that decides visibility, over the policies read from the store on that call. It does not read the visibility cache, so a unit the user lost is gone from the next listing. The units are read as the runtime, because the caller may not read the units the user is shared into.

**For an administrator.** `GET /users/{id}/ous` needs the root permission (`system`). A user permission is not enough, wherever it is held, because the list crosses every unit the user reaches. The gate maps `GET /users/*/ous` to the root permission ahead of `GET /users/**`.

**For the user.** `GET /users/me/ous` lists the units of the token's subject and takes no user ID. It needs no permission beyond a token whose subject is a user. Once `limit`, `offset` and `scope` are valid, a token with no subject answers `401` `USR-1018`, and one whose subject is not a user `404` `USR-1003`. The response adds `current`, the unit the caller's token names, or the user's own unit when the token names none; it is returned whatever the scope or page. `scope` takes one value, `siblings`: the listed units that share `current`'s parent, `current` among them while the user can access it, the parent itself not listed, and the other listed top-level units when `current` is top-level. Any other `scope` is refused with `400` `USR-1036`. The SDK organization unit switchers read this route; the switch itself belongs to the OU-bounded sign-in and org switch specification.

### Moving and deleting a shared user

- **Moving.** A user's policies were issued against its unit and project. An update that changes either for a user holding any policy, the owner's or a reshare, is refused with `409` `USR-1038` until the policies are deleted. An update that names no project keeps the current one, and a SCIM replace keeps the user's unit, so neither moves a user by omission.
- **Deleting the user.** The delete removes the user's role assignments, direct and mandated, then its policies, with the reshares beneath them, then the user. Deleting the user revokes what was issued to it before the delete began and ends its sessions, through the entity delete. If the final delete fails, the user remains, unshared, and the delete can be retried.
- **Deleting a unit that issued a policy.** A unit that issued a policy for the user, as owner or as reshare issuer, cannot be deleted while the policy stands (`400` `OU-1006`).
- **Deleting a reached unit.** A unit the user is merely shared into does not block its delete. The listings skip it, and the policy that names it stays deletable; an edit succeeds once it stops naming the deleted unit, and one that still names it gets `400` `USR-1029`.

### Sharing in resource files

In the `declarative` and `composite` user store modes, a user resource file under `users/` may carry `sharingPolicies`. `user.store` ships as `composite`; when unset it follows `declarative_resources.enabled`.

```yaml
id: 3f2a9c1e-7b44-4d0a-9e61-2c5d8f0a1b23
type: employee
ouHandle: acme
attributes:
  username: alice
sharingPolicies:
  - id: 0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a10
    childUnits:
      mode: selected
      units:
        - ouId: 7b6a5c4d-3e2f-4a1b-8c9d-0e1f2a3b4c5d
          reach: unit
          overlayRules:
            roles:
              editable: false
              value: [0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a11]
  - id: 0195a2c0-7b41-7c66-8f03-9d1e6a2b4c57
    initiatingOuId: 7b6a5c4d-3e2f-4a1b-8c9d-0e1f2a3b4c5d
    childUnits:
      mode: all
```

- Policies load after the declared users, as the runtime, through the same checks as an API write. A policy must carry its own `id` (`SHR-1019`), which no stored policy or other declaration may hold (`SHR-1020`); a resource and unit a stored policy already governs cannot also be declared (`SHR-1023`). The owner's policy omits `initiatingOuId`; a reshare names its unit and comes after the policy that reaches it.
- Decoding is strict: a key the format does not declare is refused at any level of a policy, naming the line, so a misspelled `excludedOuIds` cannot read as no exclusion. Units are named by ID; only the user's own unit may be given by handle.
- A file may state `allUnits` and `otherTreeRoots` with `mode: all`.
- The roles a declared policy mandates are applied once the role service is wired, as the runtime, so the grant check does not apply; the role checks do.
- A refusal anywhere stops startup, because a silent skip would leave a user unshared with no indication why.
- Declared policies are held in memory and never written to the database: the file is their source of truth. They read back with `isReadOnly: true`, and the API refuses to edit or delete them (`USR-1033`).
- The bootstrap seeds no user sharing policy.

Where a user's sharing is managed depends on the store mode:

| Store mode | Owner's policy | Reshares |
|---|---|---|
| `declarative` | The resource file only. Every API write is refused with `USR-1025` | The resource file only |
| `composite`, declared user | The resource file only. An API create is refused with `USR-1025` | Through the API, by a unit the declared policy reaches, or in the file |
| `composite` or `mutable`, user created through the API or an import | Through the API or an import | Through the API or an import |
| `composite` or `mutable`, Data Plane, user a Control Plane deployed | Refused through the API with `USR-1044`; only a Control Plane deploy changes it | Through the API |

### Export and import

**Export.** `POST /export`, which needs the root permission, writes a user's policies into its document under `sharingPolicies`: every policy, reshares included, each before the policies that stand on it, with its `id` and `version`. The owner's policy is written without `initiatingOuId`, so it is given to whichever unit owns the user where the document lands. The terms written are the stored, narrowed ones, so replaying an unchanged export rewrites nothing. A failure to read the policies fails that user's export rather than writing it without them. Users declared in files are not exported.

**Import.** `POST /import`, which needs the root permission or the management API key, writes the user and then replays its policies through the framework's [replay](../resource-sharing/spec.md#import-replay-and-removal): matched by initiating unit, created at version 1 with the ID kept unless another resource's policy holds it, skipped when unchanged or declared, and otherwise edited under the API's edit rules. Each replay applies a user's policies in one transaction, as a whole or not at all, wrapped in the unshare revocation. A refusal fails the item; on update, the user's own changes stay.

Shares that mandate roles are replayed after the document's roles and groups are written, so a user and the roles its share mandates round-trip in one document. On create, such a share is first replayed without its roles and then in full; on update, the user's whole replay waits. A refusal reports the framework's own code (`SHR-...`), or `USR-1039`, `USR-1040`, `ROL-1035`, `ROL-1038` or `SAZ-4030`. Each item outcome lists `removedSharing`: the policies the import removed, each with `policyId`, `initiatingOuId` and `reshare`.

Two request-level fields serve a Control Plane publishing to a Data Plane:

- `sharingRemovals` lists the policies the content no longer carries, as `{resourceType, id, initiatingOuId}`, the owner's written without `initiatingOuId`. A removal runs after its resource is written, and only for a resource the same request wrote successfully, except for a flow or a resource server the request updates: its removals run before the write and stay when the write then fails, listed in that failed item's `removedSharing`. A unit the document still names keeps its policy, and a declared policy is skipped. A policy the content leaves out is never removed otherwise. The response says `sharingRemovalsAccepted: true` when the field carried at least one entry.
- `options.forceSharingEdits` applies an edit that the API refuses for its shape, by rewriting the policy: a blanket section changing kind (`SHR-1024`), a blanket section dropped or widened (`SHR-1014`), and the frontier check (`SHR-1017`). Every other check still runs. A reshare whose initiating unit keeps the user but is no longer a frontier unit stays (see [Known limitations](#known-limitations)).

### Control Plane publication

A Control Plane serves the user sharing policies API across the deployment, with `system:user:sharing:manage` for writes and `system:user:sharing:view` for reads. It issues no tokens and runs no revocation flows, so a change made there revokes nothing on the Control Plane itself.

When a configuration version is applied to a Data Plane, each user document carries its policies from the Control Plane's export. For a resource sent again, the Control Plane compares the initiating units of the policies in its own record of what that Data Plane holds with those it now sends; each initiating unit that disappeared becomes a `sharingRemovals` entry. A resource whose policies cannot be read, in that record or in the document sent, sends none, with a warning. Dropped policies count toward the gateway's removal confirmation threshold, past which an apply is refused with `GTW-1030` until confirmed. This covers users, applications, roles, flows, connections and resource servers; agents declare their policies in their own files on each deployment. The request is sent to `POST /import/managed` with the management API key and `forceSharingEdits` on, falling back to `POST /import` with the same body when the managed route is absent. On a Data Plane, `/import/managed` accepts the management API key alone (`403` `IMP-1008` otherwise) and marks what it writes as deployed.

A Data Plane that does not answer `sharingRemovalsAccepted: true` is taken to be older and to have ignored the removals: the Control Plane marks those resources failed with `GTW-1043`, so they are offered again rather than recorded as applied with the dropped policy still in force. The Data Plane runs the removals and forced edits inside the unshare revocation, so a change made on the Control Plane revokes on each Data Plane when that Data Plane applies it.

### Unshare revocation

When a sharing change takes the user from a unit, the tokens issued to the user in that unit that state the unit are revoked. The framework runs the change through `revokeAround` on four entry points: `UpdatePolicy`, `DeletePolicy`, `ReplacePoliciesForResource` (import replay) and `RemovePolicies` (import removals). A create and a share applied by the Sharing executor only add reach, so they take the user from no unit and run no flow. Deleting the user revokes through the entity delete, not through this path.

1. **Dry run.** The change runs in a config database transaction that is rolled back, collecting each unit the user loses, directly or through a reshare the cleanup removes, and each mandate the change drops. A change that loses nothing and drops nothing is kept from this run and is done.
2. **Plan.** The units that saw the user before the change are planned; a unit that loses the user without having seen it needs nothing revoked.
3. **Pre flows.** `system-entity-unshare-pre` runs once for all planned units, with `targetEntityId` and `targetOuIds`. It writes one `subject.ou` criterion per unit, a SHA-256 digest of the user ID and the unit, with a cutoff of now and the reason `resource_unshared`; each criterion lives as long as a refresh token (`oauth.refresh_token.validity_period`) plus `jwt.leeway`. Then `system-mandated-role-removal-pre` runs once for each dropped mandate whose role the user no longer holds in that unit, through a direct assignment or another policy's mandate, and writes `entity.scope.ou` criteria for the role's permissions (`entity.scope.subtree.ou` on a hierarchical resource server, as the Hierarchical permissions specification describes). A role held there through a group does not keep it.
4. **Committed run.** The change runs again. A unit lost, or a mandate dropped, that the dry run did not find means the sharing changed under the revocation, and the change is refused with `409` `USR-1032` (`SHR-1032` from an import).
5. **Post flow.** `system-revocation-post` runs for each pre flow and moves each criterion's cutoff to the moment after the commit, so a matching token issued while the change was being written is revoked too.

**Matching.** A token matches a `subject.ou` criterion when its subject is the user's ID and it states the unit: the access token's `ouId` claim, or, on a refresh token, the unit of the access token it was issued with. An `entity.scope.ou` criterion matches the same way, on a token that also carries the role's permission. When `oauth.token_revocation.enabled` is on, the token validator checks the criteria at introspection, userinfo, refresh and token exchange, and the authorization code, device code and CIBA grants check them at redemption against the grant's recorded unit: a `subject.ou` match answers `invalid_grant`, and a dropped mandate's criteria leave the role's permissions out of the tokens issued, with `invalid_grant` only when no scope is left; when `server.security.token_revocation.enabled` is on, the API gate checks a snapshot of the criteria refreshed every `server.security.token_revocation.sync_interval_seconds` (60). A token issued in the owning unit, or in a unit that keeps the user, stays valid unless it matches a criterion written there for a dropped mandate.

**Failure.** A pre flow that fails, or a change refused after the pre flows ran, leaves the policy as it was; what the pre flows revoked stays revoked, and the user signs in again in those units. A change whose criteria exceed `oauth.revocation.criteria.max_entries_per_change` (default 10000), counted per pre flow, one per unit lost for `system-entity-unshare-pre` and at most one per permission and audience of the dropped role for `system-mandated-role-removal-pre`, is refused and the policy kept; the API answers `400` `USR-1029` with the entry limit's description, and an import `RVS-1001`. A post flow that fails makes the request return an error although the change is saved; the other post flows still run. Its criteria keep the pre-flow cutoff, so a token issued between the pre flows and the commit stays valid until it expires: one issued in a lost unit, or, for a dropped mandate, one issued in that unit that carries the role's permissions. Sharing the user into that unit again and then removing it, or mandating the role there again and then dropping it, revokes such a token, because the new criterion's later cutoff replaces the old one.

### Audit events

Each create, edit and delete that reaches the user service publishes one event on the audit bus after the change commits or is refused:

| Event | Action |
|---|---|
| `user.sharing_policy.create` | `create` |
| `user.sharing_policy.update` | `update` |
| `user.sharing_policy.delete` | `delete` |

The target is `{type: user_sharing_policy, id: <policyId>}`: on a create, the new policy's ID on success and empty otherwise; on an edit or a delete, the ID the caller asked for. The subject is `{type: user, id: <userId>}`, named when the outcome is not `failed`. The outcome is `succeeded`, `denied` with the reason `forbidden` for an authorization refusal, or `failed` with the refusal code as the reason (`usr_1032`). The actor, any on-behalf-of party and the client come from the request. The event carries no sections, units or roles.

No event is published for a request the handler refuses before the service runs (`USR-1001`, `USR-1037`), for a delete of a policy the user does not hold (`204`), or for reads. Publication is best effort (`TryPublish`): an event the bus cannot take is logged and the request is unaffected. `audit.enabled` ships `true`. An import publishes one `configuration.import` event for the whole request; the policies it removed are in the response's `removedSharing`, not in the event.

### The Sharing executor

`SharingExecutor` is a utility executor with two modes. Its properties are `resourceType` and `targetOuId` (required), `resourceId` (required in `share` mode) and `owningOuId` (read only in `validate` mode), each resolved from the flow's runtime data; a property the mode reads whose placeholder does not resolve fails the node with an error. Only a resource type whose declaration resolves owners and authorizes a share into a child unit can be shared this way, which is users alone; any other type is refused with `SHR-1031`.

| Mode | Flow types | What it does |
|---|---|---|
| `validate` | `INVITATION` | Authorizes the share as the inviter and records it; specified in the Invitation flow specification |
| `share` | `INVITATION`, `AUTHENTICATION`, `REGISTRATION` | Shares the resource into a direct child of its owner, on the owner's authority |

Saving a flow that uses a mode in a flow type it does not run in is refused with `400` `FLM-1023`, and the executor refuses to run it there as well.

`share` calls `ShareIntoChildOU`:

1. The target must be a direct child of the user's owner; otherwise the node fails with `SHR-1030`, or with `OU-1003` when the target does not exist.
2. When the target already sees the user, nothing changes.
3. Otherwise the target is added to the owner's policy under `childUnits` with `mode: selected` and reach `unit`, or a new owner policy naming it is created.
4. When the owner's policy reaches its child units as a whole (`childUnits` with `mode: all`, or `allUnits`) and still leaves the target out, the target was excluded on purpose, and the node fails with `SHR-1029`.
5. A concurrent edit of the owner's policy is retried once.

In an invitation flow, `share` applies only the resource type and target unit that `validate` recorded in the same flow, and fails with `FET-1137` otherwise, as the Invitation flow specification describes. A share from a flow mandates no roles, takes the user from no unit and so revokes nothing, and publishes no `user.sharing_policy.*` event. A refusal fails the node with the framework's code, or `FET-1132` when the refusal carries none. The "Organization Sign-up with Shared Account" template (#6647) uses `share` to place the account it creates into the organization unit it creates; the template belongs to the OU-bounded sign-in and org switch specification.

### Data model

The feature adds one column to an existing table in the `config` database, and reuses the framework's tables for policies.

```sql
-- config database, PostgreSQL (SQLite differs only in its timestamp types)
CREATE TABLE "ROLE_ASSIGNMENT" (
    DEPLOYMENT_ID       VARCHAR(255) NOT NULL,
    ROLE_ID             VARCHAR(36) NOT NULL,
    ASSIGNMENT_OU_ID    VARCHAR(36) NOT NULL,
    ASSIGNEE_TYPE       VARCHAR(6)  NOT NULL CHECK (ASSIGNEE_TYPE IN ('entity', 'group')),
    ASSIGNEE_ID         VARCHAR(36) NOT NULL,
    SHARING_POLICY_ID   VARCHAR(36) NOT NULL DEFAULT '',
    CREATED_AT          TIMESTAMPTZ DEFAULT NOW(),
    UPDATED_AT          TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (ROLE_ID, DEPLOYMENT_ID, ASSIGNMENT_OU_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, SHARING_POLICY_ID)
);

CREATE INDEX idx_role_assignment_sharing_policy ON "ROLE_ASSIGNMENT" (DEPLOYMENT_ID, SHARING_POLICY_ID);
```

`SHARING_POLICY_ID` is the policy that mandates the row, or `''` for a direct assignment; a primary key column cannot be null in PostgreSQL. The index serves removing a policy's rows. No foreign key joins the column to the policy tables, because a declared policy has no database row; the startup reconcile removes rows whose policy is gone.

**Upgrade.** ThunderID has no migration framework. A PostgreSQL deployment adds the column as `VARCHAR(36) NOT NULL DEFAULT ''`, replaces the primary key with the one above and adds the index. A SQLite deployment recreates `ROLE_ASSIGNMENT` from `sqlite.sql` and copies its rows across with `SHARING_POLICY_ID = ''`. Every assignment written before the feature reads back as direct.

Reused without change: the framework's `RESOURCE_SHARING_POLICY`, `RESOURCE_SHARING_POLICY_UNIT`, `RESOURCE_SHARING_POLICY_OVERLAY_RULE` and `RESOURCE_OVERLAY_VALUE` (config database), and `REVOCATION_CRITERIA` (runtime persistent database), whose criterion type is a free column. The user's own record is unchanged. Declared policies are held in memory.

### API

| Specification | Change |
|---|---|
| `api/user.yaml` | The sharing policy and overlay rule routes; `GET /users/{id}/ous`; `GET /users/me/ous`; `ouId` on `GET /users/{id}`; the `ouId` filter and `isOwnedByOU` on user reads; `USR-1029` to `USR-1040`, `USR-1044`, `USR-1045`; `ROL-1035` and `ROL-1038` on sharing policy writes |
| `api/role.yaml` | `isReadOnly` on role assignments; `ROL-1036`, `ROL-1037`, `ROL-1039` |
| `api/import.yaml` | `sharingRemovals`, `options.forceSharingEdits`, `sharingRemovalsAccepted`, `removedSharing` |

| Method and path | Caller, Data Plane | Behaviour |
|---|---|---|
| `POST /users/{id}/sharing-policies` | `org:user:sharing:manage` in the initiating unit | Create a share or a reshare |
| `GET /users/{id}/sharing-policies` | `org:user:sharing:view` | List: all to a reader in the owning unit, the caller's own units' otherwise |
| `GET /users/{id}/sharing-policies/{policyId}` | `org:user:sharing:view` in the owning or the initiating unit | Get one policy |
| `PUT /users/{id}/sharing-policies/{policyId}` | `org:user:sharing:manage` in the initiating unit | Replace a policy at its version |
| `DELETE /users/{id}/sharing-policies/{policyId}` | `org:user:sharing:manage` in the initiating unit | Delete a policy and what stood on it |
| `GET /users/{id}/overlay-rules?ouId=` | `org:user:view` in the owning or the named unit | Terms the unit holds the user on |
| `GET /users/{id}?ouId=` | `org:user:view` in the named unit | The user as that unit sees it |
| `GET /users?filter=ouId eq "..."` | `org:user:view` in the named unit | Owned users, then shared ones |
| `GET /users/{id}/ous` | Root `system` | The units the user reaches |
| `GET /users/me/ous` | Any token whose subject is a user | The units the caller reaches, with `current` |

On a Control Plane, the sharing routes need the matching `system:user:sharing:*` permission across the deployment, and `GET /users/{id}/ous` the Control Plane's root `system`.

**Sample.** A share naming one child with a mandated role and another child with its subtree:

```json
{
  "childUnits": {
    "mode": "selected",
    "units": [
      {
        "ouId": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a20",
        "reach": "unit",
        "overlayRules": {
          "roles": { "editable": false, "value": ["0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a11"] }
        }
      },
      { "ouId": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a21", "reach": "subtree" }
    ]
  }
}
```

```json
{
  "id": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a10",
  "initiatingOuId": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a22",
  "stage": "share",
  "isReadOnly": false,
  "version": 1,
  "childUnits": {
    "mode": "selected",
    "units": [
      {
        "ouId": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a20",
        "reach": "unit",
        "overlayRules": {
          "roles": { "editable": false, "value": ["0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a11"] }
        }
      },
      { "ouId": "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a21", "reach": "subtree" }
    ]
  }
}
```

`GET /users/me/ous?scope=siblings`, for a user living in `customers` and signed in for `acme-ou-1`:

```json
{
  "current": "7b6a5c4d-3e2f-4a1b-8c9d-0e1f2a3b4c5d",
  "totalResults": 2,
  "startIndex": 1,
  "count": 2,
  "organizationUnits": [
    { "id": "7b6a5c4d-3e2f-4a1b-8c9d-0e1f2a3b4c5d", "handle": "acme-ou-1", "name": "Acme OU 1" },
    { "id": "9e8d7c6b-5a4f-4e3d-2c1b-0a9f8e7d6c5b", "handle": "acme-ou-2", "name": "Acme OU 2" }
  ],
  "links": []
}
```

**Errors.**

| Code | Status | When |
|---|---|---|
| `USR-1001` | 400 | A policy body field the schema does not declare, or `initiatingOuId` in an edit |
| `USR-1003` | 404 | No such user; on `?ouId=`, also a unit that does not see the user or does not exist |
| `USR-1011`, `USR-1012` | 400 | `limit` outside 1 to 100; a negative or overflowing `offset` |
| `USR-1018` | 401 | `GET /users/me/ous` with a token that has no subject |
| `USR-1020` | 400 | The `ouId` filter combined with another condition |
| `USR-1025` | 400 | A sharing write in the `declarative` store mode, or the owner's policy of a declared user |
| `USR-1029` | 400 | A policy the framework refuses, including the entry limit of the unshare revocation; a listing by a reader in the owning unit of more than 1000 policies |
| `USR-1030` | 404 | A policy ID the user does not hold, on get or edit |
| `USR-1031` | 409 | The initiating unit already holds a policy for the user |
| `USR-1032` | 409 | A stale or missing `version`, or the sharing changed during the revocation |
| `USR-1033` | 400 | Editing or deleting a declared policy |
| `USR-1034` | 404 | Overlay rules for a unit that does not exist or that no policy reaches |
| `USR-1035` | 400 | Overlay rules without `ouId` |
| `USR-1036` | 400 | `GET /users/me/ous` with a `scope` other than `siblings` |
| `USR-1037` | 400 | A create stating `allUnits` or `otherTreeRoots` with `mode: all` |
| `USR-1038` | 409 | Moving a user that holds a policy to another unit or project |
| `USR-1039` | 400 | A roles rule anywhere but a named child unit with reach `unit` |
| `USR-1040` | 400 | A roles rule with no roles, or with `excludedValues` |
| `USR-1044` | 400 | The owner's policy of a user a Control Plane deployed, on a Data Plane |
| `USR-1045` | 403 | A write to a user from a unit it is shared into |
| `ROL-1035` | 400 | A mandated role neither owned by nor shared with the receiving unit |
| `ROL-1036` | 400 | Removing an assignment held only through a mandate |
| `ROL-1037` | 409 | Unsharing a role from a unit where a share mandates it |
| `ROL-1038` | 400 | Mandating a role when roles load only from resource files |
| `ROL-1039` | 409 | Deleting a role a share mandates |
| `SSE-4030` | 403 | A caller without the user permission the route needs in the unit it checks |
| `SAZ-4030` | 403 | Mandating a role that grants a permission the caller does not hold |
| `IMP-1008` | 403 | `POST /import/managed` without the management API key |
| `GTW-1043` | N/A | A Control Plane's outcome for a resource whose removals the Data Plane did not acknowledge |

### UI

The Console labels a user's sharing **Affiliations**, the same editor that applications show as Organization Access. It edits the owner's policy through the API above; reshares are neither shown nor edited there.

**Affiliations tab.** The user edit page has an Affiliations tab, after Agents and before Advanced. Changes are held on the page and saved with the user's other changes through the page's Save bar: the user update first, then the affiliation save, so a refused affiliation save leaves the attribute changes saved. Reset discards both drafts.

![Alice's Affiliations tab: Customer A with two mandated roles, Customer B, and Partner from another tree](assets/user-affiliations-tab.png)

The **Grant access** dialog lists only the owner's direct children, and a picked unit's reach defaults to "Include all OUs below". The mandated roles picker shows only under a unit set to "Only this OU", for users only. It offers the roles the owner owns whose own sharing policy reaches that unit, since a mandated role must be one the issuer sees and the receiving unit can use; when none qualifies it reads "No roles of yours are shared with this organization unit." Reading those roles and their sharing policies takes `system:role:view` and `system:role:sharing:view` on a Control Plane, and `org` on a Data Plane. Switching a unit to "Include all OUs below" drops its roles.

**Every organization unit.** A policy that holds `allUnits`, from a resource file or an import, shows only that option; an imported one has its exceptions editable, while a declared one is read-only. Change scope deletes the policy and starts again from all child units of the owner; once saved, the option cannot be chosen again in the Console.

![The Affiliations tab for a policy that holds Every organization unit, with Trial customers excepted and Change scope](assets/user-affiliations-every-unit.png)

**Saving.** The save sends the fewest requests: none when nothing changed or nothing is granted and no policy exists; `POST` when no policy exists; `PUT` with the version the edit started from when each section keeps its kind or moves between None and Selected; `DELETE` when nothing is granted anymore; and `DELETE` then `POST` when a blanket section appears, disappears or changes kind, which the API refuses as an edit. Either `DELETE` also removes the reshares that stood on the saved policy and the roles they mandated, as any delete does, and the Console shows no reshares, so a unit that still reaches the user issues its reshare again through the API. A switch that clears granted units, trees, exceptions or roles asks first, and when saving would replace or delete the saved policy that dialog says that tokens are revoked; a switch that clears nothing, such as leaving **All child organization units** with no exceptions, asks nothing:

![The confirmation before keeping a user in Acme only, listing what it clears and the tokens revoked on save](assets/user-affiliations-keep-only-confirm.png)

The other variants are "Change the scope?" (leaving Every organization unit, confirmed with "Delete policy and change scope") and "Switch to {choice}?" (confirmed with "Switch and clear"); when saving replaces the policy, the warning reads "Saving this replaces the sharing policy, so the tokens issued for Alice in every organization unit it reached are revoked, including the ones this choice reaches again."

**Visibility and read-only.** The tab shows only when the capabilities report `user` `sharing:view`, which also needs organization units to be readable. It is read-only, with nothing on it to save, for a user the caller's unit does not own, a declared or deployed user, and a caller without `sharing:manage` on users. A caller without `sharing:manage` who may update the user can still save the other tabs, and a caller with `sharing:manage` who may not update the user can save this tab alone. Choices stay visible and the controls that change them are hidden or disabled. A declared or deployed user also shows the page banner "This resource is read-only and cannot be modified."

**Errors.** A refused save shows the API's error, mapped to Console text for `USR-1025`, `USR-1029` to `USR-1034`, `USR-1037`, `USR-1039`, `USR-1040`, `ROL-1035`, `ROL-1038` and `SAZ-4030`, as well as any code the Console's user or common error text covers, such as `USR-1003` and `SSE-4030`; any other code shows a generic message.

**Mandated assignments.** The role edit page's Assignments table shows a mandated assignment with an eye icon whose tooltip reads "Read only", in place of the remove action, and a direct and a mandated assignment of the same user as two rows. The user's Roles tab marks a role the user holds only through a mandate the same way.

![The Support agent role's Assignments table: Alice's mandated assignment with the read-only eye, her direct one and Bob's with the remove action](assets/role-assignments-mandated.png)

### Configuration

The feature adds no key. These existing settings govern it:

| Key | Default | Level | Effect |
|---|---|---|---|
| `user.store` | `composite` (when unset, follows `declarative_resources.enabled`) | Deployment | Whether user files, and so `sharingPolicies` in them, load, and whether the API may write sharing |
| `resource_sharing.allow_child_ou_cross_tree_sharing` | `false` | Deployment | Lets an owner below a root reach outside its tree, through `allUnits` or `otherTreeRoots` (the framework's [Configuration](../resource-sharing/spec.md#configuration)) |
| `oauth.token_revocation.enabled` | `true` | Deployment | Enforcement of the unshare criteria at the authorization server |
| `server.security.token_revocation.enabled` | `true` | Deployment | Enforcement of the criteria at the API gate |
| `server.security.token_revocation.sync_interval_seconds` | `60` | Deployment | How often the gate refreshes its snapshot of the criteria |
| `oauth.revocation.criteria.max_entries_per_change` | `10000` | Deployment | Most criteria one pre flow may write; a larger unshare or mandate drop is refused |
| `audit.enabled` | `true` | Deployment | Whether the sharing audit events reach the audit sink |
| `ouId` in an application's access token attributes | Not listed | Application | Whether a token states its unit, which the unshare and mandate drop revocation needs |

## Requirements

### R1. The owner shares a user into other organization units

**Requirement:** As an administrator of the organization unit that owns a user, I want to make the same user available in child units and in other organizations' root units, so that one identity works across them without a second account.

**Acceptance criteria:**

- **AC1.1:** Given a user owned by P and a caller holding `org:user:sharing:manage` in P, when it creates a policy naming P's direct child C with reach `unit`, then it gets `201` with `stage: share` and `version: 1`, and a caller holding `org:user:view` in C gets the user from `GET /users/{id}?ouId=C` with `isOwnedByOU: false`.
- **AC1.2:** Given the same caller, when the policy's `childUnits` names a unit that is not a direct child of P, then it gets `400` `USR-1029` and nothing is stored.
- **AC1.3:** Given P already holds a policy for the user, when the caller creates another for P, then it gets `409` `USR-1031`.
- **AC1.4:** Given a create body stating `allUnits`, or `otherTreeRoots` with `mode: all`, when it is posted, then it gets `400` `USR-1037` and no audit event is published.
- **AC1.5:** Given a body with a misspelled field such as `excludedOuId`, or an edit body carrying `initiatingOuId`, when it is sent, then it gets `400` `USR-1001`.
- **AC1.6:** Given a caller holding `org:user:sharing:manage` only in a unit other than P, a caller holding `org:user:update` but no sharing permission in P, or a token for the user itself that holds no user permission, when it creates the owner's policy, then it gets `403` and nothing is stored.
- **AC1.7:** Given a policy at version 2, when an otherwise valid edit carries `version: 1` or none, then it gets `409` `USR-1032` and the policy is unchanged.
- **AC1.8:** Given a policy naming C1 and C2, when an edit names C1 only, then C2 no longer sees the user and the reshares C2 issued are removed.
- **AC1.9:** Given a policy with `childUnits` in `mode: selected`, when an edit sets `mode: all`, then it gets `400` `USR-1029` and the policy is unchanged.
- **AC1.10:** Given a policy ID that belongs to another user, when it is read or edited under this user, then it gets `404` `USR-1030`; when it is deleted, then it gets `204` and nothing is removed.
- **AC1.11:** Given an owner below a root and `resource_sharing.allow_child_ou_cross_tree_sharing` off, when its policy names another tree's root, then it gets `400` `USR-1029`; given a root owner, then the named root sees the user and the units beneath it do not.

### R2. A unit the share stopped at passes the user one level on

**Requirement:** As an administrator of a unit a share stopped at, I want to share the user with my own child units, one level at a time, without reaching sideways, upward or into another tree.

**Acceptance criteria:**

- **AC2.1:** Given P's policy naming C with reach `unit`, when C's administrator creates a policy with `initiatingOuId: C` naming C's child D, then it gets `201` with `stage: reshare` and `parentPolicyId` set to P's policy, and D sees the user.
- **AC2.2:** Given P's policy naming C with reach `subtree`, or reaching C through `childUnits` in `mode: all`, when C creates a reshare, then it gets `400` `USR-1029`.
- **AC2.3:** Given C may reshare, when its policy states `otherTreeRoots` or `allUnits`, or names a unit that is not C's direct child, then it gets `400` `USR-1029`, except that a create stating `allUnits`, or `otherTreeRoots` with `mode: all`, gets `400` `USR-1037` (AC1.4).
- **AC2.4:** Given C's reshare reaching D, when P's policy stops naming C, then C's reshare is removed in the same transaction and D no longer sees the user.
- **AC2.5:** Given a caller holding `org:user:sharing:view` in C but not in P, when it lists the user's policies, then only the policies C issued are returned; given a caller holding it in P, then every policy is returned.
- **AC2.6:** Given C holds a mandate of role R1, when its reshare mandates R2 in D, then it gets `400` `USR-1029`.

### R3. A share mandates roles in a child unit it names

**Requirement:** As an administrator sharing a user, I want to give the user roles in a child unit at the time of the share, which that unit cannot remove, so that the delegation carries the access it is for.

**Acceptance criteria:**

- **AC3.1:** Given role R owned by or shared with C and visible to P, and a caller allowed to grant R, when P's policy names C with reach `unit` and `overlayRules.roles` `{"editable": false, "value": ["R"]}`, then a `ROLE_ASSIGNMENT` row for the user in C is stored with `SHARING_POLICY_ID` set to the policy's ID, and `GET /roles/R/assignments` returns it with `isReadOnly: true`.
- **AC3.2:** Given a roles rule on `childUnits` in `mode: all`, on `allUnits`, on `otherTreeRoots`, or on a unit with reach `subtree`, when the policy is written, then it gets `400` `USR-1039`, except that a create stating `allUnits`, or `otherTreeRoots` with `mode: all`, gets `400` `USR-1037` (AC1.4).
- **AC3.3:** Given a roles rule with an empty `value` or with `excludedValues`, when it is written, then it gets `400` `USR-1040`; given one with `editable: true`, then `400` `USR-1029`.
- **AC3.4:** Given a role P sees that is neither owned by nor shared with C, when a policy mandates it in C, then it gets `400` `ROL-1035`, and neither the policy nor any row is written.
- **AC3.5:** Given a caller that lacks a permission role R grants and is not a root administrator, when its policy mandates R, then it gets `403` `SAZ-4030` and nothing is written.
- **AC3.6:** Given the user holds R in C only through a mandate, when C's administrator removes the assignment, then the role API answers `400` `ROL-1036`, the MCP `update_role_assignments` tool refuses it, and the row stays; given a direct assignment of R alongside, then the direct one is removed and the mandated one stays.
- **AC3.7:** Given a share mandates R in C, when R's owner unshares R from C, then it gets `409` `ROL-1037`; when R is deleted, then it gets `409` `ROL-1039`.
- **AC3.8:** Given a policy mandating R in C, when an edit drops R from the rule, or C from the policy, or the policy is deleted, then the mandated row is deleted.
- **AC3.9:** Given roles that load only from resource files, when a policy mandates a role, then it gets `400` `ROL-1038`.
- **AC3.10:** Given a role whose sharing rule makes its assignments in C not editable, when a policy mandates it in C, then the row is written.
- **AC3.11:** Given a mandated row whose policy no longer exists, when the server starts, then the row is deleted and a warning names the policy, the role and the unit.

### R4. A unit reads and builds on a shared user, and cannot change it

**Requirement:** As an administrator of a unit a user is shared into, I want to read the user, list it with my own users and give it my own groups and roles, while the identity stays the owner's.

**Acceptance criteria:**

- **AC4.1:** Given a user shared into C, when a caller who may read users in C sends `GET /users/{id}?ouId=C`, then it gets `200` with `ouId: C` and `isOwnedByOU: false`.
- **AC4.2:** Given a caller who may read users in E, when it reads with `?ouId=E` a user that E does not see or a user that does not exist, then each answers `404` `USR-1003`; given a root administrator naming a unit that does not exist, then it answers `404` `USR-1003` too.
- **AC4.3:** Given a caller confined to C and a user owned by P and shared into C, when it sends `GET /users/{id}`, then it gets the user under C with `isOwnedByOU: false`.
- **AC4.4:** Given C owns two users and is shared one, when a caller lists `GET /users?filter=ouId eq "C"`, then the two owned users come first, the shared one follows with `isOwnedByOU: false`, and `totalResults` is 3; when the filter adds another condition, then it gets `400` `USR-1020`.
- **AC4.5:** Given a user shared into C, when C's administrator updates its attributes, updates its credentials or deletes it through the user API, then each gets `403` `USR-1045`; through SCIM or the MCP `update_user` tool, then the write is refused; and the user is unchanged.
- **AC4.6:** Given a user shared into C, when C's administrator adds it to a group of C or assigns it a role in C, then it succeeds; given a unit E that does not see the user, then the group answers `400` `GRP-1019` and the role assignment `400` `ROL-1030`.
- **AC4.7:** Given a share mandating R in C, when `GET /users/{id}/overlay-rules?ouId=C` is sent, then `rules.roles` carries `value: ["R"]`; given a unit no policy reaches, then `404` `USR-1034`; without `ouId`, then `400` `USR-1035`.

### R5. A user's organization units can be listed

**Requirement:** As a root administrator I want to see every unit a user can reach, and as a signed-in user I want to see the units I can switch to.

**Acceptance criteria:**

- **AC5.1:** Given a user owned by P and shared into C and D, when a root administrator sends `GET /users/{id}/ous`, then P is listed first and C and D follow in ID order.
- **AC5.2:** Given a caller holding `org:user:view` but not root `system`, when it sends `GET /users/{id}/ous`, then it gets `403`.
- **AC5.3:** Given a user shared into C and a token naming C, when it sends `GET /users/me/ous`, then `current` is C and the list holds P and every unit the user reaches.
- **AC5.4:** Given `scope=siblings`, when the list is read, then it holds `current` and the listed units with the same parent, and not the parent.
- **AC5.5:** Given `scope=children`, when the list is read, then it gets `400` `USR-1036`.
- **AC5.6:** Given the user was unshared from C, when either list is read next, then C is absent; given C was deleted, then C is absent.

### R6. A shared user stays where its policies were issued

**Requirement:** The policies of a user keep standing on the unit and project they were issued against, and go with the user when it is deleted.

**Acceptance criteria:**

- **AC6.1:** Given a user created through the API or an import, holding any policy, and a caller who may update users in both units, when an update changes its `ouId` or `projectId`, then it gets `409` `USR-1038` and the user is unchanged.
- **AC6.2:** Given a user with a policy, a reshare and a mandated row, when the user is deleted, then its policies, reshares and role assignments are gone.
- **AC6.3:** Given C issued a reshare of the user and nothing else, such as a child unit, blocks C's delete, when C is deleted, then it gets `400` `OU-1006` until the reshare is removed.

### R7. Sharing travels through files, export, import and the Control Plane

**Requirement:** As an operator I want user shares to be declared in resource files, carried by export and import, and published from a Control Plane, with the same rules as the API.

**Acceptance criteria:**

- **AC7.1:** Given a user file declaring a policy with an `id`, when the server starts in `composite` mode, then the policy reads back with `isReadOnly: true`, and an edit or delete through the API gets `400` `USR-1033`.
- **AC7.2:** Given a declared user in `composite` mode, when the owner's policy is created through the API, then it gets `400` `USR-1025`; when a unit the declared policy names with reach `unit` creates a reshare, then it gets `201`.
- **AC7.3:** Given `user.store: declarative`, when any sharing policy is created, edited or deleted through the API, then it gets `400` `USR-1025`.
- **AC7.4:** Given a user file whose policy has a misspelled key or no `id`, when the server starts, then startup fails with an error naming the problem.
- **AC7.5:** Given a user exported with a share and a reshare, when the document is imported into a deployment without the user, then the user, the share and the reshare are created, and exporting again yields the same policies, except that each `version` starts again at 1.
- **AC7.6:** Given an import that creates a user and carries a policy the framework refuses, when it runs, then the item fails with the refusal's code.
- **AC7.7:** Given a document with a user, a role and a share mandating that role, when it is imported, then the share and its mandated row are written.
- **AC7.8:** Given a policy changing from `mode: selected` to `mode: all`, when it is imported without `forceSharingEdits`, then the item fails with `SHR-1024`; with `forceSharingEdits`, then the policy is rewritten with `mode: all`.
- **AC7.9:** Given a Control Plane removes a reshare and publishes a version, when a Data Plane applies it, then the reshare is removed there and reported in `removedSharing`; given a Data Plane that does not answer `sharingRemovalsAccepted: true`, then the Control Plane records the resource as failed with `GTW-1043`.
- **AC7.10:** Given a user a Control Plane deployed, when a Data Plane administrator edits its owner's policy, then it gets `400` `USR-1044`; when a reached unit creates a reshare, then it gets `201`.

### R8. Taking a user away from a unit revokes its tokens there

**Requirement:** When a sharing change takes a user from a unit, the tokens issued to the user in that unit that state it stop working while token revocation is on, as it ships, except one issued while the change was being written when the post flow fails. Tokens issued elsewhere keep working, except, in a unit where the change drops a mandate, those carrying the role's permissions (AC8.4).

**Acceptance criteria:**

- **AC8.1:** Given both token revocation settings on, as they ship, a user shared into C and D, and access tokens issued to it in C and in D that state their unit, when an edit stops naming C, then the token from C is refused at introspection and at the API gate within the sync interval, and the token from D stays valid.
- **AC8.2:** Given the same user and tokens, when the policy is deleted through the API or removed by an import, then the tokens issued in C and in D are refused, and a token issued in the owning unit stays valid.
- **AC8.3:** Given an edit that only adds a unit, when it is saved, then no revocation flow runs and no criterion is written.
- **AC8.4:** Given a share that stops mandating R in C while the user stays shared there, when the edit is saved, then tokens issued to the user in C that state C and carry R's permissions are refused; given the user also holds R directly in C, then nothing is revoked.
- **AC8.5:** Given `oauth.token_revocation.enabled` is on, an application that lists `ouId` in its token attributes, and an authorization code issued through it to the user in C before an unshare from C, when the code is redeemed after, then the response is `invalid_grant`.
- **AC8.6:** Given the policy changes between the dry run and the committed run so that the change would take the user from a unit the dry run did not find, when the change commits, then it gets `409` `USR-1032` and the policy is unchanged.
- **AC8.7:** Given a sharing change made on a Control Plane, when it is saved, then nothing is revoked there; when a Data Plane applies the version, then tokens issued in the units the user lost that state their unit are refused there.

### R9. Sharing writes are audited

**Requirement:** As an auditor I want each create, change or delete of a user's sharing policy that reaches the user service recorded with who made it and how it ended. A request the handler refuses and a delete that matches no policy are not recorded, and publication is best effort.

**Acceptance criteria:**

- **AC9.1:** Given a successful create, when it commits, then a `user.sharing_policy.create` event is published with outcome `succeeded`, the new policy's ID as target and the user's ID as subject.
- **AC9.2:** Given a caller holding `org:user:sharing:manage` only in a unit other than the initiating unit, when it edits a policy, then a `user.sharing_policy.update` event is published with outcome `denied` and reason `forbidden`.
- **AC9.3:** Given a create refused with `USR-1037`, or a delete of a policy the user does not hold, when it is answered, then no event is published.
- **AC9.4:** Given an audit bus that refuses the event, when a create commits, then the response is still `201`.

### R10. A flow shares a user through the Sharing executor

**Requirement:** As a flow designer I want a flow to share the user it handles into a direct child of the user's owner, within what the owner's policy allows.

**Acceptance criteria:**

- **AC10.1:** Given a flow of type `AUTHENTICATION` or `REGISTRATION` with a `SharingExecutor` node in `validate` mode, when it is saved, then it gets `400` `FLM-1023`.
- **AC10.2:** Given a `REGISTRATION` flow whose `share` node names the user it provisioned and a direct child C of the user's owner, when the node runs, then the owner's policy names C with reach `unit`, created if the user had none.
- **AC10.3:** Given a target that is not a direct child of the user's owner, when the node runs, then it fails with `SHR-1030` and no policy changes.
- **AC10.4:** Given an owner's policy with `childUnits` in `mode: all` excluding C, when the node targets C, then it fails with `SHR-1029`.
- **AC10.5:** Given C already sees the user, when the node targets C, then it completes and the policy's version is unchanged.
- **AC10.6:** Given a node whose `resourceType` is `application`, when it runs, then it fails with `SHR-1031`.

### R11. The Console edits the owner's share

**Requirement:** As an administrator of the owning unit who holds the user sharing permissions, I want to see and change where a user is affiliated, and which roles its share mandates, from the user's page.

**Acceptance criteria:**

- **AC11.1:** Given a caller holding `org:user:view`, `org:usertype:view`, `org:user:sharing:view`, `org:user:sharing:manage` and `org:ou:view` in the owning unit, and a user with no policy, when it opens the user's Affiliations tab, picks a child unit and saves, then the Console sends `POST /users/{id}/sharing-policies` and shows "Affiliations updated."
- **AC11.2:** Given a saved policy naming child units, when the caller adds a unit and saves, then the Console sends `PUT` with the version the edit started from; when it changes child units from Selected to All, then it sends `DELETE` and then `POST`, after a confirmation that names the revoked tokens.
- **AC11.3:** Given a unit set to "Only this OU" and a caller who may read roles and their sharing policies, when the caller opens the Mandated roles picker, then it offers the owner's roles whose sharing reaches that unit, and the saved body carries them under that unit's `overlayRules.roles` with `editable: false`; given "Include all OUs below", then no picker is shown.
- **AC11.4:** Given a user the caller's unit does not own, a declared or deployed user, or a caller without `org:user:sharing:manage`, when the tab opens, then it is read-only; given a caller who holds `org:user:sharing:manage` but may not update the user, then the tab can be saved while the user's other fields stay read-only; given a caller without `org:user:sharing:view` or `org:ou:view`, then the tab is not shown.
- **AC11.5:** Given an imported policy holding `allUnits`, when the tab opens, then only "Every organization unit" is shown with its exceptions editable, and Change scope deletes the policy on save.
- **AC11.6:** Given a mandated assignment, when the role's Assignments table is shown, then the row has the "Read only" marker and no remove action; given a role the user holds only through a mandate, when the user's Roles tab is shown, then the same holds.

## Known limitations

| Limitation | Effect |
|---|---|
| A token that states no unit is not revoked on unshare or when a mandate is dropped | The `ouId` claim is emitted only when the application lists it in its token attributes; such a token stays valid until it expires. Making the claim mandatory is a follow-up under #6302 |
| A declared policy changes only with its file | The API refuses to change it and an import skips it. Editing the file and restarting takes the user from units without revocation, so tokens issued to the user there stay valid until they expire. A share that may need revoking is made through the API or an import. Reshares beneath a changed declaration keep the terms they were clamped to, and a declared unit widened from `unit` to `subtree` keeps its reshare, so the units beneath are covered twice ([#7294](https://github.com/thunder-id/thunderid/issues/7294)) |
| A forced import edit can leave a reshare | `forceSharingEdits` skips the frontier check, and the cleanup removes only reshares whose initiating unit lost the user. A reshare beneath a unit that keeps the user but is no longer a frontier unit stays, so the units beneath are covered twice and later owner edits are refused by the frontier check ([#7294](https://github.com/thunder-id/thunderid/issues/7294)) |
| The Console replaces a policy whose blanket section changes kind | It sends `DELETE` then `POST`, so the delete revokes in every unit the old policy reached, including the ones the new policy reaches again. If the `POST` fails, the user stays unshared until the save is retried |
| One pre flow writes at most `max_entries_per_change` criteria | A change taking the user from more units at once, or dropping a mandate of a role with more permission criteria, is refused; narrow in steps or raise the limit (#7078) |
| Reshares are not in the Console | Each unit manages its own reshare through the API |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-02 | Initial specification, as built in #5945, #5989, #6046, #6132, #6257, #6339, #6408, #6517, #6560, #6618, #6644, #6647 and #7087. |
| 0.2 | 2026-12-21 | User sharing policies have their own permissions, `org:user:sharing:view` and `org:user:sharing:manage` on a Data Plane and `system:user:sharing:view` and `system:user:sharing:manage` on a Control Plane, in place of the user's `view` and `update` (#6585). The Console shows the Affiliations tab only with `sharing:view`, and makes it editable only with `sharing:manage` (R11). |
| 0.3 | 2026-12-22 | AC11.4 no longer disables Save for a caller who only lacks `org:user:sharing:manage`, and states that the tab can be saved without the permission to update the user. The mandated roles picker names the role permissions it needs (AC11.3). |
