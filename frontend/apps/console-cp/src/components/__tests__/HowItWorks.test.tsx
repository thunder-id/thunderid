// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, within} from '@thunderid/test-utils';
import {describe, expect, it, vi} from 'vitest';
import HowItWorks from '../HowItWorks';

// The pipeline's stages; a test may leave only the first.
const pipeline = vi.hoisted(() => ({only: false, fails: false, loading: false}));
const pipelineRefetch = vi.hoisted(() => vi.fn());
vi.mock('@thunderid/configure-gateways', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/configure-gateways')>();
  return {
    gatewayColor: actual.gatewayColor,
    usePipeline: () => {
      const stages = [
        {
          name: 'Development',
          adminConsoleUrl: 'https://dev.auth.test/console',
          gateway: {id: 'gw-dev', name: 'dev', baseUrl: 'https://dev.auth.test'},
        },
        {
          name: 'Production',
          adminConsoleUrl: 'https://auth.test/console',
          gateway: {id: 'gw-prod', name: 'prod', baseUrl: 'https://auth.test'},
        },
      ];
      if (pipeline.loading) return {isLoading: true, refetch: pipelineRefetch};
      if (pipeline.fails) return {isLoading: false, isError: true, error: new Error('down'), refetch: pipelineRefetch};
      return {isLoading: false, data: {stages: pipeline.only ? stages.slice(0, 1) : stages}};
    },
  };
});

describe('HowItWorks', () => {
  it('says how configuration moves through the gateways', () => {
    render(<HowItWorks />);

    const path = screen.getByTestId('organization-how-it-works');
    expect(within(path).getByText('Configure here')).toBeInTheDocument();
    expect(within(path).getAllByText('Deploy')).toHaveLength(1);
    expect(within(path).getAllByText('Promote')).toHaveLength(1);
    expect(within(path).queryByTestId('organization-gateway-more')).not.toBeInTheDocument();
    // A gateway's page is the organization's, the same as the project home opens.
    const open = within(screen.getByTestId('organization-gateway-gw-dev')).getByRole('link', {
      name: 'Open Development (dev.auth.test)',
    });
    expect(open).toHaveAttribute('href', '/deploy/gateways/gw-dev');
    expect(open).toHaveTextContent('Open runtime');
    expect(within(path).getByText('Runtimes come from the deployment configuration.')).toBeInTheDocument();
  });

  it('says configuration deploys to the one gateway, and offers to add another', () => {
    pipeline.only = true;
    render(<HowItWorks />);
    pipeline.only = false;

    expect(
      screen.getByText('Configure here, then deploy to your runtime. It has its own users and apps.'),
    ).toBeInTheDocument();
    expect(screen.getByTestId('organization-gateway-more')).toHaveTextContent('Add a runtime');
    // The one runtime may serve live traffic, so its users are not called test users.
    const only = screen.getByTestId('organization-gateway-gw-dev');
    expect(within(only).getByText('Users')).toBeInTheDocument();
    expect(within(only).queryByText('Test users')).not.toBeInTheDocument();
  });

  it('says when the gateways could not be read, and reads them again on retry', async () => {
    pipeline.fails = true;
    render(<HowItWorks />);

    const how = screen.getByTestId('organization-how-it-works');
    expect(within(how).getByRole('alert')).toBeInTheDocument();
    await userEvent.click(within(how).getByRole('button', {name: /refresh/i}));
    pipeline.fails = false;
    expect(pipelineRefetch).toHaveBeenCalled();
  });

  it("holds the diagram's place with a spinner while the gateways are read", () => {
    pipeline.loading = true;
    render(<HowItWorks />);
    pipeline.loading = false;

    expect(screen.getByRole('progressbar', {name: 'Reading the runtimes'})).toBeInTheDocument();
    expect(screen.queryByRole('region', {name: 'Configuration flow diagram'})).not.toBeInTheDocument();
  });

  it('links to where the gateways are managed, when the deployment says where', () => {
    // A first render has the test providers set their whole runtime configuration, which the link adds to.
    render(<div />).unmount();
    const previous = window.__THUNDERID_RUNTIME_CONFIG__;
    window.__THUNDERID_RUNTIME_CONFIG__ = {
      ...previous!,
      deploy: {manage_environments_url: 'https://platform.test/environments'},
    };
    render(<HowItWorks />);
    window.__THUNDERID_RUNTIME_CONFIG__ = previous;

    const manage = within(screen.getByRole('figure', {name: 'How it works'})).getByRole('link', {
      name: 'Manage runtimes',
    });
    expect(manage).toHaveAttribute('href', 'https://platform.test/environments');
    expect(manage).toHaveAttribute('target', '_blank');
  });

  it('says what each gateway is for along the path', () => {
    render(<HowItWorks />);

    const roles = screen.getAllByTestId('organization-gateway-role').map((role) => role.textContent);
    // Which gateway follows which belongs to each project's pipeline, so only the first is named.
    expect(roles).toEqual(['Deploy here first', '']);
    expect(screen.getByTestId('organization-gateway-gw-dev')).toHaveTextContent('AppsTest users');
    expect(screen.getByTestId('organization-gateway-gw-prod')).toHaveTextContent('Live appsCustomers, employees');
  });
});
