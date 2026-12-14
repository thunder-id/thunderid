// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, Drawer, IconButton, Tooltip} from '@wso2/oxygen-ui';
import {ChevronRightIcon} from '@wso2/oxygen-ui-icons-react';
import {memo, type HTMLAttributes, type ReactElement, type ReactNode} from 'react';

/**
 * Props interface of {@link BuilderLayout}
 */
export interface BuilderLayoutProps extends HTMLAttributes<HTMLDivElement> {
  /**
   * Whether the side panel is currently open.
   * @defaultValue true
   */
  open?: boolean;
  /**
   * Callback invoked when the panel expand/collapse toggle is clicked.
   */
  onPanelToggle: () => void;
  /**
   * Width in pixels of the side panel drawer.
   * @defaultValue 350
   */
  panelWidth?: number;
  /**
   * Content rendered inside the sliding drawer panel.
   */
  panelContent?: ReactNode;
  /**
   * Tooltip label shown on the floating expand button (visible only when panel is collapsed).
   * @defaultValue "Show panel"
   */
  expandTooltip?: string;
  /**
   * Additional sx overrides applied to the sliding panel Drawer's paper element.
   * Use to customise padding, overflow, border, display, etc. for specific builder contexts.
   */
  panelPaperSx?: object;
  /**
   * Main canvas / editor content rendered to the right of the panel.
   */
  children?: ReactNode;
  /**
   * Optional right-hand side panel content. Rendered to the right of the main content area, outside of the sliding drawer.
   */
  rightPanel?: ReactNode;
}

/**
 * Generic two-column builder layout with a collapsible left panel and a main content area.
 *
 * The left panel is rendered inside a persistent MUI Drawer that slides in/out.
 * A floating expand button appears when the panel is collapsed.
 *
 * @param props - Props injected to the component.
 * @returns The BuilderLayout component.
 */
function BuilderLayout({
  open = true,
  onPanelToggle,
  panelWidth = 350,
  panelContent = undefined,
  expandTooltip = 'Show panel',
  panelPaperSx = undefined,
  children = undefined,
  rightPanel = undefined,
  ...rest
}: BuilderLayoutProps): ReactElement {
  return (
    <Box sx={{width: '100%', height: '100%', display: 'flex', position: 'relative'}} {...rest}>
      {/* Floating expand button — visible only when panel is collapsed and has content */}
      {!open && panelContent && (
        <Tooltip title={expandTooltip} placement="right">
          <IconButton
            aria-label={expandTooltip}
            onClick={onPanelToggle}
            size="small"
            sx={{
              position: 'absolute',
              top: 16,
              left: 16,
              zIndex: 10,
              borderRadius: 1,
              '&:hover': {
                backgroundColor: 'action.hover',
              },
            }}
          >
            <ChevronRightIcon size={16} />
          </IconButton>
        </Tooltip>
      )}

      {/* Sliding side panel */}
      <Drawer
        variant="persistent"
        anchor="left"
        open={open ?? false}
        sx={{
          width: panelWidth,
          height: '100%',
          flexShrink: 0,
          transition: (theme) =>
            theme.transitions.create('width', {
              easing: open ? theme.transitions.easing.easeOut : theme.transitions.easing.sharp,
              duration: open ? theme.transitions.duration.enteringScreen : theme.transitions.duration.leavingScreen,
            }),
          ...(!open && {
            width: 0,
          }),
          '& .MuiDrawer-paper': {
            width: panelWidth,
            position: 'relative',
            border: 'none',
            overflow: 'scroll',
            p: 2,
            gap: 1,
            ...(panelPaperSx ?? {}),
          },
        }}
      >
        {panelContent}
      </Drawer>

      {/* Main content area (canvas / editor) */}
      <Box
        component="main"
        sx={{
          flexGrow: 1,
          height: '100%',
          position: 'relative',
          transition: (theme) =>
            theme.transitions.create(['margin', 'width'], {
              easing: open ? theme.transitions.easing.easeOut : theme.transitions.easing.sharp,
              duration: open ? theme.transitions.duration.enteringScreen : theme.transitions.duration.leavingScreen,
            }),
        }}
      >
        {children}
      </Box>
      {rightPanel}
    </Box>
  );
}

export default memo(BuilderLayout);
