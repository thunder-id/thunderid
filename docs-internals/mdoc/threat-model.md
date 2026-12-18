# mdoc Issuance Threat Model

- **Version:** 0.2
- **Related documents:** [spec](spec.md), [credential status threat model](../status-list/threat-model.md)

## Assets

- The PID and attestations ThunderID issues, and the issuer key that signs them.

## Threats and Mitigations

| # | Threat | Mitigation |
|---|---|---|
| T3 | Denial of service through deep or large CBOR. | Decoding limits: 32 nesting levels, 4096 array elements and map pairs; duplicate map keys are refused. |
| T4 | Linkability: the same salt or the same MSO lets relying parties correlate a holder. | Salts are 24 random bytes per element; batch issuance gives one mdoc per proof key, so wallets can use one per relying party. |
| T5 | Issuer key misuse: mdoc signing with a weak or mismatched algorithm. | Issuance requires the ES256 signing key and refuses otherwise; signatures from the crypto provider are length-checked. |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | The verifier threats (T1 to T8 of the earlier draft) belong to the verifier side, modelled upstream, and are left out. |
