# Wayfinder Sample

End-to-end sample of an AI agent that holds its own ThunderID-managed identity.

The agent uses **its own access token (client_credentials grant)** for browsing tools. When a tool needs the user's consent (booking, cancellation, reading the user's own data), it switches to a **user-context token**. That token is obtained via **OAuth 2.0 authorization-code + PKCE**.

The sample is a travel booking app called Wayfinder. A chat widget in the UI talks to a LangChain agent that calls REST tools through an MCP server. The REST API and the MCP server share one Node process and one set of service modules. `/api/*` is the REST surface and `/mcp` is the MCP surface. REST endpoints enforce scopes from ThunderID-issued tokens. MCP tools use the same scope checks by default and can optionally request runtime decisions from the ThunderID AuthZEN PDP.

The [Python Concierge alternative](ai-agent-python/README.md) reuses the existing frontend, booking backend, and SMTP server. It installs the reviewed, unpublished Python SDK and sample as two local editable packages. Its `MemoryStorage` configuration is explicitly ephemeral. Launch it separately in place of the TypeScript agent; the default Node workspace commands continue to select the TypeScript implementation.

## Architecture

```mermaid
graph LR
    subgraph Frontend["Frontend (React + Vite)"]
        UI["Web App"]
        Chat["Chat Widget"]
    end

    subgraph Backend["Backend Services"]
        Agent["AI Agent<br/>(HTTP API)"]
        Wayfinder["Wayfinder Server<br/>(REST + MCP + in-memory data)"]
    end

    ThunderID["ThunderID<br/>(Identity Provider)"]

    UI -- "user token<br/>(WAYFINDER app)<br/>→ /api/*" --> Wayfinder
    Chat -- "POST /chat<br/>+ chat token<br/>(agent:access)" --> Agent
    Agent -- "M2M token<br/>(client_credentials)<br/>→ /mcp" --> Wayfinder
    Agent -. "OBO token<br/>(authorization_code + PKCE)<br/>→ /mcp" .-> Wayfinder

    ThunderID -- "user sign-in<br/>(authorization_code)" --> UI
    ThunderID -- "M2M token" --> Agent
    ThunderID -. "OBO consent popup" .-> Chat
    Wayfinder -. "AuthZEN access evaluation<br/>(optional)" .-> ThunderID
```

### Token Flow

The core chat and booking flow uses two OAuth clients and three token types when AuthZEN mode is enabled:

| Token | OAuth Client | Grant | Purpose |
|-------|-------------|-------|---------|
| **User token** | `WAYFINDER` | `authorization_code` | Frontend sign-in and booking API calls (`booking:*` scopes) |
| **Chat token** | `WAYFINDER` | `authorization_code` | Chat API auth (`agent:access` scope) |
| **M2M token** | `WAYFINDER-CONCIERGE` | `client_credentials` | Agent's own identity for browsing tools (search flights, hotels) via MCP |
| **OBO token** | `WAYFINDER-CONCIERGE` | `authorization_code` + PKCE | Implicit on-behalf-of user-context token for mutating tools (booking, cancellation) via MCP. Because the client is an agent, the issued token automatically carries an `act` claim identifying the agent. No separate token exchange is needed. |

AuthZEN mode uses the server-level Direct Auth Secret for the backend-to-PDP call instead of an OAuth token.

**How it works:**

1. The user signs in to the Wayfinder web app via the `WAYFINDER` OAuth application. The issued token is bound to the booking API audience and carries the user's `booking:*` permissions.
2. When the user sends a chat message, the frontend obtains a second `WAYFINDER` token for `resource=http://localhost:8790/chat` with the `agent:access` scope, then calls `POST /chat` on the AI Agent API. The AI Agent validates that token before processing the message.
3. For browsing tools (search flights, search hotels), the AI Agent uses its own M2M token (obtained via `client_credentials` with the `WAYFINDER-CONCIERGE` credentials) to call the Wayfinder server's `/mcp` endpoint.
4. For mutating tools (create booking, cancel booking), the AI Agent returns a `need_user_consent` response. The frontend opens a consent popup, the user signs in and picks which booking permissions to grant (`booking:read`, `booking:create`, `booking:cancel`), and the authorization code is submitted to `POST /chat/consent`. The agent exchanges it for a user-context token, and the frontend retries the original message. Because `WAYFINDER-CONCIERGE` is a ThunderID *agent*, the issued user-context token automatically includes an `act` claim with the agent's entity ID. This creates an implicit on-behalf-of token. The Wayfinder server logs this delegation (`sub` = the user, `act.sub` = the agent) without any explicit token-exchange step.
5. The Wayfinder server validates the JWT on every request. REST endpoints always enforce token scopes. MCP tools enforce token scopes in the default `scope` mode or send the current user or agent and required permission to the ThunderID PDP in `authzen` mode.

## What This Demonstrates

- A ThunderID **agent** acting as an autonomous principal that is distinct from a ThunderID user.
- The agent's **machine-to-machine (M2M) token** used for read-only browsing tools (search flights, search hotels, recommend flights, etc.).
- **Configurable MCP tool authorization**, so you can compare local token-scope checks with runtime AuthZEN decisions while preserving the same OAuth and agent flows.
- **Scope-based access control** on the AI Agent's HTTP API. Only users with `agent:access` can use the chat. Users without this scope (e.g. `jane.smith`) can browse and book through the UI but cannot use the Wayfinder Concierge.
- A **typed user model** with the `Customer` user type for consumers and the `Staff` user type for internal team. Self sign-up, password recovery, and staff invitation flows back the B2C use-case story.
- An **on-behalf-of (OBO)** flow triggered from inside a chat session: the agent returns a consent request, the frontend opens a popup where the user picks which booking permissions to grant, and the issued user-context token only carries the approved subset. The token is an **implicit OBO token**. It carries an `act` claim naming the agent that mediated the login, so the resource server sees both the user (`sub`) and the acting agent (`act.sub`) from a single token.
- A REST API that **verifies the JWT** and **enforces scopes per route** (`booking:read`, `booking:create`, `booking:cancel`, `booking:recommend`).
- A **self-service profile page** at `/profile` that calls ThunderID's `/users/me` directly with the `WAYFINDER` user token to read account details, edit attributes, and change the password.
- **Multi-LLM support**. The Wayfinder Concierge works with both **Anthropic Claude** and **Google Gemini**, selectable via an environment variable.
- **CIBA-based flight upgrade**. A background upgrade scheduler uses CIBA (Client-Initiated Backchannel Authentication) to authenticate the customer out-of-band via email or SMS notification. The customer approves the upgrade on their own device; the scheduler then processes it with a CIBA-issued token carrying the `upgrade:process` scope.
- **Verifiable Credentials (OID4VCI / OID4VP)**. Members can add a Wayfinder Sky Pass to their EUDI wallet straight from the profile page (OpenID4VCI issuance). The Skyline Lounge kiosk (`lounge/`) verifies the pass using OpenID4VP selective disclosure, reading only the `tier` and `full_name` claims.

## Project Structure

```
wayfinder-sample/
├── frontend/          React + Vite UI. Hosts the chat widget, the
│                      /agent-callback route, and the Sky Pass issuance QR.
├── backend/           Node server with in-memory sample data. Hosts both the REST API
│                      (/api/*) and the MCP server (/mcp), validates JWTs,
│                      enforces scopes per route and per MCP tool.
├── smtp-server/       Sample SMTP server with a web inbox UI.
│                      Captures emails sent by ThunderID flows (recovery,
│                      onboarding, CIBA). No external email relay required.
├── ai-agent/          HTTP Wayfinder Concierge API (LangChain + Claude/Gemini).
├── lounge/            Skyline Lounge kiosk. Verifies the Sky Pass via OID4VP
│                      and grants access based on the disclosed tier claim.
├── thunderid-config/  Importable YAML config for ThunderID setup.
└── README.md
```

Each subdirectory has its own README with the environment variables it reads.

## Prerequisites

- Node.js 20+
- A running ThunderID backend on `https://localhost:8090`. A self-signed certificate works when the booking backend trusts it through `NODE_EXTRA_CA_CERTS`, as described in [Run](#run).
- **One** of the following LLM API keys:
  - Anthropic API key from [console.anthropic.com](https://console.anthropic.com), **or**
  - Google Gemini API key from [aistudio.google.com](https://aistudio.google.com).

### CORS for the frontend origin

The Wayfinder web app runs on `http://localhost:5173` and calls ThunderID directly for `/oauth2/authorize`, `/oauth2/token`, and `/users/me`. Browsers block these calls unless the CORS allow-list includes the frontend origin.

The importable bundle sets the server-config `cors` section to `http://localhost:5173`. An import replaces the section's runtime layer, so origins added earlier with `PUT /server-config/cors` are dropped. Origins from a declarative `server_configs/cors.yaml` file stay. If you serve the frontend from a different host or port, update the `cors` server-config document in `thunderid-config/<mode>/thunderid-config.yaml` before importing, or use `PUT /server-config/cors` after startup.

The bundle's `flow` server-config document makes `wayfinder-onboarding-flow` the user onboarding flow. It repeats every other default flow handle the server ships with, because an import replaces the whole section. Importing the bundle therefore resets any flow defaults you changed before the import.

## ThunderID Setup

The `thunderid-config/redirect/` directory contains an importable YAML that creates all required ThunderID resources, including resource servers, roles, users, the OAuth application, and the AI agent. This is the config for the default redirect-based authentication mode.

> **App-native mode** (embedded sign-in without a Login Gate redirect) is also supported. See [APP_NATIVE.md](APP_NATIVE.md) for setup and try-out instructions.

### Import Resources

Import the bundle:

1. Start ThunderID and open the Console.
2. Set `SKYPASS_ISSUER_CERTIFICATE` in `thunderid-config/redirect/thunderid.env`. The Skyline Lounge only accepts a Sky Pass signed by a certificate it trusts, and setup generates a signing certificate for each ThunderID deployment. Paste the certificate after `SKYPASS_ISSUER_CERTIFICATE=` on one line, with `\n` between its lines. To print it that way, run this from the extracted ThunderID directory on Linux or macOS:

   ```bash
   awk '{printf "%s\\n", $0}' dp/config/certs/ecdsa-signing.cert
   ```

   Or in PowerShell on Windows:

   ```powershell
   (Get-Content dp\config\certs\ecdsa-signing.cert) -join '\n'
   ```

   With Docker Compose, the certificate is in a volume. Copy it out first, from the directory you started ThunderID in, then run the command for your system on `ecdsa-signing.cert`:

   ```bash
   docker compose -f oci://ghcr.io/thunder-id/thunderid-quick-start:latest cp thunderid:/opt/thunderid/config/certs/ecdsa-signing.cert .
   ```

   A gateway distribution keeps the certificate at `config/certs/ecdsa-signing.cert` instead.

   Set `SKYPASS_CREDENTIAL_ISSUER` to the server's public URL, which the signing certificate names as a URI SAN. The file ships with `https://localhost:8090`. Running the sample with `npx thunderid try wayfinder` fills both values for you. If it moved the server off a busy port, it also signs the certificate again with the same key so the certificate names the new port.
3. On the **welcome screen** (shown on first login, or accessible from the user profile menu), choose **Open** and upload `thunderid-config/redirect/thunderid-config.yaml`. Then for environment variables, upload `thunderid-config/redirect/thunderid.env`.

The import creates:

| Resource | Type | What it creates |
|----------|------|-----------------|
| `Customer` | User type | Consumer schema (`username`, `email`, `password`, `given_name`, `family_name`, `mobile_number`) with self-registration enabled |
| `Staff` | User type | Internal team schema (`username`, `email`, `password`, `displayName`) |
| `wayfinder-agent` | Resource server | `agent:access` permission. Identifier: `http://localhost:8790/chat` |
| `wayfinder` | Resource server | Booking and upgrade permissions, such as `booking:read` and `upgrade:process`. Protects both `/api/*` (REST) and `/mcp` (MCP tools) on the Wayfinder server. |
| `WAYFINDER` | Application | Public OAuth app (PKCE, redirect to `http://localhost:5173`) with registration and recovery flows enabled |
| `WAYFINDER-CONCIERGE` | Agent | Confidential OAuth client with `client_credentials` + `authorization_code` grants |
| `WAYFINDER-UPGRADE-AGENT` | Agent | CIBA-only confidential client used by the upgrade scheduler to authenticate customers out-of-band |
| `wayfinder-registration-flow` | Flow | Self sign-up flow (REGISTRATION). Assigns the `Traveler` role on completion. |
| `wayfinder-recovery-flow` | Flow | Email-link password recovery flow (RECOVERY) |
| `wayfinder-onboarding-flow` | Flow | Staff onboarding flow (USER_ONBOARDING) with Support/DestinationsAdmin role-selection branches |
| `wayfinder-agent-auth-flow` | Flow | Authentication flow with consent screen (assigned to the AI chat agent) |
| `wayfinder-ciba-email-flow` | Flow | CIBA flow that notifies the user via email, then calls the upgrade agent's authentication flow, `wayfinder-app-auth-consent-flow`, to sign them in (the upgrade agent's CIBA flow by default) |
| `wayfinder-ciba-sms-flow` | Flow | CIBA flow that notifies the user via SMS, then calls `wayfinder-app-auth-consent-flow` to sign them in (switch the upgrade agent's CIBA flow to this in Console to try the SMS channel) |
| `wayfinder-app-auth-consent-flow` | Flow | The Wayfinder sign-in flow with a User Consent step before the assertion. It is the upgrade agent's authentication flow, which the CIBA flows call, so the customer is asked for consent on every upgrade approval. The CIBA flows hold no consent step of their own, so consent comes from the flow they call |
| `Traveler` | Role | Booking permissions, assigned to `john.doe` and `jane.smith` |
| `Support` | Role | Staff role for consumer support workflows |
| `DestinationsAdmin` | Role | Staff role for curating featured destinations |
| `OpsAdmin` | Role | Staff role for managing other staff, assigned to `alex.carter` |
| `Wayfinder Chat User` | Role | `agent:access`, `booking:upgrade`, and `upgrade:process` permissions, assigned to `john.doe` |
| `Recommender` | Role | `booking:recommend` and `upgrade:search` permissions, assigned to the Wayfinder Concierge |
| `Upgrade Scheduler` | Role | `upgrade:read` and `upgrade:search` permissions, assigned to the upgrade scheduler agent |
| `john.doe` / `john.doe` | User | Demo user with Concierge access, booking, and upgrade permissions |
| `jane.smith` / `jane.smith` | User | Demo user with booking permissions but **no** Concierge access |
| `alex.carter` / `alex.carter` | User | Staff with the `OpsAdmin` role for inviting other staff |

The agent's client secret defaults to `wayfinder-agent-secret` (set in `thunderid.env`). Change it in the environment file before importing if you prefer a different value.

### Environment variables in `redirect/thunderid.env`

| Variable | Required | Description |
|---|---|---|
| `WAYFINDER_CLIENT_ID` | Yes | Client ID for the `WAYFINDER` application |
| `AGENT_OWNER_ID` | Yes | ID of the user that owns both agents. It must exist on the server you import into; otherwise the import fails with `Owner not found`. The default is the default admin (`01900000-0000-7000-8000-000000000030`), which every Data Plane, the quickstart pack's included, bootstraps. `app-native/thunderid.env` sets the same variable. |
| `AGENT_CLIENT_ID` | Yes | Client ID for the `WAYFINDER-CONCIERGE` agent |
| `AGENT_CLIENT_SECRET` | Yes | Client secret for the Wayfinder Concierge |
| `UPGRADE_AGENT_CLIENT_ID` | Yes | Client ID for the `WAYFINDER-UPGRADE-AGENT` |
| `UPGRADE_AGENT_CLIENT_SECRET` | Yes | Client secret for the upgrade scheduler agent |
| `JOHN_DOE_PASSWORD` | Yes | Password for the `john.doe` demo user |
| `JANE_SMITH_PASSWORD` | Yes | Password for the `jane.smith` demo user |
| `ALEX_CARTER_PASSWORD` | Yes | Password for the `alex.carter` demo user |
| `SKYPASS_CREDENTIAL_ISSUER` | Yes | The `iss` the Sky Pass carries, which is the ThunderID server URL. The Wayfinder Sky Pass Issuer credential issuer connection uses it as its credential issuer. It must equal the server's public URL, which setup puts in the signing certificate as a URI SAN. A certificate generated by an older setup lacks that SAN, so regenerate it as described in the upgrade notes. Defaults to `https://localhost:8090`. Change it when the server runs at another URL. |
| `SKYPASS_ISSUER_CERTIFICATE` | Yes | The certificate the Wayfinder Sky Pass Issuer credential issuer connection trusts, which the `wayfinder-skypass` presentation definition uses through `trustedIssuers`: the server's credential signing certificate (`dp/config/certs/ecdsa-signing.cert` in the release artifact), on one line with `\n` between its PEM lines. Setup generates one for each deployment, so the file ships without a value. See [Import Resources](#import-resources) for the command that prints it. |
| `CIBA_LOGIN_HINT_ATTRIBUTE` | Yes | Attribute used by the CIBA flow's `IdentifyingExecutor` to resolve the login hint to a user. Set to `email` (default) when using `login_hint`, or `userID` when using `id_token_hint`. |
| `SMS_SENDER_ID` | **SMS only** | Notification sender ID for the CIBA SMS flow. Required only if you switch the upgrade agent to `wayfinder-ciba-sms-flow`. Obtain the sender ID after completing the [SMS setup](#sms-notifications-optional) in Manual Setup. |

### Manual Setup

- Recovery and invitation emails are delivered through the `Wayfinder Mock SMTP` email provider connection that the bundle imports. It points at the sample's built-in local SMTP server (`smtp-server/`) on `127.0.0.1:2525`, and every email step in the bundled flows selects it, so no SMTP configuration is needed for local development. To use a real relay instead, update that connection's host, port, TLS, and authentication through the `/connections/email-smtp` API.

  Once the sample is running, open `http://localhost:8788` to view captured emails in the inbox UI.

- Allow the Data Plane to reach the local SMTP server. By default ThunderID refuses to connect to a loopback, link-local or private address for an administrator-configured destination such as an email provider. The quickstart pack already allows it. Otherwise, set `allow_private_addresses` in the `server` section of the Data Plane's `deployment.yaml` and restart it:

  ```yaml
  server:
    allow_private_addresses: true
  ```

  The same setting is needed for a local SMS gateway or any other provider on `localhost`. Leave it off when the sample uses only public providers.

- Configure the Direct Auth Secret used by AuthZEN mode. Keep the file-backed setting in `deployment.yaml` unchanged:

  ```yaml
  server:
    security:
      direct_auth_secret: "file://config/secrets/direct_auth_secret"
  ```

  Create or update `backend/cmd/server/config/secrets/direct_auth_secret` with:

  ```text
  wayfinder-direct-auth-secret
  ```

  The secrets directory is ignored by Git and remains local to your environment.

#### SMS Notifications (Optional)

ThunderID can deliver notifications, including CIBA upgrade approvals, via SMS in addition to email. To use SMS:

1. Register an SMS notification sender via the ThunderID Connections API:

   ```bash
   POST https://localhost:8090/connections/{vendor}
   ```

   Where `{vendor}` is `twilio`, `vonage`, or `sms-gateway` (custom webhook). Pass your SMS provider credentials in the request body. Copy the returned sender `id` into `thunderid-config/thunderid.env`:

   ```env
   SMS_SENDER_ID=<sender-id-from-api>
   ```

   Re-import `thunderid-config/redirect/thunderid-config.yaml` so the CIBA SMS flow picks up the new sender.

2. In the ThunderID Console, go to **Agents → WAYFINDER-UPGRADE-AGENT**, open the **Flows** tab, and change the **CIBA flow** to `wayfinder-ciba-sms-flow`. Save.

3. Update `john.doe`'s `mobile_number` field in the Console (E.164 format, for example `+15550101`).

Notifications now arrive as SMS. The consent screen appears on every upgrade approval, including after you approved it before, because a CIBA request always asks for consent again.

## Configure the Sample

`backend/`, `smtp-server/`, `ai-agent/`, `frontend/`, and `lounge/` each ship with a `.env.example` listing only the variables you actually need to set. In each of those folders, copy it to `.env` and fill the placeholders. The `smtp-server/.env.example` defaults already match the email provider connection the bundle imports, so it works as-is.

The only placeholder you must replace is in `ai-agent/.env`:

- `ANTHROPIC_API_KEY=` (or `GOOGLE_API_KEY=`), your LLM API key.

The agent secret defaults to `wayfinder-agent-secret` (matching `thunderid.env`). Everything else in the examples is local development defaults that match the run instructions below.

The imported ThunderID bundle configures `defaultResourceServer` to `wayfinder-booking-rs`. That lets the Wayfinder web app obtain its normal sign-in token without sending a `resource` parameter; the resulting access token is bound to the booking API audience (`http://localhost:8787/mcp`) and can carry `booking:*` permissions. The chat widget obtains a separate token with `resource=http://localhost:8790/chat` so `agent:access` is bound to the chat API audience. Tokens used by the AI agent to call the Wayfinder MCP server also send `resource=http://localhost:8787/mcp` explicitly.

### MCP Tool Authorization

The Wayfinder backend supports two MCP tool authorization modes. Scope-based authorization remains the default:

```env
AUTHORIZATION_MODE=scope
```

In this mode, each protected tool checks its required permission in the incoming access token.

To request runtime decisions from the ThunderID AuthZEN PDP, configure `backend/.env` as follows and restart the
backend:

```env
AUTHORIZATION_MODE=authzen
THUNDERID_DIRECT_AUTH_SECRET=wayfinder-direct-auth-secret
```

ThunderID loads the matching value from `backend/cmd/server/config/secrets/direct_auth_secret` through the file-backed
`server.security.direct_auth_secret` setting in `deployment.yaml`.
The backend sends this value in the `Direct-Auth-Secret` header when it calls the AuthZEN PDP. This secret authenticates
the PDP request; it is not the authorization subject. The user or agent identified by the incoming MCP token remains the
subject whose role assignments determine the decision.

For example, `recommend_bookings` evaluates:

```json
{
  "subject": {
    "id": "wayfinder-concierge"
  },
  "resource": {
    "type": "http://localhost:8787/mcp"
  },
  "action": {
    "name": "booking:recommend"
  }
}
```

Only MCP tools with a configured permission call the PDP. Public browsing tools remain permission-free. REST
endpoints continue to enforce scopes, and `/chat` continues to require `agent:access` in both modes. PDP errors, missing
decisions, and denied decisions fail closed.

### Upgrade Scheduler

The background scheduler that processes CIBA upgrade requests is **disabled by default**. Enable it only after the CIBA email (or SMS) flow is configured in ThunderID and the upgrade agent credentials are set:

| Variable | Default | Description |
|---|---|---|
| `UPGRADE_SCHEDULER_ENABLED` | `false` | Set to `true` to start the scheduler. When disabled the agent starts normally but no CIBA polls are made. |
| `CIBA_HINT_TYPE` | `login_hint` | Hint type sent to `bc-authorize`. `login_hint` uses the user's email address; `id_token_hint` uses the user's OIDC ID token stored at upgrade-request time. Changing this also requires updating `CIBA_LOGIN_HINT_ATTRIBUTE` in `thunderid-config/thunderid.env` and re-importing the ThunderID config. |

## Run

The services are npm workspaces that share one `node_modules` at the sample root. From the sample root, install the dependencies of every service once:

```bash
npm install
```

Run only one `npm install` at a time. Installs that run at once in different folders write to the same `node_modules` and break each other.

Then start every service, including the Skyline Lounge kiosk on `http://localhost:8795`:

```bash
npm run dev
```

`npm run dev:b2c` starts the same services without the AI agent. To run each service in its own terminal instead, start it from its folder:

```bash
cd backend     && npm start                   # http://localhost:8787 (REST + /mcp)
cd smtp-server && npm run dev                 # SMTP :2525 | Inbox http://localhost:8788
cd ai-agent    && npm run dev                 # http://localhost:8790/chat
cd frontend    && npm run dev                 # http://localhost:5173
cd lounge      && npm start                   # http://localhost:8795
```

The booking backend keeps TLS verification on. If ThunderID uses a self-signed certificate, start the backend with `NODE_EXTRA_CA_CERTS` set to that certificate, for example `<THUNDERID_HOME>/config/certs/server.cert`. See [backend/README.md](backend/README.md).

The Wayfinder server hosts both the REST API on `/api/*` and the MCP server on `/mcp`. Sample flights, hotels, and trips are held in memory and reloaded on every start, so there is no database to set up. Bookings and upgrade requests are in memory too, and reset when the server restarts.

The SMTP server captures all emails sent by ThunderID (password recovery, staff invitations, CIBA upgrade notifications) and displays them at `http://localhost:8788`. It accepts any username/password, so the bundled email provider connects to it without authentication.

## Try It

Open `http://localhost:5173`, sign in as `john.doe` / `john.doe`, open the chat widget, and try:

```
What flights are there from Colombo to Singapore?
```

These browsing tools use the agent's M2M token. No popup appears beyond the initial sign-in.

You can also ask the agent for general recommendations. For example:

```
Suggest a few flight deals.
```

This calls the `recommend_bookings` MCP tool, which serves `GET /api/bookings/recommended` from the same service module with the agent's M2M token. The tool requires the `booking:recommend` permission, which is granted to the `WAYFINDER-CONCIERGE` agent via its **Recommender** role assignment.

Then:

```
Book flight 2
```

The agent will pause and ask for your permission. A popup opens and you sign in as the demo user via the agent's OAuth application. You pick which booking permissions to grant in the consent screen. The booking then succeeds, or returns 403 if you denied `booking:create`.

### Verify AuthZEN Decisions

With `AUTHORIZATION_MODE=authzen`, ask the Concierge for recommendations and inspect the Wayfinder backend log:

```text
[authzen] ALLOW subject=wayfinder-concierge resource=http://localhost:8787/mcp action=booking:recommend
```

Calling `recommend_bookings` directly as `john.doe` through MCP Inspector is denied because the **Recommender** role is
assigned to the Concierge agent, not John:

```text
[authzen] DENY subject=wayfinder-john-doe resource=http://localhost:8787/mcp action=booking:recommend
```

### Manage Your Profile

Click your name in the top-right corner and pick **Profile** to view your account details, edit profile attributes, or change your password. The page calls ThunderID's `/users/me`, `PUT /users/me`, and `POST /users/me/update-credentials` directly with the `WAYFINDER` user token. No scope beyond a valid user JWT is required.

### No Chat Access

Sign out and sign in as `jane.smith` / `jane.smith`. Jane can browse flights, hotels, and manage bookings through the web UI. Sending a chat message returns a 403 error because her chat token lacks the `agent:access` scope. She is not assigned the **Chat User** role.

### Flight Upgrade via CIBA

The Wayfinder Concierge supports requesting cabin upgrades. The upgrade is processed asynchronously by a background scheduler that authenticates the customer out-of-band using **CIBA (Client-Initiated Backchannel Authentication)**.

**Before trying this feature:**

1. Set `UPGRADE_SCHEDULER_ENABLED=true` in `ai-agent/.env` and restart the agent. The scheduler is disabled by default.
2. Update `john.doe`'s profile in the ThunderID Console with a real email address. The CIBA notification is delivered there.

Sign in as `john.doe` and try:

```
What flights are available from Colombo to Singapore?
Book flight-cmb-sin-01 for 1 traveler
I want to upgrade my Colombo to Singapore booking to business class. What are my options?
Upgrade my booking to flight-cmb-sin-01-biz
```

The agent submits the upgrade request and tells you that a notification will be sent. Make sure the scheduler is running (`UPGRADE_SCHEDULER_ENABLED=true`). Within 30 seconds it picks up the request and emails you an approval link. Open the link, enter your password, approve the consent screen (first time only), and the upgrade is processed automatically.

Sign back in and ask:

```
Check my bookings
```

The booking now shows Business class.

### Demo Scripts

Helper scripts in `scripts/` let you reset and control demo state without going through the UI.

| Script | What it does |
|---|---|
| `scripts/business-class.sh lock` | Makes all Business class flights **unavailable**, so every upgrade request requires CIBA approval. Run this to reset the demo to its default state or to force the CIBA flow on demand. |
| `scripts/business-class.sh unlock` | Makes all Business class flights **available** again. Run this after the upgrade is processed to restore normal availability. |
| `scripts/trigger-upgrade.sh` | Triggers one CIBA upgrade cycle on the agent directly, without touching flight availability. Use this to drive the upgrade flow manually step by step, or instead of enabling the full scheduler loop. |

**Typical try-out flow:**

```bash
# 1. Lock Business class so upgrades require CIBA approval
./scripts/business-class.sh lock

# 2. Ask the agent to upgrade a booking — it will initiate CIBA and pause
# 3. Approve the notification (email or SMS link)

# 4. Trigger upgrade processing
./scripts/trigger-upgrade.sh

# 5. Unlock Business class
./scripts/business-class.sh unlock

# 6. Ask the agent to check your bookings — it now shows Business class
```

Set `WAYFINDER_BACKEND_URL` and `WAYFINDER_AGENT_URL` to override the default `http://localhost:8787` / `http://localhost:8790` endpoints if your services run on different ports.

---

## CIBA Backchannel Authentication

The Wayfinder sample includes an optional upgrade scheduler that demonstrates CIBA (Client-Initiated Backchannel Authentication). A background agent authenticates users out-of-band via email notification, without any browser session. For the protocol reference, see [Backchannel Authentication (CIBA)](https://thunderid.dev/docs/next/guides/guides/protocols/oauth-oidc/backchannel-authentication) in the ThunderID documentation.

### Try It Out

1. Lock Business class to force CIBA approval on upgrade requests:

   ```bash
   ./scripts/business-class.sh lock
   ```

2. Sign in as `john.doe` and ask the Wayfinder Concierge to book and then upgrade a flight. The agent submits the request and tells you a notification will be sent.

3. Trigger one CIBA upgrade cycle manually:

   ```bash
   ./scripts/trigger-upgrade.sh
   ```

4. Open `http://localhost:8788`, find the approval email, follow the link, sign in as `john.doe` on the Wayfinder sign-in page, and approve the consent screen.

5. Run `trigger-upgrade.sh` once more to complete the upgrade.

6. Unlock Business class and confirm the booking shows Business class:

   ```bash
   ./scripts/business-class.sh unlock
   ```

To run the scheduler automatically instead, set `UPGRADE_SCHEDULER_ENABLED=true` in `ai-agent/.env` and restart the agent.
