# User Invitations Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** Feature issue [#3880](https://github.com/thunder-id/thunderid/issues/3880); implementation [#7290](https://github.com/thunder-id/thunderid/pull/7290).

## Summary

An invitation today is only a paused flow execution. The onboarding (`USER_ONBOARDING`) and invitation (`INVITATION`) flows send a link that carries the `executionId` and pause until the invitee opens it. Administrators can't list, resend or revoke invitations or see their status, nothing stops two live invitations to the same person, and the paused run lives in `runtime_transient`, which the production guidelines leave out of backups and let a recovery plan discard. An invitation can also be to a person who already has an account: an `INVITATION` to an existing user shares that account into the unit and assigns roles, so an inactive user can't represent every invitation.

This feature keeps each invitation as a record in a new `FLOW_HANDOFF` table in `runtime_persistent`. A new **Handoff** step, placed last in the administrator's part of a flow, saves an encrypted copy of what the rest of the flow needs onto the record, and the administrator's run ends. Opening the link starts a new run of the same flow from that copy, at the step the Handoff's `onResume` edge names. A resend runs the flow again from the step its `onResend` edge names, back to the Handoff, in one request. Administrators manage invitations through `/users/invitations` and the Console; the invitee opens the link through a public `POST /flow/handoffs/{id}/resume`.

The governing design decision is that the wait between the administrator and the invitee is an explicit step in the flow graph, not an engine rule. The graph shows where each person's part starts, the flow validator checks it on save, and the engine stores nothing new: the record and the copy belong to a new flow handoff service.

Scope: invitations into an organization unit from `USER_ONBOARDING` and `INVITATION` flows, on the data plane. Flows without a Handoff step work as before. Out of scope: invitations for agents, other kinds of handoff (such as approvals or pending self-registration), audit events for invitations, server-side paging in the Console, and MCP tools to list, resend and revoke invitations.

## Architecture

```mermaid
flowchart TB
    subgraph Clients
        Console["Console and admin console<br/>Invitations views"]
        Gate["Gate<br/>resume, then continue"]
        Apps["API clients"]
    end
    subgraph Server["Data plane"]
        Api["/users/invitations"]
        Resume["/flow/handoffs/{id}/resume<br/>public"]
        Svc["Flow handoff service"]
        Exec["Flow execution service<br/>resume, replay, end"]
        Engine["Flow engine"]
        HO["HandoffExecutor"]
        Invite["InviteExecutor<br/>generate, verify, accept, decline"]
    end
    subgraph Storage
        Row[("FLOW_HANDOFF<br/>runtime_persistent")]
        Store[("Flow store<br/>runtime_transient")]
    end
    Console --> Api
    Apps --> Api
    Gate --> Resume
    Gate -->|"/flow/execute"| Exec
    Api --> Svc --> Row
    Resume --> Svc
    Svc -->|"resume, replay, end"| Exec
    Exec --> Engine
    Exec --> Store
    Engine --> HO
    Engine --> Invite
    HO -->|"save the copy"| Svc
    Invite -->|"draft, link, verify,<br/>accept, decline"| Svc
```

| Component | Responsibility |
|---|---|
| Flow engine and model | Runs steps as before and knows nothing about invitations. A prompt with no inputs whose next step is a Handoff runs on into it, so the run ends in the same request. `PauseAt` places a new run at a step without running it. Task nodes gain `onResume` and `onResend`; no run moves along them. |
| Flow validator | Allows `onResume` and `onResend` only on a `HandoffExecutor` node, requires `onResume` there, and refuses `onSuccess` on it. Checks that the `onResend` path leads back to the same Handoff without a prompt that waits for input, and that an `InviteExecutor` link reaches either a Handoff or a verify node, not both. |
| Flow execution service | Three operations used only by the flow handoff service: build a run from a copy, paused at the `onResume` step, store it and return its first challenge token (resume); run from the `onResend` step to the end without storing it, refusing a run that would pause (replay); and end a paused run. |
| `HandoffExecutor` | New step. Saves the copy onto the draft record that Generate Invite wrote and makes it `PENDING`. With no Generate Invite before it, the record stays a draft and nothing is listed. In a replay it changes nothing. Fails inside a called flow, because a later run can't start there. |
| `InviteExecutor` | `generate` writes the draft record with the link token's hash and builds the link, a new one in a replay. `verify` checks the token against the record. New `accept` and `decline` modes close the record. Its refusals are `FET-1145` (a pending invitation already exists), `FET-1146` (contact too long) and `FET-1147` (the invitation was sent, closed or replaced since) at `generate`, the existing `FET-1073` at `verify`, and `FET-1148` (the invitation was closed, for example revoked, while the invitee's run was open) at `accept` and `decline`. |
| Flow handoff service | New service. Owns the record, the one-pending rule, validity, retention, the management API, the resume endpoint and per-unit access. Uses generic handoff names inside; the management API uses invitation names. |
| Console, admin console | An Invitations tab under Users with search, status and unit filters, resend and revoke. The Console also lists a unit's invitations on its Users tab. The flow builder draws the two new edges and lists the Handoff, Accept Invite and Decline Invite steps. |
| Gate | Opens an invitation link through the resume endpoint, then continues the run on `/flow/execute`. Shows a screen for a link that can't be used. |

Existing seams used: the flow store and its expiry per flow type, the engine's challenge-token interceptor and its per-node execution policy, the runtime encryption service, the shared filter parser (`internal/system/filter`), `sysauthz.ResolveListOUs` for per-unit access, and the users' permissions in the authorization rules.

## Detailed design

### Flow shape

![The default onboarding flow with the Handoff steps](assets/flow-handoff-edges.jpg)

The default onboarding flow. The email path is at the bottom and the link path above it. Each Handoff has a dashed `onResend` edge back to its Generate Invite and an `onResume` edge to Verify Invite. End is reached from the administrator's "User added" screen and from the invitee's last screen; no edge leaves a Handoff for it.

```mermaid
flowchart LR
    adm(["Administrator<br/>/flow/execute"]) --> G["Generate Invite"] --> E["Send Email"] --> S["Invitation sent screen"] --> H["Handoff<br/>run A ends"]
    inv(["Invitee opens the link<br/>resume"]) -->|"new run B"| V
    res(["Administrator resends"]) -->|"replay R"| G
    H -.->|"onResume"| V["Verify Invite"]
    H -.->|"onResend, optional"| G
    V --> P["create or share<br/>the account"] --> A["Accept Invite"] --> Y(["End"])
```

| Run | Started by | Starts at | Ends |
|---|---|---|---|
| A, the administrator's | `/flow/execute` | The flow's start | At the Handoff, `COMPLETE`, in the request that shows the status screen |
| B, the invitee's | `POST /flow/handoffs/{id}/resume` | `onResume` | At End; stored and continued on `/flow/execute` like any paused run |
| R, a resend | `POST /users/invitations/{id}/resend` | `onResend` | Back at the Handoff, in the same request; never stored |

A Handoff has no `onSuccess`: a step with nothing after it already ends a run. The edges only name the steps a later run starts at; the Handoff saves them in the copy, so moving an edge later doesn't change invitations already sent.

Each run has its own execution ID. The record links them: `originExecutionId` (run A) and `resumedExecutionId` (the latest run B). Runs B and R carry the record ID (`handoffId`) and `originExecutionId` in their runtime data, and every log line the engine writes for them carries `originExecutionID` through the log context. One shared ID would mix the runs' flow events, whose correlation ID is the execution ID, and would let an earlier browser tab carry on after the link is opened again.

### Record lifecycle

```mermaid
stateDiagram-v2
    state "EXPIRED, closed" as Replaced
    [*] --> DRAFT: Generate Invite
    DRAFT --> PENDING: Handoff
    PENDING --> PENDING: resent
    PENDING --> ACCEPTED: Accept Invite
    PENDING --> DECLINED: Decline Invite
    PENDING --> REVOKED: revoked
    PENDING --> EXPIRED: validity passes
    EXPIRED --> PENDING: resent
    EXPIRED --> REVOKED: revoked
    EXPIRED --> ACCEPTED: run opened in time finishes
    EXPIRED --> DECLINED: run opened in time declines
    EXPIRED --> Replaced: a new invitation to the same person
```

- **Draft.** Generate Invite writes a `DRAFT` with the token hash; the Handoff makes it `PENDING`. A draft is never listed or returned and expires with the flow, so a run that never reaches the Handoff leaves no invitation.
- **Validity.** The flow type's paused-run expiry, counted from the Handoff or the last resend. `USER_ONBOARDING` and `INVITATION` both use `flow.userOnboardingFlow.expirySeconds` (24 hours by default). A stored `PENDING` record past its validity reads as `EXPIRED`. A run B that passed Verify Invite in time may still finish; Verify Invite itself checks the validity again.
- **One pending invitation per person, unit and flow.** A second invitation from the same flow to a contact with a pending one is refused at Generate Invite with `FET-1145`; the default flows return to the email prompt. An expired one is closed as `EXPIRED` with `closedAt`, its run B is ended, and the new one replaces it. Another flow may send its own. The check runs in code, so two sends at the same moment can both pass, and a link sent with no contact is not checked.
- **Closing.** Accept, decline, revoke and replacement set `closedAt` and clear the token hash and the copy. A closed record can't be resent or revoked.
- **Retention.** A record may be purged `flow.invitation.retentionSeconds` (30 days by default) after it closes or expires (`EXPIRY_TIME`). On PostgreSQL the `runtime_persistent` cleanup procedure, which operators schedule, deletes it. SQLite has no cleanup.

### The copy

The Handoff saves, encrypted with AES-GCM by the runtime encryption service as paused runs are:

- the flow ID and the `onResume` and `onResend` node IDs;
- the run's inputs, runtime data and shared data, copied as they are. The runtime data holds the first link with its token;
- the application and the inviter: subject, unit and permissions.

The engine's current node, execution history, signed-in user and challenge state are not kept, so the copy doesn't change shape when the engine's run format does. Later runs use the flow's current version. The copy is never returned by an API.

### Resume

`POST /flow/handoffs/{id}/resume` takes `{ "token": "…" }`, the link's `inviteToken`. The flow handoff service checks the token hash, the status and the validity, has the flow execution service build run B from the copy at `onResume`, paused and stored with no step run, records it as `resumedExecutionId`, ends the earlier run B, and returns `{ "executionId": "…", "challengeToken": "…" }`.

Every link that can't be used (unknown ID, wrong token, not pending, expired, a copy that can't be decrypted, such as after the server's encryption key changed or a flow that can no longer start the run) gets one answer, 400 `INV-1007`, and nothing is created. The endpoint takes no access token, permission, Flow-Secret or attestation: the link token (256 random bits, stored only as its hash) is the proof, as the invite token is on main, and the run it opens is the step a recorded run chose.

Run B is stored as if paused at its first step, so its first request takes only that step's inputs and the flow's interceptor inputs. Verify Invite skips the challenge-token check, as on main, and checks the link token against the record again; every later request must carry the latest challenge token. When `onResume` names any other step, its first request must carry the challenge token resume returned.

Run B of an onboarding flow acts for the inviter, with the permissions recorded in run A that they still hold, checked on every request; it stops if none of them is an administration permission or the inviter is suspended. Run B of an invitation flow has no caller, as on main, and its role step re-checks the inviter's right to give the chosen roles.

### Resend

`POST /users/invitations/{id}/resend` works on a `PENDING` or expired record that is not closed, at most once a minute (`INV-1008`).

- **With `onResend`.** The flow execution service replays the flow from that step for the administrator who resends. In the default flows Generate Invite writes a new token hash and Send Email sends the new link, so the old link stops opening. The Handoff in the replay leaves the copy as it is. The service then restarts the validity and increments `resendCount`.
- **Without `onResend`.** Nothing is sent and the validity restarts. For an onboarding flow, which shows the link to its administrator, the response returns the link from the copy in `inviteLink`. An invitation flow's link can accept for an existing account, so it is never returned.
- **Refusal.** A replay that can't start, because the flow or its `onResend` step is gone or the copy can't be decrypted, is refused with `INV-1009` and the record is unchanged. A replay that stops at a prompt waiting for input is refused with `INV-1009`. After such a pause, or a server error, past Generate Invite, the new link Generate Invite wrote stays the only one that opens; the resend count and validity are unchanged, and the administrator can resend again.
- **Failed send.** A replay that ends at a failed step, such as Send Email with no sender, still renews the invitation and returns the link.
- **Returned link.** The response carries `inviteLink` only when the link was not delivered, because an onboarding flow shares it by hand or a later step failed.

An invitee who has passed Verify Invite carries on after a resend. A run still waiting at Verify Invite must be opened again from the new link.

### Revoke

`POST /users/invitations/{id}/revoke` closes a `PENDING` or expired record as `REVOKED`, clears the token hash and the copy, and ends run B if one is open, best effort. A step already running can still finish; if it created the account just before, Accept Invite then fails and the account stays.

### Flow validation

On save, flow management refuses:

- `onResume` or `onResend` on any node other than a `HandoffExecutor` task node;
- a `HandoffExecutor` node without `onResume`, or with `onSuccess`;
- an `onResume` that doesn't name another task or prompt node, or an `onResend` that doesn't name another task node;
- an `onResend` from which the flow doesn't reach the same Handoff again, or whose path back to the Handoff, following success, `next` and skip edges, passes a prompt that waits for input. A failure path that reaches such a prompt is refused when a resend runs it, with `INV-1009`;
- an `InviteExecutor` whose link reaches a Handoff on one path and a verify node on another.

The control plane saves and validates such flows. It creates `FLOW_HANDOFF` from the shared `runtime_persistent` script but never writes it, and serves no invitation API or resume endpoint. A Handoff's `onFailure` and `onIncomplete` are not used, since the step never fails a run with a flow error.

### Embeddable engine

The public `NodeDefinition` gains `onResume` and `onResend`, and `NodeContext` gains the flow ID, both edge targets and `HandsOff`, which tells Generate Invite that a Handoff records the link it makes. The embeddable engine has no handoff store, so a flow with a Handoff fails at that step there; flows without one run as before.

### Rollout

Links from a flow with a Handoff carry `?invitationId=…&inviteToken=…` instead of `executionId`. Links sent before an upgrade work until they expire. A deployment upgraded from an earlier version keeps its stored flows; their invitations work as before but are not recorded until a Handoff is added. The user guide's upgrade steps: create `FLOW_HANDOFF` and its indexes from the release's `runtime_persistent` script, apply the PostgreSQL cleanup script again, and add the Handoff, Accept Invite and, where the flow declines, Decline Invite steps.

The administrator's last response is now `COMPLETE`. The MCP `onboard_users` tool reports it as `complete`, with the link in its data when the link was not sent. Gate calls the resume endpoint itself and doesn't depend on an SDK change. The JavaScript SDK's `AcceptInvite`, which reads `executionId` from the link, and `InviteUser`, which must treat `COMPLETE` as final, follow in the SDK repository.

### Data model

New table `FLOW_HANDOFF` in `runtime_persistent`, on PostgreSQL and SQLite, written only on the data plane. A value is a column only when an index, a write's condition, the list order or the purge uses it.

| Column | Type | Holds |
|---|---|---|
| `DEPLOYMENT_ID` | `VARCHAR(255)` | Deployment; part of the key |
| `ID` | `VARCHAR(36)` | Record ID, the `invitationId` in the link; part of the key |
| `TYPE` | `VARCHAR(50)` | What the person the link reaches is asked to do: `MEMBER` (join a unit) |
| `OU_ID` | `VARCHAR(36)` | The unit the person joins; empty when the flow sent it before choosing one |
| `FLOW_ID` | `VARCHAR(36)` | The flow that sent it |
| `STATUS` | `VARCHAR(20)` | `DRAFT`, `PENDING`, `ACCEPTED`, `DECLINED`, `REVOKED` or `EXPIRED` |
| `REVISION` | `BIGINT` | Optimistic concurrency for every write after the draft |
| `CONTACT_KEY` | `VARCHAR(512)` | `attribute:value`, value trimmed and lowercased, such as `email:alex@example.com` |
| `EXPIRES_AT` | Timestamp | End of validity |
| `CREATED_AT` | Timestamp | List order |
| `EXPIRY_TIME` | Timestamp | When the row may be purged |
| `DATA` | `JSONB` on PostgreSQL, `TEXT` on SQLite | The contact attribute, value and channel, flow type, initiator, user type, resend count, send and close times, linked execution IDs and accepted user, which the API returns, and the token hash, which it never returns |
| `CONTEXT` | `TEXT` | The encrypted copy |

Indexes: `(DEPLOYMENT_ID, TYPE, OU_ID, CONTACT_KEY, FLOW_ID)` for the one-pending check, and `(DEPLOYMENT_ID, TYPE, OU_ID, CREATED_AT)` for the list. `TYPE` follows the deployment in both because it decides which API lists a record. The PostgreSQL cleanup procedure deletes rows past `EXPIRY_TIME`. A configuration export never carries invitations. The contact value is at most 255 characters (`FET-1146`).

A record is described by fields that vary independently: `TYPE` is the purpose, `flowType` the kind of flow that sent it, and `initiatorType` and `initiatorId` who started that flow. A later kind of handoff, such as a credential reset or agent pairing, is a new `TYPE` with its own API.

### API

New OpenAPI file `api/invitation.yaml`; the resume endpoint is in `api/flow-execution.yaml`, and `onResume` and `onResend` in `api/flow-management.yaml`.

| Endpoint | Permission | Result |
|---|---|---|
| `GET /users/invitations?filter=&limit=&offset=` | View users | The invitations the caller may see, newest first |
| `GET /users/invitations/{id}` | View users | One invitation |
| `POST /users/invitations/{id}/resend` | Create users | `{ invitation, inviteLink? }` |
| `POST /users/invitations/{id}/revoke` | Create users | The invitation, now `REVOKED` |
| `POST /flow/handoffs/{id}/resume` | None, public | `{ executionId, challengeToken }` |

The list follows the units the caller can list users in, and reading one invitation the units in which the caller can read users. An invitation in a unit the caller can't act in answers 404, as an unknown ID does. An invitation sent before its flow chose a unit has no unit, and only a caller who can list users in every unit sees it.

An invitation:

```json
{
  "id": "01a0c3f2-7c1e-7b10-9e5a-3f1d2c4b5a69",
  "ouId": "019fd0e4-de6c-7ea5-9541-7982f40beeb9",
  "status": "ACCEPTED",
  "contact": { "attribute": "email", "value": "alex@example.com", "channel": "EMAIL" },
  "sentAt": "2026-12-01T09:12:00Z",
  "expiresAt": "2026-12-02T09:12:00Z",
  "resendCount": 0,
  "closedAt": "2026-12-01T10:03:00Z",
  "properties": {
    "flowType": "INVITATION",
    "invitedById": "019fd0aa-1b2c-7d3e-8f40-5a6b7c8d9e0f",
    "invitedByType": "user",
    "userType": "customer-user",
    "acceptedUserId": "019fd0bb-4c5d-7e6f-8a90-1b2c3d4e5f60"
  }
}
```

The top level holds what every invitation has. What a flow adds goes in `properties`, a flat map of string values; a key with no value is left out, and later versions may add keys.

| Property | Holds |
|---|---|
| `flowType` | `USER_ONBOARDING` or `INVITATION` |
| `invitedById`, `invitedByType` | Who started the flow that sent it: its ID and `user`, `app` or `agent`. Left out when the caller was not a local entity |
| `userType` | The user type the invitee joins as, when the flow chose one |
| `acceptedUserId` | The account that accepted it, new or existing |

`EXPIRED` without `closedAt` means the validity passed and the invitation can still be resent or revoked; with `closedAt`, a newer invitation replaced it.

The list returns `totalResults`, `startIndex`, `count`, `invitations` and `links` (first, prev, next, last, each repeating the filter). `limit` defaults to 30 and is at most 100. `filter` uses the shared parser's `attribute op "value"` form:

| Attribute | Operators | Lists |
|---|---|---|
| `ouId` | `eq` | Invitations into that unit, not its child units. A unit the caller can't list gives an empty list |
| `status` | `eq` | One status; `EXPIRED` includes pending invitations past their validity |
| `contact.value` | `eq`, `sw` | One contact, or contacts that start with a value, ignoring case. `%` and `_` match themselves |

Terms join with `and`, each attribute at most once, and values are quoted. `or`, another attribute or operator, a value that is not text or is empty after trimming, and a repeated `filter` parameter are refused with `INV-1006`. The list does not filter on type (the path fixes it), flow type or inviter: no page needs them, and each can become one more attribute later.

Every `INV` code is new.

| Code | HTTP | When |
|---|---|---|
| `INV-1001` | 404 | No invitation with the ID in the units the caller can manage |
| `INV-1003` | 409 | Resend or revoke of a closed invitation |
| `INV-1004`, `INV-1005`, `INV-1006` | 400 | Bad `limit`, `offset` or `filter` |
| `INV-1007` | 400 | Resume of a link that can't be used |
| `INV-1008` | 429 | Resend within a minute of the last send |
| `INV-1009` | 409 | Resend that the flow can no longer run |

`INV-1002` (a pending invitation already exists) and `INV-1010` (contact longer than 255 characters) are raised to Generate Invite, which answers them as `FET-1145` and `FET-1146`; no endpoint returns them. The flow execution service's new `FES-1034` (a run can't be built from the copy) and `FES-1035` (a replay paused for input) reach clients as `INV-1007` and `INV-1009`. The new `FET` codes are listed with `InviteExecutor` under Architecture.

The authorization rules add `GET /users/invitations` and `GET /users/invitations/**` with the users' view permission, `POST /users/invitations/*/resend` and `POST /users/invitations/*/revoke` with the users' create permission, and `/flow/handoffs/*/resume` as a public path.

### UI

**Console Invitations tab.** Under Users, beside the users list, and in the data plane's admin console. It loads the first 100 invitations that match its filters and pages through them in the browser; the unit filter offers the units of those rows. Each row shows the invitee (or "Shared link" when there is no contact) with the flow type, the unit, who sent it, the status, when it was sent and how often resent, and when it expires or closed. A search box sends a debounced `contact.value sw` filter; status and unit filters narrow the list. Resend and Revoke appear on pending and expired rows for administrators who can create users. Resend shows the link to share when the server returns `inviteLink`. Revoke asks for confirmation. A unit's page in the Console lists its invitations on its Users tab.

![The Invitations tab under Users](assets/console-invitations-list.jpg)

**Flow builder.** Draws `onResume` and `onResend` as dashed edges from a Handoff, checks the save rules, and lists the Handoff (labelled "Hand off"), Accept Invite and Decline Invite steps. The default onboarding flow and the Default Onboarding and "Invite into Organization" templates include the Handoff.

**Gate.** For a link with `invitationId`, calls resume once, then shows the invitee's first screen. A link that can't be used shows a screen that says so and offers sign-in.

| Invitee's form | Link can't be used |
|---|---|
| ![Complete Your Account](assets/gate-invitee-form.jpg) | ![This invitation link can't be used](assets/gate-link-used.jpg) |

### Configuration

| Key | Default | Level | Meaning |
|---|---|---|---|
| `flow.invitation.retentionSeconds` | `2592000` (30 days) | Deployment | How long a closed or expired invitation is kept before it may be purged. Zero or unset uses the default. Values outside 0 to 315360000 (ten years) are refused when the flow section is saved |
| `flow.userOnboardingFlow.expirySeconds` | `86400` (24 hours) | Deployment | Existing. Also the validity of `USER_ONBOARDING` and `INVITATION` invitations |

## Requirements

### R1. Durable invitation records

**Requirement:** An invitation sent by a flow with a Handoff step is kept as a record in `runtime_persistent` until its retention ends, independent of the flow store.

**Acceptance criteria:**

- **AC1.1:** Given an onboarding flow with a Handoff, when the administrator sends an invitation, then the administrator's run ends as `COMPLETE` on the status screen and a `PENDING` record exists with the contact, unit and flow type.
- **AC1.2:** Given a pending invitation, when the `runtime_transient` store is flushed, then the invitation is still listed and its link still opens.
- **AC1.3:** Given a run that stops before its Handoff, when it expires, then no invitation is listed.
- **AC1.4:** Given a flow without a Handoff, when it sends an invitation, then it behaves as before and no record is listed.

### R2. One pending invitation per person, unit and flow

**Requirement:** A flow can't hold two live invitations for the same contact and unit. The check is not atomic, and a link sent with no contact is not checked.

**Acceptance criteria:**

- **AC2.1:** Given a pending invitation to a contact from a flow, when the same flow invites the same contact into the same unit, then Generate Invite refuses with `FET-1145`.
- **AC2.2:** Given an expired invitation to a contact, when the same flow invites that contact again, then the old one is closed as `EXPIRED` with `closedAt`, its open invitee run ends, and the new one is `PENDING`.
- **AC2.3:** Given a pending invitation from one flow, when another flow invites the same contact, then the second invitation is sent.

### R3. Listing and reading invitations

**Requirement:** Administrators list and read the invitations into the units they can list users in, filtered by unit, status and contact.

**Acceptance criteria:**

- **AC3.1:** Given invitations in two units and an administrator of one, when they list invitations, then only that unit's invitations are returned, newest first, and the other unit's invitation answers 404 on `GET /users/invitations/{id}`.
- **AC3.2:** Given invitations of several statuses, when the list is filtered by `status eq "PENDING"`, then only pending invitations within their validity are returned; with `status eq "EXPIRED"`, pending invitations past their validity are included.
- **AC3.3:** Given an invitation to `alex@example.com`, when the list is filtered by `contact.value sw "ALEX@"`, then it is returned; with `contact.value eq "alex"`, it is not; with `contact.value sw "alex_"`, an underscore matches only itself.
- **AC3.4:** Given a filter on `flowType`, joined with `or`, naming an attribute twice, or with a value of only spaces, when the list is requested, then it answers 400 `INV-1006`.
- **AC3.5:** Given more invitations than the limit, when a page is requested, then `links` names the next page and repeats the filter.
- **AC3.6:** Given any invitation, when it is returned, then the flow type, inviter, user type and accepted user are in `properties`, and neither the token, its hash nor the copy is returned.

### R4. Resend

**Requirement:** Administrators who can create users resend a pending or expired invitation, which renews its validity and, when the flow has `onResend`, sends a new link that replaces the old one.

**Acceptance criteria:**

- **AC4.1:** Given a pending invitation from a flow whose `onResend` leads to Generate Invite, when it is resent, then a new link is sent, the old link answers `INV-1007` on resume, `resendCount` is incremented and `expiresAt` restarts.
- **AC4.2:** Given an invitation sent less than a minute ago, when it is resent, then it answers 429 `INV-1008`.
- **AC4.3:** Given an expired invitation that was not replaced, when it is resent, then it is `PENDING` again with a new validity.
- **AC4.4:** Given an onboarding flow without `onResend`, when an invitation is resent, then nothing is sent, the validity restarts and the response returns the existing link in `inviteLink`; given an invitation flow without `onResend`, the response has no `inviteLink`.
- **AC4.5:** Given a flow with `onResend` that was deleted or whose `onResend` step is gone, when an invitation is resent, then it answers 409 `INV-1009` and the record is unchanged.
- **AC4.6:** Given an invitee who has passed Verify Invite, when the invitation is resent, then the invitee's run continues.
- **AC4.7:** Given a replay that ends at a failed Send Email, when the invitation is resent, then it is renewed and the response returns the new link in `inviteLink`.

### R5. Revoke

**Requirement:** Administrators who can create users withdraw a pending or expired invitation.

**Acceptance criteria:**

- **AC5.1:** Given a pending invitation, when it is revoked, then it is `REVOKED` with `closedAt`, and its link answers `INV-1007` on resume.
- **AC5.2:** Given an invitee part way through their run, when the invitation is revoked, then the invitee's next request is refused.
- **AC5.3:** Given an accepted, declined, revoked or replaced invitation, when it is resent or revoked, then it answers 409 `INV-1003`.

### R6. Opening the link

**Requirement:** The invitee opens the link without an account or access token, and each opening starts a fresh run from the recorded copy.

**Acceptance criteria:**

- **AC6.1:** Given a pending invitation, when resume is called with the link's token, then it returns an execution ID and a challenge token, and the run is paused at the `onResume` step.
- **AC6.2:** Given an unknown ID, a wrong token, an expired, closed or draft record, or a copy that can't be decrypted, when resume is called, then it answers 400 `INV-1007` and creates nothing.
- **AC6.3:** Given an invitee run opened from a link, when the link is opened again, then the earlier run is ended and a new one starts.
- **AC6.4:** Given a run paused at Verify Invite, when its first request carries only the link's token, then it proceeds; when a later request lacks the latest challenge token, then it is refused with `ICS-1002`.
- **AC6.5:** Given an onboarding invitation whose inviter has since been suspended or lost every administration permission, when the invitee continues, then the run stops.

### R7. Accept and decline

**Requirement:** The invitee's outcome closes the invitation.

**Acceptance criteria:**

- **AC7.1:** Given a new invitee, when their run creates the account and passes Accept Invite, then the invitation is `ACCEPTED` with the new user in `properties.acceptedUserId`.
- **AC7.2:** Given an `INVITATION` to an existing user, when they accept, then their account is shared into the unit with the chosen roles and the invitation is `ACCEPTED` with that user's ID.
- **AC7.3:** Given a flow with a decline path, when the invitee declines, then the invitation is `DECLINED`.
- **AC7.4:** Given an accepted invitation, when its link is opened again, then resume answers `INV-1007`.

### R8. Flow design rules

**Requirement:** Flow management accepts the Handoff only in a shape whose runs can start where the edges say.

**Acceptance criteria:**

- **AC8.1:** Given a Handoff without `onResume`, or with `onSuccess`, when the flow is saved, then it is refused.
- **AC8.2:** Given `onResume` or `onResend` on a node that is not a Handoff, when the flow is saved, then it is refused.
- **AC8.3:** Given an `onResend` whose path doesn't return to the same Handoff, or whose success path back to it passes a prompt that waits for input, when the flow is saved, then it is refused.
- **AC8.4:** Given a stored invitation whose flow later loses its `onResume` step, when the link is opened, then resume answers `INV-1007`.

### R9. Retention

**Requirement:** Closed and expired invitations are kept for a configurable period and then purged.

**Acceptance criteria:**

- **AC9.1:** Given `flow.invitation.retentionSeconds` unset, when an invitation closes, then it may be purged 30 days later.
- **AC9.2:** Given a closed invitation past its retention on PostgreSQL, when the cleanup procedure runs, then its row is deleted.
- **AC9.3:** Given an invitation that closes, when it is stored, then the row's `CONTEXT` is empty and its `DATA` holds no token hash.

### R10. Console and Gate

**Requirement:** Administrators manage invitations in the Console and admin console, and invitees open links in Gate.

**Acceptance criteria:**

- **AC10.1:** Given an administrator who can view users, when they open Users, then an Invitations tab lists up to 100 of the invitations they may see, with search, status and unit filters.
- **AC10.2:** Given an administrator who can only view users, when they open the tab, then Resend and Revoke are not offered.
- **AC10.3:** Given a resend whose link was not delivered, when it completes, then the dialog shows the link to share.
- **AC10.4:** Given a link that can't be used, when the invitee opens it in Gate, then Gate shows the "can't be used" screen.
- **AC10.5:** Given a unit's page, when the administrator opens its Users tab, then the unit's invitations are listed.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-09 | Initial specification. |
