// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useConfig} from '@thunderid/contexts';
import {useDesign, FlowComponentRenderer, AuthCardLayout} from '@thunderid/design';
import {useLogger} from '@thunderid/logger/react';
import {
  BaseAcceptInvite,
  useThunderID,
  type AcceptInviteFlowResponse,
  type EmbeddedFlowComponent,
} from '@thunderid/react';
import {Box, Alert, AlertTitle, Button, Typography, CircularProgress} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useEffect, useRef, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate, useSearchParams} from 'react-router';
import RouteConfig from '../../configs/RouteConfig';

export interface FlowChangeResponse {
  flowStatus?: string;
  assertion?: string;
  errorAssertion?: string;
  data?: {additionalData?: Record<string, string>};
  error?: {
    code?: string;
    message?: {key?: string; defaultValue?: string};
    description?: {key?: string; defaultValue?: string};
  };
}

export default function AcceptInviteBox(): JSX.Element {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const {resolveFlowTemplateLiterals} = useThunderID();
  const {t} = useTranslation();
  const {getServerUrl} = useConfig();
  const logger = useLogger('AcceptInviteBox');

  const {isDesignEnabled} = useDesign();
  const [flowError, setFlowError] = useState<string | null>(null);

  const baseUrl = getServerUrl() ?? (import.meta.env.VITE_THUNDER_BASE_URL as string);

  // A link names an invitation, or, when its flow records none, a paused execution the SDK reads from the URL.
  // Back from a sign-in provider, the SDK resumes the execution it stored before leaving.
  const invitationId = searchParams.get('invitationId');
  const inviteToken = searchParams.get('inviteToken') ?? undefined;
  const opensInvitation = Boolean(invitationId) && !searchParams.has('code');
  const [opened, setOpened] = useState<{executionId?: string; refused?: boolean; failed?: boolean}>({});
  const openRequested = useRef(false);
  // The challenge token the resume returned, for the run's first request only.
  const firstChallengeToken = useRef<string | undefined>(undefined);

  // Opening an invitation starts the invitee's run; the SDK then continues it with the link's token.
  useEffect(() => {
    if (!opensInvitation || !invitationId || openRequested.current) {
      return;
    }
    openRequested.current = true;
    (async () => {
      try {
        const resp = await fetch(`${baseUrl}/flow/handoffs/${encodeURIComponent(invitationId)}/resume`, {
          method: 'POST',
          headers: {Accept: 'application/json', 'Content-Type': 'application/json'},
          body: JSON.stringify({token: inviteToken}),
        });
        if (!resp.ok) {
          logger.error('Invitation could not be opened', {status: resp.status});
          setOpened(resp.status < 500 ? {refused: true} : {failed: true});
          return;
        }
        const started = (await resp.json()) as {executionId: string; challengeToken?: string};
        firstChallengeToken.current = started.challengeToken;
        setOpened({executionId: started.executionId});
      } catch (err) {
        logger.error('Invitation could not be opened', err instanceof Error ? err : undefined);
        setOpened({failed: true});
      }
    })().catch(() => null);
  }, [baseUrl, invitationId, inviteToken, logger, opensInvitation]);

  // Sends a step of the run. The SDK sends no challenge token on its first request, so the resume's goes with it.
  const submitStep = async (payload: Record<string, unknown>): Promise<AcceptInviteFlowResponse> => {
    const challengeToken = (payload.challengeToken as string | undefined) ?? firstChallengeToken.current;
    firstChallengeToken.current = undefined;
    const resp = await fetch(`${baseUrl}/flow/execute`, {
      method: 'POST',
      headers: {Accept: 'application/json', 'Content-Type': 'application/json'},
      body: JSON.stringify({...payload, ...(challengeToken ? {challengeToken} : {}), verbose: true}),
    });
    if (!resp.ok) {
      throw Object.assign(new Error(await resp.text()), {statusCode: resp.status});
    }
    return (await resp.json()) as AcceptInviteFlowResponse;
  };

  const handleGoToSignIn = () => {
    const result = navigate(RouteConfig.signIn());
    if (result instanceof Promise) {
      result.catch(() => null);
    }
  };

  /**
   * Posts a flow outcome to the callback endpoint: a completed flow's assertion (success) or a signed
   * error assertion (terminal failure). Both go in the same field; the backend tells them apart from
   * the assertion's own claims. Requires authId (from URL params). callbackType is optional; the
   * backend defaults to authorization_code when absent.
   *
   * Response handling is generic:
   *   - redirect_uri present: redirect the browser (e.g. auth code flow, or an error redirect)
   *   - redirect_uri absent: no redirect; the flow's completion components display the outcome
   */
  const handleFlowCallback = async (authId: string, assertion: string, callbackType?: string): Promise<void> => {
    try {
      const body: Record<string, string> = {assertion, authId};
      if (callbackType) {
        body.type = callbackType;
      }

      const resp = await fetch(`${baseUrl}/oauth2/auth/callback`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        credentials: 'include',
        body: JSON.stringify(body),
      });

      if (!resp.ok) {
        logger.error('Flow callback returned non-OK status', {status: resp.status});
        setFlowError(t('invite:errors.callback.failed', 'Failed to complete callback. Please try again.'));
        return;
      }

      const result = (await resp.json()) as {redirect_uri?: string};

      if (result.redirect_uri) {
        window.location.href = result.redirect_uri;
      }
      // No redirect_uri: the flow's own completion components already display the outcome.
    } catch (err) {
      logger.error('Flow callback error:', err instanceof Error ? err : undefined);
      setFlowError(t('invite:errors.callback.failed', 'Failed to complete callback. Please try again.'));
    }
  };

  const renderInvalidLink = (): JSX.Element => (
    <Box sx={{display: 'flex', flexDirection: 'column', gap: 2}}>
      <Typography variant="h5" component="h1">
        {t('invite:errors.invalid.title', 'This invitation link can’t be used')}
      </Typography>
      <Typography color="text.secondary">
        {t(
          'invite:errors.invalid.description',
          'It may have expired, been withdrawn or already been used. Ask the person who invited you to send it again.',
        )}
      </Typography>
      <Typography color="text.secondary">
        {t('invite:errors.invalid.signIn', 'Already joined? Sign in with your account.')}
      </Typography>
      <Button variant="outlined" onClick={handleGoToSignIn}>
        {t('invite:goToSignIn', 'Go to Sign In')}
      </Button>
    </Box>
  );

  const renderOpening = (): JSX.Element => (
    <Box sx={{display: 'flex', flexDirection: 'column', alignItems: 'center', p: 3, gap: 2}}>
      <CircularProgress />
      <Typography>{t('invite:validating', 'Opening your invitation...')}</Typography>
    </Box>
  );

  const renderOpenFailed = (): JSX.Element => (
    <Alert severity="error">
      <AlertTitle>{t('invite:errors.failed.title', 'Error')}</AlertTitle>
      {t('invite:errors.failed.description', 'An error occurred. Please try again.')}
    </Alert>
  );

  let content: JSX.Element | null = null;
  if (opensInvitation && !opened.executionId) {
    if (opened.refused) {
      content = renderInvalidLink();
    } else if (opened.failed) {
      content = renderOpenFailed();
    } else {
      content = renderOpening();
    }
  }

  return (
    <AuthCardLayout
      logo={{
        src: {
          light: `${import.meta.env.BASE_URL}/assets/images/logo.svg`,
          dark: `${import.meta.env.BASE_URL}/assets/images/logo-inverted.svg`,
        },
        alt: {light: '', dark: ''},
      }}
      showLogo={!isDesignEnabled}
      logoDisplay={!isDesignEnabled ? {xs: 'flex', md: 'none'} : {display: 'none'}}
    >
      {content ?? (
        <BaseAcceptInvite
          executionId={opened.executionId ?? searchParams.get('executionId') ?? undefined}
          inviteToken={inviteToken}
          onSubmit={submitStep}
          onGoToSignIn={handleGoToSignIn}
          onError={(error: Error) => {
            logger.error('Invite acceptance error:', error);
            // A revoke or a newer invitation ends the invitee's run, so a later step is refused.
            const status = (error as {statusCode?: number}).statusCode;
            if (opened.executionId && status !== undefined && status >= 400 && status < 500) {
              setFlowError(
                t(
                  'invite:errors.changed',
                  'This invitation can no longer be used. It may have expired or been withdrawn after you opened it. Ask the person who invited you to send it again.',
                ),
              );
            }
          }}
          onFlowChange={(response: FlowChangeResponse) => {
            const messageKey: string | undefined = response?.error?.message?.key;
            const translated: string | undefined = messageKey ? t(messageKey) : undefined;

            if (translated && translated !== messageKey) {
              setFlowError(translated);
            } else {
              const fallback: string | undefined =
                response?.error?.message?.defaultValue ?? response?.error?.description?.defaultValue;
              setFlowError(fallback ?? null);
            }

            // Relay the terminal flow outcome to the waiting OAuth request: the assertion on success, or
            // the signed error assertion on failure (auth code: error redirect; CIBA: request denied).
            // flowStatus selects which field to read, since both are relayed in the same request field.
            let assertion: string | undefined;

            if (response.flowStatus === 'COMPLETE') {
              assertion = response.assertion;
            } else if (response.flowStatus === 'ERROR') {
              assertion = response.errorAssertion;
            }

            if (assertion) {
              const authId = searchParams.get('auth_req_id') ?? searchParams.get('authId');

              if (authId) {
                void handleFlowCallback(authId, assertion, response.data?.additionalData?.callbackType);
              }
            }
          }}
        >
          {({
            additionalData,
            fieldErrors,
            error,
            touched,
            isLoading,
            components,
            values,
            handleInputChange,
            handleSubmit,
            isValidatingToken,
            isTokenInvalid,
          }) => {
            if (isValidatingToken) {
              return renderOpening();
            }

            if (isTokenInvalid) {
              return renderInvalidLink();
            }

            if (isLoading && !components?.length) {
              return (
                <Box sx={{display: 'flex', justifyContent: 'center', p: 3}}>
                  <CircularProgress />
                </Box>
              );
            }

            return (
              <>
                {(flowError ?? error) && (
                  <Alert severity="error" sx={{mb: 2}}>
                    <AlertTitle>{t('invite:errors.failed.title', 'Error')}</AlertTitle>
                    {flowError ?? error?.message ?? t('invite:errors.failed.description', 'An error occurred.')}
                  </Alert>
                )}
                {components?.length > 0 && (
                  <Box sx={{display: 'flex', flexDirection: 'column', gap: 2}}>
                    {(components as EmbeddedFlowComponent[]).map((component, index) => (
                      <FlowComponentRenderer
                        key={component.id ?? index}
                        component={component}
                        index={index}
                        values={values ?? {}}
                        touched={touched}
                        fieldErrors={fieldErrors}
                        isLoading={isLoading}
                        additionalData={additionalData}
                        resolve={resolveFlowTemplateLiterals}
                        onInputChange={handleInputChange}
                        onSubmit={(action, inputs) => {
                          void handleSubmit(action, inputs);
                        }}
                      />
                    ))}
                  </Box>
                )}
              </>
            );
          }}
        </BaseAcceptInvite>
      )}
    </AuthCardLayout>
  );
}
