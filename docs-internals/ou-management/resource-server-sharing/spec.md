# Resource Server Sharing Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [Issue #5634: Control availability of resource servers, resources and actions per OU](https://github.com/thunder-id/thunderid/issues/5634), [Threat model (#7099)](https://github.com/thunder-id/thunderid/pull/7099), [Machine-to-Machine Access Across Organization Units](../m2m-access-across-ous/spec.md), [Role sharing](../role-sharing/spec.md), [Resource sharing](../../../docs/content/key-concepts/resource-sharing.mdx), [Token revocation](../../../docs/content/guides/protocols/oauth-oidc/token-revocation.mdx)

## Summary

A resource server belongs to one organization unit. Before this feature, any unit's roles could hold any resource server's permissions, and a token for any unit could carry them. A B2B provider could not limit which customer units use which APIs.

Resource server sharing makes the share the bound:

- `resource_server` is a resource type of the resource sharing framework. A sharing policy states which organization units the server reaches.
- A resource server is **available** in a unit that owns it or that one of its policies reaches. Its permissions are used only there: in role writes, in what a role confers where it is assigned, in tokens issued for a unit, in confined reads, and in what a delegated administrator counts as held.

Governing decision: a policy shares the **whole** resource server, every resource, sub-resource and action. Sharing part of a server is planned for a future specification.

## Architecture

| Component | Responsibility |
|---|---|
| Resource server sharing declaration | Registers `resource_server` with the sharing framework. Owner is the server's `ouId`. Declares one fixed `permissions` field. Refuses a `permissions` rule that names values (`OnPolicyWritten`). Removes the server's permissions from the roles of a unit that loses it (`OverlayCleaner`). |
| Sharing framework | Owns policies, sections, reshares and visibility. `IsSharedWith` answers reach for a caller that already read the owner. |
| Resource service | Sharing policy API. Answers availability (`IsResourceServerAvailableInOU`) and validates permissions in a unit (`ValidatePermissionsInOU`). Lists owned then shared servers and reads a shared one for a confined caller. |
| Role service | Validates a role's permissions in the role's unit. Drops unavailable servers' permissions when resolving an assignment unit. Reports whether a unit's roles use a server, for a move. Removes a server's permissions from the roles a unit owns when the unit loses the server (`OUDependencyReleaser`). |
| Effective permission resolver | Narrows what an administrator holds per assignment unit. Does not narrow what a grant confers. |
| Resource indicator helpers | Bound tokens issued for an accessing unit, through an unexported interface the server's own provider implements. The public `ResourceServerProvider` is unchanged. |
| Gateway | Sends a resource server's dropped policies from the control plane to the data plane. |

## Detailed design

### Sharing declaration

- Resource type `resource_server`, using the framework's section model. See [Resource sharing](../../../docs/content/key-concepts/resource-sharing.mdx).
- One field, `permissions`: a hierarchy of the server's permission strings, compared with the server's own delimiter, so `orders` covers `orders:read`.
- Default rule: `editable: false` with no value. A policy with no rule shares every permission, and the reached unit cannot choose its own.
- A `permissions` rule may only restate that default:
  - `value` or `excludedValues`: refused with `RES-1038` on every write path (API, resource files, imports, control plane deploy).
  - `editable: true` or `allowedValues`: refused by the framework (`SHR-1008`, `SHR-1011`), answered by the API as `RES-1029`.
- Overlay rules for a reached unit, the owner included: `permissions` is `editable: false` with a `value` listing every permission the server defines.
- A unit reached with `reach: unit`, or another tree's root, can reshare the whole server to its children.

### Availability

- Available in X when X owns the server or a policy reaches X.
- **Strict.** A server no policy names is available only in its owner.
- `IsResourceServerAvailableInOU` reads the server without the caller's authorization, checks the owner, then asks `IsSharedWith`. The server is read once.
- A request acting for a unit (`/ou/{ouId}/...` or a flow) memoizes each answer for the rest of the request.
- A missing server, a missing unit, or one the unit cannot see answers not available. A lookup failure is a server error, never "available".
- The bootstrap shares neither the System nor the Control Plane resource server. Both are available only in the default unit. An operator shares the System resource server with the units whose roles need its permissions, such as `org`.

### Role writes

- Create, permission update and move validate the role's permissions in the unit the role is in after the write (`ValidatePermissionsInOU`).
- A server that unit cannot use: `ROL-1047`. The resource service answers `RES-1034`, which the role service maps; it never reaches a client.
- Imported roles and control plane deploys are checked the same way.
- A declared role that breaks the rule loads with a warning naming the role, and those permissions confer nothing. Resource servers and their declared policies load before roles, so a policy the same deployment declares counts.

### What a role confers where it is assigned

- A role shared into a unit that cannot use one of its servers stays shared and assignable there.
- For an assignment in that unit, the server's permissions are dropped (`GetAuthorizedPermissionsByResourceServer`, `ExpandHeldDescendants`). Token issuance names the assignment unit, so tokens follow.
- Read in that unit (`GET /roles/{id}?ouId=`, a confined read, the MCP role tools), the role lists only the usable permissions.
- Sharing the server with that unit later makes every such assignment confer. The share is the approval; assignments are not reviewed again.
- A resolution that names no assignment unit counts every unit's assignments and is not narrowed. AuthZEN evaluation is one.

### Tokens for an organization unit

At `/ou/{ouId}/oauth2/token` and `/ou/{ouId}/oauth2/authorize`:

- A target resource server (`resource=` or the default) the unit cannot use answers `invalid_target`, the same as one that does not exist.
- Downscoping drops every scope of such a server.
- The bare endpoints act for no unit and are unchanged.

See [Machine-to-Machine Access Across Organization Units](../m2m-access-across-ous/spec.md) for the token endpoint.

### Listing and reading

- `GET /resource-servers?filter=ouId eq "<id>"`: servers the unit owns, then servers shared with it. A shared one carries the unit's `ouId`, `isOwnedByOU: false` and `isReadOnly: true`. Any other filter: `RES-1027`.
- A confined caller with no filter gets its unit's owned-then-shared list.
- A confined caller reads a shared server by ID, with its resources and actions, under its unit and read only. Its writes answer `403`.
- `rs:view` and `rs:list` left the inheritance policy: a confined caller no longer reads the servers of units above it.
- With `projectId`, only owned servers are listed.

### Delegated administration

- **What an administrator holds** is narrowed: for each unit its roles are assigned in, only the permissions of servers that unit can use (`GetUsablePermissions`). This can only narrow what it may grant.
- **What a grant confers** is not narrowed. Assigning a role, adding to a group and taking control of an entity compare against every permission held, wherever assigned (`GetAllPermissions`, `ResolveHeldByEntity`). AuthZEN counts every assignment, so a narrowed check would let an administrator hand out a permission AuthZEN grants.
- The MCP user and agent tools list the permissions usable in each assignment unit. `list_resource_servers` takes `ouId`.

### Narrowing and moving

- A sharing change that takes a server from a unit is never refused because the unit's roles use it. In the same transaction, the server's permissions are removed from the roles that unit owns: the resource server's `OverlayCleaner` asks the dependency registry (`ReleaseDependenciesInOU`), and the role service deletes them (`OUDependencyReleaser`).
- A control plane cannot see the roles of a data plane's units, so it removes nothing there. Each data plane cleans up its own roles when it applies the configuration version carrying the change.
- Only roles the unit owns are cleaned up. Roles shared into the unit keep the permissions, and the unit drops them at runtime, as [What a role confers where it is assigned](#what-a-role-confers-where-it-is-assigned) describes. Declared roles keep them too, and they confer nothing there. Tokens issued there for the server are revoked, as [Revoking tokens on unsharing](#revoking-tokens-on-unsharing) describes.
- Moving a server to another unit or project:
  1. Refused with `RES-1037` while it has sharing policies.
  2. Then refused with `RES-1039` while roles of its current unit hold its permissions.
- Deleting a server is not refused. It deletes its policies in the same transaction and removes its permissions from roles.
- Paths that skip the cleanup: a declared policy narrowed in its file is reseeded at startup. Roles of a unit it no longer reaches keep the permissions and confer none of them there.
- An import or deploy that drops a unit from the policy cleans up that unit's roles too. A role in the same import that still holds the permissions for that unit is refused with `ROL-1047`.

### Revoking tokens on unsharing

A sharing change that takes a server from a unit revokes every token issued there for it that carries a scope, whoever holds it: a user signed in there, an application acting for the unit through `/ou/{ouId}/oauth2/token`, or a holder of a role shared into the unit. Tokens issued in a unit that keeps the server, in the owner, and in the unit for another server stay valid.

- **What takes the server from a unit.** An edit that stops naming or excludes the unit, a policy delete, a reshare that goes with the policy above it, and an import that changes or removes the policy. The Console's Change scope deletes the policy and creates a new one, so it revokes in every unit the old policy reached, including the ones the new policy reaches again. A change that takes the server from no unit revokes nothing and runs no flow.
- **Criterion.** `audience.ou`, whose value is a digest of the server's identifier and the unit. It names no holder, so one entry covers every token issued in the unit for the server.
- **Flows.** The declaration implements `UnshareRevoker` with `EveryUnit`. The sharing service applies the change in a rolled-back transaction to find the units that lose the server, then runs `system-resource-server-unshare-pre` once for all of them: `AccessChangeValidator` in mode `resource_server_unshare` reads the identifier (`GetUnshareRevocationTarget`), and `CriteriaRevocationExecutor` writes one entry per unit with the cutoff at that moment. The change is then written, and `system-revocation-post` moves the cutoff past the write, so a token issued while the change was being written is revoked too.
- **Enforcement.** Token validation checks the token's `aud` and `ouId` (`access_token_aud` and `access_token_ou_id` on a refresh token), so introspection reports such a token inactive and a refresh fails with `invalid_grant`. The resource server revocation cache loads `audience.ou` with the other unit-bound criteria. An authorization code, device code or CIBA request approved in the unit before the change and redeemed after it at `/oauth2/token` issues a token without the server's permissions, keeping its OIDC scopes. At the unit's `/ou/{ouId}/oauth2/token` the availability check answers first: an authorization code fails with `invalid_target`, and a device code or CIBA request leaves the permissions out.
- **Failures.** A pre flow failure leaves the policy as it was. A change whose revocation needs more entries than `oauth.revocation.criteria.max_entries_per_change` allows is refused with `RVS-1001` (400), as a role's is. A change that, once written, would take the server from a unit the pre flow did not cover is refused with `RES-1032` (409), and what was revoked stays revoked; retry the change. A post flow failure returns an error after the change is saved, and a token issued in the units it covers while the change was being written stays valid until it expires.
- **Not revoked.** Tokens of these kinds stay valid until they expire:
  - a token that states no unit, because its application does not list `ouId` in its token attributes;
  - a token that carries no scope, which grants nothing of the server;
  - a token issued in a unit that a declared policy stops reaching when its file is edited, or that a unit move takes out of a policy's reach;
  - a token issued before the server's identifier changed, which names the old identifier;
  - a token for a server that is deleted, since deleting it removes its policies without this revocation.
- **Control plane.** A control plane issues no tokens. A sharing change made there revokes on each data plane once it applies the configuration version carrying the change.

### Declarative files, import and export

```yaml
resource_type: resource_server
id: projects-api
name: Projects API
identifier: https://api.acme.example/projects
ouHandle: acme
sharingPolicies:
  - id: projects-api-customers
    childUnits:
      mode: all
      excludedOuIds: [acme-trial]
```

- A resource server file carries its owner's policies under `sharingPolicies`, loaded at startup as read-only.
- Owner policies cannot be written through the API on a declared server (`RES-1018`) or a control plane managed one (`RES-1028`). A reached unit can still reshare. In the `declarative` store mode every API sharing write is refused.
- Export writes the policies into the document and fails if they cannot be read.
- Import replays the policies after the server, its resources and its actions. A refused policy fails the item and removes a server the import created.
- A control plane deploy removes dropped policies before the server is written, so a deploy that drops policies and moves the server succeeds.

### Upgrade

No policy exists after upgrade, so every server is available only in its owner:

- A role outside the default unit holding System resource server permissions, such as an OU administrator role holding `org`, confers none of them until the System resource server is shared with its unit. Sharing needs the upgraded server.
- Such a role cannot be updated without dropping those permissions.
- A declared role in another unit holding System permissions loads with a warning, and confers none of them until the System resource server is shared with its unit.
- An OU-path token request for an unshared server gets `invalid_target`.
- Upgrade data planes before the control plane: an older data plane ignores `sharingPolicies` in server documents and cannot apply a `resource_server` policy removal.

### Data model

No new tables. Policies are rows of the framework's tables with resource type `resource_server`. Availability is computed from them, not stored.

### API

| Method | Path | Purpose |
|---|---|---|
| `POST`, `GET` | `/resource-servers/{id}/sharing-policies` | Create, list policies |
| `GET`, `PUT`, `DELETE` | `/resource-servers/{id}/sharing-policies/{policyId}` | Read, replace, delete a policy |
| `GET` | `/resource-servers/{id}/overlay-rules?ouId=` | Resolve the `permissions` rule for a unit |
| `GET` | `/resource-servers?filter=ouId eq "<id>"` | Owned, then shared |

- Writes need the resource server update permission in the issuing unit; reads need the view permission in the owning or issuing unit. Writes emit audit events.
- A create reaching every unit, or every other tree's root, is refused (`RES-1036`). It comes from a resource file or an import.

| Code | Status | Condition |
|---|---|---|
| `RES-1029` | 400 | Invalid sharing policy |
| `RES-1030` | 404 | No such sharing policy |
| `RES-1031` | 409 | The unit already holds a policy for the server |
| `RES-1032` | 409 | Policy version mismatch, or, for an update or delete, the server's sharing changed while its tokens were being revoked |
| `RES-1033` | 400 | Policy declared in a resource file |
| `RES-1035` | 400 | `ouId` query parameter missing |
| `RES-1036` | 400 | Deployment-wide reach on create |
| `RES-1037` | 400 | Moving a server that has sharing policies |
| `RES-1038` | 400 | `permissions` rule names a `value` or `excludedValues` |
| `RES-1039` | 400 | Moving a server out of a unit whose roles use it |
| `ROL-1047` | 400 | A role holds permissions of a server its unit cannot use |
| `RVS-1001` | 400 | The change's revocation needs more entries than one change may record |

### UI

- The resource server page has an **Organization Access** tab between Resources and Advanced, the same screen as applications and roles. It saves through the page's Save bar, server first, then access. It offers no `permissions` rule and is read-only for a read-only server. A save that replaces or removes the policy warns that the tokens issued for the server in every unit the policy reached are revoked.
- The role permission picker lists the servers the role's unit can use and marks shared ones **Shared**.
- The resource server list and page mark a shared server **Shared** rather than **System**.
- The connection authorization mapping picker leaves shared servers out, since a connection accepts only servers its unit owns.

![Resource server Organization Access tab sharing the System resource server with all child units](assets/resource-server-organization-access.png)

### Configuration

| Key | Level | Default | Effect |
|---|---|---|---|
| `resource_sharing.allow_child_ou_cross_tree_sharing` | Deployment | `false` | Lets a server owned below a root reach outside its tree with `allUnits` or `otherTreeRoots`. |

## Planned for a future specification

Part of the design in #5634 but not built:

- **Sharing part of a server.** A policy naming the resources and actions it shares (`value`, `excludedValues`), for tier entitlements (#5634 UC1, UC2, UC6). Every check above then narrows to the permissions inside the unit's resolved rule, and a token for a unit carries only those (M2M AC6.1).
- **AuthZEN per assignment unit.** Evaluate per assignment unit and combine, so grant checks can narrow what a grant confers too.
- **Other configuration that names a server.** Connection claim-to-permission mappings, consent permission groups and flow executors checked against availability.
- **Organization unit moves.** A unit moving out of a policy's reach.
- **A read-only error code** for a sharee's write to a shared server, instead of the general `403`.
- **Shared servers in the project-filtered list.**
- Open review items from #7091 ([#7111](https://github.com/thunder-id/thunderid/issues/7111)), including the race between a role write and a server move.

## Requirements

### R1. A resource server's permissions are used only where it is available

**Requirement:** A role confers, and a token carries, permissions of a resource server only in the units that own it or that a policy of it reaches.

**Acceptance criteria:**

- **AC1.1:** Given a server no policy names, when a role in another unit is created or updated with its permissions, then it is refused with `ROL-1047`.
- **AC1.2:** Given an imported role in a unit that cannot use one of its servers, when the import runs, then it fails naming the role. Given such a declared role, when the server starts, then it loads with a warning naming the role, and those permissions confer nothing.
- **AC1.3:** Given a role shared into a unit the server is not shared with, when the role is assigned there and a token is issued for that unit, then the token leaves out the server's permissions, and the role read in that unit does not list them.
- **AC1.4:** Given a token request on the OU path whose target server is not available in the unit, when the token is requested, then it fails with `invalid_target`.

### R2. The owner decides which units can use the server

**Requirement:** The owner shares the whole server with the units it chooses, through every path a policy can be written.

**Acceptance criteria:**

- **AC2.1:** Given a policy with `childUnits` `mode: all`, when a unit beneath the owner creates a role with the server's permissions, then it succeeds, including for units created later.
- **AC2.2:** Given a policy whose `permissions` rule names a `value` or `excludedValues`, when it is written through the API, a resource file, an import or a deploy, then it is refused with `RES-1038`.
- **AC2.3:** Given a declared server, when its owner writes a policy through the API, then it is refused with `RES-1018`.
- **AC2.4:** Given an import whose policy is refused, when it runs, then the item fails and a server it created is removed.

### R3. A unit sees the servers it can use

**Requirement:** A confined administrator lists and reads the servers its unit owns and the ones shared with it, and no others.

**Acceptance criteria:**

- **AC3.1:** Given a server shared with X, when a caller lists with `filter=ouId eq "X"`, then it follows X's own servers, under X, read only, with `isOwnedByOU: false`.
- **AC3.2:** Given a caller confined to X, when it reads a shared server by ID, then it gets the server, its resources and its actions, under X and read only.
- **AC3.3:** Given a server owned by X's parent and not shared with X, when a caller confined to X reads it, then it is refused with `403`.

### R4. Delegated administration counts only usable permissions as held

**Requirement:** An administrator grants only what it can use, and every grant still counts everything it confers.

**Acceptance criteria:**

- **AC4.1:** Given an administrator whose role in X holds permissions of a server X cannot use, when it grants a role holding them, then the grant is refused.
- **AC4.2:** Given a shared role holding permissions of a server the assignment unit cannot use, when an administrator that does not hold them assigns it there, then the assignment is refused.

### R5. A unit that loses a server loses its permissions in its own roles

**Requirement:** A sharing change takes a server from a unit even while the unit's roles use it, and does not leave those roles holding permissions they cannot confer. A move does not silently leave a unit's own roles conferring nothing.

**Acceptance criteria:**

- **AC5.1:** Given roles of X holding a server's permissions, when an API policy update or delete stops reaching X, then it succeeds and the server's permissions are removed from the roles X owns in the same transaction, while the owner's roles keep them.
- **AC5.2:** Given a role shared into X, or a declared role of X, holding the server's permissions, when the server is taken from X, then the role keeps them, and they confer nothing in X.
- **AC5.3:** Given a control plane deploy that stops reaching a data plane unit whose roles hold the server's permissions, when the data plane applies it, then it succeeds and those roles lose the permissions there.
- **AC5.4:** Given a server with sharing policies, when it is moved to another unit or project, then it is refused with `RES-1037` before any role check.
- **AC5.5:** Given a server without policies whose unit's roles hold its permissions, when it is moved, then it is refused with `RES-1039`.
- **AC5.6:** Given a server with policies, when it is deleted, then its policies are deleted in the same transaction.

### R6. Taking a server from a unit revokes what was issued for it there

**Requirement:** Once a sharing change takes a server from a unit, no token issued there for it before the change keeps granting its permissions.

**Acceptance criteria:**

- **AC6.1:** Given tokens for a server issued in two units it is shared with, each stating its unit and carrying a scope, when a policy edit stops reaching one of them, then the tokens issued there are rejected, and the tokens issued in the other unit, in the owner, and in that unit for another server stay valid.
- **AC6.2:** Given tokens issued in a unit by a user holding a role shared into it, through the unit's own application and through one shared into it, when the policy is deleted, then both are rejected.
- **AC6.3:** Given a refresh token issued in the unit for the server, when the server is taken from the unit, then the refresh fails with `invalid_grant`.
- **AC6.4:** Given an authorization code approved in the unit before the change, when it is redeemed after the change at `/oauth2/token`, then the token leaves out the server's permissions; when it is redeemed at the unit's `/ou/{ouId}/oauth2/token`, then it fails with `invalid_target`.
- **AC6.5:** Given the server's sharing changes while its revocation runs, so the change would take the server from a unit the revocation did not cover, then the change is refused with `RES-1032` and the policy is kept.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-14 | Initial specification, describing resource server sharing as built in #7080, its enforcement in #7091, the token revocation on unsharing in #7295 (R6), and the role cleanup that replaces the narrowing refusal in #7382 (R5). |
