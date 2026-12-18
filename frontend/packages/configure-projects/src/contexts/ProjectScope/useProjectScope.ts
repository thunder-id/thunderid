// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useContext} from 'react';
import ProjectScopeContext, {type ProjectScopeContextType} from './ProjectScopeContext';

/**
 * React hook for reading the project the console is working in.
 *
 * Returns the value from the nearest `ProjectScopeProvider`, or `includeAll` with no project when there is
 * none, in which case requests should not be scoped to a project and organization lists include every project.
 *
 * @public
 */
export default function useProjectScope(): ProjectScopeContextType {
  return useContext(ProjectScopeContext);
}
