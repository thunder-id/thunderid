// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ChangeNotifier is told about each tool call that may have changed the configuration, on the context
// of the call, so it knows the deployment and the caller.
type ChangeNotifier interface {
	Notify(ctx context.Context)
}

// changeNotice tells a ChangeNotifier about each successful call to a tool that is not marked
// read-only. An MCP request is always a POST to one path, so whether it changed anything is known only
// here: listing the tools, or calling one that only reads, changes nothing.
type changeNotice struct {
	notifier ChangeNotifier

	mu sync.Mutex
	// readOnly holds the tools marked read-only, by name. It is read from the server's own tool list
	// on the first successful call, since every tool is registered before the server serves.
	readOnly map[string]bool
}

// middleware notifies after a successful call to a tool that is not marked read-only. A call that
// failed, or that the tool answered with an error, is not notified.
func (c *changeNotice) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		call, ok := req.(*mcp.CallToolRequest)
		if !ok || err != nil || call.Params == nil {
			return result, err
		}
		if called, ok := result.(*mcp.CallToolResult); !ok || called == nil || called.IsError {
			return result, err
		}
		if !c.isReadOnly(ctx, next, call) {
			c.notifier.Notify(ctx)
		}
		return result, err
	}
}

// isReadOnly reports whether the called tool is marked read-only. A tool list that cannot be read
// leaves every tool counted as a change, and is read again on the next call.
func (c *changeNotice) isReadOnly(ctx context.Context, next mcp.MethodHandler, call *mcp.CallToolRequest) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readOnly == nil {
		readOnly, ok := listReadOnlyTools(ctx, next, call.Session)
		if !ok {
			return false
		}
		c.readOnly = readOnly
	}
	return c.readOnly[call.Params.Name]
}

// listReadOnlyTools reads every page of the server's tool list and returns the tools marked read-only.
func listReadOnlyTools(ctx context.Context, next mcp.MethodHandler, session *mcp.ServerSession) (
	map[string]bool, bool) {
	readOnly := map[string]bool{}
	cursor := ""
	for {
		listed, err := next(ctx, "tools/list", &mcp.ListToolsRequest{
			Session: session, Params: &mcp.ListToolsParams{Cursor: cursor}})
		if err != nil {
			return nil, false
		}
		page, ok := listed.(*mcp.ListToolsResult)
		if !ok || page == nil {
			return nil, false
		}
		for _, tool := range page.Tools {
			if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
				readOnly[tool.Name] = true
			}
		}
		if page.NextCursor == "" {
			return readOnly, true
		}
		cursor = page.NextCursor
	}
}
