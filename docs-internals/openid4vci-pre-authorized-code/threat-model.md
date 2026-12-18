# OpenID4VCI Pre-Authorized Code Threat Model

This model covers creating pre-authorized credential offers, redeeming their codes at the token endpoint, and
the wallet display metadata of credential configurations.

## Overview

An issuer backend that has identified a user creates an offer for them; the user's wallet redeems the
offer's code for an access token and then a credential that describes the user, without signing in. The code
is a bearer secret worth a credential, so its creation is an authorization decision on the user, and its
redemption must resist guessing, replay and races.

Cross-cutting concerns covered elsewhere: client authentication at the token endpoint, access token signing
and validation, holder proof and DPoP at the credential endpoint, the security middleware and the
organization-unit authorization service. They are trust inputs here.

## Scope

This model covers:
- `POST /openid4vci/pre-authorized-offers`;
- the `urn:ietf:params:oauth:grant-type:pre-authorized_code` grant at `POST /oauth2/token`, including
  anonymous access;
- `GET /openid4vci/credential-offer/{id}` for offers created here;
- the display fields of credential configurations and their emission in issuer metadata.

Out of scope (see the referenced companion models):
- the credential endpoint, holder binding and SD-JWT signing (OpenID4VCI issuance);
- client authentication and token issuance in general (OAuth);
- permission evaluation and organization-unit policies ([hierarchical permissions](../hierarchical-permissions/spec.md));
- sending the transaction code by SMS or email ([transaction code delivery](../tx-code-delivery/threat-model.md)).

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted
    W[Wallet]
    U[User]
  end
  subgraph Issuer [issuer backend, separate trust domain]
    B[Issuer backend]
  end
  subgraph Trusted [trust boundary]
    MW[Security middleware]
    OA[Offer API]
    TE[Token endpoint + grant handler]
    CS[(Runtime store: code digests, offers)]
    AZ[OU authorization]
    US[User service]
  end
  B -->|HTTPS, bearer token org:vc:issue| MW --> OA
  OA --> AZ
  OA --> US
  OA --> CS
  B -.->|QR code or link, transaction code out of band| U
  U --> W
  W -->|HTTPS, offer id| OA
  W -->|HTTPS, code + tx_code| TE
  TE --> CS
```

### Components

| Component | Task |
| --- | --- |
| Offer API | Validates the request, authorizes the caller on the user's organization unit, creates the code, the transaction code and the offer, audits the attempt. |
| Code store | Keeps code records under the SHA-256 digest of the code, with a TTL; `Take` reads and deletes atomically. |
| Grant handler | Takes the record, checks client binding and transaction code, counts failures, builds the token. |
| Pre-auth middleware | While `anonymous_client_id` is set: drops a stale non-Basic `Authorization` header and sets the anonymous wallet client on pre-authorized requests that carry no client credentials. |
| Credential configuration service | Validates display fields before they are stored and emitted to wallets. |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Issuer backend | Identifies users and creates offers for them. | `org:vc:issue` (or `org`, `system`) with `ouId` |
| Wallet | Redeems a code and requests the credential. | None, or a wallet application client |
| User | Receives the offer link and the transaction code. | N/A |
| Administrator | Manages credential configurations and their display. | `system:vc:*` / `org` |

#### Entitlement matrix

| Actor | Create offer | Redeem code | Change display |
| --- | --- | --- | --- |
| Issuer backend in the user's unit | [Yes] | [No] | [No] |
| Issuer backend in another unit | [No] | [No] | [No] |
| Wallet holding code and transaction code | [No] | [Yes] | [No] |
| Administrator | [No] unless it also holds `vc:issue` | [No] | [Yes] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Runtime store | Holds code records and offers with a TTL. Its `Take` reads and removes a key in one operation, so only one caller gets a record. |
| `golang.org/x/text/language` | Parses and canonicalizes BCP 47 locales. |
| Channel to the user | The issuer's own way to show the QR code and send the transaction code. |

## Threats and mitigations

### Out-of-scope interactions and risks

- Theft of the access token after redemption: bounded by DPoP and holder proof at the credential endpoint.
- Compromise of the issuer backend's client secret: handled by client authentication; the blast radius is the
  backend's organization unit, see [01].

### Interactions

#### [01]: Create an offer

**Description**

The backend posts the user and credential configurations. The middleware requires `vc:issue`; the service
requires it again on the user's organization unit, then creates and stores the code.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Issuer backend | Security middleware | Code store, offer store |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant B as Issuer backend
  participant O as Offer API
  participant Z as OU authorization
  participant S as Runtime store
  B->>O: POST pre-authorized-offers (bearer, user_id, ids, tx_code)
  O->>Z: IsActionAllowed(vc:issue, user's OU)
  O->>S: Save(digest(code), record) and Save(offer id, offer)
  O->>B: 201 offer, deep link, tx_code (no-store)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The response holds the code and, unless the server sent it by SMS or email, the transaction code. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Bearer access token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `vc:issue` on the user's organization unit | Membership policy: token `ouId` must equal the user's unit. |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Elevation of Privilege] | A backend issues a credential describing a user of another unit, impersonating them to relying parties. | [No] | The service checks `vc:issue` on the user's unit after resolving the user; `vc:issue` is not an inheritance action. Covered by unit and end-to-end tests. |
| 2 | [Information Disclosure] | The endpoint reveals which user ids exist in other units. | [No] | Unknown and forbidden users return the same `400 invalid_request` and description. |
| 3 | [Elevation of Privilege] | A credential-configuration administrator issues credentials to arbitrary users. | [No] | Issuing needs `vc:issue`, separate from `vc:create`; the old mapping to `vc:create` is removed. |
| 4 | [Denial of Service] | Large bodies or many configurations exhaust memory or the store. | [No] | Body read up to 64 KiB, at most 16 configurations, duplicates removed, records expire with the offer lifetime (`code_ttl_seconds` or the VC settings' `codeTtlSeconds`, at most 30 days). |
| 5 | [Information Disclosure] | Codes or transaction codes leak through caches, logs or the store. | [Partial] | `Cache-Control: no-store`; code records are keyed by the code digest and hold only a digest of the transaction code; audit events carry no code, transaction code or offer id. The offer served by reference holds the code in the runtime store until the code is redeemed or withdrawn, which removes it, or expires; see residual risks. |
| 8 | [Elevation of Privilege] | An offer mixes credential configurations of several projects so one project's PIN policy covers another's credentials. | [No] | All configurations of an offer must belong to one project; its VC settings govern the offer and the redemption. |
| 6 | [Repudiation] | A backend denies creating an offer. | [No] | `credential_offer.create` records actor, outcome, and on success the user and configurations. |
| 7 | [Tampering] | A `client_id` binds the code to a non-wallet application. | [No] | The client must resolve to a wallet application. |

#### [02]: Redeem a code

**Description**

The wallet posts the code and, when requested, the transaction code. The handler takes the record atomically,
checks client binding and transaction code, and builds the token.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Wallet | Pre-auth middleware | Code store, token builder |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant W as Wallet
  participant T as Token endpoint
  participant S as Runtime store
  W->>T: grant_type=pre-authorized_code, code, tx_code
  T->>S: Take(digest(code))
  alt wrong tx_code under the limit
    T->>S: Save(record with FailedAttempts+1)
    T->>W: 400 invalid_grant
  else valid
    T->>W: 200 access token (subject = user, scopes = handles)
  end
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | Possession of the code, and the transaction code when requested; optional client | |
| Accessibility | [Public] | |
| Authorization and Access Control | Client binding when the offer named a client | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Spoofing] | Guessing a code. | [No] | 256 random bits. |
| 2 | [Spoofing] | Brute-forcing the transaction code, including with parallel requests. | [No] | `Take` is atomic, so a transaction code is compared only by the request holding the record and every comparison is counted; a parallel request that finds the record taken is refused without a comparison. The code is withdrawn after the project's `txCodeMaxAttempts` (at most 10) or `tx_code_max_attempts` (3 by default). At the default, a 4-digit code gives at most a 0.03% chance per offer. |
| 3 | [Tampering] | Replaying a redeemed code, or two wallets racing for it. | [No] | `Take` deletes before the token is built; only one request obtains the record. |
| 4 | [Spoofing] | Another client redeems a code bound to a wallet. | [No] | The code is withdrawn and the request fails. |
| 5 | [Spoofing] | A stale access token sent as `Authorization: DPoP` is taken as failed client authentication. | [No] | While `anonymous_client_id` is set, the middleware drops non-Basic `Authorization` on pre-authorized requests; client authentication with Basic still applies. Without it the request fails client authentication. |

#### [03]: Resolve an offer by reference

**Description**

The wallet fetches the offer from the deep link's `credential_offer_uri`.

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Information Disclosure] | Someone who sees the QR code fetches the offer and redeems a code that has no transaction code. | [No] | The offer id is 256 random bits and expires with the code. Without a transaction code the link is a bearer credential by design (OpenID4VCI 1.0 section 4.1.1); the guide tells issuers to request one unless the link reaches only the user. See residual risks. |

#### [04]: Store and emit wallet display

**Description**

Administrators set display fields that every wallet renders.

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | Script or CSS injection through colors or URIs rendered by wallets or the console. | [No] | Colors must be hexadecimal; images must be absolute `https` URIs with a host and no user information; text lengths are bounded. |
| 2 | [Denial of Service] | Oversized metadata. | [No] | At most 64 localizations; names 256, descriptions 1024, URIs 2048 characters. |

## Security Review Checklist

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | See [01] and [04]. |
| 2 | Are rate limits in place where necessary? | [Partial] | Per-code attempt limit; no endpoint-wide rate limit, as elsewhere in the server. |
| 3 | Are permissions defined on least privilege? | [Yes] | Dedicated `org:vc:issue`. |
| 4 | Is authorization validated at API and service layers? | [Yes] | Middleware and service both check. |
| 5 | Are proper isolations in place between components? | [Yes] | Issuance is bounded to the token's organization unit. |
| 6 | Have default credentials been changed? | [N/A] | |
| 7 | Has the implementation followed best-practice guidelines? | [Yes] | OpenID4VCI 1.0, RFC 6749, OWASP. |
| 8 | Are secrets kept out of the source tree? | [Yes] | |
| 9 | Was a security-focused code review conducted? | [Yes] | The race in transaction-code counting was found and fixed with atomic `Take`. |
| 10 | Is SAST conducted? | [Yes] | golangci-lint with gosec: no findings. |
| 11 | Is SCA conducted? | [N/A] | No new dependency; `golang.org/x/text` was already a module dependency. |
| 12 | Is DAST conducted? | [No] | End-to-end tests only. |
| 13 | Are audit logs generated for critical functionality? | [Yes] | `credential_offer.create` and `token.issue`. |
| 14 | Do audit logs record old and new versions of configuration? | [N/A] | |
| 15 | Are data in transit and at rest encrypted? | [Partial] | TLS in transit; code records keyed by digests, transaction codes stored as digests; the offer holds the code until the code is redeemed, withdrawn or expires. |
| 16 | Are sensitive values stored in a secret store? | [N/A] | No long-lived secret. |
| 17 | Is personal data kept out of logs? | [Yes] | Only the user id in audit events. |
| 18 | Have users been given instructions for secure usage? | [Yes] | OpenID4VCI guide, security section. |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose defined? | [Yes] | Issuing a credential the issuer vouches for. |
| 2 | Is data minimization applied? | [Yes] | The record holds the user id and handles only; claims are read at issuance. |
| 3 | Is personal data stored securely? | [Yes] | Short-lived runtime records. |
| 5 | Is access need-to-know? | [Yes] | Bounded to the organization unit. |
| 6 | Are retention requirements considered? | [Yes] | Records expire after `code_ttl_seconds`. |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Offer without transaction code | Whoever sees the link first gets the credential. | Mitigated by default: `tx_code_required` is `true`, so every offer carries a transaction code. An operator may set it to `false` (`txCodeRequired` in the VC settings). | Keep it on unless the link reaches only the user. |
| Code readable in the runtime store | The stored offer holds the code until the code is redeemed or withdrawn, so a reader of the runtime store could redeem it in that window. | Needed to serve the offer by reference, and kept after a wrong transaction code so the user can try again; removed at redemption or withdrawal. | Restrict access to the runtime store; keep offer lifetimes short; request a transaction code. |
| No endpoint-wide rate limit | Many offers or redemption attempts are bounded per code, not per caller. | Same as other endpoints. | Rate limit at the gateway. |

## Appendix

- References: OpenID4VCI 1.0 sections 4.1.1, 6.1, 12.2.4, 12.3; RFC 6749; RFC 9449.
- Sample request: see the OpenID4VCI guide, Pre-Authorized Code Offers.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-12 | Initial threat model. |
| 0.3 | 2026-12-15 | The stored offer is removed when the code is redeemed or withdrawn. |
| 0.2 | 2026-12-13 | Aligned with the implementation: the stored offer holds the code, one project per offer, attempt limit from the VC settings, middleware active only with `anonymous_client_id`, `tx_code_required`. |
