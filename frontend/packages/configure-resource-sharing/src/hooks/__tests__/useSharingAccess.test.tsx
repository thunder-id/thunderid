// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider, type AccessibleRecord} from '@thunderid/contexts';
import {renderHook} from '@thunderid/test-utils';
import type {JSX, ReactNode} from 'react';
import {describe, expect, it} from 'vitest';
import useSharingAccess, {type SharingAccess} from '../useSharingAccess';

function accessFor(record: AccessibleRecord | undefined, granted: string[]): SharingAccess {
  function Granted({children}: {children: ReactNode}): JSX.Element {
    return (
      <CapabilitiesProvider
        capabilities={{can: (resource, action = 'view') => granted.includes(`${resource}:${action}`), isLoading: false}}
      >
        {children}
      </CapabilitiesProvider>
    );
  }
  const {result} = renderHook(() => useSharingAccess('app', record), {wrapper: Granted});
  return result.current;
}

const ALL_SHARING = ['app:sharing:view', 'app:sharing:manage'];

describe('useSharingAccess', () => {
  it('lets an admin with every sharing action change an owned record', () => {
    expect(accessFor({}, ALL_SHARING)).toEqual({canView: true, readOnly: false});
  });

  it('hides the access of an admin who may not read sharing policies, whatever else they may do', () => {
    expect(accessFor({}, ['app:view', 'app:update', 'app:delete'])).toEqual({canView: false, readOnly: true});
  });

  it('shows the access read-only when the admin may read but not manage sharing policies', () => {
    expect(accessFor({}, ['app:sharing:view'])).toEqual({canView: true, readOnly: true});
  });

  it('locks a record the server marks read-only or one shared in', () => {
    expect(accessFor({isReadOnly: true}, ALL_SHARING)).toEqual({canView: true, readOnly: true});
    expect(accessFor({isOwnedByOU: false}, ALL_SHARING)).toEqual({canView: true, readOnly: true});
  });
});
