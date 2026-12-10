// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Edge, Node} from '@xyflow/react';
import {describe, expect, it} from 'vitest';
import {ExecutionTypes} from '../../models/steps';
import isAgentAttributeField from '../isAgentAttributeField';

const executionNode = (id: string, executorName: string): Node => ({
  id,
  type: 'TASK_EXECUTION',
  position: {x: 0, y: 0},
  data: {action: {executor: {name: executorName}}},
});

const promptNode = (id: string, fieldIds: string[]): Node => ({
  id,
  type: 'VIEW',
  position: {x: 0, y: 0},
  data: {
    components: [
      {
        id: `${id}-block`,
        type: 'BLOCK',
        components: fieldIds.map((fieldId) => ({id: fieldId, type: 'TEXT_INPUT'})),
      },
    ],
  },
});

const edge = (source: string, target: string): Edge => ({
  id: `${source}->${target}`,
  source,
  target,
});

describe('isAgentAttributeField', () => {
  it('returns false for flows without an AgentTypeResolver', () => {
    const nodes = [executionNode('resolve', ExecutionTypes.UserTypeResolver), promptNode('prompt', ['field-1'])];

    expect(isAgentAttributeField('field-1', nodes, [edge('resolve', 'prompt')])).toBe(false);
  });

  it('returns true for agent onboarding flows, including newly added unconnected prompt steps', () => {
    const nodes = [
      executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver),
      promptNode('new_prompt', ['field-1']),
    ];

    expect(isAgentAttributeField('field-1', nodes, [])).toBe(true);
  });

  it('detects AgentTypeResolver inside a compact execution stack', () => {
    const stackNode: Node = {
      id: 'stack-1',
      type: 'EXECUTION_STACK',
      position: {x: 0, y: 0},
      data: {
        members: [executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver)],
      },
    };

    expect(isAgentAttributeField('field-1', [stackNode, promptNode('prompt', ['field-1'])], [])).toBe(true);
  });

  it('distinguishes user and agent prompt legs in a combined flow with both resolvers', () => {
    const nodes = [
      executionNode('resolve_user', ExecutionTypes.UserTypeResolver),
      promptNode('user_prompt', ['user-field']),
      executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver),
      promptNode('agent_prompt', ['agent-field']),
    ];
    const edges = [
      edge('resolve_user', 'user_prompt'),
      edge('user_prompt', 'resolve_agent'),
      edge('resolve_agent', 'agent_prompt'),
    ];

    expect(isAgentAttributeField('user-field', nodes, edges)).toBe(false);
    expect(isAgentAttributeField('agent-field', nodes, edges)).toBe(true);
  });

  it('preserves resolver order inside a compact execution stack when AgentTypeResolver is nearest', () => {
    const stackNode: Node = {
      id: 'stack-1',
      type: 'EXECUTION_STACK',
      position: {x: 0, y: 0},
      data: {
        members: [
          executionNode('resolve_user', ExecutionTypes.UserTypeResolver),
          executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver),
        ],
      },
    };
    const prompt = promptNode('agent_prompt', ['agent-field']);

    expect(isAgentAttributeField('agent-field', [stackNode, prompt], [edge('stack-1', 'agent_prompt')])).toBe(true);
  });

  it('preserves resolver order inside a compact execution stack when UserTypeResolver is nearest', () => {
    const stackNode: Node = {
      id: 'stack-1',
      type: 'EXECUTION_STACK',
      position: {x: 0, y: 0},
      data: {
        members: [
          executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver),
          executionNode('resolve_user', ExecutionTypes.UserTypeResolver),
        ],
      },
    };
    const prompt = promptNode('user_prompt', ['user-field']);

    expect(isAgentAttributeField('user-field', [stackNode, prompt], [edge('stack-1', 'user_prompt')])).toBe(false);
  });

  it('keeps classification independent of compact stack collapse across competing branches', () => {
    const collapsedUserBranch: Node = {
      id: 'stack-user',
      type: 'EXECUTION_STACK',
      position: {x: 0, y: 0},
      data: {
        members: [
          executionNode('resolve_user', ExecutionTypes.UserTypeResolver),
          executionNode('ordinary_exec', 'OrdinaryExecutor'),
        ],
      },
    };
    const directAgentResolver = executionNode('resolve_agent', ExecutionTypes.AgentTypeResolver);
    const prompt = promptNode('shared_prompt', ['field-1']);

    // In the expanded graph, AgentTypeResolver is 1 step away while UserTypeResolver is 2 steps away.
    // Collapsing UserTypeResolver + ordinary_exec into a stack must preserve that distance.
    expect(
      isAgentAttributeField(
        'field-1',
        [collapsedUserBranch, directAgentResolver, prompt],
        [edge('stack-user', 'shared_prompt'), edge('resolve_agent', 'shared_prompt')],
      ),
    ).toBe(true);
  });
});
