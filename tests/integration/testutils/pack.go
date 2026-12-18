// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The pack suite runs the quickstart pack as shipped: the Data Plane and the Control Plane, already
// wired together. The Data Plane is the Control Plane's default gateway and signs its operators in,
// so the harness starts both planes and gives each test a client per plane.
const (
	// PackDPPort and PackCPPort are the ports the pack's planes answer on in the default test group.
	// The pack's scripts and bootstrap resources hardcode them, so another group's unzipped copy has
	// them rewritten by PackPortOffsetEnv's offset.
	PackDPPort = 8090
	PackCPPort = 8095

	// PackPortOffsetEnv carries the number added to each of the pack's ports, so test groups running at
	// the same time each have a pack of their own. The runner sets it on the process of each group.
	PackPortOffsetEnv = "PACK_PORT_OFFSET"

	// PackExtractedDir is where the pack is unzipped, and PackLogDir where each plane logs. A test
	// group has directories of its own, named after it.
	PackExtractedDir = "../../target/out/.test-pack"
	PackLogDir       = "../../target/out/.test-pack-logs"

	// PackAdminUsername is the Data Plane's admin, who signs into the Data Plane's console and,
	// through the Data Plane, into the Control Plane's console, with PackPassword.
	PackAdminUsername = "admin"
	PackPassword      = AdminPassword

	// PackCPConsoleClientID is the client the Data Plane signs the Control Plane's operators in with,
	// and PackConsoleClientID the client the tests sign the admin into the Data Plane with. The pack
	// ships no console of the Data Plane's own, so PreparePack adds that client to its bootstrap.
	PackCPConsoleClientID = "CP_CONSOLE"
	PackConsoleClientID   = "CONSOLE"

	// PackGatewayName is the name the pack registers the Data Plane under on the Control Plane.
	PackGatewayName = "Default Instance"

	// PackStagingPort is where the pack's second Data Plane answers, and PackStagingGatewayName the
	// name it is registered under on the Control Plane. It is a copy of the Data Plane made after setup, so
	// a version captured on the default gateway has somewhere to be deployed to.
	PackStagingPort        = 8096
	PackStagingGatewayName = "staging"
	packStagingDir         = "dp2"

	// PackHomeEnv carries the unzipped pack's path to the test packages.
	PackHomeEnv = "PACK_HOME"

	// packRemovalThreshold replaces gateway.removal_confirmation_threshold on the Control Plane, so a
	// test that deletes many resources is not refused with GTW-1030.
	packRemovalThreshold = 1000

	packControlPlane = "control plane"
	packDataPlane    = "data plane"

	packLoginAttempts = 3
	packReadyTimeout  = 2 * time.Minute
	packSyncTimeout   = 90 * time.Second
)

var (
	packHome  string
	packPlane = []*packProcess{
		{name: "dp", dir: "dp", script: "start.sh", port: PackDPPort},
		{name: "staging", dir: packStagingDir, script: "start.sh", port: PackStagingPort, generated: true, portFlag: true},
		{name: "cp", dir: "cp", script: "start-cp.sh", port: PackCPPort},
	}

	// packLoginMu serializes the sign-ins, which point the shared OAuth helpers at one plane at a time.
	packLoginMu sync.Mutex
	packTokens  = map[string]*packToken{}
	packTokenMu sync.Mutex
)

type packProcess struct {
	name   string
	dir    string
	script string
	port   int
	// args are passed to the script, and generated marks a plane the pack does not ship, which the
	// harness makes after setup.
	args      []string
	generated bool
	// portFlag passes the plane's port, moved by the group's offset, to its script as --port.
	portFlag bool
	cmd      *exec.Cmd
	log      *os.File
}

type packToken struct {
	value   string
	expires time.Time
}

// IsPackRun reports whether this process belongs to a run against the quickstart pack.
func IsPackRun() bool {
	return os.Getenv(IntegrationPlaneEnv) == "pack"
}

// packPortOffset is the number added to each of the pack's ports in this process.
func packPortOffset() int {
	offset, _ := strconv.Atoi(os.Getenv(PackPortOffsetEnv))
	return offset
}

// PackDPURL and PackCPURL are the base URLs of the pack's planes in this test group.
func PackDPURL() string      { return packURL(PackDPPort) }
func PackCPURL() string      { return packURL(PackCPPort) }
func PackStagingURL() string { return packURL(PackStagingPort) }

func packURL(port int) string {
	return fmt.Sprintf("https://localhost:%d", port+packPortOffset())
}

// packGroupDir is a directory of this test group: the directory itself in the default group, and
// one named after the group otherwise.
func packGroupDir(dir string) string {
	if group := TestGroup(); group != "" && group != "default" {
		return dir + "-" + group
	}
	return dir
}

// PackHome returns the unzipped pack's directory: the one PreparePack made in the runner, or the one
// the runner handed to a test package in PackHomeEnv.
func PackHome() string {
	if packHome != "" {
		return packHome
	}
	return os.Getenv(PackHomeEnv)
}

// PreparePack unzips the newest quickstart pack into PackExtractedDir.
func PreparePack() error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("the pack suite drives the pack's bash scripts and does not run on windows")
	}
	zipFile, err := findPackZip()
	if err != nil {
		return err
	}
	log.Printf("Using quickstart pack %s", zipFile)

	extractedDir := packGroupDir(PackExtractedDir)
	if err := os.RemoveAll(extractedDir); err != nil {
		return fmt.Errorf("failed to clear the pack directory: %w", err)
	}
	if err := os.MkdirAll(extractedDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create the pack directory: %w", err)
	}
	r, err := zip.OpenReader(zipFile)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	for _, f := range r.File {
		if err := extractFile(f, extractedDir); err != nil {
			return err
		}
	}

	home, err := findPackHome(extractedDir)
	if err != nil {
		return err
	}
	if packHome, err = filepath.Abs(home); err != nil {
		return err
	}
	if err := rewritePackPorts(packHome, packPortOffset()); err != nil {
		return err
	}
	if err := addPackConsoleClient(packHome); err != nil {
		return err
	}
	return os.Setenv(PackHomeEnv, packHome)
}

// gatewayBootstrapPath is the bootstrap the gateway pack ships, which holds its CONSOLE application.
const gatewayBootstrapPath = "../../backend/cmd/server/bootstrap/01-default-resources.yaml"

// addPackConsoleClient adds the gateway's CONSOLE application to the Data Plane's bootstrap, which
// setup.sh applies with the rest of it. The pack ships no console of the Data Plane's own, so the
// tests sign the admin in to the Data Plane through it. A version leaves its id out, so it never
// travels to another gateway.
func addPackConsoleClient(home string) error {
	content, err := os.ReadFile(gatewayBootstrapPath)
	if err != nil {
		return err
	}
	for _, doc := range strings.Split(string(content), "\n---\n") {
		if strings.Contains(doc, "clientId: "+PackConsoleClientID+"\n") {
			file := filepath.Join(home, "dp", "bootstrap", "99-test-console.yaml")
			return os.WriteFile(file, []byte(doc+"\n"), 0o600)
		}
	}
	return fmt.Errorf("%s has no %s application", gatewayBootstrapPath, PackConsoleClientID)
}

// packPortPattern matches the pack's two ports as whole numbers.
var packPortPattern = regexp.MustCompile(`\b(` + strconv.Itoa(PackDPPort) + `|` + strconv.Itoa(PackCPPort) + `)\b`)

// packTextFileExtensions are the files of the pack that name its ports: scripts, deployment and
// bootstrap resources, and the consoles' runtime configuration (config.js). Binaries, keys and
// certificates are left as they are.
var packTextFileExtensions = map[string]bool{
	".sh": true, ".yaml": true, ".yml": true, ".js": true, ".json": true, ".env": true, ".html": true,
}

// rewritePackPorts moves every port the unzipped pack names up by offset, so the planes of a test
// group do not meet the planes of another. The pack hardcodes its ports in its scripts, its
// deployment.yaml files and its bootstrap resources, which is why they are edited as text.
func rewritePackPorts(home string, offset int) error {
	if offset == 0 {
		return nil
	}
	return filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !packTextFileExtensions[filepath.Ext(path)] {
			return err
		}
		// Of the consoles' scripts only the runtime configuration names a port.
		if filepath.Ext(path) == ".js" && filepath.Base(path) != "config.js" {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rewritten := packPortPattern.ReplaceAllFunc(content, func(port []byte) []byte {
			number, _ := strconv.Atoi(string(port))
			return []byte(strconv.Itoa(number + offset))
		})
		if bytes.Equal(content, rewritten) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(path, rewritten, info.Mode().Perm())
	})
}

// findPackZip finds the newest quickstart pack in the target directory. Its name is the product, a
// version and the platform, which sets it apart from the gateway and Control Plane packs that carry
// a word before the version.
func findPackZip() (string, error) {
	goos, goarch := detectOSAndArchitecture()
	files, err := filepath.Glob(filepath.Join(TargetDir, fmt.Sprintf("thunderid-[0-9v]*-%s-%s.zip", goos, goarch)))
	if err != nil {
		return "", err
	}
	version := func(file string) string {
		name := strings.TrimSuffix(filepath.Base(file), fmt.Sprintf("-%s-%s.zip", goos, goarch))
		return strings.TrimPrefix(strings.TrimPrefix(name, "thunderid-"), "v")
	}
	var newest string
	for _, file := range files {
		if newest == "" || compareVersions(version(file), version(newest)) > 0 {
			newest = file
		}
	}
	if newest == "" {
		return "", fmt.Errorf("no quickstart pack matching thunderid-<version>-%s-%s.zip in %s, run build_quickstart first",
			goos, goarch, TargetDir)
	}
	return newest, nil
}

// findPackHome finds the directory holding the two planes. A zip built on a Unix host has a root
// folder; one built elsewhere may not.
func findPackHome(root string) (string, error) {
	candidates := []string{root}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			candidates = append(candidates, filepath.Join(root, entry.Name()))
		}
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "setup.sh")); err != nil {
			continue
		}
		missing := ""
		for _, plane := range packPlane {
			if plane.generated {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, plane.dir)); err != nil {
				missing = plane.dir
			}
		}
		if missing == "" {
			return dir, nil
		}
	}
	return "", fmt.Errorf("the zip is not a quickstart pack: no folder with setup.sh, dp and cp")
}

// RunPackSetup runs the pack's setup.sh once, with the accounts and keys the test packages sign in
// and call with pinned instead of generated. setup.sh kills whatever holds the pack's ports.
func RunPackSetup() error {
	cmd := exec.Command("bash", "setup.sh")
	cmd.Dir = packHome
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"ADMIN_USERNAME="+PackAdminUsername,
		"ADMIN_PASSWORD="+PackPassword,
		"QUICKSTART_GATEWAY_KEY="+ManagementAPIKey,
	)
	log.Println("Running the pack's setup.sh, which bootstraps both planes...")
	return cmd.Run()
}

// ApplyPackOverlays adds what the tests need to the planes' deployment.yaml. Each file already holds
// a top-level section of most names, and the loader refuses a key defined twice, so the Control
// Plane's gateway section is edited in place and the Data Plane's new section is appended.
func ApplyPackOverlays() error {
	cpYaml := filepath.Join(packHome, "cp", "deployment.yaml")
	shipped, err := os.ReadFile(cpYaml)
	if err != nil {
		return err
	}
	if !strings.Contains(string(shipped), "max_gateways: 1") {
		return fmt.Errorf("%s does not set max_gateways to 1", cpYaml)
	}
	raised := strings.Replace(string(shipped), "max_gateways: 1", "max_gateways: 2", 1)
	if err = os.WriteFile(cpYaml, []byte(raised), 0o600); err != nil {
		return err
	}
	err = insertAfterLine(cpYaml, "gateway:", fmt.Sprintf("  removal_confirmation_threshold: %d",
		packRemovalThreshold))
	if err != nil {
		return err
	}

	dpYaml := filepath.Join(packHome, "dp", "deployment.yaml")
	current, err := os.ReadFile(dpYaml)
	if err != nil {
		return err
	}
	if hasTopLevelKey(string(current), "identity_provider") {
		return fmt.Errorf("%s already has an identity_provider section", dpYaml)
	}
	overlay := fmt.Sprintf("\nidentity_provider:\n  google_base_url: %q\n  github_base_url: %q\n",
		"http://localhost:8093", "http://localhost:8092")
	return os.WriteFile(dpYaml, append(current, []byte(overlay)...), 0o600)
}

// PreparePackStaging makes the pack's second Data Plane: a copy of the Data Plane, taken after setup,
// that answers on PackStagingPort, trusts the same management key and trusts the Data Plane as the
// issuer of the operator's tokens, as a gateway registered on the Control Plane does. It shares the
// Data Plane's certificate, so the Control Plane, which trusts that one, reaches it. Call it after
// ApplyPackOverlays and before StartPack.
func PreparePackStaging() error {
	source := filepath.Join(packHome, "dp")
	target := filepath.Join(packHome, packStagingDir)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if out, err := exec.Command("cp", "-R", source, target).CombinedOutput(); err != nil {
		return fmt.Errorf("failed to copy the data plane: %w: %s", err, out)
	}

	yamlPath := filepath.Join(target, "deployment.yaml")
	content, err := os.ReadFile(yamlPath)
	if err != nil {
		return err
	}
	port := regexp.MustCompile(`(?m)^  port: \d+$`)
	if !port.Match(content) {
		return fmt.Errorf("%s has no server port to move", yamlPath)
	}
	moved := port.ReplaceAllLiteral(content, []byte(fmt.Sprintf("  port: %d", PackStagingPort+packPortOffset())))
	if err := os.WriteFile(yamlPath, moved, 0o600); err != nil {
		return err
	}
	return insertAfterLine(yamlPath, "  security:", fmt.Sprintf(
		"    trusted_issuer:\n      issuer: %q\n      jwks_url: %q\n      audience: %q\n      ca_cert_file: %q",
		PackDPURL(), PackDPURL()+"/oauth2/jwks", PackCPURL(), "config/certs/server.cert"))
}

// RegisterPackStaging registers the second Data Plane on the Control Plane as a gateway that is not the
// default, so versions can be deployed to it.
func RegisterPackStaging() error {
	certificate, err := os.ReadFile(filepath.Join(packHome, "dp", "config", "certs", "server.cert"))
	if err != nil {
		return err
	}
	var registered struct {
		ID string `json:"id"`
	}
	status, raw, err := PackCP().Do(http.MethodPost, "/gateways", map[string]any{
		"name":          PackStagingGatewayName,
		"baseUrl":       PackStagingURL(),
		"key":           ManagementAPIKey,
		"caCertificate": string(certificate),
		"isDefault":     false,
	}, &registered)
	if err != nil {
		return err
	}
	if status != http.StatusCreated {
		return fmt.Errorf("registering the staging gateway answered %d: %s", status, raw)
	}
	return nil
}

// hasTopLevelKey reports whether a YAML document has the key at its top level.
func hasTopLevelKey(content, key string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, key+":") {
			return true
		}
	}
	return false
}

// insertAfterLine inserts a line after the first line equal to anchor.
func insertAfterLine(path, anchor, line string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(content), "\n")
	for i, existing := range lines {
		if strings.TrimRight(existing, " \t\r") != anchor {
			continue
		}
		out := append([]string{}, lines[:i+1]...)
		out = append(out, line)
		out = append(out, lines[i+1:]...)
		return os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o600)
	}
	return fmt.Errorf("%s has no %q line to add %q after", path, anchor, strings.TrimSpace(line))
}

// StartPack starts the Data Plane and the Control Plane, each from its own script with its
// own log, and waits until both answer.
func StartPack() error {
	logDirPath := packGroupDir(PackLogDir)
	if err := os.MkdirAll(logDirPath, os.ModePerm); err != nil {
		return err
	}
	logDir, err := filepath.Abs(logDirPath)
	if err != nil {
		return err
	}
	for _, plane := range packPlane {
		logFile, err := os.Create(filepath.Join(logDir, plane.name+".log"))
		if err != nil {
			return err
		}
		args := append([]string{plane.script}, plane.args...)
		if plane.portFlag {
			args = append(args, "--port", strconv.Itoa(plane.port+packPortOffset()))
		}
		cmd := exec.Command("bash", args...)
		cmd.Dir = filepath.Join(packHome, plane.dir)
		cmd.Stdout = logFile
		cmd.Stderr = logFile
		if err := cmd.Start(); err != nil {
			_ = logFile.Close()
			StopPack()
			return fmt.Errorf("failed to start %s: %w", plane.name, err)
		}
		plane.cmd, plane.log = cmd, logFile
		log.Printf("Started %s (pid %d), log: %s", plane.name, cmd.Process.Pid, logFile.Name())
	}
	for _, plane := range packPlane {
		if err := waitForHealth(packURL(plane.port), packReadyTimeout); err != nil {
			StopPack()
			return fmt.Errorf("%s did not start, see %s: %w", plane.name,
				filepath.Join(logDir, plane.name+".log"), err)
		}
	}
	return nil
}

// waitForHealth polls a plane's liveness endpoint until it answers.
func waitForHealth(baseURL string, timeout time.Duration) error {
	client := packPlainClient()
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/health/liveness")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = fmt.Errorf("liveness answered %d", resp.StatusCode)
		} else {
			last = err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return last
}

// StopPack stops the two planes: a stop signal to each script, which stops the server it started,
// and then whatever still holds a port.
func StopPack() {
	for _, plane := range packPlane {
		if plane.cmd != nil && plane.cmd.Process != nil {
			_ = sendStopSignal(plane.cmd.Process)
		}
	}
	for _, plane := range packPlane {
		if plane.cmd != nil {
			done := make(chan struct{})
			go func(cmd *exec.Cmd) { _ = cmd.Wait(); close(done) }(plane.cmd)
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				_ = plane.cmd.Process.Kill()
			}
			plane.cmd = nil
		}
		if plane.log != nil {
			_ = plane.log.Close()
			plane.log = nil
		}
		killPort(plane.port + packPortOffset())
	}
}

// killPort kills whatever listens on a port, in case a server outlived its script.
func killPort(port int) {
	out, err := exec.Command("lsof", "-ti", fmt.Sprintf("tcp:%d", port)).Output()
	if err != nil {
		return
	}
	for _, pid := range strings.Fields(string(out)) {
		_ = exec.Command("kill", "-9", pid).Run()
	}
}

// PackEnv is the environment a test package needs to find the pack.
func PackEnv() []string {
	return []string{
		IntegrationPlaneEnv + "=pack",
		PackHomeEnv + "=" + packHome,
	}
}

// packLogin signs a user in through a client on one plane with the authorization code flow and PKCE,
// and returns the token. The shared OAuth helpers call TestServerURL, so it is pointed at the plane
// for the length of the sign-in.
//
// A plane refuses a grant as revoked when a change to the user's roles or scopes, such as a sync that
// re-imports them, landed in the same second the grant was established. The sign-in is tried again
// after that second has passed.
func packLogin(baseURL, clientID, redirectURI, scope, resource, username, password string) (*TokenResponse, error) {
	packLoginMu.Lock()
	defer packLoginMu.Unlock()
	previous := TestServerURL
	TestServerURL = baseURL
	defer func() { TestServerURL = previous }()

	var response *TokenResponse
	var err error
	for attempt := 0; attempt < packLoginAttempts; attempt++ {
		response, err = ObtainAccessTokenWithPassword(clientID, redirectURI, scope, username, password, true, "",
			resource)
		if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
			return response, err
		}
		time.Sleep(1100 * time.Millisecond)
	}
	return response, err
}

// cachedPackToken returns a plane's token, signing in again when it has under five minutes left.
func cachedPackToken(plane string, signIn func() (*TokenResponse, error)) (string, error) {
	packTokenMu.Lock()
	defer packTokenMu.Unlock()
	if t := packTokens[plane]; t != nil && time.Now().Before(t.expires.Add(-5*time.Minute)) {
		return t.value, nil
	}
	response, err := signIn()
	if err != nil {
		return "", fmt.Errorf("failed to sign in to the %s: %w", plane, err)
	}
	packTokens[plane] = &packToken{
		value:   response.AccessToken,
		expires: time.Now().Add(time.Duration(response.ExpiresIn) * time.Second),
	}
	return response.AccessToken, nil
}

// forgetPackToken drops a plane's token, so the next request signs in again.
func forgetPackToken(plane string) {
	packTokenMu.Lock()
	defer packTokenMu.Unlock()
	delete(packTokens, plane)
}

// PackCPToken returns a Control Plane token. The Control Plane issues none of its own: the Data Plane
// signs the pack's admin in through CP_CONSOLE, for the Control Plane's own URL as the resource.
func PackCPToken() (string, error) {
	return cachedPackToken(packControlPlane, func() (*TokenResponse, error) {
		return packLogin(PackDPURL(), PackCPConsoleClientID, PackCPURL()+"/console", "system", PackCPURL(),
			PackAdminUsername, PackPassword)
	})
}

// PackDPToken returns a Data Plane token for the pack's admin, through PackConsoleClientID.
func PackDPToken() (string, error) {
	return cachedPackToken(packDataPlane, func() (*TokenResponse, error) {
		return packLogin(PackDPURL(), PackConsoleClientID, PackDPURL()+"/console", "system",
			PackDPURL()+"/mcp", PackAdminUsername, PackPassword)
	})
}

// PackLoginAs signs a user in on the Data Plane through a client, with the authorization code flow and
// PKCE, as a person signing in to an application does. The error says why the sign-in was refused.
func PackLoginAs(clientID, redirectURI, scope, username, password string) (*TokenResponse, error) {
	return packLogin(PackDPURL(), clientID, redirectURI, scope, "", username, password)
}

// PackStagingLoginAs is PackLoginAs on the second Data Plane.
func PackStagingLoginAs(clientID, redirectURI, scope, username, password string) (*TokenResponse, error) {
	return packLogin(PackStagingURL(), clientID, redirectURI, scope, "", username, password)
}

// packPlainClient is an HTTP client that trusts the pack's self-signed certificate and sends no
// credentials of its own.
func packPlainClient() *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
}

// PackPlane is a client for one plane of the pack.
type PackPlane struct {
	// BaseURL is the plane's address.
	BaseURL string
	client  *http.Client
	headers map[string]string
	// name is the key of the plane's cached token, when it has one. A request refused as
	// unauthorized is sent once more with a fresh token, for a token the plane revoked since.
	name string
}

// PackCP is a client for the Control Plane that sends the pack admin's token.
func PackCP() *PackPlane {
	return &PackPlane{BaseURL: PackCPURL(), client: NewHTTPClientWithTokenProvider(PackCPToken), name: packControlPlane}
}

// PackDP is a client for the Data Plane that sends the pack admin's token.
func PackDP() *PackPlane {
	return &PackPlane{BaseURL: PackDPURL(), client: NewHTTPClientWithTokenProvider(PackDPToken), name: packDataPlane}
}

// PackDPWithCPToken is a client for the Data Plane that sends the Control Plane token, as the Control
// Plane's console does when it authors on the Data Plane.
func PackDPWithCPToken() *PackPlane {
	return &PackPlane{BaseURL: PackDPURL(), client: NewHTTPClientWithTokenProvider(PackCPToken), name: packControlPlane}
}

// PackCPWithDPToken is a client for the Control Plane that sends the Data Plane's own Console
// token, which the Control Plane does not accept.
func PackCPWithDPToken() *PackPlane {
	return &PackPlane{BaseURL: PackCPURL(), client: NewHTTPClientWithTokenProvider(PackDPToken)}
}

// PackPortOffset is the number added to each of the pack's ports in this test group.
func PackPortOffset() int { return packPortOffset() }

// PackStaging is a client for the second Data Plane that sends the Control Plane token, which the
// second Data Plane accepts because it trusts the Data Plane as issuer, as the Control Plane's console
// does when it works on a gateway other than the default one.
func PackStaging() *PackPlane {
	return &PackPlane{BaseURL: PackStagingURL(), client: NewHTTPClientWithTokenProvider(PackCPToken),
		name: packControlPlane}
}

// PackStagingManagement is a client for the second Data Plane that presents the management API key,
// for the values a deploy needs there.
func PackStagingManagement() *PackPlane {
	return &PackPlane{BaseURL: PackStagingURL(), client: packPlainClient(),
		headers: map[string]string{ManagementAPIKeyHeader: ManagementAPIKey}}
}

// PackDPManagement is a client for the Data Plane that presents the management API key, as a
// deployment pipeline does, for the variable store and the import.
func PackDPManagement() *PackPlane {
	return &PackPlane{BaseURL: PackDPURL(), client: packPlainClient(),
		headers: map[string]string{ManagementAPIKeyHeader: ManagementAPIKey}}
}

// PackAnonymous is a client for the plane at baseURL that sends no credentials.
func PackAnonymous(baseURL string) *PackPlane {
	return &PackPlane{BaseURL: baseURL, client: packPlainClient()}
}

// Do sends a request with a JSON body and returns the status and the raw response. A non-nil out
// receives the decoded response.
func (p *PackPlane) Do(method, path string, in, out any) (int, []byte, error) {
	return p.DoWithHeaders(method, path, in, out, nil)
}

// DoWithHeaders is Do with extra request headers.
func (p *PackPlane) DoWithHeaders(method, path string, in, out any, headers map[string]string) (int, []byte, error) {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return 0, nil, err
		}
	}
	status, raw, err := p.send(method, path, payload, out, headers)
	if err == nil && status == http.StatusUnauthorized && p.name != "" {
		forgetPackToken(p.name)
		status, raw, err = p.send(method, path, payload, out, headers)
	}
	return status, raw, err
}

// send sends one request.
func (p *PackPlane) send(method, path string, payload []byte, out any, headers map[string]string) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, p.BaseURL+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range p.headers {
		req.Header.Set(name, value)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && len(raw) > 0 && resp.StatusCode < http.StatusMultipleChoices {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("failed to decode %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, raw, nil
}

// PostForm sends a form-encoded body, as the token endpoint takes, and returns the status and the raw
// response. A client that authenticates with a secret passes it in headers as a Basic Authorization.
func (p *PackPlane) PostForm(path string, form url.Values, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodPost, p.BaseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}
