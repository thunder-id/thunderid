// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {type Mock, vi} from 'vitest';

/**
 * Backs `useThunderID().http.request` in the shared `@thunderid/react` mock registered by the test setup.
 */
export const mockHttpRequest: Mock = vi.fn();
