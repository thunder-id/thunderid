# ISO/IEC 18013-5 mdoc Issuance

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [threat model](threat-model.md),
  [OpenID4VCI pre-authorized code](../openid4vci-pre-authorized-code/spec.md),
  [credential status](../status-list/spec.md),
  [OpenID4VCI 1.0](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html),
  [OpenID4VP 1.0](https://openid.net/specs/openid-4-verifiable-presentations-1_0.html),
  [OpenID4VC HAIP 1.0](https://openid.net/specs/openid4vc-high-assurance-interoperability-profile-1_0.html),
  ISO/IEC 18013-5

## Problem

The EUDI Wallet Architecture and Reference Framework (ARF) has the Person Identification Data issued both
as an SD-JWT VC and as an ISO/IEC 18013-5 mdoc, and the proof-of-age attestation (`eu.europa.ec.av.1`) is
an mdoc. OpenID4VC HAIP 1.0 profiles both formats, and an ecosystem chooses which it requires.
ThunderID issued and verified SD-JWT VC only, so a wallet holding only the mdoc PID, or a relying party
checking age with the EU blueprint, could not use it.

## Scope

- Issue `mso_mdoc` credentials over OpenID4VCI, with the same configurations, claims and key binding
  as SD-JWT VC.
- A Token Status List reference in the MSO, as for SD-JWT VC (see [credential status](../status-list/spec.md)).
- Out of scope: requesting and verifying `mso_mdoc` presentations. The verifier side of the server is modelled
  upstream; the `vc/mdoc` package keeps its device response decoder, which the issuance tests use as an
  independent check, for that work to build on.
- Out of scope: ISO/IEC 18013-5 proximity (BLE/NFC), device MAC authentication, device-signed
  elements, the W3C Digital Credentials API.

## Design

### Data model

No schema change. A configuration or definition's `format` becomes `dc+sd-jwt` or `mso_mdoc`; for an
mdoc its `vct` field holds the doctype. Every claim is an element of one namespace named after the
doctype, as the EU PID and age verification rulebooks define (`eu.europa.ec.eudi.pid.1`,
`eu.europa.ec.av.1`).

### Package `internal/vc/mdoc`

- `Issue` builds an `IssuerSigned` structure: one `IssuerSignedItem` per element, each with a fresh
  24-byte random salt, wrapped in tag 24; an MSO (version 1.0, SHA-256 digests, device key as a COSE
  key, validity info) signed as COSE_Sign1 ES256 with the issuer chain in the unprotected `x5chain`
  header (33): one certificate as a byte string, several as an array. Encoding is deterministic
  (RFC 8949 core). A `YYYY-MM-DD` string becomes a CBOR full-date (tag 1004). When the issuer publishes
  status lists, the MSO carries a `status` entry `{status_list: {idx, uri}}`; otherwise none.
- `VerifyDeviceResponse` checks, in order: one document with status 0; the doctype; the issuer
  signature and chain through a callback to the definition's trust anchors; the MSO doctype and
  digest algorithm; the validity window with leeway; each disclosed item's digest against the MSO,
  computed over the tag-24 bytes as received; no element twice; the device signature (ES256, detached
  payload) over `DeviceAuthentication` with the session transcript. A device MAC or device-signed
  elements are refused. An MSO `status` entry is returned for the status check.
- `OpenID4VPSessionTranscript` returns
  `[null, null, ["OpenID4VPHandover", SHA-256(CBOR([client_id, nonce, jwk_thumbprint, response_uri]))]]`
  (OpenID4VP 1.0 Appendix B.2.6.1).
- `mdoctest` provides a test wallet that builds a `DeviceResponse`.
- CBOR decoding uses `fxamacker/cbor/v2`, already a dependency, with limits of 32 nesting levels and
  4096 array elements and map pairs, and refuses duplicate map keys (RFC 8949 section 5.6).

### Issuer

`IssueCredential` branches on the format. The mdoc path requires the ES256 signing key, decodes the
configured `x5c` chain, signs through the crypto provider (DER signatures converted to raw r||s), and
binds each mdoc to its proof key, which must be a P-256 key. Each mdoc is valid from issuance for
`openid4vci.credential_validity_seconds` (30 days by default) or the configuration's own validity. An mdoc
carries no `sub`. Metadata for an mdoc configuration emits
`doctype`, `cryptographic_binding_methods_supported: [cose_key]`,
`credential_signing_alg_values_supported: [-7]` and claim paths `[doctype, element]`, and no `vct`
(OpenID4VCI 1.0 Appendix A.2).

### API, console, docs

OpenAPI format enums gain `mso_mdoc`. The console offers the format on the credential form. The OpenID4VCI guide describes the format.

## Requirements

### R1. Issue an mdoc

**Acceptance criteria:**

- **AC1.1:** Given an `mso_mdoc` configuration, when a wallet requests it with a proof, then it receives
  an mdoc bound to the proof key that verifies against the issuer certificate and carries the
  configured elements.
- **AC1.2:** Given an `mso_mdoc` configuration, when metadata is read, then the entry carries `doctype`,
  `cose_key`, `-7` and namespaced claim paths, and no `vct`.

## Testing

`internal/vc/mdoc` (round trip and rejections), `internal/openid4vci` (issuance and metadata), credential
validation, console model tests.

## Age claims

`internal/openid4vci/age.go`: a configured claim `age_over_NN` (ISO/IEC 18013-5 section 7.2.5, two digits),
`age_in_years` or `age_birth_year` that the user has no attribute for is derived from `birth_date` (PID
rulebook) or `birthdate` (OpenID Connect), full date or RFC 3339, at issuance, in UTC; 29 February birthdays come
of age on 1 March of common years. No birth date, an unreadable or a future one: the claim is left out. This
makes the EU Proof of Age (`eu.europa.ec.av.1`, element `age_over_18` only) a plain credential configuration,
for SD-JWT VC as well. Not included: `age_equal_or_over` nested object of the SD-JWT PID (the issuer discloses
flat claims only).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Aligned with the implementation: status reference in the MSO and its check are in scope, decoding limits and duplicate keys, validity and leeway settings, standards cited. |
