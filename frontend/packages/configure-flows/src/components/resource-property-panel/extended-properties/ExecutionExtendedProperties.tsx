// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Stack} from '@wso2/oxygen-ui';
import {useCallback, useMemo, type ReactNode} from 'react';
import AccessChangeValidatorProperties from './execution-properties/AccessChangeValidatorProperties';
import AgentTypeResolverProperties from './execution-properties/AgentTypeResolverProperties';
import AttributeVerificationProperties from './execution-properties/AttributeVerificationProperties';
import ConsentProperties from './execution-properties/ConsentProperties';
import {EXECUTOR_TO_IDP_TYPE_MAP, EXECUTORS_WITH_FIXED_INPUTS} from './execution-properties/constants';
import CredentialSetterProperties from './execution-properties/CredentialSetterProperties';
import CriteriaRevocationProperties from './execution-properties/CriteriaRevocationProperties';
import EmailProperties from './execution-properties/EmailProperties';
import ExecutorInputsEditor from './execution-properties/ExecutorInputsEditor';
import ExtensionProperties from './execution-properties/ExtensionProperties';
import FederationProperties from './execution-properties/FederationProperties';
import HttpRequestProperties from './execution-properties/HttpRequestProperties';
import IdentifyingProperties from './execution-properties/IdentifyingProperties';
import IdentityGovernanceProperties from './execution-properties/IdentityGovernanceProperties';
import InviteProperties from './execution-properties/InviteProperties';
import MagicLinkProperties from './execution-properties/MagicLinkProperties';
import NoConfigProperties from './execution-properties/NoConfigProperties';
import OpenID4VPProperties from './execution-properties/OpenID4VPProperties';
import OtpProperties from './execution-properties/OtpProperties';
import OUExecutorProperties from './execution-properties/OUExecutorProperties';
import OUResolverProperties from './execution-properties/OUResolverProperties';
import PasskeyProperties from './execution-properties/PasskeyProperties';
import PermissionValidatorProperties from './execution-properties/PermissionValidatorProperties';
import ProvisioningProperties from './execution-properties/ProvisioningProperties';
import RoleExecutorProperties from './execution-properties/RoleExecutorProperties';
import SessionSignOutProperties from './execution-properties/SessionSignOutProperties';
import SharingExecutorProperties from './execution-properties/SharingExecutorProperties';
import SmsProperties from './execution-properties/SmsProperties';
import SsoCheckProperties from './execution-properties/SsoCheckProperties';
import UserTypeResolverProperties from './execution-properties/UserTypeResolverProperties';
import useResourceFieldError from '../../../hooks/useResourceFieldError';
import type {FlowNodeInput} from '../../../models/responses';
import {ExecutionTypes} from '../../../models/steps';
import type {StepData} from '../../../models/steps';
import {getExecutorInputs} from '../../../utils/executorInputs';
import type {CommonResourcePropertiesPropsInterface} from '../CommonResourceProperties';

/**
 * Props interface of {@link ExecutionExtendedProperties}
 */
export type ExecutionExtendedPropertiesPropsInterface = CommonResourcePropertiesPropsInterface;

/**
 * Extended properties for execution step elements.
 * Routes to the appropriate sub-component based on executor type.
 *
 * @param props - Props injected to the component.
 * @returns The ExecutionExtendedProperties component.
 */
function ExecutionExtendedProperties({resource, onChange}: ExecutionExtendedPropertiesPropsInterface): ReactNode {
  const executorName = useMemo(() => {
    const stepData = resource?.data as StepData | undefined;
    return stepData?.action?.executor?.name;
  }, [resource]);

  const currentInputs = useMemo((): FlowNodeInput[] => (resource ? getExecutorInputs(resource) : []), [resource]);

  const handleInputsChange = useCallback(
    (inputs: FlowNodeInput[]) => {
      onChange('data.action.executor.inputs', inputs.length > 0 ? inputs : undefined, resource);
    },
    [onChange, resource],
  );

  const inputsError: string = useResourceFieldError(resource?.id, 'data.action.executor.inputs');

  if (!executorName) {
    return null;
  }

  // Prepare Verification sets its attribute input through its own properties; Record Verification acts on the
  // pin alone.
  const isPrepareVerification =
    executorName === ExecutionTypes.AttributeVerification &&
    (resource?.data as StepData | undefined)?.action?.executor?.['mode'] === 'prepare';
  const showInputsEditor =
    executorName !== ExecutionTypes.AttributeVerification && !EXECUTORS_WITH_FIXED_INPUTS.has(executorName);

  let executorSpecificProperties: ReactNode = null;

  switch (executorName) {
    case ExecutionTypes.ConsentExecutor:
      executorSpecificProperties = <ConsentProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.IdentifyingExecutor:
      executorSpecificProperties = <IdentifyingProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.PasskeyAuth:
      executorSpecificProperties = <PasskeyProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.OUResolverExecutor:
      executorSpecificProperties = <OUResolverProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.InviteExecutor:
      executorSpecificProperties = <InviteProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.EmailExecutor:
      executorSpecificProperties = <EmailProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.SMSExecutor:
      executorSpecificProperties = <SmsProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.OTPExecutor:
      executorSpecificProperties = <OtpProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.PermissionValidator:
      executorSpecificProperties = <PermissionValidatorProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.CriteriaRevocation:
      executorSpecificProperties = <CriteriaRevocationProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.AccessChangeValidator:
      executorSpecificProperties = <AccessChangeValidatorProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.RoleExecutor:
      executorSpecificProperties = <RoleExecutorProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.SharingExecutor:
      executorSpecificProperties = <SharingExecutorProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.IdentityGovernance:
      executorSpecificProperties = <IdentityGovernanceProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.ProvisioningExecutor:
      executorSpecificProperties = <ProvisioningProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.OUExecutor:
      executorSpecificProperties = <OUExecutorProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.UserTypeResolver:
      executorSpecificProperties = <UserTypeResolverProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.AgentTypeResolver:
      executorSpecificProperties = <AgentTypeResolverProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.HTTPRequestExecutor:
      executorSpecificProperties = <HttpRequestProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.ExtensionExecutor:
      executorSpecificProperties = <ExtensionProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.ExtensionAuthenticationExecutor:
      executorSpecificProperties = (
        <ExtensionProperties variant="authentication" resource={resource} onChange={onChange} />
      );
      break;
    case ExecutionTypes.ExtensionFederationExecutor:
      executorSpecificProperties = <ExtensionProperties variant="federation" resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.MagicLinkExecutor:
      executorSpecificProperties = <MagicLinkProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.OpenID4VPVerify:
      executorSpecificProperties = <OpenID4VPProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.SSOCheck:
      executorSpecificProperties = <SsoCheckProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.SessionSignOut:
      executorSpecificProperties = <SessionSignOutProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.CredentialSetter:
      executorSpecificProperties = <CredentialSetterProperties resource={resource} onChange={onChange} />;
      break;
    case ExecutionTypes.AttributeUniquenessValidator:
    case ExecutionTypes.PreSuspend:
    case ExecutionTypes.Session:
    case ExecutionTypes.OwnerResolver:
    case ExecutionTypes.AccountLinking:
      executorSpecificProperties = <NoConfigProperties />;
      break;
    case ExecutionTypes.AttributeVerification:
      executorSpecificProperties = isPrepareVerification ? (
        <AttributeVerificationProperties resource={resource} onChange={onChange} />
      ) : (
        <NoConfigProperties />
      );
      break;
    default:
      // Federated executors (Google, GitHub, OAuth, OIDC) - check if executor has an IDP type mapping
      if (EXECUTOR_TO_IDP_TYPE_MAP[executorName]) {
        executorSpecificProperties = <FederationProperties resource={resource} onChange={onChange} />;
      }
      break;
  }

  return (
    <Stack sx={{gap: 2}}>
      {executorSpecificProperties}
      {showInputsEditor && (
        <ExecutorInputsEditor inputs={currentInputs} onChange={handleInputsChange} errorMessage={inputsError} />
      )}
    </Stack>
  );
}

export default ExecutionExtendedProperties;
