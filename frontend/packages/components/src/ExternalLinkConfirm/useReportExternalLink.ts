// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useThunderID} from '@thunderid/react';

/**
 * A path segment kept as it is: a plain word. Anything else, such as an id, a token or a handle, is
 * sent as `{id}`.
 */
const PLAIN_SEGMENT = /^[A-Za-z_-]{1,40}$/;

/**
 * Returns a function that reports a page leaving the console to usage telemetry as `link.open`,
 * with the same data the SDK sends for an `<a>` link: the host, and the path with only its first
 * segment kept when it is a plain word (`/docs/{id}`). Use it where a link opens with
 * `window.open`, which the SDK does not see. Nothing is sent while telemetry is off, or for a URL
 * on the console's own origin or one that is not `http` or `https`.
 *
 * @public
 */
export default function useReportExternalLink(): (url: string) => void {
  const {telemetry} = useThunderID();

  return (url: string): void => {
    let target: URL;
    try {
      target = new URL(url, window.location.href);
    } catch {
      return;
    }
    if ((target.protocol !== 'https:' && target.protocol !== 'http:') || target.origin === window.location.origin) {
      return;
    }
    const path: string = target.pathname
      .split('/')
      .map((segment: string, index: number) =>
        segment === '' || (index === 1 && PLAIN_SEGMENT.test(segment)) ? segment : '{id}',
      )
      .join('/');
    telemetry?.track('link.open', {host: target.host, path});
  };
}
