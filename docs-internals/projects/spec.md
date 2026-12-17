# Projects Specification

- **Status:** Draft
- **Version:** 0.8
- **Related documents:** [Discussion #5862: Projects in ThunderID](https://github.com/thunder-id/thunderid/discussions/5862), [Issue #5861: Projects in ThunderID](https://github.com/thunder-id/thunderid/issues/5861), [#3310: Resource modeling first principles](https://github.com/thunder-id/thunderid/issues/3310), [#3346: Common resource architecture](https://github.com/thunder-id/thunderid/issues/3346), [#5511: Resource sharing](https://github.com/thunder-id/thunderid/issues/5511), [Issue #7313: Make projects optional with per-project managed resource types](https://github.com/thunder-id/thunderid/issues/7313), [Discussion #7278: Making project scoping optional](https://github.com/thunder-id/thunderid/discussions/7278)

## Summary

Inside one ThunderID deployment, every application, agent, resource server, role, and connection sits in one pool. A team that builds several products cannot manage, promote, or later delegate them separately. A platform that organizes work as organization, then project, then environment has nowhere to put the identities it creates for a project, so it falls back on the default organization unit and encodes the project in resource names.

This feature adds projects to the Control Plane. A project is a first-class record with an ID, a handle, a display name, and a description. A resource belongs to a project because it stores the project's ID in its own `projectId` field.

Every project includes the **system organization unit**, the one that the `server.system_ou_id` deployment configuration names. A resource in a project is placed in any organization unit: the system organization unit, one of the project's own, one at the organization level, or one of another project. Organization units are project-scoped resources too: an organization unit carries a `projectId`, and its parent is the system organization unit or another organization unit of the same project.

Whether a project is required is a Control Plane deployment setting, `project.required` in `deployment.yaml`, `false` by default and read once at startup (see [Optional and required projects](#optional-and-required-projects)). Each resource type has a level:

- **Project-level:** applications, agents, flows, organization units, intents (authorization details types), themes, layouts, notification templates, presentation definitions, and credential configurations. When projects are required, the Control Plane refuses one without a project. When they are optional, one without a project is organization-level.
- **Either level:** users, groups, roles, and resource servers. A `projectId` is optional, and one without it is organization-level.
- **Organization-level:** user types, agent types, and connections. They have no `projectId`.
- **Deployment-level:** translations, server configuration, variables, and secrets. They belong to neither an organization unit nor a project.

Projects are a Control Plane concept:

- The Control Plane serves the project management API and MCP tools, checks every `projectId` a resource names, and scopes the Console and gateway deploys to a project.
- The Data Plane has no project API and does not link the project package. It stores a `projectId` it receives without checking that the project exists, and uses it only in management APIs, such as to filter lists. Sign-in and tokens never read it. Flow execution accepts a `projectId` on the start of a user or agent onboarding flow and hands it to the provisioning executor, which stores it on the user or agent it creates (see the Control Plane and Data Plane separation specification, R10).
- The project boundary is a configuration-time grouping, not runtime isolation. Hard isolation remains a deployment (environment) concern, separated by `DEPLOYMENT_ID`.

The feature was delivered in steps:

| Part | State |
|---|---|
| Project management API, MCP tools, `PROJECT` table (#6065) | Merged |
| Projects in export and import, and the Default project in the bootstrap (#6141) | Merged |
| Projects placed in the system organization unit instead of a root organization unit of their own (#6348) | Merged |
| `projectId` stored on applications and agents (#6189, #6271, #6374) | Merged |
| `projectId` on flows (#6510), resource servers (#6548), roles (#6578), themes (#6577), layouts (#6584), notification templates (#6602), presentation definitions and credential configurations (#6610), users (#6627), groups (#6628), organization units (#6641, #6661), and intents (#6708, #6743) | Merged |
| A project required on the Control Plane for applications, agents, and flows (#6676) | Merged |
| Project delete checks for every project-scoped type (#6751), and the deletion check endpoint (#6901) | Merged |
| Project audit events (#6560) | Merged |
| `projectId` on the role and agent MCP tools (#6767, #6772) | Merged |
| Gateway deploys scoped to a project (#6512, #6514, #6705) | Merged |
| Console project switcher, project-scoped URLs, projects page, project home, and project-scoped pages (#6253, #6564, #6598, #6653, #6717) | Merged |
| Samples and Wayfinder projects in the sample configurations (#7075) | Merged |
| `project.required` setting, the resource types a project manages, and export limited to a project | In progress |
| Console managed types dialog, project Import / Export, and the Default project opened at the Console root | Not built yet, in a separate Console change |
| Console project details page with edit | Not started |

## Architecture

A solid arrow is a request moving to the next step. A dotted arrow is a step consulting a service for an answer.

```mermaid
flowchart TD
    CPC([Control Plane caller<br/>Console, MCP, API client]) -->|"/projects"| PH[Project handler and MCP tools]
    CPC -->|"resource APIs<br/>with projectId"| RH[Resource handlers and MCP tools]

    PH --> PS[Project service]
    RH --> RSV[Resource services]
    RSV -. "ValidateProjectOU or ValidateProjectType" .-> PS
    RSV --> RST[(Resource stores<br/>PROJECT_ID column)]

    PS --> PST[(PROJECT table)]
    PS -. "system OU, OU project" .-> OUS[Organization unit service]
    PS -. "resource checks on delete" .-> RSV

    IMP[Importer] -. declared projects .-> PS
    EXP[Exporter] -. project documents .-> PS
    GW[Gateway deploy] -. project scope .-> PS

    DPC([Data Plane caller]) -->|"resource APIs<br/>with projectId"| DRV[Resource services<br/>no project checker]
```

| Component | Responsibility |
|---|---|
| Project service | Owns the project lifecycle, checks that a project manages a resource's type and that the resource's organization unit is in the project, and refuses to delete a project that still holds resources |
| Project store | Persists the `PROJECT` table in the entity database, scoped by `DEPLOYMENT_ID`. Only the database store mode is implemented |
| `projectscope` package | Holds the project error codes that resource services match (`PRJ-1002`, `PRJ-1010`, `PRJ-1017`) and the one list of project-level types: the order a project keeps its managed types in, whether a type must be in a project when projects are required, and the bundle document types the bootstrap places in the Default project. A package the Data Plane links never imports the project package |
| Resource services | Accept a `projectId` on create, update, and list. Check it through an interface they declare themselves, which the Control Plane fills with the project service and the Data Plane leaves nil |
| Organization unit service | Stores the project of each organization unit, keeps a unit in its parent's project, moves descendants with a unit that changes project, and answers which project an organization unit belongs to |
| Project exporter and importer | Export a project as a document of its own, and limit an export to one project. The Control Plane imports declared projects. The all-in-one server and the Data Plane skip them |
| Gateway deploy | Applies, promotes, reverts, and auto-syncs one project's changes to a gateway, with what they need (see [Gateway deploys scoped to a project](#gateway-deploys-scoped-to-a-project)) |
| MCP tools | `list_projects`, `get_project_by_id`, `create_project`, and `update_project` on the Control Plane MCP server. `create_project` and `update_project` take `managedTypes`, and `update_project` keeps the current types when it is left out. Every project tool output includes `managedTypes`. The resource MCP tools accept `projectId` as listed in [Placing a resource in a project](#placing-a-resource-in-a-project) |
| Console | The Control Plane Console scopes its pages to the project in the URL, and lists, creates, and deletes projects (see [UI](#ui)) |

Surface tests enforce the plane split: the Control Plane build must link `internal/project`, and the all-in-one build must not.

## Detailed design

### Project model

| Field | Source | Notes |
|---|---|---|
| `id` | `PROJECT.ID` | UUID. Supplied by the caller on create, or generated as UUIDv7 |
| `handle` | `PROJECT.HANDLE` | Required, at most 100 characters, lowercase letters, numbers, hyphens, and underscores. Unique in the deployment. Cannot change |
| `displayName` | `PROJECT.DISPLAY_NAME` | Required, at most 100 characters |
| `description` | `PROJECT.DESCRIPTION` | Optional, at most 255 characters |
| `managedTypes` | `PROJECT.MANAGED_TYPES` | The resource types the project manages, from the codes below. Each type kept once, in a fixed order. A new project that names none manages none when projects are optional, and every type when they are required. When projects are required, the API, the MCP tools, and the export report every type, even for a project stored with fewer |
| `createdAt` | `PROJECT.CREATED_AT` | UTC, microsecond precision, the finest every supported database keeps |

Each managed type code covers these resources:

| Code | Resources |
|---|---|
| `app` | Applications |
| `agent` | Agents |
| `rs` | Resource servers |
| `authzdetail` | Authorization details types (intents) |
| `role` | Roles |
| `flow` | Flows |
| `vc` | Credential configurations and presentation definitions |
| `user` | Users |
| `group` | Groups |
| `ou` | Organization units |
| `design` | Themes and layouts |
| `notificationtemplate` | Notification templates |

A caller-supplied project ID lets a system that manages projects across several products, such as a central projects service, use one ID everywhere and keep it the same in every environment.

### Project lifecycle

- **Create.** Validates the optional ID (a UUID that no project uses), the handle, the display name, the description, and the managed types (an unknown type is refused with `PRJ-1015`, whether projects are required or not), then stores the project in one transaction. A handle that another project uses is refused with `PRJ-1012`. No organization unit is created.
- **Read and list.** Lists are paged with `limit` and `offset`, oldest first.
- **Update.** Replaces the display name and description, and the managed types when the request names them. A request that omits `managedTypes` keeps them. A request that sends a different handle is refused with `PRJ-1007`. A request that omits the handle, or sends the current one, succeeds. Removing a type the project still holds resources of is refused with `PRJ-1016`. That check first counts the entity store's users, applications, or agents of the type, and refuses with `PRJ-1016` when the count is positive, without running the registered checks. Otherwise, and for every other type, it runs the registered resource checks of the type, then, on the Control Plane, lists the project's resources of that type on the default gateway. A failed check returns its own error, as the delete's does, described below. The checks run outside the update's transaction, so a resource created between the check and the update keeps the project until the type is managed again.
- **Delete.** Refused with `PRJ-1013` while the project still holds a resource. The project service first runs the resource checks that each project-scoped type registers: organization units, resource servers, intents, groups, roles, notification templates, presentation definitions, credential configurations, flows, themes, and layouts. On the Control Plane, where the configuration is authored on the default gateway, the project service also runs one check that finds the default gateway and the operator's own token once, then lists the project's resources of each type the project manages there, with `projectId` and `limit=1`, and refuses while a list counts one. A project holds resources of no type it does not manage, so those types are not listed. An answer that is neither an array nor a page with `totalResults` fails the check rather than counting as no resources. The default gateway answers a list as the operator may see it, so for an operator limited to some organization units an empty list shows only that those units hold no resource of the project, not that the gateway holds none. The same limit applies when a managed type is removed. The default gateway keeps no projects, so it holds a project's resources without checking them against it. A Control Plane with no default gateway registered finds no resources there, whether the call carries the operator's token or not. A default gateway that denies the operator a list refuses the delete with `GTW-1053` (`400`), one that refuses it otherwise with `GTW-1051` (`400`), and one that cannot be reached fails it with `GTW-5001` (`500`). Where a default gateway is registered, a call without the operator's token cannot list there and fails with an internal server error. The management API key reaches only the import, so this is a key import that removes a managed type; it cannot delete a project. It then checks the entity store, which holds users, applications, and agents, and deletes the project record in the same entity database transaction. The registered checks read other databases, so a resource created between a check and the delete keeps the ID of the deleted project. Deleting a project that does not exist succeeds without running the registered checks, so it does not depend on the default gateway. The default gateway's lists are read over the network, so the same holds for a resource created there between the check and the delete.
- **Deletion check.** `GET /projects/{id}/deletion-check` answers as a delete would, without deleting: `204` when the project can be deleted, `409` with `PRJ-1013` while it holds a resource. Unlike the delete, a project that does not exist is `404`.

A project that a control plane deployed is read only outside the managed import, and an update or delete of it is refused with `PRJ-1014`. Only a deployment that keeps a managed resource store can have such a project, and today only the all-in-one server keeps one, so the Control Plane never returns `PRJ-1014`.

Each create, update, and delete publishes a `project.create`, `project.update`, or `project.delete` audit event with a `project` target. A refused attempt keeps the requested ID. A delete of a project that does not exist publishes nothing.

### Optional and required projects

The Control Plane reads `project.required` once at startup. The service manager passes it to each service as `projectsRequired` when it initializes the service; no package reads the setting itself.

- **`false` (optional projects, the default):** every resource type can be created without a project, at organization level. A project holds only the types in its `managedTypes`. Creating a resource in, or moving it into, a project that does not manage its type is refused with `PRJ-1017`. No Default project is created.
- **`true` (required projects):** every project manages every type, whichever types a request names or the project stored. The types that `projectscope` lists as requiring a project refuse a missing `projectId` with their own project-required error. Users, groups, roles, and resource servers stay optional. The bootstrap adds the Default project.

The Data Plane serves no projects and ignores the setting. `GET /capabilities` reports it in `projects.required`. Only the Control Plane can report `true`; the Data Plane always reports `false`.

**Upgrading.** Before this change, every Control Plane required a project for the project-level types. An upgraded Control Plane is optional by default, and the new `MANAGED_TYPES` column comes up empty, so every existing project manages nothing: the first resource created in, or moved into, one is refused with `PRJ-1017`. The same happens to exports, bundles, and samples made before this change, whose project documents name no managed types. To upgrade, either set `project.required: true` to keep the old model, or set the managed types on each existing project. This is an open problem (see [Open questions](#open-questions)).

**Changing the setting once resources exist.** The setting is read at startup, and changing it moves no resource by itself:

- **From optional to required:** every project manages every type, whatever it stored. Organization-level resources of the types that require a project stay where they are, but a new one needs a project. Organization lists of those types list every resource again (see [Listing the resources of a project](#listing-the-resources-of-a-project)). The next bootstrap adds the Default project with the fixed ID `01900000-0000-7000-8000-000000000002` and the handle `default`, and does move resources: it places the default bundle's organization-level application, flows, notification templates, themes, and layout in the Default project (see [The Default project](#the-default-project)). The handle `default` must be free: a project that an administrator created with the handle `default` under another ID makes the bootstrap fail with `PRJ-1012`. A handle cannot change (`PRJ-1007`), so delete that project before switching. A delete is refused while the project holds a resource (`PRJ-1013`), and an update that names no project keeps a resource in its project, so nothing in it can go back to the organization level: first move each of its resources to another project, or delete it.
- **From required to optional:** each project manages the types it stored, which may be none, such as a project created while optional with no types, or an upgraded project. A project created while required stored every type. A resource already in a project keeps its project, but no new resource of a type the project does not manage can be placed in it.

### The Default project

Only when projects are required, the Control Plane bootstrap adds a **Default** project, unless the bootstrap resources already declare a project with the handle `default`:

```yaml
resource_type: project
id: 01900000-0000-7000-8000-000000000002
handle: default
displayName: Default
description: Default project
```

The default organization unit, `01900000-0000-7000-8000-000000000001`, is the system organization unit that the Control Plane `deployment.yaml` names in `server.system_ou_id`. The bootstrap places every project-level bootstrap resource that names no project in the Default project, for the bundle document types that `projectscope` lists. Organization units are left out: the default organization unit is shared by every project, so a child organization unit in a custom bundle must name its project when projects are required. The cpserver bootstrap command passes the setting as `bootstrap.Options.PlaceInDefaultProject`, and a Data Plane never sets it, so the all-in-one server and a Control Plane with optional projects keep the bootstrap resources at organization level.

The sample configurations declare a **Samples** project (`019e5a00-0000-7000-8000-000000000001`) and a **Wayfinder** project (`019e5a00-0000-7000-8000-000000000002`), so they import on a Control Plane.

### Placing a resource in a project

A Control Plane create or update request may carry a `projectId`. A resource that also lives in an organization unit is checked with `ValidateProjectOU(projectId, ouId, resourceType)`, which first checks the type with `ValidateProjectType(projectId, resourceType)`:

| Request | Result |
|---|---|
| `projectId` only | Stored in the system organization unit, where the type places a resource without an organization unit |
| `projectId` and the system organization unit | Stored there |
| `projectId` and any other existing organization unit, of the same project, of another project, or of no project | Stored there |
| `projectId` and an organization unit that does not exist | Refused, organization unit not found |
| `projectId` that does not exist | Refused, invalid project |
| `projectId` of a project that does not manage the type | Refused with `PRJ-1017` |
| No `projectId`, for a type that requires one, with projects required | Refused, project required |
| No `projectId`, otherwise | Stored as an organization-level resource |

This rule is provisional. It follows the first open question of Discussion #7278, under which a picker in a project lists every organization unit, and may be narrowed again when that question is settled.

Organization units, intents, themes, and layouts are not placed in an organization unit, so they are checked with `ValidateProjectType(projectId, resourceType)` alone. An update that omits `projectId` keeps the resource's current project.

The checks run in the service layer, so the REST API, the MCP tools, the importer, and any service that creates a resource through another service apply the same rules. On every plane, a service that checks the length refuses a project ID longer than the 36-character `PROJECT_ID` column.

| Resource | Required when projects are required | Invalid project | Not in project | Project required | MCP tools that take `projectId` |
|---|---|---|---|---|---|
| Application | Yes | `APP-1063` | `APP-1064` | `APP-1067` | List, create, update |
| Agent | Yes | `AGT-1047` | `AGT-1048` | `AGT-1050` | `list_agents`, `onboard_agent` |
| Flow | Yes | `FLM-1045` | `FLM-1046` | `FLM-1047` | `create_flow`, `list_flows` (as `project_id`) |
| Organization unit | Yes | `OU-1022` | `OU-1024` (parent in another project) | `OU-1023` | `list_organization_units` |
| Intent (authorization details type) | Yes | `RAR-1032` | None | `RAR-1031` | List, create, update |
| Theme | Yes | `THM-1018` | None | `THM-1019` | `list_themes` |
| Layout | Yes | `LAY-1019` | None | `LAY-1020` | None |
| Notification template | Yes | `NTM-1029` | `NTM-1030` | `NTM-1031` | None |
| Presentation definition | Yes | `VP-2018` | `VP-2019` | `VP-2020` | None |
| Credential configuration | Yes | `VCI-2013` | `VCI-2014` | `VCI-2015` | None |
| User | No | `USR-1042` | `USR-1043` | Not applicable | `list_users`, `create_user` |
| Group | No | `GRP-1021` | `GRP-1022` | Not applicable | `list_groups`, `create_group` |
| Role | No | `ROL-1040` | `ROL-1041` | Not applicable | `list_roles`, `create_role` |
| Resource server | No | `RES-1025` | `RES-1026` | Not applicable | None |

Every one of these errors is returned with `400`. The types that require a project are listed in `projectscope` (`projectscope.RequiredInProject`), and a service refuses a missing `projectId` only when the `projectsRequired` it was initialized with is set, which only a deployment that serves projects sets. Each resource service forwards `PRJ-1017` as is, matched through `projectscope.TypeNotManagedErrorCode`, rather than mapping it to an error of its own.

### Organization units in a project

An organization unit's `projectId` names the project it belongs to. Its parent is the system organization unit, another organization unit of the same project, or none. The system organization unit is shared by every project and cannot belong to one (`OU-1025`). A unit that moves to another project carries its descendants along.

A list with a `projectId` returns the project's top organization units: those whose parent is not in the project. A placement list returns the suggested organization units for a resource of the project: the system organization unit first, then the project's top organization units, each with its children.

### Listing the resources of a project

A list request with a `projectId` lists the resources of that project. With an `ouId` filter as well, it narrows them to that organization unit. A project that does not exist lists nothing rather than failing, so a list never reveals whether a project exists.

Where projects are optional, a list without a `projectId` from a caller that may list every organization unit leaves out the resources that belong to a project, unless `includeAll=true`. An `ouId` filter, or a caller limited to some organization units, lists the resources of those units, project resources included. Each store has its own query for the resources outside every project.

On a Control Plane with required projects, the organization lists of applications, agents, flows, themes, layouts, notification templates, organization units, intents, credential configurations, and presentation definitions list every resource, as before this change. Users, groups, roles, and resource servers stay optional, so their organization lists leave out project resources in both modes unless `includeAll=true`. The Data Plane serves no projects, so projects are optional there: its organization lists leave out the resources that carry a project ID, such as those a Control Plane deployed from a project, unless `includeAll=true`. A Data Plane's organization lists therefore show the organization's own resources, as a Control Plane's do. Its exports still carry every resource, since they read the resources without this filter.

Wherever `includeAll` is accepted, a value that is not a boolean is refused with `400` and the list's own code, even where the parameter changes nothing:

| List | Code |
|---|---|
| Applications | `APP-1071` |
| Agents | `AGT-1070` |
| Flows | `FLM-1051` |
| Notification templates | `NTM-1033` |
| Themes | `THM-1021` |
| Layouts | `LAY-1022` |
| Organization units | `OU-1029` |
| Intents | `RAR-1033` |
| Credential configurations | `VCI-2017` |
| Presentation definitions | `VP-2023` |
| Users | `USR-1050` |
| Groups | `GRP-1026` |
| Roles | `ROL-1048` |
| Resource servers | `RES-1040` |

The MCP tools `list_applications`, `list_agents`, `list_themes`, `list_organization_units`, and `list_authorization_detail_types` take an `includeAll` input, and `list_flows` an `include_all` input, with the same meaning. They leave out project resources wherever projects are optional, a Data Plane included.

Known gaps: an agent list filtered by `kind` or `owner`, and the list of an organization unit's children, still include project resources. The Console's organization-level Personal view filters by `kind eq "personal-assistant"`, so a personal agent in a project shows there too.

The Data Plane Console has no projects, so its organization lists send `includeAll=true` and still show every resource deployed to the gateway. The Control Plane Console sends it only where a page needs every resource, such as a picker, so its organization lists show the organization's own resources.

### Control Plane and Data Plane

Both planes are built from the same code. Behavior differs per build, and on the Control Plane also by `project.required`:

- The Control Plane initializes the project service, registers the project API and MCP tools, passes the project service to every project-scoped resource service as its checker, registers the delete checks, including one that lists the project's resources of the types it manages on the default gateway, and passes the project service to the importer and the gateway deploy.
- The all-in-one server, which also runs as the Data Plane, initializes none of these. Each resource service gets a nil checker, so it stores a `projectId` as given, which keeps it on imported configuration, and requires none.

### Gateway deploys scoped to a project

On the Control Plane, the gateway apply, promote, and revert requests take a `project`. A deploy scoped to a project sends:

- The project's own resources: those whose top-level `projectId` names it, and the project document itself.
- What they need that the gateway lacks or refused, including a resource of another project that the gateway does not hold yet, so a project can be deployed before the projects it builds on.
- Shared resources that name no project, such as organization units, translations, and branding, only when they are selected. CORS settings and translations go along unless left out.
- A non-project resource that exactly one project needs, with that project.

Another project's own resources are not sent, except one the project needs that the gateway does not hold yet, which is only added and stays that project's to deploy. A selection that names another project's resource the project does not need, or leaves out a required need, is refused. Agent and user types that a project names by handle, and notification templates that its flows name by handle, are resolved and sent with it.

`GET /gateways/{id}/project-status` reports a project's versions, pending, required, and held-back changes, last deploy, rollback availability, shared and needed changes, and auto-sync state. A project rollback restores only that project's own resources, one step back. `PUT` and `DELETE /projects/{projectId}/auto-sync` turn auto-sync on or off for one project.

### Export and import

A project is exported as its own document. Each resource document carries its project in a top-level `projectId`:

```yaml
resource_type: project
id: 0199f2a8-6c1e-7d42-9b8a-1f4e2c3d5a6b
handle: billing
displayName: Billing
description: Identity configuration for the billing product
```

The export request takes a `projects` selector: a list of project IDs, or `["*"]` for every project. A project document carries the project's `managedTypes`: every type when projects are required.

The console's Import / Export pages call the Control Plane, at the organization level and in a project, with `options.throughDefaultGateway`. The Control Plane holds the projects and reads and writes everything else on the default gateway, where the configuration is authored. It calls the gateway's `/export` and `/import` with the operator's own bearer token, so the gateway checks what the operator may do and records them as the actor. A request that needs the default gateway is refused with `GTW-1046` by a Control Plane that has none; an export that selects only projects, and an import of only `project` and `gateway` documents, do not need it. A refusal from the gateway is reported with `GTW-1051` (`400`), except a `403`, which is reported with `GTW-1052` on an import and `EXP-1010` on an export, both returned with `403`. A `401` from the gateway stays `GTW-1051`, as it means the gateway does not trust the Control Plane's token issuer, not that the operator's session ended. An import with a `projectId` always goes through the default gateway. A request without the option, a call with the management API key, and the bootstrap import, which carries no token, stay on the Control Plane's own store; a management-key import with a `projectId` is refused with `IMP-1011`, as the Control Plane's own store takes no project import. A deployment that holds its own configuration ignores the option.

- An export at the organization level takes the project documents from the Control Plane and the rest of the selection from the default gateway, so it carries the whole solution. The `.env` content holds the variables the files use.
- An export with a `projectId` is limited to that project. The selection is read from the default gateway, which serves no projects, and only the resources whose `projectId` names the project are kept, each without its `projectId`, so the file can be imported into any project. The project's own document and every resource outside the project, a dependency included, are left out. A selection that holds nothing of the project is refused with `EXP-1002`. A project that does not exist is refused with `EXP-1005`, and a deployment that serves no projects, the Data Plane or the all-in-one server, refuses it with `EXP-1004`. All are returned with `400`.
- An import at the organization level keeps the `project` and `gateway` documents, and the deletions of those types, on the Control Plane, and sends the rest to the default gateway's import. The content's template variables are resolved on the Control Plane as a whole, as any import's are, so a template may make several documents, and each resolved document is sent where it is kept. A value is evaluated once: one that reads as a template reaches its side as it is. Both parts are tried as a dry run first, and nothing is written unless both pass; otherwise the answer is the dry run's. The default gateway is found once, and the dry run and the import go to that gateway, at the address it had when found. It is written first, then the Control Plane. An import or export that sets `throughDefaultGateway` on a call without a bearer token, such as one with the management API key, is refused (`IMP-1014`, `EXP-1009`). An import that stops at its first failure (`continueOnError` off) writes nothing on the Control Plane after the default gateway reports one. The two parts are not one transaction: the default gateway's deletions are not undone when the Control Plane's part then fails. The answer's results and summary cover both parts.
- An import with a `projectId` is resolved on the Control Plane, which gives every document the project in a top-level `projectId`, in place of any it names, and sends the documents whole to the default gateway. The request itself names no project, so a default gateway of any version imports them into the project. A deployment that does not forward to a default gateway, the Data Plane or the all-in-one server, refuses a request with a `projectId` with `IMP-1011`. It may carry no resource a project never holds: no `project`, `gateway`, `connection`, `user_type`, `agent_type`, `translation` or `server_config` document (`IMP-1012`). It may carry no deletions (`IMP-1013`), as a deletion names a resource by its ID alone, which may be another project's. A project that does not exist is refused with `IMP-1010`.

An export that stays on the Control Plane's own store, with a `projectId`, carries the project's own document and the resources whose `projectId` names it. A wildcard (`["*"]`) lists only the project's resources of that type, through the optional exporter interface `ProjectScopedExporter` (`GetProjectResourceIDs`, `GetResourceProjectID`). A resource named by ID that belongs to no project is let through, and one whose `projectId` names a different project refuses the export with `EXP-1006` (`400`), which names the resource.

Import processes projects before everything that is placed in a project, organization units included. On a Control Plane:

- A project that does not exist is created with the declared ID and handle.
- An existing project, with upsert, takes the declared display name, description, and managed types. An unknown type is refused with `PRJ-1015`, and removing a type the project still holds resources of with `PRJ-1016`. Without upsert, the import is refused with `PRJ-1006`. A different handle is refused with `PRJ-1007`.
- A resource placed in a project that does not manage its type is refused with `PRJ-1017`.
- A dry run reports `create`, or `update` for an existing project with upsert. It refuses the project document as the import would: `PRJ-1015` for an unknown managed type, and, for an upsert, `PRJ-1016` for removing a type the project still holds resources of.
- In a dry run, a flow or an authorization details type placed in a project that the same import creates or upserts is checked against the project's managed types as the import would leave them: the declared types, the stored ones for an upsert that omits `managedTypes`, and every type when projects are required. One whose type the project would not manage is refused with `PRJ-1017`.

The all-in-one server and the Data Plane skip `project` documents with the `skip` operation, and import the resources with their `projectId` unchecked, so a Control Plane export applies to them unchanged.

### Data model

Table `PROJECT` in the entity database, for PostgreSQL and SQLite:

| Column | Type | Notes |
|---|---|---|
| `DEPLOYMENT_ID` | `VARCHAR(255)` | Part of the primary key |
| `ID` | `VARCHAR(36)` | Project ID. Part of the primary key |
| `HANDLE` | `VARCHAR(100)` | Unique per deployment |
| `DISPLAY_NAME` | `VARCHAR(100)` | |
| `DESCRIPTION` | `VARCHAR(255)` | |
| `MANAGED_TYPES` | `JSONB` on PostgreSQL, `TEXT` on SQLite | JSON array of the managed types. Defaults to `[]` |
| `CREATED_AT` | `TIMESTAMPTZ` | Defaults to the insert time |

Each project-scoped resource table has a nullable `PROJECT_ID VARCHAR(36)` column and a `(DEPLOYMENT_ID, PROJECT_ID)` index. A row without a project ID is organization-level. The declarative and composite stores carry `projectId` too, and list by project across both stores.

### API

The project management API is defined in `api/project.yaml` and served by the Control Plane only. Every operation requires the `system` scope.

| Operation | Purpose | Success |
|---|---|---|
| `POST /projects` | Create a project | `201` with the project |
| `GET /projects?limit=&offset=` | List projects, oldest first | `200` with a page |
| `GET /projects/{id}` | Get a project | `200` with the project |
| `PUT /projects/{id}` | Replace the display name, the description, and the managed types it names | `200` with the project |
| `DELETE /projects/{id}` | Delete an empty project | `204` |
| `GET /projects/{id}/deletion-check` | Check whether a delete would succeed | `204` |

Request body for create and update. `id` is honored on create only:

```json
{
  "id": "0199f2a8-6c1e-7d42-9b8a-1f4e2c3d5a6b",
  "handle": "billing",
  "displayName": "Billing",
  "description": "Identity configuration for the billing product",
  "managedTypes": ["app", "flow", "role"]
}
```

Errors:

| Code | Status | Meaning |
|---|---|---|
| `PRJ-1001` | `400` | Malformed request body |
| `PRJ-1002` | `404` | Project not found |
| `PRJ-1003` | `400` | Display name missing or longer than 100 characters |
| `PRJ-1004` | `400` | Description longer than 255 characters |
| `PRJ-1005` | `400` | Supplied project ID is not a UUID |
| `PRJ-1006` | `409` | Supplied project ID already exists |
| `PRJ-1007` | `400` | The request changes the handle |
| `PRJ-1008`, `PRJ-1009` | `400` | Invalid `limit` or `offset` |
| `PRJ-1010` | Not returned | Organization unit that does not exist. Each resource API returns its own error for it |
| `PRJ-1011` | `400` | Handle missing, longer than 100 characters, or with characters other than lowercase letters, numbers, hyphens, and underscores |
| `PRJ-1012` | `409` | Handle already used by another project |
| `PRJ-1013` | `409` | Delete refused, the project still holds a resource |
| `PRJ-1014` | `400` | The project was deployed by a control plane and can only be changed there |
| `PRJ-1015` | `400` | A managed type that a project cannot manage |
| `PRJ-1016` | `409` | Update refused, the project still holds resources of a type to remove. `params.type` names the type |
| `PRJ-1017` | `400` | The project does not manage this resource type. Each resource API forwards it as is |

Each project-scoped resource API takes `projectId` on its create and update request bodies and as a list query parameter, with the errors listed in [Placing a resource in a project](#placing-a-resource-in-a-project). `api/export.yaml` takes the `projects` selector and the `projectId` that limits an export to one project.

### UI

The project screens are in the Control Plane Console (`console-cp`), mostly in the `@thunderid/configure-projects` package. The main Console is unchanged.

- **Project URLs:** a project's pages are under `/project/{handle}/...`. The project in the URL is the selected project, so a reload or a shared link keeps it, and nothing is kept in the browser. An unknown handle opens the projects page. The Console root opens the organization home.
- **Default project at the root (not built yet, ships with the separate Console change):** the Console root opens the Default project's home when projects are required and the Default project exists, and the organization home otherwise.
- **Project switcher:** in the header, while projects exist. With a project selected, it switches to another project and keeps the current section, such as Applications, but not a resource ID within it. A clear button leaves the project and opens the projects page. Without a selection, a menu offers to create a project and lists the projects to open.
- **Sidebar:** in a project, the sidebar shows the project's Overview and Deployment pipeline, then Applications, Agents, Resource servers, Intents, Roles, Flows, and Verifiable credentials; Users, Organization units, and Groups; and Design and Notification templates. Without a project, it shows the organization Overview, Projects, Deployment, and the resources shared by all projects: user types, agent types, connections, translations, resource servers, administrators, and configurations.
- **Projects page** (`/projects`): the projects as searchable cards, each with its name, its description or handle, and when it was created. A card opens the project's home. Each card has a delete action for a caller allowed to delete projects.
- **Create project** (`/projects/create`): the full-screen creation wizard used for other resources, with the name, a handle generated from the name until the user edits it, and an optional description. Creating a project opens its applications.
- **Project home** (`/project/{handle}`): the project's name, and cards that start onboarding an application, agent, API, or wallet in the project. The project's deployment pipeline is at `/project/{handle}/pipeline`.
- **Organization home** (`/home`): applications and agents, whose create actions first ask for a project, how the Console deploys to gateways, and the list of projects.
- **Managed types (not built yet, ships with the separate Console change):** a project's sidebar footer offers a dialog that changes the types the project manages, when the user may update projects and projects are optional.
- **Import / Export in a project (not built yet, ships with the separate Console change):** opened from a project, it is at `/project/{handle}/import-export` and `/project/{handle}/export`, and exports only that project.
- **Delete confirmation:** a dialog that closes only when the deletion succeeds. A refusal, such as `PRJ-1013` for a project that still holds resources, is shown with the reason from the API response.
- **Project-scoped pages:** each page reads the selected project's ID from `ProjectScopeProvider` in `@thunderid/configure-projects`, puts it in its query keys, and sends it on list and create requests. Without a project, a list shows what the API lists without a `projectId`, which on a Control Plane with optional projects leaves out project resources (see [Listing the resources of a project](#listing-the-resources-of-a-project)). The pages for applications, agents, flows, intents, organization units, notification templates, and verifiable credentials offer create only in a project. A role that belongs to another project opens the roles list instead of its edit page. In a flow's Provisioning step, the Assign group and Assign role pickers list the project's groups and roles and also those that belong to no project, since a project's flow can assign either.

An export from the organization selects every project, and the import and export summaries list them. An export from a project selects only that project (not built yet, ships with the separate Console change).

Not built yet: a project details page that shows the project ID and edits the display name and description.

The mockups are in [Discussion #5862](https://github.com/thunder-id/thunderid/discussions/5862).

### Configuration

One deployment-level key, set in the Control Plane `deployment.yaml` and read once at startup:

```yaml
project:
  required: false
```

| Key | Default | Description |
|---|---|---|
| `project.required` | `false` | Whether the project-level types require a project, every project manages every type, and the bootstrap adds the Default project (see [Optional and required projects](#optional-and-required-projects)). |

The Data Plane and the all-in-one server ignore the key, and their capabilities report `projects.required` as `false`.

## Requirements

### R1. A project groups configuration

**Requirement:** A Control Plane administrator can create, read, list, update, and delete projects.

**Acceptance criteria:**

- **AC1.1:** Given a valid handle and display name, when an administrator creates a project, then the project is created with a generated ID, and no organization unit is created.
- **AC1.2:** Given a UUID that no project uses, when an administrator creates a project with it as `id`, then the project has that ID.
- **AC1.3:** Given a UUID that a project already uses, when an administrator creates a project with it, then the request is refused with `PRJ-1006` and nothing is created.
- **AC1.4:** Given a handle that another project uses, when an administrator creates a project with it, then the request is refused with `PRJ-1012` and nothing is created.
- **AC1.5:** Given a project, when an administrator updates its display name and description, then the project reads them back.
- **AC1.6:** Given a project, when an administrator updates it with a different handle, then the request is refused with `PRJ-1007`.
- **AC1.7:** Given an empty project, when an administrator deletes it, then the project is gone.
- **AC1.8:** Given a project that holds a resource of any project-scoped type, when an administrator deletes it, or checks its deletion, then the request is refused with `PRJ-1013` and the project still exists.
- **AC1.9:** Given a caller without the `system` scope, when it calls any project operation, then the request is refused.
- **AC1.10:** Given a project create, update, or delete, when it completes or is refused, then a project audit event is published; and given a delete of a project that does not exist, then no event is published.

### R2. A deployment that requires projects starts with a Default project

**Requirement:** A Control Plane with `project.required` set has a Default project from its first start, and the system organization unit is configured.

**Acceptance criteria:**

- **AC2.1:** Given a new Control Plane with `project.required: true`, when it starts, then project `01900000-0000-7000-8000-000000000002` exists with handle `default`, and the project-level bootstrap resources are in it.
- **AC2.2:** Given a new all-in-one server, or a new Control Plane with `project.required: false`, when it starts, then no Default project exists and the bootstrap resources are at organization level.

### R3. A caller places a resource in a project

**Requirement:** A Control Plane caller creates and updates project-scoped resources with a project ID, and places them in any existing organization unit.

**Acceptance criteria:**

- **AC3.1:** Given a project, when a caller creates an application, agent, or flow with only its `projectId`, then the resource stores the project ID and is placed in the system organization unit.
- **AC3.2:** Given a project and one of its organization units, when a caller creates a resource with both, then the resource is placed in that organization unit.
- **AC3.3:** Given an organization unit of another project, or of no project, when a caller creates a resource with the project and that organization unit, then the resource is placed in that organization unit; and given an organization unit that does not exist, then the request is refused with the resource's own error for a unit that does not exist.
- **AC3.4:** Given a project ID that does not exist, when a caller creates a resource with it, then the request is refused with the resource's invalid-project error.
- **AC3.5:** Given `project.required: true` and a project-level type, when a caller creates one without a `projectId`, then the request is refused with the resource's project-required error; and given `project.required: false`, then it is created at organization level.
- **AC3.6:** Given a user, group, role, or resource server, when a caller creates one without a `projectId`, then it is created at organization level.
- **AC3.7:** Given a resource in a project, when a caller updates it without a `projectId`, then it keeps its project.
- **AC3.8:** Given the MCP tools that take `projectId`, when an agent creates a resource with one, then the same rules apply.
- **AC3.9:** Given `project.required: false` and a project that does not manage a type, when a caller creates a resource of that type in it, or moves one into it, then the request is refused with `PRJ-1017`.
- **AC3.10:** Given either value of `project.required`, when an administrator creates or updates a project with an unknown managed type, then the request is refused with `PRJ-1015`. Given `project.required: false`, when an update removes a type the project still holds resources of, then it is refused with `PRJ-1016` and the types stay as they were.
- **AC3.11:** Given `project.required: true`, when an administrator creates or updates a project with known managed types, or none, then the project manages and reports every type.
- **AC3.12:** Given `project.required: false`, when an administrator creates a project without `managedTypes`, then the project manages no type.

### R4. Organization units belong to a project

**Requirement:** On a Control Plane that requires projects, every organization unit other than the system one belongs to a project. On any Control Plane, an organization unit's tree stays in its project.

**Acceptance criteria:**

- **AC4.1:** Given a Control Plane with `project.required: true`, when a caller creates an organization unit without a `projectId`, then the request is refused with `OU-1023`.
- **AC4.2:** Given a parent in another project, when a caller creates an organization unit under it, then the request is refused with `OU-1024`; and under the system organization unit, it is created.
- **AC4.3:** Given the system organization unit, when a caller gives it a `projectId`, then the request is refused with `OU-1025`.
- **AC4.4:** Given an organization unit with descendants, when it moves to another project, then its descendants move with it.

### R5. A caller lists a project's resources

**Requirement:** A Control Plane caller lists the resources of a project by its project ID.

**Acceptance criteria:**

- **AC5.1:** Given resources in a project, when a caller lists with its `projectId`, then only those resources are listed.
- **AC5.2:** Given a `projectId` and an `ouId`, when a caller lists, then the project's resources in that organization unit are listed.
- **AC5.3:** Given a `projectId` that does not exist, when a caller lists, then the list is empty.
- **AC5.4:** Given a Control Plane with `project.required: false` and resources in a project and at organization level, when a caller that may list every organization unit lists without a `projectId`, then only the organization-level resources are listed; and with `includeAll=true`, every resource is listed.
- **AC5.5:** Given a Control Plane with `project.required: true`, when a caller lists applications, agents, flows, themes, layouts, notification templates, organization units, intents, credential configurations, or presentation definitions without a `projectId`, then every resource is listed; and users, groups, roles, and resource servers still leave out project resources unless `includeAll=true`.
- **AC5.6:** Given an `includeAll` value that is not a boolean, when a caller lists, then the request is refused with `400` and the list's invalid `includeAll` code.

### R6. The Data Plane is unchanged at runtime

**Requirement:** A Data Plane has no project API, keeps the `projectId` it receives, and behaves at runtime as it did before projects existed.

**Acceptance criteria:**

- **AC6.1:** Given an all-in-one server, when a caller requests `/projects`, then the route does not exist.
- **AC6.2:** Given an all-in-one server, when a resource request carries a `projectId` of any existing or unknown project, then the resource stores it unchecked.
- **AC6.3:** Given an all-in-one build, when its surface test runs, then it fails if `internal/project` is linked.
- **AC6.4:** Given a resource in a project, when a user authenticates against it at runtime, then sign-in and tokens behave as before projects existed.

### R7. A project keeps its ID across environments

**Requirement:** An operator exports projects and imports them into another environment with the same project IDs.

**Acceptance criteria:**

- **AC7.1:** Given a project, when an operator exports with its ID in `projects`, then a `project` document carries its ID, handle, display name, and description, and each of its resources carries the `projectId`.
- **AC7.2:** Given a project document and its resources, when an operator imports them into a Control Plane where none exists, then the project and its resources exist with the declared IDs.
- **AC7.3:** Given an existing project, when an operator imports it with upsert, then it takes the declared display name, description, and managed types, refused with `PRJ-1015` for an unknown type and `PRJ-1016` for a removed type the project still holds resources of; and without upsert, the import is refused with `PRJ-1006`.
- **AC7.4:** Given a Control Plane export, when an operator imports it into an all-in-one server, then the project documents are skipped and the resources are imported with their `projectId`.
- **AC7.5:** Given a Control Plane, when an operator exports from its own store with a `projectId` and wildcards, then the export holds the project's document, whether or not `projects` is in the request, and only that project's resources; a resource named by ID that belongs to no project is exported; and a resource named by ID that belongs to a different project refuses the export with `EXP-1006`. Through the default gateway (`options.throughDefaultGateway`), the export holds only the project's resources, each without its `projectId`, and not the project's document.
- **AC7.6:** Given a `projectId` that does not exist, when an operator exports with it, then the request is refused with `EXP-1005`; and on an all-in-one server, an export with any `projectId` is refused with `EXP-1004`.

### R8. AI agents manage projects through MCP

**Requirement:** An AI agent using the Control Plane MCP server lists, reads, creates, and updates projects, and works across several projects in one session.

**Acceptance criteria:**

- **AC8.1:** Given the Control Plane MCP server, when an agent lists its tools, then `list_projects`, `get_project_by_id`, `create_project`, and `update_project` are present, and no tool deletes a project.
- **AC8.2:** Given an agent that creates two projects, when it creates an application with each project's `projectId`, then each application stores its project's ID.

### R9. A gateway deploy can be scoped to one project

**Requirement:** An administrator deploys, promotes, reverts, and auto-syncs one project's changes to a gateway, without sending another project's own resources other than the ones it needs that the gateway does not hold.

**Acceptance criteria:**

- **AC9.1:** Given changes in two projects, when an administrator applies one project to a gateway, then only that project's resources and what they need are sent.
- **AC9.2:** Given a project that needs a resource of another project that the gateway does not hold, when it is applied, then that resource is sent as a need.
- **AC9.3:** Given a selection that names another project's resource the project does not need, or leaves out a required need, when it is applied, then the request is refused.
- **AC9.4:** Given a deploy scoped to a project, when an administrator reverts it, then only that project's own resources are restored.

### R10. Administrators work inside a project in the Console

**Requirement:** A Control Plane administrator switches between projects, and lists, creates, and deletes them, in the Console, and the project-scoped pages follow the selected project.

**Acceptance criteria:**

- **AC10.1 (not built yet, ships with the separate Console change):** Given required projects and a Default project, when an administrator opens the Console root, then the Default project's home opens; and given optional projects, then the organization home opens.
- **AC10.2:** Given a selected project, when an administrator opens a project-scoped list, then only that project's resources are listed.
- **AC10.3:** Given a selected project, when an administrator creates an application, then the request carries the project's `projectId`.
- **AC10.4:** Given no selected project, when an administrator opens the applications list, then it offers no create action.
- **AC10.5:** Given an administrator completes the create project page, when it is submitted, then the project is created and its applications open.
- **AC10.6:** Given a project that is not empty, when an administrator confirms its deletion, then the dialog stays open and shows why the deletion was refused.
- **AC10.7:** Given a project URL, when an administrator reloads the page, then the same project stays selected.
- **AC10.8 (not built yet, ships with the separate Console change):** Given optional projects and a user who may update projects, when the user changes a project's managed types from its sidebar footer, then the project manages the chosen types.
- **AC10.9 (not built yet, ships with the separate Console change):** Given a selected project, when an administrator exports from its Import / Export page, then only that project is exported.

## Open questions

1. **Project access.** A management token does not carry a project, and one caller may act across several projects. The agreed direction is a per-request, pluggable decision point that a deployment can delegate to an external authorization service. Until then every project operation needs the `system` scope. What is the local policy when no external service is configured, for example role assignments scoped to a project?
2. **Resources that are not organization-unit-bound.** Notification senders, translations, and server configuration stay at deployment level. Can a project administrator view or edit them?
3. **Cross-project references.** Should management APIs refuse a reference from a resource in one project to a resource in another, for example an application in project A using a role of project B, until a sharing model covers it?
4. **Users, groups, roles, and resource servers.** These stay optional while clients migrate. Should any of them become project-level, and should the Console create them only in a project?
5. **Runtime exposure.** Organization unit names surface in the `ouId`, `ouName`, and `ouHandle` token claims and in sign-up flows that let a user pick an organization unit. Should deployments that do not use B2B features be able to hide them?

The questions below come from optional projects ([Issue #7313](https://github.com/thunder-id/thunderid/issues/7313), [Discussion #7278](https://github.com/thunder-id/thunderid/discussions/7278)):

6. **Pickers in a project.** When a page in a project offers a resource to pick, such as a role, a flow, or an organization unit, should it offer organization-level resources, other projects' resources, or only the project's own?
7. **Moving resources between a project and the organization.** A resource can move into a project, but an application or agent cannot be taken out of one. Should a resource move from a project to the organization level, and back, and what happens to what references it?
8. **Switching modes.** Changing `project.required` moves no resource. Should the server help a deployment switch, for example by reporting organization-level resources of types that require a project, or project resources of types a project no longer manages?
9. **Deployment composition.** How is a deployment composed from organization-level resources and the resources of several projects, for gateway deploys and exports alike?
10. **Empty managed types on upgrade.** Upgraded projects, project documents exported before this change, samples, and old bundles manage no type, so their first resource is refused with `PRJ-1017`. Should an upgrade, or an import of a project document without `managedTypes`, give the project the types it already holds resources of, or every type?
11. **Declared resources and managed types.** Declared (file-based) resources are not checked against their project's managed types when they are loaded, so a declared resource can sit in a project that does not manage its type. Should loading refuse it, as the API does with `PRJ-1017`?

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-10-30 | Initial specification, recording the project management API (#6065), projects in export, import, and the bootstrap (#6141), and `projectId` on the application (#6189) and agent APIs. |
| 0.2 | 2026-11-03 | `projectId` on the application (#6189) and agent (#6271) APIs is merged. Records the Console project switcher, projects page, create and delete, and project-scoped applications (#6253), adds `OU-1004` for a name conflict, states that only applications and agents take a `projectId` so far, and extends the root organization unit restriction to imports. |
| 0.3 | 2026-11-30 | Records the implemented design: every project includes the system organization unit and resources store their `projectId` (#6348, #6374), replacing the root organization unit per project and the planned restriction on root organization units. Adds the resource levels, `projectId` on every project-scoped type, the project-required rule (#6676), project delete checks and the deletion check endpoint (#6751, #6901), audit events (#6560), gateway deploys scoped to a project, and the project-scoped Console URLs and pages. A project that holds resources directly is no longer out of scope. |
| 0.4 | 2026-12-11 | In a project, a flow's Provisioning step pickers also list the groups and roles that belong to no project (#7329). |
| 0.5 | 2026-12-14 | Adds the `project.required` deployment setting, the resource types a project manages (`managedTypes`, `PRJ-1015`, `PRJ-1016`, `PRJ-1017`), the Default project only when projects are required, organization lists that leave out project resources unless `includeAll` is set when projects are optional, `projects.required` in the capabilities, `managedTypes` on import and in the project MCP tools, dry runs that check flows and authorization details types against the managed types of a project the same import creates or upserts, the upgrade path and switching between modes, and export limited to a project. The project Import / Export and managed types in the Console, the Console opening the Default project at the root, and export from a project in the Console are not built yet; they ship with the separate Console change. |
| 0.6 | 2026-12-14 | Flow execution accepts and stores `projectId` on the start of a user or agent onboarding flow, so a user or agent onboarded in the Console belongs to the project being worked in. |
| 0.7 | 2026-12-14 | A resource in a project can be placed in any existing organization unit, not only the system organization unit or one of the project's, and the Console's organization unit pickers in a project list every unit. A unit that does not exist is refused with each type's own error. Provisional, pending the first open question of Discussion #7278. |
| 0.8 | 2026-12-16 | On the Control Plane, deleting a project and removing a managed type also check the default gateway, which lists the project's resources of the types it manages as the operator, adding `GTW-1053`. Deleting a project that does not exist runs no checks. |
