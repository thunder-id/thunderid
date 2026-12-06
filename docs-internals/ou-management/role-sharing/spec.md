# Role Sharing Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [Issue #3228: Declarative roles defined at a parent OU should be inheritable and assignable to child-OU users](https://github.com/thunder-id/thunderid/issues/3228), [Discussion #5793: Role sharing across organization units](https://github.com/thunder-id/thunderid/discussions/5793), [Resource sharing](../../../docs/content/key-concepts/resource-sharing.mdx), [Resource server sharing](../resource-server-sharing/spec.md), [Machine-to-Machine Access Across Organization Units](../m2m-access-across-ous/spec.md)

## Summary

A role belongs to one organization unit. Before this feature, a parent's role could not be used in its child organization units, and nothing bounded who could hold a role: an assignment recorded no organization unit and followed the assignee everywhere.

Role sharing fixes both:

- `role` is a resource type of the resource sharing framework. A sharing policy decides which organization units can use and assign the role.
- Every assignment records the organization unit it is made in. That unit's administrators manage it, and evaluation that names an organization unit counts only the assignments made there.

Governing decision: the role's definition (name, description, permissions) stays with its owner. The only per-unit state is the assignments the unit makes.

## Architecture

```mermaid
flowchart TD
    ADM([Administrator]) -->|"/roles/{id}/sharing-policies"| RS[Role service]
    ADM -->|"/roles/{id}/assignments/add"| AS[Role assignment service]
    RS --> SH[Sharing framework]
    AS -. role visible and assignable in the unit .-> SH
    AS --> DB[(ROLE_ASSIGNMENT<br/>with ASSIGNMENT_OU_ID)]
    SH -. unit lost the role .-> DECL[Role sharing declaration]
    DECL --> DB
    TOK([Token endpoint or sign-in flow]) --> ENG[RBAC engine]
    ENG -. assignments made in the evaluation unit .-> DB
```

| Component | Responsibility |
|---|---|
| Role sharing declaration | Registers `role` with the sharing framework. Owner is the role's `ouId`. Declares one field, `assignments`. Deletes a unit's assignments when the unit loses the role (`OverlayCleaner`) and revokes their tokens (`UnshareRevocationFlow`). |
| Sharing framework | Owns policies, sections, reshares, visibility and overlay rule resolution. |
| Role service | Sharing policy API, role reads in an organization unit, name checks, update and move refusals. |
| Role assignment service | Validates each assignment against its organization unit. Lists the roles assignable in a unit. |
| RBAC engine | Counts only the assignments made in the evaluation unit when the request names one. |
| Client credentials and refresh token grants, flow authorization executor | Name the evaluation unit. A sign-in flow's boundary names it for the `roles` claim. |
| Provisioning executor, federated sync | Assign roles in the provisioned user's organization unit. |
| Flow role executor | Assigns roles in the flow's organization unit, the inviter's for an invitation. |

## Detailed design

### Sharing declaration

- Resource type `role`. Policies use the framework's section model: `allUnits`, `childUnits`, `otherTreeRoots`, with exclusions and reshares. See [Resource sharing](../../../docs/content/key-concepts/resource-sharing.mdx).
- One field, `assignments` (`referenceSet`, editable only). Default rule: `editable: true`, so a policy that names no rule lets every reached unit assign the role.
- A rule carries `editable` only. `value`, `allowedValues` and `excludedValues` are refused, because the owner cannot name assignees that live in other units.
- A reshare cannot turn on what its parent policy turned off.
- The overlay rules answer always includes `assignments`, for the owner too.

### Assignments made in an organization unit

An assignment is added only when all of these hold:

1. **Assignment unit.** `ouId` on the request. Without it: the role's owning unit through the API, and the assignee's owning unit in resource files and imports. Exception: in a resource file, an application or agent loads after roles, so an assignment to one without `ouId` is made in the role's owning unit. Set `ouId` for those (see [Known gaps](#known-gaps)).
2. **Role reaches the unit.** The unit owns the role or a policy reaches it (`ROL-1026`).
3. **Assignments are on there.** The resolved `assignments` rule is editable (`ROL-1031`). The owning unit is not checked against 2 and 3.
4. **Assignee belongs there.** A user, application or agent owned by or shared with the unit. A group must be owned by the unit, since groups are never shared (`ROL-1030`). A personal agent is refused (`ROL-1046`).
5. **Caller may grant.** The caller holds `role:update` in the assignment unit and every permission the role holds (`CanGrantMembership`).

- The same assignee can hold the same role once in each unit it belongs in.
- A removal names the unit too, and skips the assignee check, so an assignee that has since left the unit can still be removed. The role must still reach the unit (`ROL-1026`), and the caller must pass check 5.
- Removing a direct assignment revokes the tokens it granted to the assignee. When a user share also mandates the role for the assignee in that unit, the assignee keeps the role through the mandate until the share stops mandating it.
- **Turning assignments off restricts future assignments only.** The unit keeps its existing assignments and can still remove them.

### A unit losing the role

- A policy edit, delete or import that stops reaching a unit, including through the reshares beneath it, deletes the assignments made in that unit, in the same transaction.
- It revokes the tokens issued in that unit to holders of the role through those assignments, once per unit. Only a token that states its unit in the `ouId` claim is revoked, so applications used across units list `ouId` in their access token's user and client attributes. A token without it stays valid until it expires. See the token revocation guide's Unsharing section.
- Assignments in every other unit are untouched.
- Refused with `ROL-1037` while a user share mandates the role in that unit. A mandate in a unit that has been deleted does not block it.

### Mandated assignments

A user sharing policy can mandate a role for the shared user in a child unit. The mandated assignment is stored with the mandating policy's ID (`SHARING_POLICY_ID`), listed with `isReadOnly: true`, and removed only when the policy stops mandating it (`ROL-1036`). It applies even where the role's own policy turns assignments off, but the role must reach the unit (`ROL-1035`). Mandates are refused when roles load only from resource files (`ROL-1038`), since those hold no runtime assignments. The user sharing specification owns the details.

### Evaluation

| Request | Assignments counted |
|---|---|
| Client credentials, `/oauth2/token` or `/ou/{ouId}/oauth2/token` | Those made in the application's own unit, direct and through groups. An agent at `/ou/{ouId}/oauth2/token` counts the accessing unit for its permissions. The `roles` and `groups` claims always name the roles and groups of the client's own unit, for an agent too (see [Known gaps](#known-gaps)). |
| Sign-in flow that has decided an organization unit (authentication and device grant flows) | Those made in that unit, for the token's permissions and its `roles` claim. A session-only role from a federated authorization mapping counts only when it is assignable in that unit. |
| Refresh token grant | Those made in the unit recorded on the refresh token, which the sign-in records as the `ouId` attribute. With none recorded, every unit's (see [Known gaps](#known-gaps)). |
| Evaluation that names no unit and runs outside a sign-in, such as the AuthZEN API | Every unit's. |

When the evaluation names a unit, a role's permissions also count only where their resource server is available in that unit. See [Resource server sharing](../resource-server-sharing/spec.md).

### Role definition, moves and deletion

- `PUT /roles/{id}` decides by `ouId`:
  - Owner: updates in place.
  - A unit the role is shared with: refused with `ROL-1034`, even when nothing changes.
  - Any other unit: a move, refused while the role has sharing policies (`ROL-1029`) or any assignments (`ROL-1032`).
  - A change of `projectId` alone is refused while the role has sharing policies (`ROL-1029`).
- A confined caller in a sharee unit that changes or deletes the role: `ROL-1045`.
- Deleting a role deletes its policies and assignments in the same transaction. Refused with `ROL-1039` while a user share mandates it.

### Role names

- Create and rename check the name against the roles the unit owns and the roles shared with it (`ROL-1004`).
- Writing a sharing policy does not check names. See [Planned for a future specification](#planned-for-a-future-specification).

### Reading roles in an organization unit

- `GET /roles`:
  - Deployment-wide caller, no filter: every role, leaving out a project's roles unless `includeAll=true`.
  - `filter=ouId eq "<id>"`: roles the unit owns, then roles shared with it, each with `isOwnedByOU`. Any other filter: `ROL-1033`.
  - Caller confined to one unit, no filter: that unit's owned-then-shared list.
- `GET /roles/{id}?ouId=<unit>`: the role as that unit sees it.
  - It carries the unit's `ouId` and `ouHandle` and `isOwnedByOU: false`. The owner and the policies are not revealed. `isReadOnly` keeps the owner's value, not `true` as in the list (see [Known gaps](#known-gaps)).
  - It lists only the permissions of resource servers the unit can use.
  - A unit the role does not reach: `404` (`ROL-1026`).
- `GET /organization-units/{id}/roles` and `/organization-units/tree/{path}/roles`: owned, then shared.
- `GET /roles/{id}/assignments`: every unit's, each with `ouId`. `filter=ouId eq "<id>"` narrows to one unit.

### Declarative files, import and export

```yaml
resource_type: role
id: support-agent
name: Support Agent
ouId: acme
permissions:
  - resourceServerId: ticketing-api
    permissions: [tickets:read, tickets:reply]
sharingPolicies:
  - id: support-agent-customers
    childUnits:
      mode: all
      excludedOuIds: [acme-sandbox]
assignments:
  - id: alice
    type: user              # no ouId: the user's own unit
  - id: emea-support
    type: group
    ouId: acme-emea         # the owner, or a unit a policy above reaches
```

- Order: core fields, then `sharingPolicies` (applied in order), then `assignments`.
- Declared policies are read-only through the API (`ROL-1025`). In the `declarative` store mode every sharing write through the API is refused.
- Startup checks every declared assignment. In a unit other than the owner, a declared policy must reach the unit (a policy stored through the API does not count) and leave assignments on there. In every unit, the assignee must belong to it. A violation fails startup. An application or agent assignee is not checked against the unit, since those load after roles (see [Known gaps](#known-gaps)).
- Import creates or updates the role and replays its policies. A refused policy fails the document and removes a role the import created. If that removal fails, it is logged and the role stays.
- Import adds the assignments later, once the users, groups, applications and agents they name are imported, all of a role's in one transaction. A refused assignment fails the document, adds none of its assignments, and leaves the role and its policies in place, since a flow imported meanwhile may already name the role. Importing again adds what was refused.
- Export writes the policies and every unit's direct assignments with their `ouId`. A mandated assignment is left out: it comes back when the user sharing policy that mandates it is imported.
- A control plane deploy sends a role's dropped policies to the data plane for removal (`role` is a gateway shared type).

### Provisioning and invitation flows

- Provisioning assigns each configured role in the new user's unit. Every role must reach that unit with assignments on, or provisioning fails and assigns none.
- Federated sync assigns each mapped role in the user's unit and skips one that does not reach the unit or has assignments off there. In replace mode it also removes the direct assignments in that unit the mapping no longer names.
- The invitation flow's **Select Roles** step offers only the roles assignable in the inviter's unit.

### Data model

`ROLE_ASSIGNMENT` in `configdb` (PostgreSQL and SQLite):

| Column | Change |
|---|---|
| `ASSIGNMENT_OU_ID VARCHAR(36) NOT NULL` | New. The unit the assignment is made in. |
| `SHARING_POLICY_ID VARCHAR(36) NOT NULL DEFAULT ''` | New. The user sharing policy that mandates the assignment; empty for a direct one. |
| Primary key | `(ROLE_ID, DEPLOYMENT_ID, ASSIGNMENT_OU_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, SHARING_POLICY_ID)` |
| `idx_role_assignment_assignee` | New. `(DEPLOYMENT_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, ASSIGNMENT_OU_ID)`, for evaluation by assignee and unit. |
| `idx_role_assignment_sharing_policy` | New. `(DEPLOYMENT_ID, SHARING_POLICY_ID)`, for removing mandated assignments. |

- Role policies reuse the framework's tables with resource type `role`.
- Upgrade: no migration script ships with the feature (see [Planned for a future specification](#planned-for-a-future-specification)). An existing `ROLE_ASSIGNMENT` table reaches the model above in this order:
  1. Add `ASSIGNMENT_OU_ID` and fill it with the role's `OU_ID`. Rows of declared roles take the file's `ouId`.
  2. Add `SHARING_POLICY_ID` with its empty default. Existing rows stay direct assignments.
  3. Replace the primary key with the one above, once every row has its `ASSIGNMENT_OU_ID`.
  4. Create `idx_role_assignment_assignee` and `idx_role_assignment_sharing_policy`.

  Existing assignment rows are kept, and no policy is created. An earlier assignment recorded no unit and counted in every unit. After the fill it counts only in the role's own unit, so an assignee who used the role in another unit, such as a user who signs in to their own child unit, loses it there. To restore it, share the role with that unit and assign it there. The planned migration tooling does this for every such assignment.

### API

| Method | Path | Purpose |
|---|---|---|
| `POST`, `GET` | `/roles/{id}/sharing-policies` | Create, list policies |
| `GET`, `PUT`, `DELETE` | `/roles/{id}/sharing-policies/{policyId}` | Read, replace, delete a policy |
| `GET` | `/roles/{id}/overlay-rules?ouId=` | Resolve the `assignments` rule for a unit |
| `POST` | `/roles/{id}/assignments/add`, `/remove` | Optional top-level `ouId` |
| `GET` | `/roles/{id}?ouId=` | The role as a unit sees it |

- Policy bodies are decoded strictly: an unknown field is refused.
- Creating a policy with `allUnits`, or `otherTreeRoots` with `mode: all`, is refused (`ROL-1028`). Those come from a resource file or an import.
- Policy writes need `role:update` in the issuing unit and emit audit events.

| Code | Status | Condition |
|---|---|---|
| `ROL-1004` | 409 | Role name already owned by or shared with the unit |
| `ROL-1021` | 400 | Invalid sharing policy |
| `ROL-1022` | 404 | No such sharing policy |
| `ROL-1023` | 409 | The unit already holds a policy for the role |
| `ROL-1024` | 409 | Policy version mismatch |
| `ROL-1025` | 400 | Policy declared in a resource file |
| `ROL-1026` | 404 | Role not shared to the unit |
| `ROL-1027` | 400 | `ouId` query parameter missing |
| `ROL-1028` | 400 | Deployment-wide reach on create |
| `ROL-1029` | 400 | Moving a role that has sharing policies |
| `ROL-1030` | 400 | Assignee not owned by or shared with the unit |
| `ROL-1031` | 400 | Adding an assignment where assignments are turned off |
| `ROL-1032` | 400 | Moving a role that has assignments |
| `ROL-1033` | 400 | List filter other than `ouId eq` |
| `ROL-1034` | 400 | Updating the role through a unit it is shared with |
| `ROL-1035` | 400 | A user share mandates a role that does not reach the unit |
| `ROL-1036` | 400 | Removing an assignment a user share mandates |
| `ROL-1037` | 409 | Unsharing from a unit where a user share mandates the role |
| `ROL-1038` | 400 | A mandate while roles load only from resource files |
| `ROL-1039` | 409 | Deleting a role a user share mandates |
| `ROL-1045` | 403 | A sharee unit changing or deleting the role |
| `ROL-1046` | 400 | Assigning a role to a personal agent |

### UI

- The role page has an **Organization Access** tab after Assignments, followed by Advanced when the caller can delete the role, the same screen as applications. It saves through the page's Save bar, role first, then access.
- The Console offers no control to turn assignments off. An existing rule is kept on save, shown as a read-only note, and a change that would drop it asks for confirmation.
- Declared roles and declared policies are read-only. "Every organization unit" and "Every tree" are shown but not created.
- The **Add assignment** dialog lists the users, groups, applications and agents of the role's unit, owned then shared.
- A shared role opens read-only in the receiving unit.

![Role Organization Access tab with named units and assignments off](assets/role-organization-access.png)

### Configuration

| Key | Level | Default | Effect |
|---|---|---|---|
| `resource_sharing.allow_child_ou_cross_tree_sharing` | Deployment | `false` | Lets a role owned below a root reach outside its tree with `allUnits` or `otherTreeRoots`. |

## Planned for a future specification

Part of the design in #5793 but not built:

- **Rules per assignee kind.** `assignments.users`, `.apps`, `.agents` and `.groups`, each falling back to `assignments`. Addable without an API change.
- **Removing assignments when assignments are turned off.** Today it restricts only new assignments.
- **Name check at sharing time.** Refusing a policy, a named unit or a dropped exclusion that brings a role into a unit that already holds a role with that name.
- **Migration tooling.** A script that records each assignment's unit and shares existing roles only where they are assigned, with a dry run.
- **Assignment unit in audit events.** Assignment events do not record `ASSIGNMENT_OU_ID` yet.
- **Assignment-unit evaluation where no unit is named.** AuthZEN evaluation counts every unit's assignments, and does not narrow a role's permissions to the resource servers available in its assignment unit.

## Known gaps

Where the implementation falls short of the design:

- **Declared assignees that load after roles** ([#6048](https://github.com/thunder-id/thunderid/issues/6048)). A declared assignment to an application or agent is not checked against its unit at startup, and one without `ouId` is made in the role's owning unit instead of the assignee's.
- **Dependent state when a unit loses a shared resource** ([#6051](https://github.com/thunder-id/thunderid/issues/6051)). Assignments to a user or application the unit loses are kept.
- **A declared policy narrowed in its file.** Startup reseeds the policy without the cleanup, so assignments in units it no longer reaches stay. They cannot be removed through the API either, since the role no longer reaches those units (`ROL-1026`).
- **An agent's `roles` and `groups` claims in an accessing unit.** An agent's token from `/ou/{ouId}/oauth2/token` carries the permissions of the roles assigned in the accessing unit, but its `roles` and `groups` claims name those of the agent's own unit.
- **`isReadOnly` on a single shared-role read.** `GET /roles/{id}?ouId=<unit>` for a role shared with the unit returns `isReadOnly: false` unless a control plane deployed the role. The list returns `true` for the same role.
- **Refresh tokens without a recorded unit.** A sign-in records its unit on the refresh token only when the `ouId` attribute is released. Without it, a refresh counts every unit's assignments, so it can grant scopes the sign-in did not.
- **Roles mapped from an external subject token.** Token exchange and external token validation evaluate the mapped roles with no unit, and do not drop a role that is not assignable in the application's unit.
- **Assigning a shared role in the receiving unit from the Console.** The API does it today.

## Requirements

### R1. One role definition serves many organization units

**Requirement:** An owner defines a role once and makes it usable in the organization units a sharing policy reaches, without a copy per unit.

**Acceptance criteria:**

- **AC1.1:** Given a role owned by A with `childUnits` `mode: all`, when an administrator of child unit B assigns it to a user B owns, then the assignment is stored with `ouId` B.
- **AC1.2:** Given a role with no policy, when B assigns it, then the request is refused with `ROL-1026`.
- **AC1.3:** Given a policy that excludes B, when B assigns the role, then it is refused with `ROL-1026`, and so is every unit beneath B.
- **AC1.4:** Given a role shared with B, when B updates its name or permissions, then it is refused with `ROL-1034` (or `ROL-1045` for a caller confined to B).

### R2. An assignment belongs to the organization unit it is made in

**Requirement:** A unit assigns a role only to its own members and the ones shared with it, and only where the policy allows.

**Acceptance criteria:**

- **AC2.1:** Given a role shared with B, when B assigns it to a user owned by C and not shared with B, then it is refused with `ROL-1030`.
- **AC2.2:** Given a role shared with B, when B assigns it to a group C owns, then it is refused with `ROL-1030`.
- **AC2.3:** Given a policy turning assignments off for B, when B adds an assignment, then it is refused with `ROL-1031`, and B's existing assignments stay and can be removed.
- **AC2.4:** Given a caller without `role:update` in B, or without every permission the role holds, when it assigns the role in B, then it is refused.

### R3. Losing a role ends that unit's assignments only

**Requirement:** Taking a role away from a unit removes and revokes what that unit made, and nothing else.

**Acceptance criteria:**

- **AC3.1:** Given assignments in B and C, when a policy edit stops reaching B, then B's assignments are deleted in the same transaction and C's stay.
- **AC3.2:** Given the same change, when it completes, then tokens issued in B to holders through B's assignments, and carrying B in their `ouId` claim, are revoked.
- **AC3.3:** Given a reshare by B to its child D, when the policy stops reaching B, then D's assignments go too.
- **AC3.4:** Given a user share that mandates the role in B, when a policy change stops reaching B while B still exists, then it is refused with `ROL-1037`.

### R4. Evaluation counts assignments made in the unit it is for

**Requirement:** A token issued for a unit carries only what the subject holds there.

**Acceptance criteria:**

- **AC4.1:** Given an application assigned a role in a unit it is shared with and not in its own unit, when it requests a client credentials token at either endpoint, then the role's permissions are absent and the `roles` claim does not name it.
- **AC4.2:** Given a user assigned an admin role in B and a viewer role in C, when a sign-in flow decides B, then the token carries the admin role's permissions only.
- **AC4.3:** Given a federated mapping that yields a role not assignable in the decided unit, when the user signs in, then the role is dropped from the session.

### R5. A unit sees the roles it can use, without their origin

**Requirement:** An organization unit lists and reads the roles it owns and the ones shared with it, and a shared role does not reveal its owner or the other units it reaches.

**Acceptance criteria:**

- **AC5.1:** Given a role shared with B, when a caller lists with `filter=ouId eq "B"`, then it follows B's own roles with `isOwnedByOU: false` and `isReadOnly: true`.
- **AC5.2:** Given the same role, when read with `?ouId=B`, then it carries B's `ouId` and `ouHandle` and no owner or policy details.
- **AC5.3:** Given a role not shared with B, when read with `?ouId=B`, then the response is `404` with `ROL-1026`.

### R6. Names stay unambiguous where roles are created

**Requirement:** A role created or renamed in a unit does not take the name of a role that unit owns or has shared with it.

**Acceptance criteria:**

- **AC6.1:** Given a role named Admin shared with B, when B creates or renames a role to Admin, then it is refused with `ROL-1004`.

### R7. A role's sharing is portable

**Requirement:** Policies and per-unit assignments move intact through resource files, import and export, and a role is not moved away from the units its policies and assignments were made against.

**Acceptance criteria:**

- **AC7.1:** Given a role file whose assignment names a unit no declared policy reaches, when the server starts, then startup fails naming the role.
- **AC7.2:** Given an exported role with policies and direct assignments in several units, when it is imported into an empty deployment with the same units, then the same policies and direct assignments exist.
- **AC7.3:** Given an import whose sharing policy is refused, when it runs, then the document fails and a role the import created is removed, unless that removal itself fails.
- **AC7.4:** Given a role with sharing policies or any assignments, when it is moved to another unit, then it is refused with `ROL-1029` or `ROL-1032`.
- **AC7.5:** Given an import whose assignment is refused, when it runs, then the document fails, none of its assignments are added, and the role and its policies stay.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-14 | Initial specification, describing role sharing as built in #6123, #6200, #6212 and #6535. |
