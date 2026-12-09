// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {FlowTimer, type FlowTimerRenderProps} from '@thunderid/react';
import {cn} from '@thunderid/utils';
import {Alert, Typography} from '@wso2/oxygen-ui';
import {useEffect, useRef, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';

/**
 * Props for the TimerAdapter component.
 */
interface TimerAdapterProps {
  /** Duration in seconds until the step expires */
  expiresIn: number;
  /** Text template with {time} placeholder, resolved from the component label */
  textTemplate?: string;
  /** What the timer says once it runs out. Without it the timer shows its own timed-out text. */
  expiredText?: string;
  /**
   * Called once when the timer runs out, such as to ask the server for a new QR code. Held back while a
   * submission is in flight, whose response replaces the step anyway.
   */
  onExpired?: () => void;
  /** Whether a submission is in flight. */
  isLoading?: boolean;
  /**
   * Changes with each response of the step. A new response restarts the countdown even when it carries the same
   * duration as the last one, as a new QR code does.
   */
  restartKey?: unknown;
}

/**
 * Reports once that the timer ran out. It is mounted only while the timer shows its expired state.
 */
function ExpiryReporter({onExpired}: {onExpired: () => void}): null {
  useEffect(() => {
    onExpired();
  }, [onExpired]);

  return null;
}

/**
 * Oxygen-UI styled timer adapter.
 *
 * Uses the SDK's `FlowTimer` render-prop component to manage
 * the countdown, then renders oxygen-ui styled text.
 */
export default function TimerAdapter({
  expiresIn,
  textTemplate = 'Time remaining: {time}',
  expiredText = undefined,
  onExpired = undefined,
  isLoading = false,
  restartKey = undefined,
}: TimerAdapterProps): JSX.Element {
  const {t} = useTranslation();
  // The caller derives expiresIn from the clock on every render, so it collapses to zero once the
  // deadline passes and FlowTimer stops rendering. Hold the last active duration to keep the expired
  // state on screen while the step it belongs to is still being submitted. A new duration replaces
  // it, so a later step still gets its own countdown.
  const [activeExpiresIn, setActiveExpiresIn] = useState<number>(expiresIn);
  const [countdown, setCountdown] = useState<number>(0);
  const [lastRestartKey, setLastRestartKey] = useState<unknown>(restartKey);
  if (restartKey !== lastRestartKey) {
    setLastRestartKey(restartKey);
    if (expiresIn > 0) {
      setActiveExpiresIn(expiresIn);
      setCountdown((current: number) => current + 1);
    }
  } else if (expiresIn > 0 && expiresIn !== activeExpiresIn) {
    setActiveExpiresIn(expiresIn);
  }

  // Reports each countdown's expiry once, even where React runs an effect twice.
  const reportedCountdown = useRef<number | null>(null);
  const reportExpiry = (): void => {
    if (onExpired && reportedCountdown.current !== countdown) {
      reportedCountdown.current = countdown;
      onExpired();
    }
  };

  const renderExpired = (): JSX.Element => (
    <>
      <Alert className={cn('Flow--timer', 'Alert--root')} severity="warning" sx={{mt: 1}}>
        <Typography className={cn('Text--body2')} variant="body2">
          {expiredText ?? t('elements:display.timer.timed_out', 'Timed out')}
        </Typography>
      </Alert>
      {onExpired && !isLoading && <ExpiryReporter onExpired={reportExpiry} />}
    </>
  );

  // FlowTimer renders nothing for a duration of zero, so a timer with an expiry action that arrives already run
  // out, such as a step received with under a second left, shows its expired state and reports it here.
  if (onExpired && activeExpiresIn <= 0) {
    return renderExpired();
  }

  return (
    <FlowTimer key={countdown} expiresIn={activeExpiresIn}>
      {({isExpired, formattedTime}: FlowTimerRenderProps) =>
        isExpired ? (
          renderExpired()
        ) : (
          <Typography className={cn('Flow--timer', 'Text--body2')} variant="body2" sx={{color: 'warning.main', mt: 1}}>
            {textTemplate.replace('{time}', formattedTime)}
          </Typography>
        )
      }
    </FlowTimer>
  );
}
