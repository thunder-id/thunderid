# ThunderID OpenChoreo ResourceType

This manifest (`resourcetype.yaml`) registers a `ClusterResourceType` that
runs ThunderID, an open-source IAM stack, as an OpenChoreo-managed platform
Resource. It runs on the **SQLite databases bundled in the image** by
default (zero prerequisites, development only) or an **externally hosted
PostgreSQL database** (e.g. AWS RDS) for production.

Provisioning is **fully declarative**: all ThunderID resources
(organization units, user types, applications, flows, themes, users) come
from a single resources YAML supplied at Resource creation time. Nothing is
bootstrapped or seeded into the database. Sensitive values live in the
platform secret store and are materialized onto the data plane by External
Secrets Operator. They never touch the control plane.

## How It Works

```
resourcetype.yaml (this manifest)
  └── ClusterResourceType "thunderid"      ← installed once per cluster

Resource "thunderid" (created by you)
  ├── parameters.secretStore               ← store path of the environment values
  ├── parameters.declarativeResources      ← resources YAML (required, carries everything)
  ├── parameters.env                       ← template variables for the resources YAML
  └── OpenChoreo cuts a ResourceRelease automatically

ResourceReleaseBinding (created by you, one per environment)
  └── pins a ResourceRelease → OpenChoreo renders into the data-plane namespace:
        ├── env ExternalSecret             ← materializes the environment values
        ├── resources ConfigMap            ← the declarative resources YAML
        ├── thunderid-config ConfigMap     ← deployment.yaml (DB fields as {{.VAR}} placeholders)
        ├── gate-config ConfigMap          ← Gate frontend config.js
        ├── console-config ConfigMap       ← Console frontend config.js
        │                                    (all three overridable via configOverrides)
        ├── Deployment                     ← server started with --resources
        ├── Service                        ← ClusterIP on the server port
        └── HTTPRoute                      ← when endpointVisibility: external
```

No setup Job, PVC, or bootstrap step is rendered: the server starts with
`--resources /opt/thunderid/config/resources.yaml` and loads every resource
from the file. The database only holds runtime data (sessions, tokens) and
resources for services explicitly opted into `mutable`/`composite` stores.

## Prerequisites

1. A Kubernetes cluster with OpenChoreo installed (control plane + data plane).
2. Only with `runtime.dbType: postgres` or `postgres-redis` — an accessible
   PostgreSQL server (e.g. AWS RDS) with **four databases** created (three
   with `postgres-redis`, which needs no `runtime_transient` database) and the
   ThunderID schema loaded:

   ```bash
   # against each database, run the matching script:
   backend/dbscripts/configdb/postgres.sql     # → configdb
   backend/dbscripts/runtime_transient/postgres.sql    # → runtime_transient
   backend/dbscripts/entitydb/postgres.sql       # → entitydb
   backend/dbscripts/runtime_persistent/postgres.sql  # → runtime_persistent
   ```

   The default `dbType: sqlite` needs no database at all: it uses the
   files bundled in the image. Storage is pod-local and ephemeral — runtime
   data (sessions, tokens, database-backed stores) is lost on pod restart
   and `replicas` must stay at 1 — so it suits development and evaluation
   only.

3. The environment values pushed to the platform secret store — see
   [Secret Store Contract](#secret-store-contract).

## Install

Apply the manifest once per cluster, as a platform admin. It registers the
cluster-scoped `ClusterResourceType` (shared across all projects):

```bash
kubectl apply -f install/openchoreo/thunderid-oc-resourcetype/resourcetype.yaml
```

## Secret Store Contract

Push the environment values to the platform secret store (the External
Secrets Operator `ClusterSecretStore` configured for the data plane, e.g.
the OpenBao instance installed with OpenChoreo) as properties of **one
remote secret per environment**:

The image ships **no** key material, so generate the AES crypto key and the
two signing pairs first (self-signed is fine, the keys sign tokens rather than
terminate TLS). This mirrors what `setup.sh` generates for a local install:

```bash
# AES encryption key (64 hex characters)
openssl rand -hex 32 > crypto.key

# RSA signing pair
openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout signing.key -out signing.cert \
  -subj "/O=ThunderID/OU=ThunderID/CN=localhost" \
  -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"

# ECDSA signing pair
openssl ecparam -name prime256v1 -genkey -noout -param_enc named_curve -out ecdsa-signing.key
openssl req -new -x509 -nodes -days 3650 -key ecdsa-signing.key -out ecdsa-signing.cert \
  -subj "/O=ThunderID/OU=ThunderID/CN=localhost" \
  -addext "subjectAltName=DNS:localhost,IP:127.0.0.1,URI:<SERVER_PUBLIC_URL>"
```

Replace `<SERVER_PUBLIC_URL>` with the server's public URL, port included. Credentials
the server issues carry it as their issuer, and a credential issuer connection trusts
them only when the ECDSA certificate names it as a URI SAN.

Then push everything, including those files, as properties of **one remote
secret per environment** (`@file` reads a property value from a file):

```bash
bao kv put secret/thunderid/dev \
  crypto.key=@crypto.key \
  ADMIN_PASSWORD=<PASSWORD> \
  signing.cert=@signing.cert signing.key=@signing.key \
  ecdsa-signing.cert=@ecdsa-signing.cert ecdsa-signing.key=@ecdsa-signing.key \
  DB_CONFIG_HOSTNAME=<DB_HOST> DB_CONFIG_PORT=5432 DB_CONFIG_NAME=configdb \
  DB_CONFIG_USERNAME=<DB_USER> DB_CONFIG_PASSWORD=<DB_PASSWORD> DB_CONFIG_SSLMODE=require \
  ... # same six for DB_RUNTIME_TRANSIENT_*, DB_ENTITY_*, DB_RUNTIME_PERSISTENT_*
```

The ResourceType renders an `ExternalSecret` that extracts every property at
`secretStore.key` into the `-env` Secret. Scalar values (`ADMIN_PASSWORD`,
`DB_*`) are injected as environment variables via `envFrom`; the `crypto.key`,
certificate, and signing-key properties are mounted as files under
`config/certs/` instead (their dotted names are not valid environment
variable names, so `envFrom` skips them, which is expected). ThunderID fails
fast at startup when a referenced property is missing. The `DB_*` properties
are only needed with `runtime.dbType: postgres` or `postgres-redis`
(`DB_RUNTIME_TRANSIENT_*` is not used with `postgres-redis`):

| Property | Description |
|----------|-------------|
| `crypto.key` | 32-byte hex AES key (`openssl rand -hex 32`), mounted over `config/certs/` |
| `ADMIN_PASSWORD` | Admin user password, resolving the `{{.ADMIN_PASSWORD}}` placeholder in the declarative resources file |
| `signing.cert` / `signing.key` | RSA JWT signing pair, mounted over `config/certs/` |
| `ecdsa-signing.cert` / `ecdsa-signing.key` | ECDSA JWT signing pair, mounted over `config/certs/` |
| `server.cert` / `server.key` | HTTPS serving pair, required with `runtime.tls.enabled` |
| `ca.crt` | Root CA, required with `runtime.tls.verifyBackend` |
| `DB_CONFIG_HOSTNAME` / `_PORT` / `_NAME` / `_USERNAME` / `_PASSWORD` / `_SSLMODE` | Config database connection (postgres only) |
| `DB_RUNTIME_TRANSIENT_*` (same six) | Runtime-transient database connection (postgres only, not used with `postgres-redis`) |
| `DB_ENTITY_*` (same six) | Entity database connection (postgres only) |
| `DB_RUNTIME_PERSISTENT_*` (same six) | Runtime-persistent database connection (postgres only) |
| `REDIS_ADDRESS` / `REDIS_USERNAME` / `REDIS_PASSWORD` | Runtime-transient Redis connection (`postgres-redis` only) |
| `redis-ca.crt` | CA certificate for the Redis server, mounted over `config/certs/` (`postgres-redis` with `runtime.redis.tls.enabled` and `caCert`) |
| `redis-client.cert` / `redis-client.key` | Redis client pair, mounted over `config/certs/` (`postgres-redis` with `runtime.redis.tls.clientAuth`) |

The rendered `deployment.yaml` keeps the scalar fields as `{{.VAR}}`
placeholders; ThunderID resolves them from the environment at startup. The
values only transit between the store and the data plane and never appear in
any control-plane object, the same guarantee OpenChoreo's `SecretReference`
mechanism gives Component secrets. To keep the certificate files in a
separate store entry (different rotation or access), set
`runtime.certs.storeKey`. See
[TLS and Custom Hostnames](#tls-and-custom-hostnames).

## Create a ThunderID Instance

See [samples/resource.yaml](samples/resource.yaml) for the full manifests.

```yaml
apiVersion: openchoreo.dev/v1alpha1
kind: Resource
metadata:
  name: thunderid
  namespace: default
spec:
  owner:
    projectName: default
  type:
    kind: ClusterResourceType
    name: thunderid
  parameters:
    secretStore:
      name: default          # ClusterSecretStore
      key: thunderid/dev     # remote path holding the environment values
    env:
      - name: CONSOLE_CLIENT_ID
        value: CONSOLE
      - name: CONSOLE_REDIRECT_URIS_0
        value: "<SERVER_PUBLIC_URL>/console"
    declarativeResources: |
      # ... full resources YAML (see Declarative Resources below)
```

Applying the Resource cuts a `ResourceRelease` automatically. Deployment
happens when a `ResourceReleaseBinding` pins that release to an environment:

```bash
kubectl get resourcerelease -n default
kubectl patch resourcereleasebinding thunderid-development -n default \
  --type=merge -p '{"spec":{"resourceRelease":"<RELEASE_NAME>"}}'
```

Promotion to another environment = another binding (plus that environment's
Secret) pinned to the same release.

## Declarative Resources

`parameters.declarativeResources` (**required**) carries a single multi-doc
YAML file — the same format `./start.sh resources.yaml` accepts. It is
mounted at `/opt/thunderid/config/resources.yaml` and passed to the server
via the `--resources` flag at startup. It is the sole provisioning
mechanism: the file must carry everything the deployment needs
(organization units, user types, applications, flows, themes, and users).

The practical workflow is to export from an existing ThunderID installation
(`/export` API) and paste the result. Things to know:

- Documents use `# resource_type: <type>` headers and camelCase attributes,
  matching the REST API.
- Exports strip credentials — add a `credentials:` block back to each user
  that must be able to log in. Use a template placeholder resolved from the
  secret store values so the password never appears in the Resource spec
  (values are hashed at load time):

  ```yaml
  # resource_type: user
  id: 01900000-0000-7000-8000-000000000030
  type: person
  attributes:
    username: "admin"
    # ...
  credentials:
    password: "{{.ADMIN_PASSWORD}}"
  ```

- Template placeholders (`{{.CONSOLE_CLIENT_ID}}`, `{{- range
  .CONSOLE_REDIRECT_URIS}}`) resolve from environment variables supplied
  via `parameters.env`. Array placeholders are built from **indexed**
  variables: `CONSOLE_REDIRECT_URIS_0`, `_1`, ...
- With `runtime.declarativeResourcesEnabled: true` (the default), every
  service is file-backed and **read-only at runtime** (`isReadOnly: true`
  in the API). Use `runtime.stores.*` overrides for services that need
  runtime writes — e.g. `user: composite` / `group: composite` keeps the
  file-defined admin while sign-up and Console user management write to
  the database.
- The database must contain **no rows for the file's resource IDs** (fresh
  schema): loaders reject ID collisions between the file and the database.
- Invalid resource definitions fail server startup — loudly visible in the
  pod logs.
- Like all parameters, the file is frozen into the `ResourceRelease`
  snapshot — changing it cuts a new release, and pods pick it up the next
  time they restart.

## Configuration File Overrides

The three configuration files rendered by this ResourceType —
`deployment.yaml` (server configuration), the Gate `config.js`, and the
Console `config.js` — are generated from the `runtime.*` parameters and
environment configurations by default. Each can be replaced wholesale via
`configOverrides` when the built-in template does not cover a setting you
need:

```yaml
  parameters:
    configOverrides:
      consoleConfigJs: |
        window.__THUNDERID_RUNTIME_CONFIG__ = {
          brand: { product_name: "Acme Identity", ... },
          ...
        };
```

Semantics to be aware of:

- An override replaces the built-in file **entirely** and is used verbatim —
  no CEL interpolation, so environment configurations such as `serverPublicUrl`
  are not substituted into it.
- In `deploymentYaml`, ThunderID's `{{.VAR}}` environment variable
  placeholders still resolve
  at startup (from the secret store values and `parameters.env`), which is
  the way to keep per-environment values inside an override. The `config.js`
  files have no runtime substitution and are fully static.
- With `deploymentYaml` overridden, the `runtime.*` knobs no longer shape
  the server configuration — but the Deployment and Service still use
  `runtime.port` for the container and service ports, so keep it in sync
  with the override's `server.port`.
- Overrides are parameters, frozen per release: the same content applies to
  every environment the release is promoted to.

## TLS and Custom Hostnames

`runtime.tls.enabled: true` switches ThunderID from plain HTTP to HTTPS:
`http_only` flips to `false` in the rendered `deployment.yaml`, and a
kgateway `BackendConfigPolicy` is rendered so the gateway originates TLS to
the backend. It also requires the HTTPS serving pair (`server.cert` /
`server.key`) to be present at the resolved certificate key. Set
`runtime.tls.verifyBackend: true` to have the gateway verify the backend
certificate against the root CA published as the `ca.crt` property there.
Left off, verification is skipped (encrypted but unverified), the workable
mode for a self-signed serving certificate.

Certificate files (the always-required JWT signing pairs, plus
`server.cert` / `server.key` when TLS is enabled) are read from
`secretStore.key` by default, alongside the environment values, and mounted
over `/opt/thunderid/config/certs/`. See the
[Secret Store Contract](#secret-store-contract) for how to generate and
push them. To keep them in a **separate** store entry (different rotation
or access), set `runtime.certs.storeKey`; the files are then materialized
from that entry into a dedicated `-certs` Secret instead:

```bash
bao kv put secret/thunderid/dev-certs \
  signing.cert=@signing.cert signing.key=@signing.key \
  ecdsa-signing.cert=@ecdsa-signing.cert ecdsa-signing.key=@ecdsa-signing.key \
  server.cert=@server.cert server.key=@server.key ca.crt=@ca.crt
```

```yaml
  parameters:
    runtime:
      tls:
        enabled: true
        verifyBackend: true    # gateway verifies against the ca.crt property
      certs:
        storeKey: thunderid/dev-certs
```

`runtime.certs.extraFiles` projects any further properties from the
resolved key by name over `config/certs/`.

> **RBAC prerequisite:** the data-plane `cluster-agent` ClusterRole must
> allow `gateway.kgateway.dev/backendconfigpolicies`. OpenChoreo data-plane
> installations older than the fix in `openchoreo-data-plane`'s
> cluster-agent ClusterRole need the rule added manually.

To serve the Console (admin UI) on its own hostname — e.g. login on
`auth.example.com`, Console on `admin.example.com` — set the
`consoleHostname` and `consolePublicUrl` environment configurations on the binding.
A second `HTTPRoute` is rendered for that hostname and the Console's
`config.js` points at `consolePublicUrl`.

## Parameters

| Field | Description | Default |
|-------|-------------|---------|
| `secretStore.name` | External Secrets Operator store to resolve against | `default` |
| `secretStore.kind` | Store scope — `ClusterSecretStore` (cluster-scoped) or `SecretStore` (namespaced, in the data-plane namespace) | `ClusterSecretStore` |
| `secretStore.key` | Remote path whose properties become the container environment (**required**) | — |
| `image` | ThunderID container image | `ghcr.io/thunder-id/thunderid-gateway:latest` |
| `declarativeResources` | Multi-doc declarative resources YAML, loaded at startup via `--resources` (**required**) | — |
| `configOverrides.deploymentYaml` | Full-content override for the rendered `deployment.yaml`; empty uses the built-in default driven by `runtime.*`/environment configurations. Used verbatim (no CEL interpolation); `{{.VAR}}` environment variable placeholders still resolve at startup | `""` |
| `configOverrides.gateConfigJs` | Full-content override for the Gate `config.js` | `""` |
| `configOverrides.consoleConfigJs` | Full-content override for the Console `config.js` | `""` |
| `env` | Extra env vars (`{name, value}` list) resolving template placeholders in the resources YAML | `[]` |
| `runtime.declarativeResourcesEnabled` | Global declarative mode — services without an explicit `stores.*` override are file-backed | `true` |
| `runtime.directApiEnabled` | Register the Direct API authentication endpoints (`/auth/**`, `/register/passkey/**`). When `false`, they return `404` and the Console hides them | `true` |
| `runtime.stores.<service>` | Store mode override per service — `mutable`, `declarative`, or `composite`. Services: `user`, `userType`, `organizationUnit`, `identityProvider`, `application`, `group`, `role`, `theme`, `layout`, `translation`, `flow`, `resourceServer`, `serverConfig` | `""` (inherit) |
| `runtime.tls.enabled` | `false` → plain HTTP; `true` → ThunderID serves HTTPS and a `BackendConfigPolicy` makes the gateway originate TLS to the backend | `false` |
| `runtime.tls.minVersion` | Minimum TLS version (`1.2` / `1.3`) | `1.3` |
| `runtime.tls.verifyBackend` | Verify the backend certificate at the gateway against the `ca.crt` property at `runtime.certs.storeKey` (publish `ca.crt` there when enabling this); off skips verification (encrypted, unverified) | `false` |
| `runtime.certs.storeKey` | Optional separate store entry for the certificate/key files. Empty (default): read them from `secretStore.key` alongside the environment values. Set: materialize them from this entry into a dedicated `-certs` Secret. Either way the JWT signing pairs are always mounted over `config/certs/`, plus the serving pair when `tls.enabled` | `""` (use `secretStore.key`) |
| `runtime.certs.extraFiles` | Additional properties to project over `config/certs/` beyond the always-mounted signing (and, with TLS, serving) pairs | `[]` |
| `runtime.dbType` | Database engine — `sqlite` (bundled files, ephemeral pod-local storage, development only), `postgres` (externally hosted, production), or `postgres-redis` (as `postgres`, with the runtime-transient store served from an external Redis) | `sqlite` |
| `runtime.redis.tls.enabled` | Connect to Redis over TLS (`postgres-redis` only) | `false` |
| `runtime.redis.tls.caCert` | Trust the `redis-ca.crt` property from the certificate key. `false` uses the system CA pool | `true` |
| `runtime.redis.tls.clientAuth` | Present the `redis-client.cert` / `redis-client.key` properties (mutual TLS) | `false` |
| `runtime.redis.tls.serverName` | Expected Redis server name. Defaults to the host in `REDIS_ADDRESS` | `""` |
| `runtime.redis.tls.insecureSkipVerify` | Skip Redis server certificate verification (not for production) | `false` |
| `runtime.imagePullPolicy` | `Always` / `IfNotPresent` / `Never` | `Always` |
| `runtime.port` | Port the ThunderID server listens on | `8090` |
| `runtime.gate.clientBase` | Gate frontend base path | `/gate` |
| `runtime.gate.slogan` | Content for the Gate sign-in hero panel, as a JSON value in a string: a JSON string such as `"\"Sign in to Acme\""` (a single title), a `{"title", "description", "icon"}` object, or an array of them. `[]` keeps the built-in items. Icon files must already be in the Gate assets of the image | `[]` |
| `runtime.console.clientBase` | Console frontend base path | `/console` |
| `runtime.console.clientId` | Console OAuth client ID | `CONSOLE` |
| `runtime.console.scopes` | Console OAuth scopes (JSON array string). The default covers the management scopes the Console requests | `["openid", "profile", "email", "group", "ou", "system"]` |
| `runtime.jwt.validityPeriod` | JWT validity in seconds | `3600` |
| `runtime.oauth.refreshTokenValidityPeriod` | Refresh token validity in seconds | `86400` |
| `runtime.cache.size` | Maximum in-memory cache entries | `10000` |
| `runtime.cache.ttl` | Cache entry TTL in seconds | `3600` |

## Environment Configurations

Set these per environment via the `resourceTypeEnvironmentConfigs` field of the binding.

| Field | Description | Default |
|-------|-------------|---------|
| `replicas` | Pod replicas | `1` |
| `endpointVisibility` | `external` (creates `HTTPRoute`) or `internal` (ClusterIP only) | `external` |
| `serverPublicUrl` | ThunderID's externally reachable URL | `""` |
| `gateClientHostname` | Gate client hostname | `""` |
| `gateClientPort` | Gate client port | `19080` |
| `consoleHostname` | Extra public hostname serving the Console (admin UI split, e.g. `admin.example.com`); renders a second `HTTPRoute`. Empty keeps the single-hostname topology | `""` |
| `consolePublicUrl` | Server URL the Console frontend calls — set together with `consoleHostname`. Empty falls back to `serverPublicUrl` | `""` |
| `gateClientScheme` | `http` or `https` | `http` |
| `resourceRequestsCpu` / `resourceRequestsMemory` | Container resource requests | `100m` / `128Mi` |
| `resourceLimitsCpu` / `resourceLimitsMemory` | Container resource limits | `500m` / `512Mi` |

The external hostname follows the gateway pattern
`<environment>-<resourceName>-<controlPlaneNamespace>.<gateway-domain>`, e.g.
`development-thunderid-default.openchoreoapis.localhost` — use it to derive
`serverPublicUrl` and `gateClientHostname`.

## Outputs

Other Workloads can consume these via `dependencies.resources[].envBindings`:

| Output | Value |
|--------|-------|
| `host` | In-cluster service DNS name |
| `port` | Server port |

## Debugging

```bash
# Release / binding status
kubectl get resource,resourcerelease,resourcereleasebinding -n <control-plane-ns>
kubectl get resourcereleasebinding <name> -n <control-plane-ns> \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'

# Rendered objects and pods
kubectl get all,cm -n <data-plane-ns>

# Rendered ThunderID configuration
kubectl get cm <name>-config -n <data-plane-ns> -o jsonpath='{.data.deployment\.yaml}'

# Health through the gateway
curl http://<environment>-<resourceName>-<ns>.<gateway-domain>:<port>/health/readiness
```

## Security Considerations

- Database credentials and the crypto key stay in the secret store and on
  the data plane; only the store *path* appears in the Resource spec.
- Use `sslmode: verify-full` for production database connections.
- Keep user passwords out of the declarative resources file: use
  `{{.ADMIN_PASSWORD}}`-style placeholders resolved from the secret store
  values, so credentials never appear in the Resource spec or any
  control-plane object.
- Pin a specific image tag instead of `latest` in production.
