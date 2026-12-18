# HTTP Email Provider Specification

- **Status:** Draft
- **Version:** 0.4
- **Related documents:** [Use cases](use-cases.md), [Feature issue #7243](https://github.com/thunder-id/thunderid/issues/7243), [Email Provider Configuration specification](../email-provider-configuration/spec.md), [Notification Templates specification](../../notification-templates/spec.md), [Account Lock and Suspension specification](../../account-lock-and-suspension/spec.md). Design discussion: [#7252](https://github.com/thunder-id/thunderid/discussions/7252). Data-only email notifications, which build on this provider, have their own issue ([#7244](https://github.com/thunder-id/thunderid/issues/7244)) and design discussion ([#7254](https://github.com/thunder-id/thunderid/discussions/7254)). Earlier work: [#3276](https://github.com/thunder-id/thunderid/issues/3276), [#1933](https://github.com/thunder-id/thunderid/discussions/1933), [#3277](https://github.com/thunder-id/thunderid/discussions/3277). Threat model: separate pull request, to follow.

## Summary

ThunderID sends email only through SMTP providers (`email-smtp`). Deployments that send email through an HTTP endpoint they run, such as an internal relay or a notification service that accepts only HTTP, or whose network doesn't allow outbound SMTP, can't use email steps in flows or email account-lock notices. Hosted email APIs, such as SendGrid, Mailgun, Postmark or Amazon SES, already work through `email-smtp`, since each also accepts SMTP; over HTTP each has its own request format, so it is reached through a relay that translates the request.

This specification adds an **HTTP email provider**, `email-http`, the email counterpart of `sms-gateway`. It carries its own URL, headers and credential, and sends each rendered email as one JSON `POST` request, through the `httpauth` authenticator that sets the credential on each request. `sms-gateway` itself doesn't change.

The governing decision is that **the HTTP email provider follows `sms-gateway`.** It has `sms-gateway`'s URL and authentication, plus the email fields `fromAddress` and `fromName`. It differs in three ways, which [Differences from `sms-gateway`](#differences-from-sms-gateway) lists: it is stricter, because an email carries one-time codes and links; its headers use the list format of the HTTP connection (the generic `http` connection vendor, `internal/connection/httpconnection`); and it builds its own body.

Templates, the email step and the account-lock notifier don't change: they render the email as they do for SMTP, and only the provider that delivers it is new. No table or column is added.

## Architecture

```mermaid
flowchart LR
    ADMIN["Administrator"] -->|"/connections/email-http"| CONN["Connections service"]
    CONN --> STORE[("Notification sender store")]
    STEP["Email step or<br/>account-lock notifier"] -->|"Resolve"| RENDER["Template renderer"]
    RENDER -->|"subject and body"| STEP
    STEP -->|"EmailData"| SENDER["Notification sender service"]
    SENDER -->|"type email,<br/>provider custom"| CLIENT["HTTP email client"]
    SENDER -->|"type email,<br/>provider smtp"| SMTP["SMTP client"]
    SENDER -->|"type message,<br/>provider custom"| SMS["SMS gateway client"]
    CLIENT --> SHARED["Existing httpauth and<br/>outbound client factory"]
    SMS --> SHARED
    CLIENT -->|"HTTPS POST, JSON"| EP["Relay or<br/>notification service"]
```

### Component responsibilities

| Component | Responsibility in this feature |
|---|---|
| Connections service (`internal/connection`) | Expose the `email-http` vendor: validate its fields, apply the existing credential rules on update, map it to a notification sender, map connection documents on export, import and view, and describe its authentication methods through `GET /connections/meta`. |
| Notification service (`internal/notification`) | Accept an email sender with provider `custom` (`validateEmailNotificationSender`, which the connections API and the declarative loader both use). Build the HTTP email client for type `email`, provider `custom`. The SMS gateway client doesn't change. |
| Outbound authentication (`internal/system/outboundauth/httpauth`) | Reused: methods, validation, masking, and the authenticator that sets the credential on each request. Gains the credential header names, which the HTTP email provider refuses as static headers; the HTTP connection keeps its own list. |
| Outbound HTTP client (`internal/system/http`) | Reused. Gains the header names the HTTP client manages, which the HTTP email provider refuses as static headers. The SMS gateway client and the HTTP email client take their clients from its client factory, with a 5 s timeout. The HTTP email provider uses `NewHTTPClientWithoutRedirects`, which refuses loopback, link-local, private, reserved and unspecified addresses at dial time unless `server.allow_private_addresses` is on, and never follows a redirect. |
| Template renderer, email executor, account-lock notifier | Unchanged. |
| Console | The HTTP email provider form, the provider in the Send Email step's provider list, and its entry in the gateway explorer. |
| JavaScript SDK (`@thunderid/javascript`) | Its `ConnectionType` union gains `email-http`. Until a release has it, the Console casts the type where it lists connections. |
| Email providers guide (`docs/content/guides/notifications/email-providers.mdx`) | Covers only SMTP today. Gains the HTTP email provider: its fields, the request it sends, and what the receiving system must do. |

### Background

- **Control plane and gateways.** A deployment can run a control plane, where configuration is written, and gateways, the servers that run sign-in and send email. The control plane sends its gateways the configuration in numbered configuration versions. In this specification a gateway is always such a server; `sms-gateway` names the SMS vendor, and the SMS gateway client is its client.
- **Email step outcome.** An email step names its template by handle in its `emailTemplate` property and its email provider in `senderId`, renders the template, and reports `emailSent` in the flow's response. An email step marked `bestEffort` completes with `emailSent: false` when the send fails, instead of failing the flow.
- **Client-initiated backchannel authentication (CIBA).** An approval request runs a flow, whose steps send the approval link to the user, so an approval email goes through an email step like any other (R1).
- **Account-lock notifier.** It sends the lock emails of the [Account Lock and Suspension specification](../../account-lock-and-suspension/spec.md), outside any flow, through the deployment's default email sender, `defaultEmailSenderId` in the notification server configuration. An HTTP email provider can be that sender. The notifier uses it for every user, whatever organization unit owns the provider; no sharing is needed. An email step that names no provider sends through the same default sender. Deleting the provider that is the default sender isn't blocked, as for `email-smtp`; lock notices and those steps then fail and are logged until another default is set.

## Detailed design

### HTTP email provider

An HTTP email provider is a notification sender of type `email` and provider `custom`, surfaced through the connections API as the vendor `email-http`. It uses provider `custom` as `sms-gateway` does, which is type `message` and provider `custom`: the provider names the administrator's own HTTP endpoint, and the type tells the two vendors apart. It follows the rules the Email Provider Configuration specification set for `email-smtp`:

- It is in the `email-provider` category.
- It has one owning organization unit, given as `ouId` on create.
- Lookups under `/connections/email-http` find only senders of type `email` and provider `custom`.
- It can't be deleted while a flow uses it.

Like every connection, it also has a `name` (required) and an optional `description`.

| Field | Required | Contract |
|---|---|---|
| `ouId` | Yes, on create | Owning organization unit, with the errors `email-smtp` uses: `MNS-1020` when it is missing, `MNS-1018` when it doesn't exist, and `MNS-1019` when an update changes it. |
| `url` | Yes | Absolute URL with scheme `https`, whether or not the provider has a credential. Plain `http` is accepted only for a loopback host (`localhost` or a loopback IP address), for local testing. A loopback host is reached only when `server.allow_private_addresses` is on, which it is not by default. No userinfo or fragment. |
| `headers` | No | A list of `{name, value}` objects, the HTTP connection's format, so a value can contain a comma. Names are compared case-insensitively. A header can't appear twice or repeat one the authentication sets, a name must be a valid header name, and a value can't contain a control character other than tab. The names the HTTP connection refuses are refused: those that carry credentials (`Authorization`, `Proxy-Authorization`, `Cookie`, `API-Key`, `X-Api-Key`, `X-Auth-Token`, `X-Access-Token`), which belong in `authentication`, and those the HTTP client manages (`Content-Type`, `Content-Length`, `Host`, `Transfer-Encoding`, `Connection`, `TE`, `Trailer`, `Upgrade`, `Keep-Alive`, `Expect`). Values are stored as written and sent with surrounding spaces trimmed. `Proxy-Authorization` can't be set either way, since `api_key` authentication refuses it too, so an endpoint behind an authenticating proxy isn't supported. |
| `authentication` | No | An `httpauth` object: `none` (default), `basic`, `bearer` or `api_key`. |
| `fromAddress` | No | A bare address, as for `email-smtp`. When it isn't set, the request carries no sender and the receiving system chooses one. |
| `fromName` | No | Display name. Requires `fromAddress`. Must not contain a line break. |

Every request is a `POST` with a JSON body, so the provider has no method or content type field.

The request carries one-time codes and sign-in links, which anyone who reads them in transit can use to take over the account, so `https` is required even without a credential. `sms-gateway` accepts plain `http` to any host when it has no credential.

Reserving the credential header names keeps the common credential headers in `authentication`, where they are encrypted, masked on read and exported only as a variable, and where the connections API doesn't keep them across a URL change. A header value is stored, returned and exported as written, so a secret under another header name isn't protected; the email providers guide (`docs/content/guides/notifications/email-providers.mdx`) directs it to `api_key` authentication. The URL is also stored as written: a key placed in its query string isn't protected, and the guide directs credentials to `authentication`.

The credential follows the existing outbound authentication rules (`outboundauth.UpdateProperties`) that the HTTP connection and `sms-gateway` use; this specification doesn't change them. A credential is encrypted when stored and returned masked as `******`. On update, the authentication is checked once merged with the stored credential, as for the HTTP connection, so a credential field left out or sent as `******` keeps the stored value while the URL, the method and the method's other fields, such as the basic username, are unchanged. The Console leaves out a credential the administrator doesn't replace, so a provider can be edited without entering its token or password again. `sms-gateway` checks the request's authentication before the merge and refuses a token or password left out or sent as `******`; that doesn't change. An update that leaves out the whole `authentication` object keeps the stored method and credential while the URL is unchanged, as for `sms-gateway`. An update that changes the URL of a provider with a stored credential, without a new credential, is refused with `MNS-1006`, unless it sets the authentication to `none`, which removes the credential; a provider without one can change its URL freely.

This rule applies where the credential is stored with the provider: the server whose connections API is called. A gateway holds its own value of the credential, as a per-gateway secret (see [Declarative configuration](#declarative-configuration)), and keeps it when a later configuration version changes the URL, so it sends that value to the new URL. This is the existing behaviour of every connection with a per-gateway secret, and this specification doesn't change it.

An update replaces the provider: an omitted `fromAddress`, `fromName` or `headers` is removed. The authentication follows the rules above. Headers are returned as written, so a client sends them back to keep them, as for the HTTP connection.

Anyone who can update the provider can change its URL, and with it where every email the provider carries goes: the lock notices when it is the default sender, and the email of every organization unit it is shared with. A URL change through the connections API needs the credential again only when the provider has one, and a gateway keeps its own value. This is accepted, as for `email-smtp`, whose host can be changed the same way.

#### Differences from `sms-gateway`

Because the request carries one-time codes and links, the HTTP email provider is stricter than `sms-gateway` on the URL scheme, redirects and failed sends. Its headers use the HTTP connection's list instead of `sms-gateway`'s string: a new vendor can choose its format now, while changing it later would break existing clients. `sms-gateway` itself doesn't change (see [`sms-gateway`](#sms-gateway)).

| Point | `sms-gateway` | `email-http` |
|---|---|---|
| Methods | `GET`, `POST` | `POST` |
| Request encoding | `JSON`, `FORM` | `JSON` |
| Plain `http` URL | Accepted to any host without a credential; with one, only to a loopback host | Accepted only to a loopback host |
| Redirects | Refused only when authentication is set | Always refused |
| Static headers | `"Name: value, Name2: value"` string, no reserved names; kept when an update leaves them out | `{name, value}` list, the HTTP connection's refused names and no header twice; replaced on update |
| Failed send | Response body logged and returned in the error | Response body never parsed or logged |
| `X-Correlation-ID` | Not sent | Sent with the request's trace ID, unless a static header sets it |
| Request context | None, so the request continues after the flow request is cancelled | The flow request's, so the request stops when the flow request is cancelled |
| Resent `POST` | The transport can resend it on a reused connection when a static header such as `Idempotency-Key` makes it idempotent | Never resent |

### Request construction

The HTTP email client builds its request as the SMS gateway client does, and the SMS gateway client is left as it is. It sets `Content-Type`, then the `httpauth` binding, then the static headers, and sends through a client from the outbound client factory with the same 5 s timeout. A static header can't repeat a header the authentication sets or one the client manages, so none replaces another. The HTTP email client always uses the client without redirects and sends `Content-Type: application/json`. It also sends `X-Correlation-ID` with the request's trace ID, unless a static header sets it, as the HTTP request step does, so a receiving system can match its logs with ThunderID's.

The body is an envelope of the rendered email:

```json
{
  "from": {"address": "no-reply@example.com", "name": "Example"},
  "to": [{"address": "user@example.com"}],
  "subject": "Reset your password",
  "body": "<html>…</html>",
  "contentType": "text/html"
}
```

- `from` is left out when `fromAddress` is not set, and `name` when `fromName` is not set.
- `to` holds the recipients the step or the notifier put in the email, never a template value. Each is an `{address, name}` object, the same shape as `from`. `name` is left out, since ThunderID has no recipient name to send; it can be added later without changing the shape.
- The envelope has no copy recipients. Today's callers never set any; an email that has them fails before any request is sent, so no recipient is silently dropped.
- `contentType` is `text/html` when the caller marks the email as HTML, and `text/plain` otherwise. Both callers, the email step and the account-lock notifier, always mark it as HTML.
- `body` is the template's single rendered body; a template has no separate plain-text part.
- The envelope is written by the JSON encoder, so no value in the subject or body can add, remove or change a field.
- An email whose subject or body is empty or only whitespace fails before any request is sent.
- A refusal before the request is a failed send, so the email step fails with "email could not be delivered" (`FET-1146`), or completes with `emailSent: false` when it is marked `bestEffort`.

The email providers guide (`docs/content/guides/notifications/email-providers.mdx`) states what the receiving system must do, since ThunderID can't check it:

- Answer `2xx` only when it has taken the email, and any other status when it hasn't. A `2xx` whose body reports an error counts as sent, because the body is discarded without being parsed.
- Ignore fields it doesn't know. The envelope changes only by adding fields; it carries no version field, so a change that removes a field or changes its meaning needs a version field or a new vendor.

### Delivery outcome

| Endpoint response | Result |
|---|---|
| Any `2xx` | Accepted. The response body is discarded without being parsed or logged. The step records `emailSent: true`. |
| `3xx` | Failure. The redirect isn't followed. The status code is logged. |
| `4xx`, `5xx`, timeout, refused connection or address, TLS failure | Failure. The status code or the cause is logged, without the response body. The URL isn't logged; the cause of a transport failure can name the host, but never the path or query. |

A failure follows the email step's existing rules for a provider that can't deliver (see the [Email Provider Configuration specification](../email-provider-configuration/spec.md)): the notification service reports `MNS-5001`, and the step fails with "email could not be delivered" (`FET-1146`) and takes its failure path, or completes with `emailSent: false` when the step is marked `bestEffort`. The provider doesn't retry, and the client clears the request's `GetBody`, so the transport can't resend the `POST` on a reused connection either, even when a static header such as `Idempotency-Key` would let it. Retry behaviour, if added, belongs in the shared outbound client.

An email step sends inside the flow request, so a slow endpoint holds the user for up to the 5 s timeout. The notification clients keep that timeout under the server's write timeout (`server.timeouts.write_seconds`, 10 s by default), so an endpoint that doesn't answer fails the step instead of dropping the user's connection. The request to the endpoint uses the flow request's context, so it stops when the flow request is cancelled, as the SMTP client's connection does, since no one is then waiting for the step's result.

The account-lock notifier keeps its existing behaviour. It sends in the background from a bounded queue, with its own context, so the request that locked the account can't cancel the notice. It logs and drops a failed notice, and drops new notices when the queue is full, so a slow endpoint delays lock notices and, under a burst of lockouts, loses some.

After a timeout the endpoint may already have taken the email, so a user who asks for another email can receive two, each with its own code or link. This is accepted, as for an SMTP server that times out after accepting. A retry would need a per-send identifier that receivers can de-duplicate on, which the envelope doesn't carry.

### Private endpoints

An internal relay often sits on a private address, such as an in-cluster service or a sidecar at `localhost`. The provider reaches it only when `server.allow_private_addresses` is on, and that setting lifts the private-address guard for outbound requests to destinations an administrator configures, such as identity providers and their key sets, notification providers and HTTP request steps, not only email. It also covers the back-channel logout URI a client registers, which a registrant can set through dynamic client registration. Other destinations a client names, such as its key set URI or metadata document, stay guarded. Sends on every server, control plane or gateway, follow `server.allow_private_addresses`; `gateway.allow_private_addresses` covers only the control plane's requests to its gateways. When it is on, any administrator who can create connections in an organization unit can point them at internal addresses. This specification accepts that cost and adds no setting of its own. Allowing one destination without the global setting belongs to the deployment's general outbound request policy ([#5797](https://github.com/thunder-id/thunderid/discussions/5797)).

An internal relay is reached over HTTPS: plain `http` to a host that isn't loopback is refused even without a credential. Its certificate must be trusted by the server's system trust store. A certificate authority per provider is out of scope (see [Scope exclusions](#scope-exclusions)).

### Internal contracts

| Type | Change |
|---|---|
| `notification/client` | Adds the HTTP email client for type `email`, provider `custom`. The factory case for type `email` gains provider `custom`. The SMS gateway client doesn't change. |
| `notification` | `validateEmailNotificationSender` accepts provider `custom` and validates the provider's properties. |
| `connection` | Adds the `email-http` vendor with its own credential checks and retention, which apply the outbound authentication rules `sms-gateway` uses. Export and the connection view map a sender of type `email` and provider `custom` to `email-http`, ahead of the existing provider mapping, so it keeps its sender fields. Import takes the vendor from the document's `type`. The code of the existing vendors, `sms-gateway` and `httpconnection` included, doesn't change. |
| `outboundauth/httpauth` | Adds `IsCredentialHeaderName`, the credential header names, and `AuthenticationHeaderNames`, the headers an authentication sets, for the HTTP email provider. The HTTP connection keeps its own list. |
| `system/http` | Adds `IsClientManagedHeaderName`, the names the HTTP client manages, for the HTTP email provider. The HTTP connection keeps its own list. |

`EmailData` and the renderer's interfaces don't change.

### `sms-gateway`

`sms-gateway` doesn't change. Its requests, send errors, cancellation, validation rules and API responses are the ones it has today. The HTTP email provider's stricter rules, its error descriptions, its URL-free transport errors and its cancellation aren't applied to it.

### Declarative configuration

A connection document gains the `email-http` type with the fields above and the shared `authentication` block. As for `sms-gateway` and `email-smtp`, each secret field of the block is exported as a variable whose value is supplied at import (see [value references](../../../docs/content/guides/declarative-configurations/value-references.mdx)). The URL and the headers are exported as written, so a document moved to another environment keeps the source environment's endpoint until it is edited.

As with `sms-gateway`, the control plane sends `email-http` connections to its gateways in each configuration version. Each secret variable is a per-gateway secret: each gateway holds its own value. A credential written through the control plane's connections API is captured into the first gateway; on another gateway an administrator sets the value in the gateway explorer (see [Gateway explorer](#gateway-explorer)), and until it is set, an apply to that gateway is refused with `GTW-1017`, which names the missing value. A gateway keeps its value when a later version changes the URL.

A gateway needs a release that has the `email-http` vendor. One on an earlier release refuses the document with `unsupported connection vendor`, as for any vendor it doesn't have, and applies the rest of the version. The control plane records that resource as failed and offers it again on the next apply. A flow that names the provider is still applied; its email step fails as when no email provider is configured, or completes with `emailSent: false` when it is marked `bestEffort`. So moving an existing flow to an HTTP email provider breaks that flow's email on such a gateway. Gateways are upgraded before the control plane that deploys to them ([Control Plane and Data Plane Separation specification](../../control-plane-data-plane-separation/spec.md#upgrade-order-and-compatibility)); a flow selects the provider only once every gateway it is deployed to has the release.

A release without the vendor can't send through a stored HTTP email provider, so before a server is downgraded, its flows and default email sender move to another provider.

### Audit

Creating, updating and deleting an HTTP email provider publish the notification sender audit events every sender publishes. A send publishes no audit event, as with SMTP.

### Alternatives considered

- **Referencing an `http` connection.** The provider could hold the id of an `http` connection, which already has a URL, a header list, outbound authentication and a resolver that the HTTP request step uses, instead of storing its own. It keeps its own endpoint, as `sms-gateway` does, because no connection references another connection today, and a reference would need rules of its own: HTTPS checked against a connection that accepts plain `http` without a credential, both when the provider is saved and at each send, with updates to the `http` connection refused when they break a provider; a rule for which organization units' connections a provider can use, checked again at send since sharing can be withdrawn; connection documents imported in dependency order; and an email step that waits up to the connection's timeout, which can be 20 s.

### Scope exclusions

- Data-only email notifications ([#7244](https://github.com/thunder-id/thunderid/issues/7244)), which have their own specification. They plan a data mode on this provider that reuses its client and request code and sends the template's values instead of the rendered email, so the empty subject or body check applies only to rendered email.
- Methods other than `POST`, and form-encoded requests. A form-encoded envelope still wouldn't match a hosted API, whose field names differ (Mailgun takes form data, but with `from` as `"Name <addr>"` and separate `html` and `text` fields), so a relay would still be needed. Both can be added later without changing existing providers.
- Retries, queuing and delivery receipts.
- A payload written by the template author, for calling a vendor API in its own format. A relay maps the envelope to the vendor's format.
- Applying the HTTP email provider's stricter rules, error descriptions, URL-free transport errors or cancellation to `sms-gateway`, which is a separate change.
- Reaching one private destination without `server.allow_private_addresses`.
- A certificate authority per provider. The outbound client factory can already build a client with its own roots, so one can be added later.
- Copy recipients (`cc`, `bcc`). Fields for them can be added when a caller needs them.
- Rate or connection limits per provider.
- A test-send action.

### Data model

An HTTP email provider is a row in `NOTIFICATION_SENDER` with type `email` and provider `custom`; no table or column is added. It uses `sms-gateway`'s `url` and authentication property keys, its own `headers` key, and the SMTP provider's sender keys.

| Property key | Secret | Contract |
|---|---|---|
| `url` | No | The endpoint URL. |
| `headers` | No | Static headers, as a JSON array of `{"name", "value"}` objects. Absent when there are none. |
| `from_address` | No | Bare address. Absent when not set. |
| `from_name` | No | Display name. Absent when not set. |
| `authentication_type` | No | Method discriminator. Absent means `none`. |
| `authentication_<field>` | Per the method's field descriptor in `httpauth` | One key per field of the method. For `api_key`, one key per configured header name. |
| `supported_channels` | No | `email`. Defaulted on write. |

### API

| Endpoint | Behavior |
|---|---|
| `GET /connections?category=email-provider` | Lists HTTP email providers beside SMTP providers. |
| `GET /connections/email-http` | Lists HTTP email providers. |
| `POST /connections/email-http` | Creates an HTTP email provider. |
| `GET /connections/email-http/{id}` | Reads an HTTP email provider, with its credential masked. |
| `PUT /connections/email-http/{id}` | Replaces an HTTP email provider, headers and sender included. An omitted `authentication` object keeps the stored method and credential while the URL is unchanged, as for `sms-gateway`; a secret field left out or sent as `******` keeps its stored value while the URL, the method and the basic username are unchanged. |
| `DELETE /connections/email-http/{id}` | Deletes an HTTP email provider. Refused while a flow uses it. |
| `GET /connections/email-http/{id}/usages` | Lists the flows that use it. |
| `/connections/email-http/{id}/sharing-policies`, `/connections/email-http/{id}/overlay-rules` | Share the provider with other organization units, as for every sender vendor. Sharing lets those units select the provider. Overlay rules, which let a unit a resource is shared with change some of its fields, can't change any field of a connection, since a connection declares none that can be overlaid. |
| `GET /connections/meta?vendor=email-http` | Describes the `httpauth` methods, as for `sms-gateway`. |

Example create request:

```json
{
  "name": "Notification service",
  "ouId": "01900000-0000-7000-8000-000000000001",
  "url": "https://notify.example.com/v1/email",
  "headers": [{"name": "X-Region", "value": "eu"}],
  "authentication": {"type": "bearer", "properties": {"token": "your-bearer-token"}},
  "fromAddress": "no-reply@example.com",
  "fromName": "Example"
}
```

The response is the stored provider with its `id`, `type: email-http`, and the token masked as `******`. The existing connection permissions apply. The connection `type` enum and the `vendor` parameter of `GET /connections/meta` in `api/connections.yaml` gain `email-http`, and the stored provider `custom` now means `sms-gateway` for type `message` and `email-http` for type `email`. A client that treats the `type` enum as closed must accept the new value.

`api/connections.yaml` gains these endpoints and the `email-http` schemas.

No error code is added. An invalid field, such as the URL, a header, the sender, or the authentication block's rules (a header the authentication also sets, a URL change without a new credential), is refused with the notification service's existing invalid request error, whose description names the rule the request breaks. `sms-gateway` keeps its generic description. An unknown authentication type is refused with the same error, as for `sms-gateway`.

| Code | HTTP status | Condition |
|---|---|---|
| `MNS-1006` (existing) | 400 | An `email-http` field is invalid. The description names the field and the rule it breaks. |

### UI

The captures below are from the Console running this design.

#### Creating a provider

The custom connection wizard gains an **Email provider (Custom)** card in the email provider category, beside **Email provider (SMTP)**, tagged as a message sender on the email channel. The wizard then collects a name, as for every custom connection.

![Connection type step of the custom connection wizard, with an Email provider (Custom) card described as sending email through your own HTTP endpoint, such as an internal relay or notification service, beside the Email provider (SMTP), SMS gateway, identity provider, policy decision point and service endpoint cards.](assets/connection-type-step.png)

The configure step follows the `sms-gateway` form's order, plus the sender: endpoint URL, from address, sender name, HTTP headers, then the Authentication section the server describes.

| Field | Console behavior |
|---|---|
| Endpoint URL | Required. Refused unless it uses HTTPS, except to localhost or a loopback IP address. |
| From address | Optional, validated against an address pattern. |
| Sender name | Optional. Requires a from address. |
| HTTP headers | Name and value rows, sent as the `headers` list. A value may contain commas. Values stay visible after saving. |
| Authentication | Rendered from the vendor metadata, as for `sms-gateway`. A credential field is masked and write-only. |

![Configure step of the wizard with Endpoint URL https://notify.example.com/email and hint text saying HTTP is allowed only for localhost and loopback IP addresses, From address noreply@example.com, Sender name Acme Support, HTTP headers rows X-Tenant: acme and Accept: application/json, text/plain, and an Authentication section set to API key with a masked X-Api-Key value.](assets/configure-step.png)

A header that carries a credential or that the HTTP client sets is refused before the form is sent, and the server refuses it too.

![HTTP headers rows X-Tenant, Accept and Authorization, with an error beneath saying to remove reserved headers such as Authorization, Cookie, X-Api-Key, Host or Content-Type and to set credentials under Authentication instead.](assets/reserved-header-refused.png)

#### Editing a provider

A stored provider opens on the same General tab as other connections, above the fields the configure step collected. The headers come back as the rows that were saved. Saving replaces the stored headers with the rows on the form.

![Connection configuration panel of a stored provider named Notification Service, with the endpoint URL, from address and sender name, and HTTP headers rows X-Tenant: acme and Accept: application/json, text/plain, above the Authentication section noting that secrets are stored write-only.](assets/edit-page.png)

#### Selecting a provider on a flow step

HTTP email providers appear in the Send Email step's provider list beside SMTP providers. The step itself does not change.

![Send Email step's Execution Properties panel with the Email template set to Password Recovery Email and the Email provider list open, offering Notification Service, an HTTP email provider, and Corporate SMTP, an SMTP provider.](assets/flow-email-provider-selection.png)

#### Default email sender

As for `email-smtp`, the Console makes the first email provider created the default email sender, which sends the account-lock notices and the email of every flow step that names no provider, unless the deployment configuration fixes `defaultEmailSenderId` or the administrator can't change the server configuration. A provider's page has a **Set as default** action to make it the default.

#### Gateway explorer

An `email-http` connection is listed with the other connections on a gateway's deployed configuration, with the email provider icon. Its credential is the per-gateway secret described in [Declarative configuration](#declarative-configuration): the gateway holds its own value, which is set here like any other secret.

![Gateway explorer panel for the Notification Service connection, showing when it was deployed and a Values for dp card, dp being the gateway's name, with one secret and a field to enter a new value to replace it.](assets/gateway-explorer-values.png)

## Requirements

### R1. Email delivered through an HTTP endpoint

**Requirement:** As an administrator, I can configure an HTTP email provider that sends email to my HTTP endpoint, and select it on any email step.

**Acceptance criteria:**

- **AC1.1:** Given a valid `email-http` payload with an HTTPS URL, when it is submitted through the connections API, the Console or a connection document, then the provider is stored and listed under `category=email-provider`.
- **AC1.2:** Given an email step that names the provider, when the step runs, then the endpoint receives one `POST` with the configured headers, the authentication, `Content-Type: application/json`, `X-Correlation-ID` with the request's trace ID, and the envelope with the sender, recipients, rendered subject, rendered body and content type.
- **AC1.3:** Given the endpoint answers `2xx`, when the step runs, then the step completes and the flow's response reports `emailSent: true`.
- **AC1.4:** Given the account-lock notifier's default email sender is an HTTP email provider and the notifier's queue has room, when an account is locked, then the endpoint receives the rendered lock email.
- **AC1.5:** Given an `sms-gateway` configured with a method, headers and authentication, when a message is sent, then the endpoint receives the same method, headers, authentication and body as before this change: the static headers are still set after `Content-Type` and the authentication, and a failed send still logs and returns the response body.
- **AC1.6:** Given a stored provider with `fromAddress`, `fromName` and headers, when an update leaves them out, then the stored provider has no sender and no headers.
- **AC1.7:** Given a header whose value contains a comma, such as `Accept: application/json, text/plain`, when the provider is written and a step sends through it, then the endpoint receives the whole value, with surrounding spaces trimmed.

### R2. Failures reported, never retried or redirected

**Requirement:** A send that doesn't succeed fails the step the same way an SMTP failure does.

**Acceptance criteria:**

- **AC2.1:** Given the endpoint answers `4xx` or `5xx`, or doesn't answer within 5 s, when the step runs, then the step fails with `FET-1146`, or completes with `emailSent: false` when the step is marked `bestEffort`, and the response body isn't logged.
- **AC2.2:** Given the endpoint answers with a redirect, when the step runs, then the redirect isn't followed and the step fails.
- **AC2.3:** Given a send that fails after its request is made, when the step ends, then exactly one request was made.
- **AC2.4:** Given an `sms-gateway`, when it is written with an authentication that is refused, or a message is sent and fails or its request is cancelled, then the response, the error and the request are the ones it gave before this change.
- **AC2.5:** Given an HTTP email provider whose send fails, when the failure is logged, then no log entry contains the URL's path or query.
- **AC2.6:** Given an email whose rendered subject or body is empty or only whitespace, or that has `cc` or `bcc` recipients, when the step runs, then no request is made, and the step fails with `FET-1146`, or completes with `emailSent: false` when the step is marked `bestEffort`.
- **AC2.7:** Given a send in progress, when the flow request that started it is cancelled, then the request to the endpoint is cancelled.

### R3. Endpoint and credential protected

**Requirement:** An HTTP email provider sends only over HTTPS, except to a loopback host for local testing, its credential is never readable, and the connections API doesn't send a stored credential to a URL it wasn't entered for.

**Acceptance criteria:**

- **AC3.1:** Given a URL with scheme `http` to a host that isn't loopback, with or without authentication, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.2:** Given a provider with `basic`, `bearer` or `api_key` authentication, when it is read, then every secret field is masked as `******`.
- **AC3.3:** Given a provider with a stored credential and an update that changes the URL and leaves out the `authentication` object, or sends the same method with the secret as `******`, when it is submitted, then it is refused with `MNS-1006`, as for `sms-gateway`. An update that changes the URL and sets the authentication to `none` is stored, without a credential.
- **AC3.4:** Given a header that repeats one the authentication sets, a header the HTTP client manages, or a value with a control character such as CR, LF or NUL, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.5:** Given a static header named `Authorization`, `Cookie`, `X-Api-Key` or another credential header name the HTTP connection reserves, when the provider is written, then it is refused with `MNS-1006`.
- **AC3.6:** Given a provider with `basic`, `bearer` or `api_key` authentication, when it is exported as a connection document, then each secret field is a variable reference, never its value.
- **AC3.7:** Given a provider with a stored credential, when an update keeps the URL and leaves out the `authentication` object, then the stored method and credential are kept.
- **AC3.8:** Given a URL with scheme `http` to `localhost` or a loopback IP address, when the provider is written, then it is stored.
- **AC3.9:** Given a provider with a stored credential, when an update keeps the URL, the method and its other fields, such as the basic username, and sends the secret as `******`, then the stored credential is kept. When the username changes, the masked secret is refused with `MNS-1006`.

### R4. Outbound requests confined

**Requirement:** An HTTP email provider can't reach addresses inside ThunderID's network unless the deployment allows it.

**Acceptance criteria:**

- **AC4.1:** Given `server.allow_private_addresses` is off and the provider's host resolves to a loopback, link-local or private address, when the step runs, then no connection is made and the step fails.

### R5. Recipients and sender can't be changed by the email

**Requirement:** No template value can change the request's fields or its recipients, and the sender fields can't break the request or the delivered message.

**Acceptance criteria:**

- **AC5.1:** Given a template value containing `", "to": ["x@example.org"]`, when the step runs, then the value appears inside the rendered body, and `to` holds only the step's recipient.
- **AC5.2:** Given a `fromName` containing a line break, a `fromName` without a `fromAddress`, or a `fromAddress` that isn't a bare address, when the provider is written, then it is refused with `MNS-1006`.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-08 | Initial specification. |
| 0.2 | 2026-12-11 | HTTPS required whatever the credential; headers as a `{name, value}` list, replaced on update; `cc` and `bcc` removed from the envelope; omitted `authentication` on update stated; an update's authentication checked once merged with the stored credential; per-gateway credential kept across a URL change stated as existing behaviour; reason for provider `custom` given; private-address scope corrected; credential and client-managed header names split; export, view, `GET /connections/meta` and gateway explorer changes listed; control plane and gateways defined; gateway release, upgrade order, cancellation, header order, envelope evolution, default sender and downgrade stated; alternative of referencing an `http` connection recorded; SDK and guide changes listed; scope exclusions and acceptance criteria added; Console captures added; recipients as `{address, name}` objects; `X-Correlation-ID` sent; `sms-gateway` left unchanged; a failed send fails the step with `FET-1146`, as the email step now does for any provider. |
| 0.3 | 2026-12-16 | Timeout corrected to 5 s, the notification clients' existing timeout; request context and the never-resent `POST` added to the differences from `sms-gateway`; a subject that is only whitespace stated as refused, as the notification service already trims it. |
| 0.4 | 2026-12-18 | Flow email steps that name no provider send through the default email sender. |
