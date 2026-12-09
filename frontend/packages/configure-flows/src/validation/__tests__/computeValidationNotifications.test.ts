// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Edge, Node} from '@xyflow/react';
import {describe, it, expect, vi} from 'vitest';
import {NotificationType} from '../../models/notification';
import type {StepData} from '../../models/steps';
import {computeValidationNotifications} from '../computeValidationNotifications';
import {
  COMMON_GRAPH_VALIDATION_RULES,
  GRAPH_VALIDATION_RULES,
  REGISTRATION_GRAPH_VALIDATION_RULES,
  SIGN_OUT_GRAPH_VALIDATION_RULES,
  VALIDATION_RULES,
} from '../validation-rules';

// Simple mock t function that returns the key
const t = vi.fn((key: string) => key) as unknown as import('i18next').TFunction;

/**
 * Helper to create a mock React Flow node with step data.
 */
function createNode(overrides: Partial<Node<StepData>> & {id: string}): Node {
  return {
    position: {x: 0, y: 0},
    data: {},
    ...overrides,
  } as Node;
}

/**
 * Helper to create a mock element within a step's components.
 */
function createElementNode(
  nodeId: string,
  elements: Record<string, unknown>[],
  nodeOverrides: Record<string, unknown> = {},
): Node {
  return createNode({
    id: nodeId,
    data: {components: elements} as unknown as StepData,
    ...nodeOverrides,
  });
}

describe('computeValidationNotifications', () => {
  describe('Required field validation', () => {
    it('should produce notification when a required field is missing', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'input-1', type: 'TEXT_INPUT', category: 'FIELD', config: {field: {}, styles: {}}},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(true);
      const notification = result.get('input-1_REQUIRED_FIELD_ERROR')!;
      expect(notification.getType()).toBe(NotificationType.ERROR);
      expect(notification.hasResourceFieldNotification('input-1_label')).toBe(true);
      expect(notification.hasResourceFieldNotification('input-1_ref')).toBe(true);
    });

    it('should not produce notification when required field is present in config', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'input-1',
            type: 'TEXT_INPUT',
            category: 'FIELD',
            config: {field: {}, styles: {}, label: 'Test Label'},
            ref: 'username',
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should not produce notification when required field is present on resource directly', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'input-1',
            type: 'TEXT_INPUT',
            category: 'FIELD',
            config: {field: {}, styles: {}},
            label: 'My Label',
            ref: 'field1',
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should produce notification only for missing fields when some are present', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'input-1', type: 'TEXT_INPUT', category: 'FIELD', config: {field: {}, styles: {}}, label: 'Has Label'},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(true);
      const notification = result.get('input-1_REQUIRED_FIELD_ERROR')!;
      // label is present, so only ref should be missing
      expect(notification.hasResourceFieldNotification('input-1_label')).toBe(false);
      expect(notification.hasResourceFieldNotification('input-1_ref')).toBe(true);
    });
  });

  describe('Nested property validation', () => {
    it('should validate nested properties via dotted path', () => {
      const nodes = [
        createNode({
          id: 'exec-1',
          data: {
            action: {executor: {name: 'GoogleOIDCAuthExecutor'}},
            properties: {idpId: 'google-idp-123'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should produce notification for missing nested property', () => {
      const nodes = [
        createNode({
          id: 'exec-1',
          data: {
            action: {executor: {name: 'GoogleOIDCAuthExecutor'}},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-1_REQUIRED_FIELD_ERROR')).toBe(true);
      expect(
        result.get('exec-1_REQUIRED_FIELD_ERROR')!.hasResourceFieldNotification('exec-1_data.properties.idpId'),
      ).toBe(true);
    });

    it('should treat {{IDP_NAME}} placeholder as missing value', () => {
      const nodes = [
        createNode({
          id: 'exec-1',
          data: {
            action: {executor: {name: 'GoogleOIDCAuthExecutor'}},
            properties: {idpId: '{{IDP_NAME}}'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should treat {{IDP_ID}} placeholder as missing value', () => {
      const nodes = [
        createNode({
          id: 'exec-1',
          data: {
            action: {executor: {name: 'GithubOAuthExecutor'}},
            properties: {idpId: '{{IDP_ID}}'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should treat {{SENDER_ID}} placeholder as missing value', () => {
      const nodes = [
        createNode({
          id: 'sms-1',
          data: {
            action: {executor: {name: 'SMSExecutor'}},
            properties: {senderId: '{{SENDER_ID}}'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('sms-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should flag an OpenID4VP executor with no presentation definition', () => {
      const nodes = [
        createNode({
          id: 'vp-1',
          data: {
            action: {executor: {name: 'OpenID4VPVerifyExecutor'}},
            properties: {presentation_definition_id: ''},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('vp-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should not flag an OpenID4VP executor with a presentation definition', () => {
      const nodes = [
        createNode({
          id: 'vp-2',
          data: {
            action: {executor: {name: 'OpenID4VPVerifyExecutor'}},
            properties: {presentation_definition_id: 'eudi-pid'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('vp-2_REQUIRED_FIELD_ERROR')).toBe(false);
    });
  });

  describe('Multiple element types', () => {
    it('should validate different element types independently', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'btn-1',
            type: 'ACTION',
            category: 'ACTION',
            config: {field: {}, styles: {}},
            label: 'Submit',
            variant: 'PRIMARY',
          },
          {id: 'input-1', type: 'TEXT_INPUT', category: 'FIELD', config: {field: {}, styles: {}}},
          {
            id: 'divider-1',
            type: 'DIVIDER',
            category: 'DISPLAY',
            config: {field: {}, styles: {}},
            variant: 'HORIZONTAL',
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      // Button and divider have all fields — no error
      expect(result.has('btn-1_REQUIRED_FIELD_ERROR')).toBe(false);
      expect(result.has('divider-1_REQUIRED_FIELD_ERROR')).toBe(false);
      // Input is missing label and ref — error
      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should require a label and a ref on a user select', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'user-select-1', type: 'USER_SELECT', category: 'FIELD', config: {field: {}, styles: {}}},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      const notification = result.get('user-select-1_REQUIRED_FIELD_ERROR')!;
      expect(notification.getType()).toBe(NotificationType.ERROR);
      expect(notification.hasResourceFieldNotification('user-select-1_label')).toBe(true);
      expect(notification.hasResourceFieldNotification('user-select-1_ref')).toBe(true);
    });

    it('should not report a user select that has a label and a ref', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'user-select-1',
            type: 'USER_SELECT',
            category: 'FIELD',
            config: {field: {}, styles: {}},
            label: 'Owner',
            ref: 'owner',
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('user-select-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should validate button with missing variant', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'btn-1', type: 'ACTION', category: 'ACTION', config: {field: {}, styles: {}}, label: 'Click me'},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('btn-1_REQUIRED_FIELD_ERROR')).toBe(true);
      expect(result.get('btn-1_REQUIRED_FIELD_ERROR')!.hasResourceFieldNotification('btn-1_variant')).toBe(true);
      expect(result.get('btn-1_REQUIRED_FIELD_ERROR')!.hasResourceFieldNotification('btn-1_label')).toBe(false);
    });

    it('should validate image with missing src', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'img-1', type: 'IMAGE', category: 'DISPLAY', config: {field: {}, styles: {}}},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('img-1_REQUIRED_FIELD_ERROR')).toBe(true);
      expect(result.get('img-1_REQUIRED_FIELD_ERROR')!.hasResourceFieldNotification('img-1_src')).toBe(true);
    });
  });

  describe('Form structural validation', () => {
    it('should produce notification when form has input fields but no submit button', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'form-1',
            type: 'BLOCK',
            category: 'BLOCK',
            config: {field: {}, styles: {}},
            components: [
              {
                id: 'input-1',
                type: 'TEXT_INPUT',
                category: 'FIELD',
                config: {field: {}, styles: {}},
                label: 'Name',
                ref: 'name',
              },
            ],
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('form-1_FORM_NO_SUBMIT_BUTTON')).toBe(true);
      expect(result.get('form-1_FORM_NO_SUBMIT_BUTTON')!.getType()).toBe(NotificationType.ERROR);
    });

    it('should not produce notification when form has input fields and a submit button', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'form-1',
            type: 'BLOCK',
            category: 'BLOCK',
            config: {field: {}, styles: {}},
            components: [
              {
                id: 'input-1',
                type: 'TEXT_INPUT',
                category: 'FIELD',
                config: {field: {}, styles: {}},
                label: 'Name',
                ref: 'name',
              },
              {
                id: 'btn-1',
                type: 'ACTION',
                category: 'ACTION',
                config: {field: {}, styles: {}},
                label: 'Submit',
                variant: 'PRIMARY',
                eventType: 'SUBMIT',
              },
            ],
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('form-1_FORM_NO_SUBMIT_BUTTON')).toBe(false);
    });

    it('should not produce notification when form has no input fields', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'form-1',
            type: 'BLOCK',
            category: 'BLOCK',
            config: {field: {}, styles: {}},
            components: [
              {
                id: 'text-1',
                type: 'TEXT',
                category: 'DISPLAY',
                config: {field: {}, styles: {}},
                label: 'Title',
                variant: 'HEADING_1',
              },
            ],
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('form-1_FORM_NO_SUBMIT_BUTTON')).toBe(false);
    });

    it('should treat dynamic input placeholder as an input-like field for submit validation', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'form-1',
            type: 'BLOCK',
            category: 'BLOCK',
            components: [
              {
                id: 'dynamic-inputs',
                type: 'DYNAMIC_INPUT_PLACEHOLDER',
                category: 'DISPLAY',
              },
            ],
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('form-1_FORM_NO_SUBMIT_BUTTON')).toBe(true);
    });
  });

  describe('Execution validation', () => {
    it('should validate SMS executor with missing senderId', () => {
      const nodes = [
        createNode({
          id: 'sms-step-1',
          data: {
            action: {executor: {name: 'SMSExecutor'}},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('sms-step-1_REQUIRED_FIELD_ERROR')).toBe(true);
      expect(
        result
          .get('sms-step-1_REQUIRED_FIELD_ERROR')!
          .hasResourceFieldNotification('sms-step-1_data.properties.senderId'),
      ).toBe(true);
    });

    it.each([
      ['no connectionId', {}],
      ['an empty connectionId', {connectionId: ''}],
    ])('should report an extension executor with %s as an error', (_label, properties) => {
      const nodes = [
        createNode({
          id: 'extension-step-1',
          data: {
            action: {executor: {name: 'ExtensionExecutor'}},
            properties,
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(
        result
          .get('extension-step-1_REQUIRED_FIELD_ERROR')
          ?.hasResourceFieldNotification('extension-step-1_data.properties.connectionId'),
      ).toBe(true);
    });

    it('should accept an extension executor with a connection', () => {
      const nodes = [
        createNode({
          id: 'extension-step-1',
          data: {
            action: {executor: {name: 'ExtensionExecutor'}},
            properties: {connectionId: 'conn-1', inputKeys: []},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('extension-step-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should not produce notification for executor with all fields present', () => {
      const nodes = [
        createNode({
          id: 'sms-step-1',
          data: {
            action: {executor: {name: 'SMSExecutor'}},
            properties: {senderId: 'my-sender'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('sms-step-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it.each([
      ['no senderId', {}],
      ['an empty senderId', {senderId: ''}],
      ['the {{SENDER_ID}} placeholder', {senderId: '{{SENDER_ID}}'}],
    ])('should report an email executor with %s as an error', (_label, properties) => {
      const nodes = [
        createNode({
          id: 'email-step-1',
          data: {
            action: {executor: {name: 'EmailExecutor'}},
            properties,
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('email-step-1_EMAIL_NO_SENDER')).toBe(true);
      expect(result.get('email-step-1_EMAIL_NO_SENDER')!.getType()).toBe(NotificationType.ERROR);
    });

    const executorWithInputs = (inputs: Record<string, unknown>[], extra: Record<string, unknown> = {}) => [
      createNode({
        id: 'exec-step-1',
        data: {action: {executor: {name: 'ProvisioningExecutor', inputs}}, ...extra} as unknown as StepData,
      }),
    ];
    const inputsField = 'exec-step-1_data.action.executor.inputs';

    it.each([
      ['no default', {}],
      ['an empty default', {defaultValue: ''}],
    ])('should report a constant executor input with %s as an error', (_label, extra) => {
      const nodes = executorWithInputs([
        {type: 'TEXT_INPUT', identifier: 'locale', required: false, constant: true, ...extra},
      ]);

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      const notification = result.get('exec-step-1_REQUIRED_FIELD_ERROR');
      expect(notification?.getType()).toBe(NotificationType.ERROR);
      expect(notification?.getResourceFieldNotification(inputsField)).toBe(
        'flows:core.validation.fields.executor.inputs',
      );
    });

    it.each([
      ['a constant with a default', {constant: true, defaultValue: 'en-US'}],
      ['a default that is not constant', {defaultValue: 'en-US'}],
      ['neither', {}],
    ])('should not report an executor input with %s', (_label, extra) => {
      const nodes = executorWithInputs([{type: 'TEXT_INPUT', identifier: 'locale', required: false, ...extra}]);

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-step-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should not report an executor whose inputs are not a list', () => {
      const nodes = executorWithInputs('invalid' as unknown as Record<string, unknown>[]);

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('exec-step-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should report the inputs and another missing field of the same executor in one notification', () => {
      const nodes = [
        createNode({
          id: 'sms-step-1',
          data: {
            action: {
              executor: {
                name: 'SMSExecutor',
                inputs: [{type: 'TEXT_INPUT', identifier: 'locale', required: false, constant: true}],
              },
            },
            properties: {},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      const notification = result.get('sms-step-1_REQUIRED_FIELD_ERROR');
      expect(notification?.hasResourceFieldNotification('sms-step-1_data.properties.senderId')).toBe(true);
      expect(notification?.hasResourceFieldNotification('sms-step-1_data.action.executor.inputs')).toBe(true);
    });

    it('should not report an email executor with a provider selected', () => {
      const nodes = [
        createNode({
          id: 'email-step-1',
          data: {
            action: {executor: {name: 'EmailExecutor'}},
            properties: {senderId: 'smtp-provider-1'},
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.has('email-step-1_EMAIL_NO_SENDER')).toBe(false);
    });
  });

  describe('Nested element validation', () => {
    it('should validate elements nested inside form components', () => {
      const nodes = [
        createElementNode('step-1', [
          {
            id: 'form-1',
            type: 'BLOCK',
            category: 'BLOCK',
            config: {field: {}, styles: {}},
            components: [{id: 'nested-input', type: 'TEXT_INPUT', category: 'FIELD', config: {field: {}, styles: {}}}],
          },
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      // The nested input should be validated
      expect(result.has('nested-input_REQUIRED_FIELD_ERROR')).toBe(true);
    });
  });

  describe('Edge cases', () => {
    it('should handle empty nodes array', () => {
      const result = computeValidationNotifications([], VALIDATION_RULES, t);

      expect(result.size).toBe(0);
    });

    it('should handle node with no components', () => {
      const nodes = [createNode({id: 'step-1', data: {} as StepData})];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.size).toBe(0);
    });

    it('should handle node with empty components array', () => {
      const nodes = [createElementNode('step-1', [])];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.size).toBe(0);
    });

    it('should handle element with undefined config', () => {
      const nodes = [
        createElementNode('step-1', [{id: 'input-1', type: 'TEXT_INPUT', category: 'FIELD', config: undefined}]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      // Should still produce notification for missing fields without crashing
      expect(result.has('input-1_REQUIRED_FIELD_ERROR')).toBe(true);
    });

    it('should not produce notifications for unrecognized element types', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'custom-1', type: 'CUSTOM_UNKNOWN', category: 'DISPLAY', config: {field: {}, styles: {}}},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.size).toBe(0);
    });

    it('should automatically remove notifications when element is removed from nodes', () => {
      // First computation with element
      const nodesWithElement = [
        createElementNode('step-1', [
          {id: 'input-1', type: 'TEXT_INPUT', category: 'FIELD', config: {field: {}, styles: {}}},
        ]),
      ];

      const result1 = computeValidationNotifications(nodesWithElement, VALIDATION_RULES, t);
      expect(result1.has('input-1_REQUIRED_FIELD_ERROR')).toBe(true);

      // Second computation without element — notification gone
      const nodesWithoutElement = [createElementNode('step-1', [])];

      const result2 = computeValidationNotifications(nodesWithoutElement, VALIDATION_RULES, t);
      expect(result2.has('input-1_REQUIRED_FIELD_ERROR')).toBe(false);
    });

    it('should include resource reference on notification for panel navigation', () => {
      const nodes = [
        createElementNode('step-1', [
          {id: 'btn-1', type: 'ACTION', category: 'ACTION', config: {field: {}, styles: {}}},
        ]),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      const notification = result.get('btn-1_REQUIRED_FIELD_ERROR')!;
      expect(notification.hasResource('btn-1')).toBe(true);
    });
  });

  describe('SSO pairing rule', () => {
    function createSsoCheckNode(id: string, checkpointRef?: string): Node {
      return createNode({
        id,
        type: 'TASK_EXECUTION',
        data: {
          action: {type: 'EXECUTOR', executor: {name: 'SSOCheckExecutor'}},
          ...(checkpointRef !== undefined ? {properties: {checkpointRef}} : {}),
        } as unknown as StepData,
      });
    }

    function createSessionNode(id: string): Node {
      return createNode({
        id,
        type: 'TASK_EXECUTION',
        data: {action: {type: 'EXECUTOR', executor: {name: 'SessionExecutor'}}} as unknown as StepData,
      });
    }

    it('should not run graph rules by default (flow-type-specific opt-in)', () => {
      const nodes = [createSsoCheckNode('sso_check_1'), createSessionNode('session_1')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t);

      expect(result.size).toBe(0);
    });

    it('should not report anything for a healthy pair', () => {
      const nodes = [createSsoCheckNode('sso_check_1', 'session_1'), createSessionNode('session_1')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES);

      expect(result.size).toBe(0);
    });

    it('should report an SSO check with a missing checkpointRef', () => {
      const nodes = [createSsoCheckNode('sso_check_1'), createSessionNode('session_1')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES);

      expect(result.has('sso_check_1_SSO_MISSING_CHECKPOINT_REF')).toBe(true);
      expect(result.get('sso_check_1_SSO_MISSING_CHECKPOINT_REF')!.getType()).toBe(NotificationType.ERROR);
      // The session is unreferenced as a consequence.
      expect(result.has('session_1_SSO_ORPHAN_SESSION')).toBe(true);
    });

    it('should report an SSO check whose checkpointRef points to a deleted session', () => {
      const nodes = [createSsoCheckNode('sso_check_1', 'session_gone')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES);

      expect(result.has('sso_check_1_SSO_INVALID_CHECKPOINT_REF')).toBe(true);
    });

    it('should report a session node not referenced by any SSO check', () => {
      const nodes = [createSessionNode('session_1')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES);

      expect(result.has('session_1_SSO_ORPHAN_SESSION')).toBe(true);
      const notification = result.get('session_1_SSO_ORPHAN_SESSION')!;
      expect(notification.getType()).toBe(NotificationType.ERROR);
      expect(notification.hasResource('session_1')).toBe(true);
    });
  });
  describe('Sign-out confirmation action rule', () => {
    const signOutButtonNode = (nodeId: string, buttonId: string): Node =>
      createNode({
        id: nodeId,
        data: {
          components: [
            {
              id: 'block_1',
              type: 'BLOCK',
              category: 'BLOCK',
              components: [
                {id: buttonId, type: 'ACTION', category: 'ACTION', eventType: 'SUBMIT', actionType: 'CONFIRM'},
              ],
            },
          ],
        } as unknown as StepData,
      });

    const signOutExecutorNode = (nodeId: string): Node =>
      createNode({
        id: nodeId,
        data: {action: {executor: {name: 'SessionSignOutExecutor'}}} as unknown as StepData,
      });

    const edge = (source: string, sourceHandle: string, target: string) =>
      ({id: `${source}-${target}`, source, sourceHandle, target}) as Edge;

    it('should accept a sign-out button wired to a session sign-out step', () => {
      const nodes = [signOutButtonNode('prompt_1', 'action_confirm'), signOutExecutorNode('session_signout')];
      const edges = [edge('prompt_1', 'action_confirm_NEXT', 'session_signout')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, SIGN_OUT_GRAPH_VALIDATION_RULES, edges);

      expect(result.has('action_confirm_SIGN_OUT_CONFIRM_INVALID_TARGET')).toBe(false);
      expect(result.has('action_confirm_SIGN_OUT_CONFIRM_NOT_CONNECTED')).toBe(false);
    });

    it('should report a sign-out button that leads somewhere else', () => {
      const nodes = [
        signOutButtonNode('prompt_1', 'action_confirm'),
        signOutExecutorNode('session_signout'),
        createNode({id: 'some_other_step'}),
      ];
      const edges = [edge('prompt_1', 'action_confirm_NEXT', 'some_other_step')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, SIGN_OUT_GRAPH_VALIDATION_RULES, edges);

      const notification = result.get('action_confirm_SIGN_OUT_CONFIRM_INVALID_TARGET')!;
      expect(notification).toBeDefined();
      // Semantically wrong rather than structurally broken: it must not block
      // saving, and it highlights the button itself rather than the step.
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('action_confirm')).toBe(true);
    });

    it('should report a sign-out button with no outgoing connection', () => {
      const nodes = [signOutButtonNode('prompt_1', 'action_confirm'), signOutExecutorNode('session_signout')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, SIGN_OUT_GRAPH_VALIDATION_RULES, []);

      const notification = result.get('action_confirm_SIGN_OUT_CONFIRM_NOT_CONNECTED')!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('action_confirm')).toBe(true);
    });

    it('should ignore buttons that do not raise the sign-out action', () => {
      const nodes = [
        createNode({
          id: 'prompt_1',
          data: {
            components: [{id: 'action_next', type: 'ACTION', category: 'ACTION', eventType: 'SUBMIT'}],
          } as unknown as StepData,
        }),
      ];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, SIGN_OUT_GRAPH_VALIDATION_RULES, []);

      // Element-level rules may still report on the button; only the sign-out
      // rule must stay silent.
      const signOutIds = [...result.keys()].filter((id) => id.includes('SIGN_OUT_CONFIRM'));
      expect(signOutIds).toEqual([]);
    });
  });

  describe('Resolve OU placement rule', () => {
    const executorNode = (id: string, name: string): Node =>
      createNode({
        id,
        type: 'TASK_EXECUTION',
        data: {action: {type: 'EXECUTOR', executor: {name}}} as unknown as StepData,
      });

    const edge = (source: string, target: string, sourceHandle: string | null = null) =>
      ({id: `${source}-${target}`, source, sourceHandle, target}) as Edge;

    // START -> [resolve before] -> sso_check -> (failure) login -> credentials -> [resolve between] -> session
    // -> [resolve after] -> assert, with the Resolve OU step wired in at one place.
    const flow = (placement: 'before' | 'between' | 'after'): {nodes: Node[]; edges: Edge[]} => {
      const nodes = [
        createNode({id: 'start', type: 'START'}),
        executorNode('sso_check', 'SSOCheckExecutor'),
        createNode({id: 'login'}),
        executorNode('credentials', 'CredentialsAuthExecutor'),
        executorNode('session', 'SessionExecutor'),
        executorNode('resolve_ou', 'OUResolverExecutor'),
        executorNode('assert', 'AuthAssertExecutor'),
      ];
      const chain = {
        before: ['start', 'resolve_ou', 'sso_check'],
        between: ['credentials', 'resolve_ou', 'session'],
        after: ['session', 'resolve_ou', 'assert'],
      }[placement];
      const edges = [
        edge('start', 'sso_check'),
        edge('sso_check', 'session'),
        edge('sso_check', 'login', 'failure'),
        edge('login', 'credentials', 'action_submit_NEXT'),
        edge('credentials', 'session'),
        edge('session', 'assert'),
      ].filter((e) => !(e.source === chain[0] && e.target === chain[2]));

      return {nodes, edges: [...edges, edge(chain[0], chain[1]), edge(chain[1], chain[2])]};
    };

    it.each(['before', 'between'] as const)('should accept a Resolve OU step %s the session', (placement) => {
      const {nodes, edges} = flow(placement);

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

      expect(result.has('resolve_ou_OU_RESOLVER_AFTER_SESSION')).toBe(false);
    });

    it('should report a Resolve OU step after the session', () => {
      const {nodes, edges} = flow('after');

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

      const notification = result.get('resolve_ou_OU_RESOLVER_AFTER_SESSION')!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('resolve_ou')).toBe(true);
    });

    it('should not apply outside sign-in flows', () => {
      const {nodes, edges} = flow('after');

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, edges);

      expect(result.has('resolve_ou_OU_RESOLVER_AFTER_SESSION')).toBe(false);
    });
  });

  describe('Resolve OU parent rule', () => {
    const resolver = (properties: Record<string, unknown>): Node =>
      createNode({
        id: 'resolve_ou',
        type: 'TASK_EXECUTION',
        data: {
          action: {type: 'EXECUTOR', executor: {name: 'OUResolverExecutor'}},
          properties,
        } as unknown as StepData,
      });

    it.each([[''], ['  '], ['{{PARENT_OU_ID}}'], [undefined]])(
      'should block saving a prompting Resolve OU step whose parent OU is %s',
      (parentOuId) => {
        const result = computeValidationNotifications(
          [resolver({resolveFrom: 'prompt', parentOuId})],
          VALIDATION_RULES,
          t,
          GRAPH_VALIDATION_RULES,
        );

        const notification = result.get('resolve_ou_OU_RESOLVER_NO_PARENT')!;
        expect(notification).toBeDefined();
        expect(notification.getType()).toBe(NotificationType.ERROR);
        expect(notification.hasResource('resolve_ou')).toBe(true);
      },
    );

    it('should accept a prompting Resolve OU step that names its parent OU', () => {
      const result = computeValidationNotifications(
        [resolver({resolveFrom: 'prompt', parentOuId: 'ou-1'})],
        VALIDATION_RULES,
        t,
        GRAPH_VALIDATION_RULES,
      );

      expect(result.has('resolve_ou_OU_RESOLVER_NO_PARENT')).toBe(false);
    });

    it('should not ask for a parent OU outside the prompt strategy or outside sign-in flows', () => {
      expect(
        computeValidationNotifications(
          [resolver({resolveFrom: 'promptAll'})],
          VALIDATION_RULES,
          t,
          GRAPH_VALIDATION_RULES,
        ).has('resolve_ou_OU_RESOLVER_NO_PARENT'),
      ).toBe(false);
      expect(
        computeValidationNotifications(
          [resolver({resolveFrom: 'prompt', parentOuId: ''})],
          VALIDATION_RULES,
          t,
          REGISTRATION_GRAPH_VALIDATION_RULES,
        ).has('resolve_ou_OU_RESOLVER_NO_PARENT'),
      ).toBe(false);
    });
  });

  describe('Role assignment roles rule', () => {
    const roleStep = (mode: string, roles: unknown): Node =>
      createNode({
        id: 'assign_roles',
        type: 'TASK_EXECUTION',
        data: {
          action: {type: 'EXECUTOR', executor: {name: 'RoleExecutor', mode}},
          properties: {roles},
        } as unknown as StepData,
      });

    it.each([[''], ['   '], [undefined]])('should block saving a sign-up that assigns roles %s', (roles) => {
      const result = computeValidationNotifications(
        [roleStep('role_assignment', roles)],
        VALIDATION_RULES,
        t,
        REGISTRATION_GRAPH_VALIDATION_RULES,
      );

      const notification = result.get('assign_roles_ROLE_ASSIGNMENT_NO_ROLES')!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.ERROR);
      expect(notification.hasResource('assign_roles')).toBe(true);
    });

    it('should accept a sign-up that names the roles it assigns', () => {
      const result = computeValidationNotifications(
        [roleStep('role_assignment', 'role-1 role-2')],
        VALIDATION_RULES,
        t,
        REGISTRATION_GRAPH_VALIDATION_RULES,
      );

      expect(result.has('assign_roles_ROLE_ASSIGNMENT_NO_ROLES')).toBe(false);
    });

    it('should not ask for roles in another mode or outside sign-up flows', () => {
      expect(
        computeValidationNotifications(
          [roleStep('role_selection', '')],
          VALIDATION_RULES,
          t,
          REGISTRATION_GRAPH_VALIDATION_RULES,
        ).has('assign_roles_ROLE_ASSIGNMENT_NO_ROLES'),
      ).toBe(false);
      expect(
        computeValidationNotifications(
          [roleStep('role_assignment', '')],
          VALIDATION_RULES,
          t,
          COMMON_GRAPH_VALIDATION_RULES,
        ).has('assign_roles_ROLE_ASSIGNMENT_NO_ROLES'),
      ).toBe(false);
    });
  });

  describe('Account linking reject action rule', () => {
    const rejectButtonNode = (nodeId: string, buttonId: string): Node =>
      createNode({
        id: nodeId,
        data: {
          components: [
            {
              id: 'block_1',
              type: 'BLOCK',
              category: 'BLOCK',
              components: [
                {id: buttonId, type: 'ACTION', category: 'ACTION', eventType: 'SUBMIT', actionType: 'REJECT'},
              ],
            },
          ],
        } as unknown as StepData,
      });

    const linkingExecutorNode = (nodeId: string): Node =>
      createNode({
        id: nodeId,
        data: {action: {executor: {name: 'AccountLinkingExecutor'}}} as unknown as StepData,
      });

    const edge = (source: string, sourceHandle: string, target: string) =>
      ({id: `${source}-${target}`, source, sourceHandle, target}) as Edge;

    it('should accept a reject button wired back to the linking step', () => {
      const nodes = [rejectButtonNode('prompt_1', 'action_reject'), linkingExecutorNode('linking')];
      const edges = [edge('prompt_1', 'action_reject_NEXT', 'linking')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

      expect(result.has('action_reject_LINKING_REJECT_INVALID_TARGET')).toBe(false);
      expect(result.has('action_reject_LINKING_REJECT_NOT_CONNECTED')).toBe(false);
    });

    it('should report a reject button that leads somewhere else', () => {
      const nodes = [
        rejectButtonNode('prompt_1', 'action_reject'),
        linkingExecutorNode('linking'),
        createNode({id: 'provisioning'}),
      ];
      const edges = [edge('prompt_1', 'action_reject_NEXT', 'provisioning')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

      const notification = result.get('action_reject_LINKING_REJECT_INVALID_TARGET')!;
      expect(notification).toBeDefined();
      // Semantically wrong rather than structurally broken: the server refuses the
      // save either way, so this must not block the author mid-draw.
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('action_reject')).toBe(true);
    });

    it('should report a reject button with no outgoing connection', () => {
      const nodes = [rejectButtonNode('prompt_1', 'action_reject'), linkingExecutorNode('linking')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, []);

      const notification = result.get('action_reject_LINKING_REJECT_NOT_CONNECTED')!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('action_reject')).toBe(true);
    });

    it('should stay silent in a flow with no linking step', () => {
      const nodes = [rejectButtonNode('prompt_1', 'action_reject')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, []);

      const linkingIds = [...result.keys()].filter((id) => id.includes('LINKING_REJECT'));
      expect(linkingIds).toEqual([]);
    });

    // The confirmation is deliberately unchecked: it leads to the
    // verification step and may point anywhere, so a rule here would flag a correct graph.
    it('should ignore a confirm button pointing away from the linking step', () => {
      const nodes = [
        createNode({
          id: 'prompt_1',
          data: {
            components: [
              {id: 'action_confirm', type: 'ACTION', category: 'ACTION', eventType: 'SUBMIT', actionType: 'CONFIRM'},
            ],
          } as unknown as StepData,
        }),
        linkingExecutorNode('linking'),
        createNode({id: 'password_prompt'}),
      ];
      const edges = [edge('prompt_1', 'action_confirm_NEXT', 'password_prompt')];

      const result = computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

      const linkingIds = [...result.keys()].filter((id) => id.includes('LINKING_REJECT'));
      expect(linkingIds).toEqual([]);
    });
  });

  describe('Account linking executor wiring rule', () => {
    const executorNode = (nodeId: string, executorName: string): Node =>
      createNode({
        id: nodeId,
        data: {action: {executor: {name: executorName}}} as unknown as StepData,
      });

    const edge = (source: string, sourceHandle: string | null, target: string) =>
      ({id: `${source}-${sourceHandle}-${target}`, source, sourceHandle, target}) as Edge;

    const run = (nodes: Node[], edges: Edge[]) =>
      computeValidationNotifications(nodes, VALIDATION_RULES, t, GRAPH_VALIDATION_RULES, edges);

    const baseNodes = (): Node[] => [
      executorNode('linking', 'AccountLinkingExecutor'),
      createNode({id: 'link_prompt'}),
      createNode({id: 'sign_in_prompt'}),
      executorNode('google', 'GoogleOIDCAuthExecutor'),
    ];

    it('should accept a linking step whose failure path signs in again before returning', () => {
      const edges = [
        edge('linking', 'linking_INCOMPLETE', 'link_prompt'),
        edge('linking', 'failure', 'sign_in_prompt'),
        edge('sign_in_prompt', 'action_google_NEXT', 'google'),
        edge('google', null, 'linking'),
      ];

      const result = run(baseNodes(), edges);

      expect(result.has('linking_LINKING_INCOMPLETE_NOT_CONNECTED')).toBe(false);
      expect(result.has('linking_LINKING_FAILURE_LOOP')).toBe(false);
    });

    it('should warn on a linking step with no incomplete connection', () => {
      const result = run(baseNodes(), []);

      const notification = result.get('linking_LINKING_INCOMPLETE_NOT_CONNECTED')!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('linking')).toBe(true);
    });

    it('should warn when the failure path returns to the linking step without a federated sign-in', () => {
      const edges = [
        edge('linking', 'linking_INCOMPLETE', 'link_prompt'),
        edge('linking', 'failure', 'sign_in_prompt'),
        edge('sign_in_prompt', 'action_retry_NEXT', 'linking'),
      ];

      const notification = run(baseNodes(), edges).get('linking_LINKING_FAILURE_LOOP')!;

      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('linking')).toBe(true);
    });

    it('should warn when the failure path returns through a federated step that failed', () => {
      const edges = [
        edge('linking', 'linking_INCOMPLETE', 'link_prompt'),
        edge('linking', 'failure', 'google'),
        edge('google', 'failure', 'linking'),
      ];

      expect(run(baseNodes(), edges).has('linking_LINKING_FAILURE_LOOP')).toBe(true);
    });

    it('should warn when the failure edge points straight at the linking step', () => {
      const edges = [edge('linking', 'linking_INCOMPLETE', 'link_prompt'), edge('linking', 'failure', 'linking')];

      expect(run(baseNodes(), edges).has('linking_LINKING_FAILURE_LOOP')).toBe(true);
    });
  });

  describe('Prompt input held constant rule', () => {
    const NOTIFICATION_ID = 'input_faculty_INPUT_HELD_CONSTANT';

    const executorNode = (inputs: Record<string, unknown>[]): Node =>
      createNode({
        id: 'exec_1',
        data: {action: {executor: {name: 'ProvisioningExecutor', inputs}}} as unknown as StepData,
      });
    const promptNode = (input: Record<string, unknown>): Node =>
      createElementNode('prompt_1', [
        {
          id: 'block_1',
          type: 'BLOCK',
          category: 'BLOCK',
          components: [{type: 'TEXT_INPUT', category: 'FIELD', ...input}],
        },
      ]);
    const compute = (nodes: Node[]) =>
      computeValidationNotifications(nodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, []);

    const constantFaculty = {
      type: 'TEXT_INPUT',
      identifier: 'faculty',
      required: false,
      defaultValue: 'Eng',
      constant: true,
    };

    it('should report a prompt input an executor holds constant', () => {
      const result = compute([executorNode([constantFaculty]), promptNode({id: 'input_faculty', ref: 'faculty'})]);

      const notification = result.get(NOTIFICATION_ID)!;
      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.ERROR);
      expect(notification.hasResource('input_faculty')).toBe(true);
    });

    it('should match the input by its name before its ref', () => {
      const result = compute([
        executorNode([constantFaculty]),
        promptNode({id: 'input_faculty', name: 'faculty', ref: 'department'}),
      ]);

      expect(result.has(NOTIFICATION_ID)).toBe(true);
    });

    it.each([
      ['the executor input is not constant', {...constantFaculty, constant: false}],
      ['the constant is for another input', {...constantFaculty, identifier: 'department'}],
    ])('should accept the flow when %s', (_, executorInput) => {
      const result = compute([executorNode([executorInput]), promptNode({id: 'input_faculty', ref: 'faculty'})]);

      expect(result.has(NOTIFICATION_ID)).toBe(false);
    });
  });

  describe('Rich text action wiring rule', () => {
    const NOTIFICATION_ID = 'rt_1_RICH_TEXT_ACTION_NOT_CONNECTED';

    const richText = (action: unknown): Record<string, unknown> => ({
      id: 'rt_1',
      type: 'RICH_TEXT',
      category: 'DISPLAY',
      action,
      label: '<p><a href="#" data-action-ref="action_recovery">Reset</a></p>',
    });

    const compute = (nodes: Node[], edges: Edge[] = []) =>
      computeValidationNotifications(nodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, edges);

    it('should accept a link wired to a step', () => {
      const nodes = [createElementNode('prompt_1', [richText({ref: 'action_recovery'})]), createNode({id: 'call_1'})];
      const edges = [{id: 'e-1', source: 'prompt_1', sourceHandle: 'rt_1_NEXT', target: 'call_1'} as Edge];

      expect(compute(nodes, edges).has(NOTIFICATION_ID)).toBe(false);
    });

    it('should report a link whose target step was deleted', () => {
      // React Flow drops the edge and leaves `action.ref` in place, so the link keeps
      // dispatching a ref that no longer resolves to a prompt.
      const result = compute([createElementNode('prompt_1', [richText({ref: 'action_recovery'})])]);

      const notification = result.get(NOTIFICATION_ID)!;
      expect(notification).toBeDefined();
      // Must not block saving: saving is how the author fixes the rest of the flow.
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('rt_1')).toBe(true);
    });

    it('should report a link nested inside a block', () => {
      const nodes = [
        createElementNode('prompt_1', [
          {id: 'block_1', type: 'BLOCK', category: 'BLOCK', components: [richText({ref: 'action_recovery'})]},
        ]),
      ];

      expect(compute(nodes).has(NOTIFICATION_ID)).toBe(true);
    });

    it('should ignore a rich text whose action was toggled off', () => {
      expect(compute([createElementNode('prompt_1', [richText(null)])]).has(NOTIFICATION_ID)).toBe(false);
    });

    it('should ignore a plain rich text and one carrying an empty ref', () => {
      expect(compute([createElementNode('prompt_1', [richText(undefined)])]).has(NOTIFICATION_ID)).toBe(false);
      expect(compute([createElementNode('prompt_1', [richText({ref: ''})])]).has(NOTIFICATION_ID)).toBe(false);
    });
  });

  describe('Resolve Variables failure target rule', () => {
    const edge = (target: string): Edge =>
      ({id: `vars-failure-${target}`, source: 'vars', sourceHandle: 'failure', target}) as Edge;
    const variablesNode = (): Node => createNode({id: 'vars', type: 'VARIABLES'});
    const run = (nodes: Node[], edges: Edge[]) =>
      computeValidationNotifications(nodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, edges);

    it('should accept a failure path that leads to a prompt view', () => {
      const result = run([variablesNode(), createNode({id: 'retry', type: 'VIEW'})], [edge('retry')]);

      expect(result.has('vars_VARIABLES_FAILURE_INVALID_TARGET')).toBe(false);
    });

    it('should warn when the failure path leads to a step that is not a prompt view', () => {
      const result = run([variablesNode(), createNode({id: 'end', type: 'END'})], [edge('end')]);
      const notification = result.get('vars_VARIABLES_FAILURE_INVALID_TARGET')!;

      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('vars')).toBe(true);
    });

    it('should stay silent when the failure handle is not connected', () => {
      const result = run([variablesNode()], []);

      expect(result.has('vars_VARIABLES_FAILURE_INVALID_TARGET')).toBe(false);
    });
  });

  describe('Resolve Variables declaration rule', () => {
    const NOTIFICATION_ID = 'vars_1_VARIABLES_NONE_DECLARED';
    const variablesNode = (id: string, inputs?: unknown[]): Node =>
      ({id, type: 'VARIABLES', position: {x: 0, y: 0}, data: inputs ? {inputs} : {}}) as Node;
    const compute = (nodes: Node[]) =>
      computeValidationNotifications(nodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, []);

    it('should warn when no Resolve Variables step declares a variable', () => {
      const notification = compute([variablesNode('vars_1'), variablesNode('vars_2', [])]).get(NOTIFICATION_ID)!;

      expect(notification).toBeDefined();
      expect(notification.getType()).toBe(NotificationType.WARNING);
      expect(notification.hasResource('vars_1')).toBe(true);
    });

    it('should accept the flow once any step declares a variable', () => {
      const declared = [{identifier: 'a', type: 'TEXT_INPUT'}];

      expect(compute([variablesNode('vars_1'), variablesNode('vars_2', declared)]).has(NOTIFICATION_ID)).toBe(false);
    });

    it('should say nothing about a flow without a Resolve Variables step', () => {
      expect(compute([createNode({id: 'plain'})]).size).toBe(0);
    });
  });

  describe('Resume edge', () => {
    // The invitee's steps hang off the handoff's resume handle only: a later run starts there.
    const nodes = (): Node[] => [
      createNode({id: 'start', type: 'START'}),
      createNode({
        id: 'invite_handoff',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: 'invite_verify'}},
      }),
      createNode({
        id: 'invite_verify',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'InviteExecutor', mode: 'verify'}, onSuccess: 'end'}},
      }),
      createNode({id: 'end', type: 'END'}),
    ];
    const edges: Edge[] = [
      {id: 'start-to-handoff', source: 'start', target: 'invite_handoff'},
      {
        id: 'invite_handoff-resume-to-invite_verify',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESUME',
        target: 'invite_verify',
      },
      {id: 'verify-to-end', source: 'invite_verify', sourceHandle: 'invite_verify_NEXT', target: 'end'},
    ];

    it.each([
      ['common', COMMON_GRAPH_VALIDATION_RULES],
      ['sign-in', GRAPH_VALIDATION_RULES],
      ['sign-up', REGISTRATION_GRAPH_VALIDATION_RULES],
    ])('should not flag a step whose only incoming edge is a resume edge (%s rules)', (_, rules) => {
      expect(computeValidationNotifications(nodes(), VALIDATION_RULES, t, rules, edges).size).toBe(0);
    });

    const compute = (graphNodes: Node[], graphEdges: Edge[]) =>
      computeValidationNotifications(graphNodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, graphEdges);

    it('should warn when a handoff step has no resume edge', () => {
      const result = compute(
        nodes(),
        edges.filter((edge) => edge.sourceHandle !== 'invite_handoff_RESUME'),
      );

      expect(result.get('invite_handoff_HANDOFF_RESUME_NOT_CONNECTED')?.getType()).toBe(NotificationType.WARNING);
    });

    it('should warn when a step other than a handoff has a resume edge', () => {
      const result = compute(nodes(), [
        ...edges,
        {id: 'verify-resume', source: 'invite_verify', sourceHandle: 'invite_verify_RESUME', target: 'invite_handoff'},
      ]);

      expect(result.get('invite_verify_RESUME_WITHOUT_HANDOFF')?.getType()).toBe(NotificationType.WARNING);
    });

    it.each([
      ['an end step', 'end'],
      ['the handoff step itself', 'invite_handoff'],
    ])('should warn when the resume edge leads to %s', (_, target) => {
      const result = compute(
        nodes(),
        edges.map((edge) => (edge.sourceHandle === 'invite_handoff_RESUME' ? {...edge, target} : edge)),
      );

      expect(result.get('invite_handoff_HANDOFF_RESUME_INVALID_TARGET')?.getType()).toBe(NotificationType.WARNING);
    });

    it('should accept a resume edge that leads to a prompt step', () => {
      const result = compute(
        [...nodes(), createNode({id: 'invite_prompt', type: 'VIEW'})],
        edges.map((edge) =>
          edge.sourceHandle === 'invite_handoff_RESUME' ? {...edge, target: 'invite_prompt'} : edge,
        ),
      );

      expect(result.has('invite_handoff_HANDOFF_RESUME_INVALID_TARGET')).toBe(false);
    });
  });

  describe('Resend edge', () => {
    // A resend replays the flow at the send step; the handoff's resend handle points back to it.
    const nodes = (): Node[] => [
      createNode({id: 'start', type: 'START'}),
      createNode({
        id: 'send_invite_email',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'EmailExecutor'}, onSuccess: 'invite_handoff'}},
      }),
      createNode({
        id: 'invite_handoff',
        type: 'TASK_EXECUTION',
        data: {
          action: {
            executor: {name: 'HandoffExecutor'},
            onResume: 'invite_verify',
            onResend: 'send_invite_email',
          },
        },
      }),
      createNode({
        id: 'invite_verify',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'InviteExecutor', mode: 'verify'}, onSuccess: 'end'}},
      }),
      createNode({id: 'invite_prompt', type: 'VIEW'}),
      createNode({id: 'end', type: 'END'}),
    ];
    const edges: Edge[] = [
      {id: 'start-to-send', source: 'start', target: 'send_invite_email'},
      {
        id: 'send-to-handoff',
        source: 'send_invite_email',
        sourceHandle: 'send_invite_email_NEXT',
        target: 'invite_handoff',
      },
      {
        id: 'invite_handoff-resume-to-invite_verify',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESUME',
        target: 'invite_verify',
      },
      {
        id: 'invite_handoff-resend-to-send_invite_email',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESEND',
        target: 'send_invite_email',
      },
      {id: 'verify-to-end', source: 'invite_verify', sourceHandle: 'invite_verify_NEXT', target: 'end'},
    ];

    const compute = (graphNodes: Node[], graphEdges: Edge[]) =>
      computeValidationNotifications(graphNodes, VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, graphEdges);
    const resendKeys = (result: ReturnType<typeof compute>): string[] =>
      [...result.keys()].filter((key) => key.includes('RESEND'));

    it('should accept a resend edge that leads back to the send step', () => {
      expect(resendKeys(compute(nodes(), edges))).toEqual([]);
    });

    it('should accept a handoff step without a resend edge', () => {
      const result = compute(
        nodes(),
        edges.filter((edge) => edge.sourceHandle !== 'invite_handoff_RESEND'),
      );

      expect(resendKeys(result)).toEqual([]);
    });

    it('should warn when a step other than a handoff has a resend edge', () => {
      const result = compute(nodes(), [
        ...edges,
        {
          id: 'verify-resend',
          source: 'invite_verify',
          sourceHandle: 'invite_verify_RESEND',
          target: 'send_invite_email',
        },
      ]);

      expect(result.get('invite_verify_RESEND_WITHOUT_HANDOFF')?.getType()).toBe(NotificationType.WARNING);
    });

    it('should warn when the resend edge leads to a step past the handoff', () => {
      const result = compute(
        nodes(),
        edges.map((edge) =>
          edge.sourceHandle === 'invite_handoff_RESEND' ? {...edge, target: 'invite_verify'} : edge,
        ),
      );

      expect(result.get('invite_handoff_HANDOFF_RESEND_NOT_BEFORE_HANDOFF')?.getType()).toBe(NotificationType.WARNING);
    });

    it.each([
      ['an end step', 'end'],
      ['a prompt step', 'invite_prompt'],
      ['the handoff step itself', 'invite_handoff'],
    ])('should warn when the resend edge leads to %s', (_, target) => {
      const result = compute(
        nodes(),
        edges.map((edge) => (edge.sourceHandle === 'invite_handoff_RESEND' ? {...edge, target} : edge)),
      );

      expect(result.get('invite_handoff_HANDOFF_RESEND_INVALID_TARGET')?.getType()).toBe(NotificationType.WARNING);
    });

    // The send step leads to a screen, which leads to the handoff, either by its own next edge or by a button.
    const throughScreen = (screenHandle: string): Edge[] => [
      ...edges.filter((edge) => edge.id !== 'send-to-handoff'),
      {
        id: 'send-to-prompt',
        source: 'send_invite_email',
        sourceHandle: 'send_invite_email_NEXT',
        target: 'invite_prompt',
      },
      {id: 'prompt-to-handoff', source: 'invite_prompt', sourceHandle: screenHandle, target: 'invite_handoff'},
    ];

    it('should accept a resend path that passes a screen without inputs', () => {
      expect(resendKeys(compute(nodes(), throughScreen('invite_prompt_NEXT')))).toEqual([]);
    });

    it('should warn when the resend path passes a screen that waits for input', () => {
      const result = compute(nodes(), throughScreen('action_submit_NEXT'));

      expect(result.get('invite_handoff_HANDOFF_RESEND_WAITS_FOR_INPUT')?.getType()).toBe(NotificationType.WARNING);
    });
  });

  describe('Handoff ends its run', () => {
    // The handoff is the last step of its run; the invitee's run starts at the resume edge.
    const nodes = (): Node[] => [
      createNode({id: 'start', type: 'START'}),
      createNode({id: 'invite_status', type: 'VIEW'}),
      createNode({
        id: 'invite_handoff',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: 'invite_verify'}},
      }),
      createNode({
        id: 'invite_verify',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'InviteExecutor', mode: 'verify'}, onSuccess: 'end'}},
      }),
      createNode({id: 'end', type: 'END'}),
    ];
    const edges: Edge[] = [
      {id: 'start-to-status', source: 'start', target: 'invite_status'},
      {id: 'status-to-handoff', source: 'invite_status', sourceHandle: 'invite_status_NEXT', target: 'invite_handoff'},
      {
        id: 'invite_handoff-resume-to-invite_verify',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESUME',
        target: 'invite_verify',
      },
      {id: 'verify-to-end', source: 'invite_verify', sourceHandle: 'invite_verify_NEXT', target: 'end'},
    ];

    const compute = (graphEdges: Edge[]) =>
      computeValidationNotifications(nodes(), VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, graphEdges);

    it('should accept a handoff with only its resume edge', () => {
      expect(compute(edges).has('invite_handoff_HANDOFF_HAS_NEXT')).toBe(false);
    });

    it.each([
      ['the end', 'end'],
      ['another step', 'invite_verify'],
    ])('should warn when a handoff leads on to %s', (_, target) => {
      const result = compute([
        ...edges,
        {id: 'handoff-next', source: 'invite_handoff', sourceHandle: 'invite_handoff_NEXT', target},
      ]);

      expect(result.get('invite_handoff_HANDOFF_HAS_NEXT')?.getType()).toBe(NotificationType.WARNING);
    });
  });

  describe('Invite link targets', () => {
    // invite_a's link is checked by verify_a in the same run; invite_b's waits for the handoff.
    const invite = (id: string, mode: string): Node =>
      createNode({id, type: 'TASK_EXECUTION', data: {action: {executor: {name: 'InviteExecutor', mode}}}});
    const nodes = (): Node[] => [
      createNode({id: 'start', type: 'START'}),
      invite('invite_a', 'generate'),
      invite('verify_a', 'verify'),
      invite('invite_b', 'generate'),
      createNode({id: 'failed', type: 'VIEW'}),
      createNode({
        id: 'invite_handoff',
        type: 'TASK_EXECUTION',
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: 'invite_accept'}},
      }),
      invite('invite_accept', 'accept'),
      createNode({id: 'end', type: 'END'}),
    ];
    const edges: Edge[] = [
      {id: 'start-to-a', source: 'start', target: 'invite_a'},
      {id: 'a-to-verify', source: 'invite_a', sourceHandle: 'invite_a_NEXT', target: 'verify_a'},
      {id: 'verify-to-b', source: 'verify_a', sourceHandle: 'verify_a_NEXT', target: 'invite_b'},
      {id: 'b-to-handoff', source: 'invite_b', sourceHandle: 'invite_b_NEXT', target: 'invite_handoff'},
      {
        id: 'handoff-resume',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESUME',
        target: 'invite_accept',
      },
      {
        id: 'handoff-resend',
        source: 'invite_handoff',
        sourceHandle: 'invite_handoff_RESEND',
        target: 'invite_a',
      },
      {id: 'accept-to-end', source: 'invite_accept', sourceHandle: 'invite_accept_NEXT', target: 'end'},
    ];
    const linkKeys = (result: ReturnType<typeof compute>) =>
      [...result.keys()].filter((key) => key.endsWith('_INVITE_LINK_HANDOFF_AND_VERIFY'));

    const compute = (graphEdges: Edge[]) =>
      computeValidationNotifications(nodes(), VALIDATION_RULES, t, COMMON_GRAPH_VALIDATION_RULES, graphEdges);

    it('should accept invite steps whose links each serve one step', () => {
      expect(linkKeys(compute(edges))).toEqual([]);
    });

    it('should warn when an invite link reaches a handoff on one path and a verify step on another', () => {
      const result = compute([
        ...edges,
        {id: 'a-failure', source: 'invite_a', sourceHandle: 'failure', target: 'failed'},
        {id: 'failed-to-handoff', source: 'failed', sourceHandle: 'failed_NEXT', target: 'invite_handoff'},
      ]);

      expect(linkKeys(result)).toEqual(['invite_a_INVITE_LINK_HANDOFF_AND_VERIFY']);
      expect(result.get('invite_a_INVITE_LINK_HANDOFF_AND_VERIFY')?.getType()).toBe(NotificationType.WARNING);
    });
  });
});
