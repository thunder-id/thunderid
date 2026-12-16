// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, FullScreenCreationWizardLayout, QueryErrorNotice} from '@thunderid/components';
import {
  OrganizationUnitPickerScreen,
  useGetOrganizationUnit,
  useHasMultipleOUs,
} from '@thunderid/configure-organization-units';
import {useProjectScope} from '@thunderid/configure-projects';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  CircularProgress,
  FormControl,
  FormHelperText,
  FormLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {Home} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type ChangeEvent, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Navigate, useNavigate} from 'react-router';
import useCreateVerifiableCredential from '../api/useCreateVerifiableCredential';
import ConfigureName from '../components/create-verifiable-credential/ConfigureName';
import ClaimsEditor from '../components/CredentialClaimsEditor';
import useVerifiableCredentialRoutes from '../hooks/useVerifiableCredentialRoutes';
import {
  claimRowsToRequest,
  credentialToClaimRows,
  findClaimDisplayErrors,
  findClaimNameErrors,
  hasClaimDisplayErrors,
  type ClaimRow,
} from '../models/credential-claims';
import {CONFORMANCE_OPTION_LABELS, CONFORMANCE_PROFILES, type ConformanceProfile} from '../models/vc';

type Step = 'ORGANIZATION_UNIT' | 'NAME' | 'DETAILS' | 'CLAIMS';

/**
 * Props for the {@link VerifiableCredentialCreatePage} component.
 */
export interface VerifiableCredentialCreatePageProps {
  /**
   * Whether a credential configuration is created in a project only. When set, the page returns to the list
   * outside a selected project, since a configuration created there would be refused.
   */
  createInProjectsOnly?: boolean;
}

export default function VerifiableCredentialCreatePage({
  createInProjectsOnly = false,
}: VerifiableCredentialCreatePageProps): JSX.Element {
  const navigate = useNavigate();
  const {t} = useTranslation('verifiable-credentials');
  const logger = useLogger('VerifiableCredentialCreatePage');
  const routes = useVerifiableCredentialRoutes();
  const createVC = useCreateVerifiableCredential();

  // Inside a project the configuration can go to any organization unit, picked on the organization unit step.
  // The step is offered only when there is more than one; otherwise the API places the configuration in the
  // system organization unit.
  const {projectId} = useProjectScope();
  const isInProject = Boolean(projectId);
  const {
    hasMultipleOUs,
    isLoading: isOuLoading,
    isError: isOuError,
    error: ouError,
    refetch: refetchOus,
    ouList,
  } = useHasMultipleOUs(projectId);

  const [step, setStep] = useState<Step>('ORGANIZATION_UNIT');
  const [name, setName] = useState<string>('');
  const [handle, setHandle] = useState<string>('');
  const [handleEdited, setHandleEdited] = useState<boolean>(false);
  const [ouId, setOuId] = useState<string>('');
  const [vct, setVct] = useState<string>('');
  const [format, setFormat] = useState<string>('dc+sd-jwt');
  const [conformanceProfile, setConformanceProfile] = useState<ConformanceProfile>('');
  const [claims, setClaims] = useState<ClaimRow[]>(credentialToClaimRows(undefined));

  const effectiveOuId: string =
    ouId !== '' ? ouId : !isInProject && !hasMultipleOUs && !isOuError && ouList.length === 1 ? ouList[0].id : '';

  // A create error is stale once the wizard's data changes.
  const clearCreateError = (): void => {
    if (createVC.isError) createVC.reset();
  };

  const handleNameChange = (v: string): void => {
    clearCreateError();
    setName(v);
  };
  const handleHandleChange = (v: string): void => {
    clearCreateError();
    setHandle(v);
  };
  const handleOuIdChange = (v: string): void => {
    clearCreateError();
    setOuId(v);
  };
  const handleVctChange = (v: string): void => {
    clearCreateError();
    setVct(v);
  };
  const handleFormatChange = (v: string): void => {
    clearCreateError();
    setFormat(v);
  };
  const handleConformanceProfileChange = (v: ConformanceProfile): void => {
    clearCreateError();
    setConformanceProfile(v);
  };
  const handleClaimsChange = (v: ClaimRow[]): void => {
    clearCreateError();
    setClaims(v);
  };

  // The organization unit whose name is shown in the Details step's summary chip.
  const {data: resolvedOrganizationUnit, isLoading: isResolvedOuLoading} = useGetOrganizationUnit(
    effectiveOuId,
    Boolean(effectiveOuId),
  );

  // The organization unit is the wizard's first step whenever there's a choice to make. Single-OU
  // deployments never need it, so once that's known, skip straight past it. A failed lookup says
  // nothing about how many there are, so the step stays and shows the failure instead.
  const effectiveStep: Step =
    step === 'ORGANIZATION_UNIT' && !isOuLoading && !isOuError && !hasMultipleOUs ? 'NAME' : step;

  const stepOrder = useMemo((): Step[] => {
    const base: Step[] = [];
    if (hasMultipleOUs) base.push('ORGANIZATION_UNIT');
    base.push('NAME', 'DETAILS', 'CLAIMS');
    return base;
  }, [hasMultipleOUs]);

  const stepLabels: Record<Step, string> = {
    ORGANIZATION_UNIT: t('create.steps.organizationUnit', 'Organization unit'),
    NAME: t('createWizard.steps.name', 'Details'),
    DETAILS: t('create.steps.details', 'Type'),
    CLAIMS: t('create.steps.claims', 'Claims'),
  };

  const claimNameErrors = findClaimNameErrors(claims);
  // The wizard sets no display locale, so every translation locale is free to use.
  const claimDisplayErrors = findClaimDisplayErrors(claims, '');

  const stepReady: Record<Step, boolean> = {
    ORGANIZATION_UNIT: effectiveOuId !== '',
    NAME: name.trim() !== '' && handle.trim() !== '',
    DETAILS: vct.trim() !== '' && (isInProject || effectiveOuId !== ''),
    CLAIMS:
      claims.some((c) => c.name.trim() !== '') &&
      Object.keys(claimNameErrors).length === 0 &&
      !hasClaimDisplayErrors(claimDisplayErrors),
  };

  const stepIndex = stepOrder.indexOf(effectiveStep);
  const isLastStep = effectiveStep === 'CLAIMS';
  const progress = ((stepIndex + 1) / stepOrder.length) * 100;

  const close = (): void => {
    void navigate(routes.verifiableCredentials.list());
  };

  const buildRequest = () => ({
    handle: handle.trim(),
    ...(isInProject ? {projectId, ...(effectiveOuId ? {ouId: effectiveOuId} : {})} : {ouId: effectiveOuId}),
    name: name.trim() || undefined,
    vct: vct.trim(),
    format: format.trim() || undefined,
    ...(conformanceProfile ? {conformanceProfile} : {}),
    claims: claimRowsToRequest(claims),
  });

  const handleCreate = (): void => {
    createVC.mutate(buildRequest(), {
      onSuccess: () => {
        (async () => {
          await navigate(routes.verifiableCredentials.list());
        })().catch((error: unknown) => {
          logger.error('Failed to navigate after create', {error});
        });
      },
    });
  };

  const handleNext = (): void => {
    if (isLastStep) {
      handleCreate();
      return;
    }
    setStep(stepOrder[stepIndex + 1]);
  };

  const handleBack = (): void => {
    if (stepIndex > 0) {
      setStep(stepOrder[stepIndex - 1]);
    }
  };

  const textField = (
    id: string,
    label: string,
    value: string,
    setValue: (v: string) => void,
    placeholder?: string,
    required?: boolean,
    helperText?: string,
  ): JSX.Element => (
    <TextField
      labelPlacement="top"
      label={label}
      required={required}
      fullWidth
      id={id}
      value={value}
      placeholder={placeholder}
      helperText={helperText}
      onChange={(e: ChangeEvent<HTMLInputElement>): void => setValue(e.target.value)}
    />
  );

  const renderStep = (): JSX.Element => {
    if (effectiveStep === 'NAME') {
      return (
        <ConfigureName
          name={name}
          handle={handle}
          handleEdited={handleEdited}
          onNameChange={handleNameChange}
          onHandleChange={handleHandleChange}
          onHandleEditedChange={setHandleEdited}
          hasMultipleOUs={hasMultipleOUs}
          organizationUnitName={resolvedOrganizationUnit?.name}
          organizationUnitLogoUrl={resolvedOrganizationUnit?.logoUrl}
          isOrganizationUnitLoading={isResolvedOuLoading}
          onChangeOu={() => setStep('ORGANIZATION_UNIT')}
        />
      );
    }
    if (effectiveStep === 'DETAILS') {
      return (
        <Stack spacing={3}>
          {textField(
            'vc-vct',
            t('form.vct.label'),
            vct,
            handleVctChange,
            'urn:eudi:pid:de:1',
            true,
            t('form.vct.hint'),
          )}
          <FormControl fullWidth>
            <FormLabel htmlFor="vc-format">{t('form.format.label')}</FormLabel>
            <Select id="vc-format" value={format} onChange={(e): void => handleFormatChange(e.target.value)}>
              <MenuItem value="dc+sd-jwt">{t('form.format.sdJwt')}</MenuItem>
              <MenuItem value="mso_mdoc">{t('form.format.mdoc', 'ISO mdoc (mso_mdoc)')}</MenuItem>
            </Select>
            <FormHelperText>{t('form.format.hint')}</FormHelperText>
          </FormControl>
          <FormControl fullWidth>
            <FormLabel htmlFor="vc-conformance">{t('form.conformance.label', 'Conformance profile')}</FormLabel>
            <Select
              id="vc-conformance"
              inputProps={{'aria-label': t('form.conformance.label', 'Conformance profile')}}
              value={conformanceProfile}
              displayEmpty
              onChange={(e): void => handleConformanceProfileChange(e.target.value as ConformanceProfile)}
            >
              {CONFORMANCE_PROFILES.map(
                (profile: ConformanceProfile): JSX.Element => (
                  <MenuItem key={profile || 'default'} value={profile}>
                    {t(
                      `form.conformance.options.${profile || 'default'}`,
                      CONFORMANCE_OPTION_LABELS[profile || 'default'],
                    )}
                  </MenuItem>
                ),
              )}
            </Select>
            <FormHelperText>
              {t(
                'form.conformance.createHint',
                'The norm this credential follows when it is issued. It can be changed later in the credential settings.',
              )}
            </FormHelperText>
          </FormControl>
        </Stack>
      );
    }
    return (
      <Stack spacing={2}>
        <Typography variant="body2" sx={{color: 'text.secondary'}}>
          {t('create.claims.help')}
        </Typography>
        <ClaimsEditor
          claims={claims}
          onChange={handleClaimsChange}
          nameErrors={claimNameErrors}
          displayErrors={claimDisplayErrors}
        />
      </Stack>
    );
  };

  const pageTitle = t('create.title', 'New issuance profile');

  if (createInProjectsOnly && !isInProject) {
    return <Navigate to={routes.verifiableCredentials.list()} replace />;
  }

  if (effectiveStep === 'ORGANIZATION_UNIT') {
    if (ouError) {
      return (
        <Box sx={{minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', px: 2}}>
          <DocumentTitle title={pageTitle} />
          <QueryErrorNotice
            error={ouError}
            t={t}
            title={t('create.organizationUnitsLoadError', 'The organization units could not be loaded.')}
            onRetry={refetchOus}
            action={<Button onClick={close}>{t('common:actions.cancel', 'Cancel')}</Button>}
          />
        </Box>
      );
    }

    if (isOuLoading || !hasMultipleOUs) {
      return (
        <Box sx={{minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
          <DocumentTitle title={pageTitle} />
          <CircularProgress />
        </Box>
      );
    }

    return (
      <>
        <DocumentTitle title={pageTitle} />
        <OrganizationUnitPickerScreen
          icon={<Home size={26} />}
          title={t('create.organizationUnit.title', 'Where should this issuance profile belong?')}
          subtitle={t(
            'create.organizationUnit.subtitle',
            "Choose the organization unit that will own this issuance profile. You can't change this once created.",
          )}
          value={effectiveOuId}
          projectId={projectId}
          onChange={handleOuIdChange}
          onBack={close}
          onContinue={handleNext}
          backLabel={t('common:actions.back', 'Back')}
          continueLabel={t('common:actions.continue', 'Continue')}
        />
      </>
    );
  }

  return (
    <FullScreenCreationWizardLayout
      onClose={close}
      progress={progress}
      breadcrumbItems={stepOrder.slice(0, stepIndex + 1).map((s, index, array) => ({
        key: s,
        label: stepLabels[s],
        onClick: index < array.length - 1 ? () => setStep(s) : undefined,
      }))}
      footer={
        <Stack direction="row" spacing={2} sx={{justifyContent: stepIndex > 0 ? 'space-between' : 'flex-end'}}>
          {stepIndex > 0 && (
            <Button variant="outlined" onClick={handleBack} sx={{minWidth: 100}} disabled={createVC.isPending}>
              {t('common:actions.back')}
            </Button>
          )}
          <Button
            variant="contained"
            sx={{minWidth: 140}}
            disabled={!stepReady[effectiveStep] || createVC.isPending}
            onClick={handleNext}
          >
            {(() => {
              if (!isLastStep) return t('common:actions.continue');
              if (createVC.isPending) return t('common:status.saving');
              return t('common:actions.create');
            })()}
          </Button>
        </Stack>
      }
    >
      <DocumentTitle title={pageTitle} />
      {effectiveStep !== 'NAME' && (
        <>
          <Typography variant="h4" sx={{mb: 1}}>
            {t('create.title')}
          </Typography>
          <Typography variant="body2" sx={{color: 'text.secondary', mb: 4}}>
            {t('create.subtitle')}
          </Typography>
        </>
      )}

      {createVC.error && (
        <Alert severity="error" sx={{mb: 3}}>
          {getErrorMessage(createVC.error, t, 'create.error', 'Failed to create issuance profile')}
        </Alert>
      )}

      {renderStep()}
    </FullScreenCreationWizardLayout>
  );
}
