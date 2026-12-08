// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import withAppTelemetry from '../withAppTelemetry';

describe('withAppTelemetry', () => {
  it('stays off without an endpoint', () => {
    expect(withAppTelemetry(undefined)).toBeUndefined();
    expect(withAppTelemetry({})).toBeUndefined();
    expect(withAppTelemetry({endpoint: ' ', apiEvents: {exclude: ['/x']}})).toBeUndefined();
  });

  it('adds the ThunderID API rules to an endpoint', () => {
    const telemetry = withAppTelemetry({endpoint: '/telemetry', prefix: 'thunderid'});
    expect(telemetry?.endpoint).toBe('/telemetry');
    expect(telemetry?.prefix).toBe('thunderid');
    expect(telemetry?.apiEvents?.exclude).toContain('/flow/**');
    expect(telemetry?.apiEvents?.names?.['POST /gateways/*/revert']).toBe('deployment.rollback');
    expect(telemetry?.apiEvents?.skipWhen).toEqual(['dryRun']);
    expect(telemetry?.apiEvents?.apis).toEqual([]);
    expect(telemetry?.singularWords).toEqual(['cors']);
  });

  it("adds the operator's singular words after the console's, once each", () => {
    const telemetry = withAppTelemetry({endpoint: '/telemetry', singularWords: ['sms', 'cors']});
    expect(telemetry?.singularWords).toEqual(['cors', 'sms']);
  });

  it("joins the operator's lists after the defaults and lets the operator's names win", () => {
    const telemetry = withAppTelemetry(
      {
        endpoint: '/telemetry',
        apiEvents: {
          apis: ['https://other.example.com'],
          enabled: true,
          exclude: ['/flow/**', '/reports/**'],
          names: {'POST /gateways/*/apply ?origin': 'release.promote'},
        },
      },
      ['https://cp.example.com'],
    );
    expect(telemetry?.apiEvents?.apis).toEqual(['https://cp.example.com', 'https://other.example.com']);
    expect(telemetry?.apiEvents?.enabled).toBe(true);
    expect(telemetry?.apiEvents?.exclude?.filter((pattern) => pattern === '/flow/**')).toHaveLength(1);
    expect(telemetry?.apiEvents?.exclude?.at(-1)).toBe('/reports/**');
    expect(telemetry?.apiEvents?.names?.['POST /gateways/*/apply ?origin']).toBe('release.promote');
    expect(telemetry?.apiEvents?.names?.['POST /gateways/*/apply']).toBe('deployment.deploy');
  });
});
