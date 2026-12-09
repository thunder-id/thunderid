// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Edge, Node} from '@xyflow/react';
import generateResourceId from './generateResourceId';
import {getInputIdentifier, INPUT_ELEMENT_TYPES, toApiInputType} from './inputTypeMapping';
import {getPromptInputDefault} from './promptInputDefault';
import VisualFlowConstants from '../constants/VisualFlowConstants';
import {ActionTypes} from '../models/actions';
import type {Element} from '../models/elements';
import {ElementCategories, ElementTypes, ActionEventTypes, ButtonTypes} from '../models/elements';
import type {FlowNodeCondition} from '../models/responses';
import type {StepData} from '../models/steps';
import {ExecutionTypes, StepTypes, StaticStepTypes} from '../models/steps';

/**
 * Suffix used in edge sourceHandle to identify the connection point
 */
const NEXT_HANDLE_SUFFIX = `_${ActionTypes.Next}`;

/**
 * Layout information for a node
 */
interface NodeLayout {
  size: {
    width: number;
    height: number;
  };
  position: {
    x: number;
    y: number;
  };
}

/**
 * Default layout dimensions
 */
const DEFAULT_LAYOUT = {
  width: 200,
  height: 100,
};

/**
 * Flow node definition structure
 */
interface FlowNode {
  id: string;
  type: string;
  layout: NodeLayout;
  meta?: {
    components?: Record<string, unknown>[];
  };
  prompts?: FlowPrompt[];
  properties?: Record<string, unknown>;
  executor?: {
    name: string;
    inputs?: FlowInput[];
    [key: string]: unknown;
  };
  inputs?: Record<string, unknown>[];
  onSuccess?: string;
  onFailure?: string;
  onIncomplete?: string;
  onResume?: string;
  onResend?: string;
  next?: string;
  condition?: FlowNodeCondition;
  flow?: {ref: string};
}

/**
 * Flow input field definition
 */
interface FlowInput {
  ref: string;
  type: string;
  identifier: string;
  required: boolean;
  /** Value written to the flow when none is available, or always for a constant. */
  defaultValue?: string;
  /** Makes `defaultValue` replace any existing value. */
  constant?: boolean;
}

/**
 * Flow action definition
 */
interface FlowAction {
  ref: string;
  nextNode: string;
  /**
   * Semantic action type forwarded by the prompt node to the next executor
   * (e.g. `CONFIRM`, which tells the session sign-out executor the End-User
   * has confirmed).
   */
  type?: string;
  executor?: {
    name: string;
    [key: string]: unknown;
  };
}

/**
 * Flow prompt definition - groups inputs with an action
 */
interface FlowPrompt {
  inputs?: FlowInput[];
  action?: FlowAction;
}

/**
 * Flow graph structure
 */
interface FlowGraph {
  nodes: FlowNode[];
}

/**
 * Complete flow configuration with metadata
 */
interface FlowConfiguration {
  name: string;
  handle: string;
  flowType: string;
  nodes: FlowNode[];
}

/**
 * React Flow canvas data structure
 */
interface ReactFlowCanvasData {
  nodes: Node<StepData>[];
  edges: Edge[];
  viewport?: {
    x: number;
    y: number;
    zoom: number;
    rotation?: number;
  };
}

/**
 * Maps canvas step types to flow node types
 */
const STEP_TO_NODE_TYPE_MAP: Record<string, string> = {
  [StepTypes.View]: 'PROMPT',
  [StepTypes.Execution]: 'TASK_EXECUTION',
  [StepTypes.Rule]: 'DECISION',
  [StepTypes.End]: 'END',
  [StepTypes.Call]: 'CALL',
  [StaticStepTypes.Start]: 'START',
  [StaticStepTypes.UserOnboard]: 'END',
  [StaticStepTypes.Variables]: 'VARIABLES',
};

/**
 * Action element types whose prompt takes no inputs, regardless of the inputs their
 * container block holds. The runtime validates the selected action's inputs, so an
 * action that does not submit the surrounding form must not inherit them:
 * - A RESEND re-issues the very code its container's input is waiting for, so
 *   inheriting that input would block the resend on an empty field.
 * - A RICH_TEXT link navigates rather than submitting, so one sitting inside a
 *   credentials block would otherwise demand a username and password to fire.
 */
const INPUTLESS_ACTION_TYPES = new Set<string>([ElementTypes.Resend, ElementTypes.RichText]);

/**
 * Derives the eventType for ACTION category components based on buttonType
 */
export function deriveEventType(component?: Element & {buttonType?: string}): string {
  const buttonType = component?.buttonType;

  if (!buttonType) {
    return ActionEventTypes.Trigger;
  }

  switch (buttonType) {
    case ButtonTypes.Submit:
      return ActionEventTypes.Submit;
    case ButtonTypes.Button:
    default:
      return ActionEventTypes.Trigger;
  }
}

/**
 * Checks whether a block has input fields and exactly one ACTION button.
 * When true, the single button is the form's submit button and its eventType
 * should be promoted from TRIGGER to SUBMIT.
 */
export function shouldPromoteToSubmit(components: Element[]): boolean {
  const hasInputs = components.some((c) => INPUT_ELEMENT_TYPES.has(c.type));
  const actionCount = components.filter((c) => c.type === ElementTypes.Action).length;
  return hasInputs && actionCount === 1;
}

/** Matches the first `data-action-ref` attribute in a rich text's label and captures its value. */
const LABEL_ACTION_REF = /\sdata-action-ref\s*=\s*(?:"([^"]*)"|'([^']*)')/i;

/**
 * Resolves the ref a rich text's action is serialized with. An empty ref reaches here from a link
 * that was never authored; the label's own sentinel is then preferred, so the serialized action,
 * the prompt and the label all carry one value the runtime can match. The component id is the
 * last resort, used when the label has no sentinel either.
 *
 * TODO(#4658): drop once the ref is no longer duplicated into the label HTML.
 *
 * @param component - The rich text component.
 * @param ref - The authored ref, if any.
 * @returns The ref to serialize.
 */
function resolveRichTextActionRef(component: Element, ref: string | undefined): string {
  if (ref !== undefined && ref !== '') {
    return ref;
  }

  const label = (component as Element & {label?: string}).label;
  const sentinel = typeof label === 'string' ? LABEL_ACTION_REF.exec(label) : null;
  const labelRef = sentinel?.[1] ?? sentinel?.[2];

  return labelRef !== undefined && labelRef !== '' ? labelRef : component.id;
}

/**
 * Removes internal properties (variants, display, config, action) from components recursively.
 * These transformations prepare the component for the API payload.
 * Note: action is removed because actions are defined separately in the node's actions array.
 *
 * @param components - The components to clean.
 * @param promoteSubmit - Whether to promote the sole ACTION button's eventType to SUBMIT.
 */
function cleanComponents(components: Element[], promoteSubmit = false): Record<string, unknown>[] {
  return components.map((component) => {
    // Extract and remove internal properties (including action which is defined in node.actions
    // for ACTION/RESEND components). For RICH_TEXT, `action` is the SDK-facing wiring
    // (`{ref, eventType}`) and MUST be preserved end-to-end.
    // eslint-disable-next-line @typescript-eslint/no-unused-vars -- config is excluded from output
    const {variants, display, config, action, ...rest} = component as Element & {
      variants?: unknown;
      display?: unknown;
      config?: unknown;
      action?: unknown;
    };

    // Build the cleaned component
    const cleanedComponent: Record<string, unknown> = {
      ...rest,
    };

    // Preserve the SDK-facing `action` wiring on RICH_TEXT components so the runtime
    // renderer can dispatch the anchor click as a flow action. Only `ref` survives —
    // `onSuccess` is a canvas-only hint used by the widget-drop edge generator, and the
    // nextNode wiring lives in `prompts.action.nextNode` from `extractActionFromComponent`.
    // `action` is `null`, not `undefined`, once the author toggles the link off — the panel
    // writes an explicit disabled sentinel — so both have to be excluded before reading `ref`.
    // A present action is always serialized, even with no `ref` of its own: `extractPrompts`
    // emits a prompt for it, and the resolved ref has to be on the component too or the
    // runtime has a prompt it can never reach.
    if (component.type === ElementTypes.RichText && action !== undefined && action !== null) {
      const richTextAction = action as {ref?: string};
      cleanedComponent['action'] = {ref: resolveRichTextActionRef(component, richTextAction.ref)};
    }

    // For input field components, ensure ref property is set
    // ref is the attribute selected from the dropdown (e.g., 'username', 'email')
    if (INPUT_ELEMENT_TYPES.has(component.type)) {
      const componentWithProps = component as Element & {name?: string; ref?: string};
      const ref = componentWithProps.name ?? componentWithProps.ref ?? component.id;
      cleanedComponent['ref'] = ref;
      // The API names the boolean input BOOLEAN_INPUT and rejects the Console's CHECKBOX.
      cleanedComponent['type'] = toApiInputType(component.type);
    }

    // For ACTION category components, derive eventType based on context.
    // When a block has inputs and exactly one button, promote TRIGGER to SUBMIT.
    if (component.category === ElementCategories.Action) {
      cleanedComponent['eventType'] ??= deriveEventType(component as Element & {buttonType?: string});
      if (promoteSubmit && cleanedComponent['eventType'] === ActionEventTypes.Trigger) {
        cleanedComponent['eventType'] = ActionEventTypes.Submit;
      }
    }

    // Recursively clean nested components if present
    const nestedComponents = cleanedComponent['components'] as Element[] | undefined;
    if (nestedComponents && nestedComponents.length > 0) {
      cleanedComponent['components'] = cleanComponents(nestedComponents, shouldPromoteToSubmit(nestedComponents));
    }

    return cleanedComponent;
  });
}

/**
 * Extracts input field definitions from UI components
 */
function extractInputs(components: Element[]): FlowInput[] {
  const inputs: FlowInput[] = [];

  function processComponent(component: Element): void {
    // Check if this is an input field (type is now directly the input type like TEXT_INPUT, PASSWORD_INPUT, etc.)
    if (INPUT_ELEMENT_TYPES.has(component.type)) {
      // Extract ref (attribute) from top-level properties
      // ref is the attribute selected from the dropdown (e.g., 'username', 'email')
      const componentWithProps = component as Element & {name?: string; ref?: string; required?: boolean};
      const identifier = getInputIdentifier(component);

      const isRequired = componentWithProps.required ?? false;

      inputs.push({
        ref: component.id,
        type: toApiInputType(component.type),
        identifier,
        required: isRequired,
      });
    }

    // Recursively process nested components
    if (component.components && component.components.length > 0) {
      component.components.forEach(processComponent);
    }
  }

  components.forEach(processComponent);
  return inputs;
}

/**
 * Extracts prompts from UI components.
 * Each prompt groups an action with its associated inputs based on container structure.
 *
 * Scoping Rules:
 * 1. Inputs are scoped to their container block hierarchy.
 * 2. An action receives all inputs defined in its immediate container block AND any ancestor blocks.
 * 3. Actions without inputs (at top level or in a block with no inputs) get no inputs.
 *
 * Example Structure:
 * BLOCK A (Input 1)
 *   -> BLOCK B (Input 2, Action Submit)
 * Result: Prompt { action: Submit, inputs: [Input 1, Input 2] }
 */
function extractPrompts(components: Element[], nodeId: string, edges: Edge[]): FlowPrompt[] {
  const prompts: FlowPrompt[] = [];

  /**
   * Extracts inputs from a component tree (for a specific container)
   */
  function extractInputsFromContainer(containerComponents: Element[]): FlowInput[] {
    const inputs: FlowInput[] = [];

    function processForInputs(component: Element): void {
      if (INPUT_ELEMENT_TYPES.has(component.type)) {
        const componentWithProps = component as Element & {name?: string; ref?: string; required?: boolean};
        const identifier = getInputIdentifier(component);

        const defaultValue = getPromptInputDefault(component);

        inputs.push({
          ref: component.id,
          type: toApiInputType(component.type),
          identifier,
          required: componentWithProps.required ?? false,
          ...(defaultValue ? {defaultValue} : {}),
        });
      }

      if (component.components && component.components.length > 0) {
        component.components.forEach(processForInputs);
      }
    }

    containerComponents.forEach(processForInputs);
    return inputs;
  }

  /**
   * Extracts action from a component (single action only)
   */
  function extractActionFromComponent(component: Element): FlowAction | undefined {
    if (component.type === ElementTypes.Action || component.type === ElementTypes.Resend) {
      const action: FlowAction = {
        ref: component.id,
        nextNode: '',
      };

      const expectedHandle = `${component.id}${NEXT_HANDLE_SUFFIX}`;
      const connectedEdge = edges.find((edge) => edge.source === nodeId && edge.sourceHandle === expectedHandle);

      if (connectedEdge) {
        action.nextNode = connectedEdge.target;
      }

      if (component.action?.['executor']) {
        action.executor = component.action['executor'] as {name: string; [key: string]: unknown};
      }

      // Authored on the button itself, so it survives the connection being
      // redrawn; a prompt action only exists once the button is wired, which
      // the `nextNode` guard below enforces.
      if (component.actionType) {
        action.type = component.actionType;
      }

      return action.nextNode ? action : undefined;
    }

    // RICH_TEXT components with a wired action expose a source handle on the component
    // itself (id = `${component.id}${NEXT_HANDLE_SUFFIX}`), matching the button-handle
    // convention. An edge drawn from that handle to a target step becomes a prompt-action
    // `{ref: component.action.ref, nextNode: <target>}`. The `ref` value is author-defined
    // (matches the anchor's `data-action-ref` in the sanitized HTML for SDK-side click
    // dispatch); the handle id is component-scoped so the widget-drop edge generator can
    // wire it without knowing the ref.
    if (component.type === ElementTypes.RichText) {
      const richTextAction = (component as Element & {action?: {ref?: string}}).action;
      if (!richTextAction) {
        return undefined;
      }
      const expectedHandle = `${component.id}${NEXT_HANDLE_SUFFIX}`;
      const connectedEdge = edges.find((edge) => edge.source === nodeId && edge.sourceHandle === expectedHandle);
      if (!connectedEdge) {
        return undefined;
      }
      return {ref: resolveRichTextActionRef(component, richTextAction.ref), nextNode: connectedEdge.target};
    }

    return undefined;
  }

  /**
   * Processes a component and its children to extract prompts
   */
  function processComponent(component: Element, parentInputs: FlowInput[] = []): void {
    // Check if this component is an action
    const action = extractActionFromComponent(component);
    if (action) {
      // This action gets the parent's inputs (all accumulated up to this point), unless it is
      // one of the action types that never submits the surrounding form (see
      // INPUTLESS_ACTION_TYPES).
      const prompt: FlowPrompt = {action};
      if (parentInputs.length > 0 && !INPUTLESS_ACTION_TYPES.has(component.type)) {
        prompt.inputs = parentInputs;
      }
      prompts.push(prompt);
      return;
    }

    // If this is a BLOCK or container, extract its inputs and process children
    if (component.components && component.components.length > 0) {
      // Extract inputs strictly defined at this level (not deep recursive yet, as recursion happens via processComponent)
      // Note: extractInputsFromContainer is deep recursive, effectively grabbing all inputs in the subtree.
      // But for scoping, we want to pass these down.
      // Logic:
      // 1. Get inputs from this block (and sub-blocks if any, effectively "this container's inputs")
      // 2. Combine with parent inputs
      // 3. Pass to children
      const currentLevelInputs = extractInputsFromContainer([component]);
      // Combine parent inputs with current level inputs to support deep nesting (Block A -> Block B)
      const combinedInputs = [...parentInputs, ...currentLevelInputs];

      // Remove duplicates if any (though unlikely given unique IDs, strict accumulation is safer)
      const uniqueInputs = Array.from(new Map(combinedInputs.map((item) => [item.ref, item])).values());

      // Process each child component, passing the combined inputs
      component.components.forEach((child) => {
        processComponent(child, uniqueInputs);
      });
    }
  }

  // Process top-level components
  components.forEach((component) => {
    processComponent(component, []);
  });

  return prompts;
}

/**
 * Finds the primary next node from edges or step action.
 * Edges are the source of truth for connections - they represent the current
 * state of the canvas. The action.onSuccess property may be stale from when the
 * flow was loaded.
 */
function findNextNode(canvasNode: Node<StepData>, edges: Edge[]): string | undefined {
  // Try to find from edges (these are the source of truth for connections)
  // Exclude 'failure', 'incomplete', 'resume' and 'resend' edges, as they map to specific handles properties
  const outgoingEdges = edges.filter(
    (edge) =>
      edge.source === canvasNode.id &&
      edge.sourceHandle !== 'failure' &&
      !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX) &&
      !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX) &&
      !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX),
  );

  if (outgoingEdges.length > 0) {
    // Prefer edges without sourceHandle (default connection)
    const defaultEdge = outgoingEdges.find((edge) => !edge.sourceHandle);
    if (defaultEdge) {
      return defaultEdge.target;
    }

    // Otherwise use the first valid edge
    return outgoingEdges[0].target;
  }

  // No fallback to action.onSuccess — edges are the single source of truth.
  // Stale action.onSuccess values from the initial flow load may reference
  // deleted nodes and cause validation failures on save.
  return undefined;
}

/**
 * Transforms a React Flow canvas node to a flow node definition
 */
function transformNode(canvasNode: Node<StepData>, edges: Edge[]): FlowNode {
  const stepData = canvasNode.data;

  // Build the layout from canvas node position and measured dimensions
  const layout: NodeLayout = {
    size: {
      width: canvasNode.measured?.width ?? canvasNode.width ?? DEFAULT_LAYOUT.width,
      height: canvasNode.measured?.height ?? canvasNode.height ?? DEFAULT_LAYOUT.height,
    },
    position: {
      x: Math.round(canvasNode.position.x),
      y: Math.round(canvasNode.position.y),
    },
  };

  const flowNode: FlowNode = {
    id: canvasNode.id,
    type: STEP_TO_NODE_TYPE_MAP[canvasNode.type ?? ''] ?? canvasNode.type ?? 'UNKNOWN',
    layout,
  };

  // Persist node properties for every node type — they carry the user-set
  // displayName and executor-specific options.
  if (stepData?.properties && Object.keys(stepData.properties).length > 0) {
    flowNode.properties = stepData.properties;
  }

  // The builder has no editor for a node's condition, so it goes back as it was read
  if (stepData?.condition) {
    flowNode.condition = stepData.condition;
  }

  // Handle PROMPT nodes (VIEW steps with UI components)
  // Clean components to remove internal properties like variants
  if (canvasNode.type === StepTypes.View && stepData?.components) {
    flowNode.meta = {
      components: cleanComponents(stepData.components),
    };

    // Extract prompts with proper input-action association
    // Each action inside a BLOCK gets the inputs from that BLOCK
    // Actions without associated inputs (e.g. OAuth buttons) get no inputs
    const prompts = extractPrompts(stepData.components, canvasNode.id, edges);
    if (prompts.length > 0) {
      flowNode.prompts = prompts;
    } else if (stepData.components.length > 0) {
      // Display-only node: has display components but no action buttons — use 'next' for the connection
      const nextNodeId = findNextNode(canvasNode, edges);
      if (nextNodeId) {
        flowNode.next = nextNodeId;
      }
    }
  }

  // Handle END nodes with components
  if (canvasNode.type === StepTypes.End && stepData?.components) {
    flowNode.meta = {
      components: cleanComponents(stepData.components),
    };
  }

  // Handle TASK_EXECUTION nodes (EXECUTION steps)
  if (canvasNode.type === StepTypes.Execution) {
    // Add executor configuration
    if (stepData?.action?.executor?.name) {
      flowNode.executor = stepData.action.executor as {name: string; [key: string]: unknown};
    }

    // Add onSuccess connection
    const successNode = findNextNode(canvasNode, edges);
    if (successNode) {
      flowNode.onSuccess = successNode;
    }

    // Check for onFailure connection (if there's a sourceHandle named 'failure')
    const failureEdge = edges.find((edge) => edge.source === canvasNode.id && edge.sourceHandle === 'failure');
    if (failureEdge) {
      flowNode.onFailure = failureEdge.target;
    }

    // Check for onIncomplete connection (if there's a sourceHandle with incomplete suffix)
    const incompleteEdge = edges.find(
      (edge) =>
        edge.source === canvasNode.id &&
        edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX),
    );
    if (incompleteEdge) {
      flowNode.onIncomplete = incompleteEdge.target;
    }

    // Check for onResume connection (if there's a sourceHandle with resume suffix)
    const resumeEdge = edges.find(
      (edge) =>
        edge.source === canvasNode.id &&
        edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX),
    );
    if (resumeEdge) {
      flowNode.onResume = resumeEdge.target;
    }

    // Check for onResend connection (if there's a sourceHandle with resend suffix)
    const resendEdge = edges.find(
      (edge) =>
        edge.source === canvasNode.id &&
        edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX),
    );
    if (resendEdge) {
      flowNode.onResend = resendEdge.target;
    }

    // Note: inputs for TASK_EXECUTION nodes are collected in a second pass
    // after all nodes are transformed, since we need to look at preceding PROMPT nodes
  }

  // Handle DECISION nodes (RULE steps)
  if (canvasNode.type === StepTypes.Rule) {
    // Find all outgoing edges
    const outgoingEdges = edges.filter((edge) => edge.source === canvasNode.id);
    const nextNodes = outgoingEdges.map((edge) => edge.target);

    if (nextNodes.length > 0) {
      // For DECISION nodes, we use onSuccess for the primary path
      [flowNode.onSuccess] = nextNodes;
    }

    // Add decision properties if present (for conditions)
    if (stepData?.properties && Object.keys(stepData.properties).length > 0) {
      flowNode.properties = stepData.properties;
    }
  }

  // Handle VARIABLES nodes: the declarations go back as they were read
  if (canvasNode.type === StaticStepTypes.Variables) {
    const declarations = stepData?.['inputs'];
    if (Array.isArray(declarations)) {
      flowNode.inputs = declarations as Record<string, unknown>[];
    }

    const nextNode = findNextNode(canvasNode, edges);
    if (nextNode) {
      flowNode.onSuccess = nextNode;
    }

    const failureEdge = edges.find((edge) => edge.source === canvasNode.id && edge.sourceHandle === 'failure');
    if (failureEdge) {
      flowNode.onFailure = failureEdge.target;
    }
  }

  // Handle START nodes
  if (canvasNode.type === StaticStepTypes.Start) {
    const nextNode = findNextNode(canvasNode, edges);
    if (nextNode) {
      flowNode.onSuccess = nextNode;
    }
  }

  // Handle CALL nodes (cross-flow invocation)
  if (canvasNode.type === StepTypes.Call) {
    const callFlow = (stepData as (StepData & {flow?: {ref?: string}}) | undefined)?.flow;
    if (callFlow?.ref) {
      flowNode.flow = {ref: callFlow.ref};
    }

    const successNode = findNextNode(canvasNode, edges);
    if (successNode) {
      flowNode.onSuccess = successNode;
    }

    const failureEdge = edges.find((edge) => edge.source === canvasNode.id && edge.sourceHandle === 'failure');
    if (failureEdge) {
      flowNode.onFailure = failureEdge.target;
    }
  }

  // Handle END nodes (no additional processing needed for connections)
  // Components are already handled above

  return flowNode;
}

/**
 * Finds the PROMPT node that connects to the given TASK_EXECUTION node
 * by tracing back through the edges and actions.
 */
function findPrecedingPromptNode(
  targetNodeId: string,
  canvasNodes: Node<StepData>[],
  edges: Edge[],
): Node<StepData> | undefined {
  // Find edges that point to this node
  const incomingEdges = edges.filter((edge) => edge.target === targetNodeId);

  // Find the source nodes for incoming edges
  const sourceNodes = incomingEdges
    .map((edge) => canvasNodes.find((node) => node.id === edge.source))
    .filter((node): node is Node<StepData> => node !== undefined);

  // First, check if any source is directly a PROMPT (VIEW) node
  const directPromptNode = sourceNodes.find((node) => node.type === StepTypes.View);
  if (directPromptNode) {
    return directPromptNode;
  }

  // Check if any source is a START node and follow to find PROMPT
  const startNode = sourceNodes.find((node) => node.type === StaticStepTypes.Start);
  if (startNode) {
    const nextFromStart = findNextNode(startNode, edges);
    if (nextFromStart) {
      const nextNode = canvasNodes.find((node) => node.id === nextFromStart);
      if (nextNode?.type === StepTypes.View) {
        return nextNode;
      }
    }
  }

  return undefined;
}

/**
 * List of OAuth/OIDC executor names that require a 'code' input for OAuth callback.
 * These executors handle external authentication and don't inherit form inputs.
 */
const OAUTH_EXECUTOR_NAMES = new Set(['GoogleOIDCAuthExecutor', 'GithubOAuthExecutor']);

/**
 * Creates the standard OAuth code input for OAuth/OIDC executors.
 */
function createOAuthCodeInput(): FlowInput {
  return {
    ref: generateResourceId('input'),
    type: 'TEXT_INPUT',
    identifier: 'code',
    required: true,
  };
}

/**
 * Creates the consent decisions input for the ConsentExecutor.
 * The consent_decisions input carries the user's JSON-encoded consent choices.
 */
function createConsentDecisionsInput(): FlowInput {
  return {
    ref: generateResourceId('input'),
    type: 'CONSENT_INPUT',
    identifier: 'consent_decisions',
    required: true,
  };
}

/**
 * Returns a copy of an input derived from a prompt without the prompt's default, which applies to the
 * prompt only.
 */
function withoutDefault(input: FlowInput): FlowInput {
  const derived = {...input};
  delete derived.defaultValue;
  return derived;
}

/**
 * Adds an executor's constant inputs to the inputs derived for it. A constant replaces a derived
 * input with the same identifier.
 */
function withConstantInputs(inputs: FlowInput[], constants: FlowInput[]): FlowInput[] {
  if (constants.length === 0) {
    return inputs;
  }

  return [
    ...inputs.filter((input) => !constants.some((constant) => constant.identifier === input.identifier)),
    ...constants,
  ];
}

/**
 * Collects inputs for TASK_EXECUTION nodes from their preceding PROMPT nodes.
 * This is done in a second pass after all nodes are transformed.
 * Returns a new array of flow nodes with inputs added where applicable.
 *
 * Note: OAuth/OIDC executors (Google, GitHub, etc.) receive a standard 'code' input
 * for handling the OAuth callback, rather than inheriting form inputs.
 */
function collectInputsForExecutionNodes(
  flowNodes: FlowNode[],
  canvasNodes: Node<StepData>[],
  edges: Edge[],
): FlowNode[] {
  return flowNodes.map((flowNode) => {
    if (flowNode.type !== 'TASK_EXECUTION') {
      return flowNode;
    }

    // If executor already has user-configured inputs, preserve them. Constants alone do not count:
    // they fix a value but do not say which inputs the executor takes from the preceding prompt.
    const configuredInputs = flowNode.executor?.inputs ?? [];
    if (configuredInputs.some((input) => !input.constant)) {
      return flowNode;
    }

    const constants = configuredInputs.filter((input) => input.constant);
    const executorName = flowNode.executor?.name;

    // OAuth/OIDC executors get a standard 'code' input for OAuth callback
    if (executorName && OAUTH_EXECUTOR_NAMES.has(executorName)) {
      return {
        ...flowNode,
        executor: {
          ...flowNode.executor,
          name: executorName,
          inputs: withConstantInputs([createOAuthCodeInput()], constants),
        },
      };
    }

    // ConsentExecutor gets a fixed consent_decisions input.
    // Consent inputs are not standard form fields, so they cannot be inferred from the
    // preceding PROMPT node's visual component tree via extractInputs.
    if (executorName === 'ConsentExecutor') {
      return {
        ...flowNode,
        executor: {
          ...flowNode.executor,
          name: executorName,
          inputs: withConstantInputs([createConsentDecisionsInput()], constants),
        },
      };
    }

    // Find the preceding PROMPT node
    const precedingPromptNode = findPrecedingPromptNode(flowNode.id, canvasNodes, edges);

    if (!precedingPromptNode?.data?.components) {
      return flowNode;
    }

    // A chooser offers several alternatives from one screen, each with its own inputs. Prefer the
    // inputs of the option that routes here, already scoped by extractPrompts, over every input on
    // the screen: the latter makes this executor demand fields that a different option collects.
    // When several options route here, require only the inputs they all collect: each action already
    // validates its own fields, and requiring the rest would stall the options that lack them.
    // Screens with no matching prompt (display-only views wired through `next`) still fall back to
    // the whole component tree.
    const routingPrompts =
      flowNodes
        .find((node) => node.id === precedingPromptNode.id)
        ?.prompts?.filter((prompt) => prompt.action?.nextNode === flowNode.id) ?? [];

    const inputs =
      routingPrompts.length > 0
        ? routingPrompts
            .map((prompt) => prompt.inputs ?? [])
            .reduce((shared, next) =>
              shared.filter((input) => next.some((other) => other.identifier === input.identifier)),
            )
        : extractInputs(precedingPromptNode.data.components);

    if (inputs.length > 0 && flowNode.executor?.name) {
      return {
        ...flowNode,
        executor: {
          ...flowNode.executor,
          name: flowNode.executor.name,
          inputs: withConstantInputs(inputs.map(withoutDefault), constants),
        },
      };
    }

    return flowNode;
  });
}

/**
 * Assigns consent_decisions input to prompt actions that route back to a ConsentExecutor.
 *
 * Consent prompts are special: the CONSENT_INPUT display elements live inside a
 * CONSENT_PURPOSE block but aren't standard form fields. Both the "Allow" and
 * "Deny" actions route back to the ConsentExecutor and must carry the
 * consent_decisions input so the executor can process the user's choices.
 *
 * Flow graph structure:
 *   ConsentExecutor --onIncomplete--> Consent PROMPT
 *   Consent PROMPT  --Allow action--> ConsentExecutor  (needs consent_decisions)
 *   Consent PROMPT  --Deny action-->  ConsentExecutor  (needs consent_decisions)
 */
function assignConsentInputsToPromptNodes(flowNodes: FlowNode[]): FlowNode[] {
  // Find all ConsentExecutor nodes
  const consentExecutorIds = new Set(
    flowNodes
      .filter((node) => node.type === 'TASK_EXECUTION' && node.executor?.name === 'ConsentExecutor')
      .map((node) => node.id),
  );

  if (consentExecutorIds.size === 0) {
    return flowNodes;
  }

  // Build a map of which PROMPT nodes are the onIncomplete target of a ConsentExecutor
  const consentPromptIds = new Set(
    flowNodes
      .filter((node) => consentExecutorIds.has(node.id) && typeof node.onIncomplete === 'string')
      .map((node) => node.onIncomplete!),
  );

  // For each consent PROMPT node, add consent_decisions to the actions
  // that route back to the ConsentExecutor. Both Allow and Deny actions
  // will receive this input.
  return flowNodes.map((node) => {
    if (node.type !== 'PROMPT' || !consentPromptIds.has(node.id) || !node.prompts) {
      return node;
    }

    const consentInput = createConsentDecisionsInput();
    const prompts = node.prompts.map((prompt) => {
      if (!prompt.action || !consentExecutorIds.has(prompt.action.nextNode)) {
        return prompt;
      }

      return {
        ...prompt,
        inputs: prompt.inputs ? [...prompt.inputs, consentInput] : [consentInput],
      };
    });

    return {
      ...node,
      prompts,
    };
  });
}

/**
 * Main transformer function that converts React Flow canvas data to flow graph format
 *
 * @param canvasData - The output from React Flow's toObject() method
 * @returns The flow graph structure
 */
export function transformReactFlow(canvasData: ReactFlowCanvasData): FlowGraph {
  // Transform each React Flow canvas node to a flow node
  const flowNodes: FlowNode[] = canvasData.nodes.map((canvasNode) => transformNode(canvasNode, canvasData.edges));

  // Second pass: collect inputs for TASK_EXECUTION nodes from preceding PROMPT nodes
  const nodesWithInputs = collectInputsForExecutionNodes(flowNodes, canvasData.nodes, canvasData.edges);

  // Third pass: assign consent inputs to the correct PROMPT node actions.
  // ConsentExecutor's onIncomplete points to the consent PROMPT view. Any
  // action that routes back to the ConsentExecutor (both Allow and Deny) gets
  // the consent_decisions input.
  const nodesWithConsentInputs = assignConsentInputsToPromptNodes(nodesWithInputs);

  return {
    nodes: nodesWithConsentInputs,
  };
}

/**
 * Validates the flow graph structure
 *
 * @param flowGraph - The flow graph to validate
 * @returns An array of validation errors (empty if valid)
 */
export function validateFlowGraph(flowGraph: FlowGraph): string[] {
  const errors: string[] = [];
  const nodeIds = new Set(flowGraph.nodes.map((node) => node.id));

  // Check for duplicate node IDs
  const duplicateIds = flowGraph.nodes.map((node) => node.id).filter((id, index, arr) => arr.indexOf(id) !== index);

  if (duplicateIds.length > 0) {
    errors.push(`Duplicate node IDs found: ${duplicateIds.join(', ')}`);
  }

  // Validate node connections
  flowGraph.nodes.forEach((node) => {
    // Check onSuccess references
    if (node.onSuccess && !nodeIds.has(node.onSuccess)) {
      errors.push(`Node ${node.id}: onSuccess references non-existent node ${node.onSuccess}`);
    }

    // Check onFailure references
    if (node.onFailure && !nodeIds.has(node.onFailure)) {
      errors.push(`Node ${node.id}: onFailure references non-existent node ${node.onFailure}`);
    }

    // Check onIncomplete references
    if (node.onIncomplete && !nodeIds.has(node.onIncomplete)) {
      errors.push(`Node ${node.id}: onIncomplete references non-existent node ${node.onIncomplete}`);
    }

    // Check onResume references
    if (node.onResume && !nodeIds.has(node.onResume)) {
      errors.push(`Node ${node.id}: onResume references non-existent node ${node.onResume}`);
    }

    // Check onResend references
    if (node.onResend && !nodeIds.has(node.onResend)) {
      errors.push(`Node ${node.id}: onResend references non-existent node ${node.onResend}`);
    }

    // Check condition onSkip references
    if (node.condition?.onSkip && !nodeIds.has(node.condition.onSkip)) {
      errors.push(`Node ${node.id}: condition.onSkip references non-existent node ${node.condition.onSkip}`);
    }

    // Check action nextNode references (via prompts)
    if (node.prompts) {
      node.prompts.forEach((prompt: FlowPrompt) => {
        if (prompt.action && !nodeIds.has(prompt.action.nextNode)) {
          errors.push(
            `Node ${node.id}, action ${prompt.action.ref}: nextNode references non-existent node ${prompt.action.nextNode}`,
          );
        }
      });
    }

    // Validate next field for display-only PROMPT nodes
    if (node.next !== undefined) {
      if (!node.next) {
        errors.push(`Node ${node.id}: next must be a non-empty string`);
      } else if (!nodeIds.has(node.next)) {
        errors.push(`Node ${node.id}: next references non-existent node ${node.next}`);
      } else if (node.next === node.id) {
        errors.push(`Node ${node.id}: next must not reference itself`);
      }

      if (node.prompts && node.prompts.length > 0) {
        errors.push(`Node ${node.id}: next and prompts are mutually exclusive`);
      }
    }
  });

  // Check for at least one START node
  const startNodes = flowGraph.nodes.filter((node) => node.type === 'START');
  if (startNodes.length === 0) {
    errors.push('Flow must have at least one START node');
  }

  // Check for at least one END node
  const endNodes = flowGraph.nodes.filter((node) => node.type === 'END');
  if (endNodes.length === 0) {
    errors.push('Flow must have at least one END node');
  }

  // SSO pairing: mirrors the backend contract so an invalid pairing never
  // reaches the API, even when live validation could not see the executors.
  const sessionNodeIds = new Set(
    flowGraph.nodes.filter((node) => node.executor?.name === ExecutionTypes.Session).map((node) => node.id),
  );
  const referencedSessionIds = new Set<string>();

  flowGraph.nodes.forEach((node) => {
    if (node.executor?.name !== ExecutionTypes.SSOCheck) {
      return;
    }

    const checkpointRef = node.properties?.['checkpointRef'];
    if (typeof checkpointRef !== 'string' || checkpointRef === '') {
      errors.push(`Node ${node.id}: SSO check must reference a session checkpoint via checkpointRef`);
    } else if (!sessionNodeIds.has(checkpointRef)) {
      errors.push(`Node ${node.id}: checkpointRef references non-existent session node ${checkpointRef}`);
    } else {
      referencedSessionIds.add(checkpointRef);
    }
  });

  sessionNodeIds.forEach((sessionNodeId) => {
    if (!referencedSessionIds.has(sessionNodeId)) {
      errors.push(`Node ${sessionNodeId}: session node is not referenced by any SSO check`);
    }
  });

  return errors;
}

/**
 * Creates a complete flow configuration with metadata
 *
 * @param canvasData - The output from React Flow's toObject() method
 * @param flowName - The name of the flow
 * @param flowType - The type of flow (e.g., 'AUTHENTICATION', 'LOGIN_FLOW')
 * @returns The complete flow configuration with metadata
 */
export function createFlowConfiguration(
  canvasData: ReactFlowCanvasData,
  flowName = 'New Flow',
  flowHandle = 'new-flow',
  flowType = 'AUTHENTICATION',
): FlowConfiguration {
  const flowGraph = transformReactFlow(canvasData);

  return {
    name: flowName,
    handle: flowHandle,
    flowType,
    nodes: flowGraph.nodes,
  };
}

export type {FlowNode, FlowInput, FlowAction, FlowGraph, FlowConfiguration, ReactFlowCanvasData};
