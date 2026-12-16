# VC Settings: Threat Model

- **Version:** 0.2
- **Related documents:** [spec](spec.md), [per-project VC settings](../openid4vc-project-settings/spec.md)

| # | Threat | Mitigation |
|---|---|---|
| 1 | An attacker with a token adds a wallet provider certificate and gets attestations of a rogue wallet accepted. | Writes need the `serverconfig:update` permission (`system`); on a data plane server configuration is read-only through the API, so deployment-wide writes come only from an import or a control plane deployment; every write is audited by the server-config service. |
| 2 | A malformed or oversized certificate list exhausts memory or breaks client authentication. | At most 64 certificates, each parsed at validation; anchors cached by certificate set. |
| 3 | An administrator weakens issuance silently (PIN off, key attestation dropped). | The console shows the merged value, with a lock notice when a declarative resource sets the section; a declarative resource locks the section; changes are audited. |
| 4 | A short PIN or unlimited attempts allow brute force of a pre-authorized offer. | Length 4..12 (0 means 6), attempts 0..10 (0 keeps the deployment value, 3 by default), offer TTL bounded to 30 days. |
| 5 | Requiring key attestations with no trusted provider rejects every wallet. | Validation refuses `requiredFor` when the settings laid over the deployment base trust no provider. |
| 6 | Turning status lists on or off at runtime orphans issued references or routes. | `statusList.enabled` must equal the deployment value. |
| 7 | (Reserved: the verifier's status check is not part of these settings.) |  |
| 8 | Unknown or misspelt fields are ignored and give a false sense of policy. | Strict decoding refuses unknown fields. |
| 9 | The server-config store is unavailable and the policy falls open. | `Lookup` falls back to the deployment value, not to an empty policy. |
| 10 | Credential revocation from the console by an unauthorised admin. | `PATCH /openid4vci/issued-credentials/{id}` needs `org:vc:issue` and OU authorisation of the user; revocation is terminal and audited. |
| 11 | A control plane deployment overwrites a data plane's own `deployment.yaml` policy with values nobody set. | Only the subsections set on the control plane are exported and deployed; each data plane keeps its `deployment.yaml` base for the others. |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.2 | 2026-12-13 | Data plane read-only through the API, PIN length default, `requiredFor` check over the base, partial deployment from a control plane (threat 11). |
