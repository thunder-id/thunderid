# Credential Status (Token Status List)

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [threat model](threat-model.md), [mdoc](../mdoc/spec.md),
  [wallet attestation](../wallet-attestation/spec.md), [VC settings](../openid4vc-settings/spec.md),
  [IETF Token Status List](https://datatracker.ietf.org/doc/draft-ietf-oauth-status-list/),
  [OpenID4VC HAIP 1.0](https://openid.net/specs/openid4vc-high-assurance-interoperability-profile-1_0.html),
  [EUDI ARF](https://github.com/eu-digital-identity-wallet/eudi-doc-architecture-and-reference-framework)

## Problem

A verifiable credential lives in the holder's wallet for months. Without a status mechanism an issuer cannot
withdraw a PID whose document was reported stolen, nor a diploma issued in error, and a verifier keeps accepting
it until it expires. The ARF (Annex 2, Topic 7, attestation revocation and revocation checking) lets PID and
attestation providers skip revocation only for attestations valid for 24 hours or less. HAIP 1.0 profiles
revocation with the IETF Token Status List: a credential's `status` claim carries `status_list`, the list token
names its signer in `x5c`, and each credential gets a unique, unpredictable index.

## Scope

- Issuer: status reference in every credential (SD-JWT VC and mdoc), public status list tokens, an API to
  revoke, suspend and reinstate issued credentials, audit of each change.
- Verifier: not covered here; the verifier side of the server is modelled upstream, and the status check of presented credentials will be added to it.
- Console: the *Issued credentials* card of *VC Settings* lists a user's credentials and suspends,
  reinstates or revokes them (see [VC settings](../openid4vc-settings/spec.md)).
- Out of scope: status list aggregation (`status_list_aggregation_endpoint`), CWT-encoded status list tokens
  (`application/statuslist+cwt`).

## Design

### Package `internal/vc/statuslist`

Codec only: `Encode(size, statuses)` builds the `lst` value (bit array, least significant bits first, ZLIB,
base64url), `Decode(lst, bits)` reads it with a 4 MiB decompression bound, `Reference` is the
`{"status_list": {"idx", "uri"}}` claim. Two bits per status: `0` valid, `1` invalid, `2` suspended.

### Issuer (`internal/openid4vci`)

- `ISSUED_CREDENTIAL` (runtime persistent database): one row per issued credential with its list, index,
  subject, configuration, status and expiry. `UNIQUE(DEPLOYMENT_ID, LIST_ID, LIST_INDEX)` allocates each
  position once; rows past `EXPIRY_TIME` are purged by the cleanup procedure.
- Allocation: a random index (crypto/rand) in list 1; on conflict up to 8 attempts, then the next list, up to
  64 lists; past that, issuance fails. Credentials valid for less than `min_validity_seconds` get no status.
- SD-JWT VC: `status` is an always-visible issuer claim. mdoc: `status` entry of the MSO (the Token Status
  List's referenced token in CBOR), `omitempty`, so documents without one are unchanged.
- `GET /openid4vci/status-lists/{id}`: public, with CORS; `id` is `1` to `64`; served as
  `application/statuslist+jwt`. JWT `typ statuslist+jwt`, issuer key and `x5c`, claims `sub` (the list URI),
  `iss`, `iat`, `exp` (24 h), `ttl`, `status_list {bits: 2, lst}`; `Cache-Control: public, max-age=ttl`. The
  signed token is cached in memory, per deployment and list, for `ttl` and dropped on a status change made on
  this node. An unknown list, or status lists turned off, is a 404.
- `GET /openid4vci/issued-credentials?user_id=` (unexpired credentials, newest first, at most 500) and
  `PATCH /openid4vci/issued-credentials/{id}` with `{"status": "valid" | "invalid" | "suspended"}`: guarded
  by `vc:issue`, scoped to the user's organization unit through the same check as pre-authorized offers. An
  unknown or out-of-reach user or credential is a 404, an unknown status a 400, reinstating a revoked
  credential a 409. The list index is never returned. `invalid` is terminal (enforced in the service and by
  the update query). Each change is audited as `issued_credential.status.update`.

### Configuration

| Key (`deployment.yaml`) | Default | Notes |
|---|---|---|
| `openid4vci.status_list.enabled` | `false` | Start-up only: allocates the routes and database use. |
| `openid4vci.status_list.list_size` | `131072` | Positions per list, 1024 to 16777216, checked at start-up. |
| `openid4vci.status_list.ttl_seconds` | `300` | The token's `ttl` and the issuer's cache; must be positive. |
| `openid4vci.status_list.min_validity_seconds` | `86400` | Credentials valid for less get no status. |

The `openid4vc` server-config section overrides these at runtime (see [VC settings](../openid4vc-settings/spec.md)):
`statusList.ttlSeconds` and `statusList.minValiditySeconds` for the whole deployment (`statusList.enabled` must
equal the deployment value, and a project's VC settings cannot set `statusList`).

## Requirements

### R1. Issued credentials carry a status

- AC1.1 With status lists enabled, an SD-JWT VC and an mdoc valid for at least `min_validity_seconds` carry
  `status.status_list {idx, uri}`; shorter-lived ones carry none.
- AC1.2 Two credentials never share a position in a list.

### R2. The issuer publishes and manages statuses

- AC2.1 The status list token is public, signed with the issuer key and `x5c`, and its `sub` is its URI.
- AC2.2 Suspending, reinstating and revoking show in the list at the next fetch.
- AC2.3 A revoked credential cannot be reinstated; revoking twice succeeds.
- AC2.4 A caller without `vc:issue` in the user's unit can neither list nor change the user's credentials,
  and cannot tell an unknown user from one outside its reach.

## Testing

- Unit: `internal/vc/statuslist` (round trip, draft example), `internal/vc/mdoc` (MSO status round trip),
  `internal/openid4vci/status_service_test.go` (allocation, roll-over, token signature and content, cache
  invalidation, terminal revocation, authorization), security route table.
- E2E: `status-e2e.mjs` in the local demo's `e2e-scripts` (outside this repository), against a local server.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Aligned with the implementation: configuration keys and defaults, runtime overrides through the `openid4vc` section and VC settings, API responses, verifier cache bounds, console card in scope, standards cited. |
