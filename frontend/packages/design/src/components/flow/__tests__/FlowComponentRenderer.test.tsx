// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/* eslint-disable @typescript-eslint/no-unsafe-assignment */
import {act, screen, cleanup, fireEvent} from '@testing-library/react';
import {ThemeProvider, type EmbeddedFlowComponent} from '@thunderid/react';
import i18next from 'i18next';
import {I18nextProvider, initReactI18next} from 'react-i18next';
import {describe, it, expect, afterEach, vi} from 'vitest';
import type {RenderFlowField} from '../../../models/flow';
import renderWithProviders from '../../../test/renderWithProviders';
import FlowComponentRenderer from '../FlowComponentRenderer';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const noop = () => undefined;
const identity = (s: string | undefined) => s;

describe('FlowComponentRenderer KEY_VALUE_LIST routing', () => {
  it('renders KeyValueListAdapter when component type is KEY_VALUE_LIST', () => {
    const component = {
      id: 'kv-1',
      type: 'KEY_VALUE_LIST',
      source: 'linkingPromptDetails',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{linkingPromptDetails: [{label: 'Email', value: 'jane@example.com'}]}}
      />,
    );

    expect(screen.getByText('jane@example.com')).toBeTruthy();
  });
});

describe('FlowComponentRenderer — COPYABLE_TEXT routing', () => {
  it('renders CopyableTextAdapter when component type is COPYABLE_TEXT', () => {
    const component = {
      id: 'copyable-1',
      type: 'COPYABLE_TEXT',
      source: 'inviteLink',
      label: 'Invite Link',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{inviteLink: 'https://example.com/invite/abc123'}}
      />,
    );

    expect(screen.getByText('https://example.com/invite/abc123')).toBeTruthy();
  });

  it('renders the label from COPYABLE_TEXT component', () => {
    const component = {
      id: 'copyable-2',
      type: 'COPYABLE_TEXT',
      source: 'inviteLink',
      label: 'Invite Link',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{inviteLink: 'https://example.com/invite/xyz'}}
      />,
    );

    expect(screen.getByText('Invite Link')).toBeTruthy();
  });

  it('renders CopyableTextAdapter with empty value when source key is absent from additionalData', () => {
    const component = {
      id: 'copyable-3',
      type: 'COPYABLE_TEXT',
      source: 'missingKey',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{inviteLink: 'https://example.com/invite/abc123'}}
      />,
    );

    // CopyableTextAdapter still renders with empty value — Copy button present
    expect(screen.getByRole('button')).toBeTruthy();
  });

  it('renders QrCodeAdapter when component type is QR_CODE', () => {
    const component = {
      id: 'qr-1',
      type: 'QR_CODE',
      source: 'openid4vpWalletUri',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{openid4vpWalletUri: 'eudi-openid4vp://?client_id=test&request_uri=https%3A%2F%2Fexample.com'}}
      />,
    );

    // Without a label of its own, the button names a wallet, its first use.
    expect(screen.getByRole('link', {name: 'display.qr_code.open_wallet'})).toBeTruthy();
  });

  // Each flow names the app its QR code opens, such as an authenticator app.
  it('labels the QR_CODE button with the component label', () => {
    const component = {
      id: 'qr-label',
      type: 'QR_CODE',
      source: 'totpUri',
      label: 'Open in authenticator app',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{totpUri: 'otpauth://totp/Acme:alice?secret=JBSWY3DPEHPK3PXP&issuer=Acme'}}
      />,
    );

    expect(screen.getByRole('link', {name: 'Open in authenticator app'})).toHaveAttribute(
      'href',
      'otpauth://totp/Acme:alice?secret=JBSWY3DPEHPK3PXP&issuer=Acme',
    );
    expect(screen.queryByRole('link', {name: 'Open wallet on this device'})).toBeNull();
  });

  // Scanners find a code by the light border around it, so a code drawn on a dark page needs its own.
  // A timer can count down the seconds a step publishes, such as how long an authenticator app QR code lasts.
  it('counts a TIMER down from the seconds under its source key', () => {
    const component = {
      id: 'timer-source',
      type: 'TIMER',
      source: 'totpExpiresIn',
      label: 'This QR code expires in {time}',
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{totpExpiresIn: '272', stepTimeout: String(Date.now() + 10_000)}}
      />,
    );

    expect(screen.getByText(/^This QR code expires in 0?4:3[12]$/)).toBeTruthy();
  });

  // Once an authenticator app QR code expires, the timer says so and asks for a new one by itself. The action
  // carries no inputs, so a half-typed code is not submitted with it.
  const qrTimer = {
    id: 'timer-qr',
    type: 'TIMER',
    source: 'totpExpiresIn',
    label: 'This QR code expires in {time}',
    expiredLabel: 'This QR code has expired. Getting a new one',
    components: [{id: 'action_new_qr', type: 'RESEND', eventType: 'SUBMIT'}],
  } as unknown as EmbeddedFlowComponent;

  const renderQrTimer = (onSubmit: () => void, additionalData: Record<string, unknown>) => {
    const ui = (data: Record<string, unknown>) => (
      <FlowComponentRenderer
        component={qrTimer}
        index={0}
        values={{totp: '123'}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={onSubmit}
        additionalData={data}
      />
    );
    const result = renderWithProviders(ui(additionalData));

    return (data: Record<string, unknown>) => result.rerender(ui(data));
  };

  it('sends the action nested in a TIMER by itself once it runs out', () => {
    const onSubmit = vi.fn();
    vi.useFakeTimers();
    renderQrTimer(onSubmit, {totpExpiresIn: '1'});

    expect(onSubmit).not.toHaveBeenCalled();
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    vi.useRealTimers();

    expect(screen.getByText('This QR code has expired. Getting a new one')).toBeTruthy();
    expect(onSubmit).toHaveBeenCalledTimes(1);
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({id: 'action_new_qr'}), {});
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('holds back the action nested in a TIMER while time is left', () => {
    const onSubmit = vi.fn();
    renderQrTimer(onSubmit, {totpExpiresIn: '120'});

    expect(screen.getByText(/^This QR code expires in/)).toBeTruthy();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  // A new QR code lasts as long as the one before it, so the new response restarts the countdown even though
  // its duration is the same, and its expiry is reported again.
  it('restarts a TIMER for a new response with the same duration', () => {
    const onSubmit = vi.fn();
    vi.useFakeTimers();
    const rerender = renderQrTimer(onSubmit, {totpExpiresIn: '1'});
    act(() => {
      vi.advanceTimersByTime(2000);
    });

    rerender({totpExpiresIn: '1'});
    expect(screen.getByText(/^This QR code expires in/)).toBeTruthy();
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    vi.useRealTimers();

    expect(onSubmit).toHaveBeenCalledTimes(2);
  });

  it('counts a TIMER without a source down to the step expiry', () => {
    const component = {id: 'timer-step', type: 'TIMER', label: 'Expires in {time}'} as unknown as EmbeddedFlowComponent;
    // The renderer reads the clock again, so a fixed time keeps the deadline exactly 90 seconds away.
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-01-01T00:00:00Z'));

    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{stepTimeout: String(Date.now() + 90_000)}}
      />,
    );
    vi.useRealTimers();

    expect(screen.getByText('Expires in 1:30')).toBeTruthy();
  });

  it('draws the QR_CODE with the quiet zone the QR specification requires', () => {
    const component = {id: 'qr-margin', type: 'QR_CODE', source: 'totpUri'} as unknown as EmbeddedFlowComponent;

    const {container} = renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{totpUri: 'otpauth://totp/Acme:alice?secret=JBSWY3DPEHPK3PXP&issuer=Acme'}}
      />,
    );

    const modules = container.querySelectorAll('svg path')[1];
    expect(modules.getAttribute('d')).toMatch(/^M4 4/);
  });

  it('returns null for QR_CODE when source key is absent from additionalData', () => {
    const component = {
      id: 'qr-2',
      type: 'QR_CODE',
      source: 'openid4vpWalletUri',
    } as unknown as EmbeddedFlowComponent;

    const {container} = renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        additionalData={{}}
      />,
    );

    expect(container.firstChild).toBeNull();
  });

  it('returns null for an unknown component type', () => {
    const component = {
      id: 'unknown-1',
      type: 'UNKNOWN_TYPE',
    } as unknown as EmbeddedFlowComponent;

    const {container} = renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    expect(container.firstChild).toBeNull();
  });
});

describe('FlowComponentRenderer — space above submit buttons', () => {
  const render = (components: object[]) =>
    renderWithProviders(
      <FlowComponentRenderer
        component={{id: 'block_actions', type: 'BLOCK', components} as unknown as EmbeddedFlowComponent}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );
  const marginTop = (name: string): string => getComputedStyle(screen.getByRole('button', {name})).marginTop;
  const gapBetween = (upper: string, lower: string): number =>
    screen.getByRole('button', {name: lower}).getBoundingClientRect().top -
    screen.getByRole('button', {name: upper}).getBoundingClientRect().bottom;

  const deny = {id: 'action_deny', type: 'ACTION', eventType: 'SUBMIT', variant: 'SECONDARY', label: 'Deny'};
  const allow = {id: 'action_allow', type: 'ACTION', eventType: 'SUBMIT', variant: 'PRIMARY', label: 'Allow'};

  it('keeps the space above a single submit button', () => {
    render([allow]);

    expect(marginTop('Allow')).toBe('16px');
  });

  it('adds no space of its own above a submit button that follows another, so the buttons sit one gap apart', () => {
    render([deny, allow]);

    expect(marginTop('Deny')).toBe('16px');
    expect(marginTop('Allow')).toBe('0px');
    expect(gapBetween('Deny', 'Allow')).toBe(16);
  });

  it('keeps the space above side by side buttons in a row', () => {
    render([{id: 'stack_row', type: 'STACK', direction: 'row', components: [deny, allow]}]);

    expect(marginTop('Deny')).toBe('16px');
    expect(marginTop('Allow')).toBe('16px');
  });
});

describe('FlowComponentRenderer — BLOCK with STACK-nested actions', () => {
  const blockWithStackedActions = {
    id: 'block_onboarding_mode',
    type: 'BLOCK',
    components: [
      {
        id: 'stack_actions',
        type: 'STACK',
        direction: 'row',
        justify: 'center',
        components: [
          {id: 'action_create', type: 'ACTION', label: 'Create User', variant: 'PRIMARY', eventType: 'SUBMIT'},
          {id: 'action_invite', type: 'ACTION', label: 'Invite User', variant: 'OUTLINED', eventType: 'SUBMIT'},
        ],
      },
    ],
  } as unknown as EmbeddedFlowComponent;

  it('renders submit actions nested inside a stack', () => {
    renderWithProviders(
      <FlowComponentRenderer
        component={blockWithStackedActions}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    expect(screen.getByRole('button', {name: 'Create User'})).toBeTruthy();
    expect(screen.getByRole('button', {name: 'Invite User'})).toBeTruthy();
  });

  it('exposes the component id on rendered action buttons', () => {
    renderWithProviders(
      <FlowComponentRenderer
        component={blockWithStackedActions}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    // Consumers (e.g. the flow preview) map DOM buttons back to their flow
    // components through this id.
    expect(screen.getByRole('button', {name: 'Create User'}).id).toBe('action_create');
    expect(screen.getByRole('button', {name: 'Invite User'}).id).toBe('action_invite');
  });

  it('dispatches the secondary stacked action on click', () => {
    const onSubmit = vi.fn();
    renderWithProviders(
      <FlowComponentRenderer
        component={blockWithStackedActions}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={onSubmit}
      />,
    );

    fireEvent.click(screen.getByRole('button', {name: 'Invite User'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({id: 'action_invite'}), {});
  });

  it('dispatches the primary stacked action via form submit', () => {
    const onSubmit = vi.fn();
    renderWithProviders(
      <FlowComponentRenderer
        component={blockWithStackedActions}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={onSubmit}
      />,
    );

    fireEvent.click(screen.getByRole('button', {name: 'Create User'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({id: 'action_create'}), {});
  });

  it('renders a STACK without items as a flex layout', () => {
    renderWithProviders(
      <FlowComponentRenderer
        component={blockWithStackedActions}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    expect(getComputedStyle(document.getElementById('stack_actions')!).display).toBe('flex');
  });
});

describe('FlowComponentRenderer — STACK grid layout (items)', () => {
  const triggerAction = (id: string, label: string) => ({
    id,
    type: 'ACTION',
    label,
    variant: 'OUTLINE',
    eventType: 'TRIGGER',
  });

  const blockWithGridTriggers = (items: unknown, count = 4): EmbeddedFlowComponent => {
    const block = {
      id: 'block_login_id',
      type: 'BLOCK',
      components: [
        {
          id: 'stack_login_ids',
          type: 'STACK',
          direction: 'col',
          justify: 'center',
          items,
          components: Array.from({length: count}, (_, i) => triggerAction(`login_id_${i}`, `Option ${i}`)),
        },
      ],
    } as unknown as EmbeddedFlowComponent;
    return block;
  };

  const renderComponent = (component: EmbeddedFlowComponent, onSubmit: (...args: unknown[]) => void = noop) =>
    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={onSubmit}
      />,
    );

  // A computed template is either the literal `repeat(n, ...)` or, once the browser
  // resolves it, one entry per track. Counting whitespace alone gets the literal
  // form wrong, so parse the repeat count when it is still present.
  const trackCount = (template: string): number => {
    const repeatMatch = /^repeat\((\d+),/.exec(template);
    return repeatMatch ? Number(repeatMatch[1]) : template.split(' ').length;
  };

  const gridColumnCount = (id: string): number => {
    return trackCount(getComputedStyle(document.getElementById(id)!).gridTemplateColumns);
  };

  it('renders four trigger actions in a 2-column grid when items is 2', () => {
    renderComponent(blockWithGridTriggers(2));

    const stack = document.getElementById('stack_login_ids')!;
    expect(getComputedStyle(stack).display).toBe('grid');
    expect(gridColumnCount('stack_login_ids')).toBe(2);
    ['Option 0', 'Option 1', 'Option 2', 'Option 3'].forEach((label) => {
      expect(screen.getByRole('button', {name: label})).toBeTruthy();
    });
  });

  it('dispatches a trigger action rendered inside a grid stack', () => {
    const onSubmit = vi.fn();
    renderComponent(blockWithGridTriggers(2), onSubmit);

    fireEvent.click(screen.getByRole('button', {name: 'Option 2'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({id: 'login_id_2'}), {});
  });

  it('renders submit actions in a grid and keeps them wired', () => {
    const onSubmit = vi.fn();
    const block = {
      id: 'block_submits',
      type: 'BLOCK',
      components: [
        {
          id: 'stack_submits',
          type: 'STACK',
          items: 2,
          components: [
            {id: 'action_create', type: 'ACTION', label: 'Create User', variant: 'PRIMARY', eventType: 'SUBMIT'},
            {id: 'action_invite', type: 'ACTION', label: 'Invite User', variant: 'OUTLINED', eventType: 'SUBMIT'},
          ],
        },
      ],
    } as unknown as EmbeddedFlowComponent;

    renderComponent(block, onSubmit);

    expect(getComputedStyle(document.getElementById('stack_submits')!).display).toBe('grid');
    fireEvent.click(screen.getByRole('button', {name: 'Invite User'}));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({id: 'action_invite'}), {});
  });

  it('renders a standalone STACK with items as a grid', () => {
    const stack = {
      id: 'stack_standalone',
      type: 'STACK',
      items: 2,
      components: [triggerAction('opt_a', 'Option A'), triggerAction('opt_b', 'Option B')],
    } as unknown as EmbeddedFlowComponent;

    renderComponent(stack);

    expect(getComputedStyle(document.getElementById('stack_standalone')!).display).toBe('grid');
    expect(gridColumnCount('stack_standalone')).toBe(2);
  });

  it('supports arbitrary column counts with auto-flowing rows', () => {
    renderComponent(blockWithGridTriggers(3, 5));

    expect(gridColumnCount('stack_login_ids')).toBe(3);
    expect(screen.getAllByRole('button')).toHaveLength(5);
  });

  it('spreads the columns apart when justify distributes free space', () => {
    const block = blockWithGridTriggers(2) as unknown as {components: Record<string, unknown>[]};
    block.components[0].justify = 'space-between';

    renderComponent(block as unknown as EmbeddedFlowComponent);

    const stack = document.getElementById('stack_login_ids')!;
    const buttons = Array.from(stack.querySelectorAll<HTMLButtonElement>('button'), (button: HTMLButtonElement) =>
      button.getBoundingClientRect(),
    );
    const stackBox = stack.getBoundingClientRect();

    // First column starts at the left edge, second column ends at the right edge.
    expect(Math.round(buttons[0].left)).toBe(Math.round(stackBox.left));
    expect(Math.round(buttons[1].right)).toBe(Math.round(stackBox.right));
    // The two columns are no longer touching, which is what 1fr tracks would give.
    expect(buttons[1].left - buttons[0].right).toBeGreaterThan(0);
  });

  it('accepts items provided as a numeric string', () => {
    renderComponent(blockWithGridTriggers('2'));

    expect(getComputedStyle(document.getElementById('stack_login_ids')!).display).toBe('grid');
  });

  it('falls back to flex when items is not a number', () => {
    renderComponent(blockWithGridTriggers('garbage'));

    expect(getComputedStyle(document.getElementById('stack_login_ids')!).display).toBe('flex');
  });

  it('falls back to flex when items is a malformed numeric string', () => {
    renderComponent(blockWithGridTriggers('2invalid'));

    expect(getComputedStyle(document.getElementById('stack_login_ids')!).display).toBe('flex');
  });

  it('keeps the flex layout when items is 1, so previously authored stacks are unchanged', () => {
    renderComponent(blockWithGridTriggers(1));

    expect(getComputedStyle(document.getElementById('stack_login_ids')!).display).toBe('flex');
  });

  it('lays four children out on two rows when items is 2', () => {
    renderComponent(blockWithGridTriggers(2));

    const stack = document.getElementById('stack_login_ids')!;
    const tops = Array.from(stack.querySelectorAll<HTMLButtonElement>('button'), (button: HTMLButtonElement) =>
      Math.round(button.getBoundingClientRect().top),
    );
    expect(new Set(tops).size).toBe(2);
  });

  it('treats items as the row count when direction is column', () => {
    const block = blockWithGridTriggers(2) as unknown as {components: Record<string, unknown>[]};
    block.components[0].direction = 'column';

    renderComponent(block as unknown as EmbeddedFlowComponent);

    const stack = document.getElementById('stack_login_ids')!;
    const style = getComputedStyle(stack);
    expect(style.display).toBe('grid');
    expect(trackCount(style.gridTemplateRows)).toBe(2);
    expect(style.gridAutoFlow).toContain('column');
  });

  it('keeps the flex layout when items is absent', () => {
    const block = blockWithGridTriggers(2) as unknown as {components: Record<string, unknown>[]};
    delete block.components[0].items;

    renderComponent(block as unknown as EmbeddedFlowComponent);

    expect(getComputedStyle(document.getElementById('stack_login_ids')!).display).toBe('flex');
  });

  it('applies custom classes on stacks nested inside blocks', () => {
    const block = blockWithGridTriggers(2) as unknown as {components: Record<string, unknown>[]};
    block.components[0].classes = 'custom-stack';

    renderComponent(block as unknown as EmbeddedFlowComponent);

    const stack = document.getElementById('stack_login_ids')!;
    expect(stack.className).toContain('Flow--stack');
    expect(stack.className).toContain('custom-stack');
  });
});

describe('FlowComponentRenderer — standalone RESEND routing', () => {
  const resendComponent = {
    id: 'action_resend',
    type: 'RESEND',
    category: 'ACTION',
    eventType: 'SUBMIT',
    label: 'Resend',
  } as unknown as EmbeddedFlowComponent;

  const renderResend = (onSubmit: (...args: unknown[]) => void = noop) =>
    renderWithProviders(
      <FlowComponentRenderer
        component={resendComponent}
        index={0}
        values={{otp: '123456'}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={onSubmit}
      />,
    );

  it('renders a RESEND component that sits outside a block', () => {
    renderResend();

    expect(screen.getByText('Resend')).toBeTruthy();
  });

  it('dispatches its own action when clicked', () => {
    const onSubmit = vi.fn();
    renderResend(onSubmit);

    fireEvent.click(screen.getByText('Resend'));

    expect(onSubmit).toHaveBeenCalledWith(resendComponent, {otp: '123456'});
  });

  it('renders a RESEND component nested in a stack', () => {
    const stack = {
      id: 'stack_actions',
      type: 'STACK',
      direction: 'col',
      components: [resendComponent],
    } as unknown as EmbeddedFlowComponent;

    renderWithProviders(
      <FlowComponentRenderer
        component={stack}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    expect(screen.getByText('Resend')).toBeTruthy();
  });

  it('disables the button while the flow is loading', () => {
    renderWithProviders(
      <FlowComponentRenderer
        component={resendComponent}
        index={0}
        values={{}}
        isLoading
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
      />,
    );

    expect((document.getElementById('action_resend') as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('FlowComponentRenderer — consent client hosts', () => {
  const consentBlock = {
    id: 'consent_block',
    type: 'BLOCK',
    components: [{id: 'action_allow', type: 'ACTION', eventType: 'SUBMIT', variant: 'PRIMARY', label: 'Allow'}],
  } as unknown as EmbeddedFlowComponent;
  const consentPrompt = JSON.stringify([
    {
      purposeName: 'permissions:app1',
      purposeId: '',
      type: 'permissions',
      essential: null,
      optional: [{name: 'system'}],
    },
  ]);
  const deviceWarning =
    'This app runs on your device. Other programs on your device can use the same address, so continue only if you started this app.';
  // The consent strings as the Gate's locale bundle provides them.
  const gateI18n = i18next.createInstance();
  gateI18n
    .use(initReactI18next)
    .init({
      lng: 'en',
      resources: {
        en: {
          consent: {
            'client.hosts': 'Published by {{clientIdHost}}. Returns to {{redirectUriHost}}.',
            'client.deviceWarning': deviceWarning,
            'validity.label': 'Ask me again',
            'validity.remember': 'Remember my decision',
          },
        },
      },
      interpolation: {escapeValue: false},
    })
    .catch(() => undefined);

  // The SDK's consent components read the SDK theme, which the Gate's ThunderIDProvider supplies.
  const renderConsentBlock = (additionalData: Record<string, unknown>) =>
    renderWithProviders(
      <I18nextProvider i18n={gateI18n}>
        <ThemeProvider>
          <FlowComponentRenderer
            component={consentBlock}
            index={0}
            values={{}}
            isLoading={false}
            resolve={identity}
            onInputChange={noop}
            onSubmit={noop}
            additionalData={additionalData}
          />
        </ThemeProvider>
      </I18nextProvider>,
    );

  it('passes the hosts and the loopback flag from the flow data to the consent prompt', () => {
    renderConsentBlock({
      consentPrompt,
      clientIdHost: 'vscode.dev',
      redirectUriHost: '127.0.0.1',
      redirectUriLoopback: 'true',
    });

    expect(screen.getByText('Published by vscode.dev. Returns to 127.0.0.1.')).toBeTruthy();
    expect(screen.getByText(deviceWarning)).toBeTruthy();
  });

  it('shows no device warning when the flow data reports a redirect off the device', () => {
    renderConsentBlock({
      consentPrompt,
      clientIdHost: 'claude.ai',
      redirectUriHost: 'claude.ai',
      redirectUriLoopback: 'false',
    });

    expect(screen.getByText('Published by claude.ai. Returns to claude.ai.')).toBeTruthy();
    expect(screen.queryByText(deviceWarning)).toBeNull();
  });

  it('shows the validity input starting at the shortest period when the flow data asks for it', () => {
    renderConsentBlock({consentPrompt, promptConsentValidity: 'true', maxConsentValidity: '86400'});

    expect(screen.getByRole('checkbox', {name: 'Remember my decision'})).toBeChecked();
    expect(screen.getByRole<HTMLInputElement>('combobox', {name: /Ask me again/}).value).toBe('1 minute');
  });

  it('shows the validity input when the flow data has no maximum', () => {
    renderConsentBlock({consentPrompt, promptConsentValidity: 'true'});

    expect(screen.getByRole<HTMLInputElement>('combobox', {name: /Ask me again/}).value).toBe('1 minute');
  });

  it('shows no validity input when the flow data does not ask for it', () => {
    renderConsentBlock({consentPrompt, maxConsentValidity: '3600'});

    expect(screen.queryByRole('checkbox', {name: 'Remember my decision'})).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
  });

  it('shows no hosts when the flow data has none', () => {
    renderConsentBlock({consentPrompt});

    expect(screen.queryByText(/Published by/)).toBeNull();
    expect(screen.queryByText(deviceWarning)).toBeNull();
    expect(screen.getByRole('button', {name: 'Allow'})).toBeTruthy();
  });
});

describe('FlowComponentRenderer: extension points', () => {
  const pickerBlock = {
    id: 'block_1',
    type: 'BLOCK',
    components: [
      {id: 'input_picker', type: 'CUSTOM_PICKER', ref: 'picker', label: 'Picker'},
      {id: 'action_1', type: 'ACTION', eventType: 'SUBMIT', variant: 'PRIMARY', label: 'Continue'},
    ],
  } as unknown as EmbeddedFlowComponent;

  const renderField: RenderFlowField = (component) =>
    (component as {type: string}).type === 'CUSTOM_PICKER' ? <p>custom picker</p> : undefined;

  const renderRoot = (component: EmbeddedFlowComponent, extra: {isSubmitDisabled?: boolean} = {}) =>
    renderWithProviders(
      <FlowComponentRenderer
        component={component}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        renderField={renderField}
        {...extra}
      />,
    );

  it('passes renderField to the fields of a block', () => {
    renderRoot(pickerBlock);

    expect(screen.getByText('custom picker')).toBeTruthy();
  });

  it('passes renderField through a stack to a block inside it', () => {
    renderRoot({id: 'stack_1', type: 'STACK', components: [pickerBlock]} as unknown as EmbeddedFlowComponent);

    expect(screen.getByText('custom picker')).toBeTruthy();
  });

  it('passes renderField to a block that carries a consent prompt', () => {
    renderWithProviders(
      <FlowComponentRenderer
        component={pickerBlock}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        renderField={renderField}
        additionalData={{consentPrompt: {purposes: []}}}
      />,
    );

    expect(screen.getByText('custom picker')).toBeTruthy();
  });

  it('disables the submit buttons of a block when isSubmitDisabled is set', () => {
    renderRoot(pickerBlock, {isSubmitDisabled: true});

    expect(screen.getByRole('button', {name: 'Continue'}).hasAttribute('disabled')).toBe(true);
  });

  it('disables the submit buttons of a block inside a stack when isSubmitDisabled is set', () => {
    renderRoot({id: 'stack_1', type: 'STACK', components: [pickerBlock]} as unknown as EmbeddedFlowComponent, {
      isSubmitDisabled: true,
    });

    expect(screen.getByRole('button', {name: 'Continue'}).hasAttribute('disabled')).toBe(true);
  });

  it('leaves the submit buttons enabled by default', () => {
    renderRoot(pickerBlock);

    expect(screen.getByRole('button', {name: 'Continue'}).hasAttribute('disabled')).toBe(false);
  });
});

describe('FlowComponentRenderer — input autofocus', () => {
  const signInBlock = {
    id: 'block_sign_in',
    type: 'BLOCK',
    components: [
      {
        id: 'stack_fields',
        type: 'STACK',
        components: [{id: 'input_username', type: 'TEXT_INPUT', ref: 'username', label: 'Username'}],
      },
      {id: 'action_sign_in', type: 'ACTION', label: 'Sign In', variant: 'PRIMARY', eventType: 'SUBMIT'},
    ],
  } as unknown as EmbeddedFlowComponent;

  const renderBlock = (isAutoFocusDisabled?: boolean) =>
    renderWithProviders(
      <FlowComponentRenderer
        component={signInBlock}
        index={0}
        values={{}}
        isLoading={false}
        resolve={identity}
        onInputChange={noop}
        onSubmit={noop}
        isAutoFocusDisabled={isAutoFocusDisabled}
      />,
    );

  it('focuses the username input when it mounts', () => {
    const {container} = renderBlock();
    expect(document.activeElement).toBe(container.querySelector('input[name="username"]'));
  });

  it('leaves focus alone when autofocus is disabled', () => {
    const {container} = renderBlock(true);
    expect(document.activeElement).not.toBe(container.querySelector('input[name="username"]'));
  });
});
