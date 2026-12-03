// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package common defines shared constants for authentication providers.
package common

import "strings"

const (
	// UserAttributeUserID is the attribute key used to identify the user ID.
	UserAttributeUserID = "userID"
	// ClaimSub is the key carrying the identity provider's subject (sub) claim in authentication results.
	ClaimSub = "sub"
	// UserAttributeFederatedIdpID is the token key carrying the identity provider connection a
	// federated authentication ran against. Paired with ClaimSub it names a federated
	// identity; neither key is a credential type and nothing dispatches on them.
	UserAttributeFederatedIdpID = "federatedIdpId"
	// AccountLinkingFiltersKey is the federated token key carrying the connection's account-linking
	// lookups: an ordered list of attribute filters, any one of which may name the local user. Each
	// filter is a flat map of local attribute to value whose entries must all match.
	AccountLinkingFiltersKey = "accountLinkingFilters"
)

// IsFederatedToken reports whether a token names a federated identity. Both halves are required,
// because a subject is unique only within the connection that issued it.
func IsFederatedToken(token any) bool {
	parsed, ok := token.(map[string]interface{})
	if !ok {
		return false
	}
	idpID, _ := parsed[UserAttributeFederatedIdpID].(string)
	sub, _ := parsed[ClaimSub].(string)
	return idpID != "" && sub != ""
}

// AccountLinkingFilters returns the account-linking filters a token carries, or nil when it carries none. A token
// decoded from JSON holds them as []interface{}.
func AccountLinkingFilters(token map[string]interface{}) []map[string]interface{} {
	switch raw := token[AccountLinkingFiltersKey].(type) {
	case []map[string]interface{}:
		return raw
	case []interface{}:
		filters := make([]map[string]interface{}, 0, len(raw))
		for _, entry := range raw {
			if filter, ok := entry.(map[string]interface{}); ok && len(filter) > 0 {
				filters = append(filters, filter)
			}
		}
		return filters
	default:
		return nil
	}
}

// IsFederatedCredential reports whether the credentials authenticate a federated identity: an external
// provider's authorization code or a verified presentation. Both resolve through recorded links.
func IsFederatedCredential(credentials map[string]interface{}) bool {
	_, federated := credentials[CredentialTypeFederated]
	_, presented := credentials[CredentialTypeOpenID4VP]
	return federated || presented
}

// SystemAttrCredentialUpdatedAt is the entity system-attribute key recording when the entity's
// authentication credential last changed: a user's password, or a client secret.
const SystemAttrCredentialUpdatedAt = "credentialUpdatedAt" // #nosec G101 -- attribute key, not a secret

// SystemAttrLinkedIDs is the server-owned entity system-attribute key holding the entity's links
// to identity provider subjects, keyed by connection ID and then by subject:
//
//	{"linkedIds": {"<idpId>": {"<sub>": {}}}}
const SystemAttrLinkedIDs = "linkedIds"

// SystemAttrValidUntil is the server-owned entity system-attribute key holding the instant the
// entity's lifespan ends, as a UTC RFC 3339 timestamp. Only the service that owns the
// entity type writes it.
const SystemAttrValidUntil = "validUntil"

// UnboundedValidUntil is the stored value of a lifespan that never ends.
const UnboundedValidUntil = "9999-12-31T23:59:59Z"

// MaxAccountLinkingFilters bounds the lookup filters one federated sign-in's account linking may
// build, and so the provider lookups it runs. Each linking attribute multiplies the count by the
// local attributes it matches on.
const MaxAccountLinkingFilters = 10

// IsReservedLookupAttribute reports whether an attribute name is server-owned and must never come
// from external input into an entity lookup.
func IsReservedLookupAttribute(name string) bool {
	switch name {
	case UserAttributeUserID, UserAttributeFederatedIdpID, SystemAttrCredentialUpdatedAt, SystemAttrLinkedIDs:
		return true
	}
	return strings.HasPrefix(name, SystemAttrLinkedIDs+".")
}

// Credential type keys used in the credentials map passed to the authentication providers.
const (
	// CredentialTypeProvisionedEntityID identifies an entity provisioned earlier in the same flow.
	CredentialTypeProvisionedEntityID = "provisionedEntityID"
	// CredentialTypePasskey identifies a passkey credential.
	CredentialTypePasskey = "passkey"
	// CredentialTypeTOTP identifies an authenticator app (TOTP) code.
	CredentialTypeTOTP = "totp"
	// CredentialTypeOTP identifies a one time password.
	CredentialTypeOTP = "otp"
	// CredentialTypeFederated identifies an authorization code from an external identity provider.
	CredentialTypeFederated = "federated"
	// CredentialTypeMagicLink identifies a magic link token.
	CredentialTypeMagicLink = "magiclink"
	// CredentialTypeOpenID4VP identifies a verifiable presentation.
	CredentialTypeOpenID4VP = "openid4vp"
	// CredentialTypeClientSecret is the client secret of an application or agent.
	CredentialTypeClientSecret = "clientSecret"
	// CredentialTypeFlowSecret is the flow secret authenticating flow initiation.
	CredentialTypeFlowSecret = "flowSecret"
	// CredentialTypeExtensionVerifiedEntityID identifies an entity an extension auth resolver
	// resolved from an external service's verified answer.
	CredentialTypeExtensionVerifiedEntityID = "extensionVerifiedEntityID"
)

// InternalCredentialTypes are the credential types providers dispatch on by key name. Every
// dispatched type belongs here, otherwise an API client can select that authentication mechanism
// directly and bypass the flow that owns it.
var InternalCredentialTypes = []string{
	CredentialTypeProvisionedEntityID,
	CredentialTypePasskey,
	CredentialTypeTOTP,
	CredentialTypeOTP,
	CredentialTypeFederated,
	CredentialTypeMagicLink,
	CredentialTypeOpenID4VP,
	CredentialTypeExtensionVerifiedEntityID,
}

// SystemCredentialTypes are machine credentials of an application or agent. The entity layer
// verifies credentials by key name across the merged schema and system credentials, so these
// authenticate the owning entity through any credential verification path.
var SystemCredentialTypes = []string{
	CredentialTypeClientSecret,
	CredentialTypeFlowSecret,
}

// FindReservedCredentialType returns the first credential type reserved for internal use, and
// whether one was found. Callers accepting a client supplied credentials map must reject on true.
func FindReservedCredentialType(credentials map[string]interface{}) (string, bool) {
	for _, reserved := range InternalCredentialTypes {
		if _, ok := credentials[reserved]; ok {
			return reserved, true
		}
	}
	for _, reserved := range SystemCredentialTypes {
		if _, ok := credentials[reserved]; ok {
			return reserved, true
		}
	}
	return "", false
}

// ClaimSessionValues is the reserved authenticated-claims key a provider returns SessionValues under.
// Flows read it into their runtime data instead of copying it as a claim.
const ClaimSessionValues = "__sessionValues"
