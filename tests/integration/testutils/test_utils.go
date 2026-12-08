// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	TargetDir                   = "../../target/dist"
	TestDeploymentYamlPath      = "./resources/deployment.yaml"
	DefaultConfigJSONPath       = "../../backend/cmd/server/config/default.json"
	TestDatabaseSchemaDirectory = "resources/dbscripts"
	DatabaseFileBasePath        = "database/"

	// GoogleMockBaseURL and GitHubMockBaseURL point the /connections/google and
	// /connections/github vendors at the Google and GitHub mock services the test runner hosts
	// instead of the real accounts.google.com/github.com endpoints. They must match
	// mockservices.Ports.
	GoogleMockBaseURL = "http://localhost:8093"
	GitHubMockBaseURL = "http://localhost:8092"
)

// ExtractedDir is where the product is unzipped. Each test group unzips its own copy.
var ExtractedDir = extractedDir()

func extractedDir() string {
	if group := TestGroup(); group != "" {
		return filepath.Join("../../target/out/.test/groups", group)
	}
	return "../../target/out/.test"
}

// DefaultServerPort is the port the server runs on when the runner sets no SERVER_PORT.
const DefaultServerPort = "8095"

// ServerPort returns the port of the server under test. The runner sets SERVER_PORT for the process
// of each test group and for the test packages it runs, so a SERVER_PORT set anywhere else is ignored.
func ServerPort() string {
	if TestGroup() != "" || os.Getenv("SERVER_EXTRACTED_HOME") != "" {
		if port := os.Getenv("SERVER_PORT"); port != "" {
			return port
		}
	}
	return DefaultServerPort
}

// ServerBinary is the name of the server binary, platform-dependent.
var ServerBinary string

func init() {
	if runtime.GOOS == "windows" {
		ServerBinary = "thunderid.exe"
	} else {
		ServerBinary = "thunderid"
	}
}

// deploymentYamlSource is the deployment.yaml ReplaceResources installs. The Control Plane suite
// replaces it through UseControlPlane.
var deploymentYamlSource = TestDeploymentYamlPath

// Package-level variables for server configuration
var (
	serverPort           string
	zipFilePattern       string
	extractedProductHome string
	serverCmd            *exec.Cmd
	serverPid            int
	isInitialized        bool
	subprocessMode       bool
	dbType               string
)

// InitializeTestContext initializes the package-level variables for server configuration.
func InitializeTestContext(port string, zipPattern string, databaseType string) {
	serverPort = port
	zipFilePattern = zipPattern
	dbType = databaseType
	isInitialized = true
}

// GetExtractedProductHome returns the absolute path to the extracted product directory.
// main.go uses this to propagate the path to test subprocesses via an env var.
// Returning an absolute path ensures it resolves correctly regardless of the working
// directory of the consumer (e.g. a test subprocess running from a sub-package directory).
func GetExtractedProductHome() string {
	// A test subprocess has the path in its environment but no initialized context until something
	// asks for it, so resolve lazily rather than panicking on the un-set package variable.
	ensureInitialized()

	if extractedProductHome == "" {
		panic("Extracted product home is not set")
	}

	abs, err := filepath.Abs(extractedProductHome)
	if err != nil {
		return extractedProductHome
	}
	return abs
}

// GetServerPID returns the PID of the running the server process, or 0 if not started.
// main.go uses this to propagate the PID to test subprocesses via an env var so that
// they can stop and restart the server when required.
func GetServerPID() int {
	return serverPid
}

// ensureInitialized checks if the test context has been initialized.
// When the test context has not been set up via InitializeTestContext (e.g. when a
// test subprocess was started by runTests in main.go), it attempts a lazy
// initialization from environment variables that main.go exports before running tests:
//
//	SERVER_EXTRACTED_HOME – path to the extracted product directory
//	SERVER_PORT    – port the server is listening on
//	ZIP_PATTERN    – zip file glob used to locate the product archive
//	SERVER_PID     – PID of the running server process
func ensureInitialized() {
	if isInitialized {
		return
	}

	// Attempt lazy initialization from environment variables injected by main.go.
	if home := os.Getenv("SERVER_EXTRACTED_HOME"); home != "" {
		extractedProductHome = home
		serverPort = os.Getenv("SERVER_PORT")
		zipFilePattern = os.Getenv("ZIP_PATTERN")
		dbType = os.Getenv("DB_TYPE")
		if dbType == "" {
			dbType = "sqlite"
		}
		if pidStr := os.Getenv("SERVER_PID"); pidStr != "" {
			if pid, err := strconv.Atoi(pidStr); err == nil {
				serverPid = pid
			}
		}
		subprocessMode = true
		isInitialized = true
		return
	}

	panic("Test context not initialized. Call InitializeTestContext() first.")
}

func UnzipProduct() error {
	// Find the zip file.
	files, err := findMatchingZipFile(zipFilePattern)
	if err != nil || len(files) == 0 {
		return fmt.Errorf("zip file not found in target directory")
	}

	// Unzip the file
	zipFile := files[0]
	r, err := zip.OpenReader(zipFile)
	if err != nil {
		return err
	}
	defer r.Close()

	if err := os.MkdirAll(ExtractedDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create extraction directory: %v", err)
	}

	// Determine the extraction target directory.
	// Some zips (e.g., built on macOS/Linux) include a root directory prefix matching the zip name,
	// while others (e.g., built on Windows with ZipFile.CreateFromDirectory) do not.
	// Detect this by checking if any entry starts with the expected prefix.
	// We scan all entries because macOS archives may include metadata entries (e.g., __MACOSX/)
	// before the actual content directory.
	expectedPrefix := filepath.Base(zipFile[:len(zipFile)-4]) + "/"
	hasRootDir := false
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, expectedPrefix) {
			hasRootDir = true
			break
		}
	}

	extractDir := ExtractedDir
	if !hasRootDir {
		// Zip entries don't have the root directory prefix; extract into a subdirectory
		extractDir = filepath.Join(ExtractedDir, filepath.Base(zipFile[:len(zipFile)-4]))
		if err := os.MkdirAll(extractDir, os.ModePerm); err != nil {
			return fmt.Errorf("failed to create extraction subdirectory: %v", err)
		}
	}

	for _, f := range r.File {
		err := extractFile(f, extractDir)
		if err != nil {
			return err
		}
	}

	productHome, err := getExtractedProductHome()
	if err != nil {
		return err
	}
	extractedProductHome = productHome

	// Set executable permissions for the server binary (not needed on Windows)
	if runtime.GOOS != "windows" {
		serverPath := filepath.Join(productHome, ServerBinary)
		if err := os.Chmod(serverPath, 0755); err != nil {
			return fmt.Errorf("failed to set executable permissions for server binary: %v", err)
		}
	}

	return nil
}

func extractFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	// Guard against zip path traversal (e.g., entries containing "../")
	path := filepath.Join(dest, f.Name)
	if !strings.HasPrefix(filepath.Clean(path), filepath.Clean(dest)+string(os.PathSeparator)) {
		return fmt.Errorf("illegal file path in zip: %s", f.Name)
	}
	if f.FileInfo().IsDir() {
		return os.MkdirAll(path, os.ModePerm)
	}

	os.MkdirAll(filepath.Dir(path), os.ModePerm)
	mode := f.Mode()
	if mode == 0 {
		mode = 0666
	}
	outFile, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer outFile.Close()

	_, err = io.Copy(outFile, rc)

	return err
}

// getExtractedProductHome constructs the path to the unzipped folder.
func getExtractedProductHome() (string, error) {
	files, err := findMatchingZipFile(zipFilePattern)
	if err != nil || len(files) == 0 {
		return "", fmt.Errorf("zip file not found in target directory")
	}
	zipFile := files[0]

	return filepath.Join(ExtractedDir, filepath.Base(zipFile[:len(zipFile)-4])), nil
}

// findMatchingZipFile finds zip files that match our specific version pattern criteria
func findMatchingZipFile(zipFilePattern string) ([]string, error) {
	path := filepath.Join(TargetDir, zipFilePattern)
	files, err := filepath.Glob(path)
	if err != nil {
		return nil, err
	}

	// Filter the files to only include those that have a version number or 'v' after 'thunderid-gateway-'
	var matchingFiles []string
	for _, file := range files {
		baseName := filepath.Base(file)
		parts := strings.Split(baseName, "-")
		if len(parts) >= 4 {
			// Check if the third part starts with a number or 'v'
			thirdPart := parts[2]
			if len(thirdPart) > 0 && (thirdPart[0] == 'v' || (thirdPart[0] >= '0' && thirdPart[0] <= '9')) {
				matchingFiles = append(matchingFiles, file)
			}
		}
	}

	// Prefer the newest package version first to avoid selecting stale distributions.
	sort.SliceStable(matchingFiles, func(i, j int) bool {
		versionI := extractVersionFromZipName(filepath.Base(matchingFiles[i]))
		versionJ := extractVersionFromZipName(filepath.Base(matchingFiles[j]))

		cmp := compareVersions(versionI, versionJ)
		if cmp != 0 {
			return cmp > 0
		}

		infoI, errI := os.Stat(matchingFiles[i])
		infoJ, errJ := os.Stat(matchingFiles[j])
		if errI == nil && errJ == nil {
			return infoI.ModTime().After(infoJ.ModTime())
		}

		return matchingFiles[i] > matchingFiles[j]
	})

	return matchingFiles, nil
}

func extractVersionFromZipName(zipName string) string {
	parts := strings.Split(zipName, "-")
	if len(parts) < 4 {
		return ""
	}
	return strings.TrimPrefix(parts[2], "v")
}

// parseVersionSegment splits a segment like "0-rc1" into its numeric value and optional
// pre-release suffix. A segment with no suffix has preRelease == "".
func parseVersionSegment(seg string) (numeric int, preRelease string) {
	if idx := strings.Index(seg, "-"); idx >= 0 {
		if n, err := strconv.Atoi(seg[:idx]); err == nil {
			return n, seg[idx+1:]
		}
	}
	if n, err := strconv.Atoi(seg); err == nil {
		return n, ""
	}
	return 0, ""
}

func compareVersions(versionA string, versionB string) int {
	segmentsA := strings.Split(versionA, ".")
	segmentsB := strings.Split(versionB, ".")

	maxLen := len(segmentsA)
	if len(segmentsB) > maxLen {
		maxLen = len(segmentsB)
	}

	for i := 0; i < maxLen; i++ {
		var segA, segB string
		if i < len(segmentsA) {
			segA = segmentsA[i]
		}
		if i < len(segmentsB) {
			segB = segmentsB[i]
		}

		numA, preA := parseVersionSegment(segA)
		numB, preB := parseVersionSegment(segB)

		if numA != numB {
			if numA > numB {
				return 1
			}
			return -1
		}

		// Same numeric part: release (no suffix) > pre-release (has suffix).
		if preA == "" && preB != "" {
			return 1
		}
		if preA != "" && preB == "" {
			return -1
		}
		if preA != preB {
			if preA > preB {
				return 1
			}
			return -1
		}
	}

	return 0
}

func ReplaceResources(zipFilePattern string) error {
	log.Println("Replacing resources...")

	cwd, err := os.Getwd()
	if err != nil {
		log.Printf("Error getting current directory: %v", err)
	} else {
		log.Printf("Current working directory: %s", cwd)
	}

	destPath := filepath.Join(extractedProductHome, "deployment.yaml")

	// Ensure the destination directory exists
	if err := os.MkdirAll(filepath.Dir(destPath), os.ModePerm); err != nil {
		return fmt.Errorf("failed to create conf directory: %v", err)
	}

	err = copyFile(deploymentYamlSource, destPath)
	if err != nil {
		return fmt.Errorf("failed to replace deployment.yaml: %v", err)
	}

	defaultConfigDestPath := filepath.Join(extractedProductHome, "config", "default.json")

	if err := os.MkdirAll(filepath.Dir(defaultConfigDestPath), os.ModePerm); err != nil {
		return fmt.Errorf("failed to create resources conf directory: %v", err)
	}

	err = copyFile(DefaultConfigJSONPath, defaultConfigDestPath)
	if err != nil {
		return fmt.Errorf("failed to replace default.json: %v", err)
	}

	if err := addExtraSigningKeys(defaultConfigDestPath); err != nil {
		return fmt.Errorf("failed to add extra signing keys: %v", err)
	}

	return nil
}

// CopyDeclarativeResources copies declarative resource fixtures from the test resources directory
// into the extracted product's config/resources directory.
// This enables the server to load declarative resources on startup.
func CopyDeclarativeResources(zipFilePattern string) error {
	log.Println("Copying declarative resources...")

	srcPath := "./resources/declarative_resources"
	destPath := filepath.Join(extractedProductHome, "config", "resources")

	// Check if source directory exists
	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		log.Println("No declarative resources directory found, skipping copy")
		return nil
	}

	// Ensure destination directory exists
	if err := os.MkdirAll(destPath, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create resources directory: %v", err)
	}

	// Copy each declarative resource subdirectory
	resourceDirs := []string{
		"agents",
		"applications",
		"authorization_detail_types",
		"connections",
		"credential_configurations",
		"flows",
		"gateways",
		"groups",
		"layouts",
		"notification_templates",
		"organization_units",
		"ou_types",
		"presentation_definitions",
		"resource_servers",
		"roles",
		"server_configs",
		"themes",
		"user_types",
		"users",
	}

	for _, dir := range resourceDirs {
		srcSubPath := filepath.Join(srcPath, dir)
		destSubPath := filepath.Join(destPath, dir)

		// Check if source subdirectory exists
		if _, err := os.Stat(srcSubPath); os.IsNotExist(err) {
			log.Printf("Declarative resource directory %s not found, skipping", dir)
			continue
		}

		// Create destination subdirectory
		if err := os.MkdirAll(destSubPath, os.ModePerm); err != nil {
			return fmt.Errorf("failed to create declarative resource directory %s: %v", dir, err)
		}

		// Copy the directory contents
		if err := copyDirectory(srcSubPath, destSubPath); err != nil {
			return fmt.Errorf("failed to copy declarative resources for %s: %v", dir, err)
		}

		log.Printf("Copied declarative resources for %s", dir)
	}

	return nil
}

// extraSigningKeys are JWT signing keys added to the test server on top of the
// RSA and ECDSA keys the bundled default.json already configures. They give the
// JWKS endpoint an EdDSA key and an ML-DSA (post-quantum) key so every branch of
// the JWKS serialization runs during the integration suite. The cert/key
// fixtures live in testutils/testdata; the RSA and ECDSA material is generated
// by the distribution's setup.sh.
var extraSigningKeys = []struct {
	id      string
	fixture string
}{
	{id: "ed25519-key", fixture: "ed25519-signing"},
	{id: "mldsa-key", fixture: "mldsa-signing"},
}

// addExtraSigningKeys copies the EdDSA and ML-DSA signing fixtures into the
// extracted product's config/certs directory and registers them in default.json.
func addExtraSigningKeys(defaultConfigPath string) error {
	certsDir := filepath.Join(extractedProductHome, "config", "certs")
	if err := os.MkdirAll(certsDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create certs directory: %w", err)
	}

	data, err := os.ReadFile(defaultConfigPath)
	if err != nil {
		return fmt.Errorf("failed to read default.json: %w", err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse default.json: %w", err)
	}
	crypto, ok := cfg["crypto"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("default.json has no crypto section")
	}
	keys, _ := crypto["keys"].([]interface{})

	for _, k := range extraSigningKeys {
		for _, ext := range []string{"cert", "key"} {
			src := filepath.Join("testutils", "testdata", k.fixture+"."+ext)
			if err := copyFile(src, filepath.Join(certsDir, k.fixture+"."+ext)); err != nil {
				return fmt.Errorf("failed to copy signing fixture %s: %w", src, err)
			}
		}
		keys = append(keys, map[string]interface{}{
			"id":        k.id,
			"cert_file": "config/certs/" + k.fixture + ".cert",
			"key_file":  "config/certs/" + k.fixture + ".key",
		})
	}
	crypto["keys"] = keys

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal default.json: %w", err)
	}
	if err := os.WriteFile(defaultConfigPath, out, 0644); err != nil {
		return fmt.Errorf("failed to write default.json: %w", err)
	}
	return nil
}

func copyFile(src, dest string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	destFile, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer destFile.Close()

	_, err = io.Copy(destFile, srcFile)

	return err
}

func copyDirectory(src, dest string) error {
	srcDir, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcDir.Close()

	entries, err := srcDir.Readdir(-1)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		destPath := filepath.Join(dest, entry.Name())

		if entry.IsDir() {
			err = os.MkdirAll(destPath, os.ModePerm)
			if err != nil {
				return err
			}
			err = copyDirectory(srcPath, destPath)
			if err != nil {
				return err
			}
		} else {
			err = copyFile(srcPath, destPath)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func RunInitScript(zipFilePattern string) error {
	log.Println("Running init script...")

	// The workflow creates the PostgreSQL databases a single server uses. A test group creates its own.
	if dbType == "postgres" {
		if TestGroup() != "" {
			return createPostgresDatabases()
		}
		log.Println("Skipping database initialization for PostgreSQL (already initialized in workflow)")
		return nil
	}

	// Ensure the database directory exists
	dbDir := filepath.Join(extractedProductHome, DatabaseFileBasePath)
	if err := os.MkdirAll(dbDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create database directory: %v", err)
	}

	// Verify sqlite3 CLI is available before attempting database initialization
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return fmt.Errorf("sqlite3 CLI not found in PATH: please install sqlite3 to run SQLite integration tests")
	}

	// Initialize each SQLite database
	databases := []struct {
		name       string
		schemaDir  string
		dbFileName string
	}{
		{"configdb", "dbscripts/configdb", "configdb.db"},
		{"runtime_transient", "dbscripts/runtime_transient", "runtime_transient.db"},
		{"entitydb", "dbscripts/entitydb", "entitydb.db"},
		{"runtime_persistent", "dbscripts/runtime_persistent", "runtime_persistent.db"},
	}

	for _, db := range databases {
		schemaPath := filepath.Join(extractedProductHome, db.schemaDir, "sqlite.sql")
		dbPath := filepath.Join(extractedProductHome, DatabaseFileBasePath, db.dbFileName)

		if err := initSQLiteDB(db.name, schemaPath, dbPath); err != nil {
			return err
		}
	}

	return nil
}

// CreateEntityRuntimeOnlyDB writes a SQLite database at dbPath, relative to the product home, holding
// only the shipped runtime-persistent schema's ENTITY_RUNTIME_DATA table. A server pointed at it reads
// entity runtime rows, while every other runtime-persistent query fails.
func CreateEntityRuntimeOnlyDB(dbPath string) error {
	home := GetExtractedProductHome()
	schema, err := os.ReadFile(filepath.Join(home, "dbscripts", "runtime_persistent", "sqlite.sql"))
	if err != nil {
		return fmt.Errorf("failed to read the runtime-persistent schema: %w", err)
	}
	start := strings.Index(string(schema), `CREATE TABLE "ENTITY_RUNTIME_DATA"`)
	if start < 0 {
		return fmt.Errorf("the runtime-persistent schema has no ENTITY_RUNTIME_DATA table")
	}
	end := strings.Index(string(schema[start:]), ");")
	if end <= 0 {
		return fmt.Errorf("unterminated ENTITY_RUNTIME_DATA definition")
	}

	schemaFile, err := os.CreateTemp("", "entity_runtime_only-*.sql")
	if err != nil {
		return fmt.Errorf("failed to create the ENTITY_RUNTIME_DATA schema file: %w", err)
	}
	defer os.Remove(schemaFile.Name())
	_, err = schemaFile.Write(schema[start : start+end+2])
	if closeErr := schemaFile.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("failed to write the ENTITY_RUNTIME_DATA schema file: %w", err)
	}

	return initSQLiteDB("entity_runtime_only", schemaFile.Name(), filepath.Join(home, dbPath))
}

// initSQLiteDB creates a SQLite database from a schema file using the sqlite3 CLI.
func initSQLiteDB(name, schemaPath, dbPath string) error {
	log.Printf("Initializing SQLite database: %s", name)

	// Resolve to absolute paths for sqlite3 compatibility on Windows
	absSchemaPath, err := filepath.Abs(schemaPath)
	if err != nil {
		return fmt.Errorf("failed to resolve schema path for %s: %v", name, err)
	}
	absDbPath, err := filepath.Abs(dbPath)
	if err != nil {
		return fmt.Errorf("failed to resolve db path for %s: %v", name, err)
	}

	// Remove existing database file for a clean start
	if err := os.Remove(absDbPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove existing %s database: %v", name, err)
	}

	// Read schema file and pipe it to sqlite3 via stdin (avoids .read path issues on Windows)
	schemaFile, err := os.Open(absSchemaPath)
	if err != nil {
		return fmt.Errorf("failed to open schema file for %s: %v", name, err)
	}
	defer schemaFile.Close()

	cmd := exec.Command("sqlite3", absDbPath)
	cmd.Stdin = schemaFile
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to initialize %s database: %v", name, err)
	}

	// Enable WAL mode
	cmd = exec.Command("sqlite3", absDbPath, "PRAGMA journal_mode=WAL;")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to enable WAL mode for %s: %v", name, err)
	}

	log.Printf("Successfully initialized %s database", name)
	return nil
}

// ServerLogPath is the file a server started by a test subprocess writes its standard output and
// standard error to. It is only ever appended to, so a reader records an offset before the action it
// checks.
func ServerLogPath() string {
	return filepath.Join(GetExtractedProductHome(), "thunderid-restart.log")
}

// pidFilePath returns the path to the well-known PID file that always reflects the
// PID of the currently running the server process, even after subprocess restarts.
// Returns an empty string when extractedProductHome is not yet set, so callers
// can skip PID-file operations safely.
func pidFilePath() string {
	if extractedProductHome == "" {
		return ""
	}
	return filepath.Join(extractedProductHome, "thunderid.pid")
}

// writePidFile writes the given PID to the the server PID file.
func writePidFile(pid int) {
	path := pidFilePath()
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(strconv.Itoa(pid)), 0644); err != nil {
		log.Printf("Warning: could not write PID file: %v", err)
	}
}

// readPidFile reads the PID from the server PID file. Returns 0 if the file does
// not exist, cannot be parsed, or extractedProductHome is not set.
func readPidFile() int {
	path := pidFilePath()
	if path == "" {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}
	return pid
}

// removePidFile deletes the server PID file.
func removePidFile() {
	path := pidFilePath()
	if path == "" {
		return
	}
	os.Remove(path)
}

func StartServer(port string, _ string) error {
	log.Println("Starting server...")
	return startServerInternal(port)
}

// startServerInternal launches the server binary with the standard args plus any extra args supplied.
// All callers share this implementation so logging and env-var setup stay consistent.
func startServerInternal(port string, extraArgs ...string) error {
	if err := ensureDirectAuthSecretInDeploymentConfig(); err != nil {
		return fmt.Errorf("failed to ensure Direct Auth secret in deployment.yaml: %w", err)
	}
	if err := ensureIdentityProviderMockEndpointsInDeploymentConfig(); err != nil {
		return fmt.Errorf("failed to ensure IdP mock endpoints in deployment.yaml: %w", err)
	}

	serverPath := filepath.Join(extractedProductHome, ServerBinary)
	args := append([]string{"-serverHome=" + extractedProductHome}, extraArgs...)
	cmd := exec.Command(serverPath, args...)

	// logFile is non-nil only when subprocessMode opens a log file. The parent
	// must close its copy after cmd.Start() so it does not leak the FD.
	var logFile *os.File
	if subprocessMode {
		// Running inside a test binary (go test subprocess). Server's stdout/stderr
		// must NOT inherit the test process's pipes — go test waits for all I/O to
		// drain before declaring the test done, and the long-lived server process
		// would keep those pipes open indefinitely, causing a 60s WaitDelay timeout.
		// Redirect to a log file in the extracted product home so output is not lost.
		logPath := ServerLogPath()
		var openErr error
		logFile, openErr = os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if openErr != nil {
			log.Printf("Warning: could not open server log file %s, discarding output: %v", logPath, openErr)
			cmd.Stdout = nil
			cmd.Stderr = nil
		} else {
			cmd.Stdout = logFile
			cmd.Stderr = logFile
		}
	} else {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	}

	// Preserve GOCOVERDIR environment variable for coverage collection
	envVars := []string{
		"PORT=" + port,
		"GATEWAY_TOKEN=" + DeclaredGatewayToken,
	}

	if goCoverDir := os.Getenv("GOCOVERDIR"); goCoverDir != "" {
		envVars = append(envVars, "GOCOVERDIR="+goCoverDir)
		log.Printf("Coverage collection enabled: GOCOVERDIR=%s\n", goCoverDir)
	}
	cmd.Env = append(os.Environ(), envVars...)

	err := cmd.Start()
	if err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return fmt.Errorf("failed to start server: %v", err)
	}
	// The child process has inherited the log file FD; close the parent's copy.
	if logFile != nil {
		logFile.Close()
	}
	serverCmd = cmd
	serverPid = cmd.Process.Pid
	writePidFile(serverPid)

	return nil
}

// StartServerExpectingExit stops the running server and starts one that is expected to refuse its
// configuration and exit. It returns nil once the process has exited, and an error if the server
// stays up for the timeout, in which case it is stopped. Any extraArgs are passed to the server.
// Call RestartServer to run normally again.
func StartServerExpectingExit(timeout time.Duration, extraArgs ...string) error {
	ensureInitialized()
	StopServer()
	if err := waitForPortClosed(serverPort, 30*time.Second); err != nil {
		return err
	}

	if err := startServerInternal(serverPort, extraArgs...); err != nil {
		return err
	}
	cmd := serverCmd
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		serverCmd = nil
		serverPid = 0
		removePidFile()
	}()

	select {
	case <-exited:
		return nil
	case <-time.After(timeout):
	}

	// The goroutine above is the process's only waiter, so the stop is awaited on its channel.
	if err := sendStopSignal(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-exited:
	case <-time.After(serverStopGracePeriod):
		_ = cmd.Process.Kill()
		<-exited
	}
	return fmt.Errorf("the server was still running %s after it started", timeout)
}

// waitForPortClosed polls until nothing accepts connections on the port, so a new server can bind it.
func waitForPortClosed(port string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", "localhost:"+port, 500*time.Millisecond)
		if err != nil {
			return nil
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			return fmt.Errorf("port %s still accepted connections %s after the server was stopped", port, timeout)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// RestartServerWithResourcesFile stops the running server and restarts it with the -resources flag
// pointing to the given single-file declarative resources YAML. Call RestartServer to return to
// normal mode afterwards.
func RestartServerWithResourcesFile(resourcesFilePath string) error {
	ensureInitialized()
	log.Printf("Restarting server with resources file: %s", resourcesFilePath)

	StopServer()
	if err := waitForPortClosed(serverPort, 10*time.Second); err != nil {
		return err
	}

	if err := startServerInternal(serverPort, "-resources="+resourcesFilePath); err != nil {
		return fmt.Errorf("failed to start server with resources file: %w", err)
	}

	if err := WaitForServerReady(30 * time.Second); err != nil {
		return fmt.Errorf("server did not become ready after restart: %w", err)
	}

	return nil
}

const (
	// serverStopGracePeriod is how long a stopped server has to shut down before it is killed. The
	// server's graceful shutdown takes up to five seconds, and a killed server writes no coverage data.
	serverStopGracePeriod = 10 * time.Second
	// serverKillWait is how long a killed server has to exit.
	serverKillWait = 5 * time.Second
)

// StopServer stops the server, waiting for every server process it stopped to exit and for the server
// port to stop accepting connections. It logs a warning when either does not happen in time.
func StopServer() {
	log.Println("Stopping server...")
	stopping := serverCmd != nil || serverPid != 0

	if serverCmd != nil {
		// Normal case: we started this process and hold its Cmd handle.
		if err := sendStopSignal(serverCmd.Process); err != nil {
			log.Printf("Failed to send stop signal: %v, forcing kill...", err)
			serverCmd.Process.Kill()
			serverCmd.Wait()
		} else {
			// Wait for the process to exit (with timeout)
			done := make(chan error, 1)
			go func() {
				done <- serverCmd.Wait()
			}()

			select {
			case <-done:
				// Process exited gracefully
				// Give a brief moment for coverage files to be fully flushed to disk
				time.Sleep(100 * time.Millisecond)
			case <-time.After(serverStopGracePeriod):
				// Timeout - force kill
				log.Println("Server did not stop gracefully, forcing kill...")
				serverCmd.Process.Kill()
				<-done // Wait for the goroutine's Wait() call to complete
			}
		}
		serverCmd = nil
	} else if serverPid != 0 {
		// Subprocess case: we know the PID but did not start the process via Cmd.
		stopProcess(serverPid)
	}

	stoppedPid := serverPid
	serverCmd = nil
	serverPid = 0

	// Kill any residual the server process that may have been started by a test
	// subprocess (e.g. after a config swap) whose PID is different from the one
	// we just killed. The PID file is always updated by StartServer regardless of
	// which process (parent or subprocess) called it.
	if residualPid := readPidFile(); residualPid != 0 {
		if residualPid != stoppedPid {
			stopProcess(residualPid)
			stopping = true
		}
		removePidFile()
	}

	// Callers start a new server or run the setup script next, and both need the port free.
	if stopping {
		if err := waitForPortClosed(serverPort, 10*time.Second); err != nil {
			log.Printf("Warning: %v", err)
		}
	}
}

// stopProcess stops a server process known only by its PID and returns once it has exited. A server
// closes its listener as soon as it starts shutting down, then keeps its connections and database
// files open until the shutdown completes, so a closed port does not mean the process is gone.
func stopProcess(pid int) {
	// os.FindProcess always succeeds on Unix; use the handle only for signalling.
	proc, err := os.FindProcess(pid)
	if err != nil {
		log.Printf("Could not find process with PID %d: %v", pid, err)
		return
	}

	err = sendStopSignal(proc)
	if err == nil && waitForProcessExit(proc, serverStopGracePeriod) {
		return
	}
	// A process that has already exited needs no kill.
	if !isProcessAlive(proc) {
		return
	}

	if err != nil {
		log.Printf("Failed to send stop signal to PID %d: %v", pid, err)
	}
	log.Printf("Server process %d did not stop gracefully, forcing kill...", pid)
	if err := proc.Kill(); err != nil {
		log.Printf("Failed to kill server process %d: %v", pid, err)
	}
	if !waitForProcessExit(proc, serverKillWait) {
		log.Printf("Warning: server process %d was still running %s after it was killed", pid, serverKillWait)
	}
}

// waitForProcessExit polls until the process has exited, and reports whether it did within the timeout.
func waitForProcessExit(proc *os.Process, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for isProcessAlive(proc) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// RestartServer stops the current server and starts a new one with the same configuration.
func RestartServer() error {
	return RestartServerWithTimeout(30 * time.Second)
}

// RestartServerWithTimeout stops the current server and starts a new one, waiting up to timeout
// for its health endpoint to become ready.
func RestartServerWithTimeout(timeout time.Duration) error {
	ensureInitialized()
	log.Println("Restarting server...")

	// Stop the current server if it exists
	StopServer()

	// Wait for the port to be released
	if err := waitForPortClosed(serverPort, 10*time.Second); err != nil {
		return fmt.Errorf("failed to restart server: %w", err)
	}

	// Start a new server instance
	err := StartServer(serverPort, zipFilePattern)
	if err != nil {
		return fmt.Errorf("failed to restart server: %v", err)
	}

	if err := WaitForServerReady(timeout); err != nil {
		return fmt.Errorf("server did not become ready after restart: %w", err)
	}

	return nil
}

// readinessRequestTimeout bounds each health check WaitForServerReady makes.
const readinessRequestTimeout = 5 * time.Second

// WaitForServerReady polls the server's health endpoint until it responds with a 2xx
// status or the timeout is exceeded. A polling interval of 500ms is used.
func WaitForServerReady(timeout time.Duration) error {
	healthURL := "https://localhost:" + serverPort + "/health/liveness"
	client := GetHTTPClient()
	// A server that accepts the connection but never answers must not hold the wait past its deadline.
	client.Timeout = readinessRequestTimeout
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		resp, err := client.Get(healthURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				log.Println("Server is ready")
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf("server did not become ready within %s", timeout)
}

// UpdateDeploymentConfig overwrites the extracted product's deployment.yaml with the
// file at srcPath. srcPath should be relative to the calling test package's directory.
// After calling this, restart the server with RestartServer for changes to take effect.
func UpdateDeploymentConfig(srcPath string) error {
	ensureInitialized()

	destPath := filepath.Join(extractedProductHome, "deployment.yaml")
	if err := os.MkdirAll(filepath.Dir(destPath), os.ModePerm); err != nil {
		return fmt.Errorf("failed to ensure conf directory exists: %w", err)
	}

	if err := copyFile(srcPath, destPath); err != nil {
		return fmt.Errorf("failed to update deployment.yaml from %s: %w", srcPath, err)
	}
	// The pristine deployment.yaml names the default port and databases, not the test group's.
	if group := TestGroup(); group != "" {
		if err := ConfigureTestGroup(group, serverPort); err != nil {
			return err
		}
	}

	log.Printf("Deployment config updated from %s", srcPath)
	return nil
}

// PatchDeploymentConfig reads the live deployment.yaml from the extracted product,
// merges the provided patch over the existing top-level keys, and writes it back.
// All keys not present in patch are preserved exactly as-is, making this safe to call
// in any environment (SQLite, PostgreSQL, etc.).
func PatchDeploymentConfig(patch map[string]interface{}) error {
	ensureInitialized()

	configPath := filepath.Join(extractedProductHome, "deployment.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("failed to read deployment.yaml: %w", err)
	}

	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse deployment.yaml: %w", err)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	for k, v := range patch {
		cfg[k] = v
	}

	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal updated deployment.yaml: %w", err)
	}

	if err := os.WriteFile(configPath, out, 0644); err != nil {
		return fmt.Errorf("failed to write updated deployment.yaml: %w", err)
	}

	return nil
}

// RestartWithOAuthConfig restarts the server with the oauth section of deployment.yaml changed by edit,
// and re-obtains the admin token. It returns a function that does the same with the original section;
// call it once the test is done, even when this function fails after writing the change. Later calls
// of the returned function do nothing.
func RestartWithOAuthConfig(edit func(oauth map[string]interface{})) (func() error, error) {
	return RestartWithConfigSection("oauth", edit)
}

// RestartWithConfigSection restarts the server with the key section of deployment.yaml changed by edit, and
// re-obtains the admin token. It returns a function that does the same with the original section; call it
// once the test is done, even when this function fails after writing the change. Later calls of the
// returned function do nothing.
func RestartWithConfigSection(key string, edit func(section map[string]interface{})) (func() error, error) {
	original, err := ReadDeploymentConfigKey(key)
	if err != nil {
		return func() error { return nil }, fmt.Errorf("failed to read the %s config: %w", key, err)
	}

	restored := false
	restore := func() error {
		if restored {
			return nil
		}
		restored = true
		return restartWithConfigSection(key, copyConfigSection(original))
	}

	edited := copyConfigSection(original)
	edit(edited)
	return restore, restartWithConfigSection(key, edited)
}

// restartWithConfigSection writes the key section of deployment.yaml, restarts the server, and re-obtains
// the admin token.
func restartWithConfigSection(key string, section map[string]interface{}) error {
	if err := PatchDeploymentConfig(map[string]interface{}{key: section}); err != nil {
		return fmt.Errorf("failed to write the %s config: %w", key, err)
	}
	if err := RestartServer(); err != nil {
		return err
	}
	return ObtainAdminAccessToken()
}

// copyConfigSection returns a deep copy of a deployment.yaml section, or an empty one when it is absent.
func copyConfigSection(section interface{}) map[string]interface{} {
	source, _ := section.(map[string]interface{})
	copied := make(map[string]interface{}, len(source)+1)
	for key, value := range source {
		copied[key] = copyConfigValue(value)
	}
	return copied
}

// copyConfigValue deep-copies the maps and lists a deployment.yaml section holds.
func copyConfigValue(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return copyConfigSection(typed)
	case []interface{}:
		copied := make([]interface{}, len(typed))
		for i, item := range typed {
			copied[i] = copyConfigValue(item)
		}
		return copied
	default:
		return value
	}
}

// PatchServerConfig sets one key of the server section in the live deployment.yaml, keeping the rest
// of the section. A nil value removes the key. Restart the server for the change to take effect.
func PatchServerConfig(key string, value interface{}) error {
	current, err := ReadDeploymentConfigKey("server")
	if err != nil {
		return err
	}
	server := copyConfigSection(current)
	if value == nil {
		delete(server, key)
	} else {
		server[key] = value
	}
	return PatchDeploymentConfig(map[string]interface{}{"server": server})
}

// ReadServerLog returns the output of the servers started from this test package. Servers started
// before the package ran write elsewhere, so call it after RestartServer or StartServerExpectingExit.
func ReadServerLog() (string, error) {
	ensureInitialized()

	data, err := os.ReadFile(ServerLogPath())
	if err != nil {
		return "", fmt.Errorf("failed to read the server log: %w", err)
	}
	return string(data), nil
}

// ensureDirectAuthSecretInDeploymentConfig guarantees server.security.direct_auth_secret is set to the
// fixture value in the extracted product's deployment.yaml. The server is secure by default (an empty
// secret blocks the Direct API endpoints), and suites that rewrite deployment.yaml via UpdateDeploymentConfig
// can drop server.security. Reapplying the secret before every server start keeps the gate satisfied
// regardless of prior config churn, matching the header the test clients inject.
func ensureDirectAuthSecretInDeploymentConfig() error {
	configPath := filepath.Join(extractedProductHome, "deployment.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("failed to read deployment.yaml: %w", err)
	}

	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse deployment.yaml: %w", err)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	server, ok := cfg["server"].(map[string]interface{})
	if !ok {
		server = make(map[string]interface{})
	}
	security, ok := server["security"].(map[string]interface{})
	if !ok {
		security = make(map[string]interface{})
	}
	if security["direct_auth_secret"] == DirectAuthHeaderValue {
		return nil
	}
	security["direct_auth_secret"] = DirectAuthHeaderValue
	server["security"] = security
	cfg["server"] = server

	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal updated deployment.yaml: %w", err)
	}
	if err := os.WriteFile(configPath, out, 0644); err != nil {
		return fmt.Errorf("failed to write updated deployment.yaml: %w", err)
	}

	return nil
}

// ensureIdentityProviderMockEndpointsInDeploymentConfig guarantees identity_provider.google_base_url
// and identity_provider.github_base_url are set to the mock server URLs in the extracted product's
// deployment.yaml, so /connections/google and /connections/github point at the local mock OAuth
// servers instead of the real accounts.google.com/github.com endpoints. Reapplying before every
// server start keeps the override in place regardless of prior config churn (e.g. suites that
// rewrite deployment.yaml via UpdateDeploymentConfig), the same way ensureDirectAuthSecretInDeploymentConfig
// reapplies the Direct Auth secret. These URLs are test-only and never appear in committed server config.
func ensureIdentityProviderMockEndpointsInDeploymentConfig() error {
	configPath := filepath.Join(extractedProductHome, "deployment.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("failed to read deployment.yaml: %w", err)
	}

	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse deployment.yaml: %w", err)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	identityProvider, ok := cfg["identity_provider"].(map[string]interface{})
	if !ok {
		identityProvider = make(map[string]interface{})
	}
	if identityProvider["google_base_url"] == GoogleMockBaseURL &&
		identityProvider["github_base_url"] == GitHubMockBaseURL {
		return nil
	}
	identityProvider["google_base_url"] = GoogleMockBaseURL
	identityProvider["github_base_url"] = GitHubMockBaseURL
	cfg["identity_provider"] = identityProvider

	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal updated deployment.yaml: %w", err)
	}
	if err := os.WriteFile(configPath, out, 0644); err != nil {
		return fmt.Errorf("failed to write updated deployment.yaml: %w", err)
	}

	return nil
}

// ReadDeploymentConfigKey returns a top-level key from the deployment.yaml, or nil if missing.
func ReadDeploymentConfigKey(key string) (interface{}, error) {
	ensureInitialized()

	configPath := filepath.Join(extractedProductHome, "deployment.yaml")

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read deployment.yaml: %w", err)
	}

	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse deployment.yaml: %w", err)
	}

	return cfg[key], nil
}

// RunSetupScript runs the setup script from the extracted product directory.
// This script starts the server without security, runs bootstrap scripts, and stops the server.
func RunSetupScript() error {
	ensureInitialized()

	// Get absolute path to extracted product home
	absProductHome, err := filepath.Abs(extractedProductHome)
	if err != nil {
		return fmt.Errorf("failed to get absolute path: %w", err)
	}

	if err := waitForSetupPortFree(10 * time.Second); err != nil {
		return err
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		log.Println("Running setup.ps1 from extracted product...")
		setupScript := filepath.Join(absProductHome, "setup.ps1")
		cmd = exec.Command("pwsh", "-File", setupScript)
	} else {
		log.Println("Running setup.sh from extracted product...")
		setupScript := filepath.Join(absProductHome, "setup.sh")
		cmd = exec.Command("bash", setupScript)
	}

	cmd.Dir = absProductHome // Run from product directory
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	// Pin the Direct Auth Secret and admin credentials so every setup run (main and re-runs) seeds
	// the same values the test clients use, instead of generating fresh ones each time.
	cmd.Env = append(os.Environ(),
		"DIRECT_AUTH_SECRET="+DirectAuthHeaderValue,
		"ADMIN_USERNAME="+AdminUsername,
		"ADMIN_PASSWORD="+AdminPassword,
		"GATEWAY_TOKEN="+DeclaredGatewayToken,
	)

	log.Println("Setup script will start server, run bootstrap, and stop server automatically")

	return cmd.Run()
}

// waitForSetupPortFree waits until the server port in the product's deployment.yaml is free for the
// setup script. setup.sh refuses to run while any process holds a TCP socket on the port, listening or
// not, and checks nothing without lsof. setup.ps1 does not check it, so there, and without lsof, only
// a listener would stop the setup script's server from starting.
func waitForSetupPortFree(timeout time.Duration) error {
	server, err := ReadDeploymentConfigKey("server")
	if err != nil {
		return err
	}
	section, _ := server.(map[string]interface{})
	port := fmt.Sprint(section["port"])

	if _, err := exec.LookPath("lsof"); err != nil || runtime.GOOS == "windows" {
		return waitForPortClosed(port, timeout)
	}

	deadline := time.Now().Add(timeout)
	for {
		// lsof exits non-zero when nothing matches, so the listing alone tells whether the port is held.
		holders, _ := exec.Command("lsof", "-nP", "-i", "tcp:"+port).Output()
		if len(strings.TrimSpace(string(holders))) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("port %s was still in use %s later, so setup.sh would refuse to run:\n%s",
				port, timeout, holders)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func GetZipFilePattern() string {
	goos, goarch := detectOSAndArchitecture()
	// Use a more general pattern, the filtering will happen in findMatchingZipFile
	return fmt.Sprintf("thunderid-gateway-*-%s-%s.zip", goos, goarch)
}

// GetDBType returns the configured database type ("sqlite" or "postgres").
func GetDBType() string {
	ensureInitialized()
	return dbType
}

// QueryConfigDB executes a SQL query against the configdb SQLite database and returns
// the trimmed output produced by the sqlite3 CLI. Returns an error if the database
// type is not SQLite or if the sqlite3 CLI is unavailable.
func QueryConfigDB(sqlQuery string) (string, error) {
	ensureInitialized()
	if dbType != "sqlite" {
		return "", fmt.Errorf("QueryConfigDB is only supported for sqlite, current db type: %s", dbType)
	}
	return querySQLiteDB("configdb.db", sqlQuery)
}

// QueryRuntimeDB runs one SQL statement against the runtime persistent database and returns the
// trimmed CLI output. It writes as well as reads, for tests that must see or shape what the server
// stores outside its APIs, so statements must be valid in both dialects. Under postgres it runs psql
// with the connection the deployment's database.runtime_persistent section names; every other
// database type keeps that database in SQLite, which sqlite3 reads.
func QueryRuntimeDB(sqlQuery string) (string, error) {
	ensureInitialized()
	if dbType == "postgres" {
		return queryPostgresDB("runtime_persistent", sqlQuery)
	}
	return querySQLiteDB("runtime_persistent.db", sqlQuery)
}

// QueryEntityDB runs one SQL statement against the entity database and returns the trimmed CLI
// output, for tests that must see what the server stores outside its APIs, as QueryRuntimeDB does.
func QueryEntityDB(sqlQuery string) (string, error) {
	ensureInitialized()
	if dbType == "postgres" {
		return queryPostgresDB("entity", sqlQuery)
	}
	return querySQLiteDB("entitydb.db", sqlQuery)
}

// DeleteRuntimeRow removes an entity's runtime row, so the entity reads as one governance has never
// acted on.
func DeleteRuntimeRow(entityID string) error {
	_, err := QueryRuntimeDB(fmt.Sprintf(`DELETE FROM "ENTITY_RUNTIME_DATA" WHERE ENTITY_ID = '%s';`, entityID))
	return err
}

// querySQLiteDB runs one SQL statement with the sqlite3 CLI against a database file in the product's
// database directory and returns the trimmed output. The server holds the file open in WAL mode, so
// the CLI waits out its locks rather than failing on them.
func querySQLiteDB(fileName, sqlQuery string) (string, error) {
	absDBPath, err := filepath.Abs(filepath.Join(extractedProductHome, DatabaseFileBasePath, fileName))
	if err != nil {
		return "", fmt.Errorf("failed to resolve the %s path: %v", fileName, err)
	}
	out, err := exec.Command("sqlite3", "-cmd", ".timeout 10000", absDBPath, sqlQuery).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("sqlite3 query failed: %v: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("sqlite3 query failed: %v", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// queryPostgresDB runs one SQL statement with psql against the database the deployment's
// database.<name>.postgres section names, and returns the trimmed output.
func queryPostgresDB(name, sqlQuery string) (string, error) {
	section, err := ReadDeploymentConfigKey("database")
	if err != nil {
		return "", err
	}
	database, _ := section.(map[string]interface{})
	named, _ := database[name].(map[string]interface{})
	conn, _ := named["postgres"].(map[string]interface{})
	if conn == nil {
		return "", fmt.Errorf("deployment.yaml has no database.%s.postgres section", name)
	}
	return runPsql(conn, fmt.Sprint(conn["name"]), "-c", sqlQuery)
}

// runPsql runs psql against the named database on the server a deployment.yaml postgres section
// names, and returns the trimmed output.
func runPsql(conn map[string]interface{}, database string, args ...string) (string, error) {
	value := func(key string) string { return fmt.Sprint(conn[key]) }

	cmd := exec.Command("psql", append([]string{"-X", "-q", "-At", "-v", "ON_ERROR_STOP=1",
		"-h", value("hostname"), "-p", value("port"), "-U", value("username"), "-d", database}, args...)...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+value("password"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("psql query failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// detectOSAndArchitecture detects the OS and architecture using Go environment variables
// or falls back to system detection if environment variables are not available
func detectOSAndArchitecture() (string, string) {
	// Try to get from environment variables first
	goos := os.Getenv("GOOS")
	goarch := os.Getenv("GOARCH")

	// If GOOS is not set, try to detect from system
	if goos == "" {
		// Try using go env command first
		cmd := exec.Command("go", "env", "GOOS")
		output, err := cmd.Output()
		if err == nil {
			goos = strings.TrimSpace(string(output))
		}

		// Fallback to uname if go env didn't work
		if goos == "" {
			cmd := exec.Command("uname", "-s")
			output, err := cmd.Output()
			if err == nil {
				osName := strings.TrimSpace(string(output))
				switch {
				case osName == "Darwin":
					goos = "darwin"
				case osName == "Linux":
					goos = "linux"
				case strings.HasPrefix(osName, "MINGW") ||
					strings.HasPrefix(osName, "MSYS") ||
					strings.HasPrefix(osName, "CYGWIN"):
					goos = "windows"
				}
			}
		}
	}

	// If GOARCH is not set, try to detect from system
	if goarch == "" {
		// Try using go env command first
		cmd := exec.Command("go", "env", "GOARCH")
		output, err := cmd.Output()
		if err == nil {
			goarch = strings.TrimSpace(string(output))
		}

		// Fall back to uname if go env didn't work
		if goarch == "" {
			cmd := exec.Command("uname", "-m")
			output, err := cmd.Output()
			if err == nil {
				arch := strings.TrimSpace(string(output))
				switch arch {
				case "x86_64", "amd64":
					goarch = "amd64"
				case "arm64", "aarch64":
					goarch = "arm64"
				}
			}
		}
	}

	// Normalize OS name according to distribution packaging
	if goos == "darwin" {
		goos = "macos"
	} else if goos == "windows" {
		goos = "win"
	}

	// Normalize architecture
	if goarch == "amd64" {
		goarch = "x64"
	}

	return goos, goarch
}

// WithoutTopLevelKey drops one top-level key and its block from a YAML document, leaving the rest of
// the text as it was so an export's template placeholders survive. A blank line inside the block
// does not end it.
func WithoutTopLevelKey(content, key string) string {
	var out []string
	skipping := false
	for _, line := range strings.Split(content, "\n") {
		if skipping {
			if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "- ") || line == "-" {
				continue
			}
			skipping = false
		}
		if strings.HasPrefix(line, key+":") {
			skipping = true
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
