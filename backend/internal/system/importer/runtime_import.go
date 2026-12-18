// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// RuntimeTarget imports to the runtime a control plane's configuration is authored on: the default
// gateway. It imports as the caller, presenting the caller's own token.
type RuntimeTarget interface {
	// DefaultImporter finds the default gateway and returns what sends import bodies to it and answers
	// with the gateway's answer. Every body it sends goes to the gateway found.
	DefaultImporter(ctx context.Context) (gateway.ImportSenderInterface, *tidcommon.ServiceError)
}

// controlPlaneTypes are the resources a control plane keeps itself rather than on the default gateway.
var controlPlaneTypes = map[string]bool{
	resourceTypeProject: true,
	resourceTypeGateway: true,
}

// typesOutsideProjects are the resources a project never holds: those the control plane keeps, and those
// that apply to the whole deployment.
var typesOutsideProjects = map[string]bool{
	resourceTypeProject:      true,
	resourceTypeGateway:      true,
	resourceTypeConnection:   true,
	resourceTypeEntityType:   true,
	resourceTypeAgentType:    true,
	resourceTypeOUType:       true,
	resourceTypeTranslation:  true,
	resourceTypeServerConfig: true,
}

// importThroughRuntime imports what an operator imports to a control plane through the default gateway, as
// an import for a project always is. The control plane keeps the projects and gateways, and the default
// gateway holds everything else, so each document goes where it is kept. Both are tried as a dry run
// first, and nothing is written unless both dry runs pass. The two parts are not one transaction: the
// default gateway is written first, and what it wrote stays when the control plane's part then fails. An
// import that stops at its first failure writes nothing here after the default gateway reports one.
//
// The content is resolved as a whole, as any import's is, and each document is then sent where it is kept:
// a template may make documents of the content around it. An import for a project is given the project
// here, so a default gateway that does not read a request's project imports it into the project too.
func (s *importService) importThroughRuntime(ctx context.Context, request *ImportRequest) (
	*ImportResponse, *tidcommon.ServiceError) {
	local, remote, svcErr := s.splitForRuntime(ctx, request)
	if svcErr != nil {
		return nil, svcErr
	}
	// The default gateway is found once, so the dry run and the import reach the same gateway.
	var send gateway.ImportSenderInterface
	if remote != nil {
		if send, svcErr = s.runtime.DefaultImporter(ctx); svcErr != nil {
			return nil, svcErr
		}
	}
	if request.DryRun {
		return s.importBoth(ctx, local, remote, send)
	}
	preview, svcErr := s.importBoth(ctx, asDryRun(local), asDryRun(remote), send)
	if svcErr != nil || preview.Summary.Failed > 0 {
		return preview, svcErr
	}
	return s.importBoth(ctx, local, remote, send)
}

// splitForRuntime divides a request into what the control plane imports and what the default gateway
// does. Either is nil when it has nothing to import.
func (s *importService) splitForRuntime(ctx context.Context, request *ImportRequest) (
	*ImportRequest, *ImportRequest, *tidcommon.ServiceError) {
	if request.Content == "" && len(request.Deletions) == 0 {
		return nil, nil, emptyContentError()
	}
	if request.ProjectID != "" {
		return s.splitForProject(ctx, request)
	}

	docs, svcErr := readContent(request)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	var localDocs, remoteDocs []parsedDocument
	for _, doc := range docs {
		if controlPlaneTypes[doc.ResourceType] {
			localDocs = append(localDocs, doc)
		} else {
			remoteDocs = append(remoteDocs, doc)
		}
	}
	var localDeletions, remoteDeletions []ResourceDeletion
	for _, deletion := range request.Deletions {
		if controlPlaneTypes[deletion.ResourceType] {
			localDeletions = append(localDeletions, deletion)
		} else {
			remoteDeletions = append(remoteDeletions, deletion)
		}
	}

	options := withoutForwarding(request.Options)
	var local, remote *ImportRequest
	if len(localDocs) > 0 || len(localDeletions) > 0 {
		content, svcErr := writeDocuments(localDocs)
		if svcErr != nil {
			return nil, nil, svcErr
		}
		local = &ImportRequest{Content: content, DryRun: request.DryRun, Options: options,
			Deletions: localDeletions}
	}
	if len(remoteDocs) > 0 || len(remoteDeletions) > 0 {
		content, svcErr := writeDocuments(remoteDocs)
		if svcErr != nil {
			return nil, nil, svcErr
		}
		remote = &ImportRequest{Content: content, DryRun: request.DryRun, Options: options,
			Deletions: remoteDeletions, SharingRemovals: request.SharingRemovals}
	}
	return local, remote, nil
}

// splitForProject checks an import for a project, for the default gateway to import whole, and gives every
// document the project, in place of any it names.
func (s *importService) splitForProject(ctx context.Context, request *ImportRequest) (
	*ImportRequest, *ImportRequest, *tidcommon.ServiceError) {
	if s.projectService == nil {
		return nil, nil, &ErrorProjectImportNotServed
	}
	exists, svcErr := s.projectService.ProjectExists(ctx, request.ProjectID)
	if svcErr != nil {
		log.GetLogger().Error(ctx, "Failed to check the project of an import",
			log.String("projectID", request.ProjectID), log.String("code", svcErr.Code))
		return nil, nil, &tidcommon.InternalServerError
	}
	if !exists {
		return nil, nil, &ErrorProjectNotFound
	}

	docs, svcErr := readContent(request)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	if svcErr := giveProject(docs, request); svcErr != nil {
		return nil, nil, svcErr
	}
	content, svcErr := writeDocuments(docs)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	return nil, &ImportRequest{Content: content, DryRun: request.DryRun, Options: withoutForwarding(request.Options),
		SharingRemovals: request.SharingRemovals}, nil
}

// importBoth sends to the default gateway, through send, what it holds, then imports here what the control
// plane keeps, and reports the outcomes of both as one.
func (s *importService) importBoth(ctx context.Context, local, remote *ImportRequest,
	send gateway.ImportSenderInterface) (
	*ImportResponse, *tidcommon.ServiceError) {
	merged := &ImportResponse{Summary: &ImportSummary{ImportedAt: time.Now().UTC()}, Results: []ImportItemOutcome{}}
	if remote != nil {
		body, err := json.Marshal(remote)
		if err != nil {
			log.GetLogger().Error(ctx, "Failed to encode the import for the default gateway", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		answer, svcErr := send.Send(ctx, body)
		if svcErr != nil {
			return nil, svcErr
		}
		var response ImportResponse
		if err := json.Unmarshal(answer, &response); err != nil {
			log.GetLogger().Error(ctx, "Failed to read the default gateway's import answer", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		mergeImport(merged, &response)
		merged.SharingRemovalsAccepted = response.SharingRemovalsAccepted
	}
	// An import that stops at its first failure stops at one the default gateway reports too.
	if local != nil && (merged.Summary.Failed == 0 || local.Options.IsContinueOnErrorEnabled()) {
		response, svcErr := s.importResources(ctx, local)
		if svcErr != nil {
			return nil, svcErr
		}
		mergeImport(merged, response)
	}
	return merged, nil
}

// mergeImport adds the outcomes of one import to those of another.
func mergeImport(merged, response *ImportResponse) {
	merged.Results = append(merged.Results, response.Results...)
	if response.Summary == nil {
		return
	}
	merged.Summary.TotalDocuments += response.Summary.TotalDocuments
	merged.Summary.Imported += response.Summary.Imported
	merged.Summary.Deleted += response.Summary.Deleted
	merged.Summary.Failed += response.Summary.Failed
}

// withoutForwarding returns a copy of the options of a request for where it is imported, which holds what it
// imports.
func withoutForwarding(options *ImportOptions) *ImportOptions {
	if options == nil {
		return nil
	}
	forwarded := *options
	forwarded.ThroughDefaultGateway = false
	return &forwarded
}

// asDryRun returns a copy of a request that writes nothing.
func asDryRun(request *ImportRequest) *ImportRequest {
	if request == nil {
		return nil
	}
	dryRun := *request
	dryRun.DryRun = true
	return &dryRun
}

// readContent resolves the variables of an import's content and reads its documents, as an import does.
func readContent(request *ImportRequest) ([]parsedDocument, *tidcommon.ServiceError) {
	if request.Content == "" {
		return nil, nil
	}
	resolved, err := resolveTemplate(request.Content, request.Variables)
	if err != nil {
		return nil, &ErrorTemplateResolutionFailed
	}
	docs, err := parseDocuments(resolved)
	if err != nil {
		return nil, &ErrorInvalidYAMLContent
	}
	return docs, nil
}

// writeDocuments writes documents back as YAML content. No documents are no content. The documents are read
// from content already resolved, so the content is written for its import to resolve to these documents, and
// a value is not evaluated a second time.
func writeDocuments(docs []parsedDocument) (string, *tidcommon.ServiceError) {
	if len(docs) == 0 {
		return "", nil
	}
	var content strings.Builder
	encoder := yaml.NewEncoder(&content)
	encoder.SetIndent(2)
	for _, doc := range docs {
		if err := encoder.Encode(doc.Node); err != nil {
			return "", &ErrorInvalidYAMLContent
		}
	}
	if err := encoder.Close(); err != nil {
		return "", &ErrorInvalidYAMLContent
	}
	return literalContent(content.String()), nil
}

// literalContent escapes every template action of resolved content, so resolving it gives the content back.
func literalContent(content string) string {
	return strings.ReplaceAll(content, "{{", `{{"{{"}}`)
}

// checkProjectImport refuses an import for a project that carries a resource a project never holds, or
// that deletes anything: a deletion names a resource by its ID alone, which may be another project's.
func checkProjectImport(docs []parsedDocument, request *ImportRequest) *tidcommon.ServiceError {
	if len(request.Deletions) > 0 {
		return &ErrorDeletionInProjectImport
	}
	for _, doc := range docs {
		if typesOutsideProjects[doc.ResourceType] {
			return &ErrorControlPlaneResourceInProject
		}
	}
	return nil
}

// giveProject gives every document of an import for a project the project, in place of any it names.
func giveProject(docs []parsedDocument, request *ImportRequest) *tidcommon.ServiceError {
	if svcErr := checkProjectImport(docs, request); svcErr != nil {
		return svcErr
	}
	for _, doc := range docs {
		setMappingValue(doc.Node, "projectId", request.ProjectID)
	}
	return nil
}

// setMappingValue sets a key of a YAML mapping to a string, in place of every value it had.
func setMappingValue(mapping *yaml.Node, key, value string) {
	content := make([]*yaml.Node, 0, len(mapping.Content)+2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			content = append(content, mapping.Content[i], mapping.Content[i+1])
		}
	}
	content = append(content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	mapping.Content = content
}
