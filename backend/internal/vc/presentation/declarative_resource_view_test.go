// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

func viewDocument(t *testing.T, content string) *yaml.Node {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(content), &root))
	return root.Content[0]
}

// An exported presentation definition is shown as a read returns it, with its references as they are.
func TestViewResourceShowsAnExportedDefinitionAsItsRead(t *testing.T) {
	dto := &PresentationDefinitionDTO{
		ID: "pd-1", Handle: "employee-check", OUID: "ou-1", Name: "Employee check",
		VCT: "var:PRESENTATION_DEFINITION_EMPLOYEE_CHECK_VCT", Format: DefaultCredentialFormat,
		RequestedClaims: []string{"email"}, MandatoryClaims: []string{"email"}, OptionalClaims: []string{"name"},
		ClaimValues:    map[string][]string{"department": {"engineering"}},
		TrustedIssuers: []string{"corp-issuer"},
	}
	exported, err := yaml.Marshal(dto)
	require.NoError(t, err)

	service := NewPresentationDefinitionServiceInterfaceMock(t)
	service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(&ResolvedIssuers{CanSignIn: true}, nil)

	view, err := newDefinitionExporter(service).ViewResource(context.Background(),
		viewDocument(t, "resource_type: presentation_definition\n"+string(exported)))

	require.NoError(t, err)
	assert.Equal(t, toResponse(*dto, true), view)
}

// A document that is not a presentation definition is refused.
func TestViewResourceRefusesAnUnreadableDocument(t *testing.T) {
	exporter := newDefinitionExporter(nil)

	_, err := exporter.ViewResource(context.Background(), viewDocument(t, "handle: [not, a, handle]"))
	assert.Error(t, err)
}

// A definition whose issuers cannot be resolved is shown as unable to sign in.
func TestViewResourceShowsUnresolvableIssuersAsCannotSignIn(t *testing.T) {
	service := NewPresentationDefinitionServiceInterfaceMock(t)
	service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(nil, &tidcommon.InternalServerError)

	view, err := newDefinitionExporter(service).ViewResource(context.Background(),
		viewDocument(t, "resource_type: presentation_definition\nid: pd-1\nhandle: h\ntrustedIssuers: [i-1]\n"))

	require.NoError(t, err)
	assert.False(t, view.(presentationDefinitionResponse).CanSignIn)
}
