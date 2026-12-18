// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilityGuard, PageLoader, PageLoadingAnimation} from '@thunderid/components';
import {PROJECT_HANDLE_PARAM} from '@thunderid/configure-projects';
import {
  AdministrationModes,
  AdministrationProvider,
  RoutesProvider,
  ToastProvider,
  useCapabilitiesContext,
  type AdministrationConfig,
} from '@thunderid/contexts';
import {ProtectedRoute} from '@thunderid/react-router';
import {lazy, Suspense, type JSX} from 'react';
import {BrowserRouter, Navigate, Outlet, Route, Routes} from 'react-router';
import DefaultProjectRedirect from './components/DefaultProjectRedirect';
import RouteProjectScope from './components/RouteProjectScope';
import RouteConfig, {ROUTE_SEGMENTS} from './configs/RouteConfig';
import DashboardLayout from './layouts/DashboardLayout';
import FullScreenLayout from './layouts/FullScreenLayout';

// The Import / Export landing offers both, so either one opens it.
const IMPORT_OR_EXPORT = [
  {resource: 'import', action: 'create'},
  {resource: 'export', action: 'create'},
];

// The route-scoped providers are loaded lazily, like the pages they wrap. Importing them statically
// would put their packages in the entry graph, and since the pages are imported dynamically from the
// same package entry points, every page of those packages (and the packages they import) would then
// load before the first paint.
const AgentTypeCreateProvider = lazy(
  () => import('@thunderid/configure-agent-types/contexts/AgentTypeCreate/AgentTypeCreateProvider'),
);
const ApplicationCreateProvider = lazy(
  () => import('@thunderid/configure-applications/contexts/ApplicationCreate/ApplicationCreateProvider'),
);
const LayoutBuilderProvider = lazy(
  () => import('@thunderid/configure-design/contexts/LayoutBuilder/LayoutBuilderProvider'),
);
const ThemeBuilderProvider = lazy(
  () => import('@thunderid/configure-design/contexts/ThemeBuilder/ThemeBuilderProvider'),
);
const GroupCreateProvider = lazy(() => import('@thunderid/configure-groups/contexts/GroupCreate/GroupCreateProvider'));
const OrganizationUnitProvider = lazy(
  () => import('@thunderid/configure-organization-units/contexts/OrganizationUnitProvider'),
);
const RoleCreateProvider = lazy(() => import('@thunderid/configure-roles/contexts/RoleCreate/RoleCreateProvider'));
const RuntimeEnvironmentsProvider = lazy(
  () => import('@thunderid/configure-gateways/components/RuntimeEnvironmentsProvider'),
);
const TranslationCreateProvider = lazy(
  () => import('@thunderid/configure-translations/contexts/TranslationCreate/TranslationCreateProvider'),
);
const UserTypeCreateProvider = lazy(
  () => import('@thunderid/configure-user-types/contexts/UserTypeCreate/UserTypeCreateProvider'),
);
const ProjectsListPage = lazy(() => import('@thunderid/configure-projects/pages/ProjectsListPage'));
const ProjectCreatePage = lazy(() => import('@thunderid/configure-projects/pages/ProjectCreatePage'));
const AgentTypesListPage = lazy(() => import('@thunderid/configure-agent-types/pages/AgentTypesListPage'));
const CreateAgentTypePage = lazy(() => import('@thunderid/configure-agent-types/pages/CreateAgentTypePage'));
const ViewAgentTypePage = lazy(() => import('@thunderid/configure-agent-types/pages/ViewAgentTypePage'));
const CreateOrganizationUnitPage = lazy(
  () => import('@thunderid/configure-organization-units/pages/CreateOrganizationUnitPage'),
);
const OrganizationUnitEditPage = lazy(
  () => import('@thunderid/configure-organization-units/pages/OrganizationUnitEditPage'),
);
const OrganizationUnitsListPage = lazy(
  () => import('@thunderid/configure-organization-units/pages/OrganizationUnitsListPage'),
);
const OrganizationUnitDefaultFlowsSettings = lazy(
  () => import('@thunderid/configure-flows/components/OrganizationUnitDefaultFlowsSettings'),
);
const TranslationCreatePage = lazy(() => import('@thunderid/configure-translations/pages/TranslationCreatePage'));
const TranslationsEditPage = lazy(() =>
  import('./lib/monaco-setup').then(() => import('@thunderid/configure-translations/pages/TranslationsEditPage')),
);
const TranslationsListPage = lazy(() => import('@thunderid/configure-translations/pages/TranslationsListPage'));
const NotificationTemplatesListPage = lazy(
  () => import('@thunderid/configure-notification-templates/pages/NotificationTemplatesListPage'),
);
const NotificationTemplateEditPage = lazy(
  () => import('@thunderid/configure-notification-templates/pages/NotificationTemplateEditPage'),
);
const NotificationTemplateCreatePage = lazy(
  () => import('@thunderid/configure-notification-templates/pages/NotificationTemplateCreatePage'),
);
const UserAddPage = lazy(() => import('@thunderid/configure-users/pages/UserAddRoute'));
const UserEditPage = lazy(() => import('@thunderid/configure-users/pages/UserEditPage'));
const UsersListPage = lazy(() => import('@thunderid/configure-users/pages/UsersListPage'));
const SessionsPanel = lazy(() => import('@thunderid/configure-sessions/components/SessionsPanel'));
const ResourceServersListPage = lazy(
  () => import('@thunderid/configure-resource-servers/pages/ResourceServersListPage'),
);
const ResourceServerEditPage = lazy(() => import('@thunderid/configure-resource-servers/pages/ResourceServerEditPage'));
const CreateResourceServerPage = lazy(
  () => import('@thunderid/configure-resource-servers/pages/CreateResourceServerPage'),
);
const AuthorizationDetailTypesListPage = lazy(
  () => import('@thunderid/configure-resource-servers/pages/AuthorizationDetailTypesListPage'),
);
const AuthorizationDetailTypeEditPage = lazy(() =>
  import('./lib/monaco-setup').then(
    () => import('@thunderid/configure-resource-servers/pages/AuthorizationDetailTypeEditPage'),
  ),
);
const CreateAuthorizationDetailTypePage = lazy(() =>
  import('./lib/monaco-setup').then(
    () => import('@thunderid/configure-resource-servers/pages/CreateAuthorizationDetailTypePage'),
  ),
);

const AgentOnboardPage = lazy(() => import('@thunderid/configure-agents/pages/AgentAddRoute'));
const AgentEditPage = lazy(() =>
  import('./lib/monaco-setup').then(() => import('@thunderid/configure-agents/pages/AgentEditPage')),
);
const AgentsListPage = lazy(() => import('@thunderid/configure-agents/pages/AgentsListPage'));
const ApplicationCreatePage = lazy(() => import('@thunderid/configure-applications/pages/ApplicationCreatePage'));
const ApplicationEditPage = lazy(() =>
  import('./lib/monaco-setup').then(() => import('@thunderid/configure-applications/pages/ApplicationEditPage')),
);
const ApplicationsListPage = lazy(() => import('@thunderid/configure-applications/pages/ApplicationsListPage'));
const ApplicationTemplateSelectPage = lazy(
  () => import('@thunderid/configure-applications/pages/ApplicationTemplateSelectPage'),
);
const DesignPage = lazy(() => import('@thunderid/configure-design/pages/DesignPage'));
const LayoutBuilderPage = lazy(() =>
  import('./lib/monaco-setup').then(() => import('@thunderid/configure-design/pages/LayoutBuilderPage')),
);
const ThemeBuilderPage = lazy(() => import('@thunderid/configure-design/pages/ThemeBuilderPage'));
const ThemeCreatePage = lazy(() => import('@thunderid/configure-design/pages/ThemeCreatePage'));
const FlowCreatePage = lazy(() => import('@thunderid/configure-flows/pages/FlowCreatePage'));
const FlowsListPage = lazy(() => import('@thunderid/configure-flows/pages/FlowsListPage'));
const CreateGroupPage = lazy(() => import('@thunderid/configure-groups/pages/CreateGroupPage'));
const GroupEditPage = lazy(() => import('@thunderid/configure-groups/pages/GroupEditPage'));
const GroupsListPage = lazy(() => import('@thunderid/configure-groups/pages/GroupsListPage'));
const OrganizationHomePage = lazy(() => import('./pages/OrganizationHomePage'));
const ProjectHomePage = lazy(() => import('./pages/ProjectHomePage'));
const ProjectPipelinePage = lazy(() => import('./pages/ProjectPipelinePage'));
const OrganizationGatewayPage = lazy(() => import('./pages/OrganizationGatewayPage'));
const OrganizationExplorerPage = lazy(() => import('./pages/OrganizationExplorerPage'));
const ExportPage = lazy(() =>
  import('./lib/monaco-setup').then(() => import('@thunderid/configure-import-export/pages/ExportPage')),
);
const ImportConfigurationSummaryPage = lazy(() =>
  import('./lib/monaco-setup').then(
    () => import('@thunderid/configure-import-export/pages/ImportConfigurationSummaryPage'),
  ),
);
const ImportConfigurationUploadPage = lazy(
  () => import('@thunderid/configure-import-export/pages/ImportConfigurationUploadPage'),
);
const ImportConfigurationValidatePage = lazy(
  () => import('@thunderid/configure-import-export/pages/ImportConfigurationValidatePage'),
);
const ImportExportPage = lazy(() => import('@thunderid/configure-import-export/pages/ImportExportPage'));
const GatewaysListPage = lazy(() => import('@thunderid/configure-gateways/pages/GatewaysListPage'));
const GatewayDetailPage = lazy(() => import('@thunderid/configure-gateways/pages/GatewayDetailPage'));
const DeployPage = lazy(() => import('@thunderid/configure-gateways/pages/DeployPage'));
const GatewayExplorerPage = lazy(() => import('@thunderid/configure-gateways/pages/GatewayExplorerPage'));
const GatewayValuesPage = lazy(() => import('@thunderid/configure-gateways/pages/GatewayValuesPage'));
const ConnectionsListPage = lazy(() => import('@thunderid/configure-connections/pages/ConnectionsListPage'));
const ConnectionDetailPage = lazy(() => import('@thunderid/configure-connections/pages/ConnectionDetailPage'));
const ConnectionConfigureWizardPage = lazy(
  () => import('@thunderid/configure-connections/pages/ConnectionConfigureWizardPage'),
);
const ConnectionCreateWizardPage = lazy(
  () => import('@thunderid/configure-connections/pages/ConnectionCreateWizardPage'),
);
const FlowBuilderPage = lazy(() => import('@thunderid/configure-flows/pages/FlowBuilderPage'));
const CreateRolePage = lazy(() => import('@thunderid/configure-roles/pages/CreateRolePage'));
const RoleEditPage = lazy(() => import('@thunderid/configure-roles/pages/RoleEditPage'));
const RolesListPage = lazy(() => import('@thunderid/configure-roles/pages/RolesListPage'));
const SettingsPage = lazy(() => import('@thunderid/configure-settings/pages/SettingsPage'));
const TrustedIssuerDetailPage = lazy(() => import('@thunderid/configure-connections/pages/TrustedIssuerDetailPage'));
const VerifiablePresentationsListPage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiablePresentationsListPage'),
);
const VerifiablePresentationCreatePage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiablePresentationCreatePage'),
);
const VerifiablePresentationEditPage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiablePresentationEditPage'),
);
const VerifiableCredentialsListPage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiableCredentialsListPage'),
);
const VerifiableCredentialCreatePage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiableCredentialCreatePage'),
);
const VerifiableCredentialEditPage = lazy(
  () => import('@thunderid/configure-verifiable-credentials/pages/VerifiableCredentialEditPage'),
);
const CreateUserTypePage = lazy(() => import('@thunderid/configure-user-types/pages/CreateUserTypePage'));
const UserTypesListPage = lazy(() => import('@thunderid/configure-user-types/pages/UserTypesListPage'));
const ViewUserTypePage = lazy(() => import('@thunderid/configure-user-types/pages/ViewUserTypePage'));

/**
 * The control plane executes no flows: it holds configuration and deploys it to gateways, which
 * run the flows. Every administration operation therefore calls the management API directly.
 */
const CONTROL_PLANE_ADMINISTRATION: AdministrationConfig = {mode: AdministrationModes.NATIVE};

/**
 * The pages in the dashboard frame that work in a project. They are mounted under a project's path, where
 * they work in that project, and at the root, where they work at the organization level.
 */
function projectDashboardRoutes(createInProjectsOnly: boolean): JSX.Element {
  return (
    <>
      <Route
        path={ROUTE_SEGMENTS.applications}
        element={<ApplicationsListPage createInProjectsOnly={createInProjectsOnly} />}
      />
      {/* An application's client ID and endpoints differ in each environment it is deployed to. */}
      <Route
        path={`${ROUTE_SEGMENTS.applications}/:applicationId`}
        element={
          <RuntimeEnvironmentsProvider>
            <ApplicationEditPage />
          </RuntimeEnvironmentsProvider>
        }
      />
      <Route path={ROUTE_SEGMENTS.agents} element={<AgentsListPage createInProjectsOnly={createInProjectsOnly} />} />
      {/* An agent's client ID and endpoints differ in each environment too. */}
      <Route
        path={`${ROUTE_SEGMENTS.agents}/:agentId`}
        element={
          <RuntimeEnvironmentsProvider>
            {/* An agent's sessions are the runtime's, which the page runs against. */}
            <AgentEditPage
              renderSessions={(agentId) => (
                <Suspense fallback={<PageLoadingAnimation />}>
                  <SessionsPanel key={agentId} filter={{agentId}} />
                </Suspense>
              )}
            />
          </RuntimeEnvironmentsProvider>
        }
      />
      <Route path={ROUTE_SEGMENTS.resourceServers} element={<ResourceServersListPage />} />
      <Route path={`${ROUTE_SEGMENTS.resourceServers}/:resourceServerId`} element={<ResourceServerEditPage />} />
      <Route
        path={ROUTE_SEGMENTS.authorizationDetailTypes}
        element={<AuthorizationDetailTypesListPage createInProjectsOnly={createInProjectsOnly} />}
      />
      <Route path={`${ROUTE_SEGMENTS.authorizationDetailTypes}/:id`} element={<AuthorizationDetailTypeEditPage />} />
      <Route path={ROUTE_SEGMENTS.roles} element={<RolesListPage />} />
      <Route path={`${ROUTE_SEGMENTS.roles}/:roleId`} element={<RoleEditPage />} />
      <Route path={ROUTE_SEGMENTS.users} element={<UsersListPage />} />
      {/* A user's sessions are the runtime's, which the page runs against. */}
      <Route
        path={`${ROUTE_SEGMENTS.users}/:userId`}
        element={
          <UserEditPage
            renderSessions={(userId) => (
              // Its own boundary, so loading the panel doesn't swap the whole console for the page loader.
              <Suspense fallback={<PageLoadingAnimation />}>
                <SessionsPanel key={userId} filter={{userId}} />
              </Suspense>
            )}
          />
        }
      />
      <Route path={ROUTE_SEGMENTS.groups} element={<GroupsListPage />} />
      <Route path={`${ROUTE_SEGMENTS.groups}/:groupId`} element={<GroupEditPage />} />
      <Route path={ROUTE_SEGMENTS.flows} element={<FlowsListPage createInProjectsOnly={createInProjectsOnly} />} />
      <Route
        path={ROUTE_SEGMENTS.verifiablePresentations}
        element={<VerifiablePresentationsListPage createInProjectsOnly={createInProjectsOnly} showWalletQr />}
      />
      <Route path={`${ROUTE_SEGMENTS.verifiablePresentations}/:vpId`} element={<VerifiablePresentationEditPage />} />
      <Route
        path={ROUTE_SEGMENTS.verifiableCredentials}
        element={<VerifiableCredentialsListPage createInProjectsOnly={createInProjectsOnly} showWalletQr />}
      />
      <Route path={`${ROUTE_SEGMENTS.verifiableCredentials}/:vcId`} element={<VerifiableCredentialEditPage />} />
      <Route path={`${ROUTE_SEGMENTS.deployTargets}/:gatewayId`} element={<OrganizationGatewayPage />} />
      <Route
        path={`${ROUTE_SEGMENTS.deployTargets}/:gatewayId/values`}
        element={<OrganizationGatewayPage section="values" />}
      />
      <Route
        path={`${ROUTE_SEGMENTS.deployTargets}/:gatewayId/endpoints`}
        element={<OrganizationGatewayPage section="endpoints" />}
      />
      <Route
        path={`${ROUTE_SEGMENTS.deployTargets}/:gatewayId/history`}
        element={<OrganizationGatewayPage section="history" />}
      />
    </>
  );
}

/**
 * The pages with a frame of their own (create wizards, builders and the deploy pages) that work in a
 * project, mounted the same two ways as {@link projectDashboardRoutes}.
 */
function projectFullScreenRoutes(createInProjectsOnly: boolean): JSX.Element {
  return (
    <>
      {/* Organization units keep their tree state across navigation in OrganizationUnitProvider. */}
      <Route path={ROUTE_SEGMENTS.organizationUnits} element={<OrganizationUnitProvider />}>
        <Route element={<DashboardLayout />}>
          <Route index element={<OrganizationUnitsListPage createInProjectsOnly={createInProjectsOnly} />} />
          <Route
            path=":id"
            element={
              <OrganizationUnitEditPage
                renderDefaultFlowsSettings={(props) => <OrganizationUnitDefaultFlowsSettings {...props} />}
              />
            }
          />
        </Route>
        <Route path="create" element={<FullScreenLayout />}>
          <Route
            index
            element={
              <CapabilityGuard resource="ou" action="create">
                <CreateOrganizationUnitPage createInProjectsOnly={createInProjectsOnly} />
              </CapabilityGuard>
            }
          />
        </Route>
      </Route>
      <Route
        path={`${ROUTE_SEGMENTS.groups}/create`}
        element={
          <GroupCreateProvider>
            <FullScreenLayout />
          </GroupCreateProvider>
        }
      >
        <Route
          index
          element={
            <CapabilityGuard resource="group" action="create">
              <CreateGroupPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route
        path={`${ROUTE_SEGMENTS.roles}/create`}
        element={
          <RoleCreateProvider>
            <FullScreenLayout />
          </RoleCreateProvider>
        }
      >
        <Route
          index
          element={
            <CapabilityGuard resource="role" action="create">
              <CreateRolePage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.users}/add`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="user" action="create">
              <UserAddPage />
            </CapabilityGuard>
          }
        />
      </Route>
      {/* In a project, an export holds only the project's own resources, and an import gives each resource the project. */}
      <Route path={ROUTE_SEGMENTS.importExport} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard anyOf={IMPORT_OR_EXPORT}>
              <ImportExportPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={ROUTE_SEGMENTS.export} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="export" action="create">
              <ExportPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={ROUTE_SEGMENTS.importConfiguration} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="import" action="create">
              <ImportConfigurationUploadPage />
            </CapabilityGuard>
          }
        />
        <Route
          path="validate"
          element={
            <CapabilityGuard resource="import" action="create">
              <ImportConfigurationValidatePage />
            </CapabilityGuard>
          }
        />
        <Route
          path="summary"
          element={
            <CapabilityGuard resource="import" action="create">
              <ImportConfigurationSummaryPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={ROUTE_SEGMENTS.deploy} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="gateway">
              <DeployPage />
            </CapabilityGuard>
          }
        />
        <Route
          path="gateways/:gatewayId/explore"
          element={
            <CapabilityGuard resource="gateway">
              <GatewayExplorerPage />
            </CapabilityGuard>
          }
        />
        <Route
          path="gateways/:gatewayId/values"
          element={
            <CapabilityGuard resource="gateway">
              <GatewayValuesPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.deployTargets}/:gatewayId/explore`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="gateway">
              <OrganizationExplorerPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.verifiablePresentations}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="vc" action="create">
              <VerifiablePresentationCreatePage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.verifiableCredentials}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="vc" action="create">
              <VerifiableCredentialCreatePage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.authorizationDetailTypes}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="authzdetail" action="create">
              <CreateAuthorizationDetailTypePage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route
        element={
          <ApplicationCreateProvider>
            <Outlet />
          </ApplicationCreateProvider>
        }
      >
        <Route path={`${ROUTE_SEGMENTS.applications}/types`} element={<DashboardLayout />}>
          <Route
            index
            element={
              <CapabilityGuard resource="app" action="create">
                <ApplicationTemplateSelectPage createInProjectsOnly={createInProjectsOnly} />
              </CapabilityGuard>
            }
          />
        </Route>
        <Route path={`${ROUTE_SEGMENTS.applications}/create`} element={<FullScreenLayout />}>
          <Route
            index
            element={
              <CapabilityGuard resource="app" action="create">
                <ApplicationCreatePage createInProjectsOnly={createInProjectsOnly} />
              </CapabilityGuard>
            }
          />
        </Route>
      </Route>
      <Route path={`${ROUTE_SEGMENTS.agents}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="agent" action="create">
              <AgentOnboardPage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.resourceServers}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="rs" action="create">
              <CreateResourceServerPage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.flows}/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="flow" action="create">
              <FlowCreatePage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.flows}/:flowId`} element={<DashboardLayout collapseSidebar fitPage />}>
        <Route index element={<FlowBuilderPage />} />
      </Route>
      <Route path={ROUTE_SEGMENTS.design} element={<DashboardLayout />}>
        <Route index element={<DesignPage />} />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.design}/themes/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="design" action="create">
              <ThemeCreatePage />
            </CapabilityGuard>
          }
        />
      </Route>
      <Route
        path={`${ROUTE_SEGMENTS.design}/themes/:themeId`}
        element={
          <ThemeBuilderProvider>
            <DashboardLayout fitPage />
          </ThemeBuilderProvider>
        }
      >
        <Route index element={<ThemeBuilderPage />} />
      </Route>
      <Route
        path={`${ROUTE_SEGMENTS.design}/layouts/:layoutId`}
        element={
          <LayoutBuilderProvider>
            <DashboardLayout fitPage />
          </LayoutBuilderProvider>
        }
      >
        <Route index element={<LayoutBuilderPage />} />
      </Route>
      <Route path={ROUTE_SEGMENTS.notificationTemplates} element={<DashboardLayout />}>
        <Route index element={<Navigate to="email" replace />} />
        <Route
          path=":channel"
          element={<NotificationTemplatesListPage createInProjectsOnly={createInProjectsOnly} />}
        />
        <Route path=":channel/:id" element={<NotificationTemplateEditPage />} />
      </Route>
      <Route path={`${ROUTE_SEGMENTS.notificationTemplates}/:channel/create`} element={<FullScreenLayout />}>
        <Route
          index
          element={
            <CapabilityGuard resource="notificationtemplate" action="create">
              <NotificationTemplateCreatePage createInProjectsOnly={createInProjectsOnly} />
            </CapabilityGuard>
          }
        />
      </Route>
    </>
  );
}

/**
 * The console the control plane serves: everything the console offers, plus the gateways the
 * configuration is deployed to.
 */
export default function App(): JSX.Element {
  // A deployment that requires projects creates project-scoped resources only inside a project, and opens
  // in the default project.
  const projectsRequired = Boolean(useCapabilitiesContext().projectsRequired);

  return (
    <BrowserRouter basename={import.meta.env.BASE_URL}>
      <RoutesProvider paths={RouteConfig}>
        <AdministrationProvider administration={CONTROL_PLANE_ADMINISTRATION}>
          <ToastProvider>
            <Suspense fallback={<PageLoader />}>
              <Routes>
                <Route
                  path="/"
                  element={
                    <ProtectedRoute>
                      <DashboardLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route index element={<DefaultProjectRedirect />} />
                  <Route path={ROUTE_SEGMENTS.home} element={<OrganizationHomePage />} />
                  <Route path={ROUTE_SEGMENTS.userTypes} element={<UserTypesListPage />} />
                  <Route path={`${ROUTE_SEGMENTS.userTypes}/:id`} element={<ViewUserTypePage />} />
                  <Route path={ROUTE_SEGMENTS.agentTypes} element={<AgentTypesListPage />} />
                  <Route path={`${ROUTE_SEGMENTS.agentTypes}/:id`} element={<ViewAgentTypePage />} />
                  <Route path={ROUTE_SEGMENTS.connections} element={<ConnectionsListPage />} />
                  <Route path={`${ROUTE_SEGMENTS.connections}/:type`} element={<ConnectionDetailPage />} />
                  <Route path={`${ROUTE_SEGMENTS.connections}/:type/:id`} element={<ConnectionDetailPage />} />
                  <Route
                    path={ROUTE_SEGMENTS.trustedIssuers}
                    element={<Navigate to={RouteConfig.connections.list()} replace />}
                  />
                  <Route path={`${ROUTE_SEGMENTS.trustedIssuers}/:id`} element={<TrustedIssuerDetailPage />} />
                  {projectDashboardRoutes(projectsRequired)}
                  <Route path={ROUTE_SEGMENTS.settings} element={<SettingsPage />} />
                  <Route path={ROUTE_SEGMENTS.projects} element={<ProjectsListPage />} />
                  <Route path={ROUTE_SEGMENTS.gateways} element={<GatewaysListPage />} />
                  <Route path={`${ROUTE_SEGMENTS.gateways}/:gatewayId`} element={<GatewayDetailPage />} />
                </Route>
                {/* A project's pages: the project is named by its handle, so a link opens the console in it. */}
                <Route
                  path={`/${ROUTE_SEGMENTS.project}/:${PROJECT_HANDLE_PARAM}`}
                  element={
                    <ProtectedRoute>
                      <RouteProjectScope />
                    </ProtectedRoute>
                  }
                >
                  <Route element={<DashboardLayout />}>
                    <Route index element={<ProjectHomePage />} />
                    <Route path="pipeline" element={<ProjectPipelinePage />} />
                    {projectDashboardRoutes(projectsRequired)}
                  </Route>
                  {projectFullScreenRoutes(projectsRequired)}
                </Route>
                <Route
                  element={
                    <ProtectedRoute>
                      <Outlet />
                    </ProtectedRoute>
                  }
                >
                  {projectFullScreenRoutes(projectsRequired)}
                </Route>
                <Route
                  path={RouteConfig.projects.create()}
                  element={
                    <ProtectedRoute>
                      <FullScreenLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="project" action="create">
                        <ProjectCreatePage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.userTypes.create()}
                  element={
                    <ProtectedRoute>
                      <UserTypeCreateProvider>
                        <FullScreenLayout />
                      </UserTypeCreateProvider>
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="usertype" action="create">
                        <CreateUserTypePage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.agentTypes.create()}
                  element={
                    <ProtectedRoute>
                      <AgentTypeCreateProvider>
                        <FullScreenLayout />
                      </AgentTypeCreateProvider>
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="agenttype" action="create">
                        <CreateAgentTypePage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.connections.create()}
                  element={
                    <ProtectedRoute>
                      <FullScreenLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="connection" action="create">
                        <ConnectionCreateWizardPage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={`/${ROUTE_SEGMENTS.connections}/:type/configure`}
                  element={
                    <ProtectedRoute>
                      <FullScreenLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="connection" action="create">
                        <ConnectionConfigureWizardPage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.importConfiguration.upload()}
                  element={
                    <ProtectedRoute>
                      <FullScreenLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="import" action="create">
                        <ImportConfigurationUploadPage />
                      </CapabilityGuard>
                    }
                  />
                  <Route
                    path="validate"
                    element={
                      <CapabilityGuard resource="import" action="create">
                        <ImportConfigurationValidatePage />
                      </CapabilityGuard>
                    }
                  />
                  <Route
                    path="summary"
                    element={
                      <CapabilityGuard resource="import" action="create">
                        <ImportConfigurationSummaryPage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.translations.create()}
                  element={
                    <ProtectedRoute>
                      <TranslationCreateProvider>
                        <FullScreenLayout />
                      </TranslationCreateProvider>
                    </ProtectedRoute>
                  }
                >
                  <Route
                    index
                    element={
                      <CapabilityGuard resource="i18n" action="create">
                        <TranslationCreatePage />
                      </CapabilityGuard>
                    }
                  />
                </Route>
                <Route
                  path={RouteConfig.translations.list()}
                  element={
                    <ProtectedRoute>
                      <DashboardLayout />
                    </ProtectedRoute>
                  }
                >
                  <Route index element={<TranslationsListPage />} />
                  <Route path=":language" element={<TranslationsEditPage />} />
                </Route>
              </Routes>
            </Suspense>
          </ToastProvider>
        </AdministrationProvider>
      </RoutesProvider>
    </BrowserRouter>
  );
}
