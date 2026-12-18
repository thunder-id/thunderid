# Transaction Code Delivery: Threat Model

- **Version:** 0.1
- **Related documents:** [spec](spec.md)

| # | Threat | Mitigation |
|---|---|---|
| 1 | The PIN is shown next to the QR code, so whoever sees the screen holds both. | The server sends the PIN by SMS or email; a sent code is never in the API response. |
| 2 | A backend asks for the code in the response to bypass the administrator's channel. | `delivery: response` is refused when the default channel is `sms` or `email`. |
| 3 | A caller sends the code to an address it controls. | The recipient is read from the user's profile only; the request carries no address. |
| 4 | A missing recipient silently downgrades to the response. | Refused with `invalid_request`; no fallback. |
| 5 | An attacker who changed the user's phone or email in the profile receives the PIN. | Optional `requireVerifiedRecipient`; profile changes follow the user management permissions and audit. |
| 6 | An offer exists whose code never reached the user. | The code is sent before the offer is stored; a failure stores nothing. |
| 7 | The API response or the offer reveals the user's phone number or email. | Only a masked recipient (`+47••••••12`, `j•••@example.com`) is returned and put in the offer description. |
| 8 | The code leaks in logs or audit events. | Logs name the channel and the sender error code only; the audit event never records the code. |
| 9 | Brute force of a short code. | Unchanged: length 4..12, at most 10 attempts in the VC settings (3 by default), single-use offer with a bounded lifetime. See the [pre-authorized code threat model](../openid4vci-pre-authorized-code/threat-model.md). |
| 10 | SMS interception (SIM swap, SS7). | SMS stays a choice of the administrator; email, verified recipients and short offer lifetimes reduce exposure. Wallet attestation and key attestation still apply at redemption. |
| 11 | Message flooding of a user through repeated offers. | Creating offers needs `org:vc:issue` on the user's organization unit and is audited (`credential_offer.create`). |
| 12 | A malicious template injects content. | Templates are managed by administrators; SMS bodies are text; email bodies follow the template renderer's escaping of context values. |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-13 | First version, aligned with the implementation. |
