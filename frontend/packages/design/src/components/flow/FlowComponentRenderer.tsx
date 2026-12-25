// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  EmbeddedFlowComponentType,
  EmbeddedFlowEventType,
  getConsentValidityInput,
  isConsentApprovalBlocked,
  type ConsentPurpose,
} from '@thunderid/react';
import type {JSX} from 'react';
import BlockAdapter, {ResendButtonAdapter} from './adapters/BlockAdapter';
import ConsentAdapter from './adapters/ConsentAdapter';
import CopyableTextAdapter from './adapters/CopyableTextAdapter';
import DividerAdapter from './adapters/DividerAdapter';
import IconAdapter from './adapters/IconAdapter';
import ImageAdapter from './adapters/ImageAdapter';
import KeyValueListAdapter from './adapters/KeyValueListAdapter';
import QrCodeAdapter from './adapters/QrCodeAdapter';
import RichTextAdapter from './adapters/RichTextAdapter';
import StackAdapter from './adapters/StackAdapter';
import StandaloneTriggerAdapter from './adapters/StandaloneTriggerAdapter';
import TextAdapter from './adapters/TextAdapter';
import TimerAdapter from './adapters/TimerAdapter';
import type {FlowComponent, FlowComponentRendererProps} from '../../models/flow';

type ConsentData = string | ConsentPurpose[] | {purposes: ConsentPurpose[]};

function parseConsentPurposes(consentData: ConsentData): ConsentPurpose[] {
  try {
    const parsed = (typeof consentData === 'string' ? JSON.parse(consentData) : consentData) as
      | ConsentPurpose[]
      | {purposes?: ConsentPurpose[]}
      | null;
    return (Array.isArray(parsed) ? parsed : parsed?.purposes) ?? [];
  } catch {
    return [];
  }
}

/**
 * Factory component that maps an embedded flow component to the appropriate adapter.
 *
 * Supported top-level types:
 * - `TEXT` → {@link TextAdapter}
 * - `RICH_TEXT` → {@link RichTextAdapter}
 * - `IMAGE` → {@link ImageAdapter}
 * - `KEY_VALUE_LIST` → {@link KeyValueListAdapter}
 * - `ICON` → {@link IconAdapter}
 * - `STACK` → {@link StackAdapter}
 * - `DIVIDER` → {@link DividerAdapter}
 * - `BLOCK` (form or trigger) → {@link BlockAdapter}
 * - `ACTION / TRIGGER` (standalone) → {@link StandaloneTriggerAdapter}
 * - `RESEND` (standalone) → {@link ResendButtonAdapter}
 *
 * Consumers must wrap their submit/trigger handlers into the normalised
 * `onSubmit(action, inputs)` callback.  Setting a `key` on the rendered
 * `<FlowComponentRenderer>` is the caller's responsibility.
 */
export default function FlowComponentRenderer({
  component,
  index,
  values,
  touched,
  fieldErrors,
  isLoading,
  resolve,
  onInputChange,
  onBlur,
  onSubmit,
  onValidate,
  maxImageSize,
  additionalData,
  renderField,
  isSubmitDisabled,
  rendersInputsWithoutSubmit,
  isAutoFocusDisabled,
}: FlowComponentRendererProps): JSX.Element | null {
  const comp = component as FlowComponent;

  // TEXT
  if ((comp.type as EmbeddedFlowComponentType) === EmbeddedFlowComponentType.Text || comp.type === 'TEXT') {
    return <TextAdapter component={comp} resolve={resolve} />;
  }

  // RICH_TEXT
  if (comp.type === 'RICH_TEXT') {
    return <RichTextAdapter component={comp} resolve={resolve} values={values} onSubmit={onSubmit} />;
  }

  // IMAGE
  if (comp.type === 'IMAGE') {
    return <ImageAdapter component={comp} resolve={resolve} maxWidth={maxImageSize} maxHeight={maxImageSize} />;
  }

  // ICON
  if (comp.type === 'ICON') {
    return <IconAdapter component={comp} />;
  }

  // STACK
  if (comp.type === 'STACK') {
    return (
      <StackAdapter
        component={comp}
        resolve={resolve}
        values={values}
        touched={touched}
        fieldErrors={fieldErrors}
        isLoading={isLoading}
        onInputChange={onInputChange}
        onBlur={onBlur}
        onSubmit={onSubmit}
        onValidate={onValidate}
        renderField={renderField}
        isSubmitDisabled={isSubmitDisabled}
        rendersInputsWithoutSubmit={rendersInputsWithoutSubmit}
        isAutoFocusDisabled={isAutoFocusDisabled}
      />
    );
  }

  // TIMER (standalone countdown timer component)
  if (comp.type === 'TIMER') {
    // A timer with a source counts down the seconds left that its step publishes under that key, such as how
    // long an authenticator app QR code lasts. Without one it counts down to the step's own expiry.
    const sourceKey = comp.source;
    const stepTimeout = additionalData?.['stepTimeout'];
    let expiresIn = 0;
    if (sourceKey) {
      expiresIn = Math.max(0, Math.floor(Number(additionalData?.[sourceKey]) || 0));
    } else if (stepTimeout != null) {
      // eslint-disable-next-line react-hooks/purity -- Date.now() is intentional for computing remaining time
      expiresIn = Math.max(0, Math.floor((Number(stepTimeout) - Date.now()) / 1000));
    }
    const textTemplate = resolve(comp.label) ?? 'Time remaining: {time}';
    // Once the timer runs out it says what happened and sends the action nested in it by itself, such as asking
    // for a new QR code. The action carries no inputs, so a half-typed code is not submitted with it.
    const {expiredLabel} = comp;
    const expiredActionComponent = comp.components?.find(
      (child) =>
        child.type === 'RESEND' || (child.type as EmbeddedFlowComponentType) === EmbeddedFlowComponentType.Action,
    );

    return (
      <TimerAdapter
        expiresIn={expiresIn}
        textTemplate={textTemplate}
        expiredText={expiredLabel ? resolve(expiredLabel) : undefined}
        onExpired={expiredActionComponent ? () => onSubmit(expiredActionComponent, {}) : undefined}
        isLoading={isLoading}
        restartKey={additionalData}
      />
    );
  }

  // DIVIDER
  if (comp.type === 'DIVIDER') {
    return <DividerAdapter component={comp} resolve={resolve} />;
  }

  // BLOCK (form block or trigger block)
  // When additionalData contains consent data, inject ConsentAdapter alongside the block.
  if ((comp.type as EmbeddedFlowComponentType) === EmbeddedFlowComponentType.Block || comp.type === 'BLOCK') {
    const hasConsent = additionalData?.['consentPrompt'] != null;
    const hasTimer = additionalData?.['stepTimeout'] != null;
    const stepTimeout = additionalData?.['stepTimeout'];
    // eslint-disable-next-line react-hooks/purity -- Date.now() is intentional for computing remaining time
    const expiresIn = stepTimeout != null ? Math.max(0, Math.floor((Number(stepTimeout) - Date.now()) / 1000)) : 0;
    const isExpiredOnMount = hasTimer && expiresIn <= 0;

    if (hasConsent) {
      const consentData = additionalData?.['consentPrompt'] as ConsentData;
      const validityInput = getConsentValidityInput(additionalData);
      // While an approved authorization detail shows a value that cannot be granted, the approving action
      // is disabled; denying stays available.
      return (
        <>
          <ConsentAdapter
            consentData={consentData}
            formValues={values}
            onInputChange={onInputChange}
            clientIdHost={additionalData?.['clientIdHost'] as string | undefined}
            redirectUriHost={additionalData?.['redirectUriHost'] as string | undefined}
            redirectUriLoopback={additionalData?.['redirectUriLoopback'] === 'true'}
            promptValidityPeriod={validityInput.enabled}
            maxValidityPeriod={validityInput.maxValidityPeriod}
            resolve={resolve}
          />
          <BlockAdapter
            component={component}
            index={index}
            values={values}
            touched={touched}
            fieldErrors={fieldErrors}
            isLoading={isLoading || isExpiredOnMount}
            resolve={resolve}
            onInputChange={onInputChange}
            onBlur={onBlur}
            onSubmit={onSubmit}
            onValidate={onValidate}
            additionalData={additionalData}
            approvalBlocked={isConsentApprovalBlocked(parseConsentPurposes(consentData), values)}
            renderField={renderField}
            isSubmitDisabled={isSubmitDisabled}
            rendersInputsWithoutSubmit={rendersInputsWithoutSubmit}
            isAutoFocusDisabled={isAutoFocusDisabled}
          />
        </>
      );
    }

    return (
      <BlockAdapter
        component={component}
        index={index}
        values={values}
        touched={touched}
        fieldErrors={fieldErrors}
        isLoading={isLoading || isExpiredOnMount}
        resolve={resolve}
        onInputChange={onInputChange}
        onBlur={onBlur}
        onSubmit={onSubmit}
        onValidate={onValidate}
        additionalData={additionalData}
        renderField={renderField}
        isSubmitDisabled={isSubmitDisabled}
        rendersInputsWithoutSubmit={rendersInputsWithoutSubmit}
        isAutoFocusDisabled={isAutoFocusDisabled}
      />
    );
  }

  // KEY_VALUE_LIST
  if ((comp.type as EmbeddedFlowComponentType) === EmbeddedFlowComponentType.KeyValueList) {
    return <KeyValueListAdapter component={comp} resolve={resolve} additionalData={additionalData} />;
  }

  // COPYABLE_TEXT
  if (comp.type === 'COPYABLE_TEXT') {
    return <CopyableTextAdapter component={comp} resolve={resolve} additionalData={additionalData} />;
  }

  // QR_CODE
  if (comp.type === 'QR_CODE') {
    return <QrCodeAdapter component={comp} resolve={resolve} additionalData={additionalData} />;
  }

  // Standalone RESEND (outside of a block, so it dispatches its own action)
  if (comp.type === 'RESEND') {
    return (
      <ResendButtonAdapter
        component={comp}
        isLoading={isLoading}
        resolve={resolve}
        onClick={() => onSubmit(comp, values)}
      />
    );
  }

  // Standalone ACTION / TRIGGER (outside of a block)
  if (
    (comp.type as EmbeddedFlowComponentType) === EmbeddedFlowComponentType.Action &&
    comp.eventType === EmbeddedFlowEventType.Trigger
  ) {
    return (
      <StandaloneTriggerAdapter
        component={comp}
        index={index}
        isLoading={isLoading}
        resolve={resolve}
        onSubmit={onSubmit}
        values={values}
      />
    );
  }

  return null;
}
