// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Node} from '@xyflow/react';
import {describe, expect, it} from 'vitest';
import {ExecutionTypes} from '../../models/steps';
import {WidgetTypes} from '../../models/widget';
import autoWireWidget, {type AutoWireMeta} from '../../utils/autoWireWidget';
import executors from '../executors.json';
import templates from '../templates.json';
import widgets from '../widgets.json';

interface Component {
  id?: string;
  type?: string;
  showErrorAbove?: boolean;
  expiredLabel?: string;
  ref?: string;
  source?: string;
  action?: {onSuccess?: string};
  components?: Component[];
}

interface FlowNode {
  id: string;
  type: string;
  executor?: {name?: string; mode?: string};
  onSuccess?: string;
  onFailure?: string;
  onIncomplete?: string;
  meta?: {components?: Component[]};
  prompts?: {inputs?: {identifier?: string; type?: string}[]; action?: {ref?: string; nextNode?: string}}[];
}

interface WidgetStep {
  id: string;
  type: string;
  data?: {
    action?: {
      executor?: {name?: string; mode?: string};
      onSuccess?: string;
      onFailure?: string;
      onIncomplete?: string;
    };
    components?: Component[];
  };
}

interface ExecutorEntry {
  data?: {action?: {executor?: {name?: string; mode?: string}; onFailure?: string; onIncomplete?: string}};
}

/** Every component of a view, nested ones included. */
const flatten = (components: Component[] = []): Component[] =>
  components.flatMap((component) => [component, ...flatten(component.components)]);

const totpExecutor = (mode: string): ExecutorEntry | undefined =>
  (executors as ExecutorEntry[]).find(
    (entry) =>
      entry.data?.action?.executor?.name === ExecutionTypes.TOTPAuth && entry.data.action.executor.mode === mode,
  );

describe('authenticator app executors', () => {
  it('offer one step per sign-in mode', () => {
    ['challenge', 'verify', 'register'].forEach((mode) => expect(totpExecutor(mode)).toBeDefined());
  });

  // Each mode completes, asks for input through its incomplete exit (the challenge with the QR code for a
  // user without an app), and fails on an error.
  it('declare the exits each mode uses', () => {
    ['challenge', 'verify', 'register'].forEach((mode) => {
      expect(totpExecutor(mode)?.data?.action).toHaveProperty('onFailure');
      expect(totpExecutor(mode)?.data?.action).toHaveProperty('onIncomplete');
    });
  });
});

describe('Password + TOTP template', () => {
  const template = (templates as {type?: string; config?: {nodes?: FlowNode[]}}[]).find(
    (candidate) => candidate.type === 'BASIC_TOTP_MFA',
  );
  const nodes: FlowNode[] = template?.config?.nodes ?? [];
  const node = (id?: string): FlowNode | undefined => nodes.find((candidate) => candidate.id === id);
  const byMode = (mode: string): FlowNode | undefined =>
    nodes.find((candidate) => candidate.executor?.name === ExecutionTypes.TOTPAuth && candidate.executor.mode === mode);

  /** The form holding a view's code field. */
  const codeForm = (components: Component[] = []): Component | undefined =>
    flatten(components).find(
      (component) => component.type === 'BLOCK' && flatten(component.components).some((c) => c.ref === 'totp'),
    );

  // A long screen would push an error at the top out of sight, so the code form shows a wrong code's error above
  // itself. Other screens keep the error at the top.
  it.each(['onSuccess', 'onIncomplete'] as const)(
    'shows a wrong code error above the code form of the prompt the challenge sends %s to',
    (exit) => {
      expect(codeForm(node(byMode('challenge')?.[exit])?.meta?.components)?.showErrorAbove).toBe(true);
    },
  );

  it('asks for the app after the password', () => {
    const password = nodes.find((candidate) => candidate.executor?.name === 'CredentialsAuthExecutor');

    expect(password?.onSuccess).toBe(byMode('challenge')?.id);
  });

  // A user with an app goes on to the code prompt; one without goes straight to the QR code. A failure is an
  // error, so the challenge leaves it unwired and the sign-in ends with that error.
  it('sends the challenge to the code prompt or to the enrollment prompt', () => {
    const challenge = byMode('challenge');
    const codePrompt = node(challenge?.onSuccess);
    const enrollment = node(challenge?.onIncomplete);

    expect(codePrompt?.type).toBe('PROMPT');
    expect(codePrompt?.prompts?.[0]?.action?.nextNode).toBe(byMode('verify')?.id);
    expect(challenge?.onFailure).toBeUndefined();
    expect(enrollment?.type).toBe('PROMPT');
    expect(enrollment?.prompts?.[0]?.action?.nextNode).toBe(byMode('register')?.id);
    expect(byMode('register')?.onIncomplete).toBe(enrollment?.id);
  });

  it('shows the QR code, the manual key, how long they last and a code field at enrollment', () => {
    const enrollment = node(byMode('challenge')?.onIncomplete);
    const components = flatten(enrollment?.meta?.components);

    expect(components).toContainEqual(
      expect.objectContaining({
        type: 'QR_CODE',
        source: 'totpUri',
        label: '{{ t(signin:forms.totp.enroll.qr.label) }}',
      }),
    );
    expect(components).toContainEqual(
      expect.objectContaining({type: 'COPYABLE_TEXT', source: 'totpSecret', collapsed: true}),
    );
    expect(components).toContainEqual(
      expect.objectContaining({
        type: 'TIMER',
        source: 'totpExpiresIn',
        label: '{{ t(signin:forms.totp.enroll.expiry) }}',
      }),
    );
    expect(components).toContainEqual(expect.objectContaining({type: 'OTP_INPUT', ref: 'totp'}));
    expect(enrollment?.prompts?.[0]?.inputs).toEqual([expect.objectContaining({identifier: 'totp'})]);
  });

  // Once the QR code expires, the timer asks for a new one by itself. The action carries no inputs and goes to
  // the same register step, which starts a new enrollment once the old one has ended.
  it('asks for a new QR code once the QR code expires', () => {
    const enrollment = node(byMode('challenge')?.onIncomplete);
    const timer = flatten(enrollment?.meta?.components).find((component) => component.type === 'TIMER');
    const newQRCode = timer?.components?.find((component) => component.type === 'RESEND');

    expect(timer?.expiredLabel).toBe('{{ t(signin:forms.totp.enroll.expired) }}');
    expect(newQRCode?.id).toBeDefined();
    expect(enrollment?.prompts).toContainEqual({
      inputs: [],
      action: {ref: newQRCode?.id, nextNode: byMode('register')?.id},
    });
  });

  it('asks an enrolled user for a code and returns it to the code step', () => {
    const verify = byMode('verify');
    const codePrompt = node(verify?.onIncomplete);

    expect(codePrompt?.type).toBe('PROMPT');
    expect(codePrompt?.prompts?.[0]?.action?.nextNode).toBe(verify?.id);
    expect(codePrompt?.prompts?.[0]?.inputs).toEqual([
      expect.objectContaining({identifier: 'totp', type: 'OTP_INPUT'}),
    ]);
    expect(flatten(codePrompt?.meta?.components)).not.toContainEqual(expect.objectContaining({type: 'QR_CODE'}));
  });

  // The description points at the entry, which the list shows from the step's data, since screen text cannot
  // carry a value a step sends.
  it('names the app entry on the code prompt', () => {
    const codePrompt = node(byMode('verify')?.onIncomplete);

    expect(flatten(codePrompt?.meta?.components)).toContainEqual(
      expect.objectContaining({type: 'KEY_VALUE_LIST', source: 'totpEntry'}),
    );
  });

  // The assertion counts a completed TOTP step as the factor, so only the steps that check a code may
  // lead to it.
  it('reaches the assertion only through a checked code', () => {
    const authorization = node(byMode('verify')?.onSuccess);

    expect(byMode('register')?.onSuccess).toBe(authorization?.id);
    expect(node(authorization?.onSuccess)?.executor?.name).toBe('AuthAssertExecutor');
  });

  // The server refuses a task step whose failure exit does not lead to a prompt.
  it('sends every failure exit to a prompt', () => {
    nodes
      .filter((candidate) => candidate.onFailure)
      .forEach((candidate) => expect(node(candidate.onFailure)?.type).toBe('PROMPT'));
  });
});

describe('TOTP widget', () => {
  const steps: WidgetStep[] =
    (
      widgets.find((widget) => widget.type === WidgetTypes.TOTPAuthentication)?.config?.data as {
        steps?: WidgetStep[];
      }
    )?.steps ?? [];
  const step = (id?: string): WidgetStep | undefined => steps.find((candidate) => candidate.id === id);
  const byMode = (mode: string): WidgetStep | undefined =>
    steps.find(
      (candidate) =>
        candidate.data?.action?.executor?.name === ExecutionTypes.TOTPAuth &&
        candidate.data.action.executor.mode === mode,
    );
  const submitTarget = (view?: WidgetStep): string | undefined =>
    flatten(view?.data?.components).find((component) => component.type === 'ACTION')?.action?.onSuccess;

  it('sends a user without an app from the challenge to the enrollment view', () => {
    const enrollment = step(byMode('challenge')?.data?.action?.onIncomplete);

    expect(byMode('challenge')?.data?.action?.onFailure).toBe('');
    expect(enrollment?.type).toBe('VIEW');
    expect(submitTarget(enrollment)).toBe(byMode('register')?.id);
    expect(byMode('register')?.data?.action?.onIncomplete).toBe(enrollment?.id);
    expect(flatten(enrollment?.data?.components)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          type: 'QR_CODE',
          source: 'totpUri',
          label: '{{ t(signin:forms.totp.enroll.qr.label) }}',
        }),
        expect.objectContaining({type: 'COPYABLE_TEXT', source: 'totpSecret', collapsed: true}),
        expect.objectContaining({
          type: 'TIMER',
          source: 'totpExpiresIn',
          label: '{{ t(signin:forms.totp.enroll.expiry) }}',
        }),
        expect.objectContaining({type: 'OTP_INPUT', ref: 'totp'}),
      ]),
    );
  });

  it.each(['onSuccess', 'onIncomplete'] as const)(
    'shows a wrong code error above the code form of the view the challenge sends %s to',
    (exit) => {
      const view = step(byMode('challenge')?.data?.action?.[exit]);
      const form = flatten(view?.data?.components).find(
        (component) => component.type === 'BLOCK' && flatten(component.components).some((c) => c.ref === 'totp'),
      );

      expect(form?.showErrorAbove).toBe(true);
    },
  );

  it('asks for a new QR code once the QR code expires', () => {
    const enrollment = step(byMode('challenge')?.data?.action?.onIncomplete);
    const timer = flatten(enrollment?.data?.components).find((component) => component.type === 'TIMER');
    const newQRCode = timer?.components?.find((component) => component.type === 'RESEND');

    expect(timer?.expiredLabel).toBe('{{ t(signin:forms.totp.enroll.expired) }}');
    expect(newQRCode?.action?.onSuccess).toBe(byMode('register')?.id);
  });

  it('asks an enrolled user for a code in its own view, naming the app entry', () => {
    const codeView = step(byMode('challenge')?.data?.action?.onSuccess);

    expect(codeView?.type).toBe('VIEW');
    expect(byMode('verify')?.data?.action?.onIncomplete).toBe(codeView?.id);
    expect(submitTarget(codeView)).toBe(byMode('verify')?.id);
    expect(flatten(codeView?.data?.components)).toContainEqual(
      expect.objectContaining({type: 'KEY_VALUE_LIST', source: 'totpEntry'}),
    );
  });

  it('reaches the assertion only through a checked code', () => {
    const assertion = steps.find((candidate) => candidate.data?.action?.executor?.name === 'AuthAssertExecutor');

    expect(byMode('verify')?.data?.action?.onSuccess).toBe(assertion?.id);
    expect(byMode('register')?.data?.action?.onSuccess).toBe(assertion?.id);
  });

  // Dropped onto a flow, a checked code goes to the flow's authorization step, which sets the permissions the
  // assertion carries. That step is optional, so a flow without one sends the code to its assertion.
  it.each([
    {flow: 'an authorization step', executors: ['AuthorizationExecutor', 'AuthAssertExecutor']},
    {flow: 'no authorization step', executors: ['AuthAssertExecutor']},
  ])('sends a checked code to the first of the flow steps it can join, on a flow with $flow', ({executors}) => {
    const autoWire = (
      widgets.find((widget) => widget.type === WidgetTypes.TOTPAuthentication)?.config?.data as {
        __generationMeta__?: {autoWire?: AutoWireMeta};
      }
    )?.__generationMeta__?.autoWire;
    const taskNode = (id: string, executor: string, onSuccess = ''): Node =>
      ({
        id,
        type: 'TASK_EXECUTION',
        position: {x: 0, y: 0},
        data: {action: {executor: {name: executor}, onSuccess}},
      }) as unknown as Node;
    const flowNodes: Node[] = executors.map((executor: string) => taskNode(executor, executor));
    const widgetNodes: Node[] = [
      taskNode('verify', ExecutionTypes.TOTPAuth, 'bundled_assert'),
      taskNode('register', ExecutionTypes.TOTPAuth, 'bundled_assert'),
      taskNode('bundled_assert', 'AuthAssertExecutor', 'END'),
    ];

    const {nodes} = autoWireWidget(
      flowNodes,
      [...flowNodes, ...widgetNodes],
      [],
      autoWire,
      new Map([['AUTH_ASSERT_EXECUTOR_ID', 'bundled_assert']]),
      'default',
    );
    const onSuccessOf = (id: string): string | undefined =>
      (nodes.find((candidate: Node) => candidate.id === id) as WidgetStep | undefined)?.data?.action?.onSuccess;

    expect(onSuccessOf('verify')).toBe(executors[0]);
    expect(onSuccessOf('register')).toBe(executors[0]);
  });
});
