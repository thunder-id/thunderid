// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useBaseUrlUtils} from '@docusaurus/useBaseUrl';
import React, {useEffect, useState} from 'react';
import type {ReactNode} from 'react';

interface EcosystemReleaseEntry {
  htmlUrl?: string;
  packageId: string;
  type: 'sdk' | 'sample';
}

/**
 * Props for the SampleReleaseLink component.
 */
interface SampleReleaseLinkProps {
  /**
   * The sample's path in the samples repository, which is its ID in `ecosystem-releases.json`
   * (e.g. `quickstarts/quickstart-nextjs`).
   */
  sample: string;
  /**
   * The link text.
   */
  children: ReactNode;
}

const SAMPLES_REPOSITORY = 'https://github.com/thunder-id/samples';

/**
 * Links to the latest GitHub release of a sample, from `/data/ecosystem-releases.json`. GitHub's release search
 * cannot find one sample's releases reliably, so the link goes to the release itself. Until the feed loads, or if
 * the sample has no release, it links to the sample's source in the samples repository.
 */
export default function SampleReleaseLink({sample, children}: SampleReleaseLinkProps): React.ReactElement {
  const {withBaseUrl} = useBaseUrlUtils();
  const [href, setHref] = useState(`${SAMPLES_REPOSITORY}/tree/main/${sample}`);

  useEffect(() => {
    const controller = new AbortController();
    fetch(withBaseUrl('/data/ecosystem-releases.json'), {signal: controller.signal})
      .then((response) => response.json() as Promise<{releases?: EcosystemReleaseEntry[]}>)
      .then(({releases}) => {
        const release = releases?.find((entry) => entry.type === 'sample' && entry.packageId === sample);
        if (release?.htmlUrl) setHref(release.htmlUrl);
      })
      .catch(() => {
        // Keep the link to the sample's source.
      });
    return () => controller.abort();
  }, [withBaseUrl, sample]);

  return <a href={href}>{children}</a>;
}
