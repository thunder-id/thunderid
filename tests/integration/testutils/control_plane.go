// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/mockservices"
)

// The Control Plane suite runs the Control Plane binary inside the distribution build_backend
// packages: the binary reads the same layout (config/, dbscripts/, bootstrap/) and the bundled
// setup.sh bootstraps it as it does the all-in-one server. Only the binary and deployment.yaml
// differ.
const (
	// ControlPlaneBinaryPath is where build_cp_backend leaves the Control Plane binary.
	ControlPlaneBinaryPath = "../../target/out/.build/thunderid-cp"
	// ControlPlaneDeploymentYamlPath is the configuration the Control Plane suite runs with.
	ControlPlaneDeploymentYamlPath = "./resources/controlplane/deployment.yaml"

	// TrustedIssuerPort is where the suite's stand-in for an external identity provider answers.
	// A Control Plane issues no tokens, so the management tokens the suite uses come from it. It
	// must match server.security.trusted_issuer in ControlPlaneDeploymentYamlPath.
	TrustedIssuerPort = 8091
	// TrustedIssuerAudience is the audience the Control Plane accepts a trusted issuer's token for.
	TrustedIssuerAudience = "thunderid-control-plane"
	// TrustedIssuerAdminSubject is the user the suite's management tokens name, and
	// TrustedIssuerAdminName the username the issuer's user endpoint reports for them.
	TrustedIssuerAdminSubject = "control-plane-admin"
	TrustedIssuerAdminName    = "cp-admin"
	// TrustedIssuerStrangerSubject is a user the issuer signs tokens for but whose record its user
	// endpoint does not hold, so the Control Plane can only show them by id.
	TrustedIssuerStrangerSubject = "control-plane-stranger"
	// TrustedIssuerLookupClientID and TrustedIssuerLookupClientSecret are the client the Control Plane
	// presents when it looks a user's name up at the issuer. They must match
	// server.security.trusted_issuer.user_lookup in ControlPlaneDeploymentYamlPath.
	TrustedIssuerLookupClientID     = "control-plane-lookup"
	TrustedIssuerLookupClientSecret = "control-plane-lookup-secret"

	// UnscopedTokenEnv carries a token the trusted issuer signed without the system scope, for the
	// test that such a token is refused.
	UnscopedTokenEnv = "TEST_CP_UNSCOPED_TOKEN"
	// StrangerTokenEnv carries a token the trusted issuer signed for TrustedIssuerStrangerSubject.
	StrangerTokenEnv = "TEST_CP_STRANGER_TOKEN"

	// MCPScopedTokenEnv, MCPUnscopedTokenEnv and MCPExpiredTokenEnv carry tokens the trusted issuer
	// signed for MCPResource: one with the system scope, one without it, and one with the scope that
	// expired an hour before the run.
	MCPScopedTokenEnv   = "TEST_CP_MCP_SCOPED_TOKEN"
	MCPUnscopedTokenEnv = "TEST_CP_MCP_UNSCOPED_TOKEN"
	MCPExpiredTokenEnv  = "TEST_CP_MCP_EXPIRED_TOKEN"
	// MCPResourceServerChangeTokenEnv carries a token the trusted issuer signed for MCPResource with the
	// permissions to update and delete resource servers, and not to view them.
	MCPResourceServerChangeTokenEnv = "TEST_CP_MCP_RS_CHANGE_TOKEN"
	// OtherResourceTokenEnv carries a token the trusted issuer signed with the system scope for
	// OtherResource.
	OtherResourceTokenEnv = "TEST_CP_OTHER_RESOURCE_TOKEN"
	// OtherResource is a resource the trusted issuer issues tokens for that is not this Control Plane.
	OtherResource = "https://other-resource.example.com"
)

// ControlPlaneChildScopes are the child permissions of system the trusted issuer signs a management token for,
// each in the environment variable ControlPlaneScopedTokenEnv names.
var ControlPlaneChildScopes = controlPlaneChildScopes()

// controlPlaneChildScopes lists, for each resource that can be shared, its own permission and the ones that view,
// update and share it.
func controlPlaneChildScopes() []string {
	var scopes []string
	for _, resource := range []string{"user", "app", "role", "rs", "connection", "flow"} {
		for _, action := range []string{"", ":view", ":update", ":sharing:view", ":sharing:manage"} {
			scopes = append(scopes, "system:"+resource+action)
		}
	}
	return scopes
}

// ControlPlaneScopedTokenEnv returns the environment variable that carries the trusted issuer's management token
// with exactly scope.
func ControlPlaneScopedTokenEnv(scope string) string {
	return "TEST_CP_TOKEN_" + strings.ToUpper(strings.ReplaceAll(scope, ":", "_"))
}

// MCPResource is the resource identifier the Control Plane's MCP server advertises, and the audience
// a token for /mcp must name: the MCP server accepts only tokens issued for it, not for the audience
// the management API accepts.
func MCPResource() string {
	return TestServerURL + "/mcp"
}

// IntegrationPlaneEnv names the plane a run tests. make test_integration_cp sets it to "control" on
// the runner, and the test packages inherit it.
const IntegrationPlaneEnv = "INTEGRATION_PLANE"

// IsControlPlaneRun reports whether this process belongs to a run against the Control Plane.
func IsControlPlaneRun() bool {
	return os.Getenv(IntegrationPlaneEnv) == "control"
}

// UseControlPlane makes ReplaceResources install the Control Plane's deployment.yaml.
func UseControlPlane() {
	deploymentYamlSource = ControlPlaneDeploymentYamlPath
}

// InstallControlPlaneBinary puts the Control Plane binary where the server binary was, so setup.sh,
// StartServer and StopServer drive it unchanged.
func InstallControlPlaneBinary() error {
	ensureInitialized()
	source := ControlPlaneBinaryPath
	if runtime.GOOS == "windows" {
		source += ".exe"
	}
	if _, err := os.Stat(source); err != nil {
		return fmt.Errorf("control plane binary not found at %s, run build_cp_backend first: %w", source, err)
	}
	dest := filepath.Join(extractedProductHome, ServerBinary)
	if err := copyFile(source, dest); err != nil {
		return fmt.Errorf("failed to install the control plane binary: %w", err)
	}
	return os.Chmod(dest, 0o755)
}

// TrustedIssuer is the identity provider the Control Plane trusts for management tokens. The Control
// Plane is configured with its URL, so it answers on its own port rather than on the shared OIDC
// mock service.
type TrustedIssuer struct {
	*mockservices.OIDCServer
	server *http.Server
}

// tokenSigner is an identity provider that signs tokens as its issuer.
type tokenSigner interface {
	GetURL() string
	SignJWT(header, claims map[string]interface{}) (string, error)
}

// StartTrustedIssuer starts the identity provider the Control Plane trusts for management tokens.
func StartTrustedIssuer() (*TrustedIssuer, error) {
	issuer, err := mockservices.NewOIDCServer(fmt.Sprintf("http://localhost:%d", TrustedIssuerPort),
		TrustedIssuerLookupClientID, TrustedIssuerLookupClientSecret)
	if err != nil {
		return nil, err
	}
	// The administrator the management tokens name, so the Control Plane can put a name to them.
	issuer.AddUser(&OIDCUserInfo{Sub: TrustedIssuerAdminSubject, Name: TrustedIssuerAdminName})

	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", TrustedIssuerPort))
	if err != nil {
		return nil, fmt.Errorf("failed to start the trusted issuer: %w", err)
	}
	server := &http.Server{Handler: issuer}
	go func() { _ = server.Serve(listener) }()
	return &TrustedIssuer{OIDCServer: issuer, server: server}, nil
}

// Stop stops the trusted issuer.
func (t *TrustedIssuer) Stop() error {
	return t.server.Close()
}

// IssueManagementToken signs an access token for the Control Plane, as an external identity
// provider would issue one to an administrator.
func IssueManagementToken(issuer tokenSigner, scope string, validFor time.Duration) (string, error) {
	return IssueManagementTokenFor(issuer, TrustedIssuerAdminSubject, scope, validFor)
}

// IssueManagementTokenFor signs an access token for the Control Plane naming the given user.
func IssueManagementTokenFor(issuer tokenSigner, subject, scope string,
	validFor time.Duration) (string, error) {
	now := time.Now()
	return IssueToken(issuer, TrustedIssuerAudience, subject, scope, now, now.Add(validFor))
}

// IssueToken signs an access token for the given audience, one or a list, naming the given user and
// valid from issuedAt until expiresAt. An empty scope leaves the scope claim out.
func IssueToken(issuer tokenSigner, audience any, subject, scope string,
	issuedAt, expiresAt time.Time) (string, error) {
	claims := map[string]interface{}{
		"iss": issuer.GetURL(),
		"aud": audience,
		"sub": subject,
		"iat": issuedAt.Unix(),
		"nbf": issuedAt.Unix(),
		"exp": expiresAt.Unix(),
	}
	if scope != "" {
		claims["scope"] = scope
	}
	return issuer.SignJWT(map[string]interface{}{"typ": "at+jwt"}, claims)
}

// UseAdminAccessToken makes token the one every test client sends, in place of the one
// ObtainAdminAccessToken would obtain from this server, and exports it to the test packages. It is
// never refreshed, so it must outlive the run.
func UseAdminAccessToken(token string, validFor time.Duration) error {
	adminTokenState = &TokenResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   validFor.Seconds(),
		ExpiresAt:   time.Now().Add(validFor),
	}
	return exportTokenStateToEnv()
}
