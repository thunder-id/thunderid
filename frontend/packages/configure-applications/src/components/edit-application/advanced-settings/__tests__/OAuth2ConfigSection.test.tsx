// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import type {OAuth2Config} from '../../../../models/oauth';
import OAuth2ConfigSection from '../OAuth2ConfigSection';

const {mockT} = vi.hoisted(() => ({mockT: vi.fn((key: string) => key)}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: mockT,
  }),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useConfig: () => ({config: {brand: {product_name: 'Acme IAM'}}}),
}));

const {mockUseThunderID} = vi.hoisted(() => ({
  mockUseThunderID: vi.fn().mockReturnValue({
    discovery: {
      wellKnown: {
        grant_types_supported: [
          'authorization_code',
          'refresh_token',
          'client_credentials',
          'urn:openid:params:grant-type:ciba',
        ],
        response_types_supported: ['code', 'token'],
        token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
      },
    },
  }),
}));

vi.mock('@thunderid/react', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/react')>()),
  useThunderID: mockUseThunderID,
}));

describe('OAuth2ConfigSection', () => {
  describe('Rendering', () => {
    it('should return null when oauth2Config is not provided', () => {
      const {container} = render(<OAuth2ConfigSection />);

      expect(container.firstChild).toBeNull();
    });

    it('should return null when oauth2Config is undefined', () => {
      const {container} = render(<OAuth2ConfigSection oauth2Config={undefined} />);

      expect(container.firstChild).toBeNull();
    });

    it('should render OAuth2 config section with all elements', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'refresh_token'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.oauth2Config')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.oauth2Config.intro')).toBeInTheDocument();
    });
  });

  describe('Redirect URIs Required Marker', () => {
    const redirectUrisLabel = (): HTMLElement | null =>
      screen.getByText('applications:edit.general.redirectUris.title').closest('label');

    it('marks redirect URIs as required when the authorization code grant is enabled', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code'], redirectUris: []}}
        />,
      );

      expect(redirectUrisLabel()).toHaveTextContent('*');
    });

    it('does not mark redirect URIs as required without the authorization code grant', () => {
      render(<OAuth2ConfigSection oauth2Config={{grantTypes: ['client_credentials'], redirectUris: []}} />);

      expect(redirectUrisLabel()).not.toHaveTextContent('*');
    });

    it('names the configured product in the redirect URIs description', () => {
      mockT.mockClear();

      render(
        <OAuth2ConfigSection
          oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code'], redirectUris: []}}
        />,
      );

      expect(mockT).toHaveBeenCalledWith(
        'applications:edit.general.redirectUris.description',
        'Where {{productName}} sends users back after they sign in. Sign-in requests must use one of these URIs.',
        {productName: 'Acme IAM'},
      );
    });
  });

  describe('Grant Types Display', () => {
    it('should display all grant types as chips', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'refresh_token', 'client_credentials'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.grantTypes')).toBeInTheDocument();
      expect(screen.getByText('authorization_code')).toBeInTheDocument();
      expect(screen.getByText('refresh_token')).toBeInTheDocument();
      expect(screen.getByText('client_credentials')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.grantTypes.hint')).toBeInTheDocument();
    });

    it('should handle single grant type', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('authorization_code')).toBeInTheDocument();
      expect(screen.queryByText('refresh_token')).not.toBeInTheDocument();
    });

    it('should handle empty grant types array', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: [],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.grantTypes')).toBeInTheDocument();
      expect(screen.queryByText('authorization_code')).not.toBeInTheDocument();
      expect(screen.queryByText('refresh_token')).not.toBeInTheDocument();
    });
  });

  describe('Response Types Display', () => {
    it('should display all response types as chips', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code', 'token'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.responseTypes')).toBeInTheDocument();
      expect(screen.getByText('code')).toBeInTheDocument();
      expect(screen.getByText('token')).toBeInTheDocument();
    });

    it('should handle single response type', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('code')).toBeInTheDocument();
    });

    it('should handle empty response types array', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: [],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.responseTypes')).toBeInTheDocument();
    });
  });

  describe('Public Client Status', () => {
    it('should display public client as yes when true', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: true,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.publicClient')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.publicClient.public')).toBeInTheDocument();
    });

    it('should display public client as no when false', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.publicClient')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.publicClient.confidential')).toBeInTheDocument();
    });

    it('should handle undefined publicClient as false', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.publicClient')).toBeInTheDocument();
    });

    it('should disable the public client switch and explain why when the CIBA grant is selected', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByLabelText('applications:edit.advanced.labels.publicClient')).toBeDisabled();
      expect(screen.getByText('applications:edit.advanced.publicClient.incompatibleWithCiba')).toBeInTheDocument();
    });

    it('should keep the public client switch available with the authorization code grant only', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByLabelText('applications:edit.advanced.labels.publicClient')).toBeEnabled();
    });
  });

  describe('Confidential-only grants while the client is public', () => {
    const cibaLabel = /applications:edit\.advanced\.grantTypes\.labels\.ciba/;
    const base = {responseTypes: ['code'], pkceRequired: true};

    it('should not offer the CIBA grant to a public client, and say how to get it', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      const oauth2Config: OAuth2Config = {
        ...base,
        grantTypes: ['authorization_code'],
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      await user.click(document.getElementById('grant_types')!);

      const cibaOption = screen.getByRole('option', {name: cibaLabel});
      expect(cibaOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(cibaOption).getByText('applications:edit.advanced.grantTypes.cibaUnavailableForPublicClient'),
      ).toBeInTheDocument();
      expect(onOAuth2ConfigChange).not.toHaveBeenCalled();
    });

    it('should not offer the client credentials grant to a public client', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        ...base,
        grantTypes: ['authorization_code'],
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      const option = screen.getByRole('option', {name: /client_credentials/});
      expect(option).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(option).getByText('applications:edit.advanced.grantTypes.clientCredentialsUnavailableForPublicClient'),
      ).toBeInTheDocument();
    });

    it('should offer the CIBA grant once the client is confidential', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        ...base,
        grantTypes: ['authorization_code'],
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: cibaLabel})).not.toHaveAttribute('aria-disabled', 'true');
    });

    it('should keep a CIBA grant a stored public client already holds removable', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        ...base,
        grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: cibaLabel})).not.toHaveAttribute('aria-disabled', 'true');
    });
  });

  describe('Confidential-only grants on a public client template', () => {
    const cibaLabel = /applications:edit\.advanced\.grantTypes\.labels\.ciba/;
    const publicTemplateConstraints = {publicClient: {readOnly: true, value: true}};

    it('should not offer the CIBA grant, and say why, when the template fixes the client as public', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          oauth2Constraints={publicTemplateConstraints}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      await user.click(document.getElementById('grant_types')!);

      const cibaOption = screen.getByRole('option', {name: cibaLabel});
      expect(cibaOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(cibaOption).getByText('applications:edit.advanced.grantTypes.cibaUnavailableForPublicTemplate'),
      ).toBeInTheDocument();
    });

    it('should not offer the client credentials grant when the template fixes the client as public', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          oauth2Constraints={publicTemplateConstraints}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      await user.click(document.getElementById('grant_types')!);

      const clientCredentialsOption = screen.getByRole('option', {name: /client_credentials/});
      expect(clientCredentialsOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(clientCredentialsOption).getByText(
          'applications:edit.advanced.grantTypes.clientCredentialsUnavailableForPublicTemplate',
        ),
      ).toBeInTheDocument();
    });

    it('should offer the CIBA grant when the template does not fix the client as public', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: cibaLabel})).not.toHaveAttribute('aria-disabled', 'true');
      expect(
        screen.queryByText('applications:edit.advanced.grantTypes.cibaUnavailableForPublicTemplate'),
      ).not.toBeInTheDocument();
    });

    it('should offer the CIBA grant to a confidential client, even when the template pins the client as public', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          oauth2Constraints={publicTemplateConstraints}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: cibaLabel})).not.toHaveAttribute('aria-disabled', 'true');
      expect(
        screen.queryByText('applications:edit.advanced.grantTypes.cibaUnavailableForPublicTemplate'),
      ).not.toBeInTheDocument();
    });

    it('should keep a CIBA grant the client already holds removable', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          oauth2Constraints={publicTemplateConstraints}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: cibaLabel})).not.toHaveAttribute('aria-disabled', 'true');
    });
  });

  describe('PKCE Requirement Status', () => {
    it('should display PKCE as required when true', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.pkceRequired')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.pkce.enabled')).toBeInTheDocument();
    });

    it('should display PKCE as not required when false', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.pkceRequired')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.pkce.disabled')).toBeInTheDocument();
    });

    it('should handle undefined pkceRequired as false', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.pkceRequired')).toBeInTheDocument();
    });
  });

  describe('Layout and Styling', () => {
    it('should render grant type chips with correct styling', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      const chip = screen.getByText('authorization_code').closest('.MuiChip-root');
      expect(chip).toHaveClass('MuiChip-sizeSmall');
    });

    it('should render in a Stack with proper spacing', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      const {container} = render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      const stack = container.querySelector('.MuiStack-root');
      expect(stack).toBeInTheDocument();
    });
  });

  describe('Edge Cases', () => {
    it('should handle minimal OAuth2 config', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.oauth2Config')).toBeInTheDocument();
      expect(screen.getByText('authorization_code')).toBeInTheDocument();
      expect(screen.getByText('code')).toBeInTheDocument();
    });

    it('should handle multiple grant types correctly', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: [
          'authorization_code',
          'refresh_token',
          'client_credentials',
          'urn:ietf:params:oauth:grant-type:token-exchange',
        ],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('authorization_code')).toBeInTheDocument();
      expect(screen.getByText('refresh_token')).toBeInTheDocument();
      expect(screen.getByText('client_credentials')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.grantTypes.labels.tokenExchange')).toBeInTheDocument();
    });

    it('should render readable labels for URN grant types in the selected chips', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: [
          'urn:ietf:params:oauth:grant-type:token-exchange',
          'urn:ietf:params:oauth:grant-type:jwt-bearer',
          'urn:openid:params:grant-type:ciba',
        ],
        responseTypes: [],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.grantTypes.labels.tokenExchange')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.grantTypes.labels.jwtBearer')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.grantTypes.labels.ciba')).toBeInTheDocument();
      expect(screen.queryByText('urn:ietf:params:oauth:grant-type:token-exchange')).not.toBeInTheDocument();
      expect(screen.queryByText('urn:ietf:params:oauth:grant-type:jwt-bearer')).not.toBeInTheDocument();
    });
  });

  describe('Confidential-only grants and ID-JAG', () => {
    const tokenExchange = 'urn:ietf:params:oauth:grant-type:token-exchange';
    const jwtBearer = 'urn:ietf:params:oauth:grant-type:jwt-bearer';

    beforeEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: ['authorization_code', 'refresh_token', tokenExchange, jwtBearer],
            response_types_supported: ['code'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'none'],
          },
        },
      });
    });

    afterEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: [
              'authorization_code',
              'refresh_token',
              'client_credentials',
              'urn:openid:params:grant-type:ciba',
            ],
            response_types_supported: ['code', 'token'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
          },
        },
      });
    });

    // Only the ID-JAG block matters here, so the token config is asserted with just that populated.
    const idJagToken = (enabled: boolean): OAuth2Config['token'] =>
      ({idJag: {enabled, allowedAudiences: ['https://idp.example.com']}}) as unknown as OAuth2Config['token'];

    const idJagConfig = (overrides: Partial<OAuth2Config> = {}): OAuth2Config => ({
      grantTypes: ['authorization_code', tokenExchange],
      responseTypes: ['code'],
      pkceRequired: false,
      publicClient: false,
      tokenEndpointAuthMethod: 'client_secret_basic',
      token: idJagToken(true),
      ...overrides,
    });

    it('should lock the token exchange item with a reason while ID-JAG is on', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={idJagConfig()} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      const tokenExchangeOption = screen.getByRole('option', {
        name: /applications:edit\.advanced\.grantTypes\.labels\.tokenExchange/,
      });
      expect(tokenExchangeOption).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getByText('applications:edit.advanced.grantTypes.requiredByIdJag')).toBeInTheDocument();
    });

    it('should keep the token exchange item removable once ID-JAG is off', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();

      render(
        <OAuth2ConfigSection
          oauth2Config={idJagConfig({token: idJagToken(false)})}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.click(document.getElementById('grant_types')!);

      const tokenExchangeOption = screen.getByRole('option', {
        name: /applications:edit\.advanced\.grantTypes\.labels\.tokenExchange/,
      });
      expect(tokenExchangeOption).not.toHaveAttribute('aria-disabled', 'true');
      expect(screen.queryByText('applications:edit.advanced.grantTypes.requiredByIdJag')).not.toBeInTheDocument();

      await user.click(tokenExchangeOption);

      expect(onOAuth2ConfigChange).toHaveBeenCalledWith(expect.objectContaining({grantTypes: ['authorization_code']}));
    });

    it('should disable the public client switch with the ID-JAG caption while ID-JAG is on', () => {
      render(<OAuth2ConfigSection oauth2Config={idJagConfig()} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByLabelText('applications:edit.advanced.labels.publicClient')).toBeDisabled();
      expect(screen.getByText('applications:edit.advanced.publicClient.incompatibleWithIdJag')).toBeInTheDocument();
    });

    it('should disable the public client switch with the JWT bearer caption when the JWT bearer grant is selected', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', jwtBearer],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByLabelText('applications:edit.advanced.labels.publicClient')).toBeDisabled();
      expect(screen.getByText('applications:edit.advanced.publicClient.incompatibleWithJwtBearer')).toBeInTheDocument();
    });

    it('should disable the none auth method while ID-JAG is on', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={idJagConfig()} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('token_endpoint_auth_method')!);

      expect(screen.getByRole('option', {name: /^none/})).toHaveAttribute('aria-disabled', 'true');
    });

    it('should disable the none auth method when the JWT bearer grant is selected', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', jwtBearer],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('token_endpoint_auth_method')!);

      expect(screen.getByRole('option', {name: /^none/})).toHaveAttribute('aria-disabled', 'true');
    });

    it('should not offer the JWT bearer grant while the client is public, instead of switching it', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      await user.click(document.getElementById('grant_types')!);

      const jwtBearerOption = screen.getByRole('option', {name: /grantTypes\.labels\.jwtBearer/});
      expect(jwtBearerOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(jwtBearerOption).getByText('applications:edit.advanced.grantTypes.jwtBearerUnavailableForPublicClient'),
      ).toBeInTheDocument();
      expect(onOAuth2ConfigChange).not.toHaveBeenCalled();
    });
  });

  describe('Token Endpoint Auth Method', () => {
    it('should render the token endpoint auth method select with label', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.tokenEndpointAuthMethod')).toBeInTheDocument();
      expect(screen.getByText('client_secret_basic')).toBeInTheDocument();
    });

    it('should lock token endpoint auth method to none when publicClient is true', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: true,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      const select = document.getElementById('token_endpoint_auth_method')!;
      expect(select).toHaveAttribute('aria-disabled', 'true');
    });

    it('should call onOAuth2ConfigChange when token endpoint auth method is changed', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      const select = document.getElementById('token_endpoint_auth_method')!;
      await user.click(select);
      await user.click(screen.getByText('client_secret_post'));

      expect(onOAuth2ConfigChange).toHaveBeenCalled();
    });
  });

  describe('Reasons and display', () => {
    it('should say why none is unavailable while the CIBA grant is selected', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('token_endpoint_auth_method')!);

      const noneOption = screen.getByRole('option', {name: /^none/});
      expect(noneOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(noneOption).getByText('applications:edit.advanced.publicClient.incompatibleWithCiba'),
      ).toBeInTheDocument();
    });

    it('should not add a reason to the none option when it can be picked', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('token_endpoint_auth_method')!);

      expect(screen.getByRole('option', {name: 'none'})).not.toHaveAttribute('aria-disabled', 'true');
    });

    it('should say why refresh token is unavailable without a grant that issues one', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['client_credentials'],
        responseTypes: [],
        pkceRequired: false,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('grant_types')!);

      const refreshOption = screen.getByRole('option', {name: /refresh_token/});
      expect(refreshOption).toHaveAttribute('aria-disabled', 'true');
      expect(
        within(refreshOption).getByText('applications:edit.advanced.grantTypes.requiresTokenIssuingGrant'),
      ).toBeInTheDocument();
    });

    const publicTemplate = {
      publicClient: {readOnly: true, value: true},
      tokenEndpointAuthMethod: {readOnly: true, value: 'none'},
    };

    it('should show the template method while the client is still the kind the template fixes', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
        tokenEndpointAuthMethod: 'none',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} oauth2Constraints={publicTemplate} />);

      expect(screen.getByText('none')).toBeInTheDocument();
    });

    it('should show the stored method when the client no longer matches what the template fixes', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: false,
        tokenEndpointAuthMethod: 'client_secret_basic',
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} oauth2Constraints={publicTemplate} />);

      expect(screen.getByText('client_secret_basic')).toBeInTheDocument();
      expect(screen.queryByText('none')).not.toBeInTheDocument();
    });
  });

  describe('PAR Toggle', () => {
    it('should render the PAR toggle with correct label', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.requirePAR')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.par.hint')).toBeInTheDocument();
    });

    it('should render PAR toggle with requirePushedAuthorizationRequests true', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
        requirePushedAuthorizationRequests: true,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} />);

      expect(screen.getByText('applications:edit.advanced.labels.requirePAR')).toBeInTheDocument();
    });
  });

  describe('ACR Values', () => {
    const baseConfig: OAuth2Config = {
      grantTypes: ['authorization_code'],
      responseTypes: ['code'],
      pkceRequired: false,
      publicClient: false,
    };

    beforeEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: ['authorization_code', 'refresh_token', 'client_credentials'],
            response_types_supported: ['code', 'token'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
            acr_values_supported: ['urn:acr:loa1', 'urn:acr:loa2', 'urn:acr:loa3'],
          },
        },
      });
    });

    afterEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: [
              'authorization_code',
              'refresh_token',
              'client_credentials',
              'urn:openid:params:grant-type:ciba',
            ],
            response_types_supported: ['code', 'token'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
          },
        },
      });
    });

    it('should not render ACR values field when acr_values_supported is absent', () => {
      mockUseThunderID.mockReturnValue({discovery: null});

      render(<OAuth2ConfigSection oauth2Config={baseConfig} />);

      expect(screen.queryByText('applications:edit.advanced.labels.acrValues')).not.toBeInTheDocument();
    });

    it('should not render ACR values field when acr_values_supported is empty', () => {
      mockUseThunderID.mockReturnValue({
        discovery: {wellKnown: {acr_values_supported: []}},
      });

      render(<OAuth2ConfigSection oauth2Config={baseConfig} />);

      expect(screen.queryByText('applications:edit.advanced.labels.acrValues')).not.toBeInTheDocument();
    });

    it('should render ACR values field when acr_values_supported is present', () => {
      render(<OAuth2ConfigSection oauth2Config={baseConfig} />);

      expect(screen.getByText('applications:edit.advanced.labels.acrValues')).toBeInTheDocument();
      expect(screen.getByText('applications:edit.advanced.acrValues.hint')).toBeInTheDocument();
    });

    it('should display selected ACR values as chips', () => {
      render(<OAuth2ConfigSection oauth2Config={{...baseConfig, acrValues: ['urn:acr:loa1']}} />);

      expect(screen.getByText('urn:acr:loa1')).toBeInTheDocument();
    });

    it('should show placeholder text when no ACR values are selected', () => {
      render(<OAuth2ConfigSection oauth2Config={{...baseConfig, acrValues: []}} />);

      expect(screen.getByText('applications:edit.advanced.acrValues.placeholder')).toBeInTheDocument();
    });

    it('should render available ACR values in the dropdown when clicked', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={vi.fn()} />);

      await user.click(document.getElementById('acr_values')!);

      expect(screen.getByText('urn:acr:loa1')).toBeInTheDocument();
      expect(screen.getByText('urn:acr:loa2')).toBeInTheDocument();
      expect(screen.getByText('urn:acr:loa3')).toBeInTheDocument();
    });

    it('should call onOAuth2ConfigChange with acrValues when selection changes', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();

      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      await user.click(document.getElementById('acr_values')!);
      await user.click(screen.getByText('urn:acr:loa1'));

      expect(onOAuth2ConfigChange).toHaveBeenCalledWith(
        expect.objectContaining({acrValues: expect.any(Array) as unknown}),
      );
    });

    it('should disable the ACR values select when disabled prop is true', () => {
      render(<OAuth2ConfigSection oauth2Config={baseConfig} disabled />);

      expect(document.getElementById('acr_values')).toHaveAttribute('aria-disabled', 'true');
    });

    it('should display multiple selected ACR values as chips', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, acrValues: ['urn:acr:loa1', 'urn:acr:loa2', 'urn:acr:loa3']}}
        />,
      );

      expect(screen.getByText('urn:acr:loa1')).toBeInTheDocument();
      expect(screen.getByText('urn:acr:loa2')).toBeInTheDocument();
      expect(screen.getByText('urn:acr:loa3')).toBeInTheDocument();
    });
  });

  describe('Allowed Grant Types Limiting', () => {
    beforeEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: [
              'authorization_code',
              'refresh_token',
              'client_credentials',
              'implicit',
              'password',
            ],
            response_types_supported: ['code', 'token'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
          },
        },
      });
    });

    afterEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: [
              'authorization_code',
              'refresh_token',
              'client_credentials',
              'urn:openid:params:grant-type:ciba',
            ],
            response_types_supported: ['code', 'token'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
          },
        },
      });
    });

    it('should offer only the intersection of allowedGrantTypes and discovery grants when allowedGrantTypes is set', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          onOAuth2ConfigChange={vi.fn()}
          allowedGrantTypes={['authorization_code', 'refresh_token', 'client_credentials']}
        />,
      );

      const grantTypesSelect = document.getElementById('grant_types')!;
      await user.click(grantTypesSelect);

      expect(screen.getByText('refresh_token')).toBeInTheDocument();
      expect(screen.getByText('client_credentials')).toBeInTheDocument();
      expect(screen.queryByText('implicit')).not.toBeInTheDocument();
      expect(screen.queryByText('password')).not.toBeInTheDocument();
    });

    it('should offer all discovery grant types when allowedGrantTypes is not provided', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code'],
        responseTypes: ['code'],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      const grantTypesSelect = document.getElementById('grant_types')!;
      await user.click(grantTypesSelect);

      expect(screen.getByText('refresh_token')).toBeInTheDocument();
      expect(screen.getByText('client_credentials')).toBeInTheDocument();
      expect(screen.getByText('implicit')).toBeInTheDocument();
      expect(screen.getByText('password')).toBeInTheDocument();
    });
  });

  describe('Template-Locked PKCE (mcp-client constraints)', () => {
    it('should render the PKCE switch as locked and disabled when oauth2Constraints marks pkceRequired read-only', () => {
      const oauth2Config: OAuth2Config = {
        grantTypes: ['authorization_code', 'refresh_token'],
        responseTypes: ['code'],
        pkceRequired: true,
        publicClient: true,
      };

      render(
        <OAuth2ConfigSection
          oauth2Config={oauth2Config}
          onOAuth2ConfigChange={vi.fn()}
          oauth2Constraints={{pkceRequired: {readOnly: true, value: true}}}
        />,
      );

      const pkceSwitch = screen.getByLabelText('applications:edit.advanced.labels.pkceRequired');
      expect(pkceSwitch).toBeDisabled();
    });
  });

  describe('CIBA Grant Type', () => {
    it('renders the friendly label for the CIBA URN in the grant type picker', async () => {
      const user = userEvent.setup();
      const oauth2Config: OAuth2Config = {
        grantTypes: [],
        responseTypes: [],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);

      const grantTypesSelect = document.getElementById('grant_types')!;
      await user.click(grantTypesSelect);

      expect(screen.getByText('applications:edit.advanced.grantTypes.labels.ciba')).toBeInTheDocument();
    });

    it('calls onOAuth2ConfigChange with the raw CIBA URN when the CIBA option is selected', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      const oauth2Config: OAuth2Config = {
        grantTypes: [],
        responseTypes: [],
        pkceRequired: false,
        publicClient: false,
      };

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      const grantTypesSelect = document.getElementById('grant_types')!;
      await user.click(grantTypesSelect);
      await user.click(screen.getByText('applications:edit.advanced.grantTypes.labels.ciba'));

      expect(onOAuth2ConfigChange).toHaveBeenCalledWith(
        expect.objectContaining({
          grantTypes: expect.arrayContaining(['urn:openid:params:grant-type:ciba']) as unknown,
        }),
      );
    });
  });

  describe('Redirect URIs', () => {
    const baseConfig: OAuth2Config = {
      grantTypes: ['authorization_code'],
      responseTypes: ['code'],
      pkceRequired: false,
      publicClient: false,
    };

    it('should display existing redirect URIs', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{
            ...baseConfig,
            redirectUris: ['https://example.com/callback1', 'https://example.com/callback2'],
          }}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      expect(screen.getByDisplayValue('https://example.com/callback1')).toBeInTheDocument();
      expect(screen.getByDisplayValue('https://example.com/callback2')).toBeInTheDocument();
    });

    it('should show one empty row by default when there are no redirect URIs', () => {
      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByPlaceholderText('https://example.com/callback')).toBeInTheDocument();
    });

    it('should append a second row (not replace the placeholder) when Add is clicked on an empty list', async () => {
      const user = userEvent.setup();
      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={vi.fn()} />);

      const addButtons = screen.getAllByRole('button', {name: /applications:edit.general.redirectUris.addUri/i});
      await user.click(addButtons[0]);

      expect(screen.getAllByPlaceholderText('https://example.com/callback')).toHaveLength(2);
    });

    it('should remove a redirect URI when its delete button is clicked', async () => {
      const user = userEvent.setup();
      render(
        <OAuth2ConfigSection
          oauth2Config={{
            ...baseConfig,
            redirectUris: ['https://example.com/callback1', 'https://example.com/callback2'],
          }}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      const deleteButtons = screen.getAllByRole('button', {name: /delete/i});
      await user.click(deleteButtons[0]);

      expect(screen.queryByDisplayValue('https://example.com/callback1')).not.toBeInTheDocument();
      expect(screen.getByDisplayValue('https://example.com/callback2')).toBeInTheDocument();
    });

    it('should commit a redirect URI as it is typed, before the field is blurred', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.click(screen.getByRole('button', {name: /applications:edit.general.redirectUris.addUri/i}));
      const uriInputs = screen.getAllByPlaceholderText('https://example.com/callback');
      await user.type(uriInputs[uriInputs.length - 1], 'https://example.com/new');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        redirectUris: ['https://example.com/callback', 'https://example.com/new'],
      });
    });

    it('should report invalid while typing a malformed redirect URI and show the error on blur', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      const uriInput = screen.getByDisplayValue('https://example.com/callback');
      await user.clear(uriInput);
      await user.type(uriInput, 'not-a-valid-url');

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
      expect(screen.queryByText('applications:edit.general.redirectUris.error.invalid')).not.toBeInTheDocument();

      await user.tab();

      expect(screen.getByText('applications:edit.general.redirectUris.error.invalid')).toBeInTheDocument();
      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('should never put a malformed redirect URI into the draft', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.click(screen.getByRole('button', {name: /applications:edit.general.redirectUris.addUri/i}));
      const uriInputs = screen.getAllByPlaceholderText('https://example.com/callback');
      await user.type(uriInputs[uriInputs.length - 1], 'not-a-valid-url');

      expect(onOAuth2ConfigChange).not.toHaveBeenCalled();
    });

    it('should not report a stored redirect URI as invalid until it is edited', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback', 'http://localhost:*/cb']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      expect(onValidationChange).toHaveBeenLastCalledWith(false);

      await user.type(screen.getByDisplayValue('http://localhost:*/cb'), 'x');

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('should report a stored malformed URI pasted into a new row of either list', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback', 'http://localhost:*/cb']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );
      expect(onValidationChange).toHaveBeenLastCalledWith(false);

      fireEvent.change(screen.getByPlaceholderText('https://example.com/logged-out'), {
        target: {value: 'http://localhost:*/cb'},
      });

      expect(onValidationChange).toHaveBeenLastCalledWith(true);

      fireEvent.change(screen.getByPlaceholderText('https://example.com/logged-out'), {target: {value: ''}});
      expect(onValidationChange).toHaveBeenLastCalledWith(false);

      await user.click(screen.getByRole('button', {name: /applications:edit.general.redirectUris.addUri/i}));
      const redirectInputs = screen.getAllByPlaceholderText('https://example.com/callback');
      fireEvent.change(redirectInputs[redirectInputs.length - 1], {target: {value: 'http://localhost:*/cb'}});

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('should keep a stored malformed URI exempt after an earlier row is removed', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'http://localhost:*/cb']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      await user.click(screen.getAllByRole('button', {name: /delete/i})[0]);

      expect(screen.getByDisplayValue('http://localhost:*/cb')).toBeInTheDocument();
      expect(onValidationChange).toHaveBeenLastCalledWith(false);
    });

    it('should report unsaved input for a malformed URI that never reaches the draft', async () => {
      const user = userEvent.setup();
      const onUnsavedInputChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onUnsavedInputChange={onUnsavedInputChange}
        />,
      );
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(false);

      await user.click(screen.getByRole('button', {name: /applications:edit.general.redirectUris.addUri/i}));
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(false);

      const redirectInputs = screen.getAllByPlaceholderText('https://example.com/callback');
      fireEvent.change(redirectInputs[redirectInputs.length - 1], {target: {value: 'ht'}});
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(true);

      fireEvent.change(redirectInputs[redirectInputs.length - 1], {target: {value: ''}});
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(false);
    });

    it('should report unsaved input when a stored URI is edited into a malformed one, and not once restored', () => {
      const onUnsavedInputChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onUnsavedInputChange={onUnsavedInputChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://example.com/callback'), {target: {value: 'https//bad'}});
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(true);

      fireEvent.change(screen.getByDisplayValue('https//bad'), {target: {value: 'https://example.com/callback'}});
      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(false);
    });

    it('should report unsaved input for a post-logout URI', () => {
      const onUnsavedInputChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onUnsavedInputChange={onUnsavedInputChange}
        />,
      );

      fireEvent.change(screen.getByPlaceholderText('https://example.com/logged-out'), {target: {value: 'ht'}});

      expect(onUnsavedInputChange).toHaveBeenLastCalledWith(true);
    });

    it('should keep every row on screen while the draft omits the empty one', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['', 'https://example.com/a']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.type(screen.getByDisplayValue('https://example.com/a'), '1');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({redirectUris: ['https://example.com/a1']});
      expect(screen.getAllByPlaceholderText('https://example.com/callback')).toHaveLength(2);
      expect(screen.getByDisplayValue('https://example.com/a1')).toBeInTheDocument();
    });

    it('should keep earlier edits to other rows when a later row changes', () => {
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'https://b.example.com']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://a.example.com'), {target: {value: 'https://a2.example.com'}});
      fireEvent.change(screen.getByDisplayValue('https://b.example.com'), {target: {value: 'https://b2.example.com'}});

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        redirectUris: ['https://a2.example.com', 'https://b2.example.com'],
      });
      expect(screen.getByDisplayValue('https://a2.example.com')).toBeInTheDocument();
      expect(screen.getByDisplayValue('https://b2.example.com')).toBeInTheDocument();
    });

    it('should keep the last good URI of an unfinished row when another row changes', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'https://b.example.com']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://a.example.com'), {target: {value: 'not-a-valid-url'}});
      await user.type(screen.getByDisplayValue('https://b.example.com'), '2');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        redirectUris: ['https://a.example.com', 'https://b.example.com2'],
      });
    });

    it('should keep the last good URI of an unfinished row when another row is removed', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{
            ...baseConfig,
            redirectUris: ['https://a.example.com', 'https://b.example.com', 'https://c.example.com'],
          }}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://a.example.com'), {target: {value: 'not-a-valid-url'}});
      await user.click(screen.getAllByRole('button', {name: /delete/i})[2]);

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        redirectUris: ['https://a.example.com', 'https://b.example.com'],
      });
    });

    it('should still drop a URI that is explicitly removed, even when its row is unfinished', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'https://b.example.com']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://a.example.com'), {target: {value: 'not-a-valid-url'}});
      await user.click(screen.getAllByRole('button', {name: /delete/i})[0]);

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({redirectUris: ['https://b.example.com']});
    });

    it('should keep a stored URI that fails the format check when another row changes', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'http://localhost:*/cb']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.type(screen.getByDisplayValue('https://a.example.com'), '1');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        redirectUris: ['https://a.example.com1', 'http://localhost:*/cb'],
      });
    });

    it('should keep the last good post-logout URI of an unfinished row when another row changes', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{
            ...baseConfig,
            redirectUris: ['https://example.com/callback'],
            postLogoutRedirectUris: ['https://a.example.com/out', 'https://b.example.com/out'],
          }}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      fireEvent.change(screen.getByDisplayValue('https://a.example.com/out'), {target: {value: 'not-a-valid-url'}});
      await user.type(screen.getByDisplayValue('https://b.example.com/out'), '2');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        postLogoutRedirectUris: ['https://a.example.com/out', 'https://b.example.com/out2'],
      });
    });

    it('should drop a post-logout URI from the draft when its field is cleared', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      const input = screen.getByPlaceholderText('https://example.com/logged-out');
      await user.type(input, 'https://example.com/out');
      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({postLogoutRedirectUris: ['https://example.com/out']});

      await user.clear(input);

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({postLogoutRedirectUris: []});
    });

    it('should drop a redirect URI from the draft when its field is cleared', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://a.example.com', 'https://b.example.com']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      await user.clear(screen.getByDisplayValue('https://a.example.com'));

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({redirectUris: ['https://b.example.com']});
    });

    it('should report invalid while typing a malformed post-logout redirect URI', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      await user.type(screen.getByPlaceholderText('https://example.com/logged-out'), 'not-a-valid-url');

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('should not render redirect URI fields when showRedirectUris is false', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          showRedirectUris={false}
        />,
      );

      expect(screen.queryByDisplayValue('https://example.com/callback')).not.toBeInTheDocument();
    });

    it('should disable redirect URI inputs and buttons when disabled', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          disabled
        />,
      );

      expect(screen.getByDisplayValue('https://example.com/callback')).toBeDisabled();
      expect(screen.getByRole('button', {name: /applications:edit.general.redirectUris.addUri/i})).toBeDisabled();
    });

    it('should report validation errors via onValidationChange', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      const uriInput = screen.getByDisplayValue('https://example.com/callback');
      await user.clear(uriInput);
      await user.type(uriInput, 'not-a-valid-url');
      await user.tab();

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('should not report validation errors once showRedirectUris is false', () => {
      const onValidationChange = vi.fn();
      const {rerender} = render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['not-a-valid-url']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      rerender(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['not-a-valid-url']}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
          showRedirectUris={false}
        />,
      );

      expect(onValidationChange).toHaveBeenLastCalledWith(false);
    });
  });

  describe('Post-Logout Redirect URIs', () => {
    const baseConfig: OAuth2Config = {
      grantTypes: ['authorization_code'],
      responseTypes: ['code'],
      pkceRequired: false,
      publicClient: false,
    };

    it('should render existing post-logout redirect URIs', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, postLogoutRedirectUris: ['https://example.com/after-signout']}}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      expect(screen.getByDisplayValue('https://example.com/after-signout')).toBeInTheDocument();
    });

    it('should show one empty row by default when there are no post-logout redirect URIs', () => {
      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByPlaceholderText('https://example.com/logged-out')).toBeInTheDocument();
    });

    it('should commit postLogoutRedirectUris independently of redirectUris as it is typed', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, redirectUris: ['https://example.com/callback']}}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );

      const input = screen.getByPlaceholderText('https://example.com/logged-out');
      await user.type(input, 'https://example.com/after-signout');

      expect(onOAuth2ConfigChange).toHaveBeenLastCalledWith({
        postLogoutRedirectUris: ['https://example.com/after-signout'],
      });
    });

    it('does not error on an empty post-logout URI (it is optional)', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={baseConfig}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      const input = screen.getByPlaceholderText('https://example.com/logged-out');
      await user.click(input);
      await user.tab();

      expect(onValidationChange).toHaveBeenLastCalledWith(false);
    });
  });

  describe('Back-Channel Logout URI', () => {
    const baseConfig: OAuth2Config = {
      grantTypes: ['authorization_code'],
      responseTypes: ['code'],
      pkceRequired: false,
      publicClient: false,
    };
    const placeholder = 'https://example.com/backchannel-logout';

    it('commits backchannelLogoutUri on blur', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();
      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={onOAuth2ConfigChange} />);

      await user.type(screen.getByPlaceholderText(placeholder), 'https://example.com/bcl');
      await user.tab();

      expect(onOAuth2ConfigChange).toHaveBeenCalledWith({backchannelLogoutUri: 'https://example.com/bcl'});
    });

    it('reports a validation error for an http URI on a public client', () => {
      const onValidationChange = vi.fn();
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, publicClient: true, backchannelLogoutUri: 'http://example.com/bcl'}}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      expect(onValidationChange).toHaveBeenLastCalledWith(true);
    });

    it('stays visible when the redirect fields are hidden, as for an MCP client', () => {
      render(<OAuth2ConfigSection oauth2Config={baseConfig} onOAuth2ConfigChange={vi.fn()} showRedirectUris={false} />);

      expect(screen.getByPlaceholderText(placeholder)).toBeInTheDocument();
    });

    it('is hidden without a user-facing grant, where the client never joins a session', () => {
      render(
        <OAuth2ConfigSection
          oauth2Config={{...baseConfig, grantTypes: ['client_credentials'], responseTypes: []}}
          onOAuth2ConfigChange={vi.fn()}
        />,
      );

      expect(screen.queryByPlaceholderText(placeholder)).not.toBeInTheDocument();
    });

    it('reports no error once the section unmounts with an invalid value typed', async () => {
      const user = userEvent.setup();
      const onValidationChange = vi.fn();
      const {unmount} = render(
        <OAuth2ConfigSection
          oauth2Config={baseConfig}
          onOAuth2ConfigChange={vi.fn()}
          onValidationChange={onValidationChange}
        />,
      );

      await user.type(screen.getByPlaceholderText(placeholder), 'https://example.com/bcl#frag');
      await user.tab();
      await waitFor(() => expect(onValidationChange).toHaveBeenLastCalledWith(true));

      unmount();

      expect(onValidationChange).toHaveBeenLastCalledWith(false);
    });
  });

  describe('Metadata document clients', () => {
    const tokenExchange = 'urn:ietf:params:oauth:grant-type:token-exchange';
    const jwtBearer = 'urn:ietf:params:oauth:grant-type:jwt-bearer';
    const tokenExchangeLabel = /applications:edit\.advanced\.grantTypes\.labels\.tokenExchange/;
    const jwtBearerLabel = /applications:edit\.advanced\.grantTypes\.labels\.jwtBearer/;
    const defaultDiscovery = {
      discovery: {
        wellKnown: {
          grant_types_supported: [
            'authorization_code',
            'refresh_token',
            'client_credentials',
            'urn:openid:params:grant-type:ciba',
          ],
          response_types_supported: ['code', 'token'],
          token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post', 'none'],
        },
      },
    };

    beforeEach(() => {
      mockUseThunderID.mockReturnValue({
        discovery: {
          wellKnown: {
            grant_types_supported: [
              'authorization_code',
              'refresh_token',
              'client_credentials',
              'urn:openid:params:grant-type:ciba',
              tokenExchange,
              jwtBearer,
            ],
            response_types_supported: ['code'],
            token_endpoint_auth_methods_supported: ['client_secret_basic', 'private_key_jwt', 'none'],
          },
        },
      });
    });

    afterEach(() => {
      mockUseThunderID.mockReturnValue(defaultDiscovery);
    });

    const cimdConfig = (tokenEndpointAuthMethod: 'none' | 'private_key_jwt'): OAuth2Config => ({
      clientId: 'https://client.example.com/client.json',
      clientIdMetadataDocument: true,
      grantTypes: ['authorization_code', 'refresh_token'],
      responseTypes: ['code'],
      pkceRequired: true,
      publicClient: tokenEndpointAuthMethod === 'none',
      tokenEndpointAuthMethod,
    });

    it('should offer only the grants the document rules allow', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={cimdConfig('private_key_jwt')} onOAuth2ConfigChange={vi.fn()} />);
      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: tokenExchangeLabel})).toBeInTheDocument();
      expect(screen.getByRole('option', {name: jwtBearerLabel})).toBeInTheDocument();
      expect(screen.queryByRole('option', {name: /client_credentials/})).not.toBeInTheDocument();
      expect(
        screen.queryByRole('option', {name: /applications:edit\.advanced\.grantTypes\.labels\.ciba/}),
      ).not.toBeInTheDocument();
    });

    it('should keep the authorization code grant with a reason', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={cimdConfig('private_key_jwt')} onOAuth2ConfigChange={vi.fn()} />);
      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: /^authorization_code/})).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getByText('applications:edit.advanced.grantTypes.requiredByMetadataDocument')).toBeInTheDocument();
    });

    it('should disable the identity assertion grants with a reason on a public document client', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={cimdConfig('none')} onOAuth2ConfigChange={vi.fn()} />);
      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: tokenExchangeLabel})).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getByRole('option', {name: jwtBearerLabel})).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getAllByText('applications:edit.advanced.grantTypes.requiresPrivateKeyJwt')).toHaveLength(2);
    });

    it('should add the JWT bearer grant to a private key JWT document client without changing its authentication', async () => {
      const user = userEvent.setup();
      const onOAuth2ConfigChange = vi.fn();

      render(
        <OAuth2ConfigSection
          oauth2Config={cimdConfig('private_key_jwt')}
          onOAuth2ConfigChange={onOAuth2ConfigChange}
        />,
      );
      await user.click(document.getElementById('grant_types')!);
      await user.click(screen.getByRole('option', {name: jwtBearerLabel}));

      expect(onOAuth2ConfigChange).toHaveBeenCalledWith({
        grantTypes: ['authorization_code', 'refresh_token', jwtBearer],
      });
    });

    it('should tie the token exchange grant to identity assertions', async () => {
      const user = userEvent.setup();

      render(<OAuth2ConfigSection oauth2Config={cimdConfig('private_key_jwt')} onOAuth2ConfigChange={vi.fn()} />);
      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: tokenExchangeLabel})).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getByText('applications:edit.advanced.grantTypes.followsIdJag')).toBeInTheDocument();
    });

    it('should give the identity assertions lock as the reason while ID-JAG is on', async () => {
      const user = userEvent.setup();
      const oauth2Config = {
        ...cimdConfig('private_key_jwt'),
        grantTypes: ['authorization_code', tokenExchange],
        token: {idJag: {enabled: true, allowedAudiences: ['https://as.example.com']}},
      } as unknown as OAuth2Config;

      render(<OAuth2ConfigSection oauth2Config={oauth2Config} onOAuth2ConfigChange={vi.fn()} />);
      await user.click(document.getElementById('grant_types')!);

      expect(screen.getByRole('option', {name: tokenExchangeLabel})).toHaveAttribute('aria-disabled', 'true');
      expect(screen.getByText('applications:edit.advanced.grantTypes.requiredByIdJag')).toBeInTheDocument();
      expect(screen.queryByText('applications:edit.advanced.grantTypes.followsIdJag')).not.toBeInTheDocument();
    });

    it('should explain the grant limits below the picker', () => {
      render(<OAuth2ConfigSection oauth2Config={cimdConfig('none')} onOAuth2ConfigChange={vi.fn()} />);

      expect(screen.getByText('applications:edit.advanced.grantTypes.metadataDocumentHint')).toBeInTheDocument();
      expect(screen.queryByText('applications:edit.advanced.grantTypes.hint')).not.toBeInTheDocument();
    });

    it('should lock the authentication settings the document owns', () => {
      render(<OAuth2ConfigSection oauth2Config={cimdConfig('private_key_jwt')} onOAuth2ConfigChange={vi.fn()} />);

      expect(document.getElementById('token_endpoint_auth_method')).toHaveAttribute('aria-disabled', 'true');
      expect(
        screen.getByText('applications:edit.advanced.tokenEndpointAuthMethod.metadataDocumentLockedHint'),
      ).toBeInTheDocument();
      expect(screen.getByLabelText('applications:edit.advanced.labels.publicClient')).toBeDisabled();
      expect(screen.getByText('applications:edit.advanced.publicClient.setByMetadataDocument')).toBeInTheDocument();
      expect(screen.getByLabelText('applications:edit.advanced.labels.pkceRequired')).toBeDisabled();
      expect(screen.getByText('applications:edit.advanced.pkce.requiredForMetadataDocument')).toBeInTheDocument();
    });
  });
});
