# Management Resources

A resource with a CRUD API and its own store. These rules apply to every new one.

## Fields

- `id` (UUID v7) and an immutable `handle`. References to the resource use the handle.
- Validate the handle with `utils.IsValidHandle`. Reject a changed handle on update.
- The display field is `displayName`.

## Store Modes

- Support `mutable`, `declarative`, and `composite`, chosen by a `<resource>.store` config key that falls back to `declarativeresource.IsDeclarativeModeEnabled()`.
- Files: `store.go`, `cache_backed_store.go`, `file_based_store.go`, `composite_store.go`, `declarative_resource.go`, `config.go`.
- If the PR ships only the DB store, say in the PR that the other modes follow, and link the issue.
- A write to a declared (read-only) resource returns the package's read-only error (`403`), checked before any dependency or in-use check.
- The declarative loader writes straight into the file-based store, with no adapter between them.
- Composite lists use `declarativeresource.CompositeMergeListHelperWithLimit` with raw counts. Do not clamp the counts first.

## Exporter

- Built over the service, not the store.
- `GetAllResourceIDs` pages with `serverconst.MaxPageSize`, skips declared resources, and returns IDs in a stable order (never by ranging a map).
- `ValidateResource` calls `declarativeresource.ValidateResourceName` with a `<RESOURCE>_VALIDATION_ERROR` code.
- Constants `resourceType<X>` and `paramType<X>` in `declarative_resource.go`.
- No test fixtures or test-only loaders in source files.

Register the new type in all of:

- `ExportRequest` in `internal/system/export/model.go`, `resourceMap` in `internal/system/export/service.go`, and `api/export.yaml`
- `importDocument` and `resourceDependencyOrder` in `internal/system/importer/service.go`, keeping the exported `id` on import
- `deleterFor` in `internal/system/importer/delete_runtime.go`
- `configurationExport` in `internal/gateway/version_service.go`

## Projects

For a resource that can belong to a project (see `ARCHITECTURE.md`):

- Decide which levels the type allows. Projects are optional unless the control plane sets `project.required`: every project-scoped resource can then be at the organization level, and a project holds only the types in its `managedTypes`. Where `project.required` is set, every project manages every type, and the project-level types (applications, agents, flows, organization units, themes, layouts, notification templates, verifiable credentials, authorization details types) must be in a project (`requiredInProject` in `projectscope`, below). A type that can be at either level (users, groups, roles, resource servers) always takes an optional `projectId`. An organization-level type (user types, agent types, connections) has no `PROJECT_ID` column, and the rules below do not apply to it.
- Add a new project-level type to `projectLevelTypes` in `internal/system/projectscope/types.go`, the one list that feeds the managed type order, whether the type must be in a project when projects are required, and the bundle document types the bootstrap places in the Default project (organization units stay out of it, since every project shares the default organization unit). Add it to `types_test.go`, to the `ManagedTypes` enum in `api/project.yaml`, and to `MANAGED_TYPES` in `frontend/packages/configure-projects/src/models/managed-types.ts` with its label, so a project can manage it.
- A nullable `PROJECT_ID VARCHAR(36)` column and a `(DEPLOYMENT_ID, PROJECT_ID)` index, in both dialects. A row without a project ID is organization-level.
- `projectId` on create, update, and list in `api/<resource>.yaml`. An update without `projectId` keeps the current project. A list with `projectId` can be narrowed to one organization unit with an `ouId` filter, and a project that does not exist returns an empty page, not an error.
- An organization list (no `projectId`) takes an `includeAll` query parameter. Where projects are optional, on the control plane and on the data plane, a caller that may list every organization unit gets only the resources outside every project unless `includeAll=true`; give each store (database, declarative, composite) its own query for the resources outside projects. Where `project.required` is set, a type that must be in a project lists every resource as before, while a type that can be at either level still filters. Filter only when `projectsRequired` is false for the required types. The data plane passes `false`, so it filters too, whether or not a project validator is wired: the condition is `!includeAll && !projectsRequired`, never a check that the validator is set. An exporter lists with the plain list method, which does not filter, so a wildcard export still carries every resource. Validate `includeAll` in every mode, and refuse a value that is not a boolean with the resource's own invalid `includeAll` error code (`400`), such as `APP-1071`. The MCP list tool takes `includeAll` too.
- The declarative and composite stores carry `projectId` and list by project across both stores. The exported document carries `projectId` at its top level, where a project-scoped gateway deploy reads which project the resource belongs to. The exporter implements `declarativeresource.ProjectScopedExporter`, listing the project's resources the way `GetAllResourceIDs` lists the organization's, so an export limited to a project holds only its resources. The importer copies `projectId` into the create request, and the type comes after `resourceTypeProject` in `resourceDependencyOrder` (`internal/system/importer/service.go`).
- The service checks the project through an interface it declares itself: `ValidateProjectOU(ctx, projectID, ouID, resourceType)` for a resource placed in an organization unit, or `ValidateProjectType(ctx, projectID, resourceType)` for one that is not, such as organization units, themes, and layouts. Both refuse a project that does not manage the type with `PRJ-1017`, which the service returns as it is. The control plane wires the project service in (through `Initialize`, or `SetProjectChecker` for organization units) and the data plane wires none, so the data plane stores the project ID without checking that the project exists.
- On every plane, refuse a project ID longer than the 36-character column, as groups, organization units, notification templates, verifiable credentials, themes, and layouts do.
- A package the data plane links never imports `internal/project`; `cmd/server/surface_test.go` fails if it does. A service that calls `ValidateProjectOU` matches its errors by the codes in `internal/system/projectscope/error_codes.go` and returns its own invalid-project and organization-unit-not-in-project errors, and the project service's type-not-managed error unchanged.
- To require a project where `project.required` is set, mark the type `requiredInProject` in `projectLevelTypes`. The package takes `projectsRequired` as an `Initialize` argument from the service manager, as applications, agents, flows, and themes do, and never reads the runtime itself: `cmd/cpserver/servicemanager.go` passes the setting, and the data plane passes `false`. With it set and `projectscope.RequiredInProject` true for the type, return the resource's own project-required error.
- Register a check with `projectService.AddResourceCheck(resourceType, check)` in `cmd/cpserver/servicemanager.go`. It guards both a project delete (`PRJ-1013`) and removing the type from a project's managed types (`PRJ-1016`) while the project still holds the resource. The project service checks entities (users, applications, agents) itself; every other project-scoped type, roles and resource servers included, registers one.
- MCP tools that create or list the resource accept `projectId`. Coverage is uneven today: `update_agent` takes none.
- In `console-cp`, mount the pages in `projectDashboardRoutes()` or `projectFullScreenRoutes()` and add the domain to `PROJECT_SCOPED_DOMAINS` (see `frontend/AGENTS.md`, Project Scope).
- For a new resource, integration tests for both planes: `tests/integration/controlplane/project/project_<resource>_test.go` for the control plane, and `tests/integration/<area>/<resource>_project_test.go` for the data plane, where the project ID is kept unchecked.

## API Spec

- The handler and its `api/<resource>.yaml` change go in the same PR.
- `DELETE` of a missing resource returns `204`. The spec declares no `404` for it.
- A changed error code, message, or response shape updates every named example that embeds it. A new error does not need a new example.
- The docs build merges all `api/*.yaml` by component name, so a duplicate name silently takes the other file's definition.
  Give a component with resource-specific descriptions or examples, such as a filter parameter, a name unique across `api/`.
  Components that read the same for every resource, such as `limit` and `offset`, can share a name.

## Deployment and Tests

- Add the store key to Helm: the section list in `install/helm/conf/deployment.yaml`, the `stores:` comment in `install/helm/values.yaml`, and the `configuration.stores` row in `install/helm/README.md`.
- Integration tests for declarative and composite modes: a fixture under `tests/integration/resources/declarative_resources/<type>/` and a test like `tests/integration/group/group_declarative_test.go`.
- Export and import coverage under `tests/integration/importexport`.
