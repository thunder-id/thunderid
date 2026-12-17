// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider, HiddenResourcesProvider} from '@thunderid/contexts';
import {render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import {describe, expect, it, vi} from 'vitest';
import {fakeHttp, SERVER, type Call} from '../../__tests__/fakeHttp';
import ApplyPanel from '../ApplyPanel';

let http = fakeHttp({});
vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/react')>();
  return {...actual, useThunderID: () => ({http: {request: (call: Call) => http.request(call)}})};
});

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {...actual, useConfig: () => ({...actual.useConfig(), getServerUrl: () => SERVER})};
});

const version = {version: 'hash-2', number: 2, createdAt: '2026-11-01T10:00:00Z'};
const gateway = {id: 'gw-dev', name: 'Dev', baseUrl: 'https://dev.test', isDefault: true};

/** A project's check of three changes: Orders, refused before, needs the Login flow Dev lacks. */
function projectCheck(sent: unknown[], extra: unknown[] = []): void {
  http = fakeHttp({
    'POST /gateways/gw-dev/apply': (call: Call) => {
      const data = call.data as {dryRun?: boolean};
      if (!data.dryRun) {
        sent.push(call.data);
        return {gatewayId: 'gw-dev', dryRun: false};
      }
      return {
        gatewayId: 'gw-dev',
        dryRun: true,
        diff: {
          toVersion: version.version,
          changes: [
            {
              key: 'application/app-1',
              resourceType: 'application',
              id: 'app-1',
              name: 'Orders',
              change: 'updated',
              section: 'project',
              failed: true,
              needs: ['flow/f-1'],
            },
            {
              key: 'flow/f-1',
              resourceType: 'flow',
              id: 'f-1',
              name: 'Login',
              change: 'added',
              section: 'needed',
              required: true,
            },
            {
              key: 'application/app-2',
              resourceType: 'application',
              id: 'app-2',
              name: 'Billing',
              change: 'updated',
              section: 'project',
            },
            ...extra,
          ],
        },
      };
    },
  });
}

const administrator = {
  key: 'role/r-1',
  resourceType: 'role',
  id: 'r-1',
  name: 'Administrator',
  change: 'updated',
  section: 'shared',
};
const auditors = {...administrator, key: 'role/r-2', id: 'r-2', name: 'Auditors'};

/** A project's check with Orders unchanged, so only the given changes are pending. */
function sharedCheck(sent: unknown[], pending: unknown[]): void {
  http = fakeHttp({
    'POST /gateways/gw-dev/apply': (call: Call) => {
      const data = call.data as {dryRun?: boolean};
      if (!data.dryRun) {
        sent.push(call.data);
        return {gatewayId: 'gw-dev', dryRun: false};
      }
      return {
        gatewayId: 'gw-dev',
        dryRun: true,
        diff: {
          toVersion: version.version,
          changes: [
            {
              key: 'application/app-1',
              resourceType: 'application',
              id: 'app-1',
              name: 'Orders',
              change: 'unchanged',
              section: 'project',
            },
            ...pending,
          ],
        },
      };
    },
  });
}

function renderSharedCheck(sourceName?: string): void {
  render(
    <ProjectScopeProvider project={{id: 'p-shop'}}>
      <ApplyPanel
        version={version}
        label="v2"
        gateways={[gateway]}
        gatewayId="gw-dev"
        variant="drawer"
        targetName="Dev"
        sourceName={sourceName}
        onClose={vi.fn()}
        onDeployed={vi.fn()}
      />
    </ProjectScopeProvider>,
  );
}

function replacementCheck(sent: unknown[]): void {
  http = fakeHttp({
    'POST /gateways/gw-dev/apply': (call: Call) => {
      const data = call.data as {dryRun?: boolean};
      if (!data.dryRun) {
        sent.push(call.data);
        return {gatewayId: 'gw-dev', dryRun: false};
      }
      return {
        gatewayId: 'gw-dev',
        dryRun: true,
        diff: {
          toVersion: version.version,
          changes: [
            {
              key: 'resource_server/rs-new',
              resourceType: 'resource_server',
              id: 'rs-new',
              name: 'Orders API',
              change: 'added',
              section: 'shared',
              failed: true,
              replaces: 'resource_server/rs-old',
            },
            {
              key: 'resource_server/rs-old',
              resourceType: 'resource_server',
              id: 'rs-old',
              name: 'Orders API',
              change: 'deleted',
              section: 'shared',
            },
            {
              key: 'resource_server/rs-gone',
              resourceType: 'resource_server',
              id: 'rs-gone',
              name: 'Retired API',
              change: 'deleted',
              section: 'shared',
            },
          ],
        },
      };
    },
  });
}

describe('ApplyPanel', () => {
  it("says why the missing values are locked to an admin who may not set the runtime's values", async () => {
    http = fakeHttp({
      'POST /gateways/gw-dev/apply': () => ({
        gatewayId: 'gw-dev',
        dryRun: true,
        diff: {
          toVersion: version.version,
          changes: [
            {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'added'},
          ],
        },
        missing: {variables: ['APP_ORDERS_CLIENT_ID']},
      }),
    });
    render(
      <CapabilitiesProvider
        capabilities={{
          can: (resource) => resource !== 'gatewayvariable' && resource !== 'gatewaysecret',
          isLoading: false,
        }}
      >
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </CapabilitiesProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(await within(panel).findByLabelText(/APP_ORDERS_CLIENT_ID/)).toBeDisabled();
    expect(
      within(panel).getByText(/Your account may not set this runtime's variables and secrets/),
    ).toBeInTheDocument();
  });

  it('names the dialog by its title alone, and labels the version picker', async () => {
    projectCheck([]);
    render(
      <ApplyPanel
        version={version}
        label="v2"
        gateways={[gateway]}
        gatewayId="gw-dev"
        versions={[version]}
        onVersionChange={vi.fn()}
        onClose={vi.fn()}
        onDeployed={vi.fn()}
      />,
    );

    expect(await screen.findByRole('dialog', {name: 'Deploy a version'})).toBeInTheDocument();
    expect(screen.getByRole('combobox', {name: 'Version'})).toBeInTheDocument();
  });

  it("doesn't say the deploy waits when only a refused resource's values are locked", async () => {
    projectCheck([]);
    render(
      <CapabilitiesProvider
        capabilities={{
          can: (resource) => resource !== 'gatewayvariable' && resource !== 'gatewaysecret',
          isLoading: false,
        }}
      >
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          only={['application/app-1']}
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </CapabilitiesProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    await waitFor(() => expect(within(panel).getByRole('button', {name: /^Deploy/})).toBeEnabled());
    expect(within(panel).queryByText(/this deploy waits for an admin/)).not.toBeInTheDocument();
  });

  it("retries what a project's runtime refused with what it needs, scoped to the project", async () => {
    const sent: unknown[] = [];
    projectCheck(sent);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          only={['application/app-1']}
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(await within(panel).findByRole('checkbox', {name: /Orders/})).toBeChecked();
    expect(within(panel).getByRole('checkbox', {name: /Billing/})).not.toBeChecked();
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]; project?: string; withDependencies?: boolean};
    expect([...request.selection].sort()).toEqual(['application/app-1', 'flow/f-1']);
    expect(request.project).toBe('p-shop');
    expect(request.withDependencies).toBe(false);
  });

  it("deploys a project's version with the own changes left unticked out, and what only they need", async () => {
    const sent: unknown[] = [];
    projectCheck(sent);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    const orders = await within(panel).findByRole('checkbox', {name: /Orders/});
    expect(orders).toBeChecked();
    expect(orders).toBeEnabled();
    expect(within(panel).getByRole('checkbox', {name: /Billing/})).toBeChecked();
    expect(within(panel).getByRole('checkbox', {name: /Login/})).toBeDisabled();

    await userEvent.click(orders);
    expect(within(panel).getByRole('checkbox', {name: /Login/})).not.toBeChecked();
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]; project?: string};
    expect(request.selection).toEqual(['application/app-2']);
    expect(request.project).toBe('p-shop');
  });

  it("offers a project's changes when the check refuses its defaults, and deploys what they need", async () => {
    const sent: unknown[] = [];
    const predictedFor: string[][] = [];
    http = fakeHttp({
      'POST /gateways/gw-dev/apply': (call: Call) => {
        const data = call.data as {dryRun?: boolean; selection?: string[]};
        if (!data.dryRun) {
          sent.push(call.data);
          return {gatewayId: 'gw-dev', dryRun: false};
        }
        if (data.selection) {
          if (data.selection.length > 0) predictedFor.push(data.selection);
          return {
            // A dry run imports only what it sends, so only a selection says what would be refused.
            ...(data.selection.length > 0 && {
              import: {
                results: [
                  {
                    resourceType: 'application',
                    resourceId: 'app-1',
                    status: 'failed',
                    message: 'Redirect URI is invalid',
                  },
                ],
              },
            }),
            gatewayId: 'gw-dev',
            dryRun: true,
            diff: {
              toVersion: version.version,
              changes: [
                {
                  key: 'application/app-1',
                  resourceType: 'application',
                  id: 'app-1',
                  name: 'Orders',
                  change: 'added',
                  section: 'project',
                  needs: ['flow/f-1'],
                },
                {
                  key: 'flow/f-1',
                  resourceType: 'flow',
                  id: 'f-1',
                  name: 'Login',
                  change: 'added',
                  section: 'project',
                  heldBack: true,
                },
              ],
            },
          };
        }
        return Object.assign(new Error('Request failed'), {
          response: {
            status: 400,
            data: {
              code: 'GTW-1040',
              description: {
                key: 'error.gatewayservice.project_needs_left_out.description',
                defaultValue: 'raw server words',
                params: {missing: 'flow/f-1'},
              },
            },
          },
        });
      },
    });
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    const login = await within(panel).findByRole('checkbox', {name: /Login/});
    expect(login).toBeChecked();
    expect(within(panel).queryByText(/flow\/f-1|raw server words|does not hold/)).not.toBeInTheDocument();
    expect(await within(panel).findByTestId('refused-fix-predicted')).toBeInTheDocument();
    expect([...predictedFor[0]].sort()).toEqual(['application/app-1', 'flow/f-1']);
    await userEvent.click(login);
    expect(login).toBeChecked();
    expect(login).toBeDisabled();
    await userEvent.click(within(panel).getByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]; project?: string};
    expect([...request.selection].sort()).toEqual(['application/app-1', 'flow/f-1']);
    expect(request.project).toBe('p-shop');
  });

  it('shows a refused dry run of what is ticked and blocks the deploy', async () => {
    const refusal = (code: string, missing: string): Error =>
      Object.assign(new Error('Request failed'), {
        response: {status: 400, data: {code, description: {key: 'k', defaultValue: 'raw', params: {missing}}}},
      });
    http = fakeHttp({
      'POST /gateways/gw-dev/apply': (call: Call) => {
        const data = call.data as {selection?: string[]};
        if (!data.selection) return refusal('GTW-1040', 'flow/f-1');
        if (data.selection.length > 0) return refusal('GTW-1039', 'flow/f-9');
        return {
          gatewayId: 'gw-dev',
          dryRun: true,
          diff: {
            toVersion: version.version,
            changes: [
              {
                key: 'application/app-1',
                resourceType: 'application',
                id: 'app-1',
                name: 'Orders',
                change: 'added',
                section: 'project',
              },
            ],
          },
        };
      },
    });
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(await within(panel).findByText(/Deploy those projects first/)).toBeInTheDocument();
    expect(within(panel).getByRole('checkbox', {name: /Orders/})).toBeChecked();
    expect(within(panel).getByRole('button', {name: /^Deploy/})).toBeDisabled();
    expect(within(panel).queryByRole('button', {name: /Refresh/})).not.toBeInTheDocument();
  });

  it("shows a failed listing's own error and retries the listing", async () => {
    let listings = 0;
    http = fakeHttp({
      'POST /gateways/gw-dev/apply': (call: Call) => {
        const data = call.data as {selection?: string[]};
        if (!data.selection || (data.selection.length === 0 && ++listings === 1)) {
          return Object.assign(new Error('Request failed'), {
            response: data.selection
              ? {status: 500, data: {}}
              : {status: 400, data: {code: 'GTW-1040', description: {key: 'k', defaultValue: 'raw'}}},
          });
        }
        return {
          gatewayId: 'gw-dev',
          dryRun: true,
          diff: {
            toVersion: version.version,
            changes: [
              {
                key: 'application/app-1',
                resourceType: 'application',
                id: 'app-1',
                name: 'Orders',
                change: 'added',
                section: 'project',
              },
            ],
          },
        };
      },
    });
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(await within(panel).findByText(/could not be read/)).toBeInTheDocument();
    await userEvent.click(within(panel).getByRole('button', {name: /Refresh/}));
    expect(await within(panel).findByRole('checkbox', {name: /Orders/})).toBeChecked();
  });

  it("brings along what a ticked change needs that the target lacks, in the project's own and shared sections", async () => {
    const sent: unknown[] = [];
    projectCheck(sent, [
      {
        key: 'application/app-3',
        resourceType: 'application',
        id: 'app-3',
        name: 'Console',
        change: 'added',
        section: 'project',
        needs: ['flow/f-2'],
      },
      {key: 'flow/f-2', resourceType: 'flow', id: 'f-2', name: 'Sign Out', change: 'added', section: 'project'},
      {
        key: 'user/u-1',
        resourceType: 'user',
        id: 'u-1',
        name: 'Sam',
        change: 'updated',
        section: 'shared',
        needs: ['organization_unit/ou-x'],
      },
      {
        key: 'organization_unit/ou-x',
        resourceType: 'organization_unit',
        id: 'ou-x',
        name: 'Sales',
        change: 'added',
        section: 'shared',
        heldBack: true,
      },
    ]);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    const signOut = await within(panel).findByRole('checkbox', {name: /Sign Out/});
    await userEvent.click(signOut);
    expect(signOut).toBeChecked();
    expect(signOut).toBeDisabled();
    expect(within(panel).getByRole('checkbox', {name: /Sales/})).not.toBeChecked();
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Sam/}));
    expect(within(panel).getByRole('checkbox', {name: /Sales/})).toBeChecked();
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy|anyway/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]};
    expect(request.selection).toEqual(expect.arrayContaining(['flow/f-2', 'user/u-1', 'organization_unit/ou-x']));
  });

  it('ticks the allowed origins and a translation a project relies on, but not one held back or other shared updates', async () => {
    const sent: unknown[] = [];
    projectCheck(sent, [
      {
        key: 'server_config/cors',
        resourceType: 'server_config',
        name: 'cors',
        change: 'updated',
        section: 'shared',
        carried: true,
      },
      {
        key: 'translation/de-DE',
        resourceType: 'translation',
        name: 'de-DE',
        change: 'updated',
        section: 'shared',
        carried: true,
      },
      {key: 'theme/t-1', resourceType: 'theme', id: 't-1', name: 'Brand', change: 'updated', section: 'shared'},
      {
        key: 'translation/fr-FR',
        resourceType: 'translation',
        name: 'fr-FR',
        change: 'added',
        section: 'shared',
        carried: true,
        heldBack: true,
      },
    ]);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    const cors = await within(panel).findByRole('checkbox', {name: /cors/});
    expect(cors).toBeChecked();
    expect(cors).toBeEnabled();
    expect(within(panel).getByRole('checkbox', {name: /de-DE/})).toBeChecked();
    expect(within(panel).getByRole('checkbox', {name: /Brand/})).not.toBeChecked();
    expect(within(panel).getByRole('checkbox', {name: /fr-FR/})).not.toBeChecked();

    await userEvent.click(within(panel).getByRole('checkbox', {name: /de-DE/}));
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]};
    expect(request.selection).toContain('server_config/cors');
    expect(request.selection).not.toContain('translation/de-DE');
    expect(request.selection).not.toContain('theme/t-1');
    expect(request.selection).not.toContain('translation/fr-FR');
  });

  it('leaves a hidden resource out of the changes it shows, but still deploys it', async () => {
    const sent: unknown[] = [];
    projectCheck(sent);
    render(
      <HiddenResourcesProvider hidden={{ids: {application: ['app-2']}}}>
        <ProjectScopeProvider project={{id: 'p-shop'}}>
          <ApplyPanel
            version={version}
            label="v2"
            gateways={[gateway]}
            gatewayId="gw-dev"
            onClose={vi.fn()}
            onDeployed={vi.fn()}
          />
        </ProjectScopeProvider>
      </HiddenResourcesProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(await within(panel).findByRole('checkbox', {name: /Orders/})).toBeChecked();
    expect(within(panel).queryByRole('checkbox', {name: /Billing/})).not.toBeInTheDocument();
    expect(within(panel).queryByText(/Billing/)).not.toBeInTheDocument();
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]};
    expect([...request.selection].sort()).toEqual(['application/app-1', 'application/app-2', 'flow/f-1']);
  });

  it('offers a plain deploy in the drawer when only hidden changes are ticked', async () => {
    const sent: unknown[] = [];
    projectCheck(sent);
    render(
      <HiddenResourcesProvider hidden={{ids: {application: ['app-2']}}}>
        <ProjectScopeProvider project={{id: 'p-shop'}}>
          <ApplyPanel
            version={version}
            label="v2"
            gateways={[gateway]}
            gatewayId="gw-dev"
            variant="drawer"
            targetName="Dev"
            onClose={vi.fn()}
            onDeployed={vi.fn()}
          />
        </ProjectScopeProvider>
      </HiddenResourcesProvider>,
    );

    const orders = await screen.findByRole('checkbox', {name: /Orders/});
    expect(screen.getByRole('button', {name: 'Deploy 2 changes to Dev'})).toBeInTheDocument();
    await userEvent.click(orders);
    await userEvent.click(screen.getByRole('button', {name: 'Deploy'}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]};
    expect(request.selection).toEqual(['application/app-2']);
  });

  it('asks to tick changes in the drawer when every change is unticked', async () => {
    projectCheck([]);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          variant="drawer"
          targetName="Dev"
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    await userEvent.click(await screen.findByRole('checkbox', {name: /Orders/}));
    await userEvent.click(screen.getByRole('checkbox', {name: /Billing/}));

    expect(screen.getByRole('button', {name: 'Tick changes to deploy'})).toBeDisabled();
    expect(screen.queryByTestId('deploy-changes-shared-waiting')).not.toBeInTheDocument();
  });

  it('says how to deploy shared updates when the project has no changes of its own', async () => {
    const sent: unknown[] = [];
    sharedCheck(sent, [administrator]);
    renderSharedCheck();

    expect(await screen.findByTestId('deploy-changes-shared-waiting')).toHaveTextContent(
      '1 shared resource change is waiting. Tick it below, or turn on Bring all shared updates, to deploy it.',
    );
    expect(screen.getByRole('checkbox', {name: /Administrator/})).not.toBeChecked();
    expect(screen.getByRole('button', {name: 'Tick changes to deploy'})).toBeDisabled();

    await userEvent.click(screen.getByRole('switch', {name: 'Bring all shared updates'}));
    expect(screen.queryByTestId('deploy-changes-shared-waiting')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Deploy 1 change to Dev'}));

    await waitFor(() => expect(sent).toHaveLength(1));
    expect((sent[0] as {selection: string[]}).selection).toEqual(['role/r-1']);
  });

  it('stops saying shared updates are waiting once one of them is ticked', async () => {
    sharedCheck([], [administrator, auditors]);
    renderSharedCheck();

    expect(await screen.findByTestId('deploy-changes-shared-waiting')).toHaveTextContent(
      '2 shared resource changes are waiting. Tick them below, or turn on Bring all shared updates, to deploy them.',
    );

    await userEvent.click(screen.getByRole('checkbox', {name: /Administrator/}));
    expect(screen.queryByTestId('deploy-changes-shared-waiting')).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Deploy 1 change to Dev'})).toBeEnabled();
  });

  it('says how to promote shared updates when the source holds another one back', async () => {
    sharedCheck([], [administrator, {...auditors, sourceExcluded: true}]);
    renderSharedCheck('Stage');

    expect(await screen.findByTestId('deploy-changes-shared-waiting')).toHaveTextContent(
      '1 shared resource change is waiting. Tick it below, or turn on Bring all shared updates, to promote it.',
    );
    expect(screen.getByRole('button', {name: 'Tick changes to promote'})).toBeDisabled();
  });

  it('keeps asking to tick changes when a held back shared addition is left out', async () => {
    sharedCheck([], [{...administrator, change: 'added', heldBack: true}]);
    renderSharedCheck();

    expect(await screen.findByTestId('deploy-shared-left-out')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Tick changes to deploy'})).toBeDisabled();
  });

  it("says nothing is to deploy when only another project's changes are pending", async () => {
    sharedCheck(
      [],
      [
        {
          key: 'application/app-9',
          resourceType: 'application',
          id: 'app-9',
          name: 'Payroll',
          change: 'updated',
          section: 'other',
        },
      ],
    );
    renderSharedCheck();

    expect(await screen.findByRole('button', {name: 'Nothing to deploy'})).toBeDisabled();
    expect(screen.queryByTestId('deploy-changes-shared-waiting')).not.toBeInTheDocument();
  });

  it.each([
    ['a deploy', undefined],
    ['a retry of the refused addition', ['resource_server/rs-new']],
  ])('sends, in %s, the removal of the resource an addition replaces, locked to it', async (_, only) => {
    const sent: unknown[] = [];
    replacementCheck(sent);
    render(
      <ProjectScopeProvider project={{id: 'p-shop'}}>
        <ApplyPanel
          version={version}
          label="v2"
          gateways={[gateway]}
          gatewayId="gw-dev"
          only={only}
          onClose={vi.fn()}
          onDeployed={vi.fn()}
        />
      </ProjectScopeProvider>,
    );

    const panel = await screen.findByTestId('deploy-apply-panel');
    const rows = await within(panel).findAllByRole('checkbox', {name: /Orders API/});
    expect(rows).toHaveLength(2);
    rows.forEach((row: HTMLElement) => expect(row).toBeChecked());
    expect(rows.filter((row: HTMLElement) => (row as HTMLInputElement).disabled)).toHaveLength(1);
    expect(within(panel).getByRole('checkbox', {name: /Retired API/})).not.toBeChecked();
    await userEvent.click(await within(panel).findByRole('button', {name: /^Deploy/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    const request = sent[0] as {selection: string[]};
    expect([...request.selection].sort()).toEqual(['resource_server/rs-new', 'resource_server/rs-old']);
  });
});

/** A promotion's check: Orders, which uses a value Prod lacks, and Billing, which the source holds back. */
function promotionCheck(sent: unknown[], refusal?: Error): void {
  http = fakeHttp({
    'PUT /gateways/gw-dev/variables/ORDERS_ID': {name: 'ORDERS_ID'},
    'POST /gateways/gw-dev/apply': (call: Call) => {
      const data = call.data as {dryRun?: boolean};
      if (!data.dryRun) {
        sent.push(call.data);
        return refusal ?? {gatewayId: 'gw-dev', dryRun: false};
      }
      return {
        gatewayId: 'gw-dev',
        dryRun: true,
        diff: {
          toVersion: version.version,
          changes: [
            {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'added'},
            {
              key: 'application/app-2',
              resourceType: 'application',
              id: 'app-2',
              name: 'Billing',
              change: 'added',
              sourceExcluded: true,
            },
          ],
        },
        missing: {
          variables: ['ORDERS_ID'],
          secrets: ['BILLING_SECRET'],
          references: [
            {name: 'ORDERS_ID', kind: 'variable', resourceType: 'application', resourceId: 'app-1'},
            {name: 'BILLING_SECRET', kind: 'secret', resourceType: 'application', resourceId: 'app-2'},
          ],
        },
      };
    },
  });
}

function renderPromotion(): void {
  render(
    <ApplyPanel
      version={version}
      label="v2"
      gateways={[gateway]}
      gatewayId="gw-dev"
      variant="drawer"
      targetName="Prod"
      sourceName="Stage"
      onClose={vi.fn()}
      onDeployed={vi.fn()}
    />,
  );
}

describe('ApplyPanel promoting what the source holds back', () => {
  it('neither sends a change the source holds back nor asks for the values only it uses', async () => {
    const sent: unknown[] = [];
    promotionCheck(sent);
    renderPromotion();

    const orders = await screen.findByLabelText(/ORDERS_ID/);
    expect(screen.queryByLabelText(/BILLING_SECRET/)).not.toBeInTheDocument();
    await userEvent.type(orders, 'orders-prod');
    await userEvent.click(await screen.findByRole('button', {name: /^Promote/}));

    await waitFor(() => expect(sent).toHaveLength(1));
    expect((sent[0] as {selection: string[]}).selection).toEqual(['application/app-1']);
  });
});

describe('ApplyPanel explaining a refusal', () => {
  it.each([
    [
      "a known refusal's details, naming each resource as the changes do",
      {
        code: 'GTW-1032',
        description: {
          key: 'error.gatewayservice.dependency_not_deployed.description',
          defaultValue: 'raw server words',
          params: {missing: 'role/r-1 needs application/app-1'},
        },
      },
      'Some selected resources need ones the runtime does not hold: role/r-1 needs Orders application. Tick what ' +
        'they need as well, or deploy with what these need.',
    ],
    [
      'the values a refusal names as missing',
      {
        code: 'GTW-1017',
        description: {
          key: 'error.gatewayservice.missing_values.description',
          defaultValue: 'raw server words',
          params: {missing: 'variable APP_CLIENT_ID; secret APP_SECRET'},
        },
      },
      'This runtime lacks variable APP_CLIENT_ID; secret APP_SECRET. Set what is missing on the runtime, then try ' +
        'again.',
    ],
    [
      'a known refusal without details as the catalog has it',
      {code: 'GTW-1029'},
      'Another deploy to this runtime is running. Try again once it finishes.',
    ],
    [
      'the generic line for a refusal the catalog does not know, never the server text',
      {code: 'GTW-9998', description: {key: 'unknown', defaultValue: 'Person cannot be promoted.', params: {}}},
      'The version could not be deployed.',
    ],
    [
      'the generic line for a plain error a service in between answered with',
      {error: 'only what an environment runs can be promoted'},
      'The version could not be deployed.',
    ],
  ])('shows %s', async (_, data, shown) => {
    promotionCheck([], Object.assign(new Error('Request failed'), {response: {status: 409, data}}));
    renderPromotion();

    await userEvent.type(await screen.findByLabelText(/ORDERS_ID/), 'orders-prod');
    await userEvent.click(await screen.findByRole('button', {name: /^Promote/}));

    expect(await screen.findByText(shown)).toBeInTheDocument();
    expect(
      screen.queryByText(/raw server words|Person cannot be promoted|only what an environment runs/),
    ).not.toBeInTheDocument();
  });
});
