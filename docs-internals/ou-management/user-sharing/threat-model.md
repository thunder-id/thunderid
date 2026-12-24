# User Sharing and Mandatory Access Delegation Threat Model

This model covers sharing a user from the organization unit that owns it into other organization units in ThunderID: units beneath the owner, the roots of other trees, and, through declared files and import, every unit. It covers the user sharing policies API and the Console's Affiliations tab, reshares, the roles a share mandates, reads of a shared user in a unit it reaches, sharing carried by resource files, export, import and control plane publication, the Share executor in flows, and the token revocation an unshare triggers.

Every claim describes the code at `68b8668c3` (main, 2026-12-01), and `Materializable` describes the system as delivered at that commit.

## Overview

A user lives in one organization unit, its owner. The owner's sharing policy makes the same identity visible in other units without copying it: those units read the user, admit it to their applications and give it their own groups and roles, but cannot change its profile, credentials or account state. This is mandatory access delegation: neither the reached unit nor the user is asked. A policy can name a child unit and stop there. Such a unit may reshare the user to its own direct children. A share can mandate roles in a named child unit, and that unit cannot remove them. A flow can apply a share through the Share executor. An unshare made through the API or an import revokes the tokens issued to the user in that unit when those tokens state their unit (07.1, 07.2); a declared change, a unit move and a unit delete revoke nothing (06.4, 07.6, 07.12).

The security-relevant shift is that one unit's decision places an identity, its profile and possibly administrative roles inside another unit's boundary. The design aims for three properties, and the threat rows record where the code falls short of each:
- **Authority should never invert.** Nothing a reached unit does should widen its own access, reach sideways or upward, or change the user.
- **Removal should reach everything built on access**: reshares beneath, mandated roles, issued tokens and cached answers. Rows 03.5, 04.4 and 07.2 are where it does not; visibility cached across nodes is out of scope (#5462).
- **The parent's reach is deliberate.** An owner-unit administrator holding `org:user:update` can give its own users, itself included, standing roles in a child unit that the child cannot remove (03.3).

**Tenancy.** A deployment isolates all of this state: every table named here carries `DEPLOYMENT_ID`. A tree isolates nothing by itself; a policy crosses trees through `otherTreeRoots`, or through `allUnits` in a file or an import. An organization unit is the boundary that sharing deliberately crosses. `RESOURCE_SHARING_POLICY` holds one row per resource and initiating unit (`INITIATING_OU_ID`, beside `OWNING_OU_ID`); `RESOURCE_SHARING_POLICY_UNIT` and `RESOURCE_SHARING_POLICY_OVERLAY_RULE` carry the unit each row applies to (`OU_ID`); `ROLE_ASSIGNMENT` carries `ASSIGNMENT_OU_ID` and the mandating `SHARING_POLICY_ID`. `REVOCATION_CRITERIA` has no unit column: an OU-scoped criterion is a digest of the subject and the unit (`SubjectOUCriterionValue`). The user's own record has no row per reached unit and carries its owning unit only. The visibility cache is per node, keyed by resource type, resource and unit. A project, which exists on a control plane, groups users for management and is not a boundary for sharing (01.14).

Terms used throughout:
- **Initiating unit**: the unit whose decision a policy is, the owner for a share and a reached unit for a reshare. The framework calls it the issuing OU.
- **Reached unit**: a unit the user is shared into.
- **Named unit**: a unit a policy lists under `units`, with `reach` `unit` (that unit only) or `subtree`. A **frontier unit** is one a grant stops at: a unit named with reach `unit`, a named root, or a root `otherTreeRoots` reaches in `mode: all` ([Frontier OUs](../resource-sharing/spec.md#frontier-ous-end-of-reach-ous)). The share stops there, and it may reshare.
- **Blanket section**: `allUnits`, `childUnits` with mode `all`, or `otherTreeRoots` with mode `all`.
- **As the runtime**: under `security.WithRuntimeContext`, which carries no caller, so unit confinement and the grant check do not apply.
- **Declared** and **deployed**: a declared user or policy comes from a resource file; a deployed user was written by a control plane's managed import. A file-only store is `user.store: declarative`.
- **A token that states its unit** carries the `ouId` claim.

The entry points are the sharing policies API (`/users/{id}/sharing-policies`), the overlay-rules read (`GET /users/{id}/overlay-rules?ouId=`), reads of a shared user, import and export, user resource files, the MCP user, group and role tools, and `SharingExecutor` nodes in flows.

Cross-cutting concerns covered elsewhere, and treated here as trust inputs: refresh tokens, in the [OAuth 2.0 Authorization and Core Grants threat model](../../oauth/authorization-and-core-grants/threat-model.md); logout tokens, in the [OIDC Back-Channel Logout threat model](../../back-channel-logout/threat-model.md); and, in open pull requests, resource server sharing (#7099), M2M access across organization units (#5729), flow sharing (#7049), hierarchical permissions (#7094), eventing and audit logs (#6297), SSO session management (#6364) and account lock and suspension (#5701). Three models are raised together with this one: the OU-bounded sign-in and org switch threat model (#7283), the Invitation flow threat model (#7284) and the App-native SSO threat model (#7285).

## Scope

This model covers:
- The user sharing policies API and its handler, service and framework checks, and the Console's Affiliations tab built on `@thunderid/configure-resource-sharing` (Interaction 01); reshares written by a unit the user reaches, and the owner's view of them (Interaction 02).
- Roles a share mandates: the roles rule on a named child unit, the mandated rows, their protection, removal and startup reconcile (Interaction 03).
- Reads of a shared user in a unit it reaches (`GET /users/{id}`, `GET /users/{id}?ouId=`, `GET /users?filter=ouId eq`, `GET /users/{id}/overlay-rules`, SCIM `GET /scim/v2/Users/{id}`), the refusal of writes there, and the state that unit builds on the user (Interaction 04); `GET /users/{id}/ous` and `GET /users/me/ous` (Interaction 05).
- `sharingPolicies` in user resource files, the user exporter, the importer's user path with `sharingRemovals` and `forceSharingEdits`, and publication from a control plane (Interaction 06).
- The unshare revocation: the dry run, `system-entity-unshare-pre` (`entity_unshare_pre.json`), `system-mandated-role-removal-pre` (`mandated_role_removal_pre.json`), `system-revocation-post` (`revocation_post.json`), and the OU-scoped criteria (Interaction 07).
- The MCP tools that read or act on a shared user (Interaction 08).
- `SharingExecutor` in invitation, sign-in and registration flows: where it may be placed and what the framework checks when it applies a share (Interaction 09).

Relied on, with no companion model yet, so this model states what it relies on from each:
- **The resource sharing framework** ([specification](../resource-sharing/spec.md), no threat model yet). This model analyses its rules where they decide a user's reach: the one-hop rule, the frontier rule, rule narrowing, the visibility evaluation, cleanup on loss, and the dry run around revocation (rows 01.3, 01.5, 02.1, 02.2, 02.5, 02.7, 07.3).
- **Role sharing** (#6200). Mandates rely on a role being owned by or shared with the reached unit (`requireRoleInOU`, ROL-1035), and on role unsharing refusing while a mandate stands (03.2).
- **Token revocation enforcement**: the `REVOCATION_CRITERIA` deny-list and the gate's snapshot (07.1, 07.7).
- **Organization unit management**: moves and deletes change visibility without a sharing write (07.6, 07.12).

Policy IDs are server-generated UUIDv7 values on the API; a declared policy carries the ID its file states. The runtime settings the rows cite are listed with their defaults under Production Deployment Guidelines.

Out of scope (see the referenced companion models):
- Signing in to a unit, eligibility, SSO reuse in a unit, and `/ou/{ouId}/oauth2/token`. Owned by the OU-bounded sign-in and org switch threat model; used here only as "a user the unit cannot see cannot sign in there" (07.1).
- The `INVITATION` flow type, its invite links and acceptance. Owned by the Invitation flow threat model, which refers to Interaction 09 for the Share executor. `RoleExecutor` is analysed there and, for the sign-up templates, in the OU-bounded sign-in and org switch threat model, 11.2.
- How an `Authorization` step that runs before the unit is decided counts role assignments made in every unit. Rated in the OU-bounded sign-in and org switch threat model, 03.4, and tracked in #6302; row 03.6 states what it means for mandated roles.
- Sharing of applications, roles, flows, resource servers and connections. Agents are shared through resource files only (#6626) and their unsharing revokes nothing (epic #6622); not analysed here.
- Account lock and suspension of a shared user, owned by the account lock and suspension model (#5701); row 04.1 states only that the owner's unit decides.
- Control plane authorization. A control plane caller acts across the whole deployment by design (`InitializeDeploymentBoundedAuthorization` in `backend/cmd/cpserver/servicemanager.go`). This model takes that as a trust input and analyses what reaches a data plane (06.6).
- Token exchange (RFC 8693), the JWT bearer grant and client credentials as grants. They have no model and are not analysed here.
- External resource servers that validate access tokens locally, which see no revocation unless they introspect (#6305).
- An embedded host that supplies its own entity or user management provider; how it must honour a unit at sign-in is owned by the OU-bounded sign-in and org switch threat model.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    OADM[Owner-unit administrator]
    CADM[Administrator of a reached unit]
    REG[Registrant, signing-in user or invitee]
    USR[Shared user]
    MCPA[MCP agent]
    SCIMC[SCIM client]
    CON[Console in the browser<br/>Affiliations tab]
    APPC[Application of a reached unit]
    RSX[External resource server]
  end
  subgraph Operator ["Operator controlled"]
    FILES[User resource files<br/>sharingPolicies]
    IMPD[Import document<br/>root token or management API key]
  end
  subgraph CP ["Control plane, deployment-bounded authorization"]
    CPAPI[User sharing API]
    PUB[Configuration version publish]
  end
  subgraph Trusted ["Trust boundary: data plane"]
    GATE[API gate<br/>permission map, revocation snapshot]
    UAPI[User handler and service]
    MCPS[MCP server<br/>user, group and role tools]
    IMPS[Importer and exporter]
    LOAD[Declarative loader]
    SHR[Sharing framework<br/>reach, frontier, narrowing, cleanup, dry run]
    ROLE[Role assignment service<br/>mandated rows]
    OUS[Organization unit service<br/>hierarchy, moves]
    CACHE[(Visibility and overlay caches)]
    CFG[(Config DB<br/>sharing policies, ROLE_ASSIGNMENT)]
    ENT[(Entity DB<br/>users)]
    RT[(Runtime DB<br/>REVOCATION_CRITERIA, authorization codes,<br/>flow executions, SSO sessions)]
    TOK[Token endpoint<br/>code, refresh, device code and CIBA grants]
    FLOW[Flow engine<br/>SharingExecutor, system flows]
    AUD[Event bus<br/>audit sink to stdout]
  end
  OADM -->|HTTPS| CON
  CON -->|HTTPS: sharing-policies| GATE
  OADM -->|HTTPS: sharing-policies| GATE
  CADM -->|HTTPS: reads, reshare| GATE
  REG -->|HTTPS: POST flow execute, public path| GATE
  USR -->|HTTPS: users me ous| GATE
  MCPA -->|HTTPS: tool calls, public path| GATE
  SCIMC -->|HTTPS: SCIM Users| GATE
  IMPD -->|HTTPS: POST import| GATE
  APPC -->|HTTPS: token requests| TOK
  CPAPI --> PUB
  PUB -->|HTTPS: POST import managed| GATE
  GATE --> UAPI
  GATE --> IMPS
  GATE --> MCPS
  GATE --> FLOW
  MCPS --> UAPI
  MCPS --> ROLE
  FILES -->|read at startup| LOAD
  LOAD --> SHR
  IMPS --> SHR
  IMPS --> AUD
  UAPI --> SHR
  UAPI --> ENT
  UAPI --> AUD
  SHR --> CFG
  SHR --> CACHE
  SHR -->|ancestors and descendants| OUS
  SHR -->|hooks in the same transaction| ROLE
  ROLE --> CFG
  SHR -->|system flows before and after a change that loses units| FLOW
  FLOW --> RT
  GATE --> RT
  TOK --> RT
  TOK -->|eligibility reads reach uncached| SHR
  FLOW -->|ShareIntoChildOU| SHR
  RSX -.->|only if it introspects| TOK
```

The trust boundary sits at the data plane's edge, and a second boundary runs between organization units inside it: the API gate checks the permission, and the services decide which unit the caller is confined to (`ouBoundedAuthzService` in `backend/internal/system/sysauthz/ou_bounded_authz_service.go`). Two things newly cross the unit boundary: the identity, which moves downward or to another tree's root, and roles that a parent writes into a child unit. Operators control two zones that write policies without the caller authorization and the deployment-wide refusal the API applies: resource files, which load as the runtime at startup, and imports, which need the root `system` permission or the management API key (off by default, trusted only on `/import/**`, `/variables/**` and `/secrets/**` by `managementAPIKeyPaths`). A control plane writes for every unit by design, and its changes reach a data plane only through the managed import, which revokes there.

### Components

| Component | Task |
| --- | --- |
| User handler (`backend/internal/user/handler.go`) | Decodes policy bodies strictly (`sharing.DecodePolicyBody`, USR-1001) and refuses a deployment-wide reach on create (USR-1037), both before the service runs. `registerRoutes` in `backend/internal/user/init.go` dispatches `PUT` and `DELETE` on the whole path, so a sub-path never reaches the user's own handler |
| User service, sharing part (`backend/internal/user/service.go`) | Reads the user as the runtime to find its owner (`requireSharing`), authorizes against the initiating unit with no resource ID (`checkSharingAccess`), refuses a policy ID belonging to another user (`requireOwnPolicy`), and attempts to publish `user.sharing_policy.*` audit events for requests that reach it |
| User service, read part | Falls back from a refused read in the owner to the caller's own unit when the user is shared there (`getSharedUser`, `GetUserInOU`), answers writes refused there with USR-1045 (`sharedUserRefusal`), and lists reach (`accessibleOUs`) |
| User sharing declaration (`backend/internal/user/sharing.go`) | Owner resolution, the `roles` field, roles only fixed and only on named child units, member visibility, mandate apply and removal hooks, and the `system-entity-unshare-pre` flow for every unit lost at once |
| Sharing framework (`backend/internal/sharing/service.go`, `policy_engine.go`) | One policy per unit per resource, one-hop targets, owner-only sections, the frontier rule, narrowing of terms, version-checked edits, cleanup that cascades to reshares, cache clearing, the reach listing, and `revokeAround` (`systemflow.go`) around a change that loses units |
| Role assignment service (`backend/internal/role/assignment_service.go`) | Writes and removes mandated rows, refuses a role the reached unit cannot use (ROL-1035) or that fails the grant check (SAZ-4030), refuses a child's removal of a mandated row (ROL-1036), and drops orphaned mandates at startup |
| System flows (`backend/internal/flow/mgt/system/*.json`) | `system-entity-unshare-pre` writes `subject.ou` criteria per lost unit; `system-mandated-role-removal-pre` writes `entity.scope.ou` criteria for a dropped role; `system-revocation-post` moves the cutoff past the commit. Compiled into the binary (07.13) |
| Importer and exporter (`backend/internal/system/importer`, `backend/internal/user/declarative_resource.go`) | Export writes all policies of a user, reshares included. Import replays them after the user, undoes a created user when they are refused, and applies `sharingRemovals` and forced edits |
| `SharingExecutor` (`backend/internal/flow/executor/sharing_executor.go`) | Authorizes a share as the inviter in an invitation flow (`validate`), and applies a share in invitation, sign-in and registration flows (`share`) through `ShareIntoChildOU`, which adds a direct child of the owner to the owner's policy |
| Console Affiliations tab (`frontend/packages/configure-resource-sharing`) | Edits the owner's policy through the same API, with a role picker of the initiating unit's roles (`MandatedRolesPicker`). A change of section kind is sent as `DELETE` then `POST` (`useSaveSharingPolicy`) |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Owner-unit administrator | Shares, changes and removes a user's share, and mandates roles | `org:user:update` in the user's owning unit, with a token naming that unit; reads need `org:user:view` |
| Administrator of a reached unit | Reads the shared user, builds its own groups and role assignments on it, reshares it to its direct children | `org:user:view` or `org:user:update` in that unit |
| Administrator of an unrelated unit | A sibling, ancestor or other-tree unit the user is not shared into | Permissions in its own unit only |
| Root administrator | Holds the root `system` permission, which on a data plane reaches every unit (the exception in `ouBoundedAuthzService.IsActionAllowed`) and short-circuits the grant check | `system` |
| Control plane administrator | Writes user shares on a control plane, published to data planes | `system:user:update` on the control plane, deployment-wide; import and export need the control plane's root `system` |
| Flow designer | Builds and binds its unit's flows, the sign-up templates among them | `org` in its unit |
| Registrant, signing-in user or invitee | Runs a sign-up, sign-in or invitation flow through `/flow/execute`; a sign-up may create its account and a unit and share the one into the other | None; the flow decides |
| Inviter | Starts an invitation flow whose `validate` step authorizes the share (owned by the Invitation flow threat model) | Its own token, and `ActionCreateUser` in the target unit |
| Shared user | The identity shared; lists its own units | None over sharing; `GET /users/me/ous` with any token naming it |
| Role owner | The unit owning a role that a share mandates in a child | Role permissions in its unit |
| Resource file author | Writes `sharingPolicies` in `users/*.yaml`, read at startup in `declarative` and `composite` user store modes | File system access to the deployment |
| Import caller | Replays documents carrying user shares | Root `system`, or the management API key where configured |
| Operator | Owns `user.store`, `cache.*`, `resource_sharing.allow_child_ou_cross_tree_sharing`, the revocation switches and log retention | Deployment configuration |
| MCP agent | Calls user, group and role tools with a caller's token | The tool's mapped permission and a token naming a unit (`toolPermissionMiddleware`) |
| SCIM client | Reads and updates users through `/scim/v2/Users` with an administrator's token | As its token: `org:user:view`, `org:user:update` |
| Holder of a stolen administrator token | Acts as the administrator until the token expires or is revoked | The administrator's permissions in the unit the token names |
| Trusted issuer, when configured | An external issuer whose tokens the gate accepts beside its own (`server.security.trusted_issuer`, unset by default); it decides the caller, the unit and the permissions those tokens state | Operator configuration; trust input (01.17) |
| Relying party or resource server | Holds or accepts tokens issued to the user in a unit | Its own audience |
| Database operator | Can write policy and assignment rows directly, bypassing every check here | Direct database access; trust input |

#### Entitlement matrix

Cells state what the design entitles each actor to.

| Actor | Write the owner's share | Reshare onward | Mandate roles in a unit | Read the user in a unit | Read its policies | Give it its own roles or groups | Change or delete the user | List a user's units | Export policies | Write a deployment-wide share | Remove a mandated assignment |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Owner-unit administrator (`org:user:update` and `org:user:view`) | [Yes] | [No], its policy is the share | [Yes], on child units it names, roles that pass the grant check | [Yes], in its unit | [Yes], all, reshares included | [Yes], in its unit, with `org` or `org:group:update` | [Yes], delete needs `org:user:delete` | [No] | [No] | [No] | [Yes], by editing the share |
| Owner-unit reader (`org:user:view` only) | [No] | [No] | [No] | [Yes], in its unit | [Yes], all, reshares included | [No] | [No] | [No] | [No] | [No] | [No] |
| Administrator of a reached unit | [No] | [Yes], to its direct children, when it is a frontier unit | [Yes], only roles from its own mandate where it holds one (02.2) | [Yes], in its unit | [Yes], the policies its unit wrote | [Yes], in its unit, with `org` or `org:group:update` | [No], USR-1045 | [No] | [No] | [No] | [No], ROL-1036 |
| Administrator of an unrelated unit | [No] | [No] | [No] | [No] | [No] | [No] | [No] | [No] | [No] | [No] | [No] |
| Role owner | [No] | [No] | [No] | [No] | [No] | [Yes], its role, in its own unit | [No] | [No] | [No] | [No] | [No]; it cannot unshare (ROL-1037) or delete (ROL-1039) a mandated role |
| Flow designer (`org` in a unit) | [No] | As its unit's administrator | As its unit's administrator | As its unit's administrator | As its unit's administrator | As its unit's administrator | As its unit's administrator | [No] | [No] | [No] | [No] |
| Registrant | [Yes], its own new account into the unit its sign-up created (09) | [No] | [No] | [Yes], its own record | [No] | [No] | [Yes], its own attributes | [Yes], its own | [No] | [No] | [No] |
| Root administrator, data plane (`system`) | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes], through import | [Yes], by editing the share |
| Control plane `system:user:update` and `system:user:view` holder | [Yes], for every unit | [Yes], for every unit | [Yes] | [Yes] | [Yes] | [No], without role or group permissions | [Yes], delete needs `system:user:delete` | [No], root only | [No], root only | [No], import needs root | [Yes], by editing the share |
| Control plane root (`system`) | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [Yes], through import | [Yes] |
| Shared user | [No] | [No] | [No] | [Yes], its own record | [No] | [No] | [Yes], its own attributes through `/users/me` | [Yes], its own | [No] | [No] | [No] |
| Resource file author | [Yes], declared | [Yes], declared | [Yes], declared | [No] | [No] | [Yes], declared | [Yes], declared users | [No] | [No] | [Yes] | [Yes], by editing the file |
| Import caller (root or management API key) | [Yes] | [Yes] | [Yes] | [No], through import | [No], through import | [Yes] | [Yes] | [No], through import | [Yes], root only | [Yes] | [Yes], by replacing the share |
| MCP agent | [No] | [No] | [No] | [Yes], as its caller | [No] | [Yes], `update_role_assignments` with `org`, `update_group_memberships` with `org:group:update` | As its caller, refused for shared users | [No] | [No], root only | [No], `import_configuration` needs root | [No], ROL-1036 |
| Holder of a trusted issuer's token, when configured | As its claims state (01.17) | As its claims state | As its claims state for roles that confer nothing; other roles need stored permissions or root `system` (01.17) | As its claims state | As its claims state | As for mandating roles | As its claims state | As its claims state; `GET /users/me/ous` finds no user for a subject with no local account | As its claims state | As its claims state | As its claims state |
| Relying party or resource server | [No] | [No] | [No] | [Yes], the claims of tokens issued to it | [No] | [No] | [No] | [No] | [No] | [No] | [No] |

A stolen administrator token carries the administrator's row until it expires (`jwt.validity_period` 3600 s) or is revoked, which the gate sees within 60 s. The gate accepts any self-issued `at+jwt` that carries the permission and an `ouId`, whatever application it was issued to, because it checks the audience only when `server.security.rest.audience` is set, and it ships unset. When an operator configures `server.security.trusted_issuer`, the gate accepts that issuer's tokens too and takes their `sub`, `ouId` and `scope` as given (01.17). On the data plane, the gate refuses a token that names no unit (`LacksOrganizationUnit`) on any non-public route that needs a permission, unless the token carries root `system`. A route that needs no permission, such as `/users/me/**`, returns before the check, and a public path such as `/flow/execute` or `/mcp/**` leaves the decision to its service. So any token naming the user reaches `GET /users/me/ous`, a delegated `act` token included, and the MCP server applies the same unit check to every tool call (`toolPermissionMiddleware`). On a data plane, user permissions sit under the unit-bounded `org` root and are confined to the unit the token names, while the root `system` reaches all units; a control plane uses `system:user:view` and `system:user:update` across the deployment.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Organization unit hierarchy | `GetAncestorOUIDs` decides direct children, roots and the visibility evaluation; `DescendantOUIDs`, `RootOUIDs` and `AllOUIDs` list reach candidates. A move changes visibility with no sharing write (07.6) |
| System authorization (`backend/internal/system/sysauthz`) | Confines a data plane caller to the unit its token names (`ouMembershipPolicy`); the grant check compares a role's permissions with the caller's (`CanGrantMembership`). A control plane uses deployment-bounded authorization |
| Role sharing | Decides whether a role is visible in the initiating and reached units; owned by the role sharing feature (#6200), which has no model |
| Flow engine system flows | Runs the revocation flows; bound only on a data plane (`sharing.SetSystemFlowProvider` in `backend/cmd/server/servicemanager.go`), so a control plane change revokes nothing until a data plane applies it |
| Revocation service (`backend/internal/oauth/oauth2/revocation`) | Writes criteria in one batch, refused above `max_entries_per_change`; each row lives for the token family lifetime plus leeway (`criterionExpiry`). The authorization server reads it directly; the gate reads a snapshot refreshed every 60 s |
| Cache backend | Per node and in memory by default; Redis `Clear` is a no-op (`redisCache.Clear` in `backend/internal/system/cache/redis_cache.go`), and the sharing framework invalidates only through `Clear` (#5462) |
| Event bus (`backend/internal/system/eventbus`) | Built at startup; `audit.enabled`, which ships true, subscribes the stdout audit sink (`defaultaudit.Initialize`). Publication is best effort (`eventbus.TryPublish`), and a subscriber's 1024-event queue drops events when full. Owned by the eventing and audit model (#6297) |

## Threats and mitigations

### Out-of-scope interactions and risks

- A caller authorized to share is the trust input: this model analyses what an authorized administrator can then cause in other units, and what a reached unit can and cannot do with what it is given. Direct database writes to `RESOURCE_SHARING_POLICY*`, `ROLE_ASSIGNMENT` or `REVOCATION_CRITERIA` bypass every control here; database access control is the operator's.
- What a relying party does with a token issued to a shared user, beyond what revocation and introspection report. Deployment-wide shares (`allUnits`, `otherTreeRoots` mode `all`) are an operator decision, available only through files and imports; this model rates who can create them (06.1), not whether a deployment should.
- Visibility of shared resources is cached per node, so a change reaches other nodes after the cache period. Owned by the cache invalidation issue, #5462.

### Interactions

#### 01: Owner-unit administrator shares a user, or changes or removes the share

**Description**

`POST /users/{id}/sharing-policies` creates the owner's policy; `PUT` and `DELETE` on `/sharing-policies/{policyId}` change or remove it. The gate requires `org:user:update` for writes and `org:user:view` for reads. The service reads the user as the runtime to find its owner and authorizes `ActionUpdateUser` against the initiating unit, the owner unless the body names another, with an empty resource ID. It checks no account state: a suspended user can be shared.

Checks, in order (framework codes surface as USR-1029):
- handler, before the service: unknown field (USR-1001), deployment-wide reach on create (USR-1037);
- service: absent user (USR-1003), declared user or file-only store (USR-1025), deployed user (USR-1044), declared policy (USR-1033), another user's policy ID (USR-1030);
- framework: second policy for the unit (USR-1031), target not a direct child (SHR-1004), cross-tree reach from a non-root (SHR-1006), stale version (USR-1032), section turned blanket (SHR-1024).

The write, its mandated roles and the cleanup of each unit that lost the user run in one config database transaction; the revocation runs [around it](../resource-sharing/spec.md#revoking-around-a-change), in phases (Interaction 07). A request that reaches the service attempts to publish its `user.sharing_policy.*` event whatever the answer; one refused by the gate or the handler publishes nothing, and neither does a delete of a policy that is not the user's (204).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Owner-unit administrator, through the Console or the API | API gate, user handler and service, sharing framework | `RESOURCE_SHARING_POLICY` and its unit and overlay rule tables, reshares beneath, audit events |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Owner-unit admin
  participant G as API gate
  participant H as userHandler
  participant U as userService
  participant S as sharingService
  participant D as Config DB
  A->>G: POST /users/{id}/sharing-policies
  alt token lacks org:user:update or names no unit
    G->>A: 403, no audit event
  else permission held
    G->>H: decode the body
    alt unknown field or deployment-wide reach
      H->>A: 400 USR-1001 or USR-1037, no audit event
    else decoded
      H->>U: CreateSharingPolicy(userID, request)
      alt user absent, unit not the caller's, or user declared or deployed
        U->>A: 404 USR-1003, 403, or 400 USR-1025 or USR-1044
      else allowed
        U->>S: CreatePolicy(user, owner, request)
        alt not a direct child, other tree refused, or a policy exists
          S->>A: 400 USR-1029 or 409 USR-1031
        else valid
          S->>D: insert policy, apply mandates, in one transaction
          U->>A: 201 policy
        end
      end
      U->>U: TryPublish user.sharing_policy.create
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | A policy names the user and the units it reaches; it carries no credential |
| Communication medium | [M-NT], [M-DB] | Over the network to the API, then to the config database |
| Transport security | [TLS] | Minimum TLS version comes from server configuration |
| Authentication | Access token naming a unit: self-issued, or from the trusted issuer when one is configured (01.17) | A self-issued token's audience is checked only when `server.security.rest.audience` is set; a trusted issuer's token is checked against that issuer's configured audience. Root `system` needs no unit |
| Accessibility | [Restricted] | Permission-gated management API |
| Authorization and Access Control | `org:user:update` in the initiating unit; root `system` reaches all units | The resource ID is left empty, so a user cannot share themselves |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 01.1 | [Elevation of Privilege] | An administrator of another unit writes, edits or deletes the owner's policy, or another unit's reshare, through the sharing policies API | [No] | `createSharingPolicy` in `backend/internal/user/service.go` authorizes `ActionUpdateUser` against the initiating unit, for a token naming that unit. Update and delete authorize against the stored policy's initiating unit, not the body. Naming another unit as `initiatingOuId` is that unit's reshare (02.1) |
| 01.2 | [Elevation of Privilege] | A signed-in user shares their own record into other units through the sharing policies API, relying on the self-service rule that lets a user act on itself | [No] | The gate requires `org:user:update` on these routes, and `checkSharingAccess` in `backend/internal/user/service.go` passes an empty resource ID, so the resource-owner rule does not grant the call |
| 01.3 | [Lateral Movement] | The owner-unit administrator reaches a grandchild, a sibling, an ancestor, or a unit below another tree's root in one step | [No] | `validateChildTarget` in `backend/internal/sharing/service.go` refuses a target whose nearest ancestor is not the initiating unit (SHR-1004), and `validateRootTarget` a non-root or the unit's own root. A cascading reach stays beneath the initiating unit; each further level is that unit's own reshare (Interaction 02) |
| 01.4 | [Lateral Movement] | A root administrator shares a user into another tree's root with `otherTreeRoots`. The receiving organization neither consents nor can withdraw, and the user can sign in to its applications that admit shared users | [Yes] | **Accepted.** This is the framework's business-to-business case. The owner alone states the section (`buildSections`), from a root unless `resource_sharing.allow_child_ou_cross_tree_sharing` is set (false by default); the named root is reached and no further, no roles can be mandated there (USR-1039), and mode `all` is refused on the API (USR-1037). Recorded as a residual |
| 01.5 | [Elevation of Privilege] | An administrator creates a deployment-wide share through the API, reaching all units or all other trees, including units created later | [No] | `HandleSharingPolicyPostRequest` refuses `IsDeploymentWide` requests (USR-1037), and `validateEdit` in `backend/internal/sharing/policy_engine.go` refuses an edit that turns a section into a blanket one (SHR-1024). Such shares come from files and imports (06.1) |
| 01.6 | [Tampering] | Two administrators edit the same share at once and one silently overwrites the other, re-granting a unit the other had removed | [No] | An edit carries the version it read, and `ReplacePolicyContents` in `backend/internal/sharing/store.go` updates the row at that version (USR-1032, 409). Concurrent creates collide on the table's unique constraint. A `DELETE` carries no version and can take access away, not grant it. A root import replays at the stored version (`replayPolicies`) and wins over a concurrent edit, whose `PUT` then answers 409 |
| 01.7 | [Process Risk] | A `PUT` replaces the whole policy, so a body that omits a unit takes the user from it, removes the reshares beneath it and revokes the user's tokens there | [No] | Replacement is the API's contract, and what a body omits is the saving administrator's own choice. `validateEdit` refuses a body written against an older version (USR-1032), so a stale copy cannot drop a unit a newer edit added. The Console asks before a change of access kind; removing a named unit asks nothing |
| 01.8 | [Information Disclosure] | A caller holding `org:user:view` or `org:user:update` in any unit tells an existing user ID from an absent one, and a user's policy ID from any other, by the status code | [Yes] | **Bounded.** An absent user answers 404 (USR-1003) before authorization and an existing one 403; a policy ID answers the same way (USR-1030), as does `GET /users/{id}`. `requireSharing` reads the user first to find the unit to authorize against; authorizing first is possible where the unit can be resolved another way. IDs are UUIDs, and these routes list none to a caller outside the user's units. A read probe writes no audit event. ThunderID does not rate-limit. Recorded as a residual |
| 01.9 | [Denial of Service] | An administrator sends a policy body of many megabytes, or with hundreds of thousands of units or roles, and the server reads it whole and resolves each entry before refusing | [Yes] | **Open.** The caller must hold `org:user:update`. `DecodeJSONBodyStrict` in `backend/internal/system/utils/http_util.go` sets no size cap, and nothing caps the units or the roles in one rule, each of which costs reads. Cap bodies at the ingress meanwhile (tracking: to file, one issue for the JSON body cap with the App-native SSO threat model, 01.6). Recorded as a residual |
| 01.10 | [Repudiation] | After an incident, an investigator cannot tell which units a share reached, which roles it mandated, or what an edit changed | [Yes] | **Accepted.** `user.sharing_policy.*` events carry the actor, the client, the policy ID, the outcome and, on a success or a denial, the user (`publishSharingPolicyEvent`), but no sections, units, roles or before and after (`auditedEvents` in `backend/internal/system/eventbus/audit/events.go`). They are attempted for requests that reach the service, and publication is best effort. Not yet implemented (tracking: #5591). Recorded as a residual |
| 01.11 | [Tampering] | The user is moved to another unit or project after its shares were issued, so policies decided by the old owner keep sharing it from the new one | [No] | `updateUser` in `backend/internal/user/service.go` refuses a change of unit or project for a user holding any policy, reshares included (USR-1038, 409). SCIM keeps the user's unit on replace and goes through the same service |
| 01.12 | [Tampering] | A data plane administrator writes the owner's share of a user that a resource file declares or a control plane deployed, and the next restart or publish reverts or conflicts with it | [No] | In `backend/internal/user/service.go`, create refuses a declared or deployed user (`checkUserMutable`: USR-1025, USR-1044); update and delete refuse a deployed user (`refuseManaged`) and a declared policy (USR-1033). A reached unit may still reshare, since that decision is its own |
| 01.13 | [Denial of Service] | The Console turns a change between named units and all child units into `DELETE` then `POST`, so the user is unshared in between, tokens are revoked in units the new policy reaches too, and a failed `POST` leaves the user unshared | [Yes] | **Accepted.** It costs availability, not access. The two requests come from the Console (`useSaveSharingPolicy`), not the API; the over-revocation is documented in the Unsharing section of `token-revocation.mdx`. Recorded as a residual |
| 01.14 | [Lateral Movement] | A user of one project is shared into a unit of another project, whose administrators read it and build on it | [Yes] | **Accepted.** A project groups users for management on a control plane and bounds no share: `backend/internal/sharing` checks tree position, not the project, and a data plane cannot check one. `docs/content/key-concepts/projects.mdx` says sharing works between units, not projects. Recorded as a residual |
| 01.15 | [Operational Risk] | After a stolen administrator token or a bad import shares many users or mandates administrator roles, the responder has no single action that withdraws them | [Yes] | **Accepted.** No setting turns sharing off, and policies are listed and removed per user. Deleting an owner policy cascades to its reshares and mandates and revokes tokens that state their unit (07.1); an import with `sharingRemovals` removes many policies in one call. Tokens that state no unit live up to 3600 s, and their refresh grant up to 86400 s (07.2). Recorded as a residual |
| 01.16 | [Repudiation] | Reshares that an owner's edit removes, mandated assignments, declared loads and the policies an import writes leave no audit event of their own | [Yes] | **Accepted.** `cleanUpLostVisibility` and `ApplyMandatedAssignments` publish nothing, a declared load publishes nothing, and an import attempts one `configuration.import` event for the whole document, reporting the reshares it removed in `removedSharing`. Not yet implemented (tracking: #5591). Recorded as a residual |
| 01.17 | [Spoofing] | A token from a configured trusted issuer, carrying `org:user:update` and an `ouId`, writes or removes a sharing policy, so that issuer decides who the caller is, for which unit and with what permissions | [No] by default; configuring a trusted issuer is the operator's choice | `verifyToken` in `backend/internal/system/security/jwt_authenticator.go` accepts only this server's issuer and `server.security.trusted_issuer.issuer`, which ships empty. When set, that issuer's tokens are verified against its JWKS, audience and `required_claims`, and their `sub`, `ouId` and `scope` are taken as given. A mandate still needs stored role assignments (`requireCoverage` in `sysauthz/grant.go`), or root `system` in the token. ThunderID revokes such a token only by `jti` or token family. Configure only an issuer trusted for all three claims (guidelines) |

#### 02: A unit the user reaches reshares it onward

**Description**

A reached unit creates its own policy with `initiatingOuId` set to itself; the service authorizes `ActionUpdateUser` against that unit. The framework requires that the unit sees the user, read uncached (`resolveVisibility`, SHR-1005), and that it is a frontier unit (`requireFrontierUnit`, SHR-1017). A reshare states only `childUnits`, targets the unit's direct children, and its terms are narrowed against what the unit itself holds (`materializeRules`, SHR-1008), so a unit that holds a mandate reshares roles from it alone (02.2).

Through the API, the reached unit that wrote a reshare, or a root administrator, edits or deletes it; an owner's edit that takes the unit away, and an import, can remove it. A reader in the owning unit lists all policies of the user; any other reader lists the policies its own units wrote (`ListReadablePolicies`). When the owner's edit takes units away or the owner deletes its policy, the cleanup removes each reshare whose initiating unit lost the user, in the same transaction (revocation: Interaction 07).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator of a reached unit | User service, sharing framework | The reshare policy, its parent link, mandated rows in the grandchild units |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Reached-unit admin
  participant U as userService
  participant S as sharingService
  participant D as Config DB
  C->>U: POST /users/{id}/sharing-policies with initiatingOuId C
  alt caller not confined to C
    U->>C: 403
  else authorized
    U->>S: CreatePolicy(user, owner, request)
    alt C does not see the user
      S->>C: SHR-1005 as USR-1029
    else C is not a frontier unit
      S->>C: SHR-1017 as USR-1029
    else target not a child of C, or terms wider than C holds
      S->>C: SHR-1004 or SHR-1008 as USR-1029
    else valid
      S->>D: insert reshare with its parent policy
      S->>C: 201 policy
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | As 01 |
| Communication medium | [M-NT], [M-DB] | As 01 |
| Transport security | [TLS] | As 01 |
| Authentication | Access token naming the reached unit, self-issued or from the trusted issuer | As 01 |
| Accessibility | [Restricted] | Permission-gated management API |
| Authorization and Access Control | `org:user:update` in the reached unit, plus the framework's visibility and frontier rules | The owner's say over a reshare is the reach of its own policy |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 02.1 | [Elevation of Privilege] | A reached unit widens its own access through a reshare: to a sibling, its parent, another tree or all units, or past its children | [No] | `buildSections` in `backend/internal/sharing/service.go` keeps `allUnits` and `otherTreeRoots` for the owner, targets stay one hop beneath the initiating unit (01.3), and `requireFrontierUnit` refuses a unit that is not a frontier. A reshare written through the sharing policies API leaves the owner's policy as it is |
| 02.2 | [Elevation of Privilege] | A reached unit reshares the user with wider terms than it was given, such as roles its own mandate did not include | [No] for a unit that holds a mandate | `materializeRules` in `backend/internal/sharing/service.go` folds each requested rule against the initiating unit's effective rules, read uncached, and refuses a widening (SHR-1008). The owner's later narrowing clamps the rules of every stored reshare again; a reshare written during that narrowing is 02.7. A reshare by a unit that holds no mandate is an accepted limit. Each mandated role also passes the role service's reach check (`requireRoleInOU`, ROL-1035) |
| 02.3 | [Process Risk] | The owner cannot share a user with a unit while forbidding that unit to pass it on, so the user and its profile reach units the owner did not name | [Yes] | **Accepted.** A frontier unit may reshare one level down, and no term forbids it. The owner's alternatives, `subtree` or `childUnits` mode `all`, leave no frontier but reach everything beneath. The owner lists each reshare and can remove the frontier unit's access, which cascades. Recorded as a residual |
| 02.4 | [Tampering] | The owner takes units out of its share, or deletes it, and silently removes reshares that child units made, revoking tokens in the units those reached, with no confirmation | [Yes] | **Accepted.** A reshare stands on its initiating unit's visibility, so an API or import change cannot leave it behind (`cleanUpLostVisibility`); a declaration changed between starts runs no cleanup (06.4). An import reports the reshares it removed in `removedSharing`; the API and the Console do not, and no event names them (01.16). Recorded as a residual |
| 02.5 | [Tampering] | A unit creates a reshare at the moment the owner removes the policy that covers it, and the reshare survives the cleanup. When the owner shares the user with that unit again, the old reshare takes effect, on terms the owner did not review | [Yes] | **Open.** `buildPolicy` checks the initiating unit's visibility before the insert transaction, and no lock serializes it with the owner's delete. A surviving reshare confers nothing while the unit that wrote it is unreached (`evaluateChain` in `backend/internal/sharing/policy_engine.go`), and the owner lists it. The window is one write. The fix is to serialize the reshare's write with the owner's delete and edit, for example by locking the covering policy's row in the write transaction and building the reshare inside it; a re-check alone takes no lock (tracking: to file). Recorded as a residual with 02.7 |
| 02.6 | [Information Disclosure] | A reader in the owning unit lists the reshares of its user, and so learns which units exist beneath a reached unit, another organization's root included, and which roles are mandated there | [Yes] | **Accepted.** `ListReadablePolicies` returns all policies of the user to a reader in the owner, which is the owner's lever in 02.3. A policy carries unit IDs and role IDs, not names (`PolicyResponse`). Recorded as a residual |
| 02.7 | [Elevation of Privilege] | A unit creates or widens a reshare at the moment the owner narrows the policy that covers it, and the reshare keeps terms the owner has just taken away, such as a mandated role | [Yes] | **Open.** `buildPolicy` folds the reshare's rules against the unit's ceiling before the write transaction, and `rematerializeDependents` clamps only the reshares already stored, so a reshare written just after the owner's edit carries the old ceiling. Each role still passes the reach check (`requireRoleInOU`), the owner lists the reshare with its rules, and the next edit to a policy of that user clamps every reshare again. The window is one write. The fix is 02.5's (tracking: to file). Recorded as a residual with 02.5 |

#### 03: Mandating roles at share time

**Description**

A share may carry `overlayRules.roles` with `editable: false` and a fixed `value` on a child unit it names with reach `unit`. Before the write, the service checks that the initiating unit sees each role (`ValidateMembers`). In the policy's transaction, `ApplyMandatedAssignments` checks that the reached unit owns each role or is shared it (`requireRoleInOU`, ROL-1035), runs the grant check for each role the write adds (`CanGrantMembership`, SAZ-4030), and writes `ROLE_ASSIGNMENT` rows tagged with the policy ID, whatever the role's own `assignments` rule says.

Removing a role from the rule, the unit from the policy, or the policy deletes its rows, and a dropped role that the user holds there no other way is revoked (07.1). The reached unit cannot remove a mandated row, and a mandated role cannot be unshared or deleted (03.2). Declared mandates are applied once roles load, as the runtime. At startup, `reconcileMandatedAssignments` drops mandates whose policy is gone or whose role no longer reaches the unit.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Owner-unit administrator, or the administrator of a reached unit that reshares | User sharing declaration, role assignment service, grant check | `ROLE_ASSIGNMENT` rows in the reached unit, and the permissions they confer in tokens issued there |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Initiating-unit admin
  participant S as sharingService
  participant H as userSharingDeclaration
  participant R as roleAssignmentService
  participant Z as Grant check
  participant D as Config DB
  A->>S: policy with roles on named child C
  S->>H: ValidateMembers(roles, initiating unit)
  alt rule off a named unit, not fixed, or role unseen by the initiating unit
    H->>A: USR-1039, USR-1040 or ROL-1035
  else valid
    S->>D: write policy
    S->>H: OnPolicyWritten(policy)
    H->>R: ApplyMandatedAssignments(policy, user, C to roles)
    R->>R: requireRoleInOU(each role, C)
    alt role not owned by or shared with C
      R->>A: ROL-1035, whole write rolled back
    else each role reaches C
      R->>Z: CanGrantMembership(each added role)
      alt grant check refuses
        Z->>A: SAZ-4030, whole write rolled back
      else allowed
        R->>D: add mandated rows, drop removed ones
        R->>S: revocations for dropped roles
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Which roles a user holds in a unit |
| Communication medium | [M-IN], [M-DB] | In process to the role service, in the policy's config database transaction |
| Transport security | [Not Encrypted] | In-process call inside the trust boundary |
| Authentication | Inherited from the policy write | The caller is the administrator who saved the policy |
| Accessibility | [Restricted] | Reached only through a policy write |
| Authorization and Access Control | `org:user:update` in the initiating unit, plus the grant check for each role a write adds | No role management permission is needed |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 03.1 | [Elevation of Privilege] | A blanket share carries roles, so the units beneath, including ones created later, hold the parent's roles, or a share offers the child a choice of roles | [No] | `requireFixedRolesOnNamedUnits` in `backend/internal/user/sharing.go` refuses a roles rule anywhere but a child unit named with reach `unit` (USR-1039) and one that is not a fixed list (USR-1040) |
| 03.2 | [Tampering] | The reached unit removes a mandated assignment, or the role's owner unshares or deletes the role, to escape the mandate | [No] | `requireDirectRemoval` in `backend/internal/role/assignment_service.go` refuses a mandated row (ROL-1036), also through the MCP `update_role_assignments` tool and import deletions; a role unshare is refused while a share mandates it (ROL-1037; the race is 03.8), and so is a delete (ROL-1039) |
| 03.3 | [Elevation of Privilege] | A parent-unit administrator gives its own user, itself included, standing administration of a child unit, which the child can neither remove nor reduce | [Yes] | **Accepted.** This is mandatory access delegation: a mandate is written whatever the role's `assignments` rule says (`ApplyMandatedAssignments`). The role must reach the child (`requireRoleInOU`, ROL-1035), each role a write adds passes the grant check (`CanGrantMembership`), only named child units carry roles (03.1), and the child sees the read-only assignment. Deployments that treat child units as separate tenants restrict `org:user:update` in parent units. Recorded as a residual |
| 03.4 | [Elevation of Privilege] | A resource file declares a share whose mandates are applied at startup as the runtime, with no grant check, so whoever writes the file grants any role the units can see | [No] | A resource file is the operator's, trusted as for other declared types, so which roles it mandates is the operator's choice. `setRoleAssignments` in `backend/internal/user/sharing.go` still runs the role checks (ROL-1035); the grant check alone is skipped for the runtime (`shortCircuitGrant`). An import needs root `system` or the management API key (06.1) |
| 03.5 | [Elevation of Privilege] | A mandate whose role stopped reaching the unit, or whose policy is gone, is dropped by the startup reconcile, but tokens carrying the role's permissions there stay valid | [Yes] | **Open.** This arises from file or import changes, deleted units and the race in 03.8. `reconcileMandatedAssignments` logs a warning per drop and revokes nothing. Access tokens live 3600 s, and the refresh grant re-authorizes scopes against current assignments. The reconcile should revoke as the API path does (tracking: to file). Recorded as a residual |
| 03.6 | [Elevation of Privilege] | Roles mandated in a child unit appear in a token the user obtains for an application of another unit | [No] when the flow decides the unit before `Authorization` | With a decided unit, the `Authorization` step passes it to the evaluation (`backend/internal/flow/executor/authz_executor.go`), which counts assignments made in that unit alone. A step placed before the unit is decided counts assignments made in all units: that order is the flow designer's choice, rated in the OU-bounded sign-in and org switch threat model, 03.4 |
| 03.7 | [Tampering] | A policy is written but its mandated assignments fail, or the reverse, leaving a share without its roles or roles from a refused share | [No] | The policy write and `ApplyMandatedAssignments` share one config database transaction (`Transact` in `backend/internal/system/transaction/transactioner.go` joins the open one), and a refusal rolls both back |
| 03.8 | [Tampering] | The role's owner unshares a role from child C while an administrator saves a share mandating the same role in C. Both commit, and the user holds in C a role C can no longer see | [Yes] | **Open.** The unshare checks committed mandated rows before it is refused (ROL-1037), and `requireRoleInOU` checks the role's reach before the share commits; no lock serializes the two. The window is one write on each side. The role's permissions reach tokens in C until the startup reconcile drops the row (03.5). The fix is a re-check under a lock (tracking: #6237). Recorded as a residual |
| 03.9 | [Elevation of Privilege] | An administrator mandates a role it can grant today and later loses that permission, is suspended or is deleted. The mandate, and any reshare it wrote, stays in force | [Yes] | **Accepted.** `CanGrantMembership` runs when a write adds a role (`syncMandatedAssignments`) and not again. A policy belongs to its initiating unit, not to the person who saved it, and nothing re-evaluates it when that person's access changes. Recorded as a residual |

#### 04: A unit reads and acts on a user shared into it

**Description**

`GET /users/{id}` refused in the user's owning unit falls back to the unit the caller is confined to, when the user is shared there. `GET /users/{id}?ouId=` first authorizes `ActionReadUser` on the named unit (`GetUserInOU`), then reads the user. If the unit does not own the user, it asks the framework, as the runtime, whether the user is visible there. For a caller allowed to read in that unit, an unshared user and an absent user both answer 404 (USR-1003). A shared user is returned with `isOwnedByOU: false`.

`GET /users?filter=ouId eq` lists the users the unit owns, then those shared into it, and `GET /users/{id}/overlay-rules?ouId=` answers the terms a unit holds the user on. SCIM and the MCP `get_user` tool read through the same `GetUser`. The reached unit may add the user to its groups and assign it its roles, each checked against the user's visibility there. Visibility answers are cached per resource and unit and cleared on each policy write; sign-in eligibility reads the reach uncached.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrator of a reached unit, SCIM and MCP clients as that administrator | User service, sharing framework, visibility cache | The user's profile, account status and verified attributes; the unit's own groups and role assignments |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Reached-unit admin
  participant U as userService
  participant S as sharingService
  participant E as Entity store
  C->>U: GET /users/{id}?ouId=C
  alt caller may not read users in C
    U->>C: 403
  else allowed
    U->>E: getUserEntity(id)
    alt absent
      U->>C: 404 USR-1003
    else owned by C
      U->>C: 200 user under C, isOwnedByOU true
    else owned elsewhere
      U->>S: IsVisible(user, C) as runtime
      alt not visible in C
        U->>C: 404 USR-1003
      else shared into C
        U->>C: 200 user under C, isOwnedByOU false
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The full profile: contact attributes, verified attributes, account status with its operator note, last sign-in time |
| Communication medium | [M-NT], [M-DB] | As 01, and the entity database |
| Transport security | [TLS] | As 01 |
| Authentication | Access token naming the reading unit, self-issued or from the trusted issuer | As 01 |
| Accessibility | [Restricted] | Permission-gated management API |
| Authorization and Access Control | `org:user:view` in the reading unit, plus the user's visibility there | Writes need the owner's unit |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 04.1 | [Elevation of Privilege] | An administrator of a reached unit, or an MCP agent or SCIM client working for it, changes the shared user's contact attributes, credentials or account state, or deletes it, taking over the identity in all units | [No] | `updateUser`, `updateUserAttributes`, the credential write check and `deleteUser` in `backend/internal/user/service.go` authorize in the owning unit and answer USR-1045 (`sharedUserRefusal`); lifecycle changes authorize against the owner (`identityGovernanceService.authorize`). SCIM and the MCP `update_user` tool call the same service |
| 04.2 | [Information Disclosure] | An administrator reads a user that is not shared into its unit, or the terms it is held on, or tells an unshared user from an absent one through `?ouId=` | [No] | `GetUserInOU` in `backend/internal/user/service.go` authorizes on the named unit before reading, and answers an unknown unit, an unshared user and an absent user alike with USR-1003. `ResolveSharingOverlay` authorizes in the owner or the named unit. The plain read's 403 against 404 is 01.8 |
| 04.3 | [Privacy Risk] | Each unit a user reaches, including another tree's root and units reached through reshares, reads the user's whole profile, with no per-unit minimization | [Yes] | **Accepted.** The owner chose the share, and the reached unit cannot change what it reads (04.1). Users declare the `roles` field alone to the framework (`backend/internal/user/sharing.go`), so no per-unit term narrows attributes, as OWASP ASVS 5.0 V8.2.3 would ask. Recorded as a residual |
| 04.4 | [Elevation of Privilege] | After the user is unshared from a unit, the groups and role assignments that unit gave it stay in place, and return in force if the user is shared there again | [Yes] | **Open.** The user declaration implements no `OnVisibilityLost`, so `cleanUpLostVisibility` removes nothing the unit built. The user cannot sign in to a unit it no longer reaches (`entityEligibleOUs` in `backend/internal/ou/provider.go` reads the reach uncached), and its tokens there are revoked (07.1). Until fixed, the unit removes them by hand (tracking: #6051). Recorded as a residual |
| 04.5 | [Information Disclosure] | Responses carrying a shared user's profile, or a user's units, are stored by a browser or an intermediary and read later by someone else | [Yes] | **Open.** `WriteSuccessResponse` sets no `Cache-Control`. A shared cache does not reuse a bearer-authenticated response (RFC 9111 §3.5), so the exposure is the browser's cache on a shared machine (tracking: to file, one issue for `no-store` with the App-native SSO threat model, 01.7). Recorded as a residual |
| 04.6 | [Information Disclosure] | Each unit a user is shared into, another organization's root included, reads the internal note the owner's administrator wrote on the user's suspension | [Yes] | **Accepted.** A suspension stops the user in every unit it is shared into, so those units' administrators see the reason, and only an administrator who may update the user in its owning unit can suspend it, so the note is always the owner's. The note is at most 100 characters. `withoutOperatorNote` in `backend/internal/user/handler.go` strips it from `/users/me` responses alone, so a shared read returns it. Recorded as a residual |
| 04.7 | [Privacy Risk] | Each unit a user reaches, another organization's root included, sees the same user ID, in reads and as the subject of tokens issued there, so two organizations can correlate the user | [Yes] | **Accepted.** Sharing exposes one identity without copying it, so the identifier is the same by design; the server issues public subject identifiers (`defaultAllowedSubjectTypes`) and no pairwise ones (NIST SP 800-63C). Recorded as a residual |

#### 05: Listing the units a user reaches

**Description**

`GET /users/{id}/ous` lists the unit a user lives in and the units it is shared into, for root administrators: the gate maps `GET /users/*/ous` to the root permission, listed before `GET /users/**`. The service lists the reach from the store (`ListResourceSharedOUIDs`), reads each unit as the runtime, and pages in memory.

`GET /users/me/ous` lists the same for the token's subject. It needs no permission, takes no user ID, accepts no `scope` other than `siblings` (USR-1036), and reports the token's unit as current. Neither route reads the visibility cache.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Root administrator, or the signed-in user through any token naming it | User service, sharing framework, organization unit service | The list of units, with names, handles and logos |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant P as Caller
  participant G as API gate
  participant U as userService
  participant S as sharingService
  P->>G: GET /users/{id}/ous
  alt token lacks root system
    G->>P: 403
  else root
    G->>U: GetUserOrganizationUnits(id)
    U->>S: ListResourceSharedOUIDs(user)
    U->>P: 200 page of units
  end
  P->>G: GET /users/me/ous
  G->>U: GetAccessibleOrganizationUnits(subject of the token)
  alt scope given and not siblings
    U->>P: 400 USR-1036
  else no scope, or siblings
    U->>S: ListResourceSharedOUIDs(subject)
    U->>P: 200 page of units, current unit
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Where a user has access across the organization, and other organizations' unit names |
| Communication medium | [M-NT], [M-DB] | As 01 |
| Transport security | [TLS] | As 01 |
| Authentication | Access token, self-issued or from the trusted issuer | `/users/me/ous` accepts a delegated `act` token, and finds no user for a trusted issuer's subject that has no local account |
| Accessibility | [Restricted] | A token is required on both routes |
| Authorization and Access Control | Root `system` for `/users/{id}/ous`; the subject itself for `/users/me/ous` | The self-service route takes the user from the token |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 05.1 | [Information Disclosure] | An administrator confined to one unit lists where any user has access across the deployment, or a signed-in user lists another user's units through the self-service route | [No] | `apiPermissionEntries` in `backend/internal/system/security/permissions.go` maps `GET /users/*/ous` to the root permission ahead of `GET /users/**`, and matches `GET /users/me/**` first. `GetAccessibleOrganizationUnits` takes the user from the token's subject and accepts no user ID |
| 05.2 | [Information Disclosure] | A token the user granted to any application, or a delegated token an agent holds, lists the units the user reaches, with names and logos of other organizations | [Yes] | **Accepted.** It is the user's own data, and the gate checks no audience by default. Operators who must keep it from third-party applications set `server.security.rest.audience` (tracking: #4262; today it cannot differ from the MCP server's). Recorded as a residual |
| 05.3 | [Denial of Service] | A signed-in user whose share reaches a large subtree repeats the listing, and each call reads each reached unit before paging | [Yes] | **Bounded.** The work is the size of the user's reach, which an administrator set; a page is at most 100, but the reach is computed before paging (`accessibleOUs`), and caching it per user would cut the cost. Limit `/users/me/ous` at the ingress. Recorded as a residual |
| 05.4 | [Information Disclosure] | The listing keeps showing a unit after the user was unshared from it, sending the user to an organization switch that fails | [No] | `ListResourceSharedOUIDs` in `backend/internal/sharing/service.go` reads the policies from the store on each call and confirms each candidate with `evaluateChain`; it does not consult the visibility cache |

#### 06: Declared, exported, imported and published sharing

**Description**

In `declarative` and `composite` user store modes (`user.store` ships `composite`), user files may carry `sharingPolicies`, loaded after the declared users. They are decoded strictly, need a policy ID, pass the same `buildPolicy` checks as the API, run as the runtime, and may state `allUnits` and `otherTreeRoots` mode `all`. A failure stops startup.

`POST /export` (root) writes all policies of a user, reshares included. `POST /import` (root or the management API key) replays a user's policies after the user through `ReplacePoliciesForResource`, in one transaction per user, wrapped in the revocation (Interaction 07). `sharingRemovals` removes the policies a document no longer carries, and `forceSharingEdits` applies an edit the API refuses, without the frontier check. The cleanup then removes the reshares whose initiating unit lost the user; a reshare whose initiating unit keeps the user but is no longer a frontier unit stays (06.6). A control plane sets both when it publishes a version through `POST /import/managed`, which the management API key alone may call and which marks what it writes as deployed.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Resource file author, import caller, control plane | Declarative loader, importer, sharing framework | Declared policies in memory, stored policies, mandated rows, revocation criteria |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant I as Import caller or control plane
  participant G as API gate
  participant M as importService
  participant S as sharingService
  I->>G: POST /import or /import/managed
  alt token lacks root system and no management API key
    G->>I: 403
  else allowed
    G->>M: importUser(document)
    M->>M: create or update the user
    M->>S: ReplacePoliciesForResource(user, policies)
    alt a policy refused
      S->>M: refusal, whole document rolled back
      M->>M: undoUserCreate on create
      M->>I: item failed
    else applied
      S->>S: revokeAround the replay
      M->>I: item succeeded, removedSharing
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Policies and the units they name; exports carry credential placeholders, not values |
| Communication medium | [M-FS], [M-NT], [M-DB] | Files at startup; the import and export APIs over the network |
| Transport security | [TLS] | Files are local |
| Authentication | Root `system` token or the management API key for import; root for export; none for files, which are trusted | The key ships unset. A trusted issuer's token carrying root `system` counts as root (01.17) |
| Accessibility | [Restricted] | Root-only APIs and the deployment's file system |
| Authorization and Access Control | Root permission or file system access | Per-policy unit authorization does not run, since root reaches all units |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 06.1 | [Elevation of Privilege] | A caller without the root permission or the management API key creates a deployment-wide share, writes reshares for units it does not administer, forces an edit, or marks a user as deployed, through import or a file | [No] | The import and export routes map to the root permission (`backend/internal/system/security/permissions.go`), `/import/managed` also requires the management API key (IMP-1008), and the MCP import and export tools resolve to root. The key ships unset and is trusted on the import, variable and secret paths alone; it is a control plane's deploy credential. Files are operator-controlled |
| 06.2 | [Tampering] | A misspelled key in a file or import document, such as `excludedOuId`, is ignored, and the policy shares the user with the very unit it meant to exclude | [No] | Each policy section implements `UnmarshalYAML` through `decodeYAMLStrict` in `backend/internal/sharing/utils.go`, which refuses an undeclared key, merged mappings included (#6132) |
| 06.3 | [Operational Risk] | One invalid declared policy or mandate, such as a role no longer shared with a unit, stops the server from starting | [Yes] | **Accepted.** A declaration that cannot hold is refused rather than half-applied: `user.Initialize` returns the loader's error, which is fatal, and the message names the policy, the user and the unit. Validate files in staging before rollout. Recorded as a residual |
| 06.4 | [Elevation of Privilege] | A declared policy is removed or narrowed in its file and the server restarted, so the user loses units without revocation, and the state those units built stays | [Yes] | **Open.** A declaration changes with its file, outside any sharing write, so `revokeAround` does not run; documented in `token-revocation.mdx`. Access tokens live 3600 s, and a refresh token that states its unit is refused once the user is not eligible there. The API refuses to change a declared policy and an import skips it, so a share that may need revoking is made through the API or an import, not declared. Reshares beneath a changed declaration keep the terms they were clamped to, and a declared unit widened from `unit` to `subtree` keeps its reshare, so the units beneath are covered twice ([#7294](https://github.com/thunder-id/thunderid/issues/7294)). The leftover groups and role assignments are #6051's (04.4); the missing revocation has no issue yet (tracking: to file). Recorded as a residual |
| 06.5 | [Tampering] | An import applies some of a user's policies and fails on another, or creates the user and fails its policies, leaving a half-shared user | [No] | `ReplacePoliciesForResource` in `backend/internal/sharing/service.go` runs the whole document for one resource in one transaction, and `importUser` deletes a user it created when its policies are refused (`undoUserCreate`). Role-mandating shares are replayed in full once the roles exist, so a round trip keeps the mandates |
| 06.6 | [Tampering] | A control plane change takes a user from data plane units without the data plane revoking, or a forced edit leaves reshares the new policy no longer allows | [Yes] | **Open.** The data plane applies a published version through the managed import, where `ReplacePoliciesForResource` and `RemovePolicies` run inside `revokeAround`, forced edits included (#6644), so a unit that loses the user is revoked and its reshares removed. A forced edit skips the frontier check, though: a reshare whose initiating unit keeps the user but is no longer a frontier unit stays, so the units beneath are covered twice and later owner edits are refused (tracking: [#7294](https://github.com/thunder-id/thunderid/issues/7294)). The control plane itself issues no tokens. Recorded as a residual |
| 06.7 | [Tampering] | A file or an import states a policy ID that another user's policy already holds, replacing or shadowing it | [No] | `requireUsableDeclaredID` in `backend/internal/sharing/service.go` refuses a declared ID that the database or another declaration holds; `replayableStoredID` gives an imported policy a fresh ID when another resource's policy holds the one it carries, and answers a conflict when another policy of the same resource does. The API body accepts no ID |

#### 07: Unsharing revokes tokens issued in the unit

**Description**

Each policy edit, delete, import replay and removal runs through `revokeAround` (`backend/internal/sharing/systemflow.go`). The change first runs in a rolled-back transaction, collecting the units that lose the user. A change that loses nothing is kept. Otherwise:
- `system-entity-unshare-pre` runs once for all lost units that saw the user, writing one `subject.ou` criterion per unit, a digest of the subject and the unit, with a cutoff of now;
- `system-mandated-role-removal-pre` runs per dropped mandate, writing `entity.scope.ou` criteria for the role's scopes;
- the change runs again, refused (SHR-1032) if it loses a unit the first run did not plan;
- `system-revocation-post` moves each cutoff past the commit.

A token is checked against the criteria through the unit it states (`OUCriteria`): by the token validator at introspection, userinfo, refresh and exchange; at code, device code and CIBA redemption; and at the gate through a snapshot refreshed each 60 s.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Any sharing change that takes the user from a unit | Sharing framework, flow engine, revocation service | `REVOCATION_CRITERIA`, and access and refresh tokens issued to the user in the lost units |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as sharingService
  participant D as Config DB
  participant F as Flow engine
  participant R as Revocation service
  S->>D: run the change, collect lost units, roll back
  alt nothing lost and nothing required
    S->>D: keep the first run
  else units lost
    S->>F: system-entity-unshare-pre(user, lost units)
    F->>R: RevokeCriteriaBatch subject.ou per unit, cutoff now
    alt over max_entries_per_change
      R->>S: refused, policy kept
    else written
      S->>D: run the change again
      alt it loses a unit not planned
        S->>S: SHR-1032, policy kept, criteria stay
      else committed
        S->>F: system-revocation-post
        F->>R: move the cutoff past the commit
      end
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Criteria are digests of the subject and the unit; no token is stored |
| Communication medium | [M-IN], [M-DB] | In process to the flow engine, then the runtime database |
| Transport security | [Not Encrypted] | In-process call inside the trust boundary |
| Authentication | Inherited from the sharing change | The flows run as system flows |
| Accessibility | [Internal] | No API starts a system flow (07.13) |
| Authorization and Access Control | The sharing change was authorized before the flows run | The flows take their inputs from the framework, not from the caller |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 07.1 | [Elevation of Privilege] | A user unshared from a unit, such as a partner administrator being offboarded, keeps calling that unit's applications and ThunderID's management APIs with access and refresh tokens issued there | [No] for tokens that state their unit | `revokeAround` in `backend/internal/sharing/systemflow.go` writes a `subject.ou` criterion for each unit lost before the change and moves the cutoff after it, so tokens issued up to the commit are refused by the token validator and the gate, and the refresh grant refuses a subject no longer eligible there. Nine scenarios in `tests/integration/sharing/unshare_revocation_test.go` cover it (#7087). This holds while both revocation switches are on, the default (07.7) |
| 07.2 | [Elevation of Privilege] | An application that does not list `ouId` in its token attributes issues tokens that state no unit. After an unshare, those tokens keep working at its resource servers, and their refresh is not checked against the unit | [No] when the application lists `ouId` in both attribute lists, [Yes] by default | **Accepted.** Tokens and codes of an application that does not list `ouId` name no unit and run to their expiry; listing `ouId` is the application administrator's choice. A token that states no unit matches no OU-scoped criterion (`OUCriteria`), and the refresh grant then skips `verifyStillInIssuingOU`. The claim is emitted when the application lists it (`backend/internal/oauth/oauth2/tokenservice/utils.go`). Access tokens live 3600 s and refresh tokens 86400 s, which rotation does not extend (tracking: #6302). Recorded as a residual |
| 07.3 | [Tampering] | A concurrent edit between the dry run and the commit makes the committed change take the user from a unit no pre flow covered, leaving tokens there valid | [No] | The committed run carries the planned units and revocations, and `recordLoss` in `backend/internal/sharing/systemflow.go` refuses anything outside them (SHR-1032, answered as a version conflict). A delete re-reads the policy in its own transaction |
| 07.4 | [Denial of Service] | A pre flow revokes and the change is then refused, leaving the user shared but signed out in those units | [Yes] | **Bounded.** A refusal after the pre flows, from a concurrent edit (SHR-1032) or the entry limit, leaves the policy as it was and the revoked tokens revoked, so the user signs in again and loses nothing else. Documented in `token-revocation.mdx`. Recorded as a residual |
| 07.5 | [Denial of Service] | An administrator cannot unshare a user, or narrow a share carrying roles, because the criteria the change needs exceed the entry limit | [Yes] | **Bounded.** A user writes one criterion per lost unit, so the default limit of 10000 refuses a change that takes it from more than 10,000 units; a dropped mandate writes one for each audience and scope of the role. Criteria do not accumulate: the insert is an upsert on type and value (`backend/internal/oauth/oauth2/revocation/store_constants.go`). The refusal keeps the policy whole. Raise `oauth.revocation.criteria.max_entries_per_change` or narrow in steps (tracking: #7078). Recorded as a residual |
| 07.6 | [Elevation of Privilege] | An organization unit is moved under another parent, which takes users shared into it out of reach or brings it under a parent whose blanket share now reaches it, with no revocation, cleanup or cache clear | [Yes] | **Open.** A move needs the permission to create a unit under the new parent (`updateOUInternal` in `backend/internal/ou/service.go`), which a confined administrator holds for its own unit alone, so moves are in practice root actions. Tokens issued in the unit live to expiry (3600 s). A move should be refused while the unit takes part in sharing (tracking: #7006, #5649). Recorded as a residual |
| 07.7 | [Elevation of Privilege] | A revoked token keeps working where revocation is read late or not at all | [No] at the authorization server while revocation is on, [Yes] wherever revocation is read late or not at all | **Bounded.** Three cases: the gate, for up to the sync interval (60 s); an external resource server that validates locally, until the token expires (3600 s); and all readers when `oauth.token_revocation.enabled` or `server.security.token_revocation.enabled` is false. The authorization server reads the deny-list directly and fails closed (tracking: #6305). Sessions are 07.10. Recorded as a residual |
| 07.8 | [Operational Risk] | A user delete removes the user's policies and then fails to delete the user, leaving it unshared from its units with no unshare revocation, so tokens issued to it in those units stay valid | [Yes] | **Bounded.** `deleteUser` in `backend/internal/user/service.go` removes the policies through `DeletePoliciesForResource`, which `revokeAround` does not wrap, and the entity delete that follows revokes all the user's tokens; the two live in different databases and cannot share a transaction. Until a retried delete succeeds, tokens in the lost units live to their expiry (3600 s). Recorded as a residual |
| 07.9 | [Elevation of Privilege] | An authorization code, a device code or a CIBA request approved in the unit before the unshare is redeemed after it, yielding fresh tokens there | [No] for grants that record their unit | `excludeRevokedScopes` in `backend/internal/oauth/oauth2/granthandlers/utils.go` checks the grant against the OU criteria with the time it was established and answers `invalid_grant`; the code, device code and CIBA handlers call it with the grant's recorded unit. It is skipped when `oauth.token_revocation.enabled` is false (07.7). A grant that records no unit is 07.2 |
| 07.10 | [Elevation of Privilege] | An application's own session in the unit outlives the unshare, since an unshare ends no SSO session and sends no back-channel logout | [Yes] | **Bounded.** `system-entity-unshare-pre` terminates no session, so the SSO session and its device secrets remain (App-native SSO threat model, Interaction 06). Reusing the SSO session in the lost unit is refused (OU-bounded sign-in and org switch threat model, 05.1), and the tokens issued there are revoked (07.1), so what remains is the application's own session until it next calls ThunderID. Recorded as a residual |
| 07.11 | [Elevation of Privilege] | A post flow fails, or the process stops, after the change committed, so the cutoff stays where the pre flow put it and tokens issued during the write stay valid in the lost units | [Yes] | **Bounded.** `revokeAround` runs the remaining post flows when one fails and answers the saved change with an error, but nothing replays a post flow after a crash. The exposure is a token issued between the pre flow's cutoff and the commit, the duration of the write. Documented in `token-revocation.mdx`. Recorded as a residual |
| 07.12 | [Elevation of Privilege] | A unit that users are shared into is deleted, and their tokens issued there are not revoked | [Yes] | **Open.** A delete needs `org:ou:delete` on a direct child of the caller's unit and is refused while child units, owned users, groups or policies the unit wrote remain (`ensureNoBlockingDependencies` in `backend/internal/ou/service.go`); users shared into it do not block it. Their tokens issued there live to expiry (3600 s), and a refresh that states the unit is refused. A delete should revoke for the users shared into the unit (tracking: to file). Recorded as a residual |
| 07.13 | [Tampering] | An administrator, a flow designer or an import replaces `system-entity-unshare-pre` or another revocation flow, so that an unshare revokes nothing | [No] | The system flows are compiled into the binary (`//go:embed system/*.json` in `backend/internal/flow/mgt/system_flow.go`), validated at startup and served from memory by handle (`GetSystemFlow`), which reads no stored flow. `FlowTypeSystem` is left out of `ValidFlowTypes`, so the flow API saves and starts none |

#### 08: MCP tools that reach shared users

**Description**

The MCP server checks each tool call against the tool's mapped permission and refuses a token naming no unit (`toolPermissionMiddleware`); an unmapped tool needs root. On a data plane, `list_users` and `get_user` map to `org:user:view`, `update_user` to `org:user:update`, the group tools (`list_groups`, `get_group`, `create_group`, `update_group_memberships`) to the `org:group` permissions, and `update_role_assignments` to `org` (`mcpToolPermissions`). No tool calls the sharing policies API (#6840), and `import_configuration` and `export_configuration` need root.

`list_users` with `ouId` lists the users a unit owns and those shared into it. `get_user` and `update_user` read through `GetUser`, with the same fallback as 04, and `update_user` is refused for a shared user (USR-1045). `update_role_assignments` and `update_group_memberships` act in the agent's unit, checked against the user's visibility there, and removing a mandated assignment is refused (ROL-1036).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| MCP agent acting with an administrator's token | MCP server, user tools, group tools, role tools | Shared users, group memberships and role assignments in the agent's unit |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant M as MCP agent
  participant P as MCP server
  participant U as userService
  M->>P: tools/call update_user(id)
  alt token lacks org:user:update or names no unit
    P->>M: refused
  else user shared into the agent's unit
    P->>U: GetUser then UpdateUserAttributes
    U->>M: USR-1045
  else owned by the agent's unit
    U->>M: updated user
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Tool results carry the user's attributes |
| Communication medium | [M-NT] | Over the network to the MCP endpoint |
| Transport security | [TLS] | As 01 |
| Authentication | Access token for the MCP resource identifier, self-issued or from the trusted issuer | The MCP server always checks its resource identifier, on a trusted issuer's token too |
| Accessibility | [Restricted] | A token with the tool's permission is required |
| Authorization and Access Control | The tool's mapped permission in the unit the token names | The services authorize each call as the caller |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 08.1 | [Elevation of Privilege] | An MCP agent shares a user, changes a share or mandates roles through the sharing policy operations without the sharing API's checks | [No] | No MCP tool calls the sharing policies API (#6840), `import_configuration` needs root, and `toolPermissionMiddleware` in `backend/internal/system/mcp/server.go` refuses a token without the mapped permission or a unit. Tool edits of a shared user and of a mandated role are 04.1 and 03.2 |
| 08.2 | [Security Risk] | Attribute values the owner or the user set, such as a display name carrying instructions, reach an MCP agent working for another unit through `list_users` or `get_user`, and steer it | [Yes] | **Accepted.** Sharing makes values written in one unit readable in another, and tool results are data the agent's client must not obey. The values cannot be changed from the reading unit (04.1). Recorded as a residual |

#### 09: Flows apply a share through the Share executor

**Description**

`SharingExecutor` (`backend/internal/flow/executor/sharing_executor.go`) has two modes, held to their flow types at save (`modeFlowTypes`) and at run (`sharingModeFlowTypes`):
- `validate` runs in an `INVITATION` flow alone. It requires the inviter's own token, authorizes the share through `authorizeShareInto` (`ActionCreateUser` in the target unit), and records the resource type and the target unit.
- `share` runs in `INVITATION`, `AUTHENTICATION` and `REGISTRATION` flows. In an invitation it applies a resource type and a target unit that `validate` recorded, and fails otherwise.

`share` calls `ShareIntoChildOU`, which refuses a target that is not a direct child of the resource's owner (SHR-1030) or a blanket owner policy (SHR-1029), and adds the target with reach `unit` to the owner's policy. The "Organization Sign-up with Shared Account" template (#6647) creates a unit, shares the new account into it and assigns roles there. Whether the account's email is verified first is the flow's own design (OU-bounded sign-in and org switch threat model, 11.1).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| A registrant, a signing-in user or an invitee, through a flow | Flow engine, `SharingExecutor`, sharing framework | The owner's user policy |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant R as Registrant or invitee
  participant F as Flow engine
  participant X as SharingExecutor
  participant S as sharingService
  R->>F: POST /flow/execute
  F->>X: share(resourceType, resourceId, targetOuId)
  alt invitation flow and share not the one validate recorded
    X->>F: ErrShareNotAuthorized
  else
    X->>S: ShareIntoChildOU
    alt target not a direct child of the owner
      S->>X: SHR-1030
    else owner policy is blanket
      S->>X: SHR-1029
    else
      S->>S: add target to the owner policy, or create one
      X->>F: complete
    end
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | As 01 |
| Communication medium | [M-IN], [M-DB] | In process from the flow engine, then the config database |
| Transport security | [Not Encrypted] | In-process call inside the trust boundary |
| Authentication | None for a registrant; the inviter's token for `validate` | `/flow/execute` is a public path |
| Accessibility | [Public] for sign-in and registration flows; [Restricted] for `validate` | The flow decides who reaches the step |
| Authorization and Access Control | `validate` authorizes as the inviter; `share` applies what the framework's direct-child and blanket-policy checks allow | The flow's steps stand in for the API's permission check (checklist item 4) |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 09.1 | [Elevation of Privilege] | In an invitation flow, the share step targets a unit or a resource type other than the one the inviter's `validate` step authorized | [No] | `share` applies a resource type and a target unit that `validate` recorded (`RuntimeKeyAuthorizedShare` in `backend/internal/flow/executor/sharing_executor.go`), and fails otherwise; `validate` runs with the inviter's own token (`isInviter`). The record names no account, so a flow that changes the account after `validate` shares that one instead; the Invitation flow threat model rates it (01.7), and rates acceptance |
| 09.2 | [Elevation of Privilege] | The executor runs in a flow type nobody reviewed it for, such as user onboarding, administration or recovery, or `validate` runs outside an invitation | [No] | `modeFlowTypes` in `backend/internal/flow/mgt/validator.go` refuses the node at save, and `sharingModeFlowTypes` refuses it at run |
| 09.3 | [Tampering] | A flow share narrows or replaces what the owner decided, such as dropping an exclusion, turning a blanket share into named units, or reaching a grandchild | [No] | `childUnitShareRequest` in `backend/internal/sharing/policy_engine.go` adds a named unit with reach `unit` or creates a policy naming one, and refuses a blanket owner policy (SHR-1029); `requireDirectChild` keeps it one hop below the owner (SHR-1030). It takes nothing away |
| 09.4 | [Repudiation] | A share applied by a flow leaves no record of what was shared, by which flow, for whom | [Yes] | **Accepted.** `ShareIntoChildOU` attempts no `user.sharing_policy.*` event; the policy row and the flow's own observability events (off by default) are all that remain. Not yet implemented (tracking: #5591, whose delivery plan #6320 puts runtime events in its second increment). The same gap is named in the Invitation flow threat model, 07.8, and the OU-bounded sign-in and org switch threat model, 11.6. Recorded as a residual |
| 09.5 | [Denial of Service] | Anonymous registrants run a sign-up flow in a loop, each run creating an account, a unit, a policy and role assignments | [Yes] | **Accepted.** Creating an organization per sign-up is the template's purpose, rated in the OU-bounded sign-in and org switch threat model, 11.1. ThunderID does not rate-limit `/flow/execute`; limit it at the ingress. Recorded as a residual |
| 09.6 | [Operational Risk] | A run fails after it created the account and the unit but before or at the share, leaving a unit nobody can enter and an account with no unit to use | [Yes] | **Deferred.** Each executor writes as it runs and nothing undoes earlier steps; the run fails and the registrant starts again, creating another unit. Operators clean up empty units until the flow undoes or reuses what a failed run created (tracking: #5194). Recorded as a residual |
| 09.7 | [Process Risk] | A deployer expects the roles a sign-up template gives to be as locked as a mandate's, but `RoleExecutor` writes direct assignments the new unit can remove | [No] | Mandated rows come from a policy's roles rule alone (`applyMandatedRoles` in `backend/internal/user/sharing.go`, 03.1), while `RoleExecutor` writes direct assignments (`assignNamed`) in the unit the flow created, whose administrators are the registrant's own. Which the template uses is the deployer's choice; a role that must be locked is mandated through a policy |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/). `[No]` means this review has not established the complete requirement; it is not evidence that the repository or a deployment lacks the practice.

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Partial] | Policy bodies and documents are decoded strictly in JSON and YAML (06.2), each unit is checked against the hierarchy, and terms are narrowed against the initiating unit. A repeated query parameter is read by its first occurrence and a repeated JSON key by its last, so validation and storage read the same value. There is no request body cap and no cap on the units or roles in one request (01.9) |
| 2 | Are rate limits in place where necessary? | [No] | ThunderID does not rate-limit its endpoints. Structural bounds: pages of at most 100, one policy per unit per resource, and 10000 criteria per change. Rate limits belong at the ingress (01.8, 01.9, 05.3, 09.5) |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Sharing needs `org:user:update` in the initiating unit, and listing a user's units needs root. Mandating roles needs no role management permission, only the grant check (03.3). Root `system`, and a control plane caller, reach all units |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Partial] | The Console is a client of the same API (`useSaveSharingPolicy`), and the restrictions it shows are enforced server-side (01.5, 01.12). A share applied by a flow is gated by the flow's steps, `validate` in an invitation, not by the API's permission check (Interaction 09) |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | Through the sharing policies API, a reached unit cannot change the user, widen its access or reach upward (02.1, 04.1). It reads the whole profile (04.3) and keeps what it built after an unshare (04.4) |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials and introduces no third-party component |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Partial] | OWASP ASVS 5.0 V8.2.2 (data-specific access) holds for writes and reads through the API (01.1, 04.2); V8.2.3 (field-level access) deviates for shared reads (04.3, 04.6). V8.3.2 (authorization changes applied immediately) is met for tokens that state their unit and deviates for those that do not (07.2) and for the gate's 60 s snapshot (07.7) |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature adds no secret, credential or internal-only material to the source tree; its fixtures declare test users and units only |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | The implementation PRs are merged (Appendix), #6046 for the `ouId` filter among them. Points to verify in a security review: the rows marked Open, and the MCP sharing tools when #6840 adds them |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration (`backend/.golangci.yml`), which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | The feature adds no Go dependency; the Console change adds a workspace package only. There is no continuous vulnerability scan of the full dependency set |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. Integration suites cover the paths instead: `tests/integration/user/user_sharing_api_test.go`, `tests/integration/user/user_ou_filter_test.go` and `tests/integration/sharing/unshare_revocation_test.go` |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | For requests that reach the service, the user service attempts to publish `user.sharing_policy.create`, `.update` and `.delete` (audit sink on by default, stdout) with actor, client, subject user, target policy and outcome, denials included. Not recorded: requests refused before the service, events lost when publication fails, the reach and roles (01.10), cascaded removals, mandates, declared loads and per-policy import changes (01.16), flow shares (09.4), and reads. Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | Policy events carry no before and after, so an edit that dropped a unit or a role cannot be reconstructed from the log (01.10) |
| 15 | Are data in transit and at rest encrypted? | [Partial] | TLS on the API listeners, with the minimum version from server configuration. At rest, encryption of the config, entity and runtime databases is the operator's; the Redis client exposes no TLS setting |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The feature stores no secret; criteria are digests, and policies carry IDs |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Partial] | The user service masks user IDs (`log.MaskedString`). The sharing framework and the importer log the resource ID, here the user ID, unmasked on their error paths (`backend/internal/sharing/service.go`, `backend/internal/system/importer/managed.go`). No attribute or token is logged (tracking: to file) |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | `docs/content/key-concepts/resource-sharing.mdx`, `docs/content/guides/users/manage-users.mdx` (mandated roles), the Unsharing section of `docs/content/guides/protocols/oauth-oidc/token-revocation.mdx` (the `ouId` requirement and what does not revoke) and `docs/content/guides/declarative-configurations/import-resources.mdx`. Missing: the cache caveat beside the production guidelines' Redis advice, and guidance on cross-tree shares. The manage-users page names `system:user`, where a data plane checks `org:user:update` |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [Partial] | Owned by the deployer. Two project facts bear on it: the database scripts are create-only, so the sharing tables and the `ROLE_ASSIGNMENT` key change need an altered or recreated config database; and an invalid declared policy stops startup (06.3) |

Resilience details for this area:
- High availability: policies, mandates and criteria live in the databases, so replicas need no coordination, but the visibility caches do (#5462).
- Disaster recovery: restore the config database (policies, mandates) and the runtime database (criteria) from the same point; policies newer than the criteria leave tokens of lost units valid.
- Backups and retention: criteria lapse after the token family lifetime plus leeway; policies and mandates live until removed; audit lines go to stdout and their retention is the operator's.
- Health checks: none specific. SHR-1032 and entry-limit refusals in responses, and reconcile warnings at startup, are the operational signals.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11 |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | The feature adds no dependency, base image or runtime of its own |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The production guidelines cover caching, rate limiting and network exposure, but not the sharing cache caveat or the `ouId` attribute requirement, which live in the revocation guide |

### Privacy considerations

The feature processes the shared user's profile, disclosed to each unit it reaches, the user's ID in each policy and mandate, and digests of the user and unit in revocation criteria.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [N/A] | Owned by the deployer: the purpose is giving the user access in units its organization decided, without the user's or the unit's consent (mandatory delegation) |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Partial] | Each reached unit reads the whole profile under one identifier, including another tree's root and units reached by reshares the owner did not name (02.3, 04.3, 04.7) |
| 3 | Is personal data stored securely? | [Yes] | Nothing new beyond IDs is stored; the profile stays in the entity database |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | Owned by the deployer, who should tell users that their profile is visible to the units and organizations it is shared with |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | Only units the user is shared into can read it (04.2), but each reads all of it (04.3) |
| 6 | Are data retention requirements considered? | [Partial] | Policies and mandates last until removed; criteria lapse after the token family lifetime; group memberships and role assignments a unit made outlive the unshare (04.4) |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Partial] | Deleting the user deletes its policies, reshares included, before the entity, and the entity delete revokes the user's tokens (`deleteUser`). A delete that removes the policies and then fails leaves the user in place until retried (07.8) |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Owned by the deployer |

## Production Deployment Guidelines

The general guidance is in the [Production Deployment Guidelines](../../../docs/content/deployment/production-guidelines.mdx). For user sharing:

- List `ouId` in the access token user attributes and the client attributes of each application used across units; otherwise an unshare revokes nothing for its tokens (07.2).
- On several replicas, lower `cache.ttl` or set `cache.disabled: true`, as the Helm chart does: the sharing caches are not cleared across nodes or under Redis (#5462).
- Keep `oauth.token_revocation.enabled` and `server.security.token_revocation.enabled` on, keep `server.security.token_revocation.sync_interval_seconds` as low as the database allows, and make external resource servers introspect (07.1, 07.7, 07.9).
- Applications that need a prompt cut-off bound their own sessions by the token lifetime (07.10).
- Rate-limit `GET /users/me/ous`, `/flow/execute` and the user management APIs, and cap request bodies, at the ingress (01.8, 01.9, 05.3, 09.5).
- Set `server.security.rest.audience` where tokens issued to third-party applications must not reach `/users/me/ous` (05.2).
- Configure `server.security.trusted_issuer` only for an issuer trusted to set `sub`, `ouId` and `scope` for every unit, and rely on that issuer's token lifetime and revocation for its tokens (01.17).
- Collect the audit sink's stdout into a retained store; retention is the operator's (01.10, 01.16, 09.4).
- Keep `resource_sharing.allow_child_ou_cross_tree_sharing` false, so that root units alone reach other trees (01.4).
- Review the reshares and tokens an edit takes away before saving a policy: a `PUT` replaces the whole policy (01.7, 02.4).
- Restrict `org:user:update` in parent units where child units are separate tenants. Review mandated roles and reshares of administrators periodically, and when an administrator's access is withdrawn (02.3, 03.3, 03.9).
- Review user files that carry `sharingPolicies`, especially blanket sections and `roles` rules, and validate them in staging. Editing a file to take access away revokes nothing, and neither the API nor an import changes a declared policy, so make a share that may need revoking through the API or an import instead of declaring it (03.4, 06.3, 06.4).
- Flow designers place `Authorization` after the step that decides the unit, so that role assignments made in other units do not count (03.6).
- Mandate a role through a policy where it must be locked; the roles a sign-up template assigns are direct assignments (09.7).
- After an unshare, remove the groups and role assignments the unit gave the user (04.4).
- Every unit a user is shared into can read the suspension note, so write nothing in it that is for the owner alone (04.6).
- Raise `oauth.revocation.criteria.max_entries_per_change`, or narrow in steps, when a change is refused at the entry limit (07.5).
- Grant `org:ou:delete` to administrators trusted to end access in the deleted unit, and treat unit moves as root-only changes until #7006 lands (07.6, 07.12).
- Keep the management API key unset unless a control plane or pipeline needs it (06.1).
- MCP clients treat tool output as data, not instructions (08.2).
- After an incident, find policies through `user.sharing_policy.*` events by actor, and withdraw them per user or with an import's `sharingRemovals` (01.15).

Defaults to review before production:

| Setting | Default |
| --- | --- |
| An application's `ouId` token attribute | Not listed |
| `cache.type` | `inmemory` |
| `cache.ttl` | 3600 seconds |
| `cache.disabled` | `false` |
| `oauth.token_revocation.enabled` | `true` |
| `server.security.token_revocation.enabled` | `true` |
| `server.security.token_revocation.sync_interval_seconds` | 60 |
| `oauth.revocation.criteria.max_entries_per_change` | 10000 |
| `jwt.validity_period` | 3600 seconds |
| `oauth.refresh_token.validity_period` | 86400 seconds |
| `resource_sharing.allow_child_ou_cross_tree_sharing` | `false` |
| `server.security.rest.audience` | Unset, so the gate checks no audience |
| `server.security.trusted_issuer.issuer` | Empty, so no external token authenticates |
| `server.security.management_api_key_hash` | Empty, so the key is off |
| `audit.enabled` | `true` |
| `user.store` | `composite` |

## Residual risks (open items)

Every threat marked Materializable `[Yes]` appears here once, with the disposition its row gives. Bounded means a control in this feature limits the risk; Accepted means the risk is a deliberate trade-off; Deferred means a fix is planned under the issue named. Open marks a gap that is not fixed yet; each is to be fixed, or tracked under an issue, before this model merges.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Shares cross a boundary the receiver did not choose | Another tree's root can neither refuse nor withdraw a share, and a share follows units, not projects (01.4, 01.14) | Accepted by design; mandatory delegation asks neither side | Keep `resource_sharing.allow_child_ou_cross_tree_sharing` false |
| User and policy ID existence oracle | Absent IDs answer 404 before authorization, existing ones 403 (01.8) | Bounded; UUIDs bound discovery | Rate-limit at the ingress; authorize before the not-found answer where the unit can be resolved another way |
| No body, unit or role count cap on policy writes | A sharing request is read and resolved whole (01.9) | Open | Add `MaxBytesReader` and count caps; cap bodies at the ingress meanwhile (tracking: to file, one issue for the JSON body cap with the App-native SSO threat model, 01.6) |
| Sharing audit events lack detail and coverage | No reach, roles or before and after; cascades, mandates, declared loads, imports and flow shares write no policy event (01.10, 01.16, 09.4) | Accepted; not yet implemented | Add details, a diff and the missing events (tracking: [#5591](https://github.com/thunder-id/thunderid/issues/5591)) |
| Console unshares between its two requests | A section change is `DELETE` then `POST`, over-revoking and leaving the user unshared if the `POST` fails (01.13) | Accepted; it costs availability, not access | Check the share after a change between named units and all child units, and save it again if the second request failed |
| No single action withdraws shares | After a compromise, policies are found and removed per user or by import (01.15) | Accepted; withdrawal is per user or by import | Find policies through the audit events by actor; deleting an owner policy cascades and revokes |
| Onward resharing is the reached unit's decision | A frontier unit may always reshare; an owner's edit that takes units away removes reshares without naming them; the owner reads what a reached unit reshared (02.3, 02.4, 02.6) | Accepted by design | Owners review reshares of administrators and sensitive users |
| Reshare written during the owner's change | A reshare created during the owner's delete survives and returns on re-share, and one written during a narrowing keeps the wider terms until the next edit (02.5, 02.7) | Open | A surviving reshare confers nothing while its initiating unit is unreached; serialize the reshare's write with the owner's delete and edit (tracking: to file) |
| Mandates give a parent standing administration of a child | A parent administrator gives its users roles a child cannot remove, and the mandate outlives the administrator's own access (03.3, 03.9) | Accepted by design; mandatory delegation | Restrict `org:user:update` in parent units; review mandates when an administrator's access is withdrawn |
| Mandated rows outlive the role's reach | A race with a role unshare leaves a mandated row, and the startup reconcile drops such rows without revoking (03.5, 03.8) | Open | Revoke in the reconcile as the API path does (tracking: to file); re-check under a lock inside the write (tracking: [#6237](https://github.com/thunder-id/thunderid/issues/6237)) |
| Whole profile under one identifier in each reached unit | No per-unit attribute minimization and no pairwise identifier (04.3, 04.7) | Accepted by design; one identity, not a copy | Share only users whose profile the reached units may read |
| State a unit built outlives the unshare | Groups and role assignments stay after an unshare and return on re-share (04.4) | Open | Implement `OnVisibilityLost` for users (tracking: [#6051](https://github.com/thunder-id/thunderid/issues/6051)) |
| Profile responses carry no cache directive | No `Cache-Control: no-store` (04.5) | Open | Set it on user and unit listing responses (tracking: to file, one issue for `no-store` with the App-native SSO threat model, 01.7) |
| Operator note on shared reads | Each reached unit reads the owner's suspension note (04.6) | Accepted; a suspension applies in every reached unit, and the note is the owner's | Write nothing in the note that is for the owner alone |
| Any token lists the user's units | Tokens of any application, delegated ones included, reach `/users/me/ous` (05.2) | Accepted; it is the user's own data | Set `server.security.rest.audience` where third-party tokens must not reach it (tracking: [#4262](https://github.com/thunder-id/thunderid/issues/4262)) |
| Unit listing cost grows with reach | Each call walks the reached units before paging (05.3) | Bounded; by the reach an administrator set | Rate-limit at the ingress; cache the reach per user |
| An invalid declaration stops startup | One declared policy or mandate that cannot hold stops the server from starting (06.3) | Accepted; a declaration is refused whole, not half-applied | Validate files in staging before rollout |
| Sharing changes that skip the framework's cleanup | Removing or narrowing a declared policy in its file and restarting revokes no token, leaves the groups and role assignments the units built, and leaves reshares on their old terms (06.4); a forced import edit leaves a reshare beneath a unit that is no longer a frontier unit (06.6) | Open | Revoke when a restart finds a declared policy removed or narrowed (tracking: to file); remove what the units built (tracking: [#6051](https://github.com/thunder-id/thunderid/issues/6051)); recalculate and clean up reshares on declaration changes and forced edits (tracking: [#7294](https://github.com/thunder-id/thunderid/issues/7294)); meanwhile, share through the API or an import where a share may need revoking |
| Tokens that state no unit survive an unshare | The default application configuration emits no `ouId`, so unshare revocation reaches neither its tokens nor its codes (07.2) | Accepted; listing `ouId` is the application administrator's choice | List `ouId` on each cross-unit application (tracking: [#6302](https://github.com/thunder-id/thunderid/issues/6302), "Making `ouId` a mandatory access token claim") |
| Revocation around a failed change or delete | Pre flows revoke before a refused change; a failed post flow or a crash leaves the write window; a failed user delete leaves an unrevoked unshare (07.4, 07.8, 07.11) | Bounded; by one write and the token lifetime | Retry the change or the delete |
| Entry limit refuses large unshares | Criteria beyond `max_entries_per_change` refuse the change (07.5) | Bounded; 10000 entries by default | Raise the limit or narrow in steps (tracking: [#7078](https://github.com/thunder-id/thunderid/issues/7078)) |
| Organization unit moves and deletes change reach silently | No revocation, cleanup or cache clear on a move or a delete (07.6, 07.12) | Open | Refuse moves of units taking part in sharing (tracking: [#7006](https://github.com/thunder-id/thunderid/issues/7006), [#5649](https://github.com/thunder-id/thunderid/issues/5649)); revoke on delete (tracking: to file) |
| Revocation is read late or not at all | Gate snapshot lag, external resource servers, the revocation switches, and application sessions that outlive an unshare (07.7, 07.10) | Bounded; 60 s at the gate, the token lifetime elsewhere | Keep the switches on; external resource servers introspect (tracking: [#6305](https://github.com/thunder-id/thunderid/issues/6305)); applications bound their sessions |
| Shared attributes as prompt injection | Values written in one unit reach another unit's MCP agent (08.2) | Accepted; tool output is data | MCP clients treat tool output as data |
| Sign-up flows grow state without a cap | Each anonymous sign-up creates an account, a unit, a policy and roles (09.5) | Accepted; the template's purpose | Rate-limit `/flow/execute` at the ingress |
| A failed sign-up leaves an empty unit | Executors write as they run, and nothing undoes them (09.6) | Deferred; a fix is planned | Undo or reuse what a failed run created (tracking: [#5194](https://github.com/thunder-id/thunderid/issues/5194)) |

## Appendix

- Sample requests and configurations: a share that names one child unit, stops there, and mandates one role in it. `mode` is `selected` or `all`; `reach` is `unit` or `subtree`; a roles rule must be fixed (`editable: false` with a `value`).

```json
{
  "childUnits": {
    "mode": "selected",
    "units": [
      {
        "ouId": "0195d2c0-0000-7000-8000-00000000c001",
        "reach": "unit",
        "overlayRules": {
          "roles": { "editable": false, "value": ["0195d2c0-0000-7000-8000-0000000a0001"] }
        }
      }
    ]
  }
}
```

- References: [OWASP ASVS 5.0](https://owasp.org/www-project-application-security-verification-standard/), V8.2.2, V8.2.3 and V8.3.2 (checklist item 7); [RFC 7662, OAuth 2.0 Token Introspection](https://datatracker.ietf.org/doc/html/rfc7662), for external resource servers (07.7); [RFC 9068, JWT Profile for OAuth 2.0 Access Tokens](https://datatracker.ietf.org/doc/html/rfc9068), the `at+jwt` tokens the gate accepts; [RFC 9111, HTTP Caching](https://datatracker.ietf.org/doc/html/rfc9111) §3.5, storing responses to authenticated requests (04.5); [NIST SP 800-63C](https://pages.nist.gov/800-63-4/sp800-63c.html), pairwise pseudonymous identifiers (04.7); [GDPR Article 5(1)(c)](https://eur-lex.europa.eu/eli/reg/2016/679/oj), data minimization (04.3); [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Feature issue [#5625](https://github.com/thunder-id/thunderid/issues/5625), with sub-issues #5926 (sharing API), #5985 (Console), #6256 (mandated roles) and #6617 (admin listing). Implementation, all merged to main: #5945 (sharing API, `/users/me/ous`), #5989 (Affiliations tab), #6046 (`ouId` user filter), #6132 (strict decoding, move refusal), #6257 and #6517 (mandated roles), #6408 (read in a unit), #6618 (admin listing), #6560 (sharing audit events), #6644 (control plane removals and forced edits), #7087 (unshare revocation), #6339 (Share executor) and #6647 (organization sign-up templates).
- Companion models: those the Overview names, on main, in review and raised together with this one. The [resource sharing framework specification](../resource-sharing/spec.md) is on main.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial threat model. |
