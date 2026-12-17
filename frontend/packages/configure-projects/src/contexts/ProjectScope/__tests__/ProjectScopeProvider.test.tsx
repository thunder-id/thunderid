// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@thunderid/test-utils';
import {describe, it, expect} from 'vitest';
import ProjectScopeProvider from '../ProjectScopeProvider';
import useProjectScope from '../useProjectScope';

function ProjectId() {
  const {projectId} = useProjectScope();
  return <span data-testid="project-id">{projectId ?? 'none'}</span>;
}

function IncludeAll() {
  const {includeAll} = useProjectScope();
  return <span data-testid="include-all">{includeAll ? 'yes' : 'no'}</span>;
}

function projectId(): string {
  return screen.getByTestId('project-id').textContent ?? '';
}

describe('ProjectScopeProvider', () => {
  it('has no project without a provider', () => {
    render(<ProjectId />);

    expect(projectId()).toBe('none');
  });

  it('asks for every project without a provider', () => {
    render(<IncludeAll />);

    expect(screen.getByTestId('include-all').textContent).toBe('yes');
  });

  it('does not ask for every project inside a provider, with or without a project', () => {
    render(
      <>
        <ProjectScopeProvider>
          <IncludeAll />
        </ProjectScopeProvider>
        <ProjectScopeProvider project={{id: 'p1'}}>
          <IncludeAll />
        </ProjectScopeProvider>
      </>,
    );

    expect(screen.getAllByTestId('include-all').map((node) => node.textContent)).toEqual(['no', 'no']);
  });

  it('provides the selected project', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1'}}>
        <ProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('p1');
  });

  it('treats an empty project ID as no project', () => {
    render(
      <ProjectScopeProvider project={{id: ''}}>
        <ProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('none');
  });
});
