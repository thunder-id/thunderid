# Data-Only Email Notifications Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [Use cases](use-cases.md), [Threat model](threat-model.md), [Feature issue #7244](https://github.com/thunder-id/thunderid/issues/7244), [design discussion #7254](https://github.com/thunder-id/thunderid/discussions/7254), [HTTP Email Provider specification](../connections/http-email-provider/spec.md), [Notification Templates specification](../notification-templates/spec.md), [Account Lock and Suspension specification](../account-lock-and-suspension/spec.md)

## Summary

Some deployments render and send email in their own system. They want ThunderID to send only the data of a notification, such as the recipient and a one-time code. ThunderID always renders the email from its own template.

This specification adds a **content type** to email templates: `html`, today's behaviour and the default, or `json`. The body of a JSON template is the data of the notification. An HTTP email provider (`email-http`) sends it inside a fixed request, and the receiving system renders the email.

The governing decisions are:

- **The template decides.** The provider has no mode, and an email step still names only a provider and a template. One provider can send both kinds.
- **The template holds only the data and, optionally, the scenario name.** ThunderID writes the rest of the request, including the sender and the recipient. A template can't change who receives the notification.

No table or column is added.

## Architecture

```mermaid
flowchart LR
    ADMIN["Administrator"] -->|"content type, scenario, data"| TPL[("Template store")]
    STEP["Email step or<br/>account-lock notifier"] -->|"Resolve"| RENDER["Template renderer"]
    TPL --> RENDER
    RENDER -->|"subject and body, or data"| STEP
    STEP -->|"EmailData"| SENDER["Notification sender service"]
    SENDER --> HTTP["HTTP email client"]
    SENDER --> SMTP["SMTP client<br/>refuses data"]
    HTTP -->|"HTTPS POST, JSON"| EP["Notification service<br/>or relay"]
```

### Component responsibilities

| Component | Responsibility in this feature |
|---|---|
| Notification templates (`internal/notificationtemplate`) | Store and validate the content type. Resolve a JSON template into data. |
| Email executor (`internal/flow/executor`), account-lock notifier (`internal/identitygovernance`) | Pass the scenario and the resolved data to the sender service. |
| Notification service (`internal/notification`) | Send the data through the HTTP email client. Refuse it in the SMTP client. |
| Connections service (`internal/connection`) | Unchanged. |
| Console | The content type selector, the data editor and the request preview, and a warning on the Send Email step. |

## Detailed design

### Content type

`content.contentType` is `html` or `json`. When it is absent the template is HTML, so existing templates, files and API clients keep working. It can be changed on update.

| Point | `html` | `json` |
|---|---|---|
| `subject` | Required | Refused |
| `design` | Optional | Refused |
| `scenario` | Refused | Optional |
| `body` | HTML text | A JSON object, written as a string |
| Placeholders | `{{ctx(...)}}` and `{{t(...)}}`, and `{{design(...)}}` in the body | `{{ctx(...)}}` and `{{t(...)}}`, inside string values only |
| Length limit | `max_email_body_length` | The same |

The body is stored as written, so the editor shows the author's own formatting. It can hold nested objects, lists, numbers and booleans, and it can be an empty object, for a notification that needs no values. A placeholder in a field name is refused, because it would let a runtime value name a field. As in an HTML template, `{{` that is never closed is plain text, not a placeholder, so it is stored and sent as written. When an object repeats a field name, the last one is used and the others are ignored.

SMS templates have no content type, and one that sets it is refused.

### Scenario

The scenario tells the receiving system which notification to render. It is `content.scenario`, or the template's handle when that is absent or blank.

A handle alone isn't always enough. It is unique and can't be changed, so a second template for the same notification needs another handle, such as `otp-data`. It allows only lowercase letters, digits, dashes and underscores, so it may not match the receiving system's own name.

The scenario is plain text of up to 255 characters, stored with surrounding spaces trimmed. A placeholder or a control character is refused, so a runtime value can't choose which notification is rendered. Two templates can have the same scenario.

### Resolving the data

The renderer parses the body, resolves the placeholders in each string value, and encodes the result. The order of the fields in an object isn't kept.

- **A value can't change the structure.** Values are put into the parsed JSON, not into its text, so a value that contains quotes or braces stays inside its string. The HTTP request step resolves its body the same way.
- **Raw values.** Values aren't HTML-escaped, since ThunderID doesn't know what the receiving system renders. Some come from users, identity providers or client applications, so the receiving system escapes them.
- **Strings.** A placeholder always produces a string. Durations and times are the display text an HTML email would show, such as `5 minutes`, and a number or object from a flow is converted to text as it is for an HTML email. A number written in the template itself is sent as written.
- **Fails closed.** A missing translation or `{{ctx(...)}}` value fails the resolution and nothing is sent, as for an HTML template. A value that is supplied but empty, such as the duration of a lock that doesn't expire, is sent as an empty string.
- **Language.** Translations resolve in the system language, as they do for HTML templates today.

Only what the template contains leaves ThunderID. Other runtime data and identity provider claims don't.

### Request

The HTTP email client sends one `POST` with this body:

```json
{
  "scenario": "otp",
  "contentType": "application/json",
  "from": {"address": "no-reply@example.com", "name": "Example"},
  "to": [{"address": "user@example.com"}],
  "data": {"otpCode": "482913", "expiryTime": "5 minutes"}
}
```

| Field | Contract |
|---|---|
| `scenario` | The template's [scenario](#scenario), or its handle when none is set. |
| `contentType` | `application/json`. In a rendered email it is the media type of `body`, so a receiving system that gets both kinds tells them apart by this field. |
| `from`, `to` | As in the rendered envelope. `to` is the recipient the step or the notifier resolved, never a template value. |
| `data` | The resolved template. |

`subject` and `body` are left out. The URL, headers, authentication, timeout, redirect rule and delivery outcome are those of the [HTTP Email Provider specification](../connections/http-email-provider/spec.md). The rendered envelope doesn't change.

The HTTP Email Provider specification lets the rendered envelope change only by adding fields. The data request is a second format beside it, and `contentType` marks which one a request is. An endpoint gets it only after an administrator puts a JSON template on a step or in the lock settings, so an endpoint that reads only the rendered envelope isn't affected until then. The guide tells receiving systems to check `contentType`.

### Providers that can't send data

SMTP delivers a finished message, so the SMTP client refuses data before it connects. The refusal is a failed send (`MNS-5001`): the email step fails with "email could not be delivered" (`FET-1146`) and takes its failure path, or completes with `emailSent: false` when it is marked `bestEffort`. The server log names the cause.

The pairing isn't refused when a flow is saved. A template can be switched to JSON after the flow is saved, and flow save doesn't check the template today. The Console warns in the step's panel instead, and the failed send covers the cases it doesn't see.

### Templates shared by flows

The content type belongs to the template, so it applies to every flow that uses it. A deployment that sends the same notification through both SMTP and an HTTP endpoint keeps two templates and picks one on each step.

The account-lock notifier takes its template handles from the `accountAccess` section (`notifications.onLock.email.templates`) and uses the deployment's default email sender. To send its notices as data, an administrator names JSON templates in that section, or switches the current ones to JSON, and sets an HTTP email provider as the default sender. A notice whose template is JSON while the default sender is SMTP isn't sent, and the failure is logged.

### Internal contracts

| Type | Change |
|---|---|
| `TemplateContent` | Adds `ContentType` and `Scenario`. |
| `ResolvedContent` | Adds `Data`, the encoded JSON object, and `Scenario`, with the handle already applied as the default. They are set for a JSON template only, and `Subject` and `Body` are then empty. |
| `notification/common.EmailData` | Adds `Scenario` and `Data`. |
| HTTP email client | Sends the data request when `Data` is set. Its check for an empty subject or body applies to rendered email only. |
| SMTP client | Refuses an email whose `Data` is set. |

The renderer's interface doesn't change.

### Declarative configuration

A template document, its export and its import carry `contentType` and `scenario` inside `content`. An exported HTML template that has no content type is exported without one.

A server on an earlier release doesn't know the field. It reads a JSON template as an HTML template with no subject and refuses it with `NTM-1003`, so a control plane's gateways are upgraded before a JSON template is deployed to them. A server that already holds JSON templates needs them switched back to HTML before it is moved to an earlier release, which would read their data as the text of an email.

### Alternatives considered

- **A mode on the provider**, with the data derived from the placeholders the HTML template uses. The data would then change whenever the email's text changed, the provider would decide for every notification it sends, and a caller would have to read the provider before rendering.
- **The template as the whole request body.** A template could then match any receiver's format without a relay. It would also let a template change the recipient, and every template would repeat the recipient and the sender. It can be added later as another content type.

### Scope exclusions

- The whole request body written in the template.
- JSON templates for SMS.
- The recipient's language, in the request or in the translations.
- A test send.

### Data model

No table or column changes. `NOTIFICATION_TEMPLATE.CONTENT` is a JSON column and gains the `contentType` and `scenario` keys. No migration is needed.

### API

The email template endpoints under `/notification-templates/email/templates` accept and return `content.contentType` and `content.scenario`. Permissions don't change.

```json
{
  "handle": "otp-data",
  "ouId": "<ou-id>",
  "displayName": "OTP data",
  "content": {
    "contentType": "json",
    "scenario": "otp",
    "body": "{\"otpCode\": \"{{ctx(otpCode)}}\", \"expiryTime\": \"{{ctx(expiryTime)}}\"}"
  }
}
```

In `api/notification-templates.yaml`, `subject` is required only for HTML content.

| Code | Status | Condition |
|---|---|---|
| `NTM-1034` | New, `400` | `contentType` isn't `html` or `json`, or is set on an SMS template. |
| `NTM-1035` | New, `400` | The body of a JSON template isn't a JSON object, or has a placeholder in a field name. |
| `NTM-1036` | New, `400` | The scenario is too long, has a placeholder or a control character, or is set on a template that isn't JSON. |
| `NTM-1012`, `NTM-1013` | Existing | A JSON template has a subject or a design. Their descriptions say "for this channel" and are reworded to cover the content type. |
| `NTM-1006` | Existing, `400` | The body is blank. |
| `NTM-1020`, `NTM-1021` | Existing | A placeholder is malformed, or is a design token. |
| `NTM-1028` | Existing | The body is too long. |

### UI

![Template page with a Content type row at the top set to JSON, an optional Scenario field and the data editor below it, and a preview of the request with the data highlighted](assets/json-content-type.png)

- **Content type selector.** A row at the top of the template page, above the editor and the preview, with the options HTML and JSON and one line that explains the choice. The create wizard's content step shows the same row.
- **HTML.** The page as it is today.
- **JSON.** The design, the subject and the design tokens are hidden. The body becomes a JSON editor labelled **Data**, with the error in its value shown beside the label. A token added outside quotes becomes a field of its own. An optional **Scenario** field sits above it and shows the handle as its placeholder.
- **Request preview.** Replaces the email preview. It shows the whole request with sample values and highlights the data.
- **Switching.** The first switch to JSON fills the editor with the values the HTML template uses, including those inside its translations. When the translations can't be loaded, a warning says that values can be missing. A template stored as JSON has an empty HTML version until one is written. Both versions are kept until the template is saved. When saving would replace the other version, a line under the selector says so, and that every flow using the template is affected.
- **Send Email step.** The step's panel shows a warning when the selected template is JSON and the selected provider is `email-smtp`. The provider list already returns each provider's type. The template list doesn't return the content type, so the panel reads the selected template by its id. No warning shows when that read fails. The warning doesn't block saving the flow. It shows only while the panel is open: the flow canvas isn't marked, and switching a template to JSON doesn't check the flows that already use it.

## Requirements

### R1. Choose the content type on the template

**Requirement:** As an administrator, I can set an email template to JSON and edit the data it sends.

**Acceptance criteria:**

- **AC1.1:** Given a template without a content type, when it is read, rendered or sent, then it behaves as an HTML template.
- **AC1.2:** Given a JSON template whose body is a JSON object with valid placeholders, when it is saved through the API, the Console or a template document, then it is stored and its body is returned as written.
- **AC1.3:** Given a JSON template whose body isn't blank and isn't a JSON object, or has a placeholder in a field name, when it is saved, then it is refused with `NTM-1035`.
- **AC1.4:** Given a JSON template with a subject, a design or a design token, when it is saved, then it is refused with `NTM-1012`, `NTM-1013` or `NTM-1021`.
- **AC1.5:** Given an unknown content type, or any content type on an SMS template, when it is saved, then it is refused with `NTM-1034`.
- **AC1.6:** Given a scenario with a placeholder, or any scenario on an HTML template, when the template is saved, then it is refused with `NTM-1036`.

### R2. Send the data

**Requirement:** As an administrator, I can send a notification's data to my own system by choosing a JSON template and an HTTP email provider on an email step.

**Acceptance criteria:**

- **AC2.1:** Given an email step with a JSON template and an HTTP email provider, when it runs, then the endpoint receives one request with the template's scenario, `contentType` `application/json`, the provider's sender, the step's recipient and the resolved `data`, and no `subject` or `body`.
- **AC2.2:** Given one HTTP email provider used with an HTML and a JSON template, when each is sent, then the endpoint receives the rendered envelope for the first and the data request for the second.
- **AC2.3:** Given runtime data or claims the template doesn't use, when the step runs, then they aren't in the request.
- **AC2.4:** Given a value the template uses is missing, when the step runs, then nothing is sent and the step fails as it does for an HTML template.
- **AC2.5:** Given the account-lock notifier's template is JSON and the default sender is an HTTP email provider, when an account is locked, then the endpoint receives the notice's data.
- **AC2.6:** Given a JSON template whose body is an empty object, when the step runs, then the request is sent with an empty `data`.
- **AC2.7:** Given a JSON template without a scenario, when the step runs, then `scenario` is the template's handle.

### R3. Values can't change the request

**Requirement:** No runtime value can add, remove or change a field, or change the recipient.

**Acceptance criteria:**

- **AC3.1:** Given a value containing `", "to": [{"address": "x@example.org"}]`, when the step runs, then the value arrives unchanged as one string in `data`, and `to` holds only the step's recipient.
- **AC3.2:** Given a template with a `to` or `from` field in its data, when the step runs, then those fields appear inside `data` only.
- **AC3.3:** Given a value containing `<` or `&`, when the step runs, then the receiving system decodes the same characters, not HTML entities.

### R4. SMTP never sends data

**Requirement:** A JSON template is never delivered as an email.

**Acceptance criteria:**

- **AC4.1:** Given an email step with a JSON template and an SMTP provider, when it runs, then no connection is made and the step fails with `FET-1146`, or completes with `emailSent: false` when it is marked `bestEffort`.
- **AC4.2:** Given a JSON template and an SMTP provider selected on a Send Email step, when the administrator views the step in the Console, then a warning says that the provider can't send the template.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-07 | Initial specification. |
| 0.2 | 2026-12-08 | Corrections to the HTTP email provider and data mode. |
| 0.3 | 2026-12-22 | Data-only is a JSON content type on the template instead of a mode on the provider, and the template holds the `data` part of the request and an optional scenario name. The HTTP email provider moved to its own specification. |
