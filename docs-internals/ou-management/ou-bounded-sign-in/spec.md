# OU-Bounded Sign-In and Org Switch Specification

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [Feature issue #5625: A single user identity with access to multiple organization units](https://github.com/thunder-id/thunderid/issues/5625), [Issue #6302: Bound each sign-in to one organization unit](https://github.com/thunder-id/thunderid/issues/6302), [Issue #6646: Flow templates for organization sign-up and enterprise SSO sign-in](https://github.com/thunder-id/thunderid/issues/6646), OU-bounded sign-in threat model (#7283, in review), [Machine-to-Machine Access Across Organization Units specification](../m2m-access-across-ous/spec.md), [User sharing specification](../user-sharing/spec.md), App-native SSO specification (#7213, in review), [SSO Session Management specification](../../sso-session-management/spec.md), [RFC 6749](https://www.rfc-editor.org/rfc/rfc6749), [RFC 8693](https://www.rfc-editor.org/rfc/rfc8693), [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html)

## Summary

Before this feature a sign-in did not belong to an organization unit. User lookups ran across every unit, so a user of any unit could sign in to an application another unit owned and a username used in two units was ambiguous. The organization claims named the user's own unit, and authorization counted role assignments made in every unit, so a user shared into a child unit could not act as a member of it, and an application shared with several units could not tell which one the user was acting in.

This feature bounds sign-ins to one unit, as [The sign-in boundary](#the-sign-in-boundary) defines, and lets a signed-in user move between units:

- The unit a sign-in lands in comes from the request (`GET /ou/{ouId}/oauth2/authorize`, `ouId` on `POST /flow/execute`, a device secret exchanged at `POST /ou/{ouId}/oauth2/token`), from an unshared application's own unit, or from a Resolve OU node before or after the user signs in.
- Once the unit is decided, user lookups (except the attribute uniqueness check and the provisioning existence lookup), authorization, the role assignments the `roles` claim counts, the stored groups the `groups` claim lists, and the organization claims are held to it.
- SSO sessions are reused per unit, and a shared application's sign-in that has decided no unit by Check SSO follows the unit the user last signed in to, when the user may still sign in to that application there.
- `POST /ou/{ouId}/oauth2/token` redeems an authorization code issued for that unit and switches a signed-in user into the unit with a device secret. A refresh token that records its unit is refused once its subject can no longer sign in to that unit.
- Three B2B flow templates build on it, and the Role executor assigns named roles in sign-up flows.

One decision governs the rest:

> A sign-in lands in exactly one organization unit where both its user and its application are found, and every path that completes a sign-in without the user's credentials (SSO reuse, a device secret switch, the refresh of a token that records its unit) checks that unit again.

The unit is the runtime value `ouId` that flow sharing (#6219) introduced as the unit a flow acts for. Resolve OU and SSO reuse never replace a unit fixed before the flow ran, and a sign-in that decided no unit, or one its user is not in, is refused before its assertion is issued.

In scope: sign-in (`AUTHENTICATION`) and device authorization (`DEVICE_GRANT`) flows, the two unit endpoints for user grants, SSO reuse per unit, the refresh re-check, the unit a just-in-time (JIT) user is created in, the flow validator's placement rules, and the three templates of #6647.

Out of scope, with where each lives:

- Client credentials at `/ou/{ouId}/oauth2/token`, application sharing, client admission to a unit, the setting that registers the unit routes, and resource server availability: the [Machine-to-Machine Access Across Organization Units specification](../m2m-access-across-ous/spec.md), the M2M specification below.
- Sharing a user into a unit, the units a user can list (`GET /users/me/ous`), and the revocation an unshare writes: the [User sharing specification](https://github.com/thunder-id/thunderid/pull/7210).
- Issuing a device secret and exchanging it at `/oauth2/token`: the [App-native SSO specification](https://github.com/thunder-id/thunderid/pull/7213).
- The invitation flow and its Role and Sharing executor modes: the [Invitation flow specification](https://github.com/thunder-id/thunderid/pull/7212).
- Per-unit flow variables and flow sharing: flow sharing specification, in review in #6854.
- The SDK unit switcher: the [SDK specification](../../sdk-development/spec.md#organization-operations).
- Binding the direct authentication APIs to a unit, and placing accounts a registration creates in the application's unit: designed in #6302, not built.
- Refreshing at `/ou/{ouId}/oauth2/token` a refresh token issued in that unit: designed, not merged.
- Holding registration, recovery and onboarding flows to a unit, and making `ouId` a mandatory access token claim: follow-ups under #6302.

## Architecture

```mermaid
flowchart TD
    subgraph Entry["Where the unit comes from"]
        AZ["GET /ou/{ouId}/oauth2/authorize"]
        FX["POST /flow/execute with ouId"]
        TK["POST /ou/{ouId}/oauth2/token<br/>device secret"]
    end
    AZ -->|withPathOU| CTX[Accessing unit on the request context]
    FX -->|HandleFlowExecutionRequest| CTX
    TK -->|AccessingOUMiddleware, ClientOUAdmissionMiddleware| CTX
    CTX --> BS["flowexec boundSignIn<br/>runtime ouId, ouFixed"]
    BS --> ENG["Flow engine<br/>sign-in boundary on every node"]
    ENG --> RES[Resolve OU executor]
    ENG --> CRED[Credentials and federated executors]
    ENG --> SESS[Session executors]
    ENG --> AUTHZ[Authorization executor]
    ENG --> ASRT["AuthAssertExecutor<br/>refuseOutsideSignInBoundary"]
    RES -. IsEligibleOU, GetEligibleOUs .-> OUP[OU provider]
    ASRT -. IsEligibleOU .-> OUP
    SESS -. reuseOU .-> SSO[SSO session service]
    SSO -. IsEligibleOU .-> OUP
    CRED -. bounded lookups .-> ENT[Entity service]
    OUP --> ENT
    OUP --> IC[Inbound client service]
    ENT --> SH[Sharing service]
    IC --> SH
    ASRT --> CODE["Code and attribute cache<br/>ouId attribute"]
    CODE --> TOKC["Code grant issueTokens<br/>code issued for the path unit"]
    TOKR["Refresh grant<br/>verifyStillInIssuingOU"] -. IsEligibleOU .-> OUP
```

| Component | Responsibility |
|---|---|
| `withPathOU` (`internal/oauth/oauth2/authz`) | Puts the `{ouId}` path value on the request context with `syscontext.WithAccessingOUID`, without looking it up, so the flow start refuses a missing unit exactly as an unusable one. Refuses a blank value |
| `HandleFlowExecutionRequest` (`internal/flow/flowexec`) | Accepts `ouId` only on a request that starts an `AUTHENTICATION` flow, and puts it on the context the same way |
| Unit token route (`internal/oauth/oauth2/token`) | Client authentication, then the accessing unit and client admission middlewares of the M2M feature, then a grant gate that serves only client credentials, the authorization code and a device secret token exchange |
| `boundSignIn`, `unsharedAppOUID` (`internal/flow/flowexec`) | At every start of an `AUTHENTICATION` or `DEVICE_GRANT` flow, marks the flow bounded, checks a named unit, else fixes an unshared application's own unit, and writes runtime `ouId` with the `ouFixed` mark |
| Flow engine (`internal/flow/flowexec/engine.go`) | Puts the sign-in boundary on each node's context, carries it into a sign-in flow a bounded sign-in calls, forgets a picked unit whose connection a Resolve Variables node finds unset, and drops the user, assertion and session handle of a sign-in the boundary refused |
| Sign-in boundary (`internal/authnprovider/common`) | `SignInBoundary` (unit, application, signed-in entity) with `WithSignInBoundary` and `SignInBoundaryFrom`, the one carrier every provider reads |
| OU provider (`internal/ou/provider.go`) | `IsEligibleOU`, `GetEligibleOUs` and `IsApplicationShared`, answered on demand from the boundary on the context |
| Entity service (`internal/entity`) | `EntityOUs` (an entity's own unit and the units it is shared into), and the bounded `IdentifyEntity`, `SearchEntities`, `ResolveLinkedAccounts`, `GetLinkedEntities` and `GetTransitiveEntityGroups` |
| Resolve OU executor (`ouResolverExecutor`) | Skips when the unit is decided, otherwise decides it by strategy, before or after sign-in |
| `AuthAssertExecutor` | Refuses a bounded sign-in with no unit (`FET-1124`) or one its user cannot sign in to (`FET-1122`), and writes the organization claims of the decided unit |
| Authorization executor, role service | Scope access evaluations and the `roles` claim to the decided unit |
| SSO session service (`internal/flow/session`) | Decides whether a sign-in may reuse a session and which unit it follows, records each participant under its unit, and keeps the unit out of saved checkpoints |
| Grant handlers (`internal/oauth/oauth2/granthandlers`) | `issueTokens` redeems at a unit endpoint only a code issued for it; `handleDeviceSecretGrant` runs the switch; the refresh grant records the unit and re-checks it |
| Flow validator (`internal/flow/mgt/validator.go`) | Refuses a Resolve OU node reachable from a Session node (`FLM-1044`) and the Resolve OU and Role node settings below (`FLM-1023`) |
| `configure-flows` package (Console) | The three templates, the flow builder rules that mirror the validator, and the Role and Resolve OU panels |

Ownership boundary: the flow execution service decides where the unit comes from and owns the boundary's lifetime. The OU provider owns the eligibility answer, and every consumer (Resolve OU, the assertion step, SSO reuse, the refresh grant) asks it rather than computing membership. The entity service owns which entities a bounded lookup returns. The OAuth layer owns the two unit routes and what each grant does with the unit, and reads the decided unit only from the `ouId` attribute the sign-in recorded. None of them reaches into the sharing framework's policies; they ask the inbound client and sharing services.

The feature uses these existing seams without changing their contracts:

| Seam | Use |
|---|---|
| Runtime `ouId` (`common.RuntimeKeyOUID`, #6219) | The decided unit. Per-unit flow variables resolve for it |
| `syscontext.WithAccessingOUID`, `AccessingOUMiddleware`, `ClientOUAdmissionMiddleware` (M2M feature) | Carry the path unit, resolve it and admit the client on the unit token route |
| Inbound client service (`IsClientAccessibleFromOUByEntityID`, `IsClientShared`) | Answer whether an application is usable from a unit and whether it is shared at all |
| Sharing service (`IsVisible`, `ListResourceSharedOUIDs`) | Answer whether an entity is shared into a unit, and the units it is shared into |
| Authorization service (`AccessEvaluationRequest.OUID`, #6200) | Counts only the role assignments made in the named unit |
| Revocation criteria (`revocation.OUCriteria`, #7087) | Checked when a code or switch is redeemed, for the unit the sign-in recorded, while `oauth.token_revocation.enabled` is on |
| Device secret validation and the silent flow (`AuthorizeWithSSOSession`) | Run the switch; owned by the App-native SSO specification |

The feature adds one column (`SESSION_PARTICIPANT.OU_ID`), three methods on the public `OrganizationUnitProvider` interface, one route (`GET /ou/{ouId}/oauth2/authorize`), two grants on the M2M feature's unit token route, and no setting.

## Detailed design

### The sign-in boundary

A flow is **bounded** when it is an `AUTHENTICATION` or `DEVICE_GRANT` flow. `boundSignIn` marks it so (`EngineContext.SignInBounded`) at every start, whatever started it: either authorize endpoint, `prompt=none`, CIBA, device authorization, `POST /flow/execute`, or the silent flow behind a device secret switch. The mark is stored with the flow context, so each later request of the same execution stays bounded. A device authorization request names no unit, so its sign-in is bounded as the [Device Authorization Grant specification](../../device-authorization-grant/spec.md) states. Registration, recovery, onboarding, invitation and administration flows are not bounded.

On each node the engine puts a `SignInBoundary` on the node's context: the runtime `ouId` as it stands when the node runs, the application, and the signed-in entity once one has authenticated. Every provider reads the unit from there, so the entity service, the role service and the session service need no unit parameter. The boundary lives under a context key in `internal/authnprovider/common`, so only ThunderID's own providers read it.

A CALL node's callee is bounded when its caller is bounded and the callee is a sign-in flow. It starts with the caller's runtime `ouId`, and keeps the caller's `ouFixed` mark, so a sign-in sub-flow lands in the unit its caller decided.

When a node refuses a sign-in for its boundary (`FET-1122` or `FET-1124`), `dropRefusedSignIn` clears the authenticated user, the assertion and the session handle from the step, so neither the client nor a calling flow receives them.

### Where the unit comes from

`boundSignIn` decides the unit before the first node runs:

| Source | Applies when | Result |
|---|---|---|
| `GET /ou/{ouId}/oauth2/authorize` | Authorization code flow | The path unit, fixed |
| `ouId` on `POST /flow/execute` | Request that starts an `AUTHENTICATION` flow | The named unit, fixed |
| Device secret at `POST /ou/{ouId}/oauth2/token` | Unit switch | The path unit, fixed |
| Nothing named, application not shared | Any start | The application's own unit, fixed |
| Nothing named, application shared | Any start | Undecided: a Resolve OU node or SSO reuse decides it |

A named unit is checked with `IsEligibleOU` before any node runs. Before sign-in that asks only whether the application is usable from the unit: the unit owns it, or one of its sharing policies reaches the unit. A unit that does not exist is not eligible, and is refused like one the application is not usable from, with `FES-1028`, so the flow start does not say which; a request that binds a resource server is answered first by the resource server check (M2M specification). The unit authorize endpoint returns that refusal as an `unauthorized_client` redirect to the validated redirect URI, described `Client is not authorized for the requested organization unit`, the same text the M2M token route uses; the switch returns it as `invalid_grant`. A failure to answer is a server error, never an admission.

A fixed unit is written as runtime `ouId` with `ouFixed` set to `true`. Resolve OU skips when a bounded flow already has `ouId`, and the engine forgets only a unit that is not fixed (see [Deciding the unit with Resolve OU](#deciding-the-unit-with-resolve-ou)). Because `ouId` names the unit the flow acts for, a fixed unit also selects that unit's flow variable values (#6219).

`ouId` on `POST /flow/execute` is accepted only with `flowType` `AUTHENTICATION` and no `executionId` or `flowId`; anything else is refused with `FES-1026`. It is an ID; handles are not resolved, since a handle is unique only among siblings. The request names the unit by itself only for a flow-native application; a redirect-based client uses the unit authorize endpoint.

### Deciding the unit with Resolve OU

The Resolve OU executor (`ouResolverExecutor`) does nothing in a bounded flow that already has `ouId`. Otherwise it follows its `resolveFrom` property:

| Strategy | Before the user signs in | After the user signs in |
|---|---|---|
| `prompt` | The user submits a unit at or below `parentOuId`, or, with `directChildrenOnly`, a direct child of it by ID or by handle. A pick the user submits must pass the application check below before credentials are asked for. When the parent has no children, the parent itself is decided without asking and without the application check, with or without `directChildrenOnly`; the assertion step checks it | The node offers the units the user is eligible for (`GetEligibleOUs`) at or below `parentOuId`, or only its direct children with `directChildrenOnly`. One is decided without asking; several are offered as a selection; none ends the sign-in with `FET-1122` |
| `promptAll` | Any existing unit ID, with no application check | Same |
| `caller` | The unit of the token on the request | Same |

Before sign-in no unit is ever listed. A `prompt` pick the user submits is checked against the application with `IsEligibleOU` and no subject, the same question the start asks, before credentials are asked for. With `directChildrenOnly` and an `ouHandle` input, a handle that names no direct child of the parent is asked for again with `FET-1029`, and a child the application is not usable from is asked for again with `FET-1123`, "This application isn't available in that organization", a message of its own so the user can check the organization name. So someone who has not signed in can learn, by guessing a direct child's handle, whether that unit exists and whether the application is usable there. This is deliberate (#6303): the user types the organization's name, and a distinct answer lets them correct it. A unit ID outside the parent's subtree, or one the application is not usable from, is asked for again.

After sign-in, the options are labels: each unit's handle path from the root (`acme/engineering`), or, with `directChildrenOnly`, its own handle (`engineering`). They are sorted by label. The parent itself is offered unless `directChildrenOnly` is set. A submitted label that matches no option is asked for again with `FET-1029`. When the OU provider cannot list units for the signed-in subject (`OU-1020`), the node falls back to the before-sign-in pick.

`promptAll` and `caller` decide only where the sign-in tries to land. Whichever strategy picked the unit, the assertion step admits only a unit the user is eligible for.

When a Resolve Variables node finds a connection variable unset for the decided unit and goes to its `onFailure` node, the engine forgets the unit and the selection a step picked (`forgetOUSelection`), so a flow that returns to the Resolve OU node asks again rather than keeping the unit that just failed. No other failure forgets the unit, and a fixed unit is never forgotten.

### Eligibility

The OU provider answers from the boundary on the context, on every call, with nothing recorded at sign-in:

- `IsEligibleOU(ctx, ouID)`. With a signed-in entity the entity store holds, the unit must be one the entity is in (`EntityOUs`: its own unit, then the units it is shared into when its category can be shared) and one the application is usable from. Before sign-in, the unit must be one the application is usable from. An empty or missing unit is not eligible.
- `GetEligibleOUs(ctx)`. The units the signed-in entity is in, kept where the application is usable. Without a signed-in entity the store holds, it returns `OU-1020` and never a list.
- `IsApplicationShared(ctx)`. Whether the application has any sharing policy, which decides whether `unsharedAppOUID` fixes the application's own unit.

Users, agents and applications are the shareable categories at this commit; an entity of another category is in its own unit only. Nothing is recorded at sign-in, so the assertion asks again with what the services answer then, and a share removed after the pick is seen there. A failure in any of these is returned as a server error, and every caller treats it as a refusal: `boundSignIn` returns a server error, the refresh grant answers `server_error`, and the assertion step and SSO reuse fail the step.

The three methods sit on the public `OrganizationUnitProvider` interface (`pkg/thunderidengine/providers`), beside its existing unit lookups:

```go
// GetEligibleOUs returns the organization units the signed-in user of the sign-in on the context may sign in
// to, kept where its application is usable. Without a signed-in user it returns a client error, never a list.
GetEligibleOUs(ctx context.Context) ([]string, *common.ServiceError)
// IsEligibleOU reports whether the sign-in on the context may land in the organization unit: one its
// signed-in user is eligible for, or, before sign-in, one its application is usable from.
IsEligibleOU(ctx context.Context, ouID string) (bool, *common.ServiceError)
// IsApplicationShared reports whether the application of the sign-in on the context is shared.
IsApplicationShared(ctx context.Context) (bool, *common.ServiceError)
```

The engine refuses to start without an OU provider, and the server's provider refuses every eligibility question until the entity and inbound client services are wired into it (`SetSignInEligibilityResolvers`). An embedder's provider cannot read the boundary, which `pkg/` does not expose; only the server's own provider answers these methods.

### Lookups held to the unit

With a decided unit X on the boundary, the entity service keeps only entities X owns, or, for a shareable category, entities shared into X (`keepInOU`):

| Lookup | With a decided unit | Without one |
|---|---|---|
| `IdentifyEntity` | The store's search, then the owned-or-shared filter. One match identifies the user; several are ambiguous; none is not found | Deployment-wide, as before the feature |
| `SearchEntities` | Same filter | Deployment-wide |
| `ResolveLinkedAccounts`, `GetLinkedEntities` | Holders of a federated identity that are in X | Every holder |
| `GetTransitiveEntityGroups` | Only groups X owns, since groups are never shared (#6358) | Every group |

Two consequences follow. In a sign-in bounded to X, a user neither owned by X nor shared into it is not found, and is refused as an unknown username is, before the password is checked; a username a user outside X also uses still identifies the one user X sees, and two users X sees with one username are ambiguous. A federated identity whose link is held only by users neither owned by X nor shared into it is not found in X, so JIT provisioning in X creates a new account in X holding the same link.

Without a decided unit, as in a shared application's sign-in that decides its unit after the user signs in, the user is found anywhere and checked against the unit after sign-in, by Resolve OU or the assertion step.

These lookups stay deployment-wide inside a sign-in, on purpose: the attribute uniqueness check a user type applies, and the provisioning executor's existence lookup, so an identifier unique across the deployment stays unique. A federated identity is matched only through its link, never on attributes, so the existence lookup does not stop the new account in X described above; the uniqueness check fails that provisioning step when a unique attribute the identity carries, such as the shipped `person` type's `email`, already belongs to another user.

### Completing the sign-in

`AuthAssertExecutor` runs `refuseOutsideSignInBoundary` after the assurance and account-hold checks and before it builds the assertion:

1. A bounded sign-in with no runtime `ouId` is refused with `FET-1124`, "Organization unit not resolved".
2. `IsEligibleOU` is asked with the signed-in subject. A unit the subject is not in, or the application is not usable from, is refused with `FET-1122`, "You don't have access to this application".
3. Otherwise the assertion is built.

The assertion's `ouId`, `ouName` and `ouHandle` name the decided unit, not the user's own unit, each only when the application's requested attributes list it. The same values go into the attribute cache the authorization code points to, which the token endpoint reads for the tokens and for the unit check below. A sign-in records its unit in the cache only when the application lists `ouId` in the attributes the request draws on.

The decided unit also scopes these steps:

- **Authorization.** The Authorization executor puts runtime `ouId` on every access evaluation, so only role assignments made in that unit count. Roles a federated connection maps for the session count only where they are assignable in that unit (see the [Federated Entity Authorization specification](../../federated-entity-authorization/spec.md)). The step's place in the flow is the flow designer's: it scopes its evaluation only when it runs after the unit is decided, and the Basic + Enterprise SSO template places it there on both branches.
- **`roles` claim.** `GetUserRoles` falls back to the boundary's unit when its caller names none, so it counts only role assignments made there.
- **`groups` claim.** The user's groups are read with `GetTransitiveEntityGroups`, which keeps only groups the unit owns (#6358). Refresh and userinfo reuse the attributes cached at sign-in.

Self-service APIs such as `GET /users/me` still act on the user's own profile; the token's unit decides only where the user acts.

### Single sign-on per unit

A session stays one per subject and login flow (see the [SSO Session Management specification](../../sso-session-management/spec.md)), and serves the subject in every unit. What changes is whether a bounded sign-in may reuse it, decided by `reuseOU` in the session service, which both `FindCheckpoint` (Check SSO) and `LoadCheckpoint` (Load) call:

| The joining sign-in | Reuse | Unit it follows |
|---|---|---|
| Not bounded | Allowed | None |
| Bounded, unit X decided | Only while the session's subject is eligible for X | X |
| Bounded, no unit decided | Only when the session has a last-used unit L and the subject is eligible for L for the joining application | L, written into runtime `ouId` |
| Any of the above refused | The sign-in authenticates, as with `prompt=login` | Decided by the flow's own steps |

The **last-used unit** is the unit of the session's participant row that has a unit and the latest `LAST_ACTIVE_AT`. Every bounded sign-in that passes a Save / Load Session node records its participant under the unit it signed in to, and so does a device secret switch, so a later sign-in of a shared application that has decided no unit by Check SSO follows the last such sign-in or switch. Naming a unit, an unshared application, a unit decided before Check SSO, or `prompt=login` overrides it.

The silent paths answer a refused reuse without prompting: `prompt=none` gets `login_required` (OpenID Connect Core section 3.1.2.6), and a device secret exchange gets `interaction_required`, on `/oauth2/token` as on the unit endpoint.

Participants are recorded per application and unit (`participantOU`): a participant is recorded under the unit only while the subject may sign in there, and under none otherwise, so a sign-in the assertion will refuse never becomes the last-used unit. An application signed in under two units is two participants of the same session, each with its own token family; sign-out revokes every family and notifies each application once (see the [OpenID Connect Back-Channel Logout specification](../../back-channel-logout/spec.md)).

A saved checkpoint never stores `ouId` or `ouFixed` (`snapshotRuntimeData`), so the joining sign-in's unit comes from the reuse rule above, not from the checkpoint.

On reuse, the steps between Check SSO and Load are skipped, and reuse decides the unit as above before Load records the participant. A Resolve OU node after Save or Load would run only once the session and its participant row were written without the unit, so the flow validator refuses a Resolve OU node reachable from a Session node (see [Flow validation](#flow-validation)). Resolve OU belongs before Check SSO, so both paths pass through it, or between the steps that sign the user in and Save, where only the fresh path runs it.

### The unit a JIT user is created in

Inside a sign-in, the Provisioning executor creates a JIT user in runtime `ouId`: the fixed unit or the one Resolve OU decided, before the user type's default unit. A node that sets `provisioningOU: userType` creates the user in the user type's unit instead, and the assertion step then admits the new user only when that unit is the sign-in's unit (`FET-1122` otherwise). Registration flows are not bounded; the unit their accounts land in is set by their own steps.

### The unit authorize endpoint

`GET /ou/{ouId}/oauth2/authorize` is registered beside `GET /oauth2/authorize`, against the same handler, and takes the same query parameters and gives the same answers. `withPathOU` sanitizes the path value and refuses a blank one with `400 invalid_request` as JSON, since no redirect URI has been validated yet. Otherwise the request runs as on `/oauth2/authorize` with the unit on the context, so the flow start fixes it or refuses it as above. Resource server availability for the unit (`invalid_target`) is the M2M specification's.

Both unit routes are public paths and are not advertised in discovery (RFC 8414); they share the deployment's issuer. They are registered when `server.enable_ou_qualified_endpoints` is on, which the ThunderID server sets at startup and an engine embedder leaves off by default (M2M specification).

### The unit token endpoint for user grants

`POST /ou/{ouId}/oauth2/token` runs client authentication, then `AccessingOUMiddleware` (a unit that does not exist is `400 unauthorized_client`), then `ClientOUAdmissionMiddleware` (a client whose application is not usable from the unit gets the same answer), then the token handler. Those middlewares and client credentials are specified in the M2M specification, which lists the three grants below as the ones the route serves; the authorization code and device secret grants are specified here.

The handler serves only three grants while a unit is on the context: `client_credentials`, `authorization_code` and `urn:ietf:params:oauth:grant-type:token-exchange`. Any other grant, `refresh_token`, the JWT bearer, device code and CIBA grants included, is refused with `400 invalid_request`, `The grant type is not supported on the organization unit scoped token endpoint`. The token exchange handler narrows itself further: on the unit route only a device secret is accepted as the subject token (a JWT `subject_token_type` whose `typ` header is the device secret's), and any other token exchange gets the same refusal once it passes the token endpoint's own checks, as on `/oauth2/token` (`unauthorized_client` for a client not allowed the grant, `invalid_authorization_details` for a request with `authorization_details`).

**Authorization code.** The code is consumed and its PKCE verifier checked as on `/oauth2/token` (RFC 6749 section 4.1.3). Then `issueTokens` compares the `ouId` attribute the sign-in recorded with the path unit. A code that records another unit, or none because `ouId` is not among the attributes the request draws on, is refused with `400 invalid_grant`, `The authorization code was not issued for the requested organization unit`. The comparison runs after the code is consumed, so a refused code cannot be retried at another endpoint (RFC 6749 section 4.1.2). Nothing new is stored on the code. `/oauth2/token` redeems a code whatever unit it records, as before. As on `/oauth2/token`, a code whose session has ended is refused with `invalid_grant`, `The authorization grant can no longer be used to issue tokens`, and the access and refresh tokens expire no later than the session's absolute deadline as computed at issuance (#7149).

**Revocation by unit.** When `oauth.token_revocation.enabled` is on, as it ships, `issueTokens` also checks the code against the revocation criteria for the unit the sign-in recorded, so a code minted before the user or the application lost the unit is refused with `invalid_grant`; the criteria and that check are the User sharing specification's for users (#7087) and the M2M specification's for applications. The revocation check, not the unit comparison above, also covers the code the switch below mints, since it shares `issueTokens`.

### Switching units with a device secret

A signed-in user moves to another unit without a redirect: the client posts the device secret it holds (App-native SSO specification) to `POST /ou/{X}/oauth2/token` as the `subject_token`:

1. The middlewares admit the client to X.
2. `handleDeviceSecretGrant` validates the device secret and calls `AuthorizeWithSSOSession`, which starts the client's login flow as `prompt=none` with X on the context. `boundSignIn` fixes X, or refuses it.
3. Check SSO and Load reuse the session only while its subject is eligible for X. Otherwise the flow needs the user, and the exchange answers `400 interaction_required`, `The SSO session cannot be used without user interaction`.
4. A refusal by the boundary at the start or the assertion answers `400 invalid_grant`, `The subject cannot sign in to the requested organization unit`.
5. The session the flow ran on must be the device secret subject's; that check, and the rest of the exchange, are the App-native SSO specification's.
6. Tokens are issued by `issueTokens`, with a refresh token when the client allows the refresh grant. The access and refresh tokens expire no later than the session's absolute deadline as computed at issuance, and a session that ends between the flow and issuance is refused with `400 invalid_grant`, `The authorization grant can no longer be used to issue tokens` (#7149). Load recorded the participant under X, so X is now the session's last-used unit.

The tokens name X when the application lists `ouId` in its access token attributes. The switch reaches any unit the user is in and the client is usable from, for as long as the session lives, when the device secret carries a session of the client's login flow and that flow completes without the user (App-native SSO specification). A switch never moves a refresh token: refresh is refused on the unit route, so moving to another unit always runs the sign-in flow again.

### Refresh

A refresh token records the unit its grant was issued in as the `access_token_ou_id` claim. `issuingOUID` takes it from the token response, else from the access token's `ouId` claim, so a user grant records it only when the application lists `ouId` in its access token attributes; rotation copies it to the new refresh token. The claim is not named `ouId`, because the API gate reads `ouId` from a bearer token as the caller's unit.

On `/oauth2/token`, after the refresh grant's session check (#6956) passes, a refresh token that records unit X:

- is refused with `400 invalid_grant`, `Invalid refresh token`, when `verifyStillInIssuingOU` finds that its subject can no longer sign in to X through the client (asking `IsEligibleOU` with the application and subject), for example after the user's share into X is removed;
- has its kept scopes re-evaluated in X (`reauthorizeScopes`), never widened;
- answers `server_error` when the check cannot be made.

A refresh token that records no unit is not re-checked against a unit (see [Known limitations](#known-limitations)).

### B2B flow templates

`frontend/packages/configure-flows/src/data/templates.json` carries three templates (#6647). A template becomes a flow only when an administrator creates one from it in the Console; nothing is seeded on the server.

| Template | `type` | Flow type | Steps |
|---|---|---|---|
| Organization Sign-up | `ORGANIZATION_SIGNUP` | `REGISTRATION` | User type, credentials, organization name and optional handle; `OUExecutor` creates the unit under the node's `parentOuId` or, as shipped, the user type's unit, with `generateOuHandle: true`; Provisioning creates the user in the new unit; Role (`role_assignment`) assigns the node's `roles` there |
| Organization Sign-up with Shared Account | `ORGANIZATION_SIGNUP_SHARED_ACCOUNT` | `REGISTRATION` | The same, except Provisioning sets `provisioningOU: userType`, so the account stays in the user type's unit, and Share (`share`) shares it into the new unit before Role assigns the roles there |
| Basic + Enterprise SSO | `BASIC_ENTERPRISE_SSO` | `AUTHENTICATION` | A password branch: credentials, then Resolve OU (`prompt`, `directChildrenOnly`) after sign-in. An SSO branch: Resolve OU (`prompt`, `directChildrenOnly`, `ouHandle` input) before sign-in, a Resolve Variables node declaring `enterpriseIdp`, OIDC sign-in through `{{var(enterpriseIdp)}}` with `allowAuthenticationWithoutLocalUser`, then Provisioning. Both branches end in Authorization and the assertion. It has no Session node |

The deployment's values are left blank in the file: `roles` on each Assign Roles node, and `parentOuId` on both Resolve OU nodes. The two sign-up templates carry `configureBeforeSave: true`, so the create wizard opens them in the builder unsaved, and the builder keeps Save disabled until their roles are set. Basic + Enterprise SSO is saved on creation: the wizard fills every unset `parentOuId` of a prompting Resolve OU node in a sign-in flow with the unit the flow is created in. A flow created in a project with no units of its own is created with the placeholder `{{PARENT_OU_ID}}`, and the Console then sets the unit the server placed the flow in.

The Share step's behaviour is the User sharing specification's, and the `enterpriseIdp` variable is set per unit through flow sharing (#6854). The prompts the templates show use bootstrap translation keys added with them: `forms.credentials.actions.enterprise_sso.label`, `forms.enterprise_sso.*`, `forms.organization_select.*` and `forms.organization.*`.

**Role executor in sign-up flows.** `role_assignment` runs in `INVITATION` and `REGISTRATION` flows; `role_selection` only in `INVITATION` (the Invitation flow specification owns both there). In a `REGISTRATION` flow, `assignNamed` reads the node's `roles` property (`common.NodePropertyRoles`): role IDs separated by spaces, with runtime placeholders resolved. It assigns every role to the flow's user (`userID`) in runtime `ouId`, in one transaction, so every role is assigned or none is. A role the unit cannot assign (neither owned by it nor shared with it with assignments editable) fails the step with `FET-1134`. No `roles`, or no unit or user in the runtime data, is a server error at run time; the validator refuses the first at save.

### Flow validation

The flow validator runs on create and update through the API and imports, and on declarative files at startup, where a refused flow stops the server. The Control Plane runs the same validator when a flow is saved there; sign-in itself runs on the Data Plane.

| Rule | Error |
|---|---|
| In an `AUTHENTICATION` flow, a Resolve OU node reachable from a Session node along any path, loops included | `FLM-1044`, naming both nodes |
| `resolveFrom: prompt` in an `AUTHENTICATION` flow without `parentOuId` | `FLM-1023` |
| `parentOuId` with another strategy or another flow type; `directChildrenOnly` with another strategy; a non-string `parentOuId` or non-boolean `directChildrenOnly` | `FLM-1023` |
| An `ouHandle` input without `prompt` and `directChildrenOnly`; with `directChildrenOnly`, inputs other than one required `ouId` or `ouHandle` | `FLM-1023` |
| A Role node in `role_assignment` mode in a `REGISTRATION` flow without `roles` | `FLM-1023` |
| An executor mode in a flow type it does not run in, such as `role_selection` in `REGISTRATION`, as the Invitation flow specification states | `FLM-1023` |

The `FLM-1044` rule follows nodes inside one flow definition and does not follow a CALL node into its target. The Console's flow builder mirrors the first, second and fifth rules: a Resolve OU node after a Session node is a warning, because the server refuses the save anyway and the author should not be blocked mid-draw; a missing parent or missing roles is an error that disables Save.

### Lifecycle and upgrade

| Change | Effect |
|---|---|
| A user's share into X is removed | The next assertion, SSO reuse, device secret switch and refresh of a token that records X are refused; a code minted for X before the removal is refused by the revocation check when `oauth.token_revocation.enabled` is on. Tokens already issued that name X are revoked by the unshare (User sharing specification) |
| An application's share with X is removed | The flow start, Resolve OU pick, admission on the unit token route and the assertion refuse X. Its tokens in X are revoked by the unshare (M2M specification) |
| The unit a session last used is deleted | That unit is no longer eligible, so a sign-in that would follow it falls back to a fresh sign-in |
| A unit a Resolve OU node names as `parentOuId` is deleted | Refused with `OU-1006` while an active flow names it: the flow service reports the reference to the resource dependency registry |
| A sign-in continues over several requests | The bounded mark and runtime `ouId` are part of the stored flow context, so every later request of the execution keeps them |
| Bootstrap re-run | Re-imports the translation bundle with upsert, overwriting an administrator's edits to the template prompt strings. The templates are not seeded |

Upgrading to this feature is a breaking change:

- A user can sign in to an unshared application only when the user lives in its unit or is shared into it. That includes the Console, which belongs to the Default unit and is not shared by the bootstrap. Share the users into the application's unit, or share the application with the users' units and have its sign-in decide the unit, with a Resolve OU node in its flow or by naming the unit on the request.
- A shared application on a flow that never decides a unit, such as the shipped `default-flow`, which has no Resolve OU node, is refused at its assertion with `FET-1124` unless the request names the unit.
- A flow with Resolve OU reachable from a Session node is refused on save and import, and a declared one stops startup.
- `SESSION_PARTICIPANT` gains `OU_ID` as part of its primary key (see [Data model](#data-model)).

### Failure behaviour

| Stage | Failure | Outcome |
|---|---|---|
| Flow start | Named unit missing or unusable | `FES-1028`; `unauthorized_client` redirect on the unit authorize endpoint; `invalid_grant` on the switch |
| Flow start, Resolve OU, assertion, SSO reuse | Eligibility lookup fails | Server error; nothing is admitted |
| Resolve OU before sign-in | Unknown handle, or application not usable from the pick | Asked again (`FET-1029`, `FET-1123`) before credentials |
| Resolve OU after sign-in | No eligible unit among those the node keeps | `FET-1122`; user, assertion and handle dropped |
| Assertion | No unit, or user not eligible | `FET-1124` or `FET-1122`; user, assertion and handle dropped |
| SSO reuse | Subject not eligible, or no usable last-used unit | Authenticates; `login_required` or `interaction_required` on silent paths |
| Participant write on Load | Fails with a token family, or finds the session ended or expired | Load fails, since logout revokes the families these rows record and an ended session's participant would hold a grant no termination reaches |
| Participant write on Save | Finds the session ended or expired before the checkpoint joins it | Nothing is saved; the sign-in continues outside the session, with a token family of its own |
| Participant write on Save | Any other failure | Save fails; the checkpoint context and the participant are written in one transaction |
| Participant write on Load | Fails without a token family, for another reason | Logged; the sign-in completes without the participant row |
| Unit token endpoint | Code for another unit or none | `invalid_grant`; code spent |
| Refresh | Subject left the recorded unit | `invalid_grant`; check failure is `server_error` |
| Sign-up template | Role not assignable after the unit and user exist | `FET-1134`; the unit and user stay |

### Events and caching

The feature publishes no audit event of its own. The token service's observability events (issuance started, issued, and a grant's failure) add `accessing_ou_id` for a request on a unit route, so an operator can see which unit a refusal inside the token service that names none to the caller was about; observability ships off (`observability.enabled`). The unit middlewares' `unauthorized_client` refusals and the refusal of a grant the unit route does not serve are made before the token service and publish no observability event. The `token.issue` audit event is unchanged and carries no unit.

The feature adds no cache. Eligibility is asked on every call of the entity, sharing and inbound client services, which cache as their own specifications describe.

### Standards

- **RFC 6749.** A code redeemed at a unit endpoint is consumed before the unit check, so the single-use rule of section 4.1.2 holds across endpoints. `unauthorized_client` (sections 4.1.2.1 and 5.2) is used for a unit the client may not act for, an extension of "not authorized to request an authorization code using this method", applied the same way on the authorization and token endpoints.
- **RFC 8693.** On a unit route, token exchange accepts only a device secret as the subject token; every other exchange that passes the token endpoint's own checks is `invalid_request`.
- **OpenID Connect Core 1.0.** `prompt=none` that cannot reuse a session in the unit answers `login_required` (section 3.1.2.6). `prompt=login` forces the fresh path and so overrides the last-used unit.
- **RFC 8414.** The unit routes are not published in the authorization server metadata; a client builds them from the issuer and the unit ID.

### Data model

`SESSION_PARTICIPANT`, in the `runtime_persistent` database, gains one column that joins its primary key:

```sql
CREATE TABLE "SESSION_PARTICIPANT" (
    SESSION_ID VARCHAR(36) NOT NULL,
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    APP_ID VARCHAR(36) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL DEFAULT '',
    TFID VARCHAR(36) NOT NULL,
    FIRST_JOINED_AT TIMESTAMP NOT NULL,
    LAST_ACTIVE_AT TIMESTAMP NOT NULL,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID)
);
```

SQLite declares the same columns with `DATETIME` timestamps. `OU_ID` is `''` for a participant that signed in under no unit, since a primary key column cannot be null in PostgreSQL.

ThunderID ships no migration scripts. On an existing PostgreSQL database, add `OU_ID VARCHAR(36) NOT NULL DEFAULT ''` to `SESSION_PARTICIPANT`, drop its primary key and add `PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID)`. On SQLite, recreate the table from `sqlite.sql` and copy the rows across with `OU_ID = ''`. A row written before the upgrade reads as signed in under no unit, so it never becomes a session's last-used unit.

Nothing else is stored. The decided unit lives in the flow context's runtime data and in the attribute cache the authorization code points to; a refresh token carries it as the `access_token_ou_id` claim; the revocation criteria by unit reuse the existing revocation table (#7087).

### API

| Specification | Change |
|---|---|
| `api/oauth2.yaml` | Adds `GET /ou/{ouId}/oauth2/authorize`; describes the authorization code and device secret grants on `POST /ou/{ouId}/oauth2/token` |
| `api/flow-execution.yaml` | Adds `ouId` to the flow request, with `FES-1026` and `FES-1028` |

| Method and path | Caller | Behavior |
|---|---|---|
| `GET /ou/{ouId}/oauth2/authorize` | Public; the client identified by `client_id` | As `/oauth2/authorize`, with the sign-in fixed to the path unit |
| `POST /ou/{ouId}/oauth2/token` | Public; client authentication as on `/oauth2/token` | `authorization_code` for a code issued for the unit; token exchange of a device secret into the unit; `client_credentials` (M2M specification) |
| `POST /flow/execute` with `ouId` | Public; the flow-native client | Starts an `AUTHENTICATION` flow fixed to `ouId` |

A flow-native start that names its unit:

```json
{
  "applicationId": "4b1c2e7a-0f0e-4f6b-9c1d-2a7e3d5c8b90",
  "flowType": "AUTHENTICATION",
  "ouId": "8a1f6c2e-3b4d-4e5f-9a6b-7c8d9e0f1a2b"
}
```

A switch into a unit:

```http
POST /ou/8a1f6c2e-3b4d-4e5f-9a6b-7c8d9e0f1a2b/oauth2/token
Content-Type: application/x-www-form-urlencoded

grant_type=urn:ietf:params:oauth:grant-type:token-exchange&client_id=customer-portal-client&subject_token=<device-secret>&subject_token_type=urn:ietf:params:oauth:token-type:jwt&scope=openid
```

```json
{
  "access_token": "<access token naming ouId 8a1f6c2e-3b4d-4e5f-9a6b-7c8d9e0f1a2b when listed>",
  "token_type": "Bearer",
  "expires_in": 3600,
  "id_token": "<ID token>",
  "refresh_token": "<refresh token recording the unit>",
  "scope": "openid"
}
```

| Code | Status | When |
|---|---|---|
| `FES-1026` | 400 | `ouId` on a request that does not start an `AUTHENTICATION` flow |
| `FES-1028` | 400 | `ouId` names a unit the application is not usable from, or none |
| `invalid_request` | 400 | Blank `{ouId}` on the unit authorize endpoint; a grant the unit token endpoint does not serve; a token exchange there that is not a device secret and passes the token endpoint's own checks |
| `unauthorized_client` | 302 or 400 | Unit missing or the application not usable from it, on either unit endpoint (on the authorize endpoint, after the resource server check), `Client is not authorized for the requested organization unit` |
| `invalid_grant` | 400 | A code not issued for the path unit; a boundary refusal of a switch; a refresh whose subject left its unit; a code whose grant an unshare revoked, while `oauth.token_revocation.enabled` is on; a code or switch whose session has ended (#7149) |
| `interaction_required` | 400 | A switch whose session cannot be used in the unit |
| `login_required` | 302 | `prompt=none` that cannot reuse a session in the unit |
| `FET-1029` | Flow step | A handle or a post-sign-in choice that names no option; asked again |
| `FET-1123` | Flow step | The picked unit is one the application is not available in; asked again |
| `FET-1122` | Flow step | No eligible unit after sign-in, or the assertion's unit is not eligible |
| `FET-1124` | Flow step | A bounded sign-in reached its assertion with no unit |
| `FET-1134` | Flow step | A sign-up's named roles cannot be assigned in the unit |
| `FLM-1044`, `FLM-1023` | 400 | Flow save refused by the rules in [Flow validation](#flow-validation) |

No route is exposed as an MCP tool. The MCP flow tools save flows through the same validator.

### UI

**Resolve OU after a session step (flow builder).** A Resolve OU node reachable from a Save / Load Session node is marked with a warning in the builder's notifications; saving is refused by the server with `FLM-1044`.

![A Resolve OU step wired after Save / Load Session, flagged in the builder with the warning in the notifications panel](assets/flow-builder-resolve-ou-after-session.png)

**Resolve OU properties in a sign-in flow.** With the `prompt` strategy in a sign-in flow, Parent OU ID is required; empty, it is an error that keeps Save disabled, listed in the notifications as "Resolve OU step `resolve_organization` has no parent organization unit, so the flow can't be saved."

![Resolve OU properties with the Prompt strategy and Parent OU ID empty: the field and node in error and Save disabled](assets/flow-builder-resolve-ou-properties.png)

**Role executor in a sign-up flow.** The only mode offered is Assign roles, with the Roles field; empty, it is an error that keeps Save disabled.

![The Role executor in a sign-up flow with the Assign roles mode and the Roles field empty, in error with Save disabled](assets/flow-builder-role-executor-sign-up.png)

**Choosing a template.** The two sign-up templates are listed under Self sign-up and Basic + Enterprise SSO under Sign-in.

![The template step of Create a flow for Self sign-up, searched for Organization: Organization Sign-up and Organization Sign-up with Shared Account](assets/flow-create-template-organization-sign-up.png)

**Choosing an organization after sign-in (Gate).** The after-sign-in Resolve OU of Basic + Enterprise SSO, for a user in several organizations.

![The Gate asking a user in two organizations, globex and initech, to choose one after sign-in](assets/gate-choose-organization.png)

**Sign in with SSO (Gate).** The first screen offers Sign in with SSO beside the password; it asks for the organization's handle, refused before any credential when the application is not available there.

![The Gate sign-in page offering Sign in with SSO beside the password](assets/gate-sign-in-with-sso-offered.png)

![Sign in with SSO refusing a handle: This application isn't available in that organization](assets/gate-sign-in-with-sso-refused.png)

**Create your organization (Gate).** The organization step of both sign-up templates; an empty handle is made from the name.

![The Gate sign-up step that names the new organization and its handle](assets/gate-create-organization.png)

### Configuration

The feature adds no server setting. Every choice below except `server.enable_ou_qualified_endpoints`, which the M2M specification owns, is made per application or per flow node.

| Key | Level | Default | Description |
|---|---|---|---|
| `server.enable_ou_qualified_endpoints` | Deployment | On for the ThunderID server, which sets it at startup; off for an engine embedder | Registers both unit routes (M2M specification) |
| `ouId`, `ouName`, `ouHandle` in the application's token attributes | Application | Not listed | Puts the decided unit in the tokens. A code is redeemable at a unit endpoint when `ouId` is among the attributes the request draws on: the access token attributes, and the ID token or userinfo attributes a scope or the `claims` parameter requests. A refresh token records its unit only when `ouId` is in the access token attributes |
| `resolveFrom` | Flow node, Resolve OU | Unset: the node does nothing | `prompt`, `promptAll` or `caller` |
| `parentOuId` | Flow node, Resolve OU | Unset | Required with `prompt` in a sign-in flow, refused elsewhere (`FLM-1023`); the Console fills it with the flow's unit on creation |
| `directChildrenOnly` | Flow node, Resolve OU | `false` | `prompt` only. Picks and options are direct children of the parent, labelled by handle; a parent with no children is decided itself |
| `ouId` or `ouHandle` input | Flow node, Resolve OU | `ouId` | With `directChildrenOnly`, one required input naming how the user identifies the child |
| `provisioningOU` | Flow node, Provisioning | `resolved` | `resolved` creates in runtime `ouId`; `userType` in the user type's unit. Any other value fails the node at run time |
| `roles` | Flow node, Role in `role_assignment` | Unset | In a `REGISTRATION` flow, required (`FLM-1023`): role IDs separated by spaces |

## Requirements

### R1. A sign-in lands in one organization unit where both the user and the application are found

**Requirement:** As an end user signing in to an application through its sign-in flow, I sign in to exactly one organization unit, which I belong to and the application can be used from, so that my sign-in is bounded to that unit.

**Acceptance criteria:**

- **AC1.1:** Given an unshared application owned by unit A and a user who lives in A, when the user signs in, then the sign-in completes and the `ouId` claim, when the application lists it, is A.
- **AC1.2:** Given an unshared application owned by A and a user who lives in A's sibling unit and is not shared into A, when the user signs in with the right password, then the sign-in is refused exactly as for an unknown username, before the password is checked.
- **AC1.3:** Given an unshared application owned by child unit B and a user of B's parent who is shared into B, when the user signs in, then the sign-in completes in B and the user's own unit is unchanged.
- **AC1.4:** Given an unshared application owned by A and two users with the same username, one in A and one owned by another unit and not shared into A, when that username signs in, then the user in A is signed in and the lookup is not ambiguous.
- **AC1.5:** Given a shared application whose flow decides no unit and a request that names none, when a user reaches the assertion step, then the sign-in is refused with `FET-1124` and no assertion or session handle is returned.
- **AC1.6:** Given a bounded sign-in whose decided unit the user is not in, when it reaches the assertion step, then it is refused with `FET-1122` and no assertion or session handle is returned.
- **AC1.7:** Given an application shared with unit X and an access evaluation that would grant a permission through a role assigned to the user in another unit only, when the user signs in to X with an Authorization step that runs in that sign-in after the unit is decided, then the permission is not granted and the `roles` claim, when the application lists it, does not list that role.
- **AC1.8:** Given a user who belongs to a group in X and a group in its own unit, when the user signs in to X, then the `groups` claim, when the application lists it, lists only the group X owns.

### R2. A client names the organization unit on the request

**Requirement:** As a relying party, I name the organization unit a sign-in lands in, on the authorization request or on the flow-native start, so that the user signs in to that unit without being asked.

**Acceptance criteria:**

- **AC2.1:** Given an application usable from X, when a user is sent to `GET /ou/X/oauth2/authorize` and signs in, then the sign-in is fixed to X and a Resolve OU node in the flow asks nothing.
- **AC2.2:** Given an application and a request that binds no resource server (no `resource`, permission scope or `authorization_details`) and is not `prompt=none` without a live session, when `GET /ou/{ouId}/oauth2/authorize` names a unit that does not exist and, separately, one the application is not usable from, then both redirect to the client with the same `unauthorized_client` error and description.
- **AC2.3:** Given a blank `{ouId}` on the unit authorize endpoint, when the request is made, then it is refused with `400 invalid_request` and no redirect.
- **AC2.4:** Given a flow-native application usable from X, when `POST /flow/execute` starts an `AUTHENTICATION` flow with `ouId` X, then the sign-in is fixed to X.
- **AC2.5:** Given a flow-native application, when `POST /flow/execute` names a unit that does not exist and, separately, one the application is not usable from, then both are refused with `400` and `FES-1028`.
- **AC2.6:** Given `ouId` on a `POST /flow/execute` request that carries an `executionId` or a `flowId`, or whose `flowType` is not `AUTHENTICATION`, when it is sent, then it is refused with `400` and `FES-1026`.
- **AC2.7:** Given an application usable from X, `prompt=none` at `GET /ou/X/oauth2/authorize` and a live session whose subject is not in X, when the request is made, then the client receives `login_required`.

### R3. The flow decides the organization unit with Resolve OU

**Requirement:** As a flow designer, I decide a shared application's unit in the flow, by asking the user before sign-in or offering the units the user belongs to after sign-in, without listing an application's units to anyone who has not signed in.

**Acceptance criteria:**

- **AC3.1:** Given a sign-in of a shared application that names no unit, and a Resolve OU node with `prompt`, `directChildrenOnly` and an `ouHandle` input before the credentials step, when the user types the handle of a direct child the application is usable from, then the sign-in is decided in that child and the user lookup is held to it.
- **AC3.2:** Given the same sign-in and node, when the user types a handle that names no direct child of the parent, then the node asks again with `FET-1029`.
- **AC3.3:** Given the same sign-in and node, when the user types the handle of a direct child the application is not usable from, then the node asks again with `FET-1123` before any credential is asked for.
- **AC3.4:** Given a sign-in of a shared application that names no unit, a Resolve OU node with `prompt` after the credentials step, and a user eligible for exactly one of the units the node keeps (at or below `parentOuId`, or its direct children with `directChildrenOnly`), when it runs, then that unit is decided without asking.
- **AC3.5:** Given the same sign-in and node, and a user eligible for several of the units it keeps, when it runs, then it asks for a selection whose options are the units' handle paths, or their handles with `directChildrenOnly`, and the parent is an option only without `directChildrenOnly`.
- **AC3.6:** Given the same sign-in and node, and a submitted value that matches no option, when it runs, then it asks again with `FET-1029`.
- **AC3.7:** Given the same sign-in and node, and a user eligible for none of the units it keeps, when it runs, then the sign-in ends with `FET-1122`.
- **AC3.8:** Given a Resolve OU node before sign-in, when it asks for a unit, then the step carries no list of units.

### R4. Flow definitions that would skip the unit decision are refused

**Requirement:** As a flow designer, I am stopped from saving a sign-in flow whose unit decision a reused session would skip or that leaves the unit's parent or a sign-up's roles unset.

**Acceptance criteria:**

- **AC4.1:** Given an `AUTHENTICATION` flow with a Resolve OU node reachable from a Session node, when it is created, updated or imported, then it is refused with `400` and `FLM-1044` naming both nodes; and when it is declared in a resource file, then the server does not start.
- **AC4.2:** Given an `AUTHENTICATION` flow with a Resolve OU node with `prompt` and no `parentOuId`, when it is saved, then it is refused with `FLM-1023`.
- **AC4.3:** Given a Resolve OU node with `parentOuId` and the `caller` strategy, or in a `REGISTRATION` flow, when it is saved, then it is refused with `FLM-1023`.
- **AC4.4:** Given a `REGISTRATION` flow with a Role node in `role_assignment` mode and no `roles`, when it is saved, then it is refused with `FLM-1023`.
- **AC4.5:** Given the Console flow builder, when a Resolve OU node is reachable from a Session node, then a warning names the node and Save stays enabled; and when a prompting Resolve OU node in a sign-in flow has no parent, or a sign-up Role node has no roles, then an error names the node and Save is disabled.

### R5. Single sign-on is reused per organization unit

**Requirement:** As an end user with a single sign-on session, I am signed in without credentials to another application only in a unit I belong to, and a shared application's sign-in that has decided no unit by Check SSO follows the unit I last signed in to.

**Acceptance criteria:**

- **AC5.1:** Given a session started in A and a joining sign-in fixed to B, where the subject is shared into B and the application is usable from B, when the sign-in reaches Check SSO, then the session is reused, the sign-in completes in B, and the participant is recorded under B.
- **AC5.2:** Given a session whose subject is not in B and a joining sign-in fixed to B, when it reaches Check SSO, then the user is asked for credentials.
- **AC5.3:** Given a session whose latest participant with a unit signed in under L, a user still in L, and a joining sign-in of a shared application usable from L that names no unit and decides none before Check SSO, when it reaches Check SSO, then the session is reused and runtime `ouId` is L.
- **AC5.4:** Given the same session and a joining application not usable from L, when the sign-in reaches Check SSO, then the user signs in again and the flow decides the unit.
- **AC5.5:** Given an application signed in to under A and then under B in the same session, when the participants are listed, then the application is two participants, one under each unit.
- **AC5.6:** Given a checkpoint saved by a sign-in in A, when a sign-in fixed to B reuses it, then runtime `ouId` stays B.

### R6. The unit token endpoint redeems a code issued for that unit

**Requirement:** As a relying party, I redeem at `/ou/{ouId}/oauth2/token` only an authorization code whose sign-in landed in that unit, so that a token issued there was signed in there.

**Acceptance criteria:**

- **AC6.1:** Given an application that lists `ouId` in its access token attributes and a code from `GET /ou/X/oauth2/authorize`, when the client redeems it at `POST /ou/X/oauth2/token`, then tokens are issued and `ouId` is X.
- **AC6.2:** Given a client whose application is usable from X and a code whose sign-in landed in a unit A other than X, or one whose application does not list `ouId`, when the client redeems it at `POST /ou/X/oauth2/token`, then it is refused with `400 invalid_grant`, `The authorization code was not issued for the requested organization unit`; and when the same code is then redeemed at `/oauth2/token`, then it is refused as already used.
- **AC6.3:** Given a valid code whose session, if it has one, is live, when it is redeemed at `/oauth2/token`, then tokens are issued whatever unit it recorded.
- **AC6.4:** Given a client whose application is usable from X and a request from it to `POST /ou/X/oauth2/token` with `refresh_token` or another grant than the three it serves, or a token exchange that passes the token endpoint's own checks and whose subject token is not a device secret, when it is sent, then it is refused with `400 invalid_request`, `The grant type is not supported on the organization unit scoped token endpoint`.

### R7. A signed-in user switches organization unit with a device secret

**Requirement:** As an end user signed in to a client that holds my device secret, I switch to another unit I belong to without a redirect, and receive tokens for that unit.

**Acceptance criteria:**

- **AC7.1:** Given a device secret carrying a live session of the client's login flow, whose subject is shared into X, and a client whose application is usable from X and lists `ouId` and `roles`, when the client exchanges the device secret at `POST /ou/X/oauth2/token`, then tokens are issued with `ouId` X and the roles assigned to the user in X, and the participant is recorded under X.
- **AC7.2:** Given a client whose application is usable from X and a device secret whose subject is not in X, when it is exchanged at `POST /ou/X/oauth2/token`, then the request is refused with `400 interaction_required`.
- **AC7.3:** Given a client whose application is not usable from X, or a unit X that does not exist, when it exchanges a device secret at `POST /ou/X/oauth2/token`, then both are refused with the same `400 unauthorized_client`.
- **AC7.4:** Given a switch into X whose participant is still the session's latest with a unit, and a user still in X, when a later sign-in of a shared application usable from X names no unit, decides none before Check SSO and reuses the session, then it follows X.
- **AC7.5:** Given a refresh token issued by a switch into X to an application whose access token attributes list `ouId` and `roles`, when it is refreshed at `/oauth2/token` while its session is live, then the new tokens keep X and its roles.

### R8. A refresh is re-checked against the unit it was issued in

**Requirement:** As a relying party whose application lists `ouId` in its access token attributes, I receive no new tokens for a unit the user can no longer sign in to.

**Acceptance criteria:**

- **AC8.1:** Given a refresh token issued in X to an application that lists `ouId` in its access token attributes and does not map `sub`, when the user's share into X is removed and the client refreshes at `/oauth2/token`, then it is refused with `400 invalid_grant`.
- **AC8.2:** Given a refresh token issued in X to an application that lists `ouId` in its access token attributes, when it is refreshed while the user is still in X and its session, if it has one, is live, then the new refresh token records X and the scopes are re-evaluated against the role assignments made in X, never widened.

### R9. A user created during a sign-in lands in the sign-in's unit

**Requirement:** As a unit administrator, I find a user that a federated sign-in into my unit created in my unit.

**Acceptance criteria:**

- **AC9.1:** Given a sign-in fixed to X with a federated step and JIT provisioning, when a new federated identity signs in, then the user is created in X and the sign-in completes there.
- **AC9.2:** Given a sign-in fixed to X, a federated identity linked only to users neither owned by X nor shared into it, and none of the identity's values for the user type's unique attributes held by another user, when it signs in with JIT provisioning, then a new user holding the same link is created in X.
- **AC9.3:** Given a Provisioning node with `provisioningOU: userType` whose user type belongs to a unit other than the unit X the sign-in is fixed to, when a JIT user is created, then the sign-in is refused at its assertion with `FET-1122`.

### R10. Administrators build B2B sign-up and sign-in from templates

**Requirement:** As an administrator of an application whose customers are units beneath one parent, I create from templates a sign-up that creates the customer's organization with its first user, and a sign-in that lands in the user's organization, including through the organization's own identity provider.

**Acceptance criteria:**

- **AC10.1:** Given a flow created from Organization Sign-up with its roles set, when a registrant completes it, then a unit is created directly beneath the user type's unit, the user is created in it, and the named roles are assigned to the user in it.
- **AC10.2:** Given a flow created from Organization Sign-up with Shared Account, when a registrant completes it, then the user stays in the user type's unit, is shared into exactly the new unit, and holds the named roles there and not in the parent.
- **AC10.3:** Given either sign-up flow and an organization handle already taken beneath the parent, when the registrant submits it, then the organization step asks again and no user is created.
- **AC10.4:** Given either sign-up flow and a named role the new unit cannot assign, when the registrant completes it, then the flow fails with `FET-1134`.
- **AC10.5:** Given a flow created from Basic + Enterprise SSO for an application shared with the organizations beneath the parent, and an organization whose `enterpriseIdp` value names an OpenID Connect connection, when a user chooses Sign in with SSO and types its handle, then the user is redirected to that connection, a first-time user is created in the organization, and the assertion names it when the application lists `ouId`.
- **AC10.6:** Given the same flow and application, and a password user in exactly one organization beneath the parent, when the user signs in with a password, then the sign-in lands there without asking; and given a user in two, then the user picks one by handle and lands there.
- **AC10.7:** Given the Console's create wizard and Basic + Enterprise SSO in a unit, when the flow is created, then it is saved with that unit as `parentOuId` on both Resolve OU nodes; and given either sign-up template, then it opens unsaved in the builder.

## Known limitations

| Limitation | Effect |
|---|---|
| `ouId` in tokens is opt-in per application | A token whose application does not list `ouId` names no unit: it cannot be redeemed at a unit endpoint as a code, its refresh token records no unit and is not re-checked or scoped to one, and an unshare does not revoke it (#6302, "Making `ouId` a mandatory access token claim") |
| A username used in two units, without a decided unit | A shared application's sign-in that decides its unit only after sign-in finds both users and refuses the credentials; naming the unit or picking it first avoids it (#5330) |
| A refused sign-in's session | A session saved earlier in the same execution stays until it expires, and is reused only where its subject is eligible |
| Organization sign-up creates the unit first | A failure after the unit is created, such as a role it cannot assign, leaves the unit, and on that path the user |
| Registration places accounts by its own steps | Placing every account created through an application in that application's unit is designed in #6302 and not built |
| Direct authentication APIs and grants that run no flow are not bound to a unit | Binding them, including the assertion's unit at token exchange, is designed in #6302 and not built |

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-02 | Initial specification, as built in #6303, #6358, #6647, #7087 and #6956, merged to main through #6453. |
| 0.2 | 2026-12-07 | Adjusted to #7149: access and refresh tokens from a code redeemed at a unit endpoint and from a device secret switch expire no later than the session's absolute deadline, and a code or switch whose session has ended is refused with `invalid_grant`. |
| 0.3 | 2026-12-10 | Adjusted to #7221: a participant write locks the session row first, so a Save that finds the session ended continues without it and a Load that finds it ended fails. |
