// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {useGetThemeUsages} from '@thunderid/design';
import {Box, List, ListItem, ListItemText, Skeleton, Typography} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';

interface ThemeUsagesSectionProps {
  themeId: string | null;
}

/**
 * Lists the resources that use a theme.
 */
export default function ThemeUsagesSection({themeId}: ThemeUsagesSectionProps): JSX.Element {
  const {t} = useTranslation('design');
  const usagesQuery = useGetThemeUsages(themeId);
  const usages = usagesQuery.data?.usages ?? [];
  const usagesKnown = usagesQuery.data !== undefined && usagesQuery.data.totalResults !== null;
  const hiddenCount = (usagesQuery.data?.totalResults ?? 0) - usages.length;

  const resourceTypeLabel = (resourceType: string): string => {
    switch (resourceType) {
      case 'application':
        return t('themes.usages.resourceType.application', 'Application');
      case 'agent':
        return t('themes.usages.resourceType.agent', 'Agent');
      case 'organizationUnit':
        return t('themes.usages.resourceType.organizationUnit', 'Organization unit');
      default:
        return t('themes.usages.resourceType.other', 'Resource');
    }
  };

  let content: JSX.Element;
  if (usagesQuery.isLoading) {
    content = <Skeleton variant="rounded" height={40} />;
  } else if (usagesQuery.error) {
    content = (
      <QueryErrorNotice
        error={usagesQuery.error}
        t={t}
        variant="inline"
        fallbackKey="themes.usages.loadError"
        fallbackDefaultValue="Failed to load the resources that use this theme."
        onRetry={() => void usagesQuery.refetch()}
      />
    );
  } else if (!usagesKnown) {
    content = (
      <Typography variant="body2" color="text.secondary">
        {t('themes.usages.unavailable', 'The resources that use this theme could not be determined.')}
      </Typography>
    );
  } else if (usages.length === 0) {
    content = (
      <Typography variant="body2" color="text.secondary">
        {t('themes.usages.empty', 'No resources use this theme.')}
      </Typography>
    );
  } else {
    content = (
      <List dense disablePadding data-testid="theme-usages-list">
        {usages.map((usage) => (
          <ListItem key={`${usage.resourceType}-${usage.id}`} disableGutters>
            <ListItemText primary={usage.displayName || usage.id} secondary={resourceTypeLabel(usage.resourceType)} />
          </ListItem>
        ))}
        {hiddenCount > 0 && (
          <ListItem disableGutters>
            <ListItemText
              primary={
                <Typography variant="body2" color="text.secondary">
                  {t('themes.usages.more', '+{{count}} more', {count: hiddenCount})}
                </Typography>
              }
            />
          </ListItem>
        )}
      </List>
    );
  }

  return (
    <Box>
      <Typography variant="h6" gutterBottom>
        {t('themes.usages.title', 'Usages')}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{mb: 1}}>
        {t(
          'themes.usages.description',
          'Resources that use this theme. A theme cannot be deleted while a resource uses it.',
        )}
      </Typography>
      {content}
    </Box>
  );
}
