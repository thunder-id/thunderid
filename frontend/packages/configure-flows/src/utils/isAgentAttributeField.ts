// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Edge, Node} from '@xyflow/react';
import type {ExecutionStackData} from './compactGraphTransforms';
import type {Element} from '../models/elements';
import {ExecutionTypes, type StepData} from '../models/steps';

type ResolverKind = 'agent' | 'user';

const getExecutorResolverKind = (data: unknown): ResolverKind | null => {
  const executorName = (data as StepData | undefined)?.action?.executor?.name;
  if (executorName === ExecutionTypes.AgentTypeResolver) {
    return 'agent';
  }
  if (executorName === ExecutionTypes.UserTypeResolver) {
    return 'user';
  }
  return null;
};

const getStackMembers = (data: unknown): ExecutionStackData['members'] =>
  (data as Partial<ExecutionStackData> | undefined)?.members ?? [];

const getNodeLength = (data: unknown): number => {
  const members = getStackMembers(data);
  return members.length > 0 ? members.length : 1;
};

const getNearestResolverInNode = (data: unknown): {kind: ResolverKind; offset: number} | null => {
  const direct = getExecutorResolverKind(data);
  if (direct) {
    return {kind: direct, offset: 1};
  }

  const members = getStackMembers(data);
  for (let i = members.length - 1; i >= 0; i -= 1) {
    const kind = getExecutorResolverKind(members[i]?.data);
    if (kind) {
      return {kind, offset: members.length - i};
    }
  }

  return null;
};

const hasExecutor = (data: unknown, executorName: string): boolean => {
  if ((data as StepData | undefined)?.action?.executor?.name === executorName) {
    return true;
  }

  return getStackMembers(data).some(
    (member) => (member.data as StepData | undefined)?.action?.executor?.name === executorName,
  );
};

const containsElement = (components: Element[] | undefined, elementId: string): boolean => {
  if (!components) {
    return false;
  }

  return components.some((component) => component.id === elementId || containsElement(component.components, elementId));
};

const findContainingStepId = (elementId: string | undefined, nodes: Node[]): string | undefined => {
  if (!elementId) {
    return undefined;
  }

  return nodes.find((node) => containsElement((node.data as StepData | undefined)?.components, elementId))?.id;
};

/**
 * Determines whether an input field collects attributes for an agent rather than a user.
 *
 * Agent onboarding flows resolve their target schema through `AgentTypeResolver` (under
 * `flowType: ADMINISTRATION`), and combined registration flows can include both a
 * `UserTypeResolver` leg and an `AgentTypeResolver` leg. When both resolvers appear in the same
 * flow, walking backwards from the prompt step that holds the field picks the nearest preceding
 * type resolver; otherwise, a flow with `AgentTypeResolver` and no `UserTypeResolver` treats every
 * prompt field (including newly added, unconnected steps) as an agent field.
 *
 * @param elementId - ID of the selected input field element.
 * @param nodes - Current canvas nodes.
 * @param edges - Current canvas edges.
 * @returns True when suggestions should come from agent type schemas.
 */
export default function isAgentAttributeField(elementId: string | undefined, nodes: Node[], edges: Edge[]): boolean {
  const hasAgentResolver = nodes.some((node) => hasExecutor(node.data, ExecutionTypes.AgentTypeResolver));
  if (!hasAgentResolver) {
    return false;
  }

  const hasUserResolver = nodes.some((node) => hasExecutor(node.data, ExecutionTypes.UserTypeResolver));
  if (!hasUserResolver) {
    return true;
  }

  const stepId = findContainingStepId(elementId, nodes);
  if (!stepId) {
    return false;
  }

  const nodesById = new Map(nodes.map((node) => [node.id, node]));
  const incomingByTarget = new Map<string, string[]>();
  edges.forEach((edge) => {
    const sources = incomingByTarget.get(edge.target);
    if (sources) {
      sources.push(edge.source);
    } else {
      incomingByTarget.set(edge.target, [edge.source]);
    }
  });

  // Track shortest expanded-graph step distance from `stepId` so collapsing consecutive execution
  // nodes into a compact stack never changes which upstream resolver is nearest.
  const distances = new Map<string, number>([[stepId, 0]]);
  const settled = new Set<string>();

  let minResolverDist = Infinity;
  let foundAgentAtMin = false;
  let foundUserAtMin = false;

  while (distances.size > settled.size) {
    let currentId: string | undefined;
    let currentDist = Infinity;

    for (const [id, dist] of distances) {
      if (!settled.has(id) && dist < currentDist) {
        currentDist = dist;
        currentId = id;
      }
    }

    if (!currentId || currentDist >= minResolverDist) {
      break;
    }

    settled.add(currentId);

    for (const sourceId of incomingByTarget.get(currentId) ?? []) {
      const sourceNode = nodesById.get(sourceId);
      if (!sourceNode) {
        continue;
      }

      const nearest = getNearestResolverInNode(sourceNode.data);
      if (nearest) {
        const resolverDist = currentDist + nearest.offset;
        if (resolverDist < minResolverDist) {
          minResolverDist = resolverDist;
          foundAgentAtMin = nearest.kind === 'agent';
          foundUserAtMin = nearest.kind === 'user';
        } else if (resolverDist === minResolverDist) {
          if (nearest.kind === 'agent') {
            foundAgentAtMin = true;
          } else {
            foundUserAtMin = true;
          }
        }
        continue;
      }

      const nextDist = currentDist + getNodeLength(sourceNode.data);
      if (nextDist < (distances.get(sourceId) ?? Infinity)) {
        distances.set(sourceId, nextDist);
      }
    }
  }

  return foundAgentAtMin && !foundUserAtMin;
}
