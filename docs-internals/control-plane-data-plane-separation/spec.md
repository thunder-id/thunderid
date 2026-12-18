# Control Plane and Data Plane Separation Specification

- **Status:** Draft
- **Version:** 0.16
- **Related documents:** [#4281](https://github.com/thunder-id/thunderid/issues/4281) (separate ThunderID into a Control Plane and a Data Plane), [#5602](https://github.com/thunder-id/thunderid/issues/5602) (capture configuration versions and apply them to a gateway), [#5582](https://github.com/thunder-id/thunderid/issues/5582) (default gateway), [#5738](https://github.com/thunder-id/thunderid/issues/5738) (Control Plane and Data Plane out of the box for on-prem), [#6246](https://github.com/thunder-id/thunderid/issues/6246) (a revert on the Control Plane must reach the Data Plane), [#6392](https://github.com/thunder-id/thunderid/issues/6392) (pack naming), [Discussion #5862](https://github.com/thunder-id/thunderid/discussions/5862#discussioncomment-19390966) (projects). User guides: [configuration versions](../../docs/content/guides/declarative-configurations/configuration-versions.mdx), [import resources](../../docs/content/guides/declarative-configurations/import-resources.mdx), [value references](../../docs/content/guides/declarative-configurations/value-references.mdx), [centralized configuration](../../docs/content/use-cases/managed-deployments/centralized-configuration.mdx). API: [gateway](../../api/gateway.yaml), [configuration-version](../../api/configuration-version.yaml), [export](../../api/export.yaml), [import](../../api/import.yaml), [variable-store](../../api/variable-store.yaml), [project](../../api/project.yaml). Threat model: not yet written (see Open questions).

> **Version 0.5 is a redesign that is mostly built.** The backend, the quickstart pack and the Console (the runtime switcher, the Deploy page and the overview pages) are built; an acceptance criterion still marked *(planned)* has no test yet. Configuration is now authored on the default gateway, not on the CP. *(planned)* marks only what has no code or test. See the [change log](#change-log) for what 0.5 removes.

## Summary

One ThunderID deployment used to author configuration and serve authentication in the same process. Teams that run several deployments, or that want to review a change before it reaches users who are signing in, had no way to author once and deploy many times.

This specification defines the split. A **Data Plane (DP)**, called a **gateway** from the CP's side, is where users authenticate. One gateway, the **default gateway**, is also where configuration is authored: an operator builds applications, flows, users and the rest there, through the Console, as on a DP alone. A **Control Plane (CP)** serves no authentication traffic. It holds the gateway registry, projects, and **versions**: snapshots of the default gateway that the operator takes on request, choosing what goes in. A version is the source of truth for every other gateway. The CP populates a gateway from a version through the DP's managed import, and the DP marks what it received as read only.

The governing decision: **configuration moves one way, as references, and values stay where they belong.** A version holds documents that refer to environment specific values by name (`var:` and `sec:` references). Each gateway resolves them from its own variable and secret store, and the operator supplies them for a gateway before the first apply. A version never holds a value, so one version fits every environment.

In scope: the two entry points and deployment shapes, operator sign-in, the gateway registry, capturing versions from the default gateway, apply, revert and promotion, and the DP side. Out of scope: the content of each exported resource type, the project data model (see [Discussion #5862](https://github.com/thunder-id/thunderid/discussions/5862#discussioncomment-19390966) and `.agent/skills/backend/resource.md`), and the Console screens beyond the behaviors they rely on.

## Architecture

```mermaid
flowchart LR
    Op["Operator"] -->|"Console (console-cp)"| UI

    subgraph UI["Console"]
        direction TB
        Res["Resource pages"]
        CPPages["Projects, gateways,<br/>versions pages"]
    end

    Res -->|"operator token,<br/>management APIs"| Src
    CPPages -->|"operator token"| CP

    subgraph Src["Default gateway (cmd/server)"]
        direction TB
        Author["Authored configuration<br/>editable"]
        Ops["Administration and CP sign-in<br/>never captured"]
        SrcExp["Export<br/>reference form"]
    end

    subgraph CP["Control Plane (cmd/cpserver)"]
        direction TB
        Gw["gateway module<br/>registry, versions, diff,<br/>apply, revert, promote"]
        CPDB[("Config DB<br/>GATEWAY, CONFIGURATION_VERSION,<br/>GATEWAY_MASTER, GATEWAY_APPLY_LEASE")]
        Gw --> CPDB
    end

    Src -.->|"issuer: JWKS,<br/>operator token checked by CP"| CP
    Gw -->|"capture on request:<br/>POST /export, API-Key"| SrcExp

    subgraph DP["Other gateways (cmd/server)"]
        direction TB
        Imp["Importer<br/>/import/managed, /import/delete"]
        Vars[("Variable and secret store")]
        Mark["managedresource<br/>read only marker"]
        Imp -->|"resolves var: and sec:"| Vars
        Imp -->|"records deployed"| Mark
    end

    Gw -->|"apply: difference only,<br/>API-Key, https"| Imp
    Gw -->|"reads missing values"| Vars
    Users["Users, agents, machines"] -->|"authenticate"| Src
    Users -->|"authenticate"| DP
```

| Component | Location | Role |
|---|---|---|
| Data Plane server | `backend/cmd/server` | Authentication, tokens, flows, `/gate`, `/console`. Also the export, import, variable store and secret store a CP calls. The default gateway, the other gateways and the DP-alone shape are all this binary. |
| Control Plane server | `backend/cmd/cpserver` | Gateway registry, projects, versions, deploy, and the `console-cp` Console. Links no authentication runtime. It no longer authors resources: its resource management APIs are not called by the Console. |
| Gateway module | `backend/internal/gateway` | Registry, versions, diff, apply, revert, master, lease, pipeline, auto apply. CP only. A version is captured from the default gateway's export, not from the CP's own store. |
| Project module | `backend/internal/project` | Groups configuration on the CP. CP only. |
| Managed resource marker | `backend/internal/system/managedresource` | DP only. Records what a CP deployed and refuses writes to it. |
| Importer | `backend/internal/system/importer` | Both. `POST /import` everywhere, `POST /import/managed` on a DP. |
| Console | `frontend/apps/console-cp` | The one Console. Resource pages call the management APIs of the runtime chosen in the sidebar, the default gateway until another is chosen, from the browser with the operator's token. Projects, runtime and version pages call the CP. |
| Quickstart pack | `quickstart/` | A CP and one DP, the default gateway, which also signs operators in. Wired together by `setup.sh`. |

Ownership boundaries:

- The default gateway owns authored configuration. The operator edits it there, and nothing a CP sends reaches it.
- The CP owns versions, the gateway registry and projects. It authors no resources.
- Every gateway owns users' runtime state: sessions, tokens, and credentials set through flows.
- Every gateway owns its environment values: client IDs and secrets, Flow Secrets, redirect URIs, connection credentials, the identity provider each connection trusts, resource server identifiers, an agent's owner, and user credentials. A version stores only the reference. The CP never holds a value.
- One CP administers one or more DPs (`gateway.max_gateways`, one by default). A DP does not know its CP beyond the management API key it accepts.

Existing seams the design uses: the declarative export and import (`internal/system/export`, `internal/system/importer`), the variable store (`internal/variablestore`), the trusted issuer feature of the security middleware, and the declarative resource store modes (`mutable`, `declarative`, `composite`).

## Detailed design

### Entry points and server mode

The role of a process is chosen by the binary that starts it. `cmd/cpserver` and `cmd/server` each pass `config.WithMode(...)` to `InitializeServerRuntime`, producing `ServerModeControlPlane` or `ServerModeDataPlane` (the default). The mode is a field of `ServerRuntime` and is not part of `Config`, so no configuration file can switch it.

The CP binary does not link the authentication runtime, so those routes are absent, not disabled. Each module registers its routes in its own `init.go`, and `cpserver/servicemanager.go` calls only the modules a CP needs, plus `gateway` and `project`. A runtime endpoint on a CP answers `404`.

Deployment shapes:

| Shape | Processes | Notes |
|---|---|---|
| Quickstart | DP (8090), CP (8095) | The `thunderid` quickstart pack, wired together by `setup.sh`. The DP is the default gateway and signs CP operators in. The DP serves the Gate but no console of its own, and has no `CONSOLE` application: the CP's Console manages it. The separate authentication DP (`auth-dp`, 8091) is removed from the pack. |
| Default gateway with a separate issuer | default gateway DP, issuer DP, CP | Configured, not packaged. Operators sign in at a DP that is not a gateway, as `auth-dp` did. See [Operator sign-in](#operator-sign-in-and-permissions). |
| DP alone | one DP binary (`thunderid-gateway` pack) | Authors and serves in one place. No CP, no gateways. Still supported. |

### Operator sign-in and permissions

A CP has no sign-in flow. Operators sign in at a DP that the CP trusts as an issuer (`server.security.trusted_issuer.*`). The CP checks the token's issuer, audience and signature against the issuer's JWKS, and enforces the root `system` permission (or a child such as `system:application:view`). A token the trusted issuer did not sign is refused, as is one without the permission.

System permissions are built from two catalogs, selected by plane: `InitControlPlanePermissions` declares the full `system` tree including gateways, projects and configuration versions, and `InitDataPlanePermissions` declares the set a DP enforces. The CP resource server that issues these scopes is imported into the issuer from `cmd/cpserver/idp-bootstrap/control-plane-resource-server.yaml`.

The issuer is either the default gateway itself or a separate DP:

- **Default gateway as issuer** (the quickstart). The default gateway holds the operator sign-in resources: the Control Plane console application, the Control Plane resource server, the Control Plane Administrator role and the `admin` user. Its own tokens reach its own management APIs, since a self-issued token's audience is not checked while `server.security.rest.audience` is unset. The CP sets `server.security.trusted_issuer` to the default gateway: its issuer, its JWKS URL, the CP's own URL as the audience and, for the quickstart's self-signed certificate, `ca_cert_file`. The CP fetches the default gateway's public keys and holds none of its private ones. One `admin` account administers both planes.
- **Separate issuer.** The CP and the default gateway each set `server.security.trusted_issuer` to the issuer DP. The shared JWT authenticator already accepts a trusted issuer's token on a DP, so this needs configuration only. The operator sign-in resources live on the issuer, and none of them is on the default gateway.

In the quickstart, the operator is the default gateway's own bootstrap `admin`, in its `Administrators` group. The Control Plane Administrator role grants that group the root `system` permission of the Control Plane resource server, as `auth-dp` did. Setup writes the Control Plane sign-in resources with the managed import, so they are read only on the default gateway and an operator cannot delete the application they sign in with. None of these resources is ever captured (see [Deployment administration resources](#deployment-administration-resources)).

When `server.security.trusted_issuer.user_lookup` is configured, the CP resolves a token's user id to a name for `createdBy` and `appliedBy`. The name is read when shown and never stored. Without a lookup the id is recorded and the name is left out.

### Gateway registry

A gateway is a DP the CP deploys to. It has a name, a `baseUrl`, a management key, an optional CA certificate and an `isDefault` flag. Name and address are each unique per deployment, and at most one gateway is the default.

- **Store modes.** `gateway.store` is `mutable` (database only), `declarative` (files only, API registration refused) or `composite` (both; a gateway declared in a file cannot be edited or deleted through the API and never returns its key). `composite` is the default.
- **Bound.** `gateway.max_gateways` (default 1). An explicit zero means administer none. `GET /server-config/gateway` returns it as `maxRuntimes` in the merged value, read only, so the Console shows runtime management only where it is two or more. The default gateway counts toward the bound, so the CP's own `deployment.yaml` keeps the default of 1, which administers the default gateway alone. A CP that populates one more gateway sets 2, and the pack's integration tests do.
- **Address rules.** The control plane calls a gateway only at an `https://` address, and only on a public one: a base URL naming a loopback, link-local or private address is refused at registration, and a host that resolves to one is refused at call time, unless `gateway.allow_private_addresses` is on. This keeps the management key, which every call carries, from being aimed at the CP's own network.
- **Key handling.** The key is returned once, on registration, and never again. It is stored encrypted.
- **Default gateway.** Registering a default moves the default. The default gateway is the source of every version and is never a deploy target: an apply, revert, promotion or project sync that names it is refused with a new `GTW` code (`GTW-1044`). It is not a stage of the pipeline.

### Export forms: references and placeholders

The same exporter writes two forms of a resource.

- **Reference form.** A field that belongs to an environment is exported as a reference: `var:<NAME>` for a variable, `sec:<NAME>` for a secret. A list, such as redirect URIs, is one reference that expands to the items. Names are `TYPE__<RESOURCE_ID>__FIELD`, so look-alike resource names cannot share a slot. A user's credentials are exported as secret references.
- **Placeholder form.** The export writes template placeholders and carries the values itself, for use as a seed for another deployment.

On `main` the form is chosen by plane: a CP writes the reference form, a DP the placeholder form. A DP writes the reference form when the request sets `options.valueReferences`, and only for a caller holding the management key. A version is always captured in the reference form, and the answer to such a request carries no values.

A reference is resolved by the deployment that imports the document, from its own store, at import time. The store refuses a reference stored as a value (`VAR-1011`), which would otherwise resolve without end.

An application, agent or organization unit is exported with the theme and layout it names only while they exist. One deleted since it was chosen is left out, so a deploy updates the gateway's copy without it and then removes the theme or layout. One whose existence cannot be read is kept, so a failed read never drops a reference that still holds.

A secret reference may stand only in a field that holds a credential. A capture that would put one anywhere else is refused with `GTW-1026`, naming each place, because every gateway would refuse that resource on import.

### Configuration versions

`POST /configuration-versions` captures a version from the default gateway. The request names what goes in:

- `selection`: the resources to capture, in the shape of the export request (`applications`, `flows`, `users`, `roles` and the rest, each a list of IDs or `["*"]`). What the selected resources name is always captured with them, through the export's `includeDependencies`, so a version never names a resource it does not hold. Without a selection, every resource is captured.
- `name` and `note`, as on `main`.
- `dryRun`: answers `200` with what the capture would hold, its documents and hash, and keeps nothing. The Console calls it as the operator chooses resources, to show what comes with them.

The CP calls the default gateway's `POST /export` with its management key and `options.valueReferences`, and keeps the documents as a version. The deployment administration resources are left out, even when the selection is `["*"]` or a dependency names them (see below). A capture is refused when no default gateway is registered (`GTW-1046`), refused when the default gateway refuses the export (`GTW-1047`, naming the gateway's own code), and reported as unreachable when the default gateway does not answer. Nothing is captured without a request. The automatic capture after each change, and the **current** version it kept, are removed.

As on `main`:

- A version is named by the SHA-256 of its documents, which carry references, not values. Capturing unchanged documents returns `200` with the version that already holds them. Going back to an earlier state adds a new version carrying the older hash, so applying `latest` undoes the change on a gateway.
- `createdBy` records the acting user's id.
- At most `gateway.max_versions` versions are kept (default 3). The oldest goes first, except a version a gateway holds or can revert to, or one a resource held in a master was deployed from.

`GET /configuration-versions/current` exports the default gateway's present state without keeping it. It takes no selection and reads everything. The preview of what a capture would hold is the capture's own `dryRun`. Like a capture it answers `400` for no default gateway (`GTW-1046`) or a refused export (`GTW-1047`), and `502` when the default gateway does not answer.

#### Deployment administration resources

Every DP bootstraps resources under fixed IDs (`backend/cmd/server/bootstrap/01-default-resources.yaml`). A populate meets the target gateway's own copies of them under the same IDs, and a managed import updates a resource it finds by ID. Each bootstrap resource is therefore either never captured or shared:

| Kind | Resources | In a version |
|---|---|---|
| Deployment administration, every DP | The `System` resource server, the bootstrap `admin` user, the `Administrators` group, the `Administrator` role, the `Console` application where the DP ships its own console (the quickstart's DP does not) | Never. Each gateway keeps its own, so populating a gateway never takes over its administrator. A captured resource may name one, such as a role assigned to the `Administrators` group, and it resolves on the target to that gateway's own copy. |
| Control Plane sign-in, quickstart default gateway | The Control Plane resource server, the Control Plane Console application, the Control Plane Administrator role | Never. Other gateways have no copy, so a capture that would hold a resource naming one is refused with a new `GTW` code (`GTW-1045`), naming each place. |
| Shared defaults | The `default` organization unit and project, the user and agent types, the default flows, themes, layout, translations and notification templates | When selected. A populate takes over the target's copies, which are then read only there, as on `main`. A flow keeps its bootstrap ID on every DP, so the takeover is by ID and `IMP-1009` (a flow matched by handle alone) does not apply. |

The two never captured sets are fixed lists of IDs in the gateway module, not a property of a resource. An operator's own administrators, groups and roles are ordinary resources and are captured when selected.

### Applying a version to a gateway

`POST /gateways/{id}/apply` compares a version with what the gateway holds and sends only the difference to the gateway's import API, presenting the gateway's management key. "Populate a gateway" in the Console is this apply, to a gateway nothing was applied to.

**Master.** Per gateway, the CP keeps a **master**: every resource deployed, as the gateway last accepted it, with its source version, origin, state (`deployed`, `failed`, `removed`) and who applied it. The version tells the CP what the configuration should be, the master tells it what the gateway has, and the diff is between the two. Each apply writes a new master from the gateway's own per resource report and keeps the one before, bounded by `gateway.max_versions`. A refused resource is recorded `failed`, so the next diff offers it again and the version is recorded as partly applied. The CP never removes something it did not deploy.

**What is sent.** The resources the master lacks or holds in another form, and the removal of what the master records and the version no longer has. A role's assignee or a group's member that the version dropped is removed too, but only if the master recorded it. An assignee or member the gateway added itself stays. Nothing is sent when nothing differs.

**Selection.** `selection` names the changes to send this time. `leaveOut` holds changes back for this gateway on later applies as well, kept per gateway. A key the diff does not report is refused (`GTW-1025`). `withDependencies` (on by default) widens a selection to the resources it names by id that the gateway lacks or refused, followed transitively, with no per type declaration. A removal is refused (`GTW-1033`) while a document the gateway keeps still names the resource, and a removal an update frees is sent in a second import after the update is accepted.

**Missing values.** Before sending, the CP asks the gateway's store for every `var:` and `sec:` name the sent resources need. A dry run lists the missing ones with the resource and field each is for. An apply is refused (`GTW-1017`, naming the missing values) until the gateway holds them all, and changed values (set again since the last apply) cause the resources that use them to be sent again. The operator supplies every value, secrets and user credentials included, through the gateway's variable and secret store (`/gateways/{id}/variables` and `/gateways/{id}/secrets`) before the apply. The CP copies no value from the default gateway.

**Removal confirmation.** An apply or revert that would remove more than `gateway.removal_confirmation_threshold` resources (default 5) is refused (`GTW-1030`) until sent again with `confirmRemovals`.

**Concurrency.** One apply or revert runs per gateway across all CP nodes, enforced by a lease row (`GATEWAY_APPLY_LEASE`). An apply for `latest` that arrives while one runs is queued: the answer is `202`, and the latest version at that moment is applied when the running apply finishes. Other applies wait, and are refused (`GTW-1029`) after as long as an import may take. The master and the applied version are written in one transaction, and only while the lease is still held (`GTW-1019` otherwise). An apply that took too long to prepare sends nothing (`GTW-5003`).

**Revert.** `POST /gateways/{id}/revert` returns the gateway to the master it held before the version it holds now, one step only (`GTW-1016` for a second). It follows the same rules as an apply.

**Dry run.** `dryRun` imports as a dry run, records nothing, and reports what would happen.

**Reading state.** `GET /gateways/{id}/diff`, `/applied-version`, `/applied-configuration`, `/master`, `/master/history` and `/master/resources/{type}/{resource}` expose the version, master and per resource history. They return references, never values.

### Pipeline, promotion, auto apply and projects

- **Pipeline.** `gateway.pipeline` lists registered gateways in order, each a stage. `GET /gateways/pipeline` returns the stages. The default gateway is never a stage. Empty, there is no pipeline, and each apply names its gateway.
- **Promotion.** Promoting deploys what one gateway runs to the next, using its master as the source (the `promote_gateway` MCP tool and the Console). It sends only what the source holds as the version has it, and is refused (`GTW-1042`) when the target would be left with a resource naming one it lacks. Neither side of a promotion is the default gateway.
- **Auto apply.** `gateway.auto_apply`, overridable at runtime by the `gateway` server config section. It applies a version an operator captured from everything to the first stage of the pipeline, and does nothing when there is no pipeline. A capture of a selection is not deployed on its own (AC5.10). Off by default.
- **Project scope.** A diff, apply, revert and status can be scoped to one project. Changes are placed in `project`, `needed`, `shared` or `other` sections. A project is deployed after the projects it builds on, carries what it names by handle, and can be rolled back on its own once per deploy. A project's selection, or its defaults, is never widened with what it needs, so it is checked before anything is sent. It is refused with `400` (`GTW-1039`) when it names another project's own resources, or selects a shared change that needs one of them the gateway lacks or refused, and with `400` (`GTW-1040`) when it leaves out a change that a selected change needs and the gateway lacks or refused. A project's promotion sends only what the source runs, so such a change the source does not run is refused with `409` (`GTW-1042`). `PUT /projects/{projectId}/auto-sync` turns on a per project sync that runs after each capture of everything. Projects are a configuration time grouping: a DP stores `projectId` without checking the project exists, and sign-in and tokens never use it. The Console sets `projectId` on what the operator authors on the default gateway, from the selected project.

### Value capture

Removed. On `main` the CP sent the values of each resource written on it to the first gateway, because the CP authored resources and only it saw a generated value. With authoring on the default gateway, that gateway holds its own values, and every other gateway's values are supplied by the operator (see [Missing values](#applying-a-version-to-a-gateway)). The fill on start is removed with it.

### Data plane side

**Management API key.** `server.security.management_api_key_hash` is the SHA-256 digest of a key a CP presents in the `API-Key` header. It opens `/import`, `/import/managed`, `/import/delete`, `/variables` and `/secrets`, and `POST /export`, and nothing else. It is not accepted as a bearer token, and the digest is not itself a credential. Off by default. The default gateway needs it too, since the CP captures from it. With `POST /export` the key reads all of the default gateway's configuration, users and their attributes included, as references. This widens the scope [#4281](https://github.com/thunder-id/thunderid/issues/4281) set for the key (import and variables), and is accepted for capture.

**Managed import.** `POST /import/managed` takes the plain import's request and answers with its response. It exists only on a DP and only the management key may call it (`IMP-1008` for a token). A resource it writes successfully is recorded in `MANAGED_RESOURCE` and, from then on:

- the DP's own APIs, and any console that calls them, refuse to update or delete it, and refuse changes to what it holds, with a per type `400` code (for example `GRP-1023`, `APP-1069`);
- a plain `POST /import` is refused the same way for it;
- reads return `isReadOnly: true` for lists and for the resource types whose responses carry the field;
- only a later managed import changes or removes it.

Group members and role assignees are owned one by one: a managed import removes only those an earlier managed import deployed, and the ones the DP added stay. A resource the DP created itself, or that a plain import wrote, stays editable. A managed import that meets a flow of the same handle no control plane deployed does not take it over (`IMP-1009`).

**Deployment wide resources.** Some resources belong to no organization unit and apply to the whole deployment: root organization units, themes, layouts, translations, server configuration and authorization detail types. On `main` no token writes them on a DP, including a DP alone (`SSE-4030`, the import only rule in `sysauthz`). The rule is removed. A token with the matching permission writes them on any DP, so an operator authors them on the default gateway. A root organization unit lies outside every unit's boundary, so creating one still needs the root `system` permission: a token bounded to a unit with a narrower permission is refused (`SSE-4030`). On another gateway, the ones a version deployed are read only through the managed resource marker, like every other deployed resource.

**Templated values.** The values the reference form refers to by name (redirect URIs, client ID, client secret, Flow Secret, an agent's owner, a user's credentials) are resolved from the DP's variable and secret store at import. Regenerating a client secret on a gateway works as usual and is reported to the CP as a changed value. A Flow Secret is not regenerated on a gateway other than the default, since that is an update the DP refuses for a deployed application (`APP-1069`). It is set in the gateway's secret store and taken up by the next deploy. The DP offers no endpoint to edit the other templated values of a deployed application or agent; they change through the variable store and the next deploy (see Open questions).

**Sharing and notification templates.** Sharing policy removals and reach changes publish from the CP to the DP, and notification templates keep their ids across planes on import.

### Console overview pages

The organization overview shows the counts of applications, agents and projects, and the versions captured where several runtimes are allowed. It shows the default gateway's endpoints (management API, MCP server, sign-in page, health check, OpenID configuration, authorization and token endpoints, JWKS) with a copy and an open action each, a Quick actions card, the projects, and the latest versions as recent activity. The project overview shows the project's applications, agents and users, every kind of resource to onboard, and, where several runtimes are allowed, the project's pipeline: the default gateway, the latest version and the other runtimes. Where `gateway.max_gateways` is 1, nothing about versions, deploying or other runtimes is shown on either page. Verified by `OrganizationHomePage.test.tsx` and `ProjectHomePage.test.tsx`.

### Upgrade order and compatibility

Upgrade a DP before the CP that deploys to it. A DP on a release without `POST /import/managed` answers `404`. The CP then falls back to the plain `POST /import` and the result carries `"plainImport": true`. That deploy succeeds, but what it writes is editable on that DP, and upgrading the DP later does not mark it read only. A resource is marked only when a managed import next writes it. A DP on a release without assignee or member removal refuses those removals as unsupported. A DP older than the owner reference cannot read an owner resolved from references. A DP older than the Flow Secret reference (v2.0.0-m1 and earlier) refuses an application whose export refers to its Flow Secret, as a misplaced secret (`IMP-1007`).

A DP without the reference form export, or that refuses the management key on `POST /export`, cannot be the default gateway: a capture from it is refused. A CP upgraded to 0.5 keeps the versions captured on `main`, and they apply as before. The resources a 0.4 CP authored are not moved to the default gateway: the operator imports the latest version's documents into it, or recreates them there.

### Data model

All tables carry `DEPLOYMENT_ID`. They live in the `configdb` scripts (`backend/dbscripts/configdb/{sqlite,postgres}.sql`).

| Table | Plane | Holds |
|---|---|---|
| `GATEWAY` | CP | Registered gateways: name, base URL, encrypted management key, CA certificate, `IS_DEFAULT` (partial unique index, one per deployment). |
| `CONFIGURATION_VERSION` | CP | Versions: `SEQ`, `HASH`, `RESOURCES`, encrypted `VARIABLES`, `IS_CURRENT`, `CREATED_BY`. `IS_CURRENT` is no longer set, and `VARIABLES` is no longer written. |
| `GATEWAY_APPLIED_VERSION` | CP | The version each gateway holds and the previous one, `COMPLETE`, master pointers, held value times, `APPLIED_BY`. |
| `GATEWAY_MASTER` | CP | One row per apply: `RESOURCES`, `MANIFEST`, `HASH`, `PROJECT_ID`, `PROJECT_REVERT`. |
| `GATEWAY_APPLY_LEASE` | CP | One apply per gateway: claim token, start time, `PENDING_LATEST`, `PENDING_BY`. |
| `GATEWAY_EXCLUDED_RESOURCE` | CP | The changes a gateway holds back. |
| `VARIABLE`, `SECRET` | DP | Environment values. A secret is stored encrypted and never returned. |
| `MANAGED_RESOURCE` | DP | What a managed import deployed, by type, id and, for owned collections, part and key. |

Gateway rows have no foreign keys from the applied version, master and exclusion tables, because a gateway declared in a file has no `GATEWAY` row.

### API

CP: `/gateways` (CRUD, `/pipeline`, `/{id}/diff`, `/apply`, `/revert`, `/applied-version`, `/applied-configuration`, `/master*`, `/project-status`, `/variables*`, `/secrets*` passed through to the gateway), `/configuration-versions`, `/projects/{projectId}/auto-sync`. MCP tools serve the same operations. Every route requires the `system` permission or the child for its resource. `POST /configuration-versions` takes `selection`, and drops `current`. `GTW-1044` refuses a deploy to the default gateway, `GTW-1045` a capture naming a Control Plane sign-in resource, `GTW-1046` a capture with no default gateway, and `GTW-1047` a capture the default gateway refused to export with `401` or `403`, `GTW-1048` an export larger than a version may hold, `GTW-1049` a capture that would hold nothing, and `GTW-1050` a selection the default gateway did not accept (other gateway failures answer `502`). `POST /export` has two refusals, both `403`: `EXP-1007` (value references asked by a caller other than the management key) and `EXP-1008` (the management key asked for an export that carries values).

DP: `/import`, `/import/managed`, `/import/delete`, `/variables`, `/secrets`, and `POST /export` with `options.valueReferences` (management key).

Error codes are listed in the user guides and in `error_constants.go` of each module.

### Configuration

| Key | Plane | Default | Notes |
|---|---|---|---|
| `gateway.max_gateways` | CP | 1 | Counts the default gateway. The CP's `deployment.yaml` keeps 1, and a CP that populates one more gateway needs 2. |
| `gateway.max_versions` | CP | 3 | |
| `gateway.store` | CP | `composite` | |
| `gateway.allow_private_addresses` | CP | `false` | |
| `gateway.removal_confirmation_threshold` | CP | 5 | |
| `gateway.apply_timeout_seconds` | CP | 300 | |
| `gateway.auto_apply`, `gateway.pipeline` | CP | off, empty | `autoApply` overridable at runtime. The pipeline never names the default gateway. |
| `gateway.unused_value_grace_seconds` | CP | 3600 | Minimum 1 (lower is raised with a startup warning); the DP checks the age on its own clock. Negative turns the unused value removal off |
| `gateway.unused_value_sweep_interval_seconds` | CP | 300 | Least time between two removals on one gateway by one CP node, kept in memory (per node, reset on restart); 0 removes after every apply |
| `import.timeout_seconds` | both | 120 | |
| `server.security.management_api_key_hash` | DP | empty (off) | Set on the default gateway too. |
| `server.security.trusted_issuer.*` | both | empty | Includes `user_lookup.*` and `ca_cert_file`, a PEM file the issuer's JWKS endpoint and user lookup are verified against when the system does not already trust its certificate. Set on the CP to the default gateway in the quickstart, and on the default gateway only when a separate DP is the issuer. |

All are deployment level.

## Requirements

Each acceptance criterion names the test that covers it. A criterion marked *(planned)* has no test yet. Its test is written with the implementation, and the criterion then names it. Other gaps are in Open questions, not here.

### R1. The planes are separate builds

**Requirement:** As an operator, I run a Control Plane that serves no authentication traffic, and Data Planes, one of which, the default gateway, is where I author configuration. A resource a CP deployed to another gateway changes only through a version, and every gateway still authors and edits the resources it created itself.

**Acceptance criteria:**

- **AC1.1:** Given a Control Plane, when a client calls a runtime endpoint such as `/oauth2/token`, then it answers `404`. Verified by `controlplane_test.go` `TestRuntimeEndpointsAreNotServed`.
- **AC1.2:** Given the quickstart pack, when it starts, then the DP and the CP each answer on their own port, and nothing answers on 8091. Verified by `pack/smoke` `TestEveryPlaneAnswers`.
- **AC1.3:** Given a configuration file that names a mode, when the server starts, then the mode is still the one the entry point set. Verified by `runtimeconfig_test.go` and `config_test.go`.

### R2. Operators sign in through a trusted issuer

**Requirement:** As an operator, I sign in once and use the same token on the CP and on the default gateway, scoped by system permissions. The issuer is the default gateway, or a separate DP I configure.

**Acceptance criteria:**

- **AC2.1:** Given a token without the `system` scope, when it calls a CP API, then it is refused. Verified by `TestATokenWithoutTheSystemScopeIsRefused`.
- **AC2.2:** Given a token the trusted issuer did not sign, when it calls a CP API, then it is refused. Verified by `TestATokenTheTrustedIssuerDidNotSignIsRefused`.
- **AC2.3:** Given each plane, when it receives its own token, then it accepts it. Verified by `pack/smoke` `TestOneSignInReachesBothPlanes`, with a client the tests add to the DP.
- **AC2.4:** Given a version captured by a user the issuer knows, when it is read with a user lookup configured, then `createdBy` carries the name, and without a lookup it carries the id only. Verified by `TestAVersionNamesWhoCapturedIt`, `TestAUserTheIssuerDoesNotKnowIsLeftOut` and `gateway_versions_test.go` `TestWithoutALookupNoUserIsNamed`.
- **AC2.5:** Given the data plane permission catalog, when it is built, then it holds the data plane set only. Verified by `data_plane_permissions_test.go`.
- **AC2.6:** Given the quickstart pack, when the `admin` user signs in at the DP for the CP console, then the token is accepted by the CP and by the DP's management APIs. Verified by `pack/smoke` `TestOneSignInReachesBothPlanes`.
- **AC2.7:** *(planned)* Given a CP and a default gateway that both trust a separate issuer DP, when an operator signs in there, then the token is accepted by both.
- **AC2.8:** Given the operator sign-in resources on the default gateway, when an operator's token updates or deletes them, then it is refused. The refusal is `400` (`APP-1069`). Verified for the console application by `pack/smoke` `TestTheControlPlaneSignInIsReadOnlyOnTheDataPlane`.
- **AC2.9:** Given the quickstart pack with a DP client other than `CP_CONSOLE` (the pack ships none; its integration tests add one), when a token the DP issued for that client calls the CP, then it is refused, as the CP takes only a token whose audience is its own URL (`server.security.trusted_issuer.audience`). Verified by `pack/smoke` `TestOneSignInReachesBothPlanes`.

### R3. Gateways are registered and bounded

**Requirement:** As an administrator, I register the gateways my CP deploys to, with the default gateway marked as the source.

**Acceptance criteria:**

- **AC3.1:** Given a registered gateway, when it is read back, then the key is not returned, and it is returned only at registration. Verified by `gateway_api_test.go` `TestOnlyRegistrationReturnsTheKey`.
- **AC3.2:** Given a registered address or name, when it is registered again, then it is refused. Verified by `TestAGatewayRegistersOnce` and `TestANameRegistersOnce`.
- **AC3.3:** Given a new default gateway, when it is registered, then the previous default is no longer the default. Verified by `TestRegisteringADefaultGatewayMovesTheDefault`.
- **AC3.4:** Given `gateway.max_gateways` registrations, when another is registered one at a time, then it is refused. The bound is a guard, not an invariant or a security boundary: concurrent registrations on PostgreSQL can exceed it. Verified by `TestTheBoundIsEnforced`.
- **AC3.5:** Given a base URL that is not usable, such as a private address, when it is registered or updated, then it is refused. Verified by `TestAnUnusableRegistrationIsRefused` and `TestUpdateRefusesAnUnusableAddress`.
- **AC3.6:** Given a gateway declared in a file, when the API edits or deletes it, then it is refused. Verified by `TestADeclaredGatewayCannotBeEditedThroughTheAPI` and `TestADeclaredGatewayCannotBeDeletedThroughTheAPI`.
- **AC3.7:** Given a gateway on plain HTTP, when the client is built, then it is refused. Verified by `version_client_test.go` `TestTheClientRefusesAPlainHTTPGateway`.
- **AC3.8:** Given the default gateway, when an apply, revert, promotion or project sync names it, then it is refused with `GTW-1044`. Verified for an apply and a dry run by `version_service_test.go` `TestTheSourceGatewayIsNeverDeployedTo` (unit) and `pack/smoke` `TestTheDataPlaneIsTheSourceOfVersions`. A revert, promotion and project sync reach the same check and have no test of their own.

### R4. The default gateway exports references, other gateways resolve them

**Requirement:** As a platform engineer, I author a configuration once on the default gateway and let each other gateway fill in its own values.

**Acceptance criteria:**

- **AC4.1:** Given the default gateway with an application, when it is exported with `options.valueReferences` and the management key, then the client ID and secret are references, and the answer carries no values. Today verified on a CP by `controlplane_test.go` `TestExportRefersToValuesAndImportKeepsTheReferences`. Verified by `value_references_test.go` `TestTheManagementKeyExportsValueReferencesAndNoValues` (unit).
- **AC4.2:** Given a list of redirect URIs, when it is exported in the reference form, then it is one reference. Verified by `TestExportRefersToAListAsOneReference`.
- **AC4.3:** Given a DP holding values, when it imports a reference form export, then each reference resolves from its own store. Verified by `dataplane_test.go` `TestADataPlaneImportsTheExportWithItsOwnValues`.
- **AC4.4:** Given a resource server, when a DP imports it, then it holds the resource server under its own identifier. Verified by `TestADataPlaneHoldsAResourceServerUnderItsOwnIdentifier`.
- **AC4.5:** Given a reference, when it is stored as a variable value, then it is refused. Verified by `variable_store_api_test.go` `TestAReferenceIsRefusedAsAValue`.
- **AC4.6:** Given a secret reference in a field that holds no credential, when a version is captured, then it is refused. Verified by `gateway_versions_test.go` `TestACaptureRefusesASecretOutsideACredentialField`.
- **AC4.7:** Given a secret, when the variable store lists or reads it, then the value is never returned. Verified by `TestASecretValueIsNeverReturned`.
- **AC4.8:** Given a token, or no credential, when it asks `POST /export` for the reference form, then it is refused. Verified by `value_references_test.go` `TestValueReferencesAreRefusedToAToken` and `TestAWrongCallerForTheExportFormIsForbidden` (unit).
- **AC4.9:** Given the management key, when it asks `POST /export` for an export that carries values, then it is refused. Verified by `value_references_test.go` `TestTheManagementKeyIsRefusedAnExportThatCarriesValues` (unit).
- **AC4.10:** Given an application, agent or organization unit whose theme or layout was deleted, when it is exported and deployed, then the export leaves the theme or layout out and the deploy removes it. Verified by `dataplane_test.go` `TestADeletedThemeAndLayoutDoNotBlockTheNextDeploy`.

### R5. Versions are captured on request from the default gateway

**Requirement:** As an operator, when I am ready, I capture what I choose from the default gateway as a version, and that version is what other gateways are populated from.

**Acceptance criteria:**

- **AC5.1:** Given a selection, when a version is captured, then it holds the selected resources from the default gateway and what they name. Verified by `version_source_test.go` `TestACaptureAsksForTheSelectionWithWhatItNames` (unit).
- **AC5.2:** Given versions, when they are listed and read by hash or prefix, then each is found. Verified by `TestVersionsAreListedAndReadBack` and `TestAVersionIsNamedAndReadByAPrefixOfItsHash`.
- **AC5.3:** Given the configuration, when `current` is read, then the references say what each value is for. Verified by `gateway_references_test.go` `TestTheCurrentConfigurationSaysWhatEachValueIsFor`.
- **AC5.4:** Given more than `gateway.max_versions` versions, when one is captured, then the oldest not held by a gateway or master is removed. Verified by `version_store_test.go` `TestPruneNamesTheBoundAndTheDeployment` and `master_service_test.go` `TestMastersBeyondTheBoundArePruned`.
- **AC5.5:** *(planned)* Given a change on the default gateway, when no capture is requested, then no version is added.
- **AC5.6:** Given a selection of `["*"]`, or a dependency that names one, when a version is captured, then no deployment administration or Control Plane sign-in resource is in it. Verified by `version_source_test.go` `TestNoVersionCarriesTheAdministrationOrTheSignInResources` (unit) and `pack/smoke` `TestTheDataPlaneIsTheSourceOfVersions`.
- **AC5.7:** Given a selection that includes users, when a version is captured, then the users are in it and their credentials are secret references. Verified by `pack/oauth` `TestAPersonSignsInOnAnotherGatewayWithAPasswordSetThere`.
- **AC5.8:** Given no default gateway, one that refuses the export, or one that does not answer, when a capture is requested, then it is refused (`GTW-1046`, `GTW-1047`, unreachable) and nothing is kept. A capture that would hold nothing is refused (`GTW-1049`). Verified by `version_source_test.go` `TestTheReaderNeedsADefaultGateway` and `TestTheReaderReportsAnExportTheDefaultGatewayRefusedOrNeverAnswered` (unit).
- **AC5.9:** Given a selected resource that names a Control Plane sign-in resource, when a version is captured, then it is refused with `GTW-1045`, naming each place. Verified by `version_source_test.go` `TestACaptureNamingASignInResourceIsRefused` (unit).
- **AC5.10:** Given a capture of a selection, when it is recorded, then it is deployed to no gateway on its own, as it holds only what it names and an apply removes what a version lacks. It is deployed when someone applies it. Verified by `auto_apply_test.go` `TestACaptureOfASelectionIsNotAppliedOnItsOwn` (unit).

### R6. A version is applied as a difference

**Requirement:** As an operator, I populate a gateway from a version, and each later apply sends only what it lacks.

**Acceptance criteria:**

- **AC6.1:** Given a gateway, when a version is applied, then the master records each resource as the gateway accepted or refused it. Verified by `gateway_master_test.go` `TestEachApplyRecordsTheMasterResourceByResource` and `TestARefusedResourceIsRecordedFailedBesideTheRest`.
- **AC6.2:** Given a gateway nothing was applied to, when its master is read, then it is empty. Verified by `TestAGatewayNothingWasAppliedToHoldsAnEmptyMaster`.
- **AC6.3:** Given a version that differs, when applied, then additions, updates and removals reach the gateway. Verified by `gateway_versions_test.go` `TestApplyAddsAndRemovesWhatTheVersionsDiffer`.
- **AC6.4:** Given a role or group that no longer lists someone, when applied, then they are removed. Verified by `TestApplyTakesOffWhoARoleOrGroupNoLongerLists`.
- **AC6.5:** Given a selection, when applied with `withDependencies` off, then only the named changes are sent. With it on (the default), the resources the selection names by id that the gateway lacks or refused are sent too. Verified by `TestASelectionDeploysOnlyTheChangesNamed`.
- **AC6.6:** Given a resource the gateway refuses, when applied, then it stays on offer. Verified by `TestARefusedResourceStaysOnOffer`.
- **AC6.7:** Given a dry run, when applied, then nothing changes. Verified by `TestADryRunChangesNothing`.
- **AC6.8:** Given a gateway missing a value, when applied, then the refusal names the missing values and nothing is sent, and a dry run names them with what each is for. Verified by `gateway_references_test.go` `TestAMissingValueIsReportedWithWhatItIsFor`.
- **AC6.9:** Given a value set since the last apply, when applied, then it is reported. Verified by `gateway_apply_safety_test.go` `TestAnApplyReportsAValueSetSinceTheLastApply`.
- **AC6.10:** Given an apply that removes many resources, when it is not confirmed, then it is refused. Verified by `TestAnApplyRemovingManyResourcesIsRefusedUntilConfirmed`.
- **AC6.11:** Given an apply to a unit, when it names a parent the gateway lacks, then the parent comes with it, and a removal that a move frees goes after the move. Verified by `gateway_dependencies_test.go` `TestDeployingAUnitBringsItsParent` and `TestRemovingAUnitAMoveFreesGoesAfterTheMove`.
- **AC6.12:** Given a running apply, when one for the latest version arrives, then it is queued. Verified by `version_service_test.go` `TestAnApplyOfTheLatestVersionIsQueuedBehindARunningOne` (unit).
- **AC6.13:** Given an apply, when the gateway is unreachable, then it is reported. Verified by `TestAnUnreachableGatewayIsReported`.
- **AC6.14:** Given an applied version, when a revert is requested, then the gateway returns to the previous master. Verified by `deploy_test.go` `TestARevertReturnsToThePreviousMaster` (unit). No integration test.
- **AC6.15:** Given a gateway's applied configuration, when read, then it shows each resource as its own read does. Verified by the `gateway_version_resources_test.go` suite.
- **AC6.16:** Given a version with users, when a gateway that holds their credential values is populated from it, then each user signs in there with the credential the operator supplied. Verified by `pack/oauth` `TestAPersonSignsInOnAnotherGatewayWithAPasswordSetThere`.
- **AC6.17:** *(planned)* Given a version holding the shared defaults, when a new gateway is populated from it, then its copies of them are replaced and read only, and its own `admin` still signs in and stays editable.

### R7. Deploys are staged and scoped

**Requirement:** As an operator, I deploy to one gateway first, then promote, and I can deploy one project.

**Acceptance criteria:**

- **AC7.1:** *(planned)* Given auto apply on and a pipeline, when a version is captured from everything, then it reaches the first stage, and turning it off at runtime stops that without a restart. No test yet: the integration tests that applied to the default gateway were removed, as the default gateway is never a deploy target (`GTW-1044`).
- **AC7.2:** Given a source gateway, when promoted, then the target receives what the source runs. Verified by `promote_test.go` `TestPromoteSendsWhatTheSourceRuns` (unit).
- **AC7.3:** Given a project, when a deploy is scoped to it, then it sends the project's resources and what they need. Verified by `project_scope_test.go` `TestADeployScopedToAProjectSendsWhatItNeeds`.
- **AC7.4:** Given a deployed project, when it is rolled back, then only its resources go back. Verified by `project_rollback_test.go` `TestAProjectIsDeployedReportedAndRolledBack`.
- **AC7.5:** Given a deploy scoped to a project, when its selection leaves out a change that a selected change needs and the gateway lacks or refused, then it is refused before anything is sent: with `400` (`GTW-1040`) naming that change, or with `400` (`GTW-1039`) when a selected shared change needs another project's own resource. A promotion whose source does not run that change is refused with `409` (`GTW-1042`). Verified by `project_scope_test.go` `TestAProjectDeployLeavingOutAnOwnChangeItsSelectionNeedsIsRefused` (integration), and `TestAProjectSelectionLeavingOutWhatAChangeNeedsIsRefused`, `TestAProjectSelectionNeedingAnotherProjectsResourceNamesItsProject`, `TestAProjectPromotionLeavingOutAnOwnChangeTheSourceRunsIsRefused`, `TestAProjectPromotionNeedingAHeldBackChangeAsksForIt`, `TestAProjectPromotionNeedingARequiredChangeTheSourceDoesNotRunNamesTheSource`, `TestAProjectPromotionNeedingThroughAChangeTheSourceDoesNotRunNamesTheSource` and `TestAProjectPromotionOfAnApplicationWithoutItsOwnFlowNamesTheSource` (unit).

### R8. Authoring on the default gateway

Replaces "Values reach the first gateway as resources are written", which 0.5 removes with value capture.

**Requirement:** As an operator, I author every resource type on the default gateway, deployment wide ones included, without a CP in the way.

**Acceptance criteria:**

- **AC8.1:** Given a token with the `system` permission, when it writes a theme, layout, translation, server configuration section, authorization detail type or root organization unit on a DP, then it is allowed. Given a token bounded to a unit with a narrower permission, when it creates a root organization unit, then it is refused. Verified by `sysauthz` `service_test.go` `TestIsActionAllowed` (unit) and, against a server, by the theme, layout, translation, server configuration and authorization detail type suites and `ou_child_management_test.go` `TestCreatingARootUnitNeedsSystem`.
- **AC8.2:** *(planned)* Given one of those resources that a managed import deployed, when a token writes it, then it is refused as read only. The theme, layout, translation, server configuration, authorization detail type and organization unit services already consult the managed resource marker. The managed import is what writes them, and a token that writes one is refused as read only only where the resource's own service checks the marker.
- **AC8.3:** *(planned)* Given a version applied to a gateway, when the default gateway is read, then nothing on it changed.

### R9. What a CP deploys is read only on the DP

**Requirement:** As an operator, I know a deployed resource changes only through a version, when the DP supports the managed import (see Upgrade order and compatibility). On a DP without it, the CP falls back to the plain import and what it writes stays editable until a managed import next writes it.

**Acceptance criteria:**

- **AC9.1:** Given the management key, when it calls the managed import, then the import succeeds, and without it, with a wrong key, with a token, or as a bearer, it is refused. Verified by `management_api_key_test.go` `TestTheKeyAuthenticatesTheManagedImport`, `TestNoCredentialIsRefused`, `TestAWrongKeyIsRefused`, `TestTheKeyIsNotAcceptedAsABearerToken` and `TestAnAdministratorCannotUseTheManagedImport`.
- **AC9.2:** Given the key, when it calls a route other than the import, variable, secret and export routes, then it is refused. Verified by `management_api_key_authenticator_test.go` `TestManagementAPIKeyHandlesOnlyTheTrustedPaths` (unit).
- **AC9.3:** Given a deployed group or agent type, when the DP's API updates or deletes it, then it is refused, and a later managed import updates it. Verified by `managed_import_test.go` `TestADeployedGroupIsReadOnlyHere`, `TestADeployUpdatesADeployedGroup` and `TestADeployedAgentTypeIsReadOnlyHere`.
- **AC9.4:** Given a group created on the DP or written by the plain import, when it is edited, then it is allowed. Verified by `TestAGroupCreatedHereStaysEditable` and `TestAGroupWrittenByThePlainImportStaysEditable`.
- **AC9.5:** Given a user a version deployed, when the gateway edits it, then it is refused. Verified by `pack/propagation` `TestAUserDeployedFromTheControlPlaneIsReadOnlyOnTheGateway`.
- **AC9.6:** Given an update or delete on the default gateway, when a new version is captured and applied, then the gateway follows. Verified by `pack/propagation` `TestAnUpdateAndADeleteOnTheDefaultGatewayReachAnotherGateway`.
- **AC9.7:** Given an application authored on the default gateway, when a version holding it is applied to another gateway and a client uses it there, then a token is issued. Verified by `pack/oauth` `TestAnApplicationAuthoredOnTheDefaultGatewayIssuesATokenOnAnotherGateway`.
- **AC9.8:** Given a DP with no managed import, when the CP applies, then it falls back to the plain import. Verified by `version_client_test.go` `TestTheClientFallsBackToThePlainImportWhenThereIsNoManagedImport` (unit).

### R10. A user or agent onboarded in the Console belongs to the project being worked in

**Requirement:** As an operator working in a project, the users and agents I onboard through a flow belong to that project, without a field to fill in. The Console sends the project it is working in as `projectId` on the start of the flow. A Data Plane stores it as it does anywhere else, without checking it against a project registry, which only a Control Plane has.

**Acceptance criteria:**

- **AC10.1:** Given a start of the user onboarding flow, or of an admin flow by `flowId`, when it carries a `projectId`, then the provisioning executor creates the user or agent with it. Verified by `handler_test.go` `TestHandleFlowExecutionRequest_PutsProjectIDOnTheContext`, `service_test.go` `TestExecute_StartCarriesTheRequestedProject` and `provisioning_executor_test.go` `TestExecute_NewUser_CarriesTheProjectTheFlowWasStartedIn` and `TestExecute_AgentProvisioning_DelegatesToAgentMgtProvider`.
- **AC10.2:** Given a request that continues a flow (`executionId`), starts any flow other than user onboarding without a `flowId`, or sends a `projectId` longer than 36 characters, when it carries a `projectId`, then it is refused with `FES-1034`. Verified by `handler_test.go` `TestHandleFlowExecutionRequest_RejectsProjectIDOutsideAnOnboardingStart`.
- **AC10.3:** Given the Console's user or agent onboarding page inside a project, when the flow starts, then the request carries that project's id, and outside a project it carries none. Verified by `UserAddPage.test.tsx` and `AgentOnboardPage.test.tsx` ("should name the project being worked in", "should name no project outside one").

## Open questions

These are known gaps in what is built, or decisions not yet made. None is a requirement above.

1. **Revocation does not cross planes.** The CP accepts a token a DP revoked until the token expires. Pushing revocation events from a DP to the CP (RFC 8935 signed event tokens) is not built, so `server.security.token_revocation.source` accepts `db` only. A lost push, a CP restart that empties its in-memory cache, and several CP replicas each receiving one push are not covered, and a reconcile endpoint is deferred. Needs its own specification.
2. **Threat model.** None exists for this change. It crosses trust boundaries: a management key that writes everything on a DP and, in 0.5, reads the default gateway's whole configuration; a CP that calls DPs at configured URLs; the CP's trust in a DP as issuer; and, in 0.5, a browser that sends the operator's token to any registered gateway (the decision is in item 13). The docs-internals readme expects one, and it is a separate effort.
3. **Templated values cannot be edited on a deployed resource.** A deployed application's redirect URIs, client ID and Flow Secret, and an agent's owner, change only through the variable store and the next deploy. A DP-side endpoint (such as `PUT /applications/{id}/values`) that stores each change under the name the reference form uses, and refuses a resource no CP deployed, is proposed and not built. The error codes `APP-1070` and `AGT-1064` are reserved without a route, and deployed application and agent reads do not carry `isManaged`.
4. **`isReadOnly` is incomplete.** Application and agent details, connections, projects, credential and presentation configurations, translations and server configuration sections do not carry it. The writes are refused anyway.
5. **Plain import fallback leaves resources editable.** A DP on an older release is deployed to as if no read only guarantee existed. Whether the CP should refuse instead, behind an option, is undecided.
6. **Supplying values for many users.** A version with users needs one secret value per user credential on each gateway it populates, all entered by the operator. Whether the Console should offer a bulk entry, generated one time passwords, or a "copy from the default gateway" action for values that are not secret, is undecided. The CP copies no value today.
7. **The queued apply is best effort.** It is lost if the node running it restarts.
8. **Projects are not required for applications, agents and flows.**
9. **Revert has no whole gateway integration test.** AC6.14 rests on unit tests. The only integration revert coverage found is the per project rollback in `project_rollback_test.go`. Whether the auto apply revert fix (#6246) has an integration test was not found.
10. **Outbound calls from the CP to a gateway** use a guarded client when `gateway.allow_private_addresses` is off. Other outbound clients in the backend are not guarded the same way. See `outbound-connections.md` for the map.
11. **The CP's own resource management APIs stay linked.** 0.5 stops the Console from authoring on the CP and removes the change capture, but `cmd/cpserver` still registers the resource modules and the value capture, which is never bound. Whether to remove them from the CP binary, and when, is undecided.
12. **Moving an existing 0.4 deployment.** The resources a 0.4 CP authored stay on the CP. No migration moves them to the default gateway.
13. **A browser reaching a gateway.** The Console calls the chosen gateway from the operator's browser, so the gateway must be reachable from it and allow the Console's origin (CORS). The CP adds the origin of each registered gateway to the Content-Security-Policy `connect-src` of the Console's pages (`/console/`, not the sign-in pages), read from the registry and kept for ten seconds, so a gateway registered, changed or removed shows within that time. A gateway other than the default one must also trust the default gateway as its issuer (`server.security.trusted_issuer`, audience the CP's URL), or the operator's token is refused there. Nothing sets that up for a gateway that is registered later. The Console calls each registered base URL as it is. The gateway must allow the Console's origin in CORS. A default gateway accepts the CP's token only while `server.security.rest.audience` is unset. Any other gateway needs a trusted issuer with the CP's audience, and nothing wires that. The quickstart wires only CORS.

    **Decision: the operator's token goes to any registered gateway URL.** The Console sends the operator's token to the management API of whichever gateway the operator picks in the switcher, with no check beyond the registry. This is accepted. Registering a gateway needs the root `system` permission, so only an operator who can already administer every plane can choose where the token goes. A malicious or mistyped URL still receives that token, so the registry must be treated as trusted input. The threat model (open question 2) is a separate effort and still open.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-13 | Initial specification. |
| 0.2 | 2026-11-16 | An application's Flow Secret is exported as a secret reference and captured to the first gateway, so a gateway accepts the Flow Secret the CP issued. A DP on v2.0.0-m1 or earlier refuses such an application, so DPs are upgraded first. A deployed application's Flow Secret is not regenerated on the DP. |
| 0.3 | 2026-11-18 | An apply refused for values the gateway lacks (`GTW-1017`) names them, as implemented in #6938. |
| 0.4 | 2026-12-04 | A value the CP sets in a gateway's store takes effect on the DP only when the resources that use it are sent again. A project's status counts those resources as pending, and an apply records the references it left unsent, so only those resources are offered again. |
| 0.5 | 2026-12-08 | Planned redesign, not built. Configuration is authored on the default gateway, and the CP captures a version from it on request with the operator's selection and what it names, users included. The default gateway is never a deploy target. Removes CP authoring, the automatic capture and current version, value capture and fill on start, and the import only rule for deployment wide resources. Each gateway's own administration resources and the Control Plane sign-in resources are never captured, and a populate takes over the shared bootstrap defaults. The CP's `deployment.yaml` sets `gateway.max_gateways` to 2. The quickstart drops `auth-dp`: the default gateway signs operators in with its own `admin`, and a separate issuer stays configurable. |
| 0.6 | 2026-12-08 | The backend and the quickstart pack of the 0.5 design are built, and the acceptance criteria they meet name their tests. The quickstart registers its Data Plane as the default gateway explicitly (`isDefault` on an imported gateway), writes the Control Plane sign-in resources with the managed import, and makes the Control Plane accept only a token issued for its own URL. Export refuses the management key an export that carries values (AC4.9). |
| 0.7 | 2026-12-09 | The quickstart CP trusts the default gateway through `trusted_issuer` and its JWKS instead of sharing its signing keys. `trusted_issuer.ca_cert_file` verifies an issuer whose certificate the system does not trust. |
| 0.8 | 2026-12-10 | The Console works on a runtime chosen in a sidebar switcher, and shows runtime management only where `gateway.max_gateways` is two or more, which `GET /server-config/gateway` returns as the read only `maxRuntimes`. The CP allows its pages to connect to every registered gateway. The Deploy page names the default gateway as the source of versions, holding the versions, above equal gateway cards with no order between them, and a version is created from everything or from chosen resources. |
| 0.9 | 2026-12-11 | A user or agent onboarded through a flow in the Console carries the project the Console is working in, sent as `projectId` on the flow start (R10, `FES-1034`). The organization and project overview pages show the default gateway's endpoints, counts, quick actions, recent versions and the project's pipeline, and show nothing about runtimes where `gateway.max_gateways` is 1. A capture of a selection is no longer deployed on its own (AC5.10). |
| 0.10 | 2026-12-11 | Records the accepted decision that the Console sends the operator's token to any registered gateway URL (open question 13), and that gateway origins reach only the Console's `connect-src`. |
| 0.11 | 2026-12-11 | The integration tests follow the 0.5 design: they author on the default gateway, capture a version on the CP and deploy it to a second gateway. The tests of value capture on write, the kept up to date current version and the apply to the default gateway are removed, and AC7.1 names no test until auto apply to a pipeline is built. |
| 0.12 | 2026-12-14 | Marks as built what the code and tests cover, and points the criteria at the renamed pack tests. The current read takes no selection and the preview is the capture's dry run. Auto apply and auto sync deploy only a capture of everything. The managed refusal is `400`. Records `EXP-1007` and `EXP-1008`. Describes what a gateway needs to be reached from the Console (CORS, the CP's token audience). Open question 2 says the token goes to any registered gateway. |
| 0.13 | 2026-12-14 | The Data Plane no longer ships a separate Admin Console: it serves the Console, and the quickstart's Data Plane keeps the default `CONSOLE` application. AC2.9 refers to the Data Plane's own Console token, and the keep-out of versions no longer names a quickstart Admin Console application. The CP's shipped `deployment.yaml` keeps `gateway.max_gateways` at 1, so the Console shows no runtime management there, and the pack's integration tests raise it to 2 to register a second gateway. |
| 0.14 | 2026-12-15 | A project's deploy is checked before anything is sent: `GTW-1040` for a left-out change that a selected change needs, `GTW-1039` when a selected shared change needs another project's own resource, and `GTW-1042` for a promotion whose source does not run it. Implemented in #7208. |
| 0.15 | 2026-12-15 | An export leaves out a theme or layout that an application, agent or organization unit names but that was deleted, so deleting one no longer blocks the next deploy, as implemented in #7342. |
| 0.16 | 2026-12-18 | The quickstart's Data Plane ships no console of its own and no `CONSOLE` application: the Control Plane's Console manages it. AC2.9 refers to a token for another DP client, which the pack's integration tests add. Deployment administration names the `Console` application only where a DP ships one, and the managed-import protection is stated for any console calling the DP's APIs. |
