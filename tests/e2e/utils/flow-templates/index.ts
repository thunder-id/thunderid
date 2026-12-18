// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Flow Templates
 *
 * The flow designer's shipped templates, read from the repository so a spec runs a flow as the Console creates it
 * from the template, with only the values the template leaves to the deployment filled in.
 */

import { readFileSync } from "fs";
import { join } from "path";

export type FlowTemplateNode = { id: string; properties?: Record<string, unknown>; [key: string]: unknown };

type FlowTemplate = { type: string; flowType?: string; config?: { nodes?: FlowTemplateNode[] } };

const templatesFile = join(
  __dirname,
  "..",
  "..",
  "..",
  "..",
  "frontend",
  "packages",
  "configure-flows",
  "src",
  "data",
  "templates.json"
);

/** The nodes of a shipped template, with `properties` merged into the properties of the nodes they name. */
export function templateNodes(
  type: string,
  flowType: string,
  properties: Record<string, Record<string, unknown>> = {}
): FlowTemplateNode[] {
  const templates = JSON.parse(readFileSync(templatesFile, "utf8")) as FlowTemplate[];
  const nodes = templates.find(t => t.type === type && t.flowType === flowType)?.config?.nodes;
  if (!nodes) {
    throw new Error(`The flow designer has no ${type} template for ${flowType}`);
  }
  return nodes.map(node =>
    properties[node.id] ? { ...node, properties: { ...node.properties, ...properties[node.id] } } : node
  );
}
