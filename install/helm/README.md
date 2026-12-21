# ThunderID Helm Chart

This repository contains the Helm chart for ThunderID, an open-source IAM stack designed for modern application development.

## Configuration Value Types

ThunderID's configuration system supports multiple value formats for **any parameter** in the configuration:

1. **Direct Values** - Static values specified directly in YAML:
   ```yaml
   server:
     hostname: "localhost"
     port: 8090
   ```

2. **Environment Variables** - Use Go template syntax `{{.VARIABLE_NAME}}` to reference environment variables:
   ```yaml
   database:
     config:
       password: "{{.DB_PASSWORD}}"
   server:
     publicUrl: "{{.PUBLIC_URL}}"
   ```

3. **File References** - Use `file://` protocol to load content from files:
   ```yaml
   crypto:
     encryption:
       key: "file://config/certs/crypto.key"
   ```
   Supports both quoted and unquoted paths:
   - `file://path/to/file` - Unquoted path (no spaces)
   - `file://"path/with spaces"` - Quoted path (with spaces allowed)
   - `file:///absolute/path` - Absolute paths
   - `file://relative/path` - Relative paths (resolved from the ThunderID installation directory)

## Prerequisites

### Infrastructure

- Running Kubernetes cluster ([minikube](https://kubernetes.io/docs/tasks/tools/#minikube) or an alternative cluster)
- **For Ingress-based deployment:** Kubernetes ingress controller ([NGINX Ingress](https://github.com/kubernetes/ingress-nginx) recommended)
- **For Gateway API deployment:** Gateway API implementation ([Envoy Gateway](https://gateway.envoyproxy.io/) recommended)

### Tools
| Tool          | Installation Guide | Version Check Command |
|---------------|--------------------|-----------------------|
| Git           | [Install Git](https://git-scm.com/book/en/v2/Getting-Started-Installing-Git) | `git --version` |
| Helm          | [Install Helm](https://helm.sh/docs/intro/install/) | `helm version` |
| Docker        | [Install Docker](https://docs.docker.com/engine/install/) | `docker --version` |
| `kubectl`     | [Install kubectl](https://kubernetes.io/docs/tasks/tools/#kubectl) | `kubectl version` |

## Quick Start Guide

Follow these steps to deploy ThunderID in your Kubernetes cluster:

### 1. Install the ThunderID Helm chart

```bash
# Pull and install from GitHub Container Registry
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid
```

If you wish to install another version, use the command below to specify the desired version.

```bash
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid --version <VERSION>
```

> To see which chart versions are available, you can:
> - Visit the [ThunderID Helm Chart Registry](https://github.com/thunder-id/thunderid/pkgs/container/helm-charts%2Fthunderid) on GitHub Container Registry.

If you want to customize the installation, create a `custom-values.yaml` file with your configurations and use:

```bash
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid -f custom-values.yaml
```

The command deploys ThunderID on the Kubernetes cluster with the default configuration. The [Parameters](#parameters) section lists the available parameters that can be configured during installation.

If you want to install ThunderID with SQLite databases, use the following command:

```bash
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid \
  --set configuration.database.config.type=sqlite \
  --set configuration.database.runtime_transient.type=sqlite \
  --set configuration.database.entity.type=sqlite \
  --set configuration.database.runtime_persistent.type=sqlite \
  --set deployment.securityContext.readOnlyRootFilesystem=false
```

**Note:** When using SQLite:
- **Persistence is automatically enabled** when any database is configured to use SQLite
- The setup job's init container will automatically copy SQLite databases from the image to a PVC
- Database files will persist across pod restarts
- **`deployment.securityContext.readOnlyRootFilesystem` must be `false`** (the chart defaults it to `true`), otherwise the setup job and server cannot write to the container filesystem

### 2. Get the External IP

After deploying ThunderID, you need to find its external IP address to access it outside the cluster. Run the following command to list the Ingress resources:

```bash
kubectl get ingress
```
**Output Fields:**

- **HOSTS** – hostname (e.g., `thunderid.local`)
- **ADDRESS** – External IP
- **PORTS** – Exposed ports (typically 80, 443)

After the installation is complete, you can access ThunderID via the Ingress hostname.

By default, ThunderID will be available at `http://thunderid.local`. You may need to add this hostname to your local hosts file or configure your DNS accordingly.

### Uninstalling the Chart

To uninstall/delete the `my-thunderid` deployment:

```bash
helm uninstall my-thunderid
```

This command removes all the Kubernetes components associated with the chart and deletes the release.

## Gateway API Setup (Alternative to Ingress)

ThunderID supports Kubernetes Gateway API as a modern alternative to Ingress. Enable it by setting `gateway.enabled=true` and `httproute.enabled=true` when installing the chart.

### Gateway API Prerequisites
- A TLS certificate stored as a Kubernetes Secret named `thunderid-tls` in your deployment `namespace`

### Create a TLS Certificate

Generate a self-signed certificate and create the Kubernetes Secret:

```bash
# Generate a self-signed certificate for your hostname (e.g., thunderid.local)
openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout tls.key -out tls.crt \
  -subj "/CN=thunderid.local" \
  -addext "subjectAltName = DNS:thunderid.local"

# Create the TLS secret (must be named 'thunderid-tls' in your deployment namespace)
kubectl create secret tls thunderid-tls \
  --cert=tls.crt \
  --key=tls.key \
  -n <your-namespace>
```


## Parameters

The following table lists the configurable parameters of the ThunderID chart and their default values.

### Global Parameters

| Name                      | Description                                     | Default                                                 |
| ------------------------- | ----------------------------------------------- | ------------------------------------------------------- |
| `nameOverride`            | String to partially override common.names.fullname | `""`                                                  |
| `fullnameOverride`        | String to fully override common.names.fullname  | `""`                                                    |

### Deployment Parameters

| Name                                    | Description                                                                             | Default                        |
| --------------------------------------- | --------------------------------------------------------------------------------------- | ------------------------------ |
| `deployment.replicaCount`               | Number of ThunderID replicas                                                              | `2`                            |
| `deployment.strategy.rollingUpdate.maxSurge` | Maximum number of pods that can be created over the desired number during an update | `1`                           |
| `deployment.strategy.rollingUpdate.maxUnavailable` | Maximum number of pods that can be unavailable during an update              | `0`                           |
| `deployment.image.registry`             | ThunderID image registry                                                                  | `ghcr.io/thunder-id`             |
| `deployment.image.repository`           | ThunderID image repository                                                                | `thunderid-gateway`                      |
| `deployment.image.tag`                  | ThunderID image tag                                                                       | `latest`                       |
| `deployment.image.digest`               | ThunderID image digest (use either tag or digest)                                         | `""`                           |
| `deployment.image.pullPolicy`           | ThunderID image pull policy                                                               | `Always`                       |
| `deployment.terminationGracePeriodSeconds` | Pod termination grace period in seconds                                              | `10`                           |
| `deployment.container.port`             | ThunderID container port                                                                  | `8090`                         |
| `deployment.startupProbe.initialDelaySeconds` | Startup probe initial delay seconds                                               | `1`                            |
| `deployment.startupProbe.periodSeconds` | Startup probe period seconds                                                            | `2`                            |
| `deployment.startupProbe.failureThreshold` | Startup probe failure threshold                                                      | `30`                           |
| `deployment.livenessProbe.periodSeconds` | `Liveness` probe period seconds                                                        | `10`                           |
| `deployment.readinessProbe.initialDelaySeconds` | Readiness probe initial delay seconds                                           | `1`                            |
| `deployment.readinessProbe.periodSeconds` | Readiness probe period seconds                                                        | `10`                           |
| `deployment.resources.limits.cpu`       | CPU resource limits                                                                     | `200m`                         |
| `deployment.resources.limits.memory`    | Memory resource limits                                                                  | `100Mi`                        |
| `deployment.resources.requests.cpu`     | CPU resource requests                                                                   | `100m`                         |
| `deployment.resources.requests.memory`  | Memory resource requests                                                                | `50Mi`                         |
| `deployment.securityContext.readOnlyRootFilesystem` | Enable read-only root filesystem (must be false for SQLite)                     | `true`                         |
| `deployment.securityContext.enableRunAsUser` | Enforce user ID via pod security context                                               | `true`                         |
| `deployment.securityContext.runAsUser`  | User ID to run the container                                                            | `10001`                        |
| `deployment.securityContext.enableRunAsGroup` | Enable setting group ID for the container process                                 | `true`                         |
| `deployment.securityContext.runAsGroup` | Group ID to run the container                                                           | `10001`                        |
| `deployment.securityContext.enableFsGroup` | Enable setting `fsGroup` for volume ownership                                        | `true`                         |
| `deployment.securityContext.fsGroup`    | Group ID for mounted volumes (fixes SQLite permission issues on cloud platforms)        | `10001`                        |
| `deployment.securityContext.seccompProfile.enabled` | Enable `seccomp` profile                                                    | `false`                        |
| `deployment.securityContext.seccompProfile.type` | `Seccomp` profile type                                                         | `RuntimeDefault`               |
| `deployment.env`                        | Additional environment variables with plain values                                     | `[]`                           |
| `deployment.secretEnv`                  | Additional environment variables sourced from Kubernetes Secrets                         | `[]`                           |

### HPA Parameters

| Name                              | Description                                                      | Default                       |
| --------------------------------- | ---------------------------------------------------------------- | ----------------------------- |
| `hpa.enabled`                     | Enable Horizontal Pod `Autoscaler`                               | `true`                        |
| `hpa.maxReplicas`                 | Maximum number of replicas                                       | `10`                          |
| `hpa.averageUtilizationCPU`       | Target CPU usage percentage                                      | `65`                          |
| `hpa.averageUtilizationMemory`    | Target Memory usage percentage                                   | `75`                          |

### Service Parameters

| Name                             | Description                                                       | Default                      |
| -------------------------------- | ----------------------------------------------------------------- | ---------------------------- |
| `service.port`                   | ThunderID service port                                              | `8090`                       |

### Service Account Parameters

| Name                         | Description                                                | Default                       |
| ---------------------------- | ---------------------------------------------------------- | ----------------------------- |
| `serviceAccount.create`      | Enable creation of ServiceAccount                          | `true`                        |
| `serviceAccount.name`        | Name of the service account to use                         | `thunderid-service-account`     |

### PDB Parameters

| Name                        | Description                                                 | Default                       |
| --------------------------- | ----------------------------------------------------------- | ----------------------------- |
| `pdb.minAvailable`          | Minimum number of pods that must be available               | `50%`                         |

### Ingress Parameters

| Name                                  | Description                                                     | Default                      |
| ------------------------------------- | --------------------------------------------------------------- | ---------------------------- |
| `ingress.enabled`                     | Enable Ingress resource                                         | `true`                       |
| `ingress.className`                   | Ingress controller class                                        | `nginx`                      |
| `ingress.hostname`                    | Default host for the ingress resource                           | `thunderid.local`              |
| `ingress.paths[0].path`               | Path for the ingress resource                                   | `/`                          |
| `ingress.paths[0].pathType`           | Path type for the ingress resource                              | `Prefix`                     |
| `ingress.tlsSecretsName`              | TLS secret name for HTTPS                                       | `thunderid-tls`                |
| `ingress.commonAnnotations`           | Common annotations for ingress                                  | See values.yaml              |
| `ingress.customAnnotations`           | Custom annotations for ingress                                  | `{}`                         |

### `HTTPRoute` Parameters

| Name                                  | Description                                                                  | Default                      |
| ------------------------------------- | ---------------------------------------------------------------------------- | ---------------------------- |
| `httproute.enabled`                   | Enable Gateway API `HTTPRoute` resource (alternative to Ingress)             | `false`                      |
| `httproute.annotations`               | Annotations for the `HTTPRoute` resource                                     | `{}`                         |
| `httproute.parentRefs`                | Gateway references this route attaches to (required when enabled)            | `[]`                         |
| `httproute.hostnames`                 | `Hostnames` this route responds to                                           | `[]`                         |

### Gateway Parameters

| Name                                  | Description                                                                  | Default                      |
| ------------------------------------- | ---------------------------------------------------------------------------- | ---------------------------- |
| `gateway.enabled`                     | Enable Gateway API Gateway resource (alternative to Ingress)                 | `false`                      |
| `gateway.name`                        | Override the name of the Gateway resource                                    | `""`                         |
| `gateway.className`                   | Gateway class name                                                           | `eg` (Envoy default name)    |
| `gateway.tls.enabled`                 | Enable TLS listener on the Gateway                                           | `true`                       |
| `gateway.tls.secretName`              | TLS secret name for HTTPS listener                                           | `thunderid-tls`                |
| `gateway.tls.mode`                    | TLS reference mode                                                           | `Terminate`                  |

### Database Password Management

ThunderID provides flexible password management for database connections with automatic Kubernetes Secret integration.

#### Security Warning

⚠️ **Storing passwords as plaintext in values.yaml is NOT recommended for production.** Use Kubernetes Secrets or `--set` flags to store sensitive credentials securely.

#### How Password Management Works

ThunderID uses intelligent password detection based on the `password` and `passwordRef` fields:

1. **If `passwordRef.key` is set** → Uses external Secret (production pattern)
2. **If `password` has a value but `passwordRef.key` is empty** → Auto-converts to Helm-managed Secret (development/test pattern)
3. **If both are empty** → No password (SQLite-only deployments)

The auto-created Secret is created as a Helm pre-install/pre-upgrade hook to ensure it exists before the main deployment and setup job run.

#### Pattern 1: Auto-Convert to Helm-Managed Secret (For Development/Testing)

Provide passwords directly in the `password` field. Helm automatically creates a Secret named `<release-name>-db-credentials`:

```yaml
configuration:
  database:
    config:
      postgres:
        password: "my-secret-password-1"  # Auto-converted to Secret!
    runtime_transient:
      postgres:
        password: "my-secret-password-2"
      redis:
        password: "my-runtime-redis-password"
    entity:
      postgres:
        password: "my-secret-password-3"
```

**Best Practice:** Use `--set` flags to avoid committing passwords:
```bash
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid \
  --set configuration.database.config.postgres.password=mypass1 \
  --set configuration.database.runtime_transient.postgres.password=mypass2 \
  --set configuration.database.runtime_transient.redis.password=myredispass \
  --set configuration.database.entity.postgres.password=mypass3 \
  --set configuration.database.runtime_persistent.postgres.password=mypass4
```

Helm automatically:
- Creates `<release-name>-db-credentials` Secret as a pre-install/pre-upgrade hook
- Injects environment variables (`DB_CONFIG_PASSWORD`, `DB_RUNTIME_TRANSIENT_PASSWORD`, `DB_RUNTIME_TRANSIENT_REDIS_PASSWORD`, `DB_ENTITY_PASSWORD`, `DB_RUNTIME_PERSISTENT_PASSWORD`) into pods
- Updates pods when passwords change (via checksum annotations)

#### Pattern 2: External Secret (For Production - Recommended)

Reference a pre-existing Kubernetes Secret (created manually or by external-secrets-operator):

**Step 1:** Create your Secret:
```bash
kubectl create secret generic my-db-secrets \
  --from-literal=config-password=secret1 \
  --from-literal=runtime-password=secret2 \
  --from-literal=user-password=secret3 \
  --from-literal=operation-password=secret4
```

**Step 2:** Configure Helm to reference the external Secret:
```yaml
configuration:
  database:
    config:
      postgres:
        passwordRef:
          name: "my-db-secrets"      # Your Secret name
          key: "config-password"      # Key within Secret
    runtime_transient:
      postgres:
        passwordRef:
          name: "my-db-secrets"
          key: "runtime-password"
      redis:
        passwordRef:
          name: "my-db-secrets"
          key: "runtime-transient-redis-password"
    entity:
      postgres:
        passwordRef:
          name: "my-db-secrets"
          key: "user-password"
    runtime_persistent:
      postgres:
        passwordRef:
          name: "my-db-secrets"
          key: "operation-password"
```

When `passwordRef.key` is set, the `password` field is ignored and Helm uses your external Secret.

**Important:** The checksum annotation used to trigger pod `rollouts` is only computed for auto-generated Secrets. When you use an external Secret via `passwordRef` (Pattern 2), changes to that Secret will **not** automatically restart pods. You must either manually restart the pods or use a tool to watch for Secret changes and trigger pod `rollouts`.

**Important:** When you *do not* use `passwordRef.key` (i.e., you rely on the auto-generated Secret), the Helm chart will
base64-encode the `password` value directly into a Kubernetes Secret. In this mode, values like `"{{.DB_PASSWORD}}"` or
`"file:///secrets/pass"` are stored as literal strings in the Secret and **are not** resolved as environment variables or
file references by Helm. Environment variable placeholders (`{{.VAR}}`) and `file://` references are only resolved
when ThunderID reads configuration directly via its application config loader (e.g., from a ConfigMap or file).
They are not resolved when the value is first converted into a Kubernetes Secret by this chart.

#### Redis TLS

To connect to a TLS-only Redis, create a Secret with the CA certificate (and a client pair for mutual TLS) and reference it from `tls.secretName`:

```bash
kubectl create secret generic redis-tls \
  --from-file=ca.crt=./ca.crt \
  --from-file=tls.crt=./client.crt \
  --from-file=tls.key=./client.key
```

```yaml
configuration:
  database:
    runtime_transient:
      type: "redis"
      redis:
        address: "redis.example.com:6380"
        tls:
          enabled: true
          secretName: "redis-tls"
          clientAuth: true   # only when Redis requires client certificates
```

`configuration.cache.redis.tls` takes the same fields. The Secret is mounted into both the server and the setup job. Omit `secretName` to trust the system CA pool.

#### Password Field Options
Password fields are available in `configuration.database.config.postgres`, `configuration.database.runtime_transient.postgres`, `configuration.database.runtime_transient.redis`, `configuration.database.entity.postgres`, and `configuration.database.runtime_persistent.postgres`:

| Field                  | Description                                                                                                                                    | Example                      |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------- |
| `password`             | Direct password value. When ThunderID reads config directly, this may also be an environment variable placeholder (`{{.VAR}}`) or file reference (`file://path`). When using the auto-generated Secret, the value is stored **as-is** in the Secret and such placeholders are **not** resolved. | `"mypassword"` or `"{{.DB_PASSWORD}}"` or `"file:///secrets/pass"` |
| `passwordRef.name`     | Kubernetes Secret name (optional, defaults to `<release-name>-db-credentials` for auto-convert)                                               | `"my-db-secrets"`            |
| `passwordRef.key`      | Secret key name. When set, `password` field is ignored and external Secret is used                                                            | `"config-password"`          |

### ThunderID Configuration Parameters

| Name                                              | Description                                                                                                                                             | Default                      |
|---------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------| ---------------------------- |
| `configuration.server.port`                       | ThunderID server port                                                                                                                                     | `8090`                       |
| `configuration.server.httpOnly`                   | Whether the server should run in HTTP-only mode                                                                                                         | `false`                      |
| `configuration.server.allowPrivateAddresses` | Let calls to destinations an administrator configures (identity providers, email and SMS providers, HTTP request steps and extensions, AuthZEN policy decision points, authorization details processors and back-channel logout URIs) reach a loopback, link-local or private address | `false` |
| `configuration.server.identifier`                 | Logical deployment identifier that scopes every stored record. Give each deployment sharing a database its own value. Empty keeps the server default.    | `""` (`default-deployment`)  |
| `configuration.server.productName`                | Product name the server presents to clients. Empty keeps the server default. | `""` (`ThunderID`) |
| `configuration.server.systemOuId`                 | The organization unit that resources in a project are placed in when they name none, and that applications and agents created without one go to. Don't change it once resources are placed in it. | `01900000-0000-7000-8000-000000000001` |
| `configuration.server.publicURL`                  | Public URL of the ThunderID server                                                                                                                        | `https://thunderid.local`      |
| `configuration.server.timeouts.readHeaderSeconds` | Seconds the server waits for a request's headers | `10` |
| `configuration.server.timeouts.writeSeconds`      | Seconds a request may take from the end of its headers until its response is written. A slow API has its own timeout instead, such as `configuration.import.timeoutSeconds` | `10` |
| `configuration.server.timeouts.idleSeconds`       | Seconds a kept-alive connection waits for its next request | `120` |
| `configuration.gateway.applyTimeoutSeconds`       | Seconds a request to apply a configuration version to a gateway, or to revert one, may take to answer, in place of `server.timeouts.writeSeconds`. Keep it above the gateway's `import.timeoutSeconds` | `300` |
| `configuration.gateway.unusedValueGraceSeconds`   | After each apply, a variable or secret the control plane named for a resource that nothing refers to any more is removed from the gateway's store once it was last set longer ago than this many seconds, by the gateway's clock. Below `1` it is raised to `1`; a negative number turns the removal off | `3600` |
| `configuration.gateway.unusedValueSweepIntervalSeconds` | Least seconds between two removals of unused values from the same gateway by one control plane node. `0` removes after every apply | `300` |
| `configuration.import.timeoutSeconds`             | Seconds an import request may take to answer, in place of `server.timeouts.writeSeconds`. A control plane applies a configuration version through this API, so raise it when large applies time out | `120` |
| `configuration.server.trustedProxies`             | Reverse proxies allowed to report the client IP recorded on SSO sessions and in the access log. Each entry has a `cidr` and an optional `header` (default `x-forwarded-for`). Keep the ranges narrow, since any caller inside one can report any client IP. | `[]`                         |
| `configuration.server.security.directAuthSecret`  | Secret that gates the Direct API endpoints (`/auth/**`, `/register/passkey/**`). Leave unset to let the setup job generate one per deployment onto the secrets PVC (referenced from `deployment.yaml` as `file://config/secrets/direct_auth_secret`); set an explicit value to override generation. When unset and `setup.enabled=false`, the Direct API stays blocked. See [Direct API Secret](#direct-api-secret). | `""` (generated) |
| `configuration.server.security.rest.audience`     | Audience (RFC 8707 resource indicator) required of tokens presented to the REST API gate. Set the `rest` block to enable the check, leaving `audience` empty to use `configuration.consoleClient.resourceIdentifier` (which itself defaults to `<server.publicUrl>/mcp`). Omit the block entirely to leave the audience unchecked — REST authorizes by scope. | `""` (block omitted)        |
| `configuration.server.security.mcp.audience`      | Overrides the MCP resource identifier: both the audience MCP tokens must carry and the RFC 9728 `resource` the server advertises. Omit the block to let the server derive it from `server.publicUrl`. The check is mandatory per the MCP specification and cannot be disabled. | `""` (derived)              |
| `configuration.gateClient.hostname`               | Gate client hostname                                                                                                                                    | `thunderid.local`              |
| `configuration.gateClient.port`                   | Gate client port                                                                                                                                        | `443`                       |
| `configuration.gateClient.scheme`                 | Gate client scheme                                                                                                                                      | `https`                      |
| `configuration.gateClient.path`                   | Gate client base path                                                                                                                                   | `/gate`                      |
| `configuration.brand.slogan`                      | Content for the Gate sign-in hero panel: a string (a single title), a map (a single item) or a list of items, each with `title` and optional `description` and `icon`. Empty keeps the built-in items. | `[]` |
| `configuration.consoleClient.path`                | Console client base path                                                                                                                                | `/console`                   |
| `configuration.consoleClient.clientId`            | Console client ID                                                                                                                                       | `CONSOLE`                    |
| `configuration.consoleClient.scopes`              | Console client scopes                                                                                                                                   | `['openid', 'profile', 'email', 'system']` |
| `configuration.consoleClient.resourceIdentifier`  | Resource indicator (audience) the console sends on token requests. Must match the identifier of the System resource server seeded by the bootstrap defaults. When empty, the parameter is omitted (requires a configured default resource server). | `https://localhost:8090/mcp` |
| `configuration.tls.minVersion`                    | Minimum TLS version                                                                                                                                     | `1.3`                        |
| `configuration.tls.certFile`                      | Server TLS certificate file path                                                                                                                        | `config/certs/server.cert` |
| `configuration.tls.keyFile`                       | Server TLS key file path                                                                                                                                | `config/certs/server.key`  |
| `configuration.crypto.encryption.key`             | Crypto encryption key. The setup job generates a unique per-deployment key at this path; supply your own 32-byte (64-character) hex value to manage it yourself.  | `file://config/certs/crypto.key` |
| `configuration.crypto.passwordHashing.algorithm`  | Password hashing algorithm                                            | `PBKDF2`                     |
| `configuration.crypto.passwordHashing.pbkdf2.salt_size` | PBKDF2 salt size                                                | `16`                         |
| `configuration.crypto.passwordHashing.pbkdf2.iterations` | PBKDF2 iterations                                              | `600000`                     |
| `configuration.crypto.passwordHashing.pbkdf2.key_size` | PBKDF2 key size                                                  | `32`                         |
| `configuration.crypto.passwordHashing.argon2id.salt_size` | Argon2id salt size                                            | `16`                         |
| `configuration.crypto.passwordHashing.argon2id.iterations` | Argon2id iterations                                          | `2`                          |
| `configuration.crypto.passwordHashing.argon2id.key_size` | Argon2id key size                                              | `32`                         |
| `configuration.crypto.passwordHashing.argon2id.memory` | Argon2id memory                                                  | `19456`                      |
| `configuration.crypto.passwordHashing.argon2id.parallelism` | Argon2id parallelism                                        | `1`                          |
| `configuration.crypto.passwordHashing.sha256.salt_size` | SHA256 salt size                                                | `16`                         |
| `configuration.crypto.keys[].id`                  | Signing key identifier                                                                                                                                  | `default-key`                |
| `configuration.crypto.keys[].certFile`            | Signing certificate file path                                                                                                                           | `config/certs/signing.cert` |
| `configuration.crypto.keys[].keyFile`             | Signing key file path                                                                                                                                   | `config/certs/signing.key`  |

> The default `configuration.crypto.keys` list includes two entries: `default-key` (RSA, used for JWT signing) and `ecdsa-key` (ECDSA at `config/certs/ecdsa-signing.{cert,key}`, used by the OpenID4VP/OpenID4VCI engines). The setup job generates both key pairs per deployment.
| `configuration.database.config.type`            | Config database type (postgres or sqlite)                                                                                                               | `postgres`                   |
| `configuration.database.config.sqlite.path`      | SQLite database path (for SQLite only)                                                                                                                  | `database/configdb.db` |
| `configuration.database.config.sqlite.options`   | SQLite options (for SQLite only)                                                                                                                        | `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` |
| `configuration.database.config.sqlite.max_open_conns` | Maximum number of open connections for SQLite                                                                                                      | `500`                        |
| `configuration.database.config.sqlite.max_idle_conns` | Maximum number of idle SQLite connections                                                                                                          | `100`                        |
| `configuration.database.config.sqlite.conn_max_lifetime` | Maximum SQLite connection lifetime in seconds                                                                                                    | `3600`                       |
| `configuration.database.config.postgres.name`            | Postgres database name (for postgres only)                                                                                                              | `configdb`                  |
| `configuration.database.config.postgres.hostname`        | Postgres hostname (for postgres only)                                                                                                                   | `localhost` |
| `configuration.database.config.postgres.port`            | Postgres port (for postgres only)                                                                                                                       | `5432`                       |
| `configuration.database.config.postgres.username`        | Postgres username (for postgres only)                                                                                                                   | `dbuser`                   |
| `configuration.database.config.postgres.password`        | Config Postgres password - supports plaintext. When `passwordRef.key` is set, this field is ignored and the external Secret is used instead.           | `dbpassword`    |
| `configuration.database.config.postgres.passwordRef.name` | Kubernetes Secret name for config Postgres password                                                                                                     | `""`    |
| `configuration.database.config.postgres.passwordRef.key`  | Kubernetes Secret key for config Postgres password                                                                                                      | `""`    |
| `configuration.database.config.postgres.sslmode`         | Postgres SSL mode (for postgres only)                                                                                                                   | `require`                    |
| `configuration.database.config.postgres.max_open_conns`  | Maximum number of open connections to the database                                                                                                      | `500`                        |
| `configuration.database.config.postgres.max_idle_conns`  | Maximum number of idle connections in the pool                                                                                                          | `100`                        |
| `configuration.database.config.postgres.conn_max_lifetime` | Maximum lifetime of a connection in seconds                                                                                                             | `3600`                       |
| `configuration.database.runtime_transient.type`             | Runtime-transient database type (`postgres`, `sqlite`, or `redis`)                                                                                               | `postgres`                   |
| `configuration.database.runtime_transient.sqlite.path`       | SQLite database path (for SQLite only)                                                                                                                  | `database/runtime_transient.db` |
| `configuration.database.runtime_transient.sqlite.options`    | SQLite options (for SQLite only)                                                                                                                        | `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` |
| `configuration.database.runtime_transient.sqlite.max_open_conns` | Maximum number of open connections for SQLite                                                                                                      | `500`                        |
| `configuration.database.runtime_transient.sqlite.max_idle_conns` | Maximum number of idle SQLite connections                                                                                                          | `100`                        |
| `configuration.database.runtime_transient.sqlite.conn_max_lifetime` | Maximum SQLite connection lifetime in seconds                                                                                                    | `3600`                       |
| `configuration.database.runtime_transient.postgres.name`             | Postgres database name (for postgres only)                                                                                                              | `runtime_transient`                  |
| `configuration.database.runtime_transient.postgres.hostname`         | Postgres hostname (for postgres only)                                                                                                                   | `localhost` |
| `configuration.database.runtime_transient.postgres.port`             | Postgres port (for postgres only)                                                                                                                       | `5432`                      |
| `configuration.database.runtime_transient.postgres.username`         | Postgres username (for postgres only)                                                                                                                   | `dbuser`                   |
| `configuration.database.runtime_transient.postgres.password`         | Runtime-transient Postgres password - supports plaintext. When `passwordRef.key` is set, this field is ignored and the external Secret is used instead.          | `dbpassword`     |
| `configuration.database.runtime_transient.postgres.passwordRef.name`  | Kubernetes Secret name for runtime-transient Postgres password                                                                                                    | `""`    |
| `configuration.database.runtime_transient.postgres.passwordRef.key`   | Kubernetes Secret key for runtime-transient Postgres password                                                                                                     | `""`    |
| `configuration.database.runtime_transient.postgres.sslmode`          | Postgres SSL mode (for postgres only)                                                                                                                   | `require`                    |
| `configuration.database.runtime_transient.postgres.max_open_conns`   | Maximum number of open connections to the database                                                                                                      | `500`                        |
| `configuration.database.runtime_transient.postgres.max_idle_conns`   | Maximum number of idle connections in the pool                                                                                                          | `100`                        |
| `configuration.database.runtime_transient.postgres.conn_max_lifetime` | Maximum lifetime of a connection in seconds                                                                                                             | `3600`                       |
| `configuration.database.runtime_transient.redis.address`     | Redis server address in `host:port` format (for Redis only)                                                                                             | `""`                         |
| `configuration.database.runtime_transient.redis.username`    | Redis username (for Redis only)                                                                                                                          | `""`                         |
| `configuration.database.runtime_transient.redis.password`    | Runtime-transient Redis password. When `passwordRef.key` is set, this field is ignored and the external Secret is used instead.                                  | `""`                         |
| `configuration.database.runtime_transient.redis.passwordRef.name` | Kubernetes Secret name for runtime-transient Redis password                                                                                                      | `""`                         |
| `configuration.database.runtime_transient.redis.passwordRef.key` | Kubernetes Secret key for runtime-transient Redis password                                                                                                      | `""`                         |
| `configuration.database.runtime_transient.redis.db`          | Redis logical database index (0–15) (for Redis only)                                                                                                   | `0`                          |
| `configuration.database.runtime_transient.redis.key_prefix`   | Prefix applied to all Redis keys written by ThunderID (for Redis only)                                                                                   | `""`                         |
| `configuration.database.runtime_transient.redis.tls.enabled` | Connect to Redis over TLS | `false` |
| `configuration.database.runtime_transient.redis.tls.secretName` | Existing Secret with `ca.crt` (and `tls.crt` / `tls.key` when `clientAuth` is true), mounted into the server and setup pods. Leave empty to trust the system CA pool | `""` |
| `configuration.database.runtime_transient.redis.tls.clientAuth` | Present `tls.crt` / `tls.key` from the Secret (mutual TLS) | `false` |
| `configuration.database.runtime_transient.redis.tls.serverName` | Expected Redis server name. Defaults to the host in `address` | `""` |
| `configuration.database.runtime_transient.redis.tls.insecureSkipVerify` | Skip server certificate verification (not for production) | `false` |
| `configuration.database.entity.type`                | Entity database type (postgres or sqlite)                                                                                                                 | `postgres`                   |
| `configuration.database.entity.sqlite.path`          | SQLite database path (for SQLite only)                                                                                                                  | `database/entitydb.db` |
| `configuration.database.entity.sqlite.options`       | SQLite options (for SQLite only)                                                                                                                        | `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` |
| `configuration.database.entity.sqlite.max_open_conns` | Maximum number of open connections for SQLite                                                                                                        | `500`                        |
| `configuration.database.entity.sqlite.max_idle_conns` | Maximum number of idle SQLite connections                                                                                                            | `100`                        |
| `configuration.database.entity.sqlite.conn_max_lifetime` | Maximum SQLite connection lifetime in seconds                                                                                                      | `3600`                       |
| `configuration.database.entity.postgres.name`                | Postgres database name (for postgres only)                                                                                                              | `entitydb`                     |
| `configuration.database.entity.postgres.hostname`            | Postgres hostname (for postgres only)                                                                                                                   | `localhost` |
| `configuration.database.entity.postgres.port`                | Postgres port (for postgres only)                                                                                                                       | `5432`                       |
| `configuration.database.entity.postgres.username`            | Postgres username (for postgres only)                                                                                                                   | `dbuser`                   |
| `configuration.database.entity.postgres.password`            | Entity Postgres password - supports plaintext. When `passwordRef.key` is set, this field is ignored and the external Secret is used instead.              | `dbpassword`        |
| `configuration.database.entity.postgres.passwordRef.name`     | Kubernetes Secret name for entity Postgres password                                                                                                       | `""`    |
| `configuration.database.entity.postgres.passwordRef.key`      | Kubernetes Secret key for entity Postgres password                                                                                                        | `""`    |
| `configuration.database.entity.postgres.sslmode`             | Postgres SSL mode (for postgres only)                                                                                                                   | `require`                    |
| `configuration.database.entity.postgres.max_open_conns`      | Maximum number of open connections to the database                                                                                                      | `500`                        |
| `configuration.database.entity.postgres.max_idle_conns`      | Maximum number of idle connections in the pool                                                                                                          | `100`                        |
| `configuration.database.entity.postgres.conn_max_lifetime`   | Maximum lifetime of a connection in seconds                                                                                                             | `3600`                       |
| `configuration.database.runtime_persistent.type`           | Runtime-persistent database type (postgres or sqlite). Stores SSO sessions, revoked tokens, and consent records.                                                 | `postgres`                   |
| `configuration.database.runtime_persistent.sqlite.path`     | SQLite database path (for SQLite only)                                                                                                                  | `database/runtime_persistent.db` |
| `configuration.database.runtime_persistent.sqlite.options`  | SQLite options (for SQLite only)                                                                                                                        | `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` |
| `configuration.database.runtime_persistent.sqlite.max_open_conns` | Maximum number of open connections for SQLite                                                                                                     | `500`                        |
| `configuration.database.runtime_persistent.sqlite.max_idle_conns` | Maximum number of idle SQLite connections                                                                                                         | `100`                        |
| `configuration.database.runtime_persistent.sqlite.conn_max_lifetime` | Maximum SQLite connection lifetime in seconds                                                                                                  | `3600`                       |
| `configuration.database.runtime_persistent.postgres.name`           | Postgres database name (for postgres only)                                                                                                              | `runtime_persistent`                |
| `configuration.database.runtime_persistent.postgres.hostname`       | Postgres hostname (for postgres only)                                                                                                                   | `localhost` |
| `configuration.database.runtime_persistent.postgres.port`           | Postgres port (for postgres only)                                                                                                                       | `5432`                       |
| `configuration.database.runtime_persistent.postgres.username`       | Postgres username (for postgres only)                                                                                                                   | `dbuser`                   |
| `configuration.database.runtime_persistent.postgres.password`       | Runtime-persistent Postgres password - supports plaintext. When `passwordRef.key` is set, this field is ignored and the external Secret is used instead.         | `dbpassword`        |
| `configuration.database.runtime_persistent.postgres.passwordRef.name` | Kubernetes Secret name for runtime-persistent Postgres password                                                                                                | `""`    |
| `configuration.database.runtime_persistent.postgres.passwordRef.key`  | Kubernetes Secret key for runtime-persistent Postgres password                                                                                                 | `""`    |
| `configuration.database.runtime_persistent.postgres.sslmode`        | Postgres SSL mode (for postgres only)                                                                                                                   | `require`                    |
| `configuration.database.runtime_persistent.postgres.max_open_conns` | Maximum number of open connections to the database                                                                                                      | `500`                        |
| `configuration.database.runtime_persistent.postgres.max_idle_conns` | Maximum number of idle connections in the pool                                                                                                          | `100`                        |
| `configuration.database.runtime_persistent.postgres.conn_max_lifetime` | Maximum lifetime of a connection in seconds                                                                                                          | `3600`                       |
| `configuration.cache.disabled`                    | Disable cache                                                                                                                                           | `true`                       |
| `configuration.cache.type`                        | Cache type                                                                                                                                              | `inmemory`                   |
| `configuration.cache.size`                        | Cache size                                                                                                                                              | `1000`                       |
| `configuration.cache.ttl`                         | Cache TTL in seconds                                                                                                                                    | `3600`                       |
| `configuration.cache.evictionPolicy`              | Cache eviction policy                                                                                                                                   | `LRU`                        |
| `configuration.cache.cleanupInterval`             | Cache cleanup interval in seconds                                                                                                                       | `300`                        |
| `configuration.cache.redis.address`               | Redis server address (host:port). Required when type is `redis`                                                                                         |                              |
| `configuration.cache.redis.username`              | Redis authentication username                                                                                                                           | `""`                        |
| `configuration.cache.redis.password`              | Redis authentication password. For production, avoid plaintext in values.yaml and use Kubernetes Secrets (or pass via `--set`) instead.                | `""`                        |
| `configuration.cache.redis.passwordRef.name`      | Kubernetes Secret name for Redis password. Leave empty to use auto-created `<release-name>-db-credentials` Secret when password field is set          | `""`                        |
| `configuration.cache.redis.passwordRef.key`       | Kubernetes Secret key for Redis password. When set, overrides `password` field and uses external Secret                                                | `""`                        |
| `configuration.cache.redis.db`                    | Redis database number                                                                                                                                   | `0`                          |
| `configuration.cache.redis.keyPrefix`             | Prefix for all Redis cache keys                                                                                                                         | `thunderid`                  |
| `configuration.cache.redis.tls.enabled` | Connect to Redis over TLS | `false` |
| `configuration.cache.redis.tls.secretName` | Existing Secret with `ca.crt` (and `tls.crt` / `tls.key` when `clientAuth` is true), mounted into the server and setup pods. Leave empty to trust the system CA pool | `""` |
| `configuration.cache.redis.tls.clientAuth` | Present `tls.crt` / `tls.key` from the Secret (mutual TLS) | `false` |
| `configuration.cache.redis.tls.serverName` | Expected Redis server name. Defaults to the host in `address` | `""` |
| `configuration.cache.redis.tls.insecureSkipVerify` | Skip server certificate verification (not for production) | `false` |
| `configuration.jwt.issuer`                        | JWT issuer (derived from server.publicUrl if not set)                                                                                                   | derived                      |
| `configuration.jwt.validityPeriod`                | JWT validity period in seconds                                                                                                                          | `3600`                       |
| `configuration.jwt.audience`                      | Default audience for auth assertions                                                                                                                    | `application`                |
| `configuration.jwt.preferredKeyId`                | Preferred key ID for signing JWTs (must match a key in configuration.crypto.keys)                                                                       | `default-key`                |
| `configuration.oauth.refreshToken.renewOnGrant`   | Renew refresh token on grant                                                                                                                            | `true`                       |
| `configuration.oauth.refreshToken.revokePreviousOnRenew` | Revoke the consumed refresh token on rotation (single-use); effective only when `renewOnGrant` is `true`                                          | `true`                       |
| `configuration.oauth.refreshToken.validityPeriod` | Refresh token validity period in seconds                                                                                                                | `86400`                      |
| `configuration.oauth.authorizationCode.validityPeriod` | Authorization code validity period in seconds                                                                                                      | `600`                        |
| `configuration.oauth.authorizationRequest.validityPeriod` | How long the authorization request context stays valid while the user completes the login flow, in seconds                                       | `3600`                       |
| `configuration.oauth.logout.backchannel.enabled` | Send OIDC Back-Channel Logout notifications to applications that registered a back-channel logout URI | `true` |
| `configuration.oauth.clientAssertion.maxLifetime` | Maximum lifetime of a `private_key_jwt` client assertion in seconds | `300` |
| `configuration.oauth.clientAssertion.maxIatAge` | Maximum age of a `private_key_jwt` client assertion's `iat` claim in seconds | `60` |
| `configuration.oauth.cimd.enabled` | Advertise Client ID Metadata Document support (`client_id_metadata_document_supported`) in the authorization server metadata. Turn it off when MCP clients should register through Dynamic Client Registration instead | `true` |
| `configuration.oauth.idJag.issuance.enabled` | Allow issuing Identity Assertion JWT Authorization Grants (ID-JAG) through token exchange. When `false`, ID-JAG requests fail with `invalid_target` whatever the application or agent setting. Also needs the token exchange grant in `configuration.oauth.allowedGrantTypes` | `true` |
| `configuration.oauth.idJag.acceptance.enabled` | Allow accepting ID-JAGs from trusted issuers through the JWT bearer grant. When `false`, the grant is not served and discovery omits it and the ID-JAG grant profile. Also needs the JWT bearer grant in `configuration.oauth.allowedGrantTypes` | `true` |
| `configuration.oauth.authorizationDetails.processorTimeout` | Timeout of one call to an authorization details type's processor, in seconds, at most 30 | `5` |
| `configuration.oauth.authorizationDetails.typeMetadataEnabled` | Serve the authorization details type metadata endpoint and advertise it in the authorization server metadata | `true` |
| `configuration.oauth.revocation.criteria.maxEntriesPerChange` | Maximum revocation entries one role, group or scope change may record; a larger change is refused | `10000` |
| `configuration.oauth.sendServerErrorsToClient`    | Report an authentication flow failure that maps to the OAuth `server_error` code to the client | `false`                      |
| `configuration.oauth.protectedResources` | Resource identifiers of the protected resources that use this server, advertised as `protected_resources` in the authorization server metadata (RFC 9728). Each must be an https URL without a fragment. Empty omits the field | `[]` |
| `configuration.flow.maxVersionHistory`            | Maximum flow version history to retain                                                                                                                  | `3`                          |
| `configuration.flow.autoInferRegistration`        | Enable auto-infer registration flow                                                                                                                     | `true`                       |
| `configuration.session.tracking.enabled` | Record a session for a login through a flow without a Session node. When `false`, such a login records none, so it can't be listed or ended and its tokens carry no `sid`. A flow with a Session node still records its SSO session | `true` |
| `configuration.session.activityRefreshIntervalSeconds` | Shortest time, in seconds, between two writes of an SSO session's activity. The idle timeout in the `session` server-config section must be longer | `60` |
| `configuration.session.maxIdleTimeoutSeconds` | Longest idle timeout, in seconds, the `session` server-config section may set (30 days) | `2592000` |
| `configuration.session.maxAbsoluteTimeoutSeconds` | Longest absolute timeout, in seconds, the `session` server-config section may set (365 days) | `31536000` |
| `configuration.directApi.enabled`                 | Register the Direct API authentication endpoints (`/auth/**`, `/register/passkey/**`). When `false`, they return `404` and the Console hides them. AuthZEN access endpoints are not affected. | `true` |
| `configuration.passkey.allowedOrigins`            | Passkey allowed origins                                                                                                                                 | `[]`                         |
| `configuration.totp.issuer` | Name authenticator apps show for the entry, at most 100 characters. Empty uses the product name | `""` |
| `configuration.totp.enrollment.validityPeriodSeconds` | Seconds a user has to scan the QR code and enter the first code, up to `3600` | `300` |
| `configuration.totp.enrollment.maxAttempts` | Wrong first codes accepted before a new QR code is shown, up to `20` | `5` |
| `configuration.accountAccess.<category>.lockGranularity` | Account access (automatic lock) policy for `<category>` `user` or `agent`. `authentication_method` locks only the sign-in method that failed; `account` locks every method. A key removed from `values.yaml` keeps the product default | `authentication_method` |
| `configuration.accountAccess.<category>.recordLastLogin` | Record when the identity last signed in                                                                                                       | `false`                      |
| `configuration.accountAccess.<category>.lastLoginResolutionSeconds` | Skip the last sign-in write while the recorded time is newer than this; `0` writes every time                                      | `3600`                       |
| `configuration.accountAccess.<category>.default.enabled` | Enable automatic locking                                                                                                                       | `true`                       |
| `configuration.accountAccess.<category>.default.threshold` | Failed attempts that form a lock                                                                                                             | `5`                          |
| `configuration.accountAccess.<category>.default.failureWindowSeconds` | A failure more than this long after the previous one restarts the count                                                           | `3600` (user), `900` (agent) |
| `configuration.accountAccess.<category>.default.lockDurationsSeconds` | Durations of consecutive locks; the last one repeats                                                                              | `[300, 900, 1800, 3600]` (user), `[60, 300, 900]` (agent) |
| `configuration.accountAccess.<category>.default.lockDecaySeconds` | Time after a lock ends before the escalation resets                                                                                   | `86400` (user), `3600` (agent) |
| `configuration.accountAccess.<category>.default.maxConsecutiveFailures` | Counted failures since the last clear that form a lock that does not expire; `0` sets no limit                                   | `50`                         |
| `configuration.accountAccess.user.notifications.onLock.email.enabled` | Email the account holder when a lock forms                                                                                         | `true`                       |
| `configuration.identityGovernanceProvider.type`   | `disabled` turns off the identity governance checks of the flow engine and OAuth, and the suspend, unsuspend and unlock flows; a recovery flow still completes. With `disabled`, also set `configuration.accountAccess.<category>.default.enabled` to `false` for `user` and `agent`; otherwise locks still form and cannot be released early. Keep `recordLastLogin` off too, since only the Direct API authentication endpoints record the last sign-in then. Empty keeps the default provider | `""`                         |
| `configuration.log.level`                         | Log level (`debug`, `info`, `warn`, `error`)                                                                                                             | `info`                       |
| `configuration.log.output.console.enabled`        | Write logs to stdout. This is the default and expected setup on Kubernetes: a log collector reads them from the pod.                                      | `true`                       |
| `configuration.log.output.file.enabled`           | Optional file output. The container root filesystem is read-only by default, so point `path` at a writable mount before enabling this. Commented out in `values.yaml`. | unset (`false`)   |
| `configuration.log.output.file.path`              | Log directory, relative to the server home unless absolute                                                                                               | unset (`logs`)               |
| `configuration.log.output.file.fileName`          | Log file name                                                                                                                                            | unset (`thunderid.log`)      |
| `configuration.log.output.file.format`            | Log line format (`text` or `json`). Applies to every output, including the console, so set it alone to emit JSON to stdout without enabling file output.  | unset (`text`)               |
| `configuration.log.output.file.rotation`          | Rotation and retention settings (`size.enabled`, `size.maxSizeMb`, `time.enabled`, `time.intervalDays`, `maxBackups`, `maxAgeDays`, `compress`)          | unset, see `values.yaml`     |
| `configuration.log.access.excludePaths`           | Optional. Extra path prefixes served without an access log line. The Gate and Console prefixes are always excluded.                                       | unset (`[]`)                 |
| `configuration.audit.enabled`                     | Write audit events to stdout, one JSON line each that starts with `"log_type":"AUDIT"`. `false` drops them. Commented out in `values.yaml`.             | unset (`true`)               |
| `configuration.userSelfService.maxAuthenticationAgeSeconds` | Seconds after sign-in within which a user can make a self-service change that proves no current credential: setting a credential they do not hold yet, changing an email or mobile attribute, or setting a personal agent's credentials. `0` turns the check off. Commented out in `values.yaml`. | unset (`180`) |
| `configuration.stores.<resource>`                 | Storage mode per resource type: `mutable`, `declarative`, or `composite`. Keys: `user`, `group`, `role`, `theme`, `layout`, `translation`, `agent`, `user_type`, `organization_unit`, `identity_provider`, `application`, `server_config`, `resource`, `authorization_detail_type`, `http_connection`, `notification_template`. Unset inherits `declarativeResources.enabled`. | `{}` |
| `configuration.flow.store`                        | Storage mode for flows (`mutable`, `declarative`, `composite`)                                                                                           | `""`                         |
| `configuration.openid4vp.store`                   | Storage mode for presentation definitions (`mutable`, `declarative`, `composite`)                                                                        | `""`                         |
| `configuration.openid4vci.preAuthorizedCode.codeTtlSeconds` | Lifetime, in seconds, of a pre-authorized code and of its credential offer | `300` |
| `configuration.openid4vci.preAuthorizedCode.anonymousClientId` | Client ID of the wallet application that redeems pre-authorized codes sent without a `client_id`. Empty requires a `client_id`. | `""` |
| `configuration.openid4vci.preAuthorizedCode.txCodeMaxAttempts` | Wrong transaction codes after which a pre-authorized code is withdrawn | `3` |
| `configuration.openid4vci.preAuthorizedCode.txCodeRequired` | Give every pre-authorized offer a transaction code (PIN), even when the issuer backend asks for none. A credential configuration can override it. | `true` |
| `configuration.openid4vci.preAuthorizedCode.txCodeLength` | Length of a transaction code the issuer backend does not size, 4 to 12. `0` uses 6. | `6` |
| `configuration.openid4vci.store`                  | Storage mode for credential configurations (`mutable`, `declarative`, `composite`)                                                                       | `""`                         |
| `configuration.notification.template.maxSubjectLength`   | Maximum email template subject length, in characters. Unset uses the server default.                                                              | unset (`1000`)               |
| `configuration.notification.template.maxEmailBodyLength` | Maximum email template body length, in characters. Unset uses the server default.                                                                 | unset (`50000`)              |
| `configuration.notification.template.maxSmsBodyLength`   | Maximum SMS template body length, in characters. Unset uses the server default.                                                                   | unset (`4096`)               |

> CORS allowed origins are configured through the server-config `cors` section — by creating the declarative resource `config/resources/server_configs/cors.yaml` (with `server_config.store: composite` set so it loads at boot) or at runtime with `PUT /server-config/cors` — not through Helm values.

### Persistence Parameters

Persistence is **automatically enabled** when using SQLite as the database type for any database (config, runtime, or user). It creates a PersistentVolumeClaim to store SQLite database files.

| Name                                   | Description                                                     | Default                      |
| -------------------------------------- | --------------------------------------------------------------- | ---------------------------- |
| `persistence.enabled`                  | Enable persistence for SQLite databases (auto-enabled for SQLite) | `false`                    |
| `persistence.storageClass`             | Storage class name (use "-" for no storage class)               | `""`                         |
| `persistence.accessMode`               | PVC access mode                                                 | `ReadWriteOnce`              |
| `persistence.size`                     | PVC storage size                                                | `1Gi`                        |
| `persistence.annotations`              | Additional annotations for PVC                                  | `{}`                         |

**Note:** 
- When any database is configured to use SQLite, a PersistentVolumeClaim (PVC) is **always created** to store the database files, regardless of the `persistence.enabled` or `setup.enabled` settings.
- The PVC is mounted by the setup job's init container (if `setup.enabled` is true) to initialize the database, and by the main ThunderID deployment for ongoing operation.
- You can customize the storage size and storage class for the PVC using the `persistence.size` and `persistence.storageClass` values.

#### Setup-generated Storage (Certificates and Secrets)

When `setup.enabled=true`, the setup job generates per-deployment material onto two dedicated PVCs that the ThunderID deployment then reads: `certs` (TLS, JWT/ECDSA signing, and AES encryption keys) and `secrets` (the generated Direct Auth Secret). Both are created before the setup job runs and persist across pod restarts. Treat the `certs` PVC as durable, losing it invalidates all issued tokens and previously encrypted data.

| Name                                   | Description                                                     | Default                      |
| -------------------------------------- | --------------------------------------------------------------- | ---------------------------- |
| `certs.persistence.storageClass`       | Storage class for the certificates PVC (use "-" for none)       | `""`                         |
| `certs.persistence.accessMode`         | Certificates PVC access mode                                    | `ReadWriteOnce`              |
| `certs.persistence.size`               | Certificates PVC storage size                                   | `16Mi`                       |
| `certs.persistence.annotations`        | Additional annotations for the certificates PVC                 | `{}`                         |
| `secrets.persistence.storageClass`     | Storage class for the secrets PVC (use "-" for none)            | `""`                         |
| `secrets.persistence.accessMode`       | Secrets PVC access mode                                         | `ReadWriteOnce`              |
| `secrets.persistence.size`             | Secrets PVC storage size                                        | `16Mi`                       |
| `secrets.persistence.annotations`      | Additional annotations for the secrets PVC                      | `{}`                         |

**Note:** With `deployment.replicaCount > 1` and replicas potentially scheduled onto different nodes, set `accessMode` to `ReadWriteMany` (requires a supporting storage class) on these PVCs so every replica can read the material, or supply your own key material / Direct Auth Secret and set `setup.enabled=false`.

### Declarative Resources Parameters

Declarative resources can be mounted into ThunderID's `config/resources` directory from either a ConfigMap or Secret.

| Name                                   | Description                                                     | Default                      |
| -------------------------------------- | --------------------------------------------------------------- | ---------------------------- |
| `declarativeResources.enabled`         | Enable declarative resources mount                              | `false`                      |
| `declarativeResources.mountPath`       | Mount path inside container                                     | `/opt/thunderid/config/resources` |
| `declarativeResources.readOnly`        | Mount declarative resources as read-only                        | `true`                       |
| `declarativeResources.configMap.name`  | Existing ConfigMap name containing declarative resources        | `""`                        |
| `declarativeResources.configMap.items` | ConfigMap items to mount (string or `{key,path}`; empty = all keys) | `[]`                    |
| `declarativeResources.secret.name`     | Existing Secret name containing declarative resources           | `""`                        |
| `declarativeResources.secret.items`    | Secret items to mount (string or `{key,path}`; empty = all keys) | `[]`                      |

**Validation rules:**
- When `declarativeResources.enabled=true`, set exactly one source: `declarativeResources.configMap.name` or `declarativeResources.secret.name`.
- Setting both sources at once fails template rendering.

When `declarativeResources.enabled` is set to `true`, the generated ThunderID `deployment.yaml` also sets:

```yaml
declarative_resources:
  enabled: true
```

Example using a ConfigMap:

```yaml
declarativeResources:
  enabled: true
  mountPath: /opt/thunderid/config/resources
  configMap:
    name: thunderid-declarative-resources
    items:
      - organizations/default/organization.yaml
      - connections/google.yaml
```

### Declarative Resources Mounting Guide

When declarative resources are enabled, the chart mounts the same volume into both:
- ThunderID deployment container
- Setup job container

This ensures resources are available during initialization and at runtime.

#### How directory mapping works

Each entry in `declarativeResources.configMap.items` (or `declarativeResources.secret.items`) supports two formats:

- String format: uses the same value for both `key` and `path`
  - Example: `applications/application1.yaml`
- Object format: explicit `key -> path` mapping
  - Example: `{ key: app1, path: applications/application1.yaml }`

Use object format when you need to mount a source key to a different directory/file path under `declarativeResources.mountPath`.

When `items` are provided, the chart mounts declarative resources file-by-file using `subPath`. This preserves existing files already present in ThunderID's `config/resources` directory.

Resulting file path example:
- With `path: applications/application1.yaml`, file is mounted at `/opt/thunderid/config/resources/applications/application1.yaml`

#### End-to-end example with ConfigMap

Create a ConfigMap where keys represent the target directory structure:

```bash
kubectl create configmap thunderid-declarative-resources \
  --from-file=applications/application1.yaml=./declarative-resources/applications/application1.yaml \
  --from-file=organizations/default/organization.yaml=./declarative-resources/organizations/default/organization.yaml \
  --from-file=connections/google.yaml=./declarative-resources/connections/google.yaml
```

Configure Helm values:

```yaml
declarativeResources:
  enabled: true
  mountPath: /opt/thunderid/config/resources
  readOnly: true
  configMap:
    name: thunderid-declarative-resources
    items:
      - key: applications/application1.yaml
        path: applications/application1.yaml
      - key: organizations/default/organization.yaml
        path: organizations/default/organization.yaml
      - key: connections/google.yaml
        path: connections/google.yaml

# Example with explicit key/path remapping
declarativeResources:
  enabled: true
  configMap:
    name: thunderid-declarative-resources
    items:
      - key: app1
        path: applications/application1.yaml
      - key: idp-google
        path: connections/google.yaml
```

Install or upgrade:

```bash
helm upgrade --install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid -f custom-values.yaml
```

#### Example with Secret Source

Use this when resource files contain sensitive values.

```yaml
declarativeResources:
  enabled: true
  secret:
    name: thunderid-declarative-resources-secret
    items:
      - key: app1
        path: applications/application1.yaml
      - key: idp-google
        path: connections/google.yaml
```

#### Mount All Keys From Source

If `items` is empty, all keys from the ConfigMap/Secret are mounted:

```yaml
declarativeResources:
  enabled: true
  configMap:
    name: thunderid-declarative-resources
    items: []
```

  Note: With empty `items`, Kubernetes mounts the source at the directory level. This can hide existing files in `config/resources` during pod runtime. To preserve bundled files and add only selected declarative resources, configure explicit `items`.

#### Runtime Configuration Sync

Setting `declarativeResources.enabled: true` also updates generated ThunderID config:

```yaml
declarative_resources:
  enabled: true
```

#### Verify Mounted Files and Config

```bash
# Check mounted files inside ThunderID pod
kubectl exec -it deploy/my-thunderid -- ls -R /opt/thunderid/config/resources

# Confirm declarative_resources.enabled in generated deployment config
kubectl exec -it deploy/my-thunderid -- grep -n "declarative_resources\|enabled" /opt/thunderid/conf/deployment.yaml
```

#### Common configuration errors

- Error: `Invalid declarativeResources configuration: set only one source, declarativeResources.configMap.name or declarativeResources.secret.name.`
  - Cause: Both `configMap.name` and `secret.name` are set.
  - Fix: Keep only one source.

- Error: `Invalid declarativeResources configuration: set declarativeResources.configMap.name or declarativeResources.secret.name when declarativeResources.enabled=true.`
  - Cause: Declarative resources enabled without a source.
  - Fix: Set either `declarativeResources.configMap.name` or `declarativeResources.secret.name`.

### Setup Job Parameters

The setup job runs `setup.sh` as a one-time Helm pre-install hook to initialize ThunderID: it generates per-deployment key material (TLS, JWT/ECDSA signing, and AES keys) and the [Direct API Secret](#direct-api-secret) onto their PVCs, then bootstraps the default resources (admin user, organization, etc.).

| Name                                   | Description                                                     | Default                      |
| -------------------------------------- | --------------------------------------------------------------- | ---------------------------- |
| `setup.enabled`                        | Enable setup job (runs on install via Helm hook)                | `true`                       |
| `setup.backoffLimit`                   | Number of retries if setup fails                                | `3`                          |
| `setup.preserveJob`                    | Preserve job after completion (false = delete on success)       | `false`                      |
| `setup.ttlSecondsAfterFinished`        | Time to keep failed jobs (only if preserveJob=false)            | `86400` (24 hours)           |
| `setup.debug`                          | Enable debug mode for setup                                     | `false`                      |
| `setup.args`                           | Additional command-line arguments for setup.sh                  | `[]`                         |
| `setup.env`                            | Additional environment variables for setup job                  | `[]`                         |
| `setup.secretEnv`                      | Secret-backed setup environment variables                        | `[]`                         |
| `setup.resources.requests.cpu`         | CPU request for setup job                                       | `100m`                       |
| `setup.resources.requests.memory`      | Memory request for setup job                                    | `50Mi`                       |
| `setup.resources.limits.cpu`           | CPU limit for setup job                                         | `200m`                       |
| `setup.resources.limits.memory`        | Memory limit for setup job                                      | `100Mi`                      |
| `setup.admin.username`                 | Username for the admin user. Ignored when `usernameRef` is set                | `admin`    |
| `setup.admin.usernameRef.name`         | Existing Secret holding the username. Set together with `usernameRef.key`; takes precedence over inline username | `""` |
| `setup.admin.usernameRef.key`          | Key in the Secret holding the username. Set together with `usernameRef.name`  | `""`         |
| `setup.admin.password`                 | Inline password for the admin user. Leave empty to generate one. Ignored when `passwordRef` is set | `""` |
| `setup.admin.passwordRef.name`         | Existing Secret holding the password. Set together with `passwordRef.key`; takes precedence over inline password and generation | `""` |
| `setup.admin.passwordRef.key`          | Key in the Secret holding the password. Set together with `passwordRef.name`  | `""`         |
| `setup.extraVolumeMounts`              | Additional volume mounts for setup job                          | `[]`                         |
| `setup.extraVolumes`                   | Additional volumes for setup job                                | `[]`                         |

### Admin Credentials

The setup job seeds an admin user during first install (only when `setup.enabled=true`). No default password is shipped. The password is resolved in the following order of precedence:

1. **`passwordRef`** — sourced from an existing Kubernetes Secret.
2. **`password`** — the inline value in `values.yaml`.
3. **generated** — a random password is generated and stored in the `<release>-admin-credentials` Secret.

The username is resolved independently: **`usernameRef`** (existing Secret) if set, otherwise the inline **`username`** (default `admin`).

#### Pattern 1: Generated password (default)

Leave `setup.admin.password` and `setup.admin.passwordRef` unset. A random password is generated during install and stored in a Kubernetes Secret. Retrieve it with:

```bash
kubectl get secret --namespace <namespace> <release>-thunderid-admin-credentials \
  -o jsonpath="{.data.admin-password}" | base64 -d; echo
```

The Secret name follows the chart's fullname (`nameOverride`/`fullnameOverride` change it), so use the exact command printed in the post-install notes.

#### Pattern 2: Inline value (Development / Quick-start)

```yaml
setup:
  admin:
    username: "myAdmin"
    password: "MyP@ssw0rd!"
```

Or via `--set` to avoid committing the password:

```bash
helm install my-thunderid oci://ghcr.io/thunder-id/helm-charts/thunderid \
  --set setup.admin.username=myAdmin \
  --set setup.admin.password='MyP@ssw0rd!'
```

#### Pattern 3: Existing Kubernetes Secret (Production — Recommended)

**Step 1:** Create a Secret holding the credentials. Read the values from files (each written without a trailing newline) so they do not appear in your shell history or process arguments:

```bash
kubectl create secret generic thunderid-admin-credentials \
  --from-file=username=./admin-username \
  --from-file=password=./admin-password
```

**Step 2:** Reference it in your values. Point both refs at the same Secret name with different keys (or at different Secrets):

```yaml
setup:
  admin:
    usernameRef:              # optional; falls back to setup.admin.username
      name: "thunderid-admin-credentials"
      key: "username"
    passwordRef:
      name: "thunderid-admin-credentials"
      key: "password"
```

When `passwordRef` is set it takes precedence over the inline password and over generation; likewise `usernameRef` over the inline username. Credentials are injected directly from the Secret via `secretKeyRef`, so no plaintext appears in the rendered Job manifest.

**Validation:** The chart fails at render time if either ref has only one of `name`/`key` set. Provide both or neither.

Environment variable item structure for plain value environment variables in `deployment.env` and `setup.env`:

- `name`: Environment variable name in the container.
- `value`: Plain value from Helm values.

Example:

```yaml
deployment:
  env:
    - name: EXTERNAL_API_BASE_URL
      value: https://api.example.com
```

The log level is configured via `deployment.yaml` (`log.level`).

Environment variable item structure for secret-backed environment variables in `deployment.secretEnv` and `setup.secretEnv`:

- `name`: Environment variable name in the container.
- `secretName`: Kubernetes Secret resource name.
- `secretKey`: Key in the Secret data map.
- `optional`: Optional `boolean` passed to `secretKeyRef.optional`.

**Job Retention Behavior:**
- When `preserveJob=false` (default): Successful jobs are deleted immediately. Failed jobs are kept for `ttlSecondsAfterFinished` (24 hours) to allow debugging.
- When `preserveJob=true`: Job is kept indefinitely regardless of success/failure status. Use this for troubleshooting or audit purposes.

### Direct API Secret

The Direct API endpoints (`/auth/**`, `/register/passkey/**`) are gated by a server-level secret. They are **secure by default**: while no secret is configured they are blocked with `401`, and once configured every request must send the value in the `Direct-Auth-Secret` header.

The secret is stored in a file rather than inline in `deployment.yaml`, so generation keeps working even though `deployment.yaml` is mounted as a read-only ConfigMap. `deployment.yaml` references it as `direct_auth_secret: "file://config/secrets/direct_auth_secret"`, and the setup job writes the value to that path on the shared secrets PVC.

Behavior depends on your values:

- **`setup.enabled=true`, `configuration.server.security.directAuthSecret` unset (default):** the setup job generates a random secret onto the secrets PVC, so the Direct API works out of the box. The generated value is printed once in the setup completion summary — capture it there.
- **`configuration.server.security.directAuthSecret` set:** the inline value is used as-is and generation is skipped. Prefer supplying it via a Kubernetes Secret / `--set` rather than committing it to `values.yaml`.
- **`setup.enabled=false` and no inline value:** no secret is configured and the Direct API stays blocked.

### Bootstrap Resource Parameters

Custom bootstrap resources extend ThunderID's setup process. Files are mounted into the bootstrap directory (`/opt/thunderid/bootstrap/`) and applied by the in-process bootstrap (`thunderid bootstrap`) through the import service. Each file is a YAML/JSON **resource definition** (the same format as the shipped defaults) — not a shell script.

#### Understanding Default Bootstrap Resources

ThunderID ships its default resource definitions in `/opt/thunderid/bootstrap/01-default-resources.yaml` (organization unit, user/agent types, admin user, system resource server, Administrators group/role, the Console application, flows, themes, and translations). Each document is typed via a `# resource_type: <type>` comment (or inferred from its keys).

#### Configuration Parameters

| Name                        | Description                                                                       | Default |
| --------------------------- | --------------------------------------------------------------------------------- | ------- |
| `bootstrap.scripts`         | Inline resource definitions (key: filename, value: content)                       | `{}`    |
| `bootstrap.configMap.name`  | Name of external ConfigMap containing resource definition files                   | `""`    |
| `bootstrap.configMap.files` | List of filenames to mount from ConfigMap (empty = mount entire ConfigMap)        | `[]`    |

#### Three Bootstrap Patterns

**Pattern 1: Add Inline Resource Definitions** (Preserves Defaults)

Use `bootstrap.scripts` to define resource files directly in values.yaml. They are mounted alongside the shipped defaults.

```yaml
bootstrap:
  scripts:
    70-custom-users.yaml: |
      # resource_type: user
      type: person
      ouHandle: default
      attributes:
        username: alice
        email: alice@example.com
        name: Alice Johnson
      credentials:
        password: alice123
```

- ✅ Preserves ThunderID's shipped default resources
- ✅ Uses the same definition format as the defaults
- ✅ No additional configuration needed

---

**Pattern 2: Add External ConfigMap Files** (Preserves Defaults)

Use `bootstrap.configMap` with a `files` list to mount specific resource files from an external ConfigMap.

Create your ConfigMap:
```bash
kubectl create configmap my-bootstrap \
  --from-file=70-users.yaml=./70-users.yaml \
  --from-file=80-apps.yaml=./80-apps.yaml
```

Configure Helm values:
```yaml
bootstrap:
  configMap:
    name: "my-bootstrap"
    files:
      - 70-users.yaml
      - 80-apps.yaml
```

- ✅ Preserves ThunderID's shipped default resources
- ✅ Resource files managed separately from the Helm chart

---

**Pattern 3: Replace the Default Resource Bundle with a ConfigMap** (Complete Replacement)

⚠️ **WARNING**: This entirely replaces ThunderID's shipped default resource bundle. Use only if you need complete control.

Use `bootstrap.configMap` **without** specifying `files` to mount the entire ConfigMap over `bootstrap/`.

Create your complete ConfigMap:
```bash
kubectl create configmap complete-bootstrap \
  --from-file=00-org-unit.yaml=./00-org-unit.yaml \
  --from-file=10-user-types.yaml=./10-user-types.yaml \
  --from-file=30-admin-user.yaml=./30-admin-user.yaml
```

Configure Helm values:
```yaml
bootstrap:
  configMap:
    name: "complete-bootstrap"
    # No files list = mounts entire ConfigMap (replaces all defaults)
```

- ⚠️ **Replaces ALL shipped default resource definitions**
- ⚠️ You MUST provide a complete resource set (admin user, organization unit, user types, etc.) or the system will be missing core resources
- ✅ Complete control over the bootstrapped resources

### Custom Configuration

The ThunderID configuration file (deployment.yaml) can be customized by overriding the default values in the values.yaml file.
Or you can directly update the values in conf/deployment.yaml before deploying the Helm chart.

### Database Configuration

ThunderID supports both sqlite and postgres databases. By default, postgres is configured.

Make sure to create the necessary databases and users in your Postgres instance before deploying ThunderID. The values.yaml should be overridden with the required database configurations for the DB created.

Note: Use sqlite only if you are running a single pod.
