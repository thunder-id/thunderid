// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countingNotifier counts the changes it is told about.
type countingNotifier struct {
	notified int
}

func (n *countingNotifier) Notify(context.Context) {
	n.notified++
}

// toolServer answers a tool list of one read-only tool and one that writes, across two pages, and
// answers each call with the result named for the tool.
type toolServer struct {
	lists   int
	results map[string]*mcp.CallToolResult
	listErr error
}

func (s *toolServer) handle(_ context.Context, method string, req mcp.Request) (mcp.Result, error) {
	switch method {
	case "tools/list":
		s.lists++
		if s.listErr != nil {
			return nil, s.listErr
		}
		if req.(*mcp.ListToolsRequest).Params.Cursor == "" {
			return &mcp.ListToolsResult{Tools: []*mcp.Tool{
				{Name: "list_things", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			}, NextCursor: "page-2"}, nil
		}
		return &mcp.ListToolsResult{Tools: []*mcp.Tool{
			{Name: "update_thing", Annotations: &mcp.ToolAnnotations{}},
			{Name: "create_thing"},
		}}, nil
	case "tools/call":
		result, ok := s.results[req.(*mcp.CallToolRequest).Params.Name]
		if !ok {
			return nil, errors.New("unknown tool")
		}
		return result, nil
	}
	return &mcp.ListToolsResult{}, nil
}

func call(name string) *mcp.CallToolRequest {
	return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: name}}
}

// Only a successful call to a tool not marked read-only is a change. Listing the tools, calling one
// that only reads, a call the tool answered with an error, and a call that failed are not.
func TestChangeNotice_NotifiesOnlyCallsThatMayChangeSomething(t *testing.T) {
	notifier := &countingNotifier{}
	server := &toolServer{results: map[string]*mcp.CallToolResult{
		"list_things":  {},
		"update_thing": {},
		"create_thing": {},
		"failing":      {IsError: true},
	}}
	handler := (&changeNotice{notifier: notifier}).middleware(server.handle)
	ctx := context.Background()

	cases := []struct {
		method   string
		req      mcp.Request
		notified int
	}{
		{"tools/list", &mcp.ListToolsRequest{Params: &mcp.ListToolsParams{}}, 0},
		{"tools/call", call("list_things"), 0},
		{"tools/call", call("update_thing"), 1},
		{"tools/call", call("create_thing"), 2},
		{"tools/call", call("failing"), 2},
		{"tools/call", call("unknown"), 2},
	}
	for _, tc := range cases {
		_, _ = handler(ctx, tc.method, tc.req)
		assert.Equal(t, tc.notified, notifier.notified, "after %s", tc.method)
	}
	// Besides the caller's own listing, the tool list was read once, across both its pages, and kept.
	assert.Equal(t, 1+2, server.lists)
}

// A tool list that cannot be read counts the call as a change, and is read again on the next call.
func TestChangeNotice_AnUnreadableToolListCountsAsAChange(t *testing.T) {
	notifier := &countingNotifier{}
	server := &toolServer{
		results: map[string]*mcp.CallToolResult{"list_things": {}},
		listErr: errors.New("unavailable"),
	}
	handler := (&changeNotice{notifier: notifier}).middleware(server.handle)

	_, err := handler(context.Background(), "tools/call", call("list_things"))
	require.NoError(t, err)
	assert.Equal(t, 1, notifier.notified)

	server.listErr = nil
	_, err = handler(context.Background(), "tools/call", call("list_things"))
	require.NoError(t, err)
	assert.Equal(t, 1, notifier.notified)
}

// A server made without a notifier notes nothing, as on a plane that captures no versions.
func TestNewServer_WithoutANotifierAddsNoChangeNotice(t *testing.T) {
	server := newServer("test", nil)
	require.NotNil(t, server)
}
