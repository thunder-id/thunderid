// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventbus

// Initialize creates the event bus with the registry and the stopper that only the composition root holds.
// The bus offers only BestEffort delivery.
func Initialize() (EventBusInterface, RegistryInterface, StopperInterface) {
	return newEventBusService(nil)
}

// InitializeWithStore creates the event bus, as Initialize does, that also offers AtLeastOnce delivery
// through store.
func InitializeWithStore(store DeliveryStore) (EventBusInterface, RegistryInterface, StopperInterface) {
	return newEventBusService(store)
}
