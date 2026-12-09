# HTTP Email Provider Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [Use cases](use-cases.md), [Feature issue #7243](https://github.com/thunder-id/thunderid/issues/7243), [Email Provider Configuration specification](../email-provider-configuration/spec.md), [Notification Templates specification](../../notification-templates/spec.md), [Account Lock and Suspension specification](../../account-lock-and-suspension/spec.md). Design discussion: [#7252](https://github.com/thunder-id/thunderid/discussions/7252). Data-only email notifications, which build on this provider, have their own issue ([#7244](https://github.com/thunder-id/thunderid/issues/7244)) and design discussion ([#7254](https://github.com/thunder-id/thunderid/discussions/7254)). Earlier work: [#3276](https://github.com/thunder-id/thunderid/issues/3276), [#1933](https://github.com/thunder-id/thunderid/discussions/1933), [#3277](https://github.com/thunder-id/thunderid/discussions/3277).

## Summary

ThunderID sends email only through SMTP providers (`email-smtp`). Deployments that send email through an HTTP endpoint they run, such as an internal relay or a notification service that accepts only HTTP, or whose network doesn't allow outbound SMTP, can't use email steps in flows or email account-lock notices. Hosted email APIs, such as SendGrid, Mailgun, Postmark or Amazon SES, already work through `email-smtp`, since each also accepts SMTP; over HTTP each has its own request format, so it is reached through a relay that translates the request.

This specification adds an **HTTP email provider**, `email-http`, the email counterpart of `sms-gateway`. It carries its own URL, headers and credential, and sends each rendered email as one JSON `POST` request, through the request-building code the SMS gateway uses and the `httpauth` authenticator that sets the credential on each request.

The governing decision is that **the HTTP email provider follows the SMS gateway.** It has the SMS gateway's URL, headers and authentication, plus the email fields `fromAddress` and `fromName`, and it sends through the same request-building code. It differs where an email carries one-time codes and links, as [Differences from the SMS gateway](#differences-from-the-sms-gateway) lists, and in the body it builds.

Templates, the email step and the account-lock notifier don't change: they render the email as they do for SMTP, and only the provider that delivers it is new. No table or column is added.

## Architecture

```mermaid
flowchart LR
    ADMIN["Administrator"] -->|"/connections/email-http"| CONN["Connections service"]
    CONN --> STORE[("Notification sender store")]
    STEP["Email step or<br/>account-lock notifier"] -->|"Resolve"| RENDER["Template renderer"]
    RENDER -->|"subject and body"| STEP
    STEP -->|"EmailData"| SENDER["Notification sender service"]
    SENDER -->|"email, custom"| CLIENT["HTTP email client"]
    SENDER -->|"email, smtp"| SMTP["SMTP client"]
    SENDER -->|"message, custom"| SMS["SMS gateway client"]
    CLIENT --> SHARED["Shared HTTP request code<br/>httpauth, outbound client"]
    SMS --> SHARED
    SHARED -->|"POST, JSON"| EP["Relay or<br/>notification service"]
```

### Component responsibilities

| Component | Responsibility in this feature |
|---|---|
| Connections service (`internal/connection`) | Expose the `email-http` vendor: validate its fields, apply the existing credential rules on update, map it to a notification sender, map connection documents, and describe its authentication methods through `GET /connections/meta`. |
| Notification service (`internal/notification`) | Accept an email sender with provider `custom` (`validateEmailNotificationSender`, which the API and the declarative loader both use). Build the HTTP email client for type `email`, provider `custom`. Share the HTTP request code between it and the SMS gateway client. |
| Outbound authentication (`internal/system/outboundauth/httpauth`) | Reused: methods, validation, masking, and the authenticator that sets the credential on each request. Gains the HTTP connection's reserved header list, which the HTTP connection and the HTTP email provider both use; the HTTP connection's behaviour doesn't change. |
| Outbound HTTP client (`internal/system/http`) | Reused. The client factory the SMS gateway and the HTTP email provider use, with the 10 s timeout. The HTTP email provider uses `NewHTTPClientWithoutRedirects`, which refuses loopback, link-local, private, reserved and unspecified addresses at dial time unless `server.allow_private_addresses` is on, and never follows a redirect. |
| Template renderer, email executor, account-lock notifier | Unchanged. |
| Console | The HTTP email provider form, and the provider in the Send Email step's provider list. |

### Background

- **Email step outcome.** An email step names its template by handle in its `emailTemplate` property, renders it, and reports `emailSent` in the flow's response. An email step marked `bestEffort` completes with `emailSent: false` when the send fails, instead of failing the flow.
- **Client-initiated backchannel authentication (CIBA).** An approval request runs a flow, whose steps send the approval link to the user, so an approval email goes through an email step like any other (R1).
- **Account-lock notifier.** It sends the lock emails of the [Account Lock and Suspension specification](../../account-lock-and-suspension/spec.md), outside any flow, through the deployment's default email sender (`defaultEmailSenderId` in the notification server configuration). An HTTP email provider can be that sender. The notifier uses it for every user, whatever organization unit owns the provider; no sharing is needed.

## Detailed design

### HTTP email provider

An HTTP email provider is a notification sender of type `email` and provider `custom`, surfaced through the connections API as the vendor `email-http`. It follows the rules the Email Provider Configuration specification set for `email-smtp`. It is in the `email-provider` category, has one owning organization unit given as `ouId` on create, and lookups under `/connections/email-http` find only senders of type `email` and provider `custom`. Its usages block deletion while a flow uses it. Like every connection, it also has a `name` (required) and an optional `description`.

| Field | Required | Contract |
|---|---|---|
| `ouId` | Yes, on create | Owning organization unit, with the errors `email-smtp` uses: `MNS-1020` when it is missing, `MNS-1018` when it doesn't exist, and `MNS-1019` when an update changes it. |
| `url` | Yes | Absolute URL with scheme `http` or `https`, following the `sms-gateway`'s existing rule: with `basic`, `bearer` or `api_key` authentication it must use `https`, except to a loopback host (`localhost` or a loopback IP address), for local testing. A loopback host is reached only when `server.allow_private_addresses` is on, which it is not by default. No userinfo or fragment. |
| `httpHeaders` | No | Static headers in the `sms-gateway` format, `"Name: value, Name2: value"`, so a value can't contain a comma. A header can't appear twice or repeat one the authentication sets, a name must be a valid header name, and a value can't contain a control character other than tab. The header names the HTTP connection (the generic `http` connection vendor, `internal/connection/httpconnection`) reserves are refused: those that carry credentials (`Authorization`, `Proxy-Authorization`, `Cookie`, `API-Key`, `X-Api-Key`, `X-Auth-Token`, `X-Access-Token`), which belong in `authentication`, and those the HTTP client manages (`Content-Type`, `Content-Length`, `Host`, `Transfer-Encoding`, `Connection`, `TE`, `Trailer`, `Upgrade`, `Keep-Alive`, `Expect`). |
| `authentication` | No | An `httpauth` object: `none` (default), `basic`, `bearer` or `api_key`. |
| `fromAddress` | No | A bare address, as for `email-smtp`. When it isn't set, the request carries no sender and the receiving system chooses one. |
| `fromName` | No | Display name. Requires `fromAddress`. Must not contain a line break. |

Every request is a `POST` with a JSON body, so the provider has no method or content type field.

Without a credential, a plain `http` URL is accepted to any host, as for `sms-gateway`, so the one-time codes and links in the request then travel unencrypted. The email providers guide recommends `https` for every endpoint that isn't on the same host.

Reserving the credential header names keeps the common credential headers in `authentication`, where they are encrypted, masked on read, exported only as a variable, and never kept across a URL change. A header value is stored, returned and exported as written, so a secret under another header name isn't protected; the email providers guide (`docs/content/guides/notifications/email-providers.mdx`) directs it to `api_key` authentication, which accepts any header name. The URL is also stored as written: a key placed in its query string isn't protected, and the guide directs credentials to `authentication`.

The credential follows the existing outbound authentication rules that `sms-gateway`, `email-smtp` and every other connection with a stored credential use (`outboundauth.UpdateProperties`); this specification doesn't change them. A credential is encrypted when stored, returned masked as `******`, and may be left out on update to keep the stored one while the URL is unchanged. An update that changes the URL without a new credential is refused with `MNS-1006`.

An update replaces the provider: an omitted `fromAddress` or `fromName` is removed. The static headers follow the `sms-gateway`'s existing update rule: omitted headers are kept, and an empty `httpHeaders` clears them.

#### Differences from the SMS gateway

The request carries one-time codes and links, so the HTTP email provider is stricter than `sms-gateway` in these points. `sms-gateway`'s requests and validation rules don't change; [Changes to `sms-gateway`](#changes-to-sms-gateway) lists the three details that do.

| Point | `sms-gateway` | `email-http` |
|---|---|---|
| Methods | `GET`, `POST` | `POST` |
| Request encoding | `JSON`, `FORM` | `JSON` |
| Redirects | Refused only when authentication is set | Always refused |
| Static headers | No reserved names | The HTTP connection's reserved names refused, and no header twice |
| Failed send | Response body logged and returned in the error | Response body never parsed or logged |

### Request construction

The SMS gateway client's request-building code is moved into a shared helper in `internal/notification/client`, used by the SMS gateway client and the HTTP email client. It applies the `httpauth` binding and the static headers, and sends through a client from the outbound client factory with the same 10 s timeout. Each client chooses its HTTP client and builds its own body. The HTTP email client always uses the client without redirects and sends `Content-Type: application/json`.

The body is an envelope of the rendered email:

```json
{
  "from": {"address": "no-reply@example.com", "name": "Example"},
  "to": ["user@example.com"],
  "cc": [],
  "bcc": [],
  "subject": "Reset your password",
  "body": "<html>…</html>",
  "contentType": "text/html"
}
```

- `from` is left out when `fromAddress` is not set, and `name` when `fromName` is not set.
- `to`, `cc` and `bcc` are the recipients the step or the notifier put in the email, never a template value. `cc` and `bcc` are empty lists when there are none, which is always the case for today's callers; the fields are there for future ones. BCC recipients are part of the request, so the receiving system is responsible for keeping them out of the delivered message.
- `contentType` is the body's media type: `text/html` when the rendered email is HTML, as every shipped template is, and `text/plain` otherwise.
- The envelope is written by the JSON encoder, so no value in the subject or body can add, remove or change a field.
- An email with an empty subject or body fails before any request is sent.

The email providers guide (`docs/content/guides/notifications/email-providers.mdx`) states what the receiving system must do, since ThunderID can't check it:

- Answer `2xx` only when it has taken the email, and any other status when it hasn't. A `2xx` whose body reports an error counts as sent, because the body is discarded without being parsed.
- Ignore fields it doesn't know, so fields can be added without breaking receivers. The envelope carries no version field.
- Keep `bcc` recipients out of the delivered message.

### Delivery outcome

| Endpoint response | Result |
|---|---|
| Any `2xx` | Accepted. The response body is discarded without being parsed or logged. The step records `emailSent: true`. |
| `3xx` | Failure. The redirect isn't followed. The status code is logged. |
| `4xx`, `5xx`, timeout, refused connection or address, TLS failure | Failure. The status code or the cause is logged, without the response body or the URL. |

A failure follows the email step's existing rules for a failed send: the step fails as a server error, or completes with `emailSent: false` when the step is marked `bestEffort`. The provider doesn't retry. Retry behaviour, if added, belongs in the shared outbound client.

The send runs inside the flow request, so a slow endpoint holds the user for up to the 10 s timeout. The account-lock notifier keeps its existing behaviour: it sends in the background from a bounded queue, logs and drops a failed notice, and drops new notices when the queue is full, so a slow endpoint delays lock notices and, under a burst of lockouts, loses some. After a timeout the endpoint may already have taken the email, so a user who asks for another email can receive two, each with its own code or link. This is accepted, as for an SMTP server that times out after accepting. A retry would need a per-send identifier that receivers can de-duplicate on, which the envelope doesn't carry.

### Private endpoints

An internal relay often sits on a private address, such as an in-cluster service or a sidecar at `localhost`. The provider reaches it only when `server.allow_private_addresses` is on, and that setting lifts the private-address guard for every outbound request to a destination an administrator configures, such as identity providers and their key sets, notification providers and HTTP request steps, not only email. Destinations a client names, such as its key set URI or metadata document, stay guarded. When it is on, any administrator who can create connections in an organization unit can point them at internal addresses. This specification accepts that cost and adds no setting of its own. Allowing one destination without the global setting belongs to the deployment's general outbound request policy ([#5797](https://github.com/thunder-id/thunderid/discussions/5797)).

An internal relay can be reached over plain `http` when the provider has no credential; with a credential it needs `https`. Over `https`, its certificate must be trusted by the server's system trust store. A certificate authority per provider is left out to keep the first version small; the outbound client factory can already build a client with its own roots, so one can be added later.

### Internal contracts

| Type | Change |
|---|---|
| `notification/client` | Adds the HTTP email client for type `email`, provider `custom`, and a request helper shared with the SMS gateway client. The factory case for type `email` gains provider `custom`. |
| `notification` | `validateEmailNotificationSender` accepts provider `custom` and validates the provider's properties. |
| `connection` | The `sms-gateway` vendor's field checks and update rules (header merge and credential retention) move into helpers shared with `email-http`; `sms-gateway`'s rules don't change. |
| `outboundauth/httpauth` | Adds `IsReservedHeaderName`, holding the HTTP connection's reserved header list, which moves out of `internal/connection/httpconnection`. |

`EmailData` and the renderer's interfaces don't change.

### Changes to `sms-gateway`

Moving `sms-gateway`'s code into the shared helpers keeps its requests and validation rules. Three details change:

- Its transport errors no longer include the URL, whose query string may carry a key.
- A send stops when the flow request that started it is cancelled.
- An authentication error on create or update describes the rule that failed, instead of a generic description.

### Declarative configuration

A connection document gains the `email-http` type with the fields above and the shared `authentication` block. As for `sms-gateway` and `email-smtp`, each secret field of the block is exported as a variable whose value is supplied at import (see [value references](../../../docs/content/guides/declarative-configurations/value-references.mdx)). The URL and the headers are exported as written, so a document moved to another environment keeps the source environment's endpoint until it is edited.

### Audit

Creating, updating and deleting an HTTP email provider publish the notification sender audit events every sender publishes. A send publishes no audit event, as with SMTP.

### Scope exclusions

- Data-only email notifications ([#7244](https://github.com/thunder-id/thunderid/issues/7244)), which have their own specification.
- Methods other than `POST`, and form-encoded requests. A form-encoded envelope still wouldn't match a hosted API, whose field names differ (Mailgun takes form data, but with `from` as `"Name <addr>"` and separate `html` and `text` fields), so a relay would still be needed. Both can be added later without changing existing providers.
- Retries, queuing and delivery receipts.
- A payload written by the template author, for calling a vendor API in its own format. A relay maps the envelope to the vendor's format.
- Applying the HTTP email provider's stricter rules to `sms-gateway`, which is a separate change.
- Reaching one private destination without `server.allow_private_addresses`.
- A test-send action.

### Data model

No table or column changes. An HTTP email provider is a row in `NOTIFICATION_SENDER`, type `email`, provider `custom`, with the SMS gateway's property keys for the endpoint and the SMTP provider's sender keys.

| Property key | Secret | Contract |
|---|---|---|
| `url` | No | The endpoint URL. |
| `http_headers` | No | Static headers, in the `sms-gateway` format. |
| `from_address` | No | Bare address. Absent when not set. |
| `from_name` | No | Display name. Absent when not set. |
| `authentication_type` | No | Method discriminator. Absent means `none`. |
| `authentication_<field>` | Per the method's field descriptor in `httpauth` | One key per field of the method. For `api_key`, one key per configured header name. |
| `supported_channels` | No | `email`. Defaulted on write. |

The connections API and connection documents never write `http_method` or `content_type` for this provider, and a connection document's `httpMethod` or `contentType` for it is ignored on import. If a stored provider has them, the client refuses any value other than `POST` and `JSON`.

### API

| Endpoint | Behavior |
|---|---|
| `GET /connections?category=email-provider` | Lists HTTP email providers beside SMTP providers. |
| `GET /connections/email-http` | Lists HTTP email providers. |
| `POST /connections/email-http` | Creates an HTTP email provider. |
| `GET /connections/email-http/{id}` | Reads an HTTP email provider, with its credential masked. |
| `PUT /connections/email-http/{id}` | Replaces an HTTP email provider. An omitted credential follows the existing outbound authentication rules, and omitted headers follow the existing `sms-gateway` rule. |
| `DELETE /connections/email-http/{id}` | Deletes an HTTP email provider. Refused while a flow uses it. |
| `GET /connections/email-http/{id}/usages` | Lists the flows that use it. |
| `/connections/email-http/{id}/sharing-policies`, `/connections/email-http/{id}/overlay-rules` | Share the provider with other organization units, as for every sender vendor. |
| `GET /connections/meta?vendor=email-http` | Describes the `httpauth` methods, as for `sms-gateway`. |

Example create request:

```json
{
  "name": "Notification service",
  "ouId": "<ou-id>",
  "url": "https://notify.example.com/v1/email",
  "httpHeaders": "X-Region: eu",
  "authentication": {"type": "bearer", "properties": {"token": "<token>"}},
  "fromAddress": "no-reply@example.com",
  "fromName": "Example"
}
```

The response is the stored provider with its `id`, `type: email-http`, and the token masked as `******`. The existing connection permissions apply. The connection `type` enum in `api/connections.yaml` gains `email-http`, and the stored provider `custom` now means `sms-gateway` for type `message` and `email-http` for type `email`.

`api/connections.yaml` gains these endpoints and the `email-http` schemas.

No error code is added. An invalid field, such as the URL, a header, the sender, or the authentication block's rules (a credential over plain `http`, a header the authentication also sets, a URL change without a new credential), is refused with the notification service's existing invalid request error. An unknown authentication type is refused with the same error, as for `sms-gateway`.

| Code | Status | Condition |
|---|---|---|
| `MNS-1006` | Existing | An `email-http` field is invalid. The description names the field and the rule it breaks. |

### UI

- **Creating a provider.** An "Email provider (Custom)" card in the email provider category, beside "Email provider (SMTP)". The form follows the SMS gateway form's order, plus the sender: endpoint URL, the sender, headers, then the server-described authentication section.
- **Send Email step.** HTTP email providers appear in the provider list beside SMTP providers, with no change to the step.

The screenshots below are from a working implementation that isn't published yet.

![Connection types, with the "Email provider (Custom)" card beside "Email provider (SMTP)"](assets/connection-type.png)

![The create form: endpoint URL, sender, headers and authentication; there is no method or content type field](assets/create-form.png)

![A reserved header such as Authorization is refused, with credentials pointed to Authentication](assets/reserved-header.png)

![The Send Email step lists the HTTP email provider beside an SMTP provider](assets/send-email-step.png)

## Requirements

### R1. Email delivered through an HTTP endpoint

**Requirement:** As an administrator, I can configure an HTTP email provider that sends email to my HTTP endpoint, and select it on any email step.

**Acceptance criteria:**

- **AC1.1:** Given a valid `email-http` payload with an HTTPS URL, when it is submitted through the API, the Console or a connection document, then the provider is stored and listed under `category=email-provider`.
- **AC1.2:** Given an email step that names the provider, when the step runs, then the endpoint receives one `POST` with the configured headers, the authentication, `Content-Type: application/json`, and the envelope with the sender, recipients, rendered subject, rendered body and content type.
- **AC1.3:** Given the endpoint answers `2xx`, when the step completes, then the flow records `emailSent: true`.
- **AC1.4:** Given the account-lock notifier's default email sender is an HTTP email provider, when an account is locked, then the endpoint receives the rendered lock email.
- **AC1.5:** Given an `sms-gateway` configured with a method, headers and authentication, when a message is sent, then the endpoint receives the same method, headers, authentication and body as before this change.
- **AC1.6:** Given a stored provider with `fromAddress` and `fromName`, when an update leaves both out, then the stored provider has no sender.

### R2. Failures reported, never retried or redirected

**Requirement:** A send that doesn't succeed fails the step the same way an SMTP failure does.

**Acceptance criteria:**

- **AC2.1:** Given the endpoint answers `4xx` or `5xx`, or doesn't answer within 10 s, when the step runs, then the step fails as a server error, or completes with `emailSent: false` when the step is marked `bestEffort`, and the response body isn't logged.
- **AC2.2:** Given the endpoint answers with a redirect, when the step runs, then the redirect isn't followed and the step fails.
- **AC2.3:** Given a failed send, when the step ends, then exactly one request was made.
- **AC2.4:** Given an `sms-gateway` whose endpoint refuses the connection, when a message is sent, then the error doesn't contain the URL.

### R3. Endpoint and credential protected

**Requirement:** An HTTP email provider's credential is sent only over HTTPS, except to a loopback host for local testing, and is never readable or sent to an endpoint it wasn't entered for.

**Acceptance criteria:**

- **AC3.1:** Given a URL with scheme `http` to a host that isn't loopback and `basic`, `bearer` or `api_key` authentication, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.7:** Given a URL with scheme `http` to a host that isn't loopback and no authentication, when the provider is written, then it is stored.
- **AC3.2:** Given a provider with `basic`, `bearer` or `api_key` authentication, when it is read, then every secret field is masked as `******`.
- **AC3.3:** Given an update that changes the URL and leaves out the credential, when it is submitted, then it is refused with `MNS-1006`, as the existing outbound authentication rules refuse it for every connection.
- **AC3.4:** Given a header that repeats one the authentication sets, a header the HTTP client manages, or a value with a control character such as CR, LF or NUL, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.5:** Given a static header named `Authorization`, `Cookie`, `X-Api-Key` or another credential header name the HTTP connection reserves, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.6:** Given a provider with `basic`, `bearer` or `api_key` authentication, when it is exported as a connection document, then each secret field is a variable reference, never its value.

### R4. Outbound requests confined

**Requirement:** An HTTP email provider can't reach addresses inside ThunderID's network unless the deployment allows it.

**Acceptance criteria:**

- **AC4.1:** Given `server.allow_private_addresses` is off and the provider's host resolves to a loopback, link-local or private address, when the step runs, then no connection is made and the step fails.

### R5. Recipients and sender can't be changed by the email

**Requirement:** No template value can change the request's fields or its recipients, and the sender fields can't break the request or the delivered message.

**Acceptance criteria:**

- **AC5.1:** Given a template value containing `", "to": ["x@example.org"]`, when the step runs, then the value appears inside the rendered body, and `to` holds only the step's recipient.
- **AC5.2:** Given a `fromName` containing a line break, or a `fromAddress` that isn't a bare address, when the provider is written, then it is refused with `MNS-1006`.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-08 | Initial specification. |
