// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

export interface UserProfile {
    id: string;
    ouId?: string;
    ouHandle?: string;
    type?: string;
    display?: string;
    isReadOnly?: boolean;
    attributes: Record<string, unknown>;
}

/** A failed request to one of the profile proxies, with the HTTP status it answered. */
class ProfileRequestError extends Error {
    readonly status: number;

    constructor(message: string, status: number) {
        super(message);
        this.status = status;
    }
}

/**
 * Whether the proxy answered 401, as it does once the session has ended. The caller re-checks the
 * session, which also covers a 401 that leaves it alive, such as a request for a more recent sign-in.
 */
export const isSessionEnded = (error: unknown): boolean =>
    error instanceof ProfileRequestError && error.status === 401;

const getErrorMessage = async (response: Response, fallback: string) => {
    const errorData = await response.json().catch(() => ({})) as {
        message?: { defaultValue?: string } | string;
        description?: { defaultValue?: string } | string;
    };

    if (typeof errorData.message === 'string' && errorData.message) {
        return errorData.message;
    }

    if (typeof errorData.description === 'string' && errorData.description) {
        return errorData.description;
    }

    if (typeof errorData.message === 'object' && errorData.message?.defaultValue) {
        return errorData.message.defaultValue;
    }

    if (typeof errorData.description === 'object' && errorData.description?.defaultValue) {
        return errorData.description.defaultValue;
    }

    return fallback;
};

const normalizeUserProfile = (data: Partial<UserProfile>): UserProfile => ({
    id: data.id || '',
    ouId: data.ouId,
    ouHandle: data.ouHandle,
    type: data.type,
    display: data.display,
    isReadOnly: data.isReadOnly,
    attributes: data.attributes && typeof data.attributes === 'object' ? data.attributes : {},
});

/**
 * Fetches the current user's profile via the same-origin proxy. No bearer token is passed from
 * here; the proxy attaches the session's access token server-side.
 */
export const getCurrentUserProfile = async (): Promise<UserProfile> => {
    const response = await fetch('/api/profile', {
        method: 'GET',
        headers: { Accept: 'application/json' },
    });

    if (!response.ok) {
        throw new ProfileRequestError(await getErrorMessage(response, 'Failed to load user profile.'), response.status);
    }

    return normalizeUserProfile(await response.json() as Partial<UserProfile>);
};

export const updateCurrentUserProfile = async (
    attributes: Record<string, unknown>
): Promise<UserProfile> => {
    const response = await fetch('/api/profile', {
        method: 'PUT',
        headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
        },
        body: JSON.stringify({ attributes }),
    });

    if (!response.ok) {
        throw new ProfileRequestError(await getErrorMessage(response, 'Failed to update user profile.'), response.status);
    }

    return normalizeUserProfile(await response.json() as Partial<UserProfile>);
};

export const updateCurrentUserPassword = async (currentPassword: string, newPassword: string): Promise<void> => {
    const response = await fetch('/api/profile/password', {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
        },
        body: JSON.stringify({
            name: 'password',
            currentValue: currentPassword || undefined,
            newValue: newPassword,
        }),
    });

    if (!response.ok) {
        throw new ProfileRequestError(await getErrorMessage(response, 'Failed to update password.'), response.status);
    }
};
