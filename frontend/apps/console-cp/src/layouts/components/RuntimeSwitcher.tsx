// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {RegisterGatewayDialog, useRuntimeManagement, type Gateway} from '@thunderid/configure-gateways';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {hostOf} from '@thunderid/utils';
import {
  Box,
  ButtonBase,
  Divider,
  IconButton,
  ListItemIcon,
  ListItemText,
  Menu,
  MenuItem,
  Tooltip,
  Typography,
  useAppShell,
} from '@wso2/oxygen-ui';
import {Check, ChevronsUpDown, Plus, Server, Settings} from '@wso2/oxygen-ui-icons-react';
import {useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import RouteConfig from '../../configs/RouteConfig';
import useDataPlane, {chooseDataPlane} from '../../hooks/useDataPlane';

/**
 * The sidebar's runtime switcher: the runtime the pages that work on a runtime's resources run against, with a menu
 * of every runtime registered, the default first, to switch to another, and the ways to register a runtime and to
 * manage them. Shown where the deployment may register more than one runtime; the sidebar's icon alone while it shows
 * icons only.
 */
export default function RuntimeSwitcher(): ReactNode {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const logger = useLogger('RuntimeSwitcher');
  const {can} = useCapabilitiesContext();
  const {state} = useAppShell();
  const management = useRuntimeManagement();
  const dataPlane = useDataPlane();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [registering, setRegistering] = useState(false);

  if (!can('gateway', 'view')) {
    return null;
  }
  if (management.isError) {
    return (
      <Box sx={{px: 1, pt: 1, pb: 1}}>
        <QueryErrorNotice
          variant="inline"
          error={management.error ?? new Error()}
          t={t}
          fallbackKey="gateways:page.gatewaysFailed"
          fallbackDefaultValue="The runtimes could not be read."
          onRetry={management.refetch}
        />
      </Box>
    );
  }
  if (management.mode === 'hidden') {
    return null;
  }
  const collapsed = state.sidebarCollapsed;
  const mayRegister = management.canRegister && can('gateway', 'create');
  const name = dataPlane.name ?? t('common:header.runtime', 'Runtime');
  const close = (): void => setAnchor(null);

  const choose = (runtime: Gateway): void => {
    // The default runtime is chosen by forgetting the choice, so it is followed when another becomes the default.
    chooseDataPlane(runtime.isDefault ? undefined : runtime.id);
    close();
  };

  const trigger = collapsed ? (
    <Tooltip title={name} placement="right">
      <IconButton
        onClick={(event) => setAnchor(event.currentTarget)}
        aria-label={t('common:header.switchRuntime', 'Switch runtime')}
        aria-haspopup="menu"
        aria-expanded={anchor !== null}
        data-testid="runtime-switcher"
        sx={{mx: 'auto', display: 'flex'}}
      >
        <Server size={18} />
      </IconButton>
    </Tooltip>
  ) : (
    <ButtonBase
      onClick={(event) => setAnchor(event.currentTarget)}
      aria-label={t('common:header.switchRuntime', 'Switch runtime')}
      aria-haspopup="menu"
      aria-expanded={anchor !== null}
      data-testid="runtime-switcher"
      sx={{
        width: '100%',
        display: 'flex',
        alignItems: 'center',
        gap: 1.25,
        px: 1.5,
        py: 1,
        textAlign: 'left',
        border: 1,
        borderColor: 'divider',
        borderRadius: 2,
        '&:hover': {bgcolor: 'action.hover'},
      }}
    >
      <Box
        aria-hidden
        sx={{
          flex: 'none',
          width: 32,
          height: 32,
          borderRadius: 1,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          color: 'primary.main',
          bgcolor: 'rgba(var(--oxygen-palette-primary-mainChannel) / 0.1)',
        }}
      >
        <Server size={16} />
      </Box>
      <Box sx={{flex: 1, minWidth: 0}}>
        <Typography component="div" variant="caption" sx={{color: 'text.secondary', lineHeight: 1.2}}>
          {t('common:header.runtime', 'Runtime')}
        </Typography>
        <Typography component="div" variant="body2" noWrap data-testid="runtime-switcher-name" sx={{fontWeight: 600}}>
          {name}
        </Typography>
      </Box>
      <Box sx={{display: 'flex', color: 'text.secondary'}} aria-hidden>
        <ChevronsUpDown size={16} />
      </Box>
    </ButtonBase>
  );

  return (
    <Box sx={{px: 1, pt: 1, pb: 1}}>
      {trigger}
      <Menu
        anchorEl={anchor}
        open={anchor !== null}
        onClose={close}
        anchorOrigin={{vertical: 'bottom', horizontal: 'left'}}
        transformOrigin={{vertical: 'top', horizontal: 'left'}}
        slotProps={{
          paper: {sx: {mt: 0.5, minWidth: 288, maxWidth: 360, borderRadius: 3}},
          list: {disablePadding: true, 'aria-label': t('common:header.switchRuntime', 'Switch runtime')},
        }}
      >
        <Typography
          component="li"
          role="presentation"
          variant="caption"
          sx={{
            color: 'text.secondary',
            display: 'block',
            px: 2,
            py: 1.5,
            fontWeight: 600,
            letterSpacing: '0.08em',
            textTransform: 'uppercase',
          }}
        >
          {t('common:header.switchRuntime', 'Switch runtime')}
        </Typography>
        <Divider component="li" />
        {management.runtimes.map((runtime: Gateway) => {
          const selected = runtime.id === dataPlane.gatewayId;
          return (
            <MenuItem
              key={runtime.id}
              selected={selected}
              aria-current={selected ? 'true' : undefined}
              onClick={() => choose(runtime)}
              data-testid={`runtime-switcher-${runtime.id}`}
              sx={{px: 2, py: 1.25, gap: 2}}
            >
              <ListItemText
                primary={runtime.name}
                secondary={
                  runtime.isDefault
                    ? t('common:header.defaultRuntime', 'Default · {{host}}', {host: hostOf(runtime.baseUrl)})
                    : hostOf(runtime.baseUrl)
                }
                slotProps={{primary: {noWrap: true}, secondary: {noWrap: true}}}
              />
              {selected && (
                <Box sx={{display: 'flex', flex: 'none'}} aria-hidden>
                  <Check size={18} />
                </Box>
              )}
            </MenuItem>
          );
        })}
        <Divider component="li" />
        {mayRegister && (
          <MenuItem
            onClick={() => {
              close();
              setRegistering(true);
            }}
            data-testid="runtime-switcher-register"
            sx={{px: 2, py: 1.25}}
          >
            <ListItemIcon>
              <Plus size={18} />
            </ListItemIcon>
            <ListItemText primary={t('common:header.registerRuntime', 'Register runtime')} />
          </MenuItem>
        )}
        <MenuItem
          onClick={() => {
            close();
            void navigate(RouteConfig.gateways.list());
          }}
          data-testid="runtime-switcher-manage"
          sx={{px: 2, py: 1.25}}
        >
          <ListItemIcon>
            <Settings size={18} />
          </ListItemIcon>
          <ListItemText primary={t('common:header.manageGateways', 'Manage runtimes')} />
        </MenuItem>
      </Menu>
      {mayRegister && (
        <RegisterGatewayDialog
          open={registering}
          onClose={() => setRegistering(false)}
          onRegistered={(registered) => {
            setRegistering(false);
            navigate(RouteConfig.gateways.detail(registered.id))?.catch((error: unknown) =>
              logger.error('Failed to open the runtime registered', {error}),
            );
          }}
        />
      )}
    </Box>
  );
}
