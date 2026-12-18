// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type { IncomingMessage, ServerResponse } from "http";
import { MockHttpServer } from "./mock-server/base";

/**
 * Mock OAuth Client
 *
 * Stands in for an OAuth client's web server: every path answers with a short page, so the browser comes to rest on
 * the client's callback, whether the Gate or the authorization endpoint sends it there, and a test reads the code or
 * the error from the URL. Port 0 takes a free port, so specs running at once never share one.
 */
export class MockOAuthClient extends MockHttpServer {
  protected readonly logPrefix = "[Mock OAuth Client]";

  protected handleRequest(_req: IncomingMessage, res: ServerResponse): void {
    res.writeHead(200, { "Content-Type": "text/html" });
    res.end("<!DOCTYPE html><title>Client</title><p>Client</p>");
  }
}
