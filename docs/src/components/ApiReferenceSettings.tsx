// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import useDocusaurusContext from '@docusaurus/useDocusaurusContext';
import {
  Box,
  Button,
  Divider,
  FormControl,
  FormLabel,
  IconButton,
  InputAdornment,
  Popover,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {ChevronDown, Container, Eye, EyeOff, Globe, KeyRound} from '@wso2/oxygen-ui-icons-react';
import {type CSSProperties, type JSX, type MouseEvent, type ReactNode, useState} from 'react';
import {
  EMPTY_API_REFERENCE_SETTINGS,
  type ApiReferenceSettings,
  parseServerUrl,
  useApiReferenceSettings,
} from './apiReferenceSettingsStore';
import type {DocusaurusProductConfig} from '@site/docusaurus.product.config';

function Section({icon, title, children}: {icon: ReactNode; title: string; children: ReactNode}): JSX.Element {
  return (
    <Box sx={{px: 2.5, py: 2}}>
      <Stack direction="row" spacing={1} sx={{alignItems: 'center', mb: 1.5, color: 'text.secondary'}}>
        {icon}
        <Typography sx={{fontWeight: 600, letterSpacing: '0.06em'}} variant="overline">
          {title}
        </Typography>
      </Stack>
      {children}
    </Box>
  );
}

function ResolvedLabel({children}: {children: ReactNode}): JSX.Element {
  return (
    <Typography variant="caption" sx={{color: 'text.secondary'}}>
      {children}
    </Typography>
  );
}

function ResolvedValue({children, title}: {children: ReactNode; title: string}): JSX.Element {
  return (
    <Typography
      noWrap
      sx={{fontFamily: 'var(--ifm-font-family-monospace)', fontSize: '0.8125rem'}}
      title={title}
      variant="body2"
    >
      {children}
    </Typography>
  );
}

/** Section dividers. Infima paints every `<hr>` with a solid background, which would override the theme's faint line. */
const SectionDivider = (): JSX.Element => <Divider sx={{backgroundColor: 'transparent'}} />;

/**
 * Lets readers point the API reference's Test Request at their own server, by its URL, and send an
 * access token with every request. Settings are kept in this browser only.
 */
export default function ApiReferenceSettingsMenu(): JSX.Element {
  const {siteConfig} = useDocusaurusContext();
  const productName = (siteConfig.customFields?.product as DocusaurusProductConfig)?.project?.name ?? siteConfig.title;
  const [settings, saveSettings] = useApiReferenceSettings();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [draft, setDraft] = useState<ApiReferenceSettings>(settings);
  const [tokenVisible, setTokenVisible] = useState(false);

  const parsed = parseServerUrl(draft.serverUrl);
  const invalidUrl = draft.serverUrl.trim() !== '' && !parsed;

  const open = (e: MouseEvent<HTMLElement>) => {
    setDraft(settings);
    setTokenVisible(false);
    setAnchor(e.currentTarget);
  };
  const close = () => setAnchor(null);

  return (
    <>
      <Button
        aria-haspopup="dialog"
        endIcon={<ChevronDown size={12} />}
        onClick={open}
        startIcon={<Container size={14} />}
        variant="text"
        // Matches Scalar's own toolbar menus (Configure, Share, Deploy).
        sx={{
          minWidth: 0,
          p: '7px 9px',
          borderRadius: '4px',
          fontSize: '0.875rem',
          fontWeight: 400,
          lineHeight: 1,
          textTransform: 'none',
          whiteSpace: 'nowrap',
          color: 'var(--scalar-color-2, var(--ifm-font-color-secondary))',
          '& .MuiButton-startIcon': {mr: '6px', ml: 0},
          '& .MuiButton-endIcon': {ml: '6px', mr: 0},
          '&:hover': {
            color: 'var(--scalar-color-1, var(--ifm-font-color-base))',
            backgroundColor: 'var(--scalar-background-2, rgba(128,128,128,0.1))',
          },
        }}
      >
        Environment
      </Button>
      <Popover
        anchorEl={anchor}
        anchorOrigin={{vertical: 'bottom', horizontal: 'right'}}
        onClose={close}
        open={Boolean(anchor)}
        transformOrigin={{vertical: 'top', horizontal: 'right'}}
        slotProps={{
          paper: {
            sx: {
              mt: 1,
              width: 400,
              borderRadius: '12px',
              border: 1,
              borderColor: 'divider',
              overflow: 'hidden',
              // The theme's paper is translucent glass; the API reference's code samples behind it would show
              // through, so the panel takes the page's solid background.
              backgroundColor: 'var(--oxygen-palette-background-default)',
              backgroundImage: 'none',
              backdropFilter: 'none',
            },
          },
        }}
      >
        <Box
          component="form"
          onSubmit={(e) => {
            e.preventDefault();
            if (invalidUrl) return;
            saveSettings({serverUrl: parsed?.baseUrl ?? '', token: draft.token.trim()});
            close();
          }}
        >
          <Stack direction="row" spacing={1.5} sx={{alignItems: 'center', px: 2.5, pt: 2.5, pb: 2}}>
            <Box
              sx={{
                display: 'grid',
                placeItems: 'center',
                width: 36,
                height: 36,
                flexShrink: 0,
                borderRadius: '10px',
                color: 'primary.main',
                bgcolor: (theme) => `color-mix(in srgb, ${theme.palette.primary.main} 14%, transparent)`,
              }}
            >
              <Container size={18} />
            </Box>
            <Box>
              <Typography sx={{fontWeight: 600, lineHeight: 1.3}} variant="subtitle1">
                Environment
              </Typography>
              <Typography variant="body2" sx={{color: 'text.secondary'}}>
                Where Test Request sends calls. Saved in this browser only.
              </Typography>
            </Box>
          </Stack>

          <SectionDivider />

          <Section icon={<Globe size={14} />} title="Server">
            <FormControl fullWidth size="small">
              <FormLabel htmlFor="api-reference-server-url">{productName} server URL</FormLabel>
              <TextField
                error={invalidUrl}
                helperText={invalidUrl ? 'Enter an http or https URL.' : "Leave empty to use each API's default."}
                id="api-reference-server-url"
                onChange={(e) => setDraft((d) => ({...d, serverUrl: e.target.value}))}
                placeholder="https://id.example.com"
                size="small"
                value={draft.serverUrl}
                slotProps={{htmlInput: {inputMode: 'url', spellCheck: false}}}
              />
            </FormControl>
            {parsed && (
              <Box
                sx={{
                  mt: 1.5,
                  px: 1.5,
                  py: 1,
                  display: 'grid',
                  gridTemplateColumns: 'auto minmax(0, 1fr)',
                  columnGap: 2,
                  rowGap: 0.5,
                  alignItems: 'baseline',
                  borderRadius: '8px',
                  bgcolor: 'action.hover',
                }}
              >
                <ResolvedLabel>Host</ResolvedLabel>
                <ResolvedValue title={parsed.host}>{parsed.host}</ResolvedValue>
                <ResolvedLabel>Port</ResolvedLabel>
                <ResolvedValue title={parsed.port}>
                  {parsed.port}
                  {parsed.defaultPort && (
                    <Typography component="span" variant="caption" sx={{color: 'text.secondary', ml: 1}}>
                      default
                    </Typography>
                  )}
                </ResolvedValue>
              </Box>
            )}
          </Section>

          <SectionDivider />

          <Section icon={<KeyRound size={14} />} title="Authentication">
            <FormControl fullWidth size="small">
              <FormLabel htmlFor="api-reference-token">Bearer token</FormLabel>
              <TextField
                autoComplete="off"
                helperText="Sent as the Authorization header wherever the API accepts OAuth2."
                id="api-reference-token"
                onChange={(e) => setDraft((d) => ({...d, token: e.target.value}))}
                placeholder="Paste an access token"
                size="small"
                // A text field masked with CSS rather than a password field: browsers offer to save the
                // URL and token as a login whenever a form holds a password field.
                type="text"
                value={draft.token}
                slotProps={{
                  htmlInput: {
                    spellCheck: false,
                    'data-1p-ignore': true,
                    'data-lpignore': 'true',
                    style: {WebkitTextSecurity: tokenVisible ? 'none' : 'disc'} as CSSProperties,
                  },
                  input: {
                    endAdornment: (
                      <InputAdornment position="end">
                        <IconButton
                          aria-label={tokenVisible ? 'Hide token' : 'Show token'}
                          edge="end"
                          onClick={() => setTokenVisible((v) => !v)}
                          size="small"
                        >
                          {tokenVisible ? <EyeOff size={16} /> : <Eye size={16} />}
                        </IconButton>
                      </InputAdornment>
                    ),
                  },
                }}
              />
            </FormControl>
          </Section>

          <SectionDivider />

          <Stack direction="row" sx={{justifyContent: 'space-between', px: 2.5, py: 1.5, bgcolor: 'action.hover'}}>
            <Button onClick={() => setDraft(EMPTY_API_REFERENCE_SETTINGS)} size="small">
              Reset
            </Button>
            <Stack direction="row" spacing={1}>
              <Button onClick={close} size="small">
                Cancel
              </Button>
              <Button disabled={invalidUrl} size="small" type="submit" variant="contained">
                Save
              </Button>
            </Stack>
          </Stack>
        </Box>
      </Popover>
    </>
  );
}
