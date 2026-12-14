// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useApplicationRoutes, useGetApplications} from '@thunderid/configure-applications';
import {useCapabilitiesContext, useConfig} from '@thunderid/contexts';
import {alpha, Box, Button, Card, Stack, Typography, useMediaQuery, useTheme} from '@wso2/oxygen-ui';
import {ArrowRight} from '@wso2/oxygen-ui-icons-react';
import {motion} from 'framer-motion';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import FrameworkFlipCard from './FrameworkFlipCard';

export default function StartBuildingSection(): JSX.Element {
  const navigate = useNavigate();
  const {applications: applicationRoutes} = useApplicationRoutes();
  const theme = useTheme();
  const {t} = useTranslation('home');
  const {data} = useGetApplications({limit: 1, includeAll: true});
  const {config} = useConfig();
  const {can} = useCapabilitiesContext();
  const canCreate = can('app', 'create');

  const showFrameworks = useMediaQuery(theme.breakpoints.up('lg'));
  const showAllFrameworkSlots = useMediaQuery(theme.breakpoints.up('xl'));

  const {brand} = config;
  const {product_name: productName} = brand || {};
  const totalApps = data?.totalResults ?? 0;
  const hasApps = totalApps > 0;

  const goToApplicationList = () => {
    navigate(applicationRoutes.list())?.catch(() => undefined);
  };

  return (
    <Box
      component={motion.div}
      initial={{opacity: 0, y: 20}}
      animate={{opacity: 1, y: 0}}
      transition={{duration: 0.4, ease: 'easeOut'}}
    >
      <Card
        variant="outlined"
        sx={(theme) => ({
          position: 'relative',
          overflow: 'hidden',
          minHeight: 180,
          p: 4,
          borderColor: alpha(theme.palette.primary.main, 0.22),
          background: `linear-gradient(135deg, ${alpha(theme.palette.primary.main, 0.1)}, ${alpha(theme.palette.primary.main, 0.02)} 60%)`,
        })}
      >
        <Box
          sx={(theme) => ({
            position: 'absolute',
            top: -120,
            right: -40,
            width: 420,
            height: 420,
            borderRadius: '50%',
            background: `radial-gradient(circle, ${alpha(theme.palette.primary.main, 0.16)}, transparent 75%)`,
            filter: 'blur(20px)',
            pointerEvents: 'none',
          })}
        />

        <Box
          sx={{
            position: 'relative',
            zIndex: 1,
            display: 'flex',
            flexDirection: {xs: 'column', lg: 'row'},
            alignItems: {xs: 'flex-start', lg: 'center'},
            gap: {xs: 3, lg: 4},
          }}
        >
          <Box sx={{flex: 1, minWidth: 0}}>
            <Stack spacing={2}>
              <Typography
                variant="overline"
                sx={{color: 'primary.light', fontSize: '0.6875rem', fontWeight: 700, letterSpacing: '0.08em'}}
              >
                {t('start_building.hero.eyebrow', 'Get started')}
              </Typography>
              <Typography variant="h3" sx={{fontWeight: 600}}>
                {t('start_building.hero.title', {
                  product: productName,
                  defaultValue: 'Integrate {{product}} into your application',
                })}
              </Typography>
              <Typography variant="body2" sx={{color: 'text.secondary', maxWidth: 520}}>
                {t(
                  'start_building.hero.description',
                  'Add secure login, token management, and user sessions to your app in minutes.',
                )}
              </Typography>
              <Box sx={{display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 1.5}}>
                {hasApps ? (
                  <>
                    {canCreate && (
                      <Button
                        variant="contained"
                        size="small"
                        onClick={() => {
                          navigate(applicationRoutes.types())?.catch(() => undefined);
                        }}
                        sx={{textTransform: 'none', whiteSpace: 'nowrap'}}
                      >
                        {t('start_building.hero.actions.view_apps.label', 'Create applications')}
                      </Button>
                    )}
                    <Box
                      onClick={goToApplicationList}
                      sx={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 0.25,
                        color: 'primary.light',
                        cursor: 'pointer',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      <Typography variant="body2" sx={{color: 'inherit'}}>
                        {t('start_building.hero.status.app_count', {
                          count: totalApps,
                          defaultValue: '{{count}} application',
                        })}
                      </Typography>
                      <ArrowRight size={16} />
                    </Box>
                  </>
                ) : (
                  canCreate && (
                    <Button
                      variant="contained"
                      size="small"
                      onClick={() => {
                        navigate(applicationRoutes.types())?.catch(() => undefined);
                      }}
                      sx={{textTransform: 'none'}}
                    >
                      {t('start_building.hero.actions.create.label', 'Create application')}
                    </Button>
                  )
                )}
              </Box>
            </Stack>
          </Box>

          {showFrameworks && canCreate && (
            <Box
              sx={{
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'flex-start',
                gap: 1.25,
                flexShrink: 0,
                pl: 4,
                borderLeft: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Typography
                variant="overline"
                sx={{fontSize: '0.625rem', fontWeight: 600, letterSpacing: '0.06em', color: 'text.disabled'}}
              >
                {t('start_building.frameworks.label', 'Start with a template')}
              </Typography>
              <FrameworkFlipCard slotCount={showAllFrameworkSlots ? 3 : 1} />
            </Box>
          )}
        </Box>
      </Card>
    </Box>
  );
}
