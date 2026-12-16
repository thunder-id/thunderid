# VC Settings (`openid4vc` server-config section)

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [threat model](threat-model.md), [per-project VC settings](../openid4vc-project-settings/spec.md),
  [status list](../status-list/spec.md), [wallet attestation](../wallet-attestation/spec.md),
  [pre-authorized code](../openid4vci-pre-authorized-code/spec.md),
  [transaction code delivery](../tx-code-delivery/spec.md),
  [registration certificates](../registration-certificates/spec.md)

## Problem

An issuer joining the EU Digital Identity ecosystem tunes a handful of policies as member state
wallets onboard: which wallet providers to trust, which credentials need a key attestation, whether offers
carry a PIN, how long status lists are cached. These lived only in `deployment.yaml`, so each change needed a
restart, and nothing showed an administrator the policy in effect.

## Scope

- A server-config section `openid4vc`, read through `GET /server-config/openid4vc`, written through
  `PUT /server-config/openid4vc` on a control plane, deployed to data planes, or set by a declarative resource, and
  applied at runtime by the issuer, the token endpoint and client authentication.
- Per-project overrides of the same blocks through [per-project VC settings](../openid4vc-project-settings/spec.md).
- A console tab *VC Settings* showing and editing it, and a card to revoke, suspend or reinstate a user's
  issued credentials.
- Out of scope: turning status lists on (`openid4vci.status_list.enabled` allocates database rows and routes
  at start-up, so it stays a deployment setting); a HAIP "strict" switch that would also restrict signing
  algorithms and response modes (pending discussion: too broad for one toggle).

## Design

### Package `internal/openid4vc`

- `Settings`: six optional subsections, `walletProviders`, `keyAttestation`, `preAuthorizedCode`,
  `statusList`, `registrationCertificates` (the issuer's own certificate only) and `conformance` (the default
  conformance profile). A subsection replaces the matching deployment block whole, so a partial value
  never mixes two sources inside one block.
- `BaseFrom(config)`: the deployment value, used as the section default. Wallet provider certificates are the
  union of `oauth.client_assertion.attestation.trusted_certificates` and
  `openid4vci.key_attestation.trusted_certificates`. Defaults from `default.json` include a 300 s offer, an optional
  6-digit PIN, 3 wrong PINs, status list TTL 300 s and minimum validity 86400 s.
- `Handler` implements `serverconfig.ServerConfigHandlerInterface`: strict decoding (unknown fields refused),
  bounds (64 certificates, each parsed; 64 entries per key attestation list; seconds 0..30 days; PIN length
  4..12, or 0 for 6; attempts 0..10, 0 keeping the deployment value; status list TTL positive when status lists are on;
  a known delivery channel whose sender is set, identifiers of at most 128 characters without spaces),
  `requiredFor` needs a trusted provider, `statusList.enabled` must equal the deployment value,
  `registrationCertificates` needs an issuer certificate that passes `regcert.Verify` without the registrar
  chain and status, which the wallets check (coverage gaps are logged, not refused; where no issuer signing
  certificate is installed, such as on a control plane, the certificate is only decoded). A refusal is `SCF-1003`. A declarative resource
  makes the section read-only (`SCF-1007`), like `session`.
- `Lookup(ctx)`: the merged value through the server-config service (cached by that service), or the
  deployment base when the read fails. `LookupProject(ctx, project)` lays a project's
  [per-project VC settings](../openid4vc-project-settings/spec.md) over it, except `statusList`, which is the deployment's.
  `WalletProviderAnchors(ctx)` and `WalletProviderAnchorsForProject` cache the parsed anchors by certificate set.

### Consumers

| Consumer | Reads |
|---|---|
| `openid4vci` (`policy(ctx)`) | anchors, key attestation requirement and levels, offer TTL, PIN required and length, status list TTL and minimum validity |
| `oauth2/granthandlers` (pre-authorized code) | maximum wrong PINs (0 keeps `deployment.yaml`) |
| `oauth2/clientauth` (`attest_jwt_client_auth`) | wallet provider anchors of the project of the client's organization unit |
| `openid4vci` (issuer metadata) | issuer registration certificate (deployment value only) |

Except for the issuer metadata, each consumer reads the settings of the project the credential configuration
or client belongs to. Each consumer keeps its deployment value when the section is not
initialised (unit tests, tools).

### PIN policy

`txCodeRequired` gives every pre-authorized offer a transaction code even when the issuer backend sends none,
with `txCodeLength` characters (numeric). A backend that sends `tx_code` keeps its own length. The PIN is never
placed in the offer (OpenID4VCI section 4.1.1): it is returned to the backend, or sent by the server by SMS or
email under `txCodeDelivery` (see [transaction code delivery](../tx-code-delivery/spec.md)).

### Control plane and data plane

The section is registered on both servers. On a data plane server configuration is read-only through the API:
a write by token is refused (`SSE-4030`), like every deployment-wide write, and a section a control plane
deployed refuses writes there (`SCF-1006`). Deployment-wide writes reach a data plane only through an import or a
control plane deployment, or from a declarative resource.

The export holds only the subsections set on the section, each written whole. A control plane therefore deploys
only the VC blocks set on it; each data plane keeps its own `deployment.yaml` base for the others. The control
plane runs no issuance or verification, so it installs no settings reader, project source or signing
certificates.

### Console

`configure-settings`: `OpenID4VCSection` (cards: wallet providers, registration certificate, key attestation,
pre-authorized offers and PIN, default conformance profile, status lists; one save bar; read-only when declarative or without
`serverconfig:update`, with a lock notice when declarative), `IssuedCredentialsCard` (shown when status lists
are on: list a user's credentials, suspend, reinstate, revoke with confirmation; revocation is final). The same
section edits a project's VC settings on the control plane console, where the status list card is left out.

## Tests

- Unit: `internal/openid4vc` (decode, validate, merge, lookup, anchors, registration certificates), `openid4vci/policy_test.go` (PIN required
  and optional), frontend model and component tests.
- End to end (local, kept outside this repository): `openid4vc-settings-e2e.mjs` reads the section, checks refusals (anonymous, `org:vc:issue`,
  data-plane write), and with a declarative `openid4vc` document checks an 8-character PIN, a 120 s offer and the
  withdrawal after 2 wrong PINs, without restart of the consumers.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Aligned with the implementation: wallet attestation config key, full validation bounds and error codes, per-project settings, a control plane deploys only the blocks set on it, data plane read-only through the API, five console cards. |
