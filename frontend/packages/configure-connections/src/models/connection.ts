// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {OutboundAuthentication} from '@thunderid/components';
import type {ServerConfigLayers} from '@thunderid/utils';
import type {JSX} from 'react';

/**
 * Backend connection types served by the /connections API.
 */
export const ConnectionTypes = {
  GOOGLE: 'google',
  GITHUB: 'github',
  OIDC: 'oidc',
  OAUTH: 'oauth',
  TWILIO: 'twilio',
  VONAGE: 'vonage',
  SMS_GATEWAY: 'sms-gateway',
  AUTHZEN_PDP: 'authzen-pdp',
  SMTP: 'email-smtp',
  HTTP: 'http',
  VC_ISSUER: 'vc-issuer',
  AUTHENTICATION_ENDPOINT: 'authentication-endpoint',
  CUSTOM_IDENTITY_PROVIDER: 'custom-identity-provider',
} as const;

export type ConnectionType = (typeof ConnectionTypes)[keyof typeof ConnectionTypes];

/**
 * Presentation categories owned entirely by the frontend (drive filter chips + card tags).
 * `trusted-idp` is synthesized directly from connection instances (not a vendor catalog entry)
 * — see `buildConnectionCards`.
 */
export type ConnectionCategory =
  | 'social-login'
  | 'enterprise'
  | 'sms'
  | 'email'
  | 'identity-verification'
  | 'crm'
  | 'data-store'
  | 'authorization'
  | 'trusted-idp'
  | 'credential-issuer'
  | 'custom';

/**
 * Functional categories served by the backend /connections?category= filter.
 */
export const ConnectionInstanceCategories = {
  IDENTITY_PROVIDER: 'identity-provider',
  SMS_PROVIDER: 'sms-provider',
  AUTHORIZATION_PDP: 'authorization-pdp',
  EMAIL_PROVIDER: 'email-provider',
  HTTP: 'http',
  CREDENTIAL_ISSUER: 'credential-issuer',
} as const;

export type ConnectionInstanceCategory =
  (typeof ConnectionInstanceCategories)[keyof typeof ConnectionInstanceCategories];

/**
 * One entry of GET /connections — a configured connection instance.
 */
export interface ConnectionInstance {
  id: string;
  name: string;
  description?: string;
  type: ConnectionType;
  /** The organization unit the connection belongs to. */
  ouId?: string;
  /** False for a connection shared into the organization unit it is listed in, which that unit cannot change. */
  isOwnedByOU?: boolean;
  categories: ConnectionInstanceCategory[];
  /**
   * Present only for trust-only OIDC instances (trusted issuers); absent for plain federation
   * OIDC connections. See `buildConnectionCards`, which uses this to render trusted issuers as
   * their own card variant.
   */
  idJagEnabled?: boolean;
}

/**
 * A pagination link on a list response.
 */
export interface ConnectionListLink {
  href: string;
  rel: string;
}

/**
 * Paginated response of GET /connections.
 */
export interface ConnectionListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  connections: ConnectionInstance[];
  links: ConnectionListLink[];
}

/**
 * Resource types reported in a connection's usages.
 */
export const ConnectionUsageResourceTypes = {
  FLOW: 'flow',
  PRESENTATION_DEFINITION: 'presentationDefinition',
} as const;

/**
 * A single resource that references a connection (e.g. a flow that uses it).
 */
export interface ConnectionUsage {
  resourceType: string;
  id: string;
  displayName: string;
  behaviorOnDelete: 'fallback' | 'cascade' | 'restrict';
}

/**
 * Response for the connection usages endpoint (GET /connections/{type}/{id}/usages).
 * totalResults is null when usage data is unavailable; 0 means confirmed empty.
 */
export interface ConnectionUsagesResponse {
  totalResults: number | null;
  count: number;
  summary: Record<string, number> | null;
  usages: ConnectionUsage[];
}

/**
 * Lightweight configured instance (GET /connections/{type}).
 */
export interface ConnectionInstanceSummary {
  id: string;
  name: string;
  description?: string;
}

/**
 * Maps a single external IdP claim to a local user attribute. `externalAttribute` may be a
 * dot-notation path into a nested claim (e.g. "address.email").
 */
export interface AttributeMapping {
  externalAttribute: string;
  localAttribute: string;
}

/**
 * Resolves which local user type a federated identity maps to (selecting its attribute-mapping
 * profile). `default` is the fixed fallback type. When `externalAttribute` and `valueMapping` are set,
 * the type is derived from the value of that external attribute (`valueMapping` maps an external value
 * to a local user type), falling back to `default`.
 */
export interface UserTypeResolution {
  default: string;
  externalAttribute?: string;
  valueMapping?: Record<string, string>;
}

/**
 * Attribute mapping profile for a single local user type.
 */
export interface UserTypeAttributeMapping {
  userType: string;
  attributes: AttributeMapping[];
}

/**
 * Resolves a returning federated identity to an existing local account when its subject identifier
 * does not match an existing local subject. The listed external attributes are matched together (AND)
 * to identify a unique account.
 */
export interface AccountLinking {
  attributes: string[];
}

/**
 * A local role, group, or permission an authorization mapping value confers. For `role` and `group`,
 * `id` identifies the target directly. For `permission`, `resourceServerId` and `permission` together
 * identify it, since a permission only means something on a resource server.
 */
export type AuthorizationTargetType = 'role' | 'group' | 'permission';

export interface AuthorizationTarget {
  type: AuthorizationTargetType;
  id?: string;
  resourceServerId?: string;
  permission?: string;
}

/**
 * How an authorization rule compares the claim's resolved value against its configured `value`.
 * `equals`/`not_equals` are valid for a single-valued claim (a `string` mapping with no delimiter,
 * `number`, or `boolean`). The ordering operators (`greater_than`/`less_than`/`greater_than_or_equal`/
 * `less_than_or_equal`) are only valid when the mapping's `valueType` is `number`. `includes`/
 * `not_includes` are valid only for a multi-valued claim (`array`, or `string` with a delimiter set).
 */
export type AuthorizationOperator =
  | 'equals'
  | 'not_equals'
  | 'greater_than'
  | 'less_than'
  | 'greater_than_or_equal'
  | 'less_than_or_equal'
  | 'includes'
  | 'not_includes';

/** The declared type of a claim's value, used to decide which operators are valid and how the
 * configured rule value is compared. Defaults to `string` when omitted. */
export type AuthorizationValueType = 'string' | 'number' | 'boolean' | 'array';

/**
 * A single rule within an authorization mapping: if any one of the claim's resolved values satisfies
 * `operator` against `value`, the rule's `targets` are granted.
 */
export interface AuthorizationRule {
  operator: AuthorizationOperator;
  value: string;
  targets: AuthorizationTarget[];
}

/**
 * Maps values of a single external claim to local roles, groups, or permissions. `claim` is the
 * source claim, which may be a dot-notation path into a nested claim. A claim value that is a list
 * contributes each element; a string value splits on `delimiter` when one is configured, otherwise it
 * is a single value. A rule matches when any one of the claim's resolved values satisfies it; every
 * matched rule contributes to the union of what it maps to, and an unmatched value confers nothing.
 * `delimiter` is only meaningful when `valueType` is `string` (or unset).
 */
export interface AuthorizationRuleMapping {
  claim: string;
  valueType?: AuthorizationValueType;
  delimiter?: string;
  values: AuthorizationRule[];
}

/**
 * Feeds every value of a single external claim directly onto local roles, groups, or permissions of
 * `targetType`, using each value as the name (or permission string) to look up, rather than an
 * explicit per-value rule table. A value with no unambiguous match (none, or more than one, since role
 * and group names are only unique within an organization unit) confers nothing. `resourceServerId` is
 * required when `targetType` is `permission`, and not allowed otherwise.
 */
export interface AuthorizationDirectMapping {
  claim: string;
  delimiter?: string;
  targetType: AuthorizationTargetType;
  resourceServerId?: string;
}

/**
 * A connection's authorization mapping configuration: explicit value-to-target rules, direct
 * name-based lookups, or both together, in which case their resolved targets union.
 */
export interface AuthorizationMapping {
  rules?: AuthorizationRuleMapping[];
  direct?: AuthorizationDirectMapping[];
}

/**
 * External-to-local attribute mapping configuration for an authentication provider.
 */
export interface AttributeConfiguration {
  userTypeResolution: UserTypeResolution;
  userTypeAttributeMappings?: UserTypeAttributeMapping[];
  accountLinking?: AccountLinking;
  authorizationMapping?: AuthorizationMapping;
  sync?: SyncConfiguration;
}

/**
 * How a federated sign-in keeps the local account in line with the provider.
 */
export type SyncMode = 'no_sync' | 'session_only' | 'override_received' | 'override_all';

/**
 * A connection's sync modes. An unset mode takes its server default.
 */
export interface SyncConfiguration {
  attributes?: Exclude<SyncMode, 'override_all'>;
  groupsAndRoles?: Exclude<SyncMode, 'override_received'>;
}

/**
 * Request payload shared by google/github connections.
 */
export interface OAuthConnectionRequest {
  name: string;
  description?: string;
  clientId: string;
  /** Write-only. Omit to keep the stored value on update; required when creating. */
  clientSecret?: string;
  redirectUri: string;
  scopes?: string[];
  prompt?: string;
  /** External-to-local attribute mapping (authentication providers only). */
  attributeConfiguration?: AttributeConfiguration;
}

/**
 * Request payload for oidc connections — adds endpoint configuration.
 */
export interface OIDCConnectionRequest extends OAuthConnectionRequest {
  authorizationEndpoint: string;
  tokenEndpoint: string;
  userInfoEndpoint?: string;
  jwksEndpoint?: string;
  issuer?: string;
  tokenExchangeEnabled?: boolean;
  trustedTokenAudience?: string;
  /** Whether this connection is exposed as an ID-JAG issuer. Managed by the Trusted Issuers feature. */
  idJagEnabled?: boolean;
}

/**
 * Request payload for a Twilio SMS connection.
 */
export interface TwilioConnectionRequest {
  name: string;
  description?: string;
  accountSid: string;
  /** Write-only. Omit to keep the stored value on update; required when creating. */
  authToken?: string;
  senderId: string;
}

/**
 * Request payload for generic OAuth 2 connections — no OpenID Connect discovery and no id_token, so
 * user attributes come from the provider's own profile API (userInfoEndpoint). It is optional:
 * providers without one carry the subject in a JWT access token.
 */
export interface OAuth2ConnectionRequest extends OAuthConnectionRequest {
  authorizationEndpoint: string;
  tokenEndpoint: string;
  userInfoEndpoint?: string;
}

/**
 * Request payload for a Vonage SMS connection.
 */
export interface VonageConnectionRequest {
  name: string;
  description?: string;
  apiKey: string;
  /** Write-only. Omit to keep the stored value on update; required when creating. */
  apiSecret?: string;
  senderId: string;
}

/**
 * How ThunderID authenticates itself on an outbound call. The fields each method takes come from
 * GET /connections/meta.
 */
export type OutboundAuthConfig = OutboundAuthentication;

/**
 * Request payload for an SMTP email connection.
 */
export interface SMTPConnectionRequest {
  name: string;
  description?: string;
  host: string;
  port: number;
  fromAddress: string;
  /** Display name shown beside the address in the From header. Omit for the bare address. */
  fromName?: string;
  /** Defaults to starttls when omitted. `none` cannot carry credentials. */
  tls?: 'none' | 'starttls' | 'implicit';
  /** Omit to send no credentials. */
  authentication?: OutboundAuthConfig;
}

/**
 * Request payload for a generic HTTP SMS gateway connection — a webhook ThunderID calls to
 * deliver the message, for SMS providers without a dedicated vendor integration.
 */
export interface SMSGatewayConnectionRequest {
  name: string;
  description?: string;
  /** The HTTP endpoint called to send an SMS. */
  url: string;
  httpMethod: string;
  contentType: string;
  httpHeaders?: string;
  /** Omit to send no credentials. A method other than `none` requires an HTTPS URL. */
  authentication?: OutboundAuthConfig;
}

export interface AuthZENPDPConnectionRequest {
  name: string;
  description?: string;
  endpoint: string;
  batchEndpoint?: string;
  timeoutMs?: number;
  retryCount?: number;
  authentication?: OutboundAuthConfig;
  subjectAttributeMappings?: AuthZENPDPSubjectAttributeMapping[];
}

export type {OutboundAuthentication};
export type OutboundAuthenticationResponse = OutboundAuthConfig;

/**
 * Request payload for an HTTP endpoint connection, a service that flow steps call.
 */
export interface HTTPConnectionRequest {
  name: string;
  description?: string;
  /** Must be https when authentication is set. */
  url: string;
  /** 1 to 20000. Omit for the 10000 default. */
  timeoutMs?: number;
  /** Plain headers sent with every request. A PUT replaces the whole list. */
  headers?: HTTPHeader[];
  /** Omit to send no credentials. A method other than `none` requires an https URL. */
  authentication?: OutboundAuthConfig;
}

/**
 * A trusted certificate of a credential issuer. The server never returns the PEM, so a stored
 * certificate carries its name only. On update, an entry sent without `certificate` keeps the
 * stored certificate of that name.
 */
export interface TrustedCertificate {
  name: string;
  /** PEM. Write-only: present only on a certificate being added. */
  certificate?: string;
}

/**
 * Request payload for a credential issuer connection: an issuer of verifiable credentials that
 * wallet holders present, trusted by its certificates.
 */
export interface VCIssuerConnectionRequest {
  name: string;
  description?: string;
  /** The issuer's identifier (an https URL). It cannot change after creation. */
  credentialIssuer: string;
  trustedCertificates: TrustedCertificate[];
  /** The credential claim identifying the holder. It cannot contain a colon. */
  subjectClaim: string;
  attributeConfiguration?: AttributeConfiguration;
}

/**
 * Request payload for an authentication endpoint connection: an organization's own service that
 * authenticates the user, with the mapping and account linking of a federated connection.
 */
export interface AuthenticationEndpointConnectionRequest {
  name: string;
  description?: string;
  /** Must be https when authentication is set. */
  url: string;
  /** 1 to 20000. Omit for the 10000 default. */
  timeoutMs?: number;
  /** Omit to send no credentials. A method other than `none` requires an https URL. */
  authentication?: OutboundAuthConfig;
  attributeConfiguration?: AttributeConfiguration;
}

/**
 * Request payload for an Identity Provider (Custom) connection: an organization's own service that starts a
 * sign-in at one URL and confirms the result at another. Both URLs share one origin.
 */
export interface CustomIdentityProviderConnectionRequest {
  name: string;
  description?: string;
  /** Where the sign-in starts. Must be https when authentication is set. */
  initiateUrl: string;
  /** Where the result is confirmed. Must share the origin of the initiate URL. */
  url: string;
  /** 1 to 20000. Omit for the 10000 default. */
  timeoutMs?: number;
  /** Omit to send no credentials. A method other than `none` requires an https URL. */
  authentication?: OutboundAuthConfig;
  attributeConfiguration?: AttributeConfiguration;
}

export interface HTTPHeader {
  name: string;
  value: string;
}

export interface AuthZENPDPSubjectAttributeMapping {
  entityType: string;
  attributes: AuthZENPDPSubjectAttribute[];
}

export interface AuthZENPDPSubjectAttribute {
  attribute: string;
  pdpAttribute?: string;
}

export interface SubjectMappingValues {
  subjectAttributeMappings?: AuthZENPDPSubjectAttributeMapping[];
}

export type ConnectionRequest =
  | OAuthConnectionRequest
  | OIDCConnectionRequest
  | OAuth2ConnectionRequest
  | TwilioConnectionRequest
  | VonageConnectionRequest
  | SMSGatewayConnectionRequest
  | AuthZENPDPConnectionRequest
  | SMTPConnectionRequest
  | HTTPConnectionRequest
  | VCIssuerConnectionRequest
  | AuthenticationEndpointConnectionRequest
  | CustomIdentityProviderConnectionRequest;

/**
 * Request payload for creating a connection of any type. Every connection is owned by an organization unit,
 * chosen once at creation; an update does not carry it, since the owner cannot change.
 */
export type CreateConnectionRequest = ConnectionRequest & {
  /** The organization unit that will own the connection. */
  ouId: string;
};

/**
 * Vendor response — secrets are never returned. A superset carrying every vendor's
 * fields (IdP + SMS); the shared form mapping reads only the fields relevant to each type.
 */
export interface ConnectionResponse extends Partial<OIDCConnectionRequest> {
  id: string;
  type: ConnectionType;
  name: string;
  /** The organization unit the connection belongs to. */
  ouId: string;
  /** False for a connection shared into the organization unit it is read in, which that unit cannot change. */
  isOwnedByOU?: boolean;
  /** SMS (Twilio) fields. */
  accountSid?: string;
  authToken?: string;
  /** SMS (Vonage) fields. */
  apiKey?: string;
  apiSecret?: string;
  /** SMS (shared) field. */
  senderId?: string;
  /** SMS gateway fields. */
  url?: string;
  /** Identity Provider (Custom) sign-in start URL. */
  initiateUrl?: string;
  httpMethod?: string;
  httpHeaders?: string;
  contentType?: string;
  /** AuthZEN PDP fields. */
  endpoint?: string;
  batchEndpoint?: string;
  timeoutMs?: number | string;
  retryCount?: number | string;
  subjectAttributeMappings?: AuthZENPDPSubjectAttributeMapping[];
  /** Email (SMTP) fields. */
  host?: string;
  port?: number;
  fromAddress?: string;
  fromName?: string;
  tls?: string;
  /** HTTP endpoint plain headers. The URL and timeout share the fields above. */
  headers?: HTTPHeader[] | null;
  /** Credential issuer fields. */
  credentialIssuer?: string;
  trustedCertificates?: TrustedCertificate[];
  subjectClaim?: string;
  /** Outbound authentication returned with credential values masked. */
  authentication?: OutboundAuthenticationResponse;
}

/**
 * Where a vendor sits in the catalog.
 * - branded: a real catalog tile backed by a connection type (always visible).
 * - custom: backed by a connection type but configured only through the wizard; each
 *   instance renders as its own card (not a catalog tile).
 * - coming-soon: a placeholder tile for a not-yet-wired vendor (no API calls).
 */
export type ConnectionPresentation = 'branded' | 'custom' | 'coming-soon';
export type ConnectionGeneralSettingsCardCopy = 'configuration' | 'credentials';

/**
 * Frontend-owned presentation metadata for a vendor.
 */
export interface ConnectionVendorMeta {
  /** Stable map key (matches backendType for real vendors, e.g. "google"). */
  key: string;
  /** The backend /connections type, when this vendor maps to one. */
  backendType?: ConnectionType;
  displayName: string;
  descriptionKey: string;
  logo: JSX.Element;
  categories: ConnectionCategory[];
  presentation: ConnectionPresentation;
  comingSoon?: boolean;
  /** Whether this connection provisions users and therefore exposes attribute mapping (IdPs only). */
  supportsAttributeMapping?: boolean;
  /** Whether this connection exposes outbound service authentication settings. */
  supportsAuthentication?: boolean;
  /**
   * Changing the origin of the `url` or `initiateUrl`, or an SMTP host or port, requires the stored
   * credentials to be entered again.
   */
  reentersCredentialsOnOriginChange?: boolean;
  /** Whether the detail page lists the resources that use this connection. */
  showsUsages?: boolean;
  /** Whether this connection takes no outbound authentication (it only verifies what others present). */
  hasNoAuthentication?: boolean;
  /** Whether this connection exposes subject attribute mappings for authorization requests. */
  supportsSubjectMapping?: boolean;
  /** Copy variant for the General tab settings card. */
  generalSettingsCardCopy?: ConnectionGeneralSettingsCardCopy;
  /** i18n key for the create-wizard setup hint (vendors that need an OAuth app registered first). */
  createHintKey?: string;
  /** i18n key for the Danger zone delete description, for connections that are not used to sign in. */
  deleteDescriptionKey?: string;
}

/**
 * A single card the listing grid renders, after merging summaries + meta + instances.
 */
export interface ConnectionCardModel {
  /** Unique React key (vendor key, or vendor key + instance id for custom cards). */
  id: string;
  vendorKey: string;
  backendType?: ConnectionType;
  displayName: string;
  descriptionKey: string;
  logo: JSX.Element;
  categories: ConnectionCategory[];
  status: 'configured' | 'not-configured';
  comingSoon: boolean;
  /** Route to navigate to when the card is activated; null for coming-soon. */
  navTarget: string | null;
  /** Whether this card is the default email sender. */
  isDefault?: boolean;
}

/**
 * One field of an authentication method, as the server describes it. It uses the same
 * vocabulary as an entity type's property schema, so the console can render a method it was
 * never compiled against.
 */
export interface OutboundAuthField {
  key: string;
  type: string;
  required?: boolean;
  /** A secret: rendered write-only, omitted on update to keep the stored value. */
  credential?: boolean;
  /** When present, the value must be one of these choices. */
  enum?: string[];
  /** When present, the pattern the value must match. Compiled client-side. */
  regex?: string;
  /** Plain text, or an i18n template pattern of the form "{{t(namespace:key)}}". */
  displayName: string;
}

/**
 * One authentication method a vendor supports, with its fields in render order.
 */
export interface OutboundAuthMethod {
  type: string;
  displayName: string;
  /** The method's fields, in render order. Absent for a method that takes none. */
  fields?: OutboundAuthField[];
  /**
   * Describes properties whose names the administrator chooses, such as API-key header names.
   * Its `key` is unused; each entered name becomes a property.
   */
  additionalProperties?: OutboundAuthField;
}

/**
 * One entry of GET /connections/meta: what a vendor can be configured with. Only authentication
 * is described today; the rest of the form is still statically known to the console.
 */
export interface ConnectionMetaVendor {
  vendor: string;
  authentication: {
    methods: OutboundAuthMethod[];
  };
}

/**
 * Response of GET /connections/meta. It is a list in both modes: without a vendor filter it
 * describes every registered vendor, and with one it holds that vendor alone.
 */
export interface ConnectionMetaResponse {
  vendors: ConnectionMetaVendor[];
}

/**
 * Value of the `notification` server-config section.
 */
export interface NotificationConfigValue {
  defaultEmailSenderId?: string;
}

export type NotificationConfigResponse = ServerConfigLayers<NotificationConfigValue>;
