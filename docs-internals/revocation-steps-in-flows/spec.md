# Revocation Steps in Flows Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** [threat-model.md](threat-model.md); issue [#7355](https://github.com/thunder-id/thunderid/issues/7355); design discussion [#7356](https://github.com/thunder-id/thunderid/discussions/7356); system flows that revoke [#6146](https://github.com/thunder-id/thunderid/issues/6146); a replaced credential revokes [#6633](https://github.com/thunder-id/thunderid/pull/6633); session revoke API [#7138](https://github.com/thunder-id/thunderid/pull/7138); an SSO session replays the attributes captured at sign-in [#5202](https://github.com/thunder-id/thunderid/issues/5202); verifying an email or mobile number when it changes [#5750](https://github.com/thunder-id/thunderid/issues/5750); revocation when a user attribute changes without a flow [#7304](https://github.com/thunder-id/thunderid/issues/7304) and [#7305](https://github.com/thunder-id/thunderid/discussions/7305); [Email and Mobile Attribute Verification Specification](../attribute-verification/spec.md); [Account Locks and Suspensions Specification](../account-lock-and-suspension/spec.md); [SSO Session Management Specification](../sso-session-management/spec.md)

## Summary

ThunderID revokes a user's tokens and ends their sessions for events the server decides: a deletion, a suspension, a replaced credential, or a removed role or group. Administrators and users can also end sessions on request through the sessions API. A flow can't revoke, because the two steps that do the work are limited:

- **They are accepted in two flow types only.** `CriteriaRevocationExecutor` (Revoke Tokens in the flow builder) and `SessionRevocationExecutor` (Revoke Sessions) can be placed only in `ADMINISTRATION` and `SYSTEM` flows.
- **They need a planning step.** Both act on a plan that a planning step prepares, and only those two flow types have such a step.
- **Revoke Sessions can't be used alone.** It ends sessions and revokes no token, so flow validation refuses it without Revoke Tokens.

A flow in which a user changes their email therefore can't end that user's sessions or revoke the tokens issued before the change. Deployments differ on whether such an event should sign a user out, so this specification makes the two steps usable where a flow author places them:

- **Four more flow types accept the steps:** `SELF`, `ADMIN_INITIATED`, `AUTHENTICATION` and `RECOVERY`.
- **Each step finds the user of the flow itself**, so these flows need no planning step.
- **The steps are independent there.** Revoke Sessions also revokes the tokens issued through the sessions it ends, so an author places either step or both.

A flow without the steps behaves exactly as it does today, and both steps keep their behavior in administration and system flows.

**Governing design decision:** a revocation step acts only on a subject the server established or authorized. That is the user the engine bound to a self flow from the caller's own access token, the user a sign-in authenticated, or the user a recovery step proved. In an administrator-initiated flow it is the user the flow was started for, once the server has checked that the administrator may act on that user. No other flow input names the subject.

**Delivery order:**

| Part | Delivers | Requirements |
|---|---|---|
| 1 | The two steps in `SELF` flows. It comes first, so a flow in which a signed-in user changes an attribute, such as their email, can revoke that user's tokens and end their sessions. | R1, R2 (AC2.1 to AC2.3), R5 for self flows |
| 2 | The two steps in `ADMIN_INITIATED` flows, for a change an administrator starts for a user. | R6, R5 for these flows |
| 3 | The two steps in `AUTHENTICATION` and `RECOVERY` flows. | R2 (AC2.4 to AC2.6), R3, R4, R5 for these flows |

Each part works without the later ones. Part 2 builds on part 1's record of how a flow's user was bound.

**In scope:**

- `CriteriaRevocationExecutor` in revoke mode, and `SessionRevocationExecutor`, in `SELF`, `ADMIN_INITIATED`, `AUTHENTICATION` and `RECOVERY` flows;
- flow validation, the executor catalog, the flow builder descriptions and the documentation.

**Out of scope:**

- the flow in which a user changes their email or mobile number, and the step that stores the new value. They are a separate feature ([#5750](https://github.com/thunder-id/thunderid/issues/5750) covers verifying the new value), and this specification makes the two steps usable in such a flow;
- revocation when an attribute is replaced without a flow, through the user API, SCIM or an import. It is proposed separately in [#7304](https://github.com/thunder-id/thunderid/issues/7304);
- a list of attributes on the steps themselves (see [When the steps run](#when-the-steps-run));
- the two steps in the other flow types. `REGISTRATION`, `USER_ONBOARDING` and `INVITATION` flows create a user, who has nothing to revoke yet. A `SIGNOUT` flow ends its session with its own step, and a `DEVICE_GRANT` or `CIBA` flow signs in through a sign-in flow it calls;
- "sign out of all devices" for users, which `DELETE /users/me/sessions` already provides;
- any change to the two steps in `ADMINISTRATION` and `SYSTEM` flows.

## Architecture

```mermaid
flowchart TB
    ACT["Step that stores<br/>an attribute, signs in<br/>or records proof"] --> RT["Revoke Tokens<br/>CriteriaRevocationExecutor"]
    ACT --> RS["Revoke Sessions<br/>SessionRevocationExecutor"]
    RT --> DENY[("Deny list")]
    RS --> DENY
    RS --> SESS[("Sessions")]
```

| Component | Role | Part |
|---|---|---|
| Flow author | Places the steps through the Console flow builder or the flow management API. | 1, 2, 3 |
| `CriteriaRevocationExecutor` (changed) | In `SELF`, `ADMIN_INITIATED`, `AUTHENTICATION` and `RECOVERY` flows it finds the flow's user itself and writes one subject criterion to the deny list. In an `ADMIN_INITIATED` flow it first checks that the administrator may act on that user. In `ADMINISTRATION` and `SYSTEM` flows it acts on a published plan, as today. | 1, 2, 3 |
| `SessionRevocationExecutor` (changed) | In the same four flow types it finds the flow's user itself, with the same checks, and ends that user's sessions the way the sessions API does, which also revokes the tokens issued through them. It needs no `CriteriaRevocationExecutor` there. In an `AUTHENTICATION` flow it keeps the session the execution is using. In `ADMINISTRATION` and `SYSTEM` flows it acts on a published plan, as today. | 1, 2, 3 |
| Flow engine (changed) | When it binds a user to a `SELF` or `ADMIN_INITIATED` execution, it records how the user was bound. | 1 |
| Session service (changed) | Offers the steps the path the sessions API uses to end a user's sessions. It ends each session, revokes the grants issued through it, and can leave one session out. | 1 |
| Flow validator and executor catalog (changed) | Accept the steps in the new flow types. The rule that pairs them stays for `ADMINISTRATION` and `SYSTEM` flows and does not apply in the new ones. | 1, 2, 3 |
| User service (changed) | Offers the two checks it runs before an administrator changes a user's credentials, without the write, so the steps can ask whether the administrator may act on a user. | 2 |
| Token validation and the resource server cache (unchanged) | Refuse what the deny list covers. Introspection reflects a revocation at once, and resource servers follow at the cache's next successful reload. | |

Existing seams this feature reuses:

- the deny list and the revocation service that writes it, with one row for each criterion type and value;
- the user the engine binds to a `SELF` or `ADMIN_INITIATED` flow at its start (`NodeContext.GetBoundSubject`), which executors read and can't change;
- the check for a delegated token (`security.IsDelegated`), which the sessions API and the self credential update already apply;
- the two checks the user service runs before an administrator changes a user's credentials (`checkCredentialWrite`): the update permission in the user's organization unit, and control of the user, which needs every permission the user holds;
- the authority an administrator-initiated flow runs with: the administrator's own token, or the permissions that administrator still holds when the user continues the flow without one;
- the recorded proof of a recovery flow (`RuntimeKeyProvenSubject`), which `CredentialSetter` writes after a credential write and the recovery unlock step already reads;
- `revokeBySubject` in the session service, which `DELETE /sessions` uses: it ends a user's live sessions, revokes the token families of their participants in the same transaction, and takes a session to leave out;
- the companion rule in the flow validator, which stays for administration and system flows: `SessionRevocationExecutor` needs `CriteriaRevocationExecutor` beside it in revoke mode, and a system flow also accepts it in `advance_cutoff` mode.

## Detailed design

An author places `CriteriaRevocationExecutor` in revoke mode, `SessionRevocationExecutor`, or both, in any order. The four new flow types have no planning step. Each step finds the flow's user itself, so neither reads a plan and neither needs the other.

### What each step revokes

| Steps in the flow | Sessions | Tokens revoked |
|---|---|---|
| `SessionRevocationExecutor` alone | Ended | Those issued through the ended sessions |
| `CriteriaRevocationExecutor` alone | Stay open | Every token issued to the user up to the cutoff |
| Both | Ended | Both sets |

- **Revoke Sessions** ends the user's sessions the way the sessions API does. Each session is deleted together with its participants, the token families of those participants are revoked in the same transaction, and the applications are notified. It works like signing the user out everywhere.
- **Revoke Tokens** writes one subject criterion to the deny list. It covers every token issued to the user up to the cutoff, whichever sign-in issued it. It leaves sessions open, so a session can still be used for single sign-on.

Neither step stops everything alone:

| What has to stop | Revoke Sessions | Revoke Tokens |
|---|---|---|
| The sessions, so single sign-on | Ended | Stay open |
| Tokens issued through a session | Revoked | Revoked if issued up to the cutoff |
| The same, from an application that maps `sub` to another attribute | Revoked | Not matched |
| Tokens of a sign-in that recorded no session | Not reached | Revoked if issued up to the cutoff |
| The same, from an application that maps `sub` to another attribute | Not reached | Not matched |

A sign-in records no session in two cases: a flow without the session nodes while session tracking is off (`session.tracking.enabled`), and a Direct API sign-in (`/auth/**`) whose assertion is exchanged for an access token. A flow that must cut off as much as it can, such as one that changes an email, therefore uses both steps. Neither step reaches the last row, and such a token stays valid until it expires (see [What the steps do not reach](#what-the-steps-do-not-reach)).

The rule that pairs the two steps is not carried into the new flow types, for three reasons:

- **The gap it guards doesn't exist there.** In administration and system flows Revoke Sessions ends sessions through `TerminateBySubject`, which revokes no token, so without Revoke Tokens the tokens issued through those sessions would stay valid. In the new flow types Revoke Sessions revokes those tokens in the same transaction that deletes each session.
- **Revoke Sessions is useful alone.** A sign-in flow that allows one active session per user needs Revoke Sessions and nothing more. A pairing rule would make it revoke every earlier token of the user as well.
- **Validation can't tell when the second step matters.** What Revoke Tokens adds beside Revoke Sessions depends on the deployment: whether session tracking is on, and whether the Direct API is in use. A flow is validated when it is saved, the same flow can be imported into another deployment, and those settings can change afterwards.

Using both steps for an account change is therefore a recommendation in the documentation, not a rule in validation.

### Where the subject comes from

Both steps find the flow's user the same way, and each makes the checks below for itself.

| Flow type | Subject | A step fails when |
|---|---|---|
| `SELF` | The user the engine bound to the execution at its start, from the caller's own access token. | The user was not bound that way: a delegated token started the execution, or the execution started with a flow of another type, such as an administrator-initiated or sign-in flow that calls this one. |
| `ADMIN_INITIATED` | The user the flow was started for. The administrator names that user at the start, and the engine binds them to the execution. | The administrator the flow runs as may not act on that user, or the execution has no user an administrator named. |
| `AUTHENTICATION` | The user the execution has authenticated, resolved to its entity ID through the authentication provider manager, as other executors resolve it. | No user is authenticated when it runs, for example when it is placed before the sign-in steps. |
| `RECOVERY` | The identity recorded as proven in this execution (`RuntimeKeyProvenSubject`). | No step has recorded proof, for example when it is placed before `CredentialSetter`. A user who was only identified by a username is not a proven one. |

Neither step reads a flow input in these flow types. In an administrator-initiated flow the user was named in the request that started the flow, and nothing a later request sends can change them. A step that fails for one of these reasons writes nothing, ends no session, and reports the error `FET-1155`. A recovery flow that another flow calls follows the recovery rule.

**Self flows.** A self flow starts with the access token of a signed-in user and asks for nothing more. Steps placed at its start therefore act for whoever holds that token, as `DELETE /users/me/sessions` does. A flow that needs more proof before it revokes places a step that proves the bound user first. A called sign-in flow is not such proof: it can authenticate another user, and the steps still act on the bound user.

The engine binds a user to an execution once, at its start, and the bound user stays with the execution when one flow calls another. A self flow can therefore run with a user its caller did not prove:

- **A delegated token.** A token issued to a client acting for the user can't revoke the user's sessions through the sessions API, and can't replace the user's credential. A self flow that such a token started can't revoke either.
- **A self flow that another flow calls.** When an administrator-initiated flow calls a self flow, the bound user is the one the administrator named, and a self flow makes no check that the administrator may sign that user out. Such steps belong in the administrator-initiated flow itself. When an execution starts with a sign-in or recovery flow that calls a self flow, there is no bound user. A self flow reached from a self flow, directly or through a flow it calls such as a sign-in flow, keeps the user bound by the token that started the execution. Its steps act on that user, and a sign-in in a called flow does not change who that is.

The engine therefore records how the user was bound: from the caller's own access token, from a delegated token, or named by an administrator. A step acts in a self flow only in the first case, and in an administrator-initiated flow only in the last. An execution stored without that record, such as one started before an upgrade, counts as none of the three, so a step in it fails.

**Administrator-initiated flows.** An administrator-initiated flow is started by an administrator for a user they name, and the user finishes it, usually from a link. Nothing at the start checks that the administrator may act on that user, so each step checks it before it does anything:

- the administrator may update the user in the user's organization unit;
- the administrator holds every permission the user holds, so an administrator can't sign out someone more privileged.

These are the two checks an administrator-started credential reset runs before it invalidates a credential, and that reset also revokes the user's tokens and ends their sessions. Whether the user's record can be edited does not matter here, because the steps write nothing to it.

The check is made as the administrator the flow runs as. A request the administrator sends carries their token. A request the user sends to continue the flow carries none, and runs with the permissions that administrator still holds. The engine refreshes those permissions on such a request but restores the organization unit recorded at the start, so each step also checks that the administrator still belongs to that unit or is still shared into it. A step that runs after the administrator lost the permission or left that unit therefore fails, and so does a step that runs with no administrator's authority.

**Sign-in flows.** The steps belong after the last authentication step. A step placed before a second factor would let someone who has only the password end the user's sessions. Validation can't tell which step completes authentication, so this is a documented authoring rule.

**Recovery flows.** The proof is the record `CredentialSetter` writes once it has written a credential, which the recovery unlock step also reads. `CredentialSetter` does not verify control itself. The recovery flow decides what proof it demands before that write, as the [Account Locks and Suspensions Specification](../account-lock-and-suspension/spec.md) sets out, and a revocation step asks for no more than the write did. A flow that lets a caller write a user's credential without proof has already given that caller the account, so the steps add nothing to what the caller can do there.

### What Revoke Tokens writes

In these flow types the token step builds its plan itself and shares it with no other step:

| Field | Value |
|---|---|
| Criteria | One subject criterion with the subject's entity ID. |
| Mode | `revoke_before_action`, so it covers what was issued up to the cutoff and nothing issued after. |
| Reason | `flow_revocation`, a new reason. |
| Cutoff | In a self or administrator-initiated flow, the time the step runs. In a sign-in or recovery flow, one microsecond before the current second began. See [Cutoff](#cutoff). |
| Lifetime | Not set, so the deny-list row lives for the revocation service's default, as a credential update plan's row does. The default is the deployment's refresh-token validity plus the validation leeway (see [What the steps do not reach](#what-the-steps-do-not-reach)). |

`flow_revocation` joins `boundaryReasons` in `backend/internal/revocation/model.go`, which the write path, the deny-list query and the resource server cache share. A boundary reason revokes only what was established up to its cutoff, so the user can sign in again afterwards. The `REASON` column is `VARCHAR(30)` with no list of allowed values, so no schema change is needed.

The deny list holds one row for each criterion type and value. A second write for the same user keeps the later cutoff and adds no row, so a flow that reaches the step twice, or a later revocation of the same user, is safe.

The `advance_cutoff` mode closes the window of a pre and post flow pair that only a service runs. It has no meaning in the new flow types and is refused there, at validation and at run time.

### Which sessions Revoke Sessions ends

`SessionRevocationExecutor` ends the user's live sessions through the path the sessions API uses. It deletes each session with its participants, revokes the token families of those participants in the same transaction, and notifies the applications. The path takes one session to leave out.

| Flow type | Session left out |
|---|---|
| `SELF` | None. |
| `ADMIN_INITIATED` | None. |
| `AUTHENTICATION` | The session the execution is using: the one its SSO handle names, or else the one this execution established. |
| `RECOVERY` | None. |

A self flow ends every session of its user, the one the flow was started from included:

- The token that started the flow is revoked too. The token step revokes it with every token issued to the user up to the cutoff. The session step revokes it with the session it was issued through, and does not reach it when its sign-in recorded no session.
- The flow continues. Its later requests carry the execution ID and need no access token, and a request that still sends the revoked token is treated as one that sends none.
- The application has to sign the user in again.

The session the flow was started from is not kept, because a self flow that revokes usually follows a change to the user's account. An SSO session replays the attributes captured when the user signed in, so a kept session would go on releasing the values from before the change ([#5202](https://github.com/thunder-id/thunderid/issues/5202)). See [Open questions](#open-questions).

An administrator-initiated flow ends every session of the user it was started for. The administrator's own sessions and tokens are not touched.

A sign-in never ends its own session, wherever the step sits relative to the `SessionExecutor` step, and a sign-in that reuses a session keeps it.

Revoke Sessions has no cutoff. It revokes the token families of the sessions it ends outright, whenever their tokens were issued.

### Cutoff

Artifacts are compared with a cutoff in whole seconds. An access token's issue time (`iat`) has second precision, the grant handlers truncate a grant's established time to the second, and the deny list covers what was established at or before the cutoff. A cutoff therefore covers its whole second.

| Flow type of the token step | Cutoff | Why |
|---|---|---|
| `SELF`, `ADMIN_INITIATED` | The time the step runs. | Neither flow issues a code, token or session of its own, so nothing has to be kept. |
| `AUTHENTICATION`, `RECOVERY` | One microsecond before the current second began. | A sign-in issues its own code and tokens right after the flow completes, often within that second. |

The second cutoff is one microsecond before the second, the finest time every supported database stores exactly. PostgreSQL keeps microseconds and rounds a finer value, so a nanosecond before the second would be stored as the second itself, and the deny list would then refuse this sign-in's code and tokens.

The first cutoff covers the current second:

- everything issued to the user up to the end of that second is revoked, the token that started the flow included;
- a token issued later in that second is revoked too, so a sign-in that completes within it has to be repeated.

The second keeps the current second:

- anything established in the current second or later stays valid;
- anything established in an earlier second is revoked;
- the residual is an artifact issued to the subject earlier in the current second, before the revocation ran. It stays valid. The window is under one second and is recorded in the threat model.

The deny list keeps the later of two cutoffs for the same user. When another revocation of that user already covers the current second, such as a self flow's a moment earlier, its cutoff stays, and the sign-in has to be repeated, as above.

### A flow that changes an attribute

This is the case parts 1 and 2 serve. A self flow in which a signed-in user changes their email runs, in order:

1. the steps that collect the new address and prove the user controls it;
2. the step that stores it, which a separate feature adds;
3. `CriteriaRevocationExecutor` in revoke mode;
4. `SessionRevocationExecutor`.

An administrator-initiated flow, in which an administrator starts the change and the user finishes it from a link, places the two steps the same way.

```yaml
- id: revoke_tokens
  type: TASK_EXECUTION
  executor:
    name: CriteriaRevocationExecutor
    mode: revoke
  onSuccess: revoke_sessions
- id: revoke_sessions
  type: TASK_EXECUTION
  executor:
    name: SessionRevocationExecutor
  onSuccess: end
```

Authoring rules for such a flow:

- **After the write, with no prompt in between.** The steps then run in the same request as the write, and everything issued until then is revoked. Steps placed before the write would sign the user out even when the write then fails.
- **Both steps.** A session that stays open goes on releasing the attribute values captured at sign-in ([#5202](https://github.com/thunder-id/thunderid/issues/5202)), so the flow should end the sessions. Revoke Tokens adds the tokens that ending sessions does not reach, such as one whose sign-in recorded no session.

Every application then signs the user in again, and the new sign-in reads the stored value.

### When the steps run

The steps hold no condition of their own, and they don't compare an old value with a new one. They revoke when the flow reaches them, so the flow's graph decides when that is:

- on the path after a step that stores an attribute, they run each time that step succeeds;
- a node condition skips them unless an earlier step put a given value on the runtime data. The shipped attribute verification flows choose between their email and mobile branches the same way.

The step that stores an attribute is the one that knows whether the stored value changed. No step replaces a stored attribute today except a federated sign-in's sync, so reporting an unchanged value is left to the feature that adds such a step (see [Open questions](#open-questions)).

A condition that guards the steps should expect a non-empty value the storing step writes when the value changed. A node condition reads a flow input when no step wrote a non-empty value, so an input can then make the steps run but can't skip them.

A list of attributes on the steps themselves, so that they revoke only when the flow changed one of them, is not part of this design. It would need a record of what every earlier step stored, and the graph already expresses the same choice.

### Sign-in and recovery flows

Part 3 accepts the same two steps in `AUTHENTICATION` and `RECOVERY` flows. A recovery flow fragment:

```yaml
- id: set_credential
  type: TASK_EXECUTION
  executor:
    name: CredentialSetter
  onSuccess: revoke_tokens
  onIncomplete: prompt_new_password
- id: revoke_tokens
  type: TASK_EXECUTION
  executor:
    name: CriteriaRevocationExecutor
    mode: revoke
  onSuccess: revoke_sessions
- id: revoke_sessions
  type: TASK_EXECUTION
  executor:
    name: SessionRevocationExecutor
  onSuccess: release_account_locks
```

A recovery flow that replaces a credential already revokes through the credential write, so the steps repeat it there. They matter when the flow sets a credential the user did not have: that write replaces nothing and revokes nothing.

A sign-in flow that wants one active session per user needs `SessionRevocationExecutor` alone. It ends the user's other sessions and revokes the tokens issued through them. The step is not serialized with the creation of a session, so the limit holds for sign-ins that follow one another. Two sign-ins of the same user that run at the same time can leave two sessions, or end each other's.

### Flow validation and the catalog

| Executor | Flow types | Notes |
|---|---|---|
| `CriteriaRevocationExecutor` | Adds `SELF`, then `ADMIN_INITIATED`, then `AUTHENTICATION` and `RECOVERY` | Only revoke mode in the new types. `advance_cutoff` stays limited to `ADMINISTRATION` and `SYSTEM` flows. |
| `SessionRevocationExecutor` | Adds `SELF`, then `ADMIN_INITIATED`, then `AUTHENTICATION` and `RECOVERY` | No companion rule in the new types. The rule stays in `ADMINISTRATION` and `SYSTEM` flows. |

In the new flow types validation accepts either step without the other, in any order. A flow type that is not listed for an executor still refuses it.

### Failure behavior

- A step that fails ends the flow with an error, unless the author routes its failure elsewhere.
- Each step succeeds or fails on its own. If the token step succeeds and the session step fails, the tokens are revoked and the sessions remain, and they can still be reused for single sign-on until they end. If the session step succeeds and the token step fails, the sessions and their tokens are gone, and any other token of the user stays valid.
- In a flow that changes an attribute, a step that fails leaves the new value stored and its own part not revoked, because the steps run after the write. Revocation at the write, proposed in [#7304](https://github.com/thunder-id/thunderid/issues/7304), works the other way: it revokes first, and an update whose revocation fails is not written.
- The deny list is enforced in two places, each with its own switch, and both are on by default. ThunderID's OAuth endpoints, such as introspection, user info and the token endpoint, refuse a covered token while `oauth.token_revocation.enabled` is on. Its protected APIs refuse one while `server.security.token_revocation.enabled` is on, through a cache that reloads the deny list every `server.security.token_revocation.sync_interval_seconds`, 60 by default, where 0 means one minute. A refusal there can therefore trail the step by up to that long, or longer when a reload fails, because the cache keeps its previous copy until a later reload succeeds. With the OAuth switch off, the steps still write their rows, Revoke Sessions still ends sessions, and the protected APIs still refuse covered tokens until their own switch is off too.

### What the steps do not reach

Revoke Tokens revokes by subject, and a token matches a subject criterion by its `sub` claim. An application that maps the subject to another attribute (`subjectAttribute`) issues tokens whose `sub` is that attribute's value, so the criterion doesn't match them. The token revocation guide states this limit for every subject revocation. The limit matters most when the mapped attribute is the one that changed: a token issued before an email change keeps the old address as its subject.

- Revoke Sessions revokes the token family of each participant of a session it ends, so it reaches these tokens for every session that ends.
- A session that a sign-in keeps doesn't end, so such an application keeps its earlier tokens there.
- A token from a sign-in that recorded no session is reached only by Revoke Tokens. When its application also maps the subject, it stays valid until it expires.
- An identity assertion (ID-JAG) that was already exchanged at another authorization server is outside ThunderID's deny list, so neither step reaches the tokens that server issued.
- The row Revoke Tokens writes lives for the deployment's refresh-token validity plus the validation leeway, and no maximum token lifetime is enforced. A token issued through an application whose own token validity is longer can outlive the row, and is accepted again once the row expires. Every subject revocation shares this limit, and the [Account Locks and Suspensions Specification](../account-lock-and-suspension/spec.md) records it for a suspension.

These cases are recorded in the threat model as residual risks.

### Data model

No table or column is added or changed.

- The flow execution context, which is already stored, gains one field: how the bound user of a `SELF` or `ADMIN_INITIATED` execution was bound. It is stored with the rest of the context, as the bound user is. An execution stored without it is read as having no such record.
- The record reaches executors through `NodeContext` in the engine package, beside the bound user, so an embedder's executor can read it too. Executors cannot change it.
- The `REVOCATION_CRITERIA` table is reused as it is. The new reason is a value in its `REASON` column.

### API

No endpoint or field is added.

- **Flow management.** Validation accepts the two executors in `SELF` flows with part 1, in `ADMIN_INITIATED` flows with part 2, and in `AUTHENTICATION` and `RECOVERY` flows with part 3. It refuses `advance_cutoff` in all of them with the existing error for a mode a flow type cannot run, and it accepts `SessionRevocationExecutor` there without `CriteriaRevocationExecutor`.
- **Flow execution.** A step that cannot act ends the flow with a failure, as any failed step does. The failure carries one new error code, `FET-1155`: the flow has not established a user whose tokens or sessions the step may revoke. It does not name the cause, such as a delegated token.

### UI

The flow builder shows the same step list for every flow type, and a step a flow type doesn't accept is refused when the flow is saved. Revoke Tokens and Revoke Sessions therefore need no new entry and no screen changes. Their descriptions in `frontend/packages/configure-flows/src/data/executors.json`, and the description of Revoke Tokens in its properties panel, change to name the flow types in which the steps act on the user of the flow, as each part adds one.

## Requirements

In the acceptance criteria, a user's tokens are the tokens the steps reach. [What the steps do not reach](#what-the-steps-do-not-reach) lists the exceptions, such as a token from an application that maps the subject to another attribute, which is revoked only with the session it was issued through.

### R1. Revocation steps in a self flow

**Requirement:** A flow author can add token and session revocation to a self flow, so a flow that changes a user's attribute ends that user's sessions and the tokens issued before it, and a self flow without the steps revokes nothing more than it does today.

**Acceptance criteria:**

- **AC1.1:** Given a self flow with `CriteriaRevocationExecutor` and `SessionRevocationExecutor`, when a signed-in user completes it, then introspection reports the access and refresh tokens issued to the user before the steps ran as inactive, the token that started the flow included, and every session of the user is gone, the one the flow was started from included.
- **AC1.2:** Given a self flow with `CriteriaRevocationExecutor` alone, when a signed-in user completes it, then the user's earlier tokens are inactive and the user's sessions remain.
- **AC1.3:** Given a self flow with the steps, when a token was issued to the user in the same second the steps run, then that token is inactive.
- **AC1.4:** Given a self flow with a prompt after the steps, when the request that answers the prompt carries no access token, or the one the steps revoked, then the flow completes.
- **AC1.5:** Given a self flow whose revocation steps carry a node condition that is not met, when a user completes it, then the steps are skipped and nothing is revoked.
- **AC1.6:** Given a self flow that has neither step and writes no credential, when a user completes it, then no deny-list row is written and no session ends.
- **AC1.7:** Given a self flow with `SessionRevocationExecutor` alone, when a signed-in user completes it, then every session of the user is gone, and introspection reports the tokens issued through those sessions as inactive, the token that started the flow included when it was issued through one of them.

### R2. The subject comes only from trusted context

**Requirement:** In a self, sign-in or recovery flow, a revocation step acts only on the user the execution established, never on a user named by flow input.

**Acceptance criteria:**

- **AC2.1:** Given a self flow with the steps, when the caller submits an input that names another user, then only the caller's tokens and sessions are revoked.
- **AC2.2:** Given a self flow with the steps, when a delegated token, issued to a client acting for the user, starts it, then each revocation step fails and nothing is revoked.
- **AC2.3:** Given an administrator-initiated flow that calls a self flow with the steps, when an administrator starts it for a user, then each revocation step fails and nothing is revoked.
- **AC2.4:** Given a recovery flow whose revocation steps run before `CredentialSetter`, when a caller enters another user's username and reaches them, then each revocation step fails and nothing is revoked.
- **AC2.5:** Given an authentication flow whose revocation steps run before any sign-in step, when the flow runs, then each revocation step fails and nothing is revoked.
- **AC2.6:** Given an authentication flow with the steps, when the caller submits an input that names another user, then only the signed-in user's tokens and sessions are revoked.

### R3. Revocation steps in sign-in and recovery flows

**Requirement:** A flow author can add token and session revocation to an authentication or recovery flow, and a flow without the steps revokes nothing more than it does today. In these criteria an earlier token is one issued before the second in which the token step runs (see [Cutoff](#cutoff)).

**Acceptance criteria:**

- **AC3.1:** Given an authentication flow with `CriteriaRevocationExecutor` and `SessionRevocationExecutor` after its sign-in steps, when a user who holds a session and tokens from an earlier sign-in signs in again without presenting that session, then introspection reports the earlier access and refresh tokens as inactive and the earlier session is gone.
- **AC3.2:** Given a recovery flow with the steps after `CredentialSetter`, when a user who had no password sets one, then the user's earlier tokens are inactive and the user's sessions are gone.
- **AC3.3:** Given an authentication flow with `CriteriaRevocationExecutor` alone, when a user signs in again, then the earlier tokens are inactive and the earlier sessions remain.
- **AC3.4:** Given an authentication flow and a recovery flow without the steps, when users complete them, then the sign-in writes no deny-list row and ends no session, and the recovery flow revokes only what its credential write revokes today.
- **AC3.5:** Given an authentication flow with `SessionRevocationExecutor` alone after its sign-in steps, when a user who holds a session and tokens from an earlier sign-in signs in again without presenting that session, then the earlier session is gone, introspection reports the tokens issued through it as inactive, and the session and tokens of this sign-in work.

### R4. A sign-in keeps what it creates

**Requirement:** A revocation in an authentication flow never covers the code, tokens or session of the same sign-in.

**Acceptance criteria:**

- **AC4.1:** Given an authentication flow that revokes, and no other revocation of the user that covers the same second, when the client exchanges the authorization code and calls an API with the new access token within that second, then the exchange succeeds and the token is accepted.
- **AC4.2:** Given the same sign-in, when the client later uses the new refresh token, then the refresh succeeds.
- **AC4.3:** Given an authentication flow whose session step runs after the `SessionExecutor` step, when a user signs in, then the session of this sign-in remains and the user's other sessions are gone.
- **AC4.4:** Given a user who signs in again within a session they already hold, when the flow revokes, then that session remains and the user's other sessions are gone.

### R5. Flow validation

**Requirement:** Flow validation accepts the steps only in the supported flow types and only in combinations that revoke what they claim to.

**Acceptance criteria:**

- **AC5.1:** Given a self, administrator-initiated, authentication or recovery flow with `SessionRevocationExecutor` and no `CriteriaRevocationExecutor`, when it is saved, then validation accepts it. Given an administration flow with the same step alone, when it is saved, then validation refuses it, as today.
- **AC5.2:** Given a self, administrator-initiated, authentication or recovery flow with `CriteriaRevocationExecutor` in `advance_cutoff` mode, when it is saved, then validation refuses it.
- **AC5.3:** Given a flow of another type, such as a registration or sign-out flow, with either executor, when it is saved, then validation refuses it.

### R6. Revocation steps in an administrator-initiated flow

**Requirement:** A flow author can add token and session revocation to an administrator-initiated flow, and the steps act on the user the flow was started for only when the administrator may act on that user.

**Acceptance criteria:**

- **AC6.1:** Given an administrator-initiated flow with `CriteriaRevocationExecutor` and `SessionRevocationExecutor`, when an administrator who may update and control a user starts it for that user and the flow reaches the steps, then introspection reports the access and refresh tokens issued to that user before the steps ran as inactive, and every session of that user is gone.
- **AC6.2:** Given the same flow, when the administrator may not update the user, or does not hold every permission the user holds, then each revocation step fails and nothing is revoked.
- **AC6.3:** Given a flow whose steps run after the user continues it from a link, when the administrator has lost the update permission since starting the flow, then each revocation step fails and nothing is revoked.
- **AC6.4:** Given a flow with the steps, when a later request submits an input that names another user, then only the user the flow was started for is affected.
- **AC6.5:** Given a flow with the steps that an administrator starts for another user, when it revokes, then the administrator's own tokens and sessions stay valid.
- **AC6.6:** Given an administrator-initiated flow that has neither step and writes no credential, such as the shipped attribute verification flow, when it completes, then no deny-list row is written and no session ends.
- **AC6.7:** Given a flow whose steps run after the user continues it from a link, when the administrator has left the organization unit they started the flow in, is not shared into it, and keeps the update permission, then each revocation step fails and nothing is revoked.

## Open questions

1. **Keeping the session a user's own action was made from.** A self flow keeps no session, because a kept SSO session would go on releasing the attributes captured at sign-in ([#5202](https://github.com/thunder-id/thunderid/issues/5202)). Once a session stores a reference to the user instead of attribute values, the session could be kept. A self flow would then need the engine to record the token family of the token that started it, since its later requests carry no token.
2. **A storing step that reports whether the value changed.** The step that stores a new email, which a separate feature adds, could put a value on the runtime data when it replaced the stored value, so a node condition can skip the revocation steps for an unchanged one. It could also refuse a value that equals the stored one.
3. **The permission an administrator needs.** In an administrator-initiated flow the steps require that the administrator may update and control the user, as a credential reset does. The sessions API asks an administrator for the session delete permission instead, and confines one without the system permission to their organization unit. Decide whether the steps should require that permission as well.
4. **The name of the reason.** `flow_revocation` is a proposal.
5. **One way for a step to end sessions.** In the new flow types the session step uses the sessions API's path. In administration and system flows it uses `TerminateBySubject`, which leaves the sessions' tokens to the token step. Decide whether the two should become one, and whether the pairing rule is then still needed anywhere.
6. **The organization unit of an administrator-initiated flow.** On a request without a token the engine refreshes the administrator's permissions but restores the organization unit recorded at the start, for every step of the flow. The two steps check that unit themselves. Decide whether the engine should check it for every step.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-13 | Initial specification. |
