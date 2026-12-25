# OIDC Back-Channel Logout Specification

- **Status:** Final
- **Version:** 0.12
- **Related documents:** [threat-model.md](threat-model.md), [#5233](https://github.com/thunder-id/thunderid/issues/5233), [#5258](https://github.com/thunder-id/thunderid/discussions/5258), [OpenID Connect Back-Channel Logout 1.0](https://openid.net/specs/openid-connect-backchannel-1_0.html), [OpenID Connect RP-Initiated Logout 1.0](https://openid.net/specs/openid-connect-rpinitiated-1_0.html), [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html), [OpenID Connect Discovery 1.0](https://openid.net/specs/openid-connect-discovery-1_0.html)

## Summary

ThunderID implements RP-Initiated Logout 1.0 today. The end session endpoint resolves the calling client, runs the application's sign-out flow, and the session service deletes the SSO session with its participants and revokes their token families. That ends the session at ThunderID and kills the tokens issued from it, and it does nothing for the other applications that shared the session. Their local sessions stay alive, so the user believes they signed out and, at every other application, they did not.

Two pieces are missing. ThunderID issues no `sid` claim, so a relying party has no identifier for the session that ended. And there is no outbound notification path: no logout token, no delivery, and no way for a relying party to hear about a termination it did not start, such as an administrator revoking a subject's sessions or a sign-out from a different application.

The hard part already exists. The session participant record tracks every application that joined a session, keyed by the session identifier, with the application id and its current token family id. That is the list of relying parties a logout has to reach. This specification turns it into a notification set, by issuing `sid`, observing termination, and delivering a signed logout token to each participant that registered an endpoint.

One decision governs the rest:

> Session termination is the trigger, and it is observed through the session service, after the terminating transaction commits, by listeners registered through a termination hook.

The session service owns the only transaction that knows a session's participants. It gains one seam: a termination topic, built on the system layer's generic event-listener contract, whose hook the composition root uses to register listeners, alongside the criteria revoker it already accepts. Everything protocol shaped sits behind that seam in the OAuth layer: client lookup, token minting, the HTTP call, retry, and delivery-outcome events. Delivery runs in process, asynchronously, with a bounded retry budget. There is no new table, no polling worker, and nothing to coordinate between replicas.

Scope is the notification mechanism and the configuration, metadata, and observability surface around it. Front-Channel Logout 1.0, Session Management 1.0, and SAML Single Logout are out of scope; the `sid` claim and the client configuration defined here are shared groundwork for the first of them. Notification on session expiry, persistence of pending notifications across a hard process crash, operator redelivery, and pairwise subject identifiers are also out of scope, each for a reason recorded in [#5258](https://github.com/thunder-id/thunderid/discussions/5258).

## Architecture

The feature adds one package under the OAuth logout area, holding the termination listener implementation, the dispatcher, and the delivery logic. The logout token is built by the existing token service, beside the ID token. Everything else is an addition to an existing component.

| Component | Responsibility |
|---|---|
| Session identifier publication | Carries the SSO session identifier from the session step of the login flow to the `sid` claim on the ID token and the refresh token |
| Termination listener | The seam the session service calls after a terminating transaction commits. Declared by the session area so that area keeps no dependency on the OAuth layer, and implemented by the back-channel package |
| Dispatcher | Bounded queue, worker pool, client profile resolution, concurrency bound, retry scheduling, and shutdown drain. Described in [The dispatcher](#the-dispatcher) |
| Logout token builder | `BuildLogoutToken` in the token service. Builds and signs the logout token, and encrypts it for a client that negotiated ID token encryption, because section 2.6 lets such a client reject an unencrypted logout token. See [The logout token](#the-logout-token) |
| Delivery client | One HTTP POST per attempt, with a timeout, redirect refusal, a capped response drain, and response classification |
| Client configuration | Accepts, validates, persists, and returns the back-channel logout registration parameters across the Console, the management API, the agent API, and Dynamic Client Registration |
| Discovery metadata | Advertises the two capability flags |

Ownership boundary: the session area owns termination and the participant list, and declares the listener seam. The OAuth layer owns everything protocol shaped behind it. The session area therefore takes no dependency on clients, tokens, or HTTP, and a defect in delivery cannot reach session termination.

The feature uses these existing seams without changing their contracts:

| Seam | Use |
|---|---|
| Session service termination hook | The hook of the session service's termination topic, returned by its initialiser to the composition root, which registers listeners through it. No listener registered means the feature is inactive |
| Event-listener contract | A generic system package that owns listener registration and fan-out for any producer. The session service is its first producer |
| Session participant record | Already keyed by session identifier and already naming each participating application, which makes it the notification set without modification |
| JWT generation service | Signs the logout token. It already requires an audience, mints a unique identifier, sets the issuer and the time claims, and honours a caller-supplied token type and algorithm |
| JWE encryption service | Encrypts the logout token for clients that negotiated ID token encryption. It gains caller-supplied protected headers, which cannot replace the computed ones (`typ`, `alg`, `enc`, `cty`, `kid`, `epk`, `iv`, `tag`, `zip`), described in [The logout token](#the-logout-token) |
| Token configuration resolution | Resolves the issuer and signing algorithm, so a client that chose its own ID token signing algorithm gets a logout token it can verify |
| Actor provider | Resolves a participating application's OAuth profile, in the listener for a revoked session, in the worker before each delivery's first attempt, and again before an attempt when a read failed |
| Observability publisher | Publishes the delivery outcome events, one per participant. Its detached-work shape, with a derived context carrying the trace id, wait group accounting, panic recovery, and a shutdown drain, is the pattern the dispatcher follows |
| Shared HTTP client | Issues the delivery request, configured with a redirect policy that refuses to follow a 3xx and, while `server.allow_private_addresses` is false, the SSRF-safe dialer |

```mermaid
flowchart TB
    subgraph Login["Login, existing, extended for sid"]
        SE["session step<br/>publishes the session id"]
        AA["auth assertion<br/>carries sid"]
        AC["authorization code<br/>carries the session id"]
        IDT["ID token and refresh token<br/>carry sid"]
        SE --> AA --> AC --> IDT
    end

    subgraph Terminate["Termination paths, existing"]
        ES["end session endpoint"] --> SOF["sign-out flow"]
        FA["Flow API sign-out"] --> SOF
        ADM["administration flow<br/>subject revocation"]
        SMA["session management API<br/>session revocation"]
        SOF --> SS["terminate one session"]
        ADM --> SBS["terminate a subject's sessions"]
        SMA --> RVS["revoke one session, or<br/>a user's sessions"]
    end

    subgraph New["New"]
        TL["termination listener<br/>called after commit"]
        Q["bounded queue<br/>worker pool"]
        MINT["mint logout token"]
        POST["POST logout_token<br/>timeout, no redirects, retry"]
        AUD["observability event per participant"]
    end

    SS --> TL
    SBS --> TL
    RVS --> TL
    TL --> Q --> MINT --> POST --> RP["RP back-channel logout URI"]
    POST --> AUD
```

## Detailed design

### Issuing the session identifier

`sid` is the SSO session's internal identifier, a UUIDv7. It MUST NOT be the session handle. The handle is the cookie value and a bearer credential, and putting it in every relying party's ID token would hand each of them the ability to resume the session. The internal identifier confers nothing: the session management API's revoke routes take it to name a session, but it is not a credential and cannot resume the session.

The value reaches the ID token along the path the token family id already takes:

| Stage | Behaviour |
|---|---|
| Session step of the login flow | Publishes the session identifier on flow runtime data, on both the save and the load path |
| Auth assertion | Carries the identifier as a claim beside the token family id |
| Authorization code | Carries the identifier through to token issuance |
| ID token | Emits `sid` beside the other session-derived claims |
| Refresh token | Carries the identifier the way it carries the token family id, so a refreshed ID token keeps the same `sid` |

Constraints:

- On the load path the identifier MUST be published after a flow snapshot is replayed, and it MUST be excluded from snapshot restoration in the same way the token family id already is. A value copied out of a replayed snapshot could name a session other than the one now in force.
- Access tokens MUST NOT carry `sid`. The token family design keeps session identifiers off resource-server-facing tokens deliberately, and nothing here needs one there.
- Whether an ID token carries `sid` depends on whether the authentication flow ran a session step, and for a flow without one, on whether session tracking is on. Token exchange and client credentials run no such flow, so their ID tokens carry no `sid`. CIBA runs the application's login flow on the user's device; when that flow has a session step, the session is created, the CIBA client is recorded as a participant, and the CIBA-issued ID token carries `sid` like any other. A flow with no session step records a direct session while session tracking is on, and its ID token carries that session's `sid`, so ending the session notifies the application. With tracking off it records no session, so its ID token carries no `sid` and no notification follows. A synthetic `sid` MUST NOT be issued in that case: an identifier that no termination can reference would promise a notification that cannot come.
- The logout token's `sub` MUST equal the `sub` the relying party saw in its ID token, for that client. Both MUST derive the claim through one shared function, and a differential test builds both tokens for the same subject and client and compares the result. Today that function returns the entity id unchanged, because discovery advertises only the public subject type. Pairwise subject identifiers are out of scope, and this function is where they would land; the test fails if either path diverges.

A session established before this feature ships already has an identifier, so its logout token carries `sid`. The ID tokens issued to it did not, so a relying party holding one matches on `sub` or ignores the notification, which is the behaviour it has today.

### Observing session termination

The mechanics of announcing a state change to listeners are generic and live in a system package, the event-listener contract, so that the next producer, a Shared Signals emitter or an audit hook, does not declare its own interface, hook, and fan-out loop. That package provides a typed topic per event: a listener interface with one method, a hook that registers listeners, and a notify call that fans out. The session area declares one topic for terminated sessions and names its listener and hook types after it. Everything below is the contract of that package as the session topic uses it.

| Aspect | Contract |
|---|---|
| Payload | The session identifier, the subject id, the participant list, and the termination reason, which is sign-out, subject revocation, or session revocation |
| When called | After the terminating transaction has committed, never inside it |
| Context | Carries the terminating request's values, such as the trace id, but is never cancelled, so a listener may hand it to work that outlives the request |
| Obligation | Return promptly and hand slow work to a queue. A read on the terminating request is local and bounded, such as the configuration read a revocation needs |
| Registration | Through the topic's hook, which the session service's initialiser returns to the composition root. The hook is not part of the session service interface, so a consumer of the service cannot change who observes terminations. Registration is additive: any number of listeners, notified in registration order, none removable. A nil listener is rejected |
| Absence | No listener registered means the feature is inactive |
| Isolation | Each listener runs under its own panic recovery, owned by the topic, so a failing listener neither reaches the terminating request nor silences the next listener |
| Ownership | Mechanics in the system layer, the topic and its payload in the session area, the listener implemented in the OAuth layer, registration at the composition root, so the session area gains no dependency on OAuth types |

Calling after commit means a notification problem can never fail a logout, and relying parties are only told about terminations that actually happened. Nothing outbound delays a logout either: a sign-out only queues, and a revocation adds the reads of each participating application's client, bounded by `request_timeout` for each revoked session. A failed transaction deletes nothing, revokes nothing, and produces no listener call. Only the termination whose delete actually removed the session row notifies: when two nodes terminate the same session at once, for example a sign-out racing a subject revocation, the one whose delete affected no row stays silent, so a relying party is not sent two logout tokens for one session. A panic in a listener is recovered and logged, and the logout result is unaffected.

More than one listener is allowed because the moment a session ends is of interest beyond back-channel logout: a Shared Signals session-revoked emitter or an audit record would observe the same event. The back-channel dispatcher is the first listener, not the only possible one. The generic package is deliberately small: it does not queue, spawn goroutines, or persist. A fuller domain-event layer with after-commit hooks in the transaction layer and sealed registration is a separate design; this package is shaped so that it can grow into one without renaming.

Behaviour on the termination paths:

- **Single session sign-out** deletes the session's participants last in its transaction, and the delete returns the rows it removed. It revokes the token family of each of those rows in the same transaction and hands the same list to the listeners after commit, so a participant that joins after the session was read is revoked and notified too, and the path performs no separate read.
- **Subject-wide revocation** already reads the subject's session list before its transaction. Each session's participant delete returns the rows it removed, and the listener is then called once per terminated session with that session's rows, so this path performs no separate participant read either. This path revokes no token families, because a subject criterion already covers the tokens, but no token revocation touches a relying party's local session, so it MUST still notify, and its terminations are bulk, so none is dropped for a full queue. It locks each session before deleting it, and a session that had already expired, judged on the row its delete removes, is not notified, since expiry never notifies.
- **Session revocation** through the session management API shares the single-session path, for one session or several in one transaction. Under an organization unit it first reads the participants of every session it ends, in one query, to skip a session with no application signed in under the unit. It revokes the token families of the rows each participant delete returns, and notifies with the reason `session_revocation` for each session it removed, so a participant that joins after that read is revoked and notified too. It ends only live sessions, so an expired one is not notified again, and a session kept with `excludeCurrent=true` is not notified.
- **An application's removal or suspension** and **an RFC 7009 revocation that revokes a grant's token family** take one participant out of a session. A removal or suspension deletes the session once no participant is left, and so does the revocation in a direct session, while an SSO session the revocation leaves continues for the user's other applications. The revocation takes out only a participant of the application the grant belongs to: a token exchange gives another client's token the subject token's family, and that client's revocation leaves the session as it is. Each locks the session against every other writer, and reads it, before it takes the participant out, so neither deadlocks with a sign-in that rejoins the session or a second revocation of the same grant, and a participant a concurrent termination or revocation removed first is left to it. An application's removal or suspension takes each session in a transaction of its own, so a sign-in to one waits for that session alone, and takes out every participant the application holds in it, under any organization unit, as it reads them under the lock. A sign-in of another application that recorded its participant before the lock is among the participants it reads, so the session continues. One that comes after the lock waits for it, and finds the session gone if the removal ended it. So the termination, with the reason `application_removed`, `application_suspended` or `grant_revoked`, names no participant. On a removal or a revocation, the participant taken out is not notified: its application is being deleted, or it revoked its own grant. An application that revoked its grant in an SSO session is not notified when the session ends later either, unless it signed in through the session again. A suspended application keeps its registration, so the listener is also called for each session it left, naming only its participation, with the reason `application_suspended`: the application is asked to sign the subject out, whether the session continues for the rest or ends. A session that expiry had already ended is cleaned up without an audit event or a notification, as on the subject-wide path. An application's removal and suspension are bulk.
- On every path, a sign-in records its participant in a transaction that first locks the session row. A whole-session termination's delete waits for that write and then deletes and notifies the participant with the rest, and revokes its family where it revokes theirs. Or the termination has already removed the session, and the sign-in finds it gone and records nothing there, so no participant is left that no termination reaches. Since the lock can wait, the sign-in judges expiry on the row it locked, and records nothing in a session that expired meanwhile either. A sign-in that reused the session then fails, and one that authenticated goes on as a sign-in without SSO, with a token family of its own.

The sign-out and revocation steps of the flow engine are unchanged. Application-native sign-out through the Flow API reaches the same step and is covered without further work.

Interactive-session termination revokes every participant's token family. Offline grants use an independent token-family ID and an `OFFLINE` session, so terminating their originating SSO/DIRECT session cannot revoke them. The termination event carries the session type; the dispatcher returns without queueing a back-channel logout for `OFFLINE` sessions. This implements Back-Channel Logout §2.7's recommendation that refresh tokens issued with `offline_access` normally SHOULD NOT be revoked on logout, while those issued without it SHOULD be.

### The dispatcher

The dispatcher is the one new runtime component. It turns a terminated session into deliveries and owns everything between the listener call and the HTTP request: queueing, worker scheduling, retry timing, the concurrency bound, and the shutdown drain. Its shape follows the decision recorded in [#5258](https://github.com/thunder-id/thunderid/discussions/5258) section 3 and alternative A1: in-process, asynchronous, bounded, with no persistence and nothing shared between replicas.

**Parts.**

| Part | Role |
|---|---|
| Termination event | What the listener receives: session id, subject id, participant list, the reason (`sign_out`, `subject_revocation`, `session_revocation`, `application_removed`, `application_suspended`, or `grant_revoked`), whether the session is one of several one call ended (bulk), and, from a revocation, a recorder the listener reports to before it returns. Copied, never referenced, so the caller's data is not shared with a goroutine |
| Intake queue | A bounded channel of terminations, each holding the jobs for the applications to deliver to, sized by `queue_size`. The listener offers to it without blocking, and a termination with nothing to deliver takes no place on it. A bulk termination doesn't use it |
| Backlog | The bulk terminations, in the order they arrive, and their jobs coming back from a wait. The workers take from it only when the intake queue and the retry queue are empty and a permit is free, and a worker puts back the jobs of a bulk termination it hasn't launched when a sign-out or a retry is waiting, or every permit is taken, so a bulk call holds a worker a sign-out needs for one client read at most, and never takes its place. It isn't bounded by `queue_size`: each bulk termination, and each of its jobs, is in it at most once at a time |
| Worker pool | A fixed set of goroutines that take terminations off the queue, and off the backlog once the queues are empty, and run their jobs' deliveries |
| Job | One participating application of one event: application id, session id, subject id, the attempt number, and the time the next attempt is due. The attempt number starts at 1 and goes up with each retry; once it reaches `max_attempts` the job is not retried again, and it is recorded on every outcome as `attempt_number`. The dispatcher's unit of work |
| Retry scheduler | Holds jobs whose next attempt is not yet due and hands them back when it is: a bulk job to the backlog, any other to the retry queue. A waiting job never occupies a worker |
| In-flight bound | A semaphore of `max_in_flight` permits, held for the duration of one HTTP attempt, shared by the whole dispatcher. Each relying party may hold at most a quarter of them, and at least one, so an endpoint that hangs cannot hold every permit while healthy ones wait; a job over its relying party's share waits on a timer for `retry_delay` without using an attempt or holding a worker. A bulk job takes only a free permit: with every permit taken it goes back to the backlog, a sign-out waiting for a permit gets the next one released, and each permit released wakes a worker for the backlog |
| Logout token builder and delivery client | Build the logout token ([The logout token](#the-logout-token)) and perform one attempt ([Delivery](#delivery)) |

**Data flow.**

```mermaid
flowchart LR
    L["listener<br/>OnTerminated(event)<br/>a revocation resolves each participant's profile"] -->|"revocation: no URI"| SKIP["skip, audit not_supported<br/>report not_supported"]
    L -->|"revocation: client gone"| CNF["record failed: client_not_found<br/>report failed"]
    L -->|"sign-out, or URI or read error"| J["one job per participating application"]
    J -->|"not bulk: non-blocking offer<br/>report requested"| Q["intake queue<br/>queue_size"]
    J -->|"bulk<br/>report requested"| B["backlog<br/>at Stop: record failed: shutdown"]
    J -->|"queue full, not bulk"| DROP["record failed: queue_full<br/>report failed"]
    Q --> W["worker<br/>resolve each profile<br/>no URI: skip, audit not_supported"]
    B -->|"once the queues are empty"| W
    W --> S["in-flight permit<br/>max_in_flight"]
    S --> A["attempt: resolve the profile again after a failed read,<br/>mint token, POST, classify"]
    A -->|"200 or 204"| OK["record delivered"]
    A -->|"retryable, attempts left"| R["retry scheduler<br/>due = now + backoff or Retry-After"]
    R -->|"due, not bulk"| S
    R -->|"due, bulk"| B
    A -->|"terminal, or attempts exhausted"| F["record failed: rejected, unreachable, server_error"]
```

**Lifecycle.**

1. **Construction** happens at the composition root once the JWT and JWE services, the actor provider, the observability service, and configuration exist. The session service is built earlier than the actor provider, so the dispatcher is registered afterwards through the termination topic's hook, which the session service's initialiser returned, the same two-phase wiring the consent enforcer already uses.
2. **Start** launches the workers and the retry scheduler with a context the dispatcher owns. It is skipped when the process is the bootstrap one-shot, which never serves requests and never runs graceful shutdown.
3. **Stop** runs during graceful shutdown, before the observability service shuts down, so the final outcome events still have a subscriber. It stops accepting new work, lets in-flight attempts finish, and returns when they are done or when its own deadline passes. The server's whole shutdown has one shared five-second budget covering HTTP drain, services, database, and cache, so the dispatcher self-imposes a budget of about two seconds rather than consuming the whole window. Queued events and retries still pending at that point, and bulk terminations still in the backlog, are recorded with reason `shutdown` and abandoned; recording takes longer the more the backlog holds, so a large backlog keeps Stop past its budget. The intake channel is never closed, because a request still in flight during shutdown can call the listener, and a send on a closed channel panics; a separate stop signal tells the workers to stop taking work.

**Context handling.** The listener runs on the terminating request's goroutine, and that request's context is cancelled the moment its response is written. The session service therefore hands the listener a context that keeps the request's values but not its cancellation. The dispatcher still does not hold that context across goroutines: each job carries the request's trace id, and a worker builds a fresh detached context carrying that id, so outcome events and logs correlate with the logout that caused them while outliving it. This is the pattern the observability publisher already uses for detached work.

**Why a revocation resolves in the listener.** A revocation through the session management API reports to its caller, for each application, whether a sign-out request was queued, the application takes none, or the request couldn't be queued, as the [session management specification](../sso-session-management/spec.md) describes. Only the listener can tell, so for a revocation, the one termination that carries a recorder, it resolves each participant's OAuth profile by application id through the actor provider, which covers applications and agents alike, before it offers the deliveries to the queue, and records the outcome on the event's recorder. The revocation pays the reads of each participating application's client, bounded by `request_timeout` for each revoked session, so revoking several sessions on a stalled store can wait that long for each. It waits on nothing outbound, and an application with nothing to deliver to takes no place on the queue. The queued job keeps the profile only so a dropped delivery can record its `client_id`: the worker reads it again before the first attempt, so a registration removed meanwhile gets no delivery, and a failed read in the listener doesn't drop the delivery. Every other termination, such as a sign-out, reports nothing, so the listener queues each application as it is and the worker resolves its profile: the terminating request reads nothing.

**Why bulk terminations have a backlog.** Ending all of a subject's sessions notifies once per session, so a subject with more live sessions than `queue_size` holds would overflow the queue on its own, and the applications behind the dropped terminations would never hear the subject signed out ([#7061](https://github.com/thunder-id/thunderid/issues/7061)). The session service marks each termination of a call that ends several sessions at once as bulk: `TerminateBySubject`, the bulk revocation of the session management API (`DELETE /sessions?userId=` and `DELETE /users/me/sessions`), and the removal or suspension of an application. The listener hands a bulk termination to the backlog instead of the queue and returns, so the terminating request never waits on the dispatcher, as the event-listener contract asks, and the termination is never dropped for want of room. The workers take from the backlog only when the intake and retry queues are empty, so the queue's room stays with sign-outs and single revocations: a bulk call can't take a place a sign-out needs, however many sessions it ends. A bulk job that has to wait, for a retry or for its relying party's share of `max_in_flight`, comes back to the backlog too, so it doesn't take a sign-out's turn on the retry queue either. The backlog isn't bounded by `queue_size`, but each bulk termination, and each of its jobs, is in it at most once at a time, and the database held that session a moment before. Stop records what the backlog still holds with reason `shutdown`. A sign-out or the revocation of one session ends one session, so it keeps the non-blocking offer, and a full queue still drops it.

**Retry without parking a worker.** A retryable outcome computes the next due time, `retry_delay` doubled per attempt, or a `Retry-After` bounded by the longest wait of that schedule, and hands the job to the scheduler. The worker moves on immediately. If waits were slept inside the worker, a few slow relying parties would idle the whole pool during a subject-wide revocation. The scheduler selects on the dispatcher's context as well as its timers, so shutdown abandons pending waits instead of sleeping through them.

**Invariants.**

- The listener waits on nothing outbound and never returns an error to the terminating request: for a revocation it reads each participant's profile first, and it never waits on the queue. A bulk termination goes to the backlog, a full queue drops any other termination and records it, and Stop drops what the queue and the backlog still hold; a panic is recovered by the session service.
- `queue_size` bounds the intake queue, in terminations, each holding at most its participant count in jobs. Each bulk termination, and each of its jobs, is in the backlog at most once at a time. A job a worker has taken can wait on a timer while its application is at its share of `max_in_flight`, which `queue_size` doesn't bound. Nothing is persisted.
- A job is held by exactly one goroutine at any time: a worker during an attempt, the scheduler between attempts.
- Attempts for one participant are sequential and carry an increasing attempt number. There is no ordering across participants or across sessions, and none is needed.
- Every job ends in exactly one terminal record: delivered, or failed with one of the reason codes in [Delivery outcomes and observability](#delivery-outcomes-and-observability). Skipping a participant with no URI is the one outcome with no observability event, because there was nothing to attempt; the audit trail records it as `not_supported`. A revocation reports it as `not_supported`, or as `requested` when the URI was removed after the listener read it.
- Every participating application of a terminated session ends in one audit event, delivered, failed, or not supported, unless a hard kill stops the server first or the event bus drops it: while the audit sink's queue is full, the bus drops audit events, and it logs a warning when it starts to.
- Each replica delivers only for terminations its own process handled. There is no shared queue, no lease, and no coordination, which is what alternative A1 in [#5258](https://github.com/thunder-id/thunderid/discussions/5258) traded the delivery table for.

**Failure by stage.**

| Stage | Failure | Outcome |
|---|---|---|
| Resolve | Profile read error | The delivery is queued without the profile, and the worker reads it again before the first attempt; retried like a transient error, terminal after `max_attempts` as `server_error`. Reported `requested` |
| Resolve | Client deleted | That participant recorded `client_not_found` and reported `failed`; the others proceed |
| Resolve | No back-channel logout URI | Skipped, no observability event, audited `not_supported`. Reported `not_supported` |
| Enqueue | Bulk termination | Goes to the backlog, whatever the queue holds, and is reported `requested`. One still in the backlog when Stop gives up on it is dropped as `shutdown` |
| Enqueue | Queue full, any other termination | Termination dropped, logout unaffected. A revocation records each participant it would have delivered to as `queue_full` and reports it `failed`, leaving out those without a URI. A sign-out's participants were never resolved, so each is recorded, with or without a URI |
| Mint | Signing or encryption error | Attempt counted as failed; retried like a transient error, then `server_error` |
| Send | Connection error, timeout, 5xx, 429 | Retried per [Delivery](#delivery); terminal after `max_attempts` as `unreachable` or `server_error` |
| Send | Any other status, including a 2xx other than 200 and 204, any 3xx and any other 4xx | Terminal immediately, `rejected` |
| Send | Host resolves to a private address while `server.allow_private_addresses` is false | Terminal immediately, `private_address` |
| Record | Observability publisher unavailable | A failed delivery's warning log line still carries the outcome; successful deliveries are then visible only at debug level |
| Shutdown | Deadline reached with work pending | Pending jobs recorded `shutdown` and abandoned |

### Delivery

This section covers one delivery attempt. How attempts are scheduled, bounded, retried, and drained is in [The dispatcher](#the-dispatcher).

Each participant's OAuth profile is resolved by application id: by the listener when a session is revoked, and otherwise by the worker before the first attempt. A participant with no registered back-channel logout URI is skipped silently, and this is not an error. A participant whose client configuration has been deleted since the logout is recorded as failed with reason `client_not_found`. A failed read is not taken as a deletion: a failed read in the listener still queues the delivery. The worker reads the profile before the first attempt in every case, so it follows the registration as it stands then, and it retries a failed read like a failed attempt. [The dispatcher](#the-dispatcher) explains why a revocation resolves in the listener. Then a worker:

1. Delivers to the queued participants concurrently, bounded by a global in-flight limit, so a subject-wide revocation across many sessions cannot open unbounded connections.
2. Per delivery, mints a logout token, POSTs it, and classifies the response.

The delivery request:

- A POST to the registered URI, with content type `application/x-www-form-urlencoded` and a body carrying a single `logout_token` parameter.
- A redirect policy that never follows a 3xx. Following one would turn the POST into a GET at a host the client did not register.
- While `server.allow_private_addresses` is false, which is the default, the connection goes through the SSRF-safe dialer: it resolves the host, refuses any loopback, link-local, private (RFC 1918 and IPv6 unique-local), shared (`100.64.0.0/10`), "this network" (`0.0.0.0/8`), IETF protocol assignment (`192.0.0.0/24`), benchmarking (`198.18.0.0/15`), multicast, reserved (`240.0.0.0/4`, including `255.255.255.255`), local-use NAT64 (`64:ff9b:1::/48`) or unspecified address, or a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`) address that embeds one of those IPv4 addresses, and connects to the address it checked, so a hostname that resolves to a private address, or changes its answer after registration, is refused. The refusal is terminal and recorded with reason `private_address`, so the cause is visible. With it set to true, any registered host is dialled. The residual risk of that choice is in [threat-model.md](threat-model.md).
- One timeout per attempt, from `request_timeout`. The response body is drained up to a small cap and discarded, so a hostile endpoint cannot return an unbounded body and only the status code influences behaviour.

Response classification:

| Response | Outcome |
|---|---|
| 200, 204 | Delivered |
| Connection error, timeout, 5xx | Retryable. The next attempt waits `retry_delay` doubled per attempt. After `max_attempts`, failed with reason `unreachable` or `server_error` |
| 429 | Retryable. A parseable `Retry-After`, in either form RFC 9110 section 10.2.3 defines (delay-seconds or an HTTP date), sets the wait, bounded by the longest wait of the backoff schedule, `retry_delay` doubled `max_attempts` minus two times; otherwise the backoff schedule applies. Section 2.5 asks the OP to delay retransmission by an appropriate amount, and `Retry-After` is the relying party stating it. The bound keeps a hostile or misconfigured value from holding a delivery for longer than ThunderID would have waited anyway |
| Any other status, including a 2xx other than 200 and 204, any 3xx and any other 4xx | Failed immediately with reason `rejected`. Section 2.8 requires 200 for a successful logout, so a 201 or 202 does not confirm one. Retrying a misconfigured or decommissioned endpoint only delays the record |

A fresh token is minted per attempt, so a retry that lands after the previous token expired is still valid, a key rotation between attempts does not matter, and a relying party tracking token identifiers does not reject the retry as a replay.

**Shutdown.** The dispatcher stops as part of the server's graceful shutdown. It stops accepting new events, though the intake channel itself is never closed (see Lifecycle), lets workers finish queued and in-flight deliveries, and returns when they are done or when the shutdown deadline expires. Anything abandoned at the deadline is recorded as failed with reason `shutdown`. A hard kill loses pending deliveries with no record, which is accepted: the outcome for those sessions is the behaviour that exists today, bounded by each relying party's own session lifetime.

**Ordering with the post-logout redirect.** ThunderID does not wait for any notification before redirecting. This deviates from RP-Initiated Logout 1.0, whose section 2 says the initiating relying party "is to be included in these notifications before the post-logout redirection is performed" and whose section 3 says the redirection "is performed after the OP has finished notifying the RPs". Neither sentence carries an RFC 2119 keyword. The session is already terminated when the first byte is sent, so a wait would buy the user nothing, and a slow or hung initiator would hold the user on the logout page for up to one request timeout. The initiating relying party has already cleared its own session before calling the end session endpoint, so the notification it receives is confirmatory, and the browser can reach the post-logout URI before that notification is processed. Dispatch usually reaches the initiator first, but that is a race rather than a property: under a queue backlog it can lose, and a dropped event is never sent. Keycloak and Duende IdentityServer wait for the back-channel POSTs, bounded by a timeout, before the redirect reaches the user; Ory Hydra does not, and this design takes Hydra's position.

### The logout token

The existing JWT generation service supplies everything needed, so no new signing primitive is introduced. It already requires an audience, mints a unique token identifier, sets the issuer and the time claims, and honours a caller-supplied token type and algorithm.

| Claim or header | Value |
|---|---|
| `iss` | The issuer resolved for that client, the same one its ID tokens carry |
| `aud` | The client id of the single participating application this token is for |
| `sub` | The subject id, the same value that client's ID tokens carry |
| `sid` | The identifier of the terminated session |
| `events` | One member, `http://schemas.openid.net/event/backchannel-logout`, with an empty object value |
| `jti` | Unique per token, so a relying party can detect replay |
| `iat`, `exp` | Issued at, and an expiry from `token_validity_period` |
| `nonce` | MUST be absent |
| `typ` | `logout+jwt` |
| Signing algorithm | The same one resolved for that client's ID tokens |

Points that follow from those values:

- A client that chose its own ID token signing algorithm receives logout tokens it can verify with the key it already trusts.
- `sub` and `sid` are both always sent. Every terminated session has an identifier, so there is never a token without one.
- The absence of `nonce` is asserted by a test rather than trusted to inspection. The specification forbids the claim precisely so a relying party cannot mistake a logout token for an ID token.
- The token type distinguishes a logout token from an ID token. The ID token hint check on the end session endpoint accepts only plain JWTs, so a logout token captured at a relying party cannot be replayed as a hint. Token exchange MUST likewise reject a subject token whose type is `logout+jwt`, as it already rejects ID-JAG assertions, and access and refresh token validation reject it on type, so a logout token is accepted nowhere ThunderID expects another kind of token.
- Default validity is 120 seconds, the maximum the specification recommends.
- If the client negotiated ID token encryption, the signed token goes through the same JWE step the ID token path applies, with one addition. Section 2.4 says an encrypted logout token SHOULD replicate `iss` in the JWE header, and the encryption service today writes only the algorithm, encryption, key id, content type, and key-agreement headers. It gains the ability to carry one extra header, and the logout token builder passes the issuer through it. The ID token path is unchanged. The specification says a relying party that negotiated encryption should reject an unencrypted logout token, so signing only would break exactly those clients.

### Client configuration

One registration parameter joins the OAuth client configuration, beside the post-logout redirect URIs.

| Parameter | Management API and Console name | DCR name | Behaviour |
|---|---|---|---|
| Back-channel logout URI | `backchannelLogoutUri` | `backchannel_logout_uri` | Where notifications are POSTed. Empty means the application is not notified |

Every configuration path that carries the post-logout redirect URIs today MUST carry the back-channel logout URI: the inbound client service, the application service, handler, and declarative resource, the configuration importer, the agent service, and the actor provider. A profile stored before this feature shipped MUST read back with an empty URI rather than as absent or invalid.

Validation runs on every path, beside the existing redirect URI validation, and on every write of the profile, create and update alike. The whole profile is checked together, so a later change, such as turning a confidential client public while it keeps an `http` URI, is rejected rather than leaving a URI that no longer meets the rules. Delivery does not re-check the scheme; it re-checks only the address, through the SSRF-safe dialer while `server.allow_private_addresses` is false, which also covers a URI stored before an operator turned the guard on:

| Rule | Behaviour |
|---|---|
| Empty | Valid. The application is not notified |
| Parse | MUST parse as an absolute URI with a scheme and a host |
| Userinfo | MUST be rejected. Section 2.2 allows port, path and query only, and credentials in the URI would be sent as basic authentication on every delivery |
| Fragment | MUST be rejected, including an empty fragment |
| Wildcard | Any `*` anywhere MUST be rejected. This is a URI ThunderID dials, so a wildcard is either meaningless or a request to post tokens at a host the client did not pin |
| Scheme | MUST be `https` or `http`. Plain `http` is accepted only for a confidential client, so a public client, which Dynamic Client Registration derives from a token endpoint authentication method of `none`, MUST register `https` |
| Host | By default, `localhost`, `*.localhost`, and IP literals the SSRF-safe dialer refuses (see [Delivery](#delivery)) MUST be rejected. Setting `server.allow_private_addresses` to true accepts any host, for relying parties on internal networks and local development |

The scheme rule is the condition section 2.2 attaches to `http`: the client type must be confidential and the OP must allow it. The confidential half is enforced at registration and the OP half is a project decision. A back-channel endpoint implies a server component, so the restriction costs public clients nothing real. Plain HTTP exists so that confidential relying parties on internal networks and local development setups can receive notifications, and the guide recommends HTTPS for anything outside a private network. Private hosts are refused by default, as the JWKS URI's are, so a deployment that never reads the documentation, including one that enables insecure Dynamic Client Registration, cannot be made to post to an internal address. Deployments whose relying parties sit on internal networks set `server.allow_private_addresses` to true.

A dedicated validation error is raised for a rejected URI and translated in both the application and the agent service, with defaults in the core locale.

**Why the session-required parameter is not accepted.** The specification defines `backchannel_logout_session_required` so a relying party can say it acts only on logout tokens that carry `sid`. ThunderID puts `sid` in every logout token, and advertises `backchannel_logout_session_supported`, so the parameter could never change what is delivered. It is therefore not stored or echoed. RFC 7591 section 2 requires a server to ignore client metadata it does not support, and the registration endpoint does, so relying party libraries that send it still register.

**Dynamic Client Registration** accepts and echoes `backchannel_logout_uri` under the name the specification defines, copying it beside the post-logout redirect URIs in both directions, on registration, update, and the client configuration read. Registration delegates validation to application creation, so the rules above apply unchanged, and a rejected URI surfaces as `invalid_client_metadata`.

### Discovery metadata

Two boolean fields join the OIDC provider metadata: `backchannel_logout_supported` and `backchannel_logout_session_supported`. Both are always present rather than omitted when false, because the specification defines their default as false and an explicit false is the honest advertisement.

Both are set from the back-channel enablement flag alone, not from whether the logout endpoint is enabled. Sessions also end without that endpoint, such as on subject revocation, so delivery and the flags depend only on the back-channel flag. Session identifier issuance is unconditional, so `backchannel_logout_session_supported` is true whenever delivery is.

### Delivery outcomes and observability

Every participant with a registered back-channel logout URI ends in exactly one event, delivered or failed, unless its URI is removed before the first attempt, which then sends nothing, published through the existing observability publisher the way token revocation publishes `TOKEN_REVOKED`. A dropped revocation records a failed event for each participant it would have delivered to, with its `client_id` unless that participant's profile read failed. A dropped sign-out records every participant, unresolved, so without a `client_id` and including those without a URI. These are observability events: emitted best-effort to the configured subscribers, not a durable audit trail. The audit capability proposed in [#5438](https://github.com/thunder-id/thunderid/issues/5438) can take the two event types below as inputs without any change on the delivery side, since they already carry the identifiers an audit record needs and nothing they must not.

| Event | When | Data |
|---|---|---|
| `BACKCHANNEL_LOGOUT_DELIVERED` | 200 or 204 received | `client_id`, `app_id`, `session_id`, `attempt_number`, `http_status`, `duration_ms` |
| `BACKCHANNEL_LOGOUT_FAILED` | Terminal failure | The same, plus `error` as a reason code |

`http_status` is `0` when no response was received: a connection error, a timeout, a refused private address, a failed profile read, or a drop. The failed event and the warning log line carry the same value.

The reason codes are `unreachable`, `server_error`, `rejected`, `private_address`, `client_not_found`, `queue_full`, and `shutdown`.

- A delivery that fails also writes one structured warning log line with the same fields and the cause, so a failure is on record without an observability sink configured. A termination dropped for `queue_full` or `shutdown` writes one warning for the whole termination rather than one per participant. Retries and successful deliveries are logged only at debug level, because the event already records them.
- Nothing records the token, the URI's query string, request or response bodies, or subject attributes. The subject identifier is not among the recorded fields.
- The session identifier is recorded deliberately. Issue #5233 asks that delivery failures be handled without exposing session information, and the reading applied here is that the opaque session identifier is what makes a failed delivery traceable to the session it belonged to, while the material worth protecting is the token, the credentials, and the user's attributes. The identifier confers nothing: the session management API's revoke routes take it to name a session, but only a caller already allowed to revoke that session can. [threat-model.md](threat-model.md) covers the privacy consequence.

**Audit trail.** Each participating application of a terminated session also ends in one audit event, `session.participant.notify`, published under the terminating request's trace id and naming the session as its target, so it joins the session's own `session.terminate` events, which the [session tracking specification](../session-tracking/spec.md) defines. Its details carry the termination's `trigger`, the application as `participant`, and `notification`: `delivered`, `failed`, with the failure's reason code as the outcome's reason, or `not_supported` for an application with no URI, which gets no observability event. A termination dropped before a worker reads its applications' clients, for a full queue or at shutdown, records each of them as `failed`, one with no URI included. `channel` is `backchannel_logout` unless the application takes no request. The deployment is the actor. It records no subject, URI, token or body, so it adds nothing the observability events above don't already carry. With back-channel logout turned off, the back-channel package registers a stand-in listener in place of the dispatcher, which writes the event as `not_supported` for each application once the session ends. Like every audit event, it goes through the event bus, which drops audit events while the audit sink's queue is full, and logs a warning when it starts to, so the trail is best effort.

### Data model

This feature adds no table and no column. The SSO session, session participant, session context, and OAuth inbound profile tables are reused, and the cleanup procedures are untouched.

- The session participant table is already keyed by session identifier and already records the application id, which makes it the notification set without modification. A later, separate change added the organization unit the application signed in under (`OU_ID`, part of the key), so an application signed in under several units has a row and a token family for each; termination revokes every family, and the dispatcher notifies each application once.
- The registration parameter needs no DDL. The OAuth profile is persisted as a single JSON column, so existing rows read back with the parameter absent, which is the correct default.
- The only semantic change is that the session identifier becomes a value published as `sid`, and the comments that describe it as never exposed to clients are updated to say so.

### API

No new endpoints.

| Specification | Change |
|---|---|
| `api/application.yaml` | `backchannelLogoutUri` on the OAuth application configuration schemas, beside `postLogoutRedirectUris`. `postLogoutRedirectUris` is accepted today but missing from both schemas, and is added at the same time |
| `api/agent.yaml` | `backchannelLogoutUri` on the agent OAuth configuration schema, with the same `postLogoutRedirectUris` gap closed |
| `api/oauth2.yaml` | `backchannel_logout_uri` on the registration request and response schemas, with the same pre-existing gap for `post_logout_redirect_uris` closed |
| `api/discovery.yaml` | The two metadata booleans, beside `end_session_endpoint` |

Error codes, in the existing application error envelope:

A rejected URI returns the existing invalid OAuth configuration error, `APP-1024` (`error.applicationservice.invalid_oauth_configuration`), with a description naming the rule that failed:

| Description key | Default message |
|---|---|
| `error.applicationservice.invalid_backchannel_logout_uri_description` | Backchannel logout URI must be an absolute http or https URL without userinfo, a fragment or a wildcard |
| `error.applicationservice.backchannel_logout_uri_requires_https_description` | Backchannel logout URI must use https for a public client |
| `error.applicationservice.backchannel_logout_uri_private_host_description` | Backchannel logout URI must not name a loopback, link-local or private address |

The agent service returns `AGT-1021` (`error.agentservice.invalid_oauth_configuration`) with `error.agentservice.*` twins of the three descriptions. Agents are OAuth clients that run a login flow, and when that flow has a session step the agent is recorded as a session participant exactly like an application, with its own token family. The agent API therefore carries the back-channel logout URI as a live setting, validated the same way, and the agent Console surfaces it beside the application field. Agent-initiated sign-out through the end session endpoint already works: the agent receives the default sign-out flow, accepts an explicit one, and validates any post-logout redirect URI against its own registered list.

### UI

Console only. The field sits on the application edit page, under Advanced settings, in the OAuth 2 configuration section, directly after the post-logout redirect URIs block and gated by the same condition. The agent edit page gets the same field in its OAuth 2 configuration section, since an agent is a session participant and a notification target in its own right.

```text
┌─ OAuth 2 Configuration ─────────────────────────────────────────────┐
│                                                                     │
│  Post-Logout Redirect URIs                                          │
│  ┌──────────────────────────────────────────────────┐ ┌────┐        │
│  │ https://app.example.com/signed-out               │ │ 🗑 │        │
│  └──────────────────────────────────────────────────┘ └────┘        │
│  [ + Add URI ]                                                      │
│                                                                     │
│  Back-Channel Logout URI                                            │
│  ThunderID posts a signed logout token here when a session this     │
│  application joined ends. Leave empty to disable.                   │
│  ┌──────────────────────────────────────────────────────────┐       │
│  │ https://app.example.com/backchannel-logout               │       │
│  └──────────────────────────────────────────────────────────┘       │
│                                                                     │
└─────────────────────────────────────────────────────────────────────┘
```

- A single text field, not a list. The specification registers one URI. The existing redirect URI field is the styling reference.
- Validation runs inline on blur and joins the section's existing validation contract. Server errors are surfaced through the error catalog, never as raw server text.
- The Console's OAuth application model and the post-logout group in its locale file gain the new field and its labels.
- The create wizard is unchanged. This is an integration detail configured after the application exists.
- There is no delivery status view. Outcomes are observable as events and logs.

### Configuration

The existing logout configuration block is extended. Every key is deployment level.

```yaml
oauth:
  logout:
    enabled: true
    backchannel:
      enabled: true                  # kill switch; also drives the discovery flags
      token_validity_period: 120     # seconds
      request_timeout: 5             # seconds per attempt, at most 30
      max_attempts: 3                # 1 means no retry, at most 10
      retry_delay: 2                 # seconds, doubles per attempt, at most 60
      max_in_flight: 16              # concurrent deliveries across the dispatcher
      queue_size: 1024               # pending termination events before drops are recorded; bulk ones use the backlog
```

| Key | Default | Notes |
|---|---|---|
| `enabled` | `true` | Follows the existing convention that lets an explicit false in the deployment file override the default. Also drives both discovery flags |
| `token_validity_period` | 120 | Seconds. The maximum the specification recommends |
| `request_timeout` | 5 | Seconds, per attempt, and for each revoked session's client reads. At most 30 |
| `max_attempts` | 3 | 1 disables retry. At most 10 |
| `retry_delay` | 2 | Seconds, doubled per attempt. At most 60 |
| `max_in_flight` | 16 | Concurrent deliveries across the dispatcher |
| `queue_size` | 1024 | Pending termination events before a further one is dropped and recorded. A bulk termination goes to the backlog instead |
| `server.allow_private_addresses` | `false` | Server-wide, not a back-channel key. Off, back-channel logout URIs naming `localhost` or an IP literal the SSRF-safe dialer refuses (see [Delivery](#delivery)) are rejected, and delivery dials through the SSRF-safe dialer, so a hostname resolving to a private address is refused at connect time and recorded with a reason that says so. Off by default so a deployment is safe without reading the documentation, including one that enables `oauth.dcr.insecure`. Deployments whose relying parties sit on internal networks, and local development, turn it on; the guide says so prominently. It is the same setting that guards the server's other calls to administrator-configured destinations |

While back-channel logout is enabled, every numeric key must be positive, and `request_timeout`, `max_attempts`, and `retry_delay` must not exceed the bounds above. The server checks this at startup and refuses to start otherwise. The bounds exist because the retry wait doubles per attempt: without them, a large `max_attempts` or `retry_delay` overflows the wait to zero or less and the remaining attempts fire back to back. At the bounds the longest wait is 60 seconds doubled eight times, about 4.3 hours.

Back-channel logout is enabled by default because registering a URI is itself the opt-in: delivery only happens to applications that have one, and upgrading starts no outbound traffic because no URI exists yet. Defaulting it off would hide the feature behind a second switch and advertise `backchannel_logout_supported: false` on every fresh install. The deployment flag remains the kill switch.

With the defaults, a delivery is settled within two waits, 2 and 4 seconds, plus at most three timeouts. A fresh token is minted per attempt, so the waits never outrun token validity, and the shutdown drain records anything still pending as `shutdown`.

## Requirements

### R1. Notify every participating relying party when a session ends

**Requirement:** As an end user signed in to several applications through ThunderID, I want signing out of one of them to sign me out of all of them, so that logout means what it says.

**Acceptance criteria:**

- **AC1.1:** Given a session with participants A, B, and C, each with a registered back-channel logout URI, when the session is terminated through the end session endpoint, then a logout token is POSTed to all three, including the initiator.
- **AC1.2:** Given a terminated session, when notifications are delivered, then each request is an HTTP POST with content type `application/x-www-form-urlencoded` and a single `logout_token` parameter.
- **AC1.3:** Given a session is terminated, when the notification is delivered, then it is sent directly from ThunderID to the endpoint with no browser interaction, and it succeeds with the user agent closed.
- **AC1.4:** Given an administrator revokes a subject's sessions, when the revocation commits, then every participant of every terminated session is notified.
- **AC1.5:** Given an application-native sign-out through the Flow API, when the session is terminated, then notification behaves exactly as it does for the end session endpoint.
- **AC1.6:** Given a participating application with no registered back-channel logout URI, when notifications are delivered, then that application is skipped, and the skip is not an error and produces no failure record. A sign-out dropped for `queue_full` or `shutdown` before it is expanded is the exception, since its participants are recorded without being resolved; a dropped revocation records only the applications it would have delivered to.
- **AC1.7:** Given the user's logout response, when notifications are dispatched, then dispatch is asynchronous with respect to that response and the post-logout redirect is not held for it.
- **AC1.8:** Given back-channel logout is disabled in configuration, when a session is terminated, then no notification is sent and no delivery event is recorded.
- **AC1.9:** Given an agent that is an OAuth client whose login flow has a session step, when a person signs in through it and the session is later terminated, then the agent is a participant of that session and is notified at its registered back-channel logout URI like any application.
- **AC1.10:** Given two nodes that terminate the same session at the same moment, when the terminations commit, then each participant is notified once, by the node whose delete removed the session.
- **AC1.11:** Given a session revoked through the session management API, when the revocation commits, then a notification is submitted for asynchronous delivery to each participant of the revoked session that AC1.12 reports `requested`, and none to the participants of a session kept with `excludeCurrent=true`.
- **AC1.12:** Given a session revoked through the session management API, when the listener handles the termination, then it records, before it returns, `requested` with the `backchannel_logout` channel for each application it queued a delivery for, including one whose profile read failed, `not_supported` for one with no registered URI or no OAuth client, and `failed` for one that no longer exists or whose delivery couldn't be queued.
- **AC1.13:** Given a session that ends by sign-out, when the listener handles the termination, then it reads no participant's profile and queues every application, and the worker resolves each profile before the first attempt.
- **AC1.14:** Given an application removed while it is the last participant of a session, when a sign-in of another application races the removal, then either the sign-in recorded its participant first, and the session continues, or it waits for the removal and finds the session gone. A session the removal ends is announced with the reason `application_removed`, naming no participant, and the removed application is not notified.
- **AC1.15:** Given an application that revokes a grant's token family through RFC 7009, when the grant's participant is the last of a direct session, then the session ends with the reason `grant_revoked` and no application is notified; and when the participant is in an SSO session, then it leaves, the session continues, and a later sign-out of the session sends the application no logout token unless it signed in through the session again.
- **AC1.16:** Given an application or agent with a registered back-channel logout URI that takes part in a session, when an administrator suspends it, then it is sent a logout token with that session's `sid`, its `session.participant.notify` event records the trigger `application_suspended`, and the session continues for the other participants without a notification. An owner suspending their own agent detaches nothing and sends no logout token.

### R2. A standards-compliant logout token

**Requirement:** As a relying party, I want a signed token I can verify and act on with a standard OpenID Connect library, so that integrating costs me no custom parsing.

**Acceptance criteria:**

- **AC2.1:** Given a notification, when the logout token is decoded, then it carries `iss`, `aud`, `iat`, `jti`, and an `events` member holding `http://schemas.openid.net/event/backchannel-logout` with an empty object value.
- **AC2.2:** Given a notification, when the logout token is decoded, then it carries both `sub` and `sid`.
- **AC2.3:** Given a notification, when the logout token is decoded, then it carries no `nonce` claim, asserted by a test rather than by inspection.
- **AC2.4:** Given a notification, when the logout token header is decoded, then its type is `logout+jwt`.
- **AC2.5:** Given a logout token, when it is presented to the end session endpoint as an ID token hint, or to token exchange as a subject token, then it is rejected.
- **AC2.6:** Given two notifications, when their `jti` claims are compared, then they differ, so a relying party can detect replay.
- **AC2.7:** Given a client with a configured ID token signing algorithm, when its logout token is verified, then the signature validates against ThunderID's published JWKS using that algorithm.
- **AC2.8:** Given a client that negotiated ID token encryption, when it receives a logout token, then the token is encrypted with the same JWE parameters its ID tokens use and its JWE header replicates `iss`.
- **AC2.9:** Given an ID token and a logout token built for the same subject and client, when their `sub` claims are compared, then both are the subject id.
- **AC2.10:** Given the default configuration, when a logout token is issued, then its lifetime is 120 seconds.

### R3. Session-scoped logout through `sid`

**Requirement:** As a relying party holding more than one session for a user, I want to know which session ended, so that I terminate that one and leave the others alone.

**Acceptance criteria:**

- **AC3.1:** Given a login through a flow containing a session step, when the ID token is decoded, then it carries `sid` equal to the SSO session's identifier.
- **AC3.2:** Given an ID token carrying `sid`, when the access token issued alongside it is decoded, then it carries no `sid`.
- **AC3.3:** Given a refresh token exchange, when the new ID token is decoded, then its `sid` equals the original.
- **AC3.4:** Given a session termination, when the logout token is decoded, then its `sid` matches the `sid` the relying party received in its ID token for that session.
- **AC3.5:** Given a relying party with two sessions for one user, when one of them is terminated, then only that session is named in a notification and the other stays active.
- **AC3.6:** Given a flow with no session step and session tracking off, on any grant, when the ID token is decoded, then it carries no `sid`.
- **AC3.7:** Given a replayed flow snapshot, when `sid` is published, then the value names the session in force rather than the one recorded in the snapshot.
- **AC3.8:** Given a session established before this feature shipped, when it is terminated, then the logout token still carries `sid`, because the value is the pre-existing session identifier.
- **AC3.9:** Given a CIBA request whose authentication flow has a session step, when the ID token is decoded, then its `sid` names the session that flow created and the CIBA client is recorded as a participant of it.

### R4. Configure a back-channel logout endpoint

**Requirement:** As an administrator or a registering client, I want to declare where notifications go, so that an application receives them without further coordination.

**Acceptance criteria:**

- **AC4.1:** Given an application, when the back-channel logout URI is set through the Console or the management API, then it is persisted and returned on read.
- **AC4.2:** Given a registration request carrying `backchannel_logout_uri`, when registration succeeds, then it is stored and echoed in the registration response. A request that also carries `backchannel_logout_session_required` registers successfully and the parameter is ignored. Reading the client configuration back through the registration endpoint returns it too.
- **AC4.3:** Given a URI that is relative, has no host, carries userinfo or a fragment, or contains a `*`, when it is submitted on any path, then it is rejected with `APP-1024` and `invalid_backchannel_logout_uri_description`, and Dynamic Client Registration maps that to `invalid_client_metadata`.
- **AC4.4:** Given a public client, when an `http` URI is submitted, then it is rejected with `backchannel_logout_uri_requires_https_description`. Given a confidential client, when an `http` URI is submitted, then it is accepted. Given a confidential client with an `http` URI, when it is updated to a public client without changing the URI, then the update is rejected and nothing is saved.
- **AC4.5:** Given a URI naming `localhost` or an address the SSRF-safe dialer refuses (any loopback, link-local, private (RFC 1918 and IPv6 unique-local), shared (`100.64.0.0/10`), "this network" (`0.0.0.0/8`), IETF protocol assignment (`192.0.0.0/24`), benchmarking (`198.18.0.0/15`), multicast, reserved (`240.0.0.0/4`, including `255.255.255.255`), local-use NAT64 (`64:ff9b:1::/48`) or unspecified address, or a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`) address that embeds one of those IPv4 addresses), when it is submitted with the default configuration, then it is rejected with `backchannel_logout_uri_private_host_description`; with `server.allow_private_addresses` set to true, it is accepted. With the key absent from configuration, it is rejected.
- **AC4.6:** Given an empty back-channel logout URI, when the profile is validated, then it is accepted and the application is not notified.
- **AC4.7:** Given an application profile stored before this feature shipped, when it is read, then the back-channel logout URI is empty rather than absent or invalid.
- **AC4.8:** Given any client, when a session is terminated, then the logout token delivered to it carries `sid`.
- **AC4.9:** Given the Console application edit page, when the OAuth 2 configuration section is rendered, then a single Back-Channel Logout URI field appears after the post-logout redirect block.

### R5. Advertise the capability

**Requirement:** As a relying party or a conformance tool, I want provider metadata to state whether back-channel logout is available, so that I can configure against it without trial and error.

**Acceptance criteria:**

- **AC5.1:** Given back-channel logout is enabled, whether or not the logout endpoint is, when the OIDC discovery document is fetched, then `backchannel_logout_supported` and `backchannel_logout_session_supported` are both `true`.
- **AC5.2:** Given back-channel logout is disabled, when the discovery document is fetched, then both flags are present and `false` rather than omitted.
- **AC5.3:** Given the discovery document, when the two flags are compared with delivery behaviour, then they match what the deployment will actually do.

### R6. A failing relying party affects nobody else

**Requirement:** As an operator, I want one unreachable application to cost nothing beyond its own notification, so that a logout never depends on the health of every registered endpoint.

**Acceptance criteria:**

- **AC6.1:** Given an endpoint that times out or returns 5xx, when the session is terminated, then the ThunderID session is still deleted and its token families still revoked.
- **AC6.2:** Given three participants where one endpoint fails, when notifications are delivered, then the other two are still delivered.
- **AC6.3:** Given an endpoint that never responds, when a delivery is attempted, then each attempt is bounded by `request_timeout` and the delivery settles after `max_attempts`.
- **AC6.4:** Given an endpoint returning 429 with a `Retry-After` larger than the longest wait of the backoff schedule, when the retry is scheduled, then the wait is bounded by that longest wait.
- **AC6.5:** Given an endpoint returning a 3xx, when the response is classified, then the redirect is not followed and the delivery fails immediately with reason `rejected`.
- **AC6.6:** Given an endpoint returning a large response body, when the response is handled, then the body is drained to a fixed cap, discarded without parsing, and only the status code influences behaviour.
- **AC6.7:** Given a subject-wide revocation across many sessions, when deliveries are dispatched, then concurrent deliveries never exceed `max_in_flight`.
- **AC6.8:** Given the dispatch queue is full, when a further termination occurs that isn't bulk, then the logout completes normally and the dropped event is recorded with reason `queue_full`.
- **AC6.9:** Given work in flight, when the server shuts down gracefully, then queued and in-flight deliveries are drained within the shutdown deadline and anything abandoned is recorded with reason `shutdown`.
- **AC6.10:** Given `server.allow_private_addresses` is false and a registered hostname resolves to an address the SSRF-safe dialer refuses (any loopback, link-local, private (RFC 1918 and IPv6 unique-local), shared (`100.64.0.0/10`), "this network" (`0.0.0.0/8`), IETF protocol assignment (`192.0.0.0/24`), benchmarking (`198.18.0.0/15`), multicast, reserved (`240.0.0.0/4`, including `255.255.255.255`), local-use NAT64 (`64:ff9b:1::/48`) or unspecified address, or a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`) address that embeds one of those IPv4 addresses), when a delivery is attempted, then no connection is made, the delivery is not retried, and it is recorded as failed with reason `private_address`.
- **AC6.11:** Given the listener panics, when the logout completes, then the panic is recovered and logged and the logout result is unaffected.
- **AC6.12:** Given the terminating transaction fails, when the operation returns, then no listener call is made and no notification is sent.
- **AC6.13:** Given more sessions than `queue_size` holds, when all of them end at once, through `TerminateBySubject`, the bulk revocation of the session management API or an application's removal or suspension, then every participant each termination names is notified: the bulk terminations go to the backlog, none is dropped for a full queue, and the terminating request doesn't wait for room.
- **AC6.14:** Given bulk terminations in the backlog, when the server shuts down and Stop gives up on it, then each is recorded and audited with reason `shutdown`.
- **AC6.15:** Given bulk terminations in the backlog, when a sign-out ends another session, then the sign-out is queued, and the workers take it before any bulk termination still in the backlog.
- **AC6.16:** Given a bulk job that waits for a retry or for its relying party's share of `max_in_flight`, when the wait ends, then the job goes back to the backlog, not the retry queue, and keeps its attempt number.
- **AC6.17:** Given a worker on a bulk termination, when a sign-out or a retry is waiting before its next job, or every permit of `max_in_flight` is taken, then the jobs it hasn't launched go back to the backlog instead of holding the worker, a sign-out waiting for a permit gets the next one released, and that release wakes a worker for the backlog.

### R7. Every delivery is recorded

**Requirement:** As a security officer or an incident responder, I want to know which applications were notified and which were not, so that I can tell where a session may still be live. The record is one observability event per participant with a registered URI, unless its URI is removed before the first attempt, or per participant for a dropped sign-out, a warning log line for each delivery that fails, and one audit event per participating application, best effort.

**Acceptance criteria:**

- **AC7.1:** Given a successful delivery, when the event stream is inspected, then one `BACKCHANNEL_LOGOUT_DELIVERED` event exists carrying `client_id`, `app_id`, `session_id`, `attempt_number`, `http_status`, and `duration_ms`.
- **AC7.2:** Given a terminal failure, when the event stream is inspected, then one `BACKCHANNEL_LOGOUT_FAILED` event exists with the same fields plus a reason code.
- **AC7.3:** Given a delivery that fails, when logs are inspected, then one structured warning line carries the same fields and the cause, so the failure is on record without an observability sink. Given a successful delivery, nothing is logged at the default level.
- **AC7.4:** Given any delivery attempt, when events and logs are inspected, then they contain no logout token, no URI query string, no request or response body, and no subject attribute.
- **AC7.5:** Given a dropped or abandoned event, when the event stream is inspected, then it is recorded as failed with `queue_full` or `shutdown` rather than passing silently.
- **AC7.6:** Given a terminated session, when the audit trail is inspected, then each participating application has one `session.participant.notify` event under the terminating request's trace id, naming the session, the application and the trigger, with `notification` `delivered`, `failed` with the reason code as its outcome's reason, or `not_supported`, and no subject, URI or token. With back-channel logout turned off, each has one, as `not_supported`. The event bus delivers it best effort: while the audit sink's queue is full, it drops audit events, and logs a warning when it starts to.

### R8. Documented for the relying party that has to act on it

**Requirement:** As a developer integrating an application, I want to know what arrives, how to validate it, and what ThunderID does when my endpoint fails, so that I can implement the receiving end correctly.

**Acceptance criteria:**

- **AC8.1:** Given the back-channel logout guide, when it is read, then it explains how to register an endpoint, what the logout token contains, and how to validate it, covering the signature, `iss`, `aud`, the token type, the `events` member, the absence of `nonce`, and `jti` for replay detection.
- **AC8.2:** Given the guide, when the failure behaviour it documents is compared with the implementation, then they match, including retry counts, timeouts, and which responses are treated as terminal.
- **AC8.3:** Given the guide, when the transport guidance is read, then it recommends HTTPS for any endpoint outside a private network and states that an endpoint should be idempotent under retry.
- **AC8.4:** Given the RP-Initiated Logout, Sessions, and Server Metadata pages, when they are read after this ships, then they reference back-channel logout and the new metadata.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-10-01 | Initial specification, from design discussion #5258. |
| 0.2 | 2026-10-02 | Aligned with the dispatcher as reviewed in #5608. |
| 0.3 | 2026-10-05 | Delivery and the discovery flags depend only on the back-channel flag, not on the logout endpoint, as reviewed in #5630. |
| 0.4 | 2026-10-26 | A 2xx other than 200 and 204 is classified as rejected, matching the dispatcher, as reviewed in #5777. |
| 0.5 | 2026-10-31 | Participants are recorded per application and organization unit; the dispatcher notifies each application once. |
| 0.6 | 2026-11-25 | `oauth.logout.backchannel.reject_private_addresses` is replaced by the server-wide `server.allow_private_addresses`, and the guard also refuses shared, multicast, reserved and NAT64 or 6to4 addresses. |
| 0.7 | 2026-11-26 | Both termination paths take the participants they notify from the rows their participant delete returns, and sign-out revokes the families of the same rows. |
| 0.8 | 2026-12-02 | Added the `session_revocation` reason and termination path, for sessions revoked through the session management API, with AC1.11. When a session is revoked, the listener resolves each participant's profile and records how it asked each application, so the revocation can return it, with AC1.12. Other terminations still queue every application and leave the reads to the worker, with AC1.13. The worker reads each profile before the first attempt. A dropped revocation records only the participants it would have delivered to. |
| 0.9 | 2026-12-03 | A bulk termination, from `TerminateBySubject`, the bulk revocation of the session management API or an application's removal, goes to a backlog the workers take from once the queues are empty, instead of being dropped for a full queue (#7061), with AC6.13 to AC6.15, and a bulk job that waits comes back to it, with AC6.16, as do the jobs a worker hasn't launched when a sign-out or a retry is waiting or every permit is taken, so a bulk call holds a worker a sign-out needs for one client read at most, with AC6.17. Each participating application's outcome is audited as `session.participant.notify`, including one with no URI, as `not_supported`, or as `failed` when its termination is dropped before its client is read, and every application while back-channel logout is turned off, through a stand-in listener, with AC7.6, best effort, as every audit event is. An application's removal notifies a sign-in that joined a session it ends, with AC1.14, and AC6.13 covers its terminations. It takes each session in a transaction of its own, locked before it takes the participant out, and it and `TerminateBySubject` notify no session that had already expired, judged on the row they delete. A bulk job whose first attempt was put off reads its client again in that attempt. |
| 0.10 | 2026-12-04 | An RFC 7009 revocation that revokes a direct session's last grant takes the revoking application's participant out, and ends the session. A sign-in records its participant under the session row's lock, so one that joins during a termination is no longer left unnotified, and one that finds the session gone, or expired while it waited for the lock, records nothing there. An application's removal and the revocation lock the session against every writer before its participant, so they can't deadlock with a rejoining sign-in or a second revocation of the grant, and a sign-in that races them either joined first, and the session continues while any participant is left, or finds it gone, so neither notifies one, with AC1.14. The revocation notifies no session that had already expired. An RFC 7009 revocation also takes its participant out of an SSO session, which continues, and which a later sign-out ends without telling the application, with AC1.15. |
| 0.11 | 2026-12-04 | A suspended application or agent is detached like a removed one and, since it keeps its registration, is sent a logout token for each session it left, audited with the trigger `application_suspended`, unless an owner suspended their own agent, with AC1.16. An application's removal or suspension takes out every participant it holds in a session, read under the session's lock. |
