// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package verifier provides the registry of verifiable credential (VC) verifiers keyed by credential format.
package verifier

import (
	"fmt"
	"sync"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// VCVerifierRegistryInterface resolves the VC verifier responsible for a credential format.
// Exactly one verifier is registered per format.
type VCVerifierRegistryInterface interface {
	// Register registers verifier as the verifier for format, replacing any verifier registered for it.
	Register(format string, verifier providers.VCVerifierProvider) error
	// GetVerifier returns the verifier registered for format.
	GetVerifier(format string) (providers.VCVerifierProvider, error)
}

var _ VCVerifierRegistryInterface = (*vcVerifierRegistry)(nil)

type vcVerifierRegistry struct {
	mu        sync.RWMutex
	verifiers map[string]providers.VCVerifierProvider
}

// newVCVerifierRegistry creates an empty VC verifier registry.
func newVCVerifierRegistry() VCVerifierRegistryInterface {
	return &vcVerifierRegistry{verifiers: make(map[string]providers.VCVerifierProvider)}
}

// Register registers verifier for format, replacing any verifier registered for it, such as a built-in one.
func (f *vcVerifierRegistry) Register(format string, verifier providers.VCVerifierProvider) error {
	if format == "" || verifier == nil {
		return fmt.Errorf("%w: format and verifier are required", ErrInvalidRegistration)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verifiers[format] = verifier
	return nil
}

// GetVerifier returns the verifier registered for format.
func (f *vcVerifierRegistry) GetVerifier(format string) (providers.VCVerifierProvider, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	verifier, ok := f.verifiers[format]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrVerifierNotFound, format)
	}
	return verifier, nil
}
