// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

window.__THUNDERID_RUNTIME_CONFIG__ = {
  brand: {
    product_name: 'ThunderID',
    favicon: {
      light: 'assets/images/favicon.ico',
      dark: 'assets/images/favicon-inverted.ico',
    },
  },
  documentation: {
    baseUrl: 'https://thunderid.dev/docs/v1.0.x',
    releasesUrl: 'https://thunderid.dev/data/releases.json',
    links: {
      users: '',
    },
  },
  client: {
    base: '/console',
    client_id: 'CONSOLE',
    resource_identifier: 'https://localhost:8090/mcp', // Set by setup to <public URL>/mcp
    scopes: ['openid', 'profile', 'email', 'ou', 'system', 'org'],
  },
  // Defaults to the origin this app is served from. Add a `server` block with `public_url`
  // (or `hostname`, `port`, `http_only`) to target a different backend.

  // Optional: location of the login gate, used to build the OAuth redirect URI shown when
  // configuring social/OIDC connections. Omit to default to `${served origin}/gate/callback`.
  // gate_client: {
  //   public_url: 'https://gate.example.com',   // or hostname/port/scheme
  // },

  // Optional: usage telemetry. Off until an endpoint is set. The console adds how the ThunderID API's
  // calls are named, so only where events go is needed. Only codes are sent: route patterns, ids and
  // error codes, never a URL with its query or anything a user typed.
  // sdk: {
  //   telemetry: {
  //     endpoint: '/telemetry/v1/logs',   // a path on this origin or a full https URL
  //     prefix: 'thunderid',
  //   },
  // },
};
