# Transaction Code Delivery (pre-authorized offers)

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [threat model](threat-model.md), [pre-authorized code spec](../openid4vci-pre-authorized-code/spec.md),
  [VC settings](../openid4vc-settings/spec.md)

## Problem

A pre-authorized offer may carry a transaction code (`tx_code`, a PIN the user types in the wallet). It protects an
offer someone else saw or intercepted, such as a QR code photographed over the user's shoulder. OpenID4VCI 1.0
(section 4.1.1) RECOMMENDS sending it "via a separate channel"; section 13.6.1 gives text message and email as
examples. The ARF (section 6.6.2.7, "User activates the PID") describes the same idea for PID activation: a code sent through a trusted channel to an address the
provider already knows.

Until now the server returned the code to the issuer backend, which had to send it itself. Most backends show it next
to the QR code, which defeats it.

## Scope

- The server sends the code by SMS or email, through the notification senders under Connections, to an address read
  from the user's profile.
- An administrator sets the default channel in the `openid4vc` section; an offer may choose a channel within that policy.
- Out of scope: per credential configuration policies (the backend decides per offer), letters, push notifications,
  resending a code (create a new offer).

## Design

### Settings

`preAuthorizedCode.txCodeDelivery` in the `openid4vc` section (`openid4vci.pre_authorized_code.tx_code_delivery` in
`deployment.yaml`):

| Field | Meaning |
|---|---|
| `channel` | Default channel: `response` (also when empty; the deployment default), `sms` or `email`. |
| `sms`, `email` | `senderId` (empty: channel off; the deployment default), `userAttribute` (`mobile_number` / `email` when empty), `templateHandle` (empty: built-in text; the deployment default is `wallet-tx-code`). |
| `requireVerifiedRecipient` | Send only to an attribute listed in the user's `verifiedAttributes` (default `false`). |

Validation: a known channel; the sender of the default channel set; identifiers at most 128 characters without
spaces. The sender's existence is checked when sending, as senders can be deleted later.

The block follows the `openid4vc` section's rules ([VC settings](../openid4vc-settings/spec.md)): it may be set per
project through an [per-project VC settings](../openid4vc-project-settings/spec.md), and the project of the offered credential
configurations decides which value applies. On a data plane the section is read-only through the API; it
changes by import or by a control plane deployment, which carries only the blocks set on the control plane,
so each data plane keeps its `deployment.yaml` base for the rest.

### Offer creation

`tx_code` decides whether an offer has a code, unless `txCodeRequired` forces one. `tx_code.delivery` may name a
channel:

| Default channel | `delivery` empty | `response` | `sms` / `email` |
|---|---|---|---|
| `response` | returned | returned | sent, if that channel has a sender |
| `sms` / `email` | sent by the default channel | refused | sent, if that channel has a sender |

A requested channel without a sender, or an unknown channel, is `invalid_request`.

When the server sends the code (`internal/openid4vci/txcode_delivery.go`):

1. The recipient is read from the user's attribute; a missing, malformed or (when required) unverified recipient is
   `invalid_request`. There is no fallback to the response.
2. When the backend gave no `tx_code.description`, the offer's description says where the code went, with the
   recipient masked (`+47••••••12`, `j•••@example.com`).
3. The message is the channel's notification template (data `code`, `expiresInMinutes`, `credentialIssuer`) or a
   built-in English text when the handle is empty. The default resources provide an SMS and an email template with the
   handle `wallet-tx-code`, the default of both channels, with their texts in the `notification` translations
   (`walletTxCode.*`). When that default template is missing, the built-in text is sent; any other missing template
   fails the offer.
4. The code is sent before the offer and its pre-authorized code are stored. A failed send creates nothing and
   returns `500 server_error`; the log names the channel and the sender's error code only.
5. The response has `tx_code_delivery {channel, destination}` and no `tx_code`.

The notification sender service and the template renderer are passed to `openid4vci.Initialize`; without them a
sending channel is refused (`ErrPolicy`, returned as `500 server_error`).

### Console

VC Settings → Pre-authorized offers and PIN: the channel, then each channel's provider (picked from
`GET /connections?category=sms-provider|email-provider`, typed by id when the list cannot be read), user attribute
and template, and the verified recipient switch.

## Tests

- `internal/openid4vci/txcode_delivery_test.go`: SMS and email delivery, code never returned and equal to the stored
  digest, description, template and custom attribute, response refused when the server sends, refusals (no recipient,
  malformed, unverified, channel off, unknown channel), failed send and missing template create no offer, masking.
- `internal/openid4vc/openid4vc_test.go`: validation of the delivery settings.
- Console: model round trip and validation; component test choosing SMS and a provider.
- e2e (local, outside this repository): `e2e-scripts/txcode-delivery-e2e.mjs` with a custom SMS provider posting to a local capture server.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-13 | First version, aligned with the implementation. |
