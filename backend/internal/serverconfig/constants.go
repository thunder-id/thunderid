// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package serverconfig provides the server-wide configuration store and service layer.
package serverconfig

// ConfigName identifies a server-wide configuration section.
type ConfigName string

const (
	// ConfigNameCORS is the configuration key for runtime-mutable CORS allowed origins.
	ConfigNameCORS ConfigName = "cors"
	// ConfigNameDefaultResourceServer is the configuration key for the default resource server.
	ConfigNameDefaultResourceServer ConfigName = "defaultResourceServer"
	// ConfigNameSession is the configuration key for the SSO session lifetime timeouts.
	ConfigNameSession ConfigName = "session"
	// ConfigNameFlow is the configuration key for the flow defaults.
	ConfigNameFlow ConfigName = "flow"
	// ConfigNameCSP is the configuration key for the deny-first Content-Security-Policy baseline.
	ConfigNameCSP ConfigName = "csp"
	// ConfigNameAccountAccess is the configuration key for the automatic account-lockout policy.
	ConfigNameAccountAccess ConfigName = "accountAccess"
	// ConfigNameNotification is the configuration key for the notification defaults.
	ConfigNameNotification ConfigName = "notification"
	// ConfigNameGateway is the configuration key for how a control plane deploys to its gateways.
	ConfigNameGateway ConfigName = "gateway"
	// ConfigNameOpenID4VC is the configuration key for the OpenID for verifiable credentials settings: trusted wallet
	// providers, key attestation, pre-authorized code and status list policies.
	ConfigNameOpenID4VC ConfigName = "openid4vc"
)

// supportedConfigNames lists all the supported server configuration names.
var supportedConfigNames = []ConfigName{
	ConfigNameCORS,
	ConfigNameDefaultResourceServer,
	ConfigNameSession,
	ConfigNameFlow,
	ConfigNameCSP,
	ConfigNameAccountAccess,
	ConfigNameNotification,
	ConfigNameGateway,
	ConfigNameOpenID4VC,
}

// IsPortable reports whether the section moves with the configuration: it is exported, captured into
// versions and imported. A section that sets how this server itself deploys, such as gateway, stays on
// the server it is set on.
func (n ConfigName) IsPortable() bool {
	return n != ConfigNameGateway
}

// IsValid reports whether the config name is one of the supported values.
func (n ConfigName) IsValid() bool {
	for _, supported := range supportedConfigNames {
		if n == supported {
			return true
		}
	}
	return false
}
