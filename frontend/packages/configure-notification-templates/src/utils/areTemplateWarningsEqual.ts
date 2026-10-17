// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {TemplateWarning} from '@thunderid/configure-design';

/** Whether two warning lists hold the same warnings in the same order. */
export default function areTemplateWarningsEqual(a: TemplateWarning[], b: TemplateWarning[]): boolean {
  return (
    a.length === b.length &&
    a.every(
      (warning, index) =>
        warning.field === b[index].field &&
        warning.code === b[index].code &&
        warning.token === b[index].token &&
        warning.severity === b[index].severity,
    )
  );
}
