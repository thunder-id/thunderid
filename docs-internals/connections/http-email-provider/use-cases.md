# HTTP Email Provider Use Cases

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [Specification](spec.md), [Feature issue #7243](https://github.com/thunder-id/thunderid/issues/7243). Design discussion: [#7252](https://github.com/thunder-id/thunderid/discussions/7252).

## Problem

ThunderID sends identity emails, such as one-time codes, sign-in links, invitations, password recovery and account security notices, only through an SMTP server. Many organizations no longer send email that way. They send it through an internal relay, through a notification service that sends every email the organization sends, or through a hosted email API behind such a relay. For them, identity emails either bypass the systems they built for email, or need a second mail setup only for identity.

An **HTTP email provider** is a ThunderID email provider that sends each email ThunderID renders as one HTTP request to an endpoint the organization runs.

## Actors

| Actor | Goal |
|---|---|
| Administrator | Sends identity emails through the email system the organization already uses. |
| Platform team | Runs the relay or notification service that receives identity emails, and doesn't log or rewrite the one-time codes and links in them. |
| Security team | Knows where one-time codes and links go, and keeps the endpoint's credential protected. |
| Operator | Moves identity configuration between environments without copying secrets. |
| End user | Receives identity emails that come from the same sender as every other email from the organization. |

## Use cases

### UC1. Send identity emails through our relay

As an administrator, I want identity emails sent through our relay instead of an SMTP server, so that they go through the same delivery, monitoring and sender reputation as the rest of our email.

ThunderID still writes the emails from its own templates, so the email designs set up in ThunderID keep working without changes. A hosted email API can't take ThunderID's request directly, since each API has its own format, so the relay translates it. The relay sees every code and link in plain text, so it is part of the system the security team protects.

### UC2. Reach an endpoint behind an API gateway

As an administrator, I want ThunderID to present the API key, bearer token or basic credentials that our API gateway expects, so that our email endpoint stays closed to everyone else.

### UC3. Keep codes, links and credentials safe

As a security team, I want one-time codes, links and the endpoint's credential sent only to the endpoint we configured, over an encrypted connection, so that they can't be read or redirected on the way. Plain HTTP is allowed only to the same host, for local testing.

A credential entered as the endpoint's authentication is never shown or exported in plain text, and changing the endpoint in ThunderID asks for it again. A gateway server keeps the value set on it, so changing the endpoint there means replacing that value too. ThunderID can't be pointed at internal addresses unless we allow it. That switch covers the outbound requests to destinations an administrator configures, not only email, and the back-channel logout address a client registers.

### UC4. Approve an AI agent's action by email

As an end user, I want an approval request for something an AI agent does on my behalf to arrive through the same email channel as every other identity email, so that I recognize it and trust it.

### UC5. Receive account security notices the same way

As an end user, I want a notice that my account was locked to arrive from the same sender as every other email from the organization, so that I don't mistake it for phishing.

These notices are sent outside any sign-in flow, through the deployment's default email sender, for users in every organization unit.

### UC6. Move the configuration between environments

As an operator, I want the email setup to move from development to staging to production with the rest of the identity configuration, without the credentials entered as the endpoint's authentication in the exported files, so that each environment supplies its own secrets.

The endpoint URL and headers are exported as written, so a secret placed in a header or in the URL's query string is exported too; secrets belong in the endpoint's authentication. The operator edits the URL and headers in each environment's document before importing.

## Related capabilities

- **Notification templates:** decide what each identity email says.
- **Sign-in and registration flows:** one-time codes, sign-in links, invitations, self-registration and password recovery send these emails.
- **Account lockout:** sends the account security notices in UC5.
- **Client-initiated backchannel authentication (CIBA):** the OAuth flow in which an agent or application asks a user to approve a request on another device; sends the approval requests in UC4.
- **Connections and outbound authentication:** hold the endpoint and the credentials for UC2 and UC3.
- **Configuration versions:** move the configuration between environments for UC6.

## Not covered here

- Sending only the data of a notification, for the receiving system to render. Data-only email notifications ([#7244](https://github.com/thunder-id/thunderid/issues/7244)) build on this provider.
- Retries, queuing and delivery receipts. Each account security notice is attempted at most once: a failed one is only logged, and one is dropped when the notifier's queue is full.
- Text messages (SMS), which have their own gateway.
- Integrations built for one email vendor.
- OAuth client credentials or mutual TLS to the endpoint.
