// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {focusManager} from '@tanstack/react-query';
import {CapabilitiesProvider, HiddenResourcesProvider} from '@thunderid/contexts';
import {act, render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import {fakeHttp, SERVER, type Call} from '../../__tests__/fakeHttp';
import DeployPage from '../DeployPage';

let http = fakeHttp({});
vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/react')>();
  return {
    ...actual,
    useThunderID: () => ({http: {request: (call: Call) => http.request(call)}, user: {sub: 'u-me', username: 'me'}}),
  };
});
vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {...actual, useConfig: () => ({...actual.useConfig(), getServerUrl: () => SERVER})};
});
const navigate = vi.fn();
const setSearchParams = vi.fn();
const asked = vi.hoisted(() => ({query: ''}));
vi.mock('react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('react-router')>();
  return {
    ...actual,
    useNavigate: () => navigate,
    useSearchParams: () => [new URLSearchParams(asked.query), setSearchParams],
  };
});

const versions = [
  {
    version: '2f2d727aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
    createdAt: '2026-10-12T13:52:47Z',
    number: 6,
    note: 'Captured automatically after a change',
    createdBy: {id: 'u-1', name: 'alice'},
  },
  {
    version: 'aade3b4bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
    createdAt: '2026-10-11T02:45:55Z',
    number: 5,
    createdBy: {id: 'u-me'},
  },
];
// The default gateway is where the configuration is authored and versions are captured from, so it is not
// deployed to and the page leaves it out; the others are the gateways it deploys to.
const gateways = [
  {id: 'gw-source', name: 'Source', baseUrl: 'https://localhost:8090', isDefault: true},
  {id: 'gw-dev', name: 'Dev', baseUrl: 'https://localhost:8096'},
  {id: 'gw-prod', name: 'Prod', baseUrl: 'https://localhost:8097'},
];
const page = (kind: string, values: unknown[]) => ({totalResults: values.length, [kind]: values});

let routes: Record<string, unknown>;

beforeEach(() => {
  navigate.mockReset();
  setSearchParams.mockReset();
  asked.query = '';
  routes = {
    'GET /gateways': gateways,
    'GET /configuration-versions': versions,
    'GET /gateways/gw-dev/applied-version': {
      gatewayId: 'gw-dev',
      appliedVersion: versions[0].version,
      previousVersion: versions[1].version,
      appliedAt: '2026-10-12T13:55:00Z',
      appliedBy: {id: 'u-2', name: 'bob'},
    },
    'GET /gateways/gw-prod/applied-version': {
      gatewayId: 'gw-prod',
      appliedVersion: versions[1].version,
      appliedAt: '2026-10-11T02:50:46Z',
    },
    [`GET /configuration-versions/${versions[0].version}`]: {
      ...versions[0],
      resources: [
        'resource_type: application\nid: a-1',
        'resource_type: application\nid: a-2',
        'resource_type: flow\nid: f-1',
      ].join('\n---\n'),
    },
    [`GET /configuration-versions/${versions[1].version}`]: {
      ...versions[1],
      resources: 'resource_type: organization_unit\nid: ou-1',
    },
    'GET /gateways/gw-dev/variables': page('variables', [
      {name: 'A', value: '1'},
      {name: 'B', value: '2'},
    ]),
    'GET /gateways/gw-dev/secrets': page('secrets', [{name: 'S', exists: true}]),
    'GET /gateways/gw-prod/variables': page('variables', []),
    'GET /gateways/gw-prod/secrets': page('secrets', []),
  };
  http = fakeHttp(routes);
});

describe('DeployPage', () => {
  it('captures every resource, or the resources chosen one by one, and shows what comes with them', async () => {
    const posts = (): Call[] =>
      http.calls.filter((call: Call) => call.method === 'POST' && call.url.endsWith('/configuration-versions'));
    routes['GET /configuration-versions/current'] = {
      version: 'current',
      resources: [
        'resource_type: application\nid: a-1\nname: Shop web',
        'resource_type: application\nid: a-2\nname: Admin portal',
        'resource_type: flow\nid: f-1\nname: Shop login',
      ].join('\n---\n'),
    };
    routes['POST /configuration-versions'] = (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun
        ? {version: 'preview', resources: 'resource_type: application\nid: a-1\n---\nresource_type: flow\nid: f-1'}
        : versions[0];
    render(<DeployPage />);

    await userEvent.click(await screen.findByTestId('capture-version'));
    await screen.findByTestId('capture-holds');
    await userEvent.click(screen.getByTestId('capture-version-submit'));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect((posts()[0].data as {selection?: unknown}).selection).toBeUndefined();

    await userEvent.click(await screen.findByTestId('capture-version'));
    await userEvent.click(within(await screen.findByTestId('capture-scope-choose')).getByRole('radio'));
    await userEvent.click(screen.getByTestId('capture-open-applications'));
    await userEvent.click(within(screen.getByTestId('capture-resource-applications/a-2')).getByRole('checkbox'));
    await userEvent.click(within(screen.getByTestId('capture-type-flows')).getByRole('checkbox', {name: 'Flows'}));
    expect(await screen.findByText('1 chosen + 1 needed = 2 in this version')).toBeInTheDocument();
    const preview = posts().find((call: Call) => (call.data as {dryRun?: boolean}).dryRun);
    expect(preview?.data).toEqual({selection: {applications: ['a-1']}, dryRun: true});

    await userEvent.click(screen.getByTestId('capture-version-submit'));
    await waitFor(() =>
      expect(posts().filter((call: Call) => !(call.data as {dryRun?: boolean}).dryRun)).toHaveLength(2),
    );
    const chosen = posts().filter((call: Call) => !(call.data as {dryRun?: boolean}).dryRun)[1];
    expect(chosen.data).toMatchObject({selection: {applications: ['a-1']}});
  });

  it('shows the versions with where each runs, and every runtime with what it runs', async () => {
    render(<DeployPage />);

    expect((await screen.findAllByText('Deploy')).length).toBeGreaterThan(0);
    const list = await screen.findByTestId('deploy-versions');
    const newest = within(list).getByTestId(`deploy-version-${versions[0].version}`);
    // Each version is a row: its name and note, marked latest when it is the newest, when it was captured and for
    // whom, the runtimes it runs on, and a deploy to any runtime.
    expect(newest).toHaveAttribute('data-latest', 'true');
    expect(within(newest).getByText('v6')).toBeInTheDocument();
    expect(within(newest).getByTestId('timestamp')).toBeInTheDocument();
    expect(within(newest).getByText('Captured automatically after a change')).toBeInTheDocument();
    expect(await within(newest).findByTestId('version-deployed-to')).toHaveTextContent('Dev');
    expect(within(newest).getByLabelText('alice')).toBeInTheDocument();
    expect(within(newest).getByRole('button', {name: 'Deploy to…'})).toBeInTheDocument();
    // The newest version is marked latest, whether or not it is kept up to date in place.
    expect(within(newest).getByText('Latest')).toBeInTheDocument();
    expect(within(newest).queryByText('Current')).not.toBeInTheDocument();
    const older = within(list).getByTestId(`deploy-version-${versions[1].version}`);
    expect(within(older).getByText('v5')).toBeInTheDocument();
    expect(within(older).getByTestId('version-deployed-to')).toHaveTextContent('Prod');
    expect(within(older).getByRole('button', {name: 'Deploy to…'})).toBeInTheDocument();
    // Recorded with no name, the signed-in user is named by the name they signed in with.
    expect(within(older).getByLabelText('me')).toBeInTheDocument();
    expect(within(older).queryByText('Latest')).not.toBeInTheDocument();

    // Versions come from the default runtime, which is named as their source and never as a runtime to deploy to.
    const source = screen.getByTestId('deploy-source');
    expect(within(source).getByText('Default runtime')).toBeInTheDocument();
    expect(within(within(source).getByTestId('deploy-source-latest')).getByText('v6')).toBeInTheDocument();
    // A version is created from the source, in its card.
    expect(within(source).getByRole('button', {name: 'Create version'})).toBeInTheDocument();
    // The versions are listed in the source's card, as what was captured from it.
    expect(within(source).getByTestId('deploy-versions')).toBe(list);

    expect(screen.queryByTestId('deploy-stage-gw-source')).not.toBeInTheDocument();
    const dev = screen.getByTestId('deploy-stage-gw-dev');
    expect(within(dev).getByText('https://localhost:8096')).toBeInTheDocument();
    expect(within(dev).getByRole('button', {name: 'Copy the URL'})).toBeInTheDocument();
    expect(within(dev).getByText('v6')).toBeInTheDocument();
    // When the version was captured and when Dev came to run it are told apart.
    expect(within(dev).getAllByTestId('timestamp')).toHaveLength(2);
    expect(within(within(dev).getByTestId('stage-deployed')).getByText('Deployed')).toBeInTheDocument();
    expect(within(within(dev).getByTestId('stage-deployed')).getByTestId('timestamp')).toBeInTheDocument();
    expect(within(within(dev).getByTestId('stage-deployed')).getByTestId('actor-name')).toHaveTextContent('bob');
    expect(within(dev).queryByText(/variables/)).not.toBeInTheDocument();
    const prod = screen.getByTestId('deploy-stage-gw-prod');
    expect(within(prod).getByText('v5')).toBeInTheDocument();
    expect(within(prod).queryByText('Behind latest')).not.toBeInTheDocument();
    expect(within(prod).getByRole('button', {name: 'Rollback'})).toBeDisabled();
    // Every runtime is on the same level: one behind the latest version says so, and takes it on its own.
    expect(within(prod).getByTestId('deploy-runtime-behind-gw-prod')).toHaveTextContent(
      'v6 is newer than what this runtime runs.',
    );
    expect(within(prod).getByRole('button', {name: 'Deploy v6'})).toBeInTheDocument();
    expect(within(dev).queryByTestId('deploy-runtime-behind-gw-dev')).not.toBeInTheDocument();
    expect(within(dev).queryByRole('button', {name: 'Deploy v6'})).not.toBeInTheDocument();
  });

  it('shows a version a runtime holds in part as partly applied, with how many resources it holds', async () => {
    routes['GET /gateways/gw-prod/applied-version'] = {
      gatewayId: 'gw-prod',
      appliedVersion: versions[1].version,
      complete: false,
      resourcesHeld: 2,
      resourcesTotal: 3,
    };
    http = fakeHttp(routes);
    render(<DeployPage />);

    const prod = await screen.findByTestId('deploy-stage-gw-prod');
    expect(await within(prod).findByTestId('stage-partial')).toHaveTextContent('partly applied: 2 of 3 resources');
    expect(within(screen.getByTestId('deploy-stage-gw-dev')).queryByTestId('stage-partial')).toBeNull();
  });

  it('keeps a version deployable while a runtime that runs it holds it only in part', async () => {
    const running = (complete: boolean) => ({
      gatewayId: 'gw-prod',
      appliedVersion: versions[0].version,
      complete,
    });
    const deployOf = async (): Promise<HTMLElement> =>
      within(await screen.findByTestId(`deploy-version-${versions[0].version}`)).getByRole('button', {
        name: 'Deploy to…',
      });

    routes['GET /gateways/gw-prod/applied-version'] = running(true);
    http = fakeHttp(routes);
    const {unmount} = render(<DeployPage />);
    await waitFor(async () => expect(await deployOf()).toBeDisabled(), {timeout: 5000});
    unmount();

    routes['GET /gateways/gw-prod/applied-version'] = running(false);
    http = fakeHttp(routes);
    render(<DeployPage />);
    await within(await screen.findByTestId('deploy-stage-gw-prod')).findByTestId('stage-partial');
    expect(await deployOf()).toBeEnabled();
    // Every gateway runs it, so the deploy opens on the one holding it in part, where it has somewhere to go.
    await userEvent.click(await deployOf());
    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(within(panel).getByRole('radio', {name: 'Prod'})).toBeChecked();
  });

  it('lists the newest versions and every deployed one, and folds the rest away', async () => {
    const many = Array.from({length: 9}, (_, i) => ({
      version: `${String(9 - i).repeat(7)}${'c'.repeat(57)}`,
      createdAt: `2026-10-0${9 - i}T10:00:00Z`,
      number: 9 - i,
    }));
    routes['GET /configuration-versions'] = many;
    routes['GET /gateways/gw-dev/applied-version'] = {gatewayId: 'gw-dev', appliedVersion: many[0].version};
    routes['GET /gateways/gw-prod/applied-version'] = {gatewayId: 'gw-prod', appliedVersion: many[8].version};
    http = fakeHttp(routes);
    render(<DeployPage />);

    const list = await screen.findByTestId('deploy-versions');
    await waitFor(() => expect(within(list).getByTestId(`deploy-version-${many[8].version}`)).toBeInTheDocument());
    // The five newest, and v1, which Prod runs.
    expect(within(list).queryByTestId(`deploy-version-${many[5].version}`)).not.toBeInTheDocument();
    await userEvent.click(within(list).getByRole('button', {name: 'Show 3 older'}));
    expect(within(list).getByTestId(`deploy-version-${many[5].version}`)).toBeInTheDocument();
    await userEvent.click(within(list).getByRole('button', {name: 'Show fewer'}));
    expect(within(list).queryByTestId(`deploy-version-${many[5].version}`)).not.toBeInTheDocument();
  });

  it('opens a runtime"s explorer from its card', async () => {
    render(<DeployPage />);
    await userEvent.click(await screen.findByRole('button', {name: 'Explore Prod'}));

    expect(navigate).toHaveBeenCalledWith('/deploy/gateways/gw-prod/explore');
    await userEvent.click(within(screen.getByTestId('deploy-stage-gw-prod')).getByRole('button', {name: 'Configure'}));
    expect(navigate).toHaveBeenCalledWith('/deploy/gateways/gw-prod/values');
  });

  it('deploys a version to a runtime after showing what it writes, leaving out an unticked resource', async () => {
    routes['POST /gateways/gw-prod/apply'] = (call: Call) => {
      const data = call.data as {dryRun?: boolean; selection?: string[]};
      if (data.dryRun) {
        return {
          gatewayId: 'gw-prod',
          dryRun: true,
          diff: {
            toVersion: versions[0].version,
            summary: {added: 1, updated: 1, deleted: 0, unchanged: 3},
            changes: [
              {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'added'},
              {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'updated'},
              {key: 'role/r-1', resourceType: 'role', id: 'r-1', name: 'Admin', change: 'unchanged'},
            ],
          },
          missing: {
            variables: ['APP_ORDERS_CLIENT_ID'],
            references: [
              {
                name: 'APP_ORDERS_CLIENT_ID',
                kind: 'variable',
                resourceType: 'application',
                resourceId: 'app-1',
                resourceName: 'Orders',
                field: 'clientId',
              },
            ],
          },
        };
      }
      return {
        gatewayId: 'gw-prod',
        dryRun: false,
        diff: {toVersion: versions[0].version, summary: {added: 1, updated: 0, deleted: 0, unchanged: 4}, changes: []},
        import: {summary: {failed: 0}},
      };
    };
    routes['PUT /gateways/gw-prod/variables/APP_ORDERS_CLIENT_ID'] = {name: 'APP_ORDERS_CLIENT_ID', value: 'orders'};
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    // The dialog names the version picked and offers every runtime as an equal choice.
    expect(within(panel).getByText('Deploy a version')).toBeInTheDocument();
    expect(within(panel).getByTestId('deploy-version-select')).toHaveTextContent('v6 · Latest');
    expect(within(panel).getByRole('radio', {name: 'Dev'})).toBeChecked();
    // The default gateway is chosen first; Prod is picked instead.
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));

    expect(await within(panel).findByText('2 resources to write')).toBeInTheDocument();
    expect(within(panel).getByText('1 resource is already as the version has it.')).toBeInTheDocument();
    // How many resources the deploy adds, changes and removes on Prod, counted over what it lists.
    const summary = within(panel).getByTestId('deploy-change-summary');
    expect(within(summary).getByTestId('deploy-change-summary-added').textContent).toMatch(/^\d+$/);
    expect(within(summary).getByText('Removed')).toBeInTheDocument();
    // What the gateway lacks comes before what the version would write.
    expect(
      within(panel)
        .getByLabelText(/APP_ORDERS_CLIENT_ID/)
        .compareDocumentPosition(within(panel).getByText('2 resources to write')) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const submit = within(panel).getByRole('button', {name: 'Deploy'});
    expect(submit).toBeDisabled();
    const missing = within(panel).getByTestId('missing-values');
    expect(within(missing).getByText('Values this runtime needs')).toBeInTheDocument();
    expect(within(missing).getByText('0 of 1 set')).toBeInTheDocument();
    expect(within(missing).getByText('Needed')).toBeInTheDocument();
    await userEvent.type(within(panel).getByLabelText(/APP_ORDERS_CLIENT_ID/), 'orders');
    expect(within(missing).getByText('All values set')).toBeInTheDocument();
    expect(within(missing).getByText('1 of 1 set')).toBeInTheDocument();
    expect(within(missing).queryByText('Needed')).not.toBeInTheDocument();
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Sign in/}));
    expect(submit).toBeEnabled();
    await userEvent.click(submit);

    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    const writes = http.calls.filter(
      (call: Call) => call.method !== 'GET' && !(call.data as {dryRun?: boolean})?.dryRun,
    );
    expect(writes.map((call: Call) => [call.method, call.url.replace(SERVER, ''), call.data])).toEqual([
      ['PUT', '/gateways/gw-prod/variables/APP_ORDERS_CLIENT_ID', {value: 'orders', description: undefined}],
      [
        'POST',
        '/gateways/gw-prod/apply',
        {version: versions[0].version, selection: ['application/app-1'], leaveOut: ['flow/f-1']},
      ],
    ]);
  });

  it('asks only for the values the ticked changes use', async () => {
    routes['POST /gateways/gw-prod/apply'] = {
      gatewayId: 'gw-prod',
      dryRun: true,
      diff: {
        toVersion: versions[0].version,
        summary: {added: 1, updated: 1, deleted: 0, unchanged: 0},
        changes: [
          {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'added'},
          {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'updated'},
        ],
      },
      missing: {
        variables: ['APP_ORDERS_CLIENT_ID'],
        references: [
          {
            name: 'APP_ORDERS_CLIENT_ID',
            kind: 'variable',
            resourceType: 'application',
            resourceId: 'app-1',
            resourceName: 'Orders',
            field: 'clientId',
          },
        ],
      },
    };
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));
    expect(await within(panel).findByTestId('missing-values')).toBeInTheDocument();
    const submit = within(panel).getByRole('button', {name: 'Deploy'});
    expect(submit).toBeDisabled();

    // Only Orders uses the value: left out, nothing is asked for and the deploy can go ahead.
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Orders/}));

    await waitFor(() => expect(within(panel).queryByTestId('missing-values')).not.toBeInTheDocument());
    expect(submit).toBeEnabled();
  });

  it('offers a redeploy only when a value changed since the runtime was deployed, and deploys its version again', async () => {
    const unchanged = {
      toVersion: versions[0].version,
      summary: {added: 0, updated: 0, deleted: 0, unchanged: 3},
      changes: [{key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'unchanged'}],
    };
    // A secret the flow refers to was set again on Dev: the flow is offered as changed for its value.
    const owed = {
      ...unchanged,
      summary: {added: 0, updated: 1, deleted: 0, unchanged: 2},
      changes: [
        {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'updated', valueChanged: true},
      ],
    };
    routes['POST /gateways/gw-dev/apply'] = (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun
        ? {gatewayId: 'gw-dev', dryRun: true, diff: owed, changed: {secrets: ['APP_SECRET']}}
        : {gatewayId: 'gw-dev', dryRun: false, diff: owed, recorded: true};
    routes['POST /gateways/gw-prod/apply'] = () => ({gatewayId: 'gw-prod', dryRun: true, diff: unchanged});
    render(<DeployPage />);

    // Prod's values are as they were deployed, so it has nothing to redeploy.
    const prod = await screen.findByTestId('deploy-stage-gw-prod');
    const prodRedeploy = await within(prod).findByTestId('stage-redeploy');
    expect(prodRedeploy).toBeDisabled();
    await userEvent.hover(prodRedeploy.parentElement!);
    expect(
      await screen.findByText('Nothing to redeploy: no value has changed since Prod was deployed.'),
    ).toBeInTheDocument();

    // A secret was set on Dev since it was deployed: its version is owed again though it did not change.
    const dev = screen.getByTestId('deploy-stage-gw-dev');
    expect(await within(dev).findByTestId('stage-changed')).toHaveTextContent(/1 values? changed since deploy/);
    const redeploy = within(dev).getByTestId('stage-redeploy');
    expect(redeploy).toBeEnabled();
    await userEvent.click(redeploy);

    const panel = await screen.findByTestId('deploy-apply-panel');
    expect(
      within(await within(panel).findByTestId('change-flow/f-1')).getByTestId('change-value-changed'),
    ).toHaveTextContent('Value changed');
    const submit = within(panel).getByRole('button', {name: 'Deploy'});
    await waitFor(() => expect(submit).toBeEnabled());
    await userEvent.click(submit);

    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    const writes = http.calls.filter(
      (call: Call) => call.method !== 'GET' && !(call.data as {dryRun?: boolean})?.dryRun,
    );
    expect(writes.map((call: Call) => [call.method, call.url.replace(SERVER, ''), call.data])).toEqual([
      ['POST', '/gateways/gw-dev/apply', {version: versions[0].version, selection: ['flow/f-1']}],
    ]);
  });

  describe('a version every runtime runs', () => {
    const unchanged = {
      toVersion: versions[0].version,
      summary: {added: 0, updated: 0, deleted: 0, unchanged: 3},
      changes: [{key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'unchanged'}],
    };

    beforeEach(() => {
      routes['GET /gateways/gw-prod/applied-version'] = {gatewayId: 'gw-prod', appliedVersion: versions[0].version};
      routes['POST /gateways/gw-prod/apply'] = () => ({gatewayId: 'gw-prod', dryRun: true, diff: unchanged});
    });

    it('cannot be deployed while no value changed since', async () => {
      routes['POST /gateways/gw-dev/apply'] = () => ({gatewayId: 'gw-dev', dryRun: true, diff: unchanged});
      http = fakeHttp(routes);
      render(<DeployPage />);

      const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
      await waitFor(() => expect(within(newest).getAllByTestId('version-deployed-to')).toHaveLength(2));
      const deploy = within(newest).getByRole('button', {name: 'Deploy to…'});
      expect(deploy).toBeDisabled();
      await userEvent.hover(deploy.parentElement!);
      expect(await screen.findByText('Already deployed to Dev, Prod')).toBeInTheDocument();
    });

    // The dry run a gateway answers once a user's password was reset on it since its deploy: the user
    // that refers to the password is offered again, though its document did not change.
    const resetOn = (gatewayId: string) => (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun
        ? {
            gatewayId,
            dryRun: true,
            diff: {
              ...unchanged,
              summary: {added: 0, updated: 1, deleted: 0, unchanged: 3},
              changes: [
                ...unchanged.changes,
                {
                  key: 'user/u-1',
                  resourceType: 'user',
                  id: 'u-1',
                  name: 'alice',
                  change: 'updated',
                  valueChanged: true,
                },
              ],
            },
            changed: {secrets: ['USER_ALICE_PASSWORD']},
          }
        : {gatewayId, dryRun: false, diff: unchanged, recorded: true};

    const deployNewest = async (): Promise<HTMLElement> => {
      const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
      await waitFor(() => expect(within(newest).getAllByTestId('version-deployed-to')).toHaveLength(2));
      await waitFor(() => expect(within(newest).getByRole('button', {name: 'Deploy to…'})).toBeEnabled());
      await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
      return screen.findByTestId('deploy-apply-panel');
    };

    const writes = (): unknown[][] =>
      http.calls
        .filter((call: Call) => call.method !== 'GET' && !(call.data as {dryRun?: boolean})?.dryRun)
        .map((call: Call) => [call.method, call.url.replace(SERVER, ''), call.data]);

    it('is deployed again once a value was set on a runtime since, so the value takes effect', async () => {
      routes['POST /gateways/gw-dev/apply'] = resetOn('gw-dev');
      http = fakeHttp(routes);
      render(<DeployPage />);

      // Every gateway runs the version, and Dev still takes it, since a value was set on it since.
      const panel = await deployNewest();
      const submit = within(panel).getByRole('button', {name: 'Deploy'});
      await waitFor(() => expect(submit).toBeEnabled());
      await userEvent.click(submit);

      await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
      expect(writes()).toEqual([
        ['POST', '/gateways/gw-dev/apply', {version: versions[0].version, selection: ['user/u-1']}],
      ]);
    });

    it('opens on the runtime a value was set on, though it is not the first', async () => {
      routes['POST /gateways/gw-dev/apply'] = () => ({gatewayId: 'gw-dev', dryRun: true, diff: unchanged});
      routes['POST /gateways/gw-prod/apply'] = resetOn('gw-prod');
      http = fakeHttp(routes);
      render(<DeployPage />);

      const panel = await deployNewest();
      expect(within(panel).getByRole('radio', {name: 'Prod'})).toBeChecked();
      const submit = within(panel).getByRole('button', {name: 'Deploy'});
      await waitFor(() => expect(submit).toBeEnabled());
      await userEvent.click(submit);

      await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
      expect(writes()).toEqual([
        ['POST', '/gateways/gw-prod/apply', {version: versions[0].version, selection: ['user/u-1']}],
      ]);
    });
  });

  it('keeps what is typed and unticked when the window regains focus', async () => {
    routes['POST /gateways/gw-dev/apply'] = () => ({
      gatewayId: 'gw-dev',
      dryRun: true,
      diff: {
        toVersion: versions[0].version,
        summary: {added: 1, updated: 1, deleted: 0, unchanged: 0},
        changes: [
          {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'added'},
          {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'updated'},
        ],
      },
      missing: {variables: ['APP_ORDERS_CLIENT_ID']},
    });
    http = fakeHttp(routes);
    render(<DeployPage />);

    await userEvent.click(
      within(await screen.findByTestId(`deploy-version-${versions[0].version}`)).getByRole('button', {
        name: 'Deploy to…',
      }),
    );
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.type(await within(panel).findByLabelText(/APP_ORDERS_CLIENT_ID/), 'orders');
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Sign in/}));
    const checks = (): number => http.calls.filter((call: Call) => call.url.endsWith('/gw-dev/apply')).length;
    const before = checks();

    act(() => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });

    expect(within(panel).getByLabelText(/APP_ORDERS_CLIENT_ID/)).toHaveValue('orders');
    expect(within(panel).getByRole('checkbox', {name: /Sign in/})).not.toBeChecked();
    expect(checks()).toBe(before);
  });

  it('exits to the home page the host routes', async () => {
    render(<DeployPage />);

    await userEvent.click(await screen.findByRole('button', {name: 'Exit'}));

    expect(navigate).toHaveBeenCalledWith('/home');
  });

  it('shows what a runtime refused, ticks everything, and deploys what is ticked with what it needs', async () => {
    routes['GET /gateways/gw-dev/master'] = {
      gatewayId: 'gw-dev',
      number: 2,
      master: 'm-2',
      summary: {deployed: 1, failed: 1, removed: 0},
      entries: [
        {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', state: 'deployed'},
        {
          key: 'application/app-2',
          resourceType: 'application',
          id: 'app-2',
          name: 'Billing',
          state: 'failed',
          failure: {code: 'APP-1001', message: 'refused'},
        },
      ],
    };
    routes['POST /gateways/gw-dev/apply'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        fromMaster: 'm-2',
        toVersion: versions[0].version,
        summary: {added: 1, updated: 2, deleted: 0, unchanged: 0},
        changes: [
          {
            key: 'application/app-1',
            resourceType: 'application',
            id: 'app-1',
            name: 'Orders',
            change: 'updated',
            needs: ['flow/f-1'],
          },
          {
            key: 'application/app-2',
            resourceType: 'application',
            id: 'app-2',
            name: 'Billing',
            change: 'updated',
            failed: true,
          },
          {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'added'},
        ],
      },
    });
    http = fakeHttp(routes);
    render(<DeployPage />);

    // Dev's card says what it refused of the version it runs.
    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    expect(await within(dev).findByTestId('stage-refused')).toHaveTextContent('1 refused, not running');

    await userEvent.click(
      within(await screen.findByTestId(`deploy-version-${versions[0].version}`)).getByRole('button', {
        name: 'Deploy to…',
      }),
    );
    const panel = await screen.findByTestId('deploy-apply-panel');
    const billing = await within(panel).findByRole('checkbox', {name: /Billing/});
    // Everything starts ticked, and what Dev refused says so.
    expect(billing).toBeChecked();
    expect(
      within(within(panel).getByTestId('change-application/app-2')).getByTestId('change-refused'),
    ).toHaveTextContent('Refused by Dev last time');

    // The flow Orders needs stays ticked when unticked by hand, marked as needed, and is left to the
    // control plane to bring along: only what was ticked is sent.
    await userEvent.click(billing);
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Sign in/}));
    expect(within(panel).getByRole('checkbox', {name: /Sign in/})).toBeChecked();
    expect(within(within(panel).getByTestId('change-flow/f-1')).getByTestId('change-needed-by')).toHaveTextContent(
      'Needed by Orders',
    );
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    const write = http.calls.find(
      (call: Call) =>
        call.method === 'POST' && call.url.endsWith('/gw-dev/apply') && !(call.data as {dryRun?: boolean}).dryRun,
    );
    expect(write?.data).toEqual({
      version: versions[0].version,
      selection: ['application/app-1'],
      leaveOut: ['application/app-2'],
    });
  });

  it('retries what a runtime refused: ticks only that, says why, and sets a value it uses first', async () => {
    routes['GET /gateways/gw-dev/master'] = {
      gatewayId: 'gw-dev',
      number: 2,
      master: 'm-2',
      summary: {deployed: 1, failed: 1, removed: 0},
      entries: [
        {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', state: 'deployed'},
        {
          key: 'application/app-2',
          resourceType: 'application',
          id: 'app-2',
          name: 'Billing',
          state: 'failed',
          failure: {code: 'APP-1022', message: 'Client ID already in use'},
        },
      ],
    };
    routes[`GET /configuration-versions/${versions[0].version}`] = {
      ...versions[0],
      references: [
        {name: 'A', kind: 'variable', resourceType: 'application', resourceId: 'app-2', field: 'clientId'},
        {name: 'S', kind: 'secret', resourceType: 'application', resourceId: 'app-2', field: 'clientSecret'},
        {name: 'B', kind: 'variable', resourceType: 'application', resourceId: 'app-1', field: 'clientId'},
      ],
    };
    routes['PUT /gateways/gw-dev/variables/A'] = {name: 'A', value: 'billing'};
    routes['POST /gateways/gw-dev/apply'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        fromMaster: 'm-2',
        toVersion: versions[0].version,
        summary: {added: 0, updated: 2, deleted: 0, unchanged: 0},
        changes: [
          {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'updated'},
          {
            key: 'application/app-2',
            resourceType: 'application',
            id: 'app-2',
            name: 'Billing',
            change: 'updated',
            failed: true,
          },
        ],
      },
    });
    http = fakeHttp(routes);
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(await within(dev).findByTestId('stage-retry-refused'));
    const panel = await screen.findByTestId('deploy-apply-panel');

    // Only what Dev refused starts ticked, with what Dev answered and the values it uses, as Dev holds them.
    expect(await within(panel).findByRole('checkbox', {name: /Billing/})).toBeChecked();
    expect(within(panel).getByRole('checkbox', {name: /Orders/})).not.toBeChecked();
    const fix = await within(panel).findByTestId('refused-fix-application/app-2');
    expect(within(fix).getByTestId('refused-fix-reason')).toHaveTextContent('APP-1022: Client ID already in use');
    const clientId = await within(fix).findByDisplayValue('1');
    expect(within(fix).getByLabelText(/^S/)).toHaveValue('');
    expect(within(fix).queryByLabelText(/^B/)).not.toBeInTheDocument();

    // A value set right is written before the deploy; a secret left empty is left as it is.
    await userEvent.clear(clientId);
    await userEvent.type(clientId, 'billing');
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    const puts = http.calls.filter((call: Call) => call.method === 'PUT');
    expect(puts.map((call: Call) => [call.url.replace(SERVER, ''), (call.data as {value: string}).value])).toEqual([
      ['/gateways/gw-dev/variables/A', 'billing'],
    ]);
    const write = http.calls.find(
      (call: Call) =>
        call.method === 'POST' && call.url.endsWith('/gw-dev/apply') && !(call.data as {dryRun?: boolean}).dryRun,
    );
    expect(write?.data).toEqual({version: versions[0].version, selection: ['application/app-2']});
  });

  it('starts what an earlier deploy left out unticked, and warns of what the runtime would refuse', async () => {
    routes['POST /gateways/gw-dev/apply'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        fromMaster: 'm-2',
        toVersion: versions[0].version,
        summary: {added: 0, updated: 2, deleted: 0, unchanged: 0},
        changes: [
          {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'updated'},
          {
            key: 'application/app-2',
            resourceType: 'application',
            id: 'app-2',
            name: 'Billing',
            change: 'updated',
            heldBack: true,
          },
        ],
      },
      import: {
        summary: {totalDocuments: 1, imported: 0, failed: 1},
        results: [
          {
            resourceType: 'application',
            resourceId: 'app-1',
            status: 'failed',
            code: 'APP-1022',
            message: 'Invalid configuration',
            description: "Field 'clientId' is already in use",
          },
        ],
      },
    });
    http = fakeHttp(routes);
    render(<DeployPage />);

    await userEvent.click(
      within(await screen.findByTestId(`deploy-version-${versions[0].version}`)).getByRole('button', {
        name: 'Deploy to…',
      }),
    );
    const panel = await screen.findByTestId('deploy-apply-panel');

    // What an earlier deploy left out starts unticked and says so; the rest starts ticked.
    expect(await within(panel).findByRole('checkbox', {name: /Billing/})).not.toBeChecked();
    // The drawer is still opening, so the chip shows once its transition ends.
    await waitFor(() =>
      expect(
        within(within(panel).getByTestId('change-application/app-2')).getByTestId('change-held-back'),
      ).toBeVisible(),
    );
    expect(within(panel).getByRole('checkbox', {name: /Orders/})).toBeChecked();
    // What the check says the gateway would refuse is named before the deploy, with what was refused.
    const fix = await within(panel).findByTestId('refused-fix-application/app-1');
    expect(within(fix).getByTestId('refused-fix-predicted')).toHaveTextContent(
      "Would be refused: APP-1022: Field 'clientId' is already in use",
    );

    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    const write = http.calls.find(
      (call: Call) =>
        call.method === 'POST' && call.url.endsWith('/gw-dev/apply') && !(call.data as {dryRun?: boolean}).dryRun,
    );
    expect(write?.data).toEqual({
      version: versions[0].version,
      selection: ['application/app-1'],
      leaveOut: ['application/app-2'],
    });
  });

  it('offers no retry when the runtime refused nothing', async () => {
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await within(dev).findByTestId('stage-deployed');
    expect(within(dev).queryByTestId('stage-retry-refused')).not.toBeInTheDocument();
  });

  it('deploys without what the selection needs when asked, and says so to the control plane', async () => {
    routes['POST /gateways/gw-dev/apply'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        toVersion: versions[0].version,
        summary: {added: 2, updated: 0, deleted: 0, unchanged: 0},
        changes: [
          {
            key: 'application/app-1',
            resourceType: 'application',
            id: 'app-1',
            name: 'Orders',
            change: 'added',
            needs: ['flow/f-1'],
          },
          {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'added'},
        ],
      },
    });
    http = fakeHttp(routes);
    render(<DeployPage />);

    await userEvent.click(
      within(await screen.findByTestId(`deploy-version-${versions[0].version}`)).getByRole('button', {
        name: 'Deploy to…',
      }),
    );
    const panel = await screen.findByTestId('deploy-apply-panel');
    await within(panel).findByRole('checkbox', {name: /Sign in/});
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Sign in/}));
    expect(within(panel).getByRole('checkbox', {name: /Sign in/})).toBeChecked();
    await userEvent.click(within(panel).getByTestId('deploy-include-needed'));
    expect(within(panel).getByRole('checkbox', {name: /Sign in/})).not.toBeChecked();
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());

    const write = http.calls.find(
      (call: Call) =>
        call.method === 'POST' && call.url.endsWith('/gw-dev/apply') && !(call.data as {dryRun?: boolean}).dryRun,
    );
    expect(write?.data).toEqual({
      version: versions[0].version,
      selection: ['application/app-1'],
      leaveOut: ['flow/f-1'],
      withDependencies: false,
    });
  });

  it('rolls a runtime back after showing what that changes', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        toVersion: versions[1].version,
        summary: {added: 0, updated: 1, deleted: 0, unchanged: 0},
        changes: [{key: 'flow/f-1', resourceType: 'flow', name: 'Sign in', change: 'updated'}],
      },
    });
    routes['POST /gateways/gw-dev/apply'] = () => ({
      gatewayId: 'gw-dev',
      dryRun: true,
      diff: {toVersion: versions[0].version, summary: {added: 0, updated: 0, deleted: 0, unchanged: 0}, changes: []},
    });
    const checks = (): number => http.calls.filter((call: Call) => call.url.endsWith('/gw-dev/apply')).length;
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await waitFor(() => expect(checks()).toBeGreaterThan(0));
    const before = checks();
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    expect(within(panel).getByText('Roll back Dev to v5')).toBeInTheDocument();
    // A rollback goes back one step only, and says so.
    expect(within(panel).getByTestId('deploy-revert-what')).toHaveTextContent('goes back one step, to v5');
    expect(
      await within(panel).findByText('Rolling back writes 1 resource as the earlier version has it.'),
    ).toBeInTheDocument();
    await userEvent.click(within(panel).getByRole('button', {name: 'Roll back'}));

    await waitFor(() => expect(screen.queryByTestId('deploy-revert-panel')).not.toBeInTheDocument());
    expect(http.calls.filter((call: Call) => call.url.endsWith('/revert')).map((call: Call) => call.data)).toEqual([
      {dryRun: true},
      {dryRun: false},
    ]);
    // What the gateway holds back is read again, since the rollback changed what it runs.
    await waitFor(() => expect(checks()).toBeGreaterThan(before));
  });

  it('leaves a hidden resource out of what a rollback says it changes', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        toVersion: versions[1].version,
        summary: {added: 0, updated: 2, deleted: 0, unchanged: 0},
        changes: [
          {key: 'flow/f-1', resourceType: 'flow', id: 'f-1', name: 'Sign in', change: 'updated'},
          {
            key: 'application/app-9',
            resourceType: 'application',
            id: 'app-9',
            name: 'Admin Console',
            change: 'updated',
          },
        ],
      },
    });
    routes['POST /gateways/gw-dev/apply'] = () => ({
      gatewayId: 'gw-dev',
      dryRun: true,
      diff: {toVersion: versions[0].version, summary: {added: 0, updated: 0, deleted: 0, unchanged: 0}, changes: []},
    });
    render(
      <HiddenResourcesProvider hidden={{ids: {application: ['app-9']}}}>
        <DeployPage />
      </HiddenResourcesProvider>,
    );

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    expect(
      await within(panel).findByText('Rolling back writes 1 resource as the earlier version has it.'),
    ).toBeInTheDocument();
    expect(within(panel).queryByText(/Admin Console/)).not.toBeInTheDocument();
    await userEvent.click(within(panel).getByRole('button', {name: 'Roll back'}));

    await waitFor(() => expect(screen.queryByTestId('deploy-revert-panel')).not.toBeInTheDocument());
    expect(http.calls.filter((call: Call) => call.url.endsWith('/revert')).map((call: Call) => call.data)).toEqual([
      {dryRun: true},
      {dryRun: false},
    ]);
  });
  it('says how many resources a rollback had refused', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) => ({
      gatewayId: 'gw-dev',
      dryRun: Boolean((call.data as {dryRun?: boolean}).dryRun),
      diff: {
        toVersion: versions[1].version,
        summary: {added: 0, updated: 1, deleted: 0, unchanged: 0},
        changes: [{key: 'flow/f-1', resourceType: 'flow', name: 'Sign in', change: 'updated'}],
      },
      import: {summary: {failed: 2}},
    });
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    await userEvent.click(await within(panel).findByRole('button', {name: 'Roll back'}));

    expect(
      await screen.findByText('Dev runs its earlier version again; 2 resources were refused.'),
    ).toBeInTheDocument();
  });

  it('switches the version in the deploy dialog, keeping the runtime picked', async () => {
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));

    await userEvent.click(within(within(panel).getByTestId('deploy-version-select')).getByRole('combobox'));
    await userEvent.click(await screen.findByRole('option', {name: 'v5'}));

    const reopened = await screen.findByTestId('deploy-apply-panel');
    expect(within(reopened).getByTestId('deploy-version-select')).toHaveTextContent('v5');
    expect(within(reopened).getByRole('radio', {name: 'Prod'})).toBeChecked();
  });

  it('says when there is no runtime to deploy to', async () => {
    routes['GET /gateways'] = [];
    render(<DeployPage />);

    expect(await screen.findByText('Register a runtime to deploy a version to it.')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Deploy'})).not.toBeInTheDocument();
  });

  it('says when the versions could not be read, rather than that none were captured', async () => {
    routes['GET /configuration-versions'] = new Error('down');
    render(<DeployPage />);

    expect(await screen.findByText('The configuration versions could not be read.')).toBeInTheDocument();
  });
});

const refusal = (code: string, status = 409): Error =>
  Object.assign(new Error(code), {response: {status, data: {code}}});

describe('DeployPage: apply safety', () => {
  const dryRunWithRemovals = {
    gatewayId: 'gw-prod',
    dryRun: true,
    diff: {
      toVersion: versions[0].version,
      summary: {added: 0, updated: 0, deleted: 2, unchanged: 1},
      changes: [
        {key: 'application/app-1', resourceType: 'application', id: 'app-1', name: 'Orders', change: 'deleted'},
        {key: 'application/app-2', resourceType: 'application', id: 'app-2', name: 'Billing', change: 'deleted'},
        {key: 'role/r-1', resourceType: 'role', id: 'r-1', name: 'Admin', change: 'unchanged'},
      ],
    },
    changed: {
      secrets: ['APP_ORDERS_CLIENT_SECRET'],
      references: [
        {
          name: 'APP_ORDERS_CLIENT_SECRET',
          kind: 'secret',
          resourceType: 'application',
          resourceId: 'app-1',
          resourceName: 'Orders',
          field: 'clientSecret',
        },
      ],
    },
  };

  it('points out the values set since the last deploy, and asks before a deploy that removes many', async () => {
    let applies = 0;
    routes['POST /gateways/gw-prod/apply'] = (call: Call) => {
      const data = call.data as {dryRun?: boolean; confirmRemovals?: boolean};
      if (data.dryRun) return dryRunWithRemovals;
      applies += 1;
      if (!data.confirmRemovals) return refusal('GTW-1030');
      return {gatewayId: 'gw-prod', dryRun: false, diff: {...dryRunWithRemovals.diff}, import: {summary: {failed: 0}}};
    };
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));
    const changed = await within(panel).findByTestId('changed-values');
    expect(within(changed).getByText(/^Values set since the last deploy/)).toBeInTheDocument();
    expect(within(changed).getByText('Orders · Client secret')).toBeInTheDocument();
    expect(within(changed).getByText('APP_ORDERS_CLIENT_SECRET')).toBeInTheDocument();
    expect(within(changed).queryByText(/used by/)).not.toBeInTheDocument();

    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    const warning = await within(panel).findByTestId('deploy-confirm-removals');
    expect(warning).toHaveTextContent('Deploying removes 2 resources from Prod.');
    expect(screen.getByTestId('deploy-apply-panel')).toBeInTheDocument();
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy and remove 2'}));

    await waitFor(() => expect(screen.queryByTestId('deploy-apply-panel')).not.toBeInTheDocument());
    expect(applies).toBe(2);
    const sent = http.calls
      .filter((call: Call) => call.url.endsWith('/gw-prod/apply') && !(call.data as {dryRun?: boolean}).dryRun)
      .map((call: Call) => (call.data as {confirmRemovals?: boolean}).confirmRemovals);
    expect(sent).toEqual([undefined, true]);
  });

  it('keeps a confirmation across a refocus, and drops it when what is ticked changes', async () => {
    routes['POST /gateways/gw-prod/apply'] = (call: Call) => {
      const data = call.data as {dryRun?: boolean; confirmRemovals?: boolean};
      if (data.dryRun) return dryRunWithRemovals;
      if (!data.confirmRemovals) return refusal('GTW-1030');
      return {gatewayId: 'gw-prod', dryRun: false, diff: {...dryRunWithRemovals.diff}, import: {summary: {failed: 0}}};
    };
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));
    await userEvent.click(await within(panel).findByRole('button', {name: 'Deploy'}));
    expect(await within(panel).findByTestId('deploy-confirm-removals')).toBeInTheDocument();

    act(() => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });
    expect(within(panel).getByTestId('deploy-confirm-removals')).toBeInTheDocument();
    expect(within(panel).getByRole('button', {name: 'Deploy and remove 2'})).toBeInTheDocument();

    // Keeping Orders changes what would be removed, so the warning no longer covers it.
    await userEvent.click(within(panel).getByRole('checkbox', {name: /Orders/}));
    expect(within(panel).queryByTestId('deploy-confirm-removals')).not.toBeInTheDocument();
    expect(within(panel).getByRole('checkbox', {name: /Orders/})).not.toBeChecked();
    expect(within(panel).getByRole('button', {name: 'Deploy'})).toBeEnabled();
  });

  it('asks before a rollback that removes many, and sends the confirmation', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) => {
      const data = call.data as {dryRun?: boolean; confirmRemovals?: boolean};
      if (data.dryRun) {
        return {...dryRunWithRemovals, gatewayId: 'gw-dev', diff: {...dryRunWithRemovals.diff}, changed: undefined};
      }
      if (!data.confirmRemovals) return refusal('GTW-1030');
      return {gatewayId: 'gw-dev', dryRun: false, diff: {...dryRunWithRemovals.diff}};
    };
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    await userEvent.click(await within(panel).findByRole('button', {name: 'Roll back'}));
    expect(await within(panel).findByTestId('deploy-confirm-removals')).toHaveTextContent(
      'Rolling back removes 2 resources from Dev.',
    );
    await userEvent.click(within(panel).getByRole('button', {name: 'Roll back and remove 2'}));

    await waitFor(() => expect(screen.queryByTestId('deploy-revert-panel')).not.toBeInTheDocument());
    expect(http.calls.filter((call: Call) => call.url.endsWith('/revert')).map((call: Call) => call.data)).toEqual([
      {dryRun: true},
      {dryRun: false},
      {dryRun: false, confirmRemovals: true},
    ]);
  });

  it('says another deploy is running when the runtime is busy, and why any other refusal happened', async () => {
    let answer: Error = refusal('GTW-1029');
    routes['POST /gateways/gw-prod/apply'] = (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun ? {...dryRunWithRemovals, changed: undefined} : answer;
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));
    await userEvent.click(await within(panel).findByRole('button', {name: 'Deploy'}));
    expect(
      await within(panel).findByText('Another deploy to this runtime is running. Try again once it finishes.'),
    ).toBeInTheDocument();

    answer = refusal('GTW-9999', 500);
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    expect(await within(panel).findByText('The version could not be deployed.')).toBeInTheDocument();
    expect(within(panel).queryByText('GTW-9999')).not.toBeInTheDocument();

    answer = refusal('GTW-9999', 403);
    await userEvent.click(within(panel).getByRole('button', {name: 'Deploy'}));
    expect(await within(panel).findByText('Your account may not deploy to Prod.')).toBeInTheDocument();
  });

  it('names the runtime when what it would receive could not be read', async () => {
    routes['POST /gateways/gw-prod/apply'] = Object.assign(new Error('Request failed'), {response: {status: 500}});
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));

    expect(await within(panel).findByText('What Prod would receive could not be read.')).toBeInTheDocument();
  });

  it('says another deploy is running when a rollback finds the runtime busy', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun
        ? {...dryRunWithRemovals, gatewayId: 'gw-dev', changed: undefined}
        : refusal('GTW-1029');
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    await userEvent.click(await within(panel).findByRole('button', {name: 'Roll back'}));
    expect(
      await within(panel).findByText('Another deploy to this runtime is running. Try again once it finishes.'),
    ).toBeInTheDocument();
  });

  it('names the values set since the last deploy before a rollback, as before a deploy', async () => {
    routes['POST /gateways/gw-dev/revert'] = (call: Call) =>
      (call.data as {dryRun?: boolean}).dryRun
        ? {...dryRunWithRemovals, gatewayId: 'gw-dev'}
        : {gatewayId: 'gw-dev', dryRun: false, diff: {...dryRunWithRemovals.diff}};
    render(<DeployPage />);

    const dev = await screen.findByTestId('deploy-stage-gw-dev');
    await userEvent.click(within(dev).getByRole('button', {name: 'Rollback'}));
    const panel = await screen.findByTestId('deploy-revert-panel');
    const changed = await within(panel).findByTestId('changed-values');
    expect(within(changed).getByText('APP_ORDERS_CLIENT_SECRET')).toBeInTheDocument();
  });

  it('says why the deploy check failed and checks again on request', async () => {
    let failing = true;
    routes['POST /gateways/gw-prod/apply'] = () =>
      failing ? refusal('GTW-1029') : {...dryRunWithRemovals, changed: undefined};
    render(<DeployPage />);

    const newest = await screen.findByTestId(`deploy-version-${versions[0].version}`);
    await userEvent.click(within(newest).getByRole('button', {name: 'Deploy to…'}));
    const panel = await screen.findByTestId('deploy-apply-panel');
    await userEvent.click(within(panel).getByRole('radio', {name: 'Prod'}));
    expect(
      await within(panel).findByText('Another deploy to this runtime is running. Try again once it finishes.'),
    ).toBeInTheDocument();

    failing = false;
    await userEvent.click(within(panel).getByRole('button', {name: 'Refresh'}));
    expect(await within(panel).findByRole('checkbox', {name: /Orders/})).toBeInTheDocument();
    expect(
      within(panel).queryByText('Another deploy to this runtime is running. Try again once it finishes.'),
    ).not.toBeInTheDocument();
  });

  it('offers to create a version only to an admin who may create one', async () => {
    const {unmount} = render(
      <CapabilitiesProvider capabilities={{can: (resource) => resource !== 'configversion', isLoading: false}}>
        <DeployPage />
      </CapabilitiesProvider>,
    );

    expect(await screen.findByTestId('deploy-versions')).toBeInTheDocument();
    expect(screen.queryByTestId('capture-version')).not.toBeInTheDocument();
    unmount();

    render(<DeployPage />);
    expect(await screen.findByTestId('capture-version')).toBeInTheDocument();
  });

  it('opens the dialog to create a version when it is asked for, and spends the ask once it is closed', async () => {
    asked.query = 'capture=1';
    routes['GET /configuration-versions/current'] = {version: 'current', resources: ''};
    render(<DeployPage />);

    expect(await screen.findByTestId('capture-version-dialog')).toBeInTheDocument();
    expect(setSearchParams).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(setSearchParams).toHaveBeenCalled();
    const update = setSearchParams.mock.calls[0][0] as (current: URLSearchParams) => URLSearchParams;
    expect(update(new URLSearchParams('capture=1&x=2')).toString()).toBe('x=2');
  });

  it('does not open the dialog for an admin who may not create a version', async () => {
    asked.query = 'capture=1';
    render(
      <CapabilitiesProvider capabilities={{can: (resource) => resource !== 'configversion', isLoading: false}}>
        <DeployPage />
      </CapabilitiesProvider>,
    );

    expect(await screen.findByTestId('deploy-versions')).toBeInTheDocument();
    expect(screen.queryByTestId('capture-version-dialog')).not.toBeInTheDocument();
  });
});
