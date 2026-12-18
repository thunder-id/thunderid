// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {gatewayColor, usePipeline, type PipelineStage} from '@thunderid/configure-gateways';
import {Box, Button, Card, CircularProgress, Stack, Link as TextLink, Typography, alpha} from '@wso2/oxygen-ui';
import {
  ArrowRight,
  ExternalLink,
  Globe,
  LayoutGrid,
  MoveRight,
  Plus,
  Server,
  SlidersHorizontal,
  Smartphone,
  Users,
} from '@wso2/oxygen-ui-icons-react';
import {Fragment, type JSX, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link} from 'react-router';
import RouteConfig from '../configs/RouteConfig';

/** The label and arrow of a joint between steps, set close together. */
function Joint({label}: {label: string}): JSX.Element {
  return (
    <Stack sx={{alignItems: 'center', lineHeight: 1}}>
      <Typography sx={{color: 'inherit', fontSize: 11, fontWeight: 600, lineHeight: 1.3, whiteSpace: 'nowrap'}}>
        {label}
      </Typography>
      <MoveRight size={28} />
    </Stack>
  );
}

/** Where configuration enters the first gateway: deployed when asked. */
function DeployArrow({label}: {label: string}): JSX.Element {
  return (
    <Stack sx={{alignItems: 'center', flex: '0 0 auto', pt: 1.25, px: 1, color: 'primary.main'}}>
      <Joint label={label} />
    </Stack>
  );
}

/** Where promotion starts: a dashed divide, broken where the arrow crosses it. */
function PromoteArrow({label}: {label: string}): JSX.Element {
  const dash = {borderLeft: '1px dashed', borderColor: 'divider'};
  return (
    <Stack sx={{alignItems: 'center', flex: '0 0 auto', alignSelf: 'stretch', width: 96, color: 'text.secondary'}}>
      <Box aria-hidden sx={{...dash, height: 6}} />
      <Box sx={{py: 0.75}}>
        <Joint label={label} />
      </Box>
      <Box aria-hidden sx={{...dash, flex: 1}} />
    </Stack>
  );
}

/** The dashed lines from this console to the two kinds of resource configured in it. */
function ForkLines(): JSX.Element {
  return (
    <Box component="span" sx={{display: 'block', color: 'primary.main', opacity: 0.55, '& > svg': {display: 'block'}}}>
      <svg
        aria-hidden="true"
        width="160"
        height="22"
        viewBox="0 0 160 22"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeDasharray="3 3"
        strokeLinecap="round"
      >
        <path d="M80 1 L40 21" />
        <path d="M80 1 L120 21" />
      </svg>
    </Box>
  );
}

/** One step of the path: its mark, its name and what it is for, and what hangs below it. */
function PathStep({
  mark,
  color,
  darkColor = undefined,
  name,
  role,
  square = false,
  mono = false,
  dashed = false,
  testId = undefined,
  children,
}: {
  mark: ReactNode;
  color: string;
  /** The color in the dark color scheme, when it differs from `color`. */
  darkColor?: string;
  name: string;
  role: string;
  square?: boolean;
  mono?: boolean;
  dashed?: boolean;
  testId?: string;
  children: ReactNode;
}): JSX.Element {
  return (
    <Stack
      spacing={0.75}
      data-testid={testId}
      sx={{alignItems: 'center', flex: '0 0 auto', width: 180, textAlign: 'center'}}
    >
      <Box
        sx={(theme) => ({
          width: 52,
          height: 52,
          borderRadius: square ? '14px' : '50%',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          color,
          border: dashed ? '1.5px dashed' : '1.5px solid',
          borderColor: color,
          bgcolor: square ? alpha(theme.palette.primary.main, 0.12) : 'action.hover',
          ...(darkColor ? theme.applyStyles('dark', {color: darkColor, borderColor: darkColor}) : {}),
        })}
      >
        {mark}
      </Box>
      <Stack sx={{lineHeight: 1.3}}>
        <Typography
          sx={(theme) => ({
            color,
            fontSize: 13,
            fontWeight: 600,
            lineHeight: 1.3,
            fontFamily: mono ? 'monospace' : undefined,
            ...(darkColor ? theme.applyStyles('dark', {color: darkColor}) : {}),
          })}
        >
          {name}
        </Typography>
        <Typography
          data-testid={testId ? 'organization-gateway-role' : undefined}
          sx={{color: 'text.secondary', fontSize: 12, lineHeight: 1.3, minHeight: '1.3em'}}
        >
          {role}
        </Typography>
      </Stack>
      {children}
    </Stack>
  );
}

/** What a step holds or serves, hanging below it. */
function PathLeaf({icon, label, accent = false}: {icon: ReactNode; label: string; accent?: boolean}): JSX.Element {
  return (
    <Stack spacing={1} sx={{alignItems: 'center', width: 80}}>
      <Box
        sx={{
          width: 34,
          height: 34,
          borderRadius: '50%',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          color: accent ? 'primary.light' : 'text.secondary',
          border: '1px dashed',
          borderColor: accent ? (theme) => alpha(theme.palette.primary.main, 0.45) : 'text.disabled',
        }}
      >
        {icon}
      </Box>
      <Typography sx={{color: 'text.secondary', fontSize: 12, lineHeight: 1.3, minHeight: '2.6em'}}>{label}</Typography>
    </Stack>
  );
}

/** Where a gateway is reached, for a person to tell gateways apart. */
const hostOf = (url: string | undefined): string => {
  if (!url) return '';
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
};

export interface HowItWorksProps {
  /** Says where the gateways come from, as the deployment has them. */
  gatewaysSource?: string;
}

/**
 * How configuration moves from this console through the gateways: configured here, deployed to the first
 * gateway, then promoted through the rest, with what each gateway serves.
 */
export default function HowItWorks({gatewaysSource = undefined}: HowItWorksProps): JSX.Element {
  const {t} = useTranslation();
  const pipeline = usePipeline();
  const stages: PipelineStage[] = pipeline.data?.stages ?? [];
  const manageGatewaysUrl = window.__THUNDERID_RUNTIME_CONFIG__?.deploy?.manage_environments_url;

  // What a gateway is for: the first is where a deploy enters. Which gateway follows which belongs to each
  // project's pipeline, so the diagram names no order for the rest.
  const roleOf = (index: number): string => {
    if (index > 0) return '';
    return t('home:organization.roleDeployFirst', 'Deploy here first');
  };

  return (
    <Card
      variant="outlined"
      component="figure"
      aria-labelledby="organization-how-it-works-title"
      sx={{
        m: 0,
        display: 'flex',
        flexDirection: 'column',
        gap: 3.5,
        pt: 2.5,
        px: 3,
        pb: 3,
        bgcolor: 'background.paper',
        border: 1,
        borderColor: 'divider',
        borderRadius: '14px',
      }}
      data-testid="organization-how-it-works"
    >
      <Stack spacing={0.75}>
        <Typography
          id="organization-how-it-works-title"
          sx={{
            color: 'text.secondary',
            fontSize: 12,
            fontWeight: 600,
            letterSpacing: '0.08em',
            textTransform: 'uppercase',
          }}
        >
          {t('home:organization.howItWorks', 'How it works')}
        </Typography>
        <Typography sx={{color: 'text.secondary', maxWidth: 680}}>
          {stages.length === 1
            ? t(
                'home:organization.howItWorksLeadSingle',
                'Configure here, then deploy to your runtime. It has its own users and apps.',
              )
            : t(
                'home:organization.howItWorksLead',
                'Configure here, deploy to your first runtime, then promote through the rest. Each runtime has its own users and apps.',
              )}
        </Typography>
      </Stack>
      {pipeline.isError && (
        <QueryErrorNotice
          error={pipeline.error}
          t={t}
          variant="inline"
          fallbackKey="home:organization.gatewaysFailed"
          fallbackDefaultValue="The runtimes could not be read."
          onRetry={() => void pipeline.refetch()}
        />
      )}
      {/* While the gateways are read, the diagram's place holds a spinner as tall as the diagram. */}
      {pipeline.isLoading && (
        <Box sx={{display: 'flex', alignItems: 'center', justifyContent: 'center', minHeight: 236}}>
          <CircularProgress size={28} aria-label={t('home:organization.gatewaysLoading', 'Reading the runtimes')} />
        </Box>
      )}
      <Box
        hidden={pipeline.isLoading}
        tabIndex={0}
        role="region"
        aria-label={t('home:organization.flowRegion', 'Configuration flow diagram')}
        sx={{overflowX: 'auto'}}
      >
        {/* Centered while it fits, as the design has it; wider than the card, it scrolls from its start. */}
        <Box sx={{display: 'flex', alignItems: 'flex-start', width: 'max-content', mx: 'auto'}}>
          <PathStep
            mark={<SlidersHorizontal size={22} />}
            color="primary.main"
            square
            name={t('home:organization.thisConsole', 'This console')}
            role={t('home:organization.configureHere', 'Configure here')}
          >
            <ForkLines />
            <Stack direction="row">
              <PathLeaf
                icon={<LayoutGrid size={18} />}
                label={t('home:organization.projectManaged', 'Project-managed resources')}
                accent
              />
              <PathLeaf
                icon={<Globe size={18} />}
                label={t('home:organization.globalShared', 'Global shared resources')}
                accent
              />
            </Stack>
          </PathStep>
          {stages.map((stage: PipelineStage, index: number) => {
            const color = gatewayColor(index);
            const tag = stage.name;
            const last = index > 0 && index === stages.length - 1;
            // A project's pipeline can be a single runtime, which may serve test or live traffic: its users are
            // named without saying which.
            const only = stages.length === 1;
            return (
              <Fragment key={stage.gateway.id}>
                {index === 0 && <DeployArrow label={t('home:organization.deployJoint', 'Deploy')} />}
                {/* One divide, as the design draws it: the first gateway, then everything promoted from it. */}
                {index === 1 && <PromoteArrow label={t('home:organization.promote', 'Promote')} />}
                <PathStep
                  mark={<Server size={22} />}
                  color={color.light}
                  darkColor={color.dark}
                  name={tag}
                  mono
                  role={roleOf(index)}
                  testId={`organization-gateway-${stage.gateway.id}`}
                >
                  {/* As tall as the fork under this console, so every step's circles line up. */}
                  <Box aria-hidden sx={{height: 22, borderLeft: '2px dashed', borderColor: 'divider'}} />
                  <Stack direction="row">
                    <PathLeaf
                      icon={<Smartphone size={18} />}
                      label={
                        last ? t('home:organization.liveApps', 'Live apps') : t('home:organization.testApps', 'Apps')
                      }
                    />
                    <PathLeaf
                      icon={<Users size={18} />}
                      label={
                        last
                          ? t('home:organization.liveUsers', 'Customers, employees')
                          : only
                            ? t('home:organization.users', 'Users')
                            : t('home:organization.testUsers', 'Test users')
                      }
                    />
                  </Stack>
                  {/* Its own space above, which the step's spacing would otherwise override. */}
                  <Box sx={{pt: 2}}>
                    <Button
                      component={Link}
                      to={RouteConfig.deploy.gateway(stage.gateway.id)}
                      variant="outlined"
                      color="inherit"
                      endIcon={<ArrowRight size={13} />}
                      aria-label={t('home:organization.openGatewayAt', 'Open {{tag}} ({{host}})', {
                        tag,
                        host: hostOf(stage.gateway.baseUrl),
                      })}
                      sx={{
                        minHeight: 34,
                        px: 1.5,
                        borderRadius: '17px',
                        borderColor: 'divider',
                        fontSize: 12,
                        fontWeight: 500,
                        whiteSpace: 'nowrap',
                        '& .MuiButton-endIcon': {ml: 0.75},
                      }}
                    >
                      {t('home:organization.openGateway', 'Open runtime')}
                    </Button>
                  </Box>
                </PathStep>
              </Fragment>
            );
          })}
          {stages.length === 1 && (
            <>
              <PromoteArrow label={t('home:organization.promote', 'Promote')} />
              <PathStep
                mark={<Plus size={22} />}
                color="text.secondary"
                dashed
                name={t('home:organization.addGateway', 'Add a runtime')}
                role={t('home:organization.noHigherGateways', 'No higher runtimes')}
                testId="organization-gateway-more"
              >
                {manageGatewaysUrl && (
                  <Box sx={{pt: 1}}>
                    <Button
                      component="a"
                      href={manageGatewaysUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      variant="outlined"
                      color="inherit"
                      endIcon={<ExternalLink size={13} />}
                      sx={{
                        minHeight: 34,
                        px: 1.5,
                        borderRadius: '17px',
                        borderColor: 'divider',
                        fontSize: 12,
                        fontWeight: 500,
                        whiteSpace: 'nowrap',
                        '& .MuiButton-endIcon': {ml: 0.75},
                      }}
                      data-testid="organization-manage-gateways"
                    >
                      {t('home:organization.manageGateways', 'Open runtime management')}
                    </Button>
                  </Box>
                )}
              </PathStep>
            </>
          )}
        </Box>
      </Box>
      <Stack
        direction="row"
        sx={{
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 1.5,
          flexWrap: 'wrap',
          pt: 1.75,
          borderTop: 1,
          borderColor: 'divider',
        }}
      >
        <Typography sx={{color: 'text.secondary', fontSize: 13}}>
          {gatewaysSource ?? t('home:organization.gatewaysSource', 'Runtimes come from the deployment configuration.')}
        </Typography>
        <Stack direction="row" sx={{alignItems: 'center', gap: 2, flexWrap: 'wrap'}}>
          {manageGatewaysUrl && (
            <TextLink
              href={manageGatewaysUrl}
              target="_blank"
              rel="noopener noreferrer"
              underline="none"
              sx={{display: 'inline-flex', alignItems: 'center', gap: 0.75, fontSize: 13, fontWeight: 500}}
              data-testid="organization-manage-runtime"
            >
              {t('home:organization.manageRuntimeGateways', 'Manage runtimes')}
              <ExternalLink size={13} />
            </TextLink>
          )}
        </Stack>
      </Stack>
    </Card>
  );
}
