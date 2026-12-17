// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// RuntimeSource exports from the runtime a control plane's configuration is authored on: the default
// gateway. It exports as the caller, presenting the caller's own token.
type RuntimeSource interface {
	// ExportFromDefault exports what a request names from the default gateway. A selection that names
	// nothing the gateway holds is ErrorNoResourcesFound.
	ExportFromDefault(ctx context.Context, req *ExportRequest) (*ExportResponse, *tidcommon.ServiceError)
}

// projectIDKey is the key a document names its own project with.
const projectIDKey = "projectId"

// templateAction is one template action of an exported document, on one line.
var templateAction = regexp.MustCompile(`\{\{.*?\}\}`)

// exportThroughRuntime exports what an operator asks a control plane for through the default gateway. The
// control plane holds the projects and the default gateway holds everything else, so an export at the
// organization level takes the projects from here and the rest from the gateway, and carries the whole
// solution. An export limited to a project carries only the resources of that project, read from the
// gateway, without the project's document and without the project they name, so they can be imported
// into any project.
func (es *exportService) exportThroughRuntime(ctx context.Context, request *ExportRequest) (
	*ExportResponse, *tidcommon.ServiceError) {
	if request.ProjectID != "" {
		return es.exportProjectThroughRuntime(ctx, request)
	}

	var files []ExportFile
	var itemErrors []ExportError
	variables := make(map[string]string)
	if len(request.Projects) > 0 {
		var failed []ExportError
		local, svcErr := es.exportResourcesReporting(ctx, &ExportRequest{Projects: request.Projects,
			Options: withoutForwarding(request).Options}, &failed)
		if svcErr != nil && svcErr.Code != ErrorNoResourcesFound.Code {
			return nil, svcErr
		}
		itemErrors = append(itemErrors, failed...)
		if local != nil {
			files = append(files, local.Files...)
			readEnvironment(local.EnvFile, local.Files, variables)
			itemErrors = append(itemErrors, summaryErrors(local)...)
		}
	}
	rest := withoutForwarding(request)
	rest.Projects = nil
	if namesAnyResource(rest) {
		remote, svcErr := es.runtime.ExportFromDefault(ctx, rest)
		if svcErr != nil && svcErr.Code != ErrorNoResourcesFound.Code {
			return nil, svcErr
		}
		if remote != nil {
			files = append(files, remote.Files...)
			readEnvironment(remote.EnvFile, remote.Files, variables)
			itemErrors = append(itemErrors, summaryErrors(remote)...)
		}
		if svcErr != nil {
			itemErrors = append(itemErrors, namedButNotExported(rest)...)
		}
	}
	return es.runtimeResponse(files, variables, itemErrors)
}

// exportProjectThroughRuntime exports the resources of the project a request is limited to from the
// default gateway, each without the project it belongs to.
func (es *exportService) exportProjectThroughRuntime(ctx context.Context, request *ExportRequest) (
	*ExportResponse, *tidcommon.ServiceError) {
	if svcErr := es.checkProject(ctx, request.ProjectID); svcErr != nil {
		return nil, svcErr
	}
	// The gateway serves no projects, so it is asked for the whole selection and what belongs to the
	// project is kept. A dependency outside the project is not the project's, so it is left out too.
	asked := withoutForwarding(request)
	asked.ProjectID = ""
	asked.Projects = nil
	remote, svcErr := es.runtime.ExportFromDefault(ctx, asked)
	if svcErr != nil {
		return nil, svcErr
	}
	files := make([]ExportFile, 0, len(remote.Files))
	for _, file := range remote.Files {
		owner, content := cutProjectID(file.Content)
		if owner != request.ProjectID {
			continue
		}
		file.Content = content
		files = append(files, file)
	}
	variables := make(map[string]string)
	readEnvironment(remote.EnvFile, remote.Files, variables)
	return es.runtimeResponse(files, variables, summaryErrors(remote))
}

// runtimeResponse builds the response of an export through the runtime, with the environment file
// holding the variables the files it carries use, and the errors of the resources that could not be
// exported.
func (es *exportService) runtimeResponse(files []ExportFile, variables map[string]string,
	itemErrors []ExportError) (
	*ExportResponse, *tidcommon.ServiceError) {
	if len(files) == 0 {
		return nil, noResourcesError()
	}
	var totalSize int64
	for i := range files {
		files[i].Size = int64(len(files[i].Content))
		totalSize += files[i].Size
	}
	envFile := es.generateEnvFile(files, variables)
	totalFiles := len(files)
	if envFile != nil {
		totalFiles++
		totalSize += envFile.Size
	}
	return &ExportResponse{
		Files:   files,
		EnvFile: envFile,
		Summary: &ExportSummary{
			TotalFiles: totalFiles,
			TotalSize:  totalSize,
			ExportedAt: time.Now().UTC().Format(time.RFC3339),
			Errors:     itemErrors,
		},
	}, nil
}

// withoutForwarding returns a copy of a request for the default gateway, which holds what it exports.
func withoutForwarding(request *ExportRequest) *ExportRequest {
	asked := *request
	if request.Options != nil {
		options := *request.Options
		options.ThroughDefaultGateway = false
		asked.Options = &options
	}
	return &asked
}

// cutProjectID reads the project a document names as its own and returns the document without it. The
// document is read as YAML, so a quoted key or value, a comment or a flow mapping is read as an import reads
// it. An exported document is a template, which a loop over a list makes no YAML until it is resolved, so
// its template actions are left out of what is read; each is on one line, so the lines stay where they are.
// The projectId line is taken out of the content as the gateway wrote it. A projectId that is not on a line
// of its own is taken out of the mapping, which is written again, where the document holds no template.
func cutProjectID(content string) (string, string) {
	var doc yaml.Node
	readable := templateAction.ReplaceAllString(content, "")
	if err := yaml.Unmarshal([]byte(readable), &doc); err != nil || len(doc.Content) == 0 ||
		doc.Content[0].Kind != yaml.MappingNode {
		return "", content
	}
	mapping := doc.Content[0]
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		if key.Value != projectIDKey || value.Kind != yaml.ScalarNode {
			continue
		}
		if mapping.Style&yaml.FlowStyle == 0 && key.Line == value.Line && !strings.Contains(value.Value, "\n") {
			lines := strings.SplitAfter(content, "\n")
			return value.Value, strings.Join(lines[:key.Line-1], "") + strings.Join(lines[key.Line:], "")
		}
		if readable != content {
			return value.Value, content
		}
		mapping.Content = append(mapping.Content[:i:i], mapping.Content[i+2:]...)
		var written strings.Builder
		encoder := yaml.NewEncoder(&written)
		encoder.SetIndent(2)
		if encoder.Encode(&doc) != nil || encoder.Close() != nil {
			return "", content
		}
		return value.Value, written.String()
	}
	return "", content
}

// namedButNotExported reports every resource a request names by ID, for an export the default gateway
// refused as holding none of them: each named resource could not be exported. A wildcard names no
// resource, so a type the gateway holds none of is not an error.
func namedButNotExported(request *ExportRequest) []ExportError {
	named := selection(request)
	resourceTypes := make([]string, 0, len(named))
	for resourceType := range named {
		resourceTypes = append(resourceTypes, resourceType)
	}
	sort.Strings(resourceTypes)
	var itemErrors []ExportError
	for _, resourceType := range resourceTypes {
		for _, id := range named[resourceType] {
			if id == "*" {
				continue
			}
			itemErrors = append(itemErrors, ExportError{ResourceType: resourceType, ResourceID: id,
				Code: ErrorNoResourcesFound.Code, Error: "the default gateway did not export the resource"})
		}
	}
	return itemErrors
}

// summaryErrors returns the errors of the resources an export could not carry.
func summaryErrors(response *ExportResponse) []ExportError {
	if response.Summary == nil {
		return nil
	}
	return response.Summary.Errors
}

// readEnvironment adds the variables an environment file holds to variables. Each starts a NAME=value line
// for a variable the files use; a value can span lines, so a line that starts no such variable continues
// the value before it.
func readEnvironment(envFile *EnvironmentFile, files []ExportFile, variables map[string]string) {
	if envFile == nil {
		return
	}
	used := make(map[string]bool)
	for _, file := range files {
		for _, match := range templateVariablePattern.FindAllStringSubmatch(file.Content, -1) {
			for _, name := range match[1:] {
				if name != "" {
					used[name] = true
				}
			}
		}
	}
	content := strings.TrimSuffix(envFile.Content, "\n")
	current := ""
	for _, line := range strings.Split(content, "\n") {
		name, value, found := strings.Cut(line, "=")
		if found && used[name] {
			current = name
			variables[name] = value
			continue
		}
		if current != "" {
			variables[current] += "\n" + line
		}
	}
}

// namesAnyResource reports whether a request names a resource of any type.
func namesAnyResource(request *ExportRequest) bool {
	for _, ids := range selection(request) {
		if len(ids) > 0 {
			return true
		}
	}
	return false
}
