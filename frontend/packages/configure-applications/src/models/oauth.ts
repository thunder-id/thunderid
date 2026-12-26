// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {AccessTokenConfig, TokenConfig} from './token';

/**
 * OAuth2 Grant Type
 *
 * Supported OAuth2 grant types in the platform.
 *
 * @public
 */
export type OAuth2GrantType =
  | 'authorization_code'
  | 'refresh_token'
  | 'client_credentials'
  | 'password'
  | 'implicit'
  | 'urn:openid:params:grant-type:ciba'
  | 'urn:ietf:params:oauth:grant-type:device_code'
  | 'urn:ietf:params:oauth:grant-type:token-exchange'
  | 'urn:ietf:params:oauth:grant-type:jwt-bearer'
  | 'urn:ietf:params:oauth:grant-type:pre-authorized_code';

/**
 * OAuth2 Grant Type Constants
 *
 * Constant values for OAuth2 grant types.
 * Use these constants instead of hardcoding strings.
 *
 * @public
 * @example
 * ```typescript
 * const config = {
 *   grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE, OAuth2GrantTypes.REFRESH_TOKEN]
 * };
 * ```
 */
export const OAuth2GrantTypes = {
  /** Authorization Code Flow - Most secure flow for web applications */
  AUTHORIZATION_CODE: 'authorization_code',
  /** Refresh Token - Used to obtain new access tokens */
  REFRESH_TOKEN: 'refresh_token',
  /** Client Credentials - For machine-to-machine authentication */
  CLIENT_CREDENTIALS: 'client_credentials',
  /** Resource Owner Password Credentials - Direct username/password exchange */
  PASSWORD: 'password',
  /** Implicit Flow - Deprecated, for legacy client-side apps */
  IMPLICIT: 'implicit',
  /** Client-Initiated Backchannel Authentication (CIBA) - Decoupled authentication flow */
  CIBA: 'urn:openid:params:grant-type:ciba',
  /** OAuth 2.0 Device Authorization Grant - Authorization for limited-input devices */
  DEVICE_CODE: 'urn:ietf:params:oauth:grant-type:device_code',
  /** Token Exchange (RFC 8693) - Exchange a token for one scoped to a different resource/audience */
  TOKEN_EXCHANGE: 'urn:ietf:params:oauth:grant-type:token-exchange',
  /** JWT Bearer - Exchanges a signed JWT assertion for an access token */
  JWT_BEARER: 'urn:ietf:params:oauth:grant-type:jwt-bearer',
  /** Pre-Authorized Code (OpenID4VCI) - A wallet redeems a credential offer without a sign-in */
  PRE_AUTHORIZED_CODE: 'urn:ietf:params:oauth:grant-type:pre-authorized_code',
} as const;

/**
 * Grant types that can issue a refresh token.
 *
 * @public
 */
export const REFRESH_TOKEN_ISSUING_GRANTS: readonly string[] = [
  OAuth2GrantTypes.AUTHORIZATION_CODE,
  OAuth2GrantTypes.CIBA,
];

/**
 * OAuth2 Response Type
 *
 * Supported OAuth2 response types for authorization requests.
 *
 * @public
 */
export type OAuth2ResponseType = 'code' | 'token' | 'id_token' | 'code token' | 'code id_token' | 'token id_token';

/**
 * OAuth2 Response Type Constants
 *
 * Constant values for OAuth2 response types.
 *
 * @public
 */
export const OAuth2ResponseTypes = {
  /** Authorization code response */
  CODE: 'code',
  /** Access token response (implicit flow) */
  TOKEN: 'token',
  /** ID token response (implicit flow) */
  ID_TOKEN: 'id_token',
  /** Code and token response */
  CODE_TOKEN: 'code token',
  /** Code and ID token response */
  CODE_ID_TOKEN: 'code id_token',
  /** Token and ID token response */
  TOKEN_ID_TOKEN: 'token id_token',
} as const;

/**
 * Token Endpoint Authentication Method
 *
 * Methods for authenticating the client at the token endpoint.
 *
 * @public
 */
export type TokenEndpointAuthMethod =
  | 'client_secret_basic'
  | 'client_secret_post'
  | 'client_secret_jwt'
  | 'private_key_jwt'
  | 'none';

/**
 * Token Endpoint Authentication Method Constants
 *
 * @public
 */
export const TokenEndpointAuthMethods = {
  /** HTTP Basic Authentication with client credentials */
  CLIENT_SECRET_BASIC: 'client_secret_basic',
  /** Client credentials in POST body */
  CLIENT_SECRET_POST: 'client_secret_post',
  /** JWT signed with client secret */
  CLIENT_SECRET_JWT: 'client_secret_jwt',
  /** JWT signed with private key */
  PRIVATE_KEY_JWT: 'private_key_jwt',
  /** No authentication (public clients) */
  NONE: 'none',
} as const;

/**
 * Scope Claims Mapping
 *
 * Maps OAuth2 scopes to the claims (user attributes) they should include.
 * Used in ID tokens to control which user information is exposed for each scope.
 *
 * @public
 * @remarks
 * Standard OIDC scopes include:
 * - `profile`: Name, family name, given name, middle name, nickname, preferred username, picture, website, gender, birthdate, zoneinfo, locale, updatedAt
 * - `email`: Email address and email_verified flag
 * - `phone`: Phone number and phone_number_verified flag
 * - `address`: Formatted address, street address, locality, region, postal code, country
 * - `group`: Group memberships
 *
 * @example
 * ```typescript
 * const scopeClaims: ScopeClaims = {
 *   profile: ['given_name', 'family_name', 'picture'],
 *   email: ['email', 'email_verified'],
 *   phone: ['phone_number'],
 *   group: ['groups']
 * };
 * ```
 */
export interface ScopeClaims {
  /**
   * Claims included when 'profile' scope is requested
   * Typically includes name, picture, and other profile information
   */
  profile?: string[];

  /**
   * Claims included when 'email' scope is requested
   * Typically includes email address and verification status
   */
  email?: string[];

  /**
   * Claims included when 'phone' scope is requested
   * Typically includes phone number and verification status
   */
  phone?: string[];

  /**
   * Claims included when 'group' scope is requested
   * Typically includes user's group memberships
   */
  group?: string[];

  /**
   * Custom scope mappings
   * Allows defining claims for custom scopes beyond the standard OIDC scopes
   */
  [key: string]: string[] | undefined;
}

/**
 * ID Token Configuration
 *
 * Configuration specific to OpenID Connect ID tokens.
 *
 * @public
 */
export type IDTokenResponseType = 'JWT' | 'JWE' | 'NESTED_JWT';

export interface IDTokenConfig extends TokenConfig {
  /**
   * Response format of the ID token (JWT, JWE, NESTED_JWT)
   */
  responseType?: IDTokenResponseType;
  /**
   * JWE key-management algorithm for encrypted ID token responses
   */
  encryptionAlg?: string;
  /**
   * JWE content-encryption algorithm for encrypted ID token responses
   */
  encryptionEnc?: string;
}

/**
 * Refresh Token Configuration
 *
 * Configuration specific to OAuth2 refresh tokens.
 *
 * @public
 */
export interface RefreshTokenConfig {
  /**
   * Token validity period in seconds
   * Determines how long the refresh token remains valid after issuance
   * @example 86400 (24 hours)
   */
  validityPeriod: number;
}

/**
 * Identity Assertion Authorization Grant (ID-JAG) Configuration
 *
 * Configuration for issuing signed identity assertions that external services can accept
 * for token issuance via the token exchange grant.
 *
 * @public
 * @remarks
 * `enabled` must be true and `allowedAudiences` must be non-empty for the application to
 * request ID-JAGs via token exchange. ID-JAG issuance requires a confidential client;
 * it cannot be used together with `tokenEndpointAuthMethod: 'none'`.
 *
 * @example
 * ```typescript
 * const idJagConfig: IDJAGConfig = {
 *   enabled: true,
 *   allowedAudiences: ['https://api.example.com'],
 *   validityPeriod: 300
 * };
 * ```
 */
export interface IDJAGConfig {
  /**
   * Whether ID-JAG issuance is enabled for this application
   */
  enabled: boolean;

  /**
   * Resource authorization server identifiers for which this application may request ID-JAGs
   * Each issued assertion targets exactly one of these audiences
   * @example ['https://api.example.com']
   */
  allowedAudiences?: string[];

  /**
   * Validity period of an issued ID-JAG in seconds
   * @defaultValue 300
   * @example 300
   */
  validityPeriod?: number;
}

/**
 * OAuth2 Token Settings
 *
 * Complete token configuration for access tokens, ID tokens, and refresh tokens.
 *
 * @public
 * @remarks
 * This configuration is used in the OAuth2 inbound authentication settings
 * to define how tokens should be generated and what information they contain.
 *
 * @example
 * ```typescript
 * const tokenSettings: OAuth2Token = {
 *   accessToken: {
 *     userConfig: {
 *       validityPeriod: 3600,
 *       attributes: ['email', 'username']
 *     }
 *   },
 *   idToken: {
 *     validityPeriod: 3600,
 *     userAttributes: ['sub', 'email', 'name'],
 *     scopeClaims: {
 *       profile: ['name', 'picture'],
 *       email: ['email', 'email_verified']
 *     }
 *   },
 *   refreshToken: {
 *     validityPeriod: 86400
 *   }
 * };
 * ```
 */
export interface OAuth2Token {
  /**
   * Access token configuration
   * Split by token subject: userConfig (end-user grants) and clientConfig (client_credentials).
   */
  accessToken: AccessTokenConfig;

  /**
   * ID token configuration
   * Defines the validity period, user attributes, and scope-to-claims mapping for ID tokens
   */
  idToken: IDTokenConfig;

  /**
   * Refresh token configuration
   * Defines the validity period for refresh tokens
   */
  refreshToken?: RefreshTokenConfig;

  /**
   * Identity Assertion Authorization Grant (ID-JAG) configuration
   * Defines whether and how this application may issue signed identity assertions
   */
  idJag?: IDJAGConfig;
}

/**
 * OAuth 2 Configuration
 *
 * Complete OAuth2/OIDC configuration for an application's inbound authentication.
 * This includes client credentials, allowed OAuth2 flows, redirect URIs,
 * security settings (PKCE, public client), scopes, and token configuration.
 *
 * @public
 * @remarks
 * This configuration is used when creating or updating an application
 * to define how OAuth2/OIDC authentication should work for that application.
 *
 * Key security considerations:
 * - Use `pkceRequired: true` for mobile and SPA applications
 * - Set `publicClient: true` only for applications that cannot securely store credentials
 * - Validate all redirectUris to prevent open redirect vulnerabilities
 * - Use authorization_code grant with PKCE for the most secure flow
 *
 * @example
 * ```typescript
 * // Secure web application configuration
 * const webAppConfig: OAuth2Config = {
 *   clientId: 'my-web-app',
 *   clientSecret: 'super-secret-value',
 *   redirectUris: ['https://myapp.com/callback'],
 *   grantTypes: [OAuth2GrantTypes.AUTHORIZATION_CODE, OAuth2GrantTypes.REFRESH_TOKEN],
 *   responseTypes: [OAuth2ResponseTypes.CODE],
 *   tokenEndpointAuthMethod: TokenEndpointAuthMethods.CLIENT_SECRET_BASIC,
 *   pkceRequired: false,
 *   publicClient: false,
 *   scopes: ['openid', 'profile', 'email'],
 *   token: {
 *     access_token: { validity_period: 3600, user_attributes: ['email', 'username'] },
 *     id_token: { validity_period: 3600, user_attributes: ['sub', 'email', 'name'] }
 *   },
 *   scope_claims: {
 *     profile: ['name', 'picture'],
 *     email: ['email', 'email_verified']
 *   }
 * };
 * ```
 */
export interface OAuth2Config {
  /**
   * OAuth2 client identifier
   * Unique identifier for the application
   * Generated by the server if not provided during creation
   * @example 'my-web-app-client-id'
   */
  clientId?: string;

  /**
   * OAuth2 client secret
   * Secret credential for authenticating the client
   * Required for confidential clients, not used for public clients
   * Should be securely stored and never exposed to end users
   * @example 'super-secret-value'
   */
  clientSecret?: string;

  /**
   * Allowed redirect URIs
   * List of valid URIs where the authorization server can redirect the user after authentication
   * All URIs must be pre-registered to prevent open redirect attacks
   * @example ['https://myapp.com/callback', 'https://myapp.com/oauth/callback']
   */
  redirectUris?: string[];

  /**
   * List of valid URIs the OP may redirect the user to after RP-initiated signout.
   * A post_logout_redirect_uri supplied to the signout endpoint must match one of these.
   * @example ['https://myapp.com', 'https://myapp.com/logged-out']
   */
  postLogoutRedirectUris?: string[];

  /**
   * OIDC Back-Channel Logout endpoint. ThunderID POSTs a logout token here when a session the client
   * took part in ends. Empty means the client is not notified.
   * @example 'https://myapp.com/backchannel-logout'
   */
  backchannelLogoutUri?: string;

  /**
   * Allowed OAuth2 grant types
   * Defines which OAuth2 flows the application can use
   * @example [OAuth2GrantTypes.AUTHORIZATION_CODE, OAuth2GrantTypes.REFRESH_TOKEN]
   */
  grantTypes: string[];

  /**
   * Allowed OAuth2 response types
   * Defines what the authorization endpoint should return
   * @example [OAuth2ResponseTypes.CODE]
   */
  responseTypes: string[];

  /**
   * Token endpoint authentication method
   * Defines how the client authenticates at the token endpoint
   * @defaultValue 'client_secret_basic'
   * @example TokenEndpointAuthMethods.CLIENT_SECRET_BASIC
   */
  tokenEndpointAuthMethod?: string;

  /**
   * Whether PKCE (Proof Key for Code Exchange) is required
   * Should be true for mobile and single-page applications
   * Provides additional security against authorization code interception attacks
   * @defaultValue false
   * @see https://oauth.net/2/pkce/
   */
  pkceRequired?: boolean;

  /**
   * Whether this is a public client
   * Public clients cannot securely store credentials (e.g., SPAs, mobile apps)
   * If true, clientSecret should not be used
   * @defaultValue false
   */
  publicClient?: boolean;

  /**
   * OAuth2/OIDC scopes
   * List of scopes the application can request
   * Standard OIDC scopes: openid, profile, email, phone, address
   * @example ['openid', 'profile', 'email']
   */
  scopes?: string[];

  /**
   * Token configuration
   * Defines how access tokens and ID tokens are generated
   */
  token?: OAuth2Token & Partial<TokenConfig>;

  /**
   * User Info configuration
   * Defines which attributes are returned in the user info response
   */
  userInfo?: UserInfoConfig;

  /**
   * Scope to user-attribute mappings
   * Defines which user attributes are included in tokens when each scope is requested.
   * Stored at the top level of the OAuth2 config (not inside token.id_token).
   * @example { profile: ['name', 'given_name'], email: ['email', 'email_verified'] }
   */
  scopeClaims?: ScopeClaims;

  /**
   * Whether Pushed Authorization Requests (PAR) are required
   * When true, the client must use the PAR endpoint before initiating authorization
   * @defaultValue false
   * @see https://datatracker.ietf.org/doc/html/rfc9126
   */
  requirePushedAuthorizationRequests?: boolean;

  /**
   * OAuth client certificate (JWKS or JWKS URI).
   * Required when tokenEndpointAuthMethod is 'private_key_jwt'.
   * null means no certificate is configured.
   */
  certificate?: {type: string; value?: string} | null;

  /**
   * Whether the client was registered from a Client ID Metadata Document. When true, `clientId` is
   * the document URL and the values come from a preview of the document. Fixed at creation.
   */
  clientIdMetadataDocument?: boolean;

  /**
   * Default ACR values applied when the request does not specify acr_values
   * @example ['urn:thunder:silver', 'urn:thunder:gold']
   */
  acrValues?: string[];
}

/**
 * Platform attestation configuration for an application. `android` and `apple` are mutually
 * exclusive: configuring both is a compile-time error, matching the backend's rejection of a
 * config with both set. `devMode` is independent of the platform fields, so it may be set on its
 * own with neither platform configured.
 */
export type AttestationConfig = {
  /**
   * When true, skips attestation verification for this application. Disabled by default; enable
   * only for testing or trying out sample/development mobile clients.
   */
  devMode?: boolean;
} & (
  | {
      android?: undefined;
      apple?: undefined;
    }
  | {
      /**
       * Google Play Integrity attestation configuration for Android clients.
       */
      android: AndroidAttestationConfig;
      apple?: undefined;
    }
  | {
      android?: undefined;
      /**
       * Apple App Attest attestation configuration for iOS clients.
       */
      apple: AppleAttestationConfig;
    }
);

/**
 * Google Play Integrity attestation settings for an Android application.
 */
export interface AndroidAttestationConfig {
  /**
   * Android application package name that must match the attested app.
   */
  packageName?: string;

  /**
   * Allowed SHA-256 digests of the app signing certificate. The attested app must match one of
   * these. Values use the URL-safe base64 (no padding) form reported by the Play Integrity API.
   */
  certificateSha256Digests?: string[];

  /**
   * Google Cloud service account credentials (JSON) used to call the Play Integrity API.
   * Write-only: this is never returned by the API, so it is absent when loading an application.
   */
  serviceAccountCredentials?: string;
}

/**
 * Apple App Attest attestation settings for an iOS application.
 */
export interface AppleAttestationConfig {
  /**
   * Apple Developer Team ID. Required together with bundleId: the backend needs both to verify
   * the attested App ID.
   */
  teamId: string;

  /**
   * iOS application bundle identifier that must match the attested app. Required together with
   * teamId.
   */
  bundleId: string;
}

/**
 * User Info Configuration
 *
 * Configuration specific to the User Info endpoint response.
 * Allows defining which user attributes should be returned in the user info response.
 *
 * @public
 */
export type UserInfoResponseType = 'JSON' | 'JWS' | 'JWE' | 'NESTED_JWT';

export interface UserInfoConfig {
  /**
   * List of user attributes to include in the user info response
   */
  userAttributes: string[];
  /**
   * Response format of the UserInfo endpoint
   */
  responseType?: UserInfoResponseType;
  /**
   * JWS algorithm for signed userinfo responses
   */
  signingAlg?: string;
  /**
   * JWE key-management algorithm for encrypted userinfo responses
   */
  encryptionAlg?: string;
  /**
   * JWE content-encryption algorithm for encrypted userinfo responses
   */
  encryptionEnc?: string;
}
