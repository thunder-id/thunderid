# Projects Threat Model

This model covers projects on the Control Plane: the project management API and MCP tools, the `projectId` that project-scoped resources carry, the placement of resources and organization units in a project, project deletion, and project export and import.

## Overview

A project groups the resources configured on the Control Plane. It is a record of its own in the `PROJECT` table, with an ID, a handle, a display name, and a description. A resource joins a project by carrying the project's ID in a `PROJECT_ID` column, and resource types differ in how they relate to projects:

- **Always in a project:** applications, agents, flows, organization units (except the system one), themes, layouts, notification templates, credential configurations, presentation definitions, and authorization detail types.
- **In a project or at deployment level:** users, groups, roles, and resource servers. A resource of these types may carry a project ID or none.
- **Deployment level only:** connections, user and agent types, translations, identity providers, and the system organization unit. These belong to no project.

A project resource that is bound to an organization unit sits either in the system organization unit, which every project shares, or in an organization unit that belongs to the same project. The entry points are `/projects` and `/projects/{id}/deletion-check`, the `list_projects`, `get_project_by_id`, `create_project`, and `update_project` MCP tools, the `projectId` field and query parameter on each project-scoped resource API, and the `project` declarative resource.

The security-relevant point is that a project is a configuration-time grouping, not an access boundary. Every Control Plane caller acts across the whole deployment, and nothing checks a caller against the project it names. A project decides where a resource is placed, what a project-scoped list returns, what a project-scoped deploy sends, and whether a project can be deleted. It does not decide who may read or change what. The Data Plane stores a `projectId` it receives without checking it, and sign-in and tokens never use it. Most of what follows comes from those two facts: the integrity of the placement rules, the consistency of `PROJECT_ID` across tables and databases, and the residual risks of a grouping that operators may mistake for isolation.

Cross-cutting concerns covered elsewhere: operator sign-in at a trusted issuer and the Control Plane permission catalog; gateway registration, configuration versions, the management API key, the managed import, and read-only marking on the Data Plane (Control Plane and Data Plane separation); organization unit authorization and sharing; the declarative import and export framework; the audit event bus. These are trust inputs here, not re-analysed. None of these areas has a threat model yet. The [Control Plane and Data Plane separation specification](../control-plane-data-plane-separation/spec.md) lists its threat model as an open question and a separate effort, and this section will link it once it exists.

## Scope

This model covers:

- `POST`, `GET`, `PUT`, and `DELETE` on `/projects` and `/projects/{id}`, and `GET /projects/{id}/deletion-check`.
- The project MCP tools on the Control Plane MCP server.
- Validation of `projectId` on create and update of each project-scoped resource, through `ValidateProjectOU` and `ProjectExists`.
- Project-scoped list requests (`?projectId=`).
- Organization units as members of a project: creation in a project, the parent rule, and moving an organization unit to another project.
- Project deletion: the entity check inside the delete transaction and the registered resource checks before it.
- Export of `project` documents, and import of declared projects on the Control Plane and their skipping on the Data Plane.
- The Default project in the bootstrap resources.
- The project audit events `project.create`, `project.update`, and `project.delete`.
- The Control Plane Console project scope, as far as it reaches the backend.

Out of scope (see the referenced companion models or the owning area):

- Operator authentication at the trusted issuer, token validation on the Control Plane, and the definition of the permission catalog. Owned by Control Plane and Data Plane separation; used here as a trust input.
- How a configuration version or a project-scoped deploy is built, diffed, applied, and reverted, the per-project deploy settings at `/projects/{id}/auto-sync`, the management API key, and the managed import. Owned by Control Plane and Data Plane separation. This model covers only what the project contributes to them.
- Organization unit authorization, sharing, and the dependency registry that refuses to delete a non-empty organization unit. Owned by the organization unit and sharing areas.
- The behaviour of each resource API apart from its `projectId` handling.
- Runtime authentication, token issuance, and authorization on the Data Plane, which never read a project.
- Per-project access control, which is not built (see [Residual risks](#residual-risks-open-items)).

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    OP[Operator or automation<br/>Console, API client]
    AG[AI agent<br/>MCP client]
    FILE[Declarative resource files<br/>import payload]
  end
  subgraph CP ["Trust boundary: Control Plane"]
    SEC[Security middleware<br/>trusted issuer token,<br/>path and tool permission map]
    PH[Project handler<br/>and MCP tools]
    RH[Resource handlers<br/>and MCP tools]
    IMP[Importer and exporter]
    GW[Gateway service<br/>project deploy]
    PS[Project service]
    RS[Resource services<br/>application, agent, flow, OU, ...]
    OUS[Organization unit service]
    BUS[Audit event bus]
    PDB[(PROJECT)]
    EDB[(ENTITY, ORGANIZATION_UNIT<br/>PROJECT_ID column)]
    CDB[(Configuration database<br/>themes, layouts, flows, templates, ...)]
  end
  subgraph DP ["Trust boundary: Data Plane"]
    DPI[Managed import<br/>projectId stored unchecked]
  end
  OP -->|HTTPS + bearer token| SEC
  AG -->|HTTPS + bearer token| SEC
  FILE -->|HTTPS + bearer token: POST /import| SEC
  SEC --> PH
  SEC --> RH
  SEC --> IMP
  SEC --> GW
  PH --> PS
  IMP --> PS
  RH --> RS
  RS -. ValidateProjectOU, ProjectExists .-> PS
  PS -. GetOrganizationUnitProjectID .-> OUS
  PS -. resource checks before delete .-> RS
  PS --> PDB
  PS -. entity check inside delete .-> EDB
  RS --> EDB
  RS --> CDB
  PS --> BUS
  GW -->|HTTPS + API-Key| DPI
```

The trust boundary is the Control Plane's listener. Everything a caller sends crosses it once, at the security middleware, which authenticates the token against the trusted issuer and maps the path or MCP tool to a single permission. Behind that point, the project service and the resource services have no access check of their own, and act for a caller who may touch any project. The second boundary is the gateway, where a project's resources leave the Control Plane for a Data Plane. The Data Plane trusts the management API key, not the project, and stores `projectId` as an attribute it does not check.

### Components

| Component | Task |
| --- | --- |
| Project handler and MCP tools | Decode and sanitize the request, call the project service, and map its errors to statuses. The MCP server offers list, get, create, and update, and no delete |
| Project service | Validates ID, handle, display name, and description. Creates a project in one transaction that checks the ID and handle, with unique indexes as the backstop. Refuses a handle change. Answers `ValidateProjectOU` and `ProjectExists` for the resource services. Deletes a project only when every resource check and the entity check find nothing. Attempts to publish an audit event, best-effort, for each create, update, and delete attempt, except a delete that found no project to remove |
| Project store | Persists `PROJECT` in the entity database, keyed by `DEPLOYMENT_ID` and `ID`, with a unique index on `(DEPLOYMENT_ID, HANDLE)` |
| Resource services | Take `projectId` on create, update, and list. Where the type is project-required (`internal/system/projectscope`), refuse a create without one. Validate the ID through the project service, then store it in their own `PROJECT_ID` column. On the Data Plane, the validator is nil and the ID is stored unchecked |
| Organization unit service | Requires a project for every organization unit except the system one, requires the parent to be in the same project or to be the system organization unit, and moves an organization unit's descendants with it when its project changes |
| Importer and exporter | Export each project as a `project` document. On the Control Plane, import declared projects before organization units and every other resource. On the Data Plane, skip `project` documents |
| Gateway service | Deploys, reverts, and reports on one project at a time |
| Security middleware | Authenticates the trusted issuer token and enforces one permission per path or tool: `system:project:view`, `:create`, `:update`, or `:delete` for the project paths and tools |
| Control Plane Console | Keeps the selected project in the route (`/project/:projectHandle`), resolves it against `GET /projects`, and sends its ID as a list filter or a body field. The backend treats neither as an access decision |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Project administrator | Creates, renames, and deletes projects | `system:project:create`, `:update`, `:delete` |
| Project viewer | Lists and reads projects, and checks whether one can be deleted when it also holds the delete permission | `system:project:view` |
| Resource administrator | Creates and updates resources in a project, and moves organization units between projects | The resource's own permission, for example `system:application:create` or the organization unit update permission |
| Import operator | Imports declarative resources that declare projects, and exports them | The root `system` permission |
| AI agent | Calls the project and resource MCP tools with a token that carries some of the permissions above | The permissions on its token |
| Gateway | A Data Plane that receives a project's resources through the managed import | Management API key, outside this model |
| Unauthenticated caller | Reaches the Control Plane listener without a valid token | None |

#### Entitlement matrix

| Actor | List and read projects | Create a project | Update a project | Delete a project | Place a resource in any project | Import projects |
| --- | --- | --- | --- | --- | --- | --- |
| Project administrator | [Yes], with view | [Yes] | [Yes] | [Yes] | [No], unless it also holds the resource permission | [No] |
| Project viewer | [Yes] | [No] | [No] | [No] | [No] | [No] |
| Resource administrator | [No], unless it also holds view | [No] | [No] | [No] | [Yes], every project in the deployment | [No] |
| Import operator | [Yes] | [Yes], through import | [Yes], through import with upsert | [No] through import, which never deletes a project. [Yes] through the API, since the root permission covers `system:project:delete` | [Yes], through import | [Yes] |
| AI agent | As its token | As its token | As its token | [No], no delete tool | As its token | As its token |
| Gateway | [No] | [No] | [No] | [No] | [No] | [No] |
| Unauthenticated caller | [No] | [No] | [No] | [No] | [No] | [No] |

An actor that holds the root `system` permission, such as the import operator, also holds every project and resource permission, and so reaches every API action in this matrix.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Trusted issuer and permission catalog | Operators sign in at a Data Plane the Control Plane trusts as an issuer. The Control Plane checks issuer, audience, and signature, and the path and tool permission map decides the single permission each request needs. Owned by Control Plane and Data Plane separation |
| Organization unit service | Answers which project an organization unit is in, which organization unit is the system one, and whether an organization unit or its subtree still holds resources. Owned by the organization unit area |
| Resource services | Each one validates and stores its own `PROJECT_ID`, and registers a resource check that the project service runs before a delete |
| Entity database | Holds `PROJECT`, and `ENTITY` and `ORGANIZATION_UNIT` with their `PROJECT_ID` columns. The entity check and the delete share one transaction here |
| Configuration database | Holds themes, layouts, flows, notification templates, and the other configuration resources. A project delete cannot cover it in the same transaction |
| Declarative import and export | Orders documents, applies upsert, and reports outcomes. Requires the root permission. Owned by the import framework |
| Gateway and managed import | Carries a project's resources to a Data Plane over HTTPS with the management API key. Owned by Control Plane and Data Plane separation |
| Audit event bus | Delivers `project.*` events to whatever sink the operator configured |

## Threats and mitigations

### Out-of-scope interactions and risks

- Forgery of an operator token, compromise of the trusted issuer, or a wrong permission in the catalog. Owned by Control Plane and Data Plane separation. This model takes "the caller holds the permission the map requires" as a trust input and analyses what such a caller can then do.
- Disclosure or misuse of the management API key, and tampering with a deploy in transit. Owned by Control Plane and Data Plane separation.
- A resource API that leaks or mishandles its own data apart from `projectId`. Owned by that resource's area.
- Data Plane runtime isolation between projects. There is none by design: hard isolation is a deployment (environment) concern, separated by `DEPLOYMENT_ID`.
- Delivery guarantees of the audit event bus. Every service, the project service included, publishes audit events on a best-effort basis; whether a dropped or failed publish must fail the change is the audit area's decision.
- Free text that an MCP tool returns, such as a project's display name or description, being taken as an instruction by the AI agent that reads it. This applies to every MCP tool that returns operator-written text, not to projects alone, and how tool output is treated is the MCP client's concern. Marking operator-written fields as such in tool results would help every tool and belongs to the MCP area (tracking issue to be raised). Which characters such text may hold is covered here, in interaction 01 threat 5.

### Interactions

#### 01: Managing projects through the API

**Description**

An operator creates, lists, reads, updates, and deletes projects at `/projects`, and asks whether a project can be deleted at `/projects/{id}/deletion-check`. The handler sanitizes every string field. Create accepts an optional caller-supplied ID, which must be a UUID that no project uses, and otherwise generates a UUIDv7. The handle must be valid and unused, the display name must be present and at most 100 characters, and the description at most 255 characters. The ID and handle are checked inside the create transaction, and unique indexes refuse a concurrent create that passes the checks. Update replaces the display name and description, and refuses a request that changes the handle. List is paged, with `limit` between 1 and the server's maximum page size and a non-negative `offset`.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator, Console, or API client | Security middleware, project handler, project service | `PROJECT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Operator
  participant M as Security middleware
  participant H as Project handler
  participant S as Project service
  participant D as PROJECT
  participant B as Audit bus
  C->>M: POST /projects with bearer token
  M->>M: verify token, require system:project:create
  M->>H: request
  H->>S: CreateProject(sanitized request)
  S->>D: in one transaction: check ID, check handle, insert
  D->>S: commit, or unique index conflict
  S->>B: project.create, succeeded or failed
  S->>H: project, or PRJ error
  H->>C: 201, 400, 409
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Project ID, handle, display name, description, and creation time. Configuration metadata, no secret or personal data |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | On the Control Plane listener |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | Control Plane only. The Data Plane does not register `/projects` |
| Authorization and Access Control | `system:project:view` for list and get, `system:project:create`, `:update`, and `:delete` for the writes, and `system:project:delete` for the deletion check. No per-project check | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A caller with only `system:project:view` creates, renames, or deletes projects, or a caller with no project permission reaches the API at all | [No] | The path permission map assigns one permission per method and path, and a path with no entry needs the root permission. The deletion check needs the delete permission, because it reveals what the delete would find |
| 2 | [Elevation of Privilege] | An operator with a Data Plane token reaches the project API on a Data Plane, where operators do not expect a project surface and where the Control Plane's permission catalog is not declared | [No] | The Data Plane never calls `project.Initialize`, so the routes do not exist there, and a surface test fails the all-in-one build if it links `internal/project`. Where no project permission is declared, the project actions fall back to the root permission |
| 3 | [Operational Risk] | Two operators, or an operator and an import, create projects at the same moment with the same ID or handle, leaving two projects that resources and deploys cannot tell apart | [No] | Both are checked inside the create transaction, and the primary key on `(DEPLOYMENT_ID, ID)` and the unique index on `(DEPLOYMENT_ID, HANDLE)` refuse the second insert, which is mapped to `PRJ-1006` or `PRJ-1012` |
| 4 | [Tampering] | An operator renaming a project, or an import with upsert, changes its handle, which the Console's URLs name the project by (`/project/:projectHandle`), so bookmarks and shared links open another project or none | [No] | The handle cannot change. An update that sends a different handle is refused with `PRJ-1007`, and an import with upsert takes only the display name and description. Deploys, imports, and declarative resources name a project by its ID, never by its handle, so the handle matters only to Console URLs |
| 5 | [Security Risk] | An operator, an AI agent, or an import file author puts markup or invisible characters in a display name or description, which later render in the Console or in an export, or reach an AI agent through a tool result | [Yes], bounded | Every string field is sanitized at the handler and the tools (`SanitizeString`), and lengths are bounded in runes. Sanitization removes control characters (Unicode category Cc) other than newline and tab, but keeps format characters (category Cf), such as zero-width characters and bidirectional overrides and isolates, so a name can look like another or reorder how it displays. Markup is escaped at the rendering sinks, not on input. The sanitizer is shared by every resource, so narrowing it is a change for every resource's string fields. Recorded as a residual |
| 6 | [Denial of Service] | A large `limit` or a negative `offset` makes a list query expensive or fail | [No] | `limit` is bounded by the server's maximum page size and `offset` must be non-negative; anything else is refused with `PRJ-1008` or `PRJ-1009` |
| 7 | [Information Disclosure] | `GET /projects/{id}`, the deletion check, and the difference between "project not found" and "organization unit not in project" on resource writes reveal whether a project ID exists | [No], accepted | Only an authenticated Control Plane operator gets an answer. A caller with `system:project:view` already lists every project. A caller with only a resource permission learns whether a given ID exists. A caller with only `system:project:delete` also learns, through the deletion check, whether that project still holds resources. Neither learns the project's name, handle, or which resources it holds, and both must already know the ID. A generated ID is a UUIDv7 whose random bits make it infeasible to guess. A caller-supplied ID is only as hard to guess as its supplier made it, so a deployment that supplies predictable IDs accepts that their existence can be probed by these callers. A caller with a resource's view permission already sees the project IDs its resources carry |
| 8 | [Repudiation] | An operator creates a project whose display name looks like another project's, or renames one, and another operator acts on the wrong project or cannot trace what the rename changed | [Yes], bounded | Display names are not unique; only the handle is, and the Console shows the handle in its URL. `project.update` records the actor, the project ID, and the outcome, but not the old and new display name and description, as for every configuration event (checklist item 14). Recording old and new values belongs to the audit area. Recorded as a residual |

#### 02: Managing projects through MCP tools

**Description**

An AI agent calls `list_projects`, `get_project_by_id`, `create_project`, or `update_project` on the Control Plane MCP server. The tools call the same project service as the API. There is no tool that deletes a project. Project writes, through the API or the tools, are not part of a configuration version: a version is captured only on request, through the API or the capture tool, from the default gateway's export, which holds no projects, and it is attributed to whoever captured it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| AI agent | MCP server, tool permission map, project tools | `PROJECT` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as AI agent
  participant M as MCP server
  participant T as Project tools
  participant S as Project service
  A->>M: tools/call create_project with bearer token
  M->>M: require system:project:create for the tool
  M->>T: input
  T->>S: CreateProject
  S->>T: project, or error
  T->>A: tool result
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | As interaction 01 |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | Control Plane MCP server only |
| Authorization and Access Control | One permission per tool. A tool not in the map needs the root permission | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A tool reaches the service with weaker checks than the API, so an agent does through MCP what its token does not allow over REST | [No] | The MCP server resolves each tool to the same permissions the API paths use, and both call the same service methods with the same validation |
| 2 | [Denial of Service] | An agent acting on a misread instruction deletes projects in bulk | [No] | There is no delete tool. Deleting a project needs the API and `system:project:delete`, and a non-empty project cannot be deleted at all |

#### 03: Placing a resource in a project

**Description**

A resource create or update request carries a `projectId`. For the project-required types (application, agent, flow, organization unit, theme, layout, notification template, credential configuration, presentation definition, authorization detail type), the Control Plane refuses a create without one. Users, groups, roles, and resource servers exist at deployment level as well as in a project, so for them it is optional. Applications, agents, flows, users, groups, roles, resource servers, notification templates, credential configurations, and presentation definitions call `ValidateProjectOU`: the project must exist, and the resource's organization unit must be the system organization unit or one whose project is this project. Themes, layouts, and authorization detail types are not bound to an organization unit and call `ProjectExists`. The resource stores the ID in its own `PROJECT_ID` column.

The server also creates resources itself. When `flow.auto_infer_registration` is on, a sign-in flow's create also writes an inferred registration flow, straight to the flow store. The inferred flow takes the organization unit of the sign-in flow but no project (threat 7). The setting defaults to false in `values.yaml` and the server's `default.json`, while the Helm README and the configuration documentation describe it as true, so it may be on in some deployments.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Resource administrator or AI agent | Resource handler or MCP tool, resource service, project service, organization unit service | The resource's row and its `PROJECT_ID` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant R as Resource service
  participant P as Project service
  participant O as OU service
  participant D as Resource store
  C->>R: create with projectId and ouId
  R->>R: projectId required for this type?
  R->>P: ValidateProjectOU(projectId, ouId)
  P->>P: project exists, else PRJ-1002
  P->>O: system OU ID, project of ouId
  O->>P: answers
  P->>R: ok, or PRJ-1010
  R->>D: store resource with PROJECT_ID
  R->>C: resource, or the type's own invalid project or OU-not-in-project error
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | The project ID is an identifier, not a secret |
| Communication medium | [M-NT], [M-IN], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The resource's own permission. The project named is not checked against the caller | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | A resource administrator, an AI agent, or an import file author names a project that does not exist, or names a project while the resource sits in another project's organization unit, so project lists, deploys, and deletion checks see it in the wrong place | [Yes], during a concurrent delete | `ValidateProjectOU` refuses a missing project and an organization unit outside the project, and the check runs in the service layer, so the API, the MCP tools, and service-to-service creates on the Control Plane apply it alike. Flow updates re-check it. A create that passed the check while the project was being deleted can still keep the deleted project's ID, which is interaction 06 threat 2. A write made on the default gateway's own management API is not checked, which is threat 5 |
| 2 | [Elevation of Privilege] | A resource administrator allowed to create applications for one product creates or moves them into another team's project, and the next project-scoped deploy carries them to that team's gateways | [Yes], accepted (known limitation) | Possible today: a resource permission is deployment-wide, so placing a resource in any project is within what the caller was granted. The tracked control is a per-project access decision point (spec open question on project access, [#5861](https://github.com/thunder-id/thunderid/issues/5861)). The interim guidance is separate deployments for teams that need separation. Recorded as a residual |
| 3 | [Tampering] | A resource administrator, an AI agent, or an import file author creates a project-required resource without a project, so it belongs to no project and is never deployed by, listed in, or counted against one | [No] on the Control Plane | The project-required list refuses it. Users, groups, roles, and resource servers are not on the list, because they exist at deployment level as well as in a project. One created without a project is a deployment-level resource, which a project-scoped deploy carries only when a project resource names it |
| 4 | [Tampering] | A resource administrator of project A, an AI agent, or an import file author makes a resource in A reference a flow, theme, layout, role, or resource server of project B, so changing or deleting B's resource changes A's behaviour, and a deploy of A depends on B | [Yes], bounded | Management APIs do not refuse cross-project references. The gateway deploy carries another project's resources only as `needed` and refuses a selection of another project's resources (`GTW-1039`), so a project deploy never silently ships another project's own changes. Whether to refuse such references at write time is a spec open question. Recorded as a residual |
| 5 | [Tampering] | A Data Plane administrator, an import with the management API key, or the author of a crafted import file sets a `projectId` on a Data Plane resource that no project matches, or that names another project. On the default gateway, where configuration is authored, the Control Plane reads that ID: its project deletion check counts the gateway's resources by `projectId`, a project export keeps the gateway documents whose `projectId` matches, and a project-scoped deploy takes ownership from it. So a planted ID can block a project delete with `PRJ-1013`, or put a resource into another project's export or deploy, where the gateway may refuse it as another project's (`GTW-1039`) | [Yes], bounded | By design the Data Plane has no project table and stores the ID unchecked. Sign-in, tokens, and authorization never read it, and the planter gains no access, because it already administers the Data Plane. The impact is on project deletion, export, and deploy scoping, and an operator reading Data Plane resources may also see a misleading project. Most types bound the ID to 36 characters; applications, agents, roles, users, and resource servers do not. Recorded as a residual |
| 6 | [Information Disclosure] | A resource administrator places a resource in the system organization unit, which every project shares, and it appears in another project's organization unit tree | [No] | Project lists filter on the resource's own `PROJECT_ID`, not on the organization unit, so a resource in the system organization unit is listed only under its own project |
| 7 | [Operational Risk] | With `flow.auto_infer_registration` on, a sign-in flow's create makes the server write an inferred registration flow with no project, so it is in no project's lists, deploys, or deletion checks | [Yes] | The inferred flow copies the sign-in flow's organization unit but not its project, and it is written straight to the store, past `ValidateProjectOU`. It gives nobody access they lack: the caller already created the sign-in flow. The fix is to copy the sign-in flow's project to the inferred flow. Recorded as a residual |

#### 04: Listing a project's resources

**Description**

A list request with `?projectId=` returns the resources whose `PROJECT_ID` matches, optionally narrowed to an organization unit. Over REST, a `projectId` that is present but empty returns an empty list. The MCP list tools cannot tell an empty `projectId` from an omitted one, so both list at organization level: when projects are optional, the organization list leaves out project resources unless `includeAll` is set, and when projects are required, it returns every resource in the deployment. The user list tool returns every user in either mode. The project-scoped application list resolves its applications' inbound clients through the deployment-wide client list, which the composite store refuses above 1000 clients (threat 3). The list does not check that the project exists: an ID that names no project returns the resources that still carry it, which is none unless a deleted project left one behind (interaction 06 threat 2).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator, Console, or AI agent | Resource handler, resource service | Resource rows filtered by `PROJECT_ID` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant R as Resource service
  participant D as Resource store
  C->>R: GET /applications?projectId=...
  R->>D: select where PROJECT_ID = ?
  D->>R: rows, possibly none
  R->>C: page
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Resource configuration, as the resource's own read returns it |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The resource's view permission. The filter is not an access decision | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Information Disclosure] | A resource viewer of one team, or an AI agent, reads another project's resources by passing its ID | [No], by design | The caller already holds the deployment-wide view permission for that resource type and can list it without a filter. The project filter narrows a list, it does not widen access. See the per-project access limitation |
| 2 | [Information Disclosure] | A Console or script that has not yet resolved its project sends an empty `projectId` over REST, which is treated as "no filter", so it lists everything and shows it as the project's | [No] | Over REST, an empty `projectId` returns nothing rather than every resource |
| 3 | [Denial of Service] | A deployment grows past 1000 applications, and every project-scoped application list then fails, however few applications the project holds; for the other types, a list filtered by project scans a whole table | [Yes], bounded, for applications | `PROJECT_ID` is indexed on `ENTITY` and `ORGANIZATION_UNIT`, and the other lists are paged. The application list is not paged: it reads up to 1000 of the project's entities and then loads the deployment-wide inbound client list, which the composite store refuses with `ErrorResultLimitExceeded` above 1000 clients. No test covers it. The fix is to fetch inbound clients by the listed entity IDs. Recorded as a residual |
| 4 | [Operational Risk] | An AI agent or script that loses its project variable calls an MCP list tool with an empty `projectId` and gets the organization list, which, when projects are required, is the whole deployment, and then acts on other projects' resources as if they were its own | [Yes], bounded | No access is gained: the caller already holds the deployment-wide view permission for the type. The fix is to make an empty `projectId` on the tools behave as it does over REST, or to require an explicit `includeAll` for an unfiltered list. Recorded as a residual |

#### 05: Organization units in a project, and moving them

**Description**

On the Control Plane every organization unit except the system one belongs to a project. Create requires an existing project, and the parent must be in the same project or be the system organization unit. The system organization unit cannot be given a project. An update that names another project, or another parent, re-runs those checks, and moves every descendant to the new project. Before the move, every descendant must be neither declarative nor managed, and the unit and its subtree must hold no resource other than child organization units. A project still holding organization units cannot be deleted.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Resource administrator with the organization unit permissions | Organization unit service, project service, dependency registry | `ORGANIZATION_UNIT.PROJECT_ID` of the unit and its descendants |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant O as OU service
  participant P as Project service
  participant R as Dependency registry
  participant D as ORGANIZATION_UNIT
  C->>O: PUT /organization-units/{id} with another projectId
  O->>P: project exists
  O->>O: parent is in the project, or is the system OU
  O->>O: descendants not declarative, not managed
  O->>R: subtree holds resources? (only when leaving a project)
  R->>O: none, or refuse
  O->>D: update the unit and its descendants
  O->>C: unit, or error
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The organization unit permissions. Moving a unit needs only the update permission | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | An organization unit administrator, or an import, builds a unit tree that spans two projects, so a resource in a child unit belongs to one project while its parent belongs to another, and deploys and deletes disagree about it | [No], except during a concurrent move | The parent must be in the same project or be the system organization unit, and a move takes every descendant along in one update. Child create and re-parenting read the parent's project without a lock, and the move's descendant update is not serialized with them, so a child created or re-parented under the unit while it moves can keep the old project. That takes two operators acting on the same unit at once. Recorded with the concurrency residual |
| 2 | [Tampering] | An organization unit administrator moves a unit out of a project while it holds resources, so those resources keep the old project's ID while sitting in another project's unit | [No] as a security threat | The move is refused while the unit or any descendant holds a resource, and the check fails closed when the dependency registry cannot answer. The check and the move are not serialized with resource writes, so a resource created in the unit while it is being moved can keep the old project's ID. Like interaction 06 threat 2, it takes two operators acting on the same unit at once and gives nobody access they lack. Recorded with that residual |
| 3 | [Elevation of Privilege] | An operator on a Data Plane moves a unit that the Data Plane received from a Control Plane deploy, breaking the Control Plane's view of it | [No] | Every descendant must pass `refuseChange`, which refuses declarative and managed units |
| 4 | [Information Disclosure] | An organization unit administrator puts a unit under the system organization unit, which every project shares, makes it visible to every project | [No] | A unit is listed under its own `PROJECT_ID`. Placement under the system organization unit shares the parent, not the unit |

#### 06: Deleting a project

**Description**

`DELETE /projects/{id}` first reads the project. When no project with the ID exists, the delete succeeds with `204` and no audit event, without running any check, even if stray resources still carry the ID: a check can call another plane, which can fail, so a missing project is not checked. For an existing project, it runs the registered resource checks, one per resource type (organization units, resource servers, authorization detail types, groups, roles, notification templates, credential configurations, presentation definitions, flows, themes, and layouts), and the check that the default gateway holds none of the project's resources, before any transaction. Then, in one transaction in the entity database, it checks that no application, agent, or user still carries the project's ID and deletes the project. Any resource found refuses the delete with `PRJ-1013`. `GET /projects/{id}/deletion-check` runs the same checks without deleting, with one difference: for a project that does not exist, it returns `PRJ-1002` with `404`, where the delete succeeds. A script that deletes and then checks should therefore read a `204` delete as "not present", not as "checked and removed".

The checks read each type's composite store, so a resource declared in a file that names the project is counted. No API removes a declared resource, so such a project can be deleted only after the file is changed and the server reloads it. The Default project that the bootstrap resources create has no special protection: it is refused only while resources remain in it. Once it is empty it can be deleted, but a later bootstrap run adds it again, with the same ID, and places the bootstrap's project-scoped resources that name no project in it. A deploy that still names the deleted project's ID is refused until then, as for any project that does not exist.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Project administrator | Project service, resource checks, entity database transaction | `PROJECT` row |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant S as Project service
  participant RC as Resource checks
  participant E as Entity database
  participant B as Audit bus
  C->>S: DeleteProject(id)
  loop each registered check
    S->>RC: any resource of this type in the project?
    RC->>S: yes refuses with PRJ-1013
  end
  S->>E: begin
  S->>E: any ENTITY with PROJECT_ID = id?
  S->>E: delete PROJECT row
  E->>S: commit
  S->>B: project.delete
  S->>C: 204, 409
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | |
| Communication medium | [M-NT], [M-DB] | Spans the entity and configuration databases |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | |
| Accessibility | [Restricted] | API only; no MCP tool |
| Authorization and Access Control | `system:project:delete`, for both the delete and the deletion check | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Denial of Service] | An operator with `system:project:delete` deletes a project while it still holds applications or flows, leaving them in no project and out of every project-scoped deploy | [No] | A delete is refused with `PRJ-1013` while any resource still carries the project's ID. Applications, agents, and users are found by the entity check inside the delete transaction. Every other project-scoped type, flows included, is found by its registered resource check before the transaction. Neither check locks anything, so a create running at the same moment is threat 2 |
| 2 | [Operational Risk] | One operator creates a resource while another deletes the project, after its check has run, and keeps the ID of a project that no longer exists, so it is in no project's lists, deploys, or deletion checks. A project later created with the same ID, for example by re-importing it, picks the resource up again | [No] as a security threat | The resource checks run before the delete transaction, and resources in the configuration database cannot join it; the service comment records the gap. Inside the transaction, the entity check is a plain read that takes no lock, and `PROJECT_ID` has no foreign key, so an application, agent, or user whose create checked the project before the delete committed can still be written after it. It takes a resource create that names the project inside the window of one delete, so in practice it is two operators acting on the same project at once. Nobody gains access through it: permissions are deployment-wide, so whoever can create or reuse the project already reaches the resource. The outcome is a stray resource, found by listing the resource type without a project filter. Recorded as a residual |
| 3 | [Repudiation] | A caller with `system:project:delete` repeatedly deletes made-up IDs, filling the audit log with deletions that never happened | [No] | A delete that found nothing succeeds without an event, so no caller can record the deletion of an ID it invented |
| 4 | [Information Disclosure] | A caller with only `system:project:delete` uses the deletion check to learn which resources are in a project it cannot list | [No] | It answers whether the project exists and whether it still holds resources, needs the delete permission, and names no resource (interaction 01 threat 7) |
| 5 | [Operational Risk] | A developer adds a project-scoped resource type without registering a resource check, so a delete leaves its resources behind | [Yes], bounded | Every project-scoped type today is covered by a registered check or by the entity check. The checks are registered by hand when the Control Plane starts, and no test fails when a table gains a `PROJECT_ID` column without a check, so this rests on a convention. The fix is a test that reads the database scripts for tables with `PROJECT_ID`, matches each to a registered check, and allowlists the gateway bookkeeping tables. Recorded as a residual |

#### 07: Exporting and importing projects

**Description**

Export writes each selected project as a `project` document with its ID, handle, display name, and description. On the Control Plane, import processes projects before organization units and every other resource. A declared project is validated as on create: a UUID ID, a valid handle, and bounded display name and description. A project that does not exist is created with the declared ID. An existing one, with upsert, takes the declared display name and description as they are, and without upsert is refused with `PRJ-1006`. Upsert is on unless the request turns it off, so a plain re-import of an older export replaces an existing project's display name and description, and a document without a description clears it. A different handle for an existing project is refused. Import never deletes a project.

A dry run checks a declared project as a real import does, through `PreviewImportProject`, so it reports the same conflicts. It does not check the project of organization units and users: their dry run reports success after only looking up whether they exist, so it can report success for one that the real import refuses. A dry run writes nothing.

A deploy carries no `project` documents: a configuration version is captured from the default gateway, whose export holds no projects, and the gateway takes a resource's project from its `projectId`. A Data Plane meets `project` documents only in an import file taken from a Control Plane export. It skips them, and stores the `projectId` of the resources that follow without checking it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Import operator | Importer, project service | `PROJECT` on the Control Plane; nothing on the Data Plane |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Import operator
  participant I as Importer
  participant S as Project service
  participant D as PROJECT
  C->>I: POST /import with project documents
  I->>I: order: projects first
  I->>S: ImportProject(id, handle, name, description, upsert)
  S->>D: create, or update name and description
  S->>I: outcome
  I->>C: per-document outcomes
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Project documents hold no secret |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Bearer token from the trusted issuer | On a Data Plane, the management API key |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The root `system` permission for import and export | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | Import is used to create or rename projects by a caller without project permissions | [No] | Import and export need the root permission, which is wider than any project permission |
| 2 | [Tampering] | An import file author overwrites an existing project's handle, so later deploys bind to the wrong project | [No] | Without upsert an existing ID is a conflict, and with upsert only the display name and description change. Upsert is the default, so a re-import of an older export does replace those two fields, which is the intended last-writer-wins behaviour of declarative configuration and not a handle change |
| 3 | [Tampering] | An import file author declares a resource in a project before the project exists, so it is stored in no project | [No] | Projects are imported before organization units and every other resource, and resource validation then refuses an unknown project |
| 4 | [Tampering] | The author of a crafted import file deletes projects through it | [No] | Import has no project delete path |
| 5 | [Operational Risk] | An import operator imports a Control Plane export, with its `project` documents, into a Data Plane, which fails, or creates a project surface it does not serve | [No] | The Data Plane skips `project` documents with a success outcome, so the rest of the import proceeds. A deploy never carries them |
| 6 | [Operational Risk] | An import operator runs a dry run, sees success, and then the real import refuses an organization unit or user for its project | [Yes], bounded | The dry run checks projects, flows, and authorization detail types against the planned projects, but not the project of organization units and users. A dry run writes nothing, so this is a misleading preview, not a security gap. Recorded as a residual |

#### 08: Recording project changes

**Description**

For every create, update, and delete attempt that reaches the project service, the service attempts to publish `project.create`, `project.update`, or `project.delete` after the change commits or is refused, except a delete that found no project to remove. A request refused before the service, such as one whose body fails to decode, publishes nothing. The payload carries the actor and on-behalf-of, the target project ID capped at 128 characters, the action, the outcome, and, when the caller's TCP peer is a public address, the client IP address and user agent. Forwarded headers are not read, so behind a proxy, ingress, or load balancer neither client field is recorded. A failed update or delete keeps the requested ID as evidence of what was probed. A failed create, from the API or an import, records no target ID. An import is recorded as a create or an update. No record carries the old and new values.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Project service | Audit event bus | Operator's audit sink |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant S as Project service
  participant B as Audit bus
  participant K as Operator sink
  S->>B: project.update with actor, target, outcome, client
  B->>K: event
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Actor identifier and client IP address |
| Communication medium | [M-IN], then the sink's medium | |
| Transport security | Owned by the sink | |
| Authentication | Owned by the sink | |
| Accessibility | [Restricted] | Operator access to audit records |
| Authorization and Access Control | Owned by the deployment | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Repudiation] | A project is created, renamed, or deleted with no record of who did it | [Yes], bounded | For every attempt that reaches the project service, successful or refused, the service attempts to publish an event with the actor. Publication is best-effort, as it is for every audit event: a publish that fails, for example after the bus has shut down, is logged and does not fail the change, and an event for a subscriber whose queue is full is dropped and noted. So a change can succeed without its event in those cases. Delivery guarantees belong to the audit event bus, which is out of scope here, and are tracked in [#5588](https://github.com/thunder-id/thunderid/issues/5588). A request refused before the service, such as a body that fails to decode, changed nothing and publishes no event. The one exception is a delete that found no project to remove, which changed nothing and is left out so a caller cannot record the deletion of an ID it made up (interaction 06 threat 3) |
| 2 | [Security Risk] | A caller sends a requested ID carrying control characters or a very long value, which corrupts the audit sink | [No] | The target ID is capped and the sink escapes it |

## Security Review Checklist

A review aid that complements the threat model. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | Project fields are sanitized and bounded, the ID is a UUID, and the handle is validated. On the Control Plane, every project-scoped resource bound to an organization unit validates its `projectId` against the project and that unit, and themes, layouts, and authorization detail types, which are bound to none, validate that the project exists. The Data Plane stores `projectId` unchecked by design (interaction 03 threat 5) |
| 2 | Are rate limits in place where necessary? | [N/A] | The repository has no rate limiting framework. Every project operation needs an authenticated operator, list pages are bounded, and there is no unauthenticated surface. Authenticated holders of project create, including AI agents through `create_project`, can create projects without a cap, and the Console loads every page of projects into its header, sidebar, and projects page. This is bounded by the create permission and is the same for every other resource type. A per-deployment cap is a product decision, recorded as a residual |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Project view, create, update, and delete are separate permissions, and the deletion check needs the delete permission. There is no per-project permission, so a resource permission reaches every project |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The Console's project selection is a route parameter and a filter. Every decision is the backend's path and tool permission map |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | The Data Plane does not link the project package, enforced by a surface test, and never reads a project at runtime. Within the Control Plane, projects are a grouping, not an isolation boundary, and cross-project references are allowed |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | The feature ships no credentials. The Default project is configuration, not an account |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | Parameterized queries, transactional create with unique-index backstops, and fail-closed dependency checks on organization unit moves |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | The feature introduces no secret material |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | Applies to the implementation pull requests. The points to verify are the delete checks and the subtree check on organization unit moves |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs as part of the backend golangci-lint configuration, which `make pr_checks` gates on |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | Go dependency changes are validated on pull requests that touch `go.mod`, and npm advisories have a documented workflow. This feature adds no dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | No DAST pipeline exists. The project API is covered by unit and integration tests |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Yes] | `project.create`, `project.update`, and `project.delete` through the audit bus, for every attempt that reaches the project service, except a delete that found no project to remove. A request refused before the service publishes nothing, and publication is best-effort (interaction 08 threat 1). A resource moved to another project is recorded by that resource's own update event, such as `application.update`. Authorization detail types, credential configurations, and presentation definitions publish no audit events of their own, a gap in those areas rather than in projects; it matters because all three are project-scoped and the authorization detail type holds a processor credential, so it is recorded as a residual. Retention is the operator's |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | Configuration events, project events included, record who changed what and when, but not the old and new values. This is shared by every configuration event and is owned by the audit area |
| 15 | Are data in transit and at rest encrypted? | [Partial] | In transit over TLS on the Control Plane listener and to gateways. At rest, project records are configuration and rely on the database's own encryption, which is the operator's |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [N/A] | The feature stores no sensitive value |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | Logs carry the project ID and errors only. Audit events carry the actor and client address, as every configuration event does |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | The user documentation must say that a project is a grouping and not an access boundary, that every operator with a resource permission reaches every project, and that teams who need isolation need separate deployments. The Console copy currently pulls the other way: the organization home says each project manages its resources in isolation, and the deploy page says each project deploys through its own pipeline. When a selected project does not match, the edit pages redirect only after the API has returned the resource, which is presentation, not a boundary. Aligning the Console copy is recorded as a residual |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Owned by the deployer. Projects live only on the Control Plane, so their unavailability stops configuration changes and deploys, never sign-in |

Resilience details for this area:

- High availability: the project service is stateless over the entity database and follows the Control Plane's own availability.
- Disaster recovery: projects are exported as declarative documents and re-imported with the same IDs, so a Control Plane can be rebuilt from an export.
- Backups and retention: `PROJECT` is in the entity database and is backed up with it. No new retention requirement.
- Health checks: none specific to projects.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | As checklist item 11. No new dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [No] | Guidance on separating teams by deployment rather than by project does not exist yet. See checklist item 18 |

### Privacy considerations

Project records hold no personal data. A project's ID is stored on user entities when a user is created in a project, which groups the user's record but adds no attribute about the person.

The project audit events do carry personal data. Every attempt that reaches the project service (interaction 08) records the actor and on-behalf-of identifiers and, when the caller's TCP peer is a public address, the client IP address and user agent. The events go to the operator's audit sink, and their retention and access are the operator's, as for every audit event (checklist items 13 and 17).

## Residual risks (open items)

Each row names its tracking. "Issue to be raised" marks a row with no GitHub issue yet.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| No per-project access control (known limitation) | A Control Plane permission reaches every project, so administrators work across projects. Each resource permission applies to every project: a caller with the application create permission may create applications in any project, one with a resource's view permission may read that resource in any project, and one with the organization unit update permission may move organization units between projects (interaction 03 threat 2, interaction 04 threat 1). This is the intended default, not a flaw | Accepted for this iteration. The spec's open question on project access records the direction: a per-request, pluggable decision point that a deployment can delegate to an external authorization service | Document that a project is not an access boundary. Teams that need isolation use separate deployments until the decision point exists. Tracking: Spec open question 1, [#5861](https://github.com/thunder-id/thunderid/issues/5861), [Discussion #5862](https://github.com/thunder-id/thunderid/discussions/5862). |
| Concurrent writes during a project delete or organization unit move | Neither the checks before a project delete or an organization unit move, nor the entity check inside the delete transaction, lock anything. So a resource created at the same moment can keep the ID of a deleted project or the old project of a moved unit, and a child unit created or re-parented under a moving unit can keep the old project (interaction 06 threat 2, interaction 05 threats 1 and 2) | Accepted. Rare, and an operational consistency issue rather than an access gain | Make the operations conflict, for example by locking the project or organization unit row in the delete or move and in the resource writes, and locking the parent unit's row in child unit create and re-parent. A check repeated after the delete would not catch a write that lands later. Tracking: Issue to be raised. |
| Cross-project references | A resource in one project can reference a resource of another (interaction 03 threat 4) | Bounded at deploy time by the gateway's project scoping (`GTW-1039`) | Decide in the spec's open question on cross-project references whether management APIs refuse them until a sharing model covers them. Tracking: Spec open question 3, [#7313](https://github.com/thunder-id/thunderid/issues/7313). |
| Unchecked `projectId` on the Data Plane | The Data Plane stores any `projectId`, without a length bound for some types. On the default gateway, the Control Plane's project deletion check, project export, and project-scoped deploy read it (interaction 03 threat 5) | Accepted. Runtime never reads it, and whoever sets it already administers the Data Plane | Apply the 36-character bound on every type. Decide whether the default gateway should validate `projectId` against the Control Plane's projects. Tracking: Issue to be raised. |
| Best-effort audit delivery | A project change can succeed without its audit event when the bus has shut down or a subscriber's queue is full (interaction 08 threat 1) | Shared by every audit event and owned by the audit event bus | Give audit events a delivery guarantee in the eventing framework. Tracking: [#5588](https://github.com/thunder-id/thunderid/issues/5588). |
| Update events without old and new values | Display names are not unique, and `project.update` records no old and new values, so a confusing rename cannot be traced from the audit log (interaction 01 threat 8, checklist item 14) | Shared by every event built with the audit change payload | Record old and new values for configuration changes in the audit area. Tracking: Issue to be raised. |
| Format characters in string fields | Sanitization keeps zero-width and bidirectional characters, so a project's display name or description can look like another or reorder how it displays, in the Console and in MCP tool results (interaction 01 threat 5) | Shared by every resource's string fields | Remove or refuse Unicode format characters in the shared sanitizer, and mark operator-written fields in MCP tool results. Tracking: Issues to be raised. |
| Inferred registration flow without a project | With `flow.auto_infer_registration` on, the inferred registration flow gets no project (interaction 03 threat 7). The setting's default is documented inconsistently | Open | Copy the sign-in flow's project to the inferred flow, and align the Helm README and configuration documentation with the default of false. Tracking: Issues to be raised. |
| Empty `projectId` on MCP list tools | An empty `projectId` on an MCP list tool lists at organization level, which is the whole deployment when projects are required (interaction 04 threat 4) | Open | Make an empty `projectId` on the tools behave as it does over REST. Tracking: Issue to be raised. |
| Project application list in large deployments | The project-scoped application list fails once the deployment holds more than 1000 inbound clients (interaction 04 threat 3) | Open | Fetch inbound clients by the listed entity IDs, and add a test for a deployment over the limit. Tracking: [#7545](https://github.com/thunder-id/thunderid/issues/7545). |
| Delete checks rest on a convention | A new project-scoped type must register a delete check by hand (interaction 06 threat 5) | Open | Add a test that fails when a table gains `PROJECT_ID` without a registered check. Tracking: Issue to be raised. |
| Default project re-created by the bootstrap | A deleted Default project is added again by a later bootstrap run, which places the bootstrap resources back in it (interaction 06) | Open | Decide in the spec whether re-creating a deleted Default project is wanted. Tracking: Issue to be raised. |
| Import dry run skips organization unit and user projects | A dry run can report success for an organization unit or user that the real import refuses for its project (interaction 07 threat 6) | Open | Check the project of organization units and users in the dry run. Tracking: Issue to be raised. |
| Audit events for other project-scoped types | Authorization detail types, credential configurations, and presentation definitions publish no audit events (checklist item 13) | Open, in those areas | Publish create, update, and delete events for the three types. Tracking: Issue to be raised. |
| Console copy implies isolation | The Console describes projects as isolated, with their own pipelines (checklist item 18) | Open | Align the Console copy with "a project is a grouping, not an access boundary". Tracking: [#7563](https://github.com/thunder-id/thunderid/issues/7563). |
| No cap on the number of projects | Holders of project create, including AI agents, can create projects without a limit, and the Console loads every project (checklist item 2) | Open, product decision | Decide whether a per-deployment cap is wanted. Tracking: Issue to be raised. |

## Appendix

- References: [Projects specification](spec.md), [Control Plane and Data Plane separation specification](../control-plane-data-plane-separation/spec.md), [Hierarchical permissions specification](../hierarchical-permissions/spec.md), [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).
- Design discussion: [Discussion #5862: Projects in ThunderID](https://github.com/thunder-id/thunderid/discussions/5862), and the feature issue [#5861](https://github.com/thunder-id/thunderid/issues/5861).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-30 | Initial threat model, from the implementation on `main`. |
| 0.2 | 2026-12-21 | Review updates, checked against `main` at `136d747e6`. Named the actor in each threat. Corrected the delete of a missing project, which now succeeds before any check; the handle row, which deploys do not use; the empty `projectId` on MCP list tools; the planted Data Plane `projectId`, which the Control Plane reads on the default gateway; and deploys, which carry no `project` documents. Added threats for format characters, look-alike names, server-inferred flows, the application list limit, concurrent child units, unregistered delete checks, and import dry runs. Described the import upsert default, the audit event fields, the personal data in audit events, and the Console copy. Added tracking links to the residual risks. |
