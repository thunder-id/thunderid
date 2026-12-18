// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import "encoding/json"

// OpenID4VCSettings is the VC settings of one project: the blocks of the deployment's openid4vc server
// configuration section the project replaces. A project has at most one.
type OpenID4VCSettings struct {
	ID         string          `json:"id"`
	ProjectID  string          `json:"projectId"`
	Settings   json.RawMessage `json:"settings"`
	CreatedAt  string          `json:"createdAt"`
	UpdatedAt  string          `json:"updatedAt"`
	IsReadOnly bool            `json:"isReadOnly"`
}

// CreateOpenID4VCSettingsRequest is the request body that creates a settings record.
type CreateOpenID4VCSettingsRequest struct {
	ProjectID string          `json:"projectId"`
	Settings  json.RawMessage `json:"settings"`
}

// CreateOpenID4VCSettingsRequestWithID is the service-level request that creates a settings record, with an optional
// ID. An import names the ID; the API leaves it to the server.
type CreateOpenID4VCSettingsRequestWithID struct {
	ID        string          `json:"id,omitempty"`
	ProjectID string          `json:"projectId"`
	Settings  json.RawMessage `json:"settings"`
}

// UpdateOpenID4VCSettingsRequest is the request body that replaces a settings record's settings. The project of a
// settings record cannot change: a projectId, when given, must be the settings record's own.
type UpdateOpenID4VCSettingsRequest struct {
	ProjectID string          `json:"projectId,omitempty"`
	Settings  json.RawMessage `json:"settings"`
}

// openID4VCSettingsDocument is a settings record as a declarative resource file or an import document writes it. The
// settings are a mapping, or a JSON string.
type openID4VCSettingsDocument struct {
	ID        string      `yaml:"id"`
	ProjectID string      `yaml:"projectId"`
	Settings  interface{} `yaml:"settings"`
}

// OpenID4VCSettingsListResponse is the response that lists settings records, each with its settings.
type OpenID4VCSettingsListResponse struct {
	TotalResults      int                 `json:"totalResults"`
	StartIndex        int                 `json:"startIndex"`
	Count             int                 `json:"count"`
	OpenID4VCSettings []OpenID4VCSettings `json:"openid4vcSettings"`
	Links             []LinkResponse      `json:"links"`
}

// LinkResponse is a pagination link.
type LinkResponse struct {
	Href string `json:"href"`
	Rel  string `json:"rel"`
}

// Link is a pagination link.
type Link struct {
	Href string
	Rel  string
}

// OpenID4VCSettingsList is a page of settings records.
type OpenID4VCSettingsList struct {
	TotalResults      int
	StartIndex        int
	Count             int
	OpenID4VCSettings []OpenID4VCSettings
	Links             []Link
}
