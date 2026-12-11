# Webhooks Specification

- **Status:** Draft
- **Version:** 0.14
- **Related documents:** Threat model (to be written), [#6841](https://github.com/thunder-id/thunderid/issues/6841), [#5588](https://github.com/thunder-id/thunderid/issues/5588), [Eventing framework specification (#5736)](https://github.com/thunder-id/thunderid/pull/5736), [Durable delivery proposal for the eventing framework (#5590)](https://github.com/thunder-id/thunderid/discussions/5590#discussioncomment-20588497), [#7167](https://github.com/thunder-id/thunderid/issues/7167), [#5591](https://github.com/thunder-id/thunderid/issues/5591), [Account locks and suspensions specification](../account-lock-and-suspension/spec.md), [Extension executor specification](../extension-executor/spec.md), [Control plane and data plane separation specification](../control-plane-data-plane-separation/spec.md), [Standard Webhooks](https://www.standardwebhooks.com/), [OpenID Shared Signals Framework 1.0](https://openid.net/specs/openid-sharedsignals-framework-1_0.html), [OpenID RISC Profile 1.0](https://openid.net/specs/openid-risc-1_0.html), [OpenID CAEP 1.0](https://openid.net/specs/openid-caep-1_0.html)

## Summary

When identity data changes in ThunderID, the organization's other systems cannot find out. A user is created, a password is reset, an email address is changed, an account is suspended or deleted, an agent's credential is rotated, a user joins a group, and every downstream system either polls the management API or drifts out of sync. A passkey provider keeps passkeys for a user who no longer exists. A CRM keeps an email address the user replaced. The only outbound call available today is the HTTP request executor, which runs inside a flow, so it never sees a change made through the management API, SCIM, or an administration flow, and it has no delivery guarantee.

This specification adds webhooks: an organization subscribes an HTTPS endpoint to a catalogue of events, and ThunderID delivers each matching event to that endpoint after the change commits, without delaying or failing the operation that caused it. It defines which changes become events, the webhook platform that delivers them, and the catalogue. The catalogue grows by milestone: the first covers users, and the examples throughout use user events.

One decision governs the rest:

> There is one event catalogue, emitted after commit by the service that owns the change, and a change joins it only if it meets the [criteria for a webhook event](#criteria-for-a-webhook-event). A webhook delivers it as plain JSON signed per Standard Webhooks. The catalogue's meanings follow RISC and CAEP, so Shared Signals can later deliver the same events as Security Event Tokens without a second event model.

That decision has three consequences.

- **Webhooks are easy to consume.** The body is readable JSON with a flat event type. The signature is an HMAC in a header, verified with a shared secret and an existing Standard Webhooks library in most languages. A receiver needs no JOSE library, no key discovery, and no key cache.
- **The vocabulary is the standards' vocabulary.** Where a catalogue event has the same meaning as a RISC or CAEP event, its fields and values follow that event, and the catalogue records the mapping. That is what lets Shared Signals (#7167) render the same events as Security Event Tokens later.
- **Every path is covered.** Events are emitted by the service that owns the data, such as the user service and the identity governance service, not by flow executors. A change made in a registration flow, a recovery flow, an administration flow, the management API, or SCIM produces the same event.

**In scope:**

- the criteria a change must meet to become a webhook event, for every kind of subject, in [Criteria for a webhook event](#criteria-for-a-webhook-event);
- the event catalogue and how it grows by milestone, in [The event catalogue](#the-event-catalogue) and [Milestones](#milestones). Milestone 1 delivers the user events;
- subscription management through the API, the Console, and declarative resources;
- signing secrets, shown once and rotated with an overlap;
- durable, at-least-once delivery with retries, backoff, and a failed state, from the moment an event is published;
- the event bus's durable delivery, as [proposed for the eventing framework in #5590](https://github.com/thunder-id/thunderid/discussions/5590#discussioncomment-20588497): an event stored once in `EVENT_STORE` and one `EVENT_DELIVERY` row per matching durable subscription, built in milestone 1 so that every later subscriber that needs durable delivery shares the same two tables;
- delivery visibility and manual redelivery for operators;
- a test event an operator can send to check an endpoint.

**Out of scope** (future specifications):

- the actions half of #6841: pre-issue token, pre-update password, and pre-update profile extension points;
- Shared Signals: discovery, stream management, Security Event Token rendering, push and poll delivery, and subject subscriptions (#7167);
- changes that do not meet the criteria, such as sign-in and token activity and configuration changes. See [Criteria for a webhook event](#criteria-for-a-webhook-event);
- asymmetric webhook signatures. See [Open questions](#open-questions);
- ordering guarantees.

## Architecture

```mermaid
flowchart LR
    subgraph Owners["Services that own the change"]
        US["User service<br/>create, update, credentials, delete"]
        IG["Identity governance service<br/>suspend, unsuspend, lock, unlock"]
        LATER["Agent, group, and role services<br/>later milestones"]
    end

    subgraph Bus["Event bus durable delivery, proposed in #5590"]
        MATCH["Match against cached<br/>durable subscriptions"]
        TABLES[("EVENT_STORE<br/>EVENT_DELIVERY<br/>runtime_persistent")]
        DISP["Dispatch<br/>first attempt after the write,<br/>poller on every node"]
    end

    subgraph WH["Webhook package"]
        SVC["Subscription service<br/>registers each subscription"]
        DLV["Webhook deliverer<br/>check, render, sign, POST, classify"]
    end

    SUBS[("WEBHOOK_SUBSCRIPTION<br/>with signing secrets")]
    CONN["HTTP endpoint connection"]
    RCV["Receiver"]

    US -->|"publish after commit,<br/>on the request's goroutine"| MATCH
    IG -->|"publish after commit"| MATCH
    LATER -.->|"publish after commit"| MATCH
    SVC --> SUBS
    SVC -->|"durable subscriptions"| MATCH
    MATCH -->|"one transaction,<br/>only on a match"| TABLES
    TABLES -->|"claim"| DISP
    DISP -->|"one row"| DLV
    DLV -.->|"outcome"| DISP
    DLV --> SUBS
    DLV --> CONN
    DLV -->|"POST application/json<br/>webhook-id, webhook-timestamp,<br/>webhook-signature"| RCV
```

| Component | Owner package | Responsibility |
|---|---|---|
| Event catalogue | `internal/webhook` | Event types, the subject type and fields each carries, its Shared Signals mapping, and the payload type published on the event bus |
| Emitters | The service that owns the subject: `internal/user` and `internal/identitygovernance` in milestone 1 | Publish a webhook payload after the change commits. They never render a body or know about subscriptions |
| Subscription service | `internal/webhook` | Create, read, update, and delete subscriptions in every store mode, with declarative resources, export, and import. Generates, encrypts, and rotates signing secrets. Registers each enabled subscription with the event bus as a durable subscription, with its event types and organization unit scope |
| Webhook deliverer | `internal/webhook` | Delivers one event to one subscription when the bus calls it: checks that the subscription still wants it, renders the JSON body, signs it, POSTs it, and classifies the response |
| Durable delivery | `internal/system/eventbus` | Stores each matched event once in `EVENT_STORE` and one `EVENT_DELIVERY` row per matching subscription, claims due rows, calls the deliverer, schedules retries, and keeps each row as delivery history. Proposed in #5590, not defined here |
| Management API and Console | `internal/webhook`, `frontend` | Subscriptions, secret rotation, delivery history, redelivery, and test events |

The feature uses these existing seams:

| Seam | Use |
|---|---|
| Event bus | Matches each published event against the webhook subscriptions, stores it, and calls the webhook deliverer until the delivery succeeds, fails, or is cancelled. See [Use of the event bus](#use-of-the-event-bus) |
| HTTP endpoint connection | Holds the receiver URL, the timeout, and any additional authentication header, with secrets encrypted at rest. A subscription references a connection by id, as the extension executor does, so the `https` rule and credential storage are not reimplemented |
| Model encryption (`cmodels`) | Encrypts signing secrets at rest, as it does connection credentials |
| Secret resolver | Resolves a signing secret given as a secret reference in a declarative subscription |
| Shared HTTP client | Issues the request with redirects refused and, while `server.allow_private_addresses` is false, the SSRF-safe dialer |
| Identity governance lock notifier | `NotifyLockFormed` already fires when an automatic lock forms. The governance service publishes the lock event from the same point |

Ownership boundary: the services that own a change decide that an event happened and what it says. The webhook package decides who receives it and in what form. The event bus decides when each delivery is attempted. No emitting service takes a dependency on subscriptions, HTTP, or signing.

## Detailed design

### Criteria for a webhook event

A webhook tells another system that something it holds or enforces has changed. The audit log answers a different question, what happened and who tried it, so most audit events are not webhook events. A change becomes a webhook event only if it meets every criterion below. The criteria apply to every subject type, and each milestone's catalogue entries are checked against them.

| # | Criterion | Excludes |
|---|---|---|
| C1 | **It reports a committed change to stored state.** The event is published after the write commits and describes what the write did | Attempts, failures, reads, and validation errors, such as `client.authenticate` or a failed `user.create`. A change that lapses by time with no write, such as a lock expiring |
| C2 | **The change is to identity data, not to configuration.** Identity data is the users, agents, and groups a deployment holds, and what they hold: attributes, credentials, access state such as suspensions and locks, group memberships, and role assignments. An application's access state is identity data too | Changes to how the deployment behaves: application settings, flows, connections, user types, design, notification templates, and server configuration, such as `flow.update`. On a gateway these arrive through a deploy. See open question 11 |
| C3 | **A system outside ThunderID can act on it.** A receiver that keeps a copy of the subject, provisions it elsewhere, or enforces its access would do something different because of the event | Internal bookkeeping, such as `session.participant.notify` and sharing policy changes |
| C4 | **It is a change, not per-request activity.** One event per change that an operator, a subject's own self-service, or a policy makes | Events that scale with sign-in traffic, such as `token.issue` and `session.create`. Every subscriber would receive the deployment's whole traffic. That activity belongs to the audit log and, for sessions and tokens, to Shared Signals (#7167) |
| C5 | **The owning service emits it on every path.** The service that owns the data emits it after commit, so the API, SCIM, flows, the Console, and imports produce the same event | An event only some paths can produce, such as one a flow executor would publish. It waits until the owning service can emit it |
| C6 | **It can be described without secrets and with the least personal data.** The subject is named by ID. A personal value is carried only when the event is about that value | A change whose meaning needs a credential, a hash, a token, or an operator note in the body |
| C7 | **Its meaning is fixed.** One sentence states when it is sent and one when it is not, and it follows the RISC or CAEP event with the same meaning where one exists | An event that means different things on different paths |

A change that meets the criteria joins the catalogue only when a milestone adds it, with its catalogue entry, fields, emitter, and acceptance criteria. Adding an event type never changes an existing one.

### The event catalogue

Event types are named `<subject>.<action>`, with an optional qualifier between them, such as `user.create`, `user.credential.update`, or `group.member.add`. They are the names the event bus already gives the same change. One change has one name in the audit log and in a webhook, so an operator can follow it from one to the other. The audit log records every attempt, whether it succeeded or failed, and a webhook is sent only for a change that committed. `user.activate` and `user.identifier.update` are not published on the event bus yet and follow the same naming pattern.

Each entry states when the event is sent, when it is not, and its Shared Signals equivalent. The entries below are milestone 1, the user events. [Milestones](#milestones) lists the events planned after it.

Each event's meaning is fixed against RISC and CAEP: a standard event is listed as its equivalent only where a receiver that understands the standard event could act on the ThunderID event without knowing it came from ThunderID. That column decides which events a Shared Signals stream can carry later. It has no effect on webhook delivery.

| Event type | Sent when | Not sent when | Shared Signals equivalent |
|---|---|---|---|
| `user.create` | A user is created by any path: registration flow, invite, management API, SCIM, or an administration flow | A user is activated from an invite. See `user.activate` | None |
| `user.activate` | A user created by invite completes the invite and sets their first credential | A user created with a credential, or a credential set later | None |
| `user.credential.update` | A password is set for a user, by any path: where the user had none, or replacing one | A credential other than a password changes. Other credential types are a future catalogue entry | CAEP `credential-change`, `change_type` `create` or `update` |
| `user.credential.invalidate` | A user's password is removed without a replacement | A credential other than a password is removed | CAEP `credential-change`, `change_type` `revoke` |
| `user.identifier.update` | A user's username, or an attribute of type `email` or `mobile` in the user type's schema, is set, changed, or removed | The value is unchanged, or only its verification state changes | RISC `identifier-changed`, for `email` and `mobile` only |
| `user.suspend` | A suspension of a user commits | The user was already suspended, or an automatic lock forms | RISC `account-disabled` |
| `user.unsuspend` | A suspension of a user is released | An automatic lock is released | RISC `account-enabled` |
| `user.lock` | An automatic lock forms on a user, or an unsuspend leaves the user on the account-wide lock | A lock lapses by time. Lapse is not observed | None |
| `user.unlock` | `Unlock` clears a user's locks, from an administration flow or a recovery flow | A lock lapses by time | None |
| `user.delete` | A user is deleted, by any path | The delete fails or deletes nothing | RISC `account-purged` |

Why the boundaries fall where they do:

- **Activation is not `account-enabled`.** `account-enabled` is the counterpart of `account-disabled` and tells a receiver to restore an account it had blocked. An invited user was never blocked. Activation has its own event, and it never sends a second `user.create`.
- **A lock is not a suspension.** A lock is automatic and usually temporary, and recovery releases it. A receiver that treats a lockout as `account-disabled` would block a user for something that clears itself. Suspension is the administrative hold, so suspension is what maps to `account-disabled`. Locks have no Shared Signals equivalent.
- **Username is an identifier for webhooks, but not for RISC.** A webhook receiver keeping a copy of the user wants one event for any identifier, so `user.identifier.update` covers all three and names the attribute. RISC defines `identifier-changed` for an email address or a phone number, so only those two attributes map to it.
- **Lapse is not an event.** A lock that expires by time changes nothing in storage, so there is no commit to emit from. `user.lock` carries the lock's end time so a receiver can work out when it lapses.

### Combined events

One change can produce more than one event. Each event has its own `eventId` and is its own delivery. Every event that one service call produces carries the same `transactionId`, so a receiver can tell they belong together. Events from separate service calls have separate `transactionId` values, even when one flow makes both calls.

| Change | Events, in the same `transactionId` |
|---|---|
| A user completes an invite and sets a password | `user.activate`, then `user.credential.update` (`changeType: create`) |
| A user is created with a password | `user.create`, then `user.credential.update` (`changeType: create`) |
| A suspended user is unsuspended | `user.unsuspend`, then `user.lock` (`scope: account`), because unsuspend lands a user on the account-wide lock |
| Email and username change in one update | `user.identifier.update` for each attribute |

The order in the table is the order of publication. Delivery does not preserve it. See [Ordering and duplicates](#ordering-and-duplicates).

A recovery flow that sets a new password and releases a lock makes two calls, `UpdateUserCredentials` and `Unlock`, so it produces `user.credential.update` and `user.unlock` with different `transactionId` values. A receiver relates them by `subjectId` and `timestamp`.

### The payload

A delivery body is a JSON object, sent with `Content-Type: application/json`. It follows the Standard Webhooks payload structure: `type`, `timestamp`, and `data`, plus `eventId` and `transactionId`.

```json
{
  "type": "user.credential.update",
  "timestamp": "2026-12-09T08:00:00.123456Z",
  "eventId": "0193a6f4-8c1e-7a20-9b31-4c5d6e7f8091",
  "transactionId": "0193a6f4-8c1d-7f00-8a11-2b3c4d5e6f70",
  "data": {
    "subjectType": "user",
    "subjectId": "0193a6f0-1111-7aaa-8bbb-ccccdddd0001",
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
| `eventId` | The event's ID: the event bus envelope ID of the event, a UUIDv7. Unique per event, and the same in every subscription's delivery of it |
| `transactionId` | A UUIDv7 the emitter generates once per service call. Shared by every event that one call produces |
| `data.subjectType` | The kind of subject: `user` in milestone 1, and `agent`, `group`, or `application` in later milestones. It is the first part of the event type |
| `data.subjectId` | The subject's ID. The subject is always named by ID, never by email address or username |
| `data.ouId` | The subject's organization unit. For a delete, the unit the subject was in when deleted. Absent for a subject that belongs to no unit |
| `data.initiatingEntity` | Who caused the change, see below |
| Other `data` fields | Per event, below |

Fields of each milestone 1 event, in addition to `subjectType`, `subjectId`, `ouId`, and `initiatingEntity`:

| Event type | Fields |
|---|---|
| `user.create` | `userType` |
| `user.activate` | None |
| `user.credential.update` | `credentialType: password`. `changeType`: `create` when the user had no password, `update` when one is replaced. The values are CAEP's |
| `user.credential.invalidate` | `credentialType: password` |
| `user.identifier.update` | `attribute`: the attribute's path in the user type's schema, such as `email` or `contact.workEmail`. `identifierType`: `email` or `mobile`, from the attribute's schema type, or `username`. `newValue`: the new value as stored, a string, or an array for an array attribute, or `null` when the attribute was removed. One event is sent per changed attribute |
| `user.suspend` | None. The operator note is free text and is not shared |
| `user.unsuspend` | None |
| `user.lock` | `scope`: `account`, or the authentication method the lock applies to. `until`: the lock's end time, or absent for a lock that does not expire by time |
| `user.unlock` | None |
| `user.delete` | None |

`initiatingEntity` takes the CAEP `initiating_entity` values:

| Value | When |
|---|---|
| `user` | The subject changed their own account: self-registration, self-service profile or credential update, a recovery flow, or completing an invite |
| `admin` | An operator or an administration flow made the change, through the API, SCIM, the Console, or an administrator-initiated flow |
| `policy` | ThunderID made the change by rule, such as an automatic lock after failed attempts |
| `system` | Anything else |

Every event carries these four fields, so a receiver can route any event by `subjectType` and `subjectId`, and tell a self-service delete from an administrator's delete with one field. No event carries a credential, a credential's hash, an invite token, the operator note, or the operator's identity.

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

Each emitter attaches one webhook payload to an event on the event bus after its transaction commits, never inside it. The bus already lets one event carry a payload for each of its categories. Where the emitter already publishes an event of the same name for audit, such as `user.create`, it attaches the webhook payload to that event, so the audit record and the webhook share the event's envelope ID. Where it does not, such as `user.activate`, it publishes a new event with the webhook payload. A change that produces several catalogue events publishes each as its own event on the bus, so each gets its own envelope ID, which becomes its `eventId`. The payload carries the event type, a `transactionId` the emitter generates once per service call and puts in every event that call publishes, the subject's type, ID, and organization unit, `initiatingEntity`, and the event's fields. A change whose transaction fails publishes nothing.

The milestone 1 emitters:

| Emitter | Method or point | Events |
|---|---|---|
| User service | `CreateUser`, `CreateUserByPath` | `user.create`, and `user.credential.update` when the user is created with a password |
| User service | `UpdateUser`, `UpdateUserAttributes`, `UpdateSelfUserAttributes` | `user.identifier.update`, by comparing the stored values before and after the write |
| User service | `UpdateUserCredentials`, `UpdateSelfUserCredential` | `user.credential.update` (`create` or `update`), and `user.activate` when the write completes an invite |
| User service | `RemoveUserCredential` | `user.credential.invalidate` |
| User service | `DeleteUser` | `user.delete` |
| Identity governance service | `Suspend` | `user.suspend`, only when the write placed a new hold. A repeat suspend that rewrote nothing publishes nothing |
| Identity governance service | `Unsuspend` | `user.unsuspend`, then `user.lock` when the user lands on the account-wide lock |
| Identity governance service | Lock formation, at the point that calls `NotifyLockFormed` | `user.lock` |
| Identity governance service | `Unlock` | `user.unlock`, only when a lock was in force |

Two points need care:

- **Knowing that a credential write completes an invite.** The user service cannot see flow state, and the credential setter does not see the invite token today: the invite executor validates it. Once the token matches, the invite executor records that the invite was verified in the flow's runtime data, which only executors write, never user input. The credential write takes an origin argument, and the credential setter passes `invite` when that record is present. The user service emits `user.activate` only for that origin. A caller cannot set the origin through the API.
- **SCIM and the management API share the service methods.** SCIM calls the same user service methods, so it needs no emission of its own and cannot drift from the other paths. Each later milestone places its emitters the same way, in the service methods every path calls.

The emitter learns `initiatingEntity` from the request context: the authenticated caller is the subject, an operator, or ThunderID itself. Registration and recovery flows often run with no authenticated caller, so the context must also say which flow is running. The flow engine puts the flow's type into the context it passes to executors, under a key only the engine sets, and executors pass that context to the services they call. The emitter reads it there, so a registration or recovery flow is `user` and an administrator-initiated flow is `admin`. With neither a caller nor a flow type, the event is `system`.

`Publish` writes the event on the request's goroutine before the operation returns. See [Use of the event bus](#use-of-the-event-bus). Publication is not allowed to fail the operation. If the publish call returns an error, the emitter logs it with the trace ID and the event type, increments a metric, and returns the operation's own result. The window this leaves is recorded in the threat model.

The emitted payload is the catalogue event, not a webhook body. It holds no subscription, rendering, or signing detail, so a Shared Signals transmitter can consume the same payload later. For `user.identifier.update` it also carries `previousValue`, because RISC `identifier-changed` names its subject by the old value. The webhook body does not include `previousValue`: a receiver finds the user by `subjectId`, and leaving it out keeps one more personal value from leaving ThunderID. The stored payload keeps it until retention removes the event.

### Matching

When an event with a webhook payload is published, the event bus matches it against the webhook subscriptions it holds in its cache, with no database read. A subscription matches when:

1. it is enabled and lists the event's type;
2. its organization unit scope contains the subject's organization unit. A subscription with no scope matches every subject. A subject that belongs to no unit matches only subscriptions with no scope.

If at least one subscription matches, the bus writes the event once to `EVENT_STORE` and one `EVENT_DELIVERY` row per matching subscription, in one transaction. If none matches, nothing is written, so an event that no subscription lists costs nothing beyond the match. An event that three subscriptions list is one `EVENT_STORE` row and three `EVENT_DELIVERY` rows, each with its own delivery ID.

The subscription service registers a subscription with the bus when it is created, enabled, or changed, and removes it when it is disabled or deleted. Each node refreshes its cache as #5590 describes, so a change takes effect on every node within the refresh interval. An event a node publishes before it sees the change is matched against the subscription as it was. The deliverer's check in [Delivery](#delivery) cancels a delivery the subscription no longer wants, and a subscription created moments after an event is not sent it.

The subject's organization unit comes from the payload's `ouId`. The event bus envelope carries no organization today. See open question 12.

### Delivery

The event bus attempts each `EVENT_DELIVERY` row as #5590 proposes. The node that published the event makes the first attempt right after the write, on its own dispatch goroutines, so a healthy receiver does not wait for a poll. A poller on every node claims rows whose retry is due and rows a stopped node left behind. A claim takes a fresh `CLAIM_TOKEN` and records `CLAIMED_AT` by the database clock, and another node may take over a claim older than the bus's claim timeout. That timeout is longer than `webhook.request_timeout`, so a request ends before its claim can be taken over. A node that stalls past its claim, for example in a long pause, can still send a request another node also sends. The receiver gets the same `webhook-id` twice and deduplicates it, as for any retry.

For each attempt the bus reads the row's `SUBSCRIBER_KIND`, `webhook` for every webhook row, and calls the deliverer registered under that kind. The webhook package registers its deliverer at startup. The goroutines that make attempts belong to no kind, and the kind comes from the row, so a row whose subscription was just deleted still reaches the webhook deliverer, which cancels it. The webhook deliverer:

1. Resolves the subscription and its HTTP endpoint connection. A subscription that has been disabled or deleted, or no longer lists the event's type, cancels the delivery with no request. This check catches what a cache refresh has not reached yet; the cancellations in this section are otherwise made when the subscription changes.
2. Renders the JSON body from the payload in `EVENT_STORE`. Rendering is deterministic, so every attempt of a delivery sends the same body.
3. Signs the body with the subscription's active secrets.
4. POSTs the body to the connection URL with the signing headers, `Content-Type: application/json`, and the connection's headers and authentication. The signing headers take precedence: a connection header named `webhook-id`, `webhook-timestamp`, or `webhook-signature`, in any case, is not sent. Redirects are refused. The timeout is the connection's timeout, capped at `webhook.request_timeout`.
5. Classifies the response, reading at most 4 KiB of the body, and returns the outcome to the bus with the status code and latency for the row's `DETAILS`. The response body is never stored.

| Response | Outcome |
|---|---|
| Any `2xx` | `delivered` |
| `410` | `failed`, and the subscription is disabled. See below |
| Any other status, including `3xx` and `4xx`, a timeout, or a connection error | Retry |

Every response other than `2xx` is a failed attempt, as Standard Webhooks defines it. A `4xx` is retried like any other failure, because a receiver often returns one for a transient cause: a deploy that briefly rejects requests, a misconfigured gateway, or a secret rotated on one side before the other.

The bus records the outcome on the row, guarded by the claim token, and the API reports it:

| Outcome | Row `STATUS` | API status |
|---|---|---|
| Delivered | `SUCCEEDED` | `delivered` |
| Retry | `PENDING`, with `NEXT_ATTEMPT_AT` set | `pending` |
| Failed | `FAILED` | `failed` |
| Cancelled | `CANCELLED` | `cancelled` |

Retries follow `webhook.retry_schedule`, a list of delays, which the webhook package gives the bus as the schedule for webhook subscriptions. The first attempt is immediate. Each delay in the list is the wait before the next retry, with random jitter of up to 10% of the delay added so that deliveries to a receiver that comes back do not all arrive at once. The default is the Standard Webhooks example schedule, which spans about three days: 5 seconds, 5 minutes, 30 minutes, 2 hours, 5 hours, 10 hours, 14 hours, 20 hours, and 24 hours. A `Retry-After` header on a `429` or `503` is returned to the bus as the earliest retry time and honored when it is later than the scheduled delay, capped at the last delay in the schedule. A delivery ends as `failed` when an attempt fails and the schedule has no delay left.

**A `410 Gone`** means the receiver has removed the endpoint and wants no more deliveries. The delivery ends as `failed`, the subscription is set to `disabled` with `disabledReason` `gone`, and its other pending deliveries end as `cancelled`. A request already in flight completes, and its outcome is discarded. An operator re-enables the subscription once the endpoint is back. A declarative subscription, or one a control plane deployed, cannot be changed by ThunderID, so for one the delivery ends as `failed`, a warning names the subscription, and later events are still delivered until the operator removes or fixes it in its source.

**Cancelling.** Disabling or deleting a subscription ends its pending deliveries as `cancelled`, in one statement through the bus. A request already in flight completes, and because the cancel clears its claim, its outcome is discarded. An update that changes the connection or the organization unit scope cancels every pending delivery of the subscription in the same way, because they were matched for the old scope and would otherwise go to the new endpoint. An update that removes event types cancels the pending deliveries of those types. An operator redelivers any that should still go, subject to the rule below.

**Redelivery.** A `failed` or `cancelled` row stays until retention removes it, so an operator can see it and redeliver it. Redelivery returns the row to `PENDING`, resets its attempts and due time, and keeps its delivery ID, so a receiver that did get an earlier attempt recognizes the duplicate by `webhook-id`. Redelivery is refused while the subscription is disabled, for a delivery the subscription would not match today, such as an event type it no longer lists or a subject outside its current organization unit scope, and for an event that retention would remove before the retry schedule ends. An operator re-enables the subscription first. A deleted subscription's deliveries cannot be redelivered.

**Retention.** Delivery rows, and the events they send, are removed by the event bus's retention, by age. The rows hold the delivery history, and the stored events hold new email addresses, mobile numbers, and usernames, so they are not kept longer than an operator needs to troubleshoot. The span of `webhook.retry_schedule` must be shorter than the bus's retention, or a delivery still being retried would be removed.

On shutdown, the bus stops claiming, waits up to the request timeout for attempts in flight, and then exits. A row it did not finish keeps its claim, and another node takes it over once the claim times out.

### Ordering and duplicates

Delivery is at least once and unordered. A retried event can arrive after a later event for the same user, and an event can arrive more than once.

Receivers are told to:

- deduplicate on `webhook-id`, which is stable across attempts and redeliveries of one delivery. A receiver behind more than one subscription gets one delivery of an event per subscription, each with its own `webhook-id`, and deduplicates across them on `eventId`;
- order by `timestamp` in the body, not by arrival or by `webhook-timestamp`;
- treat an event as a signal to re-read the subject from ThunderID when the current state matters, rather than applying events as a log. A delete is the exception, because there is nothing left to read.

The receiver documentation states these rules.

### Test events

An operator can send a test event to a subscription. ThunderID builds a body with the type `webhook.test` and `data` holding only the subscription ID, signs it as any delivery, and sends it immediately through the same path, without retries. The API returns the outcome: delivered, or the status code returned. A test event is not stored as a delivery record, and `webhook.test` is not in the catalogue, so no subscription lists it.

### Data model

ThunderID has four logical databases: `config` for configuration, `entity` for identity data, `runtime_transient` for short-lived state that can be flushed, and `runtime_persistent` for operational state that must survive a restart. Webhooks use two of them:

| Table | Database | Why |
|---|---|---|
| `WEBHOOK_SUBSCRIPTION` | `config` | A subscription is configuration, so it follows the management resource conventions: store modes, declarative resources, export and import, and deployment from a control plane |
| `EVENT_STORE`, `EVENT_DELIVERY` | `runtime_persistent` | The event bus's tables, shared by every durable subscriber and [proposed in #5590](https://github.com/thunder-id/thunderid/discussions/5590#discussioncomment-20588497), not defined here. Deliveries are operational state that must outlive a restart, for days of retries and for the delivery history. Webhooks add no delivery table of their own |

Neither bus table goes in `runtime_transient`: it can be Redis or be flushed, and either would lose events.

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

**What webhooks keep in the bus's tables.** The bus's columns are defined in #5590. Webhooks use them as follows.

| Webhook value | Where it is kept |
|---|---|
| `eventId` | `EVENT_STORE.ID`, the event bus envelope ID |
| Event type | `EVENT_STORE.NAME` |
| The catalogue payload the body is rendered from, including `subjectType`, `subjectId`, and `ouId` | `EVENT_STORE.PAYLOAD` |
| `webhook-id`, the delivery ID | `EVENT_DELIVERY.ID` |
| Subscriber kind | `EVENT_DELIVERY.SUBSCRIBER_KIND`, always `webhook` |
| Subscription | `EVENT_DELIVERY.SUBSCRIPTION_ID`, the `WEBHOOK_SUBSCRIPTION` ID |
| Status, attempts, next attempt time | `EVENT_DELIVERY.STATUS`, `ATTEMPTS`, `NEXT_ATTEMPT_AT` |
| Last status code and latency | `EVENT_DELIVERY.DETAILS`, JSON with `statusCode` and `latencyMs`. Never the response body |
| Last error | `EVENT_DELIVERY.LAST_ERROR`, a ThunderID error kind such as `timeout` |

The delivery list filters by `eventType` through `EVENT_STORE.NAME`. Filtering by `subjectType` and `subjectId`, and the redelivery scope check, read the subject from the payload, so the bus needs subject columns on `EVENT_STORE`, or an index on the payload, for the filters to stay fast. See open question 12.

### API

All routes need the webhook management permission, a new `webhook` resource under the existing system permission tree with view and manage actions. An operator may read, create, change, or delete a subscription only if their access covers every subject it can match: for each subject type its event types name, reading that type in the scope unit and every unit below it, or, for a subscription with no scope, in every unit of the deployment. The check uses the same organization unit rules as reading those subjects. An operator limited to one unit therefore cannot create an unscoped subscription, or one scoped to a parent of their unit, and the subscription list leaves out the subscriptions they could not read. The same check applies to every route under a subscription.

| Method and path | Purpose |
|---|---|
| `POST /webhook-subscriptions` | Create a subscription. The response carries the signing secret, once |
| `GET /webhook-subscriptions` | List subscriptions |
| `GET /webhook-subscriptions/{id}` | Read a subscription. Never carries a secret |
| `PUT /webhook-subscriptions/{id}` | Replace a subscription. Does not change the secret |
| `DELETE /webhook-subscriptions/{id}` | Delete a subscription. Its pending deliveries end as `cancelled` |
| `POST /webhook-subscriptions/{id}/rotate-secret` | Issue a new secret, returned once, and start the overlap |
| `POST /webhook-subscriptions/{id}/test` | Send a test event and return the outcome |
| `GET /webhook-subscriptions/{id}/deliveries` | List deliveries, newest first, filtered by `status`, `eventType`, `subjectType`, and `subjectId` |
| `POST /webhook-subscriptions/{id}/deliveries/{deliveryId}/redeliver` | Return a `failed` or `cancelled` delivery to `pending` |
| `GET /webhook-event-types` | List the catalogue: each event's type, subject type, description, and Shared Signals equivalent |

Create request:

```json
{
  "name": "CRM sync",
  "description": "Keeps the CRM contact record in step with the user.",
  "connectionId": "0193a6e0-2222-7bbb-8ccc-ddddeeee0002",
  "eventTypes": ["user.create", "user.identifier.update", "user.delete"],
  "ouId": null,
  "status": "enabled"
}
```

Create response: the subscription, with its `id`, and `secret` carrying the `whsec_` value. The rotate response carries the new `secret` and `previousSecretExpiresAt`.

Validation:

- `connectionId` names an existing HTTP endpoint connection. Deleting a connection that a subscription references is refused through the existing resource dependency registry.
- `eventTypes` is non-empty and every entry is in the catalogue.
- `ouId`, when set, names an existing organization unit, and the caller's access covers it and every unit below it. When it is not set, the caller's access covers the whole deployment.
- The connection sets no header named `webhook-id`, `webhook-timestamp`, or `webhook-signature`, in any case.
- `rotate-secret` is refused for a declarative subscription and during an overlap. On a control plane it is not served. See [Control plane and data plane](#control-plane-and-data-plane).

A delivery in the list carries its ID, event type, subject type, subject ID, status, attempts, next attempt time, last status code, last error, and timestamps. It does not carry the body, which holds personal data. An operator correlates through the subject ID.

### UI

The Console adds a Webhooks page with:

- the subscription list;
- a create and edit form: name, description, a connection picker filtered to HTTP endpoint connections, an event type checklist from the catalogue, grouped by subject type, an organization unit picker, and an enabled toggle;
- a dialog that shows the signing secret once after create and after rotation, with a copy action and a statement that it will not be shown again;
- Rotate secret and Send test event actions;
- a Deliveries tab with filters and a Redeliver action on failed rows.

Mockups are to be added under `assets/` before this specification is accepted.

### Configuration

All keys are deployment-level.

| Key | Default | Validation |
|---|---|---|
| `webhook.enabled` | `true` | When `false`, emitters still publish, but no webhook subscription is registered with the bus, so nothing is written for webhooks. Pending deliveries are not attempted until it is `true` again. Events published while it is `false` are never delivered |
| `webhook.request_timeout` | `15s` | 1s to 30s. Caps the connection's own timeout. Standard Webhooks recommends 15s to 30s |
| `webhook.retry_schedule` | `5s, 5m, 30m, 2h, 5h, 10h, 14h, 20h, 24h` | 1 to 20 delays, each 1s to 24h. Its length plus one is the number of attempts. Its span must be shorter than the event bus's retention |
| `webhook.secret_rotation_overlap` | `24h` | 1h to 30d |

The poll interval, the claim timeout, the concurrency per subscription, and retention are the event bus's settings, proposed in #5590. The claim timeout must be longer than `webhook.request_timeout`. The server refuses to start when either rule is broken.

### Use of the event bus

Webhooks are the first durable subscriber of the event bus. They rely on the durable delivery [proposed for the eventing framework in #5590](https://github.com/thunder-id/thunderid/discussions/5590#discussioncomment-20588497), which would replace the `at_least_once` design in the [eventing framework specification (#5736)](https://github.com/thunder-id/thunderid/pull/5736). Milestone 1 builds it in the bus, not in the webhook package. Webhooks need from it:

- durable subscriptions added and removed at run time, matched from a cache on every node by event type and organization unit scope;
- `EVENT_STORE` and `EVENT_DELIVERY` in `runtime_persistent`, written in one transaction when an event matches and not at all otherwise;
- a first attempt right after the write, and a poller on every node for retries and for rows a stopped node left behind, with claims that follow the existing `GATEWAY_APPLY_LEASE` table: a token per claim and a claim time by the database clock;
- a deliverer interface whose outcome is delivered, retry at a given time, failed, or cancelled, with `DETAILS` kept on the row, and deliverers registered by subscriber kind at startup, chosen for each attempt from the row's `SUBSCRIBER_KIND`;
- delivery rows kept as history for subscriptions that ask for it, and retention by age;
- cancelling a subscription's pending rows, and redelivering a finished row.

**Why the bus and not the webhook package.** Durable delivery built inside the webhook package would serve webhooks only. The next subscriber that needs it, such as the audit store in [#5601](https://github.com/thunder-id/thunderid/discussions/5601), a SIEM forwarder, or token revocation to gateways in [#6988](https://github.com/thunder-id/thunderid/discussions/6988), would build its own tables, its own claim and retry loop, and its own handling of duplicates. In the bus, each new durable subscriber adds rows, not tables or workers.

**One mechanism, one level of retry.** Each webhook subscription is a durable subscription in the bus, so its `EVENT_DELIVERY` row is the delivery: the bus's retries are the webhook retries, and the row is the delivery history. There is no hand-over from the bus to a webhook table, and no second retry loop. The event is stored once, however many subscriptions it reaches.

**Load.** For an event that n subscriptions match, publishing writes one `EVENT_STORE` row and n `EVENT_DELIVERY` rows in one transaction. Each attempt adds a claim and an update of the row's outcome. An event that no subscription lists writes nothing. Webhook volume follows the rate of identity changes, not sign-in traffic, because the [criteria](#criteria-for-a-webhook-event) keep per-request activity out of the catalogue (C4). At 100 user changes a second, each matched by one subscription whose endpoint succeeds first time, that is about 400 small statements a second to `runtime_persistent`. Delivery rows are kept as history, so the poller reads a partial index of pending rows only and stays fast however much history the table holds. `runtime_persistent` is already a separate datasource, so a deployment with heavy delivery load can keep it on its own database instance, away from the databases that serve sign-in.

**Writing on the request's goroutine.** The change is committed in the `entity` database and the event is written to `runtime_persistent`, so one transaction cannot cover both. Both happen on the request's own goroutine, one after the other, before the request returns. Delivery, including the first attempt, never runs on the request's goroutine, or every request, and every shutdown, would wait on a receiver. The write adds one insert transaction to a request whose event matches a subscription, and nothing to one whose event matches none.

**Where durability starts.** An event is durable once its rows are written, right after the change commits. A graceful shutdown waits for running requests, so it loses no event. An event is lost only in these cases:

| Case | Lost? | How it is seen |
|---|---|---|
| A graceful shutdown | No | The shutdown waits for running requests, and each writes its event before returning |
| A stop after the rows are written | No | The rows stay `PENDING` and are delivered after the restart |
| An abrupt stop, such as `kill -9`, an out-of-memory kill, or a node failure, between the change's commit and the rows' write | Yes | Not observable. Recorded in the threat model. The window is the time of one insert |
| The shutdown's grace period ends while a request is still writing its event | Yes | The request is cut off. The grace period must be long enough for the write |
| `Publish` cannot write the rows, for example while `runtime_persistent` is unavailable | Yes | The emitter logs it with the trace ID and event type and counts it in a metric. The operation still succeeds |
| A publisher outside an HTTP request is stopped mid-write | Yes, unless the shutdown waits for it | `server.Shutdown` waits only for HTTP handlers, so the shutdown must also wait for any other publisher |

Closing the window for abrupt stops would need a transactional outbox in each database that holds changed data. That is the window the eventing framework accepts for every durable subscriber.

**Restarts.** The server stops in this order:

1. The HTTP server stops accepting requests and finishes the ones in flight, so their changes commit and their events are written.
2. The event bus stops dispatching. It finishes the attempts in flight, up to the request timeout, and claims no more.

After a stop, abrupt or graceful:

| Where the delivery is when the node stops | Outcome |
|---|---|
| The change has not committed | Nothing happened, so there is no event |
| The change committed, and its rows are not written yet | Lost |
| The rows are written, and no attempt has finished | Attempted after the restart, or by another node once the claim times out |
| The request was sent, and its outcome is not recorded yet | Sent again with the same `webhook-id`, which the receiver deduplicates |
| The outcome is recorded | Retried on schedule, or finished |

**The event bus and the audit payload.** Each emitter attaches the webhook payload to the event it already publishes for audit. The two payloads are separate categories, so each subscriber receives only its own, and audit data never reaches a webhook. `EVENT_STORE` holds only the payload of the category its durable subscriptions belong to.

**A later change to emission.** If emitters move to publishing one event of facts per change, with each subscriber registering a projection (Discussion #5590), emitters stop attaching a webhook payload and the webhook package registers a projection that keeps only committed changes and copies only the fields in [The payload](#the-payload). The catalogue, the payload, the API, and delivery do not change.

### Control plane and data plane

Webhooks follow the split in the [control plane and data plane separation specification](../control-plane-data-plane-separation/spec.md): a subscription is configuration, its signing secret is an environment value, and events and deliveries are runtime state.

| Part | Data plane alone | Data plane a control plane manages | Control plane |
|---|---|---|---|
| Emission, delivery, and the bus's delivery tables | Yes | Yes | Not linked |
| Subscription create, update, delete | API, Console, declarative | Refused for a subscription the control plane deployed. A subscription the data plane created itself stays editable | API and `console-cp`. Deployed to gateways like any other resource |
| Signing secret value | Generated and held by the data plane | Held by the data plane, in its secret store | Never stored. Sent to the first gateway by value capture |
| `rotate-secret` | Yes, except for a declarative subscription | Yes, including for deployed subscriptions, except for one declared on the data plane itself | Not served |
| Deliveries, redelivery, test events | Yes | Yes, for every subscription, including deployed ones | Not served |
| `GET /webhook-event-types` | Yes | Yes | Yes, so `console-cp` can offer the catalogue |

**Events are emitted where the change commits on a data plane.** The control plane links the subscription service, but it registers no subscription with the event bus and does not link the deliverer, so it emits no catalogue event and delivers nothing. A user written on the control plane reaches a gateway through its import API, which calls the same user service methods as every other path, so the gateway emits `user.create`, `user.credential.update`, or `user.delete` when the deploy writes the change, with `initiatingEntity` `admin`. An apply sends only the difference, so a resource it does not change emits nothing. A revert that removes a deployed user emits `user.delete`.

**A deployed subscription refers to its environment by reference.** A subscription is an organization-level resource, like a connection. Its export carries its event types, organization unit scope, status, and connection by ID, and its signing secret as `sec:WEBHOOK_SUBSCRIPTION__<ID>__SECRET`. The connection is deployed with it, and its URL and credentials are references of the connection's own. The gateway resolves the secret reference from its own secret store at import, as for any other resource. Before an apply sends anything, the control plane checks that the gateway holds every value the sent resources refer to, and refuses the whole apply (`GTW-1017`), naming the missing secret, when it does not.

**The control plane generates the first secret and does not keep it.**

- Create on the control plane generates a secret, returns it once, as on a data plane, and stores only the reference.
- Value capture sends the value to the first gateway of the pipeline under the reference's name. Subscription create joins the writes value capture covers.
- The capture of a subscription secret writes only when the gateway holds no value under that name. Value capture retries a failed write, so without this rule a delayed retry could replace a secret an operator or a rotation set on the gateway in the meantime. A gateway that already holds a value keeps it, and the control plane reports the capture as skipped.
- Every other gateway needs a value before the subscription is deployed to it. The operator sets one through that gateway's `/secrets`, either the same value or a different one, and configures the receiver to match.

**Rotation happens on each gateway.** A secret is an environment value, so each gateway rotates its own. `rotate-secret` on a gateway generates a new secret, writes it to the gateway's secret store under the subscription's reference, and keeps the previous one for the overlap, as on a data plane alone. Writing it to the secret store is what keeps a later deploy, which resolves the reference again, from bringing the old value back. The control plane serves no rotation: it holds neither value, so it could not keep the previous one for the overlap. A value an operator writes to a gateway's `/secrets` directly takes effect when the subscription is next deployed, as for any referenced value, and with no overlap.

**A deploy preserves the gateway's runtime state.** A managed import that rewrites a subscription keeps its previous secret and the end of its overlap, and leaves its deliveries alone. Removing a subscription from a gateway cancels its pending deliveries, as a delete does.

**A deployed subscription is never disabled by ThunderID.** It is read only on the gateway, so a `410` is handled as for a declarative subscription: the delivery fails, a warning names the subscription, and the operator disables it on the control plane and deploys.

**Delivery settings are per data plane.** The `webhook.*` delivery keys in [Configuration](#configuration) are read by data planes only. A control plane ignores them.

The Console splits the same way: `console-cp` authors subscriptions, shows the secret once after create, and has no Deliveries tab. On a managed data plane, the Admin Console shows each deployed subscription read only, with Rotate secret, Send test event, and the Deliveries tab.

## Milestones

The webhook platform ships once, in milestone 1: the event bus's durable delivery proposed in #5590, subscriptions, signing, the deliverer, the API, the Console, and the control plane and data plane split. The bus's durable delivery is built first, because webhook delivery depends on it. Each later milestone only adds catalogue entries, with their emitters and acceptance criteria, and does not change the platform, the payload's common fields, or an existing event.

| Milestone | Subject | Events | Notes |
|---|---|---|---|
| 1 | Users | The [event catalogue](#the-event-catalogue) above | Requirements R1 to R11 |
| 2 | Agents | `agent.create`, `agent.credential.update`, `agent.suspend`, `agent.unsuspend`, `agent.lock`, `agent.unlock`, `agent.delete` | The agent and identity governance services already publish these names on the event bus |
| 3 | Groups and role assignments | `group.create`, `group.delete`, `group.member.add`, `group.member.remove`, `role.assignment.add`, `role.assignment.remove` | A membership event names the group as the subject and the member in `data` |
| 4 | Application access state | `application.suspend`, `application.unsuspend`, `application.lock`, `application.unlock` | Only access state. Application settings are configuration (C2) |

Each later milestone adds its entries to this specification, in the same form as milestone 1, before it is implemented. The events in milestones 2 to 4 are candidates checked against the criteria, and their entries may still change.

Considered and left out:

| Event | Criterion it fails |
|---|---|
| `token.issue`, `session.create`, `client.authenticate` | C4, per-request activity. `client.authenticate` also fails C1 when the attempt fails |
| `flow.*`, `connection.*`, `application.create`, `application.update`, `user_type.*`, `theme.*`, `server_config.update` | C2, configuration |
| `configuration.export` | C1, no change |
| `*.sharing_policy.*`, `session.participant.notify` | C3, internal bookkeeping |

## Open questions

1. **Compromised accounts.** Marking an account as compromised is a requested trigger, but ThunderID has no compromised state today. Once it does, it may map to RISC `credential-compromise`, or to `account-disabled` with `reason: hijacking` if it also suspends the account. Deferred until that state exists.
2. **Users captured during migration.** Capturing a user from a previous platform at first sign-in is a requested trigger. ThunderID has no such capture today. When it does, decide whether it sends `user.create` or a separate event.
3. **Asymmetric signatures.** Standard Webhooks also defines `v2a` signatures: Ed25519 over the SHA-256 of the signed content, which also includes an endpoint ID. A receiver verifies them with a public key instead of a shared secret. The earlier `v1a` scheme is deprecated in favour of `v2a`. Decide whether a subscription may choose `v2a`.
4. **ThunderID events on Shared Signals streams.** Decide in #7167 whether a stream may opt in to webhook-only events under a ThunderID event URI, for receivers that ask for them.
5. **Other credential types.** CAEP `credential-change` covers passkeys (`fido2-platform`, `fido2-roaming`) and others. Decide which credential types join the catalogue next.
6. **Test events from the control plane.** An operator who authors a subscription on the control plane cannot send a test event from there, because the control plane delivers nothing. Decide whether the control plane asks a chosen gateway to send one.
7. **Seeding secrets on later gateways.** Every gateway after the first needs the operator to set the secret by hand before the subscription deploys. Decide whether a gateway may generate it on first import instead, and how the operator then reads it once.
8. **Earlier attempts in the delivery history.** A delivery row keeps the latest attempt in full and only the count of earlier ones, so the Console cannot show the status code of each earlier attempt. Decide whether it needs to, which would add a bounded attempt log to the row.
9. **Session termination.** A session ended by an operator or a policy is a change another system can act on, and maps to CAEP `session-revoked`, but a sign-out is per-request activity (C4). Decide whether only terminations not made by the session's own subject become an event, or whether sessions stay with Shared Signals.
10. **Profile attribute changes.** A change to an attribute other than an identifier, such as a name, meets the criteria, and a CRM receiver wants it. The catalogue carries identifier changes only, to keep personal data out of stored deliveries (C6). Decide whether a `user.update` event carries the names of the changed attributes, their values, or neither.
11. **Configuration changes.** Configuration changes fail C2, because on a gateway they arrive through a deploy and are already recorded by it. Decide whether a deploy-level event, such as `gateway.apply`, is offered for receivers that follow configuration.
12. **The eventing framework proposal.** Milestone 1 depends on the durable delivery [proposed in #5590](https://github.com/thunder-id/thunderid/discussions/5590#discussioncomment-20588497), which would replace the `at_least_once` design in the [eventing framework specification (#5736)](https://github.com/thunder-id/thunderid/pull/5736) and is still in discussion. Agree it with the eventing framework's author before the deliverer is built, including what webhooks need beyond the proposal: a `SUBSCRIBER_KIND` column on `EVENT_DELIVERY` and deliverers registered by kind, so each subscriber keeps its subscriptions in its own table; a `CANCELLED` status and a call that cancels a subscription's pending rows; redelivery of a finished row; subject columns on `EVENT_STORE`, or an index on the payload, for the delivery filters; and the subject's organization unit for matching, since the envelope carries none today.
13. **Who runs retention.** Today `runtime_persistent` is cleaned by a batched-delete procedure, `postgres-cleanup.sql`, run outside the server by `pg_cron` or a Kubernetes CronJob. Retention of `EVENT_STORE` and `EVENT_DELIVERY` drops day partitions on PostgreSQL, and future partitions must exist before rows arrive, or inserts fail. Decide whether the server creates and drops partitions itself, or an external job does, and how SQLite's batched deletes are run.

## Requirements

### R1. Lifecycle events reach subscribed endpoints

**Requirement:** An organization subscribes an HTTPS endpoint to catalogue events and receives each matching event after the change commits.

**Acceptance criteria:**

- **AC1.1:** Given an enabled subscription to `user.create`, when a user is created through the management API, then the endpoint receives a `user.create` body with `subjectType` `user` and the user's ID in `data.subjectId`.
- **AC1.2:** Given the same subscription, when a user is created through a registration flow, SCIM, or an invite, then the endpoint receives the same event with `initiatingEntity` `user` for registration and `admin` for the others.
- **AC1.3:** Given a subscription that does not list `user.create`, when a user is created, then that endpoint receives nothing.
- **AC1.4:** Given a subscription scoped to an organization unit, when a user outside that unit changes, then that endpoint receives nothing.
- **AC1.5:** Given a change whose transaction fails, when the operation returns an error, then no event is delivered for it.

### R2. Catalogue events carry the meanings in the catalogue

**Requirement:** Each catalogue event is sent when, and only when, [The event catalogue](#the-event-catalogue) says, with the fields in [The payload](#the-payload).

**Acceptance criteria:**

- **AC2.1:** Given a subscription to `user.credential.update`, when a user resets their password through a recovery flow, then the body carries `credentialType` `password`, `changeType` `update`, and `initiatingEntity` `user`.
- **AC2.2:** Given a subscription to `user.identifier.update`, when an operator changes a user's email address, then the body carries `attribute` `email`, `identifierType` `email`, the new address in `newValue`, no `previousValue`, and `initiatingEntity` `admin`.
- **AC2.3:** Given the same subscription, when a user's username changes, then the body carries `attribute` `username` and `identifierType` `username`.
- **AC2.4:** Given a subscription to `user.suspend`, when a user is suspended, then the body carries no operator note.
- **AC2.5:** Given a subscription to `user.suspend` and `user.lock`, when a user is locked by failed sign-ins, then the endpoint receives `user.lock` with `initiatingEntity` `policy`, and not `user.suspend`.
- **AC2.6:** Given a subscription to `user.delete`, when a user is deleted by the user or by an operator, then the body carries the matching `initiatingEntity` and the user's last organization unit.
- **AC2.7:** Given any catalogue event, when its body is inspected, then it carries no credential, credential hash, invite token, operator note, or operator identity.
- **AC2.8:** Given a subscription to `user.credential.invalidate`, when an operator removes a user's password, then the body carries `credentialType` `password` and no `changeType`, and no `user.credential.update` is sent.
- **AC2.9:** Given a user type with two attributes of type `email`, `email` and `contact.workEmail`, when only `contact.workEmail` changes, then one event is sent, with `attribute` `contact.workEmail`, and when it is removed, `newValue` is `null`.

### R3. One change can produce several events without duplicating `user.create`

**Requirement:** A change produces the events in [Combined events](#combined-events), sharing one `transactionId`.

**Acceptance criteria:**

- **AC3.1:** Given an invited user, when the user completes the invite and sets a password, then the endpoint receives `user.activate` and `user.credential.update` with `changeType` `create`, both with the same `transactionId`, and no `user.create`.
- **AC3.2:** Given a suspended user, when an operator unsuspends the user, then the endpoint receives `user.unsuspend` and `user.lock` with `scope` `account`, with the same `transactionId`.
- **AC3.3:** Given a suspended user, when an operator suspends the user again, then no event is sent.
- **AC3.4:** Given one subscription to both `user.activate` and `user.credential.update`, when an invited user completes the invite and sets a password, then the subscription receives both events, each with its own `eventId` and `webhook-id` and the same `transactionId`.
- **AC3.5:** Given a recovery flow that sets a new password and releases a lock, when it completes, then `user.credential.update` and `user.unlock` are delivered with different `transactionId` values.

### R4. Deliveries are signed per Standard Webhooks

**Requirement:** Every delivery carries Standard Webhooks headers and a signature made with the subscription's secret.

**Acceptance criteria:**

- **AC4.1:** Given a delivery, when the receiver verifies it with a Standard Webhooks library and the subscription's secret, then verification succeeds.
- **AC4.2:** Given a delivery whose body was changed in transit, when the receiver verifies it, then verification fails.
- **AC4.3:** Given a new subscription, when it is created, then the response carries the secret, and no later read of the subscription carries it.
- **AC4.4:** Given a rotation in progress, when a delivery is sent, then it carries two signatures, and a receiver holding either the new or the previous secret verifies it.
- **AC4.5:** Given a rotation whose overlap has ended, when a delivery is sent, then it carries one signature, made with the new secret.
- **AC4.6:** Given a delivery that is retried, when each attempt is sent, then every attempt carries the same `webhook-id` and body, and its own `webhook-timestamp`.
- **AC4.7:** Given a connection that sets a header named `Webhook-Signature`, when a subscription is created with it, then the request is refused, and when the header is added to the connection later, then deliveries carry only the generated `webhook-signature`.

### R5. Delivery is durable and at least once

**Requirement:** While `webhook.enabled` is `true`, an event the bus has recorded reaches every matching subscription at least once, or ends in a visible `failed` or `cancelled` state. An event the bus could not record is logged and counted.

**Acceptance criteria:**

- **AC5.1:** Given an endpoint that returns `503` twice and then `200`, when an event is delivered, then it is delivered on the third attempt.
- **AC5.2:** Given an endpoint that returns `400` and then `200`, when an event is delivered, then it is delivered on the second attempt.
- **AC5.3:** Given an endpoint that never succeeds, when every delay in `webhook.retry_schedule` has been used, then the delivery ends as `failed` with the last status recorded.
- **AC5.4:** Given a pending delivery, when every replica restarts, then the delivery is attempted after the restart.
- **AC5.5:** Given a replica that crashes while a delivery is claimed, when the claim times out, then another replica attempts the delivery.
- **AC5.6:** Given an endpoint that has received an attempt, when the replica stops before the outcome is recorded, then the event is sent again with the same `webhook-id`.
- **AC5.7:** Given an endpoint that responds with a redirect, when an event is delivered, then the redirect is not followed and the attempt is retried.
- **AC5.8:** Given a subscription with pending deliveries, when its endpoint returns `410`, then that delivery ends as `failed`, the subscription is `disabled` with `disabledReason` `gone`, its other pending deliveries that are not already in flight end as `cancelled` with no request sent, and no new deliveries are written for it.
- **AC5.9:** Given a declarative subscription, or one a control plane deployed, when its endpoint returns `410`, then the delivery ends as `failed`, a warning names the subscription, and the subscription stays enabled.
- **AC5.10:** Given two subscriptions to `user.create` with the same endpoint, when a user is created, then the endpoint receives two deliveries with different `webhook-id` values and the same `eventId`.
- **AC5.11:** Given `runtime_persistent` is unavailable, when a user is created, then the create succeeds, and the failure to write the event is logged with the trace ID and counted in a metric.
- **AC5.12:** Given `webhook.enabled` is `false`, when a user is created, then the operation succeeds, no delivery is written, and the event is not delivered after `webhook.enabled` is set to `true`.
- **AC5.13:** Given a user is created and its event's rows are written, when every replica stops abruptly before the first attempt finishes, then the event is delivered after the restart.
- **AC5.14:** Given a `user.create` with a subscription to it, when the audit record and the webhook body are compared, then they carry the same event ID.
- **AC5.15:** Given two subscriptions to `user.create`, when a user is created, then `EVENT_STORE` holds the event once, `EVENT_DELIVERY` holds one row for each subscription, and no webhook table is written.
- **AC5.16:** Given a delivered event, when its subscription's deliveries are listed, then the delivery shows `delivered` with its attempt count and last status code, and it is kept until retention removes it.
- **AC5.17:** Given a request that creates a user is in flight, when the server shuts down gracefully, then the request completes, the event's rows are written before the server stops, and the event is delivered after the restart.
- **AC5.18:** Given two subscriptions to `user.create`, one whose endpoint succeeds and one whose endpoint fails, when a user is created, then the first endpoint receives the event once, and only the second delivery is retried.
- **AC5.19:** Given no enabled subscription lists `user.lock`, when a user is locked, then nothing is written to `EVENT_STORE` or `EVENT_DELIVERY`. Given a subscription to `user.lock` is then created, when a user is locked after every node has refreshed its subscriptions, then the event is written and delivered.
- **AC5.20:** Given a subscription whose endpoint is healthy, when a user is created, then the first attempt is made right after the event is written, without waiting for the poller, and not on the request's goroutine.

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
- **AC7.4:** Given a failed delivery of an enabled subscription that still matches it, when an operator redelivers it, then it returns to `pending`, keeps its `webhook-id`, and is attempted again. Given a disabled subscription, or a delivery outside its current event types or scope, the redelivery is refused.
- **AC7.5:** Given a subscription declared as a declarative resource with a secret reference, when the server starts, then the subscription is active, signs with the referenced secret, and cannot be changed or rotated through the API.
- **AC7.6:** Given a subscription with pending deliveries, when it is deleted, then those deliveries end as `cancelled` with no request sent.
- **AC7.7:** Given a delivery list response, when it is inspected, then it carries no delivery body.
- **AC7.8:** Given an operator whose access covers only unit A, when they create a subscription with no scope, or one scoped to A's parent, then the request is refused, and a subscription scoped to A is created.
- **AC7.9:** Given a subscription with pending deliveries, when an operator changes its connection or its scope, then those deliveries end as `cancelled` with no request sent, and a redelivery of one whose user is outside the new scope is refused.

### R8. Deliveries are not kept longer than configured

**Requirement:** Delivery rows, and the events they send, are removed by the event bus's retention, which is longer than the retry schedule.

**Acceptance criteria:**

- **AC8.1:** Given a delivered delivery older than the bus's retention, when retention runs, then the delivery and its event are removed.
- **AC8.2:** Given a `webhook.retry_schedule` whose span is not shorter than the bus's retention, when the server starts, then it refuses the configuration.
- **AC8.3:** Given a failed delivery whose event retention would remove before the retry schedule ends, when an operator redelivers it, then the redelivery is refused.

### R9. The catalogue records each event's Shared Signals equivalent

**Requirement:** The catalogue states, for each event type, its RISC or CAEP equivalent or that it has none, so Shared Signals can deliver the same events later.

**Acceptance criteria:**

- **AC9.1:** Given the event type list endpoint, when it is read, then `user.credential.update`, `user.credential.invalidate`, `user.identifier.update`, `user.suspend`, `user.unsuspend`, and `user.delete` name their equivalents, and `user.create`, `user.activate`, `user.lock`, and `user.unlock` name none.
- **AC9.2:** Given an event with a Shared Signals equivalent, when its `data` is compared with the equivalent's members, then every enumerated value, such as `changeType` and `initiatingEntity`, is one the standard defines.

### R10. Webhooks follow the control plane and data plane split

**Requirement:** Subscriptions are authored on a control plane and deployed to gateways, secret values stay on the gateways, and events and deliveries happen only on data planes.

**Acceptance criteria:**

- **AC10.1:** Given a control plane, when its routes are listed, then subscription management and `GET /webhook-event-types` are served, and delivery, redelivery, test, and `rotate-secret` routes answer `404`.
- **AC10.2:** Given a subscription created on a control plane, when it is exported, then its secret is `sec:WEBHOOK_SUBSCRIPTION__<ID>__SECRET` and no value, and the first gateway's secret store holds the value returned on create.
- **AC10.3:** Given a version that holds a subscription, when it is applied to a gateway whose secret store lacks the subscription's secret, then the apply is refused with `GTW-1017` naming the secret, and nothing is sent to the gateway.
- **AC10.4:** Given a subscription deployed to a gateway, when the gateway's API updates or deletes it, then the request is refused, and a test event, a redelivery, and `rotate-secret` succeed.
- **AC10.5:** Given a deployed subscription rotated on a gateway, when the control plane deploys a change to it, then the gateway keeps signing with the new secret and, during the overlap, the previous one.
- **AC10.6:** Given a user created on a control plane, when the version holding it is applied to a gateway with a subscription to `user.create`, then the gateway delivers `user.create` with `initiatingEntity` `admin`, and the control plane delivers nothing.
- **AC10.7:** Given an apply that leaves a user unchanged, when it completes, then no event is delivered for that user.

### R11. Only changes that meet the criteria are events

**Requirement:** The catalogue holds only events that meet [Criteria for a webhook event](#criteria-for-a-webhook-event), and every event carries the common fields.

**Acceptance criteria:**

- **AC11.1:** Given a subscription to every event type, when a user signs in and is issued a token, then no event is delivered.
- **AC11.2:** Given a subscription to every event type, when an operator changes a flow, an application's settings, or a connection, then no event is delivered.
- **AC11.3:** Given the event type list endpoint, when it is read, then every entry names its subject type, and that type is the first part of its event type.
- **AC11.4:** Given any catalogue event, when its body is inspected, then `data` carries `subjectType`, `subjectId`, and `initiatingEntity`, and `ouId` when the subject belongs to a unit.
- **AC11.5:** Given a subscription created before a milestone adds event types, when the milestone ships, then the subscription receives only the event types it lists, and the bodies of those types are unchanged.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial specification. |
| 0.2 | 2026-12-09 | Deliver webhooks as JSON signed per Standard Webhooks instead of Security Event Tokens. Keep the catalogue's meanings fixed against RISC and CAEP, merge identifier changes into one event, and describe how Shared Signals delivers the same catalogue later. |
| 0.3 | 2026-12-11 | Align delivery with Standard Webhooks: key the HMAC with the decoded secret, retry every non-`2xx` response on the Standard Webhooks schedule of about three days, disable a subscription whose endpoint returns `410`, raise the default request timeout to 15s, and cite `v2a` for asymmetric signatures. |
| 0.3 | 2026-12-11 | Remove the section on how Shared Signals delivers the same catalogue. |
| 0.4 | 2026-12-14 | Add how webhooks follow the control plane and data plane split: subscriptions are authored on the control plane and deployed, signing secrets are references each gateway resolves and rotates, and events and deliveries happen only on data planes. |
| 0.5 | 2026-12-14 | Name event types as the event bus names the same change: `user.create`, `user.activate`, `user.credential.update`, `user.credential.invalidate`, `user.identifier.update`, `user.suspend`, `user.unsuspend`, `user.lock`, `user.unlock`, and `user.delete`. A removed password is now its own event, `user.credential.invalidate`. Add the open question on how emitters publish, pending Discussion #5590. |
| 0.6 | 2026-12-15 | Give each catalogue event its own `eventId`, the event bus envelope ID of the event, and deduplicate the fan-out on it. `transactionId` is now generated by the emitter once per change. Before this, two events from one change shared an ID, and the second was dropped for a subscription that listed both. |
| 0.7 | 2026-12-15 | Address review: access to a subscription requires access to every user it can match; identifier events name the attribute path and identifier type, and the catalogue event keeps the previous value; `transactionId` groups the events of one service call; the invite and flow type reach the emitter; fan-out records each event it handled; workers are fenced by their lease; signing headers take precedence over connection headers; scope and connection changes cancel pending deliveries; redelivery checks status and scope; `webhook.enabled` `false` discards events; a missing secret refuses the apply; value capture never replaces a gateway's secret. |
| 0.8 | 2026-12-17 | Widen the scope beyond users: add the criteria a change must meet to become a webhook event, name the subject in every body by `subjectType` and `subjectId`, and plan the catalogue by milestone, with users in milestone 1 and agents, groups and role assignments, and application access state after it. Add R11 and open questions on session termination, profile attribute changes, and configuration changes. |
| 0.9 | 2026-12-17 | Make delivery durable from the moment an event is published, using the event bus's `at_least_once` guarantee as the eventing framework design for #5588 defines it, built in milestone 1. Every later subscriber that needs the guarantee shares the same `EVENT_DELIVERY` table and workers instead of adding its own. The fan-out accepts an event only after its delivery records commit, and skips subscriptions already recorded when the bus hands an event over again. Emitters attach the webhook payload to the event they already publish for audit, so both share the event ID. Remove `WEBHOOK_FANOUT`. Link the eventing framework specification, and add the open question on agreeing to build its `at_least_once` part in milestone 1. |
| 0.10 | 2026-12-18 | State where each table lives and why neither delivery table is in `runtime_transient`. Describe the order of the hand-over from the bus to the fan-out, the two levels of retry, that each `at_least_once` subscriber has its own `EVENT_DELIVERY` row and is acknowledged on its own, that the bus keeps no table of events, and what a graceful and an abrupt restart do. Add AC5.16 to AC5.18. |
| 0.11 | 2026-12-18 | Add the expected load of the bus table for webhooks, and have the fan-out declare the event types it wants so that `Publish` writes no row for a type no enabled subscription lists. Note that `runtime_persistent` can have its own database instance, and that further reductions belong to the eventing framework. Add AC5.19. |
| 0.12 | 2026-12-22 | Move durable delivery into the event bus, as proposed in #5590: each webhook subscription is a durable subscription, an event that matches is stored once in `EVENT_STORE` with one `EVENT_DELIVERY` row per matching subscription, and that row is the delivery, its retries, and its history. Remove the fan-out subscriber, `WEBHOOK_DELIVERY`, the two levels of retry, `webhook.worker_count`, `webhook.lease_duration`, and `webhook.delivery_retention`. The publishing node makes the first attempt right after the write, claims follow `GATEWAY_APPLY_LEASE`, and the event is written on the request's goroutine, so a graceful shutdown loses no event. Cancel pending deliveries when a subscription changes instead of when they are next claimed. Replace open question 8 and update open question 12 with what webhooks need beyond the proposal. Rewrite AC5.5, AC5.6, AC5.11, AC5.13, AC5.15 to AC5.19, AC7.6, and R8, and add AC5.20. |
| 0.13 | 2026-12-22 | Add open question 13 on who runs retention and creates the partitions of the event bus's tables. |
| 0.14 | 2026-12-22 | The bus picks the deliverer for each attempt from the row's `SUBSCRIBER_KIND`, with deliverers registered by kind at startup, so webhook subscriptions stay in `WEBHOOK_SUBSCRIPTION`. Add it to the bus's tables and to open question 12. |
