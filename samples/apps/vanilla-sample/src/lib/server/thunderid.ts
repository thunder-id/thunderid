// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { getCACertificates, setDefaultCACertificates } from 'node:tls';

// The ThunderID server this sample talks to. Only read here, on the server, never exposed to the
// browser.
const THUNDERID_SERVER_URL = process.env.THUNDERID_SERVER_URL || 'https://localhost:8090';

// For a local ThunderID server using a self-signed development certificate, point
// THUNDERID_SERVER_CA_CERT at it so Node's fetch() trusts it. `next dev --experimental-https`
// overwrites NODE_EXTRA_CA_CERTS with its own mkcert path (vercel/next.js#57958), so that env var
// cannot be used for this; extending the default CA list directly is unaffected by that behavior.
// If unset, falls back to certificates/server.cert, which the build packages alongside this
// sample with the same distribution's own server certificate (see build.sh); that fallback is
// silently skipped when running from an unpackaged source checkout, where it won't exist.
const DEFAULT_SERVER_CA_CERT_PATH = join(process.cwd(), 'certificates', 'server.cert');
const serverCaCertPath =
    process.env.THUNDERID_SERVER_CA_CERT ||
    (existsSync(DEFAULT_SERVER_CA_CERT_PATH) ? DEFAULT_SERVER_CA_CERT_PATH : undefined);
if (serverCaCertPath) {
    setDefaultCACertificates([...getCACertificates('default'), readFileSync(serverCaCertPath, 'utf-8')]);
}

export const FLOW_ENDPOINT = `${THUNDERID_SERVER_URL}/flow`;
export const USERS_ENDPOINT = `${THUNDERID_SERVER_URL}/users`;
const TOKEN_ENDPOINT = `${THUNDERID_SERVER_URL}/oauth2/token`;
const REVOKE_ENDPOINT = `${THUNDERID_SERVER_URL}/oauth2/revoke`;

// Applied to every upstream fetch so a hung server can't hang the proxy request indefinitely.
export const UPSTREAM_TIMEOUT_MS = 10_000;

const requireEnv = (name: string): string => {
    const value = process.env[name];
    if (!value) {
        throw new Error(`${name} is not set. Copy .env.example to .env.local and fill in your values.`);
    }
    return value;
};

/**
 * The application ID this server is registered as. Pinned here rather than trusted from the
 * browser request, so a client cannot ask the server to initiate a flow for a different application.
 */
export const requireApplicationId = (): string => requireEnv('THUNDERID_APPLICATION_ID');

/**
 * The Flow Secret that proves this server is the confidential application it claims to be. Read
 * once per request from server-side env and attached to the `Flow-Secret` header. It never
 * reaches client-side JavaScript.
 */
export const requireFlowSecret = (): string => requireEnv('THUNDERID_FLOW_SECRET');

export interface AccessToken {
    accessToken: string;
    expiresIn?: number;
}

/** The headers that authenticate this server as the application's OAuth client (`client_secret_basic`). */
const clientRequestHeaders = (): Record<string, string> => {
    const clientId = encodeURIComponent(requireEnv('THUNDERID_CLIENT_ID'));
    const clientSecret = encodeURIComponent(requireEnv('THUNDERID_CLIENT_SECRET'));
    return {
        'Content-Type': 'application/x-www-form-urlencoded',
        Accept: 'application/json',
        Authorization: `Basic ${Buffer.from(`${clientId}:${clientSecret}`).toString('base64')}`,
    };
};

/**
 * Exchanges the auth assertion for an access token (RFC 8693), authenticating as the application's
 * OAuth client. The users API accepts only access tokens, and the server spends the assertion on
 * this exchange, so it is done once, when the flow completes.
 */
export const exchangeAssertion = async (assertion: string): Promise<AccessToken> => {
    const response = await fetch(TOKEN_ENDPOINT, {
        method: 'POST',
        headers: clientRequestHeaders(),
        body: new URLSearchParams({
            grant_type: 'urn:ietf:params:oauth:grant-type:token-exchange',
            subject_token: assertion,
            subject_token_type: 'urn:ietf:params:oauth:token-type:jwt',
        }),
        signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
    });

    const data = await response.json().catch(() => ({})) as {
        access_token?: unknown;
        expires_in?: unknown;
        error?: string;
        error_description?: string;
    };
    if (!response.ok || typeof data.access_token !== 'string') {
        throw new Error(data.error_description || data.error || `The token endpoint returned ${response.status}.`);
    }
    return {
        accessToken: data.access_token,
        expiresIn: typeof data.expires_in === 'number' ? data.expires_in : undefined,
    };
};

/**
 * Revokes an access token (RFC 7009), authenticating as the application's OAuth client, so it stops
 * working before it expires.
 */
export const revokeAccessToken = async (accessToken: string): Promise<void> => {
    const response = await fetch(REVOKE_ENDPOINT, {
        method: 'POST',
        headers: clientRequestHeaders(),
        body: new URLSearchParams({ token: accessToken, token_type_hint: 'access_token' }),
        signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
    });
    if (!response.ok) {
        throw new Error(`The revocation endpoint returned ${response.status}.`);
    }
};

/**
 * Whether the users API refused the access token itself, as it does once the token is revoked or
 * expired. The session cannot continue then. Other 401s, such as a request for a more recent
 * sign-in, leave the token usable.
 */
export const isAccessTokenRejected = (response: Response): boolean =>
    response.status === 401 && /error="invalid_token"/.test(response.headers.get('www-authenticate') ?? '');
