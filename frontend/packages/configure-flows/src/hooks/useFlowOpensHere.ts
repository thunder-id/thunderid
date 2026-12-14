// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ManagedTypes, useManagedProjectId} from '@thunderid/configure-projects';
import type {BasicFlowDefinition} from '../models/responses';

/**
 * React hook for whether a flow's page opens from here: the flow routes lead to the flows of the project that lists
 * flows here, or of the organization outside it, so a flow of another project has no page to link to.
 *
 * @param flow - The flow, or undefined while it is not known
 * @returns Whether to link to the flow's page
 *
 * @public
 */
export default function useFlowOpensHere(flow: Pick<BasicFlowDefinition, 'projectId'> | undefined): boolean {
  const flowProjectId = useManagedProjectId(ManagedTypes.FLOW);
  return flow !== undefined && (flow.projectId ?? '') === (flowProjectId ?? '');
}
