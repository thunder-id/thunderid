// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Returns the host an address names, or the address itself when it names none.
 *
 * @param url - The address to read the host from.
 * @returns The host, with its port when it has one, or `url` when it is not a valid absolute URL.
 */
export default function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}
