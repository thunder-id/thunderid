// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';
import { cookies } from 'next/headers';
import { NextResponse } from 'next/server';
import { decodeAssertion } from './jwt';
import type { AccessToken } from './thunderid';

// The one place the raw auth assertion and the access token exchanged for it are held. They never
// travel back to the browser as JSON, only as these httpOnly cookies, which client-side JavaScript
// cannot read.
const SESSION_COOKIE_NAME = 'tid_session';
const ACCESS_TOKEN_COOKIE_NAME = 'tid_access_token';
const DEFAULT_MAX_AGE_SECONDS = 3600;

const resolveMaxAge = (assertion: string, token: AccessToken): number => {
    const exp = decodeAssertion(assertion)?.payload?.exp;
    let maxAge = token.expiresIn ?? DEFAULT_MAX_AGE_SECONDS;
    if (typeof exp === 'number') {
        // The cookies last as long as the shorter-lived of the access token and the assertion. An
        // assertion that has already expired gives 0, so the session ends now.
        maxAge = Math.min(maxAge, Math.max(0, exp - Math.floor(Date.now() / 1000)));
    }
    return maxAge;
};

/**
 * Stores the auth assertion issued on flow completion, and the access token exchanged for it, in
 * httpOnly, secure cookies that expire together.
 */
export const setSessionCookie = async (assertion: string, token: AccessToken): Promise<void> => {
    const store = await cookies();
    const options = {
        httpOnly: true,
        secure: true,
        sameSite: 'lax',
        path: '/',
        maxAge: resolveMaxAge(assertion, token),
    } as const;
    store.set(SESSION_COOKIE_NAME, assertion, options);
    store.set(ACCESS_TOKEN_COOKIE_NAME, token.accessToken, options);
};

/**
 * Reads the current session's auth assertion, or null if there isn't one.
 */
export const getSessionAssertion = async (): Promise<string | null> => {
    const store = await cookies();
    return store.get(SESSION_COOKIE_NAME)?.value ?? null;
};

/**
 * Reads the current session's access token, or null if there isn't one.
 */
export const getSessionAccessToken = async (): Promise<string | null> => {
    const store = await cookies();
    return store.get(ACCESS_TOKEN_COOKIE_NAME)?.value ?? null;
};

/**
 * Ends the session by clearing the cookies.
 */
export const clearSessionCookie = async (): Promise<void> => {
    const store = await cookies();
    store.delete(SESSION_COOKIE_NAME);
    store.delete(ACCESS_TOKEN_COOKIE_NAME);
};

/**
 * Ends the session once the users API has rejected its access token, and tells the browser to sign in
 * again.
 */
export const sessionEndedResponse = async (): Promise<NextResponse> => {
    await clearSessionCookie();
    return NextResponse.json({ message: { defaultValue: 'Your session has ended. Sign in again.' } }, { status: 401 });
};
