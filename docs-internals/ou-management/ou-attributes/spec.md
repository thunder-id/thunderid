# Organization Unit Attributes Specification

- **Status:** Draft
- **Version:** 0.2
- **Related documents:** [Issue #5465: Attribute supports for OUs](https://github.com/thunder-id/thunderid/issues/5465), [Issue #6213](https://github.com/thunder-id/thunderid/issues/6213), [Issue #6987](https://github.com/thunder-id/thunderid/issues/6987), [Issue #2645](https://github.com/thunder-id/thunderid/issues/2645), [Issue #2156](https://github.com/thunder-id/thunderid/issues/2156), [Issue #5638](https://github.com/thunder-id/thunderid/issues/5638), [Discussion #948: Entity model](https://github.com/thunder-id/thunderid/discussions/948)

## Summary

Organization units (OUs) in ThunderID store only a name, a handle, a description and a parent. An administrator has no way to keep business data on an organization, such as a registration number, a tier or a region. Users and agents get typed, validated attributes through entity types, but OUs don't. Organization data therefore can't be validated, made unique, filtered or released in tokens, and it ends up living outside ThunderID.

This feature adds **organization unit types** (OU types): attribute schemas that a parent OU defines for the OUs below it. An OU can be given one OU type and then stores attribute values validated against that type's schema. The type is optional: an OU without a type works as it does today and has no attributes. OUs with attributes can be created through the API, declarative files or an onboarding flow, read and set from flows, filtered and released in tokens.

The governing design decision is to reuse the entity model instead of building a second one. An OU with a type gets a backing entity in the existing `ENTITY` table, with category `ou` and the same ID as the OU. OU types are entity types with category `ou`. The existing schema engine, identifier index and display logic then work for OUs without a parallel implementation.

This specification covers the first phase (MVP). In this phase every attribute is public, not inherited, and editable by anyone who may update the OU. Later work is listed under [Future work](#future-work).

## Architecture

| Component | New or existing | Role |
|---|---|---|
| OU type service | New, `internal/outype` | Serves `/organization-unit-types`. Wraps the entity type service with category `ou` and holds the OU type rules and errors (`OUT-`). |
| Entity type service | Existing, extended | Stores and validates entity types, including those of category `ou`. |
| OU service | Existing, extended | Validates the type and attributes, then saves the OU and its backing entity in one transaction. |
| `OUEntityStore` interface | New, in `ou` | What the OU service needs from the backing entity: validate, create, get, update and delete. |
| OU entity store | New, `internal/outype` | Implements `OUEntityStore` using the entity type service and the entity service. It is wired at startup with `SetOUEntityStore`, which avoids an import cycle between `ou` and `entity`. |
| Entity service and store | Existing, extended | Stores the backing entity, checks its schema and unique values on write, and treats category `ou` as a typed category. |
| `OUTypeResolver` executor | New | Offers the OU types allowed under the chosen parent. |
| `OUExecutor` | Existing, extended | Reads the parent from the runtime data `ouId`, asks for the type's attributes and saves through the OU service. |
| OU attributes executor | New | Reads the attributes of an OU into the flow's runtime data, and sets them in flows that may change the OU. |
| Token builder | Existing, extended | Releases the selected OU attributes as top-level claims or under the `ou` claim. |
| Console | Existing, extended | OU type pages, type and attribute fields on OU pages, the onboarding launch and the token attribute picker. |

```mermaid
flowchart LR
    Admin["Administrator"]
    Console["Console"]
    TypesAPI["/organization-unit-types"]
    OUAPI["/organization-units"]
    Flow["Flows<br/>POST /flow/execute"]
    App["Application<br/>sign-in"]

    subgraph Core["ThunderID backend"]
        OTS["OU type service<br/>internal/outype"]
        ETS["Entity type service<br/>(category: ou)"]
        OUS["OU service"]
        IF["OUEntityStore<br/>interface"]
        AD["OU entity store<br/>internal/outype"]
        ES["Entity service"]
        TB["Token builder"]
    end

    subgraph ConfigDB["configdb"]
        ET[("ENTITY_TYPES")]
    end

    subgraph EntityDB["entitydb"]
        OUT[("ORGANIZATION_UNIT")]
        EN[("ENTITY")]
        EI[("ENTITY_IDENTIFIER")]
    end

    Admin --> Console
    Console --> TypesAPI
    Console --> OUAPI
    Console --> Flow
    TypesAPI --> OTS
    OTS --> ETS
    OUAPI --> OUS
    Flow --> OUS
    Flow --> IF
    OUS --> OUT
    OUS --> IF
    IF -.implemented by.-> AD
    AD --> ETS
    AD --> ES
    ETS --> ET
    ES --> EN
    ES --> EI
    App --> TB
    TB --> ES
```

`ORGANIZATION_UNIT` keeps the hierarchy and flow configuration and is unchanged. The backing entity holds only the type and the attribute values.

## Detailed design

### OU types

An OU type is an entity type with category `ou`. It has a handle, a display name, an owning OU and a schema. The schema supports what user types support today: string, number, boolean, `email`, `mobile`, nested objects, arrays, enums, `required`, `regex` and `unique`. OU types also support `searchable`, which marks an attribute that can be used in `GET /organization-units` filters.

```json
{
  "handle": "partner",
  "displayName": "Partner",
  "ouId": "<ID of the Acme OU>",
  "schema": {
    "registrationNo": { "type": "string", "required": true, "unique": true },
    "tier": { "type": "string", "enum": ["silver", "gold"], "searchable": true },
    "region": { "type": "string" }
  }
}
```

- The category constants are `providers.EntityCategoryOU` and `entitytype.TypeCategoryOU`, both with the value `ou`.
- The OU type service in `internal/outype` wraps the entity type service. OU-only rules, such as refusing credential attributes, live in the OU type service, and its errors use the `OUT-` prefix.
- OU types reject credential attributes with `OUT-1009`, because an OU entity can never sign in.
- OU types are exported and imported as the `ou_type` resource, declared in the `ou_types` resource folder, and deployed from the control plane like user and agent types. A declarative OU type is read only (`OUT-1010`), and a type deployed by the control plane can only be changed there (`OUT-1011`).
- An empty schema (`{}`) is allowed only for OU types. An OU of a type with an empty schema accepts no attributes: any attribute in the request is rejected with `OU-1031`.

**Ownership and the strict-ancestor rule.** An OU type is the set of rules a parent OU defines for the OUs below it. An OU can use a type only if the type's owner is a strict ancestor of that OU. The OU that owns a type can't use the type itself, so an OU never sets the rules for its own data. The built-in `default` type is the only exception: any OU can use it, including root OUs and the default OU itself.

The owner of an OU type can't be changed after the type is created. An update that changes `ouId` is rejected with `OUT-1013`. Otherwise, moving a type to a different owner could leave the OUs that already use it under an owner that isn't their strict ancestor. This differs from user and agent types, whose owner can be changed today.

**The built-in `default` type.** A type with the handle `default`, the display name "Default" and an empty schema is owned by the default OU and created at bootstrap. It is a type an administrator can pick, not a fallback: an OU created without a type has no type. A root OU has no ancestor to own a custom type for it, so a root OU can only have the `default` type or no type. The `default` type has no special delete protection, the same as the default user and agent types.

**Deletion.** An OU that owns OU types can't be deleted while those types exist (`ResourceTypeOUType`). An OU type can't be deleted while OUs use it.

**Schema changes.** Updating an OU type's schema doesn't revalidate existing OUs, in the same way as user types today. This includes removing an enum value, adding `required`, tightening a `regex` and changing an attribute's type. Each OU's stored values are checked against the new schema on its next update, and attributes the new schema no longer declares are removed at that point. Until then, reads and tokens return the stored values.

Two changes are checked when the schema is saved:

- Marking an attribute `unique` fails with `OUT-1012` when existing values clash.
- Marking an attribute `searchable` indexes the existing values so they can be filtered.

**Security:** OU types have their own resource type, `outype`, with the actions `outype:list`, `outype:create`, `outype:read`, `outype:update` and `outype:delete`. On the control plane they map to the `system:outype` permissions (`system:outype:view`, `system:outype:create`, `system:outype:update` and `system:outype:delete`), and on a data plane to the matching `org:outype` permissions.

### OU storage

An OU with a type has a backing entity with:

- `ID` equal to the OU's ID.
- `CATEGORY` set to `ou`.
- `TYPE` set to the OU type handle.
- `OU_ID` set to the OU itself.
- `PROJECT_ID` set to the OU's project.
- The attribute values in `ATTRIBUTES`.

An OU without a type has only its `ORGANIZATION_UNIT` row and no backing entity. Existing OUs therefore need no backfill, and existing clients keep working.

Creating an OU with a type follows **validate first, then write**. Nothing is written until the request and the attributes pass the checks that don't depend on stored values. Unique values are checked when the entity is written, inside the same transaction.

```mermaid
sequenceDiagram
    autonumber
    actor Admin as Administrator
    participant API as OU API
    participant OUS as OU service
    participant IF as OUEntityStore (interface)
    participant AD as OU entity store
    participant ETS as Entity type service
    participant ES as Entity service
    participant DB as entitydb

    Admin->>API: POST /organization-units<br/>(type, attributes)
    API->>OUS: CreateOrganizationUnit
    Note over OUS,ETS: 1. Validate, nothing is written
    OUS->>OUS: Type allowed under the parent?
    OUS->>IF: ValidateOUEntity(type, attributes)
    IF->>AD: Calls the store set at startup
    AD->>ETS: Attributes match the schema?
    alt validation failed
        AD-->>OUS: Error
        OUS-->>Admin: 400
    else validation passed
        Note over OUS,DB: 2. Save in one transaction
        OUS->>DB: INSERT ORGANIZATION_UNIT
        OUS->>IF: CreateOUEntity(ouID, project, type, attributes)
        IF->>AD: Calls the store
        AD->>ES: CreateEntity<br/>(ID = ouID, category = ou)
        ES->>DB: Check unique values, then<br/>INSERT ENTITY and ENTITY_IDENTIFIER
        alt save failed
            OUS->>DB: ROLLBACK
            OUS-->>Admin: 409 Conflict or 500
        else save succeeded
            OUS->>DB: COMMIT
            OUS-->>Admin: 201 Created<br/>(type, attributes)
        end
    end
```

- The OU store and the entity store share the entity database transactioner, and a nested transaction joins the outer one, so the OU row and its entity are committed or rolled back together.
- Omitted `attributes` are validated as an empty object (`{}`), so `required` attributes are still enforced. The existing validator returns success for empty input before it checks `required`, so the OU service normalizes the input before calling it.
- **Changing the type or attributes** through `PUT /organization-units/{id}`:
  - A `type` on an OU without one attaches the type and creates the backing entity.
  - A different `type` replaces the type and the attributes. The new attributes are validated against the new type.
  - `"type": null` removes the type and deletes the backing entity and its attributes.
  - An omitted `type` keeps the current type, so a client that doesn't send `type` never resets it.
  - The new values are validated before the update transaction. An update reads the backing entity and replaces only its type and attributes. The entity service locks the row while it writes.
- **Supplied IDs:** OU create and declarative files can supply an OU's ID. The ID is also the backing entity's ID, so a supplied ID that is already used by another entity (a user, an agent or an application) is rejected with `409` and `OU-1035`, before anything is written.
- Deleting an OU deletes its backing entity in the same transaction. Its `ENTITY_IDENTIFIER` rows are removed by the existing cascade. Deleting an OU without a type changes nothing else.
- **Uniqueness enforcement:** unique values are checked by the entity service when the entity is written, in the same way as for users and agents. The check doesn't use the entity service's `IdentifyEntity`, which is narrowed to the sign-in OU. A value already in use is rejected with `409` and `OU-1032`. See [Unique values and sign-in](#unique-values-and-sign-in) for how far that check reaches.
- **Known limitation:** two creates that use the same unique value at the same moment can both pass the check and both be stored. This matches the existing behavior for users and agents. See [Open questions](#open-questions).
- **Audit:** creating, updating and deleting OU attributes emits audit events. OU type changes already emit `ou_type.create`, `ou_type.update` and `ou_type.delete`.

### OU entities in the entity model

[Discussion #948](https://github.com/thunder-id/thunderid/discussions/948) defines an entity as the directory record that holds all identity-related aspects, with the categories user, app and agent, and notes that a subject or an actor is always an entity. This feature adds a fourth category, `ou`.

An OU entity holds the attributes of an OU and is **never a subject or an actor**: it has no credentials, can't sign in and can't be a group member. After this change every subject and actor is still an entity, but not every entity is a subject or an actor.

To keep that boundary safe:

- OU types reject credential attributes.
- OU entities are rejected as group members and in authentication paths, so a sign-in never resolves to an OU.
- The entity service treats `ou` as a typed category: it validates an OU entity's attributes against its OU type and drops undeclared attributes on update, as it does for users and agents.

### Unique values and sign-in

Attributes marked `unique` are indexed in `ENTITY_IDENTIFIER` under their plain names, as for users and agents. Identifier values are not prefixed.

For now, uniqueness spans every category, as it does for users, agents and applications today. An OU can't take a unique value that a user or an agent already holds under the same attribute name, and the reverse. Scoping uniqueness to a category is tracked in [#5638](https://github.com/thunder-id/thunderid/issues/5638). It is on hold, because sign-in can't choose a category: if a user and an agent could share a unique value, a sign-in with that value would be ambiguous. When #5638 is decided, OU entities follow the same rule as the other categories.

### Moving an OU

Changing an OU's parent through `PUT /organization-units/{id}` can break the strict-ancestor rule. Before the move, the OU service checks that:

- The OU's own type is still owned by a strict ancestor at the new position.
- The types of all descendant OUs are still owned by strict ancestors at their new positions.
- The caller has permission on the destination parent.

An OU of the `default` type, or with no type, always passes the type checks.

If a check fails, the move is refused with `OU-1034` and nothing changes. The administrator must reassign the affected types first.

### OU attributes in flows

**OU onboarding flow.** OUs can be created through an `ADMINISTRATION` flow, run through the existing `POST /flow/execute`. It follows the agent onboarding pattern, because `USER_ONBOARDING` and `REGISTRATION` flows require provisioning and a `UserTypeResolver`, which don't fit creating an OU.

```mermaid
flowchart TD
    Start([Start]) --> P["PermissionValidator<br/>requiredScopes: ou:create"]
    P --> R["OUResolverExecutor<br/>admin picks the parent OU<br/>(saves ouId)"]
    R --> T["OUTypeResolver (new)<br/>offers the types allowed<br/>under the parent"]
    T --> O["OUExecutor (extended)<br/>name, handle and the type's attributes<br/>creates the OU through the OU service"]
    O --> Q{"Create the first<br/>OU admin?"}
    Q -- Yes --> V["Provisioning<br/>create user, assignRole"]
    Q -- No --> End([End])
    V --> End
```

- The flow's required scopes are the OU create permissions (`system:ou:create` on the control plane, `org:ou:create` on a data plane), as for agent onboarding.
- An OU onboarded on a data plane takes the parent's project (the flow's project when the parent is the system OU) and stays owned by the data plane. It is not synced to the control plane.
- The all-in-one Console's "Create organization unit" action launches this flow, as it does for agent onboarding. The control plane Console creates OUs directly with a form. The direct `POST /organization-units` API remains available.

**Reading and setting OU attributes.** Flows can already read and update the attributes of the user or agent they act on, through the entity provider. The OU attributes executor does the same for an OU, through the `OUEntityStore`:

- **Read:** it loads the attributes of the OU in the runtime data `ouId` (or a configured OU) into the runtime data, so later steps use them as `{{ctx(<key>)}}` placeholders. Example: route a sign-in by the user's OU `region`.
- **Set:** it updates the OU's attributes with values collected in the flow. It is allowed only in `ADMINISTRATION` flows, or after a permission check on the OU, so a self-service flow can't change organization data.
- Values are validated against the OU type's schema, with the same errors as the API.
- The executor is registered in the executor catalog so the control plane can validate flows that use it.

### Filtering

`GET /organization-units` accepts filters on the OU type and on attributes marked `searchable`:

```
GET /organization-units?filter=type eq "partner"
GET /organization-units?filter=attributes.tier eq "gold"
```

Creating many OUs at once uses the existing declarative and import support: OU type and attributes are part of the OU resource in YAML import and export, declarative files and control plane deployments. There is no separate bulk import endpoint.

### Token claims

Applications choose, per token (ID token, user access token and userinfo), which attributes of the signed-in user's OU to release. Each attribute is released either as a top-level claim (`flat`) or under the fixed `ou` claim (`nested`):

```json
"idToken":     { "userAttributes": ["email"], "ouAttributes": { "region": "flat", "tier": "nested" } },
"accessToken": { "userConfig": { "attributes": ["email"], "ouAttributes": { "tier": "nested" } } },
"userInfo":    { "userAttributes": ["email"], "ouAttributes": { "region": "flat" } }
```

Resulting ID token claims:

```json
{ "sub": "...", "email": "alice@acme.com", "region": "EU", "ou": { "tier": "gold" } }
```

```mermaid
sequenceDiagram
    autonumber
    participant App as Application
    participant TB as Token builder
    participant ES as Entity service

    App->>TB: Token request<br/>(user signed in)
    TB->>ES: Get the backing entity<br/>of the user's OU
    ES-->>TB: type, attributes
    TB->>TB: Keep only the attributes<br/>selected for this token
    TB->>TB: flat: top-level claims<br/>nested: under the "ou" claim
    TB-->>App: Token with OU attribute claims
```

- OU attributes are released only when an application selects them for that token. A user whose OU has no type gets no OU attribute claims.
- A flat claim name that clashes with a user or standard claim is rejected when the application is saved, with `APP-1071`.
- The `ou` claim name is reserved for nested OU attributes. When a token releases any nested OU attribute, an application that also releases a user attribute named `ou` or a flat OU attribute named `ou` in the same token is rejected with `APP-1071`.

### Data model

No new tables and no schema changes. The OU and its backing entity are linked by sharing the same ID.

```mermaid
erDiagram
    ORGANIZATION_UNIT ||--o| ENTITY : "same ID, only with a type"
    ENTITY ||--o{ ENTITY_IDENTIFIER : "FK, ON DELETE CASCADE"
    ENTITY_TYPES ||--o{ ENTITY : "HANDLE + CATEGORY, no FK"

    ORGANIZATION_UNIT {
        string DEPLOYMENT_ID PK
        string OU_ID PK
        string PARENT_ID
        string HANDLE
        string NAME
        string PROJECT_ID
    }
    ENTITY {
        string DEPLOYMENT_ID PK
        string ID PK "same as the OU ID"
        string CATEGORY "ou"
        string TYPE "type handle, e.g. partner"
        string OU_ID "the OU itself"
        string PROJECT_ID "the OU's project"
        json ATTRIBUTES "e.g. registrationNo, tier"
    }
    ENTITY_IDENTIFIER {
        string DEPLOYMENT_ID PK
        string ENTITY_ID PK
        string NAME PK "e.g. registrationNo"
        string VALUE PK "e.g. REG-123"
    }
    ENTITY_TYPES {
        string DEPLOYMENT_ID PK
        string ID PK
        string CATEGORY "ou"
        string HANDLE "e.g. partner"
        string OU_ID "owner OU"
        json SCHEMA_DEF
    }
```

- `ORGANIZATION_UNIT` and `ENTITY` are both in entitydb, so one transaction covers both writes.
- `ENTITY_TYPES` is in configdb, so the type is matched by handle and category, not by a foreign key.
- `ENTITY.CATEGORY` and `ENTITY_TYPES.CATEGORY` are `VARCHAR(50)` columns with no value constraint, so the `ou` category needs no schema change.
- Deleting a backing entity removes its `ENTITY_IDENTIFIER` rows through the existing cascade.

### API

**OU types.** `/organization-unit-types` provides the same operations as `/user-types` and `/agent-types`, with the `outype` permissions:

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/organization-unit-types` | List OU types |
| `POST` | `/organization-unit-types` | Create an OU type |
| `GET` | `/organization-unit-types/{id}` | Get an OU type |
| `PUT` | `/organization-unit-types/{id}` | Update an OU type |
| `DELETE` | `/organization-unit-types/{id}` | Delete an OU type |

**Organization units.** `POST /organization-units`, `GET` and `PUT /organization-units/{id}`, and `GET` and `PUT /organization-units/tree/{path}` accept and return `type` and `attributes`, with the existing OU permissions:

```json
{
  "handle": "partner-a",
  "name": "Partner A",
  "parent": "<ID of the Acme OU>",
  "type": "partner",
  "attributes": { "registrationNo": "REG-123", "tier": "gold", "region": "EU" }
}
```

- `type` is the OU type handle. It is optional: an OU created without it has no type and no attributes, and `GET` omits `type` and `attributes` for it.
- On update, an omitted `type` keeps the current type, and `"type": null` removes it, as described in [OU storage](#ou-storage).
- `attributes` are validated against the type's schema. `attributes` without a type are rejected with `OU-1031`.

`GET /organization-units` gains the `filter` parameter described in [Filtering](#filtering).

**Errors.**

| Code | When |
|---|---|
| `OU-1030` | No OU type has the given handle |
| `OU-1031` | Attributes don't match the type's schema |
| `OU-1032` | A unique attribute value is already in use |
| `OU-1033` | The type isn't allowed under this parent |
| `OU-1034` | Moving the OU would put it, or a descendant, under a parent where its type isn't allowed |
| `OU-1035` | A supplied OU ID is already used by another entity |
| `OUT-1012` | Making an attribute unique fails because existing values clash |
| `OUT-1013` | An update tries to change an OU type's owner |
| `APP-1071` | A flat OU attribute claim clashes with a user or standard claim |

The codes start at `OU-1030` because `OU-1029` is the include-all error. `OU-1030` to `OU-1033` are in use. The other codes are the next free numbers when this version was written. Each is confirmed against the codes in use when it is implemented, and this table is updated if it changes.

### UI

- **Organization unit types:** list and editor pages, matching the user type pages.
- **Organization unit pages:** an optional type field and an attributes form generated from the type's schema.
- **Create organization unit:** launches the OU onboarding flow in the all-in-one Console, and opens a form in the control plane Console.
- **Application token settings:** the OU attribute picker per token, with a flat or nested choice per attribute.

### Configuration

| Key | Level | Purpose |
|---|---|---|
| `flow.organizationOnboardingFlow.defaultHandle` | Server | The default flow the Console launches to create an OU |

## Requirements

### R1. Define OU types

**Requirement:** As an administrator, I can define OU types with an attribute schema.

**Acceptance criteria:**

- **AC1.1:** Given a valid schema, when I create an OU type, then it is stored with category `ou` and returned by `GET /organization-unit-types`.
- **AC1.2:** Given a caller without the `outype` create permission, when they create an OU type, then the request is rejected.
- **AC1.3:** Given a schema with a credential attribute, when I create an OU type, then the request fails with `OUT-1009`.
- **AC1.4:** Given a fresh deployment, when the server starts, then the `default` type exists, has an empty schema and is owned by the default OU.
- **AC1.5:** Given an OU of the `default` type, when I send any attribute for it, then the request fails with `OU-1031`.
- **AC1.6:** Given an OU type in a declarative file or deployed by the control plane, when I update it through the API, then the request fails with `OUT-1010` or `OUT-1011`.

### R2. Protect OU types from unsafe changes

**Requirement:** OU types can't be deleted while in use, their owner can't be changed, and an attribute can't be made unique while existing values clash.

**Acceptance criteria:**

- **AC2.1:** Given an OU that owns an OU type, when I delete the OU, then the deletion is blocked.
- **AC2.2:** Given an OU type used by an OU, when I delete the type, then the deletion is blocked.
- **AC2.3:** Given existing OUs with duplicate values for an attribute, when I mark that attribute `unique`, then the update fails with `OUT-1012`.
- **AC2.4:** Given an OU whose `tier` is `silver`, when I remove `silver` from the type's enum, then the schema update succeeds, and the OU's next update fails with `OU-1031` unless it sets a valid `tier`.
- **AC2.5:** Given an OU type, when I update it with a different `ouId`, then the update fails with `OUT-1013` and the owner is unchanged.

### R3. Store attributes on an OU

**Requirement:** As an administrator, I can give an OU a type and set its attribute values, change the type, or remove it.

**Acceptance criteria:**

- **AC3.1:** Given a type and valid attributes, when I create an OU, then the OU and its backing entity are stored, and `GET /organization-units/{id}` returns the type and attributes.
- **AC3.2:** Given no type in the request, when I create an OU, then only the OU is stored, it has no type, and `GET` returns no `type` or `attributes`.
- **AC3.3:** Given attributes that fail the schema, when I create an OU, then the request fails with `OU-1031` and no OU row or entity is stored.
- **AC3.4:** Given a type handle that doesn't exist, when I create an OU with it, then the request fails with `OU-1030`.
- **AC3.5:** Given a custom type whose owner isn't a strict ancestor of the new OU, when I create the OU with it, then the request fails with `OU-1033`.
- **AC3.6:** Given a unique value already held by another entity under the same attribute name, when I create an OU with it, then the request fails with `OU-1032` and nothing is stored.
- **AC3.7:** Given a root OU, when I create it with a custom type, then the request fails with `OU-1033`.
- **AC3.8:** Given the `partner` type with a required `registrationNo`, when I create a `partner` OU without `attributes`, then the request fails with `OU-1031`.
- **AC3.9:** Given an OU of the `partner` type, when I update it without `type`, then it keeps the `partner` type.
- **AC3.10:** Given an OU without a type, when I update it with a type and valid attributes, then the backing entity is created.
- **AC3.11:** Given an OU with a type, when I update it with `"type": null`, then the type and attributes are removed.
- **AC3.12:** Given a supplied ID that a user already has, when I create an OU with that ID, then the request fails with `OU-1035` and nothing is stored.

### R4. Keep OU entities out of identity paths

**Requirement:** An OU entity is never treated as a subject or an actor.

**Acceptance criteria:**

- **AC4.1:** Given an OU entity, when a sign-in looks up an identifier, then the OU entity is never resolved as the signed-in entity.
- **AC4.2:** Given an OU entity, when it is added to a group, then the request is rejected.

### R5. Move OUs safely

**Requirement:** Moving an OU never puts it or its descendants under a parent where their type isn't allowed.

**Acceptance criteria:**

- **AC5.1:** Given a move that breaks the strict-ancestor rule for the OU or a descendant, when I update the OU's parent, then the request fails with `OU-1034` and nothing changes.
- **AC5.2:** Given a move that keeps every type allowed, when I update the OU's parent, then the move succeeds.

### R6. Use OU attributes in flows

**Requirement:** As an administrator, I can create an OU with its type and attributes, and optionally its first administrator, through the OU onboarding flow. Flows can read the attributes of an OU, and administration flows can set them.

**Acceptance criteria:**

- **AC6.1:** Given a chosen parent, when the flow reaches the type step, then only the types allowed under that parent are offered.
- **AC6.2:** Given the default flow, when I complete it, then the OU is created under the chosen parent with the chosen type and attributes.
- **AC6.3:** Given I choose to create the first OU admin, when the flow completes, then the user is created and assigned their role.
- **AC6.4:** Given a caller without the OU create permission, when they start the flow, then it is rejected at the first step.
- **AC6.5:** Given a flow with the OU attributes executor in read mode, when it runs for a user whose OU has a `region`, then a later step can use `{{ctx(region)}}`.
- **AC6.6:** Given a self-service flow without a permission check, when it tries to set OU attributes, then the step fails and the attributes are unchanged.

### R7. Filter, import and deploy OUs with attributes

**Requirement:** As an administrator, I can filter OUs by type or attribute, and OU types and attributes travel with import, export, declarative files and deployments.

**Acceptance criteria:**

- **AC7.1:** Given OUs of several types, when I filter with `type eq "partner"`, then only OUs of that type are returned.
- **AC7.2:** Given a `searchable` attribute, when I filter with `attributes.tier eq "gold"`, then only the matching OUs are returned.
- **AC7.3:** Given an OU with a type and attributes, when I export and import it, then the imported OU has the same type and attributes.
- **AC7.4:** Given an OU type in the `ou_types` folder, when the server starts, then the type is available and read only.

### R8. Release OU attributes in tokens

**Requirement:** As an application owner, I can choose per token which OU attributes to release, flat or under the `ou` claim.

**Acceptance criteria:**

- **AC8.1:** Given an attribute selected as `flat` for the ID token, when an ID token is issued, then the attribute is a top-level claim.
- **AC8.2:** Given an attribute selected as `nested` for the access token, when an access token is issued, then the attribute is under the `ou` claim.
- **AC8.3:** Given an attribute selected only for userinfo, when an ID token is issued, then the attribute isn't in the ID token.
- **AC8.4:** Given a flat attribute whose name clashes with a user or standard claim, when I save the application, then the request fails with `APP-1071`.
- **AC8.5:** Given a nested OU attribute selected for the ID token, when I also select a user attribute named `ou` for that token, then saving the application fails with `APP-1071`.

### R9. Audit attribute changes

**Requirement:** Changes to OU types and OU attributes are auditable.

**Acceptance criteria:**

- **AC9.1:** Given an OU type, when it is created, updated or deleted, then an `ou_type` audit event is emitted.
- **AC9.2:** Given an OU, when its attributes are created, updated or deleted, then an audit event is emitted.

## Open questions

1. **Filtering.** Should every attribute be filterable, or only attributes marked `searchable` or `unique` (proposed for the MVP)?
2. **#2156.** Should `ouId`, `ouHandle` and `ouName` also be released under the `ou` claim as part of this work, or stay in #2156?
3. **Token selection syntax.** Is the JSON selection object (`{"region": "flat", "tier": "nested"}`) the right shape, compared with a list of dotted paths?
4. **Attributes without a type on update.** When `PUT` sends `attributes` but omits `type`, should the attributes be validated against the OU's current type (proposed), or should `type` be required alongside them?
5. **Removing a type.** When `"type": null` removes a type, should the attributes be deleted with it (proposed), or should the request be refused while the OU has attribute values?
6. **Move failures.** When a move fails the type checks, should the error name only the first OU that fails, or every OU that fails?
7. **Category-scoped uniqueness.** How should [#5638](https://github.com/thunder-id/thunderid/issues/5638) be resolved, so that sign-in stays unambiguous? OU entities follow the decision.
8. **Concurrent unique values.** Should the race between two concurrent creates with the same unique value be closed, for example with a unique index or a locking check? This would also apply to users and agents.
9. **Revalidation on schema change.** Should schema changes that make existing values invalid be rejected, or should all OUs of the type be revalidated? Neither user types nor OU types do this today.

## Future work

These are out of scope for this specification and will be covered in a later one:

- **Governance:** per-attribute `editableBy`, `private` attributes that are never released in tokens, `inheritable` attributes with effective values, and OU administrator self-service through `GET` and `PUT /organization-units/me`. The scope names (`ou:profile:read` and `ou:profile:write` proposed) are still open.
- **Schema engine:** `default`, `format`, length, range and item limits, and per-field errors.
- **Token extensions:** sub-field selection, dotted paths and OU attributes in client credentials tokens.
- **Flow placeholders:** dedicated `{{ou(<attribute>)}}` and `{{user(<attribute>)}}` placeholders, instead of loading the values into the runtime data first.
- **Bulk import:** a CSV import for OUs, if the declarative import isn't enough.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-05 | Initial specification. |
| 0.2 | 2026-12-11 | Matches the merged OU type work (#6523, #6640, #6779, #6860, #6882, #6970) and later decisions: the OU type is optional and has no backfill, OU types have their own service and `OUT-` errors, uniqueness spans every category until #5638 is decided, bulk import is replaced by declarative import, OU attributes can be read and set in flows, and error codes are renumbered. |
