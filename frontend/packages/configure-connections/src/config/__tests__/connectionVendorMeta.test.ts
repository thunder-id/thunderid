// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {type ConnectionInstance, ConnectionTypes} from '../../models/connection';
import buildConnectionCards from '../../utils/buildConnectionCards';
import {CONNECTION_VENDOR_META, getAvailableConnectionCategories, VENDOR_META_BY_TYPE} from '../connectionVendorMeta';

const OIDC_FEDERATION: ConnectionInstance = {
  id: 'c1',
  name: 'Corp OIDC',
  type: 'oidc',
  categories: ['identity-provider'],
};

const TRUSTED_ISSUER: ConnectionInstance = {
  id: 'c2',
  name: 'Acme Issuer',
  type: 'oidc',
  categories: ['identity-provider'],
  idJagEnabled: true,
};

/** Categories offered as filter chips for the given instances, against the real vendor catalog. */
function categoriesFor(instances: ConnectionInstance[]): string[] {
  return getAvailableConnectionCategories(buildConnectionCards(instances, CONNECTION_VENDOR_META));
}

describe('getAvailableConnectionCategories', () => {
  it('offers only the categories with a branded tile when nothing is configured', () => {
    expect(categoriesFor([])).toEqual(['social-login', 'sms']);
  });

  it('offers enterprise and custom once an OIDC connection exists', () => {
    expect(categoriesFor([OIDC_FEDERATION])).toEqual(['social-login', 'enterprise', 'sms', 'custom']);
  });

  it('offers trusted-idp once a trusted issuer exists', () => {
    expect(categoriesFor([TRUSTED_ISSUER])).toEqual(['social-login', 'sms', 'trusted-idp', 'custom']);
  });

  it('never offers a category that no card belongs to', () => {
    const cards = buildConnectionCards([OIDC_FEDERATION, TRUSTED_ISSUER], CONNECTION_VENDOR_META);

    for (const category of getAvailableConnectionCategories(cards)) {
      expect(cards.some((card) => card.categories.includes(category))).toBe(true);
    }
  });
});

describe('VENDOR_META_BY_TYPE', () => {
  it('declares the detail-page capabilities supported by AuthZEN PDP connections', () => {
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.AUTHZEN_PDP]).toMatchObject({
      supportsAuthentication: true,
      supportsSubjectMapping: true,
      generalSettingsCardCopy: 'configuration',
    });
  });

  it('gives every connection that is not used to sign in its own delete description', () => {
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.SMTP]?.deleteDescriptionKey).toBe(
      'connections:detail.dangerZone.delete.emailDescription',
    );
    for (const type of [ConnectionTypes.TWILIO, ConnectionTypes.VONAGE, ConnectionTypes.SMS_GATEWAY]) {
      expect(VENDOR_META_BY_TYPE[type]?.deleteDescriptionKey).toBe(
        'connections:detail.dangerZone.delete.smsDescription',
      );
    }
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.AUTHZEN_PDP]?.deleteDescriptionKey).toBe(
      'connections:detail.dangerZone.delete.pdpDescription',
    );
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.HTTP]?.deleteDescriptionKey).toBe(
      'connections:detail.dangerZone.delete.httpDescription',
    );
    for (const type of [ConnectionTypes.GOOGLE, ConnectionTypes.GITHUB, ConnectionTypes.OIDC, ConnectionTypes.OAUTH]) {
      expect(VENDOR_META_BY_TYPE[type]?.deleteDescriptionKey).toBeUndefined();
    }
  });

  it('presents the HTTP endpoint as a custom connection that re-enters credentials on an origin change and lists its usages', () => {
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.HTTP]).toMatchObject({
      key: 'http',
      displayName: 'Service endpoint',
      descriptionKey: 'connections:vendor.http.description',
      categories: ['custom'],
      presentation: 'custom',
      reentersCredentials: {
        on: 'origin',
        alertKey: 'detail.authentication.originChanged',
        alertDefault: 'The URL origin changed. Enter the credentials again under Authentication before saving.',
      },
      showsUsages: true,
      generalSettingsCardCopy: 'configuration',
    });
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.HTTP]?.supportsAuthentication).toBeUndefined();
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.HTTP]?.supportsSubjectMapping).toBeUndefined();
  });

  it('asks for email provider credentials again when the SMTP server or the HTTP endpoint URL changes', () => {
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.SMTP]?.reentersCredentials).toEqual({
      on: 'smtp',
      alertKey: 'detail.authentication.smtpServerChanged',
      alertDefault:
        'The SMTP host, port, or username changed. Enter the password again under Authentication before saving.',
    });
    expect(VENDOR_META_BY_TYPE[ConnectionTypes.EMAIL_HTTP]?.reentersCredentials).toEqual({
      on: 'url',
      alertKey: 'detail.authentication.emailHttpUrlChanged',
      alertDefault:
        'The endpoint URL or username changed. Enter the credentials again under Authentication before saving.',
    });
  });

  it('renders each HTTP endpoint instance as its own custom card', () => {
    const cards = buildConnectionCards(
      [{id: 'h1', name: 'Risk Engine', type: 'http', categories: ['http']}],
      CONNECTION_VENDOR_META,
    );

    expect(cards.find((card) => card.id === 'http:h1')).toMatchObject({
      displayName: 'Risk Engine',
      categories: ['custom'],
      status: 'configured',
    });
  });
});
