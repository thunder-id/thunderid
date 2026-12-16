# Federated Account Sync Specification

- **Status:** Draft
- **Version:** 0.1
- **Related documents:** Federated entity authorization specification [../federated-entity-authorization/spec.md](../federated-entity-authorization/spec.md), which defines the authorization mapping this specification applies; federated sync issue [#5741](https://github.com/thunder-id/thunderid/issues/5741) (closed); design discussion [#5902](https://github.com/thunder-id/thunderid/discussions/5902); user guide [Add an OIDC provider, Sync](../../docs/content/guides/identity-providers/add-oidc-provider.mdx); connection API [api/connections.yaml](../../api/connections.yaml). Threat model: not yet written.

## Summary

A federated sign-in carries data the provider owns: attributes, and values that decide group and role membership. Without a rule for what the sign-in does to the local account, that data goes stale after the account is created, or an administrator has to reconcile it by hand.

Federated account sync is that rule. Each connection sets two modes: how the account's attributes follow the provider, and how its groups and roles follow the provider's authorization mapping. On every federated sign-in that settles the account holding the sign-in's link, the sync either writes the provider's data to the account, applies it to the session and the issued tokens without storing it, or leaves the account alone.

This specification covers the sync: its modes, when it runs, which account it writes to, what it writes, and how it fails. It does not define the authorization mapping that resolves groups, roles, and permissions from the provider's claims, or how a mapping is applied at token issuance and token exchange. The [federated entity authorization specification](../federated-entity-authorization/spec.md) owns both. It also does not define account linking, which records the link the sync relies on.

The governing design decision is that sync only ever writes to an account that holds the sign-in's link, and never to one a flow merely signed in.

## Architecture

- **Connection.** The identity provider (connection) holds the sync modes under its attribute configuration, next to the attribute mappings, account linking, and authorization mapping. Saving a connection validates the modes.
- **Authentication provider manager.** After a federated provider verifies a sign-in, the manager decides whether to run the sync now or defer it, and runs it through the federated sync service. It carries a deferred sign-in as the pending identity on the sign-in's provider state until an account is settled.
- **Federated sync service.** Owns the sync: it resolves the mapping, checks the account holds the link, and applies the attribute and the group and role modes. It reads and writes accounts through the entity provider, the entity type service, the group service, and the role assignment service.
- **Flow executors.** The authentication, account linking, resolve user, and provisioning executors decide when an account is settled and signal it to the manager by authenticating the account by its ID. Registration and onboarding flows ask the manager to defer. Provisioning stores the provider's attributes when a sign-in creates the account.

The sync reuses the existing seams. It adds no new endpoint, table, or executor.

## Detailed design

### Sync modes

A connection holds one mode for attributes and one for groups and roles. An unset mode takes its default.

| Setting | Mode | Behavior |
|---|---|---|
| Attributes | `override_received` (default) | The attributes the connection maps, for the user type the connection resolves, overwrite the account's values when the provider sends them. Other attributes are kept. |
| Attributes | `no_sync` | The provider's attributes are stored when a sign-in creates the account, and not updated after. |
| Attributes | `session_only` | The mapped attributes apply to the session and the issued tokens and are not stored. When a sign-in creates the account, only the attributes its user type or the flow's provisioning step requires, and the values the user entered in the flow, are stored. |
| Groups and roles | `no_sync` (default) | The groups and roles the authorization mapping resolves are assigned when a sign-in creates the account, and not updated after. |
| Groups and roles | `override_all` | The account's direct groups and roles are matched to what the mapping resolves, removals included. |
| Groups and roles | `session_only` | The resolved groups and roles apply to the session and tokens and are not assigned to the account. |

`override_received` is valid for attributes only, and `override_all` for groups and roles only. Saving a connection with a mode its setting doesn't support, or an unknown mode, is rejected. The sync modes are configuration of the connection, so a declarative connection carries them in its file and the server checks them when it starts.

The modes are independent. A connection can keep attributes session only and still replace the stored groups and roles.

### When the sync runs

The sync runs on a federated sign-in that settles the one account holding the sign-in's link to the connection. An account is settled when:

- the provider's response names the one account that holds the link;
- the user picks an account, when several hold the link;
- the user verifies a candidate account and the link is recorded to it;
- the sign-in creates the account; or
- a registration flow completes as an existing account.

In every flow type except registration and user onboarding, and in the direct federated authentication API, the manager runs the sync as soon as the provider's response names the account. That is before the executor's own checks on the sign-in, so a sign-in that fails one afterwards has already written to the account. In a registration or onboarding flow it defers: the manager keeps the verified identity as the pending identity on the provider's state, and runs the sync when the flow authenticates the account by its ID. That is after the provisioning step's existing-user rules, so a registration that rejects existing users never changes one. The account picker, account linking, and provisioning settle an account the same way. A synced identity is cleared from the provider's state.

When a sign-in creates the account, the flow marks the authentication as created. The sync then never overwrites attributes and only adds groups and roles (see *Groups and roles*).

The sync is a separate write after the link. When account linking records a link and the sync that follows fails, the sign-in fails and the link is kept, so the next sign-in goes straight to the account and syncs it again.

### The account the sync writes to

The sync writes only to an account that holds the sign-in's link, meaning the account named by the sign-in is among the accounts the entity provider reports for the connection and the provider's subject. A subject is unique only within its connection, so both parts identify the link.

- An account that is signed in but doesn't hold the link isn't changed, and the sync reports that it didn't run. The pending identity stays on the provider's state for a later step to settle.
- When no entity provider is available, or it is disabled, there is no stored account. No account is read or written, and the mapped groups, roles, and permissions go to the session. The mapped attributes go to the session only under the `session_only` attributes mode and when the entity type service is available.
- Any other entity provider failure is a server error.

Groups and roles are synced for app and agent accounts too, and under `override_all` for a read-only account, since only attributes are skipped for those. A sign-in that creates an agent never signs it in, so its identity stays pending and is never synced. The sync takes the account's ID, category, type, and organization unit from the stored account, not from the sign-in. The mapping profile still comes from the connection's user type resolution over the claims, whatever type the account has, as it does for the sign-in.

### Attributes

Only user accounts have attributes synced, and only when the entity type service is available. The sync works on the *candidate attributes*: the local attributes whose connection mapping finds its external attribute in the claims, kept to the non-credential attributes of the account's user type. It leaves out the subject and the claims that describe the token. Each received value is converted to the attribute's type. A value of the wrong shape is skipped and logged, a null or empty string is skipped, and a single value received for a list attribute is stored as a one-item list.

- **`session_only`** returns the candidates as the session's attributes and stores nothing. A mapped attribute's value from the provider wins over the stored one in the session and the tokens. A claim with the same name as a local attribute but no mapping isn't one of the sync's session attributes. Whether such a claim can still reach a token through the sign-in's stored external identity is not verified.
- **`override_received`** writes the candidates whose value differs from the stored one, on top of the stored profile, and keeps every other attribute. It writes nothing for an account the sign-in just created, since provisioning stored the received values with it, for a read-only (declarative) account, or for an account without a store.
- **`no_sync`** writes nothing after the account is created.

The write goes through the user type's rules, with the runtime's authority, since a sign-in has no caller allowed to write the account. When the account refuses the whole set because a value fails the schema or is held by another user, the sync tries each changed attribute on its own and leaves out only the values the account can't take, logging each without the value. When a sign-in creates the account, such a value fails the sign-in instead. That check is provisioning's, not the sync's. A failure to write that is not a schema or conflict refusal is a server error.

The sync updates only attributes with an explicit mapping. A claim with the same name as a local attribute and no mapping is stored when a sign-in creates the account, by provisioning, and isn't updated after. Under `session_only` attributes, provisioning stores such a claim only when the user type or the provisioning step requires the attribute. It never changes the subject, credentials, or the account's linked identities.

### Groups and roles

The mapping that resolves the groups, roles, and permissions is the authorization mapping defined by the federated entity authorization specification. The sync takes its result: the resolved groups and roles, the targets a direct mapping name matched more than once (*ambiguous*), whether the mapping has a group target and whether it has a role target, and the permissions.

**Permissions** are always granted for the session only, in every mode.

**Where the groups and roles go.** The mapped groups go to the session, and are not written to the account, when the groups mode is `session_only`, when there is no stored account, or when the group store is declarative-only. The mapped roles follow the same rule with the role store. Groups and roles are decided separately, so a declarative-only role store doesn't change how groups are written. The session's groups carry each group's ancestors when an account is stored, as a direct assignment does.

**When the account is written.**

- **Creation.** When a sign-in creates the account, and the mode isn't `session_only`, the sync adds the mapped groups and roles. It only adds, so it never removes what the provisioning step assigned in the same flow. Groups and roles that no longer exist, or lie outside the account's organization units, are skipped. A mapping that can't be fully resolved doesn't fail a creation: the sync adds what the rest of the mapping resolves.
- **Later sign-ins, `no_sync`.** The assignments are not re-evaluated, so a later administrative change stands.
- **Later sign-ins, `override_all`.** The account's direct groups are set to what the mapping resolves, but only when the mapping has a group target, and its direct roles in the account's organization unit only when it has a role target. The sync adds the missing ones and removes the direct ones the mapping no longer lists. The following are kept, since the sync can't or shouldn't remove them:
  - a group or role the mapping matched ambiguously by name;
  - a group membership a control plane deployed, or a declarative group's listing;
  - a role assignment a sharing policy mandates, a control plane deployed, or whose role is no longer shared with the unit;
  - a group or role that no longer exists.

  A removal goes through the same removal path as removing the membership in the Console, with the runtime's authority since a sign-in has no caller allowed to make it.
- **Groups and roles the flow's provisioning step assigned.** They are assigned at creation. Under `override_all` they are removed on the next sign-in unless the mapping also resolves them, for each target kind the mapping has.

**Unresolved mappings.** When the mapping couldn't be fully resolved, for example because a direct lookup failed, a returning `override_all` sign-in fails before anything is written if the sync would replace the stored groups or roles with a partial result: the mapping has a group target and the groups are written to the account, or it has a role target and the roles are. The failure is the sync failure when a lookup is refused, and a server error when it fails. The unresolved lookup is not tracked per target kind, so a failed group lookup still fails the sign-in when the mapping also has a role target and the roles are stored. A partial mapping then would remove assignments the provider still grants. Otherwise the partial mapping only grants less, so the sync continues with what resolved, and logs a warning. A target kind whose store is declarative-only goes to the session, and doesn't count towards the failure on its own.

### Failure handling

- A refusal from a group or role read or write, or from the mapping lookup, fails the sign-in with the sync failure, error code `AUTHN-SYNC-1001`. Any other failure of those is a server error. The manager maps the sync failure to its own error, `AUTHN-MGR-1015`, and keeps a server error as a server error. A flow reports the first as `FET-1120`, and the direct federated authentication API as `AUTHN-FED-1002`.
- An attribute write the account refuses because a value fails the schema or is held by another user is skipped, not failed (see *Attributes*). Any other attribute write failure is a server error.
- The sync writes in a fixed order: attributes, then groups, then roles.
- The sync is not atomic. The attribute, group, and role writes made before a failure stay. The next successful sign-in brings the account in line under `override_received` and `override_all`. Under `no_sync`, groups and roles that couldn't be added when the account was created are not added later, so an administrator assigns them.
- A sync that finds an account it can't settle, such as one that doesn't hold the link, is not a failure and writes nothing.
- The sync never logs an attribute value, since it may hold personal data. Account IDs are masked in logs.

### Sessions and refresh

What the sync keeps to the session travels with the sign-in as session values: the attributes, the groups with their ancestors, the roles, and the permissions. In a flow they are written to the flow's runtime data and into the issued tokens as the application's configuration allows. The direct federated authentication API (the `/auth/oauth/{google,github,standard}/finish` endpoints) doesn't carry them. Its assertion holds only the subject, the user type, the organization unit, and the assurance, and never any attributes, groups, roles, or permissions. So through that API the sync applies its stored writes only. The `session_only` modes, the mapped groups or roles of a declarative-only store, and the mapped permissions have no effect there: they are computed and dropped, and nothing reports it. Supporting them would mean carrying the values from that API to token exchange, where its assertion can be redeemed; that is out of scope for this specification.

A refresh token issued from the federated sign-in carries the session's groups and roles forward, and re-checks the scopes against them and the permissions they grant, at renewal. That behavior is defined by the federated entity authorization specification, not here. The sync's part is only that `session_only` groups and roles, and the permissions, are available to carry forward, and that no stored assignment exists for the renewal to find.

### Configuration

The modes are part of the connection's attribute configuration, under `sync`.

| Key | Values | Default |
|---|---|---|
| `attributeConfiguration.sync.attributes` | `no_sync`, `session_only`, `override_received` | `override_received` |
| `attributeConfiguration.sync.groupsAndRoles` | `no_sync`, `session_only`, `override_all` | `no_sync` |

Both are connection-level and apply to every user type the connection resolves. There is no deployment-level setting. In a declarative connection file they are `sync.attributes` and `sync.groupsAndRoles` under `attribute_configuration`.

### API

The connection API (`api/connections.yaml`) accepts and returns `attributeConfiguration.sync` on every connection type that carries an attribute configuration. A mode the setting doesn't support is rejected with the connection's attribute configuration error. The sync adds no endpoint of its own.

### UI

The Console connection page shows an Attributes sync and a Groups and roles sync selector under **Sync**, with each mode described in the user guide. The Console shows no sync result for an account, and no sync time.

## Requirements

### R1. Choose how attributes follow the provider

**Requirement:** An administrator sets, per connection, whether the account's attributes are overwritten by the provider, set once, or kept to the session.

**Acceptance criteria:**

- **AC1.1:** Given a connection with the default attributes mode, when a returning user signs in and the provider sends a different value for a mapped attribute, then the account holds the new value and its other attributes are unchanged.
- **AC1.2:** Given a connection whose attributes mode is `no_sync`, when a returning user signs in and the provider sends a different value, then the account is unchanged.
- **AC1.3:** Given a connection whose attributes mode is `session_only`, when a user signs in through a flow, then the mapped attributes appear in the session and tokens and the account's stored attributes are unchanged. When the sign-in creates the account, only the attributes its user type or the provisioning step requires, and the values the user entered in the flow, are stored. The direct federated authentication API is covered by AC5.5.
- **AC1.4:** Given a claim with the same name as a local attribute and no mapping, when a returning user signs in under `override_received`, then the attribute is not updated. When a sign-in creates the account, then provisioning stores it.
- **AC1.5:** Given a received value that breaks the user type's rules, or is held by another user, when a returning user signs in under `override_received`, then that value is skipped and the other values are written.
- **AC1.6:** Given a received value of the wrong shape for the attribute, when the sync runs, then the value is skipped.
- **AC1.7:** Given a read-only (declarative) account that holds the link, when it signs in under `override_received`, then its attributes are not written.
- **AC1.8:** Given a sync of any mode, when it runs, then the subject, the credentials, and the account's linked identities are not changed.
- **AC1.9:** Given a sign-in that creates the account, when the sync runs, then it writes no attribute.

### R2. Choose how groups and roles follow the provider

**Requirement:** An administrator sets, per connection, whether the account's groups and roles are only assigned at creation, matched to the mapping on every sign-in, or kept to the session.

**Acceptance criteria:**

- **AC2.1:** Given a connection whose groups and roles mode isn't `session_only`, when a sign-in creates the account, then the mapped groups and roles are assigned to it alongside the provisioning step's fixed lists, and none of those fixed assignments is removed.
- **AC2.2:** Given a connection whose groups and roles mode is `no_sync`, when a returning user signs in, then the account's groups and roles are not re-evaluated, so a later administrative change stands.
- **AC2.3:** Given a connection whose groups and roles mode is `override_all`, when a returning user signs in, then the account's direct groups match the mapping when it has a group target, and its direct roles match the mapping when it has a role target, except the memberships the sync keeps (see *Groups and roles*).
- **AC2.4:** Given a mapping with only a group target under `override_all`, when a returning user signs in, then the account's roles are unchanged.
- **AC2.5:** Given a connection whose groups and roles mode is `session_only`, when a user signs in through a flow, then the mapped groups and roles appear in the tokens and authorization decisions without being stored. The direct federated authentication API is covered by AC5.5.
- **AC2.6:** Given a declarative-only group store, when a user signs in in any mode, then the mapped groups apply to the session only. The same holds for the mapped roles and a declarative-only role store, independently of the groups.
- **AC2.7:** Given a mapping that matched a name to more than one group or role, when a returning user signs in under `override_all`, then an existing membership in them is kept.
- **AC2.8:** Given a group membership a control plane deployed, a declarative group's listing, or a role assignment a sharing policy mandates, when a returning user signs in under `override_all` and the mapping no longer lists it, then it is kept and the sign-in continues.
- **AC2.9:** Given mapped permissions, when a user signs in in any mode, then they are granted for the session and not stored.
- **AC2.10:** Given a mapped group or role that no longer exists or lies outside the account's organization units, when the sync adds it, then it is skipped.

### R3. Fail rather than remove access the provider still grants

**Requirement:** An `override_all` sync that can't resolve the mapping fully must not remove the groups or roles that mapping would have kept.

**Acceptance criteria:**

- **AC3.1:** Given an `override_all` connection whose mapping has a group or role target that can't be fully resolved for a stored kind, when a returning user signs in, then the sign-in fails and no attribute, group, or role is written. It fails with the sync failure when a lookup is refused, and with a server error when it fails.
- **AC3.2:** Given the same mapping, when the sign-in creates the account, then it doesn't fail and the groups and roles the rest of the mapping resolves are added.
- **AC3.3:** Given a mapping that can't be fully resolved under `no_sync` or `session_only`, when a user signs in, then the sign-in continues with the targets that resolved.
- **AC3.4:** Given an `override_all` mapping that can't be fully resolved, with a group target and a declarative-only group store and a role target and a stored role store, when a returning user signs in, then the sign-in fails.
- **AC3.5:** Given a group or role read or write that the account's store refuses during the sync, when a user signs in, then the sign-in fails with the sync failure and the attribute and group writes made before it stay.

### R4. Sync only the account that holds the link

**Requirement:** A sync never changes an account that does not hold the sign-in's link.

**Acceptance criteria:**

- **AC4.1:** Given an account that is signed in but doesn't hold the link to the connection and subject, when the sync runs for it, then nothing is written and the pending identity is kept.
- **AC4.2:** Given an identity linked to more than one account, when the user picks one, then only that account is synced.
- **AC4.3:** Given an account linking flow, when the user verifies a candidate and the link is recorded, then the account is synced after the link, and a sync that fails fails the sign-in and keeps the link.
- **AC4.4:** Given a connection with no entity provider, or a disabled one, when a user signs in, then no account is read or written and the mapped groups, roles, and permissions apply to the session. The mapped attributes apply to the session under `session_only` attributes.

### R5. Settle the sync at the right moment

**Requirement:** A sync runs when an account is settled, and a registration that rejects existing users never changes one.

**Acceptance criteria:**

- **AC5.1:** Given an authentication flow or the direct federated authentication API, when the provider's response names the one account that holds the link, then the account is synced before the sign-in completes.
- **AC5.2:** Given a registration or onboarding flow that rejects existing users, when the federated identity is already linked to a user, then that user is not synced.
- **AC5.3:** Given a registration or onboarding flow that allows an existing user, when the flow completes as that user, then the user is synced and the pending identity is cleared.
- **AC5.4:** Given a deferred sync, when the account is synced, then the pending identity is cleared from the provider's state and a later authentication doesn't sync it again.
- **AC5.5:** Given a connection whose attributes or groups and roles mode is `session_only`, when a user signs in through the direct federated authentication API, then nothing from that mode is stored and the response carries no attributes, groups, roles, or permissions.

### R6. Validate and persist the modes

**Requirement:** The modes are part of the connection, are validated, and have defaults.

**Acceptance criteria:**

- **AC6.1:** Given a connection with no sync configuration, when a user signs in, then attributes follow `override_received` and groups and roles follow `no_sync`.
- **AC6.2:** Given a connection saved with `override_all` for attributes, or `override_received` for groups and roles, or an unknown mode, when it is saved, then the request is rejected.
- **AC6.3:** Given a declarative connection file with an unsupported mode, when the server starts, then it doesn't start.
- **AC6.4:** Given a connection saved with sync modes, when it is read back through the API, then the modes are returned.

### R7. Keep logs free of personal data

**Requirement:** The sync logs what it skipped and why, never the values.

**Acceptance criteria:**

- **AC7.1:** Given an attribute the sync skips, when it is logged, then the log names the attribute and the reason and holds neither the value nor the unmasked account ID.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-16 | Initial specification, written from the implemented sync. |
