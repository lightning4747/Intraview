import { useEffect } from 'react';
import { handleCreditModalKeyDown } from '../shared/credits';
import './OutOfCreditsModal.css';

export interface OutOfCreditsModalProps {
  open: boolean;
  creditBalance: number;
  requiredCredits?: number;
  onDismiss: () => void;
  onTopUp: () => void;
}

export default function OutOfCreditsModal({
  open,
  creditBalance,
  requiredCredits = 1,
  onDismiss,
  onTopUp,
}: OutOfCreditsModalProps) {
  useEffect(() => {
    if (!open || typeof window === 'undefined') return;
    const onKeyDown = (event: KeyboardEvent) => {
      handleCreditModalKeyDown(event, open, onDismiss);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onDismiss]);

  if (!open) {
    return null;
  }

  const safeBalance = Math.max(0, Number.isFinite(creditBalance) ? creditBalance : 0);
  const safeRequired = Math.max(1, Number.isFinite(requiredCredits) ? requiredCredits : 1);
  const isZero = safeBalance <= 0;
  const badgeText = isZero ? '0 / 0 CREDITS' : `${safeBalance} / ${safeRequired} CREDITS`;
  const percent = isZero ? 0 : Math.min(100, Math.round((safeBalance / safeRequired) * 100));
  const filledSegments = isZero ? 0 : Math.min(10, safeBalance);
  const balanceUnit = safeBalance === 1 ? 'CREDIT' : 'CREDITS';
  const batteryBarWidth = isZero ? 3 : Math.max(4, Math.round((percent / 100) * 34));

  return (
    <div
      className="ooc-backdrop"
      onClick={(event) => {
        if (event.target === event.currentTarget) {
          onDismiss();
        }
      }}
    >
      <div
        className="ooc-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby="out-of-credits-title"
        aria-describedby="out-of-credits-desc"
      >
        <div className="ooc-header">
          <span className="ooc-kicker">ACCOUNT STATUS &bull; SYSTEM ALERT</span>
          <div className="ooc-header__right">
            <span className="ooc-badge">{badgeText}</span>
            <button
              type="button"
              className="ooc-close"
              aria-label="Close popup"
              onClick={onDismiss}
            >
              &times;
            </button>
          </div>
        </div>

        <div className="ooc-copy">
          <h2 id="out-of-credits-title" className="ooc-title">
            {isZero ? "you're out of credits." : 'not enough credits.'}
          </h2>
          <p id="out-of-credits-desc" className="ooc-desc">
            {isZero ? (
              <>
                The AI interviewer needs juice to continue. You&apos;ve used up your free session
                credits.
                <br />
                Top up now to resume your mock interview, get roasted, and upgrade your skills.
              </>
            ) : (
              <>
                This action needs {safeRequired} credits and your current balance is {safeBalance}.
                <br />
                Top up now to resume your mock interview, get roasted, and upgrade your skills.
              </>
            )}
          </p>
        </div>

        <div className="ooc-banner">
          <svg
            className="ooc-pixel-art"
            viewBox="0 0 40 24"
            shapeRendering="crispEdges"
            aria-hidden="true"
          >
            {/* Pixel-art face outline */}
            <rect x="10" y="0" width="12" height="2" fill="#111111" />
            <rect x="6" y="2" width="4" height="2" fill="#111111" />
            <rect x="22" y="2" width="4" height="2" fill="#111111" />
            <rect x="4" y="4" width="2" height="2" fill="#111111" />
            <rect x="26" y="4" width="2" height="2" fill="#111111" />
            <rect x="2" y="6" width="2" height="12" fill="#111111" />
            <rect x="28" y="6" width="2" height="12" fill="#111111" />
            <rect x="4" y="18" width="2" height="2" fill="#111111" />
            <rect x="26" y="18" width="2" height="2" fill="#111111" />
            <rect x="6" y="20" width="4" height="2" fill="#111111" />
            <rect x="22" y="20" width="4" height="2" fill="#111111" />
            <rect x="10" y="22" width="12" height="2" fill="#111111" />

            {/* Eyes */}
            <rect x="9" y="10" width="2" height="4" fill="#111111" />
            <rect x="21" y="10" width="2" height="4" fill="#111111" />

            {/* Red blush cheeks */}
            <rect x="6" y="14" width="3" height="3" fill="#FF4A1C" />
            <rect x="23" y="14" width="3" height="3" fill="#FF4A1C" />

            {/* Frown */}
            <rect x="14" y="16" width="4" height="2" fill="#111111" />
            <rect x="12" y="17" width="2" height="2" fill="#111111" />
            <rect x="18" y="17" width="2" height="2" fill="#111111" />
            <rect x="10" y="18" width="2" height="2" fill="#111111" />
            <rect x="20" y="18" width="2" height="2" fill="#111111" />

            {/* Upper-right exhaustion pixel dots */}
            <rect x="33" y="0" width="2" height="5" fill="#111111" />
            <rect x="37" y="2" width="2" height="4" fill="#111111" />
            <rect x="35" y="6" width="2" height="2" fill="#111111" />
            <rect x="33" y="8" width="2" height="2" fill="#111111" />
          </svg>

          <div className="ooc-battery">
            <svg
              width="48"
              height="22"
              viewBox="0 0 48 22"
              fill="none"
              aria-hidden="true"
            >
              <rect
                x="1.5"
                y="2.5"
                width="41"
                height="17"
                rx="3"
                stroke="#111111"
                strokeWidth="2"
              />
              <rect x="43.5" y="7" width="3" height="8" rx="1.2" fill="#111111" />
              <rect
                x="5"
                y="6"
                width={batteryBarWidth}
                height="10"
                rx="1"
                fill="#111111"
              />
            </svg>
            <span className="ooc-battery__label">{percent}% CREDITS</span>
          </div>
        </div>

        <div className="ooc-meter-wrap">
          <div className="ooc-meter-label">
            CURRENT BALANCE: {safeBalance} {balanceUnit}
          </div>
          <div className="ooc-meter" role="img" aria-label={`Current balance ${safeBalance} ${balanceUnit}`}>
            {Array.from({ length: 10 }, (_, idx) => {
              const classes = ['ooc-meter__segment'];
              if (isZero && idx === 0) {
                classes.push('ooc-meter__segment--sliver');
              } else if (!isZero && idx < filledSegments) {
                classes.push('ooc-meter__segment--filled');
              }
              return <span key={idx} className={classes.join(' ')} />;
            })}
          </div>
        </div>

        <div className="ooc-actions">
          <button type="button" className="ooc-btn ooc-btn--secondary" onClick={onDismiss}>
            Dismiss
          </button>
          <button type="button" className="ooc-btn ooc-btn--primary" onClick={onTopUp}>
            Top up / Pricing
          </button>
        </div>
      </div>
    </div>
  );
}
