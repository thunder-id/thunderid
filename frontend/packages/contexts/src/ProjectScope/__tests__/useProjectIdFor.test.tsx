// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {act, type ReactNode} from 'react';
import {createRoot, type Root} from 'react-dom/client';
import {describe, it, expect, beforeEach, afterEach} from 'vitest';
import ProjectScopeProvider from '../ProjectScopeProvider';
import useProjectIdFor from '../useProjectIdFor';

function FlowProjectId() {
  const projectId = useProjectIdFor('flow');
  return <span data-testid="project-id">{projectId ?? 'none'}</span>;
}

let container: HTMLDivElement;
let root: Root;

function render(children: ReactNode) {
  act(() => {
    root.render(children);
  });
}

function projectId(): string {
  return container.querySelector('[data-testid="project-id"]')?.textContent ?? '';
}

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
});

describe('useProjectIdFor', () => {
  it('has no project outside a project', () => {
    render(<FlowProjectId />);

    expect(projectId()).toBe('none');
  });

  it('gives the project that manages the type', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1', managedTypes: ['app', 'flow']}}>
        <FlowProjectId />
      </ProjectScopeProvider>,
    );

    expect(projectId()).toBe('p1');
  });

  it('gives no project when the project does not manage the type', () => {
    render(
      <ProjectScopeProvider project={{id: 'p1', managedTypes: ['app']}}>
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
