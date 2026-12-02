// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

// Receiver is what an adapter may know about the receiver a renderer builds requests for.
type Receiver struct {
	// DispatcherID is the id of the dispatcher sending to the receiver.
	DispatcherID string
	// URL is the receiver's endpoint, as configured.
	URL string
}

// Request is one HTTP POST a dispatcher makes to its receiver's URL for an adapter. The dispatcher adds the
// receiver's credentials.
type Request struct {
	// ContentType is the media type of Body.
	ContentType string
	Body        []byte
	// Key names the request in logs, for example "<event id>/2". It never carries user data.
	Key string
}
