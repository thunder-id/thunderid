# Control Plane, Deploy Pipeline and Gateways Threat Model

This model covers the Control Plane (CP), the deploy pipeline that moves configuration from the default gateway to other gateways, and the gateways (Data Planes) as the CP reaches them, as specified in [spec.md](spec.md) version 0.13.

## Overview

A ThunderID deployment is split into a Control Plane that serves no authentication traffic and one or more Data Planes, called gateways from the CP's side. One gateway, the **default gateway**, is where configuration is authored. The CP keeps the gateway registry, projects and **versions**: snapshots of the default gateway that an operator captures on request. A version is applied to another gateway through that gateway's managed import, and the gateway holds what it received as read only.

The redesign moved the root of trust. In the first separation the CP authored configuration and was the one place to defend. Now four properties dominate the risk, in this order:

1. **The default gateway holds three roles at once.** It is the source of every version, it is the issuer whose keys the CP trusts for operator sign-in (in the quickstart), and it is a full Data Plane that can serve end-user sign-in. A compromise of its runtime, which is the most exposed surface in the deployment when it serves end users, reaches the CP (forged operator tokens) and every other gateway (poisoned versions). This works against a goal of the original design discussion ([Discussion #4290](https://github.com/thunder-id/thunderid/discussions/4290)): keeping design-time changes away from live traffic.
2. **The CP database is the fleet's control point.** Write access to it alters the versions that are pushed to every gateway. Together with the deployment's configuration key it also yields every gateway's management key, and each key is the root `system` permission on that gateway's import, export, variable and secret paths.
3. **One authored change reaches every gateway.** Whatever is authored on the default gateway, by whoever may author there, is in the next capture of everything. Apply is one permission for every gateway, the caller who applies is the caller who confirms removals, and auto apply removes the human entirely. There is no approval step.
4. **Operator credentials travel widely.** The browser sends the operator's token to every registered gateway, every gateway that trusts the issuer with the CP's audience accepts a CP-bound token, and AI agents drive the same pipeline through the CP's MCP tools.

Entry points: the CP's gateway, configuration version and project APIs and MCP tools; a gateway's `/export`, `/import`, `/import/managed`, `/import/delete`, `/variables` and `/secrets`, reached with the management key; every management API of the default gateway, where authoring happens; and the management APIs of other gateways, reached with the operator's token from the browser.

Cross-cutting concerns covered elsewhere: OAuth 2.0 and OIDC token issuance and client authentication, JWT signing and key management at the system JOSE layer, and the permission model behind the management APIs of each resource type (see [oauth/authorization-and-core-grants](../oauth/authorization-and-core-grants/threat-model.md)). They are trust inputs here and are not re-analysed.

## Scope

This model covers:

- Operator sign-in at a trusted issuer and the CP's acceptance of the resulting token, including the default gateway acting as that issuer.
- The operator's browser calling a gateway's management APIs, including CORS and the Console's Content-Security-Policy.
- Authoring on the default gateway as the input to every version.
- The gateway registry: registration, the management key, address rules, store modes and the bound.
- Capturing a version from the default gateway.
- Reading and writing a gateway's variable and secret store through the CP.
- Apply, revert and promotion through the managed import, including the lease, the removal confirmation, the missing-value check and the master.
- A gateway's enforcement of what a CP deployed (the managed resource marker).
- Unattended changes: auto apply, auto sync and the unused value sweep.
- AI agents operating the pipeline through the CP's MCP tools.
- The management API key as an authentication mechanism on any gateway.

Out of scope (see the referenced companion models):

- The content and validation of each exported resource type, for example what a flow's executors call. Owned by each resource's own model.
- Token issuance, client authentication and token revocation on a gateway. Owned by the OAuth models. The absence of revocation across planes is recorded here as a residual risk only.
- The project data model. Owned by the [projects specification](../projects/spec.md).
- Network controls around the planes (ingress, firewalls, service mesh). Left to the deployer. The [Appendix](#appendix) gives the recommended shape.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted ["Untrusted"]
    OP[Operator browser<br/>Console, holds the operator token]
    AG[AI agent<br/>MCP client with an operator token]
    END[Users, agents, machines]
    GWHOST[Any host a gateway base URL names]
  end
  subgraph CPB ["Trust boundary: Control Plane"]
    CPAPI[Gateway, version and project APIs,<br/>MCP tools, system permission]
    GWMOD[gateway module<br/>capture, diff, apply, revert, promote]
    SWEEP[auto apply, auto sync,<br/>unused value sweep]
    CPDB[(Config DB<br/>encrypted gateway keys, versions,<br/>masters, lease)]
    CPAPI --> GWMOD
    SWEEP --> GWMOD
    GWMOD --> CPDB
  end
  subgraph DGW ["Trust boundary: default gateway, source, issuer and runtime"]
    DAUTH[Token issuance and JWKS<br/>operator and end-user sign-in]
    DMGMT[Management APIs<br/>authoring by every DP administrator]
    DKEY[Key path<br/>/export, /import, /variables, /secrets]
    DSTORE[(Configuration, users,<br/>variable and secret store)]
    DMGMT --> DSTORE
    DKEY --> DSTORE
    DAUTH --> DSTORE
  end
  subgraph OGW ["Trust boundary: other gateways"]
    OKEY[Key path<br/>/import/managed, /import/delete,<br/>/variables, /secrets]
    OMGMT[Management APIs<br/>operator token]
    OMARK[managedresource marker<br/>read only]
    OSTORE[(Configuration, users,<br/>variable and secret store)]
    OKEY --> OMARK
    OKEY --> OSTORE
    OMGMT --> OMARK
  end
  subgraph SEP ["Variant: separate issuer DP"]
    ISS[Issuer DP<br/>operator sign-in only]
  end
  OP -->|"operator token, HTTPS"| CPAPI
  AG -->|"MCP, operator token"| CPAPI
  OP -->|"operator token, CORS, CSP connect-src"| DMGMT
  OP -->|"operator token"| OMGMT
  OP -->|"sign in"| DAUTH
  CPAPI -.->|"JWKS, issuer, audience = CP URL"| DAUTH
  GWMOD -->|"POST /export, API-Key, valueReferences"| DKEY
  GWMOD -->|"apply, API-Key, difference only"| OKEY
  GWMOD -->|"variables and secrets, API-Key"| OKEY
  GWMOD -.->|"only if a registered URL is attacker controlled"| GWHOST
  END -->|"authenticate, when it serves end users"| DAUTH
  END -->|"authenticate"| OGW
  CPAPI -.->|"variant: JWKS"| ISS
  OMGMT -.->|"trusted_issuer, audience = CP URL"| DAUTH
```

### Components

| Component | Task |
| --- | --- |
| Control Plane server (`backend/cmd/cpserver`) | Hosts the gateway registry, projects and versions, and the MCP tools that operate them. Links no authentication runtime, so runtime routes answer `404`. Holds each gateway's management key, encrypted with the deployment's configuration key. |
| Gateway module (`backend/internal/gateway`) | Captures versions, computes the diff against the master, applies, reverts and promotes, holds the lease, and runs auto apply, auto sync and the unused value sweep. Every outbound call to a gateway is built here. |
| Gateway client | Calls a gateway only over HTTPS, follows no redirect, trusts the system roots plus the gateway's own CA, refuses a private address at dial time unless allowed, and bounds the time and size of every call. |
| Default gateway (`backend/cmd/server`) | The source of every version. In the quickstart also the issuer of operator tokens. Can serve end-user sign-in like any DP. Accepts the management key for export. Never a deploy target. |
| Other gateways (`backend/cmd/server`) | Receive versions through the managed import. Keep their own users' runtime state, environment values and administration resources. |
| Management API key authenticator (`internal/system/security`) | Authenticates the `API-Key` header against a configured SHA-256 digest, for a fixed list of paths, and grants the root `system` permission. |
| Managed resource marker (`internal/system/managedresource`) | Records what a managed import wrote and refuses other writes to it. |
| Variable and secret store (`internal/variablestore`) | Holds environment values on each gateway. A secret is encrypted at rest and never returned. |
| Console (`frontend/apps/console-cp`) | Calls the CP and the chosen gateway from the browser with the operator's token. |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Platform operator | Signs in at the trusted issuer, authors on the default gateway, captures and applies versions. | Root `system`, or CP children such as `system:configuration_version:create` (capture) and `system:gateway:update` (apply, revert, promote, edit a registration). |
| Default gateway administrator | Authors on the default gateway with a DP permission, possibly bounded to an organization unit. Holds no CP permission. | DP `system` children or `org:<resource>:<action>`. |
| Control Plane | Acts for the operator when it captures, applies and reads values, and on its own for auto apply, auto sync and the sweep. | Holds each gateway's management key. |
| AI agent | Calls the CP's MCP tools with an operator's token. | The permissions of that token. |
| Gateway | A Data Plane the CP administers. | Accepts the management key on a fixed path list. |
| Trusted issuer | The default gateway or a separate DP that signs operator tokens. | Signs tokens, publishes JWKS. |
| Application, user, agent, machine | Authenticates at a gateway, the default gateway included when it serves end users. Never reaches the CP. | Per application and per user. |
| Attacker | An unauthenticated network party, an end user of the default gateway, a malicious or compromised host named in a registration, a malicious page in the operator's browser, content that steers an AI agent, or a holder of a stolen token or key. | None. |

#### Entitlement matrix

| Actor | Author on the default gateway | Capture a version | Apply, revert or promote to any gateway | Register or edit a gateway | Read or set a gateway's values | Write a deployed resource on a gateway |
| --- | --- | --- | --- | --- | --- | --- |
| Platform operator (root `system`) | [Yes] | [Yes] | [Yes] | [Yes] | [Yes] | [No] |
| Operator with `system:configuration_version:create` only | [No] | [Yes] | [No] | [No] | [No] | [No] |
| Operator with `system:gateway:update` | [No] | [No] | [Yes], every gateway | [Yes], edit | [Yes] | [No] |
| Default gateway administrator | [Yes], within its permission | [No] | [No] | [No] | [No] | [No] |
| AI agent | As its token | As its token | As its token | As its token | As its token | [No] |
| Control Plane (management key) | [No] | [Yes] | [Yes] | [No] | [Yes] | [Yes], through the managed import only |
| Holder of a gateway's management key | Through `/import` on the default gateway | [No] | Writes through `/import` on that gateway | [No] | [Yes], that gateway | [Yes], through the managed import only |
| User, agent, machine | [No] | [No] | [No] | [No] | [No] | [No] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Trusted issuer | The CP verifies operator tokens against its JWKS, its issuer and the CP's own URL as audience. `trusted_issuer.ca_cert_file` pins the CA when the certificate is not publicly trusted. In the quickstart this is the default gateway. Owned by the OAuth models. |
| Configuration database | Holds the encrypted gateway keys, versions and masters. Its protection (access control, backups, encryption at rest) is the deployer's. |
| Deployment configuration key | Encrypts the stored management keys and the encrypted columns. Owned by the system cryptography layer. |
| DNS and the public CA system | The CP verifies a gateway's certificate against the system roots and the gateway's own CA, and resolves its host at dial time. |
| Reverse proxy, ingress | Terminates TLS, routes to the planes, and is where CORS and rate limits are commonly enforced. Not owned. |
| MCP client and model | Decides which CP tool to call. Not owned and not trusted to follow tool descriptions. |

## Threats and mitigations

### Out-of-scope interactions and risks

- Token issuance, client authentication, PKCE and token revocation on a gateway. Owned by the OAuth models.
- The validation of a resource's own fields on import, and what a deployed resource does at runtime. Owned by each resource's model.
- Host and network hardening of the machines that run the planes.

### Interactions

#### 01: Operator signs in and calls the Control Plane

**Description**

An operator signs in at the trusted issuer and sends the token to the CP. The CP verifies the signature against the issuer's JWKS, the issuer, and the audience, which must be the CP's own URL, then enforces the root `system` permission or the child for the route. The CP holds none of the issuer's private keys and no users. In the quickstart the issuer is the default gateway: its own `admin`, in its `Administrators` group, holds the Control Plane Administrator role, so one account administers both planes.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator (browser or MCP client) | Trusted issuer and its JWKS | CP gateway, version and project APIs |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator
  participant I as Trusted issuer (default gateway in the quickstart)
  participant C as Control Plane
  O->>I: sign in (CP Console application, CP resource server)
  I->>O: token (aud = CP URL, scope system)
  O->>C: request with bearer token
  C->>I: fetch JWKS (cached, CA pinned if configured)
  C->>C: verify signature, issuer, audience, permission
  C->>O: response
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The token can administer every plane. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | The JWKS fetch trusts the system roots, or `ca_cert_file` when set. |
| Authentication | Bearer token from the trusted issuer | No local users on the CP. |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system` permission tree, per route child | Verified by `TestATokenWithoutTheSystemScopeIsRefused`, `TestATokenTheTrustedIssuerDidNotSignIsRefused`, `pack/smoke` `TestOneSignInReachesBothPlanes`. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Spoofing | A token signed by another issuer, or issued for another audience such as the DP's own Console, is accepted by the CP. | [No] | Issuer, audience and signature are all checked (AC2.2, AC2.9). |
| 2 | Spoofing | A compromise of the default gateway's runtime or signing key, while it is the issuer, lets an attacker mint operator tokens the CP accepts. When the default gateway also serves end users, its most exposed surface holds the key to the CP. | [Yes] | Residual. Use the separate issuer variant for production, keep end-user traffic off the default gateway, and keep the issuer off the public network (see the Appendix). |
| 3 | Elevation of Privilege | With the default gateway as issuer, any change there that puts an account in the `Administrators` group or gives it the Control Plane Administrator role makes it a CP administrator. Group membership and role assignment on the default gateway are therefore CP administration. | [Yes] | By design in the quickstart. Restrict who may change that group and role on the default gateway, audit changes to them, or use a separate issuer whose administrators are only operators. |
| 4 | Elevation of Privilege | A stolen operator token carries the root `system` permission and administers every plane until it expires. | [Yes] | Residual. Token lifetime is the only bound. Use short lifetimes and the narrowest child permissions. |
| 5 | Spoofing | A revoked token is accepted by the CP until it expires, since revocation does not cross planes. | [Yes] | Residual, specification open question 1. |
| 6 | Lateral Movement | A gateway that trusts the issuer with the CP's audience accepts a CP-bound token, and a gateway can replay a token it received. | [Yes] | See interaction 02. |

#### 02: The operator's browser calls a gateway's management API

**Description**

The Console sends the operator's token to the management API of the gateway the operator picked in the runtime switcher, from the browser. The CP adds each registered gateway's origin to the Content-Security-Policy `connect-src` of the Console's pages, read from the registry and cached for ten seconds. The gateway must allow the Console's origin in CORS, which the operator configures. The default gateway accepts the CP's token because it issued it and `server.security.rest.audience` is unset. Any other gateway needs a trusted issuer with the CP's URL as audience, which nothing sets up on registration. The specification records the decision that the token goes to any registered gateway URL (open question 13).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator browser | CSP and CORS | Gateway management API |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Console in browser
  participant C as Control Plane
  participant G as Gateway
  B->>C: load Console page
  C->>B: CSP connect-src with registered gateway origins
  B->>G: management API call with operator token (CORS)
  G->>G: verify token (own issuer or trusted_issuer, audience, permission)
  G->>B: response
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Responses carry the gateway's configuration. |
| Communication medium | [M-NT] | Browser to gateway. |
| Transport security | [TLS] | The browser enforces HTTPS and the certificate. |
| Authentication | Operator bearer token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | DP permission tree per resource, organization unit bounded where applicable | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Information Disclosure | A mistyped or malicious gateway URL in the registry receives the operator's token. | [Yes] | Accepted decision (specification open question 13). The registry is trusted input, writable only with the gateway permissions. |
| 2 | Lateral Movement | Every gateway configured with the CP's URL as audience accepts a CP-bound token. A compromised gateway can replay a token the browser sent it against the CP or another gateway for the token's lifetime. | [Yes] | Residual. The audience is shared, since the issuer accepts a single `resource` parameter. A per-gateway audience needs a token exchange. |
| 3 | Information Disclosure | A page on another origin reads gateway responses. | [Yes] | The token is a bearer header, not a cookie, so a cross-origin page cannot ride the session. Which origins the gateway allows in CORS is operator configuration: set it to the Console's origin only. |
| 4 | Security Risk | A gateway registered after setup does not trust the issuer and refuses the token, and an operator weakens its audience check to make it work. | [Yes] | Residual, a deployer step. The specification states what a gateway needs. |
| 5 | Tampering | An injected script in the Console exfiltrates the token. | [Yes] | `connect-src` limits where a script may send it to the CP and the registered gateways. The rest of the Console's CSP is the platform policy, not analysed here. |

#### 03: Authoring on the default gateway reaches every gateway

**Description**

Every write on the default gateway changes what the next capture holds: an operator in the Console, a default gateway administrator bounded to an organization unit, an import, and, when the default gateway serves end users, every user a sign-up flow creates there. A capture of everything takes all of it, except the fixed administration and sign-in sets. The capture's dry run shows the documents, and an apply's dry run shows the changes per gateway. Nothing between authoring, capture and apply asks a second person.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Anyone who may write on the default gateway | Capture, then apply | Every gateway the version reaches |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Author on the default gateway
  participant D as Default gateway
  participant C as Control Plane
  participant G as Production gateway
  A->>D: create or change a resource
  C->>D: capture (selection or everything)
  D->>C: documents, now including the change
  C->>G: apply (difference)
  G->>G: change is live and read only
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | DP token for authoring, management key for capture and apply | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | DP permissions for authoring, CP permissions for capture and apply | Authoring is not gated by any CP permission. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Tampering | A default gateway administrator with a narrow DP permission changes a resource, such as a flow, an application's grants or a role's permissions, and a platform operator later captures everything and applies it to production. The narrow permission reaches production through someone else's action. | [Yes] | Residual. Review the capture's dry run and the apply's dry run. Capture a selection, or scope a deploy to a project. Grant DP authoring on the default gateway only to people trusted to change production. |
| 2 | Elevation of Privilege | What one resource grants, such as a role's permissions or a group's members, is replicated on every gateway the version reaches. One wrong grant becomes a fleet-wide grant. | [Yes] | Residual. The same reviews as threat 1. A deploy scoped to a project limits what one apply sends. |
| 3 | Privacy Risk | When the default gateway serves end users, people who sign up there enter a capture whose selection includes users with `["*"]`, and are pushed to other gateways with their attributes. | [Yes] | Residual. Keep end-user sign-up off the default gateway, and select users by ID. |
| 4 | Tampering | A compromise of the default gateway's runtime changes configuration that the next capture carries everywhere. | [Yes] | Residual. The same exposure as interaction 01, threat 2. |
| 5 | Repudiation | A version records who captured it, not who authored each change in it. | [Yes] | Residual. Authorship is in the default gateway's audit. Correlate it with `configuration_version.create`. |
| 6 | Information Disclosure | A capture copies the default gateway's environment values. | [No] | A capture holds references only (interaction 05). |

#### 04: Gateway registry

**Description**

An operator with the gateway permissions registers, edits and removes gateways. A registration names the gateway, its `baseUrl`, an optional CA certificate and whether it is the default. The CP generates the management key, stores it encrypted with the deployment's configuration key, and returns it once. The same value must reach the gateway as its `management_api_key_hash` digest. A gateway declared in a file cannot be edited or deleted through the API and never returns its key. A base URL must be HTTPS, carry no credentials, and not name a loopback, link-local or private address unless `gateway.allow_private_addresses` is on. A host that resolves to a private address is refused at dial time.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator | CP gateway API | `GATEWAY` table, stored management keys |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator
  participant C as Control Plane
  participant D as Config DB
  O->>C: POST /gateways (name, baseUrl, CA, isDefault)
  C->>C: validate name, https, address policy, uniqueness, bound
  C->>C: generate key, encrypt with the configuration key
  C->>D: store gateway
  C->>O: gateway and the key, once
  C->>C: audit gateway.create
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Each key opens import, export and the value store of a gateway. |
| Communication medium | [M-DB] | |
| Transport security | [TLS] | Operator to CP. |
| Authentication | Operator bearer token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:gateway:view`, `create`, `update`, `delete` | `update` also applies, reverts and promotes. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Information Disclosure | A read of the registry returns a management key. | [No] | The key is never serialized on a read and is returned only by the call that generated it (AC3.1). |
| 2 | Tampering | A registration aims the CP's outbound calls at a host inside the CP's own network (server-side request forgery). | [No] | HTTPS only, no credentials in the URL, the private-address check at registration and again at dial time, no redirects, a per-call timeout and a size cap (AC3.5, AC3.7). This covers the CP's network only. Which host is registered is interaction 02, threat 1. |
| 3 | Lateral Movement | Write access to the CP database, or read access plus the configuration key, gives control of every gateway: altered versions are pushed by the next apply, and decrypted keys open each gateway directly. | [Yes] | Residual, the highest-ranked one. Keep the configuration key in a vault, apart from the database host. Give the CP database the protection of the most sensitive gateway. Rotate a key by editing the gateway and updating its digest. |
| 4 | Denial of Service | Many registrations. | [No] | `gateway.max_gateways` limits them and registering needs a privileged token. The bound is a guard, not a boundary: concurrent registrations on PostgreSQL can exceed it (AC3.4). |
| 5 | Repudiation | A registration, edit or removal is not attributable. | [No] | Audited as `gateway.create`, `gateway.update` or `gateway.delete`, with the actor and the gateway ID. |
| 6 | Tampering | A gateway declared in a file is changed through the API. | [No] | Refused (AC3.6). |

#### 05: Capturing a version from the default gateway

**Description**

On request the CP calls the default gateway's `POST /export` with its management key and `options.valueReferences`, and keeps the documents as a version. The request names a selection, and the export adds what the selected resources name. The deployment administration resources and the Control Plane sign-in resources are never captured. A secret reference may appear only in a credential field. The answer is bounded to 64 MiB. A version holds references, never values, and is named by the SHA-256 of its documents. Users are included when selected, with credentials as secret references.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator | CP gateway module, default gateway export | `CONFIGURATION_VERSION` |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator
  participant C as Control Plane
  participant G as Default gateway
  O->>C: POST /configuration-versions (selection)
  C->>C: check permission, default gateway registered
  C->>G: POST /export (API-Key, valueReferences, includeDependencies)
  G->>G: only the management key may ask for references
  G->>C: documents (references, no values)
  C->>C: refuse administration and sign-in resources, misplaced secret references
  C->>C: hash, store, audit configuration_version.create
  C->>O: version
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The default gateway's configuration and, when selected, users and their attributes. No value. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | HTTPS only, the gateway's CA trusted when named. |
| Authentication | Management API key | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:configuration_version:create` on the CP, the key on the default gateway | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Information Disclosure | A capture carries a secret or credential value. | [No] | A caller other than the management key is refused the reference form (`EXP-1007`), and the key is refused an export that carries values (`EXP-1008`). Secret references are allowed only in credential fields (`GTW-1026`). |
| 2 | Privacy Risk | The key reads every user and their attributes on the default gateway, and a version keeps selected users' attributes in the CP database, unencrypted. This widens the key's original scope (import and variables). | [Yes] | Accepted for capture (specification, Data plane side). Select users only when needed, and protect the CP database like a user store. |
| 3 | Elevation of Privilege | A capture carries the deployment's administration or sign-in resources, so a populate takes over a target's administrator. | [No] | Fixed lists of IDs are never captured, and a resource naming a sign-in resource is refused (`GTW-1045`) (AC5.6, AC5.9). |
| 4 | Denial of Service | A very large export exhausts the CP. | [No] | A 64 MiB read bound with `GTW-1048`, a two minute timeout, and `gateway.max_versions` pruning. |
| 5 | Spoofing | A host answering at the default gateway's URL impersonates it. | [No] | HTTPS with certificate verification against the system roots plus the gateway's own CA. |
| 6 | Tampering | A version is altered after capture. The hash names a version but nothing checks it on apply, and a gateway accepts whatever the key sends: there is no signature on a version. | [Yes] | Residual. The CP database is inside the trust boundary (interaction 04, threat 3). Signed versions that a gateway verifies would move integrity out of the database. |
| 7 | Repudiation | Old versions are pruned, so evidence of what was deployed is lost. | [Yes] | Residual. `gateway.max_versions` defaults to 3. A version a gateway holds or can revert to is kept. Raise the bound where change history matters, and keep the audit log. |

#### 06: Variable and secret pass-through to a gateway's store

**Description**

The CP passes `/gateways/{id}/variables` and `/gateways/{id}/secrets` through to the gateway with the management key. An operator supplies every value a version needs, secrets and user credentials included, on each gateway before the first apply. The gateway encrypts a secret at rest and never returns it. The CP does not store a value, and logs only the gateway and the error of a failed call. A value set since the last apply causes the resources that use it to be sent again.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator | CP pass-through | Gateway variable and secret store |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator
  participant C as Control Plane
  participant G as Gateway
  O->>C: PUT /gateways/{id}/secrets/{name} (value)
  C->>C: check permission
  C->>G: PUT /secrets/{name} (API-Key, value)
  G->>G: refuse a reference as a value, encrypt, audit secret.update
  G->>C: metadata only
  C->>O: metadata only
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Client secrets, Flow Secrets and user credentials. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Management API key | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | CP gateway permissions | The key reaches the whole store. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Information Disclosure | A secret value is returned by a read, or written to a log. | [No] | A secret is never returned (AC4.7). The CP forwards the request and logs only the gateway ID and the error. |
| 2 | Information Disclosure | A compromised CP reads each secret value as an operator supplies it. | [Yes] | Residual. The CP is trusted to forward. For a stricter posture, set secrets on the gateway directly. |
| 3 | Tampering | A reference is stored as a value and resolves without end, or one value is read as another. | [No] | The store refuses a reference as a value (`VAR-1011`, AC4.5). Names are `TYPE__<ID>__FIELD`. |
| 4 | Tampering | Whoever controls a gateway's store controls every field that resolves from it, such as redirect URIs. | [Yes] | Residual, by design. The store is gated by the CP's gateway permissions and the key. |
| 5 | Repudiation | The gateway records a value change as the management key, not a person. | [Yes] | Residual. The gateway audits `variable.*` and `secret.*` under `management-api-key`. Attribution to the operator exists only in the CP's audit. |

#### 07: Apply, revert and promote

**Description**

`POST /gateways/{id}/apply` compares a version with the gateway's master and sends only the difference to `/import/managed`, and removals to `/import/delete`, with the management key. Revert returns a gateway to the previous master, and promotion deploys what one gateway runs to the next. The CP asks the gateway's store for every `var:` and `sec:` name first and refuses the apply (`GTW-1017`) until all exist. An apply or revert that removes more than `gateway.removal_confirmation_threshold` resources is refused until confirmed (`GTW-1030`). One apply runs per gateway across CP nodes, held by a lease row. The default gateway is never a target (`GTW-1044`). All three need `system:gateway:update`, which covers every gateway. When a gateway has no managed import, the CP falls back to the plain import.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Operator or AI agent | CP gateway module, master and lease | Gateway importer |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator
  participant C as Control Plane
  participant G as Gateway
  O->>C: POST /gateways/{id}/apply (version, selection)
  C->>C: refuse the default gateway, take the lease
  C->>G: list needed var and sec names
  C->>C: refuse if values are missing, or removals unconfirmed
  C->>G: POST /import/managed (difference, API-Key)
  G->>G: resolve references from its store, mark managed
  G->>C: per resource report
  C->>C: write master and applied version in one transaction, audit gateway.apply
  C->>O: result
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | References and user attributes, no values. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Management API key | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:gateway:update` on the CP, the key on the gateway | Not scoped per gateway. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Process Risk | No second person approves a production change. Capture and apply are separate permissions, but the caller who applies also sets `confirmRemovals`, and an apply needs no approval. | [Yes] | Residual. Give capture and apply to different people, review dry runs, and keep auto apply off for production. An approval step is not built. |
| 2 | Process Risk | Apply is one permission for every gateway, so whoever may deploy to a test gateway may deploy to production. | [Yes] | Residual. Run a separate CP for production where that separation matters. A per-gateway permission is not built. |
| 3 | Tampering | A mistaken or malicious apply removes many resources on a live gateway. | [Yes] | Removals above the threshold need `confirmRemovals`, set by the same caller (threat 1). The CP removes only what its master records it deployed, and a one step revert is available. |
| 4 | Tampering | A version replaces a gateway's own administrator or the sign-in resources. | [No] | Never captured, and a populate keeps each gateway's administrator (AC5.6). |
| 5 | Denial of Service | Concurrent applies corrupt the master or send twice. | [No] | The lease allows one apply or revert per gateway across nodes. The master and applied version are written in one transaction while the lease is held (`GTW-1019`), and a late preparation sends nothing (`GTW-5003`). |
| 6 | Denial of Service | A gateway that never answers holds the lease. | [No] | The import call has a timeout and the lease is bounded (`GTW-1029`). |
| 7 | Tampering | A change made on a gateway outside the CP, through the key or a plain import, is not seen. The master is the CP's record of what it sent, not a read of the gateway, so the CP neither detects nor corrects drift. | [Yes] | Residual. Keep the key only on the CP. A drift check that compares the master with an export of the gateway is not built. |
| 8 | Security Risk | A gateway on an older release has no managed import, so the plain import writes resources that stay editable. | [Yes] | Residual, specification open question 5. Upgrade a DP before the CP. The result carries `plainImport: true`. |
| 9 | Repudiation | An apply is not attributable. | [No] | The CP audits `gateway.apply` and `gateway.revert` and records `appliedBy`. A queued apply for `latest` publishes no event of its own: the request that queued it is the record. |
| 10 | Information Disclosure | A diff or a master read shows values. | [No] | Reads return references, never values. |

#### 08: A gateway enforces what a CP deployed

**Description**

A resource a managed import wrote is recorded in `MANAGED_RESOURCE`. The gateway's own APIs and the plain import refuse to change or delete it, and only a later managed import does. Group members and role assignees are owned one by one. A resource the gateway created itself stays editable. A managed import that meets a flow of the same handle that no CP deployed refuses it (`IMP-1009`). Deployment wide resources (themes, layouts, translations, server configuration, authorization detail types, root organization units) are writable on the default gateway by a token with the matching permission and, once deployed, read only elsewhere.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Caller with a gateway token | Gateway resource services | Deployed resource |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Caller with a gateway token
  participant S as Resource service
  participant M as managedresource
  A->>S: update or delete a resource
  S->>M: is it managed
  M->>S: yes
  S->>A: 400, read only (for example GRP-1023, APP-1069)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-DB] | |
| Transport security | [TLS] | |
| Authentication | Operator token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | Permission plus the marker | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Tampering | A gateway token edits a deployed resource. | [No] | Refused with a per type `400`. Verified for groups, agent types, users and the sign-in application (AC9.3, AC9.5, AC2.8). |
| 2 | Tampering | A deployed deployment wide resource is edited, since its refusal has no test. | [Yes] | Residual. The services consult the marker, but AC8.2 is planned. |
| 3 | Security Risk | `isReadOnly` is missing from some reads, so a client shows an editable form that the write then refuses. | [Yes] | Residual, specification open question 4. The writes are refused. |
| 4 | Tampering | A populate takes over the target's shared defaults (default organization unit and project, types, default flows, themes, layout, translations, notification templates), which become read only there. | [Yes] | Accepted by design, by ID, and only when selected. Each gateway's administration set is never taken over. |
| 5 | Tampering | A deployed application's templated values (redirect URIs, client ID, Flow Secret) are changed on the gateway outside a version. | [No] | No endpoint edits them. They change through the store and the next deploy (open question 3). |
| 6 | Tampering | A plain import overwrites a managed resource. | [No] | A plain `POST /import` is refused for it. |

#### 09: Unattended changes

**Description**

Auto apply deploys a version captured from everything to the first stage of the pipeline when `gateway.auto_apply` is on. Per project auto sync does the same after each capture of everything. After an apply, a sweep removes variables and secrets that no deployed resource refers to, once they are older than `gateway.unused_value_grace_seconds`, on the gateway's own clock. A capture of a selection is never deployed on its own (AC5.10). Auto apply and auto sync are off by default.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| CP background runner | Gateway module | Gateway importer and store |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant T as Capture of everything
  participant C as Control Plane
  participant G as First pipeline stage
  T->>C: version recorded
  C->>C: auto apply on, pipeline set
  C->>G: apply (API-Key)
  C->>G: sweep unused values older than the grace
  G->>C: removed names
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Management API key | |
| Accessibility | [Internal] | |
| Authorization and Access Control | The setting needs the CP `system` permission for server configuration | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Process Risk | Auto apply turns a capture into a deploy with no review, so authoring on the default gateway (interaction 03) reaches the first stage without a person in between. | [Yes] | Residual, off by default. Only a capture of everything triggers it, only the first stage receives it, and the removal confirmation still applies. Keep production out of the first stage. |
| 2 | Denial of Service | The sweep deletes a value a resource still needs, and sign-in breaks. | [Yes] | Residual. Only names no deployed resource refers to, and only after the grace (default one hour) on the gateway's clock. A negative setting turns it off. |
| 3 | Repudiation | Unattended deploys publish no audit event of their own. | [Yes] | Residual. The capture that triggered the deploy is audited. |
| 4 | Denial of Service | The queued apply for `latest` is lost when its node restarts. | [Yes] | Residual, specification open question 7. Apply again. |

#### 10: AI agents operate the pipeline through MCP

**Description**

The CP's MCP server exposes the pipeline to AI agents: `list_gateways`, `get_gateway_configuration`, `list_configuration_versions`, `get_configuration_version`, `capture_configuration_version`, `diff_version`, `deploy_version`, `promote_gateway`, `rollback_gateway`, and `list_`, `set_` and `delete_` tools for each gateway's variables and secrets. An agent calls them with an operator's token and has that token's permissions. The deploy, promotion and rollback tools take `dryRun`, off unless the agent sets it, and `confirmRemovals` as a plain input. Their descriptions tell the agent to dry run first and to set `confirmRemovals` only after the user agreed. Nothing enforces that.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| AI agent | CP MCP server | Every gateway |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as User
  participant A as AI agent
  participant C as CP MCP server
  participant G as Gateway
  U->>A: request
  A->>C: get_configuration_version (content authored on the default gateway)
  C->>A: documents
  A->>C: deploy_version (dryRun, confirmRemovals as the agent chooses)
  C->>G: apply
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Operator bearer token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | The token's permissions, the same as the REST API | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Tampering | Text authored on the default gateway, such as a description or a display name, is read back by `get_configuration_version` or `diff_version` and instructs the agent to deploy, promote, roll back or delete a secret. A narrow default gateway author steers a privileged agent. | [Yes] | Residual. Give agents a token without `system:gateway:update`, or one for a CP that administers no production gateway. Clients should require the user's approval for these tools. |
| 2 | Tampering | An agent skips the dry run or sets `confirmRemovals` itself. | [Yes] | Residual. The safeguards are instructions in the tool descriptions, not checks. |
| 3 | Information Disclosure | An agent reads secret values through the tools. | [No] | Secrets are never returned. Versions and diffs carry references only. |
| 4 | Repudiation | A deploy an agent made is attributed to the operator whose token it held. | [Yes] | Residual. Issue agents their own identity and token so the audit names the agent. |

#### 11: The management key as authentication on a gateway

**Description**

A gateway with `server.security.management_api_key_hash` set accepts the `API-Key` header on `/export`, `/import`, `/import/**`, `/variables/**` and `/secrets/**` and nothing else. The configured value is a SHA-256 digest, compared in constant time, and the key itself is never held on the gateway. A successful key produces a security context for the subject `management-api-key` with the root `system` permission. The key is not accepted as a bearer token. It is off by default, and is set on the default gateway as well, since the CP captures from it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| The CP, or anyone holding the key | Gateway authenticator | Import, export, variable and secret APIs |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant K as Caller with the key
  participant A as Key authenticator
  participant H as Handler
  K->>A: request with API-Key on an allowed path
  A->>A: SHA-256 of the key, constant time compare
  A->>H: context: management-api-key, root system
  H->>K: response
  K->>A: API-Key on another path
  A->>K: not handled, falls through to the token mechanisms
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The whole configuration and the value store. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | The CP sends it over HTTPS only. |
| Authentication | Shared secret, one per gateway | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | Fixed path list, root `system` inside it | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | Elevation of Privilege | The key is used on a route not meant for it. | [No] | Only the listed paths are handled (AC9.2), and the key is not a bearer (AC9.1). |
| 2 | Spoofing | A leaked key is accepted, and it cannot be scoped, revoked without a restart, or told apart from the CP. | [Yes] | Residual. The CP generates a high entropy key and a gateway keeps only its digest. A plain SHA-256 is safe only for such a key. Rotate by editing the gateway and updating the digest. |
| 3 | Elevation of Privilege | The default gateway's key also opens `/import`, `/import/delete`, `/variables` and `/secrets` there, although the CP never deploys to it. A leaked key rewrites the source of every version, and `GTW-1044` does not apply. | [Yes] | Residual. Keep the key only on the CP, and restrict network reach to the key paths of the default gateway. Export is the only path the CP needs there. |
| 4 | Repudiation | Every key-authenticated change is recorded as `management-api-key`. | [Yes] | Residual. Correlate with the CP's audit, which names the operator. |
| 5 | Information Disclosure | The key appears in a log or a stored context. | [No] | The key is not carried into the security context and is not logged. |
| 6 | Denial of Service | Repeated wrong keys load the gateway. | [Yes] | Residual. No rate limit on the key paths or the CP routes. Apply one at the ingress. |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | Names, base URLs, selections, project IDs and the size of every gateway answer. |
| 2 | Are rate limits in place where necessary? | [No] | None on the CP routes or the key paths. Left to the ingress. |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | Capture and apply are separate permissions. Apply is not scoped per gateway and shares `system:gateway:update` with editing a registration. A management key is all or nothing inside its paths. |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | Every API checks the permission. The MCP tools use the same services. |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | The CP links no runtime and each gateway has its own key. The default gateway combines source, issuer and runtime in the quickstart, and every gateway shares one token audience. |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [Yes] | The quickstart generates keys and passwords in setup. |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | The outbound client follows the OWASP SSRF guidance: scheme allow list, dial-time address check, no redirects. |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Partial] | This model comes from reading the code. A review by the security team is pending. |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | `gosec` runs in the backend lint gate. |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Partial] | `pnpm audit` and dependency review run in `pr-builder.yml`, and `dependency-validation.yml` checks dependencies. Go module scanning is not confirmed here. |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | The CP audits registry changes, apply, revert and capture. Gateways audit imports and value changes under `management-api-key`. Unattended deploys have no event of their own. Retention is the deployer's. |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [Partial] | The master and per resource history record what each apply changed. |
| 15 | Are data in transit and at rest encrypted? | [Partial] | HTTPS only to gateways. Keys and secret values are encrypted at rest. Versions, which can hold user attributes, are not. |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [Partial] | Management keys are encrypted with the configuration key, which a deployment may keep in a vault. |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | Diffs and masters return references. Store calls log the gateway ID and the error only. |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | The configuration version guides describe the flow. The deployment shape in the Appendix is not yet in the user documentation. |

### Business impact and resilience

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Left to the deployer. |

Resilience details to record:
- High availability: a gateway keeps authenticating when the CP or the default gateway is down. Both are needed only to author, capture and deploy, and, while the default gateway is the issuer, for operators to sign in. Several CP nodes share one lease row.
- Disaster recovery and backups: the CP database holds the registry, versions and masters. A lost CP database loses the keys, which are reissued by editing each gateway, and the masters, so the next apply to each gateway starts from an empty master.
- Health checks: each plane serves its own.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Partial] | See item 11 above. |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [No] | The Appendix is the draft. |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | Users in a version exist to populate another gateway. |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Partial] | Users enter a version only when selected, and credentials are references. Attributes are copied into the CP database, and a capture of every user can include end users of the default gateway. |
| 3 | Is personal data stored securely? | [Partial] | Versions are not encrypted at rest. |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | The deployer's. |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | `system:configuration_version:view` reads every version's documents. |
| 6 | Are data retention requirements considered? | [Yes] | `gateway.max_versions` prunes old versions. |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Partial] | A user deleted on the default gateway stays in earlier versions until they are pruned, and on other gateways until the next apply removes them. |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [No] | |

## Residual risks (open items)

Ranked by impact.

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Default gateway holds three roles | Source of every version, issuer for the CP in the quickstart, and a runtime that can serve end users. Its compromise reaches the CP and every gateway. | Open, by design in the quickstart. | Separate issuer DP for production, no end-user traffic on the default gateway, default gateway on a private network (Appendix). (tracking: untracked) |
| CP database controls the fleet | Write access alters versions pushed everywhere, and with the configuration key it yields every gateway's key. Versions are not signed. | Open. | Configuration key in a vault, CP database protected like the most sensitive gateway. Signed versions verified by gateways would remove the dependency. (tracking: untracked) |
| No separation of duties for production | Apply covers every gateway, the applier confirms removals, no approval step, and auto apply removes the human. Authoring on the default gateway reaches production through someone else's capture. | Open. | Separate people for capture and apply, a separate CP for production, auto apply off for production. Per-gateway apply permission and approvals not built. (tracking: untracked) |
| Agents drive the pipeline | Authored text can steer an agent holding deploy permission. Dry run and removal confirmation are advice, not checks. | Open. | Agents get their own identity and a token without `system:gateway:update`, and clients require approval for deploy tools. (tracking: untracked) |
| Token goes to any registered gateway | The Console sends the operator's token to every registered URL, and every gateway with the CP's audience accepts a CP-bound token. | Accepted decision. | Treat the registry as trusted input. A per-gateway audience needs a token exchange. (tracking: specification open question 13) |
| Revocation does not cross planes | The CP accepts a revoked token until it expires. | Open, not built. | Short token lifetimes. (tracking: [Discussion #6988](https://github.com/thunder-id/thunderid/discussions/6988), specification open question 1) |
| One key, all or nothing | A management key cannot be scoped or revoked without a restart, is root `system` on its paths, and on the default gateway also opens import. | Open. | Key only on the CP host, network reach to the key paths limited to the CP, rotation by edit and restart. (tracking: untracked) |
| Drift is not detected | Changes made on a gateway outside the CP are invisible to the master. | Open. | Keep the key only on the CP. A drift check against an export of the gateway. (tracking: untracked) |
| Attribution across planes | Gateways record the key, versions record the capturer, unattended deploys have no event. | Open. | Correlate the default gateway, CP and gateway audit logs. (tracking: untracked) |
| Versions hold user attributes | Selected users' attributes sit unencrypted in the CP database and stay in older versions after deletion. | Accepted for capture. | Select users by ID and only when needed. (tracking: untracked) |
| Read only gaps | `isReadOnly` is incomplete and the refusal for a deployed deployment wide resource has no test. | Open. | Add the field and AC8.2's test. (tracking: specification open question 4) |
| Plain import fallback | A gateway without the managed import leaves deployed resources editable. | Open. | Upgrade a DP before the CP. (tracking: specification open question 5) |
| No rate limit | No rate limit on the CP routes or the key paths. | Open. | Apply at the ingress. (tracking: untracked) |

## Appendix

**Recommended production shape.** Derived from the residual risks above:

- Run a separate issuer DP for operator sign-in that serves no end users and holds only operator accounts. The CP and every gateway trust it.
- Use the default gateway for authoring only: on a private network, with no end-user applications or sign-up flows.
- Restrict reach to every gateway's key paths (`/export`, `/import`, `/variables`, `/secrets`) to the CP's address at the ingress, and apply rate limits there.
- Keep the deployment's configuration key in a vault, apart from the CP database host.
- Give capture and apply to different people. Use a separate CP for production where test operators must not deploy to production. Keep auto apply off for production.
- Set each gateway's CORS to the Console's origin only.
- Give AI agents their own identity and a token without `system:gateway:update`, and require approval for deploy tools in the client.

**References:** [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700) (OAuth 2.0 security best current practice), the [OWASP SSRF prevention cheat sheet](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html), the [OWASP Top 10 for LLM applications](https://owasp.org/www-project-top-10-for-large-language-model-applications/) (prompt injection, excessive agency) and the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

**Related:** [spec.md](spec.md), [projects/spec.md](../projects/spec.md), [Discussion #4290](https://github.com/thunder-id/thunderid/discussions/4290), [#4281](https://github.com/thunder-id/thunderid/issues/4281).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-14 | Initial threat model for the Control Plane, the deploy pipeline and the gateways, against specification 0.13. |
| 0.2 | 2026-12-14 | Reorganized around the risks the redesign introduced: the default gateway as source, issuer and runtime; the CP database as the fleet's control point; no separation of duties for production; and AI agents operating the pipeline. Adds interactions 03 (authoring on the default gateway reaches every gateway) and 10 (AI agents through MCP), drift and unsigned versions, a ranked residual list and a recommended production shape. A threat whose mitigation is only partial is marked materializable, with what it still needs. |
