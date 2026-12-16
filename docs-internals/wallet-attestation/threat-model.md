# Wallet and Key Attestation Threat Model

- **Version:** 0.2
- **Related documents:** [spec](spec.md)

## Assets

- Credentials issued only to certified wallet instances with hardware-bound keys (PID, high-assurance
  attestations).
- Tokens issued to wallet clients.

## Threats and Mitigations

| # | Threat | Mitigation |
|---|---|---|
| T1 | A rogue app impersonates a certified wallet's client_id. | `attest_jwt_client_auth` clients need an attestation chained to a trusted wallet provider and naming the client. |
| T2 | A stolen client attestation is reused by another device. | The PoP must be signed by the attested instance key (`cnf.jwk`). |
| T3 | A captured PoP is replayed. | `jti` recorded per client in the JTI store until `iat + max_pop_age + leeway`; `iat` bounded; `aud` must be this server. Server nonces (challenge endpoint) are not implemented: replay within the window is prevented by the JTI store, which is shared across nodes. |
| T4 | Algorithm confusion: `none` or HMAC with a public key. | Only asymmetric JWS algorithms are accepted. |
| T5 | A self-signed or untrusted attestation. | `x5c` verified against the wallet providers trusted for the client's or credential configuration's project (the `openid4vc` section or deployment configuration); empty anchors trust nothing. Without `x5c`, only a key registered on the client, by `kid`, is accepted. |
| T6 | Downgrade: a wallet registered for attestation authenticates without it. | Method mismatch is refused; only a `none` client ignores attestation headers. |
| T7 | Mixing an attestation with a client secret or assertion. | Several methods in one request are refused. |
| T8 | Software keys passed off as hardware keys at issuance. | Configurations listed in `required_for` refuse unattested proofs; required `key_storage` / `user_authentication` levels are checked. |
| T9 | A proof signed by a key outside the attestation borrows it. | The proof's signing key must be one of `attested_keys`. |
| T10 | A key attestation is replayed for issuance. | Inside a `jwt` proof, the proof's `c_nonce` and `iat` bind it; as an `attestation` proof it must carry the `c_nonce`, which is consumed once. `max_age_seconds` can bound its age. |
| T11 | Resource exhaustion through large attestations. | At most 5 certificates in `x5c`, 64 attested keys; credentials issued stay within `batch_size`. |
| T12 | A wallet instance is revoked by its provider but still attested. | Not mitigated: ThunderID does not check the status of client or key attestations, although the ARF (Annex 2, Topic 9) expects issuers to confirm they are not revoked. Residual risk is bounded by the attestations' own `exp` and, for key attestations, by `key_attestation.max_age_seconds` when set; an administrator can remove a compromised provider from the trusted wallet providers. |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | T5 names the per-project trust anchors; T12 states that attestation status is not checked, now that credential status lists exist. |
