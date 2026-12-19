// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, Button} from '@wso2/oxygen-ui';
import {QRCodeSVG} from 'qrcode.react';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {FlowComponent} from '../../../models/flow';

/**
 * The light border the QR Code specification requires around a code, in modules. Scanners find a code by it,
 * so without it a code drawn on a dark page is not detected.
 */
const QR_CODE_QUIET_ZONE_MODULES = 4;

interface QrCodeAdapterProps {
  additionalData?: Record<string, unknown>;
  component: FlowComponent;
  resolve: (template: string | undefined) => string | undefined;
}

/**
 * Adapter component to render a QR code for the URI found under the component's `source` key in
 * `additionalData`, with a button that opens the URI on the same device. The button reads the component's
 * `label`, so each flow names the app it opens; without one it names a wallet, the first use of the element.
 */
export default function QrCodeAdapter({
  component,
  resolve,
  additionalData = {},
}: QrCodeAdapterProps): JSX.Element | null {
  const {t} = useTranslation();

  const sourceKey = (component as FlowComponent & {source?: string}).source;
  const rawValue = sourceKey && additionalData ? additionalData[sourceKey] : undefined;
  const uri = typeof rawValue === 'string' ? rawValue : '';

  if (!uri) {
    return null;
  }

  const label = component.label
    ? t(resolve(component.label) ?? component.label)
    : t('elements:display.qr_code.open_wallet', 'Open wallet on this device');

  return (
    <Box sx={{alignItems: 'center', display: 'flex', flexDirection: 'column', gap: 2, width: '100%'}}>
      <QRCodeSVG value={uri} size={220} marginSize={QR_CODE_QUIET_ZONE_MODULES} />
      <Button fullWidth variant="outlined" href={uri}>
        {label}
      </Button>
    </Box>
  );
}
