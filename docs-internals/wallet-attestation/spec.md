# Wallet and Key Attestation

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [threat model](threat-model.md), [mdoc](../mdoc/spec.md),
  [OpenID4VCI pre-authorized code](../openid4vci-pre-authorized-code/spec.md),
  [VC settings](../openid4vc-settings/spec.md), [per-project VC settings](../openid4vc-project-settings/spec.md),
  [OpenID4VCI 1.0](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html),
  [OpenID4VC HAIP 1.0](https://openid.net/specs/openid4vc-high-assurance-interoperability-profile-1_0.html),
  [OAuth 2.0 Attestation-Based Client Authentication](https://datatracker.ietf.org/doc/draft-ietf-oauth-attestation-based-client-auth/),
  [EUDI ARF](https://github.com/eu-digital-identity-wallet/eudi-doc-architecture-and-reference-framework)

## Problem

HAIP 1.0 (wallet attestation, section 4.4.1; key attestation, section 4.5.1) and the EUDI ARF (Annex 2,
Topic 9, key attestation and wallet instance attestation) require an issuer of the PID and of
high-assurance attestations to know that it talks to a certified wallet instance, and that the holder keys
sit in secure hardware. Wallets prove the first with a client attestation (Wallet Instance Attestation)
presented under OAuth 2.0 Attestation-Based Client Authentication, and the second with a key
attestation (OpenID4VCI 1.0 Appendix D). ThunderID accepted neither, so a conformant wallet could only
be registered as a public client and the issuer could not require hardware-bound keys.

## Scope

- Token endpoint authentication method `attest_jwt_client_auth`, at every endpoint behind client
  authentication (token, PAR, introspection, revocation, CIBA, device authorization).
- Key attestations in `jwt` proofs (`key_attestation` header) and the `attestation` proof type.
- Wallet provider trust anchors and the key attestation policy in `deployment.yaml`, overridden at
  runtime by the `openid4vc` server-config section and per project by VC settings, and shown on the console
  page *VC Settings*.
- Out of scope: the attestation challenge endpoint and server nonces for the PoP, the status of wallet
  and key attestations (a provider's revocation of a wallet unit is not checked), trusted list ingestion.

## Design

### Package `internal/system/jose/attestation`

- `Anchors`: trusted wallet provider certificates, PEM or base64 DER.
- `Token.VerifyX5C` verifies the `x5c` chain against the anchors and the signature with the leaf;
  `none` and HMAC algorithms are refused.
- `VerifyClient` checks the client attestation (`typ` `oauth-client-attestation+jwt`, signed by a
  trusted wallet provider or, without `x5c`, by a key the client registration lists by `kid`; `exp`
  required; `sub` equals the client; `cnf.jwk` present) and its PoP (`typ`
  `oauth-client-attestation-pop+jwt`, signed with `cnf.jwk`, `iss` equals the client, `aud` contains
  the server's issuer identifier, `jti` present, `iat` within `max_pop_age`). It returns the `jti` and
  an expiry for replay recording.
- `VerifyKey` checks a key attestation (`typ` `key-attestation+jwt`, `x5c` chained to the anchors,
  `iat` required, `exp`/`nbf` honoured, at most 64 `attested_keys`, no private members, required
  `key_storage` / `user_authentication` levels).
- `attestationtest` mints attestations for tests.

### Client authentication

`detectAuthMethod` recognises the attestation headers as a fourth method; with any other method it is
`errMultipleAuthMethods`. The attestation's `sub` names the client; a `client_id` parameter must match.
A client registered as `none` ignores an attestation its wallet sends anyway, so existing public wallet
clients keep working. A client registered for attestation without one fails as any confidential client
without credentials. PoP `jti`s are recorded in the shared JTI store, namespace
`client_attestation_pop`, keyed by client, until `iat + max_pop_age + leeway` (or the PoP's `exp`, if
later).

An `attest_jwt_client_auth` client is confidential, holds no secret; its certificate (JWKS) is optional.
The client registration refuses a client secret or a public client with this method. `default.json`
allows the method; discovery advertises it and, when allowed,
`client_attestation_signing_alg_values_supported` and `client_attestation_pop_signing_alg_values_supported`
(`ES256`). The pre-authorized code anonymous-client middleware leaves attested requests alone.

### Issuer

- A `jwt` proof with a `key_attestation` header must be signed by an attested key (named by `jwk`, or,
  without `jwk`, found among the attested keys) and covers every attested key.
- An `attestation` proof is a key attestation carrying the `c_nonce`, which is consumed.
- Keys are deduplicated by thumbprint; the total stays within `batch_size`.
- `key_attestation.required_for` lists the handles (or `*`) that require an attested proof.
- Metadata: the `attestation` proof type while anchors are configured; `key_attestations_required`
  with the required levels for configurations that require one.
- Anchors default to the client attestation anchors. Startup fails when attestations are required but
  no wallet provider is trusted.

### Configuration and runtime policy

| Key (`deployment.yaml`) | Default | Notes |
|---|---|---|
| `oauth.client_assertion.attestation.trusted_certificates` | none | Wallet provider certificates, PEM or base64 DER. |
| `oauth.client_assertion.attestation.max_pop_age` | `300` | Seconds; the PoP's `iat` may be no older. |
| `openid4vci.key_attestation.trusted_certificates` | none | Empty uses the client attestation list. |
| `openid4vci.key_attestation.required_for` | none | Handles, or `*`. |
| `openid4vci.key_attestation.key_storage`, `user_authentication` | none | Accepted levels, such as `iso_18045_high`. |
| `openid4vci.key_attestation.max_age_seconds` | `0` | Maximum age of a key attestation's `iat`; `0` sets none. |

When the `openid4vc` section is initialised, its `walletProviders` and `keyAttestation` blocks replace these at
runtime (see [VC settings](../openid4vc-settings/spec.md)); their base is the union of both certificate lists.
A project's VC settings can set its own blocks
(see [per-project VC settings](../openid4vc-project-settings/spec.md)): client authentication uses the wallet providers of the
wallet client's project, and issuance the policy of the credential configuration's project.

## Requirements

### R1. Authenticate attested wallets

- **AC1.1:** Given a client registered with `attest_jwt_client_auth` and a trusted wallet provider, when
  the wallet sends a valid attestation and PoP, then it is authenticated as that client.
- **AC1.2:** Given a replayed PoP, an untrusted provider, a missing PoP, an expired attestation, a PoP
  for another server or signed with another key, then authentication fails.
- **AC1.3:** Given a public client, when its wallet sends an attestation, then it still authenticates as
  a public client.

### R2. Require hardware-bound keys

- **AC2.1:** Given a configuration requiring key attestation, when a plain `jwt` proof is sent, then
  issuance fails with `invalid_proof`.
- **AC2.2:** Given a key attestation for two keys, when sent in a proof header or as an `attestation`
  proof, then two credentials are issued.
- **AC2.3:** Given a key attestation from an untrusted provider, for another key, without the required
  storage level, or an `attestation` proof without nonce, then issuance fails.

## Testing

`internal/system/jose/attestation`, `internal/oauth/oauth2/clientauth/attestation_test.go`,
`internal/openid4vci/key_attestation_test.go`, discovery metadata, console rule test.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Aligned with the implementation: configuration keys and defaults, runtime and per-project policy through the `openid4vc` section and VC settings, console page in scope, PoP replay window, HAIP and ARF references corrected. |
