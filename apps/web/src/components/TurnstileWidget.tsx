import { useEffect, useRef, useState } from 'react';

interface TurnstileApi {
  render: (
    container: HTMLElement,
    options: {
      sitekey: string;
      theme?: 'light' | 'dark' | 'auto';
      callback: (token: string) => void;
      'expired-callback'?: () => void;
      'error-callback'?: () => void;
    },
  ) => string;
  remove: (widgetId: string) => void;
  reset: (widgetId: string) => void;
}

declare global {
  interface Window {
    turnstile?: TurnstileApi;
  }
}

const TURNSTILE_SCRIPT_URL =
  'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';
// Cloudflare's documented always-pass testing site key for local development when VITE_TURNSTILE_SITE_KEY is unset.
const DEV_TEST_SITE_KEY = '1x00000000000000000000AA';

let scriptPromise: Promise<TurnstileApi> | null = null;

function loadTurnstileScript(): Promise<TurnstileApi> {
  if (window.turnstile) {
    return Promise.resolve(window.turnstile);
  }
  if (!scriptPromise) {
    scriptPromise = new Promise<TurnstileApi>((resolve, reject) => {
      const existing = document.querySelector<HTMLScriptElement>(
        `script[src="${TURNSTILE_SCRIPT_URL}"]`,
      );
      if (existing) {
        existing.addEventListener('load', () => {
          if (window.turnstile) resolve(window.turnstile);
          else reject(new Error('Turnstile failed to initialize.'));
        });
        existing.addEventListener('error', () => reject(new Error('Turnstile script failed to load.')));
        return;
      }

      const script = document.createElement('script');
      script.src = TURNSTILE_SCRIPT_URL;
      script.async = true;
      script.defer = true;
      script.onload = () => {
        if (window.turnstile) resolve(window.turnstile);
        else reject(new Error('Turnstile failed to initialize.'));
      };
      script.onerror = () => reject(new Error('Turnstile verification could not load.'));
      document.head.append(script);
    }).catch((err) => {
      scriptPromise = null;
      throw err;
    });
  }
  return scriptPromise;
}

export interface TurnstileWidgetProps {
  resetKey: number;
  onToken: (token: string) => void;
}

export default function TurnstileWidget({ resetKey, onToken }: TurnstileWidgetProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const widgetIdRef = useRef<string | null>(null);
  const onTokenRef = useRef(onToken);
  onTokenRef.current = onToken;

  const [loadError, setLoadError] = useState('');
  const configuredSiteKey = import.meta.env.VITE_TURNSTILE_SITE_KEY?.trim() || '';
  const bypassLocalDev = !configuredSiteKey && import.meta.env.DEV;
  const siteKey = configuredSiteKey || DEV_TEST_SITE_KEY;

  useEffect(() => {
    if (bypassLocalDev) {
      onTokenRef.current('dev-turnstile-token');
      return;
    }
    let cancelled = false;
    setLoadError('');

    loadTurnstileScript()
      .then((turnstile) => {
        if (cancelled || !containerRef.current) return;
        if (widgetIdRef.current) {
          turnstile.remove(widgetIdRef.current);
          widgetIdRef.current = null;
        }
        widgetIdRef.current = turnstile.render(containerRef.current, {
          sitekey: siteKey,
          theme: 'light',
          callback: (token) => onTokenRef.current(token),
          'expired-callback': () => onTokenRef.current(''),
          'error-callback': () => onTokenRef.current(''),
        });
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : 'Turnstile unavailable.');
        }
      });

    return () => {
      cancelled = true;
      if (widgetIdRef.current && window.turnstile) {
        window.turnstile.remove(widgetIdRef.current);
        widgetIdRef.current = null;
      }
    };
  }, [bypassLocalDev, siteKey]);

  useEffect(() => {
    if (bypassLocalDev) {
      onTokenRef.current('dev-turnstile-token');
      return;
    }
    if (resetKey > 0 && widgetIdRef.current && window.turnstile) {
      onTokenRef.current('');
      window.turnstile.reset(widgetIdRef.current);
    }
  }, [bypassLocalDev, resetKey]);

  if (bypassLocalDev) {
    return (
      <p
        style={{
          margin: 0,
          padding: '8px 12px',
          border: '1.5px solid #111111',
          borderRadius: '8px',
          background: '#EDEDE7',
          font: "600 12px/1.4 'JetBrains Mono', monospace",
          color: '#55554F',
        }}
      >
        TURNSTILE TEST MODE (LOCAL DEV)
      </p>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
      <div ref={containerRef} />
      {loadError && (
        <p className="intraview-error" role="alert" style={{ margin: 0, fontSize: '13px' }}>
          {loadError}
        </p>
      )}
    </div>
  );
}
