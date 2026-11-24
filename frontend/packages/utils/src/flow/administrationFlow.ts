// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Minimal shape of the HTTP client this module needs, so it can be exercised without a React tree.
 */
export interface HttpLike {
  request: (config: unknown) => Promise<{data?: unknown}>;
}

/**
 * One entry of the `flow` server-config section, naming the administration flow for an action.
 *
 * There is no mode switch. An action runs through its flow when `defaultHandle` names an
 * administration flow that exists, and through the native endpoint otherwise.
 */
export interface AdministrationFlowConfig {
  defaultHandle?: string;
  expirySeconds?: number;
}

/**
 * `GET /server-config/{name}` returns the declarative and writable layers alongside the effective
 * value. Only the merged layer describes what the server actually applies.
 */
export interface ServerConfigLayers<T> {
  readOnly?: T;
  writable?: T;
  merged?: T;
}

/**
 * One localizable message of a flow error, as the engine serializes it.
 */
export interface FlowI18nMessage {
  key?: string;
  defaultValue?: string;
  params?: Record<string, string>;
}

/**
 * The error a failed step carries. A node that refuses reports its own executor error here, so this
 * is where a refusal's code and reason come from.
 */
export interface FlowExecutionError {
  code?: string;
  message?: FlowI18nMessage;
  description?: FlowI18nMessage;
}

/**
 * The `POST /flow/execute` response, narrowed to what the administration paths inspect.
 *
 * `data.additionalData` carries values a flow produces. The regeneration flow returns the new client
 * secret there, which is the only moment it is readable.
 */
export interface FlowExecutionResponse {
  flowStatus?: string;
  executionId?: string;
  error?: FlowExecutionError;
  data?: {
    additionalData?: Record<string, string>;
  };
}

/**
 * One entry of `GET /flows`, narrowed to the fields needed to resolve a handle to an id and list the
 * flow.
 */
export interface BasicFlowSummary {
  id: string;
  handle: string;
  flowType: string;
  name: string;
  updatedAt: string;
  isReadOnly?: boolean;
}

/**
 * The `GET /flows` response, narrowed.
 */
export interface FlowListResponse {
  flows?: BasicFlowSummary[];
}

/**
 * Terminal status of a completed flow execution.
 */
export const FlowStatus = {
  COMPLETE: 'COMPLETE',
  ERROR: 'ERROR',
  INCOMPLETE: 'INCOMPLETE',
} as const;

/**
 * Flow type of every administration flow.
 */
export const ADMINISTRATION_FLOW_TYPE = 'ADMINISTRATION';

/**
 * Flow type of the administrator-initiated flows, such as attribute verification and credential reset,
 * that pause once they send the user a link.
 */
export const ADMIN_INITIATED_FLOW_TYPE = 'ADMIN_INITIATED';

/**
 * Page size used when walking the flow listing to resolve a handle. Matches the server's maximum
 * page size, so the common case of a handful of administration flows resolves in one request. A
 * larger value is refused rather than clamped.
 */
export const FLOW_PAGE_SIZE = 100;

/**
 * `flow` server-config entries; an unset handle is the opt-out, running the native endpoint. The
 * account lifecycle actions and attribute verification have no native endpoint, so an unset handle
 * withholds them. Attribute verification, credential reset and agent owner verification name an
 * `ADMIN_INITIATED` flow, which starts by handle.
 */
export const AdministrationFlowConfigKey = {
  USER_UNLOCK: 'userUnlockFlow',
  USER_SUSPEND: 'userSuspendFlow',
  USER_UNSUSPEND: 'userUnsuspendFlow',
  AGENT_UNLOCK: 'agentUnlockFlow',
  AGENT_SUSPEND: 'agentSuspendFlow',
  AGENT_UNSUSPEND: 'agentUnsuspendFlow',
  APPLICATION_SUSPEND: 'applicationSuspendFlow',
  APPLICATION_UNSUSPEND: 'applicationUnsuspendFlow',
  ADMIN_ATTRIBUTE_VERIFICATION: 'adminAttributeVerificationFlow',
  ADMIN_USER_CREDENTIAL_RESET: 'adminUserCredentialResetFlow',
  ADMIN_AGENT_CREDENTIAL_RESET: 'adminAgentCredentialResetFlow',
  ADMIN_AGENT_OWNER_VERIFICATION: 'adminAgentOwnerVerificationFlow',
} as const;

export type AdministrationFlowConfigKeyValue =
  (typeof AdministrationFlowConfigKey)[keyof typeof AdministrationFlowConfigKey];

/**
 * Executor input names; they avoid the execution request's top-level names so a value cannot land in
 * the wrong place.
 */
export const AdministrationFlowInput = {
  APPLICATION: 'targetApplicationId',
  ATTRIBUTE: 'attribute',
  CREDENTIAL: 'credential',
  GROUP: 'targetGroupId',
  OPERATOR_NOTE: 'operatorNote',
  ROLE: 'targetRoleId',
  SUBJECT: 'subject',
} as const;

/**
 * Keys of values a flow returns. `emailSent` is `"false"` when a best-effort email node sent nothing, and
 * `smsSent` is the same for an SMS node. `channel` and `maskedDestination` say where a verification link went.
 */
export const AdministrationFlowData = {
  CHANNEL: 'channel',
  EMAIL_SENT: 'emailSent',
  MASKED_DESTINATION: 'maskedDestination',
  SMS_SENT: 'smsSent',
} as const;

/**
 * An error carrying the code and params of a flow step that refused, so the feature's error mapper can
 * resolve it to the localized message for that code.
 *
 * A refusal arrives with HTTP 200 and a failed step rather than as a transport error, so there is no
 * `response.data.code` for the shared mapper to read. Attaching the envelope here is what lets a
 * refusal such as "the application has no client secret" reach the user instead of a generic failure.
 */
export class FlowExecutionFailure extends Error {
  readonly code?: string;

  readonly error: FlowExecutionError;

  constructor(flowError: FlowExecutionError, fallbackMessage: string) {
    super(flowError.message?.defaultValue ?? flowError.description?.defaultValue ?? fallbackMessage);
    this.name = 'FlowExecutionFailure';
    this.code = flowError.code;
    this.error = flowError;
  }
}

/**
 * Reads the handle of the administration flow configured for an action, or an empty string when none
 * is configured.
 *
 * Read failures propagate. Treating them as "no flow configured" would silently perform the action
 * through the native endpoint, which revokes nothing, and report it as a success.
 */
export async function resolveAdministrationFlowHandle(
  http: HttpLike,
  serverUrl: string,
  configKey: AdministrationFlowConfigKeyValue,
): Promise<string> {
  const handles = await resolveAdministrationFlowHandles(http, serverUrl, [configKey]);

  return handles[configKey] ?? '';
}

/**
 * Finds the identifier of the administration flow carrying the given handle, or null when no such
 * flow exists.
 *
 * `/flow/execute` addresses a flow by id while the server config names it by handle, so the handle
 * is looked up against the administration flows rather than assumed.
 *
 * The listing is paginated and ordered newest first, which puts the bootstrap flows last, so a
 * single page would stop finding them once a deployment accumulates enough administration flows.
 * Pages are therefore walked until the handle is found or the listing is exhausted.
 */
export async function findAdministrationFlowId(
  http: HttpLike,
  serverUrl: string,
  handle: string,
): Promise<string | null> {
  const flows = await findAdministrationFlows(http, serverUrl, [handle]);

  return flows[handle]?.id ?? null;
}

/**
 * Finds the identifier of the flow a configured handle names, refusing when that flow no longer exists.
 */
export async function resolveAdministrationFlowId(
  http: HttpLike,
  serverUrl: string,
  handle: string,
  action: string,
): Promise<string> {
  const flowId = await findAdministrationFlowId(http, serverUrl, handle);

  if (!flowId) {
    throw new Error(
      `The configured ${action} flow "${handle}" no longer exists, so the action was not performed. ` +
        'Restore the flow or clear the handle from the server configuration.',
    );
  }

  return flowId;
}

/**
 * Runs an administration flow to completion in a single call and returns the values it produced.
 *
 * Every input the flow requires is supplied up front, so it should reach a terminal state without
 * pausing. An INCOMPLETE result therefore means the configured flow asks for something this caller
 * cannot provide, and is surfaced as an error rather than reported as a success that did nothing.
 */
export async function executeAdministrationFlow(
  http: HttpLike,
  serverUrl: string,
  flowId: string,
  inputs: Record<string, string>,
  action: string,
): Promise<Record<string, string>> {
  const response = await http.request({
    url: `${serverUrl}/flow/execute`,
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    data: {flowId, inputs},
  });
  const result = (response?.data ?? {}) as FlowExecutionResponse;

  if (result.flowStatus === FlowStatus.COMPLETE) {
    return result.data?.additionalData ?? {};
  }

  if (result.flowStatus === FlowStatus.INCOMPLETE) {
    throw new Error(`The ${action} flow requires additional input and could not be completed`);
  }

  throw new FlowExecutionFailure(result.error ?? {}, `The ${action} flow did not complete`);
}

/**
 * Starts the administrator-initiated flow a handle names for a subject and returns the response as is.
 *
 * The start is verbose because it fixes verbose mode for the whole execution, and the page the emailed
 * link opens shows its form only in verbose mode. The flow pauses once it sends the link, so the caller
 * decides what a successful start looks like; {@link executeAdministrationFlow} would treat the pause as
 * a failure.
 */
export async function startAdminInitiatedFlow(
  http: HttpLike,
  serverUrl: string,
  handle: string,
  inputs: Record<string, string>,
): Promise<FlowExecutionResponse> {
  const response = await http.request({
    url: `${serverUrl}/flow/execute`,
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    data: {flowType: ADMIN_INITIATED_FLOW_TYPE, handle, inputs, verbose: true},
  });

  return (response?.data ?? {}) as FlowExecutionResponse;
}

/**
 * Where a verification flow sent its link. It never carries the link or the full destination.
 */
export interface SentVerificationLink {
  channel: string;
  maskedDestination?: string;
}

/**
 * Reads a started verification flow's response as a sent link. The flow pauses once it sends the link by
 * email or SMS and names the channel; a pause with no sent message, or any other outcome, is a failure.
 */
export function readSentVerificationLink(result: FlowExecutionResponse): SentVerificationLink {
  const data = result.data?.additionalData ?? {};
  const channel = data[AdministrationFlowData.CHANNEL];

  if (result.flowStatus === FlowStatus.INCOMPLETE && channel) {
    if (data[AdministrationFlowData.EMAIL_SENT] !== 'true' && data[AdministrationFlowData.SMS_SENT] !== 'true') {
      throw new FlowExecutionFailure({}, 'The verification link was not sent');
    }

    return {channel, maskedDestination: data[AdministrationFlowData.MASKED_DESTINATION] || undefined};
  }

  throw new FlowExecutionFailure(result.error ?? {}, 'The verification flow did not report a sent link');
}

/**
 * Starts the credential reset flow a handle names for a user or an agent, and resolves once its link is sent:
 * to the user, or to the agent's owner. Only a paused flow that reports a sent email has removed the credential
 * and sent the link, so any other outcome, a refusal included, is thrown as a {@link FlowExecutionFailure}.
 */
export async function sendCredentialResetLink(
  http: HttpLike,
  serverUrl: string,
  handle: string,
  subject: string,
  credential: string,
): Promise<void> {
  const result = await startAdminInitiatedFlow(http, serverUrl, handle, {
    [AdministrationFlowInput.SUBJECT]: subject,
    [AdministrationFlowInput.CREDENTIAL]: credential,
  });

  if (
    result.flowStatus === FlowStatus.INCOMPLETE &&
    result.data?.additionalData?.[AdministrationFlowData.EMAIL_SENT] === 'true'
  ) {
    return;
  }

  throw new FlowExecutionFailure(result.error ?? {}, 'The credential reset flow did not report a sent link');
}

/**
 * Resolves the flow configured for an action and runs it, or returns null when no flow is configured
 * so the caller can fall back to the native endpoint.
 *
 * Only an unset handle yields null. That is the documented opt-out: the deployment has asked for the
 * native behaviour, which revokes nothing by design.
 *
 * A handle that is set but resolves to no flow is the opposite case: the deployment asked for
 * flow-based revocation and the flow it names is missing, so nothing here can carry that intent out.
 * Deleting a flow neither clears the configuration nor checks who references it, so a handle goes
 * stale silently. Falling back would perform the change with no revocation at all and report it as a
 * success, which is the one outcome the configuration was set to prevent.
 */
export async function runAdministrationFlow(
  http: HttpLike,
  serverUrl: string,
  configKey: AdministrationFlowConfigKeyValue,
  inputs: Record<string, string>,
  action: string,
): Promise<Record<string, string> | null> {
  const handle = await resolveAdministrationFlowHandle(http, serverUrl, configKey);

  if (!handle) {
    return null;
  }
  const flowId = await resolveAdministrationFlowId(http, serverUrl, handle, action);

  return executeAdministrationFlow(http, serverUrl, flowId, inputs, action);
}

/**
 * Reads the handle configured for each of several actions in one request. An action with no handle is
 * absent from the result. Read failures propagate, as in {@link resolveAdministrationFlowHandle}.
 */
export async function resolveAdministrationFlowHandles(
  http: HttpLike,
  serverUrl: string,
  configKeys: readonly AdministrationFlowConfigKeyValue[],
): Promise<Record<string, string>> {
  const response = await http.request({
    url: `${serverUrl}/server-config/flow`,
    method: 'GET',
  });
  // The endpoint returns the declarative, writable and merged layers. Only the merged layer is the
  // effective configuration, so reading the envelope directly would always miss the value.
  const layers = (response?.data ?? {}) as ServerConfigLayers<Record<string, AdministrationFlowConfig>>;
  const section = layers.merged ?? {};
  const handles: Record<string, string> = {};

  configKeys.forEach((configKey) => {
    const handle = section[configKey]?.defaultHandle;

    if (handle) {
      handles[configKey] = handle;
    }
  });

  return handles;
}

/**
 * Finds the administration flows carrying the given handles, in one walk of the listing that stops
 * once every handle is found. A handle with no flow is absent from the result.
 */
export async function findAdministrationFlows(
  http: HttpLike,
  serverUrl: string,
  handles: readonly string[],
): Promise<Record<string, BasicFlowSummary>> {
  const wanted = new Set(handles);
  const found: Record<string, BasicFlowSummary> = {};

  if (wanted.size === 0) {
    return found;
  }

  for (let offset = 0; ; offset += FLOW_PAGE_SIZE) {
    // Sequential: a page is requested only when the previous one did not complete the set.
    const response = await http.request({
      url: `${serverUrl}/flows?flowType=${ADMINISTRATION_FLOW_TYPE}&limit=${FLOW_PAGE_SIZE}&offset=${offset}`,
      method: 'GET',
    });
    const flows = ((response?.data ?? {}) as FlowListResponse).flows ?? [];

    flows.forEach((flow) => {
      if (wanted.has(flow.handle) && flow.flowType === ADMINISTRATION_FLOW_TYPE) {
        found[flow.handle] = flow;
        wanted.delete(flow.handle);
      }
    });

    // Everything found, or a short page, which is the last page, so the rest are genuinely absent.
    if (wanted.size === 0 || flows.length < FLOW_PAGE_SIZE) {
      return found;
    }
  }
}

/**
 * Resolves each action whose configured handle names an existing flow to that flow, in one
 * server-config read and one listing walk. A caller that needs only the identifier reads `id`.
 */
export async function resolveAdministrationFlows(
  http: HttpLike,
  serverUrl: string,
  configKeys: readonly AdministrationFlowConfigKeyValue[],
): Promise<Record<string, BasicFlowSummary>> {
  const handles = await resolveAdministrationFlowHandles(http, serverUrl, configKeys);
  const flows = await findAdministrationFlows(http, serverUrl, Object.values(handles));
  const resolved: Record<string, BasicFlowSummary> = {};

  Object.entries(handles).forEach(([configKey, handle]) => {
    if (flows[handle]) {
      resolved[configKey] = flows[handle];
    }
  });

  return resolved;
}
