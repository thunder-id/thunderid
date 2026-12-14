// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// The Control Plane run also boots a Data Plane next to the Control Plane, so a suite can take what
// the Control Plane exports to the deployment it configures. The Data Plane is the all-in-one server,
// prepared as the all-in-one run prepares it, in a product home of its own.
const (
	// DataPlanePort is where the Data Plane answers. The Control Plane has serverPort.
	DataPlanePort = 8096
	// DataPlaneURL is the base URL of the Data Plane.
	DataPlaneURL = "https://localhost:8096"
	// DataPlaneExtractedDir holds the Data Plane's product home, beside the Control Plane's.
	DataPlaneExtractedDir = "../../target/out/.test-dataplane"

	// TargetDataPlanePort and TargetDataPlaneURL are where the second Data Plane answers. The first is
	// the Control Plane's default gateway, where configuration is authored and versions are captured
	// from, and is never deployed to, so the second is the gateway a version is deployed to.
	TargetDataPlanePort = 8097
	TargetDataPlaneURL  = "https://localhost:8097"

	// ManagementAPIKey is the key whose digest both planes' deployment.yaml configure. It is what a
	// deployment pipeline presents to a Data Plane to store values and import a configuration.
	ManagementAPIKey = "integration-management-api-key"
	// ManagementAPIKeyHeader is the header the management API key is presented in.
	ManagementAPIKeyHeader = "API-Key"
)

var (
	dataPlaneHome string
	dataPlaneCmd  *exec.Cmd

	targetDataPlaneHome string
	targetDataPlaneCmd  *exec.Cmd
)

// PrepareDataPlane unzips and bootstraps the all-in-one server as the Data Plane, then moves it out
// of ExtractedDir so the Control Plane can be unzipped there as usual. Call it before UnzipProduct.
func PrepareDataPlane() error {
	ensureInitialized()

	controlPlaneYaml := deploymentYamlSource
	deploymentYamlSource = TestDeploymentYamlPath
	defer func() {
		deploymentYamlSource = controlPlaneYaml
		extractedProductHome = ""
	}()

	if err := UnzipProduct(); err != nil {
		return fmt.Errorf("failed to unzip the data plane: %w", err)
	}
	if err := ReplaceResources(zipFilePattern); err != nil {
		return fmt.Errorf("failed to replace the data plane resources: %w", err)
	}
	if err := setServerPort(filepath.Join(extractedProductHome, "deployment.yaml"), DataPlanePort); err != nil {
		return err
	}
	if err := RunInitScript(zipFilePattern); err != nil {
		return fmt.Errorf("failed to initialize the data plane databases: %w", err)
	}
	if err := RunSetupScript(); err != nil {
		return fmt.Errorf("failed to bootstrap the data plane: %w", err)
	}

	if err := os.RemoveAll(DataPlaneExtractedDir); err != nil {
		return fmt.Errorf("failed to clear the data plane directory: %w", err)
	}
	if err := os.MkdirAll(DataPlaneExtractedDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create the data plane directory: %w", err)
	}
	home := filepath.Join(DataPlaneExtractedDir, filepath.Base(extractedProductHome))
	if err := os.Rename(extractedProductHome, home); err != nil {
		return fmt.Errorf("failed to move the data plane: %w", err)
	}
	dataPlaneHome = home

	// The suite's tokens are the trusted issuer's, so each Data Plane also accepts them: a test authors on
	// the default gateway and reads the one a version is deployed to as the Control Plane's operator does.
	if err := trustSuiteIssuer(filepath.Join(home, "deployment.yaml")); err != nil {
		return err
	}

	// The second Data Plane is a copy of the first, made before either has run, on a port of its own.
	targetHome := filepath.Join(DataPlaneExtractedDir, filepath.Base(extractedProductHome)+"-target")
	if out, err := exec.Command("cp", "-R", home, targetHome).CombinedOutput(); err != nil {
		return fmt.Errorf("failed to copy the data plane: %w: %s", err, out)
	}
	if err := setServerPort(filepath.Join(targetHome, "deployment.yaml"), TargetDataPlanePort); err != nil {
		return err
	}
	targetDataPlaneHome = targetHome
	return nil
}

// trustSuiteIssuer makes the Data Plane whose deployment.yaml is at path accept the management tokens the
// suite's trusted issuer signs, as the Control Plane does.
func trustSuiteIssuer(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse %s: %w", path, err)
	}
	server, ok := cfg["server"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("%s has no server section", path)
	}
	security, _ := server["security"].(map[string]interface{})
	if security == nil {
		security = map[string]interface{}{}
		server["security"] = security
	}
	security["trusted_issuer"] = map[string]interface{}{
		"issuer":   fmt.Sprintf("http://localhost:%d", TrustedIssuerPort),
		"jwks_url": fmt.Sprintf("http://localhost:%d/jwks", TrustedIssuerPort),
		"audience": TrustedIssuerAudience,
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", path, err)
	}
	return os.WriteFile(path, out, 0o644)
}

// setServerPort rewrites server.port in the deployment.yaml at path, keeping everything else.
func setServerPort(path string, port int) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse %s: %w", path, err)
	}
	server, ok := cfg["server"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("%s has no server section", path)
	}
	server["port"] = port
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", path, err)
	}
	return os.WriteFile(path, out, 0o644)
}

// StartDataPlane starts the Data Planes PrepareDataPlane made and waits until each answers. Their output
// goes to thunderid.log in each product home, so it does not interleave with the Control Plane's.
func StartDataPlane() error {
	if dataPlaneHome == "" {
		return fmt.Errorf("the data plane is not prepared, call PrepareDataPlane first")
	}
	cmd, err := startDataPlaneAt(dataPlaneHome, DataPlaneURL)
	if err != nil {
		return err
	}
	dataPlaneCmd = cmd
	cmd, err = startDataPlaneAt(targetDataPlaneHome, TargetDataPlaneURL)
	if err != nil {
		StopDataPlane()
		return err
	}
	targetDataPlaneCmd = cmd
	return nil
}

// startDataPlaneAt starts the Data Plane in a product home and waits until it answers at baseURL.
func startDataPlaneAt(home, baseURL string) (*exec.Cmd, error) {
	logFile, err := os.Create(filepath.Join(home, "thunderid.log"))
	if err != nil {
		return nil, fmt.Errorf("failed to create the data plane log: %w", err)
	}
	defer func() { _ = logFile.Close() }()

	cmd := exec.Command(filepath.Join(home, ServerBinary), "-serverHome="+home)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(), "GATEWAY_TOKEN="+DeclaredGatewayToken)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start the data plane: %w", err)
	}

	client := GetNoRedirectHTTPClient()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/health/liveness")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return cmd, nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	stopDataPlaneProcess(cmd)
	return nil, fmt.Errorf("the data plane did not become ready, see %s", logFile.Name())
}

// StopDataPlane stops the Data Planes, giving each time to write its coverage data.
func StopDataPlane() {
	if dataPlaneCmd != nil {
		log.Println("Stopping data plane...")
		stopDataPlaneProcess(dataPlaneCmd)
		dataPlaneCmd = nil
	}
	if targetDataPlaneCmd != nil {
		log.Println("Stopping the second data plane...")
		stopDataPlaneProcess(targetDataPlaneCmd)
		targetDataPlaneCmd = nil
	}
}

func stopDataPlaneProcess(cmd *exec.Cmd) {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if err := sendStopSignal(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-done:
		time.Sleep(100 * time.Millisecond)
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
