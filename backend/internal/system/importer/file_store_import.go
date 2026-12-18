// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
)

var fileStoreDirectoryByResourceType = map[string]string{
	resourceTypeApplication:             "applications",
	resourceTypeConnection:              "connections",
	resourceTypeFlow:                    "flows",
	resourceTypeOrganizationUnit:        "organization_units",
	resourceTypeEntityType:              "user_types",
	resourceTypeRole:                    "roles",
	resourceTypeResourceServer:          "resource_servers",
	resourceTypeAuthorizationDetailType: "authorization_detail_types",
	resourceTypeTheme:                   "themes",
	resourceTypeLayout:                  "layouts",
	resourceTypeUser:                    "users",
	resourceTypeTranslation:             "translations",
	resourceTypeOpenID4VCSettings:       "openid4vc_settings",
}

func deleteFileBackedResource(ctx context.Context, resourceType, resourceKey string) (string, *tidcommon.ServiceError) {
	directory, ok := fileStoreDirectoryByResourceType[resourceType]
	if !ok {
		return "", tidcommon.CustomServiceError(
			ErrorInvalidImportRequest,
			tidcommon.I18nMessage{
				Key:          "error.import.unsupportedResourceType",
				DefaultValue: "unsupported resource type for declarative file management",
			},
		)
	}

	serverHome, err := getThunderHome()
	if err != nil {
		log.GetLogger().Error(ctx, "Failed to resolve the server home", log.Error(err))
		return "", &tidcommon.InternalServerError
	}

	targetDir := filepath.Join(serverHome, "config", "resources", directory)
	entries, readErr := os.ReadDir(targetDir)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return "", tidcommon.CustomServiceError(ErrorInvalidImportRequest,
				tidcommon.I18nMessage{
					Key: "error.import.delete.dirNotFound", DefaultValue: "resource directory not found",
				})
		}
		log.GetLogger().Error(ctx, "Failed to read the resource directory", log.Error(readErr))
		return "", &tidcommon.InternalServerError
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}

		filePath := filepath.Join(targetDir, entry.Name())
		matches, matchErr := fileMatchesResourceKey(filePath, resourceType, resourceKey)
		if matchErr != nil {
			log.GetLogger().Error(ctx, "Failed to read a resource file", log.Error(matchErr))
			return "", &tidcommon.InternalServerError
		}
		if !matches {
			continue
		}

		if removeErr := os.Remove(filePath); removeErr != nil {
			log.GetLogger().Error(ctx, "Failed to remove a resource file", log.Error(removeErr))
			return "", &tidcommon.InternalServerError
		}
		return entry.Name(), nil
	}

	return "", tidcommon.CustomServiceError(ErrorInvalidImportRequest,
		tidcommon.I18nMessage{Key: "error.import.delete.fileNotFound", DefaultValue: "resource file not found"})
}

func extractDocumentIdentity(doc parsedDocument) (string, string) {
	resourceID := getStringField(doc.Node, "id")
	resourceName := getStringField(doc.Node, "name")

	if resourceName == "" {
		switch doc.ResourceType {
		case resourceTypeTheme, resourceTypeLayout:
			resourceName = getStringField(doc.Node, "displayName")
		case resourceTypeTranslation:
			resourceName = getStringField(doc.Node, "language")
		case resourceTypeOpenID4VCSettings:
			resourceName = getStringField(doc.Node, "projectId")
		}
	}

	return resourceID, resourceName
}

func getStringField(node *yaml.Node, field string) string {
	if node == nil || node.Kind != yaml.MappingNode {
		return ""
	}

	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		value := node.Content[i+1]
		if key.Value == field && value.Kind == yaml.ScalarNode {
			return strings.TrimSpace(value.Value)
		}
	}

	return ""
}

func fileMatchesResourceKey(filePath, resourceType, resourceKey string) (bool, error) {
	// #nosec G304 -- path is derived from server_home/resource directory and enumerated directory entries.
	content, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}

	docs, err := parseDocuments(string(content))
	if err != nil {
		return false, err
	}

	for _, doc := range docs {
		if doc.ResourceType != resourceType {
			continue
		}
		if documentMatchesKey(doc, resourceKey) {
			return true, nil
		}
	}

	return false, nil
}

func documentMatchesKey(doc parsedDocument, resourceKey string) bool {
	normalizedKey := strings.TrimSpace(resourceKey)
	if normalizedKey == "" {
		return false
	}

	resourceID, resourceName := extractDocumentIdentity(doc)
	for _, candidate := range []string{
		resourceID,
		resourceName,
		getStringField(doc.Node, "handle"),
		getStringField(doc.Node, "identifier"),
		getStringField(doc.Node, "language"),
	} {
		if strings.TrimSpace(candidate) == normalizedKey {
			return true
		}
	}

	return false
}

func getThunderHome() (serverHome string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("server runtime is not initialized")
		}
	}()

	runtime := config.GetServerRuntime()
	if runtime == nil || strings.TrimSpace(runtime.ServerHome) == "" {
		return "", fmt.Errorf("server runtime is not initialized")
	}

	return runtime.ServerHome, nil
}
