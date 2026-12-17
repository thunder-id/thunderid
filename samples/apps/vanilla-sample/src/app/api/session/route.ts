// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import { NextResponse } from 'next/server';
import { decodeAssertion } from '@/lib/server/jwt';
import { revokeAccessToken } from '@/lib/server/thunderid';
import { clearSessionCookie, getSessionAccessToken, getSessionAssertion } from '@/lib/server/session';

/**
 * Reports whether the browser has an active session, and hands back the decoded (non-secret)
 * claims from the assertion so the sample can still display "what's in your auth assertion";
 * the raw, replayable JWT string itself never leaves the server.
 */
export async function GET() {
    const assertion = await getSessionAssertion();
    const accessToken = await getSessionAccessToken();
    if (!assertion || !accessToken) {
        // A session needs both cookies. One alone, such as a session from before this sample exchanged
        // the assertion for an access token, cannot call the users API, so it is cleared.
        if (assertion || accessToken) {
            await clearSessionCookie();
        }
        return NextResponse.json({ authenticated: false });
    }

    return NextResponse.json({
        authenticated: true,
        assertion: decodeAssertion(assertion),
    });
}

/**
 * Logs the current session out: revokes its access token, so it stops working before it expires,
 * and clears the session cookies. The cookies are cleared even if the revocation fails.
 */
export async function DELETE() {
    const accessToken = await getSessionAccessToken();
    if (accessToken) {
        try {
            await revokeAccessToken(accessToken);
        } catch (error) {
            console.error('Failed to revoke the access token:', error);
        }
    }
    await clearSessionCookie();
    return NextResponse.json({ authenticated: false });
}
