# Extension Executor Specification

- **Status:** Draft
- **Version:** 0.11
- **Related documents:**
  - Discovery issue #5555 (ThunderID Extensibility: extension model and authentication)
  - Design discussion #5659 (Extension executor: architecture, response contract and custom authentication)
  - Threat model: added in #5746, not yet in this tree
  - Flow conditions issue #5145

## Summary

Organizations need ThunderID flows to consult their own services: to stop a sign-in a risk engine rejects, to check a credential against an internal list, to authenticate with a method ThunderID does not implement, or to bring in data that only their systems hold. Today the only outbound call in a flow is the HTTP request executor. It fails open by default, passes upstream error text to users, and has no outcome contract.

This specification adds three things:

- an **extension executor**, a flow step that calls an organization's service and acts on a fixed response contract. The request mirrors the step's own flow context and the response mirrors the step's own result, so an HTTP extension sees and answers what an in-process extension would;
- an **HTTP endpoint connection**, a connection type that holds where and how to reach that service;
- two **authentication executors**, flow steps that turn an identity a service verified into a session for a local user: the **extension authentication executor**, which asks the service to authenticate the user, and the **extension federation executor**, which sends the user to the service's own page to sign in. Each reaches its service through its own connection type, an **authentication endpoint connection** (shown in the console as Authentication endpoint (Custom)) or an **Identity Provider (Custom) connection**, both backed by an identity provider so that they carry attribute mapping and account linking.

**The governing design decision:** the extension executor is blind to identity. It can only add data to the flow, under a closed set of four outcomes. Anything that changes who the user is lives in a separate, explicitly placed step (an authentication executor), so the power to sign a user in is never a property of an ordinary extension.

**In scope:**

- flows of every type;
- server-to-server calls from ThunderID;
- the console and API to configure them.

**Out of scope** (future specifications):

- asynchronous approval;
- non-blocking notifications;
- surfaces outside flows;
- recording an authentication method and assurance level for logins through the authentication executors;
- OAuth client credentials or mutual TLS on the back channel;
- branching on returned values (#5145).

## Architecture

```mermaid
flowchart LR
  subgraph TID[ThunderID]
    direction LR
    FE[Flow engine] --> EX[Extension executor]
    FE --> AX[Extension authentication and federation executors]
    AX --> AP[Authn provider manager]
    AP --> XA[Extension authn service]
    AX -. GetResolvedConnection .-> XA
    XA --> IDP[(IDP)]
    EX -. GetResolvedConnection .-> HC[HTTP connection service]
    HC --> ST[(HTTP_CONNECTION)]
    CA[Connections API and console] --> HC
    CA --> IDP
    FM[Flow management] -. usages .-> HC
    FM -. usages .-> IDP
  end
  EX == "HTTPS POST" ==> SVC[Organization's service]
  AX == "HTTPS POST" ==> SVC
```

| Component | Owner package | Responsibility | Existing seam used |
|---|---|---|---|
| Extension executor | `internal/flow/executor` | Build the request, call the service, evaluate the response, route the flow, store data | Executor registry and catalog (`executormeta`), `ExecutorDependencies` |
| HTTP connection service | `internal/connection/httpconnection` | Store, validate and resolve HTTP endpoint connections | Connection routes, declarative resources, export and import, `cmodels` encryption |
| Extension authentication and federation executors | `internal/flow/executor` | Call the service and sign in the identity it verified | Executor registry and catalog (`executormeta`), authn provider manager |
| Extension authn service | `internal/authn/extensionauth` | Resolve a connection's endpoints, apply its credential through `httpauth`, and build the authentication result through the connection's attribute configuration | IDP service, `httpauth`, OAuth authn core service |
| Authentication endpoint and Identity Provider (Custom) connections | `internal/connection`, `internal/idp` | Store and validate the two connection types as identity providers of type `EXTENSION_AUTHENTICATION` and `EXTENSION_FEDERATION` | Connection routes, IDP properties, attribute configuration, declarative resources, `cmodels` encryption |
| `extensionVerifiedEntityID` credential type | `internal/authnprovider` | The internal path the authentication executors authenticate through | `InternalCredentialTypes`, authn provider manager, default provider dispatch |
| Usage tracking | `internal/flow/mgt`, `internal/system/resourcedependency` | Report flows that reference a connection; block its deletion | Dependency registry |
| Console and flow builder | `frontend/packages/configure-connections`, `configure-flows` | Configure connections and the two steps | Connection wizard, executor property panels |

The extension executor is a utility executor and cannot set the authenticated user. The two authentication executors are authentication executors, which is what allows them to.

## Detailed design

### Extension executor: node properties

| Property | Type | Default | Meaning |
|---|---|---|---|
| `connectionId` | string | required | The HTTP endpoint connection to call. |
| `inputKeys` | string array | empty | The user inputs to send. See *Request construction*. |
| `runtimeDataKeys` | string array | unset | Restricts the runtime data sent. See *Request construction*. A property of this step only: the authentication executors do not support it and a flow that sets it on one is refused at save. |
| `responseKeys` | string array, or a comma-separated string | unset | The response fields to store. Unset stores all fields that are allowed. |
| `maxAttempts` | integer from 1 to 20 | 5 | The `FAILED` and `INCOMPLETE` answers the step accepts in one flow execution. After that the step fails with `ErrExtensionAttemptsExceeded` and makes no call. While the step waits for the browser to return from the service's page, only returns without a code are counted, and reaching the limit then ends the request with an internal server error rather than following `onFailure`, since a copied execution ID and challenge token would otherwise carry the flow on. |

Validation:

- The step calls only through an HTTP endpoint connection; there is no inline URL. A flow whose extension step has no `connectionId` is refused at save. A step that still reaches run time without one fails with `ErrExtensionConfigInvalid` (configuration invalid) before any call.
- `inputKeys` and `runtimeDataKeys` must be string arrays. `responseKeys` may be a string array or a comma-separated string.
- Keeping every endpoint in a connection means credentials are always stored encrypted and the `https` rule (AC2.7) always applies. For local development, use a connection with authentication `none` and an `http` URL.

### Extension executor: endpoint resolution

- The executor calls `GetResolvedConnection` on every execution. That returns the URL, the timeout and the final header map, with the authentication header applied and secrets decrypted in memory only. A step with no connection configured, or whose connection does not exist, fails the node with `ErrExtensionConfigInvalid`, and no call is made. Like any failure of the node, it follows the step's `onFailure` route when there is one. A connection that exists but cannot be resolved, such as one whose URL, timeout or credential cannot be read, is a failure inside ThunderID: the request ends with an internal server error, with `errorKind` `internal` in the audit event, and no call is made.
- The embedded engine (`pkg/thunderidengine`) has no connection resolver, so an extension step run there fails with `ErrExtensionConfigInvalid`.

### Extension executor: request construction

The request is a `POST` with:

- `Content-Type: application/json`;
- `X-Correlation-ID`, the flow's trace ID, unless a configured header supplies it;
- the connection's headers, with its authentication applied.

This is the body of the generic extension step. The two authentication executors send their own, smaller bodies (see *Extension authentication executors*). The body mirrors the step's flow context (`providers.NodeContext`), field for field and under the same names, so that a service written for HTTP and an extension running inside ThunderID see the same information. Only the parts that are safe to leave the server are carried:

```json
{
  "version": "1",
  "executionId": "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b",
  "flowType": "AUTHENTICATION",
  "currentAction": "<action>",
  "currentNodeId": "<node id>",
  "userInputs":  { "<inputKey>": "<value>" },
  "runtimeData": { "<key>": "<value>" },
  "application": { "id": "<id>", "ouId": "<ou id>", "name": "<name>", "type": "<type>" },
  "authUser": {
    "<provider>": {
      "entityReference": { "entityId": "<id>", "entityCategory": "user", "entityType": "<type>", "ouId": "<ou id>" }
    }
  }
}
```

| Field | Source | Notes |
|---|---|---|
| `version` | contract | Fixed at `"1"` by this specification. A future incompatible contract uses a new value; ThunderID never changes the meaning of a published version. Version 1 is unreleased, so the authentication executors' bodies and the `authenticatedUser` answer are part of version 1 as this specification defines them. From the first release, their meaning is fixed as well. |
| `executionId` | `ExecutionID` | The same on every call within one flow execution, so a service can correlate calls, including the call made when a redirected user returns. |
| `flowType`, `currentAction`, `currentNodeId` | the fields of the same name | `currentAction` is omitted when empty. |
| `userInputs` | `UserInputs` | Filtered by `inputKeys`, below. |
| `runtimeData` | `RuntimeData` | Filtered by class and by `runtimeDataKeys`, below. |
| `application` | `Application` | `id`, `ouId`, `name` and `type` only. The inbound authentication configuration, which carries client secrets, is never sent. |
| `authUser` | `AuthUser` | The same layout, provider name to state, with each state reduced to its `entityReference`. Provider tokens and attributes are never sent. `{}` before anyone is authenticated. |

Never sent: node properties, shared runtime data, forwarded data, the execution history, the executor mode, and the node's declared inputs.

**User inputs:**

- Only the inputs named in `inputKeys` are sent, and only those present in the flow.
- An unset or empty `inputKeys` sends `{}`.
- Credentials (password and OTP inputs) are therefore sent only when an administrator names them on that node, for example on an extension that performs authentication.

**Runtime data**, in three classes:

| Class | Members | Sent |
|---|---|---|
| Secret engine state | `otpSessionToken`, `consent_session_token`, `oauthState`, `oidcNonce`, `magicLinkUsedJti`, `storedInviteToken`, `inviteLink`, `magicLinkURL`, `ssoSessionHandle`, `ssoSessionId`, `tokenFamilyId`, `candidateUsers`, `failureReasonJSON`, `openid4vpVerificationState`, `passkeySessionToken`, `linkingCheckpoint`, and every SSO checkpoint key (names starting with an SSO session key followed by a checkpoint suffix) | Never, even when named. |
| Other engine keys | Every other key on the reserved list (see *Response storage*), for example `clientId`, `requested_permissions`, `ouId`, `externalIdentity`, `linkingCandidateUserIds`, `linkingVerificationRequested`, `ownerId`, `categoryType`, `defaultOUID` | Only when named in `runtimeDataKeys`. Exception: `applicationId` and `userID` are sent by default when present. |
| Flow data | Every key not on the reserved list, such as data stored by earlier extensions | Only when named in `runtimeDataKeys`. |

Without `runtimeDataKeys`, a service therefore receives only `applicationId` and `userID`. Data an earlier extension stored never reaches a later one unless an administrator names it on that later step, so one service cannot read another's answers by default.

### Extension executor: the call

- The HTTP client does not follow HTTP redirects. A 3xx response is evaluated like any other status. Following one would resend the request's headers, including its credential, to another host. This is separate from sending the user's browser to a service's page, which the response asks for explicitly (see *Redirect to the service's page*).
- The client uses the server's TLS settings.
- Private and loopback addresses are allowed, because endpoints are set only by administrators. This allows on-premise services.
- The response body is read up to 64 KiB (65 536 bytes). A larger body makes the outcome `ERROR` without being parsed.
- A timeout is not retried.

### Extension executor: response format

A service answers with HTTP status 2xx and a JSON object. This is what a service author implements:

| Field | When | Meaning |
|---|---|---|
| `actionStatus` | Always | `SUCCESS`, `FAILED`, `INCOMPLETE` or `ERROR`. Case-sensitive. |
| `failureReason` | With `FAILED` or `INCOMPLETE`, optional | A machine-readable code, up to 64 characters from `[A-Za-z0-9_.-]`. Passed to the client application as `params.reason`, except for a credential failure (see *Failure information and user messages*). |
| `failureDescription` | With `FAILED` or `INCOMPLETE`, optional | Text for the user, shown as plain text and cut to 256 characters. |
| `redirectUrl` | With `INCOMPLETE`, optional | An absolute `http` or `https` URL to send the user's browser to (see *Redirect to the service's page*). |
| Any other top-level field | Optional | Data for later steps, stored as text when allowed by `responseKeys`. It must not use a reserved key (see *Response storage*). |

Allow the user through, and give later steps data:

```json
{
  "actionStatus": "SUCCESS",
  "riskScore": "12",
  "riskReason": "known_device"
}
```

Refuse, with a message for the user:

```json
{
  "actionStatus": "FAILED",
  "failureReason": "high_risk",
  "failureDescription": "Sign-in blocked. Contact support."
}
```

Ask for more input through the step's `onIncomplete` prompt:

```json
{
  "actionStatus": "INCOMPLETE",
  "failureReason": "otp_required",
  "failureDescription": "Enter the code we sent you."
}
```

Send the user to the service's own page, then answer `SUCCESS` or `FAILED` when the step calls again for the same `executionId`:

```json
{
  "actionStatus": "INCOMPLETE",
  "redirectUrl": "https://pin.example.com/entry?flowId=019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b"
}
```

Report that the service could not decide; the user sees only a generic error:

```json
{
  "actionStatus": "ERROR",
  "failureReason": "upstream_unavailable"
}
```

An answer that breaks these rules is treated as `ERROR`, as the next section sets out.

### Extension executor: response evaluation

The outcome is decided in this order:

1. The status code is outside 200 to 299: **`ERROR`**.
2. The body is empty, is not a JSON object, or exceeds the size cap: **`ERROR`**.
3. `actionStatus` is missing, is not a string, or is not one of the four values (the comparison is case-sensitive): **`ERROR`**.
4. `actionStatus` is `INCOMPLETE` and `redirectUrl` is present, not empty and not `null`, but is not an absolute `http` or `https` URL: **`ERROR`**.
5. Otherwise, the value of `actionStatus`.

| Outcome | Executor status | Flow continues at | Client error | Runtime data |
|---|---|---|---|---|
| `SUCCESS` | complete | `onSuccess` | none | Response fields stored; earlier `failureReason` and `failureDescription` reset to `""` |
| `FAILED` | failure | `onFailure`, or ends the flow with an error if none is set | `ErrExtensionActionFailed`, or `ErrInvalidCredentials` for a credential failure | `failureReason` and `failureDescription` stored |
| `INCOMPLETE` | user input required | `onIncomplete`, which must lead to a prompt; without `onIncomplete`, the flow ends with ThunderID's internal server error | `ErrExtensionInputRequired` when a message exists, or `ErrInvalidCredentials` for a credential failure | Response fields plus `failureReason` and `failureDescription` stored; nothing is stored when the step has no `onIncomplete` |
| `INCOMPLETE` with `redirectUrl` | external redirection | The user's browser goes to `redirectUrl`; the flow pauses on this step and runs it again when the browser returns | none | Response fields stored |
| `ERROR` | failure | `onFailure`, or ends the flow with an error | `ErrExtensionCallFailed` (generic) | unchanged |

On `ERROR`, nothing from the response reaches the client. `failureReason` appears only in the audit event (see *Audit event*); `failureDescription` is not recorded.

### Extension executor: redirect to the service's page

Some services collect input on their own page, such as a PIN pad or a document upload, and need the user's browser there. A service asks for that by answering `INCOMPLETE` with `redirectUrl`:

```json
{
  "actionStatus": "INCOMPLETE",
  "redirectUrl": "https://pin.example.com/entry?flowId=<executionId>"
}
```

- The step returns external redirection with `redirectUrl` as the redirect URL, as the federated authentication steps do. ThunderID's client SDK adds a random `state` to the URL and stores it.
- The service sends the browser back to the ThunderID gate's callback, `<gate>/callback?code=<value>&state=<the same state>`. The gate checks `state`, and the SDK resumes the flow with the stored execution ID and the input `code`.
- The step runs again. The new request carries the same `executionId`, so the service can return the outcome it recorded for that execution, which is evaluated as usual. The returned `code` is always sent, so the service can bind the return to the browser it issued the code to. The generic step sends it as `userInputs.code`, and the federation executor's return call sends it as a top-level `code` (see *Extension authentication executors*). A return without a code is refused: the browser is sent back to the service's page with `ErrExtensionReturnNotVerified`, and the return counts as an attempt. A `code` input the flow already held, from an earlier prompt, is dropped when the step redirects, so only a code the return brings is sent.
- `redirectUrl` must be an absolute `http` or `https` URL. `javascript:` and `data:` URLs would run in the sign-in page instead of leaving it, so they, relative URLs and non-string values make the outcome `ERROR`. An empty or `null` value means no redirect.
- Any `http` or `https` destination is accepted. The service is configured by an administrator, and services commonly host their page on another origin from their API.
- `redirectUrl` is part of the contract and is never stored as data. With any status other than `INCOMPLETE` it is ignored.
- The redirection pauses on the step even when the step has `onIncomplete`, which only an `INCOMPLETE` without a redirect follows. This applies to the generic extension step and the extension federation executor only: other executors that redirect, such as the OAuth and OIDC steps, keep forwarding to `onIncomplete`.
- The generic extension step and the extension federation executor act on a valid `redirectUrl` as above. The authentication endpoint step does not: there an `INCOMPLETE` with a non-empty `redirectUrl` is `ERROR`, with `errorKind` `contract`, and the browser is never redirected. The federation executor accepts a redirect only on its start call. See *Extension authentication executors*.

### Extension executor: response storage

**Rendering.**

- Top-level response fields are stored as strings.
- Numbers keep their exact text, and booleans become `true` or `false`.
- Objects and arrays are stored as compact JSON.
- `null` values are skipped.
- `actionStatus`, `failureReason`, `failureDescription` and `redirectUrl` are never stored as data. On `FAILED` and `INCOMPLETE` the two failure fields are stored under their own names, as the table above describes.

**Allowlist.** When `responseKeys` is set, only the fields it names are stored. Fields outside it are dropped without error, so upstream tokens never enter the flow.

**Reserved keys.**

- The executor keeps a single list of runtime-data keys that the engine or a built-in step relies on:
  - every `RuntimeKey*` constant in `internal/flow/common`;
  - the identity keys `userID`, `userId` and `ouId`;
  - `groups`, since authorization reads it before the user store;
  - `password`, so that a service cannot plant a credential;
  - `applicationId`;
  - `failureReasonJSON`;
  - `authorized_permissions`;
  - the keys each built-in executor defines for its own state, including `defaultOUID`, `categoryType`, `ownerId`, `idpId`, `senderId` and `passkeySessionToken`;
  - SSO checkpoint keys, matched by prefix because their names carry a checkpoint suffix.
- Profile attributes such as `username`, `email`, `given_name` and `family_name` are not reserved and stay storable, since provisioning after an authentication executor relies on them (pattern 2).
- A unit test fails if any `RuntimeKey*` constant in `internal/flow/common`, or any runtime-key constant in `internal/flow/executor`, is missing from the list, so the list cannot fall behind as the engine grows.
- **A response that contains a reserved key as a top-level field is `ERROR`.** That holds even when `responseKeys` would have dropped the field, so a misbehaving service is always visible. Nothing from such a response is stored.
- The proof of concept showed why this matters: the `{{userId}}` placeholder resolves from `runtimeData.userId` before the authenticated user, so a service that returned its own user ID under that name would be taken for the signed-in user by every later step that uses the placeholder.

### Extension executor: failure information and user messages

- **`failureReason`:**
  - passed as `params.reason`;
  - limited to 64 characters from `[A-Za-z0-9_.-]`;
  - a value outside that is dropped.
- **`failureDescription`:**
  - shown as the error description and passed as `params.description`;
  - control characters are removed and whitespace runs collapsed;
  - cut to 256 characters;
  - always rendered as text, never as markup.
- **Defaults:** if `failureDescription` is missing or empty after cleaning:
  - `FAILED` uses "The request was rejected";
  - `INCOMPLETE` returns no error.
- **Credential failures:**
  - When `failureReason` is `invalid_credentials` or `user_not_found`, with `FAILED` or `INCOMPLETE`, the step returns ThunderID's own `ErrInvalidCredentials`, exactly as the built-in credential steps do, with no params, whatever the service sent.
  - The reason is kept only in runtime data and the audit event.
  - The same error for both cases, identical to a native credential failure, stops an extension from revealing which accounts exist.

### Extension executor: audit event

Every execution publishes one event, `EXTENSION_CALL`, on ThunderID's observability event bus, in the flows category, so that it reaches the deployment's configured outputs (console, file or OpenTelemetry) with the engine's own flow events. The executor receives the observability provider through its dependencies; when observability is disabled, no event is published. The event carries these data fields, reusing the bus's existing keys where one exists:

- `executionId`, `nodeId`, `flowType`;
- `connectionId`;
- `outcome`;
- `failureReason`, when the service sent one in the allowed form;
- `httpStatus`, when a response was received;
- the call's duration, as the bus's existing duration key;
- `errorKind`, for `ERROR`: `timeout`, `transport`, `status`, `body`, `contract`, `reserved_key` or `internal`. It is absent when the service itself answered `ERROR`.

The event never contains URLs, header values, request or response bodies, user inputs, runtime-data values or `failureDescription`. Configuration failures (`ErrExtensionConfigInvalid`) emit the same event with `outcome` set to `CONFIG_ERROR`.

### Extension executor: errors

Errors are named here by their constant. Numeric codes are assigned from the next free `FET-` and `CON-` ranges at implementation, so that other in-flight changes cannot collide with this spec.

| Error | When | Client sees |
|---|---|---|
| `ErrExtensionConfigInvalid` | No connection configured, the connection does not exist or is of another type, a property has an unusable value, or the server has no connection resolver | "Configuration error", generic description |
| `ErrExtensionReturnNotVerified` | The browser returns from the service's page without a code. The step redirects the browser back to the page rather than failing. | "Return not verified", "Continue where the external service's page was completed" |
| `ErrExtensionCallFailed` | Outcome `ERROR` for any reason, including an unsafe `redirectUrl` | "Extension call failed", generic description |
| `ErrExtensionActionFailed` | Outcome `FAILED` | "Request rejected"; description from `failureDescription`; `params.description`, `params.reason` |
| `ErrInvalidCredentials` (existing) | Outcome `FAILED` or `INCOMPLETE` with `failureReason` `invalid_credentials` or `user_not_found` | ThunderID's own invalid-credentials error, with no params |
| `ErrExtensionInputRequired` | Outcome `INCOMPLETE` with a message | "Additional input required"; `params.description`, `params.reason` |

### HTTP endpoint connection

A connection of type `http`. Fields and validation:

| Field | Rule | Error |
|---|---|---|
| `name` | Required, unique per deployment, at most 255 characters | `httpconnection.ErrorInvalidName`; `httpconnection.ErrorAlreadyExists` when duplicate |
| `description` | Optional, at most 500 characters | `httpconnection.ErrorInvalidDescription` |
| `ouId` | Required on create, with no default. The ID of the one organization unit that owns the connection. The unit has to exist. It cannot change: on update, omitting it keeps the owner and giving the current one is accepted, but any other is refused. | `httpconnection.ErrorOURequired` (`CON-1030`) when missing; `httpconnection.ErrorInvalidOU` (`CON-1028`) when the unit does not exist; `httpconnection.ErrorOUUpdateNotAllowed` (`CON-1029`) when it differs from the current owner |
| `url` | Required, absolute `http` or `https` URL with a valid host and a port from 1 to 65535, and no user name or password. Must be `https` when `authentication.type` is not `none`, so that a stored credential never crosses the network in clear. `http` remains for services that receive no credential, such as a local development service. Stored canonicalized: scheme and host in lower case, default port removed. The URL, including its query string, is not secret: it is stored and returned in clear, so a credential must not be put in it. | `httpconnection.ErrorInvalidURL` |
| `timeoutMs` | 1 to 20 000; `0` or omitted means 10 000 | `httpconnection.ErrorInvalidTimeout` |
| `headers` | `[{name, value}]`; names valid and unique (case-insensitive); values without line breaks. A PUT replaces the whole list, so omitted means none. Names that carry credentials or that the HTTP stack manages are refused: `Authorization`, `Proxy-Authorization`, `Cookie`, `Host`, `Content-Length`, `Content-Type`, `Transfer-Encoding`, `Connection`, `TE`, `Trailer`, `Upgrade`, `Keep-Alive` and `Expect`. A credential belongs in `authentication`, where it is encrypted and masked. | `httpconnection.ErrorInvalidHeaders` |
| `authentication` | Optional outbound authentication object, the same one SMTP email connections use (`internal/system/outboundauth`): `{"type": "none" \| "basic", "properties": {...}}`. Omitted means `none`, on update as much as on create. `basic` requires `username` and `password`; for HTTP the username may not contain a colon, since HTTP Basic joins the two with one (RFC 7617). | `httpconnection.ErrorInvalidAuthentication`; `connection.ErrorInvalidAuthenticationType` when the type is not one the server implements |

Authentication reuses the shared outbound authentication model rather than defining its own, so every connection that dials out with credentials stores, masks and validates them the same way, and the console renders the methods the server reports through `GET /connections/meta`. The model offers `none` and `basic` today. Bearer token and API-key methods are added to the shared model by a follow-up feature (#5789), after which HTTP endpoint connections offer them without a change here.

**Secrets** are the outbound authentication's credential fields; with `basic`, the password.

- **Storage:** encrypted with the server's configuration key and stored in the connection's properties, never in plain text.
- **Reads:** every read returns each secret as `******`. The basic username is returned in clear.
- **Updates** follow the shared rule for outbound credentials. A secret that is omitted keeps its stored value only while the credential's target is unchanged: the same authentication type, the same non-secret properties (the username) and the same URL **origin** (scheme, host and port, with default ports normalized). Otherwise the stored secret is dropped and must be supplied again, or the update fails with `httpconnection.ErrorInvalidAuthentication`. This stops an editor from pointing a connection at their own server, or changing the user it signs in as, and collecting its stored password. A secret value is never compared with the mask: `******` sent back is taken as the new value, as for every outbound credential, so clients omit a secret to keep it.

**Resolution for calls.** Plain headers first, then the outbound authentication's HTTP binding adds the credential. With `basic`, that is `Authorization: Basic base64(username:password)`. Decrypted values exist only in the outgoing request, for the duration of the call.

**Lifecycle.**

- Delete is refused with `httpconnection.ErrorHasBlockingDependencies` while any flow references the connection through `connectionId`. Flow management reports those references through the dependency registry. A failure to determine usages also refuses the delete.
- Connections defined in declarative YAML are read-only (update and delete fail as declarative resources).
- An organization unit that still owns a connection cannot be deleted. The request is refused with `OU-1006`, as for users, groups, child units and entity types, and the owner is never moved to another unit.
- Export writes each secret as a `.env` parameter, as for SMTP connections. Import accepts the same shape.

### Authentication endpoint and Identity Provider (Custom) connections

Two further connection types let a service authenticate a user. Both are stored as identity providers, so they carry the attribute mapping and account linking (`attributeConfiguration`) that every identity-provider-backed connection has, and an administrator configures that the same way. Neither is an HTTP endpoint connection: the service is reached through the connection's own URLs and credential.

| | Authentication endpoint (Custom) | Identity Provider (Custom) |
|---|---|---|
| Path | `/connections/authentication-endpoint` | `/connections/custom-identity-provider` |
| Identity provider type | `EXTENSION_AUTHENTICATION` | `EXTENSION_FEDERATION` |
| Used by | `ExtensionAuthenticationExecutor`: local sign-in and a second factor | `ExtensionFederationExecutor`: sign-in on the service's own page |
| URLs | `url`, stored as `endpoint_url` | `initiateUrl`, stored as `initiate_url`, and `url`, stored as `endpoint_url` and called the authenticate URL |

| Field | Rule | Error |
|---|---|---|
| `name`, `description`, `ouId` | As for every other identity-provider-backed connection, owned by one organization unit. | The identity provider errors, not the `httpconnection` ones |
| `url`, and `initiateUrl` on the federation connection | Required. An absolute `http` or `https` URL with a valid host and a port from 1 to 65535, and no user name or password, checked with `httpauth.ParseEndpointURL`, the check the HTTP endpoint connection uses. Stored as given, without the canonicalization the HTTP endpoint connection applies. Not secret. | `IDP-1006` |
| Same origin | On the federation connection the two URLs must share scheme, host and port, with default ports normalized, so that the one credential covers both. | `IDP-1006` |
| `timeoutMs` | 1 to 20 000, stored as `timeout_ms` only when given. Omitted, or `0` in a request, means 10 000 when the service is called. | `IDP-1006` |
| `authentication` | The shared central outbound authentication object, `{"type": ..., "properties": {...}}`. Omitted means `none`, on update as much as on create. The methods offered are the ones SMTP connections offer (`none` and `basic` today), shared by decision so that a method added for SMTP appears here with no change. A `basic` user name may not contain a colon. | `CON-1012` when the type is not one the server implements here; `IDP-1006` for the other credential rules below |
| `attributeConfiguration` | Optional. Account linking and attribute mappings, as for other identity-provider-backed connections. | The identity provider errors |

**Credentials.**

- **Storage and reads:** the credential is stored as the shared model's authentication properties, with each secret encrypted. Every read returns each secret as `******` and the `basic` user name in clear. The response always carries `authentication`, with type `none` when there is none. Export writes each secret as a `.env` parameter, as for SMTP connections.
- **Retention on update:** an omitted secret keeps its stored value only while the credential's target is unchanged: the same authentication type, the same non-secret properties (the user name) and the same origin of each of the connection's URLs (`endpoint_url`, and `initiate_url` on the federation connection). Otherwise the update fails with `IDP-1006`, whose reason says the secret must be supplied again. This is the rule of the HTTP endpoint connection, with the origin taken per URL.
- **Transport at save:** a connection with authentication other than `none` must have `https` URLs. There is no loopback exception: `http://localhost` with a credential is refused with `IDP-1006`. The console applies the same rule.
- **Transport at call:** when the credential is applied to a call, `httpauth.ValidateCredentialTransport` allows `https`, and `http` to a loopback host. The save rule is therefore stricter than the call guard, so a credential is never saved for a loopback `http` URL even though the guard would send it. The HTTP endpoint connection has the same asymmetry, since it saves a credential only for `https` (AC2.7) and calls through the same guard. The credential is applied to each endpoint against that endpoint's own URL.

**Lifecycle.** Usages, deletion and sharing follow the other identity-provider-backed connections. Flow management reports a flow as a usage of the connection when an authentication endpoint or federation step names it in `connectionId`.

### Extension authentication executors

| | `ExtensionAuthenticationExecutor` | `ExtensionFederationExecutor` |
|---|---|---|
| Console label | Authentication endpoint (Custom) | Identity Provider (Custom) |
| Connection | An authentication endpoint connection | An Identity Provider (Custom) connection |
| Supported node properties | `connectionId` (required), `inputKeys`, `responseKeys`, `maxAttempts`, `allowAuthenticationWithoutLocalUser`, `allowRegistrationWithExistingUser` | `connectionId` (required), `allowAuthenticationWithoutLocalUser`, `allowRegistrationWithExistingUser` |
| Calls | One call, to `url` | A start call to `initiateUrl`, then, once the browser returns, a return call to `url` |

- Any other property is refused at save as unsupported, including `runtimeDataKeys` on both steps, which an authentication step never has, and `inputKeys`, `responseKeys` and `maxAttempts` on the federation step. The property definitions are the executor catalog's (`executormeta`).
- A flow whose step has no `connectionId`, or names a connection that does not exist or is of the other type, is refused at save. A step that reaches run time with such a connection fails with `ErrExtensionConfigInvalid` before any call, since a connection of the other type is reported as not found.
- `allowAuthenticationWithoutLocalUser` and `allowRegistrationWithExistingUser` have the same names and meaning as on the federated authentication steps. In an authentication flow the first lets an identity that matches no local user continue, by setting `runtimeData.userEligibleForProvisioning` to `"true"` for a provisioning step. In a registration flow the second sets `runtimeData.allowRegistrationWithExistingUser` to `"true"`.
- The federation executor has no `maxAttempts` property, so it keeps the default of 5.

**Request bodies.** Both executors send `Content-Type: application/json`, `X-Correlation-ID` and the connection's credential, as the generic step does, and neither follows redirects. Each sends only the fields below, and `version` is `"1"`.

The authentication endpoint executor sends `application.id`, the step's selected user inputs and, only when the flow has already resolved a user, that user's ID, which is the second factor case:

```json
{
  "version": "1",
  "application": { "id": "<id>" },
  "user": { "id": "<user id>" },
  "userInputs": { "<inputKey>": "<value>" }
}
```

`userInputs` holds only the inputs `inputKeys` names that are present, and is `{}` otherwise. No runtime data, `executionId`, flow type or `authUser` is sent.

The federation executor's start call, to `initiateUrl`, carries the application and the execution:

```json
{
  "version": "1",
  "application": { "id": "<id>" },
  "executionId": "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b"
}
```

Its return call, to `url`, is made when the browser comes back through the gate callback with a code:

```json
{
  "version": "1",
  "executionId": "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b",
  "code": "<code the browser brought back>"
}
```

No user input, runtime data or user reference is sent by the federation executor. The generic extension executor's request is unchanged.

**Answers.** The contract fields, the evaluation order and the `ERROR` rules are those of *Extension executor: response format* and *response evaluation*, with `SUCCESS`, `FAILED`, `INCOMPLETE` and `ERROR` the only accepted statuses. What each executor accepts, where anything else is `ERROR` with `errorKind` `contract` and `ErrExtensionCallFailed`:

| Answer | Authentication endpoint | Federation start call | Federation return call |
|---|---|---|---|
| `SUCCESS` | Signs the user in | Contract error | Signs the user in |
| `FAILED` | Failure, as for the generic step | Failure | Failure |
| `INCOMPLETE`, no redirect URL | Asks for input through `onIncomplete`, as for the generic step | Contract error | Contract error |
| `INCOMPLETE`, absolute `http` or `https` `redirectUrl` | Contract error | Sends the browser to the URL and pauses | Contract error |
| `INCOMPLETE`, any other `redirectUrl` | Contract error | Contract error | Contract error |
| `ERROR` | `ERROR` | `ERROR` | `ERROR` |

Only the return call can sign a federation user in, and the start call must send the browser somewhere. The return call is made only with the code the browser brought back, as described in *Extension executor: redirect to the service's page*.

**The verified identity.** A `SUCCESS` answer must carry the user the service verified:

```json
{
  "actionStatus": "SUCCESS",
  "authenticatedUser": {
    "subject": "partner-4821",
    "attributes": { "username": "emily@example.com", "email": "emily@example.com" }
  }
}
```

- `authenticatedUser.subject` must be a non-empty string. `attributes` is optional, null values are skipped and numbers are kept as their text. A `SUCCESS` without `authenticatedUser`, or with a blank subject, fails with `ErrUserNotAuthenticated` and authenticates no one.
- `authenticatedUser` is consumed by the step and is not left in the stored answer. The other fields are stored as for the generic step, limited by `responseKeys` on the authentication endpoint executor. The federation executor has no `responseKeys`, so it stores every field that is allowed.

**Signing in.** After `SUCCESS` the executor signs the identity in the way a federated sign-in is:

1. It authenticates through the authn provider manager with the credential `extensionVerifiedEntityID`, carrying the connection ID, the subject and the attributes. The manager routes it to the extension authn service, which builds the result through the connection's attribute mapping and account-linking rules.
2. The local user is the one named by a `userID` attribute of the answer, read as sent and not through the mapping, or else the one the connection's account-linking attributes match. A connection that sets no account-linking attributes links on `username`. One that sets them matches only on them, so an answer that carries none of them matches no one, whatever its `username`. A `userID` that names no entity, or one that is not a user, is refused as not found, so the identity never falls through to a user its recorded links name. An identity that matches several users is refused as ambiguous.
3. An identity that matches no local user is returned unresolved. With `allowAuthenticationWithoutLocalUser` in an authentication flow, the step completes and a provisioning step can create the user. Otherwise no user is authenticated and the flow ends without an assertion.
4. When the flow has already signed a user in, the step confirms that user, which is the second factor case. The verified identity must resolve to the same local user. One that resolves to another user, or to no local user, fails with `ErrInvalidFederatedUser` and leaves the signed-in user in place, so a second factor never replaces or provisions the user. An identity inconsistent with the one already signed in, by its connection and subject or by the connection's account-linking attributes, fails the same way.
5. A refusal by the authn provider manager is the step's failure and a failure inside ThunderID fails the node.

**Placement.** In a custom authentication flow the authentication executor comes before the authorization step:

```text
Prompt → Authentication endpoint (Custom) → Authorization → Assertion
Identity Provider (Custom) → Authorization → Assertion
```

The authorization step requires an authenticated user and fails with `ErrUserNotAuthenticated` without one. The generic extension executor never authenticates a user, so an extension followed directly by authorization fails there. The authentication executors are the steps that resolve and authenticate the local user, and authorization then evaluates that user's groups, roles and permissions as it does after any built-in authenticator.

### Custom authentication flow patterns

The proof of concept ran these against a PIN service that collects the PIN on its own page. The shapes below use the connection types and executors as built. Step names are the flow builder's labels, with the executor name in brackets. Every step not listed as a route target ends the flow with its error.

#### Pattern 1: users who exist in ThunderID

| # | Step | Configuration | Routes |
|---|---|---|---|
| 1 | Identity Provider (Custom) (`ExtensionFederationExecutor`) | Connection: PIN Provider, with initiate URL `https://pin.example.com/initiate` and authenticate URL `https://pin.example.com/authenticate`. Allow authentication without a local user: off | `onSuccess` → 2; `onFailure` → a prompt showing the failure |
| 2 | Authorization (`AuthorizationExecutor`) | Defaults | `onSuccess` → 3 |
| 3 | Auth Assertion Generator (`AuthAssertExecutor`) | Defaults | `onSuccess` → End |

- The start call carries the application and `executionId`. The service answers `{"actionStatus":"INCOMPLETE","redirectUrl":"https://pin.example.com/entry?flowId=<executionId>"}`, its page sends the browser to the gate's `/callback` with `code` and the `state` the SDK added, and the return call carries `executionId` and `code`.
- The service binds the code to the `executionId` it issued it for. ThunderID does not check the code.
- The service answers the return call `{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"partner-4821","attributes":{"userID":"cea777f1-0000-4000-8000-000000000001"}}}` to name the ThunderID user directly, or with a `username` or `email` attribute for the connection's account linking to match. A `FAILED` answer, for example `{"actionStatus":"FAILED","failureReason":"userNotFound","failureDescription":"Unable to find user for given credentials."}`, follows `onFailure`.

#### Pattern 2: users who do not exist in ThunderID yet

| # | Step | Configuration | Routes |
|---|---|---|---|
| 1 | Identity Provider (Custom) (`ExtensionFederationExecutor`) | Connection: PIN Provider. Allow authentication without a local user: **on** | `onSuccess` → 2; `onFailure` → a prompt showing the failure |
| 2 | Provision User (`ProvisioningExecutor`, mode `user`) | Defaults. Optionally Assign group or Assign role | `onSuccess` → 3 |
| 3 | Authorization (`AuthorizationExecutor`) | Defaults | `onSuccess` → 4 |
| 4 | Auth Assertion Generator (`AuthAssertExecutor`) | Defaults | `onSuccess` → End |

- The service answers the return call `SUCCESS` with `authenticatedUser.attributes` such as `username`, `email`, `given_name` and `family_name`, which pass through the connection's attribute mappings.
- The application needs an allowed user type whose schema has `username`. Provisioning uses the attributes whose names match schema attributes and prompts for any required attribute missing.
- On a user's first sign-in the executor marks them for provisioning and Provision User creates and signs them in. On later sign-ins the connection's account linking resolves the existing user and provisioning skips.

#### Pattern 3: second factor after password

| # | Step | Configuration | Routes |
|---|---|---|---|
| 1 | Prompt | Inputs `username` and `password`, with a submit action | → 2 |
| 2 | Identifier + Password (`CredentialsAuthExecutor`) | Defaults | `onSuccess` → 3; `onFailure` → 1 |
| 3 | Prompt | Input `pin`, with a submit action | → 4 |
| 4 | Authentication endpoint (Custom) (`ExtensionAuthenticationExecutor`) | Connection: PIN Authenticator. Inputs to send: `pin` | `onSuccess` → 5; `onIncomplete` → 3; `onFailure` → a prompt showing the failure |
| 5 | Authorization (`AuthorizationExecutor`) | Defaults | `onSuccess` → 6 |
| 6 | Auth Assertion Generator (`AuthAssertExecutor`) | Defaults | `onSuccess` → End |

- Step 2 signs the user in. Step 3 collects the PIN on ThunderID's own prompt, since the authentication endpoint step never sends the browser to the service. Step 4 sends `user.id` for the signed-in user and `userInputs.pin`, and the service checks that user's PIN. The password is not sent: Inputs to send names only `pin`.
- A wrong PIN is answered `INCOMPLETE` with a `failureDescription`, which returns to step 3 with the message, up to the step's `maxAttempts`. A correct one is answered `SUCCESS` with an `authenticatedUser` for the same user.
- A verified identity that resolves to another user, or to no local user, fails the step with `ErrInvalidFederatedUser`, as described in *Signing in*.

In every pattern ThunderID records neither the method nor the extra factor; that is the assurance work listed as out of scope.

### Internal credential type `extensionVerifiedEntityID`

- The authn provider manager and the default authn provider accept `extensionVerifiedEntityID` with a credential holding the connection ID, the subject and the attributes the service verified. The default provider hands it to the extension authn service, which builds the authentication result through the connection's attribute configuration.
- The type is on `InternalCredentialTypes`, so the credentials authentication API rejects it from API clients. The existing test that every dispatched credential type is on that list covers it.
- A Credentials step may not declare a reserved credential type, such as `extensionVerifiedEntityID`, as an input, since the user could then select that mechanism. The flow validator refuses such a flow on save. A flow saved before that rule fails authentication at run time, with the step's authentication failure, and the type is never passed to the authn provider.

### Data model

A new table in the configuration database for HTTP endpoint connections. The authentication endpoint and Identity Provider (Custom) connections add no table: they are rows of the existing `IDP` table, of type `EXTENSION_AUTHENTICATION` and `EXTENSION_FEDERATION`, whose properties are `endpoint_url`, `initiate_url` (federation only), `timeout_ms` and the shared outbound authentication properties, with the secret encrypted.

PostgreSQL:

```sql
CREATE TABLE "HTTP_CONNECTION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID            VARCHAR(36)  NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    DESCRIPTION   VARCHAR(500),
    OU_ID         VARCHAR(36)  NOT NULL,
    PROPERTIES    JSONB        NOT NULL,
    CREATED_AT    TIMESTAMPTZ  DEFAULT NOW(),
    UPDATED_AT    TIMESTAMPTZ  DEFAULT NOW(),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);
CREATE UNIQUE INDEX idx_http_connection_name_deployment ON "HTTP_CONNECTION" (DEPLOYMENT_ID, NAME);
```

SQLite:

```sql
CREATE TABLE "HTTP_CONNECTION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID            VARCHAR(36)  NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    DESCRIPTION   VARCHAR(500),
    OU_ID         VARCHAR(36)  NOT NULL,
    PROPERTIES    TEXT         NOT NULL,
    CREATED_AT    TEXT         DEFAULT (datetime('now')),
    UPDATED_AT    TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);
CREATE UNIQUE INDEX idx_http_connection_name_deployment ON "HTTP_CONNECTION" (DEPLOYMENT_ID, NAME);
```

- `PROPERTIES` is a JSON object `{url, timeoutMs, headers, authentication}`. `authentication` is the property array the shared outbound authentication model writes: the authentication type, the username, and the password marked secret and encrypted. It is omitted when the connection has no authentication. No other secret is stored.
- `OU_ID` holds the owning organization unit. It has no index, and nothing falls back for a database without the column.
- The table is added to the SQLite and Postgres configuration scripts. There is no migration framework, so the release notes carry the DDL, with `OU_ID VARCHAR(36) NOT NULL`, for existing deployments. A deployment that already created the table adds the column nullable, sets it on every row, and then makes it `NOT NULL` before it starts this version.
- The same change gives every other kind of connection an owner, by adding `OU_ID VARCHAR(36) NOT NULL` to `IDP`, `NOTIFICATION_SENDER` and `AUTHORIZATION_PDP_CONNECTION`. No other table changes.

### API

All routes require the same authorization as the other connection routes.

| Method and path | Request | Response |
|---|---|---|
| `GET /connections/http` | none | `200`, a list of connection summaries |
| `POST /connections/http` | `HTTPConnectionCreateRequest` | `201`, `HTTPConnectionResponse`; `400`, one of the validation errors in the field table above, including the owner errors `httpconnection.ErrorOURequired` (`CON-1030`) and `httpconnection.ErrorInvalidOU` (`CON-1028`); `409 httpconnection.ErrorAlreadyExists` |
| `GET /connections/http/{id}` | none | `200`, `HTTPConnectionResponse`; `404 httpconnection.ErrorNotFound` |
| `PUT /connections/http/{id}` | `HTTPConnectionUpdateRequest` | `200`; `400`, one of the validation errors in the field table above, including `httpconnection.ErrorOUUpdateNotAllowed` (`CON-1029`) for a different `ouId`; `404`; `409 httpconnection.ErrorAlreadyExists` |
| `DELETE /connections/http/{id}` | none | `204`; `404`; `409 httpconnection.ErrorHasBlockingDependencies` |
| `GET /connections/http/{id}/usages` | none | `200`, `{totalResults, summary, usages[]}` |
| `GET /connections?category=http` | none | `200`, the standard paginated list |

The request and response bodies have the fields in *HTTP endpoint connection*. Responses carry `id`, `ouId` and `type: "http"`, with secrets masked. `api/connections.yaml` defines these schemas, the `http` category and the `http` type.

The two authentication connection types have the same routes under `/connections/authentication-endpoint` and `/connections/custom-identity-provider`: list, create, read, update, delete and usages, with the sharing routes of the other identity-provider-backed connections, and they are listed by `GET /connections` under the `identity-provider` category with `type` `authentication-endpoint` and `custom-identity-provider`. The bodies have the fields in *Authentication endpoint and Identity Provider (Custom) connections*: `name`, `description`, `ouId` (create), `url`, `initiateUrl` (federation only), `timeoutMs`, `authentication` and `attributeConfiguration`. Validation failures are `400` with `IDP-1006`, or `CON-1012` for an unsupported authentication type. `GET /connections/meta` reports the authentication methods of both vendors. `api/connections.yaml` defines the schemas.

### UI

**Connections, create.** The type picker offers, in its custom section, General service endpoint (the HTTP endpoint connection), Authentication endpoint (Custom) and Identity Provider (Custom). The wizard creates the connection in the organization unit of the signed-in user, taken from the `ouId` claim of the Console's token, and sends it as `ouId` only on create. The steps are name, then URL and authentication, which offers the same methods as on the detail page and defaults to `none`. Timeout and headers use defaults on create and can be edited afterwards.

**Connections, detail page:**

```text
General service endpoint · Risk Engine                       [Delete]
┌ General ───────────────────────────────────────────────────────────┐
│ URL      [https://risk.example.com/evaluate                      ] │
│ Timeout  [5000] ms                                                  │
│ Headers  [X-Tenant      ] [acme          ] ×                        │
│          +                                                          │
└────────────────────────────────────────────────────────────────────┘
┌ Authentication ────────────────────────────────────────────────────┐
│ Method   [Username and Password ▾]                                  │
│ Username [svc-extension    ]                                        │
│ Password [••••••••]  (Replace)                                      │
│ Changing the URL host requires re-entering the password.            │
└────────────────────────────────────────────────────────────────────┘
┌ Usages ────────────────────────────────────────────────────────────┐
│ Flow  Default sign-in                                               │
└────────────────────────────────────────────────────────────────────┘
```

When the credential's target is edited, the Save button stays disabled until every secret field of the current method holds a new value. The target is the origin of the URL for a General service endpoint, and the user name or the origin of either URL for an Authentication endpoint (Custom) or Identity Provider (Custom) connection, matching the retention rule of each vendor. The General tab also shows an Organization unit card with the owner's handle and ID, which cannot be edited.

An Identity Provider (Custom) connection has Initiate URL and Authenticate URL fields in place of the single URL, plus the timeout, the authentication method and the attribute mapping and account linking of other identity providers. The console refuses an Authenticate URL whose origin differs from the Initiate URL's, and refuses an `http` URL, including a loopback one, while an authentication method is set, as the server does. The Authentication endpoint (Custom) connection has the same, with the single URL.

**Flow builder, extension step:**

```text
Extension
 Connection        [Risk Engine ▾]                   ← required
 Inputs to send    [username ×] [password ×]  +     ← user inputs; none by default
 Runtime data      [riskTier ×]  +                   ← application and user ID by default
 Stored fields     [riskScore, challengeId        ]
 The service must answer with actionStatus SUCCESS, FAILED, INCOMPLETE or ERROR.
```


**Flow builder, authentication steps:** the flow builder offers Authentication endpoint (Custom) and Identity Provider (Custom) as executors. Each lists only connections of its own type, and a connection must be selected before the flow can be saved. The Authentication endpoint (Custom) panel has Inputs to send, Stored response fields, Max attempts, and the two toggles Allow authentication without a local user and Allow registration with existing user, both off by default. It has no Runtime data field. The Identity Provider (Custom) panel has the connection and the two toggles only.

### Configuration

| Key | Level | Default | Meaning |
|---|---|---|---|
| `http_connection.store` | deployment | the global declarative mode | `mutable`, `declarative` or `composite` storage for HTTP connections, as for other connection types |

The connection's timeout bounds and the 64 KiB cap are constants, not configuration.

### Threat model additions

The threat model for this feature is added in #5746. It is not in this tree, so the additions the authentication executors bring are recorded here for it to take up. Each names the requirement it bears on.

| Threat | Treatment | Requirement |
|---|---|---|
| The federation executor sends the user's browser to a URL the service chooses. | Only the `http` or `https` scheme is checked, so `javascript:` and `data:` are refused. There is no origin check, so the service may redirect to any host, including one other than its own. The product owners have accepted this risk for now. The reasoning is that the service is a configured, trusted connection, set only by an administrator, and services commonly host their page on another origin from their API. A later specification may restrict the origin. | R9 (AC9.14, AC9.15) |
| The federation executor sends `executionId` to the service on both calls. | The service issues the code for that execution, so it needs the `executionId` to bind the return to it. Nothing else about the flow leaves ThunderID on these calls: no user input, runtime data or user reference. | R5 (AC5.10) |
| The one-time code the browser brings back is forged or replayed. | ThunderID does not validate the code. It forwards it to the service, which is the only party that can bind it to the `executionId` it issued it for. A service that does not bind it can be driven by a copied execution ID. A return without a code is refused, and attempts are bounded by `maxAttempts`. | R9 (AC9.14), R4 (AC4.5) |
| The service returns the identity, so a compromised service can sign in as any user it names. | This is inherent to extension authentication: the identity is whatever the trusted service says. ThunderID narrows it with the connection's account-linking attributes, which decide the local user an identity matches, and with `allowAuthenticationWithoutLocalUser`, which is off by default and authenticates no one for an unmatched identity. A service that names a user through a `userID` attribute bypasses the account-linking filters, so that attribute is as trusted as the service. | R9 (AC9.1, AC9.5, AC9.10) |
| The service's credential is disclosed, kept for a different server, or sent in clear. | Secrets are encrypted at rest and returned as `******`. An omitted secret is kept only while the credential's type, user name and the origin of each URL are unchanged, so an editor cannot point the connection at their own server and collect the stored password. A credential requires `https` URLs at save with no loopback exception, which is stricter than the call-time guard that allows loopback `http`. | R2 (AC2.9 to AC2.11) |
| With `allowAuthenticationWithoutLocalUser`, a provisioning step creates a user from attributes the service chose (Pattern 2). | The setting is off by default, so an administrator opts in per step. The attributes pass through the connection's mappings into the application's allowed user type, required attributes the service did not send are prompted for, and unique schema attributes refuse a value another user holds. Groups and roles come from the flow's configuration, never from the service. An identity that matches an existing user resolves to that user instead of provisioning, which the row above covers, so provisioning only ever adds new users. | R9 (AC9.10) |
| An Authentication endpoint (Custom) step after a first factor names a user other than the one signed in. | The step confirms the signed-in user: the verified identity must resolve to that user, and one that resolves to another user or to no local user fails with `ErrInvalidFederatedUser`, keeping the signed-in user. A second factor never replaces or provisions a user. | R9 (AC9.12) |
| The two federation URLs reach different hosts under one credential. | They must share one origin, so the single credential never crosses to a second host. | R2 (AC2.12) |

## Requirements

### R1. An administrator can call an organization's service from any flow

**Requirement:** An administrator can add an extension step to any flow, pointing at an HTTP endpoint connection, without a server restart.

**Acceptance criteria:**

- **AC1.1:** Given a flow with an extension step that references a connection, when the flow reaches the step, then ThunderID POSTs to the connection's URL with the connection's headers and timeout.
- **AC1.2:** Given a flow whose extension step has no `connectionId`, when the flow is saved, then the save is refused.
- **AC1.3:** Given an extension step that references a deleted connection, when the flow reaches it, then the step fails with `ErrExtensionConfigInvalid` and no request is sent.

### R2. Endpoints are reusable and secrets are protected

**Requirement:** An administrator defines a service endpoint once, as an HTTP endpoint, authentication endpoint or Identity Provider (Custom) connection, with back-channel credentials that ThunderID never discloses.

**Acceptance criteria:**

- **AC2.1:** Given a connection with `basic` authentication, when it is read through any API, then every secret value is `******`, and the stored record contains no secret in plain text.
- **AC2.2:** Given a stored connection, when it is updated with the password omitted, the same authentication type, the same username and the same URL origin, then the next call carries the original secret.
- **AC2.3:** Given a stored connection with `basic` authentication, when its username changes and the password is omitted, then the update fails with `400 httpconnection.ErrorInvalidAuthentication` and the connection is unchanged.
- **AC2.4:** Given a stored connection with authentication other than `none`, when its URL host, port or scheme changes and the password is omitted, then the update fails with `400 httpconnection.ErrorInvalidAuthentication`.
- **AC2.5:** Given a connection that is updated, when a flow next calls it, then the new URL, headers and secrets are used without editing the flow.
- **AC2.6:** Given a connection, when it is exported, then each secret appears as a `.env` parameter and not in the YAML.
- **AC2.7:** Given a connection with authentication other than `none`, when it is created or updated with an `http` URL, then the request fails with `400 httpconnection.ErrorInvalidURL`; with `none`, an `http` URL is accepted.
- **AC2.8:** Given a connection, when it is created or updated with a plain header named `Authorization`, `Cookie`, `Host` or another refused name, in any case, then the request fails with `400 httpconnection.ErrorInvalidHeaders`.
- **AC2.9:** Given an authentication endpoint or Identity Provider (Custom) connection with `basic` authentication, when it is read through any API, then the password is `******` and the stored record holds it only encrypted. When `authentication` is omitted on create or update, then the connection has authentication `none`.
- **AC2.10:** Given a stored authentication endpoint or Identity Provider (Custom) connection, when it is updated with the password omitted, the same authentication type, the same user name and the same origin of each URL, then the next call carries the original secret. When the user name, the type, or the origin of `url` or `initiateUrl` changes and the password is omitted, then the update fails with `400 IDP-1006` and the connection is unchanged.
- **AC2.11:** Given an authentication endpoint or Identity Provider (Custom) connection with authentication other than `none`, when it is created or updated with an `http` URL, including a loopback one, then the request fails with `400 IDP-1006`. With authentication `none`, an `http` URL is accepted.
- **AC2.12:** Given an Identity Provider (Custom) connection, when it is created or updated with an `initiateUrl` and `url` that differ in scheme, host or port, then the request fails with `400 IDP-1006`. A URL that is not absolute `http` or `https`, has no valid host, or carries a user name or password also fails with `IDP-1006`, as does a `timeoutMs` outside 1 to 20 000.
- **AC2.13:** Given an authentication endpoint or Identity Provider (Custom) connection, when it is created with an authentication type the server does not implement for them, then the request fails with `400 CON-1012`.

### R3. Connections in use cannot be deleted

**Requirement:** An administrator can see which flows use a connection, and cannot delete a connection that a flow uses.

**Acceptance criteria:**

- **AC3.1:** Given a flow whose extension step references a connection, when its usages are requested, then the flow is listed.
- **AC3.2:** Given that reference, when the connection is deleted, then the request fails with `409 httpconnection.ErrorHasBlockingDependencies`.
- **AC3.3:** Given no references, when the connection is deleted, then it returns `204`, and a later read returns `404 httpconnection.ErrorNotFound`.
- **AC3.4:** Given an organization unit that owns a connection, when its deletion is attempted, then it is refused with `OU-1006` and the unit and the connection are unchanged.
- **AC3.5:** Given a flow whose Authentication endpoint (Custom) or Identity Provider (Custom) step names a connection in `connectionId`, when the connection's usages are requested, then the flow is listed.
- **AC3.6:** Given that reference, when the connection is deleted, then the request fails with `409 idp.ErrorIDPHasBlockingDependencies` (`IDP-1013`) and the connection is unchanged.

### R4. A service answers with a fixed contract and the flow routes on it

**Requirement:** A service reports its decision with `actionStatus` (`SUCCESS`, `FAILED`, `INCOMPLETE`, `ERROR`), and the flow continues at the matching path. With `INCOMPLETE` it can send the user's browser to its own page and receive the outcome when the user returns.

**Acceptance criteria:**

- **AC4.1:** Given `SUCCESS`, when the step completes, then the flow continues at `onSuccess`.
- **AC4.2:** Given `FAILED` with `failureReason` and `failureDescription`, when the step has `onFailure`, then the flow continues there. The client receives `ErrExtensionActionFailed` with the description and `params.reason`.
- **AC4.3:** Given `INCOMPLETE` with a `failureDescription`, when the step has `onIncomplete` leading to a prompt, then that prompt is shown with `ErrExtensionInputRequired` and the description.
- **AC4.4:** Given `ERROR`, a missing, non-string or unknown `actionStatus`, a non-2xx status, a 3xx redirect, an empty or non-object body, a body over 64 KiB, a timeout, or an unreachable service, when the step evaluates the answer, then the outcome is `ERROR` with `ErrExtensionCallFailed`. The client response contains nothing from the service's body, and a redirect target is never called.
- **AC4.5:** Given a generic extension step answered `INCOMPLETE` with an absolute `http` or `https` `redirectUrl`, when the step evaluates it, then the client receives a redirection to that URL, and when the browser returns through the gate callback, the step calls the service again with the same `executionId` and with the returned code as `userInputs.code`, whether or not `inputKeys` names `code`. The Identity Provider (Custom) step sends the code as a top-level `code` instead (AC5.10). A return without a code sends the browser back to the service's page.
- **AC4.6:** Given `INCOMPLETE` with a `redirectUrl` that is `javascript:`, `data:`, relative, scheme-less or not a string, when the step evaluates it, then the outcome is `ERROR` and no redirection is returned.
- **AC4.7:** Given any response carrying `redirectUrl`, when the step stores data, then `redirectUrl` is not stored.

### R5. Only what the administrator selects is sent

**Requirement:** An extension receives the contract version and the safe parts of the step's flow context, the user inputs the administrator names, and runtime data within the configured selection. Secret engine state, client secrets and provider tokens are never sent.

**Acceptance criteria:**

- **AC5.1:** Given an extension step with no `inputKeys`, when it calls the service, then `userInputs` is `{}`, even when the flow holds a password.
- **AC5.2:** Given `inputKeys: [username, password]`, when it calls the service, then `userInputs` holds exactly those two inputs.
- **AC5.3:** Given runtime data holding `otpSessionToken` and `oauthState`, when any extension step calls the service, even with both named in `runtimeDataKeys`, then neither key is sent.
- **AC5.4:** Given no `runtimeDataKeys`, and runtime data holding `applicationId`, `userID`, `clientId` and `riskTier` (stored by an earlier extension), when the step calls the service, then `runtimeData` holds `applicationId` and `userID` only.
- **AC5.5:** Given `runtimeDataKeys: [clientId, riskScore]`, when the step calls the service, then `runtimeData` holds only those keys that are present.
- **AC5.6:** Given any call, when the request is sent, then the body carries `"version": "1"`.
- **AC5.7:** Given any call, when the request is sent, then the body carries `executionId`, `flowType`, `currentNodeId`, and `application` with only `id`, `ouId`, `name` and `type`.
- **AC5.8:** Given an application with an OAuth client secret and an authenticated user with provider tokens and attributes, when the step calls the service, then the body contains neither the secret, the tokens nor the attributes, and `authUser` carries each provider's `entityReference` only.
- **AC5.9:** Given an authentication endpoint step with `inputKeys: [otp]` and a flow holding `otp` and a password, when it calls the service in a flow that has not resolved a user, then the body is `version`, `application.id` and `userInputs` holding `otp` only, with no `user`. When the flow has resolved a user, then the body also carries `user.id`.
- **AC5.10:** Given an Identity Provider (Custom) step, when it calls the service, then the start call to `initiateUrl` carries `version`, `application.id` and `executionId` only, and the return call to `url` carries `version`, `executionId` and `code` only.

### R6. Returned data is stored safely

**Requirement:** Data a service returns is available to later steps, within an allowlist, and can never overwrite state the engine trusts.

**Acceptance criteria:**

- **AC6.1:** Given `SUCCESS` with fields `risk` and `claims`, when the step completes, then a later step's `runtimeData` holds `risk` as text and `claims` as compact JSON. `actionStatus` is not stored.
- **AC6.2:** Given `responseKeys: [username]` and a response that also carries `accessToken`, when the step completes, then only `username` is stored.
- **AC6.3:** Given a response containing a reserved key (for example `mapped_role_ids` or `userID`) as a top-level field, when the step evaluates it, then the outcome is `ERROR` and nothing from the response is stored.
- **AC6.4:** Given a reserved-key list in the executor, when a `RuntimeKey*` constant in `internal/flow/common` or a runtime-key constant in `internal/flow/executor` is missing from it, then the unit test suite fails.
- **AC6.5:** Given `FAILED` followed in the same execution by `SUCCESS`, when a later step reads runtime data, then `failureReason` and `failureDescription` are empty.

### R7. User-facing failure text is bounded and cannot reveal accounts

**Requirement:** Text a service sends for users is plain and bounded, and a credential failure returns ThunderID's own invalid-credentials error.

**Acceptance criteria:**

- **AC7.1:** Given a `failureDescription` of 300 characters containing control characters, when it is shown, then the user sees at most 256 characters, with no control characters.
- **AC7.2:** Given `FAILED` with `failureReason` `user_not_found`, and separately with `invalid_credentials`, when each is returned, then both return the same `ErrInvalidCredentials`, without `params.reason`.
- **AC7.3:** Given `FAILED` with no `failureDescription`, when it is shown, then the description is "The request was rejected".
- **AC7.4:** Given a `failureReason` containing characters outside `[A-Za-z0-9_.-]` or longer than 64 characters, when the error is returned, then `params.reason` is absent.

### R8. Every call is audited without sensitive data

**Requirement:** Each extension execution leaves one record an operator can use to tell a refusal from a broken service.

**Acceptance criteria:**

- **AC8.1:** Given observability is enabled, when any execution ends, then exactly one `EXTENSION_CALL` event is published in the flows category with `executionId`, `nodeId`, `connectionId`, `outcome`, the duration, and `httpStatus` when a response was received.
- **AC8.2:** Given an `ERROR` caused by a timeout, when the event is emitted, then `errorKind` is `timeout`.
- **AC8.3:** Given any execution, when the event is emitted, then it contains no URL, header value, request or response body, user input, runtime-data value or `failureDescription`.

### R9. A service can authenticate a user

**Requirement:** An administrator can let a service perform authentication, either by answering an authentication request or by signing the user in on its own page, so that the local user the service verified is resolved before authorization through the connection's account-linking rules, and the flow ends with a normal session for that user.

**Acceptance criteria:**

- **AC9.1:** Given an Authentication endpoint (Custom) step whose service answers `SUCCESS` with `authenticatedUser` holding the attribute `username: jdoe`, followed by an authorization step, when the flow completes, then the assertion's subject is the local user `jdoe`, even though the user's stored password was never checked.
- **AC9.2:** Given the same flow, when the service answers `FAILED`, then no user is authenticated, and the flow follows `onFailure`.
- **AC9.3:** Given a `SUCCESS` answer with no `authenticatedUser`, or with a blank `authenticatedUser.subject`, when the step evaluates it, then it fails with `ErrUserNotAuthenticated` and authenticates no one.
- **AC9.4:** Given the credentials authentication API, when a client sends credential type `extensionVerifiedEntityID`, then the request is rejected.
- **AC9.5:** Given a verified identity that matches more than one local user, or whose `userID` names an entity that does not exist or is not a user, when the step signs it in, then it fails and authenticates no one.
- **AC9.6:** Given an authentication step followed by an authorization step, when the flow runs, then authorization evaluates the resolved user's groups and roles, and the assertion carries the permissions granted to that user.
- **AC9.7:** Given a generic extension step followed directly by an authorization step, when the service answers `SUCCESS`, then the authorization step fails with `ErrUserNotAuthenticated` and no session is created.
- **AC9.8:** Given an authentication step with `allowAuthenticationWithoutLocalUser` followed by Provision User, when the service verifies a user that no local user matches, then one sign-in creates that user from the returned attributes and authenticates them.
- **AC9.9:** Given the same flow and a verified user that a local user already matches, when the user signs in, then that user is authenticated and provisioning creates nothing.
- **AC9.10:** Given an authentication step without `allowAuthenticationWithoutLocalUser` and with no provisioning step, when the service verifies a user that no local user matches, then no user is authenticated and no assertion is issued.
- **AC9.11:** Given a user signed in by password, followed by a generic extension step, when the service answers `SUCCESS`, then the flow continues with the same user, and the request carried that user's ID in `runtimeData.userID` and `authUser`.
- **AC9.12:** Given a user signed in by password, followed by an Authentication endpoint (Custom) step, when it calls the service, then the request carries that user's ID in `user.id`, and a verified identity that resolves to another user, or to no local user, fails with `ErrInvalidFederatedUser` and the signed-in user is kept.
- **AC9.13:** Given an Authentication endpoint (Custom) step, when the service answers `INCOMPLETE` with a `redirectUrl`, then the outcome is `ERROR` with `errorKind` `contract` and the browser is not redirected. When it answers `INCOMPLETE` without one, then the flow follows `onIncomplete`.
- **AC9.14:** Given an Identity Provider (Custom) step, when the start call is answered `INCOMPLETE` with an absolute `http` or `https` `redirectUrl`, then the client is redirected to it, and when the browser returns with a code, the return call goes to `url` and a `SUCCESS` answer with `authenticatedUser` signs the user in.
- **AC9.15:** Given an Identity Provider (Custom) step, when the start call is answered `SUCCESS`, or `INCOMPLETE` without a valid `http` or `https` `redirectUrl`, or the return call is answered `INCOMPLETE`, then the outcome is `ERROR` with `errorKind` `contract` and `ErrExtensionCallFailed`, no one is signed in, and no redirect is returned.
- **AC9.16:** Given a flow whose authentication step sets `runtimeDataKeys`, or whose Identity Provider (Custom) step sets `inputKeys`, `responseKeys`, `maxAttempts` or `runtimeDataKeys`, when the flow is saved, then the save is refused as an unsupported property.
- **AC9.17:** Given an authentication step whose `connectionId` names a connection of the other authentication type or no connection, when the flow is saved, then the save is refused. When the step still runs, then it fails with `ErrExtensionConfigInvalid` and no request is sent.
- **AC9.18:** Given a Credentials step that declares a reserved credential type as an input, when the flow is saved, then it is refused. Given such a flow saved before the rule, when the step runs, then it fails authentication and the reserved type is not passed to the authn provider.
- **AC9.19:** Given a connection whose account linking is set to `email`, when the service answers `SUCCESS` with a `username` that a local user holds and no `email`, then no local user is matched.
- **AC9.20:** Given a generic extension step or an Identity Provider (Custom) step with `onIncomplete`, when the service answers `INCOMPLETE` with a valid `redirectUrl`, then the browser is redirected and the flow does not move to `onIncomplete`. Given an OAuth or OIDC step with `onIncomplete`, when it redirects, then the flow moves to `onIncomplete` as before.

### R10. Administrators configure everything in the console

**Requirement:** An administrator can create and edit the three connection types and the three kinds of step without writing JSON.

**Acceptance criteria:**

- **AC10.1:** Given the connection wizard, when an administrator chooses General service endpoint and enters a name and URL, then a connection is created with timeout 10 000 ms and authentication `none`, owned by the organization unit the administrator chose, or by the only one the deployment has.
- **AC10.2:** Given a connection's detail page, when the administrator edits the URL origin, then Save stays disabled until each secret of the current method is re-entered.
- **AC10.3:** Given the flow builder, when an administrator adds an extension step, then a connection must be selected before the flow can be saved, and the step offers no URL, headers or timeout fields.
- **AC10.4:** Given the flow builder, when an administrator adds inputs to send, then `inputKeys` stores them. With none chosen, `inputKeys` is empty.
- **AC10.5:** Given the flow builder, when an administrator ticks Allow authentication without a local user on an Authentication endpoint (Custom) or Identity Provider (Custom) step, then `allowAuthenticationWithoutLocalUser` is stored as `true`.
- **AC10.6:** Given an administrator signed in to the Console, when they create a connection, then the wizard creates it in the organization unit named by the `ouId` claim of their token, and sends `ouId` on create only.
- **AC10.7:** Given the connection type picker, when an administrator opens it, then it offers General service endpoint, Authentication endpoint (Custom) and Identity Provider (Custom).
- **AC10.8:** Given an Identity Provider (Custom) connection form, when the Authenticate URL has a different origin from the Initiate URL, or either URL is `http` while an authentication method is set, then the form shows an error on that field.
- **AC10.9:** Given the detail page of an Authentication endpoint (Custom) or Identity Provider (Custom) connection with a stored credential, when the user name or the origin of either URL changes, then Save stays disabled until each secret of the current method is re-entered. For a General service endpoint the trigger is the origin of its URL.
- **AC10.10:** Given the flow builder, when an administrator adds an Authentication endpoint (Custom) or Identity Provider (Custom) step, then only connections of that step's own type can be selected, a connection must be selected before the flow can be saved, and neither step offers a Runtime data field.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-10-09 | Initial specification, from design discussion #5659 and the proof of concept. |
| 0.2 | 2026-10-12 | The request mirrors the flow context, with `inputKeys` and `runtimeDataKeys` as filters. Added the redirect to a service's page (moved into scope), provisioning after the resolver, and the custom authentication flow patterns with the step-by-step setup of each, from the proof of concept's run against a PIN service. |
| 0.3 | 2026-10-13 | Review fixes: pattern 1 uses `verifiedUserId`, since `userId` is reserved; a service must not return reserved keys; a connection with authentication requires an `https` URL (AC2.7); separate PostgreSQL and SQLite schemas; flow data is sent only when named in `runtimeDataKeys` (AC5.4); a response format section for service authors; sample PIN service responses for each custom authentication pattern. |
| 0.4 | 2026-10-13 | The inline endpoint is removed; an extension step calls only through an HTTP endpoint connection (AC1.1 to AC1.3, AC10.3). The audit event is published on the observability event bus as `EXTENSION_CALL` (R8). The never-sent and reserved lists add `passkeySessionToken`, executor-owned keys and SSO checkpoint keys (AC6.4). |
| 0.5 | 2026-10-13 | Connection authentication reuses the shared outbound authentication model (`none` and `basic` today; bearer token and API key follow in a separate feature), with its secret-retention rule and the URL origin as the credential target. Plain headers refuse credential-carrying and HTTP-managed names (AC2.8). URL host and port are validated and the URL stored canonicalized. A separate error for an invalid description. The URL and its query string are documented as not secret. An omitted secret is kept under the shared rule; `******` is not treated as a kept value. |
| 0.6 | 2026-10-14 | Aligned with the HTTP endpoint connection implementation: `PROPERTIES` stores the shared model's authentication property array, not a separate `secrets` array; connection errors are named by their `httpconnection.Error*` constants, and an unsupported authentication type returns the existing `connection.ErrorInvalidAuthenticationType`; the create wizard includes authentication; the primary key is `(DEPLOYMENT_ID, ID)`, as in the other configuration tables. |
| 0.7 | 2026-10-15 | Aligned with the extension executor implementation: `groups` and `password` are reserved, while profile attributes stay storable; a credential failure returns ThunderID's own `ErrInvalidCredentials` with no params (AC7.2); a connection that exists but cannot be resolved is `ErrExtensionCallFailed` with `errorKind` `internal`; the audit event carries `failureReason` but never `failureDescription`; a flow whose extension step has no connection is refused at save (AC1.2); property types for `inputKeys`, `runtimeDataKeys` and `responseKeys`; an `INCOMPLETE` without `onIncomplete` ends the flow with an internal server error; a redirect is treated as `ERROR` until custom authentication is delivered; the embedded engine has no connection resolver; the never-sent and engine-key lists add the linking, ownership and OU keys the executor classifies. |
| 0.8 | 2026-10-26 | HTTP endpoint connections are owned by exactly one organization unit. `ouId` is required on create, has to exist and cannot change (`CON-1030`, `CON-1028`, `CON-1029`), responses carry it, and deleting an organization unit that owns a connection is refused with `OU-1006` (AC3.4). Both `HTTP_CONNECTION` schemas gain `OU_ID VARCHAR(36) NOT NULL`, and the other connection tables gain it in the same change. The create wizard takes the organization unit from the signed-in user's token (AC10.6). |
| 0.9 | 2026-12-03 | Aligned with the authentication executors as built. The extension auth resolver, with its `sourceKey`, `matchAttribute` and `ErrExtensionAuthResolverConfigInvalid`, is replaced by the extension authentication executor and the extension federation executor (R9 and its acceptance criteria are rewritten, AC9.1 to AC9.17). Adds the Authentication endpoint (Custom) and Identity Provider (Custom) connections (`EXTENSION_AUTHENTICATION`, `EXTENSION_FEDERATION`) with `endpoint_url`, `initiate_url`, `timeout_ms`, the shared central `authentication` object, per-URL secret retention, `IDP-1006` and `CON-1012`, the same-origin rule, URLs stored as given, and the https rule at save versus the call-time guard (AC2.9 to AC2.13, AC3.5). Adds the per-executor request bodies (AC5.9, AC5.10); the contract version stays `"1"` because version 1 is unreleased. `runtimeDataKeys` is refused on the authentication steps and `maxAttempts` is documented. The redirect rules replace the statement that any redirect is `ERROR`: the generic step and the federation start call act on one, the authentication endpoint step treats it as a contract error (AC9.13 to AC9.15), and the returned `code` is always sent (AC4.5). The console labels, the Initiate and Authenticate URL fields, credential re-entry per vendor and the two flow-builder executors update the UI section (AC10.7 to AC10.10). Adds threat model additions for the redirect target, `executionId`, the unvalidated code, a compromised service and credential handling. |
| 0.10 | 2026-12-18 | Review fixes. A connection that sets no account-linking attributes links on `username`, and one that sets them never falls back to it (AC9.19). A `userID` naming no entity is refused rather than left unresolved (AC9.5). A second factor must resolve to the signed-in user and never replaces or provisions one (AC9.12), with a threat model addition. A redirect pauses on an extension step that has `onIncomplete`, while other redirecting executors keep forwarding to it (AC9.20). A Credentials step that declares a reserved credential type is refused on save and fails authentication at run time (AC9.18). Pattern 3 collects the PIN on a ThunderID prompt and sends it through `inputKeys`. AC4.5 accepts an `http` redirect and names the federation step's top-level `code`. A threat model addition for provisioning from service-chosen attributes. |
| 0.11 | 2026-12-21 | Review fixes. `ErrExtensionConfigInvalid` is the error of every step that cannot run as configured, including an unusable property value, and follows the step's `onFailure` route where a misconfigured step used to end the request with an internal server error. A connection that exists but cannot be resolved ends the request with an internal server error, not `ErrExtensionCallFailed`. The errors table lists `ErrExtensionReturnNotVerified`. Reaching `maxAttempts` while waiting for the browser's return is an internal server error. A `code` the flow held before the redirect is dropped. The threat model link points at #5746. |
