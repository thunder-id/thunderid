// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"fmt"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// ouProjectReader reads the project of an organization unit. The OU service satisfies it.
type ouProjectReader interface {
	GetOrganizationUnitProjectID(ctx context.Context, id string) (string, *tidcommon.ServiceError)
	GetSystemOUID(ctx context.Context) (string, *tidcommon.ServiceError)
}

// OUResolver implements openid4vc.OUProjectResolver over the OU service.
type OUResolver struct {
	ous ouProjectReader
	// notFoundCode is the code the OU service returns for an organization unit it does not hold.
	notFoundCode string
}

// NewOUResolver returns the openid4vc.OUProjectResolver of an OU service. notFoundCode is the error
// code of an organization unit that does not exist, which belongs to no project.
func NewOUResolver(ous ouProjectReader, notFoundCode string) *OUResolver {
	return &OUResolver{ous: ous, notFoundCode: notFoundCode}
}

// ProjectOfOU returns the project of an organization unit, or empty when it belongs to none or does not
// exist.
func (r *OUResolver) ProjectOfOU(ctx context.Context, ouID string) (string, error) {
	projectID, svcErr := r.ous.GetOrganizationUnitProjectID(ctx, ouID)
	if svcErr == nil {
		return projectID, nil
	}
	if r.notFoundCode != "" && svcErr.Code == r.notFoundCode {
		return "", nil
	}
	return "", fmt.Errorf("read the project of organization unit %s: %s", ouID, svcErr.Code)
}

// OUInProject reports whether an organization unit is one the project includes: the system organization unit,
// which every project includes, or one that belongs to the project. This is the rule the Control Plane applies
// when it places a resource in a project. An organization unit that does not exist is in no project.
func (r *OUResolver) OUInProject(ctx context.Context, ouID, projectID string) (bool, error) {
	ouProject, err := r.ProjectOfOU(ctx, ouID)
	if err != nil {
		return false, err
	}
	if ouProject != "" && ouProject == projectID {
		return true, nil
	}
	// Only now is the system organization unit read: most organization units are decided above.
	systemOUID, svcErr := r.ous.GetSystemOUID(ctx)
	if svcErr != nil {
		return false, fmt.Errorf("read the system organization unit: %s", svcErr.Code)
	}
	return ouID != "" && ouID == systemOUID, nil
}
