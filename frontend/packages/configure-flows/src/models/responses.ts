// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ApiPaginationLink} from '@thunderid/types';
import type {FlowNodeType, FlowType} from './flows';

/**
 * Basic flow definition returned in list responses.
 */
export interface BasicFlowDefinition {
  /**
   * Unique identifier for the flow
   */
  id: string;
  /**
   * Type of flow (AUTHENTICATION or REGISTRATION)
   */
  flowType: FlowType;
  /**
   * Name of the flow
   */
  name: string;
  /**
   * URL-friendly handle for the flow (auto-generated from name)
   */
  handle: string;
  /**
   * The version number that is currently active
   */
  activeVersion: number;
  /**
   * ID of the organization unit that owns the flow
   */
  ouId: string;
  /**
   * ID of the project the flow belongs to, when it belongs to one
   */
  projectId?: string;
  /**
   * Timestamp when the flow was initially created
   */
  createdAt: string;
  /**
   * Timestamp when the flow was last modified
   */
  updatedAt: string;

  /**
   * Whether the flow is read-only and cannot be modified or deleted.
   */
  isReadOnly?: boolean;
  /**
   * False for a flow shared into the organization unit it is read in, which that unit cannot change.
   */
  isOwnedByOU?: boolean;
}

/**
 * Flow List Response
 *
 * Response structure for paginated flow list queries.
 * Contains pagination metadata along with the list of flows.
 */
export interface FlowListResponse {
  /**
   * Number of results that match the listing operation
   */
  totalResults: number;
  /**
   * Index of the first element of the page (offset + 1)
   */
  startIndex: number;
  /**
   * Number of elements in the returned page
   */
  count: number;
  /**
   * Array of basic flow information
   */
  flows: BasicFlowDefinition[];
  /**
   * Navigation links for pagination
   */
  links?: ApiPaginationLink[];
}

/**
 * Layout information for a flow node.
 */
export interface FlowNodeLayout {
  /**
   * Size of the node
   */
  size: {
    width: number;
    height: number;
  };
  /**
   * Position of the node
   */
  position: {
    x: number;
    y: number;
  };
}

/**
 * UI metadata for PROMPT nodes.
 */
export interface FlowNodeMeta {
  /**
   * UI components to render
   */
  components?: unknown[];
}

/**
 * Input definition for flow nodes.
 */
export interface FlowNodeInput {
  /**
   * Reference to the input component ID
   */
  ref?: string;
  /**
   * Input type (TEXT_INPUT, PASSWORD_INPUT, OTP_INPUT, etc.)
   */
  type: string;
  /**
   * The mapped attribute identifier
   */
  identifier: string;
  /**
   * Whether this input is required
   */
  required: boolean;
  /**
   * Value written to the flow before the executor runs. It fills the input only when no value is
   * available, unless {@link FlowNodeInput.constant} is set.
   */
  defaultValue?: string;
  /**
   * When true, {@link FlowNodeInput.defaultValue} always replaces any existing value for this input.
   */
  constant?: boolean;
}

/**
 * Action definition for PROMPT nodes.
 */
export interface FlowNodeAction {
  /**
   * Reference to the action component ID
   */
  ref: string;
  /**
   * ID of the next node to navigate to
   */
  nextNode: string;
  /**
   * Semantic action type forwarded to the next node's executor (e.g. `SUBMIT`, `REJECT`,
   * `CONFIRM`). Restored onto the element as `actionType` on load so a definition authored
   * outside the builder keeps its type when the flow is saved again.
   */
  type?: string;
  /**
   * Executor configuration for actions that trigger executors
   */
  executor?: FlowExecutor;
}

/**
 * A {@link FlowPrompt} represents a single logical prompt within a PROMPT node.
 * Inputs are associated with actions based on their shared container (BLOCK) in the
 * layout/metadata structure: only the inputs that are placed in the same BLOCK as
 * a given action (or its ancestors) are considered to belong to that action.
 *
 * This scoping rule is important when a PROMPT node contains multiple actions
 * (for example, several buttons) and different subsets of inputs should be
 * submitted or validated with each action.
 */
export interface FlowPrompt {
  /**
   * Input fields associated with this action. These are the inputs that share the
   * same container (BLOCK) hierarchy as the {@link FlowNodeAction} in the prompt structure.
   */
  inputs?: FlowNodeInput[];
  /**
   * The action for this prompt. This action is scoped to, and operates on, the
   * inputs defined in the same container (BLOCK) ancestry as this prompt.
   */
  action?: FlowNodeAction;
}

/**
 * Executor configuration for TASK_EXECUTION nodes.
 */
export interface FlowExecutor {
  /**
   * Name of the registered executor
   */
  name: string;
  /**
   * Input definitions for this executor
   */
  inputs?: FlowNodeInput[];
  /**
   * Additional executor properties
   */
  [key: string]: unknown;
}

/**
 * Node-level condition: the node runs when `key` resolves to `value`, otherwise the flow moves to `onSkip`.
 */
export interface FlowNodeCondition {
  key: string;
  value: string;
  onSkip?: string;
}

/**
 * Flow node definition matching the API specification.
 */
export interface FlowNode {
  /**
   * Unique identifier for the node within the flow
   */
  id: string;
  /**
   * Type of node
   */
  type: FlowNodeType;
  /**
   * Layout information for the node (position and size)
   */
  layout?: FlowNodeLayout;
  /**
   * UI metadata for PROMPT nodes
   */
  meta?: FlowNodeMeta;
  /**
   * Prompt definitions for PROMPT nodes.
   * Each prompt groups inputs with an action button.
   */
  prompts?: FlowPrompt[];
  /**
   * Node-level properties for configuration
   */
  properties?: Record<string, unknown>;
  /**
   * Executor configuration for TASK_EXECUTION nodes
   */
  executor?: FlowExecutor;
  /**
   * Variable declarations of a VARIABLES node, kept as they are.
   */
  inputs?: Record<string, unknown>[];
  /**
   * Next node ID on successful execution
   */
  onSuccess?: string;
  /**
   * Next node ID on failed execution
   */
  onFailure?: string;
  /**
   * Next node ID on incomplete execution
   */
  onIncomplete?: string;
  /**
   * Node a later, separate run of the flow starts at after this node hands the flow over (TASK_EXECUTION only)
   */
  onResume?: string;
  /**
   * Node a resend of the handoff replays the flow at; the current run never follows it (TASK_EXECUTION only)
   */
  onResend?: string;
  /**
   * For display-only PROMPT nodes: ID of the next node. Mutually exclusive with 'prompts'.
   */
  next?: string;
  /**
   * For display-only PROMPT nodes: textual message for non-verbose mode.
   */
  message?: string;
  /**
   * Node-level condition for execution
   */
  condition?: FlowNodeCondition;
  /**
   * Cross-flow reference for CALL nodes. Carries the ID of the flow to invoke.
   */
  flow?: {
    ref: string;
  };
}

/**
 * Request body for creating a new flow.
 */
export interface CreateFlowRequest {
  /**
   * Name of the flow
   */
  name: string;
  /**
   * URL-friendly handle for the flow (auto-generated from name)
   */
  handle: string;
  /**
   * Type of flow
   */
  flowType: FlowType;
  /**
   * ID of the organization unit that owns the flow. It cannot change once the flow is created. Required unless
   * `projectId` is given.
   */
  ouId?: string;
  /**
   * Places the flow in the project, in the system organization unit unless `ouId` names one of the project's.
   */
  projectId?: string;
  /**
   * List of nodes that define the flow graph
   */
  nodes: FlowNode[];
}

/**
 * Request body for updating an existing flow.
 */
export interface UpdateFlowRequest {
  /**
   * Name of the flow
   */
  name: string;
  /**
   * URL-friendly handle for the flow (auto-generated from name)
   */
  handle: string;
  /**
   * Type of flow
   */
  flowType: FlowType;
  /**
   * ID of the organization unit that owns the flow. It cannot change once the flow is created, so this has
   * to be the id the flow already has.
   */
  ouId: string;
  /**
   * List of nodes that define the flow graph
   */
  nodes: FlowNode[];
}

/**
 * Full flow definition response from the API.
 */
export interface FlowDefinitionResponse {
  /**
   * Unique identifier for the flow
   */
  id: string;
  /**
   * ID of the organization unit that owns the flow
   */
  ouId: string;
  /**
   * ID of the project the flow belongs to, when it belongs to one
   */
  projectId?: string;
  /**
   * Name of the flow
   */
  name: string;
  /**
   * URL-friendly handle for the flow (auto-generated from name)
   */
  handle: string;
  /**
   * Type of flow
   */
  flowType: FlowType;
  /**
   * The version number that is currently active
   */
  activeVersion: number;
  /**
   * List of nodes that define the flow graph
   */
  nodes: FlowNode[];
  /**
   * Timestamp when the flow was initially created
   */
  createdAt: string;
  /**
   * Timestamp when the flow was last modified
   */
  updatedAt: string;

  /**
   * Whether the flow is read-only and cannot be modified or deleted.
   */
  isReadOnly?: boolean;
  /**
   * False for a flow shared into the organization unit it is read in, which that unit cannot change.
   */
  isOwnedByOU?: boolean;
}

/**
 * A single resource that references a flow.
 */
export interface FlowUsage {
  resourceType: string;
  id: string;
  displayName: string;
  behaviorOnDelete: 'fallback' | 'cascade';
}

/**
 * Per-resource-type count of usages, keyed by resource type
 * (e.g. `application`, `agent`). Null when the counts could not be determined.
 */
export type FlowUsagesSummary = Record<string, number> | null;

/**
 * Response for the flow usages endpoint.
 * totalResults is null when usage data is unavailable; 0 means confirmed empty.
 */
export interface FlowUsagesResponse {
  totalResults: number | null;
  count: number;
  summary: FlowUsagesSummary;
  usages: FlowUsage[];
}
