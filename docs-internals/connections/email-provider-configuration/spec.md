# Email Provider Configuration Specification

- **Status:** Draft
- **Version:** 0.7
- **Related documents:** [Design discussion #3277](https://github.com/thunder-id/thunderid/discussions/3277), [Feature issue #5415](https://github.com/thunder-id/thunderid/issues/5415), [Feature issue #3276](https://github.com/thunder-id/thunderid/issues/3276)

## Summary

ThunderID sends email for account recovery, user invitation, magic link, and email OTP steps. It configured the mail server that carries them in a single `email.smtp` block in `deployment.yaml`. That block described one server for the whole deployment, was read once at startup, and kept its password in plaintext in a configuration file. A deployment could not send different mail through different servers, could not change a server without a restart, and could not keep its SMTP credential out of the file system.

This specification replaces that block with an **email provider**, a stored connection managed at runtime through the connections API and the Console, whose credential is encrypted at rest and masked on read. Each email step in a flow names the provider it sends through, or sends through the deployment's default email sender when it names none.

Email providers reuse the notification sender store that already backs SMS providers, and the connections API that already exposes them. Every provider is owned by exactly one organization unit, recorded when it is created. One provider type ships, an SMTP server, under the vendor name `email-smtp`. The vendor carries the channel in its name because the protocol alone does not identify the contract, since a carrier gateway that turns email into SMS speaks the same SMTP to a different channel.

Credentials for an outbound call are modelled separately from the transport that carries them. An outbound authentication package that stays neutral about the transport owns the authentication methods, their fields, and their validation, and serves those descriptors to a console so a method added later renders without a Console change. A binding per transport turns a resolved configuration into whatever that transport needs.

Removing the deployment block is a breaking change with no automatic migration. The block must be gone before the upgraded server starts, and the vendor that replaces it exists only on the upgraded build, so the provider is created after the upgrade rather than before it. Email stays unavailable until a provider exists and every flow that sends email names it. A deployment that cannot accept that interval declares the provider as a connection document, which loads at first boot.

## Architecture

An email provider is configured on one path and used on another. The connections service owns how a provider is configured. The notification service owns how it is stored and how mail is delivered through it. The outbound authentication model owns everything about the credential, on both paths.

```mermaid
flowchart LR
    OPERATOR["Operator<br/>Console or API client"]

    subgraph THUNDERID["ThunderID"]
        direction TB
        CONN["Connections Service<br/>the email-smtp vendor"]
        FLOWS["Flow Engine<br/>the email step"]
        AUTH["Outbound Authentication<br/>credential model"]
        NOTIF["Notification Service<br/>senders and delivery"]
    end

    STORE[("Notification sender store<br/>credentials encrypted")]
    SERVER["SMTP server"]

    OPERATOR -->|"configure a provider"| CONN
    OPERATOR -->|"select a provider<br/>on an email step"| FLOWS
    CONN -->|"sender"| NOTIF
    FLOWS -->|"send through<br/>the named provider"| NOTIF
    CONN -.-> AUTH
    NOTIF -.-> AUTH
    NOTIF --> STORE
    NOTIF -->|"mail"| SERVER
```

### Component responsibilities

| Component | Responsibility |
|---|---|
| Connections service | Own the configuration contract. It exposes the `email-smtp` vendor, maps its payload onto a sender and back, scopes every lookup to email senders, and describes the vendor's configurable options to a console. |
| Outbound authentication | Own the credential. It decides which methods exist, which fields each one takes, which values are secret, and how a configuration is validated, stored, and bound to a transport. |
| Notification service | Own the sender. It validates one on write, stores it, reports what references it, and resolves and dispatches through it at send time. |
| Flow engine | Name the provider an email step sends through, and turn a dispatch failure into a flow outcome. |
| Console | Render the provider form and the authentication section the server describes, and select a provider on an email step. |

The two paths meet only at the sender. The connections service never talks to a mail server, and the notification service never learns what a connection vendor is. Their only shared vocabulary is the sender and its property bag. The credential model is a dependency of both rather than a stage in either, because the same descriptors decide how a credential is validated on the configuration path and how it is presented on the delivery path.

Nothing in the architecture is new except the vendor and the credential model. Email providers are stored, listed, exported, and referenced through the paths the SMS providers already take.

## Detailed design

### Email providers as connections

An email provider is a notification sender of type `email` and provider `smtp`, surfaced through the connections API as the vendor `email-smtp`. No new table, service, or lifecycle is introduced. Creation, update, deletion, listing, usages, and declarative import all follow the paths the SMS vendors already take.

| Concern | Behavior |
|---|---|
| Vendor name | `email-smtp`, in the route, the flat list `type`, and the declarative document. |
| Stored provider | `smtp`. The vendor name exists for presentation alone. |
| Category | `email-provider`, alongside `identity-provider` and `sms-provider`. |
| Supported channel | `email`. Applied as the default on write, and rejected if set to anything else. |
| Owner | Exactly one organization unit, given as `ouId` when the provider is created. It has to exist and cannot change afterwards. Every notification sender has an owner, so an SMS provider is bound the same way. |
| Scoping | Every read, update, delete, and usages lookup matches on sender type **and** provider, so an email route cannot reach an SMS sender and a mismatch reports not found. |

The client factory dispatches on the sender type before the provider name, so a provider name can never resolve to a client of the wrong channel. A resolved client is asserted to the channel interface the caller wants, so a sender that is not an email client is refused rather than dispatched to.

### Outbound authentication

#### Package boundaries

`outboundauth` is the outbound counterpart to the inbound request authentication ThunderID already has. It stays neutral about the transport, and each binding lives in its own leaf subpackage that imports it and nothing else.

Binding shapes differ on purpose. `smtpauth` returns an `smtp.Auth`, a binding for HTTP would mutate a request, and a binding for client certificates would return a TLS certificate. A new transport brings its own signature rather than being forced through a common one.

Outbound transport hardening that is not authentication, such as the trust store, the TLS minimum version, egress proxying, and SSRF policy, stays out of the package.

#### Descriptors as the single source of truth

A method descriptor declares the method's discriminator, its console label, and its credential fields in render order. A field descriptor declares the property key its value is stored under, whether a value is required, whether the value is a secret, an optional enumeration or pattern, and the console label.

Adding a method means adding a descriptor. No other code enumerates methods or field names. Storage, validation, masking, declarative export, and the console form all derive from the table. The table is fixed at compile time, because there is no plugin system in the product and runtime registration would make the supported set depend on initialization order.

| Method | Fields | Notes |
|---|---|---|
| `none` | none | Sends no credentials. The default when the block is omitted. |
| `basic` | `username`, `password` (credential) | SMTP `AUTH PLAIN`. |

Field values are strings. A method needing a list encodes it in one value delimited by spaces, as OAuth scopes already are.

#### Storage

Authentication values live in the consumer's flat property bag under the reserved prefix `authentication_`. The prefix is deliberately longer than `auth_`, because the Twilio sender already stores a transport secret named `auth_token` that a shorter prefix would silently claim.

`authentication_type` is written even for `none`, so a reader can tell "authenticates nothing" from "was configured before outbound authentication existed". A field the resolved method does not declare is dropped rather than stored, which guarantees nothing reaches storage unencrypted by being named something the descriptors do not know. A secret is stored exactly as given, and every other value is trimmed. A blank value is skipped, matching how the sender services treat a missing property.

Consumers skip keys the package owns when walking their own properties, so a parser that warns about an unrecognized property does not warn about a field it has no reason to know.

#### Validation

Validation checks a configuration against its descriptor and against the set of methods the caller supports. It requires a known and permitted type, a value that is not blank for every required field, values within any declared enumeration or pattern, and no field the method does not declare. A method may then run rules the descriptors cannot express.

Policy that depends on the transport belongs to the caller. SMTP refusing to carry credentials over a plaintext connection is such a rule, and lives with the SMTP validation rather than in the model.

An unrecognized stored type is surfaced verbatim rather than downgraded to `none`, so validation rejects it with a descriptive message instead of silently authenticating with nothing.

#### Credential lifecycle

A credential field can be written but never read back. It is encrypted on construction, returned masked as `******`, and may be omitted on update to keep the stored value.

Carrying a stored credential over is conditional on its target being unchanged, meaning the authentication type, every non-secret authentication field such as the username, and the provider's host and port. Changing any of them, or setting the method to `none`, discards every stored credential, so the credential is never presented to a target the operator did not enter it for, and a later switch back cannot silently reuse a value the operator did not enter again. None of these properties is secret, so the comparison needs no decryption.

### SMTP provider configuration

| Field | Required | Contract |
|---|---|---|
| `ouId` | Yes, on create | ID of the organization unit that owns the provider. A create without it is refused with `MNS-1020`, an unknown unit with `MNS-1018`. On update, leaving it out keeps the owner and giving the current one is accepted, while any other is refused with `MNS-1019`. |
| `host` | Yes | Hostname of the SMTP server. |
| `port` | Yes | Integer in 1 to 65535. |
| `fromAddress` | Yes | Bare address used in the `From` header and as the SMTP envelope sender. A form carrying a display name is rejected. |
| `fromName` | No | Display name shown beside the address. Must not contain a line break. |
| `tls` | No | `none`, `starttls`, or `implicit`. Defaults to `starttls`. |
| `authentication` | No | An outbound authentication object. Omitting it means `none`, on update as much as on create. |

Port and TLS mode are typed at the API boundary even though the store holds every property as a string, because the conversion belongs there rather than in the public contract. Credentials are the deliberate exception. They travel in a discriminated object whose properties vary per method, which is what lets a new method ship without a schema change.

Every value is validated when the provider is written, not when an email is sent, so a malformed provider is rejected at configuration time rather than during a password reset. The client parses and validates the stored values again when it is constructed, and anything rejected there is a stored value that no longer parses.

Validation reads the supplied values alone. It does not resolve the host, open a connection, present the certificate chain, or try the credential, because a connect or send test is out of scope. A provider whose values are all well formed can therefore still fail against an unreachable server, an untrusted certificate, or a credential the server rejects, and that failure surfaces on the first dispatch.

#### Transport security

| Mode | Behavior |
|---|---|
| `starttls` | Connects in plaintext and upgrades with `STARTTLS`. If the server does not advertise the extension, the send fails. There is no plaintext fallback. |
| `implicit` | Dials TLS directly (SMTPS). |
| `none` | Sends in the clear. |

Both TLS paths require TLS 1.2 or later and verify the server certificate against the system trust store with the configured host as the server name.

An enabled authentication method cannot be combined with a transport security of `none`. The rule is enforced both when the provider is written and when the client is constructed, because a credential must never travel in the clear.

An omitted `tls` resolves to the secure default rather than to plaintext. An invalid value is passed to validation as given rather than coerced, so the write is rejected with a descriptive error and nothing is stored.

### Message construction and delivery

The client builds an RFC 5322 message with `From`, `To`, optional `Cc`, `Subject`, `Date`, `Message-ID`, `MIME-Version`, and a `text/html` or `text/plain` content type in UTF-8.

| Concern | Behavior |
|---|---|
| `From` header | The bare address when no display name is set. Otherwise the address rendered with its name, quoted and MIME encoded where needed, so a name carrying a comma, a quote, or characters outside ASCII still renders as one valid address. |
| Envelope sender | Always the bare from address, whatever the display name, so SPF and DMARC alignment are unaffected by setting a name. |
| `Subject` | Encoded with MIME Q encoding. |
| `Message-ID` | Random, with the from address' domain as its domain part, because receivers score messages without one as more likely to be spam. |
| BCC | Carried in the envelope only and never written as a header. |

#### Header injection

A value carrying a carriage return or line feed would end its header and let the rest be read as headers of its own, which is how a configured display name turns into an injected `Bcc`. Three checks close that gap.

- An address must parse as a bare address and must not contain CR or LF. The check runs before trimming, so the characters cannot be trimmed away.
- A subject carrying CR or LF is rejected.
- A display name carrying CR or LF is rejected, at write time and again at client construction.

A payload is also rejected when it has no recipient after trimming.

#### Connection handling

`net/smtp` sets no deadlines of its own, so a server that accepts the connection and then stalls would block the calling goroutine indefinitely. Two bounds apply. A dial timeout covers the TCP connection and, for implicit TLS, the handshake, and a session deadline covers the whole conversation after the dial.

| Stage | Bound |
|---|---|
| Dial | 30 seconds |
| Session | 60 seconds |

A failed `QUIT` does not fail the send, because the server has already accepted the data. The connection is closed by force when the graceful close did not succeed.

Resolved clients are not cached. Each dispatch reads the sender from the store and constructs a new client, so an update or deletion takes effect on the next dispatch, and there is no stale client to drop. The authenticator is built when the client is constructed, so it also lives for one dispatch. A method that has to acquire a token and reuse it across sends would need a cache outside the client, which this specification does not define.

### Provider selection in flows

The email executor gains a `senderId` node property naming the provider that step sends through. A step whose `senderId` is absent or blank sends through the default email sender, `defaultEmailSenderId` in the `notification` server-config section, read each time the step runs. A step that names a provider never falls back to the default, even when that provider does not resolve.

The property is declared as supported but **not** required. The shipped default flows declare their email steps with no `senderId` at all, because no provider can exist before installation. The declaration check rejects a required property that is absent or empty, so marking it required would make a fresh installation's own recovery and invite flows fail that check. Those steps send through the default email sender.

The SMS executor does mark `senderId` required, and nothing breaks, because no shipped default flow has an SMS step. The declaration check accepts any value that is not empty, so a `{{SENDER_ID}}` placeholder also passes it.

A `senderId` that is not a string fails the step with an error reporting the type mismatch. It is neither coerced nor treated as absent, and nothing is dispatched.

| Dispatch outcome | Flow result |
|---|---|
| No `senderId` and no default email sender, or a sender that does not resolve | A flow failure carrying "email provider not configured", recording that no email was sent. In a user onboarding or invitation flow, the failure also carries the invite link the email would have carried, for the administrator's screen that shows it instead; every other flow returns no link. |
| The provider cannot deliver the email | A flow failure carrying "email could not be delivered", recording that no email was sent. The cause is logged for diagnosis, and nothing about the provider is returned to the caller. In a user onboarding or invitation flow, the failure carries the invite link, as above. |
| Any other server failure, such as reading the sender or building its client | A server error. |
| Success | The step continues, recording that the email was sent. |

Both flow failures go to the step's failure path, so a flow can offer a fallback such as the invite link screen. A missing or unnamed provider is reported as a configuration problem. A step with neither its own provider nor a default email sender also logs a warning, including a best-effort step, which completes without sending. A provider that cannot deliver is a delivery problem whose cause is logged rather than described to the caller.

### Declarative configuration

A connection document gains the SMTP fields and a shared `authentication` block carrying the same shape of discriminator and properties that the REST API carries, so a declarative document and an API payload read the same and take the same mapping path.

A document names its owner with `ouId` or `ouHandle`, and one of them is required. The handle is resolved to its id when the document is loaded or imported, and when both are given the id wins, with a warning logged and no check that they agree. A document that names neither is refused: the server fails to load the file at startup, and an import item fails, a dry run included, with `MNS-1020`. An export writes `ouId`, not `ouHandle`.

Each secret field of the authentication block is externalized to a template variable whose path is derived from the method's descriptor rather than hardcoded, which is what keeps a new method from needing a change to the exporter. A field with an empty value is left out rather than exported as a blank variable, matching how an unset vendor secret is treated.

### Removal of the deployment SMTP configuration

The `email.smtp` block, its startup seeding path, the `system/email` package, and the Helm values that rendered the block and injected the SMTP password secret are removed. Nothing reads the block's contents, and nothing migrates it.

This is a breaking change. A deployment that has upgraded and configured no provider sends no email, and every feature that depends on email stops working. Email OTP, magic link, password recovery, and user invitation all fail.

#### Upgrade diagnostic

The configuration loader rejects unknown fields, so removing the block from the configuration model turns a leftover `email` block into a startup failure that names the unrecognized field. A deployment that upgrades without migrating does not start with email quietly broken. It does not start at all.

The error names the field rather than the remedy, so the remedy belongs in the documentation. Every document that instructs an operator to configure the block is rewritten around creating a provider and selecting it on each email step: the deployment configuration reference, the Kubernetes deployment path, the SMTP server guide, the Helm chart README and its values, and the account recovery walkthrough.

| Removed deployment property | Provider field |
|---|---|
| `host` | Host |
| `port` | Port |
| `from_address` | From address |
| `username` | The `basic` method's `username` |
| `password` | The `basic` method's `password` |
| `enable_start_tls` set to `true` | Transport security `starttls` |
| `enable_start_tls` set to `false` | Transport security `none` |
| `enable_authentication` set to `true` | Authentication method `basic`, which requires both `username` and `password` |
| `enable_authentication` set to `false` | Authentication method `none`, carrying neither legacy credential |

A block with a host but no username becomes a provider that sends no credentials, rather than one that claims to authenticate with nothing to present. Implicit TLS and the display name have no equivalent in the removed block.

One legacy combination has no direct equivalent. A block with `enable_authentication` set to `true` and `enable_start_tls` set to `false` maps to a credential over a plaintext transport, which AC2.4 refuses. Such a deployment resolves it before it creates the provider, either by enabling TLS on the mail server and choosing `starttls` or `implicit`, or by dropping the credential and choosing authentication `none`.

The migration is to create a provider from the existing settings, naming the organization unit that owns it in `ouId` because the removed block had no owner, select it on every flow with an email step, and then remove the block and the Helm values.

### Data model

An email provider is a row in the existing notification sender store, with type `email` and provider `smtp`. The `NOTIFICATION_SENDER` table gains one column, `OU_ID VARCHAR(36) NOT NULL`, which holds the owning organization unit for every sender, SMS providers included. It carries no index.

| Property key | Secret | Contract |
|---|---|---|
| `host` | No | Hostname. |
| `port` | No | Port, stored as a decimal string. A zero or absent port is stored as no property rather than as port 0, so validation reports it as missing. |
| `from_address` | No | Bare address. |
| `from_name` | No | Display name. Absent when blank, so clearing it on update drops the property. |
| `tls` | No | Resolved mode. A value that does not parse is rejected before it is stored. |
| `supported_channels` | No | `email`. Defaulted on write. |
| `authentication_type` | No | Method discriminator, written even for `none`. |
| `authentication_<field>` | Per descriptor | One key per declared field of the resolved method. |

Secret properties are encrypted on construction and decrypted only on the delivery path. The read path rebuilds the response from the value map that is already masked rather than decrypting again, so a secret cannot be read back in plain text through the API.

### API

#### Vendor metadata

`GET /connections/meta` returns the server's description of each connection vendor's configurable options, as a list. Without a filter it describes every registered vendor, and `?vendor={vendor}` narrows the list to that vendor without changing its shape, so a caller reads one response format either way. Only authentication is described today, namely the methods a vendor supports, in the order a console should offer them, and the fields each one takes.

The vendor is an optional query parameter rather than a path segment at `/connections/{vendor}/meta`, which would need registering per vendor, would shadow an instance whose identifier is literally `meta`, and could not describe every vendor in one call. An unregistered vendor named by the filter is a client error. A registered vendor with no configurable choice, such as Twilio, reports an empty method list.

Each method's fields are an ordered array rather than a keyed object, because a JSON object's keys are serialized in sorted order, which would put a password above the username it belongs under with no way for the server to express render order.

The supported set is read from the SMTP binding, the same source the sender validation reads, so the API cannot advertise a method the server would reject.

#### Provider endpoints

| Endpoint | Behavior |
|---|---|
| `GET /connections?category=email-provider` | List email provider instances in the flat connection list. |
| `POST /connections/email-smtp` | Create a provider. The body names its organization unit in `ouId`, and a body without it is refused. |
| `GET /connections/email-smtp/{id}` | Read a provider with its credentials masked. |
| `PUT /connections/email-smtp/{id}` | Replace a provider. `ouId` may be left out, which keeps the owner, or has to equal the current one. An omitted credential field keeps the stored value while the method is unchanged. An omitted `authentication` object resolves to `none` and discards the stored credential. |
| `DELETE /connections/email-smtp/{id}` | Delete a provider. |
| `GET /connections/email-smtp/{id}/usages` | List the resources that reference the provider. |

Existing connections API authorization applies. A response always carries a concrete `authentication` object, so a console select always has a value to bind to. Every provider response and every entry of the flat connection list carries `ouId`.

A flow that references a provider reports its usage as restricting deletion, so the provider cannot be deleted while a flow still sends through it.

#### Errors

| Code | Status | Condition |
|---|---|---|
| `CON-1011` | New | The `vendor` parameter does not name a registered connection vendor. |
| `CON-1012` | New | The payload names an authentication method this deployment does not implement. The error description directs the caller to `GET /connections/meta` for the supported methods. |
| `MNS-1017` | New | An email dispatch named no provider. |
| `MNS-1018` | New | The `ouId` given for a notification sender names no existing organization unit. A client error. |
| `MNS-1019` | New | An update names a different organization unit than the notification sender has. A client error. |
| `MNS-1020` | New | A notification sender is created, or a declarative document is loaded or imported, with no `ouId` or `ouHandle`. A client error. |
| `MNS-5001` | New | The email provider could not deliver an email. A server error. |
| `FET-1038` | Reused | An email step ran without a usable provider. The code previously reported that the deployment email service was not configured, and its message changes to name the provider. |
| `FET-1146` | New | An email step's provider could not deliver the email. |

A payload naming an unimplemented method is the caller's mistake and is reported as a client error, distinct from a genuine failure to build a property, which is a server fault. Property validation failures are reported as an invalid request with the specific rule that failed.

### UI

#### Creating a provider

The custom connection wizard gains an **Email Provider (SMTP)** card, tagged as a message sender on the email channel, beside the identity provider and SMS gateway cards.

![Connection type step of the custom connection wizard, with the Email Provider (SMTP) card selected and described as delivering email through your own SMTP server, alongside the OpenID Connect Provider, OAuth 2 Provider, Trusted Token Issuer and SMS gateway cards.](assets/connection-type-listing-step.png)

The wizard creates the provider in the organization unit of the signed-in user, taken from the `ouId` claim of the Console's token, and sends it as `ouId` on create only. It never sends it on update.

The wizard then collects a name for the connection.

![Details step of the wizard, with a required Connection name field holding "Custom email provider", a suggested name beneath it, and Back and Continue actions.](assets/connection-name-collection-step.png)

The configure step carries Host, Port, From address, Sender name, and Transport security, followed by the Authentication section.

| Field | Console behavior |
|---|---|
| Host | Required text. |
| Port | Required number, defaulting to 587. Coerced to an integer in the payload rather than sent as a string. |
| From address | Required, validated against an address pattern. |
| Sender name | Optional. |
| Transport security | Select over STARTTLS, Implicit TLS (SMTPS), and None, defaulting to STARTTLS. |

![Configure step of the wizard, noting that secrets are stored write only, with Host, Port defaulted to 587, From address, Sender name and Transport security defaulted to STARTTLS, each carrying hint text, above the Authentication section and its method select.](assets/connection-details-collection-step.png)

#### Authentication section

The section is rendered entirely from the vendor metadata. Nothing in the Console enumerates methods or field names, so a method added on the server appears without a Console change. A vendor that advertises no methods renders no section, which is how a provider with a fixed vendor credential contract opts out.

Server supplied labels are either plain text or an i18n template pattern. A pattern whose key has no locale entry falls back to the raw field name, so a method the Console has no translation for is still identifiable rather than blank.

A credential field renders as a masked field. It is blanked when the stored value loads, stays locked until the operator chooses to replace it, and is omitted from the payload while blank. The mask exists only for display and is never sent back.

#### Editing a provider

A stored provider opens on a General tab carrying its connection identifier for copying and an Organization unit card showing the owner's handle and id, above the same fields the configure step collected. The owner cannot be edited. An omitted credential keeps the stored value, as the update endpoint describes.

![General tab of a stored email provider named Custom email provider and marked Configured, with a Quick copy panel holding the connection identifier above a Connection details panel carrying the connection name, host and port.](assets/connection-edit-page.png)

#### Selecting a provider on a flow step

The email executor's property panel gains an **Email Provider** select listing the configured providers. With no providers configured, the select is disabled and a warning explains that a provider must be created first.

![Flow builder with a Send Email step selected and its Execution Properties panel open, showing an Email Template select set to OTP Verification above an Email Provider select set to Custom email provider.](assets/flow-email-provider-selection.png)

#### Assigning a provider automatically

When at least one provider exists, the Console fills in any email step that names none, whether the step comes from a template or from a flow opened in the builder. It takes the first configured provider even when several exist, and the operator can switch it in the property panel. A flow created from a template in the flow create wizard is saved with the provider already filled in. A flow opened in the builder changes in the builder only, and the assignment persists when the operator saves.

This departs from the SMS and IDP executors, which assign only when exactly one matching connection makes the choice unambiguous. Filling in a provider keeps the step sending even when no default email sender is set.

#### Flagging a step with no provider

An email step whose `senderId` is absent, blank, or still the unresolved template placeholder is flagged in flow validation. Because of automatic assignment, this happens in practice only while no provider exists.

It is an **error**, so the Console does not save the flow until the step names a provider, matching the SMS and IDP executors. A step that cannot send is a broken flow, and the property panel already shows the operator how to fix it. On a fresh installation, this means the shipped recovery and invite flows cannot be saved from the Console until a provider exists. The check runs only in the Console. The server still accepts the declaration, as AC6.4 states.

The check covers both the absent property and the placeholder. This is stricter than the SMS and IDP rules, which only require a value and so pass on the placeholder.

![Flow builder with the Send Email step outlined in red and carrying an error badge, the Notifications panel open on its Errors tab reporting that the email executor has no email provider selected and that one must be selected so the step can send, and the Save action disabled.](assets/flow-no-email-provider-error.png)

### Configuration

The feature removes configuration rather than adding it. There is no configuration section for email providers at deployment level or at runtime. A provider is a stored resource, created through the API, the Console, or a declarative document.

### Scope exclusions

This specification does not define the following.

- Email providers other than SMTP, such as a vendor HTTP API provider.
- Automatic migration of a removed `email.smtp` block.
- A connect or send test action on a provider.
- Outbound transport hardening that is not authentication, such as trust store configuration, egress proxying, or SSRF policy.
- Delivery retries, queuing, or bounce handling.
- Describing anything but authentication through the vendor metadata endpoint.

## Requirements

### R1. Email providers managed at runtime

**Requirement:** An operator can configure the mail server ThunderID sends through at runtime, without a restart or a configuration file.

**Acceptance criteria:**

- **AC1.1:** Given an authorized operator, when a provider is created through the Console or the connections API, then it is stored and immediately usable without a restart.
- **AC1.2:** Given a stored provider, when it is listed by category or read by identifier, then it appears as an `email-smtp` connection in the `email-provider` category.
- **AC1.3:** Given a stored provider, when it is updated or deleted, then the change takes effect on the next dispatch without a restart.
- **AC1.4:** Given a provider a flow still references, when deletion is attempted, then the referencing resources are reported and the deletion is refused.
- **AC1.5:** Given a create request with no `ouId`, when it is submitted, then it is refused with `MNS-1020` and nothing is stored.
- **AC1.6:** Given a create request whose `ouId` names no existing organization unit, when it is submitted, then it is refused with `MNS-1018` and nothing is stored.
- **AC1.7:** Given a stored provider, when an update names a different organization unit than the one the provider has, then it is refused with `MNS-1019`, and when the update leaves `ouId` out or gives the current one, then it is accepted and the owner is kept.
- **AC1.8:** Given an organization unit that owns a provider, when its deletion is attempted, then it is refused with `OU-1006`.

### R2. Credentials protected at rest and in transit

**Requirement:** A provider credential is never stored in the clear, returned to a caller, or sent over an unencrypted connection.

**Acceptance criteria:**

- **AC2.1:** Given a provider created with a credential, when it is read through any API path, then the credential is masked and never returned in plain text.
- **AC2.2:** Given a stored credential, when an update names the stored authentication method, leaves its non-secret fields such as the username and the provider's host and port unchanged, and omits the credential field, then the stored value is kept.
- **AC2.3:** Given a stored credential, when the update changes the authentication method, sets it to `none`, omits the `authentication` object entirely, or changes a non-secret authentication field, the host, or the port, then the stored credential is discarded rather than carried over.
- **AC2.4:** Given an enabled authentication method and a transport security of `none`, when the provider is written, then it is rejected, and given the same combination already stored, when the client is constructed, then it is refused.
- **AC2.5:** Given a field the resolved method does not declare, when it is supplied, then it is not written to storage.

### R3. Transport security that does not silently degrade

**Requirement:** A provider connects under the transport security it declares, or fails.

**Acceptance criteria:**

- **AC3.1:** Given a transport security of `starttls` and a server that does not advertise the extension, when a send is attempted, then it fails rather than sending in plaintext.
- **AC3.2:** Given a transport security of `implicit`, when a send is attempted, then the connection is dialed over TLS with no upgrade step.
- **AC3.3:** Given either TLS mode, when the connection is established, then TLS 1.2 or later is required and the certificate is verified against the configured host.
- **AC3.4:** Given an omitted transport security value, when the provider is stored, then it resolves to `starttls` rather than to plaintext.
- **AC3.5:** Given an unrecognized transport security value, when the provider is written, then it is rejected with the permitted values named.

### R4. Configuration validated where it is configured

**Requirement:** A provider whose configured values are malformed is refused when it is configured, not when a user needs the email. Validation covers the supplied values alone and never reaches the mail server.

**Acceptance criteria:**

- **AC4.1:** Given a missing host, a port outside 1 to 65535, or a missing or malformed from address, when the provider is written, then it is rejected with the failing rule named.
- **AC4.2:** Given a from address that carries a display name, when the provider is written, then it is rejected.
- **AC4.3:** Given a supported channel other than `email`, when the provider is written, then it is rejected, and given no supported channel, then `email` is applied.
- **AC4.4:** Given an authentication method missing a required field, when the provider is written, then it is rejected naming the field.
- **AC4.5:** Given a stored provider whose values no longer parse, when its client is constructed, then construction fails rather than producing a client that cannot deliver.
- **AC4.6:** Given well formed values naming an unreachable server, an untrusted certificate, or a credential the server rejects, when the provider is written, then it is accepted, because configuration never contacts the server, and the failure is reported on the first dispatch instead.

### R5. No header injection through configured or rendered values

**Requirement:** No configured or rendered value can end a message header and start one of its own.

**Acceptance criteria:**

- **AC5.1:** Given a display name containing a carriage return or line feed, when the provider is written, then it is rejected.
- **AC5.2:** Given a recipient address containing a carriage return or line feed, when a send is attempted, then it is rejected before any header is built, including when the characters surround otherwise trimmable whitespace.
- **AC5.3:** Given a subject containing a carriage return or line feed, when a send is attempted, then it is rejected.
- **AC5.4:** Given a display name containing a comma, a quote, or characters outside ASCII, when the message is built, then the `From` header carries one valid quoted and encoded address.
- **AC5.5:** Given BCC recipients, when the message is built, then they appear in the envelope only and in no header.
- **AC5.6:** Given a payload with no recipient after trimming, when a send is attempted, then it is rejected.

### R6. Provider selection per email step

**Requirement:** Every email step sends through the provider it names, or through the default email sender when it names none.

**Acceptance criteria:**

- **AC6.1:** Given an email step with no `senderId` and a default email sender set, when it runs, then the email is sent through the default email sender.
- **AC6.2:** Given an email step naming a provider that does not resolve, when it runs, then the step reports that no email provider is configured rather than a delivery failure.
- **AC6.3:** Given an email step naming a resolvable provider, when the provider cannot deliver the email, then the step fails with "email could not be delivered" and takes its failure path, the cause is logged, and nothing about the provider is returned to the caller.
- **AC6.4:** Given a shipped default flow whose email step names no provider, when the flow is loaded or saved, then the declaration is accepted and the step sends through the default email sender at execution.
- **AC6.5:** Given an email step with no `senderId` and no default email sender, when it runs, then nothing is dispatched, a warning is logged, and the step reports that no email provider is configured, or completes without sending when it is best effort.

### R7. Channel isolation across senders

**Requirement:** A sender configured for one channel cannot be reached or dispatched through as another.

**Acceptance criteria:**

- **AC7.1:** Given an SMS sender's identifier, when it is requested through an email vendor endpoint, then it reports not found.
- **AC7.2:** Given an email sender's identifier, when it is passed to an SMS dispatch, then it is refused as the wrong sender type.
- **AC7.3:** Given a sender whose type and provider do not pair, when a client is requested, then the factory refuses it rather than constructing a client of the other channel.

### R8. Authentication methods described by the server

**Requirement:** A console renders the authentication methods a deployment supports without being built against them.

**Acceptance criteria:**

- **AC8.1:** Given a registered vendor, when its metadata is requested with the vendor filter, then the response lists that vendor alone, with its supported methods and their fields in render order and credential fields marked.
- **AC8.2:** Given an unregistered vendor named by the filter, when metadata is requested, then it is a client error.
- **AC8.3:** Given a vendor whose credentials are a fixed contract, when its metadata is requested, then it reports an empty method list and the Console renders no authentication section.
- **AC8.4:** Given a method the Console has no translation for, when the form renders, then the raw field name is shown rather than a blank label.
- **AC8.5:** Given a payload naming a method the deployment does not implement, when it is submitted, then it is refused as a client error whose description directs the caller to the metadata endpoint.
- **AC8.6:** Given a new authentication method added to the descriptor table, when a vendor supports it and the transport binding carries it, then it becomes storable, validatable against its descriptors, exportable, and renderable with no Console change and no schema change. The binding that presents it to a transport, and any rule the descriptors cannot express, are the method's own code.
- **AC8.7:** Given no vendor filter, when metadata is requested, then every registered vendor is described, in the same list shape a filtered request returns.

### R9. Declarative parity

**Requirement:** A provider expressed as a declarative document behaves identically to one created through the API.

**Acceptance criteria:**

- **AC9.1:** Given a declarative connection document with SMTP fields and an authentication block, when it is imported, then it takes the same mapping and validation path as the equivalent API payload. A document that names neither `ouId` nor `ouHandle` is refused, and the server fails to load it at startup.
- **AC9.2:** Given a stored provider, when it is exported, then its SMTP fields, its `ouId`, and its authentication block are rendered and every populated credential field is externalized to a template variable.
- **AC9.3:** Given a credential field with no value, when the provider is exported, then no variable is emitted for it.

### R10. Deliberate migration off the deployment configuration

**Requirement:** A deployment upgrading past this change is told what broke and how to fix it, rather than silently losing email.

**Acceptance criteria:**

- **AC10.1:** Given a deployment still carrying an `email.smtp` block, when it starts, then startup fails naming the unrecognized `email` field, and no implicit provider is created from the block.
- **AC10.2:** Given a deployment with no provider, when a flow that depends on email runs, then the step reports that no email provider is configured.
- **AC10.3:** Given the removed block's properties, when they are mapped through the documented migration, then every property has an equivalent provider field, and a block with a host but no username becomes a provider that sends no credentials. The documented migration also names the organization unit the provider belongs to, because a provider is created with an `ouId`.
- **AC10.4:** Given a block with `enable_authentication` set to `true` and `enable_start_tls` set to `false`, when it is migrated, then the documentation names the two remedies rather than a provider field, because the combination is refused by AC2.4.
- **AC10.5:** Given a document that instructed an operator to configure `email.smtp`, when this change ships, then it instructs the operator to create a provider and select it on each email step instead.
- **AC10.6:** Given the documented migration order, when each step is performed, then it is possible on the build it runs against, and the interval in which email is unavailable is stated rather than implied.
- **AC10.7:** Given a connection document of type `email-smtp` that names its organization unit with `ouId` or `ouHandle`, placed with the declarative resources before an upgrade, when the upgraded build first starts, then the provider exists without an API call. A document that names neither is refused and the server fails to start.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-09-19 | Initial specification for email providers as connections, the outbound authentication model, SMTP delivery, provider selection per step, and the removal of the deployment SMTP configuration. |
| 0.2 | 2026-10-09 | Aligned the credential carry-over, dispatch failure, and vendor metadata behaviour with the implementation. A stored credential carries over on update only while the authentication type, its non-secret fields, and the provider's host and port are unchanged. A dispatch failure other than a missing provider fails the step as a server error. The vendor on `GET /connections/meta` is an optional filter. |
| 0.3 | 2026-10-26 | Every email provider is owned by exactly one organization unit. `ouId` is required on create and immutable, a declarative document names its owner with `ouId` or `ouHandle`, `NOTIFICATION_SENDER` gains `OU_ID VARCHAR(36) NOT NULL`, and `MNS-1018`, `MNS-1019`, and `MNS-1020` report an unknown, changed, and missing owner. |
| 0.4 | 2026-11-09 | The flow create wizard fills in a template's email provider before it saves the flow, rather than leaving the assignment to the builder, as implemented in #6669. |
| 0.5 | 2026-11-21 | A failed email step returns the invite link only in user onboarding and invitation flows; other flows deliver their link by email only. |
| 0.6 | 2026-12-11 | A provider that cannot deliver fails the step with "email could not be delivered" and takes its failure path, rather than failing as a server error. |
| 0.7 | 2026-12-18 | An email step that names no provider sends through the default email sender. |
