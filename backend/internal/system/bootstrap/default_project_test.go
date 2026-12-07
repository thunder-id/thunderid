// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

const testBundle = `resource_type: organization_unit
id: ou-1
handle: default
---
resource_type: flow
id: flow-1
handle: basic
nodes:
  - id: start
    label: '{{ t(signin:title) }}'
---
resource_type: application
id: app-1
name: Console
---
resource_type: theme
id: theme-1
projectId: shop-1
---
resource_type: group
id: group-1
`

// documentsByID reads the payload back, keyed by each document's id.
func documentsByID(t *testing.T, content string) map[string]map[string]string {
	t.Helper()
	docs, err := decodeDocuments([]byte(content))
	require.NoError(t, err)
	byID := make(map[string]map[string]string, len(docs))
	for _, doc := range docs {
		fields := map[string]string{}
		for _, key := range []string{"resource_type", "handle", projectIDField} {
			fields[key] = fieldValue(doc, key)
		}
		byID[fieldValue(doc, "id")] = fields
	}
	return byID
}

type DefaultProjectTestSuite struct {
	suite.Suite
}

func TestDefaultProjectTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultProjectTestSuite))
}

// The project-scoped resources that name no project go to the default project, which is added; the rest keep
// what they had.
func (suite *DefaultProjectTestSuite) TestPlaceInDefaultProject_AddsTheDefaultProject() {
	placed, err := placeInDefaultProject([]byte(testBundle))

	suite.Require().NoError(err)
	docs := documentsByID(suite.T(), string(placed))
	defaultProjectID := "01900000-0000-7000-8000-000000000002"
	suite.Equal(map[string]string{"resource_type": "project", "handle": "default", projectIDField: ""},
		docs[defaultProjectID])
	suite.Equal(defaultProjectID, docs["flow-1"][projectIDField])
	suite.Equal(defaultProjectID, docs["app-1"][projectIDField])
	suite.Equal("shop-1", docs["theme-1"][projectIDField])
	suite.Empty(docs["ou-1"][projectIDField])
	suite.Empty(docs["group-1"][projectIDField])
	suite.Contains(string(placed), "{{ t(signin:title) }}")
}

// A bundle that has its own default project keeps it, and its resources go there.
func (suite *DefaultProjectTestSuite) TestPlaceInDefaultProject_UsesTheBundlesDefaultProject() {
	bundle := "resource_type: project\nid: own-1\nhandle: default\ndisplayName: Ours\n---\n" + testBundle

	placed, err := placeInDefaultProject([]byte(bundle))

	suite.Require().NoError(err)
	docs := documentsByID(suite.T(), string(placed))
	suite.NotContains(docs, "01900000-0000-7000-8000-000000000002")
	suite.Equal("own-1", docs["flow-1"][projectIDField])
	suite.Equal("own-1", docs["app-1"][projectIDField])
}

func (suite *DefaultProjectTestSuite) TestPlaceInDefaultProject_RejectsInvalidYAML() {
	_, err := placeInDefaultProject([]byte("resource_type: flow\n  bad: [\n"))

	suite.Error(err)
}

// A project-scoped resource whose projectId is empty or null goes to the default project, with the key set once.
func (suite *DefaultProjectTestSuite) TestPlaceInDefaultProject_ReplacesAnEmptyProject() {
	for name, value := range map[string]string{
		"empty": `""`, "null": "null", "tilde": "~", "no value": "",
	} {
		suite.Run(name, func() {
			bundle := "resource_type: flow\nid: flow-1\nprojectId: " + value + "\n"

			placed, err := placeInDefaultProject([]byte(bundle))

			suite.Require().NoError(err)
			suite.Equal(1, strings.Count(string(placed), projectIDField+":"))
			docs := documentsByID(suite.T(), string(placed))
			suite.Equal("01900000-0000-7000-8000-000000000002", docs["flow-1"][projectIDField])
		})
	}
}

// The shipped bundles name no project: bootstrap places their resources in the default project only where
// projects are required, and where they are optional no project exists for them to name.
func (suite *DefaultProjectTestSuite) TestShippedBundlesNameNoProject() {
	paths, err := filepath.Glob("../../../cmd/server/bootstrap/*.yaml")
	suite.Require().NoError(err)
	suite.Require().NotEmpty(paths)
	for _, path := range paths {
		content, err := os.ReadFile(filepath.Clean(path))
		suite.Require().NoError(err, path)
		for number, line := range strings.Split(string(content), "\n") {
			suite.False(strings.HasPrefix(strings.TrimSpace(line), projectIDField+":"),
				"%s:%d names a project", path, number+1)
		}
	}
}
