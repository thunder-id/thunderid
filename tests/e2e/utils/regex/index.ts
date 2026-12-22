// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** Escape `text` so a RegExp built from it matches it literally. */
export const escapeRegExp = (text: string): string => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
