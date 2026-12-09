// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useTranslation} from 'react-i18next';
import type {Session} from '../models/session';
import describeUserAgent from '../utils/describeUserAgent';

/**
 * Names the device a session is on, such as "Chrome on macOS". A mobile SDK's session is named by its device
 * model alone. One without a model has no browser, so its first application stands in for the browser.
 *
 * @param session - The session to name, or none
 * @returns The device's name, or undefined without a session
 */
export default function useSessionDevice(session: Session | undefined): string | undefined {
  const {t} = useTranslation('sessions');
  if (!session) {
    return undefined;
  }
  const {browser, os, device: model} = describeUserAgent(session.userAgent);
  const client = browser ?? session.participants[0]?.appName;
  if (model) {
    return model;
  }
  if (client && os) {
    return t('device.browserOnOs', '{{browser}} on {{os}}', {browser: client, os});
  }
  return client ?? os ?? t('device.unknown', 'Unknown device');
}
