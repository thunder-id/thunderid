# Webhooks Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** Threat model (to be written), [#6841](https://github.com/thunder-id/thunderid/issues/6841), [#5588](https://github.com/thunder-id/thunderid/issues/5588), [#7167](https://github.com/thunder-id/thunderid/issues/7167), [#5591](https://github.com/thunder-id/thunderid/issues/5591), [Account locks and suspensions specification](../account-lock-and-suspension/spec.md), [Extension executor specification](../extension-executor/spec.md), [Standard Webhooks](https://www.standardwebhooks.com/), [OpenID Shared Signals Framework 1.0](https://openid.net/specs/openid-sharedsignals-framework-1_0.html), [OpenID RISC Profile 1.0](https://openid.net/specs/openid-risc-1_0.html), [OpenID CAEP 1.0](https://openid.net/specs/openid-caep-1_0.html)

## Summary

When an identity changes in ThunderID, the organization's other systems cannot find out. A user is created, a password is reset, an email address is changed, an account is suspended or deleted, and every downstream system either polls the management API or drifts out of sync. A passkey provider keeps passkeys for a user who no longer exists. A CRM keeps an email address the user replaced. The only outbound call available today is the HTTP request executor, which runs inside a flow, so it never sees a change made through the management API, SCIM, or an administration flow, and it has no delivery guarantee.

This specification adds webhooks: an organization subscribes an HTTPS endpoint to a catalogue of identity lifecycle events, and ThunderID delivers each matching event to that endpoint after the change commits, without delaying or failing the operation that caused it.

One decision governs the rest:

> There is one event catalogue, emitted after commit by the service that owns the change. A webhook delivers it as plain JSON signed per Standard Webhooks. The catalogue's meanings follow RISC and CAEP, so Shared Signals can later deliver the same events as Security Event Tokens without a second event model.

That decision has three consequences.

- **Webhooks are easy to consume.** The body is readable JSON with a flat event type. The signature is an HMAC in a header, verified with a shared secret and an existing Standard Webhooks library in most languages. A receiver needs no JOSE library, no key discovery, and no key cache.
- **The vocabulary is the standards' vocabulary.** Where a catalogue event has the same meaning as a RISC or CAEP event, its fields and values follow that event, and the catalogue records the mapping. That is what lets Shared Signals (#7167) render the same events as Security Event Tokens later. See [Relation to Shared Signals](#relation-to-shared-signals).
- **Every path is covered.** Events are emitted by the user service and the identity governance service, not by flow executors. A change made in a registration flow, a recovery flow, an administration flow, the management API, or SCIM produces the same event.

**In scope:**

- the first catalogue of identity lifecycle events for users, listed in [The event catalogue](#the-event-catalogue);
- subscription management through the API, the Console, and declarative resources;
- signing secrets, shown once and rotated with an overlap;
- durable, at-least-once delivery with retries, backoff, and a failed state;
- delivery visibility and manual redelivery for operators;
- a test event an operator can send to check an endpoint.

**Out of scope** (future specifications):

- the actions half of #6841: pre-issue token, pre-update password, and pre-update profile extension points;
- Shared Signals: discovery, stream management, Security Event Token rendering, push and poll delivery, and subject subscriptions (#7167);
- events for groups and roles, sign-in and sessions, tokens, consent, organization units, applications, and agents;
- events for agents and applications as subjects. The catalogue covers users only;
- asymmetric webhook signatures. See [Open questions](#open-questions);
- ordering guarantees.

## Architecture

```mermaid
flowchart LR
    subgraph Owners["Services that own the change"]
        US["User service<br/>create, update, credentials, delete"]
        IG["Identity governance service<br/>suspend, unsuspend, lock, unlock"]
    end

    subgraph Bus["Event bus (#5588)"]
        WC["webhook category<br/>at_least_once"]
    end

    subgraph WH["Webhook package"]
        FAN["Fan-out subscriber<br/>match subscriptions, render JSON,<br/>write deliveries"]
        OUT[("WEBHOOK_DELIVERY<br/>runtime_persistent")]
        WK["Delivery workers<br/>lease, sign, POST, retry"]
    end

    SUBS[("Webhook subscriptions<br/>with signing secrets")]
    CONN["HTTP endpoint connection"]
    RCV["Receiver"]

    US -->|after commit| WC
    IG -->|after commit| WC
    WC --> FAN
    FAN --> SUBS
    FAN --> OUT
    OUT --> WK
    WK --> SUBS
    WK --> CONN
    WK -->|"POST application/json<br/>webhook-id, webhook-timestamp,<br/>webhook-signature"| RCV
```

| Component | Owner package | Responsibility |
|---|---|---|
| Event catalogue | `internal/webhook` | Event types, the fields each carries, its Shared Signals mapping, and the payload type published on the event bus |
| Emitters | `internal/user`, `internal/identitygovernance` | Publish a webhook payload after the change commits. They never render a body or know about subscriptions |
| Fan-out subscriber | `internal/webhook` | Subscribes to the `webhook` category on the event bus, matches subscriptions, renders the JSON body, and writes one delivery record per matching subscription |
| Delivery store | `internal/webhook` | The `WEBHOOK_DELIVERY` table in the runtime persistent database |
| Delivery workers | `internal/webhook` | Lease due deliveries, sign them, POST them, classify the response, and schedule a retry or a final state |
| Subscription service | `internal/webhook` | Create, read, update, and delete subscriptions in every store mode, with declarative resources, export, and import. Generates, encrypts, and rotates signing secrets |
| Management API and Console | `internal/webhook`, `frontend` | Subscriptions, secret rotation, delivery history, redelivery, and test events |

The feature uses these existing seams:

| Seam | Use |
|---|---|
| Event bus | Carries the webhook payload from the emitter to the fan-out subscriber. The `webhook` category requires the `at_least_once` guarantee from #5588 |
| HTTP endpoint connection | Holds the receiver URL, the timeout, and any additional authentication header, with secrets encrypted at rest. A subscription references a connection by id, as the extension executor does, so the `https` rule and credential storage are not reimplemented |
| Model encryption (`cmodels`) | Encrypts signing secrets at rest, as it does connection credentials |
| Secret resolver | Resolves a signing secret given as a secret reference in a declarative subscription |
| Shared HTTP client | Issues the request with redirects refused and, while `server.allow_private_addresses` is false, the SSRF-safe dialer |
| Identity governance lock notifier | `NotifyLockFormed` already fires when an automatic lock forms. The governance service publishes the lock event from the same point |

Ownership boundary: the services that own a change decide that an event happened and what it says. The webhook package decides who receives it and in what form. The user service and the governance service take no dependency on subscriptions, HTTP, or signing.

## Detailed design

### The event catalogue

Event types are lowercase dotted names. Each event's meaning is fixed against RISC and CAEP: a standard event is listed as its equivalent only where a receiver that understands the standard event could act on the ThunderID event without knowing it came from ThunderID. That column decides which events a Shared Signals stream can carry later. It has no effect on webhook delivery.

| Event type | Sent when | Not sent when | Shared Signals equivalent |
|---|---|---|---|
| `user.created` | A user is created by any path: registration flow, invite, management API, SCIM, or an administration flow | A user is activated from an invite. See `user.activated` | None |
| `user.activated` | A user created by invite completes the invite and sets their first credential | A user created with a credential, or a credential set later | None |
| `user.credential.changed` | A password is created, updated, or revoked for a user, by any path | A credential other than a password changes. Other credential types are a future catalogue entry | CAEP `credential-change` |
| `user.identifier.changed` | The stored value of a user's email address, mobile number, or username changes | The value is unchanged, or only its verification state changes | RISC `identifier-changed`, for email address and mobile number only |
| `user.suspended` | A suspension of a user commits | The user was already suspended, or an automatic lock forms | RISC `account-disabled` |
| `user.unsuspended` | A suspension of a user is released | An automatic lock is released | RISC `account-enabled` |
| `user.locked` | An automatic lock forms on a user, or an unsuspend leaves the user on the account-wide lock | A lock lapses by time. Lapse is not observed | None |
| `user.unlocked` | `Unlock` clears a user's locks, from an administration flow or a recovery flow | A lock lapses by time | None |
| `user.deleted` | A user is deleted, by any path | The delete fails or deletes nothing | RISC `account-purged` |

Why the boundaries fall where they do:

- **Activation is not `account-enabled`.** `account-enabled` is the counterpart of `account-disabled` and tells a receiver to restore an account it had blocked. An invited user was never blocked. Activation has its own event, and it never sends a second `user.created`.
- **A lock is not a suspension.** A lock is automatic and usually temporary, and recovery releases it. A receiver that treats a lockout as `account-disabled` would block a user for something that clears itself. Suspension is the administrative hold, so suspension is what maps to `account-disabled`. Locks have no Shared Signals equivalent.
- **Username is an identifier for webhooks, but not for RISC.** A webhook receiver keeping a copy of the user wants one event for any identifier, so `user.identifier.changed` covers all three and names the attribute. RISC defines `identifier-changed` for an email address or a phone number, so only those two attributes map to it.
- **Lapse is not an event.** A lock that expires by time changes nothing in storage, so there is no commit to emit from. `user.locked` carries the lock's end time so a receiver can work out when it lapses.

### Combined events

One change can produce more than one event. Each event is its own delivery. Every delivery produced by one change carries the same `transactionId`, so a receiver can tell they belong together.

| Change | Events, in the same `transactionId` |
|---|---|
| A user completes an invite and sets a password | `user.activated`, then `user.credential.changed` (`changeType: create`) |
| A user is created with a password | `user.created`, then `user.credential.changed` (`changeType: create`) |
| A suspended user is unsuspended | `user.unsuspended`, then `user.locked` (`scope: account`), because unsuspend lands a user on the account-wide lock |
| A recovery flow sets a new password and releases the lock | `user.credential.changed` (`changeType: update`), then `user.unlocked` |
| Email and username change in one update | `user.identifier.changed` for each attribute |

The order in the table is the order of publication. Delivery does not preserve it. See [Ordering and duplicates](#ordering-and-duplicates).

### The payload

A delivery body is a JSON object, sent with `Content-Type: application/json`. It follows the Standard Webhooks payload structure: `type`, `timestamp`, and `data`, plus `transactionId`.

```json
{
  "type": "user.credential.changed",
  "timestamp": "2026-12-09T08:00:00.123456Z",
  "transactionId": "0193a6f4-8c1d-7f00-8a11-2b3c4d5e6f70",
  "data": {
    "userId": "0193a6f0-1111-7aaa-8bbb-ccccdddd0001",
    "ouId": "0193a6e0-3333-7ccc-8ddd-eeeeffff0003",
    "initiatingEntity": "user",
    "credentialType": "password",
    "changeType": "update"
  }
}
```

| Field | Value |
|---|---|
| `type` | The event type |
| `timestamp` | When the change committed, RFC 3339 in UTC to the microsecond |
| `transactionId` | The event bus envelope ID of the change. Shared by every event that one change produces |
| `data.userId` | The user's ID. The subject is always named by ID, never by email address or username |
| `data.ouId` | The user's organization unit. For `user.deleted`, the unit the user was in when deleted |
| `data.initiatingEntity` | Who caused the change, see below |
| Other `data` fields | Per event, below |

Fields of each event, in addition to `userId`, `ouId`, and `initiatingEntity`:

| Event type | Fields |
|---|---|
| `user.created` | `userType` |
| `user.activated` | None |
| `user.credential.changed` | `credentialType: password`. `changeType`: `create` when the user had no password, `update` when one is replaced, `revoke` when one is invalidated without a replacement. The values are CAEP's |
| `user.identifier.changed` | `attribute`: `email`, `mobileNumber`, or `username`. `newValue`: the new value |
| `user.suspended` | None. The operator note is free text and is not shared |
| `user.unsuspended` | None |
| `user.locked` | `scope`: `account`, or the authentication method the lock applies to. `until`: the lock's end time, or absent for a lock that does not expire by time |
| `user.unlocked` | None |
| `user.deleted` | None |

`initiatingEntity` takes the CAEP `initiating_entity` values:

| Value | When |
|---|---|
| `user` | The subject changed their own account: self-registration, self-service profile or credential update, a recovery flow, or completing an invite |
| `admin` | An operator or an administration flow made the change, through the API, SCIM, the Console, or an administrator-initiated flow |
| `policy` | ThunderID made the change by rule, such as an automatic lock after failed attempts |
| `system` | Anything else |

Every event carries `initiatingEntity`, so a receiver can tell a self-service delete from an administrator's delete with one field. No event carries a credential, a credential's hash, an invite token, the operator note, or the operator's identity.

A receiver must ignore fields it does not recognize. Adding a field to an event is not a breaking change. Removing a field or changing its meaning is, and is done only under a new event type.

### Signing

Each delivery is signed per Standard Webhooks, so a receiver can verify it with a Standard Webhooks library or a few lines of HMAC code.

| Header | Value |
|---|---|
| `webhook-id` | The delivery ID, a UUIDv7. Stable across every attempt and redelivery of one delivery |
| `webhook-timestamp` | The time of this attempt, in integer seconds since the epoch |
| `webhook-signature` | Space-separated `v1,<signature>` entries, one per active secret |

The signature is HMAC-SHA256 over `{webhook-id}.{webhook-timestamp}.{body}`, base64 encoded. The HMAC key is the secret's decoded bytes: the `whsec_` prefix is removed and the rest is base64 decoded. The body is the exact bytes sent. Because the timestamp is signed and changes per attempt, a receiver can reject a request whose timestamp is outside its tolerance and so refuse a replayed request. Standard Webhooks libraries default to five minutes.

**The signing secret** is 32 random bytes, presented as `whsec_` followed by their base64 encoding.

- ThunderID generates it when a subscription is created, and returns it in the create response only. It is never returned by a read.
- It is stored encrypted with model encryption.
- A declarative subscription gives its secret as a secret reference, resolved by the secret resolver. ThunderID does not generate one for it, and the API cannot rotate it; the operator rotates it in the source the reference points to.

**Rotation** issues a new secret and keeps the previous one for `webhook.secret_rotation_overlap`. During the overlap every delivery carries two signatures, one per secret, so a receiver verifies successfully whether it has switched to the new secret yet or not. When the overlap ends, the previous secret is deleted. A second rotation during an overlap is refused, so there are never more than two secrets.

The HTTP endpoint connection's own authentication, when configured, is sent as well. It authenticates ThunderID to a gateway in front of the receiver. The signature is what proves the body came from ThunderID and was not changed.

### Emission

Each emitter publishes one webhook payload to the event bus after its transaction commits, never inside it. The payload carries the event type, the user's ID and organization unit, `initiatingEntity`, and the event's fields. A change whose transaction fails publishes nothing.

| Emitter | Method or point | Events |
|---|---|---|
| User service | `CreateUser`, `CreateUserByPath` | `user.created`, and `user.credential.changed` when the user is created with a password |
| User service | `UpdateUser`, `UpdateUserAttributes`, `UpdateSelfUserAttributes` | `user.identifier.changed`, by comparing the stored values before and after the write |
| User service | `UpdateUserCredentials`, `UpdateSelfUserCredential` | `user.credential.changed` (`create` or `update`), and `user.activated` when the write completes an invite |
| User service | `RemoveUserCredential` | `user.credential.changed` (`revoke`) |
| User service | `DeleteUser` | `user.deleted` |
| Identity governance service | `Suspend` | `user.suspended`, only when the write placed a new hold. A repeat suspend that rewrote nothing publishes nothing |
| Identity governance service | `Unsuspend` | `user.unsuspended`, then `user.locked` when the user lands on the account-wide lock |
| Identity governance service | Lock formation, at the point that calls `NotifyLockFormed` | `user.locked` |
| Identity governance service | `Unlock` | `user.unlocked`, only when a lock was in force |

Two points need care:

- **Knowing that a credential write completes an invite.** The user service cannot see flow state. The credential setter already knows when it is consuming an invite token, so the credential write takes an origin argument, and the credential setter passes `invite` when it does. The user service emits `user.activated` only for that origin. A caller cannot set the origin through the API.
- **SCIM and the management API share the service methods.** SCIM calls the same user service methods, so it needs no emission of its own and cannot drift from the other paths.

The emitter learns `initiatingEntity` from the request context: the authenticated caller is the subject, an operator, or ThunderID itself. A flow carries its type, so a recovery flow is `user` and an administrator-initiated flow is `admin`.

Publication is not allowed to fail the operation. If the publish call returns an error, the emitter logs it with the trace ID and the event type, increments a metric, and returns the operation's own result. The window this leaves is recorded in the threat model.

The emitted payload is the catalogue event, not a webhook body. It holds no subscription, rendering, or signing detail, so a Shared Signals transmitter can consume the same payload later.

### Fan-out

The fan-out subscriber handles each event from the `webhook` category:

1. Read the enabled subscriptions that list the event's type.
2. Keep those whose organization unit scope contains the user's organization unit. A subscription with no scope matches every user.
3. Render the JSON body once.
4. Write one `WEBHOOK_DELIVERY` record per kept subscription, in one transaction, with the body, status `pending`, and a due time of now.
5. Return success to the event bus, which then counts the event as delivered.

The handler is idempotent on the pair of event bus envelope ID and subscription ID, enforced by a unique index. The at-least-once bus may hand the same event over twice, and the second hand-over writes nothing new.

The body is stored, so every attempt of a delivery sends the same bytes. The signature is not: it covers the attempt's timestamp, and it uses the secrets active at the time of the attempt.

### Delivery

Delivery workers run in every replica. A worker claims a batch of due records by setting a lease owner and a lease expiry in one guarded update, so two replicas never attempt the same record at once. A record whose lease has expired is due again, which recovers deliveries a crashed replica had claimed.

For each claimed record, the worker:

1. Resolves the subscription and its HTTP endpoint connection. A subscription that has been disabled or deleted since the record was written ends the record as `cancelled`, with no request.
2. Signs the stored body with the subscription's active secrets.
3. POSTs the body to the connection URL with the signing headers, `Content-Type: application/json`, and the connection's headers and authentication. Redirects are refused. The timeout is the connection's timeout, capped at `webhook.request_timeout`.
4. Classifies the response, reading at most 4 KiB of the body.

| Response | Outcome |
|---|---|
| Any `2xx` | `delivered` |
| `410` | `failed`, and the subscription is disabled. See below |
| Any other status, including `3xx` and `4xx`, a timeout, or a connection error | Retry |

Every response other than `2xx` is a failed attempt, as Standard Webhooks defines it. A `4xx` is retried like any other failure, because a receiver often returns one for a transient cause: a deploy that briefly rejects requests, a misconfigured gateway, or a secret rotated on one side before the other.

Retries follow `webhook.retry_schedule`, a list of delays. The first attempt is immediate. Each delay in the list is the wait before the next retry, with random jitter of up to 10% of the delay added so that deliveries to a receiver that comes back do not all arrive at once. The default is the Standard Webhooks example schedule, which spans about three days: 5 seconds, 5 minutes, 30 minutes, 2 hours, 5 hours, 10 hours, 14 hours, 20 hours, and 24 hours. A `Retry-After` header on a `429` or `503` is honored when it is later than the scheduled delay, capped at the last delay in the schedule. A record ends as `failed` when an attempt fails and the schedule has no delay left.

**A `410 Gone`** means the receiver has removed the endpoint and wants no more deliveries. The delivery ends as `failed`, and the subscription is set to `disabled` with `disabledReason` `gone`. Its other pending deliveries end as `cancelled` when a worker next claims them, as for any disabled subscription, and the fan-out writes no new ones. An operator re-enables the subscription once the endpoint is back. A declarative subscription cannot be changed by ThunderID, so for one the delivery ends as `failed`, a warning names the subscription, and later events are still delivered until the operator removes or fixes it in its source.

A failed record stays in the store until retention removes it, so an operator can see it and redeliver it. Redelivery resets the attempt count and the due time and keeps the delivery ID, so a receiver that did get an earlier attempt recognizes the duplicate by `webhook-id`.

`delivered`, `failed`, and `cancelled` records are deleted after `webhook.delivery_retention`. Their bodies include new email addresses, mobile numbers, and usernames, so they are not kept longer than an operator needs to troubleshoot.

On shutdown, a worker stops claiming, waits up to the request timeout for requests in flight, and then exits. A record it did not finish keeps its lease, and another replica picks it up when the lease expires.

### Ordering and duplicates

Delivery is at least once and unordered. A retried event can arrive after a later event for the same user, and an event can arrive more than once.

Receivers are told to:

- deduplicate on `webhook-id`, which is stable across attempts and redeliveries of one delivery;
- order by `timestamp` in the body, not by arrival or by `webhook-timestamp`;
- treat an event as a signal to re-read the user from ThunderID when the current state matters, rather than applying events as a log. `user.deleted` is the exception, because there is nothing left to read.

The receiver documentation states these rules.

### Test events

An operator can send a test event to a subscription. ThunderID builds a body with the type `webhook.test` and `data` holding only the subscription ID, signs it as any delivery, and sends it immediately through the same path, without retries. The API returns the outcome: delivered, or the status code returned. A test event is not stored as a delivery record, and `webhook.test` is not in the catalogue, so no subscription lists it.

### Relation to Shared Signals

Webhooks and Shared Signals are two ways to deliver the same catalogue. This specification builds the first. #7167 builds the second on what is built here.

| | Webhook | Shared Signals stream |
|---|---|---|
| Configured by | An operator, as a webhook subscription | A receiver, through the Shared Signals stream management API |
| Body | The JSON payload in this specification | A Security Event Token: a signed JWT whose `events` claim holds the RISC or CAEP event |
| Signature | HMAC with a shared secret, per Standard Webhooks | JWS with the deployment's signing key, verified against the JWKS endpoint |
| Events | Every catalogue event | Only events with a Shared Signals equivalent in [The event catalogue](#the-event-catalogue) |

How one event reaches both:

- The emitter publishes one catalogue event. It does not know about webhooks or streams.
- A fan-out finds every webhook subscription and every Shared Signals stream that wants the event. Each delivery is rendered at that point: JSON for a webhook, a Security Event Token for a stream.
- A receiver gets the format of the channel it configured. A receiver with only a webhook subscription never receives a Security Event Token, and a stream receiver never receives the JSON body. A receiver that configures both receives both, by its own choice.
- The delivery store, retries, leasing, and workers are expected to be shared. #7167 decides that, and nothing here prevents it.

Events with no Shared Signals equivalent, `user.created`, `user.activated`, `user.locked`, and `user.unlocked`, stay webhook-only. A Shared Signals receiver would not understand a ThunderID-defined event type. `user.identifier.changed` maps to RISC `identifier-changed` only when `attribute` is `email` or `mobileNumber`; a username change stays webhook-only.

This is why the catalogue's meanings are fixed against RISC and CAEP now. A field value that drifted from the standard, such as a `changeType` outside CAEP's values, would have to be translated, or would prevent the event from being carried on a stream at all.

### Data model

**`WEBHOOK_SUBSCRIPTION`** in the `config` database, for the mutable store mode. The file-based and composite store modes follow the existing management resource conventions.

| Column | Type | Notes |
|---|---|---|
| `DEPLOYMENT_ID` | `VARCHAR(255)` | Part of the primary key |
| `ID` | `VARCHAR(36)` | UUIDv7, part of the primary key |
| `NAME` | `VARCHAR(255)` | Unique per deployment |
| `DESCRIPTION` | `VARCHAR(1024)` | Optional |
| `CONNECTION_ID` | `VARCHAR(36)` | The HTTP endpoint connection |
| `EVENT_TYPES` | `TEXT` | JSON array of event types |
| `OU_ID` | `VARCHAR(36)` | Optional organization unit scope |
| `STATUS` | `VARCHAR(16)` | `enabled` or `disabled` |
| `DISABLED_REASON` | `VARCHAR(16)` | `gone` when ThunderID disabled the subscription after a `410`, otherwise null. Cleared when the subscription is enabled again |
| `SECRET` | `TEXT` | Encrypted signing secret |
| `PREVIOUS_SECRET` | `TEXT` | Encrypted previous secret during a rotation overlap, otherwise null |
| `PREVIOUS_SECRET_EXPIRES_AT` | `TIMESTAMP` | End of the overlap, otherwise null |
| `CREATED_AT`, `UPDATED_AT` | `TIMESTAMP` | |

**`WEBHOOK_DELIVERY`** in the `runtime_persistent` database.

| Column | Type | Notes |
|---|---|---|
| `DEPLOYMENT_ID` | `VARCHAR(255)` | Part of the primary key |
| `ID` | `VARCHAR(36)` | UUIDv7, part of the primary key. Sent as `webhook-id` |
| `SUBSCRIPTION_ID` | `VARCHAR(36)` | |
| `EVENT_ID` | `VARCHAR(36)` | Event bus envelope ID, sent as `transactionId`. Unique with `SUBSCRIPTION_ID` |
| `EVENT_TYPE` | `VARCHAR(255)` | For filtering in the API |
| `SUBJECT_ID` | `VARCHAR(36)` | The user ID, for filtering in the API |
| `BODY` | `TEXT` | The rendered JSON body |
| `STATUS` | `VARCHAR(16)` | `pending`, `delivered`, `failed`, or `cancelled` |
| `ATTEMPTS` | `INTEGER` | |
| `NEXT_ATTEMPT_AT` | `TIMESTAMP` | |
| `LEASE_OWNER`, `LEASE_EXPIRES_AT` | `VARCHAR(255)`, `TIMESTAMP` | Null when not claimed |
| `LAST_STATUS_CODE`, `LAST_ERROR` | `INTEGER`, `VARCHAR(255)` | Last response status, or a ThunderID error kind such as `timeout`. Never the response body |
| `CREATED_AT`, `UPDATED_AT` | `TIMESTAMP` | |

Indexes: `(DEPLOYMENT_ID, STATUS, NEXT_ATTEMPT_AT)` for claiming, `(DEPLOYMENT_ID, SUBSCRIPTION_ID, CREATED_AT)` for the delivery list, and the unique `(DEPLOYMENT_ID, EVENT_ID, SUBSCRIPTION_ID)`.

### API

All routes need the webhook management permission, a new `webhook` resource under the existing system permission tree with view and manage actions. A subscription with an organization unit scope is visible and manageable only by an operator whose access covers that unit.

| Method and path | Purpose |
|---|---|
| `POST /webhook-subscriptions` | Create a subscription. The response carries the signing secret, once |
| `GET /webhook-subscriptions` | List subscriptions |
| `GET /webhook-subscriptions/{id}` | Read a subscription. Never carries a secret |
| `PUT /webhook-subscriptions/{id}` | Replace a subscription. Does not change the secret |
| `DELETE /webhook-subscriptions/{id}` | Delete a subscription. Its pending deliveries end as `cancelled` |
| `POST /webhook-subscriptions/{id}/rotate-secret` | Issue a new secret, returned once, and start the overlap |
| `POST /webhook-subscriptions/{id}/test` | Send a test event and return the outcome |
| `GET /webhook-subscriptions/{id}/deliveries` | List deliveries, newest first, filtered by `status`, `eventType`, and `subjectId` |
| `POST /webhook-subscriptions/{id}/deliveries/{deliveryId}/redeliver` | Return a `failed` or `cancelled` delivery to `pending` |
| `GET /webhook-event-types` | List the catalogue: each event's type, description, and Shared Signals equivalent |

Create request:

```json
{
  "name": "CRM sync",
  "description": "Keeps the CRM contact record in step with the user.",
  "connectionId": "0193a6e0-2222-7bbb-8ccc-ddddeeee0002",
  "eventTypes": ["user.created", "user.identifier.changed", "user.deleted"],
  "ouId": null,
  "status": "enabled"
}
```

Create response: the subscription, with its `id`, and `secret` carrying the `whsec_` value. The rotate response carries the new `secret` and `previousSecretExpiresAt`.

Validation:

- `connectionId` names an existing HTTP endpoint connection. Deleting a connection that a subscription references is refused through the existing resource dependency registry.
- `eventTypes` is non-empty and every entry is in the catalogue.
- `ouId`, when set, names an existing organization unit.
- `rotate-secret` is refused for a declarative subscription and during an overlap.

A delivery in the list carries its ID, event type, subject ID, status, attempts, next attempt time, last status code, last error, and timestamps. It does not carry the body, which holds personal data. An operator correlates through the subject ID.

### UI

The Console adds a Webhooks page with:

- the subscription list;
- a create and edit form: name, description, a connection picker filtered to HTTP endpoint connections, an event type checklist from the catalogue, an organization unit picker, and an enabled toggle;
- a dialog that shows the signing secret once after create and after rotation, with a copy action and a statement that it will not be shown again;
- Rotate secret and Send test event actions;
- a Deliveries tab with filters and a Redeliver action on failed rows.

Mockups are to be added under `assets/` before this specification is accepted.

### Configuration

All keys are deployment-level.

| Key | Default | Validation |
|---|---|---|
| `webhook.enabled` | `true` | When `false`, emitters still publish, the fan-out writes nothing, and the workers do not run |
| `webhook.worker_count` | `4` | 1 to 64, per replica |
| `webhook.request_timeout` | `15s` | 1s to 30s. Caps the connection's own timeout. Standard Webhooks recommends 15s to 30s |
| `webhook.retry_schedule` | `5s, 5m, 30m, 2h, 5h, 10h, 14h, 20h, 24h` | 1 to 20 delays, each 1s to 24h. Its length plus one is the number of attempts |
| `webhook.delivery_retention` | `168h` | 1h to 90d |
| `webhook.lease_duration` | `60s` | Longer than `request_timeout` |
| `webhook.secret_rotation_overlap` | `24h` | 1h to 30d |

The `webhook` event bus category is configured with the `at_least_once` guarantee. It is not configurable, because a best-effort setting would silently break the delivery contract.

### Dependency on the event bus

The event bus today holds events in memory and drops them on a full queue or at shutdown. The `webhook` category cannot ship on that. This specification depends on #5588 providing `at_least_once` for a category: the event is stored durably before `Publish` returns, and redelivered to the subscriber until it acknowledges. The webhook fan-out acknowledges only after its delivery records commit, so from that point the webhook delivery store owns the event.

Only that guarantee is needed from #5588. Multi-purpose events are not: a webhook payload is its own category, separate from the audit payload published from the same code path, so audit data is never exposed through a webhook by accident.

## Open questions

1. **Compromised accounts.** Marking an account as compromised is a requested trigger, but ThunderID has no compromised state today. Once it does, it may map to RISC `credential-compromise`, or to `account-disabled` with `reason: hijacking` if it also suspends the account. Deferred until that state exists.
2. **Users captured during migration.** Capturing a user from a previous platform at first sign-in is a requested trigger. ThunderID has no such capture today. When it does, decide whether it sends `user.created` or a separate event.
3. **Asymmetric signatures.** Standard Webhooks also defines `v2a` signatures: Ed25519 over the SHA-256 of the signed content, which also includes an endpoint ID. A receiver verifies them with a public key instead of a shared secret. The earlier `v1a` scheme is deprecated in favour of `v2a`. Decide whether a subscription may choose `v2a`.
4. **ThunderID events on Shared Signals streams.** Decide in #7167 whether a stream may opt in to webhook-only events under a ThunderID event URI, for receivers that ask for them.
5. **Other credential types.** CAEP `credential-change` covers passkeys (`fido2-platform`, `fido2-roaming`) and others. Decide which credential types join the catalogue next.

## Requirements

### R1. Lifecycle events reach subscribed endpoints

**Requirement:** An organization subscribes an HTTPS endpoint to catalogue events and receives each matching event after the change commits.

**Acceptance criteria:**

- **AC1.1:** Given an enabled subscription to `user.created`, when a user is created through the management API, then the endpoint receives a `user.created` body with the user's ID in `data.userId`.
- **AC1.2:** Given the same subscription, when a user is created through a registration flow, SCIM, or an invite, then the endpoint receives the same event with `initiatingEntity` `user` for registration and `admin` for the others.
- **AC1.3:** Given a subscription that does not list `user.created`, when a user is created, then that endpoint receives nothing.
- **AC1.4:** Given a subscription scoped to an organization unit, when a user outside that unit changes, then that endpoint receives nothing.
- **AC1.5:** Given a change whose transaction fails, when the operation returns an error, then no event is delivered for it.

### R2. Catalogue events carry the meanings in the catalogue

**Requirement:** Each catalogue event is sent when, and only when, [The event catalogue](#the-event-catalogue) says, with the fields in [The payload](#the-payload).

**Acceptance criteria:**

- **AC2.1:** Given a subscription to `user.credential.changed`, when a user resets their password through a recovery flow, then the body carries `credentialType` `password`, `changeType` `update`, and `initiatingEntity` `user`.
- **AC2.2:** Given a subscription to `user.identifier.changed`, when an operator changes a user's email address, then the body carries `attribute` `email`, the new address in `newValue`, and `initiatingEntity` `admin`.
- **AC2.3:** Given the same subscription, when a user's username changes, then the body carries `attribute` `username`.
- **AC2.4:** Given a subscription to `user.suspended`, when a user is suspended, then the body carries no operator note.
- **AC2.5:** Given a subscription to `user.suspended` and `user.locked`, when a user is locked by failed sign-ins, then the endpoint receives `user.locked` with `initiatingEntity` `policy`, and not `user.suspended`.
- **AC2.6:** Given a subscription to `user.deleted`, when a user is deleted by the user or by an operator, then the body carries the matching `initiatingEntity` and the user's last organization unit.
- **AC2.7:** Given any catalogue event, when its body is inspected, then it carries no credential, credential hash, invite token, operator note, or operator identity.

### R3. One change can produce several events without duplicating `user.created`

**Requirement:** A change produces the events in [Combined events](#combined-events), sharing one `transactionId`.

**Acceptance criteria:**

- **AC3.1:** Given an invited user, when the user completes the invite and sets a password, then the endpoint receives `user.activated` and `user.credential.changed` with `changeType` `create`, both with the same `transactionId`, and no `user.created`.
- **AC3.2:** Given a suspended user, when an operator unsuspends the user, then the endpoint receives `user.unsuspended` and `user.locked` with `scope` `account`, with the same `transactionId`.
- **AC3.3:** Given a suspended user, when an operator suspends the user again, then no event is sent.

### R4. Deliveries are signed per Standard Webhooks

**Requirement:** Every delivery carries Standard Webhooks headers and a signature made with the subscription's secret.

**Acceptance criteria:**

- **AC4.1:** Given a delivery, when the receiver verifies it with a Standard Webhooks library and the subscription's secret, then verification succeeds.
- **AC4.2:** Given a delivery whose body was changed in transit, when the receiver verifies it, then verification fails.
- **AC4.3:** Given a new subscription, when it is created, then the response carries the secret, and no later read of the subscription carries it.
- **AC4.4:** Given a rotation in progress, when a delivery is sent, then it carries two signatures, and a receiver holding either the new or the previous secret verifies it.
- **AC4.5:** Given a rotation whose overlap has ended, when a delivery is sent, then it carries one signature, made with the new secret.
- **AC4.6:** Given a delivery that is retried, when each attempt is sent, then every attempt carries the same `webhook-id` and body, and its own `webhook-timestamp`.

### R5. Delivery is durable and at least once

**Requirement:** An event that was published reaches every matching subscription at least once, or ends in a visible `failed` state.

**Acceptance criteria:**

- **AC5.1:** Given an endpoint that returns `503` twice and then `200`, when an event is delivered, then it is delivered on the third attempt.
- **AC5.2:** Given an endpoint that returns `400` and then `200`, when an event is delivered, then it is delivered on the second attempt.
- **AC5.3:** Given an endpoint that never succeeds, when every delay in `webhook.retry_schedule` has been used, then the delivery ends as `failed` with the last status recorded.
- **AC5.4:** Given a pending delivery, when every replica restarts, then the delivery is attempted after the restart.
- **AC5.5:** Given a replica that crashes while a delivery is claimed, when the lease expires, then another replica attempts the delivery.
- **AC5.6:** Given the event bus hands the same event to the fan-out twice, when the second hand-over is processed, then no second delivery is written for any subscription.
- **AC5.7:** Given an endpoint that responds with a redirect, when an event is delivered, then the redirect is not followed and the attempt is retried.
- **AC5.8:** Given a subscription with pending deliveries, when its endpoint returns `410`, then that delivery ends as `failed`, the subscription is `disabled` with `disabledReason` `gone`, its other pending deliveries end as `cancelled` with no request sent, and no new deliveries are written for it.
- **AC5.9:** Given a declarative subscription, when its endpoint returns `410`, then the delivery ends as `failed`, a warning names the subscription, and the subscription stays enabled.

### R6. Delivery never affects the operation

**Requirement:** A slow, failing, or unreachable endpoint, or a failure to publish, never delays or fails the change that caused the event.

**Acceptance criteria:**

- **AC6.1:** Given an endpoint that times out, when a user is created, then the create returns as quickly as with no subscription.
- **AC6.2:** Given the event bus refuses a publish, when a user is deleted, then the delete succeeds and the failure is logged with the trace ID and counted in a metric.

### R7. Operators manage subscriptions and see deliveries

**Requirement:** Operators create, change, test, and delete subscriptions, rotate secrets, list deliveries, and redeliver failed ones, through the API, the Console, and declarative resources.

**Acceptance criteria:**

- **AC7.1:** Given a subscription body with an event type not in the catalogue, when it is created, then the request is refused and nothing is stored.
- **AC7.2:** Given a subscription that references a connection, when the connection is deleted, then the delete is refused and names the subscription.
- **AC7.3:** Given a subscription, when an operator sends a test event, then the endpoint receives a signed `webhook.test` body and the API returns the outcome.
- **AC7.4:** Given a failed delivery, when an operator redelivers it, then it returns to `pending`, keeps its `webhook-id`, and is attempted again.
- **AC7.5:** Given a subscription declared as a declarative resource with a secret reference, when the server starts, then the subscription is active, signs with the referenced secret, and cannot be changed or rotated through the API.
- **AC7.6:** Given a deleted subscription with pending deliveries, when a worker next claims them, then they end as `cancelled` with no request sent.
- **AC7.7:** Given a delivery list response, when it is inspected, then it carries no delivery body.

### R8. Delivery records are not kept longer than configured

**Requirement:** Finished delivery records are deleted after `webhook.delivery_retention`.

**Acceptance criteria:**

- **AC8.1:** Given a delivered record older than `webhook.delivery_retention`, when retention runs, then the record is deleted.
- **AC8.2:** Given a pending record older than `webhook.delivery_retention`, when retention runs, then the record is kept.

### R9. The catalogue records each event's Shared Signals equivalent

**Requirement:** The catalogue states, for each event type, its RISC or CAEP equivalent or that it has none, so Shared Signals can deliver the same events later.

**Acceptance criteria:**

- **AC9.1:** Given the event type list endpoint, when it is read, then `user.credential.changed`, `user.identifier.changed`, `user.suspended`, `user.unsuspended`, and `user.deleted` name their equivalents, and `user.created`, `user.activated`, `user.locked`, and `user.unlocked` name none.
- **AC9.2:** Given an event with a Shared Signals equivalent, when its `data` is compared with the equivalent's members, then every enumerated value, such as `changeType` and `initiatingEntity`, is one the standard defines.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial specification. |
| 0.2 | 2026-12-09 | Deliver webhooks as JSON signed per Standard Webhooks instead of Security Event Tokens. Keep the catalogue's meanings fixed against RISC and CAEP, merge identifier changes into one event, and describe how Shared Signals delivers the same catalogue later. |
| 0.3 | 2026-12-11 | Align delivery with Standard Webhooks: key the HMAC with the decoded secret, retry every non-`2xx` response on the Standard Webhooks schedule of about three days, disable a subscription whose endpoint returns `410`, raise the default request timeout to 15s, and cite `v2a` for asymmetric signatures. |
