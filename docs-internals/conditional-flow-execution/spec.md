# Conditional Flow Execution Specification

- **Status:** Draft
- **Version:** 0.4
- **Related documents:**
  - Feature issue #5145 (Flow conditions)
  - Design discussion #6298 (Conditional flow execution with a declarative rule engine)
  - Threat model: [threat-model.md](threat-model.md), in pull request #6974
  - Extension executor specification: [../extension-executor/spec.md](../extension-executor/spec.md)
  - Attribute verification specification: [../attribute-verification/spec.md](../attribute-verification/spec.md)

## Summary

A flow cannot branch today. The only conditional construct is the skip guard on a node, `condition {key, value, onSkip}`, which compares one runtime-data key with one string. It cannot combine checks, compare numbers or times, test membership in a list, or tell a value that is false from a value that is missing. A missing value skips the node, so the guard fails open. Authors work around it by repeating the same guard on several nodes.

This specification adds:

- a **`DECISION` node** that routes a flow to one of several next nodes by evaluating ordered rules;
- a **rule engine** that validates the rules when a flow is saved, compiles them into an immutable plan, and evaluates the plan when a flow reaches the node;
- the **deprecation of the skip guard** (`condition`), which the decision node replaces: no flow can gain a new guard, and existing guards keep running until a later release migrates them;
- a **signal registry** that names every value a rule can use and where it comes from: the platform, user type and agent type schemas, user inputs, flow variables, request headers, the answers of extension steps, and values that a step writes to the flow context for later steps;
- a **signal availability analysis** that tells, for each decision node, which signals exist on every path that reaches it, on some paths, or on none;
- three **rule endpoints** under `/flows/rules`, and matching MCP tools, that the Console and agents use to discover operators and signals and to validate drafts.

**The governing design decision:** rules are data, not code, and missing data is never treated as false. A check the server cannot answer, because the data is missing, a lookup failed or the values cannot be compared, is neither true nor false but unknown, and it makes the rule's condition unknown unless the other checks settle it. Rules are tried in order. If the first rule whose condition is not false is true, the flow takes that rule's `nextNode`. If it is unknown, the flow takes the node's mandatory `undecided` exit, and no later rule is tried. A failed lookup can therefore never let a user past a check, and the route on missing data is one the author chooses explicitly.

**In scope:**

- the `DECISION` node in flows of every type, through the management API, the `create_flow` and `update_flow` MCP tools, declarative resources and the Console;
- refusing new skip guards while existing ones keep running, and moving the flows the product ships with guards to decision nodes;
- the rule format, 12 operators and 5 comparators;
- built-in, schema, input, variable, request-header, extension-output and context signals, for users and agents, including runtime signals for the values the product's guards route on;
- save-time validation, availability analysis and node tests;
- the `meta`, `signals` and `validate` rule endpoints and their MCP tools;
- decision fields on the node execution event, and metrics.

**Out of scope** (future specifications):

- a text DSL for rules, and the `parse` and `print` endpoints;
- What-If simulation: `POST /flows/rules/simulate` and the Console What-If panel;
- a CEL derivation node that computes values inside a flow;
- actions on exits, report-only rollout, and replay of recorded decisions;
- hit policies other than `FIRST`;
- the client IP address as a signal, and the `ipInRange` and `matches` operators;
- external decision services (AuthZEN) and risk events (CAEP);
- context outputs of executors other than `HTTPRequestExecutor`. Such an executor joins later through the same declaration and hook (see *Context signals*);
- a `scale` comparator for declared ordered values such as `aal1 < aal2 < aal3`;
- removing the skip guard and migrating the flows that still have one. A later release does this; this release prepares it (see *Deprecating the skip guard*);
- what happens when a flow's active version changes while an execution is paused. Today an execution resumes on the active version; this specification does not change that, for decision nodes or any other node.

## Architecture

```mermaid
flowchart LR
  subgraph Save[Save time]
    direction LR
    API[Flow management API and Console] --> FV[Flow validator]
    FV --> RV[Rule validator]
    RV --> AV[Availability analysis]
    RV --> CP[Compiler]
    REG[(Signal, operator and comparator registries)] -.-> RV
    REG -.-> AV
    REG -.-> CP
  end
  subgraph Run[Run time]
    direction LR
    FE[Flow engine] --> DN[DECISION node]
    DN --> RS[Signal resolver]
    RS --> EV[Evaluator]
    EV --> HP[Hit policy]
    HP -- NextNodeID and decision trace --> FE
    FE --> EVT[FLOW_NODE_EXECUTION_COMPLETED event and metrics]
  end
  CP -- plan --> GB[Graph builder and graph cache]
  GB --> DN
  RS -. local .-> CTX[Node context: runtime data, inputs, request, application]
  RS -. store .-> ENT[(Entity store: attributes, groups)]
```

The rule engine is one package, `internal/flow/rules`, with a file per concern. It is not split into sub-packages, because none of its parts has a separate interface or consumer.

| Component | Location | Responsibility | Existing seam used |
|---|---|---|---|
| Decision definition | `pkg/thunderidengine/providers` | `DecisionDefinition` and its rule types, next to `ConditionDefinition`, so `NodeDefinition` can hold them | `providers.NodeDefinition` |
| Registries | `internal/flow/rules`, `registry.go` | Operators, comparators and built-in signals, immutable; schema signals read through the entity type service | Built in `cmd/cpserver/servicemanager.go` before the graph builder and the flow management service, and injected into both |
| Comparators | `internal/system/valuecompare`, extended | Read and compare values as numbers, instants, durations, booleans or text | `valuecompare`, already used by authorization rule operators |
| Operators | `internal/flow/rules`, `operators.go` | The 12 operators, each one registered specification | None |
| Rule validator | `internal/flow/rules`, `validate.go` | Collect every diagnostic for a decision node | Called from the flow validator in `internal/flow/mgt/validator.go` |
| Availability analysis | `internal/flow/rules`, `availability.go` | Signals available at each node, per path | The edges from `buildAdjacencyList` in `internal/flow/mgt/validator.go`, `executormeta`, extension step properties, entity types |
| Compiler and plan | `internal/flow/rules`, `compile.go` | Turn validated rules into an immutable plan of closures | Called from `internal/flow/graphbuilder` |
| Signal resolver | `internal/flow/rules`, `resolve.go` | Fetch the values a plan needs, cheapest first | `providers.NodeContext`, entity provider, the request lookup moved to `internal/flow/common` |
| Evaluator | `internal/flow/rules`, `eval.go` | Three-valued evaluation of a plan | None |
| Decision node | `internal/flow/core` | Implements `NodeInterface` and routes on the outcome | `NodeInterface`, `NodeResponse.NextNodeID`, `NodeStatusForward` |
| Decision trace | `internal/flow/rules`, `trace.go` | The decision fields of the node execution event, and metrics | `FLOW_NODE_EXECUTION_COMPLETED`, published by the engine |
| Executor outputs | `internal/flow/executormeta`, `pkg/thunderidengine/providers` | Declare which signals an executor produces | `ExecutorMeta` |
| Signal usage | `internal/flow/mgt`, `internal/entitytype`, `internal/system/resourcedependency` | Report which active flows use a user or agent type attribute as a signal, and refuse a schema change that would break one (AC4.4) | The dependency registry, with two attribute resource types; the flow management service's `GetResourceDependencies` |
| Rule endpoints and MCP tools | `internal/flow/mgt` | `meta`, `signals` and `validate` | Flow management routes, authorization and `tools.go` |
| Console | `frontend/packages/configure-flows` | Decision node, rule builder, signal picker, validation results | Flow builder canvas and node property panels |

`internal/flow/rules` imports no executor, store or network package. It reads data only through the resolver's sources, so the engine can be tested and reasoned about on its own.

The `{{request(...)}}` placeholder lookup, today the private `resolveRequestPlaceholders` in `internal/flow/core`, moves to `internal/flow/common`. `core` imports `rules`, so `rules` cannot call into `core`; both read request data through the shared lookup.

The flow engine (`internal/flow/flowexec`) changes in one place: it adds a decision node's trace to the `FLOW_NODE_EXECUTION_COMPLETED` event it already publishes. A decision node is otherwise one more node that returns a next node ID.

## Detailed design

### Decision node

A decision node has `type: DECISION` and a `decision` block:

```yaml
- id: access_check
  type: DECISION
  decision:
    grammarVersion: 1
    rules:
      - id: privileged
        label: Payment approvers in the treasury portal need MFA
        when:
          op: all
          of:
            # group IDs of payments-approver and treasury, and the treasury portal's application ID;
            # the Console shows the names
            - { op: eq, signal: user.groups, value: [0195a2c1-0b7e-7c11-8d2e-4a1f6b3c9e01, 0195a2c1-0b7e-7c11-8d2e-4a1f6b3c9e02] }
            - { op: eq, signal: application.id, value: 0195a2c0-9a41-7d3e-b5f2-6c1e8d4a7b20 }
        nextNode: mfa_prompt
      - id: under_age
        label: Under 18
        when: { op: not, of: { op: gte, signal: extension.age_service.age, value: 18 } }
        nextNode: deny_access
    default: { label: Continue, nextNode: issue_token }
    undecided: { label: Cannot decide, nextNode: deny_access }
    tests:
      - name: approver in the treasury portal needs MFA
        facts:
          user.groups: [0195a2c1-0b7e-7c11-8d2e-4a1f6b3c9e01]
          application.id: 0195a2c0-9a41-7d3e-b5f2-6c1e8d4a7b20
          extension.age_service.age: 30
        expect: mfa_prompt
      - name: directory unavailable
        unresolved: [user.groups]
        expect: deny_access
  layout:
    size: { width: 220, height: 120 }
    position: { x: 900, y: 470 }
```

| Element | Shape | Rules |
|---|---|---|
| `grammarVersion` | integer, default `1` | The rule language the node was written for. A server refuses a version it does not support. |
| `rules` | array, at least 1 | Evaluated in author order. |
| Rule | `{id, label?, when, nextNode}` | `id` matches `^[a-z][a-z0-9_]{0,63}$` and is unique in the node. `label` is at most 200 characters. |
| `default` | `{label?, nextNode}`, required | Taken when every rule is false. The Console calls it *Otherwise*. |
| `undecided` | `{label?, nextNode}`, required | Taken when the first rule that is not false is unknown. The Console calls it *Cannot decide*. |
| `tests` | array of `{name, facts?, unresolved?, now?, expect}` | Scenarios run on save and by `validate`. `expect` is the `nextNode` the node must take. `now` is the RFC 3339 instant time-based operators compare against; without it, they are unknown, so a test gives the same result whenever it runs. |
| `hitPolicy` | `FIRST`, default `FIRST` | Reserved. `FIRST` is the only policy. |

**Why tests live in the node.** Rules are ordered and three-valued, so a small edit, such as moving a rule up or adding a leaf on a signal that can be absent, can change which exit wins in a case the author did not look at. A test pins the outcome of one named scenario, including a failed source through `unresolved`. Because tests are stored with the rules, they move with the flow through versions, export and declarative files, and a later save that breaks a scenario is refused with `E_TEST_FAILED`. An agent that edits a flow through MCP gets the same protection without a separate test store. Tests are optional, and they run only when a flow is saved, validated or loaded: the compiled plan does not carry them, so they cost nothing at run time.

Test values are configuration, stored and exported like the rest of the flow. They are written by the author, never captured from a real execution.

The flow validator enforces, in addition to the rule validation below:

- a `DECISION` node has a `decision` block, and only a `DECISION` node has one;
- a `DECISION` node has no `executor`, `flow`, `prompts`, `inputs`, `onSuccess`, `onFailure`, `onIncomplete`, `next` or `message`. It routes only through its exits;
- every `nextNode` of a rule, of `default` and of `undecided` names a node in the flow;
- the existing reachability and termination checks apply: the node is reachable from `START` and every exit can reach an `END`;
- no cycle passes through a `DECISION` node without passing through a `PROMPT` node. A decision node writes nothing, so a cycle without a prompt would evaluate the same rules on the same data on every turn and never end. Such a cycle is refused with `E_DECISION_CYCLE`.

The validator reads exits from `NodeDefinition` fields, in `buildAdjacencyList` and `collectAllNodeReferences` (`internal/flow/mgt/validator.go`). Both gain the targets of a decision node's rules and exits, so reachability, termination, node references and the cycle check see every exit. The availability analysis reuses the same edges. The graph builder also adds every target to the node's next-node list, for usages and the Console.

### Deprecating the skip guard

The skip guard, `condition {key, value, onSkip}`, is deprecated in this release. It fails open, because a missing key skips the node, and a decision node covers what it did with explicit handling of missing data. No flow can gain a new guard, but every guard a deployment already has keeps working, so the upgrade needs no migration. A later release removes the guard and migrates the flows that still have one. It is not documented, and the flow builder shows it only as a read-only skip edge, with no control to add or edit it. Every guard the product creates routes on a runtime value that this specification declares as a signal (see *Runtime signals* under *Signals*), so the product's own guards become decision nodes now, and the later migration has a replacement for each.

Kept, so that existing guards keep working:

- `ConditionDefinition` and `NodeDefinition.Condition` in `providers`, the node's condition in `core`, and the skip handling in the engine (`flowexec/engine.go`), which sends a skipped node to `onSkip`;
- `condition` and `onSkip` in the reference and usage checks of the flow validator, so the target of a kept guard is still checked;
- `condition` in the importer model and in `api/flow-management.yaml`, where it is marked `deprecated: true`;
- the Console's read-only skip edge. The Console keeps a node's `condition` unchanged when it saves the flow.

**Producers.** The product creates guards in three places. Each is changed in this release, so no flow the product ships or generates has a guard.

1. **Social sign-in generated by the Console.** The Console's flow generator adds a guard to the `ProvisioningExecutor` step of social sign-in, on `userEligibleForProvisioning`, with `onSkip` equal to the step's `onSuccess`. In an authentication flow the executor already checks that value itself and completes without provisioning when it is not `true`, so the generator drops the guard and the routing is unchanged. One difference remains: an ineligible user whose federated identity is linked to several accounts, or who has unverified linking candidates, used to skip the step and now reaches it, so the executor refuses the sign-in with its existing error instead of continuing. That fails closed, and it is covered by a test.
2. **Self attribute verification.** The default flow `default-self-attribute-verification-flow` (`backend/cmd/server/bootstrap/01-default-resources.yaml`) and the Console starter templates *Self Attribute Verification* and *Self Attribute Verification with Email Link* guard the first node of the email branch, `generate_email_otp` (`generate_link` in the email link template), on `{{ctx(recipientType)}}` = `email`, with `onSkip` set to the first node of the mobile branch, `generate_mobile_otp`. `AttributeVerificationExecutor` writes `recipientType`, `email` or `mobile`, in `prepare` mode. The guard is replaced by a decision node between `prepare_verification` and the two branches, and `prepare_verification` continues to it:

   ```yaml
   - id: route_channel
     type: DECISION
     decision:
       rules:
         - { id: email, label: Email address, when: { op: eq, signal: flow.recipientType, value: email }, nextNode: generate_email_otp }
         - { id: mobile, label: Mobile number, when: { op: eq, signal: flow.recipientType, value: mobile }, nextNode: generate_mobile_otp }
       default: { label: Other contact type, nextNode: end }
       undecided: { label: Contact type not prepared, nextNode: end }
       tests:
         - { name: email goes to the email branch, facts: { flow.recipientType: email }, expect: generate_email_otp }
         - { name: mobile goes to the mobile branch, facts: { flow.recipientType: mobile }, expect: generate_mobile_otp }
   ```

   The guard sent every value other than `email`, including a missing one, to the mobile branch. The decision node names both values. `prepare` writes the value whenever it completes, so on the only path into the node the signal always exists and neither the `default` nor the `undecided` exit is taken. They lead to `end` because only `record_verification` records a verification: a flow that ends through them verifies nothing, so it fails closed. The resend actions of the code prompts lead back to `prepare_verification`, so the cycle through the decision node passes through a `PROMPT` node and is accepted.
3. **Identify modes.** `IdentifyingExecutor` in `check_state` mode records in `entityState` whether no account, one account or several accounts match the identifiers the user entered (`not_exists`, `exists` or `ambiguous`), and the federated executors and `AccountLinkingExecutor` record the same key. `ProvisioningExecutor` and `AccountLinkingExecutor` read it to handle an ambiguous match, and a guard reads it to route between sign-in, registration and disambiguation. The product ships no flow with such a guard; the integration tests and administrators' own flows have them. New flows route on `flow.entityState` with a decision node, existing guards keep running, and the executors keep reading the key as they do today.

The integration tests that build flows with guards (login or register, identify modes, federated provisioning, conditional execution, claim injection and the flow management API) are rewritten to use decision nodes. One test keeps a guarded flow, loaded from a declarative file, to cover the skip handling that existing flows still use.

**New and existing guards.** A guard is *new* when the flow's current version does not have the same guard, with the same `key`, `value` and `onSkip`, on that node. New guards are refused and existing ones are kept, so an administrator can still edit a flow that has one:

- creating a flow with a guard, through the API, an MCP tool or the importer, is refused with `400 FLM-1054` (`ErrorSkipGuardDeprecated`), naming the node;
- updating a flow, through the API, an MCP tool or the importer, refuses a new guard with `400 FLM-1054`, and accepts an existing one with the warning `W_SKIP_GUARD_DEPRECATED`, naming the node. Removing a guard is always accepted;
- restoring an earlier version that has a guard is accepted: the version was valid when it was saved, and restoring it adds nothing new;
- a declarative flow with a guard loads, and start-up logs a deprecation warning that names the flow and node. The server cannot tell an old file from a new one, so it does not refuse it;
- a stored flow version with a guard builds and runs as before.

**What the later migration needs.** Nothing converts a guard in this release. A guard skips its node when the key is missing, while a decision node sends missing data to its `undecided` exit, so a replacement has to make that choice explicit. This release prepares the migration:

- the runtime signals exist, so a guard on `recipientType`, `entityState` or `userEligibleForProvisioning` has a decision node on the matching `flow.*` signal that replaces it. The release notes announce the deprecation and show that replacement for each key. A guard on any other runtime-data key has no replacement, because raw keys are not signals;
- the product's own flows, templates and generated flows no longer have guards;
- `W_SKIP_GUARD_DEPRECATED` and the start-up warning tell administrators which flows still have one.

A deployment bootstrapped from a milestone build with the guarded verification flow, such as `v2.0.0-m2`, keeps that flow in its store, and it keeps running. It is one of the flows the later migration handles.

### Rule IR

The `decision` block is the rule IR: the one canonical form every authoring surface produces and the engine reads. The Console, the management API, declarative resources and agents all write it. A DSL in a later phase will produce the same structure.

Predicate grammar:

| Form | Shape | Meaning |
|---|---|---|
| Leaf | `{op, signal, value?, ref?, ci?, every?, options?}` | Compares a signal with a literal (`value`) or another signal (`ref`), never both. Presence operators take neither. |
| Group | `{op: all \| any, of: [p, p, ...]}` | `all` is AND, `any` is OR. At least two children. |
| Negation | `{op: not, of: p}` | Exactly one child. |

- `value` is a string, number or boolean, or a non-empty list of them. A list matches when any element matches, combined as in *Multi-valued signals* below.
- `ci: true` makes text comparison case-insensitive. It applies to `eq`, `startsWith`, `endsWith` and `contains`.
- `every: true` requires every value of a multi-valued signal to match.
- `options` is an object validated against the operator's options schema. No phase 1 operator has options.
- Unknown fields are refused, so a misspelt field is an error rather than ignored.
- Each element has a path (`rules[0].when.of[1].signal`) used in diagnostics and traces.
- Field order, defaults and number formatting are normalised before storage, so equal rules have identical JSON.

Limits, checked at save:

| Limit | Default | Hard cap |
|---|---|---|
| Rules per node | 32 | 64 |
| Nesting depth of a condition | 6 | 8 |
| Leaves per node | 128 | 256 |
| Values in one list literal | 1000 | 1000 |
| Tests per node | 32 | 32 |
| Signals in one test's `facts` and `unresolved` together | 64 | 64 |
| Values in one fact | 1000 | 1000 |

### Evaluation semantics

**Three-valued logic.** Every leaf, group and rule evaluates to `T` (true), `F` (false) or `U` (unknown).

| Combinator | Result |
|---|---|
| `all` | `F` if any child is `F`; otherwise `U` if any child is `U`; otherwise `T` |
| `any` | `T` if any child is `T`; otherwise `U` if any child is `U`; otherwise `F` |
| `not` | `T` becomes `F`, `F` becomes `T`, `U` stays `U` |

**Absent and unresolved.** A signal is in one of three states when a leaf reads it:

| State | Meaning | Example |
|---|---|---|
| resolved | Its source was read and holds a value | `user.groups` read from the store |
| absent | Its source was read and holds no value | A user with no `department` attribute; `user.*` when the identified subject is an agent |
| unresolved | Its source was not read, or failed or timed out | The entity store timed out; in a test, a signal listed in `unresolved` |

A leaf on an unresolved signal is `U` for every operator, including `exists` and `isEmpty`, with reason `UNRESOLVED`. A leaf on an absent signal is `U` with reason `ABSENT`, except for `exists`, which is `F`, and `isEmpty`, which is `T`. A leaf is also `U`, with reason `INCOMPARABLE`, when no comparator can compare the two values. `exists` is how an author handles absence on purpose, and it can never turn a failed source into a decision.

**Hit policy `FIRST`.** Rules are evaluated in author order and the first rule that is not false decides:

```mermaid
flowchart TD
    A["Next rule in author order"] --> B{"Evaluate rule"}
    B -- "true" --> E["Take the rule's nextNode"]
    B -- "unknown" --> U["Take the undecided exit"]
    B -- "false" --> C{"More rules?"}
    C -- "yes" --> A
    C -- "no" --> D["Take the default exit"]
```

An unknown rule blocks the rules below it. If a rule that requires MFA is unknown because the directory is unreachable, a later rule that skips MFA on the corporate network must not win.

**Multi-valued signals.** A leaf compares each value of the signal with each value of the right side, giving one truth per pair. An incomparable pair is `U`. The pairs combine like the group combinators:

- without `every`, like `any` over all pairs: `T` if some pair is `T`; otherwise `U` if some pair is `U`; otherwise `F`;
- with `every: true`, each signal value is first combined with `any` over the right-side values, and those results are combined with `all`: `F` if some value is `F`; otherwise `U` if some value is `U`; otherwise `T`. A resolved signal with no values is `U`.

So `["5", "n/a"]` with `gte 18` is `U`, because `"n/a"` might be any age, and `["30", "n/a"]` with `gte 18` is `T`. `not` applies after this, so `not eq` means no value is equal.

### Values and comparators

Every value is a list of canonical strings. A single value is a list of one, so multi-valued signals need no special case. The literal `18` and the string `"18"` are the same value.

Operators do not inspect types. A **comparator** decides how two values are read:

| Comparator | Recognises | Equality | Ordering |
|---|---|---|---|
| `instant` | `YYYY-MM-DD` dates and RFC 3339 timestamps | yes | yes |
| `duration` | ISO 8601 durations, such as `PT15M` and `P30D` | yes | yes, within one kind (below) |
| `number` | Numbers as `valuecompare` reads them, such as `30`, `-2`, `3.5` and `1e3` | yes, numeric (`3.0` equals `3`) when declared | yes |
| `boolean` | `true` and `false` | yes | no |
| `text` | Any value | yes, optionally case-insensitive | no |

Text has no ordering, so `"10" < "9"` can never decide a rule.

**Time.** All instants are compared in UTC.

- A `YYYY-MM-DD` date compared with a timestamp is read as `00:00:00Z` on that date. Two dates compare as dates.
- A duration is *calendar* when it uses only years and months (`P18Y`, `P1M`), and *exact* when it uses only weeks, days, hours, minutes and seconds (`P30D`, `PT15M`), with a day as 24 hours. Two durations of the same kind order normally; a calendar and an exact duration, or a duration that mixes both kinds (`P1M2D`), are incomparable for ordering.
- `olderThan` holds when the instant plus the duration is before the evaluation time. Calendar units are added in the UTC calendar, so `P18Y` from `2008-02-29` ends on `2026-03-01`. `olderThan` accepts either kind.
- The evaluation time is the server clock when the node runs. In a node test it is the test's `now`, never the clock. A test without `now` has no evaluation time: `olderThan` leaves are unknown with reason `UNRESOLVED`. A test that passes on save therefore cannot start failing later and block an unrelated save.

**Selecting a comparator for one comparison:**

1. If the signal declares a comparator, use it. If either value is not recognised by it, the comparison is incomparable.
2. Otherwise, for `eq`, use `text`: two values are equal when they are spelled the same, or the same ignoring case with `ci`.
3. Otherwise take the first comparator, in the order `instant`, `duration`, `number`, `boolean`, `text`, that recognises both values and offers the ability the operator needs.
4. If none qualifies, the comparison is incomparable. An incomparable comparison is `U`, never `F`.

**Equality on an undeclared signal compares text.** Values that look like numbers in sign-in flows are mostly identifiers: account numbers, employee IDs, postal codes and phone numbers. Reading them as numbers would make `00123` equal `123`. So `eq` on a signal that declares no comparator compares spelling, and `10.00` does not equal `10`. A signal whose values are quantities declares `number`, as number inputs, `number` schema attributes and extension outputs declared `number` do, and then `eq` compares by value. Dates and durations likewise compare by spelling unless the signal declares `instant` or `duration`. Ordering is unchanged: `gt`, `gte` and `olderThan` still infer `instant`, `duration` or `number`, so `extension.age_service.age gte 18` works without a declaration. Since `eq` is the only operator that needs equality alone, `boolean` is never inferred; it stays in the order so that the frozen order does not change.

The inference order is frozen at these five comparators. A comparator added later, such as a `scale` for ordered values like `aal1 < aal2 < aal3`, is opt-in: it is used only when a signal declares it, never inferred. Saved rules therefore never change meaning when comparators are added.

The comparators extend `internal/system/valuecompare`, which already reads and compares strings, numbers, booleans, dates and timestamps for authorization rule operators. It gains durations, UTC handling of a date against a timestamp, and case-insensitive text equality, so rules and authorization read a number or a date the same way. `internal/flow/rules` adds what is specific to rules: inference and the ability check. Literals are classified when the rule is compiled. A value fetched at run time is classified once into a bitmask, one bit per comparator that recognises it, and the comparator is chosen by intersecting the two masks with the operator's mask.

### Operators

| Operator | Kind | Holds when | Needs |
|---|---|---|---|
| `eq` | comparison | some left value equals some right value | equality |
| `gt`, `gte` | comparison | some left value orders above, or at or above, the right value | ordering |
| `startsWith`, `endsWith` | comparison | some left value's text begins or ends with a right value | text |
| `contains` | comparison | some left value's text contains a right value | text |
| `olderThan` | comparison | an instant is further in the past than a duration | instant and duration |
| `exists` | presence | the signal is resolved, not absent | nothing |
| `isEmpty` | presence | the signal is absent, or holds no non-whitespace value | nothing |
| `all`, `any` | group | AND, OR | nothing |
| `not` | negation | NOT | nothing |

*Not equals*, *less than*, *is one of* and *is not empty* are compositions of these. *Contains* on a list, such as *groups contains payments-approver*, is `eq` on a multi-valued signal; *contains* on text, such as *username contains @*, is the `contains` operator. The Console offers these forms as wording and stores the primitive form.

Each operator is one registered specification:

```go
type OperatorSpec struct {
    Name       string
    Since      int
    Kind       OperatorKind     // COMPARISON, PRESENCE, GROUP, NEGATION
    Right      RightSpec        // which of value, list and ref are accepted
    Qualifiers QualifierSet     // ci, every
    Needs      AbilityMask      // equality, ordering, text, or a named pair
    Options    *Schema
    Compile    func(CompileCtx, ir.Leaf) (Test, error)
    Lint       func(LintCtx, ir.Leaf) []Diagnostic
    Phrases    Phrases          // "is" / "is not"
    Cost       int
}
```

Adding an operator registers one specification. The validator, compiler, `meta` endpoint and Console pick it up without other changes. Adding an operator, comparator or built-in signal changes the registry version; it does not change the grammar version. The grammar version changes only for a new combinator or a change in the meaning of an existing construct. A server that does not know an operator or signal a flow uses refuses to load the flow; it never skips the rule.

### Signals

A signal is a named value a rule can use. Rules can name declared signals only. Raw runtime-data keys are not reachable. A runtime value an executor writes becomes usable only by being declared: as a built-in signal with its producer, as `session.authTime` and the runtime signals below are, or, for a key that a step's own properties name, as an output of that step (see *Context signals*).

Every signal is declared with:

| Field | Purpose |
|---|---|
| `name`, `display`, `description` | The identifier, the Console label and help text |
| `category` | Picker grouping: `APPLICATION`, `USER`, `AGENT`, `USER_COLLECTED`, `VARIABLE`, `RUNTIME`, `REQUEST`, `SESSION` |
| `layer` | `BUILT_IN`, `SCHEMA` or `FLOW` |
| `source`, `format` | Where the value comes from and how it becomes canonical values |
| `comparator` | Optional declared comparator |
| `multi` | Whether the signal can hold several values |
| `costClass` | `local` (already in memory) or `store` (needs a read) |
| `trust` | `system`, `directory`, `external` or `subject` (typed or sent by the client) |
| `sensitivity` | `public`, `internal` or `pii` |
| `flowTypes` | Flow types the signal can exist in; empty means all |
| `producedBy` | What makes the value exist: an executor, an input, an extension step, a step that writes the key to the flow context, or always |

**Three layers.**

| Layer | Built from | Changes when | Visible in |
|---|---|---|---|
| `BUILT_IN` | Declarations in server code | A server upgrade | Every flow |
| `SCHEMA` | User type and agent type schemas (`ENTITY_TYPES.SCHEMA_DEF`) | An attribute is added to a schema. A change that would break the signal of an attribute a rule uses is refused (see *Attribute changes*) | Flows whose organization unit uses the type |
| `FLOW` | Inputs, variables, extension steps and context outputs in the flow | The flow is saved | That flow only |

**Built-in signals in phase 1:**

| Signal | Source | Category | Cost | Trust | Notes |
|---|---|---|---|---|---|
| `flow.type` | `NodeContext.FlowType` | APPLICATION | local | system | |
| `application.id`, `application.name`, `application.type`, `application.ouId` | `NodeContext.Application` | APPLICATION | local | system | The Console offers applications by name and stores `application.id` values as IDs |
| `user.id` | The identified user | USER | local | system | After a step that identifies the user |
| `user.authenticated` | `NodeContext.AuthUser`: whether the identified user has proved who they are | USER | local | system | Declared `boolean`; after a step that authenticates the user. Absent until a user is identified, then `false` until a step authenticates them |
| `user.ouId` | The identified user's organization unit | USER | local | system | After identification |
| `user.type` | The identified user's user type | USER | store | directory | After identification |
| `user.groups` | `GROUP.ID` of each group the user is a member of, through `GROUP_MEMBER_REFERENCE` | USER | store | directory | Multi-valued; after identification. The Console offers groups by name and stores their IDs |
| `agent.id`, `agent.ouId`, `agent.type`, `agent.groups` | The identified agent, as for `user.*` | AGENT | as for `user.*` | as for `user.*` | After a step that identifies the agent |
| `session.authTime` | Runtime data `ssoAuthTime`, Unix seconds | SESSION | local | system | Declared `instant`; format `unixSeconds`, read as the RFC 3339 instant in UTC; produced by `SessionExecutor` |
| `request.header.<name>` | Header of the current request | REQUEST | local | subject | Name is case-insensitive |
| `request.query.<name>` | Query parameter of the current request | REQUEST | local | subject | |
| `request.initial.header.<name>`, `request.initial.query.<name>` | Header or query parameter of the request that started the flow | REQUEST | local | subject | |
| `flow.recipientType` | Runtime data `recipientType`: `email` or `mobile` | RUNTIME | local | system | Declared `text`; produced by `AttributeVerificationExecutor` in `prepare` mode |
| `flow.entityState` | Runtime data `entityState`: `exists`, `not_exists` or `ambiguous` | RUNTIME | local | system | Declared `text`; produced by `IdentifyingExecutor` in `check_state` mode, the federated executors and `AccountLinkingExecutor` |
| `flow.userEligibleForProvisioning` | Runtime data `userEligibleForProvisioning` | RUNTIME | local | system | Declared `boolean`; format `flag`: `true` when the key holds `true`, otherwise `false`; produced by the federated executors and `OpenID4VPVerifyExecutor` in authentication flows |

**Runtime signals.** `flow.recipientType`, `flow.entityState` and `flow.userEligibleForProvisioning` are the runtime values the product's guards route on (see *Deprecating the skip guard*). Each reads the runtime-data key its producers write and exists after a producer completes. The executors write `userEligibleForProvisioning` only when it is `true`, so the signal reads a missing key as `false` once a producer has run, and `eq true` is then false rather than unknown. `flow.entityState` before authentication says whether accounts match the identifiers the user entered; it does not show that the user holds the account. A rule should use it to choose between sign-in, registration and disambiguation, never to skip authentication.

`request.header.*` and the other request signals are families: the registry holds one template, and the part after the prefix is the header or parameter name, written as it appears in the request. Header names match case-insensitively; query parameter names match exactly. They read the same request data as the existing `{{request(...)}}` placeholders, through the shared lookup in `internal/flow/common`.

**Groups are matched by ID.** Group names are unique only within an organization unit, so a name could match a group of the same name in another unit. `user.groups` and `agent.groups` hold group IDs, and a rule compares them with group IDs. The Console's value field searches groups by name and stores the ID, and shows the name when it displays the rule.

**Users and agents.** The subject a flow identifies is a user or an agent, and the signals name it the way the rest of the product does: `user.*` for a user, `agent.*` for an agent. When the identified subject is a user, every `agent.*` signal is absent, and the reverse. A flow that both kinds of subject use branches first on `exists user.id` or `exists agent.id`; a rule that reads `user.groups` for an agent is unknown, so it takes the `undecided` exit rather than a wrong one. There is no shared prefix for "the identified subject", because the two kinds have different schemas.

**Schema signals.** For each non-credential attribute of the user types in scope, the registry generates `user.<attribute>`, and for each attribute of the agent types in scope, `agent.<attribute>`:

| Schema type | Signal |
|---|---|
| `string`, `email`, `mobile` | Declared `text`. `email` and `mobile` have sensitivity `pii`. |
| `number` | Declared `number` |
| `boolean` | Declared `boolean` |
| `array` of a scalar type | Multi-valued, with the item type's comparator |
| `object`, or an array of objects | Not a signal in phase 1 |

String attributes declare `text`, so `"0123"` never equals `"123"` and a value never changes meaning because of what it happens to look like. A date held in a string attribute is therefore not an `instant`, and `olderThan` on it is unknown. Time-based rules use built-in signals or extension outputs declared `instant`; a date type in user type schemas would map to `instant`, and is outside this specification.

Attributes marked `credential` never become signals. Schema signals have trust `directory`, cost `store`, and exist after a step that identifies the user or agent. They are read from `ENTITY.ATTRIBUTES` of the identified subject.

**Shared flows.** A flow can be shared with the organization units beneath its owner. Those units see and set only its variables, never its nodes, and their users can be of types the owner does not see. So:

- the rules are validated against the user and agent types in scope for the owner's organization unit when the flow is saved. A type that only a unit the flow is shared with uses is not in scope;
- for a user whose type has no such attribute, the signal is absent, so a comparison on it is unknown and the node takes its `undecided` exit, never a wrong one;
- creating or changing a sharing policy for a flow whose decision nodes read schema signals returns the warning `W_SHARED_SCHEMA_SIGNALS`, naming the signals, so the owner learns about it when sharing rather than from the users of a unit. The policy is still saved.

Behaviour that should differ per unit belongs in a variable (see *Variable signals*), which each unit can set.

**Input signals.** For each prompt input on the paths into a node, the registry generates `input.<identifier>`, read from the user inputs of the flow execution. They have category `USER_COLLECTED` and trust `subject`. `NUMBER_INPUT` is declared `number`; other input types are text. Inputs of type `PASSWORD_INPUT` and `OTP_INPUT`, and inputs mapped to credential attributes, never become signals.

The prefix keeps a value the user typed apart from a stored attribute: `input.email` is what the user entered, `user.email` is what the directory holds.

**Variable signals.** A flow's variables, declared on its `VARIABLES` nodes, are how an organization unit the flow is shared with configures it. They are the way a shared flow routes differently per unit, for example requiring MFA for the users of one unit and not another, without naming units in the rules. For each variable, the registry generates `var.<identifier>`, a `FLOW` signal read from the value the `VARIABLES` node resolved into the flow context: the unit's own value, the value a sharing policy fixed, or the owner's default.

- Category `VARIABLE`, cost `local`, trust `system`, sensitivity `internal`. The owner and the administrators of the units it is shared with set the values, within the terms of the sharing policy; the user and the client never do.
- Produced on a `VARIABLES` node's `onSuccess`. A variable always has a value, so after that node the signal always exists.
- The comparator follows the variable's type: `NUMBER_INPUT`, and a `SELECT` whose options are all numbers, declare `number`; `DATE_INPUT` declares `instant`; `BOOLEAN_INPUT`, and a `SELECT` whose options are all booleans, declare `boolean`; every other type declares `text`. A `CONNECTION_SELECT` holds a connection ID.
- A rule on a variable compares the value for the unit the organization unit resolver picked, the same value the `{{var(...)}}` placeholders of later steps read.

**Signals the client controls.** Signals with trust `subject`, which include request headers and query parameters, can be set to any value by the client. A client value can make a rule true, and it can just as well make a stricter rule false: a rule that requires MFA for payment approvers unless `request.header.X-Network-Zone` is `corporate` is false for any client that sends `X-Network-Zone: corporate`, so that client skips MFA. So:

- any rule with a leaf on a `subject` signal raises `W_SUBJECT_TRUST`, whatever the rest of its condition reads. The message names the signal and says that the client chooses its value. A header that a trusted proxy sets or overwrites is safe to use; the server cannot tell, so the warning stays and the author decides;
- every decision records, in its trace, the names of the `subject` signals among the leaves it evaluated, as `subjectSignals`. An audit can therefore find every decision a client value took part in. Values are never recorded.

**Extension output signals.** An extension step stores its service's answer in runtime data as `extension.<nodeId>.<field>`. For each field named in the step's `responseKeys`, the registry generates a `FLOW` signal with the same name. An optional `outputs` property types them:

```yaml
- id: age_service
  type: TASK_EXECUTION
  executor: { name: ExtensionExecutor }
  properties:
    connectionId: 0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a10
    inputKeys: [dateOfBirth]
    responseKeys: [age]
    outputs:
      age: { display: User age, comparator: number, sensitivity: pii }
  onSuccess: access_check
```

- Category `RUNTIME`, trust `external`, cost `local`.
- Produced on the step's `onSuccess` and `onIncomplete` exits: the executor stores the answer on `SUCCESS` and on `INCOMPLETE` (`extension_executor.go`, `respond`). On `FAILED` and `ERROR` the signal does not exist.
- A step with no `responseKeys` stores every field its service returns. Its answer cannot be used in rules, because the fields are not known at save time.
- Every key of `outputs` must also be in `responseKeys`.
- An output entry has `display`, `comparator`, `sensitivity` and `multi`, all optional. `multi: true` declares that the field holds a list; without it, the field holds one value.
- A field becomes canonical values from the JSON type the service returned. The executor checks the type when it receives the answer, because the stored text no longer shows it: the step stores strings as they are, numbers in their source text and anything else as compact JSON, so a list and a string that reads like one are stored alike.
  - A single field that is a string, number or boolean is one value: the string itself, the number in its source text, or `true` or `false`.
  - A `multi` field that is a list of strings, numbers and booleans has one value per element, converted the same way. An empty list is absent.
  - A field that does not match, such as a list or object in a single field, or an object or a list containing objects or lists in a `multi` field, is unresolved, with no value. The step still stores the answer as today; the executor records the mismatch in the flow context so the resolver does not read the stored text.
  - A `null` field is not stored, so it is absent.
- The node ID becomes part of the signal name, so the ID of an extension step whose outputs a rule uses must match `^[a-z][a-z0-9_]*$`.
- A computed value is never named `user.*` or `agent.*`. An extension answer may carry a field with the same name as a profile attribute; it is stored under `extension.<nodeId>.`, and that prefix is what keeps it apart from `user.<attribute>`. The registry generates extension signals only under that prefix.

**Context signals.** A step can write values into the flow context for the steps after it. Today the HTTP request step does this: each entry of its `responseMapping` stores a field of the service's answer in runtime data under a key the author chooses, and later steps read it with the `{{ctx(key)}}` placeholder. A rule reaches such a value only when the step that writes it declares the key in an `outputs` property, in the same shape as an extension step's outputs. For each declared key, the registry generates a `FLOW` signal `ctx.<key>`, the name later steps already use in `{{ctx(key)}}`:

```yaml
- id: lookup_unit
  type: TASK_EXECUTION
  executor: { name: HTTPRequestExecutor }
  properties:
    url: https://hr.example.com/units/{{ctx(ouId)}}
    method: GET
    responseMapping:
      unitTier: response.data.tier
      mfaMethods: response.data.mfaMethods
    outputs:
      unitTier: { display: Unit tier, comparator: text }
      mfaMethods: { display: MFA methods, multi: true }
  onSuccess: choose_mfa
```

A decision node after `lookup_unit` can then route on `{"op": "eq", "signal": "ctx.unitTier", "value": "gold"}`. The rule format does not change; only the registry learns the new signals.

- Category `RUNTIME`, cost `local`, trust `external`, sensitivity `internal` unless the output says otherwise. The value comes from a service the flow calls, as an extension step's answer does. If the service echoes a value the client sent, the client chooses it; the server cannot tell, so the author must not treat such a value as trusted.
- Only declared keys are signals. A `responseMapping` entry without an `outputs` entry works as today for `{{ctx(key)}}`, and a rule that names it is refused with `E_UNKNOWN_SIGNAL`, as for any raw runtime-data key.
- Every key of `outputs` must also be a key of `responseMapping`, or the save is refused with `E_OUTPUT_NOT_STORED`. A key must match `^[A-Za-z][A-Za-z0-9_]{0,63}$`, or the save is refused with `E_OUTPUT_NAME`.
- **One name, several writers.** A context key belongs to the flow, not to a step: two steps on different branches can both write `unitTier`, and a decision node after the branches join reads one signal. Each step that declares the key is a producer of `ctx.unitTier` in the availability analysis, so the signal is in **must** at the join when every path passes a writer. The declarations must agree on `comparator` and `multi`, or the save is refused with `E_CONTEXT_OUTPUT_CONFLICT`. The signal's sensitivity is the highest any writer declares, and its display name is the first writer's in node order.
- **Every writer declares.** When any step declares a key, every step that writes that key must declare it too, or the save is refused with `E_CONTEXT_OUTPUT_UNDECLARED`. A writer that does not declare would store the value in today's untyped form, and the analysis would not count it.
- **Reserved keys.** The platform keeps its own state in runtime data, under keys such as `userId`, `ouId`, `ssoAuthTime`, `recipientType` and `entityState`, and several built-in signals read those keys. A step must not write one: in a flow with a decision node, an `outputs` or `responseMapping` key that is a reserved key is refused with `E_CONTEXT_KEY_RESERVED`, because the step could overwrite a value a built-in signal reads. The reserved keys are one list in `internal/flow/common`, the `RuntimeKey*` constants and the keys executors write directly, and a test fails if an executor writes a runtime-data key that is not on the list.
- **When the value exists.** `HTTPRequestExecutor` writes its mapped fields only when the service answers successfully, so a declared output is produced on `onSuccess`. With `errorHandling.failOnError` unset, a failed request also leaves by `onSuccess` but writes nothing; the signal is then absent, the rule is unknown with reason `ABSENT`, and the `undecided` exit decides. A mapped field that the answer does not contain is absent in the same way. The analysis still counts the output as produced on `onSuccess`, because it exists whenever the service answers.
- **The latest write wins.** A decision node reads the value in the flow context when it runs. If a later writer, such as a step inside a loop, writes the key again, the next decision reads the new value.
- **Values.** For a declared output, `HTTPRequestExecutor` converts the answer as the extension executor does (see *Extension output signals*): it decodes the body keeping numbers in their source text, checks each field against its declaration, stores one value for a single field and one value per element for a `multi` field, and records a mismatch in the flow context so the resolver does not read the stored text. Undeclared mappings keep today's storage, so `{{ctx(key)}}` readers see no change.
- **Other writers.** An executor that writes runtime-data keys named in its node's properties reports them through a new `ExecutorMeta` hook, `ContextWrites(properties) []string`, which the validator and the analysis use to find every writer of a key. In phase 1 only `HTTPRequestExecutor` implements it, returning the keys of `responseMapping`. Steps of an executor without the hook cannot declare outputs; their writes stay reachable through `{{ctx(key)}}` only.
- A context value is never named `user.*`, `agent.*` or `var.*`. The `ctx.` prefix keeps a mapped field such as `email` apart from `user.email` and `input.email`, and from the flow's variables, which organization units set and which always have a value.

**Reserved prefixes.** `flow.`, `application.`, `user.`, `agent.`, `session.`, `request.` and `input.` belong to the built-in, schema and input layers. `var.` belongs to variables, `extension.` to extension outputs, and `ctx.` to context outputs. `derived.` is reserved for the derivation node in a later phase. No two signals have the same name.

### Executor outputs

`providers.ExecutorMeta` gains an `Outputs` field:

```go
type ExecutorOutput struct {
    Signal   string         // for example "user.id" or "session.authTime"
    OnStatus ExecutorStatus // the status on which the signal exists
}
```

The availability analysis uses it to know what each step produces. In phase 1:

- every executor that records the identified subject in the flow context declares `user.id`, `agent.id` or both, on `COMPLETE`, for the kinds of subject it can identify. That includes `CredentialsAuthExecutor`, `IdentifyingExecutor`, `PasskeyAuthExecutor`, `MagicLinkExecutor`, `OTPExecutor`, the federated executors and `ProvisioningExecutor`;
- every executor that verifies who the subject is also declares `user.authenticated` on `COMPLETE`, in the modes that verify: `CredentialsAuthExecutor`, `PasskeyAuthExecutor`, `OTPExecutor` and `MagicLinkExecutor` in their verify modes, the federated executors and `OpenID4VPVerifyExecutor`. A mode that only sends a code or a link also completes, so it does not declare it, and neither do `IdentifyingExecutor` and `ProvisioningExecutor`, which identify a user without authenticating them;
- `SessionExecutor` declares `user.id`, `user.authenticated` and `session.authTime`, because it restores the subject and the authentication time from an existing session;
- `SSOCheckExecutor` declares nothing: it looks up the session handle but sets neither the subject nor `ssoAuthTime`;
- the producers of the runtime signals declare them on `COMPLETE`: `AttributeVerificationExecutor` declares `flow.recipientType` in `prepare` mode only; `IdentifyingExecutor`, the federated executors and `AccountLinkingExecutor` declare `flow.entityState`; the federated executors and `OpenID4VPVerifyExecutor` declare `flow.userEligibleForProvisioning`.

`user.ouId`, `user.type`, `user.groups` and the user schema signals exist wherever `user.id` exists, and the `agent.*` signals wherever `agent.id` exists. An executor without declared outputs produces no signals for the analysis. A test fails if an executor that sets the identified subject does not declare `user.id` or `agent.id`, if an executor that authenticates the user does not declare `user.authenticated`, or if an executor writes `recipientType`, `entityState` or `userEligibleForProvisioning` to runtime data without declaring the matching signal.

### Signal availability

At save time, the analysis computes for each decision node which signals exist on every path that reaches it, on some paths, or on none.

1. Build the flow graph from `START`, with every node's exits, including the exits of other decision nodes, from the same adjacency the flow validator builds.
2. For each node, take the signals it produces: inputs of a prompt on the action that leaves it, executor outputs on the matching exit, extension outputs on `onSuccess` and `onIncomplete`, declared context outputs on the exit their executor writes them on (`onSuccess` for `HTTPRequestExecutor`), and the flow's variables on a `VARIABLES` node's `onSuccess`.
3. Run a forward dataflow pass with two bitsets per node: **must**, the intersection over all incoming edges (on every path), and **may**, the union (on some path). Loops are iterated until neither set changes.
4. A `CALL` node produces the built-in signals its callee produces on every path to its `END`, computed for the callee the same way. `FLOW` and input signals produced inside a callee are not visible to the caller in phase 1.
5. Filter by context: the flow type, and the user types and agent types of the owner's organization unit for schema signals (see *Shared flows*). Built-in signals with no `producedBy` exist everywhere.

| Signal a rule uses | Result |
|---|---|
| In **must** | Accepted |
| In **may** only | `W_SIGNAL_SOMETIMES_ABSENT`: on the other paths the rule is unknown and the `undecided` exit decides |
| In neither | `E_SIGNAL_UNAVAILABLE` |

The cost is proportional to the number of nodes and edges times the number of signals divided by 64. The same result answers `POST /flows/rules/signals`, so the Console picker offers only signals that can exist at the node.

A node that is not reachable from `START` has no paths. The analysis reports it as unreachable, and `signals` returns the catalogue for the context with `reachable: false` (see *API*).

### Save path: validation, compilation and tests

When a flow is created, updated, restored to an earlier version, imported, loaded from a declarative file, or sent to `validate`, every decision node goes through:

1. **Parse** the `decision` block into `ir.Decision`. Unknown fields are refused and defaults are filled in.
2. **Structure:** the checks in *Decision node*.
3. **Leaves:** known signal and operator; the operand matches the operator's `Right` (`value`, list or `ref`); qualifiers allowed by the operator; options valid; limits respected.
4. **Comparators:** a literal that the signal's declared comparator cannot read raises `W_INCOMPARABLE_LITERAL`; an operator whose needs the signal's declared comparator cannot meet raises `W_OPERATOR_COMPARATOR`.
5. **Availability:** as above.
6. **Lints:** a rule that can never be true (`W_NEVER_TRUE`), and a rule that can never decide because an earlier rule always does (`W_SHADOWED_RULE`). These are best-effort checks, not proofs.
7. **Compile** the node into a plan (below). A node that fails to compile is reported, never silently skipped.
8. **Tests:** each test runs against the plan using only the values it supplies. Signals in `facts` have those values, signals in `unresolved` are unresolved, and every other signal is absent. Time-based operators compare against the test's `now`. A test whose outcome differs from `expect` raises `E_TEST_FAILED`.

The same checks apply on every path, with the same result:

- **Declarative flows** are validated at every server start, as other declarative resources are. An error, including a failing test, stops the start-up and names the flow and node. A change that invalidates a declarative flow, such as a lowered limit or a schema change in a declarative user type, is therefore caught at the next start, not at run time.
- **Restoring a version** validates that version's decision nodes against the current registries and schemas before it becomes active, and refuses with `400 FLM-1051` if they have errors. A version saved under older registries cannot become active without passing today's checks.

The rule validator collects every diagnostic rather than stopping at the first. Each diagnostic has `path`, `nodeId`, `ruleId`, `code`, `severity`, `message` and, where possible, `suggestion` (for example the closest signal name).

| Code | Severity | Meaning |
|---|---|---|
| `E_UNKNOWN_SIGNAL`, `E_UNKNOWN_OPERATOR` | error | The name is not registered |
| `E_OPERAND` | error | `value` and `ref` both or neither, or a form the operator refuses |
| `E_ARITY` | error | A group with fewer than two children, or a negation without exactly one |
| `E_OPTIONS` | error | Options invalid for the operator |
| `E_GRAMMAR_VERSION` | error | Unsupported grammar version |
| `E_DUPLICATE_RULE_ID` | error | Two rules with the same `id` |
| `E_UNKNOWN_NODE` | error | A `nextNode` that is missing or not in the flow |
| `E_MISSING_EXIT` | error | `default` or `undecided` missing |
| `E_NO_RULES` | error | `rules` is empty |
| `E_FORBIDDEN_FIELD` | error | A field a decision node must not have |
| `E_LIMIT` | error | A limit exceeded |
| `E_SIGNAL_UNAVAILABLE` | error | The signal exists on no path into the node |
| `E_OUTPUT_NAME` | error | An extension step's node ID or field, or a context output key, does not form a valid signal name |
| `E_OUTPUT_NOT_STORED` | error | An `outputs` key that is not in the step's `responseKeys` or `responseMapping` |
| `E_CONTEXT_OUTPUT_CONFLICT` | error | Two steps declare the same context key with a different `comparator` or `multi` |
| `E_CONTEXT_OUTPUT_UNDECLARED` | error | A step writes a context key that another step declares, without declaring it |
| `E_CONTEXT_KEY_RESERVED` | error | A step in a flow with a decision node declares or maps a key the platform keeps its own state in |
| `E_TEST_FAILED` | error | A node test failed |
| `E_DECISION_CYCLE` | error | A cycle through a decision node with no `PROMPT` node in it |
| `W_SIGNAL_SOMETIMES_ABSENT` | warning | The signal exists on some paths only |
| `W_INCOMPARABLE_LITERAL`, `W_OPERATOR_COMPARATOR` | warning | The literal or operator cannot work with the signal's declared comparator |
| `W_NEVER_TRUE`, `W_SHADOWED_RULE` | warning | A rule that can never decide |
| `W_SUBJECT_TRUST` | warning | A rule reads a signal whose value the client chooses (trust `subject`) |
| `W_SKIP_GUARD_DEPRECATED` | warning | A node keeps an existing skip guard, which is deprecated |
| `W_SHARED_SCHEMA_SIGNALS` | warning | A sharing policy is saved for a flow whose rules read schema signals, which units the flow is shared with may not have |

Errors refuse a save. Warnings are returned and the save goes ahead. Create and update return `400` with `FLM-1051` and the first error in the description; `validate` returns the full list.

The existing flow validator returns the first structural error it finds. `validate` runs it on the same draft and adds its error to the list as a diagnostic, so an author sees structural and rule problems together.

**Compilation** has three passes:

- **Lower:** signal names become integer handles; literals are classified by comparator; each leaf gets an ID and a path; the signals a node uses are grouped into stages by cost class (`local`, then `store`).
- **Optimise:** nested groups of the same kind are flattened; `not not p` becomes `p`; a long list literal becomes a hash set; inside a group, children are ordered cheapest first. Rule order never changes, because in `FIRST` it is meaning. Reordering children inside a group cannot change a result, because the three-valued `all` and `any` are commutative and leaves have no side effects.
- **Generate:** each node of the tree becomes a Go closure `func(*Frame) Truth` with its handles and classified literals bound.

```go
type Plan struct {
    Key       PlanKey          // flowID, flowVersion, nodeID, grammarVersion
    Rules     []CompiledRule   // author order: closure, nextNode, leaf IDs
    Default   Exit
    Undecided Exit
    Signals   []SignalHandle
    Stages    [][]SignalHandle // [[local...], [store...]]
    LeafCount int
    Summary   []string         // plain-language reading of each rule
}
```

A plan is immutable and shared by concurrent executions. Compiling the same rules against the same registries produces the same plan.

### Plans at run time and caching

Plans are never stored. The graph builder compiles each decision node's plan when it builds a flow's graph, and stores it on the node. Graphs are already cached per server in `core/graph_cache.go` and rebuilt when the flow's active version changes. The staleness check stays the comparison of two version numbers; it does not read or hash schemas.

A compiled plan cannot go stale, because nothing it depends on can change under it:

- **Built-in registries** change only with a server upgrade, and graphs are held in memory, so a restart rebuilds them.
- **Schemas.** The entity type service refuses a schema change that would break the signal of an attribute a decision node uses, naming the flow and node (see *Attribute changes*). Adding an attribute changes no existing plan. A declarative user or agent type is checked the same way at start-up, through the validation of declarative flows.
- **Groups.** A group ID that a rule uses never changes. A deleted group simply has no members.

A server that does not know an operator or signal a flow uses therefore never meets one at run time. It refuses to load such a flow, and never skips the rule.

**Attribute changes.** The dependency registry (`internal/system/resourcedependency`) finds the resources that use one whole resource, by type and ID, and is built around deletion. It cannot tell which attribute of a type a flow uses, so it gains two resource types, `userTypeAttribute` and `agentTypeAttribute`, whose ID is `<typeId>#<attribute>`.

- Saving a flow registers nothing. The flow management service answers a lookup by scanning the decision nodes of active flows for `user.<attribute>` or `agent.<attribute>`, as it already scans node properties for connections, and reports each flow it finds with behaviour `restrict`.
- When a user or agent type is updated, the entity type service compares the old and new schema and, for each attribute whose change affects a signal, asks the registry for its users. If a flow uses one, the update is refused, naming the flow and node. Deleting a type asks the same for each of its attributes.

Changes that affect a signal, and are refused while a rule uses the attribute:

- removing or renaming the attribute;
- changing its type, including from a single value to an array, or the item type of an array;
- marking it as a credential, which removes its signal;
- deleting the type;
- changing the type's organization unit so that the flow's owner no longer uses it.

Other changes, such as the display name, `required`, `unique` or validation rules, do not affect a rule and are not checked. Changing between `string`, `email` and `mobile` keeps the `text` comparator and changes only the sensitivity, so it is allowed.

### Decision node execution

```go
func (n *decisionNode) Execute(ctx *providers.NodeContext) (*common.NodeResponse, *tidcommon.ServiceError) {
    frame := eval.Acquire(n.plan)
    defer eval.Release(frame)
    var out Outcome
    for _, stage := range n.plan.Stages {
        resolver.Resolve(ctx, stage, frame) // a failed source leaves its signals unresolved
        out = hitPolicy(n.plan, frame)      // signals not fetched yet are unresolved
        if out.Settled {
            break
        }
    }
    return &common.NodeResponse{
        Status:     common.NodeStatusForward,
        NextNodeID: out.NextNode,
        Decision:   trace.Build(n.plan, frame, out), // added to FLOW_NODE_EXECUTION_COMPLETED by the engine
    }, nil
}
```

- **Staged resolution.** The `local` stage reads the node context: runtime data, user inputs, the request and the application. The `store` stage reads the identified subject's attributes, type and groups through the entity provider, in one batch. Flow requests carry no deadline, so the store stage has its own timeout, `flow.decision.store_timeout_ms`, as the extension executor has for its call. A source that fails or times out leaves its signals unresolved; it never fails the node.
- **Early exit.** After each stage the engine evaluates with unfetched signals unresolved, so they are `U`. `Settled` is true only when no value an unfetched signal could take would change the outcome. A rule that is `U` because of an unfetched signal never settles; the next stage runs. Only a `U` from a signal that was fetched, or whose source failed, can select the `undecided` exit. This is safe because three-valued logic is monotone: replacing a `U` with `T` or `F` never turns a `T` into `F` or the reverse. A rule set whose first rule is decided by local data never reads the entity store.
- **Allocation.** Frames come from a pool and are sized from the plan, so a steady-state evaluation allocates nothing on the heap.
- **No side effects.** The decision node writes nothing to runtime data, the user or the store. It cannot fail: every problem becomes `U`, and `U` routes through the `undecided` exit.
- **Targets.** At the default maximum size, with every signal local, evaluation excluding resolution is at most 50 µs at p99, with zero heap allocations in steady state. Validation and compilation take at most 10 ms per decision node at save.

### Conformance

The evaluator is checked against an independent implementation:

- a **reference evaluator**, written from this specification only, interprets the rule IR directly, with no compilation or optimisation, and is used only in tests;
- a **conformance corpus** of rule IR, input values and the expected exit and leaf truths, shared by both evaluators;
- **fuzzing** generates rules and values and requires both evaluators to agree on the outcome and every leaf truth;
- **property tests** check the three-valued laws (commutativity of `all` and `any`, `not not p` equals `p`, De Morgan), that staged evaluation gives the same outcome as resolving every signal first, and that an incomparable leaf is never `F`.

### Observability

The engine already publishes `FLOW_NODE_EXECUTION_COMPLETED` for every node. For a decision node, it adds the decision trace the node returns, under `decision`. There is no separate decision event.

| Field under `decision` | Value |
|---|---|
| `flowVersion` | The flow version whose rules decided. A declarative flow always reports `1`, so its trace does not tell two edits of the file apart. |
| `selectedBy` | `RULE`, `DEFAULT` or `UNDECIDED` |
| `ruleId`, `nextNode` | The decision |
| `rules` | Per rule: `id` and truth |
| `leaves` | Per evaluated leaf: path, signal name, truth, reason (`MATCH`, `NO_MATCH`, `UNRESOLVED`, `ABSENT`, `INCOMPARABLE`, `NOT_EVALUATED`) and comparator |
| `subjectSignals` | Names of the evaluated signals whose value the client chooses (trust `subject`) |
| `stages` | The stages used |
| `durationMicros` | Resolution and evaluation time |

The execution, flow, node and flow type are already on the event. The trace carries no signal values, so no personal data leaves the server through it.

Metrics per flow and node: decisions by exit, the rate of `undecided` and `default` outcomes, the rate of incomparable leaves, the stages used, and evaluation latency. A rising `undecided` rate shows a failing source.

### Data model

No table changes. The feature reuses existing tables:

| Table | Use |
|---|---|
| `FLOW_VERSION.NODES` (configuration database) | Decision nodes, their rules and tests, and the `outputs` property of extension and HTTP request steps, inside the existing JSON. Each save creates a version as today, so rules are versioned, restored and exported with the flow. |
| Declarative flow files (file-based store) | Decision nodes inside the flow file. The file-based store has no versions or restore, so the rules of a declarative flow are versioned only by the source control that holds the file. |
| `ENTITY_TYPES.SCHEMA_DEF` (configuration database) | Read to generate schema signals for user types and agent types. |
| `ENTITY.ATTRIBUTES`, `ENTITY.TYPE`, `GROUP`, `GROUP_MEMBER_REFERENCE` (entity database) | Read at run time for `user.*` signals. Never written by the engine. |
| `RUNTIME_STORE`, namespace `flow:state` (runtime database) | Holds extension answers, context outputs and user inputs inside the existing flow context. No new fields. |

Compiled plans, registries and evaluation frames live in memory only and are rebuilt on first use after a restart.

### API

**Flow management API** (`api/flow-management.yaml`):

- the `Node.type` enum gains `DECISION`;
- `Node` gains `decision`, of type `DecisionDefinition`, defined in the same file next to `Node`;
- create, update and restore refuse an invalid decision node with `400 FLM-1051`.
- `Node.condition` stays, marked `deprecated: true`; create and update refuse a new guard with `400 FLM-1054` (see *Deprecating the skip guard*).

**Rule endpoints.** Defined in `api/flow-management.yaml` as well. No API file references another, and the documentation build merges schemas by name, so the rule endpoints sit with the `Node` and `DecisionDefinition` schemas they use. All routes require OAuth2 with the `system` scope, as the other flow management routes do. They are not under `/flow/meta` or `/flow/execute`, which are public. `/flows/rules` is a fixed path next to `/flows/{flowId}`; flow IDs are UUIDs and literal segments take precedence in the router, so the two never collide.

| Method and path | Request | Response |
|---|---|---|
| `GET /flows/rules/meta` | none | `200`, `{grammarVersion, registryVersion, limits, operators[], comparators[]}`, with `ETag` set to `registryVersion` |
| `POST /flows/rules/signals` | `{flow?, nodeId?, context?, category?, query?, includeUnavailable?}` | `200`, `{nodeId?, reachable?, registryVersion, signals[]}`; `400 FLM-1052`, `FLM-1053` or `FLM-1027` |
| `POST /flows/rules/validate` | `{flow, nodeIds?, context?, runTests?}` | `200`, `{valid, registryVersion, diagnostics[], nodes[{nodeId, summary[], tests}]}`; `400 FLM-1052`, `FLM-1053` or `FLM-1027` |

Both `POST` endpoints read `context` and node IDs the same way and refuse them with the same errors: `FLM-1053` for a node ID that is not in the draft, `FLM-1027` (the existing invalid organization unit error) for an unknown organization unit, and `FLM-1052` for an unknown application or any other request that cannot be read. An unknown value in the body is invalid input, so it is `400`, never `404`.

- `meta` describes the rule language: each operator's `name`, `since`, `kind`, accepted `right` operands, `qualifiers`, `options` schema and `phrases`; each comparator's `name` and inference order. It does not list signals.
- `signals` without `nodeId` returns the catalogue for the context: every signal that can exist for the flow type, application and organization unit, without availability. With `flow` and `nodeId` it returns the signals at that node, each with `availability` (`EVERY`, `SOME`, or `NONE` when `includeUnavailable` is set) and `producedBy`. For a node that is not reachable from `START`, it returns the catalogue with `reachable: false`. `category` and `query` filter the list.
- `validate` never saves. A draft with problems is `200` with `valid: false`; `400` is for a request that cannot be read. Test results per node carry `passed`, `failed` and, for each failure, `name`, `expected`, `actual` and the decision trace built from the test's own values.

| Code | Constant | Meaning |
|---|---|---|
| `FLM-1052` | `ErrorInvalidRulesRequest` | The rule request cannot be read |
| `FLM-1053` | `ErrorRulesNodeNotFound` | `nodeId` is not a node of the draft |
| `FLM-1051` | `ErrorInvalidDecision` | Create, update or restore refused because a decision node has errors |
| `FLM-1054` | `ErrorSkipGuardDeprecated` | A create or update adds a skip guard (`condition`), which is deprecated; a decision node replaces it |

Codes up to `FLM-1050` are used by other flow management errors. The numbers are checked against `main` again before the implementation merges.

**MCP tools** (`internal/flow/mgt/tools.go`). Agents author flows through MCP, so they get the same surface as the Console:

- `create_flow` and `update_flow` accept `DECISION` nodes. Their input schema includes `DecisionDefinition`, and a refused save returns every diagnostic, not only the first;
- `get_flow_rule_meta`, `list_flow_signals` and `validate_flow_rules` call `meta`, `signals` and `validate`, with the same requests, results and authorization.

### UI

The Console calls signals *values*; the rest of this section uses the Console's words.

**Flow builder, decision node.** A node with a decision icon and the step name in its header, and one exit row per rule, numbered in the order the rules are checked, followed by *Otherwise* and *Cannot decide*. Each exit has its own handle, colored by kind: rules, *Otherwise* and *Cannot decide* differ, and the color is never the only cue. An exit that leads nowhere is marked until it is connected. A rule that reads a value available on some paths only shows a *Some paths* badge.

```text
⑂ Choose MFA options                      ⚙ 🗑
  ① Partner units: email code only     ──●
  ② Treasury: passkey required         ──●
  ③ Recent sign-in: skip MFA  Some paths ──●
  → Otherwise                          ──●
  ? Cannot decide                      ──●
```

**Decision properties panel.** The panel lists the rules in the order they are checked. Each rule is a card with its number, its name, the rule read as a sentence ("If *Groups* is *Payment approvers* and *Application* is *Treasury portal*"), its diagnostics, and a *Go to* list of the flow's steps. Choosing a step in *Go to* connects the exit and draws the edge on the canvas; drawing the edge on the canvas changes *Go to* in the same way. A card has *Edit*, *Move up*, *Move down* and *Remove* buttons; rules are reordered with the buttons, not by dragging. Under the rules, a section titled *When no rule picks a path* holds *Otherwise* and *Cannot decide*, each with its own *Go to* and a line saying when it is taken. *Add rule* opens the rule editor for a new rule.

```text
Rules are checked from the top. The first one that matches picks the path.
┌ ① Partner units: email code only          Edit ↑ ↓ 🗑 ┐
│ If [Partner unit] is [Yes]                            │
│ Go to [Email OTP View ▾]                              │
└───────────────────────────────────────────────────────┘
WHEN NO RULE PICKS A PATH
  Otherwise       None of the rules match.             Go to [Choose an MFA method ▾]
  Cannot decide   A value a rule needs is missing.     Go to [Choose an MFA method ▾]
```

**Rule editor.** A side sheet over the panel, with a solid background. Nothing changes on the node until the administrator applies the rule; *Cancel* discards the edits. It holds:

- the rule's name and rule ID. The ID is checked as it is typed against the rule ID pattern and the node's other rules;
- the conditions: *If [All | Any | None] of these are true*, then one row per condition, each with the value to check, the operator and the value to compare with, and *Add condition*. *All* is stored as `all`, *Any* as `any`, and *None* as `not` around `any`. A single condition is stored on its own. The editor does not offer nested groups or a negate switch; to send different combinations to the same step, the administrator adds another rule with the same next step. A rule whose stored condition nests groups, written through the API, MCP or a declarative file, opens read-only: the administrator can rename it, change its ID or its step, and the condition is kept as it is;
- *Then go to*, the step the rule leads to;
- a preview that draws the rule as a flow chart: each condition feeds a diamond labelled *ALL*, *ANY* or *NONE*, or *RESULT* for a single condition, and three arrows leave it. *True* leads to the rule's step, *False* to the next rule by number and name, or to *Otherwise* and its step on the last rule, and *Unknown* to *Cannot decide* and its step, noting that later rules are not checked. Conditions on values available on some paths only carry the badge, and an exit that leads nowhere is marked;
- the rule's diagnostics.

```text
If [All|Any|None] of these are true
 [User · Groups        ▾] [is      ▾] [Payment approvers ×]      🗑
 [Application · App…   ▾] [is      ▾] [Treasury portal ×]        🗑
 + Add condition
Then go to [Passkey View ▾]
Preview
   [Groups include Payment approvers]  [Application is Treasury portal]
                     └──────────┬──────────┘
                              ◇ ALL
            True ┌──────────────┼──────────────┐ Unknown
      Go to Passkey View   False: Check rule 3   Cannot decide → Choose an MFA method
```

**Operator and value fields.** The operator list follows the operator descriptors from `meta`, and each operator is offered in its positive and negative phrasing; choosing a negative phrasing stores `not` around the operator. The value field follows both the operator and the value being checked:

- a presence operator shows no value field;
- a value declared `boolean` offers *Yes* and *No*, stored as `true` and `false`;
- a value declared `number` takes a number, and a value declared `instant` or `duration` takes a date or a duration;
- an operator that accepts lists takes several values, entered one at a time;
- `user.groups`, `agent.groups` and `application.id` take a choice from the organization's groups or applications, searched by name. The Console shows names and stores IDs, so a rule never compares an ID with a name, and a value that no longer names a group or application is shown as its ID with a warning;
- qualifiers the operator offers, such as *Ignore case* and *Every value must match*, show as checkboxes under the row, and *Compare with another value* switches the value field to a second value picker (`ref`).

The three fields of a row are drawn alike, at the same height and with the same border.

**Value picker.** Opened from the first field of a condition row, as a dialog. It has a search field, the categories down the side, in the order *User*, *Agent*, *Application*, *Session*, *Request*, *Collected from user*, *Flow variables* and *Runtime values*, and the values of the chosen category. Search looks across categories. Each value shows its display name, its signal name, its kind (*Text*, *Number*, *Yes/No*, *Date and time*, *Duration*, and *list* for a multi-valued signal) and a *Some paths only* badge when it exists on some paths into the node only. A short line at the foot explains the highlighted value or the category. Request headers and query parameters ask for a name after they are chosen, and warn that the client can send any value and that rules using it get a warning (`W_SUBJECT_TRUST`). The list comes from `signals` for the node. On a node that is not connected yet, the picker offers the whole catalogue with the notice "Connect this node to the flow to see only the values that exist where it runs."

```text
[Search values                                    ]
 User                  Partner unit      var.partnerUnit    Yes/No
 Application           MFA methods       var.mfaMethods     Text list  Some paths only
 Session
 Request
 Collected from user
▸Flow variables
 Runtime values
 Partner unit is set per organization unit in the flow's sharing settings.
```

**Diagnostics.** The panel and the rule editor show each diagnostic beside the rule, condition or exit its `path` names. The Console words each diagnostic from its `code` and `params`, in the administrator's language, and never shows the server's `message`, which is written for API clients. A code the Console does not know is shown with a generic message and the code.

**Tests in the Console.** Phase 1 has no Console view of node tests. Tests are written through the management API, MCP and declarative files, and run as described in *Save path*. The Console keeps a node's `tests` unchanged when it saves the flow, and shows a failing test as a diagnostic of the node.

**Flow builder, extension step.** The step gains an Outputs list under Stored fields, where each stored field can be given a display name, a comparator, a sensitivity and whether it holds a list.

**Flow builder, HTTP request step.** The step gains the same Outputs list under its response mapping, with one row per mapped key. A key with an output appears in the value picker under Runtime values with its display name, and the picker shows `ctx.<key>` as its name.

### Configuration

| Key | Level | Default | Meaning |
|---|---|---|---|
| `flow.decision.max_rules_per_node` | deployment | 32 | Rules per decision node, at most 64 |
| `flow.decision.max_depth` | deployment | 6 | Nesting depth of a condition, at most 8 |
| `flow.decision.max_leaves_per_node` | deployment | 128 | Leaves per decision node, at most 256 |
| `flow.decision.store_timeout_ms` | deployment | 2000 | Time allowed for the store stage of one decision; when it passes, the stage's signals are unresolved |

The list-literal cap of 1000 values, the test limits, the comparator inference order and the event fields are constants, not configuration.

## Requirements

### R1. A flow routes on ordered rules

**Requirement:** An administrator can add a decision node that sends the flow to one of several next nodes based on rules, with a default and an undecided exit.

**Acceptance criteria:**

- **AC1.1:** Given a decision node whose first rule is true, when the flow reaches it, then the flow continues at that rule's `nextNode` and no later rule is evaluated.
- **AC1.2:** Given a decision node whose rules are all false, when the flow reaches it, then the flow continues at the `default` exit's `nextNode`.
- **AC1.3:** Given a decision node whose first rule is false and second rule is unknown, and a third rule that is true, when the flow reaches it, then the flow continues at the `undecided` exit's `nextNode`.
- **AC1.4:** Given a decision node without a `default` or `undecided` exit, or with no rules, when the flow is saved, then the save is refused with `400 FLM-1051`.
- **AC1.5:** Given a decision node with `executor`, `prompts` or `onSuccess`, when the flow is saved, then the save is refused with `400 FLM-1051`.
- **AC1.6:** Given a rule whose `nextNode` names no node in the flow, when the flow is saved, then the save is refused.
- **AC1.7:** Given a node with `condition`, when a flow is created with it through the API, an MCP tool or the importer, then it is refused with `400 FLM-1054`; when a flow whose current version has no guard on that node is updated to add one, then it is refused with `400 FLM-1054`.
- **AC1.8:** Given a decision node whose exit leads back to it through task execution nodes only, with no `PROMPT` node in the cycle, when the flow is saved, then the save is refused with `E_DECISION_CYCLE`; given the same cycle with a `PROMPT` node in it, then the save succeeds.
- **AC1.9:** Given a stored flow version with `condition` saved before the upgrade, when an execution reaches the guarded node and the key does not match, then the flow continues at `onSkip` as before; when the flow is updated with the guard unchanged, then the save succeeds with `W_SKIP_GUARD_DEPRECATED`; when it is updated without the guard, then the save succeeds without it.
- **AC1.10:** Given a social sign-in flow generated by the Console, when it is generated after the upgrade, then its provisioning step has no `condition`; an eligible user is provisioned and an ineligible user with an existing account continues to the next step, as before.
- **AC1.11:** Given a fresh installation, when the default self attribute verification flow is loaded, then it has no `condition`; a user verifying an email address reaches `generate_email_otp`, and a user verifying a mobile number reaches `generate_mobile_otp`.
- **AC1.12:** Given the starter template *Self Attribute Verification* or *Self Attribute Verification with Email Link*, when a flow is created from it, then the flow has no `condition`, routes on `flow.recipientType` with a decision node, and its node tests pass.
- **AC1.13:** Given a declarative flow with `condition`, when the server starts, then the flow loads and runs with the guard, and the log names the flow and node in a deprecation warning.

### R2. Conditions combine checks with AND, OR and NOT

**Requirement:** A rule's condition can combine leaf checks with `all`, `any` and `not`, nested up to the configured depth, using the 12 operators.

**Acceptance criteria:**

- **AC2.1:** Given `all` of a true and an unknown leaf, when evaluated, then the result is unknown; given `all` of a false and an unknown leaf, then the result is false.
- **AC2.2:** Given `any` of a true and an unknown leaf, when evaluated, then the result is true; given `any` of a false and an unknown leaf, then the result is unknown.
- **AC2.3:** Given `not` of an unknown leaf, when evaluated, then the result is unknown.
- **AC2.4:** Given a condition nested deeper than `flow.decision.max_depth`, when the flow is saved, then the save is refused with `E_LIMIT`; given a group with one child, then it is refused with `E_ARITY`.
- **AC2.5:** Given `user.groups` with the IDs of `employees` and `payments-approver`, when `eq` with the ID of `payments-approver` is evaluated, then it is true; with `every: true`, then it is false.
- **AC2.6:** Given `input.username` with value `alice@example.com`, when `contains "@"` is evaluated, then it is true.
- **AC2.7:** Given a signal that is absent, when `exists` is evaluated, then it is false; when `eq` is evaluated, then it is unknown with reason `ABSENT`.
- **AC2.8:** Given a signal whose source failed, when `exists` or `isEmpty` is evaluated, then it is unknown with reason `UNRESOLVED`, never false.
- **AC2.9:** Given a multi-valued signal with values `["5", "n/a"]`, when `gte 18` is evaluated, then it is unknown; with values `["30", "n/a"]`, then it is true.

### R3. Comparison does not depend on declared types

**Requirement:** Operators work on numbers, times, durations, booleans and text without a type declared on the operator, and a comparison that makes no sense is unknown. Equality on a signal that declares no comparator compares spelling.

**Acceptance criteria:**

- **AC3.1:** Given `extension.age_service.age` with value `"30"` and no declared comparator, when `gte 18` is evaluated, then it is true.
- **AC3.2:** Given `user.postalCode` declared as text with value `"0123"`, when `eq "123"` is evaluated, then it is false.
- **AC3.3:** Given runtime data `ssoAuthTime` holding the Unix seconds of a time 40 days in the past, when `session.authTime olderThan P30D` is evaluated, then it is true.
- **AC3.7:** Given `extension.kyc.dateOfBirth` declared `instant` with value `2008-03-01` and a node test with `now: 2026-02-28T12:00:00Z`, when `olderThan P18Y` is evaluated, then it is false; with `now: 2026-03-01T00:00:01Z`, then it is true.
- **AC3.8:** Given two durations `P1M` and `P30D`, when `gt` is evaluated, then the leaf is unknown with reason `INCOMPARABLE`.
- **AC3.9:** Given a node test without `now` on a rule that uses `olderThan`, when the test runs, then the `olderThan` leaf is unknown with reason `UNRESOLVED`, whatever the server clock reads.
- **AC3.10:** Given `extension.kyc.verifiedOn` declared `instant` with value `2026-03-01`, when `gt 2026-03-01T05:00:00Z` is evaluated, then it is false, because the date is read as `2026-03-01T00:00:00Z`.
- **AC3.4:** Given a signal with value `"thirty"`, when `gte 18` is evaluated, then the leaf is unknown with reason `INCOMPARABLE`.
- **AC3.5:** Given two text values `"10"` and `"9"`, when `gt` is evaluated, then the leaf is unknown, never true or false.
- **AC3.6:** Given a rule saved before a new comparator is registered, when the server is upgraded, then the rule's comparisons and outcomes are unchanged.
- **AC3.11:** Given `extension.crm.accountNumber` with value `"00123"` and no declared comparator, when `eq 123` is evaluated, then it is false; with value `"123"`, then it is true.
- **AC3.12:** Given `extension.crm.limit` with value `"10.00"` and no declared comparator, when `eq 10` is evaluated, then it is false, and when `gte 10` is evaluated, then it is true; given the same output declared `number`, when `eq 10` is evaluated, then it is true.

### R4. Missing data never grants access

**Requirement:** A value that is missing, or whose source fails, makes the condition unknown, and the decision node never fails the flow because of it.

**Acceptance criteria:**

- **AC4.1:** Given a rule on `user.groups` and an entity store that does not answer within `flow.decision.store_timeout_ms`, when the flow reaches the node, then the leaf is unknown with reason `UNRESOLVED`, the node takes the `undecided` exit, and the flow does not fail.
- **AC4.2:** Given `not eq user.groups` with the ID of `admin` and an unavailable entity store, when evaluated, then the result is unknown, not true.
- **AC4.3:** Given an extension step that answered `FAILED`, when a later decision node reads its output, then the signal is absent and the leaf is unknown.
- **AC4.4:** Given a user type attribute that a decision node uses, when an administrator removes or renames it, changes its type, marks it as a credential or deletes the type, then the entity type service refuses the change and names the flow and node; when the administrator changes only its display name or validation rules, then the change succeeds.
- **AC4.5:** Given a rule `exists user.department` and an unavailable entity store, when evaluated, then the result is unknown, not false.
- **AC4.6:** Given a first rule on `user.groups` and a second rule decided true by local signals, when the node is evaluated, then the store stage runs before the outcome is chosen, and the local stage alone never selects the `undecided` exit.

### R5. Rules can use platform, user, input, request, extension and context values

**Requirement:** Rules can name built-in signals, schema attributes of the identified user's or agent's type, values the user entered, the flow's variables, request headers and query parameters, declared outputs of extension steps, and declared values that a step writes to the flow context.

**Acceptance criteria:**

- **AC5.1:** Given a user type with a `number` attribute `employeeGrade`, when the signals for a node after identification are requested, then `user.employeeGrade` is listed, declared `number`, with trust `directory`.
- **AC5.2:** Given a user type attribute marked `credential`, when signals are requested, then it is not listed and a rule naming it is refused with `E_UNKNOWN_SIGNAL`.
- **AC5.3:** Given a prompt that collects `email`, when signals for a later node are requested, then `input.email` is listed with category `USER_COLLECTED` and trust `subject`, and `PASSWORD_INPUT` inputs are not listed.
- **AC5.4:** Given a request with header `X-Network-Zone: corporate`, when `request.header.x-network-zone eq corporate` is evaluated, then it is true.
- **AC5.5:** Given an extension step `age_service` with `responseKeys: [age]`, when a later rule uses `extension.age_service.age`, then the save succeeds; when the step has no `responseKeys`, then the rule is refused with `E_UNKNOWN_SIGNAL`.
- **AC5.6:** Given a rule naming a raw runtime-data key such as `attemptCount` or `ssoAuthTime`, when the flow is saved, then it is refused with `E_UNKNOWN_SIGNAL`.
- **AC5.7:** Given an extension step whose `outputs` names a field not in `responseKeys`, when the flow is saved, then it is refused with `E_OUTPUT_NOT_STORED`; given an extension step whose ID is `age-service` and whose output a rule uses, then it is refused with `E_OUTPUT_NAME`.
- **AC5.8:** Given two groups named `payments-approver` in different organization units, and a rule on the ID of one, when a member of the other group reaches the node, then the leaf is false.
- **AC5.9:** Given a flow used by users and agents, and an agent identified by it, when a rule on `user.groups` is evaluated, then it is unknown with reason `ABSENT`, and `exists agent.id` is true.
- **AC5.10:** Given a rule with `request.header.X-Network-Zone` in any position, when the flow is saved, then `W_SUBJECT_TRUST` is returned; when the node runs, then the trace lists `request.header.X-Network-Zone` in `subjectSignals` and carries no header value.
- **AC5.11:** Given an extension step that answered `INCOMPLETE` with a `responseKeys` field, when a decision node on its `onIncomplete` path reads that field, then the signal is resolved.
- **AC5.12:** Given an extension output `roles` declared `multi: true` and an answer `{"roles": ["admin", "audit"]}`, when `extension.svc.roles eq audit` is evaluated, then it is true; with `every: true`, then it is false; with `{"roles": []}`, then `exists` is false.
- **AC5.13:** Given an extension output `roles` without `multi` and an answer `{"roles": ["admin"]}`, when `extension.svc.roles eq admin` is evaluated, then it is unknown with reason `UNRESOLVED`; given an output declared `multi: true` and an answer `{"roles": [{"name": "admin"}]}`, then it is unknown with reason `UNRESOLVED`.
- **AC5.14:** Given an extension output `score` without `multi` and an answer `{"score": 1e3}`, when `extension.svc.score gte 1000` is evaluated, then it is true; given a string answer `{"score": "[1]"}`, then the signal is resolved with the single text value `[1]`.
- **AC5.15:** Given `IdentifyingExecutor` in `check_state` mode that finds two matching accounts, when a later rule evaluates `flow.entityState eq ambiguous`, then it is true.
- **AC5.16:** Given a federated sign-in after which the executor did not set `userEligibleForProvisioning`, when `flow.userEligibleForProvisioning eq true` is evaluated, then it is false, not unknown.
- **AC5.17:** Given a shared flow with a boolean variable `requireMfa` that organization unit A sets to `true` and unit B leaves at the default `false`, when a user of unit A reaches a decision node after the `VARIABLES` node and `var.requireMfa eq true` is evaluated, then it is true; for a user of unit B, then it is false.
- **AC5.18:** Given an HTTP request step that maps `unitTier` and declares it in `outputs`, when signals for a later node are requested, then `ctx.unitTier` is listed with category `RUNTIME` and trust `external`; given the same mapping without an `outputs` entry, then a rule naming `ctx.unitTier` is refused with `E_UNKNOWN_SIGNAL`, and `{{ctx(unitTier)}}` in a later step still resolves.
- **AC5.19:** Given two steps on different branches that both declare `unitTier` as `text`, when a decision node after the branches join reads `ctx.unitTier`, then the save succeeds without `W_SIGNAL_SOMETIMES_ABSENT`; when one of them declares it `number`, then the save is refused with `E_CONTEXT_OUTPUT_CONFLICT`; when one of them maps it without declaring it, then the save is refused with `E_CONTEXT_OUTPUT_UNDECLARED`.
- **AC5.20:** Given an HTTP request step without `failOnError` whose request fails, when a later decision node evaluates `ctx.unitTier eq gold`, then the leaf is unknown with reason `ABSENT` and the flow takes the `undecided` exit.
- **AC5.21:** Given a flow with a decision node and an HTTP request step that maps a field to `ssoAuthTime`, when the flow is saved, then it is refused with `E_CONTEXT_KEY_RESERVED`.
- **AC5.22:** Given an output `mfaMethods` declared `multi: true` and an answer whose `mfaMethods` is `["passkey", "email"]`, when `ctx.mfaMethods eq email` is evaluated, then it is true; given an output without `multi` and the same answer, then it is unknown with reason `UNRESOLVED`.

### R6. Rules only use signals that can exist at the node

**Requirement:** For each decision node, the server knows which signals exist on every path, on some paths, or on none, and validates rules against that.

**Acceptance criteria:**

- **AC6.1:** Given a decision node reached only through `age_service`'s `onSuccess`, when a rule uses `extension.age_service.age`, then no availability diagnostic is raised.
- **AC6.2:** Given a second path to the node that skips `age_service`, when the flow is validated, then `W_SIGNAL_SOMETIMES_ABSENT` is returned and the save succeeds.
- **AC6.3:** Given a decision node before any step that identifies the user, when a rule uses `user.groups`, then the save is refused with `E_SIGNAL_UNAVAILABLE`.
- **AC6.4:** Given a flow with a loop back to an earlier prompt, when it is validated, then validation completes, and a signal produced on every path into the decision node, including the path through the loop, is accepted without an availability diagnostic.
- **AC6.5:** Given a decision node not connected to `START`, when signals are requested for it, then the response has `reachable: false` and lists the catalogue for the context.
- **AC6.6:** Given an executor that sets the authenticated user, when its metadata has no `user.id` output, then the unit test suite fails.
- **AC6.7:** Given a decision node reached only through `prepare_verification`'s `onSuccess`, when a rule uses `flow.recipientType`, then no availability diagnostic is raised; given a decision node before it, then the save is refused with `E_SIGNAL_UNAVAILABLE`.
- **AC6.8:** Given an executor that writes `recipientType`, `entityState` or `userEligibleForProvisioning` to runtime data, when its metadata does not declare the matching signal, then the unit test suite fails.
- **AC6.9:** Given a decision node that a route reaches before the `VARIABLES` node, when a rule uses `var.requireMfa`, then the save is refused with `E_SIGNAL_UNAVAILABLE`.
- **AC6.10:** Given a flow shared with an organization unit whose user type has no `employeeGrade` attribute, when a user of that unit reaches a rule on `user.employeeGrade`, then the leaf is unknown with reason `ABSENT` and the node takes the `undecided` exit; when the sharing policy is created, then the response carries `W_SHARED_SCHEMA_SIGNALS`.

### R7. Problems are reported before a flow is saved

**Requirement:** An author or a tool can validate a draft flow and receive every problem at once, with the exact location of each.

**Acceptance criteria:**

- **AC7.1:** Given a draft with an unknown signal and a missing `undecided` exit, when `validate` is called, then both diagnostics are returned with their paths, and `valid` is `false`.
- **AC7.2:** Given a draft with a misspelt signal `user.group`, when `validate` is called, then `E_UNKNOWN_SIGNAL` carries the suggestion `user.groups`.
- **AC7.3:** Given a draft with only warnings, when it is saved, then the save succeeds and a later `validate` returns the warnings.
- **AC7.4:** Given a draft that is not reachable from `START`, when `validate` is called, then the existing reachability error is returned as a diagnostic alongside the rule diagnostics.
- **AC7.5:** Given any `validate` call, when it completes, then nothing is saved.

### R8. Decision nodes carry tests

**Requirement:** A decision node can carry test scenarios that run on save and in `validate`, using only the values they supply.

**Acceptance criteria:**

- **AC8.1:** Given a test whose facts make the first rule true and whose `expect` is that rule's `nextNode`, when the flow is saved, then the test passes.
- **AC8.2:** Given a test with `unresolved: [user.groups]` expecting the `default` exit while the first rule uses `user.groups`, when the flow is saved, then the save is refused with `E_TEST_FAILED`, and `validate` reports expected and actual next node with the trace.
- **AC8.3:** Given a test run, when it evaluates, then no store, session, runtime data or external service is read.
- **AC8.4:** Given `validate` with `runTests: false`, when it completes, then no test results are returned.
- **AC8.5:** Given a declarative flow whose node test fails, when the server starts, then start-up stops and names the flow and node.
- **AC8.6:** Given an earlier flow version whose decision node no longer validates, when it is restored, then the restore is refused with `400 FLM-1051` and the active version is unchanged.
- **AC8.7:** Given a decision node with more than 32 tests, when the flow is saved, then the save is refused with `E_LIMIT`.

### R9. Clients discover the rule language and the signals

**Requirement:** The Console and agents can discover operators, comparators and limits, and the signals available for a context or a node, without hard-coding them.

**Acceptance criteria:**

- **AC9.1:** Given `GET /flows/rules/meta`, when it returns, then it lists the 12 operators with `kind`, `right`, `qualifiers` and `phrases`, the comparators, the limits, and an `ETag` equal to `registryVersion`.
- **AC9.2:** Given a new operator registered on the server, when `meta` is requested, then the operator is listed and `registryVersion` has changed.
- **AC9.3:** Given `signals` with only a context, when it returns, then it lists signals without `availability`; given `flow` and `nodeId`, then each signal carries `availability` and `producedBy`.
- **AC9.4:** Given `signals` with `category: USER_COLLECTED`, when it returns, then only `input.*` signals are listed.
- **AC9.5:** Given a caller without the `system` scope, when any rule endpoint is called, then it returns `401` or `403`.
- **AC9.6:** Given `signals` or `validate` with an unknown organization unit in `context`, when it returns, then it is `400 FLM-1027`; given a `nodeId` not in the draft, then it is `400 FLM-1053`.
- **AC9.7:** Given an agent using MCP, when it calls `create_flow` with a decision node that has two errors, then the result lists both diagnostics; when it calls `validate_flow_rules`, then the result matches `POST /flows/rules/validate`.

### R10. Decisions are fast and bounded

**Requirement:** A decision node adds negligible latency to a flow, and its size is bounded.

**Acceptance criteria:**

- **AC10.1:** Given a decision node at the default maximum size with all signals local, when it is evaluated, then p99 evaluation time, excluding resolution, is at most 50 µs, and a benchmark shows zero heap allocations per evaluation in steady state.
- **AC10.2:** Given a decision node whose first rule is decided by local signals, when it is evaluated, then the entity store is not read.
- **AC10.3:** Given a flow with decision nodes at the default maximum size, when it is saved, then validation and compilation complete within 10 ms per node.
- **AC10.4:** Given more rules than `flow.decision.max_rules_per_node`, when the flow is saved, then the save is refused with `E_LIMIT`.
- **AC10.5:** Given the same rules evaluated by the compiled evaluator and by the reference evaluator on generated inputs, when the conformance suite runs, then their outcomes and leaf truths are identical.

### R11. Every decision is observable

**Requirement:** Each decision publishes an event and metrics that explain it, without exposing personal data.

**Acceptance criteria:**

- **AC11.1:** Given a decision, when it completes, then the `FLOW_NODE_EXECUTION_COMPLETED` event for the node carries `decision`, with the selected exit, the deciding rule, each rule's truth and each evaluated leaf's reason, and no other event is published for it.
- **AC11.2:** Given a decision on `input.email`, when the event is published, then it contains the signal name and no value.
- **AC11.3:** Given repeated decisions taking the `undecided` exit, when metrics are read, then the undecided rate for that node reflects them.

### R12. Administrators build decision nodes in the Console

**Requirement:** An administrator can add and configure a decision node in the flow builder without writing JSON.

**Acceptance criteria:**

- **AC12.1:** Given the flow builder, when an administrator adds a decision node, then it shows one exit per rule plus *Otherwise* and *Cannot decide*, and the flow cannot be saved until every exit is connected.
- **AC12.2:** Given the value picker, when an administrator opens it on a connected node, then it lists only the values from `signals` for that node, grouped by category and searchable across categories, each with its kind and a badge for values available on some paths only.
- **AC12.3:** Given a presence operator, when it is selected, then no value field is shown; given an operator whose descriptor offers `ci`, then an ignore-case toggle is shown; given a value declared `boolean`, then the value field offers *Yes* and *No*.
- **AC12.4:** Given an administrator who chooses *is not*, when the rule is saved, then the stored condition is `not` around `eq`.
- **AC12.5:** Given a decision node with diagnostics, when the administrator opens it, then each diagnostic is shown beside the rule, condition or exit it concerns, worded by the Console from its `code` and `params`; given a node with `tests`, when the administrator edits a rule and saves the flow, then `tests` are unchanged.
- **AC12.6:** Given an extension step, when an administrator adds an output with a display name and a comparator, then `outputs` is stored and the signal appears in the picker under Runtime values with that display name.
- **AC12.7:** Given an HTTP request step with a response mapping, when an administrator adds an output for a mapped key, then `outputs` is stored and `ctx.<key>` appears in the picker under Runtime values with that display name.
- **AC12.8:** Given a rule on `user.groups`, when an administrator picks the group *Payment approvers*, then the stored value is that group's ID and the rule is shown with the name; given a stored ID that names no group, then the rule shows the ID with a warning.
- **AC12.9:** Given the rule editor, when an administrator chooses *None* with two conditions, then the stored condition is `not` around `any` of them; given a rule whose stored condition nests groups, when it is opened, then the condition is shown read-only and kept unchanged when the rule is applied.
- **AC12.10:** Given the rule editor for a rule that is not the last, when it is open, then the preview shows *True* leading to the rule's step, *False* leading to the next rule, and *Unknown* leading to *Cannot decide* and its step; for the last rule, *False* leads to *Otherwise* and its step.
- **AC12.11:** Given a rule card in the panel, when the administrator chooses a step in *Go to*, then the exit is connected to that step on the canvas, replacing any edge it had.

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-11-04 | Initial specification, from design discussion #6298. |
| 0.2 | 2026-11-30 | Review changes: absent and unresolved signals, cycle check, group IDs, agent signals, client-controlled signals in the trace, time and multi-value semantics, `scale` deferred, dependency registry in place of the schema fingerprint, store timeout, decision fields on the node execution event, MCP tools, one `rules` package, open questions resolved, the skip guard removed. |
| 0.3 | 2026-12-11 | Equality on an undeclared signal compares text. Runtime signals `flow.recipientType`, `flow.entityState` and `flow.userEligibleForProvisioning`. The skip guard is deprecated instead of removed: new guards are refused, existing guards keep running, and the migration moves to a later release. The product's own flows and templates move to decision nodes. Review changes: the `unknown` arm renamed to the `undecided` exit and "arm" replaced by "exit", error codes renumbered to `FLM-1051`–`FLM-1054`, attribute-level dependency checks, variable signals, shared flows, and an example that does not rely on a client-controlled header. |
| 0.4 | 2026-12-16 | Context signals: values that a step writes to the flow context, starting with the HTTP request step's `responseMapping`, become `ctx.<key>` signals when the step declares them in `outputs`. One key can have several writers. Reserved runtime-data keys cannot be written in flows with decision nodes. Outputs on `HTTPRequestExecutor` move into scope. The UI section follows the Console design: a flat All, Any or None condition editor without groups or negation, a rule editor with a flow chart preview, *Go to* lists on the panel, a value picker with categories and search, value fields that follow the value's type, a group and application picker that stores IDs, diagnostics worded from their code, and no Console view of node tests in phase 1. Built-in signal `user.authenticated`. |
