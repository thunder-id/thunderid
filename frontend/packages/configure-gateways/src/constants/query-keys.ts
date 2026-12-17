// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

const DeployQueryKeys = {
  GATEWAYS: 'deploy-gateways',
  VERSIONS: 'deploy-versions',
  VERSION: 'deploy-version',
  APPLIED_VERSION: 'deploy-applied-version',
  APPLIED_CONFIGURATION: 'deploy-applied-configuration',
  MASTER: 'deploy-master',
  MASTER_HISTORY: 'deploy-master-history',
  RESOURCE_HISTORY: 'deploy-resource-history',
  VALUES: 'deploy-values',
  APPLY_CHECK: 'deploy-apply-check',
  RUNNING_REFERENCES: 'deploy-running-references',
  PIPELINE: 'deploy-pipeline',
  AUTO_APPLY: 'deploy-auto-apply',
  MAX_RUNTIMES: 'deploy-max-runtimes',
  PROJECTS: 'deploy-projects',
  PROJECT_STATUS: 'deploy-project-status',
} as const;

export default DeployQueryKeys;
