// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@thunderid/test-utils';
import {describe, it, expect} from 'vitest';
import {ManagedTypes} from '../../../models/managed-types';
import ProjectScopeProvider from '../ProjectScopeProvider';
import useManagedProjectId from '../useManagedProjectId';

function FlowProjectId() {
  const projectId = useManagedProjectId(ManagedTypes.FLOW);
  return <span data-testid="project-id">{projectId ?? 'none'}</span>;
}

function projectId(): string {
  return screen.getByTestId('project-id').textContent ?? '';
}

describe('useManagedProjectId', () => {
  it('has no project outside a project', () => {
    render(<FlowProjectId />);

    expect(projectId()).toBe('none');
  });

  it('gives the project that manages the type', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1', managedTypes: [ManagedTypes.APP, ManagedTypes.FLOW]}}>
        <FlowProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('p1');
  });

  it('gives no project when the project does not manage the type', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1', managedTypes: [ManagedTypes.APP]}}>
        <FlowProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('none');
  });

  it('takes a project whose managed types are not known to manage every type', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1'}}>
        <FlowProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('p1');
  });
});
