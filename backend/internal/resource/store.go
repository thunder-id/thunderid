// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// resourceStoreInterface defines the interface for resource store operations.
type resourceStoreInterface interface {
	// Resource Server operations
	CreateResourceServer(ctx context.Context, id string, rs providers.ResourceServer) error
	GetResourceServer(ctx context.Context, id string) (providers.ResourceServer, error)
	// GetResourceServersByIDs retrieves the resource servers with the given IDs in one read. An ID naming no
	// resource server is left out.
	GetResourceServersByIDs(ctx context.Context, ids []string) ([]providers.ResourceServer, error)
	GetResourceServerList(ctx context.Context, limit, offset int) ([]providers.ResourceServer, error)
	GetResourceServerListCount(ctx context.Context) (int, error)
	GetResourceServerListOutsideProjects(ctx context.Context, limit, offset int) ([]providers.ResourceServer, error)
	GetResourceServerListCountOutsideProjects(ctx context.Context) (int, error)
	GetResourceServerListByOUID(ctx context.Context, ouID string, limit, offset int) ([]providers.ResourceServer, error)
	GetResourceServerListCountByOUID(ctx context.Context, ouID string) (int, error)
	GetResourceServerListByProject(
		ctx context.Context, projectID, ouID string, limit, offset int,
	) ([]providers.ResourceServer, error)
	GetResourceServerListCountByProject(ctx context.Context, projectID, ouID string) (int, error)
	UpdateResourceServer(ctx context.Context, id string, rs providers.ResourceServer) error
	DeleteResourceServer(ctx context.Context, id string) error
	CheckResourceServerNameExists(ctx context.Context, name string) (bool, error)
	CheckResourceServerIdentifierExists(ctx context.Context, identifier string) (bool, error)
	GetResourceServerByIdentifier(ctx context.Context, identifier string) (providers.ResourceServer, error)
	CheckResourceServerHasDependencies(ctx context.Context, resServerID string) (bool, error)
	IsResourceServerDeclarative(id string) bool

	// Resource operations
	CreateResource(ctx context.Context, uuid string, resServerID string, parentID *string, res providers.Resource) error
	GetResource(ctx context.Context, id string, resServerID string) (providers.Resource, error)
	GetResourceList(ctx context.Context, resServerID string, limit, offset int) ([]providers.Resource, error)
	GetResourceListByParent(
		ctx context.Context, resServerID string, parentID *string, limit, offset int,
	) ([]providers.Resource, error)
	GetResourceListCount(ctx context.Context, resServerID string) (int, error)
	GetDeclaredPermissions(ctx context.Context, resServerID string, roots []string, delimiter string) ([]string, error)
	GetActionsByPermissions(ctx context.Context, resServerID string, permissions []string) ([]providers.Action, error)
	GetResourceListCountByParent(ctx context.Context, resServerID string, parentID *string) (int, error)
	UpdateResource(ctx context.Context, id string, resServerID string, res providers.Resource) error
	UpdateResourcePermission(ctx context.Context, id string, resServerID string, permission string) error
	DeleteResource(ctx context.Context, id string, resServerID string) error
	CheckResourceHandleExists(
		ctx context.Context, resServerID string, handle string, parentID *string,
	) (bool, error)
	CheckResourceHasDependencies(ctx context.Context, resID string) (bool, error)
	CheckCircularDependency(ctx context.Context, resourceID, newParentID string) (bool, error)

	// Action operations
	CreateAction(ctx context.Context, uuid string, resServerID string, resID *string, action providers.Action) error
	GetAction(ctx context.Context, id string, resServerID string, resID *string) (providers.Action, error)
	GetActionList(
		ctx context.Context, resServerID string, resID *string, kind providers.ActionKind, limit, offset int,
	) ([]providers.Action, error)
	GetActionListCount(
		ctx context.Context, resServerID string, resID *string, kind providers.ActionKind,
	) (int, error)
	UpdateAction(ctx context.Context, id string, resServerID string, resID *string, action providers.Action) error
	UpdateActionPermission(ctx context.Context, id string, resServerID string, resID *string, permission string) error
	DeleteAction(ctx context.Context, id string, resServerID string, resID *string) error
	IsActionExist(ctx context.Context, id string, resServerID string, resID *string) (bool, error)
	CheckActionHandleExists(
		ctx context.Context, resServerID string, resID *string, handle string,
	) (bool, error)
	ValidatePermissions(ctx context.Context, resServerID string, permissions []string) ([]string, error)
}

// resourceStore is the default implementation of resourceStoreInterface.
type resourceStore struct {
	dbProvider provider.DBProviderInterface
}

// resourceServerProperties represents the JSON structure of PROPERTIES column.
type resourceServerProperties struct {
	Delimiter               string                               `json:"delimiter"`
	HierarchicalPermissions bool                                 `json:"hierarchicalPermissions,omitempty"`
	AuthorizationEngine     *providers.AuthorizationEngineConfig `json:"authorizationEngine,omitempty"`
}

// actionProperties represents the JSON structure of the ACTION.PROPERTIES column.
type actionProperties struct {
	Kind providers.ActionKind `json:"kind,omitempty"`
}

// newResourceStore creates a new instance of resourceStore.
func newResourceStore() (resourceStoreInterface, providers.Transactioner, error) {
	dbProvider := provider.GetDBProvider()
	transactioner, err := dbProvider.GetConfigDBTransactioner()
	if err != nil {
		return nil, nil, err
	}
	return &resourceStore{
		dbProvider: dbProvider,
	}, transactioner, nil
}

// scope returns the deployment id this request acts for, falling back to the configured
// identifier for a context that never passed through the edge.
func (s *resourceStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// CreateResourceServer creates a new resource server in the database.
func (s *resourceStore) CreateResourceServer(ctx context.Context, id string, rs providers.ResourceServer) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryCreateResourceServer,
			id,
			rs.OUID,
			resolveNullableString(rs.ProjectID),
			rs.Name,
			rs.Description,
			resolveNullableString(rs.Identifier),
			resolveNullableString(string(rs.Type)),
			buildPropertiesJSON(rs),
			s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to create resource server: %w", err)
		}

		return nil
	})
}

// GetResourceServer retrieves a resource server by UUID.
func (s *resourceStore) GetResourceServer(ctx context.Context, id string) (providers.ResourceServer, error) {
	var rs providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerByID, id, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server: %w", err)
		}

		if len(results) == 0 {
			return errResourceServerNotFound
		}

		rs, err = buildResourceServerFromResultRow(results[0])
		return err
	})
	return rs, err
}

// GetResourceServersByIDs retrieves the resource servers with the given IDs in one read.
func (s *resourceStore) GetResourceServersByIDs(
	ctx context.Context, ids []string,
) ([]providers.ResourceServer, error) {
	if len(ids) == 0 {
		return []providers.ResourceServer{}, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("failed to encode resource server IDs: %w", err)
	}
	var resourceServers []providers.ResourceServer
	err = s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServersByIDs, string(encoded), s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource servers by IDs: %w", err)
		}
		resourceServers = make([]providers.ResourceServer, 0, len(results))
		for _, row := range results {
			rs, err := buildResourceServerFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource server: %w", err)
			}
			resourceServers = append(resourceServers, rs)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resourceServers, nil
}

// GetResourceServerList retrieves a list of resource servers with pagination.
func (s *resourceStore) GetResourceServerList(
	ctx context.Context,
	limit, offset int,
) ([]providers.ResourceServer, error) {
	var resourceServers []providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerList, limit, offset, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server list: %w", err)
		}

		resourceServers = make([]providers.ResourceServer, 0, len(results))
		for _, row := range results {
			rs, err := buildResourceServerFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource server: %w", err)
			}
			resourceServers = append(resourceServers, rs)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resourceServers, nil
}

// GetResourceServerListCount retrieves the total count of resource servers.
func (s *resourceStore) GetResourceServerListCount(ctx context.Context) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerListCount, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server count: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// GetResourceServerListOutsideProjects retrieves the resource servers that belong to no project with pagination.
func (s *resourceStore) GetResourceServerListOutsideProjects(
	ctx context.Context, limit, offset int,
) ([]providers.ResourceServer, error) {
	var resourceServers []providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryGetResourceServerListOutsideProjects, limit, offset, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server list outside projects: %w", err)
		}

		resourceServers = make([]providers.ResourceServer, 0, len(results))
		for _, row := range results {
			rs, err := buildResourceServerFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource server: %w", err)
			}
			resourceServers = append(resourceServers, rs)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resourceServers, nil
}

// GetResourceServerListCountOutsideProjects retrieves the total count of resource servers that belong to no
// project.
func (s *resourceStore) GetResourceServerListCountOutsideProjects(ctx context.Context) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerListCountOutsideProjects, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server count outside projects: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// GetResourceServerListByOUID retrieves the resource servers owned by an organization unit with pagination.
func (s *resourceStore) GetResourceServerListByOUID(
	ctx context.Context, ouID string, limit, offset int,
) ([]providers.ResourceServer, error) {
	var resourceServers []providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryGetResourceServerListByOUID, ouID, limit, offset, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server list by organization unit: %w", err)
		}

		resourceServers = make([]providers.ResourceServer, 0, len(results))
		for _, row := range results {
			rs, err := buildResourceServerFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource server: %w", err)
			}
			resourceServers = append(resourceServers, rs)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resourceServers, nil
}

// GetResourceServerListCountByOUID retrieves the total count of resource servers owned by an organization unit.
func (s *resourceStore) GetResourceServerListCountByOUID(ctx context.Context, ouID string) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerListCountByOUID, ouID, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server count by organization unit: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// GetResourceServerListByProject retrieves the resource servers of a project with pagination, narrowed to
// the ones an organization unit owns when ouID is set.
func (s *resourceStore) GetResourceServerListByProject(
	ctx context.Context, projectID, ouID string, limit, offset int,
) ([]providers.ResourceServer, error) {
	var resourceServers []providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		if ouID == "" {
			results, err = dbClient.QueryContext(
				ctx, queryGetResourceServerListByProject, projectID, limit, offset, s.scope(ctx))
		} else {
			results, err = dbClient.QueryContext(ctx, queryGetResourceServerListByProjectAndOUID,
				projectID, ouID, limit, offset, s.scope(ctx))
		}
		if err != nil {
			return fmt.Errorf("failed to get resource server list by project: %w", err)
		}

		resourceServers = make([]providers.ResourceServer, 0, len(results))
		for _, row := range results {
			rs, err := buildResourceServerFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource server: %w", err)
			}
			resourceServers = append(resourceServers, rs)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resourceServers, nil
}

// GetResourceServerListCountByProject retrieves the total count of the resource servers of a project,
// narrowed to the ones an organization unit owns when ouID is set.
func (s *resourceStore) GetResourceServerListCountByProject(
	ctx context.Context, projectID, ouID string,
) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		if ouID == "" {
			results, err = dbClient.QueryContext(ctx, queryGetResourceServerListCountByProject, projectID, s.scope(ctx))
		} else {
			results, err = dbClient.QueryContext(ctx, queryGetResourceServerListCountByProjectAndOUID,
				projectID, ouID, s.scope(ctx))
		}
		if err != nil {
			return fmt.Errorf("failed to get resource server count by project: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// UpdateResourceServer updates a resource server.
func (s *resourceStore) UpdateResourceServer(ctx context.Context, id string, rs providers.ResourceServer) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryUpdateResourceServer,
			rs.OUID,
			resolveNullableString(rs.ProjectID),
			rs.Name,
			rs.Description,
			resolveNullableString(rs.Identifier),
			resolveNullableString(string(rs.Type)),
			buildPropertiesJSON(rs),
			id,
			s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to update resource server: %w", err)
		}

		return nil
	})
}

// DeleteResourceServer deletes a resource server.
func (s *resourceStore) DeleteResourceServer(ctx context.Context, id string) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, queryDeleteResourceServer, id, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to delete resource server: %w", err)
		}

		return nil
	})
}

// CheckResourceServerNameExists checks if a resource server name exists.
func (s *resourceStore) CheckResourceServerNameExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryCheckResourceServerNameExists, name, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to check resource server name: %w", err)
		}

		exists, err = parseBoolFromCount(results)
		return err
	})
	return exists, err
}

// CheckResourceServerIdentifierExists checks if a resource server identifier equivalent to the given one exists.
func (s *resourceStore) CheckResourceServerIdentifierExists(ctx context.Context, identifier string) (bool, error) {
	var exists bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		normalized := normalizeResourceIdentifier(identifier)
		lowered := strings.ToLower(normalized)
		results, err := dbClient.QueryContext(ctx, queryCheckResourceServerIdentifierExists,
			identifier, lowered, strings.TrimSuffix(lowered, "/"), s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to check resource server identifier: %w", err)
		}

		for _, row := range results {
			existing, ok := row["identifier"].(string)
			if !ok {
				return fmt.Errorf("identifier field is missing or invalid")
			}
			if normalizeResourceIdentifier(existing) == normalized {
				exists = true
				return nil
			}
		}
		return nil
	})
	return exists, err
}

// GetResourceServerByIdentifier retrieves a resource server by its identifier.
func (s *resourceStore) GetResourceServerByIdentifier(
	ctx context.Context,
	identifier string,
) (providers.ResourceServer, error) {
	var rs providers.ResourceServer
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceServerByIdentifier, identifier, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource server by identifier: %w", err)
		}

		if len(results) == 0 {
			return errResourceServerNotFound
		}

		rs, err = buildResourceServerFromResultRow(results[0])
		return err
	})
	return rs, err
}

// CheckResourceServerHasDependencies checks if resource server has dependencies.
func (s *resourceStore) CheckResourceServerHasDependencies(ctx context.Context, resServerID string) (bool, error) {
	var hasDeps bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryCheckResourceServerHasDependencies, resServerID, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to check dependencies: %w", err)
		}

		hasDeps, err = parseBoolFromCount(results)
		return err
	})
	return hasDeps, err
}

// IsResourceServerDeclarative checks if a resource server is declarative (immutable).
// For database store, all resource servers are mutable, so this always returns false.
func (s *resourceStore) IsResourceServerDeclarative(id string) bool {
	return false
}

// Resource Store Methods

// CreateResource creates a new resource.
func (s *resourceStore) CreateResource(
	ctx context.Context,
	uuid string,
	resServerID string,
	parentID *string,
	res providers.Resource,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryCreateResource,
			uuid,            // $1: RESOURCE_ID (UUID)
			resServerID,     // $2: RESOURCE_SERVER_ID (UUID FK)
			res.Name,        // $3: NAME
			res.Handle,      // $4: HANDLE
			res.Description, // $5: DESCRIPTION
			res.Permission,  // $6: PERMISSION
			"{}",            // $7: PROPERTIES (empty JSON).
			parentID,        // $8: PARENT_RESOURCE_ID (UUID FK or NULL)
			s.scope(ctx),    // $9: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to create resource: %w", err)
		}

		return nil
	})
}

// GetResource retrieves a resource by UUID.
func (s *resourceStore) GetResource(ctx context.Context, id string, resServerID string) (providers.Resource, error) {
	var res providers.Resource
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceByID, id, resServerID, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource: %w", err)
		}

		if len(results) == 0 {
			return errResourceNotFound
		}

		res, err = buildResourceFromResultRow(results[0])
		return err
	})
	return res, err
}

// GetResourceList retrieves all resources for a resource server.
func (s *resourceStore) GetResourceList(
	ctx context.Context, resServerID string, limit, offset int,
) ([]providers.Resource, error) {
	var resources []providers.Resource
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryGetResourceList, resServerID, limit, offset, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to get resource list: %w", err)
		}

		resources = make([]providers.Resource, 0, len(results))
		for _, row := range results {
			res, err := buildResourceFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource: %w", err)
			}
			resources = append(resources, res)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resources, nil
}

// GetResourceListByParent retrieves resources filtered by parent.
func (s *resourceStore) GetResourceListByParent(
	ctx context.Context,
	resServerID string, parentID *string, limit, offset int,
) ([]providers.Resource, error) {
	var resources []providers.Resource
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		// Treat nil parent ID as top-level resources
		if parentID == nil {
			results, err = dbClient.QueryContext(
				ctx,
				queryGetResourceListByNullParent, resServerID, limit, offset, s.scope(ctx),
			)
		} else {
			results, err = dbClient.QueryContext(
				ctx,
				queryGetResourceListByParent, resServerID, *parentID, limit, offset, s.scope(ctx),
			)
		}

		if err != nil {
			return fmt.Errorf("failed to get resource list by parent: %w", err)
		}

		resources = make([]providers.Resource, 0, len(results))
		for _, row := range results {
			res, err := buildResourceFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build resource: %w", err)
			}
			resources = append(resources, res)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return resources, nil
}

// GetResourceListCount retrieves the count of all resources.
func (s *resourceStore) GetResourceListCount(ctx context.Context, resServerID string) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryGetResourceListCount, resServerID, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to get resource count: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// GetResourceListCountByParent retrieves count of resources by parent.
func (s *resourceStore) GetResourceListCountByParent(
	ctx context.Context, resServerID string, parentID *string,
) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		// Treat nil parent ID as top-level resources
		if parentID == nil {
			results, err = dbClient.QueryContext(
				ctx, queryGetResourceListCountByNullParent, resServerID, s.scope(ctx),
			)
		} else {
			results, err = dbClient.QueryContext(
				ctx,
				queryGetResourceListCountByParent, resServerID, *parentID, s.scope(ctx))
		}

		if err != nil {
			return fmt.Errorf("failed to get resource count by parent: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// UpdateResource updates a resource.
func (s *resourceStore) UpdateResource(
	ctx context.Context,
	id string,
	resServerID string,
	res providers.Resource,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryUpdateResource,
			res.Name,        // $1: NAME
			res.Description, // $2: DESCRIPTION
			"{}",            // $3: PROPERTIES (empty JSON).
			id,              // $4: RESOURCE_ID
			resServerID,     // $5: RESOURCE_SERVER_ID (UUID FK)
			s.scope(ctx),    // $6: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to update resource: %w", err)
		}

		return nil
	})
}

// UpdateResourcePermission updates only the permission field of a resource.
func (s *resourceStore) UpdateResourcePermission(
	ctx context.Context, id string, resServerID string, permission string,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryUpdateResourcePermission,
			permission,
			id,
			resServerID,
			s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to update resource permission: %w", err)
		}
		return nil
	})
}

// DeleteResource deletes a resource.
func (s *resourceStore) DeleteResource(ctx context.Context, id string, resServerID string) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, queryDeleteResource, id, resServerID, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to delete resource: %w", err)
		}

		return nil
	})
}

// CheckResourceHandleExists checks if resource handle exists under parent.
func (s *resourceStore) CheckResourceHandleExists(
	ctx context.Context,
	resServerID string, handle string, parentID *string,
) (bool, error) {
	var exists bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		if parentID == nil {
			results, err = dbClient.QueryContext(
				ctx,
				queryCheckResourceHandleExistsUnderNullParent, resServerID, handle, s.scope(ctx),
			)
		} else {
			results, err = dbClient.QueryContext(
				ctx,
				queryCheckResourceHandleExistsUnderParent, resServerID, handle, *parentID,
				s.scope(ctx),
			)
		}

		if err != nil {
			return fmt.Errorf("failed to check resource handle: %w", err)
		}

		exists, err = parseBoolFromCount(results)
		return err
	})
	return exists, err
}

// CheckResourceHasDependencies checks if resource has dependencies.
func (s *resourceStore) CheckResourceHasDependencies(ctx context.Context, resID string) (bool, error) {
	var hasDeps bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryCheckResourceHasDependencies, resID, s.scope(ctx))
		if err != nil {
			return fmt.Errorf("failed to check dependencies: %w", err)
		}

		hasDeps, err = parseBoolFromCount(results)
		return err
	})
	return hasDeps, err
}

// CheckCircularDependency checks if setting a parent would create circular dependency.
func (s *resourceStore) CheckCircularDependency(ctx context.Context, resourceID, newParentID string) (bool, error) {
	var hasCircular bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryCheckCircularDependency, newParentID, resourceID, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to check circular dependency: %w", err)
		}

		hasCircular, err = parseBoolFromCount(results)
		return err
	})
	return hasCircular, err
}

// providers.Action Store Methods

// CreateAction creates a new action.
func (s *resourceStore) CreateAction(
	ctx context.Context,
	uuid string,
	resServerID string,
	resID *string,
	action providers.Action,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryCreateAction,
			uuid,                              // $1: ACTION_ID (UUID)
			resServerID,                       // $2: RESOURCE_SERVER_ID (UUID FK)
			resID,                             // $3: RESOURCE_ID (UUID FK or NULL)
			action.Name,                       // $4: NAME
			action.Handle,                     // $5: HANDLE
			action.Description,                // $6: DESCRIPTION
			action.Permission,                 // $7: PERMISSION
			buildActionPropertiesJSON(action), // $8: PROPERTIES (NULL when kind empty).
			s.scope(ctx),                      // $9: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to create action: %w", err)
		}

		return nil
	})
}

// GetAction retrieves an action by UUID.
// If resID is nil, retrieves action at resource server level.
// If resID is provided, retrieves action at resource level.
func (s *resourceStore) GetAction(
	ctx context.Context, id string, resServerID string, resID *string,
) (providers.Action, error) {
	var action providers.Action
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		// Single unified query handles both resource server and resource level via nullable parameter
		results, err := dbClient.QueryContext(
			ctx, queryGetActionByID, id, resServerID, resID, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to get action: %w", err)
		}

		if len(results) == 0 {
			return errActionNotFound
		}

		action, err = buildActionFromResultRow(results[0])
		return err
	})
	return action, err
}

// GetActionList retrieves actions with pagination, optionally filtered by kind.
func (s *resourceStore) GetActionList(
	ctx context.Context,
	resServerID string, resID *string, kind providers.ActionKind, limit, offset int,
) ([]providers.Action, error) {
	var actions []providers.Action
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		if kind != "" {
			results, err = dbClient.QueryContext(
				ctx, queryGetActionListByKind, resServerID, resID, limit, offset,
				string(kind), s.scope(ctx),
			)
		} else {
			results, err = dbClient.QueryContext(
				ctx, queryGetActionList, resServerID, resID, limit, offset,
				s.scope(ctx),
			)
		}
		if err != nil {
			return fmt.Errorf("failed to get action list: %w", err)
		}

		actions = make([]providers.Action, 0, len(results))
		for _, row := range results {
			action, err := buildActionFromResultRow(row)
			if err != nil {
				return fmt.Errorf("failed to build action: %w", err)
			}
			actions = append(actions, action)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return actions, nil
}

// GetActionListCount retrieves count of actions, optionally filtered by kind.
func (s *resourceStore) GetActionListCount(
	ctx context.Context, resServerID string, resID *string, kind providers.ActionKind,
) (int, error) {
	var count int
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		var results []map[string]interface{}
		var err error
		if kind != "" {
			results, err = dbClient.QueryContext(
				ctx, queryGetActionListCountByKind, resServerID, resID, string(kind), s.scope(ctx),
			)
		} else {
			results, err = dbClient.QueryContext(
				ctx, queryGetActionListCount, resServerID, resID, s.scope(ctx),
			)
		}
		if err != nil {
			return fmt.Errorf("failed to get action count: %w", err)
		}

		count, err = parseCountResult(results)
		return err
	})
	return count, err
}

// UpdateAction updates an action.
func (s *resourceStore) UpdateAction(
	ctx context.Context, id string, resServerID string, resID *string, action providers.Action,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		// Single unified query handles both levels via nullable parameter
		_, err := dbClient.ExecuteContext(
			ctx,
			queryUpdateAction,
			action.Name,                       // $1: NAME
			action.Description,                // $2: DESCRIPTION
			buildActionPropertiesJSON(action), // $3: PROPERTIES (NULL when kind empty).
			id,                                // $4: ACTION_ID
			resServerID,                       // $5: RESOURCE_SERVER_ID (UUID FK)
			resID,                             // $6: RESOURCE_ID (UUID FK or NULL)
			s.scope(ctx),                      // $7: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to update action: %w", err)
		}

		return nil
	})
}

// UpdateActionPermission updates only the permission field of an action.
func (s *resourceStore) UpdateActionPermission(
	ctx context.Context, id string, resServerID string, resID *string, permission string,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryUpdateActionPermission,
			permission,   // $1: PERMISSION
			id,           // $2: ACTION_ID
			resServerID,  // $3: RESOURCE_SERVER_ID
			resID,        // $4: RESOURCE_ID (nullable)
			s.scope(ctx), // $5: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to update action permission: %w", err)
		}
		return nil
	})
}

// DeleteAction deletes an action.
func (s *resourceStore) DeleteAction(
	ctx context.Context, id string, resServerID string, resID *string,
) error {
	return s.withDBClient(func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(
			ctx,
			queryDeleteAction,
			id,           // $1: ACTION_ID
			resServerID,  // $2: RESOURCE_SERVER_ID (UUID FK)
			resID,        // $3: RESOURCE_ID (UUID FK or NULL)
			s.scope(ctx), // $4: DEPLOYMENT_ID
		)
		if err != nil {
			return fmt.Errorf("failed to delete action: %w", err)
		}

		return nil
	})
}

// IsActionExist checks if an action exists.
func (s *resourceStore) IsActionExist(
	ctx context.Context, id string, resServerID string, resID *string,
) (bool, error) {
	var exists bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx, queryCheckActionExists, id, resServerID, resID, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to check action existence: %w", err)
		}

		exists, err = parseBoolFromCount(results)
		return err
	})
	return exists, err
}

// CheckActionHandleExists checks if action handle exists.
func (s *resourceStore) CheckActionHandleExists(
	ctx context.Context,
	resServerID string, resID *string, handle string,
) (bool, error) {
	var exists bool
	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(
			ctx,
			queryCheckActionHandleExists, resServerID, resID, handle, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to check action handle: %w", err)
		}

		exists, err = parseBoolFromCount(results)
		return err
	})
	return exists, err
}

// GetDeclaredPermissions retrieves covered resources and their actions in a single query.
func (s *resourceStore) GetDeclaredPermissions(
	ctx context.Context, resServerID string, roots []string, delimiter string,
) ([]string, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(roots)
	if err != nil {
		return nil, fmt.Errorf("failed to encode permission roots: %w", err)
	}
	permissions := []string{}
	err = s.withDBClient(func(client provider.DBClientInterface) error {
		rows, queryErr := client.QueryContext(ctx, queryGetDeclaredPermissions,
			resServerID, s.scope(ctx), string(encoded), delimiter)
		if queryErr != nil {
			return queryErr
		}
		for _, row := range rows {
			permission, ok := row["permission"].(string)
			if !ok {
				return fmt.Errorf("permission field is missing or invalid in query result")
			}
			permissions = append(permissions, permission)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list declared permissions: %w", err)
	}
	return permissions, nil
}

// GetActionsByPermissions retrieves the actions that own the given permission strings.
func (s *resourceStore) GetActionsByPermissions(
	ctx context.Context, resServerID string, permissions []string,
) ([]providers.Action, error) {
	if len(permissions) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(permissions)
	if err != nil {
		return nil, fmt.Errorf("failed to encode permissions: %w", err)
	}
	actions := []providers.Action{}
	err = s.withDBClient(func(client provider.DBClientInterface) error {
		rows, queryErr := client.QueryContext(ctx, queryGetActionsByPermissions,
			resServerID, s.scope(ctx), string(encoded))
		if queryErr != nil {
			return queryErr
		}
		for _, row := range rows {
			action, buildErr := buildActionFromResultRow(row)
			if buildErr != nil {
				return buildErr
			}
			actions = append(actions, action)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get actions by permissions: %w", err)
	}
	return actions, nil
}

// ValidatePermissions validates that permissions exist for a given resource server.
// Returns array of invalid permissions (empty if all are valid).
func (s *resourceStore) ValidatePermissions(
	ctx context.Context, resServerID string, permissions []string,
) ([]string, error) {
	// Early return for empty input
	if len(permissions) == 0 {
		return []string{}, nil
	}

	var invalidPermissions []string

	err := s.withDBClient(func(dbClient provider.DBClientInterface) error {
		// Convert permissions to JSON array for json_each()
		permissionsJSON, jsonErr := json.Marshal(permissions)
		if jsonErr != nil {
			return fmt.Errorf("failed to marshal permissions to JSON: %w", jsonErr)
		}

		// Query directly returns invalid permissions
		results, err := dbClient.QueryContext(
			ctx,
			queryValidatePermissions,
			resServerID,
			s.scope(ctx),
			string(permissionsJSON),
		)
		if err != nil {
			return fmt.Errorf("failed to validate permissions: %w", err)
		}

		// Simply collect the invalid permissions returned by the query
		for _, row := range results {
			perm, ok := row["permission"].(string)
			if !ok {
				return fmt.Errorf("permission field is missing or invalid in query result")
			}
			invalidPermissions = append(invalidPermissions, perm)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return invalidPermissions, nil
}

// Helper methods

// getConfigDBClient retrieves the config database client.
func (s *resourceStore) getConfigDBClient() (provider.DBClientInterface, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get config DB client: %w", err)
	}
	return dbClient, nil
}

// withDBClient executes a function with a DB client, handling client retrieval errors.
func (s *resourceStore) withDBClient(fn func(provider.DBClientInterface) error) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}
	return fn(dbClient)
}

// resolveNullableString converts empty string to nil for database storage.
func resolveNullableString(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

// parseCountResult parses a count result from database query.
func parseCountResult(results []map[string]interface{}) (int, error) {
	if len(results) == 0 {
		return 0, fmt.Errorf("no count result returned")
	}

	countVal, ok := results[0]["total"]
	if !ok {
		countVal, ok = results[0]["count"]
		if !ok {
			return 0, fmt.Errorf("count field not found in result")
		}
	}

	switch v := countVal.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("unexpected count type: %T", countVal)
	}
}

// parseBoolFromCount parses a boolean from a count result.
func parseBoolFromCount(results []map[string]interface{}) (bool, error) {
	count, err := parseCountResult(results)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// resolveProperties extracts and sets the properties from the PROPERTIES column.
func resolveProperties(row map[string]interface{}, rs *providers.ResourceServer) {
	defer func() {
		if rs.AuthorizationEngine.Type == "" {
			rs.AuthorizationEngine.Type = providers.AuthorizationEngineTypeRBAC
		}
	}()
	if propsVal, ok := row["properties"]; ok && propsVal != nil {
		var props resourceServerProperties
		var propsBytes []byte

		switch v := propsVal.(type) {
		case string:
			propsBytes = []byte(v)
		case []byte:
			propsBytes = v
		}

		if len(propsBytes) > 0 {
			if err := json.Unmarshal(propsBytes, &props); err == nil {
				rs.Delimiter = props.Delimiter
				rs.HierarchicalPermissions = props.HierarchicalPermissions
				if props.AuthorizationEngine != nil {
					rs.AuthorizationEngine = *props.AuthorizationEngine
				}
			}
		}
	}
}

// buildPropertiesJSON builds the PROPERTIES JSON for a providers.ResourceServer.
func buildPropertiesJSON(rs providers.ResourceServer) interface{} {
	properties := resourceServerProperties{
		Delimiter:               rs.Delimiter,
		HierarchicalPermissions: rs.HierarchicalPermissions,
	}
	if rs.AuthorizationEngine.Type != "" || rs.AuthorizationEngine.Properties.PDPConnectionID != "" {
		properties.AuthorizationEngine = &rs.AuthorizationEngine
	}
	if propsJSON, err := json.Marshal(properties); err == nil {
		return propsJSON
	}
	return json.RawMessage("{}")
}

// resolveActionProperties extracts and sets the kind from the ACTION.PROPERTIES column.
func resolveActionProperties(row map[string]interface{}, a *providers.Action) {
	if propsVal, ok := row["properties"]; ok && propsVal != nil {
		var props actionProperties
		var propsBytes []byte

		switch v := propsVal.(type) {
		case string:
			propsBytes = []byte(v)
		case []byte:
			propsBytes = v
		}

		if len(propsBytes) > 0 {
			if err := json.Unmarshal(propsBytes, &props); err == nil {
				a.Kind = props.Kind
			}
		}
	}
}

// buildActionPropertiesJSON builds the PROPERTIES JSON for an Action, or NULL when kind is empty.
func buildActionPropertiesJSON(a providers.Action) interface{} {
	if a.Kind == "" {
		return nil
	}
	if propsJSON, err := json.Marshal(actionProperties{Kind: a.Kind}); err == nil {
		return propsJSON
	}
	return nil
}

// buildResourceServerFromResultRow builds a providers.ResourceServer from a database result row.
func buildResourceServerFromResultRow(row map[string]interface{}) (providers.ResourceServer, error) {
	rs := providers.ResourceServer{}

	if id, ok := row["id"].(string); ok {
		rs.ID = id
	} else {
		return rs, fmt.Errorf("id field is missing or invalid")
	}

	if ouID, ok := row["ou_id"].(string); ok {
		rs.OUID = ouID
	} else {
		return rs, fmt.Errorf("ou_id field is missing or invalid")
	}

	if projectID, ok := row["project_id"].(string); ok {
		rs.ProjectID = projectID
	}

	if name, ok := row["name"].(string); ok {
		rs.Name = name
	} else {
		return rs, fmt.Errorf("name field is missing or invalid")
	}

	if desc, ok := row["description"].(string); ok {
		rs.Description = desc
	}

	if identifier, ok := row["identifier"].(string); ok {
		rs.Identifier = identifier
	}

	if rsType, ok := row["type"].(string); ok {
		rs.Type = providers.ResourceServerType(rsType)
	}

	resolveProperties(row, &rs)

	return rs, nil
}

// buildResourceFromResultRow builds a providers.Resource from a database result row.
func buildResourceFromResultRow(row map[string]interface{}) (providers.Resource, error) {
	res := providers.Resource{}

	if id, ok := row["id"].(string); ok {
		res.ID = id
	} else {
		return res, fmt.Errorf("id field is missing or invalid")
	}

	if name, ok := row["name"].(string); ok {
		res.Name = name
	} else {
		return res, fmt.Errorf("name field is missing or invalid")
	}

	if handle, ok := row["handle"].(string); ok {
		res.Handle = handle
	} else {
		return res, fmt.Errorf("handle field is missing or invalid")
	}

	if desc, ok := row["description"].(string); ok {
		res.Description = desc
	}

	if permission, ok := row["permission"].(string); ok {
		res.Permission = permission
	}

	// PROPERTIES column exists in DB but not mapped to model (store as empty JSON)

	if parentID, ok := row["parent_resource_id"].(string); ok && parentID != "" {
		res.Parent = &parentID
	}

	return res, nil
}

// buildActionFromResultRow builds an providers.Action from a database result row.
func buildActionFromResultRow(row map[string]interface{}) (providers.Action, error) {
	action := providers.Action{}

	if id, ok := row["id"].(string); ok {
		action.ID = id
	} else {
		return action, fmt.Errorf("id field is missing or invalid")
	}

	if name, ok := row["name"].(string); ok {
		action.Name = name
	} else {
		return action, fmt.Errorf("name field is missing or invalid")
	}

	if handle, ok := row["handle"].(string); ok {
		action.Handle = handle
	} else {
		return action, fmt.Errorf("handle field is missing or invalid")
	}

	if desc, ok := row["description"].(string); ok {
		action.Description = desc
	}

	if permission, ok := row["permission"].(string); ok {
		action.Permission = permission
	}

	resolveActionProperties(row, &action)

	return action, nil
}
