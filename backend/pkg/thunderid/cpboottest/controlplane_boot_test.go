// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package cpboottest starts ThunderID's Control Plane through thunderid.NewControlPlane, as an embedding
// program does, and checks that it serves the management surface and none of the runtime one, delivers its
// events to the host, and shuts down. It is a separate package because ThunderID starts once per process.
package cpboottest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderid"
	"github.com/thunder-id/thunderid/pkg/thunderid/events"

	_ "modernc.org/sqlite"
)

const (
	adminUsername = "admin"
	adminPassword = "Cp-boot-test-Passw0rd!"
	publicURL     = "https://localhost:8095"
	consoleIndex  = `<meta property="csp-nonce" content="__CSP_NONCE__" />`
)

type ControlPlaneBootTestSuite struct {
	suite.Suite
	home     string
	root     *os.Root
	configDB *sql.DB
	cp       *thunderid.ControlPlane
	events   chan events.Event
}

func TestControlPlaneBootTestSuite(t *testing.T) {
	suite.Run(t, new(ControlPlaneBootTestSuite))
}

func (s *ControlPlaneBootTestSuite) SetupSuite() {
	s.home = s.T().TempDir()
	root, err := os.OpenRoot(s.home)
	s.Require().NoError(err)
	s.root = root
	backend := backendDir(s.T())
	serverDir := filepath.Join(backend, "cmd", "server")
	serverFiles := os.DirFS(serverDir)

	s.copyFile(os.DirFS(filepath.Join(backend, "cmd", "cpserver")), "deployment.yaml")
	s.copyFile(serverFiles, "config/default.json")
	s.copyFile(serverFiles, "config/resources/server_configs/csp.yaml")
	s.writeKeys()
	s.writeFile(filepath.Join("apps", "console", "index.html"), []byte(consoleIndex))
	s.writeFile(filepath.Join("apps", "gate", "index.html"), []byte("gate"))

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
	cp, err := thunderid.NewControlPlane(
		thunderid.WithServerHome(s.home),
		thunderid.WithDatabase(thunderid.DatasourceConfig, s.configDB),
		thunderid.WithEventListener("cp-boot-test", func(_ context.Context, e events.Event) error {
			select {
			case s.events <- e:
			default:
			}
			return nil
		}),
	)
	s.Require().NoError(err)
	s.cp = cp

	// A new database needs the default resources, such as the system organization unit.
	s.T().Setenv("ADMIN_USERNAME", adminUsername)
	s.T().Setenv("ADMIN_PASSWORD", adminPassword)
	s.T().Setenv("PUBLIC_URL", publicURL)
	s.Require().NoError(cp.Bootstrap(context.Background(), filepath.Join(serverDir, "bootstrap")))
}

func (s *ControlPlaneBootTestSuite) TearDownSuite() {
	if s.configDB != nil {
		s.NoError(s.configDB.Close())
	}
	if s.root != nil {
		s.NoError(s.root.Close())
	}
}

func (s *ControlPlaneBootTestSuite) serve(path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	s.cp.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func (s *ControlPlaneBootTestSuite) Test1_ServesTheConsoleBehindTheMiddleware() {
	rr := s.serve("/console/")

	s.Require().Equal(http.StatusOK, rr.Code)
	s.Equal("DENY", rr.Header().Get("X-Frame-Options"))
	nonce := strings.TrimSuffix(strings.TrimPrefix(rr.Body.String(), `<meta property="csp-nonce" content="`), `" />`)
	s.NotEmpty(nonce)
	policy := rr.Header().Get("Content-Security-Policy") + rr.Header().Get("Content-Security-Policy-Report-Only")
	s.Contains(policy, "'nonce-"+nonce+"'")
}

func (s *ControlPlaneBootTestSuite) Test2_ServesNoRuntimeSurface() {
	for _, path := range []string{"/gate/", "/.well-known/openid-configuration", "/oauth2/authorize"} {
		s.Run(path, func() {
			s.Equal(http.StatusNotFound, s.serve(path).Code)
		})
	}
}

func (s *ControlPlaneBootTestSuite) Test3_RejectsUnauthenticatedManagementCall() {
	s.Equal(http.StatusUnauthorized, s.serve("/applications").Code)
}

func (s *ControlPlaneBootTestSuite) Test4_GivesTheHostItsServerSettings() {
	settings := s.cp.ServerSettings()

	s.Equal("localhost:8095", settings.Address)
	s.False(settings.HTTPOnly)
	tlsConfig, err := s.cp.TLSConfig(context.Background())
	s.Require().NoError(err)
	s.Require().Len(tlsConfig.Certificates, 1)
	s.GreaterOrEqual(tlsConfig.MinVersion, uint16(tls.VersionTLS12))
}

func (s *ControlPlaneBootTestSuite) Test5_HostListenerReceivesTheBootstrapEvents() {
	s.waitForEvent(func(e events.Event) bool {
		return e.Name == "ou.create" && e.Result == "succeeded"
	})
}

func (s *ControlPlaneBootTestSuite) Test6_ShutdownLeavesHostDatabaseOpen() {
	s.Require().NoError(s.cp.Shutdown(context.Background()))
	s.NoError(s.cp.Shutdown(context.Background()))

	s.NoError(s.configDB.Ping())
}

func (s *ControlPlaneBootTestSuite) Test7_StartsOncePerProcess() {
	cp, err := thunderid.NewControlPlane(thunderid.WithServerHome(s.home))
	s.Nil(cp)
	s.ErrorIs(err, thunderid.ErrAlreadyStarted)

	inst, err := thunderid.New(thunderid.WithServerHome(s.home))
	s.Nil(inst)
	s.ErrorIs(err, thunderid.ErrAlreadyStarted)
}

// waitForEvent returns the first event match accepts, failing the test if none arrives in time.
func (s *ControlPlaneBootTestSuite) waitForEvent(match func(events.Event) bool) events.Event {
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

func backendDir(t *testing.T) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// copyFile copies the file at rel in src to the same path in the server home.
func (s *ControlPlaneBootTestSuite) copyFile(src fs.FS, rel string) {
	data, err := fs.ReadFile(src, rel)
	s.Require().NoError(err)
	s.writeFile(rel, data)
}

// writeFile writes data into the server home at rel, creating its directory.
func (s *ControlPlaneBootTestSuite) writeFile(rel string, data []byte) {
	s.Require().NoError(s.root.MkdirAll(filepath.Dir(rel), 0o750))
	s.Require().NoError(s.root.WriteFile(rel, data, 0o600))
}

// openSQLite opens the SQLite database at path with the pragmas the server config uses.
func (s *ControlPlaneBootTestSuite) openSQLite(path string) *sql.DB {
	db, err := sql.Open("sqlite",
		path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	s.Require().NoError(err)
	return db
}

// writeKeys writes the TLS, signing and encryption keys the configuration refers to.
func (s *ControlPlaneBootTestSuite) writeKeys() {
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

	key := make([]byte, 32)
	_, err = rand.Read(key)
	s.Require().NoError(err)
	s.writeFile(filepath.Join("config", "certs", "crypto.key"), []byte(hex.EncodeToString(key)))
}

// selfSignedCert returns a PEM certificate for localhost over pub, signed by priv.
func (s *ControlPlaneBootTestSuite) selfSignedCert(pub, priv any) []byte {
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
