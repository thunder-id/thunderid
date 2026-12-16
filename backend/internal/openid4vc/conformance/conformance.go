// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package conformance defines the conformance profiles a credential configuration can follow: the norm whose
// requirements apply to the credentials it issues. A profile set on one replaces the deployment-wide default
// (the haip_strict setting) for it alone. Profiles build on each other: openid is the baseline, haip adds the
// OpenID4VC High Assurance Interoperability Profile 1.0, and eudi adds the European Digital Identity
// requirements on top of it.
package conformance

import (
	"fmt"
	"strings"
)

// Profile names the norm a credential configuration follows.
type Profile string

// Profiles. The empty profile follows the deployment default.
const (
	// Default follows the deployment-wide setting (openid4vci.haip_strict).
	Default Profile = ""
	// OpenID follows the OpenID4VCI specification, without the HAIP restrictions.
	OpenID Profile = "openid"
	// HAIP follows the OpenID4VC High Assurance Interoperability Profile 1.0.
	HAIP Profile = "haip"
	// EUDI follows the European Digital Identity wallet requirements, which include the HAIP ones.
	EUDI Profile = "eudi"
)

// Parse returns the profile a value names. Empty is the deployment default; case and surrounding space do not
// matter.
func Parse(value string) (Profile, error) {
	switch p := Profile(strings.ToLower(strings.TrimSpace(value))); p {
	case Default, OpenID, HAIP, EUDI:
		return p, nil
	default:
		return "", fmt.Errorf("conformance profile %q is not one of openid, haip, eudi", value)
	}
}

// Resolve returns the profile in force: p when it names one, and otherwise the default the settings set,
// which is itself empty when the deployment leaves the choice to its startup configuration.
func (p Profile) Resolve(settingsDefault Profile) Profile {
	if p == Default {
		return settingsDefault
	}
	return p
}

// IsHAIP reports whether HAIP 1.0 applies: the profile asks for it (haip, and eudi which includes it), or
// it leaves the choice to the deployment, whose default is deploymentDefault. The openid profile turns it
// off even on a HAIP deployment.
func (p Profile) IsHAIP(deploymentDefault bool) bool {
	switch p {
	case HAIP, EUDI:
		return true
	case OpenID:
		return false
	default:
		return deploymentDefault
	}
}

// IsEUDI reports whether the European Digital Identity requirements apply. They are never a deployment
// default: only a profile asks for them.
func (p Profile) IsEUDI() bool {
	return p == EUDI
}
