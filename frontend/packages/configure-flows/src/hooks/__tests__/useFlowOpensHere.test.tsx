// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook} from '@testing-library/react';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import type {ReactNode} from 'react';
import {describe, expect, it} from 'vitest';
import useFlowOpensHere from '../useFlowOpensHere';

const inProject = (managedTypes?: string[]) =>
  function InProject({children}: {children: ReactNode}) {
    return <ProjectScopeProvider project={{id: 'project-a', managedTypes}}>{children}</ProjectScopeProvider>;
  };

describe('useFlowOpensHere', () => {
  it('opens an organization flow outside every project', () => {
    expect(renderHook(() => useFlowOpensHere({})).result.current).toBe(true);
  });

  it("does not open a project's flow outside every project", () => {
    expect(renderHook(() => useFlowOpensHere({projectId: 'project-b'})).result.current).toBe(false);
  });

  it("opens the project's own flow in a project that manages flows", () => {
    const {result} = renderHook(() => useFlowOpensHere({projectId: 'project-a'}), {wrapper: inProject(['flow'])});
    expect(result.current).toBe(true);
  });

  it('does not open an organization flow in a project that manages flows', () => {
    const {result} = renderHook(() => useFlowOpensHere({}), {wrapper: inProject(['flow'])});
    expect(result.current).toBe(false);
  });

  it('opens an organization flow in a project that does not manage flows', () => {
    const {result} = renderHook(() => useFlowOpensHere({}), {wrapper: inProject(['app'])});
    expect(result.current).toBe(true);
  });

  it("does not open another project's flow", () => {
    const {result} = renderHook(() => useFlowOpensHere({projectId: 'project-b'}), {wrapper: inProject(['app'])});
    expect(result.current).toBe(false);
  });

  it('does not open a flow that is not known yet', () => {
    expect(renderHook(() => useFlowOpensHere(undefined)).result.current).toBe(false);
  });
});
