// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {TemplateWarning} from '@thunderid/configure-design';
import {describe, expect, it} from 'vitest';
import areTemplateWarningsEqual from '../areTemplateWarningsEqual';

const warning: TemplateWarning = {field: 'body', severity: 'error', code: 'unsupported', token: '{{meta(x)}}'};

describe('areTemplateWarningsEqual', () => {
  it('treats lists with the same warnings as equal', () => {
    expect(areTemplateWarningsEqual([warning], [{...warning}])).toBe(true);
    expect(areTemplateWarningsEqual([], [])).toBe(true);
  });

  it('treats a warning with a different severity as a change', () => {
    expect(areTemplateWarningsEqual([warning], [{...warning, severity: 'warning'}])).toBe(false);
  });

  it('treats a warning on another field as a change', () => {
    expect(areTemplateWarningsEqual([warning], [{...warning, field: 'subject'}])).toBe(false);
  });

  it('treats lists of different lengths as different', () => {
    expect(areTemplateWarningsEqual([warning], [])).toBe(false);
  });
});
