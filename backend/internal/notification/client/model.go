// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

// emailHTTPRequest is the JSON body an HTTP email provider receives for a rendered email.
type emailHTTPRequest struct {
	From        *emailHTTPAddress  `json:"from,omitempty"`
	To          []emailHTTPAddress `json:"to"`
	Subject     string             `json:"subject"`
	Body        string             `json:"body"`
	ContentType string             `json:"contentType"`
}

// emailHTTPAddress is the sender or a recipient of an HTTP email provider request. A recipient has
// no name today; the field is there so one can be added without changing the shape.
type emailHTTPAddress struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

// emailHTTPHeader is one static header as it is stored: an entry of a JSON array.
type emailHTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
