// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// What a resource needs to run is read from its own document: an application names its flows and its
// unit by id, a flow its connections, a role its resource server, and so on. A scalar in an exported
// document that is the id of another resource the deployment holds is taken as a dependency, so
// nothing is declared per resource type. A reference by name or handle is not read.

// maxDependencyRounds bounds how far dependencies of dependencies are followed.
const maxDependencyRounds = 16

// describingKeys are the fields that describe a resource in words, or say what kind it is, rather than
// name another, so a value under one is never read as a reference even when it equals an id.
var describingKeys = map[string]bool{"name": true, "displayName": true, "description": true, "handle": true,
	"text": true, "title": true, "label": true, "username": true, "email": true, "type": true,
	"category": true, "resource_type": true}

// documentScalar reads the key and the scalar a block-style line holds: a mapping's value or a list item,
// quoted or not.
var documentScalar = regexp.MustCompile(`^\s*(?:-\s+)?(?:([A-Za-z_][A-Za-z0-9_]*)\s*:\s*)?['"]?([^'"#]+?)['"]?\s*$`)

// notDependencies are the resource types a selection never pulls in on its own: projects are not carried
// to a runtime, users are accounts rather than configuration, so naming one, as a role's member does,
// does not bring every account it could name along, and a server config section is deployment wide, with
// ids as short as "session" that any document could repeat without naming it.
var notDependencies = map[string]bool{resourceTypeProject: true, resourceTypeUser: true,
	resourceTypeServerConfig: true}

// dependencyCandidates reads the ids of the resources a selection could still pull in, each with the
// types that hold it: every type the request does not already take whole.
func (es *exportService) dependencyCandidates(ctx context.Context,
	resourceMap map[string][]string) map[string][]string {
	candidates := map[string][]string{}
	for resourceType, exporter := range es.registry.GetAll() {
		if notDependencies[resourceType] || slices.Equal(resourceMap[resourceType], []string{"*"}) {
			continue
		}
		ids, svcErr := exporter.GetAllResourceIDs(ctx)
		if svcErr != nil {
			log.GetLogger().Warn(ctx, "Failed to read the resources a selection could depend on",
				log.String("resourceType", resourceType), log.String("errorCode", svcErr.Code))
			continue
		}
		for _, id := range ids {
			candidates[id] = append(candidates[id], resourceType)
		}
	}
	return candidates
}

// dependenciesOf finds, in the documents of files, the resources they name by id that are not exported
// yet, as the ids to add by type.
func dependenciesOf(files []ExportFile, candidates map[string][]string, have map[string]bool) map[string][]string {
	wanted := map[string][]string{}
	for _, file := range files {
		for _, value := range scalarsOf(file.Content) {
			for _, resourceType := range candidates[value] {
				key := resourceType + "/" + value
				if have[key] {
					continue
				}
				have[key] = true
				wanted[resourceType] = append(wanted[resourceType], value)
			}
		}
	}
	return wanted
}

// scalarsOf lists the values of a document that could name another resource: those not under a field
// that describes the resource, a comma separated value read as several.
func scalarsOf(content string) []string {
	var values []string
	for _, line := range strings.Split(content, "\n") {
		match := documentScalar.FindStringSubmatch(line)
		// A key with nothing after it opens a block and holds no value.
		if len(match) == 0 || describingKeys[match[1]] || strings.HasSuffix(match[2], ":") {
			continue
		}
		for _, value := range strings.Split(match[2], ",") {
			if value = strings.TrimSpace(value); value != "" {
				values = append(values, value)
			}
		}
	}
	return values
}

// includeDependencies exports what the resources already exported name, and what those name in turn,
// so a selection carries what it needs to run. A resource found missing or refused is reported as any
// other export error is.
func (es *exportService) includeDependencies(ctx context.Context, resourceMap map[string][]string,
	exported []ExportFile, options *ExportOptions, variableOwners map[string]string, projectID string) (
	[]ExportFile, map[string]string, []declarativeresource.ExportError, *duplicateVariable) {
	candidates := es.dependencyCandidates(ctx, resourceMap)
	have := map[string]bool{}
	for _, file := range exported {
		have[file.ResourceType+"/"+file.ResourceID] = true
	}
	var added []ExportFile
	variables := map[string]string{}
	var exportErrors []declarativeresource.ExportError
	latest := exported
	for round := 0; round < maxDependencyRounds && len(latest) > 0; round++ {
		wanted := dependenciesOf(latest, candidates, have)
		types := make([]string, 0, len(wanted))
		for resourceType := range wanted {
			types = append(types, resourceType)
		}
		sort.Strings(types)
		latest = nil
		for _, resourceType := range types {
			exporter, exists := es.registry.Get(resourceType)
			if !exists {
				continue
			}
			files, vars, errs, duplicate := es.exportResourcesWithExporter(ctx, exporter, wanted[resourceType],
				options, variableOwners, projectID)
			if duplicate != nil {
				return added, variables, exportErrors, duplicate
			}
			added = append(added, files...)
			latest = append(latest, files...)
			for k, v := range vars {
				variables[k] = v
			}
			exportErrors = append(exportErrors, errs...)
		}
	}
	return added, variables, exportErrors, nil
}
