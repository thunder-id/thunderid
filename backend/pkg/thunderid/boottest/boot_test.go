// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package boottest starts ThunderID through thunderid.New, as an embedding program does, and checks that it
// serves HTTP, manages resources through its management API, and shuts down. It is a separate package because
// New runs once per process.
package boottest

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderid"
	"github.com/thunder-id/thunderid/pkg/thunderid/events"
)

const (
	adminUsername      = "admin"
	adminPassword      = "Boot-test-Passw0rd!"
	publicURL          = "https://localhost:8090"
	consoleClientID    = "CONSOLE"
	consoleRedirectURI = publicURL + "/console"
	systemResource     = publicURL + "/mcp"
	consoleIndex       = `<meta property="csp-nonce" content="__CSP_NONCE__" />`
)

type BootTestSuite struct {
	suite.Suite
	home     string
	root     *os.Root
	configDB *sql.DB
	inst     *thunderid.Instance
	events   chan events.Event
	// adminToken is the access token Test2a obtains, reused by Test2b.
	adminToken string
}

func TestBootTestSuite(t *testing.T) {
	suite.Run(t, new(BootTestSuite))
}

func (s *BootTestSuite) SetupSuite() {
	s.home = s.T().TempDir()
	root, err := os.OpenRoot(s.home)
	s.Require().NoError(err)
	s.root = root
	backend := backendDir(s.T())
	serverDir := filepath.Join(backend, "cmd", "server")
	serverFiles := os.DirFS(serverDir)

	s.copyFile(serverFiles, "deployment.yaml")
	s.copyFile(serverFiles, "config/default.json")
	s.copyFile(serverFiles, "config/resources/server_configs/csp.yaml")
	s.writeKeys()
	s.writeFile(filepath.Join("apps", "console", "index.html"), []byte(consoleIndex))

	dbScripts := os.DirFS(filepath.Join(backend, "dbscripts"))
	s.Require().NoError(s.root.MkdirAll("database", 0o750))
	for name, script := range map[string]string{
		"configdb.db":           "configdb/sqlite.sql",
		"entitydb.db":           "entitydb/sqlite.sql",
		"runtime_transient.db":  "runtime_transient/sqlite.sql",
		"runtime_persistent.db": "runtime_persistent/sqlite.sql",
	} {
		db := s.openSQLite(filepath.Join(s.home, "database", name))
		schema, err := fs.ReadFile(dbScripts, script)
		s.Require().NoError(err)
		_, err = db.Exec(string(schema))
		s.Require().NoError(err, script)
		if name == "configdb.db" {
			s.configDB = db
		} else {
			s.Require().NoError(db.Close())
		}
	}

	s.events = make(chan events.Event, 1024)
	inst, err := thunderid.New(
		thunderid.WithServerHome(s.home),
		thunderid.WithDatabase(thunderid.DatasourceConfig, s.configDB),
		thunderid.WithEventListener("boot-test", func(_ context.Context, e events.Event) error {
			select {
			case s.events <- e:
			default:
			}
			return nil
		}),
	)
	s.Require().NoError(err)
	s.inst = inst

	// A new database needs the default resources, such as the system organization unit.
	s.T().Setenv("ADMIN_USERNAME", adminUsername)
	s.T().Setenv("ADMIN_PASSWORD", adminPassword)
	s.T().Setenv("PUBLIC_URL", publicURL)
	s.Require().NoError(inst.Bootstrap(context.Background(), filepath.Join(serverDir, "bootstrap")))
}

func (s *BootTestSuite) TearDownSuite() {
	if s.configDB != nil {
		s.NoError(s.configDB.Close())
	}
	if s.root != nil {
		s.NoError(s.root.Close())
	}
}

func (s *BootTestSuite) Test1_ServesDiscovery() {
	rr := httptest.NewRecorder()
	s.inst.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil))

	s.Require().Equal(http.StatusOK, rr.Code)
	var discovery map[string]any
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &discovery))
	s.NotEmpty(discovery["issuer"])
	s.NotEmpty(discovery["token_endpoint"])
}

func (s *BootTestSuite) Test1a_ServesTheConsoleBehindTheMiddleware() {
	rr := httptest.NewRecorder()
	s.inst.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/console/", nil))

	s.Require().Equal(http.StatusOK, rr.Code)
	s.Equal("DENY", rr.Header().Get("X-Frame-Options"))
	nonce := strings.TrimSuffix(strings.TrimPrefix(rr.Body.String(), `<meta property="csp-nonce" content="`), `" />`)
	s.NotEmpty(nonce)
	s.NotContains(nonce, "__CSP_NONCE__")
	policy := rr.Header().Get("Content-Security-Policy") + rr.Header().Get("Content-Security-Policy-Report-Only")
	s.Contains(policy, "'nonce-"+nonce+"'")
}

func (s *BootTestSuite) Test1b_GivesTheHostItsServerSettings() {
	settings := s.inst.ServerSettings()

	s.Equal("localhost:8090", settings.Address)
	s.Equal(publicURL, settings.URL)
	s.False(settings.HTTPOnly)
	s.Positive(settings.ReadHeaderTimeout)
	s.Positive(settings.WriteTimeout)
	s.Positive(settings.IdleTimeout)

	tlsConfig, err := s.inst.TLSConfig(context.Background())
	s.Require().NoError(err)
	s.Require().Len(tlsConfig.Certificates, 1)
	s.Equal(uint16(tls.VersionTLS13), tlsConfig.MinVersion)
}

func (s *BootTestSuite) Test2_RejectsUnauthenticatedManagementCall() {
	rr := httptest.NewRecorder()
	s.inst.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/applications", nil))

	s.Equal(http.StatusUnauthorized, rr.Code)
}

func (s *BootTestSuite) Test2a_SignsInWithASessionAndCallsTheAPI() {
	server := httptest.NewTLSServer(s.inst.Handler())
	defer server.Close()
	jar, err := cookiejar.New(nil)
	s.Require().NoError(err)
	client := server.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	verifier := "boot-test-code-verifier-0123456789-abcdefghijklmnop"
	challenge := sha256.Sum256([]byte(verifier))
	resp, err := client.Get(server.URL + "/oauth2/authorize?" + url.Values{
		"client_id":             {consoleClientID},
		"redirect_uri":          {consoleRedirectURI},
		"response_type":         {"code"},
		"scope":                 {"openid system"},
		"state":                 {"boot-test"},
		"resource":              {systemResource},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}.Encode())
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())
	s.Require().Equal(http.StatusFound, resp.StatusCode)
	gate, err := url.Parse(resp.Header.Get("Location"))
	s.Require().NoError(err)
	authID, executionID := gate.Query().Get("authId"), gate.Query().Get("executionId")
	s.Require().NotEmpty(authID)
	s.Require().NotEmpty(executionID)

	var step flowStep
	s.postJSON(client, server.URL+"/flow/execute", map[string]any{"executionId": executionID}, &step)
	s.postJSON(client, server.URL+"/flow/execute", map[string]any{
		"executionId":    executionID,
		"inputs":         map[string]string{"username": adminUsername, "password": adminPassword},
		"action":         "action_001",
		"challengeToken": step.ChallengeToken,
	}, &step)
	s.Require().Equal("COMPLETE", step.FlowStatus)
	s.Require().NotEmpty(step.Assertion)

	var callback struct {
		RedirectURI string `json:"redirect_uri"`
	}
	s.postJSON(client, server.URL+"/oauth2/auth/callback",
		map[string]any{"authId": authID, "assertion": step.Assertion}, &callback)
	redirect, err := url.Parse(callback.RedirectURI)
	s.Require().NoError(err)
	code := redirect.Query().Get("code")
	s.Require().NotEmpty(code)

	serverURL, err := url.Parse(server.URL)
	s.Require().NoError(err)
	var ssoCookies int
	for _, cookie := range jar.Cookies(serverURL) {
		if strings.HasPrefix(cookie.Name, "tid_sso_") {
			ssoCookies++
		}
	}
	s.Positive(ssoCookies, "signing in must establish an SSO session")

	resp, err = client.PostForm(server.URL+"/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {consoleRedirectURI},
		"client_id":     {consoleClientID},
		"code_verifier": {verifier},
	})
	s.Require().NoError(err)
	var token struct {
		AccessToken string `json:"access_token"`
	}
	s.Require().Equal(http.StatusOK, resp.StatusCode)
	s.Require().NoError(json.NewDecoder(resp.Body).Decode(&token))
	s.Require().NoError(resp.Body.Close())
	s.Require().NotEmpty(token.AccessToken)
	s.adminToken = token.AccessToken

	req, err := http.NewRequest(http.MethodGet, server.URL+"/applications", nil)
	s.Require().NoError(err)
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	resp, err = client.Do(req)
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())
	s.Equal(http.StatusOK, resp.StatusCode, "the admin's token must reach the management API")
}

func (s *BootTestSuite) Test3_ManagesResourcesThroughTheAPI() {
	s.Require().NotEmpty(s.adminToken, "Test2a must obtain a token first")

	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	s.Equal(http.StatusCreated, s.callAPI(http.MethodPost, "/applications", map[string]any{
		"name": "boot-test-app", "type": "custom",
	}, &created))
	s.Require().NotEmpty(created.ID)

	var got struct {
		Name string `json:"name"`
	}
	s.Equal(http.StatusOK, s.callAPI(http.MethodGet, "/applications/"+created.ID, nil, &got))
	s.Equal("boot-test-app", got.Name)

	s.Require().True(s.waitForEvent(func(e events.Event) bool {
		return e.Name == "application.create" && e.Target.ID == created.ID
	}).Result == "succeeded", "the host listener must receive the application.create event")
}

// callAPI calls the management API through the handler with the admin's token, decodes the response into out
// when it is given, and returns the status. A failed call is logged with its response.
func (s *BootTestSuite) callAPI(method, path string, body, out any) int {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		s.Require().NoError(err)
		reader = bytes.NewReader(payload)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Authorization", "Bearer "+s.adminToken)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.inst.Handler().ServeHTTP(rr, req)
	if rr.Code >= http.StatusMultipleChoices {
		s.T().Logf("%s %s: %d %s", method, path, rr.Code, rr.Body.String())
	}
	if out != nil && rr.Code < http.StatusMultipleChoices {
		s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), out), rr.Body.String())
	}
	return rr.Code
}

// waitForEvent returns the first event match accepts, failing the test if none arrives in time.
func (s *BootTestSuite) waitForEvent(match func(events.Event) bool) events.Event {
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e := <-s.events:
			if match(e) {
				return e
			}
		case <-timeout:
			s.FailNow("expected event not received")
			return events.Event{}
		}
	}
}

func (s *BootTestSuite) Test5_ShutdownLeavesHostDatabaseOpen() {
	s.Require().NoError(s.inst.Shutdown(context.Background()))
	s.NoError(s.inst.Shutdown(context.Background()))

	s.NoError(s.configDB.Ping())
}

func (s *BootTestSuite) Test6_StartsOncePerProcess() {
	inst, err := thunderid.New(thunderid.WithServerHome(s.home))

	s.Nil(inst)
	s.ErrorIs(err, thunderid.ErrAlreadyStarted)
}

// flowStep is the part of a flow execution response the test reads.
type flowStep struct {
	FlowStatus     string `json:"flowStatus"`
	Assertion      string `json:"assertion"`
	ChallengeToken string `json:"challengeToken"`
}

// postJSON posts body as JSON to target, requires a 200 response, and decodes it into out.
func (s *BootTestSuite) postJSON(client *http.Client, target string, body any, out any) {
	payload, err := json.Marshal(body)
	s.Require().NoError(err)
	resp, err := client.Post(target, "application/json", bytes.NewReader(payload))
	s.Require().NoError(err)
	defer func() {
		s.NoError(resp.Body.Close())
	}()
	data, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, resp.StatusCode, "%s: %s", target, data)
	s.Require().NoError(json.Unmarshal(data, out))
}

// backendDir returns the backend module directory, which holds the server config and DB scripts.
func backendDir(t *testing.T) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// copyFile copies the file at rel in src to the same path in the server home.
func (s *BootTestSuite) copyFile(src fs.FS, rel string) {
	data, err := fs.ReadFile(src, rel)
	s.Require().NoError(err)
	s.writeFile(rel, data)
}

// writeFile writes data into the server home at rel, creating its directory.
func (s *BootTestSuite) writeFile(rel string, data []byte) {
	s.Require().NoError(s.root.MkdirAll(filepath.Dir(rel), 0o750))
	s.Require().NoError(s.root.WriteFile(rel, data, 0o600))
}

// openSQLite opens the SQLite database at path with the pragmas the server config uses.
func (s *BootTestSuite) openSQLite(path string) *sql.DB {
	db, err := sql.Open("sqlite",
		path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	s.Require().NoError(err)
	return db
}

// writeKeys writes the TLS, signing and encryption keys the server config refers to.
func (s *BootTestSuite) writeKeys() {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	s.Require().NoError(err)
	rsaDER, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	s.Require().NoError(err)
	rsaCert := s.selfSignedCert(&rsaKey.PublicKey, rsaKey)
	for _, name := range []string{"server", "signing"} {
		s.writeFile(filepath.Join("config", "certs", name+".key"),
			pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaDER}))
		s.writeFile(filepath.Join("config", "certs", name+".cert"), rsaCert)
	}

	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	ecDER, err := x509.MarshalECPrivateKey(ecKey)
	s.Require().NoError(err)
	s.writeFile(filepath.Join("config", "certs", "ecdsa-signing.key"),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER}))
	s.writeFile(filepath.Join("config", "certs", "ecdsa-signing.cert"), s.selfSignedCert(&ecKey.PublicKey, ecKey))

	s.writeFile(filepath.Join("config", "certs", "crypto.key"), s.randomHex())
	s.writeFile(filepath.Join("config", "secrets", "direct_auth_secret"), s.randomHex())
}

// randomHex returns 32 random bytes as hex, the format of the encryption key and direct auth secret.
func (s *BootTestSuite) randomHex() []byte {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	s.Require().NoError(err)
	return []byte(hex.EncodeToString(b))
}

// selfSignedCert returns a PEM certificate for localhost over pub, signed by priv.
func (s *BootTestSuite) selfSignedCert(pub, priv any) []byte {
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, priv)
	s.Require().NoError(err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
