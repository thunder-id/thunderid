// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package authzen exposes AuthZEN authorization API endpoints backed by Thunder authorization.
package authzen

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/resource"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// AuthZENServiceInterface defines AuthZEN access evaluation operations.
type AuthZENServiceInterface interface {
	// EvaluateAccess evaluates a single AuthZEN access request.
	EvaluateAccess(ctx context.Context, request AccessEvaluationRequest) (
		*AccessEvaluationResponse, *tidcommon.ServiceError)
	// EvaluateAccessBatch evaluates multiple AuthZEN access requests.
	EvaluateAccessBatch(ctx context.Context, request AccessEvaluationsRequest) (
		*AccessEvaluationsResponse, *tidcommon.ServiceError)
	// SearchActions returns the actions allowed for a subject and resource.
	SearchActions(ctx context.Context, request AccessActionSearchRequest) (
		*AccessSearchResponse, *tidcommon.ServiceError)
}

// authzenService adapts AuthZEN requests to Thunder authorization services.
type authzenService struct {
	authzService    providers.AuthorizationProvider
	entityProvider  entityprovider.EntityProviderInterface
	governance      identitygovernance.IdentityGovernanceServiceInterface
	resourceService resource.ResourceServiceInterface
	logger          *log.Logger
}

// newService creates an AuthZEN service with its dependent services.
func newService(
	authzService providers.AuthorizationProvider,
	entityProvider entityprovider.EntityProviderInterface,
	governance identitygovernance.IdentityGovernanceServiceInterface,
	resourceService resource.ResourceServiceInterface,
) AuthZENServiceInterface {
	return &authzenService{
		authzService:    authzService,
		entityProvider:  entityProvider,
		governance:      governance,
		resourceService: resourceService,
		logger:          log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AuthZENService")),
	}
}

// EvaluateAccess evaluates one AuthZEN access request against Thunder authorization.
func (s *authzenService) EvaluateAccess(ctx context.Context, request AccessEvaluationRequest) (
	*AccessEvaluationResponse, *tidcommon.ServiceError) {
	if svcErr := validateEvaluationRequest(request); svcErr != nil {
		return nil, svcErr
	}

	resolvedSubject, svcErr := s.resolveSubject(ctx, request.Subject)
	if svcErr != nil {
		return nil, svcErr
	}
	request.Subject = resolvedSubject

	hold, svcErr := s.subjectHold(ctx, request.Subject.ID)
	if svcErr != nil {
		return nil, svcErr
	}
	if hold != "" {
		return &AccessEvaluationResponse{Decision: false, Context: buildHeldSubjectContext(hold)}, nil
	}

	resourceServerID, svcErr := s.resolveResourceServerID(ctx, request.Resource.Type)
	if svcErr != nil {
		if svcErr.Code == ErrorInvalidResource.Code {
			return &AccessEvaluationResponse{
				Decision: false,
				Context:  buildEvaluationErrorContext("Resource not found"),
			}, nil
		}
		return nil, svcErr
	}

	if svcErr := s.validateAction(ctx, resourceServerID, request.Action.Name); svcErr != nil {
		if svcErr.Code == ErrorInvalidAction.Code {
			return &AccessEvaluationResponse{
				Decision: false,
				Context:  buildInvalidActionContext(request.Action.Name),
			}, nil
		}
		return nil, svcErr
	}

	groupIDs, svcErr := s.resolveGroupIDs(ctx, request.Subject.ID)
	if svcErr != nil {
		return nil, svcErr
	}

	authzResp, svcErr := s.authzService.EvaluateAccess(
		ctx, toAuthzAccessEvaluationRequest(request, groupIDs, resourceServerID))
	if svcErr != nil {
		s.logger.Error(ctx, "Authorization evaluation failed",
			log.MaskedString(log.LoggerKeyUserID, request.Subject.ID),
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	return &AccessEvaluationResponse{
		Decision: authzResp.Decision,
		Context:  buildDecisionContext(authzResp.Decision, authzResp.Context),
	}, nil
}

// EvaluateAccessBatch evaluates multiple AuthZEN access requests and preserves request order.
func (s *authzenService) EvaluateAccessBatch(ctx context.Context, request AccessEvaluationsRequest) (
	*AccessEvaluationsResponse, *tidcommon.ServiceError) {
	if len(request.Evaluations) == 0 {
		return nil, &ErrorMissingEvaluations
	}
	semantic, svcErr := resolveEvaluationsSemantic(request.Options)
	if svcErr != nil {
		return nil, svcErr
	}
	authzEvaluations := make([]providers.AccessEvaluationRequest, 0, len(request.Evaluations))
	responses := make([]AccessEvaluationResponse, len(request.Evaluations))
	authzEvaluationIndexes := make([]int, 0, len(request.Evaluations))
	groupIDsBySubject := make(map[string][]string)
	holdBySubject := make(map[string]providers.AccessRefusalReason)
	resourceServerIDsByIdentifier := make(map[string]string)
	resolvedSubjects := make(map[string]Subject)
	validActions := make(map[string]struct{})
	for i, item := range request.Evaluations {
		// Under deny_on_first_deny, an item denied before the RBAC call ends the response, so later
		// items are neither resolved nor returned.
		if semantic == evaluationsSemanticDenyOnFirstDeny && i > 0 && !queuedForRBAC(authzEvaluationIndexes, i-1) {
			break
		}
		evaluation := applyEvaluationDefaults(request, item)
		if svcErr := validateEvaluationRequest(evaluation); svcErr != nil {
			responses[i] = AccessEvaluationResponse{
				Decision: false,
				Context:  buildEvaluationErrorContext(svcErr.Error.DefaultValue),
			}
			continue
		}

		resourceServerID, ok := resourceServerIDsByIdentifier[evaluation.Resource.Type]
		if !ok {
			resolvedResourceServerID, svcErr := s.resolveResourceServerID(ctx, evaluation.Resource.Type)
			if svcErr != nil {
				if svcErr.Code == ErrorInvalidResource.Code {
					responses[i] = AccessEvaluationResponse{
						Decision: false,
						Context:  buildEvaluationErrorContext("Resource not found"),
					}
					continue
				}
				return nil, svcErr
			}
			resourceServerIDsByIdentifier[evaluation.Resource.Type] = resolvedResourceServerID
			resourceServerID = resolvedResourceServerID
		}

		subjectKey := evaluation.Subject.Type + ":" + evaluation.Subject.ID
		resolvedSubject, ok := resolvedSubjects[subjectKey]
		if !ok {
			var svcErr *tidcommon.ServiceError
			resolvedSubject, svcErr = s.resolveSubject(ctx, evaluation.Subject)
			if svcErr != nil {
				if svcErr.Code == ErrorInvalidSubject.Code {
					responses[i] = AccessEvaluationResponse{
						Decision: false,
						Context:  buildEvaluationErrorContext(svcErr.Error.DefaultValue),
					}
					continue
				}
				return nil, svcErr
			}
			resolvedSubjects[subjectKey] = resolvedSubject
		}
		evaluation.Subject = resolvedSubject

		hold, ok := holdBySubject[evaluation.Subject.ID]
		if !ok {
			var svcErr *tidcommon.ServiceError
			hold, svcErr = s.subjectHold(ctx, evaluation.Subject.ID)
			if svcErr != nil {
				return nil, svcErr
			}
			holdBySubject[evaluation.Subject.ID] = hold
		}
		if hold != "" {
			responses[i] = AccessEvaluationResponse{Decision: false, Context: buildHeldSubjectContext(hold)}
			continue
		}

		actionKey := resourceServerID + ":" + evaluation.Action.Name
		if _, ok := validActions[actionKey]; !ok {
			if svcErr := s.validateAction(ctx, resourceServerID, evaluation.Action.Name); svcErr != nil {
				if svcErr.Code == ErrorInvalidAction.Code {
					responses[i] = AccessEvaluationResponse{
						Decision: false,
						Context:  buildInvalidActionContext(evaluation.Action.Name),
					}
					continue
				}
				return nil, svcErr
			}
			validActions[actionKey] = struct{}{}
		}

		groupIDs, ok := groupIDsBySubject[evaluation.Subject.ID]
		if !ok {
			resolvedGroupIDs, svcErr := s.resolveGroupIDs(ctx, evaluation.Subject.ID)
			if svcErr != nil {
				responses[i] = AccessEvaluationResponse{
					Decision: false,
					Context:  buildEvaluationErrorContext(svcErr.Error.DefaultValue),
				}
				continue
			}
			groupIDsBySubject[evaluation.Subject.ID] = resolvedGroupIDs
			groupIDs = resolvedGroupIDs
		}
		authzEvaluations = append(
			authzEvaluations, toAuthzAccessEvaluationRequest(evaluation, groupIDs, resourceServerID))
		authzEvaluationIndexes = append(authzEvaluationIndexes, i)
	}

	if len(authzEvaluations) == 0 {
		return &AccessEvaluationsResponse{
			Evaluations: truncateAtShortCircuit(responses, semantic),
		}, nil
	}

	authzResp, svcErr := s.authzService.EvaluateAccessBatch(ctx, providers.AccessEvaluationsRequest{
		Evaluations: authzEvaluations,
	})
	if svcErr != nil {
		s.logger.Error(ctx, "Authorization batch evaluation failed",
			log.Int("evaluationCount", len(request.Evaluations)),
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	for i, evaluation := range authzResp.Evaluations {
		if i < len(authzEvaluationIndexes) {
			responses[authzEvaluationIndexes[i]] = AccessEvaluationResponse{
				Decision: evaluation.Decision,
				Context:  buildDecisionContext(evaluation.Decision, evaluation.Context),
			}
		}
	}

	return &AccessEvaluationsResponse{
		Evaluations: truncateAtShortCircuit(responses, semantic),
	}, nil
}

// resolveEvaluationsSemantic returns the batch's evaluations_semantic, execute_all when it names none.
func resolveEvaluationsSemantic(options EvaluationsOptions) (string, *tidcommon.ServiceError) {
	switch options.EvaluationsSemantic {
	case "", evaluationsSemanticExecuteAll:
		return evaluationsSemanticExecuteAll, nil
	case evaluationsSemanticDenyOnFirstDeny, evaluationsSemanticPermitOnFirstPermit:
		return options.EvaluationsSemantic, nil
	default:
		return "", &ErrorInvalidEvaluationsSemantic
	}
}

// truncateAtShortCircuit drops the decisions after the first deny (deny_on_first_deny) or the first
// permit (permit_on_first_permit). Under execute_all every decision is kept.
func truncateAtShortCircuit(responses []AccessEvaluationResponse, semantic string) []AccessEvaluationResponse {
	if semantic == evaluationsSemanticExecuteAll {
		return responses
	}
	stopOn := semantic == evaluationsSemanticPermitOnFirstPermit
	for i, response := range responses {
		if response.Decision == stopOn {
			return responses[:i+1]
		}
	}
	return responses
}

// queuedForRBAC reports whether the item at index went to the RBAC call rather than being denied before it.
func queuedForRBAC(authzEvaluationIndexes []int, index int) bool {
	return len(authzEvaluationIndexes) > 0 && authzEvaluationIndexes[len(authzEvaluationIndexes)-1] == index
}

// applyEvaluationDefaults fills the subject, action, resource and context an evaluation leaves out
// from the batch's top-level defaults. A member the evaluation does carry replaces the default whole.
func applyEvaluationDefaults(
	request AccessEvaluationsRequest, item AccessEvaluationsItem) AccessEvaluationRequest {
	evaluation := AccessEvaluationRequest{
		Subject:  request.Subject,
		Resource: request.Resource,
		Action:   request.Action,
		Context:  request.Context,
	}
	if item.Subject != nil {
		evaluation.Subject = *item.Subject
	}
	if item.Resource != nil {
		evaluation.Resource = *item.Resource
	}
	if item.Action != nil {
		evaluation.Action = *item.Action
	}
	if item.Context != nil {
		evaluation.Context = item.Context
	}
	return evaluation
}

// SearchActions returns actions the subject is authorized to perform on the resource.
func (s *authzenService) SearchActions(ctx context.Context, request AccessActionSearchRequest) (
	*AccessSearchResponse, *tidcommon.ServiceError) {
	if strings.TrimSpace(request.Subject.ID) == "" {
		return nil, &ErrorMissingSubject
	}
	if strings.TrimSpace(request.Resource.Type) == "" {
		return nil, &ErrorMissingResource
	}
	resolvedSubject, svcErr := s.resolveSubject(ctx, request.Subject)
	if svcErr != nil {
		return nil, svcErr
	}
	request.Subject = resolvedSubject

	hold, svcErr := s.subjectHold(ctx, request.Subject.ID)
	if svcErr != nil {
		return nil, svcErr
	}
	if hold != "" {
		return &AccessSearchResponse{Results: []Action{}}, nil
	}

	resourceServerID, svcErr := s.resolveResourceServerID(ctx, request.Resource.Type)
	if svcErr != nil {
		return nil, svcErr
	}

	groupIDs, svcErr := s.resolveGroupIDs(ctx, request.Subject.ID)
	if svcErr != nil {
		return nil, svcErr
	}

	actions, svcErr := s.getAllPermissionActions(ctx, resourceServerID)
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to retrieve resource server actions",
			log.String("resourceServerID", resourceServerID),
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	requestedPermissions := make([]string, 0, len(actions))
	actionByPermission := make(map[string]Action, len(actions))
	for _, action := range actions {
		if action.Permission == "" {
			continue
		}
		requestedPermissions = append(requestedPermissions, action.Permission)
		actionByPermission[action.Permission] = Action{Name: action.Permission}
	}

	authzEvaluations := make([]providers.AccessEvaluationRequest, 0, len(requestedPermissions))
	for _, permission := range requestedPermissions {
		authzEvaluations = append(authzEvaluations, providers.AccessEvaluationRequest{
			Subject: providers.Subject{
				ID:         request.Subject.ID,
				Category:   request.Subject.Type,
				GroupIDs:   groupIDs,
				Properties: request.Subject.Properties,
			},
			ResourceServer: providers.AccessEvaluationResourceServer{
				ID:         resourceServerID,
				ResourceID: request.Resource.ID,
				Properties: request.Resource.Properties,
			},
			Permission: providers.Permission{
				Name: permission,
			},
			Context: request.Context,
		})
	}

	authzResp, svcErr := s.authzService.EvaluateAccessBatch(ctx, providers.AccessEvaluationsRequest{
		Evaluations: authzEvaluations,
	})
	if svcErr != nil {
		s.logger.Error(ctx, "Authorization action search failed",
			log.MaskedString(log.LoggerKeyUserID, request.Subject.ID),
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	results := make([]Action, 0, len(authzResp.Evaluations))
	for i, evaluation := range authzResp.Evaluations {
		if evaluation.Decision && i < len(requestedPermissions) {
			if action, ok := actionByPermission[requestedPermissions[i]]; ok {
				results = append(results, action)
			}
		}
	}
	return &AccessSearchResponse{Results: results}, nil
}

// getAllPermissionActions returns unique permission-backed actions for a resource server.
func (s *authzenService) getAllPermissionActions(
	ctx context.Context,
	resourceServerID string,
) ([]providers.Action, *tidcommon.ServiceError) {
	actions := make([]providers.Action, 0)
	permissions := make(map[string]struct{})

	rsLevelActions, svcErr := s.getAllActions(ctx, resourceServerID, nil)
	if svcErr != nil {
		return nil, svcErr
	}
	actions = appendUniquePermissionActions(actions, permissions, rsLevelActions)

	resources, svcErr := s.getAllResources(ctx, resourceServerID)
	if svcErr != nil {
		return nil, svcErr
	}

	for _, res := range resources {
		resourceActions, svcErr := s.getAllActions(ctx, resourceServerID, &res.ID)
		if svcErr != nil {
			return nil, svcErr
		}
		actions = appendUniquePermissionActions(actions, permissions, resourceActions)
	}

	return actions, nil
}

// getAllActions retrieves every action page for a resource server or resource.
func (s *authzenService) getAllActions(
	ctx context.Context,
	resourceServerID string,
	resourceID *string,
) ([]providers.Action, *tidcommon.ServiceError) {
	actions := make([]providers.Action, 0)
	for offset := 0; ; {
		actionList, svcErr := s.resourceService.GetActionList(
			ctx, resourceServerID, resourceID, "", serverconst.MaxPageSize, offset)
		if svcErr != nil {
			return nil, svcErr
		}
		if actionList == nil {
			return actions, nil
		}

		actions = append(actions, actionList.Actions...)
		if !hasNextPage(actionList.TotalResults, actionList.Count, len(actionList.Actions), offset) {
			break
		}
		offset += pageSize(actionList.Count, len(actionList.Actions))
	}
	return actions, nil
}

// getAllResources retrieves every resource page for a resource server.
func (s *authzenService) getAllResources(
	ctx context.Context,
	resourceServerID string,
) ([]providers.Resource, *tidcommon.ServiceError) {
	resources := make([]providers.Resource, 0)
	for offset := 0; ; {
		resourceList, svcErr := s.resourceService.GetResourceList(
			ctx, resourceServerID, nil, serverconst.MaxPageSize, offset)
		if svcErr != nil {
			return nil, svcErr
		}
		if resourceList == nil {
			return resources, nil
		}

		resources = append(resources, resourceList.Resources...)
		if !hasNextPage(resourceList.TotalResults, resourceList.Count, len(resourceList.Resources), offset) {
			break
		}
		offset += pageSize(resourceList.Count, len(resourceList.Resources))
	}
	return resources, nil
}

// hasNextPage reports whether another page should be requested.
func hasNextPage(totalResults int, count int, itemCount int, offset int) bool {
	size := pageSize(count, itemCount)
	if size == 0 {
		return false
	}
	if totalResults <= 0 {
		return itemCount == serverconst.MaxPageSize
	}
	return offset+size < totalResults
}

// pageSize returns the response count, falling back to the actual item count.
func pageSize(count int, itemCount int) int {
	if count > 0 {
		return count
	}
	return itemCount
}

// appendUniquePermissionActions appends actions whose permissions were not already seen.
func appendUniquePermissionActions(
	actions []providers.Action,
	permissions map[string]struct{},
	newActions []providers.Action,
) []providers.Action {
	for _, action := range newActions {
		if action.Permission == "" {
			continue
		}
		if _, ok := permissions[action.Permission]; ok {
			continue
		}
		permissions[action.Permission] = struct{}{}
		actions = append(actions, action)
	}
	return actions
}

// resolveSubject verifies the subject and infers an omitted type from its entity category.
func (s *authzenService) resolveSubject(ctx context.Context, subject Subject) (Subject, *tidcommon.ServiceError) {
	if s.entityProvider == nil {
		return subject, nil
	}
<<<<<<< HEAD
	entity, err := s.entityProvider.GetEntityProfile(ctx, subject.ID)
=======
	if strings.TrimSpace(subject.Type) == "" {
		return nil
	}

	entity, err := s.entityProvider.GetEntity(ctx, subject.ID)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if err != nil {
		if err.Code == entityprovider.ErrorCodeNotImplemented {
			return subject, nil
		}
		if err.Code == entityprovider.ErrorCodeEntityNotFound {
			return Subject{}, &ErrorInvalidSubject
		}
		s.logger.Error(ctx, "Failed to validate subject",
			log.MaskedString(log.LoggerKeyUserID, subject.ID),
			log.String("error", err.Error()))
		return Subject{}, &tidcommon.InternalServerError
	}
	if entity == nil {
		return Subject{}, &ErrorInvalidSubject
	}
	if strings.TrimSpace(subject.Type) == "" {
		subject.Type = entity.Category.String()
		return subject, nil
	}
	if entity.Category.String() != subject.Type {
		return Subject{}, &ErrorInvalidSubject
	}
	return subject, nil
}

// subjectHold reports the hold governance places on the subject, suspended or expired, or empty when
// it has none. A lock is not a denial.
func (s *authzenService) subjectHold(ctx context.Context,
	subjectID string) (providers.AccessRefusalReason, *tidcommon.ServiceError) {
	hold, svcErr := s.governance.AccessHold(ctx, subjectID)
	if svcErr != nil {
		return "", &tidcommon.InternalServerError
	}
	if hold != "" {
		s.logger.Debug(ctx, "Denied access evaluation for a held subject",
			log.MaskedString(log.LoggerKeyUserID, subjectID), log.String("hold", string(hold)))
	}
	return hold, nil
}

// validateAction verifies that an action is registered on the resource server.
func (s *authzenService) validateAction(
	ctx context.Context,
	resourceServerID string,
	actionName string,
) *tidcommon.ServiceError {
	if s.resourceService == nil {
		return nil
	}

	invalidPermissions, svcErr := s.resourceService.ValidatePermissions(ctx, resourceServerID, []string{actionName})
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to validate action",
			log.String("resourceServerID", resourceServerID),
			log.String("error", svcErr.Error.DefaultValue))
		return &tidcommon.InternalServerError
	}
	if len(invalidPermissions) > 0 {
		return &ErrorInvalidAction
	}
	return nil
}

// validateEvaluationRequest validates required fields for a single access evaluation.
func validateEvaluationRequest(request AccessEvaluationRequest) *tidcommon.ServiceError {
	if strings.TrimSpace(request.Subject.ID) == "" {
		return &ErrorMissingSubject
	}
	if strings.TrimSpace(request.Resource.Type) == "" {
		return &ErrorMissingResource
	}
	if strings.TrimSpace(request.Action.Name) == "" {
		return &ErrorMissingAction
	}
	return nil
}

// resolveResourceServerID resolves a resource server identifier to its internal ID.
func (s *authzenService) resolveResourceServerID(ctx context.Context, resourceServerIdentifier string) (
	string, *tidcommon.ServiceError) {
	resourceServerIdentifier = strings.TrimSpace(resourceServerIdentifier)
	if resourceServerIdentifier == "" {
		return "", &ErrorMissingResource
	}
	if s.resourceService == nil {
		return resourceServerIdentifier, nil
	}

	resourceServer, svcErr := s.resourceService.GetResourceServerByIdentifier(ctx, resourceServerIdentifier)
	if svcErr == nil {
		return resourceServer.ID, nil
	}
	if svcErr.Code != resource.ErrorResourceServerNotFound.Code {
		s.logger.Error(ctx, "Failed to retrieve resource server by identifier",
			log.String("resourceServerIdentifier", resourceServerIdentifier),
			log.String("error", svcErr.Error.DefaultValue))
		return "", &tidcommon.InternalServerError
	}

	if svcErr.Code == resource.ErrorResourceServerNotFound.Code {
		return "", &ErrorInvalidResource
	}
	s.logger.Error(ctx, "Failed to retrieve resource server by identifier",
		log.String("resourceServerIdentifier", resourceServerIdentifier),
		log.String("error", svcErr.Error.DefaultValue))
	return "", &tidcommon.InternalServerError
}

// resolveGroupIDs returns the transitive group IDs for an entity.
func (s *authzenService) resolveGroupIDs(ctx context.Context, entityID string) ([]string, *tidcommon.ServiceError) {
	if s.entityProvider == nil {
		return []string{}, nil
	}

	groups, err := s.entityProvider.GetTransitiveEntityGroups(ctx, entityID)
	if err != nil {
		if err.Code == entityprovider.ErrorCodeNotImplemented {
			return []string{}, nil
		}
		s.logger.Error(ctx, "Failed to resolve entity groups",
			log.MaskedString(log.LoggerKeyUserID, entityID),
			log.String("error", err.Error()))
		return nil, &tidcommon.InternalServerError
	}

	groupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		if group.ID != "" && !slices.Contains(groupIDs, group.ID) {
			groupIDs = append(groupIDs, group.ID)
		}
	}
	return groupIDs, nil
}

// toAuthzAccessEvaluationRequest converts an AuthZEN request to an authorization request.
func toAuthzAccessEvaluationRequest(
	request AccessEvaluationRequest,
	groupIDs []string,
	resourceServerID string,
) providers.AccessEvaluationRequest {
	return providers.AccessEvaluationRequest{
		Subject: providers.Subject{
			Category:   request.Subject.Type,
			ID:         request.Subject.ID,
			GroupIDs:   groupIDs,
			Properties: request.Subject.Properties,
		},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         resourceServerID,
			ResourceID: request.Resource.ID,
			Properties: request.Resource.Properties,
		},
		Permission: providers.Permission{
			Name:       request.Action.Name,
			Properties: request.Action.Properties,
		},
		Context: request.Context,
	}
}

// buildDecisionContext preserves provider context, defaulting to a denial reason when absent.
func buildDecisionContext(decision bool, context map[string]interface{}) map[string]interface{} {
	if context != nil {
		return context
	}
	if decision {
		return nil
	}
	return map[string]interface{}{
		"reason": "Subject is not authorized to perform the requested action",
	}
}

// buildHeldSubjectContext returns the denial context for a subject governance holds.
func buildHeldSubjectContext(hold providers.AccessRefusalReason) map[string]interface{} {
	if hold == providers.AccessRefusalReasonExpired {
		return map[string]interface{}{
			"reason": "Subject's lifespan has ended",
		}
	}
	return map[string]interface{}{
		"reason": "Subject is suspended",
	}
}

// buildInvalidActionContext returns denial context for an action missing from the resource server.
func buildInvalidActionContext(actionName string) map[string]interface{} {
	return buildEvaluationErrorContext(
		fmt.Sprintf("Action %s is not registered on the resource server", actionName))
}

// buildEvaluationErrorContext returns a structured error context for an evaluation response.
func buildEvaluationErrorContext(message string) map[string]interface{} {
	return map[string]interface{}{
		"error": map[string]interface{}{
			"message": message,
		},
	}
}
