// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import {isDefaultProject} from '../project';

describe('isDefaultProject', () => {
  it('names the project with the default handle as the default project', () => {
    expect(isDefaultProject({handle: 'default'})).toBe(true);
    expect(isDefaultProject({handle: 'shop'})).toBe(false);
  });
});
