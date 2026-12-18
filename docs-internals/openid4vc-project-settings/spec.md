# Per-project VC settings (`openid4vc_settings`)

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [VC settings](../openid4vc-settings/spec.md), [projects](../projects/spec.md),
  [registration certificates](../registration-certificates/spec.md)

## Problem

The `openid4vc` server-config section holds one policy per deployment. A deployment that hosts several
issuers as projects needs each to trust its own wallet providers and tune its own offers,
without one project's trust list applying to another's credentials.

## Scope

- A project-scoped resource type `openid4vc_settings` (package `internal/openid4vc/projectsettings`), at most one per
  project, holding an `openid4vc.Settings` layer: only the blocks the project overrides.
- API `/openid4vc-settings` (list with `?projectId=`, create, get, update, delete); spec `api/openid4vc-settings.yaml`.
- Declarative files (`resources/openid4vc_settings`), composite store, import/export, control plane deploy,
  managed (read-only) resources on a data plane, audit events.
- Out of scope: `statusList` per project (one status list per issuer); a console page (built separately).

## Design

- **Model:** `id`, `projectId` (required, immutable), `settings` (JSON object), `isReadOnly`,
  `createdAt`, `updatedAt`. Table `OPENID4VC_SETTINGS` with `UNIQUE (DEPLOYMENT_ID, PROJECT_ID)`.
- **Validation:** `openid4vc.DecodeProjectSettings` (unknown fields refused) and `openid4vc.ValidateProjectSettings`
  (`statusList` refused, blocks checked as the deployment section's) on create, update, import and file
  load. A failure is `OVS-1006` (400) described by the reason. The blocks are checked over the deployment's
  current settings; where those are not installed, as on a control plane, the project's blocks are checked on
  their own (for example `keyAttestation.requiredFor` then needs a wallet provider in the profile itself).
- **One per project:** a second profile for a project is `OVS-1015` (409). In composite mode a declarative
  profile counts too; the loader refuses two files for one project or a file whose project already has a
  database profile.
- **Override rule:** a block the profile sets replaces the deployment's block whole; unset blocks follow
  the deployment. `openid4vc.LookupProject` does the merge; this package only supplies the layer.
- **Runtime:** the service implements `openid4vc.ProjectSource`. `ProjectSettings` is served from an in-memory
  cache keyed by deployment and project (negative results cached too), emptied on every create, update,
  delete and import on the server, and bounded by a 30 s TTL for writes made on another server.
  The data plane installs it with `openid4vc.SetProjectSource` and installs `openid4vc.SetOUProjectResolver` over
  the OU service (`GetOrganizationUnitProjectID`; an unknown unit belongs to no project). The control
  plane runs no issuance, so it installs neither.
- **Permissions:** resource `openid4vcsettings` (view/create/update/delete). Control plane: `system:openid4vcsettings:*`.
  Data plane: the org root permission, like credential configurations: profiles are ordinary per-project
  writes there, not deployment-wide imports.
- **Projects:** the control plane registers `ProjectHasSettings` as a project resource check, so a project
  with a profile is not deleted.
- **Errors:** `OVS-1001` invalid body, `1002` invalid ID, `1003` not found (404), `1004` ID exists (409),
  `1005` missing or non-object settings, `1006` invalid settings, `1007` to `1010` paging, `1011` declarative,
  `1012` unknown project (checked against the projects on the control plane; a data plane checks only the
  ID length), `1013` no project, `1014` deployed by the control plane, `1015` project already has
  a profile (409), `1016` project cannot change.

## Security

- A project's `walletProviders` widen trust only for that project. Wrong scoping (a project's anchors
  applied to another project) is the main risk; it is prevented in `internal/openid4vc` by resolving the
  project from the credential configuration or wallet client, never from input.
- Settings are configuration, not secrets; audit events carry the profile ID only.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Validation where the deployment settings are not installed, project check per plane. |
