// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package preauthcode holds the state of OpenID4VCI pre-authorized codes, shared by the credential
// issuer that creates them in a credential offer and the token endpoint that redeems them.
package preauthcode

import "github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

// Initialize returns the pre-authorized code store backed by the runtime store, so the replica that creates
// an offer and the one that redeems its code may differ.
func Initialize(runtimeStore providers.RuntimeStoreProvider) StoreInterface {
	return newStore(runtimeStore)
}
