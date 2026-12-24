# Federated Account Sync Specification

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** Federated entity authorization specification [../federated-entity-authorization/spec.md](../federated-entity-authorization/spec.md), which defines the authorization mapping this specification applies; federated sync issue [#5741](https://github.com/thunder-id/thunderid/issues/5741) (closed); design discussion [#5902](https://github.com/thunder-id/thunderid/discussions/5902); user guide [Add an OIDC provider, Sync](../../docs/content/guides/identity-providers/add-oidc-provider.mdx); connection API [api/connections.yaml](../../api/connections.yaml). Threat model: [threat-model.md](threat-model.md).

## Summary

A federated sign-in carries data the provider owns: attributes, and claim values that decide group and role membership. Without a rule for what the sign-in does to the local account, that data goes stale once the account exists, or an administrator reconciles it by hand.

Federated account sync is that rule. Each connection sets two modes. One says how the account's attributes follow the provider, and the other says how its groups and roles follow the provider's authorization mapping. Each federated sign-in that settles the account holding the sign-in's link applies those modes. Depending on the mode, the sync writes the provider's data to the account, applies it to the session and the issued tokens without storing it, or leaves the account unchanged.

This specification covers the sync: its modes, when it runs, which account it writes to, what it writes, and how it fails. It does not define the authorization mapping that resolves groups, roles, and permissions from the provider's claims, or how token issuance and token exchange apply a mapping. The [federated entity authorization specification](../federated-entity-authorization/spec.md) owns both. Account linking, which records the link the sync relies on, is also defined elsewhere.

One decision governs the rest:

> The sync writes only to an account that holds the sign-in's link, never to an account a flow signed in by other means.

## Architecture

- **Connection.** The identity provider (connection) holds the sync modes in its attribute configuration, next to the attribute mappings, account linking, and authorization mapping. Saving a connection validates the modes.
- **Authentication provider manager.** After a federated provider verifies a sign-in, the manager decides whether to run the sync now or defer it, and runs it through the federated sync service. It keeps a deferred sign-in as the pending identity on the sign-in's provider state until an account is settled.
- **Federated sync service.** Owns the sync. It resolves the mapping, checks that the account holds the link, and applies the attribute mode and the groups and roles mode. It reads and writes accounts through the entity provider, the entity type service, the group service, and the role assignment service.
- **Flow executors.** The authentication, account linking, resolve user, and provisioning executors decide when an account is settled. They signal it to the manager by authenticating the account by its ID. Registration and onboarding flows ask the manager to defer. Provisioning stores the provider's attributes when a sign-in creates the account.

The sync reuses existing seams and adds no endpoint, table, or executor.

## Detailed design

### Sync modes

A connection holds one mode for attributes and one for groups and roles. A mode that is not set takes its default.

| Setting | Mode | Behavior |
|---|---|---|
| Attributes | `override_received` (default) | When the provider sends an attribute the connection maps for the resolved user type, its value overwrites the account's value. Other attributes are kept. |
| Attributes | `no_sync` | Provisioning stores the provider's attributes when a sign-in creates the account. Later sign-ins do not update them. |
| Attributes | `session_only` | The mapped attributes apply to the session and the issued tokens, and nothing stores them. When a sign-in creates the account, provisioning stores only the attributes its user type or the flow's provisioning step requires, and the values the flow collected, which are the user's input and non-empty runtime data. |
| Groups and roles | `no_sync` (default) | The sync assigns the groups and roles the authorization mapping resolves when a sign-in creates the account. Later sign-ins do not update them. |
| Groups and roles | `override_all` | The sync matches the account's direct groups and roles to what the mapping resolves, removals included. |
| Groups and roles | `session_only` | The resolved groups and roles apply to the session and tokens, and the sync does not assign them to the account. |

`override_received` is valid for attributes only, and `override_all` for groups and roles only. The connection API rejects a mode its setting does not support, and an unknown mode. The modes are part of the connection's configuration, so a declarative connection carries them in its file, and the server checks them at start.

The two modes are independent. A connection can keep attributes to the session and still replace the stored groups and roles.

### When the sync runs

The sync runs on a federated sign-in that settles the one account holding the sign-in's link to the connection. A wallet sign-in through a connection (OpenID4VP) is a federated sign-in here, and syncs the same way. An account is settled when:

- the provider's response names the one account that holds the link;
- the user picks an account, when several hold the link;
- the user verifies a candidate account and account linking records the link to it;
- the sign-in creates the account; or
- a registration flow completes as an existing account.

In every flow type except registration and user onboarding, and in the direct federated authentication API, the manager runs the sync as soon as the provider's response names the account. That is before the executor's own checks on the sign-in, so a sign-in that fails one of those checks has already written to the account. Two checks come before the sync. The default authentication provider refuses a locked or suspended account, and the manager refuses a subject the application does not allow. Neither refusal writes anything.

In a registration or onboarding flow the manager defers. It keeps the verified identity as the pending identity on the provider's state, and runs the sync when the flow authenticates the account by its ID. That happens after the provisioning step's existing-user rules, so a registration that rejects existing users never changes one. The account picker, account linking, and provisioning settle an account the same way. After a sync, the manager clears the identity from the provider's state.

When a sign-in creates the account, the flow marks the authentication as created. The sync then never overwrites attributes, and only adds groups and roles (see *Groups and roles*).

The sync is a separate write after the link. When account linking records a link and the sync that follows fails, the sign-in fails and the link stays. The next sign-in goes straight to the account and syncs it again.

### The account the sync writes to

The sync writes only to an account that holds the sign-in's link. The account named by the sign-in must be among the accounts the entity provider reports for the connection and the provider's subject. A subject is unique only within its connection, so the link needs both.

- The sync does not change an account that is signed in but does not hold the link, and it reports that it did not run. The pending identity stays on the provider's state for a later step to settle.
- When there is no entity provider, or it is disabled, there is no stored account. The sync reads and writes no account, and the mapped groups, roles, and permissions go to the session. The mapped attributes go to the session only under the `session_only` attributes mode, and only when the entity type service is available.
- Any other entity provider failure is a server error.

The sync also applies groups and roles to app and agent accounts, and to a read-only account under `override_all`. For an app or agent account it skips the attributes. For a read-only user account it skips only the attribute write, so `session_only` attributes still apply to the session. A sign-in that creates an agent never signs it in, so the agent's identity stays pending and the sync never runs for it. The sync takes the account's ID, category, type, and organization unit from the stored account, not from the sign-in. The mapping profile still comes from the connection's user type resolution over the claims, whatever type the account has, as it does for the sign-in.

### Attributes

The sync applies attributes to user accounts only, and only when the entity type service is available. It works on the *candidate attributes*: the local attributes whose connection mapping finds its external attribute in the claims, limited to the non-credential attributes of the account's user type. The subject and the claims that describe the token are never candidates. The sync converts each received value to the attribute's type. It skips and logs a value of the wrong shape, skips a null or an empty string, and stores a single value received for a list attribute as a one-item list.

- **`session_only`** returns the candidates as the session's attributes and stores nothing. In the session and the tokens, the provider's value for a mapped attribute wins over the stored value. A claim with the name of a local attribute and no mapping is not one of the sync's session attributes. It can still reach a token that requests that attribute, when the account holds no value for it. The sign-in's external identity keeps every claim, and the token reads it last, after the session attributes and the stored profile.
- **`override_received`** writes the candidates whose value differs from the stored value, on top of the stored profile, and keeps every other attribute. It writes nothing for an account the sign-in just created, since provisioning stored the received values with it. It also writes nothing for a read-only (declarative) account, or for an account without a store.
- **`no_sync`** writes nothing after the account is created.

Under `override_received` and `no_sync`, the tokens carry the stored value, which under `override_received` is the value after the sync. A value the provider sends reaches a token that requests the attribute only when the account holds no value for it. In every mode, a value the flow itself holds for the attribute comes first.

The write follows the user type's rules and runs with the runtime's authority, since a sign-in has no caller allowed to write the account. The account can refuse the whole set because a value fails the schema or another user holds it. The sync then tries each changed attribute on its own, leaves out only the values the account refuses, and logs each one without its value. When a sign-in creates the account, such a value fails the sign-in instead. That check belongs to provisioning, not to the sync. Any other write failure is a server error.

A write that changes a verified email or mobile attribute also clears its verification, as any other write to the account does, so a provider cannot carry a verified status over to a new value.

The sync updates only attributes with an explicit mapping. Provisioning stores a claim with the name of a local attribute and no mapping when a sign-in creates the account, and nothing updates it after that. Under `session_only` attributes, provisioning stores such a claim only when the user type or the provisioning step requires the attribute. The sync never changes the subject, the credentials, or the account's linked identities.

### Groups and roles

The authorization mapping, defined by the federated entity authorization specification, resolves the groups, roles, and permissions. The sync takes its result:

- the resolved groups and roles;
- the targets a direct mapping matched by name more than once (*ambiguous*);
- whether the mapping has a group target, and whether it has a role target;
- the permissions.

**Permissions** are granted for the session only, in every mode.

**Where the groups and roles go.** The mapped groups go to the session, and the sync does not write them to the account, when the groups mode is `session_only`, when there is no stored account, or when the group store is declarative-only. The mapped roles follow the same rule with the role store. The sync decides groups and roles separately, so a declarative-only role store does not change how it writes groups. When an account is stored, the session's groups carry each group's ancestors, as a direct assignment does. When a group's ancestors cannot be read, the sync logs a warning and keeps the group without them, which only grants less. When the flow has decided an organization unit, the authorization step keeps only the session roles that can be assigned in it.

**When the account is written.**

- **Creation.** When a sign-in creates the account and the mode is not `session_only`, the sync adds the mapped groups and roles. It only adds, so it never removes what the provisioning step assigned in the same flow. It skips groups and roles that no longer exist or lie outside the account's organization units. A mapping that does not fully resolve does not fail a creation; the sync adds what the rest of the mapping resolves.
- **Later sign-ins, `no_sync`.** The sync does not re-evaluate the assignments, so a later administrative change stands.
- **Later sign-ins, `override_all`.** When the mapping has a group target, the sync sets the account's direct groups to what the mapping resolves. When it has a role target, the sync does the same for the account's direct roles in its organization unit. It adds the missing ones and removes the direct ones the mapping no longer lists. It keeps the following, because it cannot or should not remove them:
  - a group or role the mapping matched ambiguously by name;
  - a group membership a control plane deployed, or a declarative group's listing;
  - a role assignment a sharing policy mandates or a control plane deployed, or one whose role is no longer shared with the unit;
  - a group or role that no longer exists.

  A removal takes the same path as removing the membership in the Console, with the runtime's authority, since a sign-in has no caller allowed to make it.
- **Groups and roles the flow's provisioning step assigned.** Provisioning assigns them at creation. Under `override_all` the next sign-in removes them unless the mapping also resolves them, for each target kind the mapping has.

**Unresolved mappings.** A mapping may not fully resolve, for example because a direct lookup failed. A returning `override_all` sign-in then fails before anything is written, if the sync would replace stored groups or roles with the partial result. That is the case when the mapping has a group target and the sync writes groups to the account, or it has a role target and the sync writes roles. A refused lookup fails with the sync failure, and a failed lookup with a server error. The sync does not track the unresolved lookup per target kind, so a failed group lookup still fails the sign-in when the mapping also has a role target and the roles are stored. Without this rule, a partial mapping would remove assignments the provider still grants. In every other case a partial mapping only grants less, so the sync continues with what resolved and logs a warning. A target kind whose store is declarative-only goes to the session, and does not count towards the failure on its own.

### Failure handling

- A refusal from a group or role read or write, or from the mapping lookup, fails the sign-in with the sync failure, error code `AUTHN-SYNC-1001`. Any other failure of those operations is a server error. The manager maps the sync failure to its own error, `AUTHN-MGR-1015`, and keeps a server error as a server error. A flow reports the sync failure as `FET-1120`, and the direct federated authentication API as `AUTHN-FED-1002`.
- When the account refuses an attribute because its value fails the schema or another user holds it, the sync skips the value and does not fail (see *Attributes*). Any other attribute write failure is a server error.
- The sync writes in a fixed order: attributes, then groups, then roles.
- The sync is not atomic. The attribute, group, and role writes made before a failure stay. The next successful sign-in brings the account in line under `override_received` and `override_all`. Under `no_sync`, groups and roles the sync could not add at creation are not added later, so an administrator assigns them.
- A sync that finds an account it cannot settle, such as one that does not hold the link, does not fail and writes nothing.
- The sync never logs an attribute value, since it may hold personal data. Logs mask account IDs.

### Sessions and refresh

What the sync keeps to the session travels with the sign-in as session values: the attributes, the groups with their ancestors, the roles, and the permissions. In a flow they go to the flow's runtime data, and into the issued tokens as the application's configuration allows.

When the flow saves an SSO session, the session values are saved with it. A later sign-in that reuses the session, from the same application or another one, gets the saved values and does not run the sync. What the provider changed since then applies at the next federated sign-in.

The direct federated authentication API (the `/auth/oauth/{google,github,standard}/finish` endpoints) does not carry session values. Its assertion holds only the subject, the user type, the organization unit, and the assurance, and never any attributes, groups, roles, or permissions. Through that API the sync applies its stored writes only. The `session_only` modes, the mapped groups or roles of a declarative-only store, and the mapped permissions have no effect there. The sync computes them and the API drops them, without reporting it. Supporting them would mean carrying the values from that API to token exchange, where its assertion can be redeemed, which is out of scope for this specification.

A refresh token issued from the federated sign-in carries the session's groups and roles forward. At renewal it re-checks the scopes against them and the permissions they grant. The federated entity authorization specification defines that behavior. The sync's part is only that `session_only` groups and roles, and the permissions, are available to carry forward, and that it creates no stored assignment for them. Assignments the account already has stay in place, and the renewal counts them too.

### Configuration

The modes are part of the connection's attribute configuration, under `sync`.

| Key | Values | Default |
|---|---|---|
| `attributeConfiguration.sync.attributes` | `no_sync`, `session_only`, `override_received` | `override_received` |
| `attributeConfiguration.sync.groupsAndRoles` | `no_sync`, `session_only`, `override_all` | `no_sync` |

Both keys are connection-level and apply to every user type the connection resolves. There is no deployment-level setting. In a declarative connection file they are `sync.attributes` and `sync.groupsAndRoles` under `attribute_configuration`.

### API

The connection API (`api/connections.yaml`) accepts and returns `attributeConfiguration.sync` on every connection type that carries an attribute configuration. It rejects a mode the setting does not support with the connection's attribute configuration error. The sync adds no endpoint of its own.

### UI

The Console connection page shows an Attributes sync selector and a Groups and roles sync selector under **Sync**. The user guide describes each mode. The Console shows no sync result for an account.

In the flow builder, the Provisioning step shows a warning when it assigns a group or role and the flow has a federated executor, since a later sign-in through an `override_all` connection can remove them. The warning does not check which connection the executor uses, or its mode.

### Out of scope

- **Sync times.** The issues ask for the time each connection last synced the account. The sync does not record one, and neither the API nor the Console shows one. A future specification covers it.
- **Session values in the direct federated authentication API** (see *Sessions and refresh*).

## Requirements

### R1. Choose how attributes follow the provider

**Requirement:** An administrator sets, per connection, whether the provider overwrites the account's attributes, sets them once, or keeps them to the session.

**Acceptance criteria:**

- **AC1.1:** Given a connection with the default attributes mode, when a returning user signs in and the provider sends a different value for a mapped attribute, then the account holds the new value and its other attributes are unchanged.
- **AC1.2:** Given a connection whose attributes mode is `no_sync`, when a returning user signs in and the provider sends a different value, then the account is unchanged.
- **AC1.3:** Given a connection whose attributes mode is `session_only`, when a user signs in through a flow, then the mapped attributes appear in the session and tokens and the account's stored attributes are unchanged. When the sign-in creates the account, only the attributes its user type or the provisioning step requires, and the values the flow collected (the user's input and non-empty runtime data), are stored. AC5.5 covers the direct federated authentication API.
- **AC1.4:** Given a claim with the name of a local attribute and no mapping, when a returning user signs in under `override_received`, then the attribute is not updated. When a sign-in creates the account, then provisioning stores it.
- **AC1.5:** Given a received value that breaks the user type's rules, or that another user holds, when a returning user signs in under `override_received`, then the sync skips that value and writes the others.
- **AC1.6:** Given a received value of the wrong shape for the attribute, when the sync runs, then the sync skips the value.
- **AC1.7:** Given a read-only (declarative) account that holds the link, when it signs in under `override_received`, then its attributes are not written.
- **AC1.8:** Given a sync of any mode, when it runs, then the subject, the credentials, and the account's linked identities are unchanged.
- **AC1.9:** Given a sign-in that creates the account, when the sync runs, then it writes no attribute.
- **AC1.10:** Given a connection whose attributes mode is `no_sync` or `override_received`, when a user signs in through a flow and a token requests an attribute, then the token carries the stored value, and the provider's value only when the account holds none and the flow holds no value for it.
- **AC1.11:** Given an account with a verified email or mobile attribute, when the sync changes its value, then the attribute is no longer verified.
- **AC1.12:** Given a read-only (declarative) user account that holds the link, when it signs in through a flow under `session_only` attributes, then the mapped attributes apply to the session.

### R2. Choose how groups and roles follow the provider

**Requirement:** An administrator sets, per connection, whether the account's groups and roles are assigned only at creation, matched to the mapping on every sign-in, or kept to the session.

**Acceptance criteria:**

- **AC2.1:** Given a connection whose groups and roles mode is not `session_only`, when a sign-in creates the account, then the account holds the mapped groups and roles alongside the provisioning step's fixed lists, and none of those fixed assignments is removed. AC2.6 covers a declarative-only store, and AC2.10 the groups and roles the sync skips.
- **AC2.2:** Given a connection whose groups and roles mode is `no_sync`, when a returning user signs in, then the sync does not re-evaluate the account's groups and roles, so a later administrative change stands.
- **AC2.3:** Given a connection whose groups and roles mode is `override_all`, when a returning user signs in, then the account's direct groups match the mapping when it has a group target, and its direct roles match the mapping when it has a role target, except the memberships the sync keeps (see *Groups and roles*). AC2.6 covers a declarative-only store.
- **AC2.4:** Given a mapping with only a group target under `override_all`, when a returning user signs in, then the account's roles are unchanged.
- **AC2.5:** Given a connection whose groups and roles mode is `session_only`, when a user signs in through a flow, then the mapped groups and roles appear in the tokens and authorization decisions, and the sync neither stores them nor removes the account's existing assignments. AC5.5 covers the direct federated authentication API.
- **AC2.6:** Given a declarative-only group store, when a user signs in under any mode, then the mapped groups apply to the session only. The same holds for the mapped roles and a declarative-only role store, independently of the groups.
- **AC2.7:** Given a mapping that matched a name to more than one group or role, when a returning user signs in under `override_all`, then an existing membership in them is kept.
- **AC2.8:** Given a group membership a control plane deployed, a declarative group's listing, or a role assignment a sharing policy mandates, when a returning user signs in under `override_all` and the mapping no longer lists it, then it is kept and the sign-in continues.
- **AC2.9:** Given mapped permissions, when a user signs in under any mode, then they are granted for the session and not stored. AC5.5 covers the direct federated authentication API.
- **AC2.10:** Given a mapped group or role that no longer exists or lies outside the account's organization units, when the sync adds it, then the sync skips it.
- **AC2.11:** Given a session group whose ancestors cannot be read, when a user signs in, then the sign-in continues with the group and without its ancestors.

### R3. Fail rather than remove access the provider still grants

**Requirement:** An `override_all` sync that cannot fully resolve the mapping must not remove the groups or roles that the mapping would have kept.

**Acceptance criteria:**

- **AC3.1:** Given an `override_all` connection whose mapping has a group or role target that does not fully resolve for a stored kind, when a returning user signs in, then the sign-in fails and no attribute, group, or role is written. It fails with the sync failure when a lookup is refused, and with a server error when a lookup fails.
- **AC3.2:** Given the same mapping, when the sign-in creates the account, then it does not fail, and the sync adds the groups and roles the rest of the mapping resolves.
- **AC3.3:** Given a mapping that does not fully resolve under `no_sync` or `session_only`, when a user signs in, then the sign-in continues with the targets that resolved.
- **AC3.4:** Given an `override_all` mapping that does not fully resolve, with a group target and a declarative-only group store, and a role target and a stored role store, when a returning user signs in, then the sign-in fails.
- **AC3.5:** Given a group or role read or write that the account's store refuses during the sync, when a user signs in, then the sign-in fails with the sync failure, and the attribute and group writes made before it stay.

### R4. Sync only the account that holds the link

**Requirement:** A sync never changes an account that does not hold the sign-in's link.

**Acceptance criteria:**

- **AC4.1:** Given an account that is signed in but does not hold the link to the connection and subject, when the sync runs for it, then nothing is written and the pending identity is kept.
- **AC4.2:** Given an identity linked to more than one account, when the user picks one, then only that account is synced.
- **AC4.3:** Given an account linking flow, when the user verifies a candidate and the link is recorded, then the account is synced after the link, and a failed sync fails the sign-in and keeps the link.
- **AC4.4:** Given a connection with no entity provider, or a disabled one, when a user signs in, then no account is read or written, and the mapped groups, roles, and permissions apply to the session. The mapped attributes apply to the session under `session_only` attributes, when the entity type service is available. AC5.5 covers the direct federated authentication API.

### R5. Settle the sync at the right moment

**Requirement:** A sync runs when an account is settled, and a registration that rejects existing users never changes one.

**Acceptance criteria:**

- **AC5.1:** Given an authentication flow or the direct federated authentication API, when the provider's response names the one account that holds the link, then the account is synced before the sign-in completes.
- **AC5.2:** Given a registration or onboarding flow that rejects existing users, when the federated identity is already linked to a user, then that user is not synced.
- **AC5.3:** Given a registration or onboarding flow that allows an existing user, when the flow completes as that user, then the user is synced and the pending identity is cleared.
- **AC5.4:** Given a deferred sync, when the account is synced, then the pending identity is cleared from the provider's state, and a later authentication does not sync it again.
- **AC5.5:** Given a connection whose attributes mode or groups and roles mode is `session_only`, when a user signs in through the direct federated authentication API, then nothing from that mode is stored and the response carries no attributes, groups, roles, or permissions. Mapped permissions, and the mapped groups or roles of a declarative-only store, are dropped there in every mode.
- **AC5.6:** Given a locked or suspended account that holds the link, or one the application does not allow as a subject, when its user signs in through the default authentication provider, then the sign-in is refused and the account is not synced.
- **AC5.7:** Given an SSO session saved after a federated sign-in, when a later sign-in reuses it, then the saved session values apply and the sync does not run.

### R6. Validate and persist the modes

**Requirement:** The modes are part of the connection, are validated, and have defaults.

**Acceptance criteria:**

- **AC6.1:** Given a connection with no sync configuration, when a user signs in, then attributes follow `override_received` and groups and roles follow `no_sync`.
- **AC6.2:** Given a connection with `override_all` for attributes, `override_received` for groups and roles, or an unknown mode, when it is saved, then the request is rejected.
- **AC6.3:** Given a declarative connection file with an unsupported mode, when the server starts, then it fails to start.
- **AC6.4:** Given a connection saved with sync modes, when it is read back through the API, then the modes are returned.

### R7. Keep logs free of personal data

**Requirement:** The sync logs what it skipped and why, never the values.

**Acceptance criteria:**

- **AC7.1:** Given an attribute the sync skips, when it is logged, then the log names the attribute and the reason, and holds neither the value nor the unmasked account ID.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-16 | Initial specification, written from the implemented sync. |
| 0.2 | 2026-12-22 | Added the checks that run before the sync, token values per mode, cleared verification, SSO reuse, wallet sign-ins, session role filtering, and the flow builder warning. Corrected what `session_only` stores and keeps, and the read-only and declarative-only cases. Recorded sync times as out of scope. |
