// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CAPTURE_PARAM} from '@thunderid/configure-gateways';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {Avatar, Box, ButtonBase, Card, Typography, alpha} from '@wso2/oxygen-ui';
import {Bot, Layers, LayoutGrid, Rocket, Server} from '@wso2/oxygen-ui-icons-react';
import type {JSX, ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link} from 'react-router';
import RouteConfig from '../configs/RouteConfig';

interface Action {
  id: string;
  icon: ReactNode;
  title: string;
  hint: string;
  onClick?: () => void;
  to?: string;
}

export interface QuickActionsCardProps {
  /** Starts a new application, where the administrator may create one. */
  onNewApplication?: () => void;
  /** Starts a new agent, where the administrator may create one. */
  onNewAgent?: () => void;
  /** Whether versions and runtimes are in play, which a deployment that runs one runtime has no use for. */
  withRuntimes: boolean;
  /** Whether another runtime may be registered now. */
  canRegister: boolean;
}

/** The things an administrator does most from the overview, one click away. */
export default function QuickActionsCard({
  onNewApplication = undefined,
  onNewAgent = undefined,
  withRuntimes,
  canRegister,
}: QuickActionsCardProps): JSX.Element | null {
  const {t} = useTranslation();
  const {can} = useCapabilitiesContext();
  const actions: Action[] = [];
  if (withRuntimes) {
    if (can('configversion', 'create')) {
      actions.push({
        id: 'create-version',
        icon: <Layers size={18} />,
        title: t('home:organization.quickCreateVersion', 'Create version'),
        hint: t('home:organization.quickCreateVersionHint', 'Capture the default runtime'),
        to: `${RouteConfig.deploy.list()}?${CAPTURE_PARAM}=1`,
      });
    }
    actions.push({
      id: 'deploy',
      icon: <Rocket size={18} />,
      title: t('home:organization.deploy', 'Deploy'),
      hint: t('home:organization.quickDeployHint', 'Send a version to a runtime'),
      to: RouteConfig.deploy.list(),
    });
  }
  if (onNewApplication) {
    actions.push({
      id: 'new-application',
      icon: <LayoutGrid size={18} />,
      title: t('home:organization.newApplication', 'New application'),
      hint: t('home:organization.quickApplicationHint', 'Web, mobile and API clients'),
      onClick: onNewApplication,
    });
  }
  if (onNewAgent) {
    actions.push({
      id: 'new-agent',
      icon: <Bot size={18} />,
      title: t('home:organization.newAgent', 'New agent'),
      hint: t('home:organization.quickAgentHint', 'AI agents with their own identity'),
      onClick: onNewAgent,
    });
  }
  if (withRuntimes && canRegister) {
    actions.push({
      id: 'register-runtime',
      icon: <Server size={18} />,
      title: t('home:organization.registerRuntime', 'Register runtime'),
      hint: t('home:organization.quickRegisterHint', 'Add a runtime to deploy to'),
      to: RouteConfig.gateways.list(),
    });
  }
  if (actions.length === 0) return null;

  return (
    <Card
      variant="outlined"
      component="section"
      sx={{p: 1, borderRadius: '14px', bgcolor: 'background.paper'}}
      data-testid="organization-quick-actions"
    >
      <Typography
        sx={{
          color: 'text.secondary',
          px: 2,
          pt: 2,
          pb: 1,
          fontSize: 11,
          fontWeight: 600,
          letterSpacing: '0.08em',
          textTransform: 'uppercase',
        }}
      >
        {t('home:organization.quickActions', 'Quick actions')}
      </Typography>
      <Box sx={{display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))'}}>
        {actions.map((action: Action) => (
          <ButtonBase
            key={action.id}
            {...(action.to ? {component: Link, to: action.to} : {onClick: action.onClick})}
            sx={{
              display: 'flex',
              justifyContent: 'flex-start',
              gap: 1.5,
              px: 2,
              py: 1.5,
              borderRadius: '12px',
              textAlign: 'left',
              '&:hover': {bgcolor: 'action.hover'},
            }}
            data-testid={`organization-action-${action.id}`}
          >
            <Avatar
              variant="rounded"
              sx={{
                width: 36,
                height: 36,
                borderRadius: '10px',
                bgcolor: (theme) => alpha(theme.palette.primary.main, 0.14),
                color: 'primary.main',
              }}
            >
              {action.icon}
            </Avatar>
            <Box sx={{minWidth: 0}}>
              <Typography sx={{fontWeight: 600}}>{action.title}</Typography>
              <Typography sx={{color: 'text.secondary', fontSize: 12}}>{action.hint}</Typography>
            </Box>
          </ButtonBase>
        ))}
      </Box>
    </Card>
  );
}
