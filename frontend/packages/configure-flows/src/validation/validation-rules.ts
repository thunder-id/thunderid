// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Edge, Node} from '@xyflow/react';
import {createElement} from 'react';
import {Trans} from 'react-i18next';
import VisualFlowConstants from '../constants/VisualFlowConstants';
import {ActionEventTypes, BlockTypes, ElementCategories, ElementTypes, PromptActionTypes} from '../models/elements';
import type {Element as FlowElement} from '../models/elements';
import Notification, {NotificationType} from '../models/notification';
import type {Resource} from '../models/resources';
import {ExecutionTypes, StaticStepTypes, StepTypes} from '../models/steps';
import type {StepData} from '../models/steps';
import {getExecutorInputs, hasInvalidInputConfig} from '../utils/executorInputs';
import {getInputIdentifier, INPUT_ELEMENT_TYPES} from '../utils/inputTypeMapping';
import {isParentOrganizationUnitUnset} from '../utils/parentOrganizationUnit';

/** Placeholder a flow template carries until a sender is assigned. */
const SENDER_ID_PLACEHOLDER = '{{SENDER_ID}}';

/**
 * A single field that must have a non-empty value on a resource.
 */
export interface RequiredFieldRule {
  /** Field path — top-level key, config key, or lodash-style nested path (e.g. 'data.properties.idpId'). */
  name: string;
  /** i18n key for the per-field error message. */
  errorMessageKey: string;
  /**
   * Replaces the non-empty check for a field that must also satisfy a condition. Returns true when the
   * field is not configured correctly.
   */
  isInvalid?: (resource: Resource) => boolean;
}

/**
 * Declarative validation rule definition.
 */
export interface ValidationRuleDefinition {
  /** Determines whether this rule applies to a given resource. */
  match: (resource: Resource) => boolean;
  /** Required fields to validate when the rule matches. Empty for structural-only rules. */
  fields: RequiredFieldRule[];
  /** i18n key for the general error message. */
  generalMessageKey: string;
  /**
   * Optional structural validator for checks beyond field presence (e.g. "form has inputs but no submit button").
   * Return a Notification if invalid, or null if valid.
   */
  customValidator?: (resource: Resource) => Notification | null;
}

// ---------------------------------------------------------------------------
// Element Validation Rules
// ---------------------------------------------------------------------------

const DEFAULT_INPUT_TYPES: readonly string[] = [
  ElementTypes.TextInput,
  ElementTypes.PasswordInput,
  ElementTypes.EmailInput,
  ElementTypes.NumberInput,
  ElementTypes.DateInput,
  ElementTypes.DateTimeInput,
];

export const VALIDATION_RULES: ValidationRuleDefinition[] = [
  // Default inputs (text, password, email, number, date)
  {
    match: (r) => DEFAULT_INPUT_TYPES.includes(r.type),
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.input.label'},
      {name: 'ref', errorMessageKey: 'flows:core.validation.fields.input.ref'},
    ],
    generalMessageKey: 'flows:core.validation.fields.input.general',
  },
  // Select and user select
  {
    match: (r) => r.type === ElementTypes.Select || r.type === ElementTypes.UserSelect,
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.input.label'},
      {name: 'ref', errorMessageKey: 'flows:core.validation.fields.input.ref'},
    ],
    generalMessageKey: 'flows:core.validation.fields.input.general',
  },
  // Checkbox
  {
    match: (r) => r.type === ElementTypes.Checkbox,
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.checkbox.label'},
      {name: 'ref', errorMessageKey: 'flows:core.validation.fields.checkbox.ref'},
    ],
    generalMessageKey: 'flows:core.validation.fields.checkbox.general',
  },
  // Phone number input
  {
    match: (r) => r.type === ElementTypes.PhoneInput,
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.phoneNumberInput.label'},
      {name: 'ref', errorMessageKey: 'flows:core.validation.fields.phoneNumberInput.ref'},
    ],
    generalMessageKey: 'flows:core.validation.fields.phoneNumberInput.general',
  },
  // OTP input
  {
    match: (r) => r.type === ElementTypes.OtpInput,
    fields: [{name: 'label', errorMessageKey: 'flows:core.validation.fields.otpInput.label'}],
    generalMessageKey: 'flows:core.validation.fields.otpInput.general',
  },
  // Button (Action element)
  {
    match: (r) => r.type === ElementTypes.Action,
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.button.label'},
      {name: 'variant', errorMessageKey: 'flows:core.validation.fields.button.variant'},
    ],
    generalMessageKey: 'flows:core.validation.fields.button.general',
  },
  // Resend button
  {
    match: (r) => r.type === ElementTypes.Resend,
    fields: [{name: 'label', errorMessageKey: 'flows:core.validation.fields.button.label'}],
    generalMessageKey: 'flows:core.validation.fields.button.general',
  },
  // Typography (Text element)
  {
    match: (r) => r.type === ElementTypes.Text,
    fields: [
      {name: 'label', errorMessageKey: 'flows:core.validation.fields.typography.label'},
      {name: 'variant', errorMessageKey: 'flows:core.validation.fields.typography.variant'},
    ],
    generalMessageKey: 'flows:core.validation.fields.typography.general',
  },
  // Rich text
  {
    match: (r) => r.type === ElementTypes.RichText,
    fields: [{name: 'label', errorMessageKey: 'flows:core.validation.fields.richText.label'}],
    generalMessageKey: 'flows:core.validation.fields.richText.general',
  },
  // Divider
  {
    match: (r) => r.type === ElementTypes.Divider,
    fields: [{name: 'variant', errorMessageKey: 'flows:core.validation.fields.divider.variant'}],
    generalMessageKey: 'flows:core.validation.fields.divider.general',
  },
  // Image
  {
    match: (r) => r.type === ElementTypes.Image,
    fields: [{name: 'src', errorMessageKey: 'flows:core.validation.fields.image.src'}],
    generalMessageKey: 'flows:core.validation.fields.image.general',
  },

  // ---------------------------------------------------------------------------
  // Execution Validation Rules
  // ---------------------------------------------------------------------------

  // Google federation executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.GoogleFederation,
    fields: [{name: 'data.properties.idpId', errorMessageKey: 'flows:core.validation.fields.input.idpId'}],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // GitHub federation executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.GithubFederation,
    fields: [{name: 'data.properties.idpId', errorMessageKey: 'flows:core.validation.fields.input.idpId'}],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // Generic OAuth executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.OAuthExecutor,
    fields: [{name: 'data.properties.idpId', errorMessageKey: 'flows:core.validation.fields.input.idpId'}],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // Generic OIDC executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.OIDCAuthExecutor,
    fields: [{name: 'data.properties.idpId', errorMessageKey: 'flows:core.validation.fields.input.idpId'}],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // SMS executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.SMSExecutor,
    fields: [{name: 'data.properties.senderId', errorMessageKey: 'flows:core.validation.fields.input.senderId'}],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // Extension executor: the service is reached only through a connection
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.ExtensionExecutor,
    fields: [
      {name: 'data.properties.connectionId', errorMessageKey: 'flows:core.validation.fields.input.connectionId'},
    ],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // Email executor. A node without a provider cannot send: email providers are configured only
  // through the connections API and there is no deployment-wide default. A plain field rule would
  // miss the unresolved {{SENDER_ID}} placeholder that shipped templates carry, so check both.
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.EmailExecutor,
    fields: [],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
    customValidator: (resource: Resource): Notification | null => {
      const senderId = ((resource as {data?: StepData}).data?.properties as {senderId?: string} | undefined)?.senderId;

      if (senderId && senderId !== SENDER_ID_PLACEHOLDER) {
        return null;
      }

      const notification = new Notification(
        `${resource.id}_EMAIL_NO_SENDER`,
        createElement(Trans, {
          i18nKey: 'flows:core.validation.fields.email.noSender',
          values: {id: resource.id},
          components: {code: createElement('code')},
        }),
        NotificationType.ERROR,
      );

      notification.addResource(resource);

      return notification;
    },
  },
  // OTP executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.OTPExecutor,
    fields: [],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // Executor inputs: every input's default and constant settings must be applicable
  {
    match: (r) => getExecutorInputs(r).length > 0,
    fields: [
      {
        name: 'data.action.executor.inputs',
        errorMessageKey: 'flows:core.validation.fields.executor.inputs',
        isInvalid: (r) => getExecutorInputs(r).some(hasInvalidInputConfig),
      },
    ],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },
  // OpenID4VP verify executor
  {
    match: (r) => (r as {data?: StepData}).data?.action?.executor?.name === ExecutionTypes.OpenID4VPVerify,
    fields: [
      {
        name: 'data.properties.presentation_definition_id',
        errorMessageKey: 'flows:core.validation.fields.input.presentationDefinitionId',
      },
    ],
    generalMessageKey: 'flows:core.validation.fields.executor.general',
  },

  // ---------------------------------------------------------------------------
  // Node Validation Rules
  // ---------------------------------------------------------------------------

  // CALL: referenced flow must be set
  {
    match: (r) => (r as {type?: string}).type === StepTypes.Call,
    fields: [{name: 'data.flow.ref', errorMessageKey: 'flows:core.validation.fields.call.flowRef'}],
    generalMessageKey: 'flows:core.validation.fields.call.general',
  },

  // ---------------------------------------------------------------------------
  // Structural Validation Rules
  // ---------------------------------------------------------------------------

  // Form: must have a submit button when it contains input fields
  {
    match: (r) => r.type === BlockTypes.Form && r.category === ElementCategories.Block,
    fields: [],
    generalMessageKey: '',
    customValidator: (resource: Resource): Notification | null => {
      const formElement = resource as FlowElement;

      const hasInputFields = formElement.components?.some(
        (element: FlowElement) =>
          element.category === ElementCategories.Field || element.type === ElementTypes.DynamicInputPlaceholder,
      );

      const hasSubmitButton = formElement.components?.some(
        (element: FlowElement) =>
          element.type === ElementTypes.Action &&
          (element as FlowElement & {eventType?: string}).eventType === ActionEventTypes.Submit,
      );

      if (hasInputFields && !hasSubmitButton) {
        const errorId = `${resource.id}_FORM_NO_SUBMIT_BUTTON`;
        const message = createElement(Trans, {
          i18nKey: 'flows:core.validation.fields.form.noSubmitButton',
          values: {id: resource.id},
          components: {code: createElement('code')},
        });
        const notification = new Notification(errorId, message, NotificationType.ERROR);

        notification.addResource(resource);

        return notification;
      }

      return null;
    },
  },
];

// ---------------------------------------------------------------------------
// Graph Validation Rules (cross-node)
// ---------------------------------------------------------------------------

/**
 * A validation rule that inspects the whole graph instead of a single
 * resource, for constraints that span multiple nodes. Edges are passed too, so
 * a rule can also check what a node or one of its elements connects to.
 */
export type GraphValidationRule = (nodes: Node[], edges: Edge[]) => Notification[];

function getNodeExecutorName(node: Node): string | undefined {
  return (node.data as StepData | undefined)?.action?.executor?.name;
}

function createGraphErrorNotification(
  errorId: string,
  i18nKey: string,
  node: Node,
  type: NotificationType = NotificationType.ERROR,
): Notification {
  const message = createElement(Trans, {
    i18nKey,
    values: {id: node.id},
    components: {code: createElement('code')},
  });
  const notification = new Notification(errorId, message, type);

  notification.addResource(node as unknown as Resource);

  return notification;
}

/**
 * Attaches the notification to an element rather than a whole step, so the
 * canvas highlights the offending element itself.
 */
function createGraphElementNotification(
  notificationId: string,
  i18nKey: string,
  element: FlowElement,
  type: NotificationType,
): Notification {
  const message = createElement(Trans, {
    i18nKey,
    values: {id: element.id},
    components: {code: createElement('code')},
  });
  const notification = new Notification(notificationId, message, type);

  notification.addResource(element as unknown as Resource);

  return notification;
}

/**
 * Mirrors the backend SSO pairing contract: every SSO check must reference an
 * existing session node via `checkpointRef`, and every session node must be
 * referenced by at least one SSO check. Surfaces hand-deleting half of a pair
 * immediately instead of at save time.
 */
export const ssoPairingRule: GraphValidationRule = (nodes: Node[]): Notification[] => {
  const notifications: Notification[] = [];

  const ssoCheckNodes = nodes.filter((node) => getNodeExecutorName(node) === ExecutionTypes.SSOCheck);
  const sessionNodeIds = new Set(
    nodes.filter((node) => getNodeExecutorName(node) === ExecutionTypes.Session).map((node) => node.id),
  );

  const referencedSessionIds = new Set<string>();

  for (const node of ssoCheckNodes) {
    const checkpointRef = (node.data as StepData | undefined)?.properties?.['checkpointRef'];

    if (typeof checkpointRef !== 'string' || checkpointRef === '') {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_SSO_MISSING_CHECKPOINT_REF`,
          'flows:core.validation.sso.missingCheckpointRef',
          node,
        ),
      );
      continue;
    }

    if (!sessionNodeIds.has(checkpointRef)) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_SSO_INVALID_CHECKPOINT_REF`,
          'flows:core.validation.sso.invalidCheckpointRef',
          node,
        ),
      );
      continue;
    }

    referencedSessionIds.add(checkpointRef);
  }

  for (const node of nodes) {
    if (getNodeExecutorName(node) === ExecutionTypes.Session && !referencedSessionIds.has(node.id)) {
      notifications.push(
        createGraphErrorNotification(`${node.id}_SSO_ORPHAN_SESSION`, 'flows:core.validation.sso.orphanSession', node),
      );
    }
  }

  return notifications;
};

/**
 * Mirrors the server's save check on where a Resolve OU step may sit: none may be reachable from a
 * session step, since a sign-in that reuses the session has already signed in by then. A warning
 * rather than an error, like the linking rules: the server refuses the save either way, so this must
 * not block the author mid-draw.
 */
export const ouResolverAfterSessionRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];
  const reported = new Set<string>();

  for (const session of nodes.filter((node) => getNodeExecutorName(node) === ExecutionTypes.Session)) {
    const visited = new Set<string>([session.id]);
    const pending = edges.filter((edge) => edge.source === session.id).map((edge) => edge.target);

    while (pending.length > 0) {
      const current = pending.pop()!;

      if (!visited.has(current)) {
        visited.add(current);
        edges.filter((edge) => edge.source === current).forEach((edge) => pending.push(edge.target));
      }
    }

    nodes
      .filter(
        (node) =>
          visited.has(node.id) &&
          !reported.has(node.id) &&
          getNodeExecutorName(node) === ExecutionTypes.OUResolverExecutor,
      )
      .forEach((node) => {
        reported.add(node.id);
        notifications.push(
          createGraphErrorNotification(
            `${node.id}_OU_RESOLVER_AFTER_SESSION`,
            'flows:core.validation.ouResolver.afterSession',
            node,
            NotificationType.WARNING,
          ),
        );
      });
  }

  return notifications;
};

/**
 * Collects every element in a step that raises the sign-out confirmation
 * action, including ones nested inside containers such as a form block.
 */
function collectSignOutConfirmElements(elements: FlowElement[] | undefined): FlowElement[] {
  if (!elements) {
    return [];
  }

  return elements.flatMap((element) => [
    ...((element as FlowElement & {actionType?: string}).actionType === PromptActionTypes.Confirm ? [element] : []),
    ...collectSignOutConfirmElements(element.components),
  ]);
}

/**
 * A sign-out confirmation button only does anything if it leads to the session
 * sign-out node: the prompt node forwards the action type to whatever comes
 * next, and only that executor acts on it. Wiring the button elsewhere, or
 * leaving it unwired, is silently inert at runtime, so it is surfaced here.
 *
 * Mirrors the handle convention the serializer uses, where a button's outgoing
 * edge leaves the step from `${elementId}_NEXT`.
 */
export const signOutConfirmActionRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];

  const signOutNodeIds = new Set(
    nodes.filter((node) => getNodeExecutorName(node) === ExecutionTypes.SessionSignOut).map((node) => node.id),
  );

  for (const node of nodes) {
    const elements = collectSignOutConfirmElements((node.data as StepData | undefined)?.components);

    for (const element of elements) {
      const handleId = `${element.id}${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`;
      const edge = edges.find((candidate) => candidate.source === node.id && candidate.sourceHandle === handleId);

      if (!edge) {
        notifications.push(
          createGraphElementNotification(
            `${element.id}_SIGN_OUT_CONFIRM_NOT_CONNECTED`,
            'flows:core.validation.signOut.confirmNotConnected',
            element,
            NotificationType.WARNING,
          ),
        );
        continue;
      }

      if (!signOutNodeIds.has(edge.target)) {
        notifications.push(
          createGraphElementNotification(
            `${element.id}_SIGN_OUT_CONFIRM_INVALID_TARGET`,
            'flows:core.validation.signOut.confirmInvalidTarget',
            element,
            NotificationType.WARNING,
          ),
        );
      }
    }
  }

  return notifications;
};

/**
 * Collects every element in a step that raises the linking refusal action,
 * including ones nested inside containers such as a form block.
 */
function collectLinkingRejectElements(elements: FlowElement[] | undefined): FlowElement[] {
  if (!elements) {
    return [];
  }

  return elements.flatMap((element) => [
    ...((element as FlowElement & {actionType?: string}).actionType === PromptActionTypes.Reject ? [element] : []),
    ...collectLinkingRejectElements(element.components),
  ]);
}

/**
 * The linking node reads the refusal, so the button raising it has to lead back
 * to that node: a prompt forwards its action type to whatever the action points
 * at, and no further. Wired elsewhere, or left unwired, the refusal never
 * arrives and the node reads the pass as a verification nobody completed.
 *
 * Only the refusal is checked here. The confirmation must lead to a CALL step
 * that runs a verification flow, or to verification steps in this flow that
 * return to the linking node, which the server enforces when the flow is saved.
 *
 * Mirrors the handle convention the serializer uses, where a button's outgoing
 * edge leaves the step from `${elementId}_NEXT`.
 */
export const linkingRejectActionRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];

  const linkingNodeIds = new Set(
    nodes.filter((node) => getNodeExecutorName(node) === ExecutionTypes.AccountLinking).map((node) => node.id),
  );

  // Without a linking node in the flow, a REJECT button belongs to something else.
  if (linkingNodeIds.size === 0) {
    return notifications;
  }

  for (const node of nodes) {
    const elements = collectLinkingRejectElements((node.data as StepData | undefined)?.components);

    for (const element of elements) {
      const handleId = `${element.id}${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`;
      const edge = edges.find((candidate) => candidate.source === node.id && candidate.sourceHandle === handleId);

      if (!edge) {
        notifications.push(
          createGraphElementNotification(
            `${element.id}_LINKING_REJECT_NOT_CONNECTED`,
            'flows:core.validation.linking.rejectNotConnected',
            element,
            NotificationType.WARNING,
          ),
        );
        continue;
      }

      if (!linkingNodeIds.has(edge.target)) {
        notifications.push(
          createGraphElementNotification(
            `${element.id}_LINKING_REJECT_INVALID_TARGET`,
            'flows:core.validation.linking.rejectInvalidTarget',
            element,
            NotificationType.WARNING,
          ),
        );
      }
    }
  }

  return notifications;
};

const FEDERATED_EXECUTORS: ReadonlySet<string> = new Set([
  ExecutionTypes.OAuthExecutor,
  ExecutionTypes.OIDCAuthExecutor,
  ExecutionTypes.GoogleFederation,
  ExecutionTypes.GithubFederation,
]);

const FAILURE_HANDLE = 'failure';

function isSuccessEdge(edge: Edge): boolean {
  return (
    edge.sourceHandle !== FAILURE_HANDLE &&
    !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX) &&
    !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX) &&
    !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX)
  );
}

/**
 * Mirrors the server's save checks on the linking node's own handles, so the author sees them
 * while drawing. The prompt is reached only through `onIncomplete`, so a node without it can never
 * ask. A failure path that returns to the node must first pass a federated sign-in: only a fresh
 * sign-in replaces the verified account's provider state, and without one the node runs again on
 * what the failed attempt left behind. A federated executor's success edge is the only edge not
 * followed, since it is the one that follows a sign-in.
 *
 * Warnings rather than errors, like `linkingRejectActionRule`: the server refuses the save either
 * way, so these must not block the author mid-draw.
 */
export const linkingExecutorWiringRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];
  const executorNames = new Map(nodes.map((node) => [node.id, getNodeExecutorName(node)]));

  for (const node of nodes) {
    if (executorNames.get(node.id) !== ExecutionTypes.AccountLinking) {
      continue;
    }

    const outgoing = edges.filter((edge) => edge.source === node.id);

    if (
      !outgoing.some((edge) => edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX))
    ) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_LINKING_INCOMPLETE_NOT_CONNECTED`,
          'flows:core.validation.linking.incompleteNotConnected',
          node,
          NotificationType.WARNING,
        ),
      );
    }

    const failureTarget = outgoing.find((edge) => edge.sourceHandle === FAILURE_HANDLE)?.target;

    if (!failureTarget) {
      continue;
    }

    const visited = new Set<string>();
    const pending = [failureTarget];
    let loopsBack = false;

    while (pending.length > 0 && !loopsBack) {
      const current = pending.pop()!;

      if (current === node.id) {
        loopsBack = true;
      } else if (!visited.has(current)) {
        visited.add(current);
        const isFederated = FEDERATED_EXECUTORS.has(executorNames.get(current) ?? '');

        edges
          .filter((edge) => edge.source === current && !(isFederated && isSuccessEdge(edge)))
          .forEach((edge) => pending.push(edge.target));
      }
    }

    if (loopsBack) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_LINKING_FAILURE_LOOP`,
          'flows:core.validation.linking.failureLoop',
          node,
          NotificationType.WARNING,
        ),
      );
    }
  }

  return notifications;
};

/**
 * Mirrors the server's save checks on the resume edge: a handoff step needs one, only a handoff step
 * may have one, and it must lead to another task or prompt step. Warnings, like
 * `linkingExecutorWiringRule`, so they do not block the author mid-draw.
 */
export const handoffResumeWiringRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];
  const nodeTypes = new Map(nodes.map((node) => [node.id, node.type]));

  for (const node of nodes) {
    const isHandoff = getNodeExecutorName(node) === ExecutionTypes.Handoff;
    const resumeEdge = edges.find(
      (edge) =>
        edge.source === node.id && edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX),
    );

    if (!resumeEdge) {
      if (isHandoff) {
        notifications.push(
          createGraphErrorNotification(
            `${node.id}_HANDOFF_RESUME_NOT_CONNECTED`,
            'flows:core.validation.handoff.resumeNotConnected',
            node,
            NotificationType.WARNING,
          ),
        );
      }
      continue;
    }

    if (!isHandoff) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_RESUME_WITHOUT_HANDOFF`,
          'flows:core.validation.handoff.resumeWithoutHandoff',
          node,
          NotificationType.WARNING,
        ),
      );
      continue;
    }

    const targetType = nodeTypes.get(resumeEdge.target);

    if (
      resumeEdge.target === node.id ||
      (targetType !== undefined && targetType !== StepTypes.Execution && targetType !== StepTypes.View)
    ) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_HANDOFF_RESUME_INVALID_TARGET`,
          'flows:core.validation.handoff.resumeInvalidTarget',
          node,
          NotificationType.WARNING,
        ),
      );
    }
  }

  return notifications;
};

/**
 * Mirrors the server's save checks on the optional resend edge: only a handoff step may have one,
 * it must lead to another task step, and no screen on its way back to the handoff may wait for
 * input. Warnings, like `handoffResumeWiringRule`.
 */
export const handoffResendWiringRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];
  const nodeTypes = new Map(nodes.map((node) => [node.id, node.type]));

  for (const node of nodes) {
    const resendEdge = edges.find(
      (edge) =>
        edge.source === node.id && edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX),
    );

    if (!resendEdge) {
      continue;
    }

    if (getNodeExecutorName(node) !== ExecutionTypes.Handoff) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_RESEND_WITHOUT_HANDOFF`,
          'flows:core.validation.handoff.resendWithoutHandoff',
          node,
          NotificationType.WARNING,
        ),
      );
      continue;
    }

    const targetType = nodeTypes.get(resendEdge.target);

    if (resendEdge.target === node.id || (targetType !== undefined && targetType !== StepTypes.Execution)) {
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_HANDOFF_RESEND_INVALID_TARGET`,
          'flows:core.validation.handoff.resendInvalidTarget',
          node,
          NotificationType.WARNING,
        ),
      );
    } else if (!reachesOnRun(resendEdge.target, node.id, edges)) {
      // A resend runs only the steps before the handoff; the next person's steps lie past it.
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_HANDOFF_RESEND_NOT_BEFORE_HANDOFF`,
          'flows:core.validation.handoff.resendNotBeforeHandoff',
          node,
          NotificationType.WARNING,
        ),
      );
    } else if (waitsOnResend(resendEdge.target, node.id, nodeTypes, edges)) {
      // A resend runs in one request, so no screen on its way back may wait for input.
      notifications.push(
        createGraphErrorNotification(
          `${node.id}_HANDOFF_RESEND_WAITS_FOR_INPUT`,
          'flows:core.validation.handoff.resendWaitsForInput',
          node,
          NotificationType.WARNING,
        ),
      );
    }
  }

  return notifications;
};

/**
 * Whether a resend from `from` meets a screen that waits for input before the handoff, on the edges a
 * run follows when its steps succeed. A screen without inputs connects from its own handle.
 */
function waitsOnResend(
  from: string,
  handoff: string,
  nodeTypes: Map<string, string | undefined>,
  edges: Edge[],
): boolean {
  const visited = new Set<string>();
  const pending = [from];

  while (pending.length > 0) {
    const current = pending.shift()!;

    if (current !== handoff && !visited.has(current)) {
      visited.add(current);
      const outgoing = edges.filter((edge) => edge.source === current);

      if (nodeTypes.get(current) === StepTypes.View) {
        const next = outgoing.find(
          (edge) => edge.sourceHandle === `${current}${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`,
        );

        if (!next) {
          return true;
        }
        pending.push(next.target);
      } else {
        outgoing.filter(isSuccessEdge).forEach((edge) => pending.push(edge.target));
      }
    }
  }

  return false;
}

/**
 * Whether a run at `from` reaches `to` over the edges a run follows: not resume or resend edges.
 */
function reachesOnRun(from: string, to: string, edges: Edge[]): boolean {
  const visited = new Set<string>();
  const pending = [from];

  while (pending.length > 0) {
    const current = pending.pop()!;

    if (current === to) {
      return true;
    }
    if (!visited.has(current)) {
      visited.add(current);
      edges
        .filter(
          (edge) =>
            edge.source === current &&
            !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX) &&
            !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX),
        )
        .forEach((edge) => pending.push(edge.target));
    }
  }

  return false;
}

/**
 * Mirrors the server's save check that a handoff step ends its run: nothing may follow it. Warnings,
 * like `handoffResumeWiringRule`.
 */
export const handoffEndsRunRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] =>
  nodes
    .filter(
      (node) =>
        getNodeExecutorName(node) === ExecutionTypes.Handoff &&
        edges.some((edge) => edge.source === node.id && isSuccessEdge(edge)),
    )
    .map((node) =>
      createGraphErrorNotification(
        `${node.id}_HANDOFF_HAS_NEXT`,
        'flows:core.validation.handoff.hasNext',
        node,
        NotificationType.WARNING,
      ),
    );

/**
 * Mirrors the server's save check that the link a Generate Invite step makes serves one kind of step: a handoff,
 * which keeps it on the invitation, or a verify step of the same run, which checks it against the token the run
 * keeps. Warnings, like `handoffResumeWiringRule`.
 */
export const inviteLinkTargetsRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] =>
  nodes
    .filter(
      (node) => getNodeExecutorName(node) === ExecutionTypes.InviteExecutor && getNodeExecutorMode(node) === 'generate',
    )
    .filter((node) => {
      const {handoff, verify} = inviteLinkTargets(node.id, nodes, edges);

      return handoff && verify;
    })
    .map((node) =>
      createGraphErrorNotification(
        `${node.id}_INVITE_LINK_HANDOFF_AND_VERIFY`,
        'flows:core.validation.invite.linkHandoffAndVerify',
        node,
        NotificationType.WARNING,
      ),
    );

function getNodeExecutorMode(node: Node): string | undefined {
  return ((node.data as StepData | undefined)?.action?.executor as {mode?: string} | undefined)?.mode;
}

/**
 * Whether a run at the invite step `from` reaches a handoff, and an invite verify step, before any other invite
 * step, over the edges a run follows: not resume or resend edges.
 */
function inviteLinkTargets(from: string, nodes: Node[], edges: Edge[]): {handoff: boolean; verify: boolean} {
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const visited = new Set<string>([from]);
  const followed = (source: string): string[] =>
    edges
      .filter(
        (edge) =>
          edge.source === source &&
          !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX) &&
          !edge.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX),
      )
      .map((edge) => edge.target);
  const pending = followed(from);
  const found = {handoff: false, verify: false};

  while (pending.length > 0) {
    const current = pending.shift()!;
    const node = byId.get(current);

    if (node && !visited.has(current)) {
      visited.add(current);
      const executor = getNodeExecutorName(node);

      if (executor === ExecutionTypes.Handoff) {
        found.handoff = true;
      } else if (executor === ExecutionTypes.InviteExecutor) {
        found.verify ||= getNodeExecutorMode(node) === 'verify';
      } else {
        pending.push(...followed(current));
      }
    }
  }

  return found;
}

/**
 * Collects every rich text that is wired as an interactive link, including ones
 * nested inside containers such as a form block.
 */
function collectWiredRichTextElements(elements: FlowElement[] | undefined): FlowElement[] {
  if (!elements) {
    return [];
  }

  return elements.flatMap((element) => {
    const actionRef = (element as FlowElement & {action?: {ref?: string} | null}).action?.ref;
    const isWiredLink = element.type === ElementTypes.RichText && actionRef !== undefined && actionRef !== '';

    return [...(isWiredLink ? [element] : []), ...collectWiredRichTextElements(element.components)];
  });
}

/**
 * A rich-text link's `action.ref` is a lookup key, resolved at runtime against the step's
 * prompts. The prompt only exists while an edge leaves the link's own handle, so an unwired
 * link serialises with a ref that resolves to nothing: the anchor still renders and still
 * dispatches, and the backend then fails the step with `ErrInvalidActionProvided`, which the
 * user sees as an empty sign in page.
 *
 * Deleting the step a link pointed at is the usual way in. React Flow drops the edge without
 * touching the ref, so nothing on the canvas shows that the link is now broken.
 *
 * A warning rather than an error, matching `signOutConfirmActionRule` for the same "action
 * element left unwired" shape: an existing flow with this defect must stay saveable, since
 * saving is how the author fixes the rest of it.
 */
export const richTextActionWiringRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] => {
  const notifications: Notification[] = [];

  for (const node of nodes) {
    const elements = collectWiredRichTextElements((node.data as StepData | undefined)?.components);

    for (const element of elements) {
      const handleId = `${element.id}${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`;
      const isConnected = edges.some(
        (candidate) => candidate.source === node.id && candidate.sourceHandle === handleId,
      );

      if (!isConnected) {
        notifications.push(
          createGraphElementNotification(
            `${element.id}_RICH_TEXT_ACTION_NOT_CONNECTED`,
            'flows:core.validation.richText.actionNotConnected',
            element,
            NotificationType.WARNING,
          ),
        );
      }
    }
  }

  return notifications;
};

/**
 * Collects the input elements of a step, including ones nested inside containers such as a form block.
 */
function collectInputElements(elements: FlowElement[] | undefined): FlowElement[] {
  if (!elements) {
    return [];
  }

  return elements.flatMap((element) => [
    ...(INPUT_ELEMENT_TYPES.has(element.type) ? [element] : []),
    ...collectInputElements(element.components),
  ]);
}

/**
 * Mirrors the backend rule that a prompt cannot ask for an input an executor holds constant.
 */
export const promptInputHeldConstantRule: GraphValidationRule = (nodes: Node[]): Notification[] => {
  const constantIdentifiers = new Set(
    nodes
      .flatMap((node) => getExecutorInputs(node as unknown as Resource))
      .filter((input) => input.constant === true)
      .map((input) => input.identifier),
  );
  if (constantIdentifiers.size === 0) {
    return [];
  }

  return nodes
    .flatMap((node) => collectInputElements((node.data as StepData | undefined)?.components))
    .filter((element) => constantIdentifiers.has(getInputIdentifier(element)))
    .map((element) =>
      createGraphElementNotification(
        `${element.id}_INPUT_HELD_CONSTANT`,
        'flows:core.validation.inputs.heldConstant',
        element,
        NotificationType.ERROR,
      ),
    );
};

/**
 * Mirrors the server's save check that the Resolve Variables steps of a flow declare at least one variable between
 * them. A step dropped on the canvas starts with none, so this is a warning rather than an error, like the other
 * rules the server refuses the save for: it must not block the author mid-draw. It is raised on the first of the
 * steps, as the server does.
 */
export const variablesDeclaredRule: GraphValidationRule = (nodes: Node[]): Notification[] => {
  const variablesNodes = nodes.filter((node) => node.type === StaticStepTypes.Variables);
  const declaresAny = variablesNodes.some((node) => {
    const inputs: unknown = (node.data as {inputs?: unknown} | undefined)?.inputs;

    return Array.isArray(inputs) && inputs.length > 0;
  });

  if (variablesNodes.length === 0 || declaresAny) {
    return [];
  }

  return [
    createGraphErrorNotification(
      `${variablesNodes[0].id}_VARIABLES_NONE_DECLARED`,
      'flows:core.validation.variables.noneDeclared',
      variablesNodes[0],
      NotificationType.WARNING,
    ),
  ];
};

/**
 * Mirrors the server's save check on the failure path of a Resolve Variables step: it must lead to a prompt view, the
 * step that shows the error. A warning rather than an error, like `variablesDeclaredRule`: the server refuses the
 * save either way, so it must not block the author mid-draw.
 */
export const variablesFailureTargetRule: GraphValidationRule = (nodes: Node[], edges: Edge[]): Notification[] =>
  nodes
    .filter((node) => node.type === StaticStepTypes.Variables)
    .filter((node) => {
      const target = edges.find((edge) => edge.source === node.id && edge.sourceHandle === FAILURE_HANDLE)?.target;
      const targetNode = nodes.find((candidate) => candidate.id === target);

      return targetNode !== undefined && targetNode.type !== StepTypes.View;
    })
    .map((node) =>
      createGraphErrorNotification(
        `${node.id}_VARIABLES_FAILURE_INVALID_TARGET`,
        'flows:core.validation.variables.failureInvalidTarget',
        node,
        NotificationType.WARNING,
      ),
    );

/**
 * Mirrors the server's save check on a Resolve OU step that prompts in a sign-in flow: it names the parent OU users
 * select below, since no user type sets one there. An error, so Save stays disabled until it is set.
 */
export const ouResolverParentRule: GraphValidationRule = (nodes: Node[]): Notification[] =>
  nodes
    .filter((node) => {
      const properties = (node.data as StepData | undefined)?.properties;

      return (
        getNodeExecutorName(node) === ExecutionTypes.OUResolverExecutor &&
        properties?.['resolveFrom'] === 'prompt' &&
        isParentOrganizationUnitUnset(properties['parentOuId'])
      );
    })
    .map((node) =>
      createGraphErrorNotification(
        `${node.id}_OU_RESOLVER_NO_PARENT`,
        'flows:core.validation.ouResolver.noParent',
        node,
      ),
    );

/**
 * Mirrors the server's save check on a sign-up flow's role assignment step: it names the roles it assigns, since no
 * admin picks them there. An error, so Save stays disabled until they are set.
 */
export const roleAssignmentRolesRule: GraphValidationRule = (nodes: Node[]): Notification[] =>
  nodes
    .filter((node) => {
      const stepData = node.data as StepData | undefined;
      const mode = (stepData?.action?.executor as {mode?: string} | undefined)?.mode;
      const roles = stepData?.properties?.['roles'];

      return (
        getNodeExecutorName(node) === ExecutionTypes.RoleExecutor &&
        mode === 'role_assignment' &&
        (typeof roles !== 'string' || roles.trim() === '')
      );
    })
    .map((node) =>
      createGraphErrorNotification(
        `${node.id}_ROLE_ASSIGNMENT_NO_ROLES`,
        'flows:core.validation.roleExecutor.noRoles',
        node,
      ),
    );

/**
 * Rules that apply to every flow type.
 */
export const COMMON_GRAPH_VALIDATION_RULES: GraphValidationRule[] = [
  richTextActionWiringRule,
  handoffResumeWiringRule,
  handoffResendWiringRule,
  handoffEndsRunRule,
  inviteLinkTargetsRule,
  promptInputHeldConstantRule,
  variablesDeclaredRule,
  variablesFailureTargetRule,
];

export const GRAPH_VALIDATION_RULES: GraphValidationRule[] = [
  ssoPairingRule,
  ouResolverAfterSessionRule,
  ouResolverParentRule,
  linkingRejectActionRule,
  linkingExecutorWiringRule,
  ...COMMON_GRAPH_VALIDATION_RULES,
];

/**
 * Rules that apply to sign-up flows.
 */
export const REGISTRATION_GRAPH_VALIDATION_RULES: GraphValidationRule[] = [
  roleAssignmentRolesRule,
  ...COMMON_GRAPH_VALIDATION_RULES,
];

/**
 * Rules that apply to sign-out flows.
 */
export const SIGN_OUT_GRAPH_VALIDATION_RULES: GraphValidationRule[] = [
  signOutConfirmActionRule,
  ...COMMON_GRAPH_VALIDATION_RULES,
];
