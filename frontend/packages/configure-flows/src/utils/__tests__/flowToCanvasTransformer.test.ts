// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import VisualFlowConstants from '../../constants/VisualFlowConstants';
import {ElementTypes} from '../../models/elements';
import type {FlowDefinitionResponse, FlowNode} from '../../models/responses';
import {StaticStepTypes, StepTypes} from '../../models/steps';
import {transformFlowToCanvas} from '../flowToCanvasTransformer';
import generateFlowGraph from '../generateFlowGraph';
import {transformReactFlow, validateFlowGraph} from '../reactFlowTransformer';

describe('flowToCanvasTransformer', () => {
  const createBaseFlowData = (nodes: FlowNode[]): FlowDefinitionResponse => ({
    id: 'test-flow',
    name: 'Test Flow',
    handle: 'test-flow',
    flowType: 'AUTHENTICATION',
    activeVersion: 1,
    createdAt: '2025-01-01T00:00:00Z',
    updatedAt: '2025-01-01T00:00:00Z',
    nodes,
  });

  describe('transformFlowToCanvas', () => {
    describe('Basic Transformation', () => {
      it('should transform an empty flow', () => {
        const flowData = createBaseFlowData([]);
        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toEqual([]);
        expect(result.edges).toEqual([]);
        expect(result.viewport).toEqual({x: 0, y: 0, zoom: 1});
      });

      it('should transform START node correctly', () => {
        const flowData = createBaseFlowData([
          {
            id: 'start-node',
            type: 'START',
            layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'start-node',
          type: StaticStepTypes.Start,
          deletable: false,
          data: {displayOnly: true},
        });
      });

      it('should transform END node correctly', () => {
        const flowData = createBaseFlowData([
          {
            id: 'end-node',
            type: 'END',
            layout: {position: {x: 500, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'end-node',
          type: StepTypes.End,
          deletable: false,
          resourceType: 'STEP',
          category: 'INTERFACE',
        });
      });

      it('should transform PROMPT node correctly', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 0}, size: {width: 300, height: 200}},
            meta: {
              components: [{id: 'text-1', type: 'TEXT', content: 'Welcome'}],
            },
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'prompt-node',
          type: StepTypes.View,
          resourceType: 'STEP',
          category: 'INTERFACE',
        });
        expect(result.nodes[0].data.components).toHaveLength(1);
      });

      it('should map a BOOLEAN_INPUT component back to the checkbox element', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 0}, size: {width: 300, height: 200}},
            meta: {
              components: [
                {
                  id: 'block-1',
                  type: 'BLOCK',
                  category: 'BLOCK',
                  components: [
                    {
                      id: 'checkbox-1',
                      type: 'BOOLEAN_INPUT',
                      category: 'FIELD',
                      ref: 'remember_me',
                      required: true,
                    },
                  ],
                },
              ],
            },
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const components = result.nodes[0].data.components as unknown as Record<string, unknown>[];
        const block = components[0];
        const checkbox = (block.components as Record<string, unknown>[])[0];

        expect(checkbox.type).toBe(ElementTypes.Checkbox);
        expect(checkbox.ref).toBe('remember_me');
      });

      it('should transform TASK_EXECUTION node correctly', () => {
        const flowData = createBaseFlowData([
          {
            id: 'task-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'UserOnboardingExecutor'},
            onSuccess: 'next-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'task-node',
          type: StepTypes.Execution,
          resourceType: 'STEP',
          category: 'WORKFLOW',
        });
        expect(result.nodes[0].data.action).toMatchObject({
          type: 'EXECUTOR',
          executor: {name: 'UserOnboardingExecutor'},
          onSuccess: 'next-node',
        });
        expect(result.nodes[0].data.action).not.toHaveProperty('onIncomplete');
      });

      it('should include onIncomplete in TASK_EXECUTION node when present', () => {
        const flowData = createBaseFlowData([
          {
            id: 'task-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'UserOnboardingExecutor'},
            onSuccess: 'next-node',
            onIncomplete: 'incomplete-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action).toHaveProperty('onIncomplete');
        expect(result.nodes[0].data.action?.onIncomplete).toBe('incomplete-node');
      });

      it('should restore the branching outcomes the executor declares when the flow omits them', () => {
        // A flow only persists an outcome that was wired to an edge, so a node saved without a
        // failure/incomplete connection came back without the keys that drive its output handles.
        const flowData = createBaseFlowData([
          {
            id: 'invite-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'InviteExecutor', mode: 'generate'},
            onSuccess: 'next-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action).toMatchObject({
          onSuccess: 'next-node',
          onFailure: '',
          onIncomplete: '',
        });
      });

      it('should keep the persisted target over the restored default outcome', () => {
        const flowData = createBaseFlowData([
          {
            id: 'invite-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'InviteExecutor', mode: 'generate'},
            onSuccess: 'next-node',
            onFailure: 'failure-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action?.onFailure).toBe('failure-node');
        expect(result.nodes[0].data.action?.onIncomplete).toBe('');
      });

      it('should not restore branching outcomes for an executor that declares none', () => {
        const flowData = createBaseFlowData([
          {
            id: 'revoke-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'SessionRevocationExecutor'},
            onSuccess: 'next-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action).not.toHaveProperty('onFailure');
        expect(result.nodes[0].data.action).not.toHaveProperty('onIncomplete');
      });

      it('should restore the resume outcome the handoff executor declares when the flow omits it', () => {
        const flowData = createBaseFlowData([
          {
            id: 'handoff-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'HandoffExecutor'},
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action).toMatchObject({onResume: '', onResend: ''});
        // A handoff ends its run, so it declares no success or failure outcome.
        expect(result.nodes[0].data.action?.onSuccess).toBeUndefined();
        expect(result.nodes[0].data.action).not.toHaveProperty('onFailure');
        expect(result.nodes[0].data.action).not.toHaveProperty('onIncomplete');
      });

      it('should keep only the persisted outcomes for an executor missing from the catalog', () => {
        const flowData = createBaseFlowData([
          {
            id: 'unknown-node',
            type: 'TASK_EXECUTION',
            executor: {name: 'NotACatalogExecutor'},
            onSuccess: 'next-node',
            onFailure: 'failure-node',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data.action?.onFailure).toBe('failure-node');
        expect(result.nodes[0].data.action).not.toHaveProperty('onIncomplete');
      });

      it('should transform DECISION node correctly', () => {
        const flowData = createBaseFlowData([
          {
            id: 'decision-node',
            type: 'DECISION' as FlowNode['type'],
            onSuccess: 'success-node',
            onFailure: 'failure-node',
            layout: {position: {x: 300, y: 0}, size: {width: 150, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'decision-node',
          type: StepTypes.Rule,
        });
      });
    });

    describe('Node Positions', () => {
      it('should preserve node layout positions', () => {
        const flowData = createBaseFlowData([
          {
            id: 'node-1',
            type: 'START',
            layout: {position: {x: 100, y: 200}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].position).toEqual({x: 100, y: 200});
      });

      it('should use default position when layout is missing', () => {
        const flowData = createBaseFlowData([
          {
            id: 'node-1',
            type: 'START',
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].position).toEqual({x: 0, y: 0});
      });

      it('should preserve measured dimensions from layout size', () => {
        const flowData = createBaseFlowData([
          {
            id: 'node-1',
            type: 'PROMPT',
            layout: {position: {x: 0, y: 0}, size: {width: 400, height: 300}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].measured).toEqual({width: 400, height: 300});
      });
    });

    describe('Edge Generation', () => {
      it('should generate edge from START to next node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'start-node',
            type: 'START',
            onSuccess: 'prompt-node',
            layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
          },
          {
            id: 'prompt-node',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(1);
        expect(result.edges[0]).toMatchObject({
          id: 'start-node-prompt-node',
          source: 'start-node',
          target: 'prompt-node',
          type: 'smoothstep',
        });
      });

      it('should generate edges from PROMPT node actions', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            prompts: [
              {action: {ref: 'button-1', nextNode: 'next-node-1'}},
              {action: {ref: 'button-2', nextNode: 'next-node-2'}},
            ],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'next-node-1',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'next-node-2',
            type: 'END',
            layout: {position: {x: 200, y: 200}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(2);
        expect(result.edges.some((e) => e.id === 'button-1')).toBe(true);
        expect(result.edges.some((e) => e.id === 'button-2')).toBe(true);
      });

      it('should generate edge from TASK_EXECUTION to next node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'task-node',
            type: 'TASK_EXECUTION',
            onSuccess: 'end-node',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
          {
            id: 'end-node',
            type: 'END',
            layout: {position: {x: 200, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(1);
        expect(result.edges[0].source).toBe('task-node');
        expect(result.edges[0].target).toBe('end-node');
      });

      it('should generate success and failure edges from DECISION node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'decision-node',
            type: 'DECISION' as FlowNode['type'],
            onSuccess: 'success-node',
            onFailure: 'failure-node',
            layout: {position: {x: 0, y: 0}, size: {width: 150, height: 100}},
          },
          {
            id: 'success-node',
            type: 'END',
            layout: {position: {x: 200, y: 0}, size: {width: 100, height: 50}},
          },
          {
            id: 'failure-node',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 200}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(2);
        expect(result.edges.some((e) => e.target === 'success-node')).toBe(true);
        expect(result.edges.some((e) => e.target === 'failure-node')).toBe(true);
      });

      it('should generate incomplete edge from TASK_EXECUTION node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'task-node',
            type: 'TASK_EXECUTION',
            onSuccess: 'success-node',
            onIncomplete: 'incomplete-node',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
          {
            id: 'success-node',
            type: 'END',
            layout: {position: {x: 200, y: 0}, size: {width: 100, height: 50}},
          },
          {
            id: 'incomplete-node',
            type: 'PROMPT',
            layout: {position: {x: 200, y: 200}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(2);
        const incompleteEdge = result.edges.find((e) =>
          e.sourceHandle?.endsWith(VisualFlowConstants.FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX),
        );
        expect(incompleteEdge).toBeDefined();
        expect(incompleteEdge?.target).toBe('incomplete-node');
      });

      it('should generate a resume edge from TASK_EXECUTION node, even without onSuccess', () => {
        const flowData = createBaseFlowData([
          {
            id: 'invite_handoff',
            type: 'TASK_EXECUTION',
            executor: {name: 'HandoffExecutor'},
            onResume: 'invite_verify',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
          {
            id: 'invite_verify',
            type: 'TASK_EXECUTION',
            executor: {name: 'InviteExecutor', mode: 'verify'},
            layout: {position: {x: 200, y: 200}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toEqual([
          expect.objectContaining({
            id: 'invite_handoff-resume-to-invite_verify',
            source: 'invite_handoff',
            sourceHandle: `invite_handoff${VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX}`,
            target: 'invite_verify',
          }),
        ]);
      });

      it('should not generate a resume edge to a node that does not exist', () => {
        const flowData = createBaseFlowData([
          {
            id: 'invite_handoff',
            type: 'TASK_EXECUTION',
            executor: {name: 'HandoffExecutor'},
            onResume: 'missing',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        expect(transformFlowToCanvas(flowData).edges).toHaveLength(0);
      });

      it('should generate a resend edge from TASK_EXECUTION node apart from its resume edge', () => {
        const flowData = createBaseFlowData([
          {
            id: 'send_invite_email',
            type: 'TASK_EXECUTION',
            executor: {name: 'EmailExecutor'},
            onSuccess: 'invite_handoff',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
          {
            id: 'invite_handoff',
            type: 'TASK_EXECUTION',
            executor: {name: 'HandoffExecutor'},
            onResume: 'invite_verify',
            onResend: 'send_invite_email',
            layout: {position: {x: 300, y: 0}, size: {width: 200, height: 100}},
          },
          {
            id: 'invite_verify',
            type: 'TASK_EXECUTION',
            executor: {name: 'InviteExecutor', mode: 'verify'},
            layout: {position: {x: 300, y: 300}, size: {width: 200, height: 100}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toContainEqual(
          expect.objectContaining({
            id: 'invite_handoff-resend-to-send_invite_email',
            source: 'invite_handoff',
            sourceHandle: `invite_handoff${VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX}`,
            target: 'send_invite_email',
          }),
        );
        expect(result.edges).toContainEqual(
          expect.objectContaining({id: 'invite_handoff-resume-to-invite_verify', target: 'invite_verify'}),
        );
      });

      it('should not generate a resend edge to a node that does not exist', () => {
        const flowData = createBaseFlowData([
          {
            id: 'invite_handoff',
            type: 'TASK_EXECUTION',
            executor: {name: 'HandoffExecutor'},
            onResend: 'missing',
            layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

        expect(transformFlowToCanvas(flowData).edges).toHaveLength(0);
      });

      it('should not generate edge for non-existent target node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'start-node',
            type: 'START',
            onSuccess: 'non-existent-node',
            layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(0);
      });

      it('should generate edge from display-only PROMPT node using next field', () => {
        const flowData = createBaseFlowData([
          {
            id: 'display-node',
            type: 'PROMPT',
            next: 'end-node',
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'end-node',
            type: 'END',
            layout: {position: {x: 400, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(1);
        const edge = result.edges[0];
        expect(edge.source).toBe('display-node');
        expect(edge.target).toBe('end-node');
        expect(edge.sourceHandle).toBe(`display-node${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`);
      });

      it('should not generate edge when next field references non-existent node', () => {
        const flowData = createBaseFlowData([
          {
            id: 'display-node',
            type: 'PROMPT',
            next: 'non-existent-node',
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(0);
      });

      it('should prefer prompt action edges over next field when PROMPT node has both', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            next: 'end-node',
            prompts: [{action: {ref: 'submit-btn', nextNode: 'end-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'end-node',
            type: 'END',
            layout: {position: {x: 400, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(1);
        // Should use action ref as edge ID (prompt source handle), not the node-level handle
        expect(result.edges[0].id).toBe('submit-btn');
        expect(result.edges[0].sourceHandle).toBe(`submit-btn${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`);
      });
    });

    describe('Component Transformation', () => {
      it('should restore button action from node actions', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'submit-btn', type: 'ACTION', label: 'Submit'}],
            },
            prompts: [{action: {ref: 'submit-btn', nextNode: 'next-node', executor: {name: 'SomeExecutor'}}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const component = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(component).toBeDefined();
        expect(component?.['action']).toMatchObject({
          type: 'EXECUTOR',
          onSuccess: 'next-node',
          executor: {name: 'SomeExecutor'},
        });
      });

      it("should restore the prompt action's type onto the element", () => {
        // A definition authored outside the builder carries the type only on the prompt action.
        // Without restoring it the property panel cannot show it and serialization drops it.
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'action_confirm', type: 'ACTION', label: 'Sign out'}],
            },
            prompts: [{action: {ref: 'action_confirm', type: 'CONFIRM', nextNode: 'next-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const component = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(component?.['actionType']).toBe('CONFIRM');
      });

      it('should restore the type when the element carries a cleared action type', () => {
        // Clearing the Action selector writes an empty string rather than dropping the key, and
        // cleanComponents keeps it, so a definition saved after a clear carries actionType: ''.
        // That means no type, so it must not block the backfill.
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'action_confirm', type: 'ACTION', actionType: '', label: 'Sign out'}],
            },
            prompts: [{action: {ref: 'action_confirm', type: 'CONFIRM', nextNode: 'next-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const component = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(component?.['actionType']).toBe('CONFIRM');
      });

      it('should keep an action type already on the element over the prompt action', () => {
        // The element is the authoring surface, so an unwired button that still carries a type
        // must not have it overwritten by a stale prompt action.
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'action_confirm', type: 'ACTION', actionType: 'REJECT', label: 'No'}],
            },
            prompts: [{action: {ref: 'action_confirm', type: 'CONFIRM', nextNode: 'next-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const component = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(component?.['actionType']).toBe('REJECT');
      });

      it('should leave the element without an action type when the prompt action has none', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'submit-btn', type: 'ACTION', label: 'Submit'}],
            },
            prompts: [{action: {ref: 'submit-btn', nextNode: 'next-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const component = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(component).not.toHaveProperty('actionType');
      });

      it('should normalize INPUT element properties', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [
                {id: 'email-input', type: 'EMAIL_INPUT', variant: 'EMAIL'},
                {id: 'password-input', type: 'PASSWORD_INPUT', variant: 'PASSWORD'},
              ],
            },
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const components = result.nodes[0].data.components as Record<string, unknown>[] | undefined;
        expect(components?.[0]?.['inputType']).toBe('email');
        expect(components?.[1]?.['inputType']).toBe('password');
      });

      it('should derive telephone and number input types from their variant', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [
                {id: 'phone-input', type: 'PHONE_INPUT', variant: 'TELEPHONE'},
                {id: 'number-input', type: 'NUMBER_INPUT', variant: 'NUMBER'},
              ],
            },
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const components = result.nodes[0].data.components as Record<string, unknown>[] | undefined;
        expect(components?.[0]?.['inputType']).toBe('tel');
        expect(components?.[1]?.['inputType']).toBe('number');
      });

      it('should derive a datetime-local input type for a date-time input', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [{id: 'valid-until-input', type: 'DATE_TIME_INPUT', ref: 'validUntil'}],
            },
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const components = result.nodes[0].data.components as Record<string, unknown>[] | undefined;
        expect(components?.[0]?.['inputType']).toBe('datetime-local');
      });

      it('should handle nested components (forms)', () => {
        const flowData = createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [
                {
                  id: 'form-1',
                  type: 'FORM',
                  components: [
                    {id: 'input-1', type: 'TEXT_INPUT'},
                    {id: 'button-1', type: 'ACTION'},
                  ],
                },
              ],
            },
            prompts: [{action: {ref: 'button-1', nextNode: 'next-node'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        const form = result.nodes[0].data.components?.[0] as Record<string, unknown> | undefined;
        expect(form).toBeDefined();
        const formComponents = form?.['components'] as Record<string, unknown>[] | undefined;
        expect(formComponents).toHaveLength(2);
        expect(formComponents?.[1]?.['action']).toBeDefined();
      });
    });

    describe('Viewport Calculation', () => {
      it('should return default viewport for empty nodes', () => {
        const flowData = createBaseFlowData([]);
        const result = transformFlowToCanvas(flowData);

        expect(result.viewport).toEqual({x: 0, y: 0, zoom: 1});
      });

      it('should calculate viewport based on node positions', () => {
        const flowData = createBaseFlowData([
          {
            id: 'node-1',
            type: 'START',
            layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
          },
          {
            id: 'node-2',
            type: 'END',
            layout: {position: {x: 500, y: 300}, size: {width: 100, height: 50}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        // Viewport should be calculated
        expect(result.viewport.zoom).toBeGreaterThan(0);
        expect(result.viewport.zoom).toBeLessThanOrEqual(1);
      });
    });

    describe('Node Deletability', () => {
      it('should mark START node as non-deletable', () => {
        const flowData = createBaseFlowData([
          {id: 'start', type: 'START', layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}}},
        ]);

        const result = transformFlowToCanvas(flowData);
        expect(result.nodes[0].deletable).toBe(false);
      });

      it('should mark END node as non-deletable', () => {
        const flowData = createBaseFlowData([
          {id: 'end', type: 'END', layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}}},
        ]);

        const result = transformFlowToCanvas(flowData);
        expect(result.nodes[0].deletable).toBe(false);
      });

      it('should mark PROMPT node as deletable', () => {
        const flowData = createBaseFlowData([
          {id: 'prompt', type: 'PROMPT', layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}}},
        ]);

        const result = transformFlowToCanvas(flowData);
        expect(result.nodes[0].deletable).toBe(true);
      });

      it('should mark TASK_EXECUTION node as deletable', () => {
        const flowData = createBaseFlowData([
          {id: 'task', type: 'TASK_EXECUTION', layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}}},
        ]);

        const result = transformFlowToCanvas(flowData);
        expect(result.nodes[0].deletable).toBe(true);
      });
    });

    describe('VARIABLES node transformation', () => {
      const declarations = [{identifier: 'supportEmail', type: 'EMAIL_INPUT', defaultValue: 'support@example.com'}];
      const flowData = createBaseFlowData([
        {id: 'start', type: 'START', onSuccess: 'vars'},
        {id: 'vars', type: 'VARIABLES', onSuccess: 'login', inputs: declarations},
        {id: 'login', type: 'TASK_EXECUTION', onSuccess: 'end', executor: {name: 'BasicAuthExecutor'}},
        {id: 'end', type: 'END'},
      ]);

      it('should show the node as a placeholder step that keeps what it declares', () => {
        const node = transformFlowToCanvas(flowData).nodes.find((n) => n.id === 'vars');

        expect(node).toMatchObject({
          type: StaticStepTypes.Variables,
          data: {displayOnly: true, inputs: declarations},
        });
      });

      it('should leave the node deletable, so its own remove button works on a saved flow', () => {
        const node = transformFlowToCanvas(flowData).nodes.find((n) => n.id === 'vars');

        expect(node?.deletable).toBe(true);
      });

      it('should draw the paths on both sides of the node', () => {
        const {edges} = transformFlowToCanvas(flowData);

        expect(edges.map((edge) => `${edge.source}->${edge.target}`)).toEqual([
          'start->vars',
          'vars->login',
          'login->end',
        ]);
        expect(edges.find((edge) => edge.source === 'vars')?.sourceHandle).toBe(
          `vars${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`,
        );
      });

      it('should write the node back as it was read', () => {
        const canvas = transformFlowToCanvas(flowData);
        const saved = transformReactFlow({nodes: canvas.nodes, edges: canvas.edges}).nodes.find((n) => n.id === 'vars');

        expect(saved).toMatchObject({type: 'VARIABLES', inputs: declarations, onSuccess: 'login'});
      });
    });

    describe('VARIABLES node onFailure', () => {
      const flowData = createBaseFlowData([
        {id: 'start', type: 'START', onSuccess: 'vars'},
        {
          id: 'vars',
          type: 'VARIABLES',
          onSuccess: 'end',
          onFailure: 'oops',
          inputs: [{identifier: 'social', type: 'CONNECTION_SELECT', category: 'IDENTITY_PROVIDER'}],
        },
        {id: 'oops', type: 'PROMPT', prompts: [{action: {ref: 'back', nextNode: 'start'}}]},
        {id: 'end', type: 'END'},
      ]);

      it('should draw the failure path from the failure handle', () => {
        const {edges} = transformFlowToCanvas(flowData);

        expect(edges.find((edge) => edge.source === 'vars' && edge.sourceHandle === 'failure')?.target).toBe('oops');
      });

      it('should write the failure path back as onFailure', () => {
        const canvas = transformFlowToCanvas(flowData);
        const saved = transformReactFlow({nodes: canvas.nodes, edges: canvas.edges}).nodes.find((n) => n.id === 'vars');

        expect(saved).toMatchObject({onSuccess: 'end', onFailure: 'oops'});
      });
    });

    describe('CALL node transformation', () => {
      it('should transform CALL node with flow ref, resourceType and category', () => {
        const flowData = createBaseFlowData([
          {
            id: 'call-1',
            type: 'CALL',
            flow: {ref: 'referenced-flow'},
            onSuccess: 'next-node',
            onFailure: 'failure-node',
            layout: {position: {x: 300, y: 400}, size: {width: 260, height: 120}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes).toHaveLength(1);
        expect(result.nodes[0]).toMatchObject({
          id: 'call-1',
          type: StepTypes.Call,
          resourceType: 'STEP',
          category: 'WORKFLOW',
        });
        expect(result.nodes[0].data).toMatchObject({
          flow: {ref: 'referenced-flow'},
          action: {
            type: 'CALL',
            flow: {ref: 'referenced-flow'},
            onSuccess: 'next-node',
            onFailure: 'failure-node',
          },
        });
      });

      it('should default flow to {ref: ""} when the API node has no flow field', () => {
        const flowData = createBaseFlowData([
          {
            id: 'call-1',
            type: 'CALL',
            layout: {position: {x: 0, y: 0}, size: {width: 260, height: 120}},
          },
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.nodes[0].data).toMatchObject({
          flow: {ref: ''},
          action: {type: 'CALL', flow: {ref: ''}},
        });
      });

      it('should generate the onSuccess edge from a CALL node using the _NEXT source handle', () => {
        const flowData = createBaseFlowData([
          {id: 'call-1', type: 'CALL', flow: {ref: 'ref'}, onSuccess: 'next-1'},
          {id: 'next-1', type: 'END'},
        ]);

        const result = transformFlowToCanvas(flowData);

        const successEdge = result.edges.find((e) => e.id === 'call-1-to-next-1');
        expect(successEdge).toBeDefined();
        expect(successEdge).toMatchObject({
          source: 'call-1',
          target: 'next-1',
          sourceHandle: `call-1${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`,
          type: 'smoothstep',
        });
      });

      it('should generate the onFailure edge from a CALL node using the "failure" source handle', () => {
        const flowData = createBaseFlowData([
          {id: 'call-1', type: 'CALL', flow: {ref: 'ref'}, onFailure: 'fail-1'},
          {id: 'fail-1', type: 'END'},
        ]);

        const result = transformFlowToCanvas(flowData);

        const failureEdge = result.edges.find((e) => e.id === 'call-1-failure-to-fail-1');
        expect(failureEdge).toBeDefined();
        expect(failureEdge).toMatchObject({
          source: 'call-1',
          target: 'fail-1',
          sourceHandle: 'failure',
        });
      });

      it('should not emit edges when CALL onSuccess/onFailure targets are missing from the node list', () => {
        const flowData = createBaseFlowData([
          {id: 'call-1', type: 'CALL', flow: {ref: 'ref'}, onSuccess: 'missing-1', onFailure: 'missing-2'},
        ]);

        const result = transformFlowToCanvas(flowData);

        expect(result.edges).toHaveLength(0);
      });
    });

    describe('Action Type Round Trip', () => {
      const signOutFlow = (): FlowDefinitionResponse =>
        createBaseFlowData([
          {
            id: 'prompt_confirm',
            type: 'PROMPT',
            meta: {
              components: [{id: 'action_confirm', type: 'ACTION', label: 'Sign out'}],
            },
            prompts: [{action: {ref: 'action_confirm', type: 'CONFIRM', nextNode: 'session_signout'}}],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'session_signout',
            type: 'TASK_EXECUTION',
            executor: {name: 'SessionSignOutExecutor'},
            layout: {position: {x: 400, y: 0}, size: {width: 200, height: 100}},
          },
        ]);

      it('should keep the action type when a definition is loaded and serialized again', () => {
        // Opening a flow in the builder and saving it must not change its meaning. Before the type
        // was restored onto the element, this round trip silently dropped it and a sign-out flow
        // regressed into an endless confirmation loop.
        const canvas = transformFlowToCanvas(signOutFlow());

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        const prompt = saved.nodes.find((node) => node.id === 'prompt_confirm');
        expect(prompt?.prompts?.[0].action).toMatchObject({
          ref: 'action_confirm',
          nextNode: 'session_signout',
          type: 'CONFIRM',
        });
      });
    });

    describe('Resume Round Trip', () => {
      it('should keep onResume and onSuccess apart when a handoff flow is loaded and serialized again', () => {
        const canvas = transformFlowToCanvas(
          createBaseFlowData([
            {
              id: 'start',
              type: 'START',
              onSuccess: 'invite_handoff',
              layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
            },
            {
              id: 'invite_handoff',
              type: 'TASK_EXECUTION',
              executor: {name: 'HandoffExecutor'},
              onSuccess: 'invite_generate',
              onResume: 'invite_verify',
              layout: {position: {x: 200, y: 0}, size: {width: 200, height: 100}},
            },
            {
              id: 'invite_generate',
              type: 'TASK_EXECUTION',
              executor: {name: 'InviteExecutor', mode: 'generate'},
              onSuccess: 'end',
              layout: {position: {x: 500, y: 0}, size: {width: 200, height: 100}},
            },
            {
              id: 'invite_verify',
              type: 'TASK_EXECUTION',
              executor: {name: 'InviteExecutor', mode: 'verify'},
              onSuccess: 'end',
              layout: {position: {x: 500, y: 300}, size: {width: 200, height: 100}},
            },
            {id: 'end', type: 'END', layout: {position: {x: 800, y: 0}, size: {width: 100, height: 50}}},
          ]),
        );

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        const handoff = saved.nodes.find((node) => node.id === 'invite_handoff');
        expect(handoff?.onSuccess).toBe('invite_generate');
        expect(handoff?.onResume).toBe('invite_verify');
        expect(validateFlowGraph(saved)).toEqual([]);
      });

      it('should keep onResend apart from onSuccess and onResume when a handoff flow is loaded and serialized again', () => {
        const canvas = transformFlowToCanvas(
          createBaseFlowData([
            {
              id: 'start',
              type: 'START',
              onSuccess: 'send_invite_email',
              layout: {position: {x: 0, y: 0}, size: {width: 100, height: 50}},
            },
            {
              id: 'send_invite_email',
              type: 'TASK_EXECUTION',
              executor: {name: 'EmailExecutor'},
              onSuccess: 'invite_handoff',
              layout: {position: {x: 200, y: 0}, size: {width: 200, height: 100}},
            },
            {
              id: 'invite_handoff',
              type: 'TASK_EXECUTION',
              executor: {name: 'HandoffExecutor'},
              onSuccess: 'end',
              onResume: 'invite_verify',
              onResend: 'send_invite_email',
              layout: {position: {x: 500, y: 0}, size: {width: 200, height: 100}},
            },
            {
              id: 'invite_verify',
              type: 'TASK_EXECUTION',
              executor: {name: 'InviteExecutor', mode: 'verify'},
              onSuccess: 'end',
              layout: {position: {x: 500, y: 300}, size: {width: 200, height: 100}},
            },
            {id: 'end', type: 'END', layout: {position: {x: 800, y: 0}, size: {width: 100, height: 50}}},
          ]),
        );

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        const handoff = saved.nodes.find((node) => node.id === 'invite_handoff');
        expect(handoff?.onSuccess).toBe('end');
        expect(handoff?.onResume).toBe('invite_verify');
        expect(handoff?.onResend).toBe('send_invite_email');
        expect(saved.nodes.find((node) => node.id === 'send_invite_email')?.onSuccess).toBe('invite_handoff');
        expect(validateFlowGraph(saved)).toEqual([]);
      });
    });

    describe('Executor input defaults', () => {
      const inputs = [
        {ref: 'input_locale', type: 'TEXT_INPUT', identifier: 'locale', required: false, defaultValue: 'en-US'},
        {
          ref: 'input_region',
          type: 'TEXT_INPUT',
          identifier: 'region',
          required: false,
          defaultValue: 'eu',
          constant: true,
        },
      ];

      it('should keep the default and constant of executor inputs through a load and save', () => {
        const canvas = transformFlowToCanvas(
          createBaseFlowData([
            {
              id: 'provisioning',
              type: 'TASK_EXECUTION',
              executor: {name: 'ProvisioningExecutor', inputs},
              layout: {position: {x: 0, y: 0}, size: {width: 200, height: 100}},
            },
          ]),
        );

        expect(canvas.nodes[0].data.action?.executor).toEqual({name: 'ProvisioningExecutor', inputs});

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        expect(saved.nodes.find((node) => node.id === 'provisioning')?.executor?.inputs).toEqual(inputs);
      });
    });

    describe('Prompt input defaults', () => {
      const promptFlow = (inputType: string, metaValue?: string) =>
        createBaseFlowData([
          {
            id: 'prompt-node',
            type: 'PROMPT',
            meta: {
              components: [
                {
                  id: 'block-1',
                  type: 'BLOCK',
                  components: [
                    {
                      id: 'input_department',
                      type: inputType,
                      ref: 'department',
                      ...(metaValue ? {value: metaValue} : {}),
                    },
                    {id: 'submit-btn', type: 'ACTION', eventType: 'SUBMIT'},
                  ],
                },
              ],
            },
            prompts: [
              {
                inputs: [
                  {
                    ref: 'input_department',
                    type: inputType,
                    identifier: 'department',
                    required: false,
                    defaultValue: 'Computer Science',
                  },
                ],
                action: {ref: 'submit-btn', nextNode: 'end-node'},
              },
            ],
            layout: {position: {x: 0, y: 0}, size: {width: 300, height: 200}},
          },
          {
            id: 'end-node',
            type: 'END',
            layout: {position: {x: 400, y: 0}, size: {width: 100, height: 50}},
          },
        ]);

      const restoredInput = (canvas: ReturnType<typeof transformFlowToCanvas>) => {
        const block = canvas.nodes[0].data.components?.[0] as {components: {value?: string}[]};

        return block.components[0];
      };

      it('should fill the value of the component from the default of its prompt input', () => {
        const canvas = transformFlowToCanvas(promptFlow('TEXT_INPUT'));

        expect(restoredInput(canvas).value).toBe('Computer Science');
      });

      it('should prefer the default of the prompt input over a stale value in the meta', () => {
        const canvas = transformFlowToCanvas(promptFlow('TEXT_INPUT', 'Old'));

        expect(restoredInput(canvas).value).toBe('Computer Science');
      });

      it('should not fill the value of an input that cannot hold a default', () => {
        const canvas = transformFlowToCanvas(promptFlow('PASSWORD_INPUT'));

        expect(restoredInput(canvas).value).toBeUndefined();
      });

      it('should keep the default through a load and save', () => {
        const canvas = transformFlowToCanvas(promptFlow('TEXT_INPUT'));

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        const prompt = saved.nodes.find((node) => node.id === 'prompt-node');
        expect(prompt?.prompts?.[0].inputs?.[0].defaultValue).toBe('Computer Science');
      });
    });

    describe('Node condition', () => {
      const condition = {key: '{{ctx(userEligibleForProvisioning)}}', value: 'true', onSkip: 'skip_target'};

      const conditionFlow = (): FlowDefinitionResponse =>
        createBaseFlowData([
          {id: 'start', type: 'START', onSuccess: 'provisioning'},
          {
            id: 'provisioning',
            type: 'TASK_EXECUTION',
            executor: {name: 'ProvisioningExecutor'},
            condition,
            onSuccess: 'auth_assert',
          },
          {id: 'skip_target', type: 'TASK_EXECUTION', executor: {name: 'AuthorizationExecutor'}, onSuccess: 'end'},
          {id: 'auth_assert', type: 'TASK_EXECUTION', executor: {name: 'AuthAssertExecutor'}, onSuccess: 'end'},
          {id: 'end', type: 'END'},
        ]);

      it.each<[string, FlowNode]>([
        ['TASK_EXECUTION', {id: 'node', type: 'TASK_EXECUTION', executor: {name: 'ProvisioningExecutor'}, condition}],
        [
          'PROMPT',
          {
            id: 'node',
            type: 'PROMPT',
            meta: {components: [{id: 'action_next', type: 'ACTION', label: 'Next'}]},
            prompts: [{action: {ref: 'action_next', nextNode: 'end'}}],
            condition,
          },
        ],
        ['CALL', {id: 'node', type: 'CALL', flow: {ref: 'called-flow'}, condition}],
      ])('should keep the condition of a %s node', (_type, apiNode) => {
        const canvas = transformFlowToCanvas(createBaseFlowData([apiNode, {id: 'end', type: 'END'}]));

        expect(canvas.nodes.find((n) => n.id === 'node')?.data.condition).toEqual(condition);
      });

      it('should not add a condition to a node that has none', () => {
        const canvas = transformFlowToCanvas(conditionFlow());

        expect(canvas.nodes.find((n) => n.id === 'auth_assert')?.data).not.toHaveProperty('condition');
      });

      it('should not draw the skip target as a connection', () => {
        const {edges} = transformFlowToCanvas(conditionFlow());

        expect(edges.filter((edge) => edge.source === 'provisioning').map((edge) => edge.target)).toEqual([
          'auth_assert',
        ]);
      });

      it('should keep the condition through a load and save', () => {
        const canvas = transformFlowToCanvas(conditionFlow());

        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        const provisioning = saved.nodes.find((node) => node.id === 'provisioning');
        expect(provisioning?.condition).toEqual(condition);
        expect(provisioning?.onSuccess).toBe('auth_assert');
        expect(saved.nodes.find((node) => node.id === 'auth_assert')).not.toHaveProperty('condition');
      });

      it('should keep the provisioning condition of a generated sign-in flow through a load and save', () => {
        const generated = generateFlowGraph({
          googleIdpId: 'google-idp',
          hasCredentialsAuth: true,
          hasPasskey: false,
          hasSmsOtp: false,
        });
        const generatedCondition = generated.nodes.find((node) => node.id === 'provisioning')?.condition;
        expect(generatedCondition?.onSkip).toBeTruthy();

        const canvas = transformFlowToCanvas(createBaseFlowData(generated.nodes));
        const saved = transformReactFlow({edges: canvas.edges, nodes: canvas.nodes});

        expect(saved.nodes.find((node) => node.id === 'provisioning')?.condition).toEqual(generatedCondition);
        expect(validateFlowGraph(saved)).toEqual([]);
      });
    });
  });
});
