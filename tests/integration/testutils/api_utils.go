// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"
)

// FlowSecretRegistry maps application IDs to their plaintext Flow Secrets as returned at creation
// time. Populated by CreateApplication; consumed by flow initiation helpers that need to present
// the Flow Secret on behalf of non-redirect test applications.
var (
	flowSecretRegistryMu sync.RWMutex
	flowSecretRegistry   = map[string]string{}
)

// GetFlowSecret returns the Flow Secret stored for an application ID, or "" if none.
func GetFlowSecret(appID string) string {
	flowSecretRegistryMu.RLock()
	defer flowSecretRegistryMu.RUnlock()
	return flowSecretRegistry[appID]
}

// TestServerURL is the server under test. Each test group runs its own server, on the port the
// runner passes in SERVER_PORT.
var TestServerURL = "https://localhost:" + ServerPort()

const (
	// SystemResourceIdentifier is the identifier of the bootstrapped System resource server
	// (backend/cmd/server/bootstrap/01-default-resources.yaml). The CONSOLE app binds its tokens
	// to this resource server via the RFC 8707 resource parameter, mirroring the console runtime
	// config (frontend/apps/console/public/config.js).
	SystemResourceIdentifier = "https://localhost:8090/mcp"

	// FlowSecretHeaderName is the header used to present a Flow Secret to /flow/execute.
	FlowSecretHeaderName = "Flow-Secret"
)

// GetHTTPClient returns a configured HTTP client for test requests with automatic auth injection
func GetHTTPClient() *http.Client {
	return NewHTTPClientWithTokenProvider(GetAccessToken)
}

// GetNoRedirectHTTPClient returns an HTTP client that does not follow redirects.
func GetNoRedirectHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 30 * time.Second,
	}
}

// GetManagementAPIKeyHTTPClient returns an HTTP client that presents the management API key, as a
// deployment pipeline does when it imports into a data plane.
func GetManagementAPIKeyHTTPClient() *http.Client {
	client := GetNoRedirectHTTPClient()
	client.Transport = &managementAPIKeyTransport{base: client.Transport}
	return client
}

// managementAPIKeyTransport adds the management API key to every request.
type managementAPIKeyTransport struct {
	base http.RoundTripper
}

// RoundTrip sends the request with the management API key in its header.
func (t *managementAPIKeyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(ManagementAPIKeyHeader, ManagementAPIKey)
	return t.base.RoundTrip(req)
}

// CreateUserType creates a user type via API and returns the schema ID
func CreateUserType(schema UserType) (string, error) {
	if !schema.AllowSelfRegistration {
		schema.AllowSelfRegistration = true
	}

	payload, err := json.Marshal(schema)
	if err != nil {
		return "", fmt.Errorf("failed to marshal user type: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/user-types", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdSchema map[string]interface{}
	err = json.Unmarshal(bodyBytes, &createdSchema)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	schemaID, ok := createdSchema["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return schemaID, nil
}

// CreateAgentType installs the given schema on the bootstrap `default` agent type and returns its ID.
// Suites share that agent type: this helper creates it when it is absent and otherwise updates it
// (PUT), which also moves it to the schema's organization unit, so each suite's schema fixture takes
// effect. The caller's `Handle` is ignored. It is always coerced to `default`. A suite that needs an
// agent type of its own creates one with CreateNewAgentType instead.
func CreateAgentType(schema UserType) (string, error) {
	schema.Handle = "default"

	id, err := postAgentType(schema)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, errAgentTypeHandleConflict) {
		return "", err
	}

	existingID, lookupErr := findDefaultAgentTypeID()
	if lookupErr != nil {
		return "", lookupErr
	}
	if updateErr := putAgentType(existingID, schema); updateErr != nil {
		return "", updateErr
	}
	return existingID, nil
}

// CreateNewAgentType creates an agent type with the schema's own handle in the schema's organization
// unit and returns its ID. It neither coerces the handle nor updates an existing agent type, so the
// caller owns the agent type and removes it with DeleteAgentType. An organization unit can have only one
// agent type, so the schema's organization unit must not have one yet.
func CreateNewAgentType(schema UserType) (string, error) {
	return postAgentType(schema)
}

// DeleteAgentType deletes an agent type by ID.
func DeleteAgentType(agentTypeID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/agent-types/"+agentTypeID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete agent type: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// AgentTypeSnapshot captures the shared `default` agent type so a suite that mutates it can put
// it back. It holds every mutable field, not just the schema: an entity-type update replaces the
// whole record, so any field left out of the restore payload is silently reset to its zero value.
// The schema in particular cannot come from the list endpoint, which omits it.
type AgentTypeSnapshot struct {
	ID                    string
	DisplayName           string
	OUID                  string
	AllowSelfRegistration bool
	SystemAttributes      map[string]interface{}
	Schema                map[string]interface{}
}

// SnapshotAgentType reads the current `default` agent type from the detail endpoint. Suites that
// call CreateAgentType mutate the `default` agent type every other suite shares, so they must snapshot
// before and RestoreAgentType after, otherwise the schema and OU they installed leak into later packages.
func SnapshotAgentType() (*AgentTypeSnapshot, error) {
	id, err := findDefaultAgentTypeID()
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("GET", fmt.Sprintf("%s/agent-types/%s", TestServerURL, id), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create agent type request: %w", err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch agent type: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read agent type response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200 fetching agent type, got %d: %s",
			resp.StatusCode, string(body))
	}

	var detail struct {
		ID                    string                 `json:"id"`
		DisplayName           string                 `json:"displayName"`
		OUID                  string                 `json:"ouId"`
		AllowSelfRegistration bool                   `json:"allowSelfRegistration"`
		SystemAttributes      map[string]interface{} `json:"systemAttributes"`
		Schema                map[string]interface{} `json:"schema"`
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		return nil, fmt.Errorf("failed to parse agent type: %w", err)
	}

	return &AgentTypeSnapshot{
		ID:                    detail.ID,
		DisplayName:           detail.DisplayName,
		OUID:                  detail.OUID,
		AllowSelfRegistration: detail.AllowSelfRegistration,
		SystemAttributes:      detail.SystemAttributes,
		Schema:                detail.Schema,
	}, nil
}

// RestoreAgentType puts a snapshot back, then re-reads the type to confirm its OU resolves. If the
// snapshot's OU no longer exists, because a suite pointed the `default` agent type at an OU it then deleted,
// the type is restored against the bootstrap `default` OU instead so the PUT cannot fail on a
// dangling reference.
func RestoreAgentType(snapshot *AgentTypeSnapshot) error {
	if snapshot == nil {
		return errors.New("agent type snapshot is nil")
	}

	ouID := snapshot.OUID
	if _, err := GetOrganizationUnit(ouID); err != nil {
		bootstrapOUID, lookupErr := FindBootstrapOUID()
		if lookupErr != nil {
			return fmt.Errorf("snapshot OU %s is gone and the bootstrap OU is unavailable: %w",
				ouID, lookupErr)
		}
		ouID = bootstrapOUID
	}

	// Build the payload by hand rather than through UserType: its AllowSelfRegistration carries
	// `omitempty`, so a snapshotted `false` would be dropped, and it has no SystemAttributes field at
	// all. Either omission makes the server reset that field instead of restoring it.
	payload := map[string]interface{}{
		"handle":                "default",
		"displayName":           snapshot.DisplayName,
		"ouId":                  ouID,
		"allowSelfRegistration": snapshot.AllowSelfRegistration,
		"schema":                snapshot.Schema,
	}
	if snapshot.SystemAttributes != nil {
		payload["systemAttributes"] = snapshot.SystemAttributes
	}

	if err := putAgentTypeRaw(snapshot.ID, payload); err != nil {
		return err
	}

	// Confirm the PUT actually applied. A 200 alone does not prove it: a partial or ignored update
	// would leave the calling suite's state installed and still look successful here.
	restored, err := SnapshotAgentType()
	if err != nil {
		return fmt.Errorf("failed to re-read the agent type after restoring it: %w", err)
	}
	if restored.ID != snapshot.ID {
		return fmt.Errorf("restored agent type has id %s, want %s", restored.ID, snapshot.ID)
	}
	if restored.DisplayName != snapshot.DisplayName {
		return fmt.Errorf("restored agent type has displayName %q, want %q",
			restored.DisplayName, snapshot.DisplayName)
	}
	if restored.OUID != ouID {
		return fmt.Errorf("restored agent type has ouId %s, want %s", restored.OUID, ouID)
	}
	if restored.AllowSelfRegistration != snapshot.AllowSelfRegistration {
		return fmt.Errorf("restored agent type has allowSelfRegistration %t, want %t",
			restored.AllowSelfRegistration, snapshot.AllowSelfRegistration)
	}
	if !reflect.DeepEqual(restored.SystemAttributes, snapshot.SystemAttributes) {
		return fmt.Errorf("restored agent type systemAttributes do not match the snapshot: got %v, want %v",
			restored.SystemAttributes, snapshot.SystemAttributes)
	}
	if !reflect.DeepEqual(restored.Schema, snapshot.Schema) {
		return fmt.Errorf("restored agent type schema does not match the snapshot: got %v, want %v",
			restored.Schema, snapshot.Schema)
	}
	if _, err := GetOrganizationUnit(restored.OUID); err != nil {
		return fmt.Errorf("restored agent type points at unresolvable OU %s: %w", restored.OUID, err)
	}
	return nil
}

var (
	defaultOUIDMu    sync.Mutex
	defaultOUIDCache string
)

// DefaultOUID returns the organization unit that owns the flows the shared helpers create when the caller names
// none. Every flow needs an owning organization unit, so these helpers use the long-lived bootstrap `default` one,
// which outlives every suite and never blocks a suite's own organization unit clean-up. The id is looked up once
// per process.
func DefaultOUID() (string, error) {
	defaultOUIDMu.Lock()
	defer defaultOUIDMu.Unlock()
	if defaultOUIDCache != "" {
		return defaultOUIDCache, nil
	}
	ouID, err := FindBootstrapOUID()
	if err != nil {
		return "", err
	}
	defaultOUIDCache = ouID
	return ouID, nil
}

// WithOU appends the ouId query parameter, which makes a flow read answer for that organization unit, to a path or URL.
func WithOU(rawURL, ouID string) string {
	separator := "?"
	if strings.Contains(rawURL, "?") {
		separator = "&"
	}
	return rawURL + separator + "ouId=" + url.QueryEscape(ouID)
}

// FindBootstrapOUID resolves the long-lived `default` organization unit seeded at bootstrap.
func FindBootstrapOUID() (string, error) {
	req, err := http.NewRequest("GET", TestServerURL+"/organization-units?limit=100", nil)
	if err != nil {
		return "", fmt.Errorf("failed to create OU list request: %w", err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to list organization units: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read OU list response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("expected status 200 listing organization units, got %d: %s",
			resp.StatusCode, string(body))
	}

	var list struct {
		OrganizationUnits []struct {
			ID     string `json:"id"`
			Handle string `json:"handle"`
		} `json:"organizationUnits"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return "", fmt.Errorf("failed to parse OU list: %w", err)
	}

	for _, ou := range list.OrganizationUnits {
		if ou.Handle == "default" {
			return ou.ID, nil
		}
	}
	return "", errors.New("bootstrap organization unit with handle 'default' not found")
}

var (
	connectionOUIDMu    sync.Mutex
	connectionOUIDCache string
)

// DefaultConnectionOUID returns the organization unit that owns the identity-provider connections the shared
// create helpers (CreateIDP) make when the caller names none. Every identity-provider connection needs an
// owning organization unit, so these helpers use the long-lived bootstrap `default` one, which outlives every
// suite and never blocks a suite's own OU cleanup. The id is looked up once per process.
func DefaultConnectionOUID() (string, error) {
	connectionOUIDMu.Lock()
	defer connectionOUIDMu.Unlock()
	if connectionOUIDCache != "" {
		return connectionOUIDCache, nil
	}
	ouID, err := FindBootstrapOUID()
	if err != nil {
		return "", err
	}
	connectionOUIDCache = ouID
	return ouID, nil
}

var errAgentTypeHandleConflict = errors.New("agent type handle conflict")

func postAgentType(schema UserType) (string, error) {
	payload, err := json.Marshal(schema)
	if err != nil {
		return "", fmt.Errorf("failed to marshal agent type: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/agent-types", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode == http.StatusConflict {
		return "", errAgentTypeHandleConflict
	}
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdSchema map[string]interface{}
	if err = json.Unmarshal(bodyBytes, &createdSchema); err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}
	id, ok := createdSchema["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return id, nil
}

func putAgentType(schemaID string, schema UserType) error {
	return putAgentTypeRaw(schemaID, schema)
}

// putAgentTypeRaw updates an agent type from an arbitrary payload, so a caller can send fields that
// the UserType struct drops or does not model.
func putAgentTypeRaw(schemaID string, body interface{}) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal agent type: %w", err)
	}
	req, err := http.NewRequest("PUT",
		fmt.Sprintf("%s/agent-types/%s", TestServerURL, schemaID), bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(body))
	}
	return nil
}

func findDefaultAgentTypeID() (string, error) {
	req, err := http.NewRequest("GET", TestServerURL+"/agent-types?limit=100", nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to list agent types: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(body))
	}

	var list struct {
		Types []struct {
			ID     string `json:"id"`
			Handle string `json:"handle"`
		} `json:"types"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return "", fmt.Errorf("failed to parse list response: %w. Response: %s", err, string(body))
	}
	for _, s := range list.Types {
		if s.Handle == "default" {
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("default agent type not found in list. Response: %s", string(body))
}

// CreateUser creates a user via API and returns the user ID
func CreateUser(user User) (string, error) {
	userJSON, err := json.Marshal(user)
	if err != nil {
		return "", fmt.Errorf("failed to marshal user: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/users", bytes.NewReader(userJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdUser map[string]interface{}
	err = json.Unmarshal(bodyBytes, &createdUser)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	userID, ok := createdUser["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return userID, nil
}

// ListUserTypes returns every user type visible to the caller, each with its schema.
//
// The listing endpoint omits the schema, so each type is fetched individually. Seeding reads every user
// type in the deployment, so tests asserting seeded defaults use this to check the precondition their
// expectation depends on rather than assuming no other suite left a type behind.
func ListUserTypes() ([]UserType, error) {
	body, err := getJSON(TestServerURL + "/user-types?limit=100")
	if err != nil {
		return nil, err
	}

	var listing struct {
		TotalResults int `json:"totalResults"`
		Types        []struct {
			ID     string `json:"id"`
			Handle string `json:"handle"`
		} `json:"types"`
	}
	if err := json.Unmarshal(body, &listing); err != nil {
		return nil, fmt.Errorf("failed to parse user type listing: %w. Response: %s", err, string(body))
	}
	// Callers use this as a deployment-wide precondition, so a truncated page must not read as the whole
	// deployment.
	if listing.TotalResults > len(listing.Types) {
		return nil, fmt.Errorf("user type listing is truncated: %d of %d returned; raise the limit",
			len(listing.Types), listing.TotalResults)
	}

	userTypes := make([]UserType, 0, len(listing.Types))
	for _, item := range listing.Types {
		detail, err := getJSON(fmt.Sprintf("%s/user-types/%s", TestServerURL, item.ID))
		if err != nil {
			return nil, fmt.Errorf("failed to read user type %q: %w", item.Handle, err)
		}
		var userType UserType
		if err := json.Unmarshal(detail, &userType); err != nil {
			return nil, fmt.Errorf("failed to parse user type %q: %w. Response: %s", item.Handle, err, string(detail))
		}
		userTypes = append(userTypes, userType)
	}
	return userTypes, nil
}

// IsAttributeUnique reports whether the named schema attribute is declared unique on this user type.
func (u UserType) IsAttributeUnique(attribute string) bool {
	definition, ok := u.Schema[attribute].(map[string]interface{})
	if !ok {
		return false
	}
	unique, _ := definition["unique"].(bool)
	return unique
}

// getJSON performs an authenticated GET and returns the raw body, failing on any non-200 status.
func getJSON(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

// DeleteUserType deletes a user type by ID
func DeleteUserType(schemaID string) error {
	req, err := http.NewRequest("DELETE", fmt.Sprintf("%s/user-types/%s", TestServerURL, schemaID), nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete user type: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(body))
	}

	return nil
}

// DeleteUser deletes a user by ID
func DeleteUser(userID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/users/"+userID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(body))
	}
	return nil
}

// CreateMultipleUsers creates multiple users and returns their IDs
func CreateMultipleUsers(users ...User) ([]string, error) {
	var userIDs []string

	for i, user := range users {
		userID, err := CreateUser(user)
		if err != nil {
			// Cleanup already created users on failure
			for _, createdID := range userIDs {
				DeleteUser(createdID)
			}
			return nil, fmt.Errorf("failed to create user %d: %w", i, err)
		}
		userIDs = append(userIDs, userID)
	}

	return userIDs, nil
}

// CleanupUsers deletes multiple users
func CleanupUsers(userIDs []string) error {
	var errs []error

	for _, userID := range userIDs {
		if userID != "" {
			if err := DeleteUser(userID); err != nil {
				errs = append(errs, fmt.Errorf("failed to delete user %s: %w", userID, err))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("cleanup errors: %v", errs)
	}

	return nil
}

// CreateApplication creates an application via API and returns the application ID
func CreateApplication(app Application) (string, error) {
	redirectURIs := app.RedirectURIs
	if len(redirectURIs) == 0 {
		redirectURIs = []string{"http://localhost:8080/callback"}
	}

	// The application type is required. Tests that do not care about the type default to full-stack,
	// whose flow behavior is derived from the OAuth config shape (matching what an untyped app used
	// to do). Tests exercising type-specific behavior set Type explicitly.
	appType := app.Type
	if appType == "" {
		appType = "fullstack"
	}

	inboundAuthConfig := app.InboundAuthConfig
	if len(inboundAuthConfig) == 0 && !app.Embedded {
		// Include token-exchange so the default test app is flow-native capable (eligible for a Flow
		// Secret and permitted to initiate flows), not a plain client_credentials-only M2M app.
		inboundAuthConfig = []map[string]interface{}{
			{
				"type": "oauth2",
				"config": map[string]interface{}{
					"clientId":     app.ClientID,
					"clientSecret": app.ClientSecret,
					"redirectUris": redirectURIs,
					"grantTypes":   []string{"client_credentials", "urn:ietf:params:oauth:grant-type:token-exchange"},
				},
			},
		}
	}

	appData := map[string]interface{}{
		"name":                      app.Name,
		"description":               app.Description,
		"ouId":                      app.OUID,
		"isRegistrationFlowEnabled": app.IsRegistrationFlowEnabled,
		"isRecoveryFlowEnabled":     app.IsRecoveryFlowEnabled,
		"authFlowId":                app.AuthFlowID,
		"deviceGrantFlowId":         app.DeviceGrantFlowID,
		"cibaFlowId":                app.CIBAFlowID,
		"registrationFlowId":        app.RegistrationFlowID,
		"recoveryFlowId":            app.RecoveryFlowID,
	}

	// Omit inboundAuthConfig entirely for embedded apps so they have no OAuth profile.
	if len(inboundAuthConfig) > 0 {
		appData["inboundAuthConfig"] = inboundAuthConfig
	}

	if app.SignOutFlowID != "" {
		appData["signOutFlowId"] = app.SignOutFlowID
	}

	if app.ProjectID != "" {
		appData["projectId"] = app.ProjectID
	}

	// Add allowed_user_types if provided
	if len(app.AllowedUserTypes) > 0 {
		appData["allowedUserTypes"] = app.AllowedUserTypes
	}

	// Add allowed_agent_types if provided
	if len(app.AllowedAgentTypes) > 0 {
		appData["allowedAgentTypes"] = app.AllowedAgentTypes
	}

	// Add subject attribute mapping if provided
	if len(app.SubjectAttribute) > 0 {
		appData["subjectAttribute"] = app.SubjectAttribute
	}

	// Add assertion config if provided
	if app.AssertionConfig != nil {
		appData["assertion"] = app.AssertionConfig
	}

	// Add login consent config if provided
	if app.LoginConsent != nil {
		appData["loginConsent"] = app.LoginConsent
	}

	// Add the application type (explicit, or defaulted to full-stack above).
	appData["type"] = appType

	// Add client-level attestation config if provided
	if app.Attestation != nil {
		appData["attestation"] = app.Attestation
	}

	appJSON, err := json.Marshal(appData)
	if err != nil {
		return "", fmt.Errorf("failed to marshal application: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/applications", bytes.NewReader(appJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdApp map[string]interface{}
	err = json.Unmarshal(bodyBytes, &createdApp)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	appID, ok := createdApp["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}

	if flowSecret, ok := createdApp["flowSecret"].(string); ok && flowSecret != "" {
		flowSecretRegistryMu.Lock()
		flowSecretRegistry[appID] = flowSecret
		flowSecretRegistryMu.Unlock()
	}

	return appID, nil
}

// DeleteApplication deletes an application by ID
func DeleteApplication(appID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/applications/"+appID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete application: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// ShareApplicationWithChildUnits shares an application with every organization unit beneath its owner.
func ShareApplicationWithChildUnits(appID string) error {
	return shareWithChildUnits("/applications/"+appID, "application")
}

// ShareResourceServerWithChildUnits shares a resource server with every organization unit beneath its owner, so roles
// there may hold its permissions.
func ShareResourceServerWithChildUnits(resourceServerID string) error {
	return shareWithChildUnits("/resource-servers/"+resourceServerID, "resource server")
}

// bootstrapSystemResourceServerID and bootstrapDefaultOUID are the System resource server and the default organization
// unit the server bootstraps; the default organization unit owns the System resource server.
const (
	bootstrapSystemResourceServerID = "01900000-0000-7000-8000-000000000020"
	bootstrapDefaultOUID            = "01900000-0000-7000-8000-000000000001"
)

// ShareSystemResourceServerWith adds an organization unit and everything beneath it to the System resource server's
// sharing, so roles there may hold its permissions and tokens for them may carry them. The bootstrap shares the System
// resource server with no organization unit. The unit must be the root of another tree, which the owner's policy
// reaches alone and which then reshares to its children, or a direct child of the default organization unit. The
// returned function takes the unit out of the policy again, and its reshare with it; call it once the roles holding
// System permissions there are gone, since the change is refused while they hold them.
func ShareSystemResourceServerWith(ouID string) (func() error, error) {
	ou, err := GetOrganizationUnit(ouID)
	if err != nil {
		return nil, fmt.Errorf("failed to read organization unit %s: %w", ouID, err)
	}
	section := "otherTreeRoots"
	unit := map[string]interface{}{"ouId": ouID}
	switch {
	case ou.Parent == nil || *ou.Parent == "":
	case *ou.Parent == bootstrapDefaultOUID:
		section = "childUnits"
		unit["reach"] = "subtree"
	default:
		return nil, fmt.Errorf("organization unit %s is neither a root nor a child of the default organization unit",
			ouID)
	}
	if err := editSystemResourceServerPolicy(func(policy map[string]interface{}) {
		sectionOf(policy, section)["units"] = append(unitsOf(policy, section), unit)
	}); err != nil {
		return nil, err
	}
	if section == "otherTreeRoots" {
		reshare := map[string]interface{}{"initiatingOuId": ouID, "childUnits": map[string]interface{}{"mode": "all"}}
		if err := postSharingPolicy("/resource-servers/"+bootstrapSystemResourceServerID, reshare); err != nil {
			return nil, fmt.Errorf("failed to reshare the System resource server beneath %s: %w", ouID, err)
		}
	}
	return func() error {
		return editSystemResourceServerPolicy(func(policy map[string]interface{}) {
			kept := make([]interface{}, 0)
			for _, u := range unitsOf(policy, section) {
				if named, _ := u.(map[string]interface{}); named["ouId"] != ouID {
					kept = append(kept, u)
				}
			}
			if len(kept) == 0 {
				delete(policy, section)
				return
			}
			sectionOf(policy, section)["units"] = kept
		})
	}, nil
}

// sectionOf returns a section of a sharing policy body, adding an empty selected one when the policy has none.
func sectionOf(policy map[string]interface{}, section string) map[string]interface{} {
	body, ok := policy[section].(map[string]interface{})
	if !ok {
		body = map[string]interface{}{"mode": "selected"}
		policy[section] = body
	}
	return body
}

// unitsOf returns the units a section of a sharing policy body names.
func unitsOf(policy map[string]interface{}, section string) []interface{} {
	body, _ := policy[section].(map[string]interface{})
	units, _ := body["units"].([]interface{})
	return units
}

// editSystemResourceServerPolicy rewrites the System resource server's own sharing policy with edit, creating it when
// there is none and deleting it when no section is left.
func editSystemResourceServerPolicy(edit func(policy map[string]interface{})) error {
	collection := TestServerURL + "/resource-servers/" + bootstrapSystemResourceServerID + "/sharing-policies"
	raw, err := getJSON(collection)
	if err != nil {
		return fmt.Errorf("failed to list the System resource server's sharing policies: %w", err)
	}
	var list struct {
		Policies []map[string]interface{} `json:"policies"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return fmt.Errorf("failed to decode the System resource server's sharing policies: %w", err)
	}

	var current map[string]interface{}
	for _, p := range list.Policies {
		if p["initiatingOuId"] == bootstrapDefaultOUID {
			current = p
		}
	}
	body := map[string]interface{}{}
	for _, section := range []string{"childUnits", "otherTreeRoots"} {
		if value, ok := current[section]; ok {
			body[section] = value
		}
	}
	edit(body)

	method, url := http.MethodPost, collection
	switch {
	case current != nil && len(body) == 0:
		method, url, body = http.MethodDelete, collection+"/"+current["id"].(string), nil
	case current != nil:
		method, url = http.MethodPut, collection+"/"+current["id"].(string)
		body["version"] = current["version"]
	}

	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to encode the System resource server's sharing policy: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return fmt.Errorf("failed to create the sharing request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to share the System resource server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("sharing the System resource server: status %d. Response: %s", resp.StatusCode,
			string(responseBody))
	}
	return nil
}

// shareWithChildUnits records a sharing policy reaching every organization unit beneath the owner of the resource at
// path.
func shareWithChildUnits(path, kind string) error {
	policy := map[string]interface{}{"childUnits": map[string]interface{}{"mode": "all"}}
	if err := postSharingPolicy(path, policy); err != nil {
		return fmt.Errorf("failed to share %s: %w", kind, err)
	}
	return nil
}

// ShareResourceServerWithOtherTreeRoots shares a resource server with the root organization units of other trees, so
// roles there may hold its permissions and tokens for them may carry them. It records the owner's policy, so call it
// once per resource server.
func ShareResourceServerWithOtherTreeRoots(resourceServerID string, rootOUIDs ...string) error {
	units := make([]map[string]interface{}, 0, len(rootOUIDs))
	for _, ouID := range rootOUIDs {
		units = append(units, map[string]interface{}{"ouId": ouID})
	}
	policy := map[string]interface{}{"otherTreeRoots": map[string]interface{}{"mode": "selected", "units": units}}
	if err := postSharingPolicy("/resource-servers/"+resourceServerID, policy); err != nil {
		return fmt.Errorf("failed to share resource server %s: %w", resourceServerID, err)
	}
	return nil
}

// ReshareResourceServerWithChildUnits has an organization unit the resource server is shared with share it onward with
// every unit beneath it, which a policy reaching another tree's root does not reach.
func ReshareResourceServerWithChildUnits(resourceServerID, ouID string) error {
	policy := map[string]interface{}{"initiatingOuId": ouID, "childUnits": map[string]interface{}{"mode": "all"}}
	if err := postSharingPolicy("/resource-servers/"+resourceServerID, policy); err != nil {
		return fmt.Errorf("failed to reshare resource server %s beneath %s: %w", resourceServerID, ouID, err)
	}
	return nil
}

// postSharingPolicy records a sharing policy of the resource at path.
func postSharingPolicy(path string, policy map[string]interface{}) error {
	body, err := json.Marshal(policy)
	if err != nil {
		return fmt.Errorf("failed to marshal sharing policy: %w", err)
	}
	req, err := http.NewRequest("POST", TestServerURL+path+"/sharing-policies", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create sharing request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to send sharing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// CreateOrganizationUnit creates an organization unit and returns the OU ID. A root OU on a data plane
// is imported with the management API key, as a deployment pipeline does; every other OU, and any OU on
// the Control Plane, is created via API.
func CreateOrganizationUnit(ou OrganizationUnit) (string, error) {
	if ou.Parent == nil && !IsControlPlaneRun() {
		return ImportRootOrganizationUnit(ou)
	}

	ouJSON, err := json.Marshal(ou)
	if err != nil {
		return "", fmt.Errorf("failed to marshal OU request: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/organization-units", bytes.NewReader(ouJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdOU map[string]interface{}
	err = json.Unmarshal(bodyBytes, &createdOU)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	ouID, ok := createdOU["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return ouID, nil
}

// ImportRootOrganizationUnit imports a root organization unit with the management API key, as a
// deployment pipeline does, and returns its ID. ou is any value that marshals to the organization
// unit's JSON fields.
func ImportRootOrganizationUnit(ou any) (string, error) {
	return importOrganizationUnit(ou, false)
}

// MoveOrganizationUnitToRoot makes an existing organization unit a root through an import with the
// management API key.
func MoveOrganizationUnitToRoot(id, handle, name string) error {
	_, err := importOrganizationUnit(map[string]any{
		"id": id, "handle": handle, "name": name, "parent": nil,
	}, true)
	return err
}

// importOrganizationUnit imports one organization unit with the management API key and returns its ID.
func importOrganizationUnit(ou any, upsert bool) (string, error) {
	return ImportResource("organization_unit", ou, upsert)
}

// ImportResource imports one resource of the given import resource type with the management API key,
// as a deployment pipeline does, and returns its ID. document is any value that marshals to the
// resource's JSON fields. Upsert updates the resource when it exists.
func ImportResource(resourceType string, document any, upsert bool) (string, error) {
	item, err := ImportResourceOutcome(resourceType, document, upsert)
	if err != nil {
		return "", err
	}
	if item.Status != "success" {
		return "", fmt.Errorf("%s import failed with %s: %s", resourceType, item.Code, item.Message)
	}
	return item.ResourceID, nil
}

// ImportResourceOutcome imports one resource as ImportResource does and returns the outcome of its
// item, whether it succeeded or not.
func ImportResourceOutcome(resourceType string, document any, upsert bool) (ImportItem, error) {
	documentJSON, err := json.Marshal(document)
	if err != nil {
		return ImportItem{}, fmt.Errorf("failed to marshal the %s: %w", resourceType, err)
	}
	var fields map[string]any
	if err := json.Unmarshal(documentJSON, &fields); err != nil {
		return ImportItem{}, fmt.Errorf("failed to build the %s import document: %w", resourceType, err)
	}
	fields["resource_type"] = resourceType
	content, err := json.Marshal(fields)
	if err != nil {
		return ImportItem{}, fmt.Errorf("failed to marshal the %s import document: %w", resourceType, err)
	}
	importResp, err := postManagementAPIKeyImport(ImportRequest{
		Content: string(content), Options: ImportOptions{Upsert: upsert, Target: "runtime"},
	})
	if err != nil {
		return ImportItem{}, err
	}
	if len(importResp.Results) != 1 {
		return ImportItem{}, fmt.Errorf("expected one %s import result, got %d", resourceType, len(importResp.Results))
	}
	return importResp.Results[0], nil
}

// DeleteImportedResource removes one resource of the given import resource type through an import
// with the management API key.
func DeleteImportedResource(resourceType, id string) error {
	item, err := DeleteImportedResourceOutcome(resourceType, id)
	if err != nil {
		return err
	}
	if item.Status != "success" {
		return fmt.Errorf("%s %s deletion through import failed with %s: %s", resourceType, id, item.Code,
			item.Message)
	}
	return nil
}

// DeleteImportedResourceOutcome removes a resource as DeleteImportedResource does and returns the
// outcome of its deletion, whether it succeeded or not.
func DeleteImportedResourceOutcome(resourceType, id string) (ImportItem, error) {
	importResp, err := postManagementAPIKeyImport(ImportRequest{
		Options:   ImportOptions{Target: "runtime"},
		Deletions: []ResourceDeletion{{ResourceType: resourceType, ID: id}},
	})
	if err != nil {
		return ImportItem{}, err
	}
	if len(importResp.Results) != 1 {
		return ImportItem{}, fmt.Errorf("expected one %s deletion result, got %d", resourceType,
			len(importResp.Results))
	}
	return importResp.Results[0], nil
}

// postManagementAPIKeyImport sends an import request with the management API key.
func postManagementAPIKeyImport(request ImportRequest) (*ImportResponse, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal the import request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, TestServerURL+"/import", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create the import request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetManagementAPIKeyHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send the import request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read the import response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}
	var importResp ImportResponse
	if err := json.Unmarshal(bodyBytes, &importResp); err != nil {
		return nil, fmt.Errorf("failed to parse the import response: %w. Response: %s", err, string(bodyBytes))
	}
	return &importResp, nil
}

// DeleteOrganizationUnit deletes an organization unit by ID
func DeleteOrganizationUnit(ouID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/organization-units/"+ouID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete organization unit: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200 or 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// DeleteOrganizationUnitByHandlePath deletes an organization unit by its hierarchical handle path
func DeleteOrganizationUnitByHandlePath(handlePath string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/organization-units/tree/"+handlePath, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete organization unit by handle path: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200 or 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// GetOrganizationUnit retrieves an organization unit by ID
func GetOrganizationUnit(ouID string) (*OrganizationUnit, error) {
	req, err := http.NewRequest("GET", TestServerURL+"/organization-units/"+ouID, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}

	var ou OrganizationUnit
	err = json.NewDecoder(resp.Body).Decode(&ou)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response body: %w", err)
	}

	return &ou, nil
}

// idpVendorRegistryMu guards idpVendorRegistry.
var idpVendorRegistryMu sync.RWMutex

// idpVendorRegistry maps an IDP ID (as returned by CreateIDP) to the /connections vendor path
// it was created under, so DeleteIDP (which only takes an ID) can address the right vendor
// route. Populated by CreateIDP.
var idpVendorRegistry = map[string]string{}

// idpVendorPath maps a legacy IDP Type value (e.g. "GOOGLE") to its /connections vendor path
// (e.g. "google").
func idpVendorPath(idpType string) (string, error) {
	switch strings.ToUpper(idpType) {
	case "GOOGLE":
		return "google", nil
	case "GITHUB":
		return "github", nil
	case "OIDC":
		return "oidc", nil
	case "OAUTH":
		return "oauth", nil
	default:
		return "", fmt.Errorf("unsupported IDP type for /connections: %s", idpType)
	}
}

// idpPropertyToConnectionField maps a legacy IDP property name to its /connections typed
// camelCase field name. Every IdP-backed vendor shares the same property key set; a vendor's
// request struct simply ignores fields it doesn't declare.
var idpPropertyToConnectionField = map[string]string{
	"client_id":              "clientId",
	"client_secret":          "clientSecret",
	"redirect_uri":           "redirectUri",
	"prompt":                 "prompt",
	"authorization_endpoint": "authorizationEndpoint",
	"token_endpoint":         "tokenEndpoint",
	"userinfo_endpoint":      "userInfoEndpoint",
	"jwks_endpoint":          "jwksEndpoint",
	"issuer":                 "issuer",
	"trusted_token_audience": "trustedTokenAudience",
}

// idpToConnectionBody converts a legacy IDP{Properties: [...]} fixture into the typed
// camelCase body /connections/{vendor} expects. "scopes" and "token_exchange_enabled" get
// special handling (comma-string -> array, string -> bool); every other recognized property
// name is copied through as a plain string. Unrecognized properties (not part of any
// /connections vendor's typed schema) are dropped.
func idpToConnectionBody(idp IDP) map[string]interface{} {
	body := map[string]interface{}{
		"name":        idp.Name,
		"description": idp.Description,
	}
	if idp.OUID != "" {
		body["ouId"] = idp.OUID
	}
	for _, prop := range idp.Properties {
		switch prop.Name {
		case "scopes":
			body["scopes"] = strings.Split(prop.Value, ",")
		case "token_exchange_enabled":
			body["tokenExchangeEnabled"] = prop.Value == "true"
		case "id_jag_enabled":
			body["idJagEnabled"] = prop.Value == "true"
		default:
			if field, ok := idpPropertyToConnectionField[prop.Name]; ok {
				body[field] = prop.Value
			}
		}
	}
	if idp.AttributeConfiguration != nil {
		body["attributeConfiguration"] = idp.AttributeConfiguration
	}
	return body
}

// connectionBodyToIDP converts a /connections/{vendor} JSON response back into the legacy
// IDP{Properties: [...]} shape.
func connectionBodyToIDP(idpType string, resp map[string]interface{}) *IDP {
	idp := &IDP{Type: strings.ToUpper(idpType)}
	if id, ok := resp["id"].(string); ok {
		idp.ID = id
	}
	if name, ok := resp["name"].(string); ok {
		idp.Name = name
	}
	if desc, ok := resp["description"].(string); ok {
		idp.Description = desc
	}
	if ouID, ok := resp["ouId"].(string); ok {
		idp.OUID = ouID
	}
	for propName, field := range idpPropertyToConnectionField {
		if value, ok := resp[field].(string); ok && value != "" {
			idp.Properties = append(idp.Properties, IDPProperty{Name: propName, Value: value})
		}
	}
	if scopes, ok := resp["scopes"].([]interface{}); ok {
		parts := make([]string, 0, len(scopes))
		for _, s := range scopes {
			if str, ok := s.(string); ok {
				parts = append(parts, str)
			}
		}
		idp.Properties = append(idp.Properties, IDPProperty{Name: "scopes", Value: strings.Join(parts, ",")})
	}
	// Round-tripped through JSON because the response arrives as a generic map. A malformed section is
	// left nil rather than failing the conversion, so callers assert on it instead of on a parse error.
	if raw, ok := resp["attributeConfiguration"]; ok && raw != nil {
		if encoded, err := json.Marshal(raw); err == nil {
			var config AttributeConfiguration
			if err := json.Unmarshal(encoded, &config); err == nil {
				idp.AttributeConfiguration = &config
			}
		}
	}
	return idp
}

// CreateIDP creates an identity provider via /connections/{vendor} and returns its ID.
func CreateIDP(idp IDP) (string, error) {
	vendor, err := idpVendorPath(idp.Type)
	if err != nil {
		return "", err
	}

	if idp.OUID == "" {
		if idp.OUID, err = DefaultConnectionOUID(); err != nil {
			return "", fmt.Errorf("failed to resolve the connection organization unit: %w", err)
		}
	}

	bodyJSON, err := json.Marshal(idpToConnectionBody(idp))
	if err != nil {
		return "", fmt.Errorf("failed to marshal connection body: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/connections/"+vendor, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var created map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &created); err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	idpID, ok := created["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}

	idpVendorRegistryMu.Lock()
	idpVendorRegistry[idpID] = vendor
	idpVendorRegistryMu.Unlock()

	return idpID, nil
}

// DeleteIDP deletes an identity provider (created via CreateIDP) by ID.
func DeleteIDP(idpID string) error {
	idpVendorRegistryMu.RLock()
	vendor, ok := idpVendorRegistry[idpID]
	idpVendorRegistryMu.RUnlock()
	if !ok {
		return fmt.Errorf("no /connections vendor registered for IDP ID %q — "+
			"it was not created via CreateIDP in this process", idpID)
	}

	req, err := http.NewRequest("DELETE", TestServerURL+"/connections/"+vendor+"/"+idpID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete identity provider: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200 or 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}

	idpVendorRegistryMu.Lock()
	delete(idpVendorRegistry, idpID)
	idpVendorRegistryMu.Unlock()
	return nil
}

// GetIDP retrieves an identity provider by vendor type and ID via /connections/{vendor}/{id}.
func GetIDP(idpType, idpID string) (*IDP, error) {
	vendor, err := idpVendorPath(idpType)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("GET", fmt.Sprintf("%s/connections/%s/%s", TestServerURL, vendor, idpID), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("IDP get request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("IDP get failed with status %d: %s", resp.StatusCode, string(body))
	}

	var respBody map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err != nil {
		return nil, fmt.Errorf("failed to decode IDP response: %w", err)
	}

	return connectionBodyToIDP(idpType, respBody), nil
}

// UpdateIDP updates an existing identity provider via /connections/{vendor}/{id}. The vendor is
// derived from idp.Type.
func UpdateIDP(idpID string, idp IDP) error {
	vendor, err := idpVendorPath(idp.Type)
	if err != nil {
		return err
	}

	bodyJSON, err := json.Marshal(idpToConnectionBody(idp))
	if err != nil {
		return fmt.Errorf("failed to marshal connection body: %w", err)
	}

	req, err := http.NewRequest(
		"PUT",
		fmt.Sprintf("%s/connections/%s/%s", TestServerURL, vendor, idpID),
		bytes.NewReader(bodyJSON),
	)
	if err != nil {
		return fmt.Errorf("failed to create update request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("IDP update request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("IDP update failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// GetUserAttributes extracts user attributes from JSON into a map
func GetUserAttributes(user User) (map[string]interface{}, error) {
	var userAttrs map[string]interface{}
	err := json.Unmarshal(user.Attributes, &userAttrs)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal user attributes: %w", err)
	}
	return userAttrs, nil
}

// FindUserByAttribute retrieves all users and returns the user with a matching attribute key and value
func FindUserByAttribute(key, value string) (*User, error) {
	client := GetHTTPClient()

	req, err := http.NewRequest("GET", TestServerURL+"/users", nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create user list request: %w", err)
	}

	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send user list request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get user list, status: %d", resp.StatusCode)
	}

	var userListResponse UserListResponse
	err = json.NewDecoder(resp.Body).Decode(&userListResponse)
	if err != nil {
		return nil, fmt.Errorf("failed to parse user list response: %w", err)
	}

	for _, user := range userListResponse.Users {
		attrs, err := GetUserAttributes(user)

		if err != nil {
			continue
		}
		if v, ok := attrs[key]; ok && v == value {
			return &user, nil
		}
	}
	return nil, nil
}

// GetUserFromAssertion returns the user a flow assertion was issued for, looked up by the assertion's
// subject. A federated flow resolves its identity to exactly one user, and this is that user.
func GetUserFromAssertion(assertion string) (*User, error) {
	claims, err := DecodeJWT(assertion)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the assertion: %w", err)
	}

	req, err := http.NewRequest("GET", TestServerURL+"/users/"+claims.Sub, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get user request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send get user request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(body))
	}

	var user User
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, fmt.Errorf("failed to parse get user response: %w", err)
	}
	return &user, nil
}

// CreateGroup creates a group via API and returns the group ID
func CreateGroup(group Group) (string, error) {
	groupJSON, err := json.Marshal(group)
	if err != nil {
		return "", fmt.Errorf("failed to marshal group: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/groups", bytes.NewReader(groupJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdGroup map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&createdGroup)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w", err)
	}

	groupID, ok := createdGroup["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id")
	}
	return groupID, nil
}

// GetGroupMembers retrieves all members of a group
func GetGroupMembers(groupID string) ([]GroupMember, error) {
	// Use a large limit to get all members in one request
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/groups/%s/members", TestServerURL, groupID), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get members request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get group members: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var memberListResponse struct {
		TotalResults int           `json:"totalResults"`
		StartIndex   int           `json:"startIndex"`
		Count        int           `json:"count"`
		Members      []GroupMember `json:"members"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&memberListResponse); err != nil {
		return nil, fmt.Errorf("failed to decode members response: %w", err)
	}

	return memberListResponse.Members, nil
}

// DeleteGroup deletes a group by ID
func DeleteGroup(groupID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/groups/"+groupID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete group: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("expected status 204 or 200, got %d", resp.StatusCode)
	}
	return nil
}

// CreateRole creates a role via API and returns the role ID
func CreateRole(role Role) (string, error) {
	roleJSON, err := json.Marshal(role)
	if err != nil {
		return "", fmt.Errorf("failed to marshal role: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/roles", bytes.NewReader(roleJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to create role: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusCreated {
		var errResp ErrorResponse
		_ = json.Unmarshal(respBody, &errResp)
		return "", fmt.Errorf("failed to create role, status %d: %s - %s", resp.StatusCode, errResp.Code, errResp.Message)
	}

	var createdRole Role
	if err := json.Unmarshal(respBody, &createdRole); err != nil {
		return "", fmt.Errorf("failed to unmarshal role response: %w", err)
	}

	return createdRole.ID, nil
}

// DeleteRole deletes a role by ID
func DeleteRole(roleID string) error {
	client := GetHTTPClient()

	// Step 1: Get all assignments for this role
	assignmentsResp, err := getRoleAssignments(roleID, client)
	if err != nil {
		return fmt.Errorf("failed to get role assignments: %w", err)
	}

	// Step 2: Remove all assignments if any exist
	if assignmentsResp != nil && len(assignmentsResp.Assignments) > 0 {
		if err := removeRoleAssignments(roleID, assignmentsResp.Assignments, client); err != nil {
			return fmt.Errorf("failed to remove role assignments: %w", err)
		}
	}

	// Step 3: Delete the role
	req, err := http.NewRequest("DELETE", TestServerURL+"/roles/"+roleID, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete role: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204 or 200, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}

// AssignmentListResponse represents the paginated list of assignments
type AssignmentListResponse struct {
	TotalResults int          `json:"totalResults"`
	StartIndex   int          `json:"startIndex"`
	Count        int          `json:"count"`
	Assignments  []Assignment `json:"assignments"`
}

// GetRoleAssignments fetches all assignments for a role
func GetRoleAssignments(roleID string) ([]Assignment, error) {
	client := GetHTTPClient()
	resp, err := getRoleAssignments(roleID, client)
	if err != nil {
		return nil, err
	}
	return resp.Assignments, nil
}

// getRoleAssignments fetches all assignments for a role
func getRoleAssignments(roleID string, client *http.Client) (*AssignmentListResponse, error) {
	url := fmt.Sprintf("%s/roles/%s/assignments?offset=0&limit=100", TestServerURL, roleID)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get assignments, status: %d", resp.StatusCode)
	}

	var assignmentsResp AssignmentListResponse
	if err := json.NewDecoder(resp.Body).Decode(&assignmentsResp); err != nil {
		return nil, err
	}

	return &assignmentsResp, nil
}

// removeRoleAssignments removes all assignments from a role
func removeRoleAssignments(roleID string, assignments []Assignment, client *http.Client) error {
	removeRequest := map[string]interface{}{
		"assignments": assignments,
	}

	body, err := json.Marshal(removeRequest)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/roles/%s/assignments/remove", TestServerURL, roleID)
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to remove assignments, status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return nil
}

// SimulateFederatedOAuthFlow simulates a federated OAuth flow (Google, GitHub, etc.) by
// following the redirect URL and extracting the authorization code and state parameter.
func SimulateFederatedOAuthFlow(redirectURL string) (string, string, error) {
	// Create HTTP client that doesn't follow redirects automatically
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // Don't follow redirects
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	// Make request to the authorization endpoint
	resp, err := client.Get(redirectURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to make authorization request: %w", err)
	}
	defer resp.Body.Close()

	// Check if we got a redirect response
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusSeeOther &&
		resp.StatusCode != http.StatusTemporaryRedirect {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", "", fmt.Errorf("expected redirect response, got status %d: %s",
			resp.StatusCode, string(bodyBytes))
	}

	// Extract the Location header which contains the callback URL with the code
	location := resp.Header.Get("Location")
	if location == "" {
		return "", "", fmt.Errorf("no Location header in redirect response")
	}

	// Parse the location URL to extract the authorization code
	locationURL, err := url.Parse(location)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse location URL: %w", err)
	}

	// Extract the code parameter
	code := locationURL.Query().Get("code")
	if code == "" {
		return "", "", fmt.Errorf("no authorization code found in callback URL")
	}

	// Extract the state parameter
	state := locationURL.Query().Get("state")

	return code, state, nil
}

// ExtractStateFromRedirectURL extracts the OAuth state parameter from a redirect URL.
func ExtractStateFromRedirectURL(redirectURL string) string {
	parsedURL, err := url.Parse(redirectURL)
	if err != nil {
		return ""
	}

	return parsedURL.Query().Get("state")
}

// CreateResourceServerWithActions creates a resource server and multiple actions, returning the resource server ID
func CreateResourceServerWithActions(rs ResourceServer, actions []Action) (string, error) {
	// Create the resource server
	rsID, err := createResourceServer(rs)
	if err != nil {
		return "", fmt.Errorf("failed to create resource server: %w", err)
	}

	for i, action := range actions {
		_, err := createAction(rsID, action)
		if err != nil {
			// Roll back through the child-aware delete: any action created before this one blocks a
			// plain resource-server delete, so a partially built server would otherwise survive.
			return "", rollbackResourceServer(rsID, fmt.Errorf("failed to create action %d: %w", i, err))
		}
	}

	return rsID, nil
}

// createResourceServer creates a resource server via API and returns the resource server ID
func createResourceServer(rs ResourceServer) (string, error) {
	client := GetHTTPClient()

	rsJSON, err := json.Marshal(rs)
	if err != nil {
		return "", fmt.Errorf("failed to marshal resource server: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/resource-servers", bytes.NewReader(rsJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdRS ResourceServer
	if err := json.Unmarshal(bodyBytes, &createdRS); err != nil {
		return "", fmt.Errorf("failed to unmarshal resource server response: %w", err)
	}

	return createdRS.ID, nil
}

// GetResourceServerByIdentifier lists all resource servers and returns the ID of
// the first one whose identifier field matches the given identifier string.
func GetResourceServerByIdentifier(identifier string) (string, error) {
	client := GetHTTPClient()

	req, err := http.NewRequest("GET", TestServerURL+"/resource-servers", nil)
	if err != nil {
		return "", fmt.Errorf("failed to build list-resource-servers request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to list resource servers: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("list resource servers returned status %d: %s", resp.StatusCode, string(body))
	}

	// Minimal struct to extract from the paginated response
	var listResp struct {
		ResourceServers []struct {
			ID         string `json:"id"`
			Identifier string `json:"identifier"`
		} `json:"resourceServers"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return "", fmt.Errorf("failed to unmarshal resource servers response: %w", err)
	}

	for _, rs := range listResp.ResourceServers {
		if rs.Identifier == identifier {
			return rs.ID, nil
		}
	}

	return "", fmt.Errorf("resource server with identifier %q not found", identifier)
}

// GetResourceServerByName lists all resource servers and returns the ID of
// the first one whose name field matches the given name string.
func GetResourceServerByName(name string) (string, error) {
	client := GetHTTPClient()

	req, err := http.NewRequest("GET", TestServerURL+"/resource-servers", nil)
	if err != nil {
		return "", fmt.Errorf("failed to build list-resource-servers request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to list resource servers: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("list resource servers returned status %d: %s", resp.StatusCode, string(body))
	}

	// Minimal struct to extract from the paginated response
	var listResp struct {
		ResourceServers []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"resourceServers"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return "", fmt.Errorf("failed to unmarshal resource servers response: %w", err)
	}

	for _, rs := range listResp.ResourceServers {
		if rs.Name == name {
			return rs.ID, nil
		}
	}

	return "", fmt.Errorf("resource server with name %q not found", name)
}

// DeleteResourceServer deletes a resource server that owns no resources or actions. The server
// refuses the delete with RES-1006 while any dependency remains, so a server built with resources or
// actions must go through DeleteResourceServerWithChildren instead.
func DeleteResourceServer(rsID string) error {
	client := GetHTTPClient()

	req, err := http.NewRequest("DELETE", TestServerURL+"/resource-servers/"+rsID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete resource server: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}

// CreateAction creates an action on a resource server and returns the action ID.
func CreateAction(resourceServerID string, action Action) (string, error) {
	return createAction(resourceServerID, action)
}

// CreateResourceAction creates an action nested under a resource and returns the action ID.
func CreateResourceAction(resourceServerID, resourceID string, action Action) (string, error) {
	return createActionUnderResource(resourceServerID, resourceID, action)
}

// DeleteResourceAction deletes an action nested under a resource.
func DeleteResourceAction(resourceServerID, resourceID, actionID string) error {
	return deleteActionAtResource(resourceServerID, resourceID, actionID)
}

// GetActionsByResourceServer returns the IDs of the actions defined on a resource server.
func GetActionsByResourceServer(resourceServerID string) ([]string, error) {
	client := GetHTTPClient()

	url := fmt.Sprintf("%s/resource-servers/%s/actions", TestServerURL, resourceServerID)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create list-actions request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to list actions: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(body))
	}

	var listResp struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal actions response: %w", err)
	}

	actionIDs := make([]string, 0, len(listResp.Actions))
	for _, action := range listResp.Actions {
		actionIDs = append(actionIDs, action.ID)
	}
	return actionIDs, nil
}

// DeleteAction deletes an action from a resource server.
func DeleteAction(resourceServerID, actionID string) error {
	client := GetHTTPClient()

	url := fmt.Sprintf("%s/resource-servers/%s/actions/%s", TestServerURL, resourceServerID, actionID)
	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete action: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}

// PutDefaultResourceServer makes the resource server the deployment's default.
func PutDefaultResourceServer(resourceServerID string) error {
	payload, err := json.Marshal(map[string]string{
		"resourceServerId": resourceServerID,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal default resource server config: %w", err)
	}
	return PutWritableServerConfig("defaultResourceServer", payload)
}

// GetWritableServerConfig returns the writable layer of the named server-config section, so a
// caller can restore exactly what was there rather than guessing at a default. An absent layer is
// reported as an empty object.
func GetWritableServerConfig(section string) (json.RawMessage, error) {
	url := fmt.Sprintf("%s/server-config/%s", TestServerURL, section)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s server config request: %w", section, err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s server config: %w", section, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s server config response: %w", section, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200 reading %s server config, got %d. Response: %s",
			section, resp.StatusCode, string(body))
	}

	var layers struct {
		Writable json.RawMessage `json:"writable"`
	}
	if err := json.Unmarshal(body, &layers); err != nil {
		return nil, fmt.Errorf("failed to parse %s server config: %w", section, err)
	}

	if len(layers.Writable) == 0 {
		return json.RawMessage("{}"), nil
	}
	return layers.Writable, nil
}

// PutWritableServerConfig replaces the writable layer of the named server-config section.
func PutWritableServerConfig(section string, body []byte) error {
	status, respBody, err := PutWritableServerConfigWithStatus(section, body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("expected status 200 updating %s server config with %s, got %d. Response: %s",
			section, string(body), status, string(respBody))
	}
	return nil
}

// PutWritableServerConfigWithStatus is PutWritableServerConfig for a write the server may refuse: it
// returns the status and body whatever they are, and an error only when no answer came back.
//
// On a data plane the section is imported with the management API key, and the outcome is answered as
// the server configuration API answers it.
func PutWritableServerConfigWithStatus(section string, body []byte) (int, []byte, error) {
	if !IsControlPlaneRun() {
		return importServerConfig(section, body)
	}
	url := fmt.Sprintf("%s/server-config/%s", TestServerURL, section)

	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("failed to create %s server config request: %w", section, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to update %s server config: %w", section, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to read %s server config response: %w", section, err)
	}
	return resp.StatusCode, respBody, nil
}

// importServerConfig imports the section with the management API key. A section it writes is answered
// with 200 and the section's layers. A refusal is answered with the status the server configuration API
// gives it and an error body in the API's shape carrying the import's code and message: 403 for an
// unauthorized caller or a section declarative resources set, 500 for a server error and 400 for any
// other.
func importServerConfig(section string, body []byte) (int, []byte, error) {
	item, err := ImportResourceOutcome("server_config",
		map[string]any{"name": section, "value": json.RawMessage(body)}, true)
	if err != nil {
		return 0, nil, err
	}
	if item.Status == "success" {
		layers, err := getServerConfigLayers(section)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, layers, nil
	}

	status := http.StatusBadRequest
	switch item.Code {
	case "SSE-4030", "SCF-1006", "SCF-1007":
		status = http.StatusForbidden
	case "SSE-5000":
		status = http.StatusInternalServerError
	}
	message := map[string]string{"defaultValue": item.Message}
	errBody, err := json.Marshal(map[string]any{"code": item.Code, "message": message, "description": message})
	if err != nil {
		return 0, nil, fmt.Errorf("failed to marshal the %s import refusal: %w", section, err)
	}
	return status, errBody, nil
}

// getServerConfigLayers returns the body GET /server-config/{section} answers with.
func getServerConfigLayers(section string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/server-config/%s", TestServerURL, section), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s server config request: %w", section, err)
	}
	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s server config: %w", section, err)
	}
	defer resp.Body.Close()

	layers, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s server config response: %w", section, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200 reading %s server config, got %d. Response: %s",
			section, resp.StatusCode, string(layers))
	}
	return layers, nil
}

// MergeWritableServerConfig applies the given top-level keys over the current writable layer of the
// section and writes the result back, returning the layer as it was beforehand.
//
// Merging rather than replacing keeps sibling keys that the caller did not set, which a bare PUT
// would drop. The returned value is what the caller restores when it is done.
func MergeWritableServerConfig(section string, patch map[string]interface{}) (json.RawMessage, error) {
	original, err := GetWritableServerConfig(section)
	if err != nil {
		return nil, err
	}

	merged := make(map[string]interface{})
	if err := json.Unmarshal(original, &merged); err != nil {
		return nil, fmt.Errorf("failed to parse writable %s server config: %w", section, err)
	}
	for key, value := range patch {
		merged[key] = value
	}

	body, err := json.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %s server config: %w", section, err)
	}
	if err := PutWritableServerConfig(section, body); err != nil {
		return nil, err
	}
	return original, nil
}

// createAction creates an action on a resource server via API and returns the action ID
func createAction(resourceServerID string, action Action) (string, error) {
	client := GetHTTPClient()

	actionJSON, err := json.Marshal(action)
	if err != nil {
		return "", fmt.Errorf("failed to marshal action: %w", err)
	}

	url := fmt.Sprintf("%s/resource-servers/%s/actions", TestServerURL, resourceServerID)
	req, err := http.NewRequest("POST", url, bytes.NewReader(actionJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdAction Action
	if err := json.Unmarshal(bodyBytes, &createdAction); err != nil {
		return "", fmt.Errorf("failed to unmarshal action response: %w", err)
	}

	return createdAction.ID, nil
}

// CreateResource creates a resource under a resource server via API and returns the created
// resource ID. parentID may be empty to create a top-level resource.
func CreateResource(resourceServerID, name, handle, parentID string) (string, error) {
	client := GetHTTPClient()

	body := map[string]interface{}{"name": name, "handle": handle}
	if parentID != "" {
		body["parent"] = parentID
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to marshal resource: %w", err)
	}

	url := fmt.Sprintf("%s/resource-servers/%s/resources", TestServerURL, resourceServerID)
	req, err := http.NewRequest("POST", url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(bodyBytes, &created); err != nil {
		return "", fmt.Errorf("failed to unmarshal resource response: %w", err)
	}
	return created.ID, nil
}

// createActionUnderResource creates an action nested under a resource and returns the action ID.
func createActionUnderResource(resourceServerID, resourceID string, action Action) (string, error) {
	client := GetHTTPClient()

	actionJSON, err := json.Marshal(action)
	if err != nil {
		return "", fmt.Errorf("failed to marshal action: %w", err)
	}

	url := fmt.Sprintf("%s/resource-servers/%s/resources/%s/actions", TestServerURL, resourceServerID, resourceID)
	req, err := http.NewRequest("POST", url, bytes.NewReader(actionJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(bodyBytes, &created); err != nil {
		return "", fmt.Errorf("failed to unmarshal action response: %w", err)
	}
	return created.ID, nil
}

// CreateOrgScopedResourceServer creates a custom resource server that reproduces the Data Plane's
// permission strings, so the authz suites can grant a caller fine-grained scopes. It builds a
// "system" root resource, which reaches every organization unit, and an "org" root resource bounded to
// the organization unit the token names, with one child resource per handle under "org" (each with a
// "view" action). That yields the permissions "system", "org", "org:<handle>" and
// "org:<handle>:view". Returns the resource server ID; delete it with
// DeleteResourceServerWithChildren during teardown — a plain DeleteResourceServer is refused with
// RES-1006 while the resources and actions built here still exist.
func CreateOrgScopedResourceServer(ouID, name, identifier string, childHandles ...string) (string, error) {
	rsID, err := createResourceServer(ResourceServer{
		Name:       name,
		Identifier: identifier,
		OUID:       ouID,
	})
	if err != nil {
		return "", fmt.Errorf("failed to create resource server: %w", err)
	}

	if _, err := CreateResource(rsID, "System", "system", ""); err != nil {
		return "", rollbackResourceServer(rsID, fmt.Errorf("failed to create system resource: %w", err))
	}
	orgID, err := CreateResource(rsID, "Organization", "org", "")
	if err != nil {
		return "", rollbackResourceServer(rsID, fmt.Errorf("failed to create org resource: %w", err))
	}

	for _, handle := range childHandles {
		childID, err := CreateResource(rsID, handle, handle, orgID)
		if err != nil {
			return "", rollbackResourceServer(rsID, fmt.Errorf("failed to create %q resource: %w", handle, err))
		}
		if _, err := createActionUnderResource(rsID, childID, Action{Name: "View", Handle: "view"}); err != nil {
			return "", rollbackResourceServer(rsID, fmt.Errorf("failed to create view action for %q: %w", handle, err))
		}
	}

	return rsID, nil
}

// rollbackResourceServer deletes a partially built resource server after a setup step failed. It
// returns the original cause, wrapping any cleanup failure so neither error is silently discarded.
func rollbackResourceServer(rsID string, cause error) error {
	if delErr := DeleteResourceServerWithChildren(rsID); delErr != nil {
		return fmt.Errorf("%w (resource server cleanup also failed: %v)", cause, delErr)
	}
	return cause
}

// DeleteResourceServerWithChildren removes a resource server together with its resource tree and
// every action it owns. A plain DELETE on a resource server that still has dependencies is refused
// with RES-1006, so any server built by CreateOrgScopedResourceServer or
// CreateResourceServerWithActions must be torn down through here or it survives in the shared
// database.
//
// Actions live at two levels and both block deletion: CreateOrgScopedResourceServer attaches them
// to resources, while CreateResourceServerWithActions attaches them directly to the server.
func DeleteResourceServerWithChildren(rsID string) error {
	// Collect the tree depth-first so children are always deleted before their parents. The list
	// endpoint returns only one level: without a parentId it yields the top-level resources, so the
	// nested ones are invisible unless each level is walked explicitly.
	ordered, err := collectResourceIDsDeepestFirst(rsID, "")
	if err != nil {
		return err
	}

	for _, resourceID := range ordered {
		actions, actionErr := ListActionIDsAtResource(rsID, resourceID)
		if actionErr != nil {
			return actionErr
		}
		for _, actionID := range actions {
			if delErr := deleteActionAtResource(rsID, resourceID, actionID); delErr != nil {
				return delErr
			}
		}
		if delErr := deleteResource(rsID, resourceID); delErr != nil {
			return fmt.Errorf("failed to delete resource %s of resource server %s: %w",
				resourceID, rsID, delErr)
		}
	}

	serverActions, err := ListActionIDsAtResourceServer(rsID)
	if err != nil {
		return err
	}
	for _, actionID := range serverActions {
		if delErr := DeleteAction(rsID, actionID); delErr != nil {
			return fmt.Errorf("failed to delete action %s of resource server %s: %w",
				actionID, rsID, delErr)
		}
	}

	return DeleteResourceServer(rsID)
}

// ListActionIDsAtResourceServer returns the IDs of actions attached directly to a resource server,
// as opposed to those attached to one of its resources.
func ListActionIDsAtResourceServer(rsID string) ([]string, error) {
	body, err := getJSON(fmt.Sprintf("%s/resource-servers/%s/actions?limit=100", TestServerURL, rsID))
	if err != nil {
		return nil, fmt.Errorf("failed to list actions of resource server %s: %w", rsID, err)
	}

	var list struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("failed to parse action list: %w", err)
	}

	ids := make([]string, 0, len(list.Actions))
	for _, action := range list.Actions {
		ids = append(ids, action.ID)
	}
	return ids, nil
}

// collectResourceIDsDeepestFirst returns the resource subtree under parentID, children ahead of
// their parents.
func collectResourceIDsDeepestFirst(rsID, parentID string) ([]string, error) {
	children, err := ListResourceIDs(rsID, parentID)
	if err != nil {
		return nil, err
	}

	ordered := make([]string, 0, len(children))
	for _, child := range children {
		descendants, descErr := collectResourceIDsDeepestFirst(rsID, child)
		if descErr != nil {
			return nil, descErr
		}
		ordered = append(ordered, descendants...)
		ordered = append(ordered, child)
	}
	return ordered, nil
}

// ListResourceIDs returns the IDs of resources directly under parentID. An empty parentID lists the
// top-level resources, which requires omitting the query parameter entirely: sending `parentId=`
// makes the server look up a resource whose id is the empty string and answer 404.
func ListResourceIDs(rsID, parentID string) ([]string, error) {
	requestURL := fmt.Sprintf("%s/resource-servers/%s/resources?limit=100", TestServerURL, rsID)
	if parentID != "" {
		requestURL += "&parentId=" + url.QueryEscape(parentID)
	}

	body, err := getJSON(requestURL)
	if err != nil {
		return nil, fmt.Errorf("failed to list resources of resource server %s: %w", rsID, err)
	}

	var list struct {
		Resources []struct {
			ID string `json:"id"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("failed to parse resource list: %w", err)
	}

	ids := make([]string, 0, len(list.Resources))
	for _, resource := range list.Resources {
		ids = append(ids, resource.ID)
	}
	return ids, nil
}

// ListActionIDsAtResource returns the IDs of actions defined directly on a resource.
func ListActionIDsAtResource(rsID, resourceID string) ([]string, error) {
	body, err := getJSON(fmt.Sprintf("%s/resource-servers/%s/resources/%s/actions?limit=100",
		TestServerURL, rsID, resourceID))
	if err != nil {
		return nil, fmt.Errorf("failed to list actions of resource %s: %w", resourceID, err)
	}

	var list struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("failed to parse action list: %w", err)
	}

	ids := make([]string, 0, len(list.Actions))
	for _, action := range list.Actions {
		ids = append(ids, action.ID)
	}
	return ids, nil
}

func deleteActionAtResource(rsID, resourceID, actionID string) error {
	return deleteURL(fmt.Sprintf("%s/resource-servers/%s/resources/%s/actions/%s",
		TestServerURL, rsID, resourceID, actionID))
}

func deleteResource(rsID, resourceID string) error {
	return deleteURL(fmt.Sprintf("%s/resource-servers/%s/resources/%s",
		TestServerURL, rsID, resourceID))
}

// deleteURL issues a DELETE and requires a 204.
func deleteURL(url string) error {
	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to send delete request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(body))
	}
	return nil
}

// CreateFlow creates a flow via API and returns the flow ID
func CreateFlow(flowDefinition Flow) (string, error) {
	if flowDefinition.OUID == "" {
		ouID, err := DefaultOUID()
		if err != nil {
			return "", fmt.Errorf("failed to resolve the flow organization unit: %w", err)
		}
		flowDefinition.OUID = ouID
	}
	flowJSON, err := json.Marshal(flowDefinition)
	if err != nil {
		return "", fmt.Errorf("failed to marshal flow definition: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/flows", bytes.NewReader(flowJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdFlow map[string]interface{}
	err = json.Unmarshal(bodyBytes, &createdFlow)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	flowID, ok := createdFlow["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return flowID, nil
}

// ModifyFlowNode finds the node with the given ID in a flow and applies modifier to it. It accepts
// both a flow declared as a literal, whose Nodes are []map[string]interface{}, and one rebuilt from
// JSON, whose Nodes have decoded to []interface{}.
func ModifyFlowNode(flow *Flow, nodeID string, modifier func(node map[string]interface{})) error {
	var nodes []map[string]interface{}
	switch n := flow.Nodes.(type) {
	case []map[string]interface{}:
		nodes = n
	case []interface{}:
		for _, item := range n {
			node, ok := item.(map[string]interface{})
			if !ok {
				return fmt.Errorf("flow node is not a map[string]interface{}")
			}
			nodes = append(nodes, node)
		}
	default:
		return fmt.Errorf("unsupported flow nodes type %T", flow.Nodes)
	}

	for _, node := range nodes {
		if node["id"] == nodeID {
			modifier(node)
			return nil
		}
	}
	return fmt.Errorf("node with ID %s not found in flow", nodeID)
}

// SetFlowNodeProperty sets a property on the node with the given ID in a flow, creating the node's
// properties map when it has none.
func SetFlowNodeProperty(flow *Flow, nodeID, key string, value interface{}) error {
	return ModifyFlowNode(flow, nodeID, func(node map[string]interface{}) {
		props, ok := node["properties"].(map[string]interface{})
		if !ok {
			props = make(map[string]interface{})
			node["properties"] = props
		}
		props[key] = value
	})
}

// CreateIsolatedAuthFlow creates a minimal AUTHENTICATION flow with no CALL nodes, suitable for
// tests that attach a custom registration/recovery/signout flow to an application: reusing the
// default auth flow would trigger cross-type reference validation (APP-1039) because it CALLs the
// default registration and recovery flows. The handle is caller-supplied so tests can craft unique
// values per suite and clean up deterministically.
func CreateIsolatedAuthFlow(handle string) (string, error) {
	return CreateFlow(IsolatedAuthFlow(handle))
}

// IsolatedAuthFlow returns the flow CreateIsolatedAuthFlow creates, for a test that sets more of it
// before creating it.
func IsolatedAuthFlow(handle string) Flow {
	return Flow{
		Name:     "Isolated Auth Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "auth_assert",
			},
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}
}

// IsolatedCIBAFlow returns the smallest CIBA flow the server saves: it identifies the user from the login hint,
// mints the invite and, once the invite is verified, calls the given authentication flow. It is for tests that
// need a client with the CIBA grant to be saved and never run the flow.
func IsolatedCIBAFlow(handle, signInFlowID string) Flow {
	return Flow{
		Name:     "Isolated CIBA Flow " + handle,
		FlowType: "CIBA",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "identify_user"},
			{
				"id":         "identify_user",
				"type":       "TASK_EXECUTION",
				"executor":   map[string]interface{}{"name": "IdentifyingExecutor", "mode": "identify"},
				"properties": map[string]interface{}{"loginHintAttribute": "username"},
				"onSuccess":  "generate_invite",
			},
			{
				"id":        "generate_invite",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "InviteExecutor", "mode": "generate"},
				"onSuccess": "notification_sent",
			},
			{"id": "notification_sent", "type": "PROMPT", "next": "verify_invite"},
			{
				"id":   "verify_invite",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "verify",
					"inputs": []map[string]interface{}{
						{"ref": "input_invite_token", "identifier": "inviteToken", "type": "HIDDEN", "required": true},
					},
				},
				"onSuccess": "call_sign_in",
			},
			{
				"id": "call_sign_in", "type": "CALL", "onSuccess": "end",
				"flow": map[string]interface{}{"ref": signInFlowID},
			},
			{"id": "end", "type": "END"},
		},
	}
}

// FlowImportDocument returns the ID and the import document of the flow in the default organization unit, under a
// new random ID, as a control plane's document names its own flow's ID. The document is one JSON object, which is
// also a YAML document, so it can be joined to others with a "---" line.
func FlowImportDocument(flow Flow) (string, string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("failed to generate a flow ID: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])

	document, err := json.Marshal(map[string]interface{}{
		"resource_type": "flow", "id": id, "handle": flow.Handle, "name": flow.Name,
		"flowType": flow.FlowType, "ouHandle": "default", "nodes": flow.Nodes,
	})
	if err != nil {
		return "", "", fmt.Errorf("failed to marshal the flow document: %w", err)
	}
	return id, string(document), nil
}

// ExtensionAuthFlow returns the smallest login flow with one extension step, placed after the user is
// authenticated and with no onFailure, so any failure of the step ends the flow:
//
//	start -> prompt_credentials -> credentials_auth -> ext_step -> auth_assert -> end
//
// A nil properties map leaves the extension step without properties.
func ExtensionAuthFlow(name, handle string, properties map[string]interface{}) Flow {
	inputs := []map[string]interface{}{
		{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_password", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
	}
	extStep := map[string]interface{}{
		"id":        "ext_step",
		"type":      "TASK_EXECUTION",
		"executor":  map[string]interface{}{"name": "ExtensionExecutor"},
		"onSuccess": "auth_assert",
	}
	if properties != nil {
		extStep["properties"] = properties
	}
	return Flow{
		Name:     name,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_credentials"},
			{
				"id":   "prompt_credentials",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": inputs,
						"action": map[string]interface{}{"ref": "action_credentials", "nextNode": "credentials_auth"},
					},
				},
			},
			{
				"id":           "credentials_auth",
				"type":         "TASK_EXECUTION",
				"executor":     map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": inputs},
				"onSuccess":    "ext_step",
				"onIncomplete": "prompt_credentials",
			},
			extStep,
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}

// CreateIsolatedRegistrationFlow creates a minimal REGISTRATION flow suitable for tests that need
// an app with IsRegistrationFlowEnabled set without triggering cross-type reference validation.
// The handle is caller-supplied so tests can craft unique values per suite and clean up
// deterministically.
func CreateIsolatedRegistrationFlow(handle string) (string, error) {
	return CreateFlow(Flow{
		Name:     "Isolated Registration Flow " + handle,
		FlowType: "REGISTRATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "user_type_resolver",
			},
			{
				"id":   "user_type_resolver",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "UserTypeResolver",
				},
				"onSuccess": "provisioning",
			},
			{
				"id":   "provisioning",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "ProvisioningExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	})
}

// DeleteFlow deletes a flow by ID
func DeleteFlow(flowID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/flows/"+flowID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete flow: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// GetFlowIDByHandle retrieves a flow ID by its handle and type
func GetFlowIDByHandle(handle string, flowType string) (string, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/flows?flowType=%s&limit=200", TestServerURL, flowType), nil)
	if err != nil {
		return "", fmt.Errorf("failed to create flow list request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("flows list request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("failed to list flows, status %d: %s", resp.StatusCode, string(body))
	}

	var flowsResp map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&flowsResp); err != nil {
		return "", fmt.Errorf("failed to decode flows response: %w", err)
	}

	flows, ok := flowsResp["flows"].([]interface{})
	if !ok {
		return "", fmt.Errorf("flows list format invalid")
	}

	for _, f := range flows {
		flow, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		if h, ok := flow["handle"].(string); ok && h == handle {
			if id, ok := flow["id"].(string); ok {
				return id, nil
			}
		}
	}

	return "", fmt.Errorf("flow with handle '%s' not found", handle)
}

// GetFlow reads a flow by ID as the definition an update takes.
func GetFlow(flowID string) (Flow, error) {
	var flow Flow
	resp, err := GetHTTPClient().Get(TestServerURL + "/flows/" + flowID)
	if err != nil {
		return flow, fmt.Errorf("flow read request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return flow, fmt.Errorf("failed to read flow response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return flow, fmt.Errorf("failed to read flow, status %d: %s", resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, &flow); err != nil {
		return flow, fmt.Errorf("failed to decode flow: %w", err)
	}
	return flow, nil
}

// CopyFlowWithSenders creates a copy of a shipped flow under copyHandle, with each sender named on its
// node as an operator must name one, since a flow sender node has no default sender. calls maps a CALL
// node's ID to the flow the copy calls there instead. The shipped flow is left as it is; the caller
// deletes the copy. It returns the copy's ID.
func CopyFlowWithSenders(handle, flowType, copyHandle string, senders, calls map[string]string) (string, error) {
	return CopyFlowWithSendersInOU(handle, flowType, copyHandle, "", senders, calls)
}

// CopyFlowWithSendersInOU is CopyFlowWithSenders with the copy owned by ouID; an empty ouID keeps the default unit.
func CopyFlowWithSendersInOU(handle, flowType, copyHandle, ouID string, senders,
	calls map[string]string) (string, error) {
	shippedID, err := GetFlowIDByHandle(handle, flowType)
	if err != nil {
		return "", err
	}
	flow, err := GetFlow(shippedID)
	if err != nil {
		return "", err
	}
	for nodeID, senderID := range senders {
		if err := SetFlowNodeProperty(&flow, nodeID, "senderId", senderID); err != nil {
			return "", fmt.Errorf("flow %s must carry a %s node: %w", handle, nodeID, err)
		}
	}
	for nodeID, calledFlowID := range calls {
		if err := ModifyFlowNode(&flow, nodeID, func(node map[string]interface{}) {
			node["flow"] = map[string]interface{}{"ref": calledFlowID}
		}); err != nil {
			return "", fmt.Errorf("flow %s must carry a %s node: %w", handle, nodeID, err)
		}
	}
	flow.Name += " with a sender"
	flow.Handle = copyHandle
	flow.OUID = ouID
	return CreateFlow(flow)
}

// senderVendorRegistryMu guards senderVendorRegistry.
var senderVendorRegistryMu sync.RWMutex

// senderVendorRegistry maps a notification sender ID (as returned by CreateNotificationSender)
// to the /connections vendor path it was created under, so DeleteNotificationSender (which only
// takes an ID) can address the right vendor route. Populated by CreateNotificationSender.
var senderVendorRegistry = map[string]string{}

// senderVendorPath maps a legacy NotificationSender.Provider value (e.g. "custom") to its
// /connections vendor path (e.g. "sms-gateway").
func senderVendorPath(provider string) (string, error) {
	switch provider {
	case "twilio":
		return "twilio", nil
	case "vonage":
		return "vonage", nil
	case "custom":
		return "sms-gateway", nil
	default:
		return "", fmt.Errorf("unsupported notification sender provider for /connections: %s", provider)
	}
}

// senderPropertyToConnectionField maps a legacy NotificationSender property name to its
// /connections typed camelCase field name, across all sender-backed vendors.
var senderPropertyToConnectionField = map[string]string{
	"account_sid":  "accountSid",
	"auth_token":   "authToken",
	"api_key":      "apiKey",
	"api_secret":   "apiSecret",
	"sender_id":    "senderId",
	"url":          "url",
	"http_method":  "httpMethod",
	"content_type": "contentType",
}

// senderToConnectionBody converts a legacy NotificationSender{Properties: [...]} fixture into
// the typed camelCase body /connections/{vendor} expects for sender-backed vendors.
func senderToConnectionBody(sender NotificationSender) (map[string]interface{}, error) {
	body := map[string]interface{}{
		"name":        sender.Name,
		"description": sender.Description,
	}
	if sender.OUID != "" {
		body["ouId"] = sender.OUID
	}
	for _, prop := range sender.Properties {
		if prop.Name == "http_headers" {
			body["httpHeaders"] = prop.Value
			continue
		}
		if field, ok := senderPropertyToConnectionField[prop.Name]; ok {
			body[field] = prop.Value
		}
	}
	return body, nil
}

// CreateNotificationSender creates a notification sender via /connections/{vendor} and returns
// its ID.
func CreateNotificationSender(sender NotificationSender) (string, error) {
	vendor, err := senderVendorPath(sender.Provider)
	if err != nil {
		return "", err
	}

	if sender.OUID == "" {
		if sender.OUID, err = DefaultConnectionOUID(); err != nil {
			return "", fmt.Errorf("failed to resolve the connection organization unit: %w", err)
		}
	}

	body, err := senderToConnectionBody(sender)
	if err != nil {
		return "", err
	}
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to marshal connection body: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/connections/"+vendor, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &respBody); err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	id, ok := respBody["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}

	senderVendorRegistryMu.Lock()
	senderVendorRegistry[id] = vendor
	senderVendorRegistryMu.Unlock()

	return id, nil
}

// CreateSMTPEmailProvider creates an email provider via /connections/email-smtp pointed at the
// given host and port, and returns its ID. Suites that deliver mail through the mock SMTP server
// use it to obtain the sender ID an EmailExecutor node names in its senderId property: providers
// are configured only through this API, so a flow has no deployment-wide default to fall back to.
// The returned ID is deletable through DeleteNotificationSender.
func CreateSMTPEmailProvider(name, host string, port int, fromAddress string) (string, error) {
	return createSMTPEmailProvider(map[string]interface{}{
		"name":        name,
		"description": "Email provider backed by the integration test mock SMTP server",
		"host":        host,
		"port":        port,
		"fromAddress": fromAddress,
		"tls":         "none",
		"authentication": map[string]interface{}{
			"type": "none",
		},
	})
}

// CreateSTARTTLSEmailProvider creates an email provider that requires STARTTLS and authenticates
// with the given username and password, and returns its ID. The mock SMTP server offers neither
// STARTTLS nor AUTH, so a send through this provider must be refused rather than fall back to
// plaintext. The returned ID is deletable through DeleteNotificationSender.
func CreateSTARTTLSEmailProvider(name, host string, port int, fromAddress, username,
	password string) (string, error) {
	return createSMTPEmailProvider(map[string]interface{}{
		"name":        name,
		"description": "Email provider that requires STARTTLS, backed by the mock SMTP server",
		"host":        host,
		"port":        port,
		"fromAddress": fromAddress,
		"tls":         "starttls",
		"authentication": map[string]interface{}{
			"type":       "basic",
			"properties": map[string]string{"username": username, "password": password},
		},
	})
}

// CreateEmailHTTPProvider creates an HTTP email provider that sends to url, with the given extra
// fields such as headers or authentication, and returns its ID. An empty ouID names the default
// connection organization unit. The returned ID is deletable through DeleteNotificationSender.
func CreateEmailHTTPProvider(name, ouID, url string, extra map[string]interface{}) (string, error) {
	body := map[string]interface{}{"name": name, "url": url}
	if ouID != "" {
		body["ouId"] = ouID
	}
	for key, value := range extra {
		body[key] = value
	}
	return createEmailProvider("email-http", body)
}

// createSMTPEmailProvider posts body to /connections/email-smtp and returns the new provider's ID.
func createSMTPEmailProvider(body map[string]interface{}) (string, error) {
	return createEmailProvider("email-smtp", body)
}

// createEmailProvider posts body to /connections/{vendor} and returns the new provider's ID,
// registered for DeleteNotificationSender.
func createEmailProvider(vendor string, body map[string]interface{}) (string, error) {
	if _, ok := body["ouId"]; !ok {
		ouID, err := DefaultConnectionOUID()
		if err != nil {
			return "", fmt.Errorf("failed to resolve the connection organization unit: %w", err)
		}
		body["ouId"] = ouID
	}
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to marshal %s connection body: %w", vendor, err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/connections/"+vendor, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &respBody); err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	id, ok := respBody["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}

	senderVendorRegistryMu.Lock()
	senderVendorRegistry[id] = vendor
	senderVendorRegistryMu.Unlock()

	return id, nil
}

// DeleteNotificationSender deletes a notification sender (created via CreateNotificationSender)
// by ID.
func DeleteNotificationSender(senderID string) error {
	senderVendorRegistryMu.RLock()
	vendor, ok := senderVendorRegistry[senderID]
	senderVendorRegistryMu.RUnlock()
	if !ok {
		return fmt.Errorf("no /connections vendor registered for sender ID %q — "+
			"it was not created via CreateNotificationSender in this process", senderID)
	}

	req, err := http.NewRequest("DELETE", TestServerURL+"/connections/"+vendor+"/"+senderID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete notification sender: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200 or 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}

	senderVendorRegistryMu.Lock()
	delete(senderVendorRegistry, senderID)
	senderVendorRegistryMu.Unlock()
	return nil
}

// CreateAuthZENPDPConnection creates an AuthZEN PDP connection owned by ouID via /connections/authzen-pdp and
// returns its ID.
func CreateAuthZENPDPConnection(name, ouID, endpoint string) (string, error) {
	bodyJSON, err := json.Marshal(map[string]interface{}{"name": name, "ouId": ouID, "endpoint": endpoint})
	if err != nil {
		return "", fmt.Errorf("failed to marshal connection body: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/connections/authzen-pdp", bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(bodyBytes, &created); err != nil || created.ID == "" {
		return "", fmt.Errorf("response does not contain an id. Response: %s", string(bodyBytes))
	}
	return created.ID, nil
}

// DeleteAuthZENPDPConnection deletes an AuthZEN PDP connection by ID.
func DeleteAuthZENPDPConnection(id string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/connections/authzen-pdp/"+id, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete AuthZEN PDP connection: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200 or 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// CreateHTTPConnection creates an HTTP endpoint connection via /connections/http and returns its ID.
func CreateHTTPConnection(conn HTTPConnection) (string, error) {
	bodyJSON, err := json.Marshal(conn)
	if err != nil {
		return "", fmt.Errorf("failed to marshal HTTP connection: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/connections/http", bytes.NewReader(bodyJSON))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("expected status 201, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &respBody); err != nil {
		return "", fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(bodyBytes))
	}

	id, ok := respBody["id"].(string)
	if !ok {
		return "", fmt.Errorf("response does not contain id or id is not a string. Response: %s", string(bodyBytes))
	}
	return id, nil
}

// UpdateHTTPConnection replaces an HTTP endpoint connection via PUT /connections/http/{id}.
func UpdateHTTPConnection(connectionID string, conn HTTPConnection) error {
	bodyJSON, err := json.Marshal(conn)
	if err != nil {
		return fmt.Errorf("failed to marshal HTTP connection: %w", err)
	}

	req, err := http.NewRequest("PUT", TestServerURL+"/connections/http/"+connectionID, bytes.NewReader(bodyJSON))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 200, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// DeleteHTTPConnection deletes an HTTP endpoint connection via DELETE /connections/http/{id}.
func DeleteHTTPConnection(connectionID string) error {
	req, err := http.NewRequest("DELETE", TestServerURL+"/connections/http/"+connectionID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete HTTP connection: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(responseBody))
	}
	return nil
}

// AuthenticateWithCredential authenticates a user via the credentials endpoint.
// Returns (true, nil) on success, (false, nil) on auth failure, (false, err) on request error.
func AuthenticateWithCredential(identifierKey, identifierValue, credentialKey, credentialValue string) (bool, error) {
	status, body, err := AuthenticateWithCredentialRaw(identifierKey, identifierValue, credentialKey, credentialValue)
	if err != nil {
		return false, err
	}
	if status == http.StatusOK {
		return true, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusBadRequest {
		return false, nil
	}
	return false, fmt.Errorf("unexpected auth status %d: %s", status, string(body))
}

// AuthenticateWithCredentialRaw presents one identifier and one credential to the credentials
// endpoint and returns the HTTP status and the response body, whatever they are.
func AuthenticateWithCredentialRaw(identifierKey, identifierValue, credentialKey, credentialValue string) (
	int, []byte, error) {
	reqBody := map[string]interface{}{
		"identifiers": map[string]interface{}{
			identifierKey: identifierValue,
		},
		"credentials": map[string]interface{}{
			credentialKey: credentialValue,
		},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to marshal auth request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, TestServerURL+"/auth/credentials/authenticate",
		bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("failed to create auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("auth request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to read auth response: %w", err)
	}
	return resp.StatusCode, body, nil
}

// ObtainAuthAssertion authenticates a user with a password and returns the auth assertion from the
// response. Enrolling a credential requires an assertion proving the target user, so suites that
// bootstrap a passkey through the direct API need the user to hold another credential first.
func ObtainAuthAssertion(username, password string) (string, error) {
	status, responseBody, err := AuthenticateWithCredentialRaw("username", username, "password", password)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("unexpected auth status %d: %s", status, responseBody)
	}

	var authResponse AuthenticationResponse
	if err := json.Unmarshal(responseBody, &authResponse); err != nil {
		return "", fmt.Errorf("failed to decode auth response: %w", err)
	}
	if authResponse.Assertion == "" {
		return "", fmt.Errorf("authentication for %s returned no assertion", username)
	}

	return authResponse.Assertion, nil
}

// CreateAgent creates an agent via API and returns its ID.
func CreateAgent(a Agent) (string, error) {
	payload, err := json.Marshal(a)
	if err != nil {
		return "", fmt.Errorf("failed to marshal agent: %w", err)
	}

	req, err := http.NewRequest("POST", TestServerURL+"/agents", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create agent request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("create agent request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read create agent response body: %w", err)
	}
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("create agent failed with status %d: %s", resp.StatusCode, string(body))
	}

	var created Agent
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("failed to decode create agent response: %w", err)
	}
	return created.ID, nil
}

// DeleteAgent deletes an agent by ID via API.
func DeleteAgent(agentID string) error {
	req, err := http.NewRequest("DELETE", fmt.Sprintf("%s/agents/%s", TestServerURL, agentID), nil)
	if err != nil {
		return fmt.Errorf("failed to create delete agent request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("delete agent request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("delete agent failed with status %d (failed to read body: %w)", resp.StatusCode, err)
		}
		return fmt.Errorf("delete agent failed with status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// GetAgent retrieves an agent by ID via API.
func GetAgent(agentID string) (*Agent, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/agents/%s", TestServerURL, agentID), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get agent request: %w", err)
	}

	client := GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get agent request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read get agent response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get agent failed with status %d: %s", resp.StatusCode, string(body))
	}

	var a Agent
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, fmt.Errorf("failed to decode get agent response: %w", err)
	}
	return &a, nil
}

// UpdateRole replaces a role by ID. Used to change a role's permissions or assignments after tokens
// have been issued against them.
func UpdateRole(roleID string, role Role) error {
	roleJSON, err := json.Marshal(role)
	if err != nil {
		return fmt.Errorf("failed to marshal role: %w", err)
	}

	req, err := http.NewRequest("PUT", TestServerURL+"/roles/"+roleID, bytes.NewReader(roleJSON))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to update role: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to update role, status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// UpdateUserCredentials sets new credentials (e.g. a password) for a user, the way an administrative
// password reset does.
func UpdateUserCredentials(userID string, credentials map[string]string) error {
	credsJSON, err := json.Marshal(credentials)
	if err != nil {
		return fmt.Errorf("failed to marshal credentials: %w", err)
	}
	payload, err := json.Marshal(map[string]json.RawMessage{"credentials": credsJSON})
	if err != nil {
		return fmt.Errorf("failed to marshal credential update request: %w", err)
	}

	req, err := http.NewRequest("POST",
		TestServerURL+"/users/"+userID+"/update-credentials", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to update user credentials: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to update user credentials, status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// UpdateApplication replaces an application by ID. Supplying a new client secret on the OAuth inbound
// auth config rotates it.
func UpdateApplication(appID string, app Application) error {
	appJSON, err := json.Marshal(app)
	if err != nil {
		return fmt.Errorf("failed to marshal application: %w", err)
	}

	req, err := http.NewRequest("PUT", TestServerURL+"/applications/"+appID, bytes.NewReader(appJSON))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to update application: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to update application, status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// RemoveRoleAssignments unassigns the given subjects from a role, the way an administrator revoking a
// user's role does. Assignments are a sub-resource of the role, so a role update does not carry them.
func RemoveRoleAssignments(roleID string, assignments []Assignment) error {
	return removeRoleAssignments(roleID, assignments, GetHTTPClient())
}

// DeleteResource deletes a resource from a resource server. A resource server cannot be deleted
// while it still has resources, so suites that build a resource tree must remove it leaf first.
func DeleteResource(resourceServerID, resourceID string) error {
	client := GetHTTPClient()

	url := fmt.Sprintf("%s/resource-servers/%s/resources/%s", TestServerURL, resourceServerID, resourceID)
	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete resource: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("expected status 204, got %d. Response: %s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}

// ExecuteFlowRaw posts one request to /flow/execute and returns the HTTP status and the raw answer,
// whatever they are. It goes through client when one is given, such as a browser's carrying its
// cookies, and otherwise through the raw client, since the shared clients treat /flow/execute as
// public; it sends the bearer token when one is given.
func ExecuteFlowRaw(client *http.Client, token string, body map[string]interface{}) (int, []byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, TestServerURL+"/flow/execute", bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if client == nil {
		client = GetRawHTTPClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, raw, nil
}

// GetAccessStatus returns the effective access status a management read reports for a governed
// identity; collection is users, agents or applications. A read without a status is an error, since
// every governed read carries one, ACTIVE included.
func GetAccessStatus(collection, entityID string) (*AccessStatus, error) {
	body, err := getJSON(fmt.Sprintf("%s/%s/%s", TestServerURL, collection, entityID))
	if err != nil {
		return nil, err
	}
	var read struct {
		Status *AccessStatus `json:"status"`
	}
	if err := json.Unmarshal(body, &read); err != nil {
		return nil, fmt.Errorf("failed to parse the %s read: %w", collection, err)
	}
	if read.Status == nil {
		return nil, fmt.Errorf("the %s read carries no status: %s", collection, string(body))
	}
	return read.Status, nil
}
