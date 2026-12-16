# Personal Assistant Agents Specification

- **Status:** Draft
- **Version:** 0.10
- **Related documents:** [#4468](https://github.com/thunder-id/thunderid/issues/4468) ([use cases](https://github.com/thunder-id/thunderid/issues/4468#issuecomment-5927025887)), [#4469](https://github.com/thunder-id/thunderid/discussions/4469) ([requirements](https://github.com/thunder-id/thunderid/discussions/4469#discussioncomment-18829357)), [#5368 account locking and disablement](https://github.com/thunder-id/thunderid/discussions/5368) ([account lock and suspension specification](https://github.com/thunder-id/thunderid/pull/5442)), [#5712 agent lifespan](https://github.com/thunder-id/thunderid/discussions/5712), [#5778 fixed flow values](https://github.com/thunder-id/thunderid/issues/5778), [Agent onboarding flow specification](../agent-onbaording-flow/spec.md), [RFC 8693 §4.1 `act` claim](https://datatracker.ietf.org/doc/html/rfc8693#section-4.1), [RFC 7523 private key JWT](https://datatracker.ietf.org/doc/html/rfc7523), [OpenID Connect CIBA Core 1.0](https://openid.net/specs/openid-client-initiated-backchannel-authentication-core-1_0.html), [Device Authorization Grant specification](../device-authorization-grant/spec.md), [RFC 8628 device authorization grant](https://datatracker.ietf.org/doc/html/rfc8628)

## Summary

ThunderID models agents as organization-owned. An administrator registers them, and they act on their own authority with client credentials or on behalf of a user through the authorization code flow. A personal assistant agent is different. A customer of the organization brings it, from a vendor the organization has no relationship with. It belongs to that one customer and may only ever act for them. An agent's owner is recorded today, but nothing enforces it. The owner can be changed on update. Any user can sign in through an agent's authorization code flow. The agent can always fall back to client credentials. There is no surface where a user can manage the agents they own.

This feature makes the personal assistant agent a first-class kind of agent. A signed-in user registers their own agent through a configurable registration flow and becomes its permanent owner. Every token the agent receives names the owner as the subject and the agent as the actor, and is refused for any other subject. The owner consents for each authorization, choosing a subset of what they may delegate. The owner manages their agents through self-service APIs: suspend and unsuspend, set the agent's grant types, and delete. The organization decides through which registration flows personal agents are registered, can register a personal agent for a user, can see every personal agent, and can suspend any of them. Neither the owner nor an administrator can otherwise cross to the other's side.

The governing decision is that **an agent's authority derives from its owner and is re-evaluated at every issuance**. A token is obtained through an authorization in which the owner signs in and consents: the authorization code flow, or CIBA or the device authorization grant for an agent that cannot reach them through a browser. An agent with the refresh token grant may then refresh that token. Personal agents cannot use client credentials. A personal agent gets its tokens through the same grants as any other agent acting on behalf of a user. The personal-agent rules are checks added where each concern already lives: the owner is enforced at sign-in, so a token can only carry the owner as its subject, and no token is issued while the owner is inactive.

This specification only covers the initial phase. A later version will let an agent obtain tokens from the owner's saved consent without the owner signing in each time, give owners consent management, including editing consent such as the token lifetime at the consent screen, and add further organization controls, such as requiring a credential rotation when a suspension is lifted. How issued credentials reach the agent is also outside this specification's scope. The organization documents this itself. ThunderID will only ship a reference guide and a sample agent skill for it with this iteration.

## Architecture

The feature adds no new layer. Its new parts, fixed flow values and the self-service routes, sit in the existing layers and follow their rules: each domain keeps its `handler → service → store` shape, flows run in the flow engine with behavior in executors, and executors reach other domains only through provider interfaces. The personal agent rules are placed in the components that already own each concern.

```mermaid
flowchart TB
    subgraph Clients
        Portal["Organization portal"]
        Agent["Personal agent"]
        Gate["Gate"]
        Console["Console"]
    end

    subgraph API["HTTP layer, behind the security middleware"]
        FlowAPI["Flow execution API"]
        OAuthAPI["OAuth endpoints"]
        SelfAPI["Self-service agent API"]
        AgentAPI["Agent management API"]
    end

    subgraph FlowLayer["Flow engine"]
        Engine["Flow execution service and engine"]
        Executors["Executors"]
    end

    subgraph ProviderLayer["Provider interfaces"]
        AMP["AgentMgtProvider"]
        AuthnMgr["Authn provider manager"]
        AuthzConsent["Authorization and consent providers"]
        Actor["Actor provider"]
        GovP["Identity governance provider"]
    end

    subgraph Domain["Domain services"]
        OAuthSvc["Authorize, CIBA, device authorization, and token services"]
        AgentSvc["Agent service"]
        UserSvc["User service"]
        Entity["Entity and inbound client services"]
        Revocation["Revocation service"]
    end

    Portal --> FlowAPI
    Portal --> SelfAPI
    Agent --> FlowAPI
    Agent --> OAuthAPI
    Gate --> FlowAPI
    Console --> AgentAPI

    FlowAPI --> Engine
    OAuthAPI --> OAuthSvc
    SelfAPI --> AgentSvc
    AgentAPI --> AgentSvc

    OAuthSvc --> Engine
    OAuthSvc --> Actor
    Engine --> Actor
    Engine --> Executors
    Executors --> AMP
    Executors --> AuthnMgr
    Executors --> AuthzConsent
    AMP --> AgentSvc

    AgentSvc --> Entity
    AgentSvc --> Revocation
    UserSvc --> AgentSvc
    AgentSvc -.-> GovP
    OAuthSvc -.-> GovP

    classDef new fill:#e8f5e9,stroke:#2e7d32,color:#1b5e20,stroke-width:2px
    classDef changed fill:#fff8e1,stroke:#f9a825,color:#5f4300,stroke-width:2px
    classDef planned fill:#eceff1,stroke:#546e7a,color:#263238,stroke-dasharray:5 5
    class SelfAPI new
    class AgentAPI,Engine,Executors,AuthnMgr,AgentSvc,GovP changed
```

Green is new and yellow is changed. Unmarked components are used as they are.

| Component | Role in this feature | Change |
|---|---|---|
| Organization portal | The organization's own customer surface, registered in ThunderID as an application. Starts that application's personal agent registration flow for a signed-in user and calls the self-service agent API. ThunderID does not ship it. | Not part of ThunderID |
| Gate | Renders the owner's sign-in and consent during an agent's authorization. | None |
| Console | Administrator oversight: the personal agent inventory and suspension. It has no registration surface. | Changed/new screens (see UI) |
| Flow execution API, flow engine | Run the application's registration flow and the personal agent login flow. The engine attaches the subject constraints, now including the owner, to authentication flows. A flow's nodes can carry input values fixed by its author (#5778). | Owner in the subject constraints, fixed node inputs |
| Executors | `AgentTypeResolver` resolves agent types in `REGISTRATION` flows. `ProvisioningExecutor` reads the agent's kind and details as generic inputs, sets the owner on the agent it creates, and in a `REGISTRATION` flow creates only personal agents. `ConsentExecutor` prompts every time when the client asks for it. | Three changed |
| `AgentMgtProvider` | The executors' only way into the agent domain. It passes the agent and the request context to the agent service as the executor built them. | None |
| Authn provider manager | Enforces the subject constraints below the flow graph, so only the owner can sign in for a personal agent. | Owner constraint |
| Authorization and consent providers | Evaluate the owner's permissions and record partial consent. | None |
| Actor provider | Builds the client and `providers.Application` from the agent for the OAuth services and the engine, and attaches each client's runtime rules, resolved by the domain that owns its entity category. | Client rules |
| Authorize, CIBA, device authorization, and token services | Run the existing grants and the agent's login flow, where the owner is enforced at sign-in. | None |
| Self-service agent API (`/users/me/agents`) | Owner-scoped operations, handled in the agent domain. Refuses delegated tokens. | New |
| Agent management API (`/agents`) | Inventory and the administrator restrictions. | Changed |
| Agent service | Owns the personal agent: kind, permanent owner, credentials, the owner's suspension, and revocation. Applies the personal setup on every creation path, checks that a personal agent's owner is a user, and resolves its client rules. | Changed |
| User service | Deleting a user reaches the agent service through the resource dependency registry. The user's personal agents are deleted with the user instead of blocking the deletion. | Unchanged. The agent service's dependency behavior changes. |
| Entity and inbound client services | Store the agent, its system attributes, and its OAuth client. | None |
| Role and group services | Hold role assignments and group memberships. | Refuse a personal agent as an assignee or member |
| Revocation service | Revokes an agent's tokens by its client ID, or one token family. | None. Existing revocation reasons are reused |
| Identity governance (#5368) | Holds and enforces agent and owner state: the organization's suspension, the owner's suspension of their agent, the suspension that follows the owner's account, and locks. | A separate owner suspension, a cascaded suspension of a suspended user's personal agents, and who placed a suspension in the status it reports |

Within that structure:

- **Registration** reaches the agent domain only through the flow execution API, the executors, and `AgentMgtProvider`. Who owns the agent comes from the flow engine's state and the request's token, not from the flow's inputs, so organizations can compose the registration flow however they need. It is started from the organization's portal by the user (owner) or by the agent itself.
- **Sign-in and token issuance** keep the existing OAuth path. The only-the-owner rule lives in the authn provider manager, through subject constraints that the engine builds from the agent's client rules. The token builder still writes the `act` claim.
- **Entity state** belongs to identity governance (#5368), reached through its provider interface. That covers the agent's own state and whether the owner is active.
- **Management** is two sets of routes in the agent domain, one per caller, over the same agent service. The agent service revokes tokens through the revocation service.

The existing seams carry most of the work. The `act` claim is already written for the authorization code, CIBA, device code and refresh token grants. Consent already supports partial approval. Client authentication already supports `private_key_jwt`. Revocation by client ID (`app.key`) is already enforced at validation. This feature adds the ownership rules and the surfaces on top.

## Detailed design

### Identifying a personal agent

A personal agent is an agent entity (`CATEGORY = 'agent'`) whose system attributes hold `kind: personal-assistant`. The kind is a system attribute, not a schema attribute or an entity type. It is separate from the entity's `CATEGORY` column, which is `agent` for every agent. Only one agent entity type exists today (`default`), so a type cannot carry this distinction, and a schema attribute could be edited by whoever manages the schema. Only known kinds are accepted: an agent without a kind is an ordinary agent, and any other value than `personal-assistant` is refused.

The kind is set to `personal-assistant` when the agent is created as a personal agent: through a registration flow, or by an administrator registering one for a user (see Administrator boundaries). The service never changes or clears it on update. Its update path already rebuilds system attributes from the request. Like `credentialUpdatedAt`, the kind and the other personal-agent keys below are carried forward on every write and cannot be supplied by a caller on update.

### Permanent ownership

The owner of a personal agent is the registering user, unless an administrator registers it for another user (see below). Flows are meant to be customized freely by organization administrators, so no flow structure, executor choice, or node property is relied on to set or protect the owner.

The registering user is one of two people, in this order:

1. The user signed in by a login step inside the flow, if the flow has one. The flow engine already records such a sign-in as the flow's authenticated user (`EngineContext.AuthUser`).
2. Otherwise, the caller of the request: the subject of the validated bearer token on the flow request (`security.GetSubject`), provided the token is not a delegated token (see Delegated token restriction) and was issued to the application running the flow.

When a flow creates an agent, `ProvisioningExecutor` reads the kind as an input, resolves the owner, and sets both on the agent it passes to `AgentMgtProvider.CreateAgent`. In a `REGISTRATION` flow it refuses any agent that is not a personal agent, so self-registration never creates an agent that acts on its own authority. The agent service applies the personal setup to every personal agent, whichever path creates it (see Credentials).

These rules apply when the flow creates the agent:

- **The owner is the registering user.** In a `REGISTRATION` flow, the owner is always the registering user. An owner that an `OwnerResolver` in the flow selects is ignored. If there is no registering user, or that user is not of category `user`, creation is refused.
- **Another owner needs an administration flow.** An administrator registers a personal agent for another user through an `ADMINISTRATION` flow, where an `OwnerResolver` selects the owner. Administration flows already require a caller with system permissions (see Flow type and caller rules).

The flow engine runs a `REGISTRATION` flow as a runtime caller, so the agent service's administrative authorization check does not apply to the creation. `AgentMgtProvider` passes that context through unchanged.

The owner of a personal agent never changes after creation. Other agents keep today's behavior, where an administrator can change the owner on update.

- An administrator can update a personal agent with `PUT /agents/{id}`, but an update that names a different owner is refused with 400 (`AGT-1064`). Leaving `owner` out, or sending the current owner, keeps it.
- No self-service or administrative operation can clear or reassign the owner. This holds while the owner is suspended. When the owner is deleted, their personal agents are deleted with them (see Owner suspension and deletion), so no agent is left without its owner.
- For a personal agent, the owner must be a user. `validateOwnerExists` accepts any entity today, and keeps doing so for other agents.

### Delegated token restriction

A token issued to a client acting for a user carries the user as `sub` and the client as `act.sub`. Every token a personal agent receives is such a token. ThunderID's own APIs accept any token it issued unless `server.security.rest.audience` is set, and the self-service paths need no permission. Such a token rightly represents the user to the resources the user delegated it for. Without a rule, though, it would also be accepted for the owner's agent management on `/flow/execute` and on `/users/me/agents`. A personal agent could then register further agents for its owner, widen its own grant types, lift its own suspension, or delete the owner's other agents.

A delegated token, one carrying an `act` claim, is therefore not accepted for managing personal agents:

- **Registration.** `ProvisioningExecutor` takes the caller as the registering user only when the caller's token has no `act` claim. A delegated token supplies no caller, so the creation is refused unless a user signs in during the flow.
- **Self-service.** Every `/users/me/agents` route refuses a delegated token with 403 before any agent is loaded.

The security context already holds the verified token's claims. A new helper, `security.IsDelegated(ctx)`, reports whether the token carries an `act` claim, and `ProvisioningExecutor` and the self-service handlers call it. It reads only the verified claims, so a request cannot supply or hide the answer.

### Registration flow

#### Flow type and caller rules

Personal agents are registered through the existing `REGISTRATION` flow type, not a new one:

- `REGISTRATION` is what an application already binds for self-registration, so personal agent registration needs no new application setting, column, or flow type. A registration flow can offer it as a branch next to user sign-up.
- `ADMINISTRATION` requires a caller holding a system permission at every step. An end user must never hold one.

A user or an agent starts the application's registration flow through the flow execution API with the application's `applicationId` and `flowType: REGISTRATION`, and the flow needs no administrative permission. It runs while the application has registration enabled (`isRegistrationFlowEnabled`), as user sign-up does.

In a `REGISTRATION` flow, `ProvisioningExecutor` creates only personal agents. An agent of any other kind, or with no kind, is refused, so self-registration never creates an agent that acts on its own authority. `AgentTypeResolver` gains `REGISTRATION` as a supported flow type and resolves the agent type the way administration flows do, from the node's allowed agent types. `ProvisioningExecutor` in agent mode and `OwnerResolver` already support it.

Flow validation places no ownership or composition rules on the personal agent branch. Organization administrators can arrange, add, and remove nodes as they need. The rules that matter are enforced at creation (see Permanent ownership), so a flow that is composed differently, or saved before this feature, cannot bypass them. The existing `REGISTRATION` rules still apply: the flow needs `ProvisioningExecutor`, and every route from the start to a provisioning step must pass a `UserTypeResolver` or an `AgentTypeResolver`. A resolver that its condition skips does not count. A registration flow can therefore offer personal agent registration on its own, without user sign-up. A login step reached through a `CALL` node must be the application's own login flow, as for any flow an application binds.

The agent's credential type follows from what the flow collects (see Credentials). `private_key_jwt` is the recommended choice: the agent generates its own key pair and registers only the public key, so no secret is created or passes through the flow. With a client secret, the generated secret is returned in the flow response to whoever is driving the flow (see Credentials). ThunderID ships no registration flow for personal agents. The flow builder offers a user and personal assistant registration template: it starts with a choice between creating an account and registering a personal assistant, signs the owner in through a login flow, and asks for an optional public key or JWKS URI, falling back to a client secret.

#### Bringing the user into context

The registering user becomes the owner (see Permanent ownership), so a user must be known by the time the flow creates the agent. There are two ways:

1. **The caller's token.** If the user already has a valid user token issued to the application running the flow, they can attach it to the flow execution request. This can also be achieved by the portal, which can make sure each flow request carries that user's access token. The security middleware already validates it and puts its subject on the request context, and that caller becomes the owner. A delegated token never supplies a caller (see Delegated token restriction), so an agent's own token cannot register another agent.
2. **A login step in the flow.** Admin can configure the registration flow for personal agents in such a way that it embeds authentication through a `CALL` node to an authentication flow, or uses authentication executors directly. A `CALL` node already keeps `AuthUser` across the call.

**Who becomes the owner.** A registration runs over several requests, and each carries its own token. The flow does not record who started it. If a user signed in during the flow, that user is the owner, whoever drives the remaining steps. A user can sign in mid-flow and leave the agent to complete it, and the agent is still theirs. Only when no one signed in during the flow is the owner the caller of the request that runs the creation step.

**Agent-started registration.** An agent has no user token, so a registration flow that agents can start must include a login step. Configuring the flow that way is the responsibility of the organization's administrators. ThunderID does not check the flow's structure, but a flow without one fails at creation, because there is no registering user (see Permanent ownership).

The provisioning executor authenticates a newly created user after creation and overwrites `AuthUser` with it. It skips that step for every agent, so the agent never becomes the flow's subject and the user who registered it stays signed in.

#### Collected information

The flow collects information the same way as the administration onboarding flow:

- The agent name is an attribute of the agent type's schema.
- Software, version, device, and any other details are schema attributes of the resolved agent type, so each organization decides what it collects.

Any party driving the flow can submit these values, including the agent itself.

#### Values fixed by the flow author

Some values belong to the organization, not to the entity running the flow. Examples are the agent's kind, and the login flow (OBO) the agent's authorizations will run. An organization can also fix values such as the agent type, the OU, or redirect URIs, depending on how it runs registration.

The registration flow carries them as fixed values, the generic capability tracked in #5778. The flow author marks an input of an executor node as constant and gives it a `defaultValue`:

- When the node runs, the executor reads the fixed value in place of a collected or supplied one, so the provisioning executor reads it as it reads any other input.
- A prompt does not ask for an input the flow already provides, so the person or agent running the flow is never asked for them.
- Flow authors view and update them on the node, and they stay with the flow when it is saved, copied, exported, or imported. A constant input without a value is refused when the flow is saved.
- If a fixed value is missing or not valid where it is used, for example a login flow that is not an `AUTHENTICATION` flow, the flow fails with a clear error instead of silently using a different value.

Existing flows keep working unchanged. A registration flow that defines no login flow value gives the agent the shipped personal agent login flow, `default-personal-agent-auth-flow`. This is not the missing-value error above, which applies when the flow uses a fixed value it does not define. A registration flow provides the kind as a fixed value or as an input.

#### Credentials

The agent service applies a personal agent's setup on every path that creates one: a registration flow, the agent management API, import, and declarative files. It picks the credential from what the caller supplied, which in a flow is an input or a fixed value:

| The flow supplies | Inbound configuration | Returned on success |
|---|---|---|
| A `publicKey` (JWKS) or a `jwksUri` (recommended) | `token_endpoint_auth_method = private_key_jwt`, certificate of type `JWKS` or `JWKS_URI`, no secret | `agentId`, `clientId` |
| Neither | `client_secret_basic` | `agentId`, `clientId`, `clientSecret` |

When both are supplied, the JWKS URI is used. A JWKS URI must be SSRF-safe, as for client ID metadata documents. Each time client authentication fetches it, the fetch refuses a host that resolves to a private address, checked on the address it connects to, so a host that resolves to one after registration is refused too. A public key must be a JWKS document with a key. `ProvisioningExecutor` puts the redirect URIs and the key a flow collected on the agent it creates, and the agent service validates them.

The agent service gives every agent its grants when it is created. Other agents get one of two setups, chosen by the `delegated` input. An agent that is not delegated gets `client_credentials`. A delegated agent gets `client_credentials`, `authorization_code`, and `refresh_token`. Neither fits a personal agent: both grant `client_credentials`, so the agent could act on its own authority, and the delegated setup also grants refresh tokens from the start. A personal agent, selected by its kind, gets the personal setup instead, on creation and when its owner changes its grant types. The `delegated` input has no effect on a personal agent.

In this setup the agent gets the `authorization_code` grant by default, with response type `code` and PKCE required. The redirect URIs that grant needs are required, collected by the flow as an input or a fixed value. A personal agent may hold only `authorization_code`, CIBA, the device code grant, and `refresh_token`, and the owner can add CIBA and `refresh_token` later (see Owner self-service). The device code grant also needs a Device Grant flow whose `CALL` node targets the agent's login flow, as for any agent. Only an administrator assigns it, through `POST /agents` or `PUT /agents/{id}`. A registration flow does not set it, so an agent registered through one cannot use the device code grant until an administrator assigns the flow. The agent's login flow is the one the caller supplied, such as the registration flow's fixed value, or the shipped `default-personal-agent-auth-flow` when none is given. The agent's login consent is set to prompt on every authorization unless the caller says otherwise (see Consent screen). `client_credentials`, token exchange, and jwt-bearer are never set for a personal agent. The agent service rejects them at creation and on update.

#### Failure and abandonment

Creation is the flow's last side effect. The agent service already deletes the entity if creating the inbound client fails. The post-creation authentication is skipped for agents, so the user who registered the agent stays the flow's user. Abandoning the flow before provisioning creates nothing, and the stored flow context expires.

### Token issuance

#### Same path as other agents

A personal agent obtains tokens through the same grants as any agent acting on behalf of a user: authorization code, CIBA, device code, and refresh token. There is no separate issuance path. Each personal-agent rule is a check placed where that concern is already handled:

| Rule | Where it is enforced |
|---|---|
| Only the owner can be the subject | During sign-in, through the subject constraints below the flow graph (see The owner is the only subject). |
| No `client_credentials`, token exchange, or jwt-bearer | The existing per-client grant check (`IsAllowedGrantType`) at the token endpoint. A personal agent's configuration never holds these grants, and the agent service refuses them at creation and on update. |
| The owner is active | See The owner is active. |
| The agent itself is not suspended | Identity governance (#5368), at client authentication and authorization |

A sign-in by anyone other than the owner is refused, and the login flow asks for a sign-in again, so no code is issued for them. A refusal because the owner or the agent is not active comes from identity governance (#5368), with the reason it discloses.

#### The owner is active

A token for a personal agent is issued only while its owner is active. Identity governance (#5368) blocks token issuance for any user who is suspended as the subject, and the owner is the `sub` of every personal-agent token, so no token is issued for a suspended owner through any grant, including refresh. A suspended owner's personal agents are also suspended with them (see Owner suspension and deletion). A deleted owner's personal agents are deleted with them. A lock on the owner does not stop tokens, as identity governance applies locks only to new sign-ins.

#### The owner is the only subject

A user other than the owner must be refused after authentication and before an authorization code is issued, so no token is issued for anyone but the owner. The check does not depend on the flow, so a flow author cannot remove it:

- `SubjectTypeConstraints` gains `RequiredSubjectID`. The flow engine already attaches constraints from the application for authentication flows (`flowexec/engine.go`). For a personal agent it also sets the owner's entity ID. `checkSubjectAllowed` refuses any resolved subject whose ID differs, through a new `PermitsSubjectID` check, and returns `ErrorSubjectNotAllowed`. The login flow then asks for a sign-in again.
- A login flow with an Identify User or Resolve User step finds only the owner. Anyone else's identifier is answered as one that matches nobody, so a flow that sends no match to registration offers registration to them as well. The shipped login flow has no such step.
- When a login flow reuses an SSO session, the session's subject must be the owner too. A session of anyone else is not reused, so the flow asks for a fresh sign-in, which the check above applies to.
- The runtime reads the owner as a client rule, `RequiredSubjectID`, on the OAuth client the actor provider returns. The actor provider gets it from the domain that owns the client's entity category, the agent service for agents, so callers apply it without knowing about personal agents, and agent details stay off the shared models.
- No grant resolves another subject afterwards. The authorization code, CIBA, and device code grants pass the sign-in check above, the refresh token grant keeps the subject recorded at issuance, and every other grant is refused for a personal agent.

#### Tokens carry the owner and the agent

Every token issued to a personal agent has `sub` = owner and `act.sub` = agent. This already holds for agents on the authorization code, CIBA, device code, and refresh token grants. The refresh token grant replays the actor recorded at issuance. No grant returns a token for the owner without the actor claim, or a token for the agent alone. `client_credentials` is never in a personal agent's configuration, and the agent service refuses it at creation and on update.

#### Owner signs in and consents

Each authorization requires the owner to authenticate and consent:

- **Authorization code.** The agent authenticates with its own credential at the token endpoint. `private_key_jwt` is already verified against the registered JWKS or JWKS URI.
- **CIBA.** The agent sends a hint naming its owner, as any client does, and the existing CIBA delivery reaches the owner. A hint naming anyone else is stopped by the sign-in check, because only the owner can sign in for the agent.
- **Device authorization.** The agent starts a request at `/oauth2/device-authorize` and shows the owner the user code. The owner enters it on the verification page, where the agent's Device Grant flow calls its login flow, so the same sign-in check applies and only the owner can complete it. The agent then polls the token endpoint, authenticating with its own credential.

#### The login flow for personal agents

The sign-in and consent steps follow the login flow on the agent's inbound profile, as for any other client. In the device authorization grant, the agent's Device Grant flow calls that login flow. That login flow is set when the agent is registered, from the registration flow's fixed value, or as the shipped `default-personal-agent-auth-flow` when the registration flow fixes none. Agents registered through the same registration flow therefore share a login flow, and an organization can configure different registration flows with different login flows.

Which login flow an agent gets at registration is decided by how the flow author builds the registration flow. After registration, neither the owner nor the agent can change it. The self-service API accepts no flow setting, though an agent read shows it. The same holds for the Device Grant flow, which only an administrator assigns. An administrator can change it on the agent through `PUT /agents/{id}`, and administrators with flow permissions can change the registration flow's fixed value or the shipped login flow. A change to the fixed value applies to agents registered afterwards.

ThunderID does not specifically validate which executors a personal agent's login flow contains. Building it is the flow author's responsibility: a personal agent's login flow should include `AuthorizationExecutor` followed by `ConsentExecutor`, and the product documentation states this requirement. ThunderID ships `default-personal-agent-auth-flow`, the default authentication flow with those two nodes added, for registration flows that fix no login flow. A flow without `AuthorizationExecutor` grants no permission scopes, because the callback clears them when the assertion carries no authorized permissions. A flow without `ConsentExecutor` issues tokens for every requested permission the owner holds, without asking the owner, so the consent step depends on the flow author including it.

### Permissions offered and consent

The permissions offered at consent are the owner's current effective permissions intersected with those requested. ThunderID already computes this at authorization, drops anything outside it without failing the request, and returns what was granted in the token response's `scope`.

#### Consent screen

`ConsentExecutor` already prompts per permission and records partial approval. For a personal agent:

- **It always prompts.** A new client setting, `loginConsent.alwaysPrompt`, forces the consent prompt on every authorization, as CIBA already does through `RuntimeKeyForceConsentReprompt`. It is generic to applications and agents, and a personal agent created without a value gets `true`. Consent is then never satisfied silently from an earlier record.
- **The flow author names the agent.** ThunderID adds nothing to the consent screen for personal agents. A flow author who wants the owner to see which agent they are approving shows the agent's name and recorded details on the consent step with dynamic values, such as `{{meta(application.name)}}`.

The owner may approve any subset of what is offered. Anything not selected is not granted. If the owner approves nothing, the authorization ends with `access_denied`.


### Agent lifecycle

#### Suspension by the owner and by the organization

An agent can be suspended by its owner, by the organization, and with its owner's account (see Owner suspension and deletion). All three are suspensions held by identity governance (#5368), which refuses the agent at every plane while any is in force: client authentication, authorization, token issuance, and refresh. They are stored apart, the organization's in the entity's runtime state and lifecycle column as today, and the owner's and the cascaded one each in a separate member of the same runtime record, so placing or lifting one never touches the others.

- Only the owner suspends their agent and lifts that suspension, through the self-service API. The agent service checks that the caller owns the agent, revokes the agent's tokens, and then asks identity governance to place the owner's suspension.
- Only an administrator suspends an agent for the organization and lifts it, through identity governance's agent suspend and unsuspend administration flows, as for every agent.
- They are independent: lifting one leaves the others in force, and the agent stays suspended until all are lifted. The owner cannot lift the organization's suspension.

Credentials and settings are untouched while a suspension is in force, and lifting it needs no re-registration. The agent's status shows whether it is suspended, which parties hold it suspended (`appliedBy`: any of `organization`, `owner`, and `cascade`), and since when.

#### Revocation

The revocation service already supports revoking tokens by criteria. This feature adds the triggers: on each event below, the agent service revokes the agent's outstanding tokens through that service, using the `app.key` criterion (the agent's client ID). An organization suspension revokes the agent's tokens on the identity governance side, as part of suspending it. Suspending the owner needs no revocation per agent: the owner's suspension already revokes every token whose subject is the owner, which includes every token of their personal agents.

| Event | Revocation reason |
|---|---|
| Owner suspends the agent | `identity_suspended`, the reason identity governance already uses for a suspension |
| Owner is deleted | `user_deleted`, the reason the user deletion already uses, on each owned personal agent before it is deleted |

Revocation must be keyed by the agent's client ID. A personal agent's tokens carry the owner as `sub`, so revoking by the agent as subject would not reach them, and revoking by the owner as subject would also end the owner's own tokens and their other agents' tokens. A suspension uses `revoke_before_action`, bounded at the time of the action plus the JWT leeway, as identity governance's suspension does, so a token issued after a lifted suspension is unaffected once the leeway has passed.

#### Permissions change with the owner

Each authorization runs `AuthorizationExecutor` against the owner's current permissions, and each refresh re-evaluates them. A permission the owner has lost is absent from the next token.

#### Owner suspension and deletion

A personal agent follows its owner's account. ThunderID users are active, locked, or suspended. A lock does not affect the agents, since it only restricts the owner's new sign-ins.

**Suspension.** When an administrator suspends the owner, identity governance also suspends each of the owner's personal agents, with a cascaded suspension of their own, apart from the owner's and the organization's suspension of the agent. The agents are found through the resource dependency registry, which the agent service answers for a user with their personal agents, declarative ones included. Identity governance places the agents' suspensions before the owner's, and lifts them before the owner's when the owner is unsuspended, so a failed step leaves the owner's account as it was and the administrator retries. Unsuspending the owner lifts only the cascaded suspension: a suspension the owner or the organization placed on an agent stays. The owner's suspension already revokes every token whose subject is the owner, so the agents' tokens need no separate revocation. A personal agent cannot be created for a user whose account is suspended, on any creation path.

**Deletion.** Today, deleting a user who owns agents is blocked by the `restrict` dependency. A personal agent instead reports a non-blocking `cascade` dependency, and the agent service takes part in the user's deletion through the registry, on every deletion path: it revokes each of the owner's personal agents' tokens by client ID, then deletes the agents. A failure stops the user's deletion. Organization-provisioned agents keep the existing behavior, and so do declarative personal agents, which cannot be deleted at runtime and keep blocking the owner's deletion until their file is changed. Where ThunderID runs without a revocation service, such as the control plane, personal agents also keep blocking the deletion, since they could not be deleted without revoking their tokens.

### Owner self-service

New routes under `/users/me/agents` act on the agents the caller owns, in the organization unit of the caller's token. They use the same authentication as `/users/me`: any valid user access token, with the caller taken from the token subject. A request without one is refused with 401. The security permission map gains the self-service `DELETE` and `POST` routes, alongside the existing `/users/me` entries, which already open the `GET` and `PUT` routes. Each operation loads the agent and compares its owner and organization unit with the token's, and system authorization accepts the agent's stored owner as the caller, for a token that is not delegated. The list and the read cover every agent the caller owns, of any kind. The update, delete, and suspension routes act only on personal agents. Any agent the caller does not own, or outside the token's organization unit, returns 404, as does an update, delete, or suspension of an agent that is not personal. No operation returns or changes another user's agent. The responses are the administrator's agent objects, as user self-service returns the user's own record: each list entry is the summary `GET /agents` returns, a read is the object `GET /agents/{id}` returns, and an update returns the object `PUT /agents/{id}` returns. None carries a secret.

The owner can:

- List their agents in the token's organization unit, each as `GET /agents` lists it: name and registered details, kind, status, and whether it is declaratively managed. The list is paginated and can be narrowed to one kind.
- Replace the editable part of an agent: the description, the schema attributes (the name is one of them), the grant types, and the redirect URIs. The update replaces all of them, as `PUT /users/me` does, so the attributes, grant types, and redirect URIs are required, and a description left out is cleared. Any other field is refused. The owner, kind, flow settings, credential, and the rest of the inbound configuration are not editable through this surface. A declaratively managed agent cannot be changed or deleted.
- Set the agent's grant types to any combination of `authorization_code`, CIBA, the device code grant, and `refresh_token`. The device code grant is refused with 400 (`AGT-1065`) on an agent that has no Device Grant flow, and removing the grant removes the flow, so adding it back needs an administrator again. Any other grant is refused, and an empty list removes every grant, so the agent obtains no token until one is added. The inbound client service validates the result as it does for any client: against the deployment's allowed grant types and the grant combination rules, so `authorization_code` still needs redirect URIs. A grant the owner removes is refused from then on by the existing per-client grant check, including a CIBA request in progress and any outstanding refresh token.
- Suspend or unsuspend one personal agent, or suspend all their personal agents in the token's organization unit in one action.
- Delete an agent.

The owner cannot lift an organization suspension. The agent's status shows that the organization holds it suspended, so a portal can explain why the agent stays suspended after the owner lifts their own.

Each agent has its own credential, suspensions, and token configuration. Nothing is shared between two agents of the same owner. An agent cannot register another agent, because registration needs a user in context and an agent's token is not accepted for registration (see Delegated token restriction). It cannot consent for one either, because the only accepted subject is the owner. Actions on one agent leave the owner's other agents and the owner's own SSO sessions alone. Revocation is keyed by the agent's client ID, never by the owner's subject.

### Administrator boundaries

An administrator can register a personal agent for a user, and can observe and stop other users' personal agents. They never use or widen them:

- **Create.** An administrator with the `system` permission, or the agent management permission in the agent's OU, can register a personal agent for a user: through an administration flow whose `OwnerResolver` selects that user, through `POST /agents` with an `owner`, or through a declarative file that names the owner. The owner must be a user.
- **Update.** An administrator can update a personal agent through `PUT /agents/{id}`, within the personal grant rules, and assign the Device Grant flow the device code grant needs, but cannot change its owner (see Permanent ownership).
- **Roles and groups.** The role and group services refuse a personal agent as an assignee or member: when a role or group is created with it, when it is added to one, and through SCIM. A delegated token does not use the agent's own permissions, and the client credentials grant is disabled, so such assignments would be meaningless. Removing a personal agent from a role or group is not refused. A registration flow that assigns groups or roles fails for a personal agent.
- **Credentials.** No read returns a credential. The secret is already stored hashed. An administrator cannot regenerate a personal agent's secret.
- **Tokens.** An administrator cannot get a token as or through another user's personal agent. The only subject accepted is the owner, and `client_credentials` is disabled.
- **Stopping.** An administrator can suspend an agent and lift the suspension, through identity governance's agent suspend and unsuspend flows. Suspending revokes the agent's tokens through identity governance, so administrators have no separate token revocation.

The separation runs the other way too. Owning a personal agent gives the user no system permission and no access to other agents.

A user's usages (`GET /users/{id}/usages`) list the personal agents they own, and an agent's details show its owner, so an administrator can trace in both directions.

### Organization oversight and suspension

The inventory is the existing agent list with personal-agent filters. Its filter grammar today accepts one `attribute eq "value"` term on a schema attribute. It gains the system keys `kind` and `owner`, and `and`, which joins terms on `kind`, `owner`, and `name`, each at most once. For example, every personal agent of one user is:

```
kind eq "personal-assistant" and owner eq "0197..."
```

`kind` and `owner` are matched against the system attributes, for any agent, not only personal agents. `name` is filtered within that set. Any other schema attribute is filtered on its own, as a single term. Listing requires the agent view permission and is OU-scoped like the rest of the agent API.

An administrator suspends an agent through identity governance's agent suspend flow, which revokes the agent's tokens and applies the hold. It does not touch the owner's account, the owner's sessions, or other agents.

### Organization policy

Personal agents have no organization-wide setting of their own. An organization governs them as it governs other agents:

- Users can register personal agents only through the registration flows the organization builds. Without such a flow, only administrators create them.
- An administrator stops personal agents by suspending them (see Organization oversight and suspension).

### Observability

Personal agents add no event types. Successful issuance already publishes `TOKEN_ISSUED` with the subject and `act_sub`, which keeps what the agent did separate from what the owner did directly.

### Data model

No tables or columns change. The personal agent key is carried in `ENTITY.SYSTEM_ATTRIBUTES`: `kind`, next to the existing `owner`. Expression indexes on the `owner` and `kind` system attributes serve the owner's list and the inventory filters. A client's `loginConsent.alwaysPrompt` is stored with its other login consent settings. The agent's suspensions are stored by identity governance (#5368) in the entity's runtime record, the owner's and the cascaded one each in its own member, not by this feature.

### API

#### Self-service

All routes require a user access token: none is 401, and a delegated token is 403. Every operation acts on agents the token's subject owns in the token's organization unit; any other agent returns 404. The list and the read cover agents of every kind, and the other routes only personal agents.

| Method and path | Purpose |
|---|---|
| `GET /users/me/agents` | List the caller's agents, paginated, each as `GET /agents` lists it. `kind=personal-assistant` narrows the list to personal agents; an unknown kind is refused with 400. |
| `GET /users/me/agents/{id}` | Read one agent, as `GET /agents/{id}` returns it, including its status. Accepts `include=display`. |
| `PUT /users/me/agents/{id}` | Replace `description`, `attributes`, `grantTypes`, and `redirectUris`. The last three are required. Any other field is rejected with 400. The device code grant is rejected with 400 (`AGT-1065`) on an agent without a Device Grant flow. Returns the agent as `PUT /agents/{id}` returns it, without a secret. |
| `DELETE /users/me/agents/{id}` | Delete the agent. |
| `POST /users/me/agents/{id}/suspend` | Revoke the agent's tokens and place the owner's suspension. Returns 204. Suspending an agent the owner already suspended changes nothing. |
| `POST /users/me/agents/{id}/unsuspend` | Lift the owner's suspension. Returns 204. Does not lift the organization's suspension. |
| `POST /users/me/agents/suspend` | Suspend all of the caller's personal agents in the token's organization unit. Returns `{ "suspendedCount": 3 }`, the agents newly suspended. |

The suspension routes are registered only where ThunderID can revoke tokens, so not on the control plane.

An agent read returns:

```json
{
  "id": "0199...",
  "ouId": "0198...",
  "type": "default",
  "kind": "personal-assistant",
  "owner": { "id": "0197...", "idType": "uuid", "isLocal": true },
  "description": "Answers questions about my spending",
  "clientId": "4f2c...",
  "attributes": { "name": "Spending assistant", "software": "assistant-x", "version": "2.3", "device": "work laptop" },
  "authFlowId": "0196...",
  "loginConsent": { "validityPeriod": 0, "alwaysPrompt": true },
  "inboundAuthConfig": [
    {
      "type": "oauth2",
      "config": {
        "clientId": "4f2c...",
        "grantTypes": ["authorization_code"],
        "redirectUris": ["https://assistant-x.example.com/callback"],
        "tokenEndpointAuthMethod": "private_key_jwt"
      }
    }
  ],
  "status": {
    "value": "SUSPENDED",
    "details": { "reason": "ADMINISTRATIVE_SUSPENSION", "appliedBy": ["organization", "owner"], "since": "2026-10-12T08:00:00Z" }
  }
}
```

`status` is identity governance's status (#5368). `appliedBy` lists every party holding the agent suspended. `reason` and `since` describe the organization's suspension when there is one, otherwise the owner's (`OWNER_SUSPENSION`), otherwise the cascaded one (`CASCADED_SUSPENSION`).

#### Agent management (admin endpoints)

| Method and path | Change |
|---|---|
| `GET /agents` | Filter grammar gains the keys `kind` and `owner`, and `and` to join terms on `kind`, `owner`, and `name`. Responses include `kind` and the status, with `appliedBy`. |
| `POST /agents` | Accepts `kind: personal-assistant` with a required `owner`, which must be a user. Any other kind than the known ones is refused with 400. |
| `PUT /agents/{id}` | For a personal agent, an update that names a different owner is refused with 400 (`AGT-1064`). Other updates, and other agents, are unchanged. |

Administrators suspend an agent and lift the suspension through identity governance's `default-agent-suspend-flow` and `default-agent-unsuspend-flow`, run through the flow execution API, with the reason as the operator note. There are no agent suspension endpoints.

#### Roles and groups

| Method and path | Change |
|---|---|
| `POST /roles`, `POST /roles/{id}/assignments/add` | 400 with `ROL-1046` when an assignee is a personal agent. |
| `POST /groups`, `POST /groups/{id}/members/add`, `POST /groups/tree/{path}` | 400 with `GRP-1025` when a member is a personal agent. |
| SCIM `POST /scim/v2/Groups`, `PUT` and `PATCH /scim/v2/Groups/{id}` | Refused with the invalid group member error when a member is a personal agent. |

Removing assignments and members is unchanged.

#### Applications

The application and agent APIs gain `loginConsent.alwaysPrompt`. An application needs no personal agent setting: it offers personal agent registration through its registration flow.

### UI

#### Console

From the administrator's side, a personal agent is labelled as personal and is otherwise managed like any other agent, except that it has no roles or groups.

- **Agents list.** A **Personal** chip next to the name marks each personal agent. Outside a project, **All** and **Personal agents** tabs above the list switch between every agent and the personal ones, using the `kind eq "personal-assistant"` filter. Personal agents keep the same Edit and Delete row actions as other agents.

  ![Agents list with the Personal agents tab](assets/console-agents-list-personal.png)

- **Agent details.** A **Personal** chip next to the agent's name. The Overview's access mode shows **On its own behalf** as disabled, since a personal agent cannot use `client_credentials`, and **Allowed users** as **Owner only**, since only the owner can sign in for it. The LangChain quickstart is not shown, because the owner connects their own agent. There is no **Access** tab, since it holds only the agent's roles and groups. The Actions menu offers Suspend while only the owner, or the suspension of the owner's account, holds the agent suspended, and Unsuspend only when the organization holds it. The status hint says who has to lift the suspension.

  ![Agent details of a personal agent](assets/console-agent-details-personal.png)

- **User details.** An **Agents** tab lists every agent the user owns (`owner eq "<user id>"`), with the Personal chip on personal agents. Filtering the kind column on **Personal** narrows the list to personal agents. Each row links to the agent's page. Deleting a user lists the personal agents deleted with them.

  ![Agents tab on the user details page](assets/console-user-personal-agents.png)

- **Roles and groups.** The role's add assignment dialog and the group's add member dialog do not list personal agents.

- **Flow builder.** A user and personal assistant registration template starts with a choice between creating an account and registering a personal assistant.

### Configuration

Personal agents add no configuration keys. The login flow a personal agent gets when its registration flow fixes none is the shipped `default-personal-agent-auth-flow`, which contains `AuthorizationExecutor` and `ConsentExecutor`. It is a bootstrap resource, and existing deployments receive it through the bootstrap process on upgrade.

## Requirements

### R1. Decide where personal agents can be registered

**Requirement:** As an org admin, I want to decide through which registration flows personal assistant agents can be registered in my org.

**Acceptance criteria:**

- **AC1.1:** Given an application whose registration flow does not offer personal agent registration, when a user runs that flow, then no personal agent is created.

### R2. Register an agent from the portal

**Requirement:** As a user, I want to register my assistant from the org's portal after signing in, without an admin and without gaining any admin access.

**Acceptance criteria:**

- **AC2.1:** Given an application whose registration flow offers personal agent registration, when either a signed-in user's portal or an agent without a token starts that flow, then it runs without administrative permission. Given registration is disabled for the application, then the request is refused.
- **AC2.2:** Given a flow request with a valid user access token issued to the application running the flow, when the agent is created, then that caller is the owner. Given a delegated token carrying an `act` claim, then it supplies no caller. Given a flow with a login step, when the user signs in through any supported authentication flow, then that user is the owner.
- **AC2.3:** Given a successful registration, when the agent is created, then its owner is the registering user. Given the flow selects a different owner, such as through an `OwnerResolver` the flow author added, then that selection is ignored. Given there is no registering user, then the creation is refused and nothing is created.
- **AC2.4:** Given a flow collecting name, description, and schema attributes such as software and device, when the flow runs, then those values are stored on the agent as in the administration onboarding flow.
- **AC2.5:** Given a flow that supplies a public key or JWKS URI, when registration succeeds, then the result carries the agent and client IDs and no secret, and the agent can authenticate with `private_key_jwt`. Given a flow that supplies neither, then the result also carries a generated client secret.
- **AC2.6:** Given a flow abandoned before provisioning, or a provisioning failure, when the execution ends, then no agent entity, inbound client, or credential exists.
- **AC2.7:** Given a `REGISTRATION` flow composed in any way, when it creates an agent, then the agent is a personal agent. Given the flow provides no kind, or another kind, then the creation is refused and nothing is created.
- **AC2.8:** Given an agent driving the flow, when it submits values for the collected fields, then they are accepted as from any other caller.
- **AC2.9:** Given a registration flow that sets fixed values, when it runs, then the created agent carries them. Given a registration flow that sets no login flow, then the agent gets `default-personal-agent-auth-flow`.

### R3. Permanent ownership

**Requirement:** As an org, I want a personal agent's owner to be permanent, so the link between agent and owner always proves the user consented.

**Acceptance criteria:**

- **AC3.1:** Given a personal agent, when any self-service or administrative operation attempts to change or clear its owner, including while the owner is suspended, then the operation fails and the owner is unchanged.
- **AC3.2:** Given a personal agent, when an administrator updates it without changing its owner, then the update succeeds. When the update names a different owner, then it is rejected with 400 and the owner is unchanged. Through the self-service API, an update of any agent the caller does not own returns 404.

### R4. Tell personal agents apart

**Requirement:** As an org admin, I want personal assistant agents to be distinguishable from other agents.

**Acceptance criteria:**

- **AC4.1:** Given a personal agent, when it is read, then it carries `kind: personal-assistant`. Given an agent created with no kind, then it carries none. Given an unknown kind, then the creation is refused.
- **AC4.2:** Given a personal agent, when an update omits, changes, or clears the kind, then the stored value is unchanged.

### R5. Offer only delegable permissions

**Requirement:** As a portal developer, I want to request permissions for an agent without working out which ones the user may delegate, and rely on ThunderID to enforce it.

**Acceptance criteria:**

- **AC5.1:** Given a user and a set of requested permissions, when consent is prompted, then the offered set is the user's current effective permissions intersected with the requested set.
- **AC5.2:** Given a request for permissions the user does not hold, when authorization runs, then those permissions are dropped without failing the request and are not shown on the consent screen.
- **AC5.3:** Given a token issued for fewer permissions than requested, when the token response is returned, then its `scope` lists only what was granted.

### R6. Grant a chosen subset after signing in

**Requirement:** As a user, I want to grant my agent a specific subset of what I'm offered, after signing in.

**Acceptance criteria:**

- **AC6.1:** Given a personal agent with `loginConsent.alwaysPrompt` set, the default, and an authorization through a login flow that includes `ConsentExecutor`, such as the shipped default, when the owner authenticates, then a consent prompt is always shown.
- **AC6.2:** Given a consent step that shows dynamic values such as `{{meta(application.name)}}`, when the prompt renders for a personal agent, then they resolve to that agent's details.
- **AC6.3:** Given offered permissions, when the owner approves a subset, then the token carries only that subset.

### R7. Act only for the owner

**Requirement:** As an owner, I want my agent to act only on my behalf.

**Acceptance criteria:**

- **AC7.1:** Given a personal agent, when anyone other than its owner completes consent, then no consent is recorded and no code is issued.
- **AC7.2:** Given a different user signs in during a personal agent's authorization, when authentication completes, then the sign-in is refused and asked for again, and no code is issued.

### R8. Never on the agent's own authority

**Requirement:** As an org, I want a personal agent to only ever act on behalf of its owner, and never on its own authority.

**Acceptance criteria:**

- **AC8.1:** Given any token issued to a personal agent, when it is decoded, then `sub` is the owner and `act.sub` is the agent.
- **AC8.2:** Given a personal agent, when it requests a token through any grant, then no token is issued that represents the owner without an `act` claim.
- **AC8.3:** Given any grant, when a personal agent's token would carry a subject other than its owner, then no token is issued.
- **AC8.4:** Given a personal agent, when it requests `client_credentials`, or a creation or update adds that grant, then the request is refused.

### R9. Token through the owner's sign-in

**Requirement:** As an agent, I want a token for my owner through the on-behalf-of flow, where my owner signs in and consents, and to refresh it when I have the refresh token grant.

**Acceptance criteria:**

- **AC9.1:** Given a personal agent with valid credentials, when it needs a new authorization, then it obtains a token only through an authorization in which the owner signs in and consents.
- **AC9.2:** Given a personal agent, when it uses the authorization code flow, then it receives a token after the owner's sign-in and consent. Given an agent with the CIBA grant, when it starts a CIBA request with a hint naming its owner, then the owner is reached and, on approval, the agent receives a token. Given an agent with the device code grant and a Device Grant flow, when the owner enters the user code and signs in, then the agent receives a token. Given another user enters the code and signs in, then the sign-in is asked for again and no token is issued.
- **AC9.3:** Given an issued token, when its permissions are inspected, then they are the owner's current effective permissions intersected with the requested and approved permissions.
- **AC9.4:** Given a registration flow that fixes a login flow, when an agent registered through it starts an authorization, then that login flow runs. Given a registration flow that fixes none, then `default-personal-agent-auth-flow` runs.
- **AC9.5:** Given an owner, when they use the self-service API, then no flow setting is accepted. Only administrators with flow permissions can change the personal agent flows.
- **AC9.6:** Given an agent with the refresh token grant, when it refreshes, then the new token has `sub` = owner and `act.sub` = agent. Given the grant is removed from the agent, then the next refresh is refused.
- **AC9.7:** Given a refresh token issued to a personal agent, when any other client presents it, then it is refused. Only the agent it was issued to, authenticating with its own credentials, can use it.

### R10. Access depends on current state

**Requirement:** As an org, I want a personal agent's access to depend on its owner and its own state at the moment each token is issued, not at the moment of consent.

**Acceptance criteria:**

- **AC10.1:** Given an agent suspended by its owner or by the organization, when it requests a token through any grant, then the request is refused by identity governance (#5368). Given the owner is not active, then the request is refused by identity governance (#5368), because the owner is the token's subject.
- **AC10.2:** Given an agent with outstanding tokens, when it is suspended by its owner or by the organization, then those tokens fail validation. Given the suspension is then lifted, then it obtains new tokens without re-registering.
- **AC10.3:** Given the owner loses a permission, when the agent's next token is issued or refreshed, then that permission is absent.
- **AC10.4:** Given an owner who is suspended, when any of their agents requests a token, then it is refused. Given the owner is suspended, then their personal agents are suspended with them and their outstanding tokens fail validation; given the owner is unsuspended, then only that suspension of the agents is lifted. Given the owner is suspended, when a personal agent is registered for them, then the creation is refused. Given the owner is deleted, then their personal agents are deleted with them and their outstanding tokens fail validation.

### R11. Owner sees and manages their agents

**Requirement:** As a user, I want to see and manage every agent I own and what each one can do, from the portal.

**Acceptance criteria:**

- **AC11.1:** Given an owner, when they list their agents, then each entry shows name, registered details, kind, and status, as the administrator's agent list does.
- **AC11.2:** Given a personal agent, when a user other than its owner reads, updates, deletes, or acts on it through the self-service API, then the response is 404. Through the agent management API without the `system` permission, it is 403. Given a delegated token carrying an `act` claim, including the agent's own token for its owner, when it calls any self-service agent route, then the response is 403.
- **AC11.3:** Given two agents of the same owner, when one is registered, consented, or changed, then the other's credentials, suspensions, and settings are unaffected. Neither agent can register or consent for another.
- **AC11.4:** Given an owner with several agents and an active SSO session, when they act on one agent, then their other agents and their session are unaffected.
- **AC11.5:** Given an owner, when they set an agent's grant types from `authorization_code`, CIBA, the device code grant, and `refresh_token`, then the agent uses only those grants afterwards. Given they include any other grant, or a combination the inbound client rules reject, then the update is refused. Given they add the device code grant to an agent without a Device Grant flow, then the update is refused with `AGT-1065`.

### R12. Suspend, unsuspend, and stop everything

**Requirement:** As a user, I want to suspend an agent and unsuspend it later with its settings intact, and to stop all my agents at once when I think something is wrong.

**Acceptance criteria:**

- **AC12.1:** Given an active agent, when the owner suspends and later unsuspends it, then its credentials and settings are unchanged and it can obtain tokens again.
- **AC12.2:** Given an owner with several personal agents, when they suspend all, then every one of their personal agents in the token's organization unit is suspended by them.
- **AC12.3:** Given an agent the owner suspended, when the owner reads it, then it shows as suspended by the owner, with since when.
- **AC12.4:** Given an agent suspended by the organization, when the owner reads it, then it shows as suspended by the organization. When the owner calls unsuspend, then the organization's suspension stays in force.
- **AC12.5:** Given an agent suspended by both its owner and the organization, when either suspension is lifted, then the other stays in force and token requests are still refused.

### R13. Organization visibility without use

**Requirement:** As an org security team, I want to see all personal agents and their owners, and register one for a user, without being able to use them or widen their access.

**Acceptance criteria:**

- **AC13.1:** Given an admin, when they list agents filtered by kind or owner, alone or joined with each other and with name, then matching personal agents are returned with owner, registered details, and status.
- **AC13.2:** Given an admin, when they try to change the owner of another user's personal agent, assign one a role or group, read or regenerate its credential, or obtain a token as or through it, then each attempt is refused.
- **AC13.3:** Given an admin, when they suspend a personal agent, then the operation succeeds and the agent's outstanding tokens fail validation. No admin operation revokes a personal agent's tokens on its own.
- **AC13.4:** Given a user who owns personal agents, when an admin reads the user's usages, then those agents are listed. When an admin reads a personal agent, then its owner is shown.
- **AC13.5:** Given an admin with the `system` permission, or the agent management permission in the agent's OU, when they register a personal agent for a user, then the agent is created with that user as its owner.

### R14. Suspend an agent

**Requirement:** As an org security team, I want to suspend a personal agent without affecting its owner, and be the only one who can lift that suspension.

**Acceptance criteria:**

- **AC14.1:** Given an admin who does not own the agent, when they suspend a personal agent, then it is suspended.
- **AC14.2:** Given a suspension, when it is applied, then only the targeted agent is affected. The owner's account, sessions, and other agents keep working.
- **AC14.3:** Given a suspended agent, when it requests a token, then it is refused, with the reason disclosed as identity governance (#5368) allows.
- **AC14.4:** Given a suspended agent, when an admin lifts the suspension, then the agent can obtain tokens again. Only an admin can lift a suspension.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-10-13 | Initial specification. |
| 0.2 | 2026-10-21 | The `agentCategory` key, registration by administrators for users, the owner set by `ProvisioningExecutor`, and runtime rules from `GetAgentPolicy`. |
| 0.3 | 2026-10-23 | The `kind` key with known values only, registration through `REGISTRATION` flows instead of a new flow type, the personal setup applied by the agent service on every path, client rules resolved through the actor provider, the generic `loginConsent.alwaysPrompt` setting, and a registration template instead of a shipped registration flow. |
| 0.4 | 2026-10-25 | The owner's pause replaced by an owner suspension held by identity governance apart from the organization's, with `suspend` and `unsuspend` routes and `appliedBy` in the status; organization suspension through identity governance's flows instead of agent endpoints; the operator note kept from the owner; a suspended owner's personal agents suspended with them through a separate cascaded suspension, and a deleted owner's personal agents deleted with them instead of kept; the owner's update as a full `PUT` that also covers redirect URIs, with an empty grant list removing every grant; the owner's read model and paginated list; the grant setup applied by the agent service for every agent; the owner check on SSO session reuse; `kind` and `owner` filters matching any agent. The owner's agent read returns the agent object `GET /agents/{id}` returns, without the operator note, and system authorization accepts the agent's stored owner. A self-service read of an agent the caller may not read is refused with 403. The owner's list, read, and update responses are the administrator's agent list, read, and update objects; last activity is identity governance's `lastLoginAt`, replacing `lastTokenIssuedAt` and the registration time. |
| 0.5 | 2026-10-26 | The `personalAgent` server configuration removed: no organization switch, no access token cap, and no configurable default login flow. Personal agents are stopped by suspending them, and a registration flow that fixes no login flow gives the shipped `default-personal-agent-auth-flow`. The client rules carry only `RequiredSubjectID`, and the `personal_agents_disabled` reason code is removed. R1 covers which registration flows offer personal agents. |
| 0.6 | 2026-11-02 | The Console section rewritten around the admin views, with administrators managing a personal agent like any other agent. The Gate consent screen section, bulk suspension and its `POST /agents/suspend` endpoint, the `status` filter, last activity, and token revocation on agent deletion are removed. A personal agent cannot be created for a suspended owner. |
| 0.7 | 2026-11-11 | Role and group refusals cover creating a role or group with a personal agent, adding one, and SCIM, with `ROL-1046` and `GRP-1025`; removing one is not refused. The Console hides personal agents from role and group assignment dialogs and drops the Access tab from a personal agent's page. A registration flow that assigns groups or roles fails for a personal agent. The role and group services are listed among the changed components. |
| 0.8 | 2026-11-11 | Owner credential rotation, owner token revocation, the token-issuance owner check, the authorization and CIBA callback checks, hintless CIBA, `error_reason`, `not_owner`, and `DELEGATION_DENIED` are removed; a sign-in by anyone else is asked for again. Administrators update a personal agent but cannot change its owner (`AGT-1064`, 400). In a `REGISTRATION` flow the owner is always the registering user and a selected owner is ignored; administrators register for a user through an administration flow, which needs system permissions. The caller's token must be issued to the application running the flow. Fixed values are constant node inputs. Owner self-service is limited to the token's organization unit, reads and lists every owned kind with a `kind` filter, returns 404 for any agent the caller does not own, and suspends all personal agents only; the owner is an object in the read. Listing needs the agent view permission. The Console's agent tabs show outside a project only, and the user's Agents tab filters by kind through the grid. AC11.3 is removed and R11's later criteria are renumbered. |
| 0.9 | 2026-12-14 | Personal agents can use the device authorization grant, with a Device Grant flow only an administrator assigns (#7112); the owner can add or remove the grant, the grant is refused without the flow (`AGT-1065`), and removing it removes the flow. A registration flow needs a user or agent type resolver on every route to provisioning instead of a `UserTypeResolver` (#7033), so it can offer personal agents without user sign-up. A JWKS URI fetch at client authentication refuses private addresses. |
| 0.10 | 2026-12-22 | Identify User and Resolve User in a personal agent's login flow find only the owner (#7450). |
