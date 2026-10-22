// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {OxygenThemeType} from '@wso2/oxygen-ui/styles/index';

/**
 * Server configuration interface that defines connection parameters
 * for the backend server.
 *
 * @public
 */
export interface ServerConfig {
  /**
   * Server hostname or IP address. Optional — when omitted (along with public_url),
   * the server URL is derived from the URL the app is served from (window.location.origin).
   * @example "localhost", "api.example.com", "192.168.1.100"
   */
  hostname?: string;

  /**
   * Server port number. Optional — see hostname.
   * @example 8090, 3000, 8080
   */
  port?: number;

  /**
   * Whether to use HTTP only (no HTTPS). When true, connections will use HTTP protocol.
   * When false, HTTPS will be used for secure connections.
   */
  http_only?: boolean;

  /**
   * Optional public URL for the server. If provided, this will be used instead of
   * constructing the URL from hostname, port, and http_only, or falling back to the
   * served origin. Set this only when the external URL differs from the accessed URL.
   * @example "https://example.com", "https://api.local:8080"
   */
  public_url?: string;
}

/**
 * Client configuration interface that defines authentication and client-specific settings.
 *
 * @public
 */
export interface ClientConfig {
  /**
   * Base path for the client application.
   * @example "/console", "/admin", "/my-app"
   */
  base: string;

  /**
   * Unique identifier for the client application, used for authentication
   * and authorization with identity providers like ThunderID.
   * @example "CONSOLE", "my-app-client-id"
   */
  client_id: string;

  /**
   * UUID of the client application. If not provided in configuration,
   * it will be extracted from the applicationId URL parameter.
   * @example "e7db0b52-06a7-45e4-977b-6914b81a2069"
   */
  uuid?: string;

  /**
   * OAuth2/OIDC scopes requested during authentication.
   * @example ["openid", "profile", "email", "system"]
   */
  scopes?: string[];

  /**
   * Identifier of the resource server this client's tokens should target, sent as the
   * RFC 8707 `resource` parameter so the tokens are bound to that resource server.
   * @example "https://localhost:8090/mcp"
   */
  resource_identifier?: string;

  /**
   * Set when the console runs embedded in a host application as a microfrontend. The host supplies
   * the chrome, the theme and the session, so the console renders only its pages.
   */
  embedded?: boolean;

  /**
   * Endpoints of the backend for frontend that signs the console in, on the page's own origin. When
   * set, the console signs in through it and the browser holds no token. Omit it to sign in from
   * the browser.
   * @example {sign_in: "/identity/auth/signin", session: "/identity/auth/session"}
   */
  backend?: {
    sign_in?: string;
    session?: string;
    check_session?: string;
    refresh?: string;
    sign_out?: string;
    proxy?: string;
    /**
     * Seconds between checks that the session is still live, so a sign-out elsewhere signs the
     * console out without waiting for its next request. Omit or set 0 to check only when the console
     * regains focus.
     */
    check_session_interval?: number;
  };

  /**
   * Server hostname or IP address
   * @example "localhost", "api.example.com", "192.168.1.100"
   */
  hostname?: string;

  /**
   * Server port number
   * @example 8090, 3000, 8080
   */
  port?: number;

  /**
   * Whether to use HTTP only (no HTTPS). When true, connections will use HTTP protocol.
   * When false, HTTPS will be used for secure connections.
   */
  http_only?: boolean;
}

/**
 * Gate-client configuration interface that defines where the login gate app is deployed,
 * used to build the OAuth redirect/callback URL shown when configuring social/OIDC
 * connections. Mirrors the backend's `gate_client` deployment config.
 *
 * @public
 */
export interface GateClientConfig {
  /**
   * Full public URL of the gate app. If provided, this will be used instead of
   * constructing the URL from hostname, port, and scheme.
   * @example "https://gate.example.com", "https://localhost:5190"
   */
  public_url?: string;

  /**
   * Gate app hostname or IP address. Optional — see public_url.
   * @example "localhost", "gate.example.com"
   */
  hostname?: string;

  /**
   * Gate app port number. Optional — see public_url.
   * @example 5190, 443
   */
  port?: number;

  /**
   * URL scheme for the gate app. Defaults to "https" when omitted.
   * @example "https", "http"
   */
  scheme?: string;
}

/**
 * Theme configuration interface that defines theming options for applications.
 */
export interface ThemeConfig {
  /** Unique key for the theme */
  key: string;

  /** Display name for the theme */
  label: string;

  /** Theme object compatible with Oxygen UI theming system or relative path to a theme config file */
  theme: string | Partial<OxygenThemeType>;
}

/**
 * Design configuration interface that defines theming and UI customization settings.
 *
 * @public
 */
export interface DesignConfig {
  initialTheme?: string;
  themes?: ThemeConfig[];
}

/**
 * One item of the Gate sign-in slogan panel.
 *
 * @public
 */
export interface SloganItemConfig {
  /** Heading of the item. */
  title: string;

  /** Optional supporting text under the title. */
  description?: string;

  /** Optional icon image path, relative to the Gate base path. */
  icon?: string;
}

/**
 * Branding configuration interface that defines product name and other branding-related settings.
 *
 * @public
 */
export interface BrandConfig {
  /**
   * Product name for branding purposes.
   * @example "My Product", "Awesome Product"
   */
  product_name: string;

  /**
   * Favicon image paths for light and dark color schemes.
   * @example { light: "assets/images/favicon.ico", dark: "assets/images/favicon-inverted.ico" }
   */
  favicon: {light: string; dark: string};

  /**
   * Design configuration for theming and UI customization.
   */
  design?: DesignConfig;

  /**
   * Overrides the content shown beside the Gate sign-in card when no application design applies.
   * A string is a single title. An object is a single item. An array is a list of items.
   * When omitted or empty, the built-in ThunderID items are shown.
   * @example "Sign in to Acme"
   * @example { title: "Fast", description: "Sign in quickly.", icon: "assets/images/fast.svg" }
   * @example [{ title: "Fast", description: "Sign in quickly.", icon: "assets/images/fast.svg" }]
   */
  slogan?: string | SloganItemConfig | SloganItemConfig[];
}

/**
 * Documentation configuration interface that defines the documentation site's base URL,
 * the release feed URL, and per-section "Learn more" link paths.
 *
 * @public
 */
export interface DocumentationConfig {
  /**
   * Base URL of the documentation site. Relative entries in `links` are resolved against it.
   * @example "https://thunderid.dev/docs/next"
   */
  baseUrl?: string;

  /**
   * URL of the releases feed, used to surface "what's new" information.
   * @example "https://thunderid.dev/data/releases.json"
   */
  releasesUrl?: string;

  /**
   * URL of the ecosystem releases feed, which lists the released SDKs and sample apps with their
   * downloadable archives. Used to offer a sample app to download.
   * @example "https://thunderid.dev/data/ecosystem-releases.json"
   */
  ecosystemReleasesUrl?: string;

  /**
   * Flat map of feature/section id to documentation link. A value starting with `http` is
   * used as-is; any other value is treated as a path and resolved against `baseUrl`. A key is
   * plain for a top-level section ("users", "applications") and dot-notated if a sub-page ever
   * needs its own link ("applications.oauth"), matching the dot-namespaced convention i18n keys
   * already use in this codebase. A missing key means no link is shown for that section.
   * @example { users: "/guides/users", applications: "/guides/applications" }
   */
  links?: Record<string, string>;
}

/**
 * Trusted issuer configuration interface that defines connection parameters
 * for an external authentication server separate from the resource server.
 *
 * When provided, the application authenticates against this server (OAuth/OIDC)
 * while using the main `server` config for API resource calls.
 *
 * @public
 */
export interface TrustedIssuerConfig {
  /**
   * Trusted issuer hostname or IP address
   * @example "auth.example.com", "localhost"
   */
  hostname: string;

  /**
   * Trusted issuer port number
   * @example 8090, 443
   */
  port: number;

  /**
   * Whether to use HTTP only (no HTTPS)
   */
  http_only: boolean;

  /**
   * Optional public URL for the trusted issuer
   * @example "https://auth.example.com"
   */
  public_url?: string;

  /**
   * OAuth client ID registered on the trusted issuer for this application
   * @example "FEDERATED_CONSOLE"
   */
  client_id?: string;

  /**
   * OAuth2/OIDC scopes to request from the trusted issuer
   * @example ["openid", "profile", "email", "system"]
   */
  scopes?: string[];

  /**
   * Type of external authorization server. Set to `generic` when the trusted
   * issuer is a generic OIDC provider rather than another instance of the same type.
   * When `generic`, the console skips specific bootstrap calls
   * (flow metadata, branding preferences) that would otherwise fail against a generic OIDC provider.
   *
   * Defaults to self for backward compatibility with existing
   * federation deployments.
   */
  type?: 'thunderid' | 'generic';
}

/**
 * Direct API configuration. Mirrors the backend's `direct_api` deployment config.
 *
 * @public
 */
export interface DirectApiConfig {
  /**
   * Whether the server exposes the Direct API authentication endpoints
   * (`/auth/**`, `/register/passkey/**`). Defaults to true when omitted.
   */
  enabled?: boolean;
}

/**
 * Deploy configuration interface that defines where the console places the pages of the gateways a
 * version is deployed and promoted through.
 *
 * @public
 */
export interface DeployConfig {
  /**
   * The path of a gateway's own page, before the gateway's id, such as `environments`. Defaults to
   * `deploy/gateways`. Within a project, the page is under the project's.
   */
  gateway_path?: string;
  /**
   * Where a project's gateways and the pipeline between them are edited, such as a hosting platform's own
   * page for them, with `{project}` standing for the project's handle. When set, a project's pipeline
   * links to it.
   */
  edit_pipeline_url?: string;
  /**
   * Where the organization's gateways are managed, such as a hosting platform's own page for them. When
   * set, the organization's overview links to it.
   */
  manage_environments_url?: string;
}

/**
 * Administrators configuration for a Control Plane console.
 *
 * @public
 */
export interface AdministratorsConfig {
  /**
   * The roles an administrator is given when added. An administrator is a user added outside any
   * project. Empty or unset, an administrator is given none.
   */
  role_ids?: string[];
}

/**
 * Runtime overrides for the ThunderID SDK provider (ThunderIDProvider props).
 *
 * Accepts any valid ThunderIDProvider prop. Values are deep-merged on top of
 * the defaults derived from the application config, so only fields that need
 * to differ from the computed defaults must be specified.
 * `config.sdk` takes the highest precedence — it overrides both the defaults
 * derived from `trusted_issuer` and the identity-related props (baseUrl,
 * clientId, afterSignInUrl, scopes) resolved from the server/client config.
 *
 * @public
 */
export type SdkConfig = Record<string, unknown>;

/**
 * Runtime configuration interface that contains all configuration
 * settings for applications.
 *
 * This interface defines the complete structure of the runtime configuration
 * that can be loaded from window object or provided
 * as default values.
 *
 * @public
 */
export interface ProductConfig {
  /** Branding configuration such as product name and logo */
  brand: BrandConfig;

  /** Client-specific configuration including authentication settings */
  client: ClientConfig;

  /**
   * Server connection configuration for API resource calls. Optional — when omitted,
   * the server URL defaults to the URL the app is served from (window.location.origin).
   */
  server?: ServerConfig;

  /** Optional trusted issuer configuration for external token validation */
  trusted_issuer?: TrustedIssuerConfig;

  /**
   * Optional gate-client configuration for the login gate app's location. When omitted,
   * the OAuth redirect/callback URL shown in connection wizards falls back to
   * `${useRuntimeUrl()}/gate/callback`.
   */
  gate_client?: GateClientConfig;

  /**
   * Optional Direct API configuration. When `enabled` is false, the Direct API endpoints are
   * hidden in the UI.
   */
  direct_api?: DirectApiConfig;

  /** Optional design configuration for theming and UI customization */
  design?: DesignConfig;

  /** Optional documentation configuration for "Learn more" links and release info */
  documentation?: DocumentationConfig;

  /** Optional SDK provider overrides. Values here take precedence over computed defaults. */
  sdk?: SdkConfig;

  /** Optional deploy configuration, such as where a gateway's own page is. */
  deploy?: DeployConfig;

  /** Optional administrators configuration, such as the roles a new administrator is given. */
  administrators?: AdministratorsConfig;
}

/**
 * Global window interface extension for runtime configuration.
 *
 * This declaration extends the global Window interface to include the
 * runtime configuration object. The configuration is typically
 * loaded from a config.js file in the public directory and made available
 * globally on the window object.
 *
 * @example
 * ```javascript
 * // In public/config.js
 * window.__THUNDERID_RUNTIME_CONFIG__ = {
 *   client: {
 *     client_id: 'CONSOLE'
 *   },
 *   server: {
 *     hostname: 'localhost',
 *     port: 8090,
 *     http_only: false
 *   }
 * };
 * ```
 *
 * @public
 */
declare global {
  interface Window {
    /** Runtime configuration loaded from config.js */
    __THUNDERID_RUNTIME_CONFIG__?: ProductConfig;
  }
}
