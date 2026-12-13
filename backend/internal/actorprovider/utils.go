// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package actorprovider

import (
	"context"
	"encoding/json"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// clientPropertyType is the inbound-client property holding the application type.
const clientPropertyType = "type"

// BuildApplication assembles the runtime application view read from engineCtx.Application.
// Entity-agnostic: works for any actor with an inbound-client row.
func BuildApplication(
	ctx context.Context, provider providers.ActorProvider, actorID string,
) (*providers.Application, *tidcommon.ServiceError) {
	client, svcErr := provider.GetInboundClientByID(ctx, actorID)
	if svcErr != nil {
		return nil, svcErr
	}
	if client == nil {
		return nil, &ErrorActorNotFound
	}

	entity, entityErr := provider.GetActor(ctx, actorID)
	if entityErr != nil && entityErr.Code != ErrorEntityNotFound.Code {
		return nil, &tidcommon.InternalServerError
	}

	return assembleApplication(client, entity), nil
}

// assembleApplication maps inbound-client and actor records into the application model.
func assembleApplication(
	client *providers.InboundClient, entity *providers.Entity,
) *providers.Application {
	app := &providers.Application{
		ID: client.ID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:            client.AuthFlowID,
			SignOutFlowID:         client.SignOutFlowID,
			ThemeID:               client.ThemeID,
			Assertion:             client.Assertion,
			LoginConsent:          client.LoginConsent,
			AllowedUserTypes:      client.AllowedUserTypes,
			AllowedAgentTypes:     client.AllowedAgentTypes,
			SubjectAttribute:      client.SubjectAttribute,
			PasskeyAllowedOrigins: client.PasskeyAllowedOrigins,
		},
	}

	if entity != nil {
		app.EntityCategory = entity.Category
		app.OUID = entity.OUID
	}
	if appType, ok := client.Properties[clientPropertyType].(string); ok {
		app.Type = appType
	}

	entityAttrs := readEntitySystemAttributes(entity)
	app.Name = entityDisplayName(entity, entityAttrs)
	if metadata, ok := client.Properties["metadata"].(map[string]interface{}); ok {
		app.Metadata = metadata
	}
	if logoURL, ok := client.Properties["logo_url"].(string); ok {
		app.LogoURL = logoURL
	}

	if clientID, _ := entityAttrs["clientId"].(string); clientID != "" {
		app.InboundAuthConfig = []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID: clientID,
				},
			},
		}
	}

	return app
}

// BuildApplicationMetadata composes display metadata from inbound-client properties and actor records.
func BuildApplicationMetadata(
	id string, entity *providers.Entity, props map[string]interface{},
) *ApplicationMetadata {
	meta := &ApplicationMetadata{ID: id}
	if entity != nil && len(entity.SystemAttributes) > 0 {
		var attrs map[string]interface{}
		if err := json.Unmarshal(entity.SystemAttributes, &attrs); err == nil && attrs != nil {
			if desc, ok := attrs["description"].(string); ok {
				meta.Description = desc
			}
		}
	}
	meta.Name = entityDisplayName(entity, readEntitySystemAttributes(entity))
	if props != nil {
		if v, ok := props[serverconst.LogoURLPropertyName].(string); ok {
			meta.LogoURL = v
		}
		if v, ok := props["url"].(string); ok {
			meta.URL = v
		}
		if v, ok := props["tos_uri"].(string); ok {
			meta.TosURI = v
		}
		if v, ok := props["policy_uri"].(string); ok {
			meta.PolicyURI = v
		}
	}
	return meta
}

// readEntitySystemAttributes unmarshals system attributes from an actor record.
func readEntitySystemAttributes(entity *providers.Entity) map[string]interface{} {
	if entity == nil || len(entity.SystemAttributes) == 0 {
		return map[string]interface{}{}
	}
	var attrs map[string]interface{}
	if err := json.Unmarshal(entity.SystemAttributes, &attrs); err != nil || attrs == nil {
		return map[string]interface{}{}
	}
	return attrs
}

// entityDisplayName returns the entity's display name. An agent's is the display value the actor
// provider resolved from its type's display attribute; every other category keeps its name in the
// system attributes passed in.
func entityDisplayName(entity *providers.Entity, sysAttrs map[string]interface{}) string {
	if entity != nil && entity.Category == providers.EntityCategoryAgent {
		return entity.Display
	}
	name, _ := sysAttrs["name"].(string)
	return name
}
