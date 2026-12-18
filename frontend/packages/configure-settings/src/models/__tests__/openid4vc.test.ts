// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {buildOpenID4VCPayload, splitCertificates, toOpenID4VCDraft, validateOpenID4VCDraft, type OpenID4VCValue} from '../openid4vc';

const PEM_A = '-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----';
const PEM_B = '-----BEGIN CERTIFICATE-----\nBBB\n-----END CERTIFICATE-----';

const merged: OpenID4VCValue = {
  walletProviders: {trustedCertificates: [PEM_A]},
  keyAttestation: {requiredFor: ['pid'], keyStorage: ['iso_18045_high'], userAuthentication: [], maxAgeSeconds: 0},
  preAuthorizedCode: {
    codeTtlSeconds: 300,
    txCodeRequired: false,
    txCodeLength: 6,
    txCodeMaxAttempts: 3,
    txCodeDelivery: {
      channel: 'sms',
      sms: {senderId: 'sms-1', userAttribute: 'mobile_number', templateHandle: 'vc-pin'},
      email: {senderId: '', userAttribute: 'email', templateHandle: ''},
      requireVerifiedRecipient: true,
    },
  },
  statusList: {enabled: true, ttlSeconds: 300, minValiditySeconds: 86400},
  registrationCertificates: {issuerCertificate: 'a.b.c'},
  conformance: {defaultProfile: 'haip'},
};

describe('openid4vc model', () => {
  it('splits concatenated certificates into whole PEM blocks', () => {
    expect(splitCertificates(`${PEM_A}\n\n${PEM_B}\n`)).toEqual([PEM_A, PEM_B]);
    expect(splitCertificates('  ')).toEqual([]);
  });

  it('round-trips the effective value through the form', () => {
    expect(buildOpenID4VCPayload(toOpenID4VCDraft(merged))).toEqual(merged);
  });

  it('accepts a valid form', () => {
    expect(validateOpenID4VCDraft(toOpenID4VCDraft(merged))).toEqual({});
  });

  it('flags values outside the server bounds', () => {
    const errors = validateOpenID4VCDraft({
      ...toOpenID4VCDraft(merged),
      txCodeLength: '3',
      txCodeMaxAttempts: '11',
      codeTtl: '-5',
      statusListTtl: '0',
    });
    expect(errors).toMatchObject({
      txCodeLength: 'errors.txCodeLength',
      txCodeMaxAttempts: 'errors.txCodeMaxAttempts',
      codeTtl: 'errors.codeTtl',
      statusListTtl: 'errors.seconds',
    });
  });

  it('limits the code lifetime to 24 hours', () => {
    expect(validateOpenID4VCDraft({...toOpenID4VCDraft(merged), codeTtl: '86400'}).codeTtl).toBeUndefined();
    expect(validateOpenID4VCDraft({...toOpenID4VCDraft(merged), codeTtl: '86401'}).codeTtl).toBe('errors.codeTtl');
  });

  it('refuses required key attestations without a trusted wallet provider', () => {
    const errors = validateOpenID4VCDraft({...toOpenID4VCDraft(merged), certificates: ''});
    expect(errors.requiredFor).toBe('errors.requiredWithoutProvider');
  });

  it('requires the sender of the default channel and well-formed identifiers', () => {
    const errors = validateOpenID4VCDraft({
      ...toOpenID4VCDraft(merged),
      txCodeChannel: 'email',
      smsUserAttribute: 'mobile number',
      smsTemplateHandle: 'h'.repeat(129),
    });
    expect(errors).toMatchObject({
      emailSenderId: 'errors.senderRequired',
      smsUserAttribute: 'errors.identifier',
      smsTemplateHandle: 'errors.identifier',
    });
    expect(errors.smsSenderId).toBeUndefined();
  });

  it('reads a section without PIN delivery as the code returned to the backend', () => {
    const draft = toOpenID4VCDraft({
      ...merged,
      preAuthorizedCode: {...merged.preAuthorizedCode!, txCodeDelivery: undefined},
    });
    expect(draft.txCodeChannel).toBe('response');
    expect(draft.smsUserAttribute).toBe('mobile_number');
    expect(draft.emailUserAttribute).toBe('email');
    expect(buildOpenID4VCPayload(draft).preAuthorizedCode?.txCodeDelivery).toEqual({
      channel: 'response',
      sms: {senderId: '', userAttribute: 'mobile_number', templateHandle: ''},
      email: {senderId: '', userAttribute: 'email', templateHandle: ''},
      requireVerifiedRecipient: false,
    });
  });

  it('starts from safe defaults when the section is missing', () => {
    const draft = toOpenID4VCDraft(undefined);
    expect(draft.txCodeLength).toBe('6');
    expect(draft.txCodeChannel).toBe('response');
    expect(validateOpenID4VCDraft(draft)).toEqual({});
  });
});

describe('default conformance profile', () => {
  it('is OpenID until the settings name one', () => {
    expect(toOpenID4VCDraft(undefined).defaultConformance).toBe('openid');
    expect(buildOpenID4VCPayload(toOpenID4VCDraft(undefined)).conformance).toEqual({defaultProfile: 'openid'});
  });
});
