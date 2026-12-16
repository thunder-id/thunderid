// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestMux serves the API of a service over a fake store.
func newTestMux(t *testing.T) (*http.ServeMux, *fakeStore) {
	t.Helper()
	svc, store, _ := newTestService(t, nil)
	mux := http.NewServeMux()
	registerRoutes(mux, newOpenID4VCSettingsHandler(svc))
	return mux, store
}

func serve(mux *http.ServeMux, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandlerLifecycle(t *testing.T) {
	mux, store := newTestMux(t)

	rec := serve(mux, http.MethodPost, "/openid4vc-settings",
		`{"projectId":"proj-1","settings":{"preAuthorizedCode":{"codeTtlSeconds":300,"txCodeLength":6}}}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	id, _ := created["id"].(string)
	require.NotEmpty(t, id)
	assert.Equal(t, "proj-1", created["projectId"])
	assert.Equal(t, false, created["isReadOnly"])
	assert.Equal(t, map[string]interface{}{"preAuthorizedCode": map[string]interface{}{
		"codeTtlSeconds": float64(300), "txCodeLength": float64(6)}}, created["settings"])
	for _, field := range []string{"createdAt", "updatedAt"} {
		assert.Contains(t, created, field)
	}

	rec = serve(mux, http.MethodPost, "/openid4vc-settings", `{"projectId":"proj-1","settings":{}}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), ErrorProjectHasSettings.Code)

	rec = serve(mux, http.MethodGet, "/openid4vc-settings?projectId=proj-1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var list map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Equal(t, float64(1), list["totalResults"])
	assert.Equal(t, float64(1), list["startIndex"])
	assert.Equal(t, float64(1), list["count"])
	assert.Equal(t, []interface{}{}, list["links"])
	records, _ := list["openid4vcSettings"].([]interface{})
	require.Len(t, records, 1)
	first, _ := records[0].(map[string]interface{})
	assert.Equal(t, id, first["id"])
	assert.NotNil(t, first["settings"])

	rec = serve(mux, http.MethodGet, "/openid4vc-settings/"+id, "")
	require.Equal(t, http.StatusOK, rec.Code)

	rec = serve(mux, http.MethodPut, "/openid4vc-settings/"+id,
		`{"projectId":"proj-1","settings":{"preAuthorizedCode":{"codeTtlSeconds":60}}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"codeTtlSeconds":60`)

	rec = serve(mux, http.MethodDelete, "/openid4vc-settings/"+id, "")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, store.profiles)

	rec = serve(mux, http.MethodGet, "/openid4vc-settings/"+id, "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandlerRefusesBadRequests(t *testing.T) {
	mux, _ := newTestMux(t)
	oversized := `{"projectId":"p","settings":{"walletProviders":{"trustedCertificates":["` +
		strings.Repeat("A", maxRequestBodyBytes) + `"]}}}`

	for name, tc := range map[string]struct {
		method, target, body, code string
	}{
		"malformed body": {http.MethodPost, "/openid4vc-settings", `{`, ErrorInvalidData.Code},
		"status list": {http.MethodPost, "/openid4vc-settings",
			`{"projectId":"p","settings":{"statusList":{}}}`, ErrorInvalidSettings.Code},
		"unknown field": {http.MethodPost, "/openid4vc-settings",
			`{"projectId":"p","settings":{"nope":1}}`, ErrorInvalidSettings.Code},
		"no project":       {http.MethodPost, "/openid4vc-settings", `{"settings":{}}`, ErrorProjectRequired.Code},
		"bad limit":        {http.MethodGet, "/openid4vc-settings?limit=x", "", ErrorInvalidLimitParam.Code},
		"bad offset":       {http.MethodGet, "/openid4vc-settings?offset=x", "", ErrorInvalidOffsetParam.Code},
		"malformed update": {http.MethodPut, "/openid4vc-settings/x", `{`, ErrorInvalidData.Code},
		"oversized create": {http.MethodPost, "/openid4vc-settings", oversized, ErrorInvalidData.Code},
		"oversized update": {http.MethodPut, "/openid4vc-settings/x", oversized, ErrorInvalidData.Code},
	} {
		t.Run(name, func(t *testing.T) {
			rec := serve(mux, tc.method, tc.target, tc.body)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.code)
		})
	}
}
