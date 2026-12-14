// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {clientEndpointUrl, useRuntimeManagement, type Gateway} from '@thunderid/configure-gateways';
import {useCopyToClipboard} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {Box, Card, Chip, IconButton, Stack, Tooltip, Typography} from '@wso2/oxygen-ui';
import {Check, Copy, ExternalLink} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';

interface Endpoint {
  id: string;
  label: string;
  url: string;
  /** Whether opening it in a tab shows something: not for one that needs a request body or parameters. */
  openable?: boolean;
}

/** One endpoint: what it is, where it is, and a way to copy or open it. */
function EndpointRow({endpoint}: {endpoint: Endpoint}): JSX.Element {
  const {t} = useTranslation();
  const logger = useLogger('DefaultEndpointsCard');
  const {copied, copy} = useCopyToClipboard({resetDelay: 1500});
  const handleCopy = (): void => {
    copy(endpoint.url).catch((error: unknown) => {
      logger.error('Failed to copy the endpoint', error instanceof Error ? error : {error});
    });
  };
  return (
    <Stack
      direction="row"
      spacing={1}
      data-testid={`organization-endpoint-${endpoint.id}`}
      sx={{alignItems: 'center', py: 1.25, borderTop: 1, borderColor: 'divider'}}
    >
      <Box sx={{flex: 1, minWidth: 0}}>
        <Typography sx={{color: 'text.secondary', fontSize: 12}}>{endpoint.label}</Typography>
        <Typography noWrap title={endpoint.url} sx={{fontFamily: 'monospace', fontSize: 13}}>
          {endpoint.url}
        </Typography>
      </Box>
      <Tooltip
        title={copied ? t('home:organization.endpointCopied', 'Copied') : t('home:organization.copyEndpoint', 'Copy')}
      >
        <IconButton
          size="small"
          aria-label={t('home:organization.copyEndpointLabel', 'Copy {{name}}', {name: endpoint.label})}
          onClick={handleCopy}
        >
          {copied ? <Check size={15} /> : <Copy size={15} />}
        </IconButton>
      </Tooltip>
      {endpoint.openable !== false && (
        <IconButton
          size="small"
          component="a"
          href={endpoint.url}
          target="_blank"
          rel="noopener noreferrer"
          aria-label={t('home:organization.openEndpointLabel', 'Open {{name}}', {name: endpoint.label})}
        >
          <ExternalLink size={15} />
        </IconButton>
      )}
    </Stack>
  );
}

/** One titled group of endpoints. */
function EndpointGroup({title, endpoints}: {title: string; endpoints: Endpoint[]}): JSX.Element {
  return (
    <Box sx={{flex: '1 1 360px', minWidth: 0}}>
      <Typography
        color="primary"
        sx={{pb: 1, fontSize: 11, fontWeight: 600, letterSpacing: '0.08em', textTransform: 'uppercase'}}
      >
        {title}
      </Typography>
      {endpoints.map((endpoint: Endpoint) => (
        <EndpointRow key={endpoint.id} endpoint={endpoint} />
      ))}
    </Box>
  );
}

/**
 * Where applications and the API reach the default runtime: its management API, MCP server and sign-in page, and the
 * OAuth and OpenID Connect endpoints. Nothing shows until the default runtime is known.
 */
export default function DefaultEndpointsCard(): JSX.Element | null {
  const {t} = useTranslation();
  const {runtimes} = useRuntimeManagement();
  const runtime: Gateway | undefined = runtimes.find((candidate: Gateway) => candidate.isDefault);
  if (!runtime?.baseUrl) return null;
  const base = runtime.baseUrl.replace(/\/+$/, '');
  const at = (path: string): string => `${base}${path}`;

  const platform: Endpoint[] = [
    {id: 'api', label: t('home:organization.endpointApi', 'Management API'), url: base},
    {id: 'mcp', label: t('home:organization.endpointMcp', 'MCP server'), url: at('/mcp')},
    {id: 'signin', label: t('home:organization.endpointSignIn', 'Sign-in page'), url: at('/gate')},
    {id: 'health', label: t('home:organization.endpointHealth', 'Health check'), url: at('/health/liveness')},
  ];
  const oauth: Endpoint[] = [
    {
      id: 'oidc',
      label: t('home:organization.endpointOidc', 'OpenID configuration'),
      url: clientEndpointUrl(base, 'discovery'),
    },
    {
      id: 'authorize',
      label: t('home:organization.endpointAuthorize', 'Authorization endpoint'),
      url: clientEndpointUrl(base, 'authorize'),
      openable: false,
    },
    {
      id: 'token',
      label: t('home:organization.endpointToken', 'Token endpoint'),
      url: clientEndpointUrl(base, 'token'),
      openable: false,
    },
    {id: 'jwks', label: t('home:organization.endpointJwks', 'JWKS'), url: clientEndpointUrl(base, 'jwks')},
  ];

  return (
    <Card
      variant="outlined"
      component="section"
      sx={{p: '24px 28px 14px', borderRadius: '14px', bgcolor: 'background.paper'}}
      data-testid="organization-endpoints"
    >
      <Stack
        direction="row"
        sx={{alignItems: 'center', justifyContent: 'space-between', mb: 1.5, flexWrap: 'wrap', gap: 1}}
      >
        <Box>
          <Typography
            sx={{
              color: 'text.secondary',
              fontSize: 11,
              fontWeight: 600,
              letterSpacing: '0.08em',
              textTransform: 'uppercase',
            }}
          >
            {t('home:organization.endpoints', 'Endpoints')}
          </Typography>
          <Stack direction="row" spacing={1.25} sx={{alignItems: 'center', mt: 0.5}}>
            <Typography component="h2" sx={{fontSize: 18, fontWeight: 600}}>
              {t('home:organization.defaultRuntime', 'Default runtime')}
            </Typography>
            <Chip size="small" variant="outlined" color="primary" label={runtime.name} />
          </Stack>
        </Box>
        <Typography sx={{color: 'text.secondary', fontSize: 13}}>
          {t('home:organization.endpointsLead', 'Where applications and the API reach this deployment')}
        </Typography>
      </Stack>
      <Box sx={{display: 'flex', flexWrap: 'wrap', columnGap: 5}}>
        <EndpointGroup
          title={t('home:organization.endpointsPlatform', 'Management and sign-in')}
          endpoints={platform}
        />
        <EndpointGroup title={t('home:organization.endpointsOauth', 'OAuth and OpenID Connect')} endpoints={oauth} />
      </Box>
    </Card>
  );
}
