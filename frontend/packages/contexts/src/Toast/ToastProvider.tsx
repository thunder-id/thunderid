// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Alert, Box, Snackbar, Stack} from '@wso2/oxygen-ui';
import {useState, useCallback, useMemo, useRef} from 'react';
import type {SyntheticEvent, PropsWithChildren, JSX} from 'react';
import ToastContext, {type ToastSeverity} from './ToastContext';

/**
 * A toast in the stack.
 */
interface Toast {
  id: number;
  message: string;
  severity: ToastSeverity;
  durationMs: number;
}

const DEFAULT_TOAST_DURATION_MS = 6000;

// Older toasts are dropped once the stack is full, so a burst of toasts cannot cover the page.
const DEFAULT_MAX_TOASTS = 3;

/**
 * One toast in the stack. Its Snackbar owns the auto-hide timer, which pauses while the toast is
 * hovered or the window is in the background, and closes on Escape. The toast asks to be removed
 * once its exit transition has finished.
 */
function ToastItem({toast, onRemove}: {toast: Toast; onRemove: (id: number) => void}): JSX.Element {
  const [open, setOpen] = useState(true);

  const handleClose = (_event?: SyntheticEvent | Event | null, reason?: string): void => {
    if (reason === 'clickaway') return;
    setOpen(false);
  };

  return (
    <Snackbar
      open={open}
      autoHideDuration={toast.durationMs}
      onClose={handleClose}
      slotProps={{transition: {onExited: () => onRemove(toast.id)}}}
      // The surrounding stack positions the toasts, so each one stays in its place in the column.
      sx={{position: 'static', transform: 'none'}}
    >
      <Alert
        onClose={handleClose}
        severity={toast.severity}
        // Long unbroken text such as a URL would otherwise push past the toast's edge.
        sx={{width: '100%', '& .MuiAlert-message': {overflowWrap: 'anywhere'}}}
      >
        {toast.message}
      </Alert>
    </Snackbar>
  );
}

/**
 * Props for the ToastProvider component.
 *
 * @public
 */
export type ToastProviderProps = PropsWithChildren<{
  /** The most toasts shown at once. When a new one arrives, the oldest is dropped. Defaults to 3. */
  maxToasts?: number;
}>;

/**
 * React context provider component that enables toast notifications throughout the application.
 *
 * This component stacks up to `maxToasts` notifications (three by default) at the bottom-right of
 * the viewport, newest at the bottom, each hiding after its own duration. It exposes a `showToast` function via `ToastContext` so
 * that any descendant component or hook can trigger a notification without needing to manage
 * local state.
 *
 * Wrap your application (or a subtree) with this provider and consume notifications using
 * the `useToast` hook.
 *
 * @example
 * Basic setup in the application root:
 * ```tsx
 * import ToastProvider from './ToastProvider';
 *
 * function App() {
 *   return (
 *     <ToastProvider>
 *       <Routes />
 *     </ToastProvider>
 *   );
 * }
 * ```
 *
 * @example
 * Triggering a toast from a mutation hook:
 * ```ts
 * import useToast from './useToast';
 *
 * function useCreateItem() {
 *   const { showToast } = useToast();
 *
 *   return useMutation({
 *     mutationFn: createItem,
 *     onSuccess: () => showToast('Item created successfully.', 'success'),
 *     onError: () => showToast('Failed to create item.', 'error'),
 *   });
 * }
 * ```
 *
 * @public
 */
export default function ToastProvider({
  children = null,
  maxToasts = DEFAULT_MAX_TOASTS,
}: ToastProviderProps): JSX.Element {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextToastId = useRef(0);

  const showToast = useCallback(
    (message: string, severity: ToastSeverity = 'success', durationMs: number = DEFAULT_TOAST_DURATION_MS): void => {
      nextToastId.current += 1;
      const toast = {id: nextToastId.current, message, severity, durationMs};
      setToasts((prev) => [...prev, toast].slice(-maxToasts));
    },
    [maxToasts],
  );

  const removeToast = useCallback((id: number): void => {
    setToasts((prev) => prev.filter((toast) => toast.id !== id));
  }, []);

  const contextValue = useMemo(() => ({showToast}), [showToast]);

  return (
    <ToastContext.Provider value={contextValue}>
      {children}
      {toasts.length > 0 && (
        // A fixed width wraps long messages onto more lines instead of stretching every toast across the page.
        <Box
          sx={(theme) => ({
            position: 'fixed',
            bottom: theme.spacing(3),
            right: theme.spacing(3),
            zIndex: 'snackbar',
            width: `min(400px, calc(100% - ${theme.spacing(6)}))`,
          })}
        >
          <Stack spacing={1}>
            {toasts.map((toast) => (
              <ToastItem key={toast.id} toast={toast} onRemove={removeToast} />
            ))}
          </Stack>
        </Box>
      )}
    </ToastContext.Provider>
  );
}
