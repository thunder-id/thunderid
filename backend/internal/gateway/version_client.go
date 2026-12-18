// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/export"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// gatewayImportRequest is the body of a gateway's POST /import.
type gatewayImportRequest struct {
	Content   string                 `json:"content"`
	Variables map[string]interface{} `json:"variables,omitempty"`
	DryRun    bool                   `json:"dryRun,omitempty"`
	Options   gatewayImportOptions   `json:"options"`
	Deletions []gatewayDeletion      `json:"deletions,omitempty"`
	// SharingRemovals names the sharing policies the content no longer carries for the resources it sends again. A
	// gateway removes only what it is told to, never a policy for being left out of a document.
	SharingRemovals []gatewaySharingRemoval `json:"sharingRemovals,omitempty"`
}

type gatewayImportOptions struct {
	Upsert          bool   `json:"upsert"`
	ContinueOnError bool   `json:"continueOnError"`
	Target          string `json:"target"`
	// ForceSharingEdits has the gateway apply a change to a sharing policy that its own API refuses, such as a
	// different reach, by rewriting the policy, since the version is the source of truth for it.
	ForceSharingEdits bool `json:"forceSharingEdits"`
}

// gatewayDeletion asks the gateway to remove one resource by id, or, for a member removal, to take
// the members it names off the role or group with that id.
type gatewayDeletion struct {
	ResourceType string          `json:"resourceType"`
	ID           string          `json:"id"`
	Members      []gatewayMember `json:"members,omitempty"`
}

// gatewayMember is an assignee of a role or a member of a group, as a role or group document names it.
type gatewayMember struct {
	ID   string `json:"id" yaml:"id"`
	Type string `json:"type" yaml:"type"`
	OUID string `json:"ouId,omitempty" yaml:"ouId,omitempty"`
}

// gatewaySharingRemoval asks the gateway to remove one sharing policy of a resource it is also sent.
type gatewaySharingRemoval struct {
	ResourceType   string `json:"resourceType"`
	ID             string `json:"id"`
	InitiatingOUID string `json:"initiatingOuId,omitempty"`
}

// errGatewayRefused is a gateway answering an import with something other than success.
var errGatewayRefused = errors.New("the gateway refused the import")

// errExportTooLarge is a gateway answering an export with more than maxExportAnswer.
var errExportTooLarge = errors.New("the gateway's export is larger than a version may hold")

// gatewayClientInterface calls a gateway's own APIs.
type gatewayClientInterface interface {
	// Import posts to the gateway's managed import presenting its key, and returns the answer as it came.
	// A gateway without a managed import is sent the plain import instead, which the second result
	// reports: what it writes is not read only on that gateway.
	Import(ctx context.Context, gw *Gateway, key string, req gatewayImportRequest) (
		answer json.RawMessage, plain bool, err error)
	// HeldValues reports which of the named variables and secrets the gateway's store holds a value
	// for, and when each was last set.
	HeldValues(ctx context.Context, gw *Gateway, key string, variables, secrets []string) (*HeldValues, error)
}

// HeldValues are the values a gateway's store holds, by name, each with when it was last set, zero
// when the store did not say.
type HeldValues struct {
	Variables map[string]time.Time
	Secrets   map[string]time.Time
}

// missing returns the names among those asked for that the store does not hold.
func (h *HeldValues) missing(variables, secrets []string) *MissingValues {
	return &MissingValues{Variables: unheld(variables, h.Variables), Secrets: unheld(secrets, h.Secrets)}
}

// heldTimes is when each held value was last set, by collection and name, as recorded at an apply, with
// the references the apply left unsent while their value had been set again.
type heldTimes struct {
	Variables map[string]time.Time `json:"variables,omitempty"`
	Secrets   map[string]time.Time `json:"secrets,omitempty"`
	Owed      []ValueReference     `json:"owed,omitempty"`
}

// snapshot records when each of the named values the store holds was last set, as the store said, and
// the references still owed the value they refer to.
func (h *HeldValues) snapshot(variables, secrets []string, owed []ValueReference) string {
	pick := func(names []string, held map[string]time.Time) map[string]time.Time {
		out := map[string]time.Time{}
		for _, name := range names {
			if set, ok := held[name]; ok && !set.IsZero() {
				out[name] = set.UTC()
			}
		}
		return out
	}
	recorded, err := json.Marshal(heldTimes{Variables: pick(variables, h.Variables), Secrets: pick(secrets, h.Secrets),
		Owed: owed})
	if err != nil {
		return ""
	}
	return string(recorded)
}

// owedIn returns the references a snapshot records as still owed the value they refer to.
func owedIn(snapshot string) []ValueReference {
	var recorded heldTimes
	if snapshot == "" || json.Unmarshal([]byte(snapshot), &recorded) != nil {
		return nil
	}
	return recorded.Owed
}

// changedFrom returns the names among those asked for whose value the store says was set at another
// time than the snapshot recorded. Only the store's own times are compared, never with another
// clock; a value the snapshot did not record, or whose time the store does not say, is not reported.
func (h *HeldValues) changedFrom(variables, secrets []string, snapshot string) *ChangedValues {
	changed := &ChangedValues{}
	var recorded heldTimes
	if snapshot == "" || json.Unmarshal([]byte(snapshot), &recorded) != nil {
		return changed
	}
	differs := func(name string, held, then map[string]time.Time) bool {
		set, ok := held[name]
		was, recordedThen := then[name]
		return ok && recordedThen && !set.IsZero() && !set.Equal(was)
	}
	for _, name := range variables {
		if differs(name, h.Variables, recorded.Variables) {
			changed.Variables = append(changed.Variables, name)
		}
	}
	for _, name := range secrets {
		if differs(name, h.Secrets, recorded.Secrets) {
			changed.Secrets = append(changed.Secrets, name)
		}
	}
	return changed
}

// gatewayClient reaches a gateway over HTTPS, through clients from its factory.
type gatewayClient struct {
	clients syshttp.OutboundClientFactoryInterface
}

func newGatewayClient(clients syshttp.OutboundClientFactoryInterface) *gatewayClient {
	return &gatewayClient{clients: clients}
}

func (c *gatewayClient) Import(ctx context.Context, gw *Gateway, key string,
	req gatewayImportRequest) (json.RawMessage, bool, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("failed to encode the import: %w", err)
	}
	answer, status, err := c.post(ctx, gw, key, "/import/managed", body)
	if err != nil {
		return answer, false, err
	}
	plain := false
	if status == http.StatusNotFound {
		plain = true
		// A gateway that predates the managed import has no such route and answers before it reads
		// the request. The plain import takes the same body, so the deploy goes there: what it
		// writes stays editable on that gateway until the gateway is upgraded.
		log.GetLogger().Warn(ctx, "The gateway has no managed import; deploying through the plain import, "+
			"so what is deployed stays editable on the gateway until it is upgraded",
			log.String("gatewayID", gw.ID))
		answer, status, err = c.post(ctx, gw, key, "/import", body)
		if err != nil {
			return answer, plain, err
		}
	}
	if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
		return answer, plain, fmt.Errorf("%w: status %d", errGatewayRefused, status)
	}
	if status != http.StatusOK {
		return answer, plain, fmt.Errorf("%w: status %d", errGatewayRefused, status)
	}
	return answer, plain, nil
}

// post sends an import body to a path of the gateway and returns its answer and status. The error is
// set only when the call did not complete.
func (c *gatewayClient) post(ctx context.Context, gw *Gateway, key, path string,
	body []byte) ([]byte, int, error) {
	answer, status, err := c.send(ctx, gw, key, path, body, importTimeout, maxImportAnswer)
	if len(answer) > maxImportAnswer {
		answer = answer[:maxImportAnswer]
	}
	return answer, status, err
}

// send sends a JSON body to a path of the gateway, with the key in the header the gateway's management
// API key authenticator reads, and returns the status and the answer, read up to one byte beyond
// maxAnswer so a caller can tell an answer that is too large. The error is set only when the call did
// not complete.
func (c *gatewayClient) send(ctx context.Context, gw *Gateway, key, path string, body []byte,
	timeout time.Duration, maxAnswer int64) ([]byte, int, error) {
	return c.sendWith(ctx, gw, constants.APIKeyHeaderName, key, path, body, timeout, maxAnswer)
}

// sendWith sends a JSON body to a path of the gateway as send does, authenticating with value in the
// named header. An answer that could not be read to the end still reports its status beside the error.
func (c *gatewayClient) sendWith(ctx context.Context, gw *Gateway, header, value, path string, body []byte,
	timeout time.Duration, maxAnswer int64) ([]byte, int, error) {
	return c.callWith(ctx, gw, http.MethodPost, header, value, path, body, timeout, maxAnswer)
}

// callWith makes a request with a method to a path of the gateway, as sendWith does. A request without a
// body carries no content type.
func (c *gatewayClient) callWith(ctx context.Context, gw *Gateway, method, header, value, path string,
	body []byte, timeout time.Duration, maxAnswer int64) ([]byte, int, error) {
	httpReq, err := http.NewRequestWithContext(ctx, method, gw.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("failed to build the request: %w", err)
	}
	if body != nil {
		httpReq.Header.Set(constants.ContentTypeHeaderName, constants.ContentTypeJSON)
	}
	httpReq.Header.Set(header, value)

	client, err := c.httpClientFor(gw, timeout)
	if err != nil {
		return nil, 0, err
	}
	defer releaseConnections(client)
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to reach the gateway: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("failed to read the gateway's answer: %w", err)
	}
	return answer, resp.StatusCode, nil
}

// unreachable is the error a failed call to a gateway is reported as: a host that resolves to an
// address this deployment does not reach gateways on is named as such, since the administrator can
// put that right in the configuration, and anything else as the gateway being unreachable.
func unreachable(err error) *tidcommon.ServiceError {
	if errors.Is(err, syshttp.ErrPrivateAddress) {
		return &ErrorGatewayPrivateAddress
	}
	return &ErrorGatewayUnreachable
}

// storeTimeout bounds one call to a gateway's store, which reads or writes a single value or a page.
const storeTimeout = 30 * time.Second

// maxImportAnswer bounds how much of a gateway's answer is read, so a misbehaving one cannot exhaust
// this plane's memory.
const maxImportAnswer = 16 << 20

// importTimeout bounds one apply. An import writes every resource of a version, which takes longer
// than an ordinary call.
const importTimeout = 2 * time.Minute

// exportTimeout bounds one export from a gateway. A capture exports every resource it selects, which
// takes as long as an import of them.
const exportTimeout = importTimeout

// maxExportAnswer bounds how much of a gateway's export is read. A capture with users can be larger
// than an import's answer, which carries no documents.
const maxExportAnswer = 64 << 20

// httpClientFor builds a client trusting the system roots and, when the gateway names one, its own
// certificate authority. Naming one keeps verification on for a gateway with a private certificate,
// rather than turning it off.
//
// Every call carries the gateway's key, so the client reaches the gateway only over HTTPS and follows
// no redirect: a redirect would hand the key's header to whatever the response pointed at. Unless the
// deployment allows gateways on private addresses, a host that resolves to a loopback, link-local or
// private address is refused as it is dialed, so a registered name cannot be pointed at something
// inside this plane's network after the fact.
func (c *gatewayClient) httpClientFor(gw *Gateway, timeout time.Duration) (syshttp.HTTPClientInterface, error) {
	if !strings.HasPrefix(strings.ToLower(gw.BaseURL), "https://") {
		return nil, fmt.Errorf("the gateway's baseUrl is not https, so its key is not sent")
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if gw.CACertificate != "" && !roots.AppendCertsFromPEM([]byte(gw.CACertificate)) {
		return nil, fmt.Errorf("the gateway's caCertificate is not a PEM certificate")
	}
	return c.clients.NewHTTPClientWithRootCAs(timeout, roots), nil
}

// releaseConnections closes a client's idle connections. A client is built per gateway call, for the
// gateway's certificate authority, so nothing would reuse them.
func releaseConnections(client syshttp.HTTPClientInterface) {
	if closer, ok := client.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// exportRefusal is a gateway answering an export with an error, under the code it named.
type exportRefusal struct {
	status int
	code   string
	// cause is why the answer could not be read, when it could not.
	cause error
}

// Unwrap returns why the answer could not be read.
func (e *exportRefusal) Unwrap() error {
	return e.cause
}

// Error says what the gateway answered: the code it named and the status.
func (e *exportRefusal) Error() string {
	if e.code == "" {
		return fmt.Sprintf("status %d", e.status)
	}
	return fmt.Sprintf("%s, status %d", e.code, e.status)
}

// Export asks the gateway for the resources a request names through its export, presenting its key. An
// answer larger than maxExportAnswer is errExportTooLarge, and one that is not a success is an
// exportRefusal carrying the code the gateway named.
func (c *gatewayClient) Export(ctx context.Context, gw *Gateway, key string,
	req *export.ExportRequest) (*export.ExportResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the export request: %w", err)
	}
	answer, status, err := c.send(ctx, gw, key, "/export", body, exportTimeout, maxExportAnswer)
	if err != nil {
		return nil, err
	}
	if len(answer) > maxExportAnswer {
		return nil, errExportTooLarge
	}
	if status != http.StatusOK {
		return nil, readRefusal(status, answer)
	}
	var exported export.JSONExportResponse
	if err := json.Unmarshal(answer, &exported); err != nil {
		return nil, fmt.Errorf("failed to read the gateway's export: %w", err)
	}
	return &export.ExportResponse{Files: exported.Files, Summary: exported.Summary}, nil
}

// ExportAs asks the gateway for the resources the request names, presenting the caller's own bearer token,
// and answers with the export as the gateway's API returns it.
func (c *gatewayClient) ExportAs(ctx context.Context, gw *Gateway, token string,
	req *export.ExportRequest) (*export.JSONExportResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the export request: %w", err)
	}
	answer, status, err := c.sendWith(ctx, gw, constants.AuthorizationHeaderName, bearerPrefix+token, "/export",
		body, exportTimeout, maxExportAnswer)
	if err != nil {
		return nil, unreadRefusal(status, err)
	}
	if len(answer) > maxExportAnswer {
		return nil, errExportTooLarge
	}
	if status != http.StatusOK {
		return nil, readRefusal(status, answer)
	}
	var exported export.JSONExportResponse
	if err := json.Unmarshal(answer, &exported); err != nil {
		return nil, fmt.Errorf("failed to read the gateway's export: %w", err)
	}
	return &exported, nil
}

// ImportAs sends an import body to the gateway's import, presenting the caller's own bearer token, and
// answers with the gateway's answer to a request it accepted.
func (c *gatewayClient) ImportAs(ctx context.Context, gw *Gateway, token string, body []byte) ([]byte, error) {
	answer, status, err := c.sendWith(ctx, gw, constants.AuthorizationHeaderName, bearerPrefix+token, "/import",
		body, importTimeout, maxImportAnswer)
	if err != nil {
		return nil, unreadRefusal(status, err)
	}
	if len(answer) > maxImportAnswer {
		return nil, fmt.Errorf("%w: the answer is too large", errGatewayRefused)
	}
	if status != http.StatusOK {
		return nil, readRefusal(status, answer)
	}
	return answer, nil
}

// CountAs reads how many resources a list of the gateway's management API holds, presenting the caller's
// own bearer token. The path carries the list's query. A list answers either with a page that counts its
// resources in totalResults or with every resource in an array. Any other answer, such as null or an object
// without totalResults, is an error, so a gateway, or a proxy before it, that answers in another shape is not
// read as holding nothing.
func (c *gatewayClient) CountAs(ctx context.Context, gw *Gateway, token, path string) (int, error) {
	answer, status, err := c.callWith(ctx, gw, http.MethodGet, constants.AuthorizationHeaderName,
		bearerPrefix+token, path, nil, storeTimeout, maxListAnswer)
	if err != nil {
		return 0, unreadRefusal(status, err)
	}
	if len(answer) > maxListAnswer {
		return 0, fmt.Errorf("%w: the answer is too large", errGatewayRefused)
	}
	if status != http.StatusOK {
		return 0, readRefusal(status, answer)
	}
	if trimmed := bytes.TrimSpace(answer); len(trimmed) > 0 && trimmed[0] == '[' {
		var resources []json.RawMessage
		if err := json.Unmarshal(trimmed, &resources); err != nil {
			return 0, fmt.Errorf("failed to read the gateway's list: %w", err)
		}
		return len(resources), nil
	}
	var page struct {
		TotalResults *int `json:"totalResults"`
	}
	if err := json.Unmarshal(answer, &page); err != nil {
		return 0, fmt.Errorf("failed to read the gateway's list: %w", err)
	}
	if page.TotalResults == nil {
		return 0, errors.New("the gateway's list answered without totalResults")
	}
	return *page.TotalResults, nil
}

// maxListAnswer bounds how much of a gateway's list is read. A list is read for its count, so a page of
// one resource is asked for.
const maxListAnswer = 1 << 20

// bearerPrefix is the scheme a bearer token is presented with.
const bearerPrefix = "Bearer "

// unreadRefusal keeps the status of a refusal whose answer could not be read to the end, with the read
// error as its cause, so the refusal is still reported as one. Any other failed call is returned as it is.
func unreadRefusal(status int, err error) error {
	if status < http.StatusBadRequest {
		return err
	}
	return &exportRefusal{status: status, cause: err}
}

// readRefusal reads the error code a gateway answered a request with.
func readRefusal(status int, answer []byte) *exportRefusal {
	var refused struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(answer, &refused)
	return &exportRefusal{status: status, code: refused.Code}
}
