// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The fixed ports the Wayfinder sample binds, from sampleServicePorts in
 * internal/commands/sample/sample.go. None are configurable, and the bundle's OAuth redirect
 * URIs hardcode the frontend origin, so the sample cannot be moved off them.
 */

import { DEFAULT_PORT, freePort } from "./ports";

export const SAMPLE_PORTS = {
  /** Vite frontend. */
  FRONTEND: 5173,
  /** Backend API. */
  BACKEND: 8787,
  /** SMTP inbox UI. */
  INBOX: 8788,
  /** SMTP server. */
  SMTP: 2525,
  /** Lounge kiosk. */
  LOUNGE: 8795,
  /** AI concierge agent, only started by the agent try-out. */
  AI_AGENT: 8790,
} as const;

/**
 * Releases everything a sample run leaves behind.
 *
 * `try` installs no signal handler and never calls StopServices, so the CLI exits with npm and
 * all five services still running, plus the ThunderID server it restarted. Cleaning up is
 * entirely the caller's job.
 */
export async function stopSample(): Promise<void> {
  await stopSampleServices();
  await freePort(DEFAULT_PORT);
}

/**
 * Releases the sample's own ports and leaves the ThunderID server alone, for a spec whose REPL
 * session owns that server and frees it on teardown.
 */
export async function stopSampleServices(): Promise<void> {
  for (const port of Object.values(SAMPLE_PORTS)) {
    await freePort(port);
  }
}
