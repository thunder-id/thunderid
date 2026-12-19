// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {Application} from '@thunderid/react';
import {deriveEventType, shouldPromoteToSubmit} from './reactFlowTransformer';
import {containsTemplateLiteral} from '../components/resources/elements/adapters/TemplatePlaceholder';
import {ActionEventTypes, ElementCategories, ElementTypes, type Element} from '../models/elements';

/**
 * A flow element as consumed by the simulation preview, with the presentation
 * properties the renderers read.
 */
export interface PreviewComponent extends Element {
  label?: string;
  placeholder?: string;
  src?: string;
  alt?: string;
  align?: 'inherit' | 'left' | 'center' | 'right' | 'justify';
  image?: string;
  required?: boolean;
}

const APPLICATION_META_PATTERN = /\{\{\s*meta\(application\.(\w+)\)\s*\}\}/g;

/**
 * Deeply resolves `{{ meta(application.*) }}` placeholders in a component tree
 * against the selected application (e.g. logoUrl, name).
 */
export function resolveApplicationMeta<T>(value: T, application: Application): T {
  if (typeof value === 'string') {
    return value.replaceAll(APPLICATION_META_PATTERN, (_match, property: string) => {
      const resolved = (application as unknown as Record<string, unknown>)[property];
      return typeof resolved === 'string' ? resolved : '';
    }) as unknown as T;
  }
  if (Array.isArray(value)) {
    return (value as unknown[]).map((item: unknown) => resolveApplicationMeta(item, application)) as unknown as T;
  }
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, entry]) => [
        key,
        resolveApplicationMeta(entry, application),
      ]),
    ) as unknown as T;
  }
  return value;
}

/**
 * Deeply resolves i18n templates (`{{ t(...) }}`) in a component tree using the
 * provided text resolver, so the gate renderer receives display-ready labels
 * instead of raw translation keys it cannot resolve inside the console.
 */
export function resolveTemplatesDeep(value: unknown, resolveText: (raw: string) => string): unknown {
  if (typeof value === 'string') {
    return containsTemplateLiteral(value) ? resolveText(value) : value;
  }
  if (Array.isArray(value)) {
    return (value as unknown[]).map((item: unknown) => resolveTemplatesDeep(item, resolveText));
  }
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, entry]) => [
        key,
        resolveTemplatesDeep(entry, resolveText),
      ]),
    );
  }
  return value;
}

function escapeHtml(raw: string): string {
  return raw.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
}

/**
 * Skeleton markup for runtime-resolved input fields, mirroring the consent
 * placeholder's look: a dashed box sketching mock fields (label bar + input
 * outline) with an italic caption. Rendered through the gate's RICH_TEXT
 * adapter, so `currentColor`-based tints adapt to the applied theme.
 */
function dynamicFieldsSkeletonHtml(caption: string): string {
  // color-mix over currentColor keeps the borders tracking the applied theme's
  // text color, like the label bars — MUI palette tokens don't reach this HTML.
  const line = 'color-mix(in srgb, currentColor 40%, transparent)';
  const field = (labelWidth: string): string =>
    '<div style="margin-bottom:12px;">' +
    `<div style="width:${labelWidth};height:6px;border-radius:4px;background:currentColor;opacity:0.25;margin-bottom:7px;"></div>` +
    `<div style="height:36px;border:1px solid ${line};border-radius:6px;"></div>` +
    '</div>';
  return (
    `<div style="border:1px dashed ${line};border-radius:8px;padding:12px 14px 0;">` +
    `${field('35%')}${field('50%')}` +
    '</div>' +
    `<div style="text-align:center;font-style:italic;opacity:0.65;font-size:0.75em;margin:7px 0 0;">${escapeHtml(caption)}</div>`
  );
}

/**
 * Derives the runtime `eventType` for action components that don't carry one,
 * mirroring the save-time transformation (see `cleanComponents` in
 * reactFlowTransformer). The gate's block renderer only renders actions with an
 * `eventType`, so designer components without one would lose their buttons in
 * the themed preview.
 */
export function withDerivedEventTypes(list: PreviewComponent[], promoteSubmit = false): PreviewComponent[] {
  return list.map((component: PreviewComponent) => {
    let next = component;
    if (component.category === ElementCategories.Action && !(component as {eventType?: string}).eventType) {
      let eventType = deriveEventType(component as Element & {buttonType?: string});
      if (promoteSubmit && eventType === ActionEventTypes.Trigger) {
        eventType = ActionEventTypes.Submit;
      }
      next = {...component, eventType} as PreviewComponent;
    }
    if (next.components?.length) {
      const children = next.components as PreviewComponent[];
      next = {...next, components: withDerivedEventTypes(children, shouldPromoteToSubmit(children))};
    }
    return next;
  });
}

/**
 * Replaces dynamic input placeholders with a skeleton sketch of the fields.
 * The server resolves these into actual input fields at runtime, so the
 * preview shows a placeholder where the runtime ones will appear. The canvas
 * element's own placeholder/hint texts ("Dynamic Input", …) are builder
 * chrome and are blanked out.
 */
export function withDynamicFieldStandIns(list: PreviewComponent[], caption: string): PreviewComponent[] {
  return list.map((component: PreviewComponent) => {
    if (component.type === ElementTypes.DynamicInputPlaceholder) {
      return {
        ...component,
        type: ElementTypes.RichText,
        label: dynamicFieldsSkeletonHtml(caption),
        placeholder: '',
        hint: '',
      } as PreviewComponent;
    }
    if (component.components?.length) {
      return {...component, components: withDynamicFieldStandIns(component.components as PreviewComponent[], caption)};
    }
    return component;
  });
}

/**
 * Re-attaches the SDK-facing `action.ref` to RICH_TEXT components from the
 * simulation options. A rich-text link's option carries the component id as
 * `sourceComponentId` and the wiring ref as `edgeId`; the gate's RichTextAdapter
 * only dispatches an anchor click when the component exposes `action.ref`, and
 * that field can be lost by the time a loaded flow reaches the preview. Sourcing
 * it from the simulation graph makes link clicks work regardless.
 */
export function withRichTextActionRefs(
  list: PreviewComponent[],
  optionsByComponentId: Map<string, string>,
): PreviewComponent[] {
  return list.map((component: PreviewComponent) => {
    let next = component;
    const ref = component.type === ElementTypes.RichText ? optionsByComponentId.get(component.id) : undefined;
    if (ref && (component as {action?: {ref?: string}}).action?.ref !== ref) {
      next = {...component, action: {...(component as {action?: object}).action, ref}} as PreviewComponent;
    }
    if (next.components?.length) {
      next = {
        ...next,
        components: withRichTextActionRefs(next.components as PreviewComponent[], optionsByComponentId),
      };
    }
    return next;
  });
}

/**
 * Sample values the preview shows for elements that read their content from the step's data at runtime.
 */
export interface PreviewSampleValues {
  /** Shown by a copyable text, and as the value of a key-value list's single row. */
  value: string;
  /** The label of a key-value list's single row. */
  label: string;
}

/** The seconds a timer bound to step data counts down from in the preview. */
const PREVIEW_TIMER_SECONDS = '300';

/**
 * What a QR code encodes in the preview. Scanning it opens nothing, and its button links to the preview itself,
 * so a click keeps the screen in place.
 */
const PREVIEW_QR_CODE_VALUE = '#';

/**
 * Builds sample step data for the elements of a step that read their content from it at runtime, keyed by
 * each element's `source`: a QR code, a copyable text, a key-value list and a timer. Without it those elements
 * render nothing in the preview, as they do at runtime before the step publishes its data.
 */
export function previewStepData(list: PreviewComponent[], samples: PreviewSampleValues): Record<string, string> {
  const data: Record<string, string> = {};
  const collect = (components: PreviewComponent[]): void => {
    components.forEach((component: PreviewComponent) => {
      const source = (component as {source?: string}).source;
      if (source) {
        switch (component.type) {
          case ElementTypes.QrCode:
            data[source] = PREVIEW_QR_CODE_VALUE;
            break;
          case ElementTypes.CopyableText:
            data[source] = samples.value;
            break;
          case ElementTypes.KeyValueList:
            data[source] = JSON.stringify([{label: samples.label, value: samples.value}]);
            break;
          case ElementTypes.Timer:
            data[source] = PREVIEW_TIMER_SECONDS;
            break;
          default:
            break;
        }
      }
      if (component.components?.length) {
        collect(component.components as PreviewComponent[]);
      }
    });
  };
  collect(list);
  return data;
}
