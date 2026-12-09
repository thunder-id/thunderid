// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * TOTP Helpers
 *
 * Stands in for the End-User's authenticator app: reads the setup key from the QR code's otpauth URI and
 * computes the codes the app would show (RFC 6238, the HMAC-SHA1, six-digit, 30-second codes the server
 * issues).
 */

import { createHmac } from "crypto";

/** The length of one time step, in milliseconds. */
export const TOTP_STEP_MS = 30_000;

const BASE32_ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

function decodeBase32(input: string): Buffer {
  let bits = 0;
  let value = 0;
  const bytes: number[] = [];
  for (const char of input.toUpperCase().replace(/=+$/, "")) {
    const index = BASE32_ALPHABET.indexOf(char);
    if (index < 0) {
      throw new Error(`The setup key is not base32: ${input}`);
    }
    value = (value << 5) | index;
    bits += 5;
    if (bits >= 8) {
      bytes.push((value >>> (bits - 8)) & 0xff);
      bits -= 8;
    }
  }
  return Buffer.from(bytes);
}

/** The code an authenticator app shows for the setup key at the given time. */
export function totpCode(setupKey: string, at: number = Date.now()): string {
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(at / TOTP_STEP_MS)));
  const sum = createHmac("sha1", decodeBase32(setupKey)).update(counter).digest();
  const offset = sum[sum.length - 1] & 0x0f;
  const value = sum.readUInt32BE(offset) & 0x7fffffff;
  return String(value % 1_000_000).padStart(6, "0");
}

/** A well-formed code that matches none of the steps around the given time. */
export function wrongTotpCode(setupKey: string, at: number = Date.now()): string {
  const valid = new Set([-2, -1, 0, 1].map(step => totpCode(setupKey, at + step * TOTP_STEP_MS)));
  for (let candidate = 0; ; candidate++) {
    const code = String(candidate).padStart(6, "0");
    if (!valid.has(code)) {
      return code;
    }
  }
}

/** The time left in the current time step, in milliseconds. */
export function msUntilNextTotpStep(now: number = Date.now()): number {
  return TOTP_STEP_MS - (now % TOTP_STEP_MS);
}

/**
 * A code for the setup key that differs from the one already used. The server accepts a code once, so this
 * waits for the next time step when the current one is the step of the used code.
 */
export async function unusedTotpCode(setupKey: string, usedCode: string): Promise<string> {
  let code = totpCode(setupKey);
  while (code === usedCode) {
    await new Promise(resolve => setTimeout(resolve, msUntilNextTotpStep() + 500));
    code = totpCode(setupKey);
  }
  return code;
}

/** The setup key and issuer an otpauth:// URI carries. */
export function parseOtpauthUri(uri: string): { setupKey: string; issuer: string } {
  const url = new URL(uri);
  if (url.protocol !== "otpauth:") {
    throw new Error(`Not an otpauth URI: ${uri}`);
  }
  return { setupKey: url.searchParams.get("secret") ?? "", issuer: url.searchParams.get("issuer") ?? "" };
}
