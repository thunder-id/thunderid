// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import {OAuth2GrantTypes} from '../../models/oauth';
import {getOAuth2ConfigIssues} from '../oauth2Issues';

describe('getOAuth2ConfigIssues', () => {
  const withFlow = {cibaFlowId: 'ciba-flow'};

  it.each([
    [OAuth2GrantTypes.CIBA, 'publicClientWithCiba'],
    [OAuth2GrantTypes.CLIENT_CREDENTIALS, 'publicClientWithClientCredentials'],
    [OAuth2GrantTypes.JWT_BEARER, 'publicClientWithJwtBearer'],
  ])('should name the rule a public client breaks by holding %s', (grant, issue) => {
    expect(
      getOAuth2ConfigIssues({publicClient: true, grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE, grant]}, withFlow),
    ).toEqual([issue]);
  });

  it('should read the none authentication method as a public client even when the flag is off', () => {
    expect(
      getOAuth2ConfigIssues(
        {publicClient: false, tokenEndpointAuthMethod: 'none', grantTypes: [OAuth2GrantTypes.CIBA]},
        withFlow,
      ),
    ).toEqual(['publicClientWithCiba']);
  });

  it('should list every broken rule, each once, in a stable order', () => {
    expect(
      getOAuth2ConfigIssues({
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
        grantTypes: [OAuth2GrantTypes.CIBA, OAuth2GrantTypes.JWT_BEARER, OAuth2GrantTypes.CLIENT_CREDENTIALS],
      }),
    ).toEqual([
      'publicClientWithClientCredentials',
      'publicClientWithJwtBearer',
      'publicClientWithCiba',
      'missingCibaFlow',
    ]);
  });

  it('should ask for a CIBA flow only while the CIBA grant is held and no flow is selected', () => {
    const confidential = {
      publicClient: false,
      grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE, OAuth2GrantTypes.CIBA],
    };

    expect(getOAuth2ConfigIssues(confidential)).toEqual(['missingCibaFlow']);
    expect(getOAuth2ConfigIssues(confidential, {cibaFlowId: ''})).toEqual(['missingCibaFlow']);
    expect(getOAuth2ConfigIssues(confidential, withFlow)).toEqual([]);
    expect(getOAuth2ConfigIssues({publicClient: false, grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE]})).toEqual([]);
  });

  it('should report nothing for a confidential client or an empty configuration', () => {
    expect(
      getOAuth2ConfigIssues(
        {
          publicClient: false,
          tokenEndpointAuthMethod: 'client_secret_basic',
          grantTypes: [OAuth2GrantTypes.CLIENT_CREDENTIALS, OAuth2GrantTypes.JWT_BEARER],
        },
        withFlow,
      ),
    ).toEqual([]);
    expect(getOAuth2ConfigIssues(undefined)).toEqual([]);
    expect(getOAuth2ConfigIssues({})).toEqual([]);
  });

  it('should leave a public client alone when it holds only grants a public client can use', () => {
    expect(
      getOAuth2ConfigIssues({
        publicClient: true,
        grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE, OAuth2GrantTypes.REFRESH_TOKEN],
      }),
    ).toEqual([]);
  });
});
