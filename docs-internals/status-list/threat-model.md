# Credential Status Threat Model

- **Related documents:** [spec](spec.md)

## Assets

- The status of issued credentials: a revoked PID must stop being accepted.
- Holder privacy: which credential a verifier checks, and when.
- The management API, which can withdraw any credential of a unit.

## Threats and Mitigations

| # | Threat | Mitigation |
|---|---|---|
| T1 | An attacker serves a forged list marking a revoked credential valid. | The verifier requires `typ statuslist+jwt`, an `x5c` chain to the definition's trust anchors, a valid signature, and a signer that is the credential's certificate or bound to the same issuer. |
| T2 | A valid list of another issuer, or another list of the same issuer, is replayed for this URI. | `sub` must equal the URI the credential names; the signer must be the credential's issuer. |
| T3 | An old list, captured before revocation, is replayed. | `exp` is checked; the cache never outlives `exp` nor `status_check.max_cache_seconds`. Residual: a revocation reaches verifiers within the list's `ttl` (300 s by default). |
| T4 | The list endpoint is unreachable (outage or blocking) to let a revoked credential through. | Fail closed: a credential whose list cannot be fetched and verified is rejected. A failed download is remembered for 30 seconds, so an unreachable list does not hold every request for the 10-second fetch timeout. |
| T5 | A credential's status URI points at an internal service (SSRF). | The URI comes from a credential already verified against a trusted issuer; it is fetched through the outbound client, which requires https and refuses private addresses at dial time unless the deployment allows them. Bodies are capped at 6 MiB, decompressed lists at 4 MiB. |
| T6 | A decompression bomb exhausts verifier memory. | `Decode` reads at most 4 MiB of decompressed data. |
| T7 | The issuer tracks where holders present credentials. | Lists are fetched whole by verifiers with no credential identifier; positions are random and lists hold 131072 entries by default. |
| T8 | Positions reveal issuance order or volume. | Indexes are drawn at random; the list index is not returned by the management API. |
| T9 | A caller revokes credentials of users outside its unit, or probes which users exist. | `vc:issue` in the user's organization unit is required; unknown and out-of-reach users and credentials return the same 404. |
| T10 | A revoked credential is reinstated by mistake or by a compromised backend. | `invalid` is terminal, enforced by the service and by the update query. Every change is audited (`issued_credential.status.update`). |
| T11 | Concurrent issuances take the same position. | `UNIQUE(DEPLOYMENT_ID, LIST_ID, LIST_INDEX)` with `ON CONFLICT DO NOTHING`; the issuer retries another index. |
| T12 | A cluster node serves a stale list after a change on another node. | The signed token cache lives at most `ttl`; verifiers already tolerate that delay (T3). |
