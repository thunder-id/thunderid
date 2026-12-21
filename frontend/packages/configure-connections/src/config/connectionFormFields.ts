// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {KeyValueFormat} from '@thunderid/components';
import {EMAIL_REGEX} from '@thunderid/utils';
import {type ConnectionType, ConnectionTypes} from '../models/connection';

export type ConnectionFieldKind =
  | 'text'
  | 'number'
  | 'url'
  | 'secret'
  | 'scopes'
  | 'readonly-copy'
  | 'switch'
  | 'select'
  | 'key-value'
  | 'certificates';

/** Which form mode renders a field. Defaults to 'both' when unset. */
export type ConnectionFieldVisibility = 'create' | 'edit' | 'both';

/** One choice of a 'select' field. Values are sent to the API verbatim. */
export interface ConnectionFieldOption {
  value: string;
  label: string;
  /** Values other fields take when this option is chosen on create, unless the user set a custom value there. */
  fieldDefaults?: Record<string, string>;
}

export interface ConnectionFieldDef {
  /** Request payload property this field maps to. */
  name: string;
  /** Dot-separated response property path when it differs from {@link name}. */
  responsePath?: string;
  /** i18n key under the connections namespace. */
  labelKey: string;
  hintKey?: string;
  kind: ConnectionFieldKind;
  /** Required on create. Secret fields are required on create but optional (omit-to-keep) on edit. */
  required?: boolean;
  placeholder?: string;
  /** Choices of a 'select' field. */
  options?: ConnectionFieldOption[];
  /** i18n key for the add-row button of a 'key-value' field. */
  addLabelKey?: string;
  /** Wire format of a 'key-value' field: "Key: value, ..." text (default), or an array of {name, value}. */
  keyValueFormat?: KeyValueFormat;
  /** Names a 'key-value' field rejects, compared ignoring case. */
  reservedNames?: readonly string[];
  /** Rejects a 'key-value' field holding the same name twice, compared ignoring case. */
  uniqueNames?: boolean;
  /** Value prefilled on create (and used when the API returns none). */
  defaultValue?: string;
  /** Format the value must match (checked only when non-empty). Mirrors backend validation. */
  pattern?: RegExp;
  /** i18n key for the error shown when {@link pattern} does not match. */
  patternErrorKey?: string;
  /** i18n key for a group sub-heading rendered above this field. */
  section?: string;
  /** Renders only when the named switch field's value is truthy. */
  revealedBy?: string;
  /** Becomes required when the named switch field is truthy. */
  requiredWhen?: string;
  /** Becomes required when another field has the specified value. */
  requiredWhenValue?: {field: string; value: string};
  /** Requires HTTPS, except for loopback HTTP, when outbound authentication is configured. */
  requiresHttpsWhenAuthenticated?: boolean;
  /** With {@link requiresHttpsWhenAuthenticated}, rejects loopback HTTP too. */
  rejectsLoopbackHttp?: boolean;
  /** Rejects a 'url' field carrying a user name or password. */
  rejectsUserInfo?: boolean;
  /** Name of the 'url' field whose origin this one must share. */
  sameOriginAs?: string;
  /** Shows validation errors before the user interacts with the field. */
  showErrorImmediately?: boolean;
  /** Rendered read-only on edit: the value is set at creation and cannot change. */
  immutable?: boolean;
  /** Which form mode renders this field (default 'both'). Optional fields are edit-only to keep create simple. */
  visibility?: ConnectionFieldVisibility;
}

/** SMTP ports matching each transport security mode. */
const SMTP_STARTTLS_PORT = '587';
const SMTP_IMPLICIT_TLS_PORT = '465';

const NAME_FIELD = (placeholder: string): ConnectionFieldDef => ({
  name: 'name',
  labelKey: 'connections:form.fields.name.label',
  hintKey: 'connections:form.fields.name.hint',
  kind: 'text',
  required: true,
  placeholder,
});

/**
 * Headers an HTTP endpoint connection cannot set as plain headers: names that commonly carry
 * credentials, which belong under authentication, and names the HTTP client owns.
 */
const HTTP_ENDPOINT_RESERVED_HEADERS: readonly string[] = [
  'Authorization',
  'Proxy-Authorization',
  'Cookie',
  'X-Api-Key',
  'Api-Key',
  'X-Auth-Token',
  'X-Access-Token',
  'Host',
  'Content-Length',
  'Content-Type',
  'Transfer-Encoding',
  'Connection',
  'TE',
  'Trailer',
  'Upgrade',
  'Keep-Alive',
  'Expect',
];

const PROMPT_FIELD: ConnectionFieldDef = {
  name: 'prompt',
  labelKey: 'connections:form.fields.prompt.label',
  hintKey: 'connections:form.fields.prompt.hint',
  kind: 'text',
  placeholder: 'select_account',
  visibility: 'edit',
};

const oauthFields = (
  namePlaceholder: string,
  clientIdPlaceholder: string,
  scopesHintKey = 'connections:form.fields.scopes.hint',
  scopesPlaceholder = 'openid email profile',
): ConnectionFieldDef[] => [
  NAME_FIELD(namePlaceholder),
  {
    name: 'clientId',
    labelKey: 'connections:form.fields.clientId.label',
    hintKey: 'connections:form.fields.clientId.hint',
    kind: 'text',
    required: true,
    placeholder: clientIdPlaceholder,
  },
  {
    name: 'clientSecret',
    labelKey: 'connections:form.fields.clientSecret.label',
    hintKey: 'connections:form.fields.clientSecret.hint',
    kind: 'secret',
    required: true,
  },
  {
    name: 'redirectUri',
    labelKey: 'connections:form.fields.redirectUri.label',
    kind: 'readonly-copy',
    visibility: 'edit',
  },
  {
    name: 'scopes',
    labelKey: 'connections:form.fields.scopes.label',
    hintKey: scopesHintKey,
    kind: 'scopes',
    placeholder: scopesPlaceholder,
    visibility: 'edit',
  },
  PROMPT_FIELD,
];

const TOKEN_EXCHANGE_ENABLED_FIELD: ConnectionFieldDef = {
  name: 'tokenExchangeEnabled',
  labelKey: 'connections:form.fields.tokenExchangeEnabled.label',
  hintKey: 'connections:form.fields.tokenExchangeEnabled.hint',
  kind: 'switch',
  section: 'connections:form.sections.federation',
  visibility: 'edit',
};

const TRUSTED_TOKEN_AUDIENCE_FIELD: ConnectionFieldDef = {
  name: 'trustedTokenAudience',
  labelKey: 'connections:form.fields.trustedTokenAudience.label',
  hintKey: 'connections:form.fields.trustedTokenAudience.hint',
  kind: 'text',
  placeholder: 'my-external-client-id',
  revealedBy: 'tokenExchangeEnabled',
  visibility: 'edit',
};

/**
 * Ordered field definitions per connection type, driving the shared {@link ConnectionForm}
 * and its dynamically-built validation schema.
 */
const HTTP_AUTHENTICATION_FIELDS: ConnectionFieldDef[] = [
  {
    name: 'authenticationScheme',
    responsePath: 'authentication.type',
    labelKey: 'connections:form.fields.authScheme.label',
    kind: 'select',
    visibility: 'edit',
    defaultValue: 'NONE',
    options: [
      {value: 'NONE', label: 'None'},
      {value: 'BEARER', label: 'Bearer token'},
      {value: 'BASIC', label: 'Basic authentication'},
      {value: 'API_KEY', label: 'API key'},
    ],
  },
  {
    name: 'bearerToken',
    labelKey: 'connections:form.fields.bearerToken.label',
    kind: 'secret',
    visibility: 'edit',
    requiredWhenValue: {field: 'authenticationScheme', value: 'BEARER'},
  },
  {
    name: 'httpHeaders',
    labelKey: 'connections:form.fields.httpHeaders.label',
    hintKey: 'connections:form.fields.httpHeaders.hint',
    kind: 'key-value',
    visibility: 'edit',
    placeholder: 'X-Tenant-ID',
    addLabelKey: 'connections:form.fields.httpHeaders.add',
  },
  {
    name: 'basicUsername',
    responsePath: 'authentication.properties.username',
    labelKey: 'connections:form.fields.basicUsername.label',
    kind: 'text',
    visibility: 'edit',
    requiredWhenValue: {field: 'authenticationScheme', value: 'BASIC'},
  },
  {
    name: 'basicPassword',
    labelKey: 'connections:form.fields.basicPassword.label',
    kind: 'secret',
    visibility: 'edit',
    requiredWhenValue: {field: 'authenticationScheme', value: 'BASIC'},
  },
];

export const CONNECTION_FORM_FIELDS: Record<ConnectionType, ConnectionFieldDef[]> = {
  [ConnectionTypes.GOOGLE]: oauthFields('Google Workspace', '1234567890-abc.apps.googleusercontent.com'),
  [ConnectionTypes.GITHUB]: oauthFields(
    'GitHub OAuth',
    'Iv1.0123456789abcdef',
    'connections:form.fields.scopes.githubHint',
    'user:email',
  ),
  [ConnectionTypes.OIDC]: [
    NAME_FIELD('Acme Workforce OIDC'),
    {
      name: 'clientId',
      labelKey: 'connections:form.fields.clientId.label',
      hintKey: 'connections:form.fields.clientId.hint',
      kind: 'text',
      required: true,
      placeholder: 'acme-console',
    },
    {
      name: 'clientSecret',
      labelKey: 'connections:form.fields.clientSecret.label',
      hintKey: 'connections:form.fields.clientSecret.hint',
      kind: 'secret',
      required: true,
    },
    {
      name: 'authorizationEndpoint',
      labelKey: 'connections:form.fields.authorizationEndpoint.label',
      hintKey: 'connections:form.fields.authorizationEndpoint.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/authorize',
    },
    {
      name: 'tokenEndpoint',
      labelKey: 'connections:form.fields.tokenEndpoint.label',
      hintKey: 'connections:form.fields.tokenEndpoint.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/token',
    },
    {
      name: 'issuer',
      labelKey: 'connections:form.fields.issuer.label',
      hintKey: 'connections:form.fields.issuer.hint',
      kind: 'url',
      placeholder: 'https://idp.example.com',
      requiredWhen: 'tokenExchangeEnabled',
      visibility: 'edit',
    },
    {
      name: 'userInfoEndpoint',
      labelKey: 'connections:form.fields.userInfoEndpoint.label',
      hintKey: 'connections:form.fields.userInfoEndpoint.hint',
      kind: 'url',
      placeholder: 'https://idp.example.com/userinfo',
      visibility: 'edit',
    },
    {
      name: 'jwksEndpoint',
      labelKey: 'connections:form.fields.jwksEndpoint.label',
      hintKey: 'connections:form.fields.jwksEndpoint.hint',
      kind: 'url',
      placeholder: 'https://idp.example.com/.well-known/jwks.json',
      requiredWhen: 'tokenExchangeEnabled',
      visibility: 'edit',
    },
    {
      name: 'redirectUri',
      labelKey: 'connections:form.fields.redirectUri.label',
      kind: 'readonly-copy',
      visibility: 'edit',
    },
    {
      name: 'scopes',
      labelKey: 'connections:form.fields.scopes.label',
      hintKey: 'connections:form.fields.scopes.hint',
      kind: 'scopes',
      placeholder: 'openid email profile',
      visibility: 'edit',
    },
    PROMPT_FIELD,
    TOKEN_EXCHANGE_ENABLED_FIELD,
    TRUSTED_TOKEN_AUDIENCE_FIELD,
  ],
  [ConnectionTypes.OAUTH]: [
    NAME_FIELD('Acme OAuth2'),
    {
      name: 'clientId',
      labelKey: 'connections:form.fields.clientId.label',
      hintKey: 'connections:form.fields.clientId.hint',
      kind: 'text',
      required: true,
      placeholder: 'acme-console',
    },
    {
      name: 'clientSecret',
      labelKey: 'connections:form.fields.clientSecret.label',
      hintKey: 'connections:form.fields.clientSecret.hint',
      kind: 'secret',
      required: true,
    },
    {
      name: 'authorizationEndpoint',
      labelKey: 'connections:form.fields.authorizationEndpoint.label',
      hintKey: 'connections:form.fields.authorizationEndpoint.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/authorize',
    },
    {
      name: 'tokenEndpoint',
      labelKey: 'connections:form.fields.tokenEndpoint.label',
      hintKey: 'connections:form.fields.tokenEndpoint.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/token',
    },
    {
      name: 'userInfoEndpoint',
      labelKey: 'connections:form.fields.userProfileEndpoint.label',
      hintKey: 'connections:form.fields.userProfileEndpoint.hint',
      kind: 'url',
      placeholder: 'https://api.example.com/user',
    },
    {
      name: 'redirectUri',
      labelKey: 'connections:form.fields.redirectUri.label',
      kind: 'readonly-copy',
      visibility: 'edit',
    },
    {
      name: 'scopes',
      labelKey: 'connections:form.fields.scopes.label',
      hintKey: 'connections:form.fields.scopes.hint',
      kind: 'scopes',
      placeholder: 'read:user email',
      visibility: 'edit',
    },
    PROMPT_FIELD,
  ],
  [ConnectionTypes.TWILIO]: [
    NAME_FIELD('Twilio SMS'),
    {
      name: 'accountSid',
      labelKey: 'connections:form.fields.accountSid.label',
      hintKey: 'connections:form.fields.accountSid.hint',
      kind: 'text',
      required: true,
      placeholder: 'ACxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx',
      pattern: /^AC[0-9a-fA-F]{32}$/,
      patternErrorKey: 'connections:validation.accountSid',
    },
    {
      name: 'authToken',
      labelKey: 'connections:form.fields.authToken.label',
      hintKey: 'connections:form.fields.authToken.hint',
      kind: 'secret',
      required: true,
    },
    {
      name: 'senderId',
      labelKey: 'connections:form.fields.senderId.label',
      hintKey: 'connections:form.fields.senderId.hint',
      kind: 'text',
      required: true,
      placeholder: '+15005550006',
    },
  ],
  [ConnectionTypes.VONAGE]: [
    NAME_FIELD('Vonage SMS'),
    {
      name: 'apiKey',
      labelKey: 'connections:form.fields.apiKey.label',
      hintKey: 'connections:form.fields.apiKey.hint',
      kind: 'text',
      required: true,
      placeholder: 'a1b2c3d4',
    },
    {
      name: 'apiSecret',
      labelKey: 'connections:form.fields.apiSecret.label',
      hintKey: 'connections:form.fields.apiSecret.hint',
      kind: 'secret',
      required: true,
    },
    {
      name: 'senderId',
      labelKey: 'connections:form.fields.senderId.label',
      hintKey: 'connections:form.fields.senderId.hint',
      kind: 'text',
      required: true,
      placeholder: '+15005550006',
    },
  ],
  [ConnectionTypes.SMS_GATEWAY]: [
    NAME_FIELD('Custom SMS Sender'),
    {
      name: 'url',
      labelKey: 'connections:form.fields.smsGatewayUrl.label',
      hintKey: 'connections:form.fields.smsGatewayUrl.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://sms.example.com/send',
      requiresHttpsWhenAuthenticated: true,
    },
    {
      name: 'httpMethod',
      labelKey: 'connections:form.fields.httpMethod.label',
      hintKey: 'connections:form.fields.httpMethod.hint',
      kind: 'select',
      defaultValue: 'POST',
      options: [
        {value: 'POST', label: 'POST'},
        {value: 'GET', label: 'GET'},
      ],
    },
    {
      name: 'contentType',
      labelKey: 'connections:form.fields.contentType.label',
      hintKey: 'connections:form.fields.contentType.hint',
      kind: 'select',
      defaultValue: 'JSON',
      options: [
        {value: 'JSON', label: 'JSON'},
        {value: 'FORM', label: 'FORM'},
      ],
    },
    {
      name: 'smsHttpHeaders',
      labelKey: 'connections:form.fields.smsHttpHeaders.label',
      hintKey: 'connections:form.fields.smsHttpHeaders.hint',
      kind: 'key-value',
      placeholder: 'X-Campaign-ID',
      addLabelKey: 'connections:form.fields.smsHttpHeaders.add',
    },
    ...HTTP_AUTHENTICATION_FIELDS,
  ],
  [ConnectionTypes.AUTHZEN_PDP]: [
    NAME_FIELD('Production AuthZEN PDP'),
    {
      name: 'endpoint',
      labelKey: 'connections:form.fields.authzenEndpoint.label',
      kind: 'url',
      required: true,
      placeholder: 'https://pdp.example.com/access/v1/evaluation',
      requiresHttpsWhenAuthenticated: true,
      showErrorImmediately: true,
    },
    {
      name: 'batchEndpoint',
      labelKey: 'connections:form.fields.authzenBatchEndpoint.label',
      kind: 'url',
      placeholder: 'https://pdp.example.com/access/v1/evaluations',
      requiresHttpsWhenAuthenticated: true,
      showErrorImmediately: true,
    },
    {
      name: 'timeoutMs',
      labelKey: 'connections:form.fields.timeoutMs.label',
      hintKey: 'connections:form.fields.timeoutMs.hint',
      kind: 'number',
      visibility: 'edit',
      defaultValue: '1000',
      placeholder: '1000',
      pattern: /^[1-9]\d*$/,
      patternErrorKey: 'connections:validation.positiveInteger',
    },
    {
      name: 'retryCount',
      labelKey: 'connections:form.fields.retryCount.label',
      hintKey: 'connections:form.fields.retryCount.hint',
      kind: 'number',
      visibility: 'edit',
      defaultValue: '1',
      placeholder: '1',
      pattern: /^(0|[1-9]\d*)$/,
      patternErrorKey: 'connections:validation.nonNegativeInteger',
    },
    ...HTTP_AUTHENTICATION_FIELDS,
  ],
  [ConnectionTypes.HTTP]: [
    {
      ...NAME_FIELD('Risk Engine'),
      pattern: /^[\s\S]{1,255}$/u,
      patternErrorKey: 'connections:validation.httpEndpointNameLength',
    },
    {
      name: 'description',
      labelKey: 'connections:form.fields.httpEndpointDescription.label',
      hintKey: 'connections:form.fields.httpEndpointDescription.hint',
      kind: 'text',
      visibility: 'edit',
      pattern: /^[\s\S]{0,500}$/u,
      patternErrorKey: 'connections:validation.httpEndpointDescriptionLength',
    },
    {
      name: 'url',
      labelKey: 'connections:form.fields.httpEndpointUrl.label',
      hintKey: 'connections:form.fields.httpEndpointUrl.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://risk.example.com/evaluate',
      requiresHttpsWhenAuthenticated: true,
      rejectsLoopbackHttp: true,
      rejectsUserInfo: true,
      showErrorImmediately: true,
    },
    {
      name: 'timeoutMs',
      labelKey: 'connections:form.fields.httpEndpointTimeoutMs.label',
      hintKey: 'connections:form.fields.httpEndpointTimeoutMs.hint',
      kind: 'number',
      visibility: 'edit',
      defaultValue: '10000',
      placeholder: '10000',
      pattern: /^([1-9]\d{0,3}|1\d{4}|20000)$/,
      patternErrorKey: 'connections:validation.httpEndpointTimeoutRange',
    },
    {
      name: 'headers',
      labelKey: 'connections:form.fields.httpEndpointHeaders.label',
      hintKey: 'connections:form.fields.httpEndpointHeaders.hint',
      kind: 'key-value',
      keyValueFormat: 'pairs',
      reservedNames: HTTP_ENDPOINT_RESERVED_HEADERS,
      uniqueNames: true,
      visibility: 'edit',
      placeholder: 'X-Tenant',
      addLabelKey: 'connections:form.fields.httpEndpointHeaders.add',
      showErrorImmediately: true,
    },
  ],
  [ConnectionTypes.VC_ISSUER]: [
    NAME_FIELD('National ID issuer'),
    {
      name: 'description',
      labelKey: 'connections:form.fields.vcIssuerDescription.label',
      kind: 'text',
      pattern: /^[\s\S]{0,500}$/u,
      patternErrorKey: 'connections:validation.httpEndpointDescriptionLength',
    },
    {
      name: 'credentialIssuer',
      labelKey: 'connections:form.fields.credentialIssuer.label',
      hintKey: 'connections:form.fields.credentialIssuer.hint',
      kind: 'url',
      required: true,
      immutable: true,
      placeholder: 'https://issuer.example.gov',
      pattern: /^https:\/\//i,
      patternErrorKey: 'connections:validation.httpsUrl',
      showErrorImmediately: true,
    },
    {
      name: 'subjectClaim',
      labelKey: 'connections:form.fields.subjectClaim.label',
      hintKey: 'connections:form.fields.subjectClaim.hint',
      kind: 'text',
      required: true,
      placeholder: 'personal_administrative_number',
      pattern: /^[^:.]+(\.[^:.]+)*$/,
      patternErrorKey: 'connections:validation.subjectClaimPath',
      showErrorImmediately: true,
    },
    {
      name: 'trustedCertificates',
      labelKey: 'connections:form.fields.trustedCertificates.label',
      hintKey: 'connections:form.fields.trustedCertificates.hint',
      kind: 'certificates',
      required: true,
    },
  ],
  [ConnectionTypes.AUTHENTICATION_ENDPOINT]: [
    {
      ...NAME_FIELD('Partner sign-in service'),
      pattern: /^[\s\S]{1,255}$/u,
      patternErrorKey: 'connections:validation.httpEndpointNameLength',
    },
    {
      name: 'description',
      labelKey: 'connections:form.fields.httpEndpointDescription.label',
      hintKey: 'connections:form.fields.authEndpointDescription.hint',
      kind: 'text',
      visibility: 'edit',
      pattern: /^[\s\S]{0,500}$/u,
      patternErrorKey: 'connections:validation.httpEndpointDescriptionLength',
    },
    {
      name: 'url',
      labelKey: 'connections:form.fields.httpEndpointUrl.label',
      hintKey: 'connections:form.fields.authEndpointUrl.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://login.example.com/verify',
      requiresHttpsWhenAuthenticated: true,
      rejectsLoopbackHttp: true,
      rejectsUserInfo: true,
      showErrorImmediately: true,
    },
    {
      name: 'timeoutMs',
      labelKey: 'connections:form.fields.httpEndpointTimeoutMs.label',
      hintKey: 'connections:form.fields.httpEndpointTimeoutMs.hint',
      kind: 'number',
      visibility: 'edit',
      defaultValue: '10000',
      placeholder: '10000',
      pattern: /^([1-9]\d{0,3}|1\d{4}|20000)$/,
      patternErrorKey: 'connections:validation.httpEndpointTimeoutRange',
    },
  ],
  [ConnectionTypes.CUSTOM_IDENTITY_PROVIDER]: [
    {
      ...NAME_FIELD('Partner identity provider'),
      pattern: /^[\s\S]{1,255}$/u,
      patternErrorKey: 'connections:validation.httpEndpointNameLength',
    },
    {
      name: 'description',
      labelKey: 'connections:form.fields.httpEndpointDescription.label',
      hintKey: 'connections:form.fields.customIdentityProviderDescription.hint',
      kind: 'text',
      visibility: 'edit',
      pattern: /^[\s\S]{0,500}$/u,
      patternErrorKey: 'connections:validation.httpEndpointDescriptionLength',
    },
    {
      name: 'initiateUrl',
      labelKey: 'connections:form.fields.customIdentityProviderInitiateUrl.label',
      hintKey: 'connections:form.fields.customIdentityProviderInitiateUrl.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/initiate',
      requiresHttpsWhenAuthenticated: true,
      rejectsLoopbackHttp: true,
      rejectsUserInfo: true,
      showErrorImmediately: true,
    },
    {
      name: 'url',
      labelKey: 'connections:form.fields.customIdentityProviderUrl.label',
      hintKey: 'connections:form.fields.customIdentityProviderUrl.hint',
      kind: 'url',
      required: true,
      placeholder: 'https://idp.example.com/authenticate',
      requiresHttpsWhenAuthenticated: true,
      rejectsLoopbackHttp: true,
      rejectsUserInfo: true,
      sameOriginAs: 'initiateUrl',
      showErrorImmediately: true,
    },
    {
      name: 'timeoutMs',
      labelKey: 'connections:form.fields.httpEndpointTimeoutMs.label',
      hintKey: 'connections:form.fields.httpEndpointTimeoutMs.hint',
      kind: 'number',
      visibility: 'edit',
      defaultValue: '10000',
      placeholder: '10000',
      pattern: /^([1-9]\d{0,3}|1\d{4}|20000)$/,
      patternErrorKey: 'connections:validation.httpEndpointTimeoutRange',
    },
  ],
  [ConnectionTypes.SMTP]: [
    NAME_FIELD('Corp SMTP'),
    {
      name: 'host',
      labelKey: 'connections:form.fields.smtpHost.label',
      hintKey: 'connections:form.fields.smtpHost.hint',
      kind: 'text',
      required: true,
      placeholder: 'smtp.example.com',
    },
    {
      name: 'port',
      labelKey: 'connections:form.fields.smtpPort.label',
      hintKey: 'connections:form.fields.smtpPort.hint',
      kind: 'number',
      required: true,
      defaultValue: SMTP_STARTTLS_PORT,
      placeholder: SMTP_STARTTLS_PORT,
    },
    {
      name: 'fromAddress',
      labelKey: 'connections:form.fields.smtpFromAddress.label',
      hintKey: 'connections:form.fields.smtpFromAddress.hint',
      kind: 'text',
      required: true,
      placeholder: 'noreply@example.com',
      pattern: EMAIL_REGEX,
      patternErrorKey: 'connections:validation.emailAddress',
    },
    {
      name: 'fromName',
      labelKey: 'connections:form.fields.smtpFromName.label',
      hintKey: 'connections:form.fields.smtpFromName.hint',
      kind: 'text',
      placeholder: 'Acme Support',
    },
    {
      name: 'tls',
      labelKey: 'connections:form.fields.smtpTls.label',
      hintKey: 'connections:form.fields.smtpTls.hint',
      kind: 'select',
      required: true,
      defaultValue: 'starttls',
      options: [
        {value: 'starttls', label: 'STARTTLS', fieldDefaults: {port: SMTP_STARTTLS_PORT}},
        {value: 'implicit', label: 'Implicit TLS (SMTPS)', fieldDefaults: {port: SMTP_IMPLICIT_TLS_PORT}},
        {value: 'none', label: 'None'},
      ],
    },
  ],
};

/**
 * Field definitions rendered (and validated) for the given form mode. Fields hidden at create
 * are still passed to the payload mapper via {@link CONNECTION_FORM_FIELDS} directly, so derived
 * values (e.g. redirectUri) are still sent and empty optional values are still omitted.
 */
export function fieldsForMode(type: ConnectionType, mode: 'create' | 'edit'): ConnectionFieldDef[] {
  return CONNECTION_FORM_FIELDS[type].filter(
    (field) => (field.visibility ?? 'both') === 'both' || field.visibility === mode,
  );
}
