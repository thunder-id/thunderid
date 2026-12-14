# Quickstart pack: build and run

The quickstart pack runs two ThunderID deployments already wired together:

| Deployment | Port | Role |
|---|---|---|
| **dp** (Data Plane) | 8090 | The Control Plane's default gateway: configuration is authored here, and versions are captured from here. It also signs operators into the Control Plane console. Its own console is the **Admin Console** (Users, Agents, Groups, Roles), registered as the `ADMIN_CONSOLE` application. |
| **cp** (Control Plane) | 8095 | The Control Plane console. It holds projects, the gateway registry and versions: snapshots of the Data Plane taken on request, which populate the other gateways you register. |

There is one account, asked for once, in `setup`: **admin** (default username `admin`), the Data Plane's own administrator. It signs into the Data Plane's Admin Console and, through the Data Plane, into the Control Plane console.

## Architecture

How a sign-in and a version work:

1. An operator opens the Control Plane console at `https://localhost:8095/console`.
2. The console has no login of its own. It redirects to the Data Plane for an OIDC sign-in (PKCE, client `CP_CONSOLE`).
3. The Data Plane returns a token for the Control Plane's own URL (the `resource` the console asks for). The Data Plane holds the Control Plane resource server, which is registered under that URL and declares the `system` permissions the Control Plane enforces. The Control Plane trusts the Data Plane as its issuer (`server.security.trusted_issuer`): it checks the token's signature against the Data Plane's published JWKS, fetched over HTTPS and verified against the Data Plane's certificate, and requires the token's audience to be its own URL, so the Data Plane's other tokens do not reach it. The Control Plane holds none of the Data Plane's private keys.
4. The same token reaches the Data Plane's management APIs, where the configuration is authored.
5. On request, the Control Plane captures a version from the Data Plane through its export of value references (`POST /export`, authenticated with the gateway's API key). Applying a version to another gateway sends it through that gateway's managed import. A version is never applied to the Data Plane it was captured from (`GTW-1044`).

The Control Plane console's resource pages call the Data Plane, the default gateway, through the runtime switcher, so you author there. The Control Plane console itself holds the gateways, projects and versions.

## Prerequisites

- Go (version from `backend/go.mod`), Node.js and pnpm (the build installs pnpm if it is missing)
- `zip`, `curl`, `openssl` and `lsof` on the PATH (macOS and Linux)
- On Windows: PowerShell 7 or later and `sqlite3` on the PATH. `curl`, `openssl`, `lsof` and `zip` are not needed

## Build

Run from the repository root.

```bash
# 1. Build the frontend apps (gate, console, console-cp, admin-console)
./build.sh build_frontend

# 2. Build both backends and package the pack
./build.sh build_quickstart
```

`build_quickstart` does not build the frontend, so step 1 must come first. Skip it only if `frontend/apps/*/dist` is already up to date.

To rebuild after a code change, repeat the step that covers it. After a frontend-only change, run step 1 and then `./build.sh package_quickstart`, which repackages without rebuilding the Go binaries. That only works once `build_quickstart` has built them before; on a clean tree run `build_quickstart`. `make build_quickstart` does the same as the second command.

The result is `target/dist/thunderid-<version>-<os>-<arch>.zip`.

### What packaging does

`package_quickstart` in [build.sh](../build.sh) assembles `dp/` and `cp/` from the normal Data Plane and Control Plane packages, then:

- layers the bootstrap resources under [bootstrap/](bootstrap) onto each plane (see below)
- puts the Control Plane sign-in resources in `dp/cp-sign-in/`, which `setup.sh` writes with the managed import rather than as bootstrap resources
- strips the default `CONSOLE` application from both planes' bootstrap, since neither uses it
- ships `console-cp` (the console that runs every operation as a direct API call) as the Control Plane's console, and points it at the Data Plane as its trusted issuer, with client `CP_CONSOLE`
- points the Data Plane's admin console at client `ADMIN_CONSOLE`
- makes the Control Plane trust the Data Plane as its issuer: `server.security.trusted_issuer` with the Data Plane's JWKS URL, the Control Plane's URL as the audience, and the Data Plane's certificate as `ca_cert_file`
- turns on `gateway.allow_private_addresses` in the Control Plane's `deployment.yaml`, which lets it reach the Data Plane on `localhost`, refused by default
- turns on `server.allow_private_addresses` in the `deployment.yaml` of dp and cp, so identity providers, email and SMS providers, HTTP request steps and back-channel logout receivers you run on `localhost` work out of the box. Every other deployment refuses those addresses by default
- adds [bootstrap.sh](bootstrap.sh) as `quickstart-bootstrap.sh` next to `setup.sh` and `start.sh`

### Bootstrap resources

| Directory | Layered onto | Contents |
|---|---|---|
| [bootstrap/dp](bootstrap/dp) | dp | CORS allowlist for the CP console origin; the `ADMIN_CONSOLE` application |
| [bootstrap/cp-sign-in](bootstrap/cp-sign-in) | dp, through the managed import | The `CP_CONSOLE` application and the role that grants the Administrators group `system` on the Control Plane resource server, which packaging adds beside them from [backend/cmd/cpserver/idp-bootstrap](../backend/cmd/cpserver/idp-bootstrap). Read only on the Data Plane, and never captured in a version |
| [bootstrap/cp](bootstrap/cp) | cp | Registers dp as the default gateway |

[bootstrap.sh](bootstrap.sh) holds what these templates need from the environment (the console URLs and the dp certificate) and the managed import of the sign-in resources.

## Run

```bash
cd target/dist
unzip thunderid-[0-9]*.zip
cd thunderid-[0-9]*
./setup.sh   # once
./start.sh
```

On Windows, build with `.\build.ps1 build_quickstart`, extract `thunderid-[0-9]*-win-x64.zip`, and run the PowerShell equivalents from the extracted folder:

```powershell
.\setup.ps1   # once
.\start.ps1
```

The two sets of scripts do the same work; [bootstrap.ps1](bootstrap.ps1) is the PowerShell counterpart of [bootstrap.sh](bootstrap.sh).

`setup.sh` runs once, in order:

1. Prompts for the admin's username and password (a generated password is offered). Set `ADMIN_USERNAME` and `ADMIN_PASSWORD` to skip the prompt, for example in CI. With nothing supplied and no terminal, the password is generated and printed at the end.
2. Generates the management key the Control Plane uses to reach dp (dp trusts its SHA-256 digest, written into dp's `deployment.yaml`), sets up dp, shares dp's TLS certificate with cp, then sets up cp, which registers dp as its default gateway. A key already in `QUICKSTART_GATEWAY_KEY` is used instead of a generated one, which is how the test pipelines get the key they import with.
3. Starts dp briefly to write the Control Plane sign-in resources through its managed import, so they are read only there.

`start.sh` then starts both and prints the URLs. It does not repeat the setup, so settings changed since (for example the onboarding flow) survive a restart. Running `setup.sh` again resets them.

Press Ctrl+C to stop both.

## URLs

| What | URL |
|---|---|
| Control Plane console | https://localhost:8095/console |
| Data Plane Admin Console | https://localhost:8090/console |
| Data Plane Gate (login) | https://localhost:8090/gate |

Both use one self-signed certificate, so accept the browser warning once. Sign in to either console with `admin`.

## Capturing a version

On the Control Plane, `POST /configuration-versions` captures the Data Plane's configuration as a version; `{"selection": {"applications": ["<id>"]}}` captures only what is named and what it needs. `GET /configuration-versions` lists the versions. Each gateway's own administrator, group, role and console, and the Control Plane sign-in resources, are never captured.

Register another gateway, give it the values the version refers to (`/gateways/{id}/variables` and `/gateways/{id}/secrets`; a dry run of `POST /gateways/{id}/apply` names any missing), then apply the version to it.

## Starting over

The two deployments keep their state in their own SQLite databases and key material. To reset, stop the pack and delete the unzipped folder, then unzip again. Do this after rebuilding the pack, because bootstrap resources only apply on a fresh database; a stale one keeps old applications such as `CONSOLE`.

## Troubleshooting

| Symptom | Cause |
|---|---|
| `environment variable ... is not set` during setup | Running an old `setup.sh` against a newly built pack, or the reverse. Rebuild and unzip fresh. |
| `port already in use` | Another process holds 8090 or 8095. The script clears them at start, but a process from another user may remain. |
| `The Data Plane did not take the Control Plane's sign-in resources` during setup | The managed import refused them; the message carries the Data Plane's answer. Check that dp's `deployment.yaml` holds the `management_api_key_hash` setup wrote. |
| Signing into the CP console fails with `invalid_target` | The Data Plane has no resource server for the Control Plane's URL. Setup writes it; run it again on fresh databases. |
| Signing into the CP console is rejected on the redirect | The Control Plane's URL is not a redirect URI of `CP_CONSOLE` on the Data Plane. Check `CP_CONSOLE_URL` and start with fresh databases. |
| The CP refuses a token with `401` | The token was not issued for the Control Plane's URL. Ask for it with `resource=https://localhost:8095`. |

## Local development without packaging

`make run` starts this same quickstart from source (the Data Plane and the Control Plane) with the gate, admin-console and console-cp dev servers (ports 5190, 5192 and 5193), staged in `target/dev-quickstart/`. `make run_dp` and `make run_cp` start one side; `run_cp` starts the Data Plane too, since the Control Plane console signs in at it.
