// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import hostOf from '../hostOf';

describe('hostOf', () => {
  it('returns the host of an address, with its port', () => {
    expect(hostOf('https://dp.example.com:8443/path')).toBe('dp.example.com:8443');
  });

  it('returns the address itself when it names no host', () => {
    expect(hostOf('not a url')).toBe('not a url');
  });
});
