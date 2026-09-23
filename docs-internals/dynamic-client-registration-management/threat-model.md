# Dynamic Client Registration Management Threat Model

This model covers the client configuration endpoint (`/oauth2/dcr/register/{client_id}`) and the single authorization rule that governs it: the caller must hold the system permission. The endpoint is derived from RFC 7592 but is not a conforming implementation of it. RFC 7592 authorizes management with a per-client `registration_access_token` and returns it, together with a `registration_client_uri`, in the registration response. ThunderID issues neither and authorizes every management request with the system permission instead, so a client written against RFC 7592 cannot manage its own registration here.

Throughout this model, "the system permission" means the application permission each operation requires: `system:app:view` to read, `system:app:update` to update and `system:app:delete` to delete. Each is also satisfied by its parent, `system:app`, or by the root `system` permission. These are the same permissions the application management API requires for the same operations. They are bounded by organization unit: the application component checks the caller's organization unit against the application's on read, update and delete, so a caller reaches only the applications in the organization unit its token names, and an application in another organization unit is reported as not found. The root `system` permission is the exception: it reaches applications in every organization unit.

## Overview

The client configuration endpoint lets a caller read, replace and delete the registration of an OAuth client. It is reachable from the public internet and is authorized by an administrative caller holding the system permission. In this phase there is no per-client credential: a registered client cannot manage itself, and the registration response carries no management token or configuration URI.

The endpoint resolves any OAuth client by its identifier, not only clients that were registered through the registration endpoint, so an application created through the management API or the Console can also be read, replaced or deleted here. This grants nothing new: the system permission already authorizes the same operations through the application management API. Applications defined as declarative resources are refused on update and delete by the application component, as they are on its own API.

That single rule is the largest fact in this model, and it cuts both ways. It removes a whole class of threats, because there is no durable per-client credential to leak, replay, rotate, expire or confuse with an access token, and no client-side credential handling to get wrong. It also concentrates risk: the administrative credential is now the only thing standing between a caller and every dynamically registered client.

What makes this area security-relevant is that the endpoint modifies OAuth client configuration. A caller who can change a client's redirect URIs can redirect that client's authorization codes to itself, and a caller who can delete a registration can deny service to a working integration. The key security-relevant behaviors are therefore that the permission check runs before anything else, that it is the only path to the operation, and that an update cannot rewrite the identity or credentials of the registration it replaces.

Cross-cutting concerns covered elsewhere: issuance and validation of the administrative access token, client authentication at the token endpoint, client secret storage, and the dynamic client registration endpoint itself. These are referenced here as trust inputs, not re-analysed.

## Scope

This model covers:
- Read, update and delete interactions at the client configuration endpoint
- The authorization decision at the endpoint, which is the system permission check
- Disclosure of registered client metadata through the endpoint
- The consequences of scoping management to administrative callers only

Out of scope (see the referenced companion models):
- Issuance, lifetime, revocation and protection of the administrative access token that carries the system permission, owned by the platform authorization and token models
- Client secret generation and storage, owned by the client credential model
- Authorization of the initial registration request, owned by the dynamic client registration model

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted
    ADM[Administrative caller]
    ATT[Attacker]
  end
  subgraph Trusted [trust boundary]
    CFG[Client configuration<br/>endpoint]
    AUTHZ[Authorization:<br/>system permission]
    SVC[Registration service]
    APP[(Application record)]
  end
  ADM -->|HTTPS + access token<br/>with system permission| CFG
  ATT -->|HTTPS, no or<br/>insufficient credential| CFG
  CFG --> AUTHZ
  AUTHZ --> SVC
  SVC -->|resolve, replace, delete| APP
```

### Components

The endpoint owns no storage. It translates protocol metadata, decides authorization, and delegates state changes to the application record.

| Component | Task |
| --- | --- |
| Client configuration endpoint | Accepts read, update and delete requests per client. Extracts the client identifier from the path. |
| Authorization | Checks the system permission on the request's security context. This is the whole decision: there is no second path and no per-client credential. It runs before the client is resolved. |
| Registration service | Translates RFC 7591 metadata to and from the application model. Resolves the client on every operation. Carries client identity forward across an update so a metadata change cannot reissue credentials. |
| Application record | The single owner of registered client state. Security-relevant because it holds the redirect URIs and grant types that govern the client's OAuth behavior. |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Administrative caller | An operator or service holding an access token with the system permission | Manage any registration |
| Registered client | A dynamically registered OAuth client | None at this endpoint. It holds no credential that authorizes management of its own registration |
| Attacker without credentials | An unauthenticated party probing the endpoint | None |
| Attacker holding a non-administrative token | A party holding a valid platform access token that lacks the system permission, for example an ordinary OAuth client's token | None at this endpoint |

#### Entitlement matrix

| Actor | Read a registration | Update a registration | Delete a registration | Manage every registration |
| --- | --- | --- | --- | --- |
| Administrative caller | [Yes] | [Yes] | [Yes] | [Yes] |
| Read-only administrative caller (`system:app:view` only) | [Yes] | [No] | [No] | [No] |
| Registered client | [No] | [No] | [No] | [No] |
| Attacker without credentials | [No] | [No] | [No] | [No] |
| Attacker holding a non-administrative token | [No] | [No] | [No] | [No] |

There is no per-client row. Permissions split management by operation, so a caller can be limited to reading, and the organization unit check confines a caller to the registrations in its own organization unit. Within that organization unit, a caller holding an operation's permission can perform it on every registration, and a caller holding the root `system` permission can perform it on every registration in the deployment, which is the source of threat 8. The application component narrows update and delete one step further: it refuses to update or delete an application that holds permissions the caller does not, so a caller cannot take control of a client more privileged than itself.

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| System permission check | The endpoint's only authorization decision. Its correctness, and the integrity of the security context it reads, are prerequisites for every operation here. Owned by the platform authorization model. |
| Administrative access token | Carries the system permission to the endpoint. Its issuance, lifetime and revocation are owned by the platform token models, not by this feature. |
| Application component | Persists and deletes registered client state. Enforces its own validation on replacement. Owned by the application lifecycle model. |
| TLS termination | All interactions are HTTPS. Bearer token usage per RFC 6750 depends on it. Owned by the deployment. |

## Threats and mitigations

### Out-of-scope interactions and risks

- Theft of an administrative access token from outside this endpoint, or weaknesses in how it is issued, stored or revoked. Owned by the platform authorization and token models. The consequence of such a theft for this endpoint is in scope and recorded as threat 8.
- Theft of a client secret, or its use at the token endpoint. Owned by the client credential model.
- Whether the initial registration should be open or authorized. Owned by the dynamic client registration model.
- Redirect URI matching during an authorization flow. This model covers who may change a redirect URI; the authorization endpoint model covers how a stored URI is then honored.
- How the server later uses the URIs a registration carries. `jwks_uri` is fetched by the shared JWKS resolver, which rejects a URI that is not SSRF-safe and caps the document at 1 MB. `backchannel_logout_uri` is validated by the inbound client component, including the optional rejection of private hosts, and is owned by the back-channel logout model. Both checks run on update exactly as on registration, because an update reaches the same application component validation. This model records only that an update is a path to set them, as threat 18.

### Interactions

#### [01]: Read client registration

**Description**

An administrative caller retrieves a client's currently registered metadata. The endpoint checks the system permission, then the service resolves the client and returns its metadata. The client secret is omitted because it is stored as a hash and cannot be recovered from what is stored.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrative access token | Client configuration endpoint, registration service | Registered client metadata |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Administrative caller
  participant E as Configuration endpoint
  participant A as Application record
  C->>E: GET /oauth2/dcr/register/{client_id}<br/>Authorization: Bearer access token
  E->>E: Check system permission
  E->>A: Resolve client_id
  A-->>E: Client, or not found
  E->>A: Read registered metadata
  A-->>E: Metadata
  E-->>C: 200 with metadata<br/>(no client_secret)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Medium] | Registered client metadata is mostly configuration. It reveals a client's redirect URIs and grant types, which is useful reconnaissance for an attacker. The optional `contacts` field holds email addresses of the people responsible for the client, which are personal data (see Privacy considerations). |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | Bearer token usage requires it per RFC 6750 |
| Authentication | An access token carrying the system permission | |
| Accessibility | [Public] | Reachable from the internet; authorization is administrative |
| Authorization and Access Control | The system permission is required. The check precedes client resolution, so an unauthorized caller learns nothing about which clients exist. | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Information Disclosure] | An unauthenticated party, or a party holding an ordinary platform access token without the system permission, reads a registration and learns its redirect URIs, grant types and contacts, which is reconnaissance for a redirect-hijack or impersonation attempt. | [No] | The system permission is required and is the only path to the operation. A caller without it gets 401 with a `WWW-Authenticate` challenge, and the service is never called. Covered by unit tests for an unauthenticated caller and for a caller holding an unrelated scope, both asserting the service is not invoked. |
| 2 | [Information Disclosure] | Probing the endpoint with arbitrary client identifiers reveals which clients exist. | [No] | The permission check runs before client resolution, so an unprivileged caller receives 401 for every identifier and cannot distinguish a registered client from an unregistered one. The 404 for an unknown client is reachable only by a caller that already holds the system permission and could read every registration anyway. |
| 3 | [Information Disclosure] | The client secret is returned on read and captured from logs, proxies or client-side storage. | [No] | The secret is stored as a hash, which the platform can verify against but cannot reverse, so the response cannot contain it. This is also a deliberate deviation from the RFC 7592 example response, recorded in the specification. |
| 15 | [Information Disclosure] | A read response is stored by an intermediary or browser cache and later served to someone else, disclosing the registration's metadata. | [No] | The read response is sent with `Cache-Control: no-store` and `Pragma: no-cache`, as are the registration and update responses (#6345). Covered by a handler unit test asserting both headers. |

#### [02]: Update client registration

**Description**

An administrative caller replaces a client's registered metadata. The endpoint authorizes as in [01], then the service resolves the client and carries the client identifier, client secret, owning organization unit and application type forward from the existing registration before applying the replacement. A `client_id` in the body that contradicts the path is rejected, and a `client_secret` in the body is verified against the stored hash and rejected on mismatch. Localized variants of the human-readable fields are replaced rather than merged, so a variant the request omits does not survive the update.

Besides redirect URIs and grant types, an update can change several fields that weaken a client's security posture: `token_endpoint_auth_method` (including moving a confidential client to `none`), `require_pushed_authorization_requests`, `dpop_bound_access_tokens`, `scope`, the ID token and UserInfo signing and encryption algorithms, `jwks` and `jwks_uri`, and `backchannel_logout_uri`. Token lifetimes, claim mappings, ACR values and authentication flow assignment are not registration metadata: an update carries them forward from the stored client unchanged. PKCE enforcement is not a field either, but it follows a change of client type: moving to `none` turns it on, and moving a public client to a secret-based or `private_key_jwt` method turns it off, as registration would derive it. An update that keeps the client type keeps the stored PKCE setting, including one an operator enabled for a confidential client. Every field an update can change is still governed by the single administrative gate, so threat 8 covers the downgrade of any one of them.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrative access token, submitted client metadata | Client configuration endpoint, registration service | Registered client metadata, client identifier, client secret |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Administrative caller
  participant E as Configuration endpoint
  participant A as Application record
  C->>E: PUT /oauth2/dcr/register/{client_id}<br/>Authorization: Bearer access token<br/>new metadata
  E->>E: Check system permission
  E->>E: Reject body client_id<br/>that contradicts the path
  E->>A: Resolve client_id
  A-->>E: Existing client
  E->>E: Carry forward identifier, secret,<br/>organization unit, type
  E->>A: Replace metadata
  A-->>E: Updated record
  E-->>C: 200 with updated metadata<br/>(client_secret only when this update issued one)
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | The interaction writes the redirect URIs and grant types that govern the client's OAuth behavior. Unauthorized modification is the highest-impact threat in this area. |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | An access token carrying the system permission | |
| Accessibility | [Public] | |
| Authorization and Access Control | As [01]. Additionally, client identity and credentials are carried forward by the server, not accepted from the request. | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 4 | [Tampering] | A caller without the system permission adds an attacker-controlled redirect URI to a registration, then harvests authorization codes issued for that client, resulting in account takeover for that client's users. | [No] | The system permission is required before the request reaches the service, so an unauthorized update never touches the record. This is the highest-impact threat in this area and the reason the endpoint is administrative rather than open to the client. Covered by unit tests asserting an unauthorized caller cannot invoke the update. |
| 5 | [Tampering] | An update silently reissues the client identifier or client secret, breaking a working integration or invalidating credentials the client still holds. | [No] | The existing identifier and organization unit are set explicitly on the replacement, and no secret is supplied to storage, which is what preserves the stored one. A `client_secret` in the request body is only ever compared against the stored hash, never written, so no submitted value can become the client's credential. The application type is left empty so the immutable existing type is inherited. Covered by a unit test asserting client identity is preserved across an update. The one exception is threat 5a. |
| 5a | [Tampering] | An update moves the client from `none` or `private_key_jwt` to a secret-based authentication method, which issues a new client secret. A caller that sends `none` and then a secret-based method, for example by mistake, leaves the integration holding a secret that no longer works. | [Yes] | Residual by design. A client that adopts a secret-based method without already holding a secret needs one, so the application component issues it, as it does on registration. The new secret is returned once, in the response to that update, and is never readable afterwards. An update that keeps a secret-based method issues nothing and preserves the stored secret. The public documentation states which method changes issue a secret. The secret is issued and stored when the application record is replaced, before the localized variants are written (threat 9). If that later write fails, the request returns a server error without the secret, and a retry with the same secret-based method issues nothing because the client now holds one. The stored secret is hashed and cannot be read back, so the issued secret is lost and the client cannot authenticate with it. Recovery is to regenerate the secret through the application management API. Tracked below. |
| 6 | [Tampering] | Because the update is a full replacement per RFC 7592, a caller that omits a field it did not intend to change silently wipes it, for example dropping a redirect URI or a set of contacts from a working registration. | [Yes] | Residual by design. RFC 7592 specifies replacement rather than merge, and ThunderID follows it: fields absent from the request are not retained, except for the identity fields listed above and the client name, which is inherited when omitted. Bounded because the caller is administrative and the previous value is recoverable only from a backup, not from logs. The public documentation states explicitly that an update replaces metadata in full. What is not bounded is reconstructing an erroneous overwrite afterwards, tracked below as the audit residual. |
| 6a | [Tampering] | An update silently keeps a localized variant the caller intended to remove, so a name, logo, terms or policy URI the operator believes it deleted keeps rendering to users in that language. A stale localized `logo_uri`, `tos_uri` or `policy_uri` can point at a host the operator no longer controls. | [No] | The i18n store upserts, so writing the new variants alone would merge them into the stored ones. The update therefore clears the stored variants of every localizable field before writing the new set, which makes variants follow the same replace semantics as the rest of the metadata. This includes a `logo_uri`, `tos_uri` or `policy_uri` the request omits entirely: the field is removed from the record and its variants are cleared with it, so no stale localized URI survives. The client name is the one exception, because an update that omits it inherits the stored name, so it keeps the translations of that name too. Covered by unit tests asserting an omitted variant is cleared. |
| 7 | [Denial of Service] | A caller submits repeated updates, or a large metadata payload, for example thousands of `redirect_uris` or `contacts` or very long strings, to exhaust server resources or bloat the stored record that every later authorization request for the client loads. | [Yes] | Residual. There is no rate limit specific to this endpoint, no cap on the request body size, and no cap on the number of entries in a list field. Bounded because the caller must hold the system permission, which narrows the surface to administrative callers, and each request replaces a single record. ThunderID applies no request rate limiting at any endpoint, so rate limiting is a platform-wide deployment concern: operators should rate limit and cap request body size at the edge. A body size cap and per-field entry limits in the endpoint itself are tracked below. |
| 8 | [Elevation of Privilege] | An attacker who obtains one administrative access token gains full control of every dynamically registered client it reaches at once: it can rewrite every client's redirect URIs, widen every client's grant types, and delete every registration. A token with an application permission reaches every client in its organization unit; a token with the root `system` permission reaches every client in the deployment. There is no per-client credential, so nothing scopes the damage to a single client. | [Yes] | Residual, and the defining trade-off of this phase. Accepted rather than eliminated. Four things bound it. The organization unit check confines a token without the root permission to its own organization unit. The system permission check is the single, uniform gate, so there is no weaker secondary path to compromise. The administrative token is already a high-value platform credential, protected, issued and audited accordingly by the platform token models, rather than a new credential type minted per registrant and handled by client software of unknown quality. Normal access token lifetime and revocation apply to it, so a suspected compromise is remediated by revoking one token rather than by re-registering every affected client. The alternative, a durable per-client credential, would have scoped a single leak to a single registration but would have put one long-lived credential in the hands of every registrant, and the leak of any one of them could not be revoked individually. Tracked below. |
| 9 | [Tampering] | An update leaves the registration in a partially applied state, for example new metadata written while its localized variants are not. | [Yes] | Residual. The application record and its localized variants live in separate stores and are not written in one transaction. The application record is replaced first, then the stored variants are cleared and the new ones written. If clearing or writing fails, the request returns a server error but the record already holds the new metadata, while the variants are either the old ones or missing. Unlike registration, which compensates by deleting the created application, the update does not restore the previous record. Narrowed in three ways: every validation, including of the localized URI variants, runs before any write; the identity fields cannot be lost, because they are carried forward on the replacement itself (threat 5); and repeating the same update converges to the intended state. A transaction spanning both stores, or a compensating restore, is tracked below. |
| 9a | [Tampering] | Two administrative callers update the same client concurrently, and one update silently overwrites the other, or the two interleave so the registration ends with one caller's application fields and the other caller's localized variants. | [Yes] | Residual by design. RFC 7592 defines no precondition mechanism for an update, and the endpoint does not support one (no `ETag` or `If-Match`), so the last write wins. The application record and its localized variants are written in separate steps with no transaction or lock spanning both (threat 9), so two overlapping updates can also leave a mix: the application fields of one and the localized variants of the other. Bounded because both callers are administrative and each request is fully validated, and repeating the intended update restores a consistent registration. Recovering the overwritten state relies on the audit residual (threat 14). |
| 10 | [Information Disclosure] | An administrative caller recovers a client secret it does not hold by submitting candidate secrets to the update endpoint and watching which one is accepted, since a matching secret is answered differently from a mismatched one. | [Yes] | Residual, and accepted. The check is required by RFC 7592 section 2.2, and any conforming implementation of it is distinguishable in this way. Bounded on two counts. The caller must already hold the system permission, which authorizes rewriting or deleting the registration outright, so guessing the secret yields less than the access it presupposes. The secret is stored hashed with a work factor, so each guess costs a verification rather than a comparison against recovered plaintext. Repeated guessing is not easy to detect, though: a mismatch is answered with the same `invalid_client_metadata` error as any other invalid field and is logged only at debug level, and, because the request is rejected before it reaches the application component, it produces no audit event (threat 14). There is no per-client attempt limit. Operators should rate limit at the edge, as for threat 7. A distinct event for a secret mismatch is tracked below. |
| 11 | [Spoofing] | A submitted `client_secret` is treated as authentication, letting a caller that knows a client's secret but lacks the system permission perform an update. | [No] | The permission check runs first and is the only authorization decision at the endpoint. The secret comparison is metadata validation, not authentication: it can cause a request to be rejected, never to be authorized. A caller without the system permission is rejected with `401` before any secret is examined. |
| 16 | [Information Disclosure] | An update that issues a new secret (threat 5a) returns it in a response that an intermediary or browser cache stores, and the secret is later read from that cache. | [No] | The update response, like the registration response that also carries a secret, is sent with `Cache-Control: no-store` and `Pragma: no-cache`, as RFC 6749 section 5.1 requires for a response that carries a credential (#6345). Covered by handler unit tests asserting both headers on registration and update. |
| 17 | [Information Disclosure] | A server error during an update or delete returns internal detail, such as a store error or stack trace, to the caller. | [No] | A server-side failure from the application component is mapped to the generic `server_error` response and logged with its error code only. Client errors are mapped to the RFC 7591 error codes. |
| 18 | [Tampering] | An update points a URI the server later calls, `jwks_uri` or `backchannel_logout_uri`, at an internal service, so that client authentication or every logout for the client makes the server send a request to it. | [Yes] | Configuration-dependent residual. Mitigated in the default configuration. An update runs the same validation as registration, through the same application component. `jwks_uri` must be `https` and is fetched only through the SSRF-safe JWKS resolver with a 1 MB size cap. `backchannel_logout_uri` is validated by the inbound client component, which rejects a URI naming a private host while `server.allow_private_addresses` is `false`, the default. This mitigation holds only with that rejection on. A deployment that sets `server.allow_private_addresses` to `true` accepts a private host, the back-channel logout client has no separate guard when it connects, and every logout for the client then posts a logout token to that internal destination. That configuration is a residual risk the operator accepts by enabling it. See the out-of-scope list above for the owning models. |

#### [03]: Delete client registration

**Description**

An administrative caller removes a registration. The endpoint authorizes as in [01], then the service resolves the client and deletes the underlying application record. Afterwards the client no longer resolves, so every later request for it returns 404. Deletion goes through the same application component operation as the application management API, so it revokes what the client issued and what was issued to it as a subject, and publishes an application delete audit event (threats 14 and 19).

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Administrative access token | Client configuration endpoint, registration service | Registered client, and the client's ability to participate in OAuth flows |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant C as Administrative caller
  participant E as Configuration endpoint
  participant A as Application record
  C->>E: DELETE /oauth2/dcr/register/{client_id}<br/>Authorization: Bearer access token
  E->>E: Check system permission
  E->>A: Resolve client_id
  A-->>E: Existing client
  E->>A: Delete registration
  A-->>E: Deleted
  E-->>C: 204 no content
  C->>E: Any later request for the same client
  E->>A: Resolve client_id
  A-->>E: Not found
  E-->>C: 404
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Deletion is irreversible through this endpoint and removes a working integration |
| Communication medium | [M-NT] | |
| Transport security | [TLS] | |
| Authentication | An access token carrying the system permission | |
| Accessibility | [Public] | |
| Authorization and Access Control | As [01] | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 12 | [Denial of Service] | A caller without the system permission deletes a registration, breaking a working integration and denying service to that client's users. | [No] | The permission check precedes the service call, so an unauthorized delete causes no state change. Covered by the handler unit tests, which assert the service is not invoked for an unauthorized caller. |
| 13 | [Denial of Service] | A registration is deleted and a later request acts on a client that no longer exists, or on a different client that has reused the identifier. | [No] | The service resolves the client on every operation, so a deleted client resolves to nothing and every operation returns 404. Client identifiers are randomly generated rather than sequential, so reuse is not a practical concern. Covered by unit tests for an unknown client on read, update and delete. |
| 14 | [Repudiation] | A registration is deleted or rewritten with no record of who did it, leaving no way to distinguish a legitimate administrative action from a compromise. | [Yes] | Partly mitigated. An update and a delete go through the application component, which publishes an application update or delete audit event naming the acting principal, the target application and the outcome, so a change can be attributed to an administrative caller. Two gaps remain. The event records no previous value, so what an update overwrote cannot be reconstructed from it (threat 6). A read is not audited, so access to a registration's metadata, including `contacts`, leaves only an access log entry. See checklist items 13 and 14, and threat 8. Tracked below. |
| 19 | [Elevation of Privilege] | A registration is deleted because the client is compromised, but tokens already issued to it remain valid, so the attacker keeps access until they expire. | [Yes] | Configuration-dependent residual. Mitigated in the default configuration. Deletion here calls the same application component operation as the application management API. Deleting the inbound client revokes what the client issued, and deleting its entity revokes what was issued to it as a subject, so the client's artifacts are rejected from the moment of deletion. This holds only while token revocation is on (`oauth.token_revocation.enabled`, `true` by default). A deployment that turns it off keeps the access tokens already issued to the client valid until they expire, as they would after a deletion through the application management API. That configuration is a residual risk the operator accepts by disabling revocation, bounded by the access token lifetime. |
| 19a | [Elevation of Privilege] | A registration is updated to remove a grant type or a redirect URI because the client is compromised, but tokens already issued to it remain valid until they expire. | [Yes] | Residual by design. An update narrows what the client can obtain next and revokes nothing already issued, because most updates do not warrant revocation. An operator who needs to cut off a compromised client immediately deletes it, or regenerates its secret through the application management API, which revokes what the old secret issued. Bounded by the access token lifetime. |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Partial] | The client identifier comes from the request path and is used only as a lookup key. Submitted metadata passes the same validation as registration. A `client_id` in the body that contradicts the path is rejected, as is a `client_secret` that does not match the issued secret. There is no cap on the request body size or on the number of entries in a list field (threat 7). Responses that carry client metadata are sent with `Cache-Control: no-store` (threats 15 and 16). |
| 2 | Are rate limits in place where necessary? | [No] | No endpoint-specific rate limit. Bounded because a caller must hold the system permission. Operators should rate limit at the edge. See threat 7. |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Partial] | The endpoint reuses the application management permissions rather than introducing a new one, which avoids a new credential type, and requires a separate permission per operation, so a caller can be limited to reading. The organization unit check confines a caller to the registrations in its own organization unit, except with the root `system` permission, which reaches every organization unit. It is not least privilege with respect to the managed clients: within the reach of a permission, there is no way to scope a caller to one client. This is the accepted trade-off recorded as threat 8. |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [N/A] | API only; there is no user-facing surface in this feature. Authorization is enforced server-side on every request. |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Partial] | The endpoint owns no storage and delegates state changes to the application component. It introduces no new credential that could be replayed elsewhere. Within the feature itself there is no isolation between registrations: one administrative credential reaches all of them. See threat 8. |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | No third-party components and no default credentials introduced. |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | RFC 7592 for the protocol and RFC 6750 for Bearer token usage, including the `WWW-Authenticate` challenge on an unauthorized request. |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | No credentials introduced into the tree. Test fixtures use clearly non-secret placeholder values. |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [Yes] | Authorization ordering and the update identity-preservation traps were reviewed during design and are covered by tests. The implementation was reviewed and merged in #5459. The gaps found while reviewing this model are recorded as residual risks. |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [Yes] | The repository lint gate includes static analysis and runs clean for this change. |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [Yes] | Repository-wide SCA applies. This change introduces no new dependencies. |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | Not performed for this feature. The API specification is published, so the endpoint is scannable if the project adopts API scanning. |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | A registration change or deletion publishes the application component's audit event, naming the acting principal, the target and the outcome. A read is not audited, and a rejected update that never reaches the application component, such as a `client_secret` mismatch, produces no audit event. Requests also appear in access logs with a trace identifier. Retention is left to the deployment. See threats 10 and 14. |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | The update audit event records who changed the registration and the outcome, not the previous or new values. Reconstructing what changed is not possible from logs. See threats 6 and 14. |
| 15 | Are data in transit and at rest encrypted? | [Yes] | All interactions are HTTPS. Registered metadata is stored by the application component under its existing storage protections; this feature adds no new storage. |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [Yes] | This feature introduces no credential of its own. The client secret is stored as a hash by the existing credential path. This feature verifies a submitted secret through that path and never reads or writes a credential. |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | No credential is logged. Registration logging masks the client name and records only error codes. The `contacts` email addresses are not logged. |
| 18 | Have users been given clear instructions for secure usage? | [Partial] | The public documentation states that management requires administrative authorization, that a client cannot manage its own registration, that an update replaces metadata in full, and that the client secret is absent from a read. Guidance on the blast radius of an administrative credential at this endpoint is not yet published. See threat 8. |

### Business impact and resilience

For an open-source component, most of these are shared with the operator who deploys it. Capture the project's defaults and recommendations here, and note what is left to the deployer.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | This feature adds no new stateful component and no new availability requirement. If the endpoint is unavailable, existing clients continue to function in OAuth flows; only administrative management of registrations is unavailable. Platform-level resilience is inherited from the deployment. |

Resilience details to record:
- High availability requirements: inherited from the deployment; the endpoint is stateless and adds no new coordination point.
- Disaster recovery requirements: no new state. Registered clients are recovered with the application data they already live in.
- Backups, frequency, and retention: no new storage introduced. Because an update is a full replacement and no previous value is retained, a backup of the application data is the only way to recover metadata overwritten in error.
- Health checks: no new dependency to probe.
- User banners: not applicable.

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Yes] | Repository-wide monitoring applies. This feature introduces no new dependency. |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [Partial] | The endpoint and its administrative authorization are documented. The production guidance below is not yet in the public documentation. |

### Production guidance

What an operator deploying this endpoint should know. To be carried into the public deployment documentation.

- The endpoint is on whenever dynamic client registration is on. Both are controlled by `oauth.dcr.enabled`, which is `true` by default, and there is no separate switch for management. A deployment that does not use dynamic client registration should set it to `false`.
- Every request needs an access token with the system permission. Issue that permission only to the operators and automation that manage clients, and treat such a token as able to rewrite or delete every client in its organization unit, or every client in the deployment for the root `system` permission (threat 8).
- Keep `server.allow_private_addresses` at `false`, the default, so a `backchannel_logout_uri` cannot name an internal host (threat 18).
- Rate limit the endpoint and cap the request body size at the edge (threats 7 and 10).
- An update replaces the registration in full. An overwrite made in error can only be recovered from a backup of the application data (threat 6).
- An update that moves a client to a secret-based method returns the new secret only on success. If it fails with a server error, the secret may already be issued and lost, and retrying the update does not issue another. Regenerate the secret through the application management API (threat 5a).
- Deleting a client here revokes the tokens issued to it only while token revocation is on (`oauth.token_revocation.enabled`, `true` by default). With it off, access tokens already issued to the client stay valid until they expire, so keep revocation on, or keep access token lifetimes short, if deleting a client must cut it off (threat 19). An update that removes a grant type or redirect URI revokes nothing, so to cut off a compromised client, delete it or regenerate its secret (threat 19a).
- Changes and deletions are audited through the application audit events, but reads are not and the events carry no previous value (threat 14). Keep the audit events and the access log fields that carry the trace identifier, request path and method for as long as incidents need to be investigated, and back up application data if an overwrite must be recoverable.

### Privacy considerations

The feature processes OAuth client configuration. The one field that can carry personal data is `contacts`, an optional list of email addresses of the people responsible for the client, supplied at registration or update.

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [Partial] | The purpose is defined: `contacts` is defined by RFC 7591 as the people responsible for the client, and is supplied by the registering party for that purpose. It is optional. The legal basis is deployment-dependent: the operator that processes the addresses determines and records it. |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | Only what the registering party chooses to submit is stored. The feature does not use the addresses, and shares them with no third party. |
| 3 | Is personal data stored securely? | [Yes] | Stored in the application record under the application component's existing storage protections. |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | No new processing. The field already existed for registration. |
| 5 | Is access to personal data granted on a need-to-know basis? | [Partial] | Only a caller holding the system permission can read `contacts` through this endpoint. That permission is not scoped to the field or to a client (threat 8). |
| 6 | Are data retention requirements considered? | [Yes] | The addresses are kept for as long as the registration exists and are not copied elsewhere by this feature. |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [Yes] | An update that omits `contacts` removes them (threat 6), and deleting the registration removes them with it. Copies in backups follow the deployment's backup retention. |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | Left to the deployment. |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Administrative credential reaches every registration | One administrative credential governs every dynamically registered client it reaches: every client in its organization unit, or every client in the deployment for the root `system` permission. A caller that obtains such a token can rewrite or delete all of them, with nothing scoping the damage to a single registration. | Accepted. The trade-off of scoping management to administrative callers, taken in exchange for issuing no durable per-client credential at all. Containment relies on the platform's existing protection, lifetime and revocation of administrative tokens. | Close it further with a scoped permission that names the registrations a caller may manage, or by reintroducing a per-client credential with individual revocation. (threat 8) |
| Configuration changes cannot be reconstructed, and reads are not audited | Changes and deletions are attributed through the application audit events, but the events record no previous value, so an erroneous or malicious overwrite cannot be reconstructed from them. Reads of a registration are not audited at all. | Open. Changes and deletions are attributed; reconstruction and read auditing are not available. | Record the changed fields, or the previous value, on the update event, and audit reads of a registration. (threats 6, 9a and 14, checklist items 13 and 14; tracking: #5591) |
| Update is not atomic across the application record and its localized variants | A failure while writing localized variants leaves the new record with old or missing variants, and the record is not restored. | Open. Every validation runs before any write, and repeating the update converges. | Write both stores in one transaction, or restore the previous record on failure, as registration does. (threat 9; tracking: TBD) |
| No request size or rate limit | The endpoint caps neither the request body size nor the number of entries in a list field, and has no rate limit. | Open for the size caps. Rate limiting is a platform-wide deployment concern, and operators should apply it at the edge. | Cap the request body size and the entries per list field in the endpoint. (threat 7; tracking: TBD) |
| Secret guessing is not distinguishable in logs | A `client_secret` mismatch on update returns the same error as any other invalid field and is logged only at debug level. | Accepted for the guess itself, which RFC 7592 makes possible. Open for detection. | Emit a distinct event for a secret mismatch, alongside the audit record. (threat 10; tracking: #5591) |
| Back-channel logout to internal hosts when private addresses are allowed | With `server.allow_private_addresses` set to `true`, an update can point `backchannel_logout_uri` at an internal host, and every logout for the client posts a logout token to it. | Accepted as a deployment choice. The default, `false`, rejects private hosts. | Keep the default unless a deployment needs private back-channel logout targets, and document the exposure in the deployment guidance. (threat 18) |
| Changing to a secret-based method issues a new secret | An update that moves a client from `none` or `private_key_jwt` to a secret-based method issues a secret, returned once in that response. | Accepted by design. Documented in the public documentation. | None. A client that adopts a secret-based method needs a secret. (threat 5a) |
| A failed update can lose an issued secret | The secret is stored with the application record before the localized variants are written. If that write fails, the error response carries no secret, a retry issues none, and the stored hash cannot be read back. | Open. Recoverable by regenerating the secret through the application management API. | Return the issued secret on a partial failure, or issue it only after every write succeeds. (threats 5a and 9; tracking: TBD) |
| Deleted client's tokens survive when revocation is off | With `oauth.token_revocation.enabled` set to `false`, deleting a client leaves its issued access tokens valid until they expire. | Accepted as a deployment choice. The default, `true`, revokes them on deletion. | Keep revocation on, or keep access token lifetimes short, where deleting a client must cut it off. (threat 19) |
| Full replacement drops omitted fields | An update replaces the registration in full, so a field the caller omits is removed. | Accepted by design. RFC 7592 specifies replacement, and the public documentation says so. | None beyond the audit residual above, which would make an erroneous overwrite reconstructable. (threat 6) |
| Concurrent updates: last write wins | Two concurrent updates of the same client are not detected, and the later one wins. | Accepted by design. RFC 7592 defines no precondition mechanism, and each write is a complete, validated registration. | None. Revisit if an `ETag` or `If-Match` precondition is added to the management APIs generally. (threat 9a) |
| Narrowing an update revokes nothing | An update that removes a grant type or redirect URI does not revoke tokens already issued. | Accepted by design. Delete, or secret regeneration through the application management API, revokes. | None. (threat 19a) |

## Appendix

- Sample requests and configurations: see the API specification for the endpoint and the public documentation for a worked read, update and delete sequence. The client configuration endpoint is registered together with the registration endpoint, so `oauth.dcr.enabled` (default `true`) turns both on or off. `oauth.dcr.insecure` governs only whether the initial registration request requires authorization and does not affect the client configuration endpoint, which always requires the system permission.
- References:
  - [RFC 7592](https://www.rfc-editor.org/rfc/rfc7592) OAuth 2.0 Dynamic Client Registration Management Protocol
  - [RFC 7591](https://www.rfc-editor.org/rfc/rfc7591) OAuth 2.0 Dynamic Client Registration Protocol
  - [RFC 6750](https://www.rfc-editor.org/rfc/rfc6750) OAuth 2.0 Bearer Token Usage
  - [spec.md](spec.md), and the diagrams under [assets/](assets)
  - Companion models, referenced as trust inputs: platform authorization, client credentials, dynamic client registration, authorization endpoint

## Change log

| Version | Date | Change |
|---|---|---|
| 1.0 | 2026-09-21 | Initial threat model. |
