// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package consent provides the consent persistence and service layer.
package consent

import (
	"fmt"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

// SetOfflineSessionTerminator connects consent withdrawal to the existing session lifecycle.
// It is called after both services are constructed to avoid a package-level initialization cycle.
func SetOfflineSessionTerminator(service ConsentServiceInterface, terminator OfflineSessionTerminator) error {
	svc, ok := service.(*consentService)
	if !ok {
		return fmt.Errorf("consent service does not support offline session termination")
	}
	if terminator == nil {
		return fmt.Errorf("offline session terminator is required")
	}
	svc.offlineSessionTerminator = terminator
	return nil
}

// Initialize constructs the consent service.
//
// bus is required: the service publishes the audit event of every consent it creates or updates on it.
func Initialize(
	inboundClientProvider InboundClientProvider, bus eventbus.EventBusInterface,
) (ConsentServiceInterface, error) {
	if bus == nil {
		return nil, errNilEventBus
	}
	return newConsentService(inboundClientProvider, bus)
}
