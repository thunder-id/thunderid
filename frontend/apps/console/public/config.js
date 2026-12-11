// Copyright 2025 The ThunderID Authors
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
    ecosystemReleasesUrl: 'https://thunderid.dev/data/ecosystem-releases.json',
    links: {
      users: '',
      applications: '',
      agents: '',
      design: '',
      flows: '',
      roles: '',
      groups: '',
      'verifiableCredentials.credentials': '',
      'verifiableCredentials.presentations': '',
      settings: '',
      importExport: '',
      'deployment.csp': 'deployment/configuration/#content-security-policy',
      'applications.templates.react.docs': 'getting-started/connect-your-application/react/',
      'applications.templates.react.playground': '',
      'applications.templates.react.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/react/redirect-based.txt',
      'applications.templates.nextjs.docs': 'getting-started/connect-your-application/nextjs/',
      'applications.templates.nextjs.playground': '',
      'applications.templates.nextjs.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/nextjs/redirect-based.txt',
      'applications.templates.nextjs.llmPrompt.embedded':
        'getting-started/connect-your-application/prompts/nextjs/embedded.txt',
      'applications.templates.nuxt.docs': 'getting-started/connect-your-application/nuxt/',
      'applications.templates.nuxt.playground': '',
      'applications.templates.nuxt.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/nuxt/redirect-based.txt',
      'applications.templates.nuxt.llmPrompt.embedded':
        'getting-started/connect-your-application/prompts/nuxt/embedded.txt',
      'applications.templates.vue.docs': 'getting-started/connect-your-application/vue/',
      'applications.templates.vue.playground': '',
      'applications.templates.vue.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/vue/redirect-based.txt',
      'applications.templates.express.docs': 'getting-started/connect-your-application/express/',
      'applications.templates.express.playground': '',
      'applications.templates.express.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/express/redirect-based.txt',
      'applications.templates.express.llmPrompt.embedded':
        'getting-started/connect-your-application/prompts/express/embedded.txt',
      'applications.templates.node.docs': 'getting-started/connect-your-application/node/',
      'applications.templates.node.playground': '',
      'applications.templates.node.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/node/redirect-based.txt',
      'applications.templates.node.llmPrompt.embedded':
        'getting-started/connect-your-application/prompts/node/embedded.txt',
      'applications.templates.browser.docs': 'getting-started/connect-your-application/browser/',
      'applications.templates.browser.playground': '',
      'applications.templates.browser.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/browser/redirect-based.txt',
      'applications.templates.android.docs': 'getting-started/connect-your-application/android/',
      'applications.templates.android.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/android/redirect-based.txt',
      'applications.templates.ios.docs': 'getting-started/connect-your-application/ios/',
      'applications.templates.ios.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/ios/redirect-based.txt',
      'applications.templates.flutter.docs': 'getting-started/connect-your-application/flutter/',
      'applications.templates.flutter.llmPrompt.redirectBased':
        'getting-started/connect-your-application/prompts/flutter/redirect-based.txt',
      'applications.templates.mcpClient.docs': 'getting-started/connect-your-mcp/python/',
      'agents.quickstarts.langchain.docs': 'getting-started/connect-your-agent/langchain/',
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

  // Optional: set to false when direct_api.enabled is false in deployment.yaml, so the console
  // hides the Direct API endpoints. Defaults to true when omitted.
  // direct_api: {
  //   enabled: false,
  // },

  // Optional: location of the login gate, used to build the OAuth redirect URI shown when
  // configuring social/OIDC connections. Omit to default to `${runtime URL}/gate/callback`: the
  // default gateway's URL when the console manages a separate runtime, otherwise the server URL.
  // gate_client: {
  //   public_url: 'https://gate.example.com',   // or hostname/port/scheme
  // },

  // Optional: where gateways are managed outside the console, such as a hosting platform's own pages.
  // A project's pipeline links to edit_pipeline_url as "Edit pipeline", with {project} standing for the
  // project's handle; the organization's overview links to manage_environments_url.
  // deploy: {
  //   edit_pipeline_url: 'https://platform.example.com/projects/{project}/pipeline',
  //   manage_environments_url: 'https://platform.example.com/environments',
  // },

  // Optional, Control Plane console only: the roles a user added outside any project is given. A packaged
  // Control Plane sets it to the bootstrap's Administrator role.
  // administrators: {
  //   role_ids: ['01900000-0000-7000-8000-000000000050'],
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
