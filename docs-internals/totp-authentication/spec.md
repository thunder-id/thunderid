# TOTP Authentication Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** TOTP authentication threat model ([threat-model.md](threat-model.md)); feature issue [#2017](https://github.com/thunder-id/thunderid/issues/2017); design discussion [#7032](https://github.com/thunder-id/thunderid/discussions/7032); [account lock and suspension specification](../account-lock-and-suspension/spec.md); [RFC 6238](https://www.rfc-editor.org/rfc/rfc6238.html) (TOTP); [RFC 4226](https://www.rfc-editor.org/rfc/rfc4226.html) (HOTP); [RFC 9470](https://www.rfc-editor.org/rfc/rfc9470.html) (step-up authentication challenge); [Key Uri Format](https://github.com/google/google-authenticator/wiki/Key-Uri-Format); [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html).

## Summary

ThunderID offers no second factor that works without a delivery channel: email and SMS codes need a provider and reach the user over a channel an attacker can intercept, and passkeys need a platform authenticator. This feature adds authenticator app codes (TOTP, RFC 6238) as a possession factor that works with any standard authenticator app.

A user holds one TOTP secret, shared by every application. The user enrolls once and gets one entry in their authenticator app; every application whose flow asks for a code verifies against the same secret. TOTP is used three ways:

| Way in | Used by | Operations |
|---|---|---|
| Flow engine, Redirect-Based through Gate and App-Native through the SDKs | Applications signing users in | Verify; enroll on the first sign-in |
| Self APIs, `/users/me/totp` | A signed-in user | Read, enroll, remove |
| Direct API, `POST /auth/totp/verify` | Direct API authentication | Verify only, with the first-factor assertion required |

An administrator removes a user's authenticator app from the Console user page through an `ADMINISTRATION` flow, for example after the user loses their device. The user enrolls a new app at their next sign-in.

The governing decision is that the secret is a shared symmetric secret, not a hash. ThunderID must read it to compute codes, so it is encrypted at rest and shown only during enrollment, to the user enrolling it. No endpoint returns it after enrollment, and enrollment and removal through the Self APIs require a recent sign-in.

TOTP is built in, like passkeys and email OTP, and stays optional: only flows that include the TOTP step use it.

Out of scope: skipping enrollment at sign-in; several authenticator apps per user; recovery codes; administrator enrollment on a user's behalf; configurable code parameters; enrollment and removal through `SELF` flows; enrollment or removal through the Direct API; and declarative users.

## Architecture

```mermaid
flowchart LR
  UI["Gate (Redirect-Based) / app with SDK (App-Native)"] <-->|flow execution| FE[Flow engine]
  ADM["Console user page"] -->|ADMINISTRATION flow| FE
  SELF["Self APIs /users/me/totp"]:::new -->|read, enroll, remove| US[User service]
  API["Direct API /auth/totp/verify"]:::new -->|verify| AS[Authentication service]
  FE -->|runs mode| TX["TOTPAuthExecutor"]:::new
  TX -->|enroll, verify| AP[Authn provider manager and default provider]
  AS --> AP
  US -->|enroll| AP
  US -->|remove| ES
  TX -->|remove| US
  AP -->|admit step, record failure, method totp| IG[Identity governance]
  AP --> TS["TOTP authn service"]:::new
  TS -->|totp credential| ES[Entity service]
  ES --> EC[(ENTITY.SYSTEM_CREDENTIALS)]
  TS -->|last used time step| RD[(ENTITY_RUNTIME_DATA)]
  TS -->|pending enrollment| RT[(RUNTIME_STORE)]
  TS -->|encrypt, decrypt, AES-GCM| KM[Runtime crypto provider]
  classDef new stroke:#3b82f6,stroke-width:3px
```

| Component | Responsibility |
|---|---|
| TOTP authn service (`internal/authn/totp`, new) | Takes an entity ID and does not check the entity category, and names the account in the URI by the display attribute of the entity's own type. The APIs, UIs and documentation this specification describes cover users. Generates secrets, builds the `otpauth` URI, checks codes for the current and previous time step in constant time, records the last used time step with a compare-and-set, keeps the pending enrollment in `RUNTIME_STORE`, and encrypts and decrypts the secret. The only component that handles the decrypted secret. |
| Default authn provider | Routes the `totp` credential type to the TOTP authn service in `InitiateAuthentication`, `InitiateEnrollment`, `Enroll` and `AuthenticateUser`, as it routes `passkey`. `InitiateAuthentication` returns the issuer of the user's app, or refuses a user who has none; `InitiateEnrollment` starts an enrollment session, or, given a session key, resumes it. Maps it to the `totp` authentication method, so a correct code is admitted and a wrong one recorded as a failure. |
| Authn provider manager | Publishes `user.credential.enroll` after a successful `Enroll`, as for passkeys. |
| `TOTPAuthExecutor` (new) | Flow step with four modes. In sign-in flows, as with passkeys, `challenge` decides whether the user has an app and starts an enrollment when they have none, `verify` checks a code, and `register` finishes the enrollment. `remove` removes the user's app in an administration flow. Like the passkey step, it calls only the authn provider manager, never the TOTP authn service. |
| Self APIs (`internal/authn/selftotp`, new routes, Data Plane only) | `GET`, `register/start`, `register/finish` and `DELETE` under `/users/me/totp`. Act only on the user in the access token, refuse delegated tokens, and run the recent sign-in check on `register/start` and `DELETE`. |
| Direct API (`internal/authn`, new route) | `POST /auth/totp/verify`, behind the Direct Auth Secret guard. Requires the first-factor assertion and returns it updated. |
| Identity governance | Gains the lockable `totp` authentication method. |
| Entity service | Stores the `totp` entry in `ENTITY.SYSTEM_CREDENTIALS`. Gains a conditional write for finishing enrollment, and `RemoveSystemCredential`, which removes a system-managed credential without the credential-change system flows and stamps the system credential removal marker. |
| User service | Gains `RemoveUserSystemCredential`, which removes a system-managed credential through `RemoveSystemCredential` after the `checkCredentialWrite` checks, and publishes `user.credential.invalidate`. `RemoveUserCredential` keeps refusing `totp`. Adds enrollment status to user responses. |
| Gate, SDKs | Render the enrollment QR code (`QR_CODE`), the manual key (`COPYABLE_TEXT`) and the code input (`OTP_INPUT`). |
| Console | The application wizard's "Authenticator app (TOTP)" option, the flow builder executor, widget and template, and the authenticator app row, with its status and remove action, in the Credentials section of the user's General tab. |

Existing seams used: the executor registry and catalog (`register.go`, `executormeta`); the default provider's credential routing and governance calls; the passkey service's pattern of building a stored credential and writing it with `UpdateSystemCredentials`; the runtime crypto provider used by the attribute cache; the user service's caller checks (`checkCredentialWrite`); the reserved system attributes the entity service keeps under the entity lock; `security.RequireRecentAuthentication` with `user.self_service.max_authentication_age_seconds`; the flow validator's per-mode flow types (`modeFlowTypes`); the administration flow pattern of the user unlock flow; and the Direct Auth Secret guard.

## Detailed design

### Code generation and checking

Codes follow RFC 6238 with fixed parameters: HMAC-SHA1, 6 digits, a 30-second time step and the Unix epoch as T0. They are not configurable, because several widely used authenticator apps ignore other values and show codes the server would reject. The parameters are stored with each credential, so a later version can support others without migrating existing credentials.

A code is accepted when it matches the current time step or the previous one (RFC 6238 section 5.2), to allow for the time the user takes to type it and for network delay. A future step is not accepted.

- A code is a string of exactly six ASCII digits. Any other value is a wrong code and is not compared. A leading zero is kept.
- Each candidate code is compared with `subtle.ConstantTimeCompare`, so timing does not show how close a guess was. The current step is checked first, and a wrong code is always compared with both steps.
- The code is computed with the Go standard library (`crypto/hmac`, `crypto/sha1`). No dependency is added.

### Secret generation and the `otpauth` URI

A secret is 20 bytes (160 bits) from `crypto/rand`, as RFC 4226 recommends, encoded as unpadded base32 for the URI and the manual key.

The enrollment URI follows the Key Uri Format:

```text
otpauth://totp/<issuer>:<label>?secret=<base32>&issuer=<issuer>&algorithm=SHA1&digits=6&period=30
```

- **Issuer:** one name for the deployment, matching the scope of the secret, which every application shares. It is resolved when an enrollment starts, and the first value that is set wins:
  1. The `issuer` of the `totp` server configuration section, set through the server configuration API, the Console's TOTP settings, or a declarative resource. This layer comes with the Console settings; until then, resolution starts at the next step.
  2. `totp.issuer` in deployment configuration: empty in `default.json`, overridable in `deployment.yaml`.
  3. The product name (`server.product_name`).
  - An empty or blank value counts as not set. A set value is trimmed and is at most 100 characters.
  - Enrollment in a flow and through the Self APIs read the same value, so a user always gets the same name, whatever application or path they enroll through. Neither the flow step nor the Self APIs choose an issuer.
  - The issuer an app was enrolled with is stored with its credential, so the code prompt names the entry the user has. A later issuer change applies to apps enrolled after it and does not rename an entry already in an app.
  - When the issuer and the product name are both empty, which happens only in a configuration built without `default.json`, the issuer is left out of the URI and the label is the account name alone.
  - A colon is removed, since the format reads it as the label separator even when it is percent-encoded.
  - Percent-encoded.
- **Label:** the user's value for the user type's display attribute, such as their email or username, shown under the issuer. When the user type has no display attribute or the user has no value, the label is the issuer alone (`otpauth://totp/<issuer>?…`), since the format does not allow an empty account name. The user ID is never used. A colon is removed, as for the issuer. Percent-encoded.
- **Manual key:** the same base32 secret, returned beside the URI for typing in by hand.

The URI and manual key are returned only during the enrollment session, to the user who started it, and are never logged.

### Secret storage

The secret is stored as the user's system-managed `totp` credential in `ENTITY.SYSTEM_CREDENTIALS`, as one `StoredCredential` entry, written as an array as passkey credentials are, so the entity service keeps it as is instead of hashing it:

```json
{
  "totp": [
    {
      "storageAlgo": "",
      "storageAlgoParams": {},
      "value": "{\"secret\":\"<AES-GCM ciphertext, base64>\",\"algorithm\":\"SHA1\",\"digits\":6,\"period\":30,\"enrolledAt\":\"2026-11-20T08:15:00Z\",\"issuer\":\"ThunderID\"}"
    }
  ]
}
```

- `secret` is encrypted with the runtime crypto provider (`RuntimeCryptoProvider.Encrypt`, AES-GCM, the server encryption key `crypto.encryption.key`) and decrypted in memory only to check a code.
- The parameters, `enrolledAt` and `issuer` (the issuer the app was enrolled with) are not encrypted, so enrollment status and the entry's name are read without decrypting.
- `totp` is added to the system-managed credential types in `internal/user` and to `InternalCredentialTypes` in `internal/authnprovider/common`. It is not added to `SystemCredentialTypes`, which holds machine credentials that authenticate their entity through any credential verification path. Being internal, a `totp` key in a client's credentials payload is never matched against the stored value; being system-managed, the generic `update-credentials` endpoints keep rejecting it. A user type may not declare a credential attribute named `totp`: entity type validation refuses it.
- System credentials are skipped by export, so the secret never appears in an export. A declarative user file that declares a `totp` credential is refused when the server loads it.

If the server encryption key is lost or replaced, no secret can be decrypted, and each enrolled user's TOTP sign-in fails until an administrator removes the app and the user enrolls again. The production guidelines' encryption key section documents this.

### Replay prevention

A code is accepted only for a time step later than the last accepted one, and never with the same value as the last accepted code, for every user and every way in, since the secret is shared by all applications. This is always on. The value check closes the case where a later step happens to produce the same six digits: the service recomputes the code of the last accepted step from the secret, so nothing more is stored.

The last accepted time step is kept as `lastUsedSteps.totp` in the user's `ENTITY_RUNTIME_DATA.RUNTIME_ATTRIBUTES`. The entity service gains two operations keyed by authentication method, as its access state operations are: `GetLastUsedStep` reads a method's step, creating the row when the user has none, and `SetLastUsedStepIfUnchanged` writes it only while the stored step is still the value read. The write refuses a method outside the identity governance registry, and touches no other runtime data. For TOTP:

1. Read `lastUsedSteps.totp` (`GetLastUsedStep`).
2. If the matched step is not later than `lastUsedSteps.totp`, or the code equals the code of that step, the code is refused as reused.
3. Write the matched step where `lastUsedSteps.totp` equals the value read (`SetLastUsedStepIfUnchanged`).
4. If no row was updated, another request recorded a step in between: read again and repeat from step 2 once, so the reuse check runs against the step that request recorded. A second conflict refuses the code with a server error, not counted toward the lockout. Other writes to the row, such as failure counts and locks, do not change `lastUsedSteps.totp`, so they cause no conflict.

So two requests with the same code cannot both succeed. A reused code is refused with the same error as a wrong code, and counts as a failure toward the lockout. Finishing an enrollment records the step of the confirming code the same way, before the credential is stored, but skips the reuse check, since a new secret has no earlier code. It leaves a later recorded step in place, so the step never moves back.

An enrollment that finishes after another one stored a secret records no step: it first checks that the user has no `totp` credential, and ends if they do. The step record and the credential are in different databases, so the two writes cannot share a transaction. Two enrollments that confirm in the same instant can therefore both pass that check, and the losing one's step then refuses the enrolled app's code, as one failure, for the rest of that 30-second step. Both enrollments need the user's first factor, and the next step's code works.

The write is added for PostgreSQL and SQLite, with no table or column change.

### Enrollment sessions

Enrollment keeps the new secret outside the user's credential until the user confirms it with a code, so an unconfirmed secret is never used for sign-in.

- **Start:** the TOTP service generates a secret and a session key of 32 random bytes from `crypto/rand`, hex encoded (64 characters, `cryptolib.GenerateSecureToken`), and stores `{entityID, encryptedSecret, attempts, startedAt, expiresAt, issuer}` in `RUNTIME_STORE`, `issuer` being the issuer resolved for this enrollment, under the new namespace `totp:enroll`, with the configured lifetime (`totp.enrollment.validity_period_seconds`, 300 seconds by default). The secret is encrypted as in storage.
- **Resume:** the caller presents the session key. For the user who started the session, while it is unexpired, the service rebuilds the URI and manual key from the pending secret and the session's issuer, resolving the label again, and returns them with the time left, computed from `expiresAt` and rounded up to seconds. `expiresAt` is kept as a full timestamp, so a session started partway through a second lasts its whole lifetime. The secret and issuer are always the same, so the entry the user scanned keeps working; the URI differs from the first one only if the user's display value changed in between. The label is not stored with the session, so the user's display value is not copied into `RUNTIME_STORE`. Resuming counts no attempt and does not extend the session. A user who is already enrolled gets nothing back and the session is deleted, so a finished enrollment never returns its secret again. Only the sign-in executor resumes a session, through the authn provider manager's `InitiateEnrollment` with the session key, to show the same QR code after a wrong code; no API exposes it.
- **Finish:** the caller presents the session key and a code. The session must exist, be unexpired, belong to the same user, and have started after the user's last credential change and last system credential removal (the credential update marker and the system credential removal marker), so a removal ends every enrollment started before it; the conditional write below checks both under the entity lock. A wrong code increments `attempts`; at the configured limit (`totp.enrollment.max_attempts`, 5 by default) the session is deleted and enrollment starts again. A correct code is checked against the user's credentials, and the session ends when a `totp` credential exists; otherwise the time step is recorded, the credential stored with the session's issuer and the session deleted, in that order.
- The session works once. It is deleted when it finishes, whether the code was correct or the attempts ran out.
- Enrollment codes are not counted toward the `totp` lockout, since guessing only confirms a secret the attacker does not hold. The per-session attempt limit bounds them.

The lifetime and attempt limit are deployment configuration (see "Configuration"), checked at startup: unset or `0` takes the default, and the server does not start with a negative value, a lifetime above 3600 seconds or a limit above 20.

**Conditional write.** Finishing an enrollment stores the credential only when the user has no `totp` credential at write time. The entity service gains a write, `AddSystemCredentialIfUnchanged`, that under the entity lock (`LockEntityWithCredentials`) adds a system credential type only when it is absent and neither the entity's credential update marker nor its system credential removal marker is later than the session's start, and refuses otherwise. `startedAt` keeps nanoseconds, as both markers do. When the write refuses and the user still has no app, the credentials changed after the session started, so Finish refuses it as an ended session and sign-in shows a new QR code with `FET-1150`. Removal stamps the system credential removal marker under the same lock, so a removal that lands between Finish's checks and this write still ends the enrollment, while an enrollment with no credential change since it started finishes. Two enrollments that finish concurrently therefore cannot both succeed, and the stored secret is always the one the user confirmed. `UpdateSystemCredentials` replaces a type's entries whatever is stored, so it is not used for this write; it takes the same entity lock, so a concurrent write of another system credential, such as a passkey, cannot drop the `totp` entry.

### Sign-in steps

As with passkeys, `TOTPAuthExecutor` splits sign-in into modes, so each is its own step in the flow builder and the path of a user without an app is part of the flow:

| Mode | Does | Outcome |
|---|---|---|
| `challenge` | Checks whether the user has a `totp` credential, and starts an enrollment session for a user who has none | Completes for a user who has an app, with `totpIssuer` and `totpEntry`, so `onSuccess` shows the code prompt. For one who has none, asks for the first code with the QR code data, so `onIncomplete` shows the enrollment prompt with no error. Fails only with an error |
| `verify` | Asks for a code and checks it | `onIncomplete` for the prompt and after a refused code; completes on a correct code |
| `register` | Checks the first code of the enrollment | `onIncomplete` after a wrong code and with a new QR code; completes when the credential is stored |

`challenge` starts the enrollment itself, so its `onIncomplete` is the enrollment prompt, with no screen in between. Its `onFailure` carries only errors (`FET-1149`, `FET-1151`, `FET-1152`, a stated hold); left unwired, the sign-in ends with the error:

```text
credentials_auth ─onSuccess─► challenge
challenge ─onSuccess─► code prompt ─► verify ─onSuccess─► authorization_check ─► auth_assert
                                      verify ─onIncomplete─► code prompt
challenge ─onIncomplete─► enrollment prompt ─► register ─onSuccess─► authorization_check
                                               register ─onIncomplete─► enrollment prompt
```

Every mode requires an earlier authentication step in the same flow to have completed a factor (`AuthUser.IsAuthenticated()`), and takes the user from that step, never from an identified user ID in runtime data. A user who was only identified, for example by `IdentifyingExecutor`, does not count. Without an authenticated user the step fails with `FET-1149` before anything else runs, so TOTP is never the only factor. It fails the same way when the authenticated state names no local user, as after a federated sign-in that allows one (`allowAuthenticationWithoutLocalUser`), since there is no account to hold an app.

Every mode then checks the user is not held for the `totp` method (`heldAtDispatch`), as the OTP executor does before sending a code, on every request. A hold that states its reason fails the step with the lock error, so a locked user learns of it right after the first factor, before any code prompt. A stated hold that the provider returns when a code is submitted, such as the lock that code itself forms, fails the step the same way. A hold that names no reason is answered exactly as a wrong code by `verify` and `register` once a code is submitted, with the same prompt and the code left unchecked. Before that they ask for a code as usual, and `challenge` lets it through, so the hold is not revealed before a code is entered, even in a flow that goes from the first factor straight to `verify`.

`verify` also fails with no error for a user who has no app. Only `verify` and `register` check something the user presents, so `AuthAssertExecutor` counts a completed `verify` or `register` step as the TOTP factor and skips a completed `challenge`, and the SSO session's completed steps leave it out too. A flow that reaches the assertion through `challenge` alone carries no TOTP factor.

The code input `totp` is used once: `verify` and `register` consume it, and the executor declares it one-time use, so the engine clears it after the step and no later step in the flow reads the same code.

All three modes run only in `AUTHENTICATION` flows: a flow that places them in another flow type is refused when it is saved. A sign-in flow that contains `TOTPAuthExecutor` is not used to infer a registration flow (`flow.auto_infer_registration`), since the step needs a user an earlier sign-in step authenticated, which a registration flow does not have.

### Enrollment during sign-in

`challenge` and `register` enroll a user who has no `totp` credential:

1. `challenge` calls the authn provider's `InitiateAuthentication` for the `totp` type, which refuses a user who has no app, then `InitiateEnrollment`, and the TOTP service starts an enrollment session. The step keeps the session key in flow runtime data (`totpEnrollmentSession`), which stays on the server, returns the URI as `totpUri`, the secret as `totpSecret` and the seconds left as `totpExpiresIn` in additional data, and asks for the first code with no error. The enrollment prompt carries `QR_CODE`, `COPYABLE_TEXT` and an `OTP_INPUT` named `totp`. When the user has an app by then, as when another sign-in finished an enrollment meanwhile, it fails with `FET-1151`.
2. `register` calls the authn provider's `Enroll` with the session key and code. On success, the credential is stored, the manager publishes `user.credential.enroll`, and the step completes: the confirming code proves possession, so the user is not asked for a second code. Without a code it returns the prompt with the session's QR code data and the time left, and without a session key, as in a flow that reaches it without `challenge`, it starts a session first.
3. On a wrong code it returns the prompt again with `FET-1148`, with the same secret in `totpUri` and `totpSecret` and the time left, from the authn provider manager's `InitiateEnrollment` with the session key, which resumes the session, so the entry the user already scanned keeps working. When the session is gone (expired, or out of attempts), it starts a new session and returns the new QR code with `FET-1150`, which tells the user to replace the entry they added for the old one. When the user has an app by then, no new session can start and the step fails with `FET-1151`.

A user declared in a resource file cannot have a credential stored, so no enrollment starts for them: `challenge`, and `register` reached without a session, fail with `FET-1152` and no QR code, and the TOTP service refuses to start a session for them. Enrollment for declarative users stays out of scope.

The URI and key are not returned again after the step completes. Skipping enrollment is out of scope for the shipped template and widget, which always lead a user without an app to enrollment.

### Verification during sign-in

For an enrolled user, `challenge` completes with the issuer the app was enrolled with, which the authn provider's `InitiateAuthentication` returns, in additional data, and the code prompt that follows asks for an `OTP_INPUT` named `totp` and names the entry to look for in the app. The issuer comes twice: raw as `totpIssuer`, for custom clients, and as `totpEntry`, a JSON key-value list with one row whose label is `{{ t(signin:forms.totp.entry.label) }}` and whose value is the issuer, which a `KEY_VALUE_LIST` element shows. Screen text cannot embed a value a step sends, so the entry is shown through that element. `verify` returns the same prompt, with both, when it is reached without a code and after a refused code. The issuer is a label, not secret, and the prompt is shown only after the first factor. With the code, `verify` calls the authn provider's `AuthenticateUser` with the `totp` credential straight away, and reads the app only when it has to show the prompt again, so a correct code reads the credential once for the check. The default provider:

1. Calls the TOTP service, which decrypts the secret, checks the code and records the time step. It then reads the credential again and refuses the code when it is gone or its `enrolledAt` differs from the one it checked against, so a removal that completes while a code is being checked refuses that code. A removal that completes after this check is handled like any credential change made after a sign-in.
2. On a correct code, admits the step through identity governance for the `totp` method; a locked `totp` method or account refuses it.
3. On a wrong or reused code, returns an attributed failure, so governance records a failure of the `totp` method, which may lock it.

A wrong or reused code returns the prompt again with `FET-1148`, one error for both. A locked method fails the step with the existing lock error. A correct code adds the TOTP factor (`POSSESSION`) to the flow's authentication assurance.

The step declares the code input one-time use and consumes it, so the engine clears the code from the flow context once the step runs.


### Lockout

Identity governance gains the authentication method `totp` (`AuthenticationMethodTOTP`), lockable like `otp`, held at the recovery plane like a password (`heldAtRecovery`), since codes come from a long-lived secret, and added to `AllAuthenticationMethods`, which also generates the per-method runtime store queries. With the default `authentication_method` granularity, wrong codes lock only TOTP sign-in, under the account access policy's thresholds and durations. A lock emails the user with the existing templates. The engine's logic is unchanged; TOTP only registers the method and these two per-method settings.

The same method is used by flows and the Direct API, so failures from both count together.

Removing the app releases the `totp` method's lock (see "Removal"). A user who locked TOTP with wrong codes, typically after losing the device, can then enroll a new app at their next sign-in instead of waiting for the lock to end. Locks of other methods, an account-wide lock and a suspension stay.

### Self-service enrollment and removal

The Self APIs act only on the user in the access token and accept no user ID. A delegated token is refused with `USR-1046`, as for other self credential changes.

- **`register/start`** runs the recent sign-in check: the token's `auth_time` must be within `user.self_service.max_authentication_age_seconds`, otherwise `401` with `AUTH-4011` and the RFC 9470 challenge, as setting any credential the user does not hold yet does. It refuses a suspended user, and returns `409` when a `totp` credential exists. It then starts an enrollment session through the authn provider manager's `InitiateEnrollment`, with the issuer resolved as in "Secret generation and the `otpauth` URI".
- **`register/finish`** completes the session through the authn provider manager's `Enroll`, never the TOTP service directly, so the manager publishes `user.credential.enroll` as for an enrollment in a flow. It needs no recent sign-in check of its own: it completes only a session that `register/start` began for the same user, and the session expires.
- **`DELETE`** runs the same recent sign-in check, needs no current code, and removes the credential as in "Removal". A user who lost the device cannot complete a sign-in that includes the TOTP step, so an administrator removes it through the administrator removal flow.

Changing devices is remove, then enroll. There is no endpoint that replaces a secret in one call or returns an existing secret.

### Removal

Removal goes through the user service's `RemoveUserSystemCredential`, never the entity service directly, since `RemoveSystemCredential` neither authorizes nor audits. It refuses a type that is not system-managed, and `checkCredentialRemoval` is unchanged. Its `checkCredentialWrite` requires that the caller may update users in the user's organization unit (`checkUserAccess`) and may control the user (`CanControlEntity`), and refuses a declarative or Control Plane owned user (`checkUserMutable`). Only then does it call the entity service's `RemoveSystemCredential`, publish `user.credential.invalidate` with the credential type, and send the removal notice (see "Notices").

After the credential is removed, the remover asks identity governance to release the `totp` method's lock entry. Governance gains `ReleaseMethodLock`, which clears the lock entry of one method only, under the same boundary checks as `Unlock`, and is audited as an unlock of that method. `Unlock` is not used, since it releases every method, including a password lock the removal has nothing to do with. A failed release is logged and does not undo the removal; the lock then ends on its own schedule.

- **Administrator removal** calls `RemoveUserSystemCredential` with the administrator's own context, never the runtime context, so the organization unit, control, and mutability checks apply to the administrator.
- **Self-service removal** (`DELETE /users/me/totp`) acts only on the token's subject, after the delegated-token and recent sign-in checks. It calls `RemoveUserSystemCredential` with the user's own context: the authorization service lets a user act on their own user record as its owner, so the caller checks pass, as they do for the user's own credential change, and the mutability refusal still applies.

`RemoveCredential` is not used. It runs the `system-entity-credential-update-pre` and `-post` system flows, which revoke the user's sessions and tokens, and stamps the credential update marker, which the refresh grant compares with a refresh token's issue time. Removing an authenticator app takes away an extra factor, not the credential that proves who the user is, so it signs no one out. The entity service gains `RemoveSystemCredential`, which, under the entity lock, removes the type from `ENTITY.SYSTEM_CREDENTIALS` and stamps a separate system attribute, `systemCredentialRemovedAt`, with the same always-increasing nanosecond timestamp the credential update marker uses. It is stamped even when the user holds no app, so a removal also ends a setup that has not stored its secret yet. It is a reserved system attribute, so no user update writes or clears it. The conditional write checks it (see "Enrollment sessions"), so an enrollment begun before a removal cannot store a secret after it. The user's sessions and refresh tokens keep working: an administrator who also wants the user signed out ends their sessions (`DELETE /sessions?userId=` or the Console's sessions page), and a user can end their own (`DELETE /users/me/sessions`). `lastUsedSteps.totp` is left in place; the next enrollment overwrites it.

Removing an app that is not enrolled returns `204` from the Self API with no audit event, and still ends a pending setup; it fails the administration flow node with `FET-1153`.

### Administrator removal flow

Bootstrap ships Default User TOTP Removal Flow (`default-user-totp-removal-flow`), an `ADMINISTRATION` flow in the default organization unit, modeled on the user unlock flow:

```text
START → PermissionValidator (system:user:update, org:user:update)
      → TOTPAuthExecutor (remove)        ← the subject input names the user
      → END
```

```json
{"flowType": "ADMINISTRATION", "flowId": "<flow id>", "inputs": {"subject": "<user id>", "operatorNote": "Lost device"}}
```

The `remove` mode reads the user from the `subject` input, as the identity governance executor's administration modes do, consumes `operatorNote`, and removes the credential as in "Removal", with the administrator's own context. It runs only in `ADMINISTRATION` flows: `modeFlowTypes` limits it to that type, so a flow placing it elsewhere is refused when saved, as the identity governance `suspend` mode is.

The flow has no email node: the removal itself sends the notice (see "Notices"). The user enrolls a new app at their next sign-in.

The server configuration's `flow` section gains `userTotpRemovalFlow.defaultHandle`, which the Console reads to start the flow, as it reads `userUnlockFlow`.

### Direct API verification

`POST /auth/totp/verify` sits behind the Direct Auth Secret guard with the other `/auth/*` routes, is marked public in the permission list like them, and is registered only when the Direct API is enabled.

1. The `assertion` from the first factor is required, unlike the other Direct API verify endpoints where it is optional. It is validated as they validate it and identifies the user.
2. The code is checked through the authn provider's `AuthenticateUser` with the `totp` credential, with the same lockout calls as in a flow.
3. A correct code returns the existing `AuthenticationResponse`, with the assertion updated to include the TOTP factor.

The Direct API never enrolls or removes. A user with no `totp` credential is refused with `400`.

### Authenticator registration

The authenticator registry gains `TOTP` (`AuthenticatorTOTP`) with factor `POSSESSION`, as email and SMS OTP register, so assurance and the authenticator list show it.

### Notices

The user is emailed after an authenticator app is enrolled, in a flow or through the Self APIs, and after it is removed, by the user or an administrator, so they can notice a change they did not make.

- The email goes to the user's primary email address (the user type's primary email attribute), through the default email sender of the `notification` server configuration section (`defaultEmailSenderId`), as the account lock notice does.
- Two notification templates are added, `authenticator-app-added` and `authenticator-app-removed`, with their translations in the `notification` namespace. They state the time, the issuer, and for a removal whether an administrator made it. They never carry the secret, a code, the URI, or the manual key.
- Best effort: no email is sent when the user has no email address or no default sender is configured. The email is sent after the change is stored; a failed send is logged and never fails or undoes the enrollment or removal.

### Events and logging

- Enrollment, in a flow or through the Self APIs, publishes `user.credential.enroll` through the authn provider manager, with credential type `totp`. Passkey enrollment records `passkey` the same way, so enrollment and removal events both name the credential type.
- Removal, by the user or an administrator, publishes `user.credential.invalidate` with credential type `totp`. For administrator removal the actor is the administrator and the target the user.
- Releasing the `totp` lock on removal publishes the unlock audit event with the method `totp`, only when a lock entry was cleared.
- Audit events are written as JSON lines on the stdout audit log, enabled by default (`audit.enabled`) and independent of observability.
- No event, log line or error carries the secret, the URI, the manual key, a code or the session key.

### Data model

No column is added or changed. On PostgreSQL, the `totp:enroll` namespace gets its own `RUNTIME_STORE` partition, `RUNTIME_STORE_TOTP_ENROLL`, which an existing deployment adds with `CREATE TABLE "RUNTIME_STORE_TOTP_ENROLL" PARTITION OF "RUNTIME_STORE" FOR VALUES IN ('totp:enroll');`. SQLite needs no change.

| Data | Where |
|---|---|
| Encrypted secret, parameters, enrollment time | `ENTITY.SYSTEM_CREDENTIALS`, `totp` entry |
| Last accepted time step | `ENTITY_RUNTIME_DATA.RUNTIME_ATTRIBUTES`, `lastUsedSteps.totp` |
| Pending enrollment | `RUNTIME_STORE`, namespace `totp:enroll`, the configured lifetime (300 seconds by default) |

New store operations: `GetLastUsedStep` and the compare-and-set `SetLastUsedStepIfUnchanged`, and the conditional system credential write `AddSystemCredentialIfUnchanged`. New bootstrap resources: the administrator removal flow, its server configuration handle, the `signin:forms.totp.*` translations, and the `authenticator-app-added` and `authenticator-app-removed` notification templates with their translations.

### API

All errors use the existing `Error` format (`code`, `message`, `description`). Codes are strings, so a leading zero is kept. Error codes below are the next free numbers when this specification was written and are confirmed in the implementation pull requests.

**`GET /users/me/totp`** (`api/user.yaml`, `Self` tag): read enrollment.

```json
{ "enrolled": true, "enrolledAt": "2026-11-20T08:15:00Z" }
```

| Status | When |
|---|---|
| `200` | Always for a valid token. `enrolled` is `false` and `enrolledAt` is absent when no app is enrolled |
| `401` | Missing or invalid access token |

**`POST /users/me/totp/register/start`**: start enrollment. No request body.

```json
{
  "otpauthUri": "otpauth://totp/Acme:alice.wu?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Acme&algorithm=SHA1&digits=6&period=30",
  "secret": "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
  "sessionToken": "q3Hk9vT0bJmV2xYzN1aC4dEfGhIjKlMnOpQrStUv",
  "expiresIn": 300
}
```

| Status | Code | When |
|---|---|---|
| `200` | | Enrollment started |
| `401` | `AUTH-4011` | Sign-in too old, with `WWW-Authenticate: Bearer error="insufficient_user_authentication", error_description="A more recent authentication is required", max_age="180"` |
| `401` | | Missing or invalid access token |
| `403` | `USR-1046` | Delegated token |
| `403` | existing suspension error | Account suspended |
| `409` | `USR-1053` | An authenticator app is already enrolled |

**`POST /users/me/totp/register/finish`**: finish enrollment.

```json
{ "sessionToken": "q3Hk9vT0bJmV2xYzN1aC4dEfGhIjKlMnOpQrStUv", "code": "492039" }
```

Response `201`: `{ "enrolled": true, "enrolledAt": "2026-11-26T10:42:07Z" }`.

| Status | Code | When |
|---|---|---|
| `201` | | Code correct; credential stored and time step recorded |
| `400` | `USR-1051` | Wrong code, with attempts left |
| `400` | `USR-1052` | Session missing, expired, already used, belonging to another user, or the last allowed wrong code |
| `401` | | Missing or invalid access token |
| `403` | `USR-1046` | Delegated token |
| `409` | `USR-1053` | An authenticator app was enrolled in the meantime |

**`DELETE /users/me/totp`**: remove the authenticator app. No request body.

| Status | Code | When |
|---|---|---|
| `204` | | Removed, or no app was enrolled; the user stays signed in |
| `401` | `AUTH-4011` | Sign-in too old, with the challenge above |
| `401` | | Missing or invalid access token |
| `403` | `USR-1046` | Delegated token |

The permission list gains entries for `POST /users/me/totp/register/start`, `POST /users/me/totp/register/finish` and `DELETE /users/me/totp`, since only `GET` and `PUT` on `/users/me/**` are listed today. Each route gets a CORS `OPTIONS` handler, as `/users/me/update-credentials` has.

**User responses.** `GET /users/{id}`, `GET /users` and `GET /users/me` include a read-only field when an app is enrolled, beside `verifiedAttributes`:

```json
{ "totp": { "enrolledAt": "2026-11-20T08:15:00Z" } }
```

The field is absent when no app is enrolled. No request model has a field that sets it.

**`POST /auth/totp/verify`** (`api/authentication.yaml`, new `TOTP` tag): verify a code.

```json
{ "assertion": "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9...", "code": "492039" }
```

Response `200`, the existing `AuthenticationResponse`:

```json
{
  "id": "e1b6ba6c-deb2-4d24-87b0-bbf79fa4487c",
  "type": "employee",
  "ouId": "26eec421-f1bb-4deb-a5d3-9ab6554c2ae6",
  "assertion": "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9..."
}
```

| Status | Code | When |
|---|---|---|
| `200` | | Code correct and not used before |
| `400` | existing invalid request error | Missing `assertion` or `code` |
| `400` | `AUTHN-TOTP-1002` | The user has no authenticator app enrolled |
| `401` | | Missing or wrong Direct Auth Secret |
| `401` | existing assertion errors | Invalid assertion |
| `401` | `AUTHN-TOTP-1001` | Wrong or reused code, one error for both |
| `401` | `AUTHN-1011` | The `totp` method or the account is locked |

**Flow execution.** No endpoint changes. The TOTP step adds these flow errors:

| Code | Message | When |
|---|---|---|
| `FET-1148` | Invalid code | Wrong or reused code, or wrong enrollment code. The prompt is returned again |
| `FET-1149` | First factor required | The TOTP step runs before an earlier step authenticated the user, or the authenticated user has no local account |
| `FET-1150` | Set up your authenticator app again | The pending enrollment expired or ran out of attempts; a new QR code is returned and the user replaces the old entry |
| `FET-1151` | Authenticator app already set up | `challenge` or `register` cannot start an enrollment because the user has an app by then, as when another sign-in finished an enrollment meanwhile |
| `FET-1152` | Authenticator app not available | `challenge` or `register` would start an enrollment for a user declared in a resource file, whose credentials cannot change |
| `FET-1153` | Authenticator app not enrolled | `remove` targets a user with no app |

Service errors of the TOTP authn service use the prefix `AUTHN-TOTP-`, as the OTP service's use `AUTHN-OTP-`: `AUTHN-TOTP-1001` for a wrong or reused code and `AUTHN-TOTP-1002` for a user with no app, as above, then `1003` to `1005` for an app already enrolled, an ended enrollment session and a declarative user. An unknown user takes the shared `AUTHN-1008` of the authn services. The default authn provider maps the refusals the flow step acts on, no app, an app already enrolled, an ended enrollment session and a declarative user, to the provider codes `AUP-0012` to `AUP-0015`, so a REST provider that handles `totp` can return them too, and the flow step maps those to the `FET-` codes above.

### UI

**Gate enrollment step.** Shown right after the first factor for a user with no app, and again after a wrong code, with the same QR code and key and the error:

```text
┌ Set up your authenticator app ─────────────────────────┐
│ Scan this QR code with your authenticator app, then    │
│ enter the 6-digit code it shows                        │
│                ┌──────────────┐                        │
│                │   QR CODE    │                        │
│                └──────────────┘                        │
│              [ Open in authenticator app ]             │
│ Can't scan it? Enter this key instead                  │
│ This QR code expires in 4:59                           │
│ Authenticator code                                     │
│ [ _ _ _ _ _ _ ]                                        │
│                     [ Continue ]                       │
└────────────────────────────────────────────────────────┘
```

The QR code is rendered client-side from `totpUri`, never as an image URL, with the four-module light border the QR Code specification requires, so apps detect it on the dark Gate theme too. `QR_CODE` gains an optional `label` for its button; the TOTP template and widget set "Open in authenticator app" through the `signin:forms.totp.*` translations, and without a label the button keeps its fixed text, "Open wallet on this device", for the wallet widget. The key is a `COPYABLE_TEXT` with a new `collapsed` option: only its label, "Can't scan it? Enter this key instead", shows, as a control that reveals the key and its copy button, so the screen stays short for users who scan. The expiry line is a live countdown: `TIMER` gains an optional `source` naming the additional data key that holds the seconds left (`totpExpiresIn`), and an `expiredLabel`. The `TIMER` can hold an action that the Gate sends by itself, with no inputs, once its countdown reaches zero, and not while a submission is in flight. The template nests one that asks `register` for a new QR code, so the screen shows "This QR code has expired. Getting a new one" and then the new QR code without the user doing anything. `register` with no code resumes the session while it is open, so the same QR code comes back, or starts a new one with `FET-1150` when it has ended. The countdown restarts with each response, even when the time left is the same.

**Gate verification step.**

```text
┌ Enter your authenticator code ─────────────────────────┐
│ Enter the 6-digit code from the following entry in     │
│ your authenticator app                                 │
│ Entry      ThunderID                                   │
│ [ _ _ _ _ _ _ ]                                        │
│                       [ Verify ]                       │
└────────────────────────────────────────────────────────┘
```

The entry row is a `KEY_VALUE_LIST` whose source is `totpEntry`, under the description. Its label is the `elements:forms.totp.entry.label` translation, so any screen that shows the entry can translate it, and its value the name the entry was added with, so a user with several entries in their app finds the right one even when it is not the application's name.

On both steps, an error such as `FET-1148` is shown right above the code field rather than at the top of the screen: the `BLOCK` that holds the form sets a new optional `showErrorAbove`, and the Gate shows the step's error above that block, between the countdown or entry and the code field. A step without it keeps the error at the top.

**Create-application wizard.** The Multi-factor login section gains an "Authenticator app (TOTP)" toggle beside Email OTP and SMS OTP. It has no issuer field, since the issuer comes from configuration. `generateFlowGraph` adds the TOTP step after the first factor; when more than one second factor is on, its `mfa_choose_channel` prompt, titled "Verify your identity", offers each enabled option ("Use authenticator app", "Email me a code", "Text me a code"), with text from the `signin:forms.mfa_choose.*` translations. In that choice a user without an app does not set one up on the first factor alone, so picking the authenticator app cannot skip the other second factor. "Use authenticator app" leads to `verify` with no code, which asks a user who has an app for a code and fails, with no error, for a user who has none. Its failure exit leads to a prompt titled "Set up your authenticator app" (`signin:forms.totp.setup_guard.*`), saying a one-time code comes first, whose Continue action runs the Email OTP steps (SMS OTP when Email OTP is off). Once that code passes, `register` starts the setup and shows the QR code. With the authenticator app as the only second factor, `challenge` sets the app up right after the first factor. When the toggle is on, an info note under it says users declared in a resource file can't set up an authenticator app: "Users declared in a resource file can't set up an authenticator app, so they can't sign in to this application." when it is the only second factor, or "Users declared in a resource file can't set up an authenticator app, so they need to choose another second factor." when Email OTP or SMS OTP is also on.

```text
┌ Multi-factor login ───────────────────────────────────┐
│ [x] Require a second factor                            │
│     [x] Authenticator app (TOTP)                       │
│     [ ] Email OTP                                      │
│     [ ] SMS OTP                                        │
└────────────────────────────────────────────────────────┘
```

**Flow builder.** Console names say "TOTP" for developers; end-user text says "authenticator app". The executor palette gains a "TOTP Executor" with the sign-in steps Check TOTP (`challenge`), Verify TOTP (`verify`) and Register TOTP (`register`), whose descriptions say "authenticator app"; each has fixed inputs and success, failure and incomplete exits. Selecting a TOTP step opens its properties panel, which has no settings and shows an info note: "Users declared in a resource file can't set up an authenticator app, so they can't get past this step." `challenge` goes on success to the code prompt, for a user with an app, and on incomplete to the enrollment prompt; its failure exit is left unwired. The widget list gains "TOTP", described as a second factor with a code from an authenticator app, including setting the app up: the three steps with the code and enrollment prompts, connected to the flow's authorization step when it has one and otherwise to its auth assert. Create flow offers a "Password + TOTP" sign-in template in the MFA group, beside Password + SMS OTP and Password + Email OTP. On the canvas, the timer's nested action is drawn as the timer's own exit, an outlined "When the timer runs out" row with a clock icon and a handle, with a tooltip saying it is taken automatically when the countdown ends; it is not a button. The `QR_CODE` element has a label field and the `TIMER` element an editable expired label. Preview fills the QR code, key, entry row and countdown with sample data.

**Configurations, TOTP tab.** Comes with the `totp` server configuration section. Two cards: "Name in authenticator apps" holds the issuer name with a preview of the entry (`Issuer: account`); "Enrollment" holds the session lifetime in minutes and the wrong codes per enrollment. Each field shows whether it holds the default or a custom value, and "Reset to default" returns it to the deployment value. The tab is read-only when a declarative `server_configs/totp.yaml` sets the section.

```text
┌ TOTP ─────────────────────────────────────────────────┐
│ Name in authenticator apps                             │
│ Issuer name  (Default)                                 │
│ [ ThunderID                                      ]     │
│ Preview: ThunderID: alex@example.com                   │
│                                                        │
│ Enrollment                                             │
│ Enrollment session lifetime  (Default)  [ 5 ] minutes  │
│ Wrong codes per enrollment   (Default)  [ 5 ]          │
└────────────────────────────────────────────────────────┘
```

**Console user page, General tab, Credentials section.** An "Authenticator app" row beside the password row shows whether an app is enrolled and when. "Remove" starts the administration flow `userTotpRemovalFlow.defaultHandle` names, after a confirmation that says the user sets up a new app at next sign-in and stays signed in, with a pointer to the user's sessions for signing them out. Hidden when no app is enrolled or no handle is set.

```text
┌ General ▸ Credentials ────────────────────────────────┐
│ Password                         [ Set new value ]     │
│ Authenticator app   Set up on 20 Nov 2026    [ Remove ]│
└────────────────────────────────────────────────────────┘
```

**Console account status.** A `totp` lock is shown as "Authenticator app" in the user's lock details, beside "Password or other stored credential" and "One-time password".

**SDKs.** React and Vue render `QR_CODE`; iOS, Android and Flutter render `QR_CODE` and `COPYABLE_TEXT`. The React SDK gains a self-service component, `AuthenticatorApp` with a `BaseAuthenticatorApp` for custom styling, as `ChangeCredential` does for passwords: it shows whether an app is enrolled, enrolls one through the Self APIs (QR code, manual key, code), asks the user to sign in again on `AUTH-4011`, and removes the app. These changes are in the SDK repositories.

### Configuration

| Key | Level | Default | Use |
|---|---|---|---|
| `totp.issuer` | Deployment | Empty, so the product name | New. The issuer authenticator apps show. Trimmed; at most 100 characters |
| `totp.enrollment.validity_period_seconds` | Deployment | 300 | New. How long a pending enrollment can be finished. 1 to 3600 |
| `totp.enrollment.max_attempts` | Deployment | 5 | New. Wrong codes per enrollment session before it is discarded. 1 to 20 |
| `totp` section (`issuer`, `enrollment.validityPeriodSeconds`, `enrollment.maxAttempts`) | Server configuration | The deployment values | New, with the Console settings. Follows the `accountAccess` pattern: the deployment values are its base layer, and values set through the API, the Console or a declarative resource are applied over them field by field. A declarative resource that sets it makes it read-only. Values are checked against the same bounds as the deployment values: an API or Console save out of range is refused, and a declarative resource out of range stops the server |
| `user.self_service.max_authentication_age_seconds` | Deployment | 180 | Existing. How old a sign-in may be for `register/start` and `DELETE /users/me/totp` |
| `flow.userTotpRemovalFlow.defaultHandle` | Server configuration, `flow` section | `default-user-totp-removal-flow` (bootstrap) | Names the flow the Console's Remove action starts; when empty, the action is hidden |

The Helm chart sets the `totp` deployment values through `configuration.totp` (`issuer`, `enrollment.validityPeriodSeconds`, `enrollment.maxAttempts`), as it does the `passkey` ones. The `totp` deployment values are carried in the `authn` package's configuration and checked at startup: a value out of range stops the server with an error naming the key. A value left unset or at `0` takes the default, so `0` cannot be told apart from an unset value; a negative value or one above the maximum stops the server. The code parameters and the accepted window are constants. The TOTP flow step has no settings of its own; its properties panel shows only the note about declared users. The TOTP settings apply to the whole server: the deployment values above, and the Configurations page's TOTP tab once the `totp` server configuration section is added.

## Requirements

### R1. Verify a code at sign-in

**Requirement:** An enrolled user proves possession of their authenticator app with a six-digit code after the first factor.

**Acceptance criteria:**

- **AC1.1:** Given an enrolled user who passed the first factor and has no code accepted for the current time step, when they submit the code for the current time step, then the step completes and the flow's assurance includes TOTP.
- **AC1.2:** Given an enrolled user with no code accepted for the previous time step or a later one, when they submit the code for the previous time step, then it is accepted.
- **AC1.3:** Given an enrolled user, when they submit a code for two steps ago or the next step, then it is refused with `FET-1148` and the prompt is returned.
- **AC1.4:** Given an enrolled user, when they submit `"012345"` that matches, then it is accepted with the leading zero kept.
- **AC1.5:** Given a code that is not six ASCII digits, when it is submitted, then it is refused as a wrong code.

### R2. Never the only factor

**Requirement:** A TOTP code never authenticates a user on its own.

**Acceptance criteria:**

- **AC2.1:** Given a flow whose TOTP step runs before any step authenticates the user, when it runs, then it fails with `FET-1149` and nothing is sent or stored.
- **AC2.2:** Given a flow where `IdentifyingExecutor` identifies the user from a username and the TOTP step follows with no authentication step between them, when the TOTP step runs, then it fails with `FET-1149`.
- **AC2.3:** Given a Direct API request without `assertion`, when `POST /auth/totp/verify` is called, then it is refused with `400`.

### R3. Prevent replay

**Requirement:** Each code is accepted at most once, for every application and way in.

**Acceptance criteria:**

- **AC3.1:** Given a code accepted in a sign-in flow, when the same code is submitted again in the same time step, at the same or another application, then it is refused with the same error as a wrong code.
- **AC3.2:** Given a code accepted through the Direct API, when it is submitted in a sign-in flow, then it is refused.
- **AC3.3:** Given two concurrent requests with the same correct code, when both are processed, then exactly one succeeds.
- **AC3.4:** Given an accepted code for the current step, when the code for the previous step is submitted, then it is refused.

### R4. Lock TOTP after wrong codes

**Requirement:** Wrong and reused codes count toward the `totp` method lockout from flows and the Direct API.

**Acceptance criteria:**

- **AC4.1:** Given the default policy, when 5 wrong codes are submitted within an hour, then the `totp` method is locked and the user is emailed.
- **AC4.2:** Given a locked `totp` method, when a correct code is submitted, then it is refused, in a flow with the lock error and through the Direct API with `AUTHN-1011`.
- **AC4.3:** Given the default `authentication_method` granularity and a locked `totp` method, when the user signs in with a password alone in another flow, then the password is accepted.
- **AC4.4:** Given wrong codes submitted through both a flow and the Direct API, when they are counted, then they count toward the same lock.

### R5. Enroll on the first sign-in

**Requirement:** A user with no authenticator app enrolls one in the sign-in flow and is signed in.

**Acceptance criteria:**

- **AC5.1:** Given a user with no `totp` credential who passed the first factor, when `challenge` runs, then the response carries `totpUri`, `totpSecret`, `totpExpiresIn`, a `QR_CODE`, a `COPYABLE_TEXT` and an `OTP_INPUT`, and the flow context holds only the session key.
- **AC5.2:** Given that prompt, when the user submits a correct code, then the credential is stored encrypted, the time step is recorded, `user.credential.enroll` is published and the step completes without asking for another code.
- **AC5.3:** Given that prompt, when the user submits a wrong code, then the prompt is returned with `FET-1148` and the same secret in `totpUri` and `totpSecret`, with `totpExpiresIn` lower by the time passed, and at the configured attempt limit (5 by default) a new QR code is returned with `FET-1150`.
- **AC5.4:** Given an expired enrollment session, when the user submits a code, then a new QR code is returned with `FET-1150`.
- **AC5.5:** Given a completed enrollment, when the user signs in again, then they are asked for a code and no QR code is returned.
- **AC5.6:** Given a user with no app, when `challenge` runs, then it asks for the first code with the QR code data and no error, and its `onIncomplete` enrollment prompt shows the QR code, with no screen before it.
- **AC5.7:** Given two sign-ins showing QR codes to the same user, when one finishes the enrollment, then the other fails with `FET-1151` when it submits a code, correct or wrong, and the user keeps the first app.
- **AC5.8:** Given a user whose `totp` method is locked and who has an app, when `challenge` runs after the first factor, then it fails with the stated lock error and no code prompt is shown.
- **AC5.9:** Given several sign-ins of the same user whose enrollments finish at the same moment, when they are processed, then exactly one stores a credential and signs in, and the others fail with `FET-1151`.
- **AC5.10:** Given a user declared in a resource file who has no app and passed the first factor, when `challenge` runs, then it fails with `FET-1152`, no enrollment session starts, and no `totpUri` or `totpSecret` is returned.

### R6. Enroll through the Self APIs

**Requirement:** A signed-in user enrolls an authenticator app with their own token and a recent sign-in.

**Acceptance criteria:**

- **AC6.1:** Given a token whose `auth_time` is within the configured age and no enrolled app, when `register/start` is called, then `200` returns the URI, manual key, session token and `expiresIn` (300 by default), with the configured issuer.
- **AC6.2:** Given a token whose `auth_time` is older than the configured age, or absent, when `register/start` is called, then `401` with `AUTH-4011` and the `insufficient_user_authentication` challenge with `max_age` is returned.
- **AC6.3:** Given an enrolled app, when `register/start` is called, then `409` with `USR-1053` is returned.
- **AC6.4:** Given a session started by user A, when user B calls `register/finish` with it, then `400` with `USR-1052` is returned and A's session is unchanged.
- **AC6.5:** Given two sessions for the same user, when both finish with correct codes concurrently, then one returns `201` and the other `409`, and the stored secret is the one the `201` confirmed.
- **AC6.6:** Given a delegated token, when any Self API is called, then `403` with `USR-1046` is returned.

### R7. Never return the secret after enrollment

**Requirement:** The secret leaves ThunderID only during its enrollment session, to the user enrolling it.

**Acceptance criteria:**

- **AC7.1:** Given an enrolled user, when `GET /users/me/totp`, `GET /users/me` or `GET /users/{id}` is called, then the response has no secret, URI or manual key.
- **AC7.2:** Given an enrolled user, when resources are exported, then no `totp` credential is in the export.
- **AC7.3:** Given an enrollment or verification at debug log level, when the logs are read, then they contain no secret, URI, manual key, code or session key.
- **AC7.4:** Given the stored `totp` entry, when it is read from the database, then `secret` is AES-GCM ciphertext.
- **AC7.5:** Given a credentials payload with a `totp` key on `update-credentials`, when it is submitted, then it is refused.
- **AC7.6:** Given an enrollment session that finished, expired or ran out of attempts, or one started by another user, when it is resumed, then no URI or manual key is returned.

### R8. Remove the app as the user

**Requirement:** A user removes their own authenticator app with a recent sign-in and no current code.

**Acceptance criteria:**

- **AC8.1:** Given a token with a recent `auth_time` and an enrolled app, when `DELETE /users/me/totp` is called, then `204` is returned, the credential is gone, `user.credential.invalidate` is published, and the user's sessions, access token and refresh tokens keep working.
- **AC8.2:** Given a token whose sign-in is too old, when `DELETE` is called, then `401` with `AUTH-4011` and the challenge is returned and the app stays.
- **AC8.3:** Given no enrolled app and a pending setup, when `DELETE` is called, then `204` is returned, nothing is audited, and the setup can no longer be finished.
- **AC8.4:** Given a removed app, when the user next signs in through a flow with the TOTP step, then they are asked to enroll.
- **AC8.5:** Given an enrollment started before a removal, when it is finished after the removal, then it is refused: `400` with `USR-1052` through the Self API, or a new QR code with `FET-1150` in a flow.

### R9. Remove the app as an administrator

**Requirement:** An administrator with user-update permission removes a user's authenticator app through an administration flow.

**Acceptance criteria:**

- **AC9.1:** Given an administrator with `system:user:update` or `org:user:update`, when the removal flow runs for an enrolled user, then the credential is removed, `user.credential.invalidate` names the administrator as actor, and the user's sessions keep working.
- **AC9.2:** Given a caller without either permission, when the flow starts, then it is refused by the permission check and nothing is removed.
- **AC9.3:** Given a flow that places `TOTPAuthExecutor` mode `remove` in a flow type other than `ADMINISTRATION`, when it is saved, then it is refused.
- **AC9.4:** Given a user with no app, when the flow runs, then the node fails with `FET-1153`.
- **AC9.5:** Given an administrator with `org:user:update` in organization unit A, when the flow runs for a user in organization unit B, then the removal is refused and the app stays.
- **AC9.6:** Given a declarative user, when the flow runs for them, then the removal is refused and nothing changes.
- **AC9.7:** Given a user whose `totp` method is locked and whose password method is locked, when the removal flow runs, then the `totp` lock is released, the password lock stays, and at their next sign-in the user is asked to enroll a new app.

### R10. Verify through the Direct API

**Requirement:** A Direct API client verifies a code after the first factor and gets an updated assertion.

**Acceptance criteria:**

- **AC10.1:** Given a valid Direct Auth Secret, a first-factor assertion and a correct code, when `POST /auth/totp/verify` is called, then `200` returns the `AuthenticationResponse` with an assertion that includes TOTP.
- **AC10.2:** Given a wrong or reused code, when it is called, then `401` with `AUTHN-TOTP-1001` is returned for both.
- **AC10.3:** Given a user with no app, when it is called, then `400` with `AUTHN-TOTP-1002` is returned.
- **AC10.4:** Given a missing or wrong Direct Auth Secret, when it is called, then `401` is returned before the code is checked.
- **AC10.5:** Given the Direct API is disabled, when it is called, then the route does not exist.

### R11. Offer TOTP in the Console

**Requirement:** An administrator adds TOTP to an application's sign-in and manages a user's enrollment in the Console.

**Acceptance criteria:**

- **AC11.1:** Given the create-application wizard with "Authenticator app (TOTP)" on, when the application is created, then its flow has a TOTP step after the first factor.
- **AC11.2:** Given "Authenticator app (TOTP)" and Email OTP both on, when the flow is generated, then the second-factor prompt offers "Use authenticator app" and "Email me a code".
- **AC11.3:** Given the flow builder, when the "Password + TOTP" template is chosen, then it creates a valid flow with the TOTP step.
- **AC11.4:** Given a user with an enrolled app, when an administrator opens the Credentials section of the user's General tab, then it shows the enrollment date and a Remove action that runs the removal flow.
- **AC11.5:** Given the Gate enrollment step, when it renders, then the QR button reads "Open in authenticator app", translated, and the manual key can be copied.
- **AC11.6:** Given the Configurations TOTP tab, when an administrator saves the issuer "Acme Corp", then the next enrollment's URI uses it; when they reset it to default, the deployment value or the product name applies again.
- **AC11.7:** Given the enrollment prompt, when its countdown reaches zero, then the Gate sends the timer's nested action once with no inputs, `register` returns the prompt with the same secret while the session is open, or a new QR code with `FET-1150` once it has ended, and the countdown starts again.
- **AC11.8:** Given the enrollment prompt, when it is shown, then the manual key is hidden behind "Can't scan it? Enter this key instead" until the user selects it, and selecting it shows the key with a copy control.
- **AC11.9:** Given a wrong code on the enrollment or code prompt, when the prompt is shown again, then the error is shown above the code field.
- **AC11.10:** Given "Authenticator app (TOTP)" and Email OTP both on, when a user without an app picks "Use authenticator app", then the QR code is shown only after the email code passes.

### R12. Name the entry in authenticator apps

**Requirement:** The entry a user adds to their authenticator app is titled with the configured issuer, or the product name, and labeled with something the user recognizes, never their user ID.

**Acceptance criteria:**

- **AC12.1:** Given `totp.issuer: "Acme Store"`, when a user enrolls, in a flow or through the Self APIs, then the URI's issuer is `Acme Store`.
- **AC12.2:** Given `totp.issuer` empty or only spaces, when a user enrolls, then the URI's issuer is the product name.
- **AC12.3:** Given a user whose type's display attribute is `email` with `alice@example.com`, when they enroll, then the label is `<issuer>:alice@example.com`.
- **AC12.4:** Given a user type with no display attribute, or a user with no value for it, when they enroll, then the label is the issuer alone and the URI does not contain the user ID.
- **AC12.5:** Given `totp.issuer` longer than 100 characters, when the server starts, then it does not start, with an error naming `totp.issuer`.
- **AC12.6:** Given a user who enrolled while the issuer was `Acme Store`, when the issuer is changed to `Acme Corp` and the user signs in, then the code prompt's `totpIssuer` and the value of its `totpEntry` row are `Acme Store`, the name of the entry in their app.

### R13. Notify the user of enrollment and removal

**Requirement:** A user with an email address is emailed, best effort, when an authenticator app is added to or removed from their account.

**Acceptance criteria:**

- **AC13.1:** Given a user with an email address and a default email sender configured, when they enroll an app, in a flow or through the Self APIs, then they receive the `authenticator-app-added` email.
- **AC13.2:** Given the same user, when their app is removed, by them or by an administrator, then they receive the `authenticator-app-removed` email, which says when an administrator made the change.
- **AC13.3:** Given a user with no email address, or no default email sender configured, when they enroll or their app is removed, then no email is sent and the enrollment or removal succeeds.
- **AC13.4:** Given the email sender fails, when an app is enrolled or removed, then the change stays and the failure is logged.
- **AC13.5:** Given any notice, when it is read, then it contains no secret, code, URI, or manual key.

### R14. Configure the enrollment limits

**Requirement:** A deployment sets how long an enrollment session lasts and how many wrong codes it accepts, within safe bounds.

**Acceptance criteria:**

- **AC14.1:** Given `totp.enrollment.validity_period_seconds: 600`, when an enrollment starts, then `expiresIn` is 600 and the pending enrollment expires after 600 seconds.
- **AC14.2:** Given `totp.enrollment.max_attempts: 3`, when 3 wrong codes are submitted in one session, then the session is discarded and the next attempt gets a new QR code.
- **AC14.3:** Given a negative lifetime or attempt limit, a lifetime above 3600 seconds, or an attempt limit above 20, in `deployment.yaml`, when the server starts, then it does not start, with an error naming the key.
- **AC14.4:** Given neither value set, or either set to `0`, when an enrollment starts, then the lifetime is 300 seconds and the limit is 5.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-30 | Initial specification. |
