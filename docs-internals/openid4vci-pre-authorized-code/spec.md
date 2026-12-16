# OpenID4VCI Pre-Authorized Code and Localized Wallet Display Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [OpenID4VCI 1.0](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html)
  sections 4.1.1, 6.1, 12.2.4 and 12.3; [threat model](threat-model.md);
  [hierarchical permissions](../hierarchical-permissions/spec.md);
  [transaction code delivery](../tx-code-delivery/spec.md); [VC settings](../openid4vc-settings/spec.md);
  [per-project VC settings](../openid4vc-project-settings/spec.md)

## Summary

The issuer engine served only the Authorization Code flow, so a wallet could get a credential only after the
user signed in at the issuer. Many issuers identify the user elsewhere first, at a counter, in their own
portal or after a document check, and need to hand the user a credential directly. OpenID4VCI defines the
Pre-Authorized Code grant for this.

This change adds:

- an API an issuer backend calls to create a pre-authorized credential offer for a user it identified;
- the `urn:ietf:params:oauth:grant-type:pre-authorized_code` grant at the token endpoint, with an optional
  transaction code and anonymous wallet access;
- the `org:vc:issue` permission, so an issuer backend gets this one right and nothing else;
- wallet display metadata under `credential_metadata`, as OpenID4VCI 1.0 Final places it, in any number of
  languages, with logo alternative text, colors and background image.

Governing decision: the issuer backend vouches for the user, so creating an offer is an authorization
decision on the user's organization unit, not on the credential configuration. Codes are single use and
short lived, and redeeming them is atomic. The code store keys a record by the digest of its code and keeps
only a digest of the transaction code; the offer served by reference holds the code itself until the code is
redeemed, withdrawn or expires.

## Architecture

| Component | Package | Role |
|---|---|---|
| Offer API | `internal/openid4vci` | `POST /openid4vci/pre-authorized-offers`: validates, authorizes, creates the code and the offer. |
| Code store | `internal/oauth/oauth2/preauthcode` | Saves and atomically takes code records in the runtime store, keyed by the code digest. |
| Grant handler | `internal/oauth/oauth2/granthandlers` | Redeems a code at the token endpoint and builds the access token. |
| Anonymous access | `internal/oauth/oauth2/preauthcode` (middleware) | While `anonymous_client_id` is set, attributes a token request that names no client to that wallet application. |
| Permission | `internal/system/security` | Declares `vc:issue` under `org` on the data plane and maps the offer API to it. |
| Display | `internal/vc/credential`, `internal/openid4vci` | Validates and stores the display; emits it under `credential_metadata`. |
| Console | `frontend/packages/configure-verifiable-credentials` | Edits wallet appearance and translations. |

The offer API and the grant handler share only the code store. Both are present only while the grant type is
in `oauth.allowed_grant_types` (an empty list allows every supported grant type); otherwise the route is not
registered and the store is not created.

## Detailed design

### Offer creation

1. The security middleware requires `vc:issue` (or a broader permission) on the token.
2. The request body is read up to 64 KiB. `user_id` and 1 to 16 `credential_configuration_ids` are required.
3. Each credential configuration is resolved by handle; an unknown one fails with
   `unsupported_credential_type`. Duplicates are removed. All configurations must belong to one project
   (otherwise `invalid_request`); that project's VC settings (the `openid4vc` section with the project's
   [per-project VC settings](../openid4vc-project-settings/spec.md) laid over it) govern the offer's lifetime, transaction code and
   attempt limit.
4. The user is read with the runtime context, then `IsActionAllowed(vc:issue, {ResourceType: vc, OUID: user.OUID})`
   checks the caller holds the permission in the user's organization unit. The data plane's membership
   policy requires the token's `ouId` to equal the user's unit; `vc:issue` is not an inheritance action.
   A user who does not exist and a user the caller may not issue to both return the same `invalid_request`,
   so the endpoint does not enumerate users.
5. An optional `client_id` must resolve to a wallet application.
6. The code is 256 random bits (base64url). The request's `tx_code` asks for a transaction code;
   `txCodeRequired` in the VC settings adds one when the request has none. It is 4 to 12 characters (the
   request's length, else `txCodeLength`, else 6), numeric or, with `input_mode` `text`, from an alphabet
   without look-alike characters; its description is at most 300 characters (OpenID4VCI 1.0 section 4.1.1).
   The server may send it by SMS or email instead of returning it, see
   [transaction code delivery](../tx-code-delivery/spec.md); a code it sends is sent before anything is stored.
7. The record (user, handles, client, project, transaction code digest, offer id, expiry) is saved under the
   code digest. The offer, which carries the code, is saved under a separate random id for the same lifetime
   and returned by reference. Taking the code at the token endpoint removes the offer: the wallet has read it.
8. The response carries the offer, the deep link, `expires_in`, and either the transaction code (once) or,
   when the server sent it, `tx_code_delivery` with the channel and a masked destination. It has
   `Cache-Control: no-store`.
9. A `credential_offer.create` audit event records the attempt.

### Code redemption

1. While `anonymous_client_id` is set, the middleware drops a non-Basic `Authorization` header on a
   pre-authorized request (some wallets resend a stale access token) and, when the request carries no client
   credentials (`client_id`, `client_secret`, client assertion or `OAuth-Client-Attestation`), sets the
   anonymous wallet client. Discovery then advertises `pre-authorized_grant_anonymous_access_supported`
   (OpenID4VCI 1.0 section 12.3).
2. The handler **takes** the record: read and delete in one step. A missing or expired record is
   `invalid_grant`. Two parallel requests cannot both obtain it.
3. A record bound to another client stays withdrawn.
4. A wrong transaction code increments the failed attempts and saves the record back while it stays under
   the limit: the project's `txCodeMaxAttempts` when set, else `tx_code_max_attempts`. At the limit the code
   stays withdrawn. A transaction code sent for a record that requested none is ignored.
5. The access token carries the user as subject and the offered handles as scopes; the credential endpoint
   then issues as for the Authorization Code flow.

### Wallet display

`credential_metadata.display` (OpenID4VCI 1.0 section 12.2.4) holds one entry for the configuration's
locale, then one per localization, in the stored order. Each entry carries the shared logo (`uri`, `alt_text`), `background_color`,
`background_image.uri` and `text_color`. `credential_metadata.claims[].display` holds the default display name,
then the localized names sorted by locale. The legacy top-level `display` and `claims` are no longer emitted.

Validation (error `VCI-2018`, parameter names the field):

- locales are BCP 47 tags parsed with `golang.org/x/text/language`, compared in canonical form, distinct, and
  different from the default locale; at most 64 localizations;
- names at most 256 characters, descriptions at most 1024;
- image URIs are absolute `https` with a host and no user information, at most 2048 characters;
- colors match `#RGB`, `#RGBA`, `#RRGGBB` or `#RRGGBBAA`, which rules out CSS expressions.

### Data model

No table changes. Code records and offers live in the runtime store with a TTL. Credential configurations
store the new display fields in their existing JSON document.

### API

`POST /openid4vci/pre-authorized-offers`, documented in `api/openid4vci.yaml`. Errors follow the OpenID4VCI
error format (`error`, `error_description`): `400 invalid_request`, `400 unsupported_credential_type`,
`401`, `403`, `500 server_error`.

The credential configuration API gains `display.logoAltText`, `display.backgroundColor`,
`display.backgroundImageUri`, `display.textColor`, `display.localizations[]` and
`claims[].localizedDisplayNames`. An update replaces the configuration with the request, so these fields
(colors, logo, background image, localizations) are kept as sent, like the other display fields.

### UI

The credential configuration form gains a **Wallet appearance** card (logo alternative text, background and
text colors, background image) and a **Translations** card (name and description per locale); the claims
editor gains translations per claim.

### Configuration

Deployment level, under `openid4vci.pre_authorized_code`:

| Key | Default | Validation |
|---|---|---|
| `code_ttl_seconds` | `300` | Lifetime of the code and the offer. Non-positive uses 300. |
| `anonymous_client_id` | `""` | Empty requires a `client_id`. The named application must allow the grant; the token endpoint checks it at redemption. |
| `tx_code_max_attempts` | `3` | Non-positive uses 3. |
| `tx_code_required` | `true` | Gives every offer a transaction code. |
| `tx_code_length` | `6` | Length when the request gives none; 4 to 12 (a value outside fails offer creation). 0 uses 6. |
| `tx_code_delivery` | channel `response` | See [transaction code delivery](../tx-code-delivery/spec.md). |

These keys, except `anonymous_client_id`, are the deployment base of the `preAuthorizedCode` block of the
`openid4vc` server-config section ([VC settings](../openid4vc-settings/spec.md)), which may change them at runtime
(TTL and attempts bounded there to 30 days and 0 to 10), per project too through VC settings. A block set
there replaces the deployment block whole, so a field it leaves at 0 takes the code default (300 s, 6), not
the deployment value; `txCodeMaxAttempts` 0 keeps the deployment value.

The Helm chart exposes `code_ttl_seconds`, `anonymous_client_id` and `tx_code_max_attempts` as
`configuration.openid4vci.preAuthorizedCode.*`.

## Requirements

### R1. Issue to an identified user without a login

**Requirement:** An issuer backend that identified a user can give that user's wallet a credential without
the user signing in at the issuer.

**Acceptance criteria:**

- **AC1.1:** Given a backend token with `org:vc:issue` naming the user's unit, when it creates an offer, then
  it receives `201` with an offer whose grant is the pre-authorized code grant.
- **AC1.2:** Given that offer, when a wallet redeems the code without `client_id` and an anonymous client is
  configured, then it receives an access token for the user and can obtain the credential.
- **AC1.3:** Given a redeemed code, when it is presented again, then the token endpoint returns `invalid_grant`.

### R2. Confine issuance to the caller's organization unit

**Requirement:** A backend issues only to users of the unit its permission is held in, and learns nothing
about other users.

**Acceptance criteria:**

- **AC2.1:** Given a user of another unit, when the backend creates an offer, then it receives the same
  `400 invalid_request` as for a user that does not exist.
- **AC2.2:** Given a token without `vc:issue`, when it calls the API, then it receives `403`.

### R3. Resist code guessing and theft

**Requirement:** A code is usable once, briefly, and only with its transaction code when one was requested.

**Acceptance criteria:**

- **AC3.1:** Given parallel wrong transaction codes, when they are sent, then no more of them are compared
  than the attempts allow, every comparison is counted, and the code is withdrawn at the limit. A request that
  finds the code held by another is refused without a comparison.
- **AC3.2:** Given a code bound to a client, when another client presents it, then it is withdrawn.
- **AC3.3:** Given the audit log, when offers are created, then no code, transaction code or offer id appears.

### R4. Show the credential in the user's language

**Requirement:** Wallets show the credential and claim names in the user's language with the issuer's look.

**Acceptance criteria:**

- **AC4.1:** Given a configuration with translations, when a wallet reads the issuer metadata, then
  `credential_metadata.display` and `credential_metadata.claims[].display` hold one entry per locale.
- **AC4.2:** Given an invalid locale, color or image URI, when the configuration is saved, then it is rejected
  with `VCI-2018` naming the field.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-12 | Initial specification. |
| 0.3 | 2026-12-15 | The offer is removed when its code is redeemed or withdrawn, not after a wrong transaction code; a pre-authorized token always gets only the credential configurations of its offer (scopes enforced whatever `enforce_scope`); c_nonce taken atomically. |
| 0.2 | 2026-12-13 | Aligned with the implementation: one project per offer and VC settings policy, transaction code delivery and `tx_code_required`/`tx_code_length`, offer holds the code, anonymous access only with `anonymous_client_id`, display localization order, display fields kept on update. |
