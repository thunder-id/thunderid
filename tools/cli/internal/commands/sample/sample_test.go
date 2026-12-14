// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sample

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thunder-id/thunderid/tools/cli/internal/product"
)

// writeConfig creates <dir>/<rel>/<slug>-config.yaml and its env file.
func writeConfig(t *testing.T, dir, rel string) (yamlPath, envPath string) {
	t.Helper()
	configDir := product.Slug + "-config"
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	yamlPath = filepath.Join(full, configDir+".yaml")
	envPath = filepath.Join(full, product.Slug+".env")
	if err := os.WriteFile(yamlPath, []byte("resources: []\n"), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	if err := os.WriteFile(envPath, []byte("KEY=value\n"), 0o644); err != nil {
		t.Fatalf("write env: %v", err)
	}
	return yamlPath, envPath
}

func TestFindSampleConfig(t *testing.T) {
	configDir := product.Slug + "-config"

	t.Run("auth-mode subdirectory layout", func(t *testing.T) {
		dir := t.TempDir()
		wantYAML, wantEnv := writeConfig(t, dir, filepath.Join(configDir, defaultAuthMode))

		gotYAML, gotEnv, sampleDir, err := findSampleConfig(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotYAML != wantYAML {
			t.Errorf("yaml: got %q, want %q", gotYAML, wantYAML)
		}
		if gotEnv != wantEnv {
			t.Errorf("env: got %q, want %q", gotEnv, wantEnv)
		}
		if sampleDir != dir {
			t.Errorf("sampleDir: got %q, want %q", sampleDir, dir)
		}
	})

	t.Run("legacy flat layout", func(t *testing.T) {
		dir := t.TempDir()
		wantYAML, wantEnv := writeConfig(t, dir, configDir)

		gotYAML, gotEnv, _, err := findSampleConfig(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotYAML != wantYAML {
			t.Errorf("yaml: got %q, want %q", gotYAML, wantYAML)
		}
		if gotEnv != wantEnv {
			t.Errorf("env: got %q, want %q", gotEnv, wantEnv)
		}
	})

	t.Run("nested extraction subdirectory", func(t *testing.T) {
		dir := t.TempDir()
		nested := filepath.Join("wayfinder-v1", configDir, defaultAuthMode)
		wantYAML, _ := writeConfig(t, dir, nested)

		gotYAML, _, sampleDir, err := findSampleConfig(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotYAML != wantYAML {
			t.Errorf("yaml: got %q, want %q", gotYAML, wantYAML)
		}
		if wantBase := filepath.Join(dir, "wayfinder-v1"); sampleDir != wantBase {
			t.Errorf("sampleDir: got %q, want %q", sampleDir, wantBase)
		}
	})

	t.Run("auth-mode preferred over flat", func(t *testing.T) {
		dir := t.TempDir()
		writeConfig(t, dir, configDir)
		wantYAML, _ := writeConfig(t, dir, filepath.Join(configDir, defaultAuthMode))

		gotYAML, _, _, err := findSampleConfig(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotYAML != wantYAML {
			t.Errorf("yaml: got %q, want %q (auth-mode should win)", gotYAML, wantYAML)
		}
	})

	t.Run("missing config", func(t *testing.T) {
		if _, _, _, err := findSampleConfig(t.TempDir()); err == nil {
			t.Fatal("expected error for missing config, got nil")
		}
	})
}

func TestSampleServicePorts(t *testing.T) {
	b2c := sampleServicePorts(false)
	if got := len(b2c); got != 5 {
		t.Fatalf("b2c ports: got %d, want 5 (%v)", got, b2c)
	}
	for _, p := range []int{5173, 8787, 8788, 2525, 8795} {
		if !slices.Contains(b2c, p) {
			t.Errorf("b2c ports missing %d: %v", p, b2c)
		}
	}
	if slices.Contains(b2c, 8790) {
		t.Errorf("b2c ports must not include the ai-agent port 8790: %v", b2c)
	}

	if ai := sampleServicePorts(true); !slices.Contains(ai, 8790) {
		t.Errorf("ai ports must include the ai-agent port 8790: %v", ai)
	}
}

func TestWriteResources(t *testing.T) {
	thunderRoot := t.TempDir()
	yamlPath := filepath.Join(t.TempDir(), "resources.yaml")
	// Sample configs declare resource_type as a plain key, the same form the server
	// reads it in.
	content := "" +
		"resource_type: application\n" +
		"id: wayfinder-app\n" +
		"clientId: \"{{.WAYFINDER_CLIENT_ID}}\"\n" +
		"---\n" +
		"resource_type: user_type\n" +
		"id: wayfinder-customer-type\n" +
		"name: Customer\n"
	if err := os.WriteFile(yamlPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	vars := map[string]string{"WAYFINDER_CLIENT_ID": "WAYFINDER"}
	if err := writeResources(yamlPath, vars, thunderRoot); err != nil {
		t.Fatalf("writeResources: %v", err)
	}

	// Resources must land under config/resources/<dir>, the directory the server
	// loads declarative resources from at startup.
	appFile := filepath.Join(thunderRoot, "config", "resources", "applications", "wayfinder-app.yaml")
	got, err := os.ReadFile(appFile)
	if err != nil {
		t.Fatalf("expected application at %s: %v", appFile, err)
	}
	if !strings.Contains(string(got), "clientId: \"WAYFINDER\"") {
		t.Errorf("template var not substituted; got:\n%s", got)
	}

	// user_type has no entry in typeToDir and must fall back to "<type>s".
	utFile := filepath.Join(thunderRoot, "config", "resources", "user_types", "wayfinder-customer-type.yaml")
	if _, err := os.Stat(utFile); err != nil {
		t.Errorf("expected user_type at %s: %v", utFile, err)
	}

	// The legacy repository/resources path must no longer be used.
	if _, err := os.Stat(filepath.Join(thunderRoot, "repository")); !os.IsNotExist(err) {
		t.Errorf("resources written to legacy repository/ path")
	}
}

// A commented-out marker is not a supported declaration and must be ignored.
func TestWriteResourcesCommentedResourceType(t *testing.T) {
	thunderIDRoot := t.TempDir()
	yamlPath := filepath.Join(t.TempDir(), "resources.yaml")
	content := "# resource_type: application\nid: legacy-app\n"
	if err := os.WriteFile(yamlPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	if err := writeResources(yamlPath, nil, thunderIDRoot); err != nil {
		t.Fatalf("writeResources: %v", err)
	}

	if _, err := os.Stat(filepath.Join(thunderIDRoot, "config", "resources")); !os.IsNotExist(err) {
		t.Error("commented resource_type must not be written")
	}
}

// An empty SKYPASS_ISSUER_CERTIFICATE is filled from the server's signing certificate on one line;
// a value the operator set, or a sample without the key, is left alone.
func TestSetSkyPassIssuerCertificate(t *testing.T) {
	thunderRoot := t.TempDir()
	certDir := filepath.Join(thunderRoot, "config", "certs")
	if err := os.MkdirAll(certDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	pem := "-----BEGIN CERTIFICATE-----\r\nMIIB\r\n-----END CERTIFICATE-----\r\n"
	if err := os.WriteFile(filepath.Join(certDir, "ecdsa-signing.cert"), []byte(pem), 0o644); err != nil {
		t.Fatalf("write cert: %v", err)
	}

	vars := map[string]string{"SKYPASS_ISSUER_CERTIFICATE": ""}
	if err := setSkyPassIssuerCertificate(vars, thunderRoot); err != nil {
		t.Fatalf("setSkyPassIssuerCertificate: %v", err)
	}
	want := `-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----`
	if got := vars["SKYPASS_ISSUER_CERTIFICATE"]; got != want {
		t.Errorf("certificate = %q, want %q", got, want)
	}

	vars = map[string]string{"SKYPASS_ISSUER_CERTIFICATE": "operator-set"}
	if err := setSkyPassIssuerCertificate(vars, thunderRoot); err != nil {
		t.Fatalf("setSkyPassIssuerCertificate: %v", err)
	}
	if got := vars["SKYPASS_ISSUER_CERTIFICATE"]; got != "operator-set" {
		t.Errorf("operator value overwritten: %q", got)
	}

	vars = map[string]string{}
	if err := setSkyPassIssuerCertificate(vars, t.TempDir()); err != nil {
		t.Fatalf("sample without the key must not read a certificate: %v", err)
	}
	if _, ok := vars["SKYPASS_ISSUER_CERTIFICATE"]; ok {
		t.Error("key added to a sample that does not use it")
	}
}

// SKYPASS_CREDENTIAL_ISSUER follows a public https URI SAN of the signing certificate and otherwise the
// started port, signing the certificate again when it does not name that port, and leaves an
// operator-set value alone.
func TestSetSkyPassCredentialIssuer(t *testing.T) {
	root := t.TempDir()
	certDir := filepath.Join(root, "config", "certs")
	if err := os.MkdirAll(certDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	certPath := filepath.Join(certDir, "ecdsa-signing.cert")
	writeCert := func(pkcs8 bool, uris ...*url.URL) []byte {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatalf("key: %v", err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), URIs: uris, DNSNames: []string{"localhost"},
			NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatalf("cert: %v", err)
		}
		keyBlock := &pem.Block{Type: "EC PRIVATE KEY"}
		if pkcs8 {
			keyBlock.Type = "PRIVATE KEY"
			keyBlock.Bytes, err = x509.MarshalPKCS8PrivateKey(key)
		} else {
			keyBlock.Bytes, err = x509.MarshalECPrivateKey(key)
		}
		if err != nil {
			t.Fatalf("marshal key: %v", err)
		}
		data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		if err := os.WriteFile(certPath, data, 0o644); err != nil {
			t.Fatalf("write cert: %v", err)
		}
		if err := os.WriteFile(filepath.Join(certDir, "ecdsa-signing.key"), pem.EncodeToMemory(keyBlock),
			0o600); err != nil {
			t.Fatalf("write key: %v", err)
		}
		return data
	}
	readCert := func() *x509.Certificate {
		data, err := os.ReadFile(certPath)
		if err != nil {
			t.Fatalf("read cert: %v", err)
		}
		block, _ := pem.Decode(data)
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatalf("parse cert: %v", err)
		}
		return cert
	}
	unchanged := func(want []byte) {
		if got, _ := os.ReadFile(certPath); string(got) != string(want) {
			t.Errorf("certificate rewritten although it names the issuer")
		}
	}
	const key = "SKYPASS_CREDENTIAL_ISSUER"
	run := func(initial string) string {
		vars := map[string]string{key: initial}
		if err := setSkyPassCredentialIssuer(vars, root, 9443); err != nil {
			t.Fatalf("setSkyPassCredentialIssuer: %v", err)
		}
		return vars[key]
	}

	cert := writeCert(false, &url.URL{Scheme: "https", Host: "idp.example.com:8443"})
	if got := run("https://localhost:8090"); got != "https://idp.example.com:8443" {
		t.Errorf("public SAN issuer = %q", got)
	}
	unchanged(cert)
	if got := run("https://operator.example.com"); got != "https://operator.example.com" {
		t.Errorf("operator value overwritten: %q", got)
	}

	cert = writeCert(false, &url.URL{Scheme: "https", Host: "localhost:9443", Path: "/"})
	if got := run(""); got != "https://localhost:9443" {
		t.Errorf("SAN with a lone slash = %q", got)
	}
	unchanged(cert)

	// Setup named 8090, and the REPL moved the server to 9443: the certificate is signed again for 9443.
	for _, pkcs8 := range []bool{false, true} {
		for _, uris := range [][]*url.URL{{{Scheme: "https", Host: "localhost:8090"}}, nil} {
			writeCert(pkcs8, uris...)
			before := readCert()
			if got := run("https://localhost:8090"); got != "https://localhost:9443" {
				t.Errorf("moved port issuer = %q", got)
			}
			after := readCert()
			if len(after.URIs) != 1 || after.URIs[0].String() != "https://localhost:9443" {
				t.Errorf("re-signed URIs = %v", after.URIs)
			}
			if !slices.Equal(after.DNSNames, before.DNSNames) ||
				!after.PublicKey.(*ecdsa.PublicKey).Equal(before.PublicKey) {
				t.Errorf("re-signing changed more than the URI SAN")
			}
			if err := after.CheckSignature(after.SignatureAlgorithm, after.RawTBSCertificate, after.Signature); err != nil {
				t.Errorf("re-signed certificate does not verify: %v", err)
			}
		}
	}

	vars := map[string]string{}
	if err := setSkyPassCredentialIssuer(vars, t.TempDir(), 9443); err != nil || len(vars) != 0 {
		t.Errorf("sample without the key: vars=%v err=%v", vars, err)
	}
}

// serviceDir creates <root>/<service> and returns the path of its .env.
func serviceDir(t *testing.T, root, service string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, service), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", service, err)
	}
	return filepath.Join(root, service, ".env")
}

// readEnv parses a written .env back into a map.
func readEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	vals, err := parseEnvFile(path)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return vals
}

// sampleVars mirrors the variables the wayfinder thunderid.env supplies.
var sampleVars = map[string]string{
	"WAYFINDER_CLIENT_ID":         "WAYFINDER",
	"AGENT_CLIENT_ID":             "WAYFINDER-CONCIERGE",
	"AGENT_CLIENT_SECRET":         "agent-secret",
	"UPGRADE_AGENT_CLIENT_ID":     "WAYFINDER-UPGRADE-AGENT",
	"UPGRADE_AGENT_CLIENT_SECRET": "upgrade-secret",
}

// The agent reads its API key from LLM_API_KEY for every provider. Renaming it to
// a provider-specific variable leaves the agent without a key and it exits at
// startup, so the name must survive verbatim.
func TestWriteServiceEnvUsesSampleKeyNames(t *testing.T) {
	for _, provider := range []string{"anthropic", "gemini", "google"} {
		t.Run(provider, func(t *testing.T) {
			sampleDir := t.TempDir()
			envPath := serviceDir(t, sampleDir, "ai-agent")
			opts := Options{
				EnvTarget: "ai-agent",
				Config:    map[string]string{"LLM_PROVIDER": provider, "LLM_API_KEY": "secret-key"},
			}

			if err := writeServiceEnv(sampleDir, "https://localhost:8090", sampleVars, opts); err != nil {
				t.Fatalf("writeServiceEnv: %v", err)
			}

			env := readEnv(t, envPath)
			if env["LLM_API_KEY"] != "secret-key" {
				t.Errorf("LLM_API_KEY: got %q, want %q", env["LLM_API_KEY"], "secret-key")
			}
			for _, renamed := range []string{"GOOGLE_API_KEY", "ANTHROPIC_API_KEY"} {
				if _, ok := env[renamed]; ok {
					t.Errorf("%s must not be written — the sample reads LLM_API_KEY", renamed)
				}
			}
			if env["LLM_PROVIDER"] != provider {
				t.Errorf("LLM_PROVIDER: got %q, want %q", env["LLM_PROVIDER"], provider)
			}
		})
	}
}

// The upgrade scheduler authenticates with its own CIBA-only client, which the
// sample reads from UPGRADE_AGENT_ID / UPGRADE_AGENT_SECRET.
func TestWriteServiceEnvWritesAgentCredentials(t *testing.T) {
	sampleDir := t.TempDir()
	envPath := serviceDir(t, sampleDir, "ai-agent")
	opts := Options{EnvTarget: "ai-agent"}

	if err := writeServiceEnv(sampleDir, "https://localhost:9443", sampleVars, opts); err != nil {
		t.Fatalf("writeServiceEnv: %v", err)
	}

	env := readEnv(t, envPath)
	want := map[string]string{
		"THUNDER_BASE_URL":     "https://localhost:9443",
		"AGENT_ID":             "WAYFINDER-CONCIERGE",
		"AGENT_SECRET":         "agent-secret",
		"UPGRADE_AGENT_ID":     "WAYFINDER-UPGRADE-AGENT",
		"UPGRADE_AGENT_SECRET": "upgrade-secret",
		"AGENT_ACCESS_SCOPE":   "agent:access",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s: got %q, want %q", k, env[k], v)
		}
	}
}

// A try-out has no CIBA email or SMS flow configured, so the upgrade scheduler
// must be off unless the operator turned it on themselves.
func TestWriteServiceEnvDisablesUpgradeScheduler(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		sampleDir := t.TempDir()
		envPath := serviceDir(t, sampleDir, "ai-agent")

		if err := writeServiceEnv(sampleDir, "https://localhost:8090", sampleVars, Options{EnvTarget: "ai-agent"}); err != nil {
			t.Fatalf("writeServiceEnv: %v", err)
		}

		if got := readEnv(t, envPath)["UPGRADE_SCHEDULER_ENABLED"]; got != "false" {
			t.Errorf("UPGRADE_SCHEDULER_ENABLED: got %q, want false", got)
		}
	})

	t.Run("operator opted in", func(t *testing.T) {
		sampleDir := t.TempDir()
		envPath := serviceDir(t, sampleDir, "ai-agent")
		if err := os.WriteFile(envPath, []byte("UPGRADE_SCHEDULER_ENABLED=true\n"), 0o644); err != nil {
			t.Fatalf("write env: %v", err)
		}

		if err := writeServiceEnv(sampleDir, "https://localhost:8090", sampleVars, Options{EnvTarget: "ai-agent"}); err != nil {
			t.Fatalf("writeServiceEnv: %v", err)
		}

		if got := readEnv(t, envPath)["UPGRADE_SCHEDULER_ENABLED"]; got != "true" {
			t.Errorf("an explicit opt-in must be preserved: got %q", got)
		}
	})
}

// Keys the sample ships defaults for must survive the rewrite; keys the CLI owns
// must be refreshed rather than kept from an earlier run.
func TestWriteServiceEnvPreservesShippedKeys(t *testing.T) {
	sampleDir := t.TempDir()
	envPath := serviceDir(t, sampleDir, "ai-agent")
	shipped := "MCP_SERVER_URL=http://localhost:8787/mcp\n" +
		"UPGRADE_SCHEDULER_ENABLED=false\n" +
		"THUNDER_BASE_URL=https://localhost:8090\n"
	if err := os.WriteFile(envPath, []byte(shipped), 0o644); err != nil {
		t.Fatalf("write env: %v", err)
	}

	opts := Options{EnvTarget: "ai-agent"}
	if err := writeServiceEnv(sampleDir, "https://localhost:9443", sampleVars, opts); err != nil {
		t.Fatalf("writeServiceEnv: %v", err)
	}

	env := readEnv(t, envPath)
	if env["MCP_SERVER_URL"] != "http://localhost:8787/mcp" {
		t.Errorf("MCP_SERVER_URL was dropped: %q", env["MCP_SERVER_URL"])
	}
	if env["UPGRADE_SCHEDULER_ENABLED"] != "false" {
		t.Errorf("UPGRADE_SCHEDULER_ENABLED was dropped: %q", env["UPGRADE_SCHEDULER_ENABLED"])
	}
	if env["THUNDER_BASE_URL"] != "https://localhost:9443" {
		t.Errorf("THUNDER_BASE_URL: got %q, want the current URL", env["THUNDER_BASE_URL"])
	}
}

// A run reuses what it reads back from the sample's .env as collected config, so that
// config can carry the shipped THUNDER_BASE_URL and agent secrets. The keys the CLI owns
// must still come from this run, or the agent talks to the wrong server.
func TestWriteServiceEnvKeepsCLIValuesOverConfig(t *testing.T) {
	sampleDir := t.TempDir()
	envPath := serviceDir(t, sampleDir, "ai-agent")
	opts := Options{
		EnvTarget: "ai-agent",
		Config: map[string]string{
			"LLM_API_KEY":      "secret-key",
			"THUNDER_BASE_URL": "https://localhost:8090",
			"AGENT_SECRET":     "shipped-secret",
		},
	}

	if err := writeServiceEnv(sampleDir, "https://localhost:8091", sampleVars, opts); err != nil {
		t.Fatalf("writeServiceEnv: %v", err)
	}

	env := readEnv(t, envPath)
	if env["THUNDER_BASE_URL"] != "https://localhost:8091" {
		t.Errorf("THUNDER_BASE_URL: got %q, want the current URL", env["THUNDER_BASE_URL"])
	}
	if env["AGENT_SECRET"] != "agent-secret" {
		t.Errorf("AGENT_SECRET: got %q, want the one from the sample vars", env["AGENT_SECRET"])
	}
	if env["LLM_API_KEY"] != "secret-key" {
		t.Errorf("LLM_API_KEY: got %q, want the collected key", env["LLM_API_KEY"])
	}
}

func TestReadServiceEnvReturnsSavedAndShipped(t *testing.T) {
	sampleDir := t.TempDir()
	envPath := serviceDir(t, sampleDir, "ai-agent")
	if err := os.WriteFile(envPath, []byte("LLM_API_KEY=real-key\n"), 0o644); err != nil {
		t.Fatalf("write env: %v", err)
	}
	if err := os.WriteFile(envPath+".example", []byte("LLM_API_KEY=your-api-key\n"), 0o644); err != nil {
		t.Fatalf("write example: %v", err)
	}

	saved, shipped := ReadServiceEnv(sampleDir, "ai-agent")
	if saved["LLM_API_KEY"] != "real-key" || shipped["LLM_API_KEY"] != "your-api-key" {
		t.Fatalf("got saved=%v shipped=%v", saved, shipped)
	}

	saved, shipped = ReadServiceEnv(t.TempDir(), "ai-agent")
	if len(saved) != 0 || len(shipped) != 0 {
		t.Fatalf("missing files must read as empty, got saved=%v shipped=%v", saved, shipped)
	}
}

func TestWriteFrontendEnv(t *testing.T) {
	sampleDir := t.TempDir()
	envPath := serviceDir(t, sampleDir, "frontend")
	if err := os.WriteFile(envPath, []byte("VITE_THUNDER_APP_ID=wayfinder-app\n"), 0o644); err != nil {
		t.Fatalf("write env: %v", err)
	}

	if err := writeFrontendEnv(sampleDir, "https://localhost:9443", sampleVars, true); err != nil {
		t.Fatalf("writeFrontendEnv: %v", err)
	}

	env := readEnv(t, envPath)
	if env["VITE_THUNDER_CLIENT_ID"] != "WAYFINDER" {
		t.Errorf("client id: got %q, want the id from thunderid.env", env["VITE_THUNDER_CLIENT_ID"])
	}
	if env["VITE_THUNDER_BASE_URL"] != "https://localhost:9443" {
		t.Errorf("base URL: got %q", env["VITE_THUNDER_BASE_URL"])
	}
	if env["VITE_AI_FEATURES_ENABLED"] != "true" {
		t.Errorf("AI flag: got %q, want true", env["VITE_AI_FEATURES_ENABLED"])
	}
	if env["VITE_THUNDER_APP_ID"] != "wayfinder-app" {
		t.Errorf("VITE_THUNDER_APP_ID was dropped: %q", env["VITE_THUNDER_APP_ID"])
	}

	if err := writeFrontendEnv(sampleDir, "https://localhost:9443", nil, false); err != nil {
		t.Fatalf("writeFrontendEnv without vars: %v", err)
	}
	env = readEnv(t, envPath)
	if env["VITE_THUNDER_CLIENT_ID"] != "WAYFINDER" {
		t.Errorf("client id fallback: got %q", env["VITE_THUNDER_CLIENT_ID"])
	}
	if env["VITE_AI_FEATURES_ENABLED"] != "false" {
		t.Errorf("AI flag: got %q, want false", env["VITE_AI_FEATURES_ENABLED"])
	}
}

// The backend validates tokens against THUNDER_BASE_URL, which ships with the
// default port baked in — it has to follow the port the product actually uses.
func TestWriteBaseURLEnvs(t *testing.T) {
	sampleDir := t.TempDir()
	backendEnv := serviceDir(t, sampleDir, "backend")
	if err := os.WriteFile(backendEnv, []byte("THUNDER_BASE_URL=https://localhost:8090\nAUTHORIZATION_MODE=scope\n"), 0o644); err != nil {
		t.Fatalf("write env: %v", err)
	}

	if err := writeBaseURLEnvs(sampleDir, "https://localhost:9443"); err != nil {
		t.Fatalf("writeBaseURLEnvs: %v", err)
	}

	env := readEnv(t, backendEnv)
	if env["THUNDER_BASE_URL"] != "https://localhost:9443" {
		t.Errorf("THUNDER_BASE_URL: got %q, want the resolved URL", env["THUNDER_BASE_URL"])
	}
	if env["AUTHORIZATION_MODE"] != "scope" {
		t.Errorf("AUTHORIZATION_MODE was dropped: %q", env["AUTHORIZATION_MODE"])
	}
	// The lounge is absent here — a missing service must not fail the run.
	if _, err := os.Stat(filepath.Join(sampleDir, "lounge", ".env")); !os.IsNotExist(err) {
		t.Error("lounge env must not be created when the service is absent")
	}
}

// `npm run dev` survives a single workspace crashing, so readiness is decided by
// the ports rather than by the parent process.
func TestWaitForServices(t *testing.T) {
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()
	openPort := listener.Addr().(*net.TCPAddr).Port

	if err := waitForServices([]serviceCheck{{port: openPort, name: "frontend"}}, "", time.Second); err != nil {
		t.Fatalf("open port must be reported ready: %v", err)
	}

	closed, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	deadPort := closed.Addr().(*net.TCPAddr).Port
	_ = closed.Close()

	logPath := filepath.Join(t.TempDir(), "sample.log")
	if err := os.WriteFile(logPath, []byte("Error: Please set an API key\n"), 0o644); err != nil {
		t.Fatalf("write log: %v", err)
	}

	err = waitForServices([]serviceCheck{{port: deadPort, name: "ai-agent"}}, logPath, 100*time.Millisecond)
	if err == nil {
		t.Fatal("a service that never binds its port must fail the run")
	}
	if !strings.Contains(err.Error(), "ai-agent") {
		t.Errorf("error must name the service: %v", err)
	}
	if !strings.Contains(err.Error(), "Please set an API key") {
		t.Errorf("error must include the log tail: %v", err)
	}
}
