// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {EmbeddedFlowComponent} from '@thunderid/react';
import type {JSX} from 'react';

/**
 * Represents a normalized embedded flow component with all optional properties
 * that may appear in embedded flow components (fields, display elements, buttons, layout containers).
 *
 * @remarks
 * This type extends {@link EmbeddedFlowComponent} and adds optional fields for
 * display, input, layout, and action components used in flow UIs.
 */
export type FlowComponent = EmbeddedFlowComponent & {
  /** Placeholder text for input fields */
  placeholder?: string;
  /** Whether the field is required */
  required?: boolean;
  /** Options for select fields */
  options?: unknown[];
  /** Hint or helper text */
  hint?: string;
  /** Visual variant (e.g., button style, text style) */
  variant?: string;
  /** Event type for actions (e.g., submit, trigger) */
  eventType?: string;
  /** Image source URL */
  src?: string;
  /** Image alt text */
  alt?: string;
  /** Image width (px) */
  width?: string;
  /** Image height (px) */
  height?: string;
  /** Icon name */
  name?: string;
  /** Icon size (px) */
  size?: number;
  /** Icon color */
  color?: string;
  /** Stack layout direction */
  direction?: 'row' | 'column';
  /** Stack gap (spacing) */
  gap?: number;
  /** Stack alignment */
  align?: string;
  /** Stack justification */
  justify?: string;
  /** Start icon for trigger buttons */
  startIcon?: string;
  /** Image for trigger buttons */
  image?: string;
  /** Data source key for dynamic components (e.g., COPYABLE_TEXT). References a key in additionalData. */
  source?: string;
  /** What a TIMER says once it runs out. Without it the timer shows its own timed-out text. */
  expiredLabel?: string;
  /** Hides the value behind a reveal control (e.g., COPYABLE_TEXT holding a secret). */
  masked?: boolean;
  /**
   * Shows only the label, as a control that reveals the value, until the End-User asks for it (e.g., COPYABLE_TEXT
   * holding a fallback most users do not need). Ignored without a label.
   */
  collapsed?: boolean;
  /** Shows the step's error right above this BLOCK instead of at the top of the step. */
  showErrorAbove?: boolean;
};

/**
 * Props for field adapters rendered inside form blocks.
 *
 * @remarks
 * Used by input adapters (text, password, select, etc.) to receive form state and handlers.
 */
export interface FlowFieldProps {
  /** The flow component definition */
  component: FlowComponent;
  /** Current form values */
  values: Record<string, string>;
  /** Touched fields */
  touched?: Record<string, boolean>;
  /** Field error messages */
  fieldErrors?: Record<string, string>;
  /** Whether the form is loading/submitting */
  isLoading: boolean;
  /** Template resolver for dynamic text */
  resolve: (template: string | undefined) => string | undefined;
  /** Input change handler */
  onInputChange: (field: string, value: string) => void;
  /** Blur handler for triggering validation when a field loses focus */
  onBlur?: (field: string) => void;
  /** Additional step data from the flow response */
  additionalData?: Record<string, unknown>;
  /** Stops the field from taking focus when it mounts */
  isAutoFocusDisabled?: boolean;
}

/**
 * Renders a field type the shared adapters do not cover, such as one that needs a signed-in session.
 * Return `undefined` to leave the component to the shared adapters.
 */
export type RenderFlowField = (component: FlowComponent, fieldProps: FlowFieldProps) => JSX.Element | null | undefined;

/**
 * Props for the top-level FlowComponentRenderer factory.
 *
 * @remarks
 * Consumers wrap their submit / trigger handlers into the normalized `onSubmit`
 * callback so each adapter doesn't need to know the underlying API shape.
 */
export interface FlowComponentRendererProps {
  /** The flow component definition */
  component: EmbeddedFlowComponent;
  /** Index of the component in the list */
  index: number;
  /** Current form values */
  values: Record<string, string>;
  /** Touched fields */
  touched?: Record<string, boolean>;
  /** Field error messages */
  fieldErrors?: Record<string, string>;
  /** Whether the form is loading/submitting */
  isLoading: boolean;
  /** Template resolver for dynamic text */
  resolve: (template: string | undefined) => string | undefined;
  /** Input change handler */
  onInputChange: (field: string, value: string) => void;
  /** Blur handler for triggering validation when a field loses focus */
  onBlur?: (field: string) => void;
  /**
   * Called whenever an ACTION fires (submit or trigger).
   * @param action - The action component that fired.
   * @param inputs - Current form values at the time of submission.
   */
  onSubmit: (action: EmbeddedFlowComponent, inputs: Record<string, string>) => void;
  /**
   * Optional client-side validation hook called before form submission.
   * Return `false` to prevent the submit from proceeding.
   */
  onValidate?: (components: EmbeddedFlowComponent[]) => boolean;
  /** Optional max size (px) to cap image dimensions, e.g. when rendered inside a Stack */
  maxImageSize?: number;
  /** Additional step data from the flow response */
  additionalData?: Record<string, unknown>;
  /** Renders field types the shared adapters do not cover. Called for each component in a form block. */
  renderField?: RenderFlowField;
  /** Disables the submit buttons and the Enter key, but not the inputs, for a step that cannot be submitted yet. */
  isSubmitDisabled?: boolean;
  /**
   * Draws the inputs of a block that has no submit action, such as one whose only action is a trigger. Off by
   * default, where such a block shows nothing.
   */
  rendersInputsWithoutSubmit?: boolean;
  /** Stops the inputs from taking focus when they mount, for a preview that must not move the page's focus. */
  isAutoFocusDisabled?: boolean;
}
