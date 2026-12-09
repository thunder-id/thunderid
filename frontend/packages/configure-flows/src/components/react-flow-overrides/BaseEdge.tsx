// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box} from '@wso2/oxygen-ui';
import {XIcon} from '@wso2/oxygen-ui-icons-react';
import {
  BaseEdge as XYFlowBaseEdge,
  EdgeLabelRenderer,
  getBezierPath,
  getSmoothStepPath,
  useReactFlow,
  useStore,
  type EdgeProps,
} from '@xyflow/react';
import {useContext, useEffect, useMemo, useState, type ReactElement, type SyntheticEvent} from 'react';
import VisualFlowConstants from '../../constants/VisualFlowConstants';
import EdgeGeometryContext from '../../context/EdgeGeometryContext';
import EdgePathsContext from '../../context/EdgePathsContext';
import useFlowConfig from '../../hooks/useFlowConfig';
import {EdgeStyleTypes} from '../../models/steps';
import {calculateEdgePath, type EdgePathResult, type EdgeStyle} from '../../utils/calculateEdgePath';
import {DRAGGING_OBSTACLES_KEY, SMOOTH_STEP_BORDER_RADIUS, selectObstaclesKey} from '../../utils/edgeRoutingKeys';

/**
 * Props interface of {@link BaseEdge}
 */
export type BaseEdgePropsInterface = EdgeProps;

/**
 * Enhanced edge component with custom routing algorithm to avoid nodes.
 * Includes custom delete button and label functionality with hover effects.
 * Supports multiple edge styles: Bezier, Smooth Step (with rounded corners), and Step.
 *
 * While a node is being dragged, the edge falls back to the cheap built-in path so
 * dragging stays smooth; the smart obstacle-avoiding route is recomputed on drop.
 */
function BaseEdge({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  label,
  data,
  style,
  sourceHandleId,
  deletable,
  markerEnd,
  markerStart,
  selected,
}: BaseEdgePropsInterface): ReactElement {
  const {deleteElements, getNodes} = useReactFlow();
  const [isHovered, setIsHovered] = useState<boolean>(false);
  const {edgeStyle} = useFlowConfig();
  const obstaclesKey = useStore(selectObstaclesKey);
  const separatedPaths = useContext(EdgePathsContext);
  const geometryRegistry = useContext(EdgeGeometryContext);

  // Report this edge's exact endpoint geometry so the provider can route all
  // edges together and separate the ones sharing a corridor. Registration is
  // skipped while dragging (transient geometry would churn the provider per
  // tick); the obstacles key change on drop re-fires it with settled values.
  useEffect(() => {
    if (obstaclesKey === DRAGGING_OBSTACLES_KEY) {
      return;
    }
    geometryRegistry?.register({id, sourcePosition, sourceX, sourceY, targetPosition, targetX, targetY});
  }, [geometryRegistry, id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, obstaclesKey]);

  useEffect(() => () => geometryRegistry?.unregister(id), [geometryRegistry, id]);

  const {
    path: edgePath,
    centerX: labelX,
    centerY: labelY,
  } = useMemo((): EdgePathResult => {
    if (obstaclesKey === DRAGGING_OBSTACLES_KEY) {
      const pathParams = {sourcePosition, sourceX, sourceY, targetPosition, targetX, targetY};
      const [path, centerX, centerY] =
        edgeStyle === EdgeStyleTypes.Bezier
          ? getBezierPath(pathParams)
          : getSmoothStepPath({
              ...pathParams,
              borderRadius: edgeStyle === EdgeStyleTypes.Step ? 0 : SMOOTH_STEP_BORDER_RADIUS,
            });
      return {centerX, centerY, path};
    }

    // Prefer the centrally computed path: it is routed together with every
    // other edge so shared corridors are separated into parallel lanes.
    const separated = separatedPaths?.get(id);
    if (separated) {
      return separated;
    }

    // Calculate smart path that routes around nodes with the selected edge style
    return calculateEdgePath(
      sourceX,
      sourceY,
      targetX,
      targetY,
      sourcePosition,
      targetPosition,
      getNodes(),
      edgeStyle as EdgeStyle,
      SMOOTH_STEP_BORDER_RADIUS,
    );
  }, [
    id,
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    obstaclesKey,
    edgeStyle,
    getNodes,
    separatedPaths,
  ]);

  const handleDelete = (event: SyntheticEvent) => {
    event.stopPropagation();
    deleteElements({edges: [{id}]}).catch(() => null);
  };

  const handleDeleteKeyDown = (event: React.KeyboardEvent) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      event.stopPropagation();
      deleteElements({edges: [{id}]}).catch(() => null);
    }
  };

  return (
    <g onMouseEnter={() => setIsHovered(true)} onMouseLeave={() => setIsHovered(false)}>
      {/* Invisible wider path for hover detection */}
      <path d={edgePath} fill="none" stroke="transparent" strokeWidth={20} style={{cursor: 'pointer'}} />
      <XYFlowBaseEdge
        id={id}
        path={edgePath}
        style={{
          // Dashed: a resume edge marks where a later run starts, not a path this run follows.
          ...(sourceHandleId?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESUME_HANDLE_SUFFIX) && {
            strokeDasharray: '5 4',
          }),
          // Dash-dot: a resend edge marks where a resend replays the flow, not a path this run follows.
          ...(sourceHandleId?.endsWith(VisualFlowConstants.FLOW_BUILDER_RESEND_HANDLE_SUFFIX) && {
            strokeDasharray: '8 4 2 4',
          }),
          ...style,
          strokeWidth: isHovered ? 3 : 2,
          transition: 'stroke-width 0.2s ease',
        }}
        interactionWidth={20}
        markerEnd={markerEnd}
        markerStart={markerStart}
      />
      <EdgeLabelRenderer>
        {label && (
          <Box
            className="nodrag nopan"
            onMouseEnter={() => setIsHovered(true)}
            onMouseLeave={() => setIsHovered(false)}
            sx={{
              pointerEvents: 'auto',
              position: 'absolute',
              transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`,
              zIndex: 1000,
              ...(data?.['conditionSkip'] === true && {
                bgcolor: 'background.paper',
                borderRadius: 1,
                color: 'text.primary',
                px: 0.5,
                typography: 'caption',
              }),
            }}
          >
            {label}
          </Box>
        )}
        {/* Clicking an edge selects it, keeping the delete button visible without
            hover precision; Delete/Backspace also removes the selected edge. */}
        {(isHovered || selected) && deletable !== false && (
          <Box
            className="nodrag nopan"
            onClick={handleDelete}
            onKeyDown={handleDeleteKeyDown}
            role="button"
            tabIndex={0}
            aria-label="Delete edge"
            onMouseEnter={() => setIsHovered(true)}
            onMouseLeave={() => setIsHovered(false)}
            sx={{
              position: 'absolute',
              transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`,
              pointerEvents: 'auto',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              width: '28px',
              height: '28px',
              backgroundColor: 'error.main',
              borderRadius: '50%',
              cursor: 'pointer',
              boxShadow: 2,
              transition: 'background-color 0.2s ease, transform 0.2s ease',
              zIndex: 10000,
              '&:hover, &:focus': {
                backgroundColor: 'error.dark',
                transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px) scale(1.1)`,
              },
            }}
          >
            <XIcon size={16} style={{color: 'white'}} />
          </Box>
        )}
      </EdgeLabelRenderer>
    </g>
  );
}

export default BaseEdge;
