// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {SidebarsConfig} from '@docusaurus/plugin-content-docs';

const sidebar: SidebarsConfig = {
  pythonSdkSidebar: [
    {
      type: 'doc',
      id: 'sdks-and-tools/python/overview',
    },
    {
      type: 'category',
      label: 'APIs',
      collapsed: false,
      className: 'sidebar-section-icon-apis',
      items: [
        {
          type: 'doc',
          id: 'sdks-and-tools/python/apis/async-thunderid-client',
          label: 'AsyncThunderIDClient',
        },
        {
          type: 'doc',
          id: 'sdks-and-tools/python/apis/configuration',
          label: 'Configuration',
        },
        {
          type: 'doc',
          id: 'sdks-and-tools/python/apis/models',
          label: 'Models',
        },
        {
          type: 'doc',
          id: 'sdks-and-tools/python/apis/storage',
          label: 'Storage',
        },
        {
          type: 'doc',
          id: 'sdks-and-tools/python/apis/errors',
          label: 'Errors',
        },
      ],
    },
    {
      type: 'doc',
      id: 'sdks-and-tools/python/security',
      label: 'Security and Deployment',
    },
  ],
};

export default sidebar.pythonSdkSidebar;
