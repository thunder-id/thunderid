// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen} from '@thunderid/test-utils';
import {type ComponentProps, useState} from 'react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import ConnectionForm from '../ConnectionForm';

/**
 * ConnectionForm is controlled: edits only show up if the parent feeds them back through `values`,
 * as ConnectionCreateWizardPage and ConnectionDetailPage do. Tests that assert on what a field
 * displays after an edit render through this harness rather than static props.
 */
function ControlledConnectionForm({
  values: initialValues,
  onFieldChange,
  ...rest
}: ComponentProps<typeof ConnectionForm>): ReturnType<typeof ConnectionForm> {
  const [values, setValues] = useState(initialValues);
  return (
    <ConnectionForm
      {...rest}
      values={values}
      onFieldChange={(name, value) => {
        onFieldChange(name, value);
        setValues((prev) => ({...prev, [name]: value}));
      }}
    />
  );
}

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useToast: () => ({showToast: vi.fn()}),
}));

const mockAuthMethods: {type: string; displayName: string}[] = [];
const mockMetaState: {isError: boolean} = {isError: false};
vi.mock('../../api/useConnectionMeta', () => ({
  default: () =>
    mockMetaState.isError
      ? {data: undefined, isError: true}
      : {data: {authentication: {methods: mockAuthMethods}}, isError: false},
}));

function getConnectionField(id: string): HTMLElement {
  const field = document.getElementById(`connection-field-${id}`);
  if (!field) {
    throw new Error(`Expected connection field ${id} to exist`);
  }
  return field;
}

function isFieldMarkedRequired(id: string): boolean {
  const label = document.querySelector(`label[for="connection-field-${id}"]`);
  return Boolean(label?.querySelector('.MuiFormLabel-asterisk'));
}

describe('ConnectionForm', () => {
  const baseProps = {
    type: 'google' as const,
    mode: 'create' as const,
    values: {
      name: '',
      clientId: '',
      clientSecret: '',
      redirectUri: 'https://id.acme.io/oauth/callback/google',
      scopes: '',
    },
    secretReplacing: false,
    hasStoredSecret: false,
    vendorDisplayName: 'Google Login',
    onFieldChange: vi.fn(),
    onSecretReplacingChange: vi.fn(),
  };

  describe('authentication section', () => {
    beforeEach(() => {
      mockAuthMethods.splice(0, mockAuthMethods.length, {type: 'none', displayName: 'None'});
    });
    afterEach(() => {
      mockAuthMethods.splice(0, mockAuthMethods.length);
      mockMetaState.isError = false;
    });

    it('renders the authentication section inline by default', () => {
      render(<ConnectionForm {...baseProps} />);
      expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
    });

    // A failed metadata read is shown where the section would render, rather than the section
    // silently disappearing as if the vendor took no authentication.
    it('reports a failed metadata read in place of the authentication section', () => {
      mockMetaState.isError = true;
      render(<ConnectionForm {...baseProps} />);
      expect(screen.getByRole('alert')).toBeInTheDocument();
      expect(screen.queryByTestId('connection-authentication-section')).not.toBeInTheDocument();
    });

    it('renders the authentication section for an authentication endpoint without username or password fields', () => {
      const {container} = render(
        <ConnectionForm
          {...baseProps}
          type="authentication-endpoint"
          mode="edit"
          values={{name: 'Partner login', url: 'https://login.example.com/verify'}}
        />,
      );
      expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
      expect(container.querySelector('#connection-field-url')).toBeInTheDocument();
      expect(container.querySelector('#connection-field-username')).not.toBeInTheDocument();
      expect(container.querySelector('#connection-field-password')).not.toBeInTheDocument();
    });

    it('renders both URL fields and the authentication section for an Identity Provider (Custom)', () => {
      const {container} = render(
        <ConnectionForm
          {...baseProps}
          type="custom-identity-provider"
          mode="edit"
          values={{
            name: 'Partner IdP',
            initiateUrl: 'https://idp.example.com/initiate',
            url: 'https://idp.example.com/verify',
          }}
        />,
      );
      expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
      expect(container.querySelector('#connection-field-initiateUrl')).toBeInTheDocument();
      expect(container.querySelector('#connection-field-url')).toBeInTheDocument();
    });

    it('omits the authentication section when showAuthentication is false', () => {
      render(<ConnectionForm {...baseProps} showAuthentication={false} />);
      expect(screen.queryByTestId('connection-authentication-section')).not.toBeInTheDocument();
    });
  });

  it('shows field hints by default and replaces them with validation errors after blur', () => {
    render(<ConnectionForm {...baseProps} />);

    expect(screen.getByText('OAuth2 client identifier used for authentication.')).toBeInTheDocument();
    expect(screen.getByText('OAuth2 client secret issued by your identity provider.')).toBeInTheDocument();

    fireEvent.blur(getConnectionField('clientId'));

    expect(screen.getByText('This field is required.')).toBeInTheDocument();
    expect(screen.queryByText('OAuth2 client identifier used for authentication.')).not.toBeInTheDocument();
  });

  it('reports field edits through onFieldChange', () => {
    const onFieldChange = vi.fn();
    render(<ConnectionForm {...baseProps} onFieldChange={onFieldChange} />);

    fireEvent.change(getConnectionField('clientId'), {
      target: {value: 'my-client-id'},
    });

    expect(onFieldChange).toHaveBeenCalledWith('clientId', 'my-client-id');
  });

  it('shows HTTPS errors immediately for authenticated remote PDP endpoints', () => {
    render(
      <ConnectionForm
        {...baseProps}
        type="authzen-pdp"
        mode="edit"
        values={{
          name: 'PDP',
          endpoint: 'http://pdp.example.com/evaluation',
          batchEndpoint: 'http://pdp.example.com/evaluations',
          timeoutMs: '500',
          retryCount: '1',
          authenticationScheme: 'BEARER',
          bearerToken: '',
        }}
        vendorDisplayName="AuthZEN PDP"
      />,
    );

    expect(
      screen.getAllByText(
        'Use HTTPS for authenticated PDP endpoints. HTTP is allowed only for localhost and loopback IP addresses.',
      ),
    ).toHaveLength(2);
  });

  it('waits for interaction before flagging an empty required PDP endpoint', () => {
    render(
      <ConnectionForm
        {...baseProps}
        type="authzen-pdp"
        values={{name: 'PDP', endpoint: '', batchEndpoint: ''}}
        showAuthentication={false}
        vendorDisplayName="AuthZEN PDP"
      />,
    );

    expect(screen.queryByText('This field is required.')).not.toBeInTheDocument();

    fireEvent.blur(getConnectionField('endpoint'));

    expect(screen.getByText('This field is required.')).toBeInTheDocument();
  });

  it('does not render the redirect URI or scopes fields on create (moved to a create hint / edit view)', () => {
    render(<ConnectionForm {...baseProps} />);

    expect(document.getElementById('connection-field-redirectUri')).not.toBeInTheDocument();
    expect(document.getElementById('connection-field-scopes')).not.toBeInTheDocument();
  });

  it('renders the redirect URI as a read-only copy field and the scopes field on edit', () => {
    render(<ConnectionForm {...baseProps} mode="edit" hasStoredSecret />);

    const field = getConnectionField('redirectUri') as HTMLInputElement;
    expect(field).toHaveValue('https://id.acme.io/oauth/callback/google');
    expect(field).toHaveAttribute('readonly');
    expect(screen.getByTestId('connection-field-redirectUri-copy')).toBeInTheDocument();
    expect(screen.getByText('Add this exact URI to your Google Login OAuth client.')).toBeInTheDocument();
    expect(screen.getByText(/Space-separated scopes to request during sign-in\. Defaults to/)).toBeInTheDocument();
  });

  it('shows the GitHub scopes default instead of the OIDC scopes default', () => {
    render(
      <ConnectionForm {...baseProps} type="github" mode="edit" hasStoredSecret vendorDisplayName="GitHub Login" />,
    );

    expect(getConnectionField('scopes')).toHaveAttribute('placeholder', 'user:email');
    const helperText = document.getElementById('connection-field-scopes-helper-text');
    expect(helperText).toHaveTextContent(
      'Space-separated scopes to request during sign-in. Defaults to user:email if not set.',
    );
    expect(helperText).not.toHaveTextContent('openid email profile');
  });

  describe('OIDC create', () => {
    const oidcCreateProps = {
      ...baseProps,
      type: 'oidc' as const,
      values: {
        name: '',
        clientId: '',
        clientSecret: '',
        authorizationEndpoint: '',
        tokenEndpoint: '',
        redirectUri: 'https://id.acme.io/oauth/callback/oidc',
      },
    };

    it('renders only the required fields and no Federation section', () => {
      render(<ConnectionForm {...oidcCreateProps} />);

      expect(getConnectionField('clientId')).toBeInTheDocument();
      expect(getConnectionField('clientSecret')).toBeInTheDocument();
      expect(getConnectionField('authorizationEndpoint')).toBeInTheDocument();
      expect(getConnectionField('tokenEndpoint')).toBeInTheDocument();
      expect(document.getElementById('connection-field-userInfoEndpoint')).not.toBeInTheDocument();
      expect(document.getElementById('connection-field-issuer')).not.toBeInTheDocument();
      expect(document.getElementById('connection-field-jwksEndpoint')).not.toBeInTheDocument();
      expect(document.getElementById('connection-field-redirectUri')).not.toBeInTheDocument();
      expect(document.getElementById('connection-field-scopes')).not.toBeInTheDocument();
      expect(screen.queryByRole('switch', {name: 'Enable token exchange'})).not.toBeInTheDocument();
      expect(screen.queryByRole('heading', {name: 'Federation'})).not.toBeInTheDocument();
    });
  });

  describe('OIDC edit federation fields', () => {
    const oidcEditProps = {
      ...baseProps,
      type: 'oidc' as const,
      mode: 'edit' as const,
      hasStoredSecret: true,
      values: {
        name: '',
        clientId: '',
        clientSecret: '',
        authorizationEndpoint: '',
        tokenEndpoint: '',
        issuer: '',
        userInfoEndpoint: '',
        jwksEndpoint: '',
        redirectUri: 'https://id.acme.io/oauth/callback/oidc',
        scopes: '',
        tokenExchangeEnabled: 'false',
        trustedTokenAudience: '',
      },
    };

    it('renders the Federation section heading above the tokenExchangeEnabled field', () => {
      render(<ConnectionForm {...oidcEditProps} />);

      expect(screen.getByRole('heading', {name: 'Federation'})).toBeInTheDocument();
    });

    it('renders a switch for the tokenExchangeEnabled field', () => {
      render(<ConnectionForm {...oidcEditProps} />);

      const toggle = screen.getByRole('switch', {name: 'Enable token exchange'});
      expect(toggle).toBeInTheDocument();
      expect(toggle).not.toBeChecked();
    });

    it('names the product in the tokenExchangeEnabled hint', () => {
      render(<ConnectionForm {...oidcEditProps} />);

      expect(
        screen.getByText("Let backend services exchange this provider's tokens for ThunderID access tokens."),
      ).toBeInTheDocument();
    });

    it('reports the switch toggle through onFieldChange as a "true"/"false" string', () => {
      const onFieldChange = vi.fn();
      render(<ConnectionForm {...oidcEditProps} onFieldChange={onFieldChange} />);

      const toggle = screen.getByRole('switch', {name: 'Enable token exchange'});
      fireEvent.click(toggle);

      expect(onFieldChange).toHaveBeenCalledWith('tokenExchangeEnabled', 'true');
    });

    it('hides trustedTokenAudience when tokenExchangeEnabled is off', () => {
      render(<ConnectionForm {...oidcEditProps} />);

      expect(document.getElementById('connection-field-trustedTokenAudience')).not.toBeInTheDocument();
    });

    it('shows trustedTokenAudience when tokenExchangeEnabled is on', () => {
      render(<ConnectionForm {...oidcEditProps} values={{...oidcEditProps.values, tokenExchangeEnabled: 'true'}} />);

      expect(document.getElementById('connection-field-trustedTokenAudience')).toBeInTheDocument();
    });

    it('does not mark issuer/jwksEndpoint required when tokenExchangeEnabled is off', () => {
      render(<ConnectionForm {...oidcEditProps} />);

      expect(isFieldMarkedRequired('issuer')).toBe(false);
      expect(isFieldMarkedRequired('jwksEndpoint')).toBe(false);
    });

    it('marks issuer/jwksEndpoint required when tokenExchangeEnabled is on', () => {
      render(<ConnectionForm {...oidcEditProps} values={{...oidcEditProps.values, tokenExchangeEnabled: 'true'}} />);

      expect(isFieldMarkedRequired('issuer')).toBe(true);
      expect(isFieldMarkedRequired('jwksEndpoint')).toBe(true);
    });
  });

  describe('SMTP create', () => {
    it('marks transport security required, since the select always holds a value', () => {
      render(
        <ConnectionForm
          {...baseProps}
          type="email-smtp"
          vendorDisplayName="SMTP"
          values={{name: '', host: '', port: '587', fromAddress: '', fromName: '', tls: 'starttls'}}
        />,
      );

      expect(screen.getByTestId('connection-field-select-tls')).toHaveTextContent('STARTTLS');
      expect(isFieldMarkedRequired('tls')).toBe(true);
      expect(isFieldMarkedRequired('fromName')).toBe(false);
    });

    const smtpProps = {
      ...baseProps,
      type: 'email-smtp' as const,
      vendorDisplayName: 'SMTP',
      values: {name: '', host: '', port: '587', fromAddress: '', fromName: '', tls: 'starttls'},
    };

    it.each([
      {name: 'moves a default port', port: '587', tls: 'starttls', option: 'Implicit TLS (SMTPS)', expected: 465},
      {name: 'moves a default port', port: '465', tls: 'implicit', option: 'STARTTLS', expected: 587},
      {name: 'fills an empty port', port: '', tls: 'starttls', option: 'Implicit TLS (SMTPS)', expected: 465},
      {name: 'keeps a custom port', port: '2525', tls: 'starttls', option: 'Implicit TLS (SMTPS)', expected: 2525},
      {name: 'leaves the port on None', port: '465', tls: 'implicit', option: 'None', expected: 465},
    ])('$name on create: port $port with $option gives $expected', async ({port, tls, option, expected}) => {
      render(<ControlledConnectionForm {...smtpProps} values={{...smtpProps.values, port, tls}} />);

      fireEvent.mouseDown(getConnectionField('tls'));
      fireEvent.click(await screen.findByRole('option', {name: option}));

      expect(getConnectionField('port')).toHaveValue(expected);
    });

    it('follows each transport security choice in turn on create', async () => {
      render(<ControlledConnectionForm {...smtpProps} />);

      fireEvent.mouseDown(getConnectionField('tls'));
      fireEvent.click(await screen.findByRole('option', {name: 'Implicit TLS (SMTPS)'}));
      expect(getConnectionField('port')).toHaveValue(465);

      fireEvent.mouseDown(getConnectionField('tls'));
      fireEvent.click(await screen.findByRole('option', {name: 'STARTTLS'}));
      expect(getConnectionField('port')).toHaveValue(587);
    });

    it('keeps the port when the transport security changes on edit', async () => {
      render(<ControlledConnectionForm {...smtpProps} mode="edit" />);

      fireEvent.mouseDown(getConnectionField('tls'));
      fireEvent.click(await screen.findByRole('option', {name: 'Implicit TLS (SMTPS)'}));

      expect(getConnectionField('port')).toHaveValue(587);
    });
  });

  describe('SMS gateway create', () => {
    const smsGatewayProps = {
      ...baseProps,
      type: 'sms-gateway' as const,
      vendorDisplayName: 'SMS Gateway',
      values: {
        name: '',
        url: '',
        httpMethod: 'POST',
        contentType: 'JSON',
        smsHttpHeaders: '',
      },
    };

    it('renders the gateway fields, with the transport options as selects', () => {
      render(<ConnectionForm {...smsGatewayProps} />);

      expect(getConnectionField('url')).toBeInTheDocument();
      expect(screen.getByTestId('connection-field-smsHttpHeaders-rows')).toBeInTheDocument();
      expect(screen.getByTestId('connection-field-smsHttpHeaders-rows')).toBeInTheDocument();
      expect(screen.getByTestId('connection-field-select-httpMethod')).toHaveTextContent('POST');
      expect(screen.getByTestId('connection-field-select-contentType')).toHaveTextContent('JSON');
      expect(isFieldMarkedRequired('url')).toBe(true);
    });

    it('serializes general HTTP headers in the original string format', () => {
      const onFieldChange = vi.fn();
      render(<ControlledConnectionForm {...smsGatewayProps} onFieldChange={onFieldChange} />);
      fireEvent.change(getConnectionField('smsHttpHeaders-name-1'), {target: {value: 'X-Campaign'}});
      fireEvent.change(getConnectionField('smsHttpHeaders-value-1'), {target: {value: 'campaign-1'}});
      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'X-Campaign: campaign-1');
    });

    it('marks only the gateway URL required, leaving the defaulted transport fields unmarked', () => {
      render(<ConnectionForm {...smsGatewayProps} showNameField />);

      expect(isFieldMarkedRequired('name')).toBe(true);
      expect(isFieldMarkedRequired('url')).toBe(true);
      expect(isFieldMarkedRequired('httpMethod')).toBe(false);
      expect(isFieldMarkedRequired('contentType')).toBe(false);
      expect(isFieldMarkedRequired('smsHttpHeaders')).toBe(false);
    });

    it('reports a select change through onFieldChange', async () => {
      const onFieldChange = vi.fn();
      render(<ConnectionForm {...smsGatewayProps} onFieldChange={onFieldChange} />);

      fireEvent.mouseDown(getConnectionField('contentType'));
      fireEvent.click(await screen.findByRole('option', {name: 'FORM'}));

      expect(onFieldChange).toHaveBeenCalledWith('contentType', 'FORM');
    });

    it('renders one header row per stored pair, plus no blank row', () => {
      render(
        <ConnectionForm
          {...smsGatewayProps}
          values={{...smsGatewayProps.values, smsHttpHeaders: 'X-API-Key: abc123, Accept: application/json'}}
        />,
      );

      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('X-API-Key');
      expect(getConnectionField('smsHttpHeaders-value-1')).toHaveValue('abc123');
      expect(getConnectionField('smsHttpHeaders-value-1')).toHaveAttribute('type', 'text');
      expect(getConnectionField('smsHttpHeaders-name-2')).toHaveValue('Accept');
      expect(getConnectionField('smsHttpHeaders-value-2')).toHaveValue('application/json');
      expect(document.getElementById('connection-field-smsHttpHeaders-name-3')).not.toBeInTheDocument();
    });

    it('starts with a single blank row when no headers are stored', () => {
      render(<ConnectionForm {...smsGatewayProps} />);

      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('');
      expect(document.getElementById('connection-field-smsHttpHeaders-name-2')).not.toBeInTheDocument();
      expect(screen.getByTestId('connection-field-smsHttpHeaders-add')).toBeDisabled();
    });

    it('serializes edited rows into the stored comma-separated format', () => {
      const onFieldChange = vi.fn();
      render(<ControlledConnectionForm {...smsGatewayProps} onFieldChange={onFieldChange} />);

      fireEvent.change(getConnectionField('smsHttpHeaders-name-1'), {target: {value: 'X-API-Key'}});
      fireEvent.change(getConnectionField('smsHttpHeaders-value-1'), {target: {value: 'abc123'}});

      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'X-API-Key: abc123');

      fireEvent.click(screen.getByTestId('connection-field-smsHttpHeaders-add'));
      fireEvent.change(getConnectionField('smsHttpHeaders-name-2'), {target: {value: 'Accept'}});
      fireEvent.change(getConnectionField('smsHttpHeaders-value-2'), {target: {value: 'application/json'}});

      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'X-API-Key: abc123, Accept: application/json');
    });

    it('removes a header row and re-serializes without it', () => {
      const onFieldChange = vi.fn();
      render(
        <ControlledConnectionForm
          {...smsGatewayProps}
          values={{...smsGatewayProps.values, smsHttpHeaders: 'X-API-Key: abc123, Accept: application/json'}}
          onFieldChange={onFieldChange}
        />,
      );

      fireEvent.click(screen.getByTestId('connection-field-smsHttpHeaders-remove-1'));

      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'Accept: application/json');
      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('Accept');
    });

    it('keeps an incomplete header in form state until its value is entered', () => {
      const onFieldChange = vi.fn();
      render(<ControlledConnectionForm {...smsGatewayProps} onFieldChange={onFieldChange} />);

      fireEvent.change(getConnectionField('smsHttpHeaders-name-1'), {target: {value: 'Content-Type'}});
      fireEvent.change(getConnectionField('smsHttpHeaders-value-1'), {target: {value: 'application/json'}});
      fireEvent.click(screen.getByTestId('connection-field-smsHttpHeaders-add'));
      fireEvent.change(getConnectionField('smsHttpHeaders-name-2'), {target: {value: 'Accept'}});

      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'Content-Type: application/json, Accept: ');
      expect(getConnectionField('smsHttpHeaders-name-2')).toHaveValue('Accept');

      fireEvent.change(getConnectionField('smsHttpHeaders-value-2'), {target: {value: 'text/plain'}});

      expect(onFieldChange).toHaveBeenLastCalledWith(
        'smsHttpHeaders',
        'Content-Type: application/json, Accept: text/plain',
      );
    });

    it('re-derives rows when the value changes outside the editor, as the detail page Reset does', () => {
      const {rerender} = render(
        <ConnectionForm
          {...smsGatewayProps}
          values={{...smsGatewayProps.values, smsHttpHeaders: 'X-API-Key: abc123'}}
        />,
      );
      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('X-API-Key');

      rerender(<ConnectionForm {...smsGatewayProps} values={{...smsGatewayProps.values, smsHttpHeaders: ''}} />);

      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('');
      expect(document.getElementById('connection-field-smsHttpHeaders-name-2')).not.toBeInTheDocument();
    });

    it('strips characters the stored format cannot represent', () => {
      const onFieldChange = vi.fn();
      render(<ControlledConnectionForm {...smsGatewayProps} onFieldChange={onFieldChange} />);

      fireEvent.change(getConnectionField('smsHttpHeaders-name-1'), {target: {value: 'X-A:B,C'}});
      fireEvent.change(getConnectionField('smsHttpHeaders-value-1'), {target: {value: 'text/html, application/json'}});

      expect(getConnectionField('smsHttpHeaders-name-1')).toHaveValue('X-ABC');
      expect(onFieldChange).toHaveBeenLastCalledWith('smsHttpHeaders', 'X-ABC: text/html application/json');
    });
  });

  describe('HTTP endpoint headers', () => {
    const httpProps = {
      ...baseProps,
      type: 'http' as const,
      mode: 'edit' as const,
      hasStoredSecret: true,
      vendorDisplayName: 'Service Endpoint',
      values: {
        name: 'Risk Engine',
        url: 'https://risk.example.com/evaluate',
        timeoutMs: '10000',
        headers: JSON.stringify([{name: 'X-Tenant', value: 'acme'}]),
      },
    };

    it('keeps a stored header whose value is cleared and asks for the value, rather than deleting it', () => {
      const onFieldChange = vi.fn();
      render(<ControlledConnectionForm {...httpProps} onFieldChange={onFieldChange} />);

      fireEvent.change(getConnectionField('headers-value-1'), {target: {value: ''}});

      expect(onFieldChange).toHaveBeenLastCalledWith('headers', JSON.stringify([{name: 'X-Tenant', value: ''}]));
      expect(getConnectionField('headers-name-1')).toHaveValue('X-Tenant');
      expect(screen.getByText('Enter both a name and value for every header.')).toBeInTheDocument();
    });

    it('flags a value typed without a header name', () => {
      render(<ControlledConnectionForm {...httpProps} values={{...httpProps.values, headers: ''}} />);

      fireEvent.change(getConnectionField('headers-value-1'), {target: {value: 'acme'}});

      expect(screen.getByText('Enter both a name and value for every header.')).toBeInTheDocument();
    });

    it('refuses a header name that commonly carries a credential', () => {
      render(<ControlledConnectionForm {...httpProps} values={{...httpProps.values, headers: ''}} />);

      fireEvent.change(getConnectionField('headers-name-1'), {target: {value: 'x-api-key'}});
      fireEvent.change(getConnectionField('headers-value-1'), {target: {value: 'k'}});

      expect(screen.getByText(/Remove reserved headers such as/)).toBeInTheDocument();
    });
  });
});

describe('ConnectionForm credential issuer', () => {
  const props = {
    type: 'vc-issuer' as const,
    mode: 'create' as const,
    values: {
      name: 'National ID',
      description: '',
      credentialIssuer: '',
      subjectClaim: '',
      trustedCertificates: '[]',
    },
    secretReplacing: false,
    hasStoredSecret: false,
    vendorDisplayName: 'Credential issuer',
    showAuthentication: false,
    onFieldChange: vi.fn(),
    onSecretReplacingChange: vi.fn(),
  };

  it('adds a certificate row with a name and a PEM box, and removes it again', () => {
    const onFieldChange = vi.fn();
    render(<ControlledConnectionForm {...props} onFieldChange={onFieldChange} />);

    fireEvent.click(screen.getByRole('button', {name: 'Add certificate'}));
    expect(onFieldChange).toHaveBeenLastCalledWith('trustedCertificates', '[{"name":"","certificate":""}]');
    expect(screen.getByRole('textbox', {name: /Certificate \(PEM\)/})).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', {name: 'Remove certificate 1'}));
    expect(onFieldChange).toHaveBeenLastCalledWith('trustedCertificates', '[]');
  });

  it('shows a stored certificate by name only and locks the credential issuer on edit', () => {
    render(
      <ConnectionForm
        {...props}
        mode="edit"
        hasStoredSecret
        values={{
          ...props.values,
          credentialIssuer: 'https://issuer.example.gov',
          trustedCertificates: '[{"name":"primary"}]',
        }}
      />,
    );

    expect(screen.getByDisplayValue('primary')).toBeDisabled();
    expect(screen.getByRole('button', {name: 'Remove certificate primary'})).toBeInTheDocument();
    expect(screen.queryByRole('textbox', {name: /Certificate \(PEM\)/})).not.toBeInTheDocument();
    expect(getConnectionField('credentialIssuer')).toBeDisabled();
  });
});
