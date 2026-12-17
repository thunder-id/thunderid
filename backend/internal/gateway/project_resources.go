// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"net/url"

	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// projectResourceLists are, for each type of resource a project can manage, the lists of a gateway's
// management API that hold resources of that type. Each lists the resources of one project when the
// projectId query parameter names it.
var projectResourceLists = map[security.ResourceType][]string{
	security.ResourceTypeApplication:             {"/applications"},
	security.ResourceTypeAgent:                   {"/agents"},
	security.ResourceTypeResourceServer:          {"/resource-servers"},
	security.ResourceTypeAuthorizationDetailType: {"/authorization-detail-types"},
	security.ResourceTypeRole:                    {"/roles"},
	security.ResourceTypeFlow:                    {"/flows"},
	security.ResourceTypeVerifiableCredential: {"/openid4vci/credential-configurations",
		"/openid4vp/presentation-definitions"},
	security.ResourceTypeUser:   {"/users"},
	security.ResourceTypeGroup:  {"/groups"},
	security.ResourceTypeOU:     {"/organization-units"},
	security.ResourceTypeDesign: {"/design/themes", "/design/layouts"},
	security.ResourceTypeNotificationTemplate: {"/notification-templates/email/templates",
		"/notification-templates/sms/templates"},
}

// ProjectHasResources reports whether the default gateway, where the configuration is authored, holds a
// resource of one of the given types that belongs to the project. It finds the default gateway and the
// operator's token once, then lists the project's resources of each type there as the operator, asking for one,
// and stops at the first it finds. The gateway keeps no projects, so it holds a project's resources without
// checking them against it. A control plane with no default gateway registered holds none there, whether the
// call carries the operator's token or not. A default gateway that denies the operator a list is
// ErrorDefaultGatewayDeniedList.
func (r *defaultGatewayRuntime) ProjectHasResources(ctx context.Context, projectID string,
	resourceTypes []security.ResourceType) (bool, *tidcommon.ServiceError) {
	var lists []string
	for _, resourceType := range resourceTypes {
		lists = append(lists, projectResourceLists[resourceType]...)
	}
	if len(lists) == 0 {
		return false, nil
	}
	// The default gateway is found before the operator's token is asked for, so a call without one, such as
	// a management API key import that removes a managed type, still finds nothing where there is no default
	// gateway.
	gw, svcErr := r.defaultGateway(ctx)
	if svcErr != nil {
		if svcErr.Code == ErrorNoSourceGateway.Code {
			return false, nil
		}
		return false, svcErr
	}
	token, svcErr := r.operatorToken(ctx)
	if svcErr != nil {
		return false, svcErr
	}
	query := "?projectId=" + url.QueryEscape(projectID) + "&limit=1"
	for _, list := range lists {
		count, err := r.client.CountAs(ctx, gw, token, list+query)
		if err != nil {
			return false, r.failed(ctx, gw, "list", err, &ErrorDefaultGatewayDeniedList)
		}
		if count > 0 {
			r.logger.Debug(ctx, "The default gateway holds resources of the project",
				log.String("projectID", projectID), log.String("list", list))
			return true, nil
		}
	}
	return false, nil
}
