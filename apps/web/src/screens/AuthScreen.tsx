import { type FormEvent, useState } from 'react';
import { apiClient, ApiError } from '../api/client';
import type { UserDTO } from '../api/types';
import DotGrid from '../components/DotGrid';
import TurnstileWidget from '../components/TurnstileWidget';
import './AuthScreen.css';

export interface AuthScreenProps {
  onAuthenticated: (user: UserDTO) => void;
}

export default function AuthScreen({ onAuthenticated }: AuthScreenProps) {
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [turnstileToken, setTurnstileToken] = useState('');
  const [turnstileResetKey, setTurnstileResetKey] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!turnstileToken) {
      setError('Please complete the human verification check.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      const payload = { email: email.trim(), password, turnstileToken };
      const res =
        mode === 'register' ? await apiClient.register(payload) : await apiClient.login(payload);
      onAuthenticated(res.user);
    } catch (err: unknown) {
      const message =
        err instanceof ApiError
          ? err.detail
          : err instanceof Error
            ? err.message
            : 'Authentication failed.';
      setError(message);
      setTurnstileToken('');
      setTurnstileResetKey((k) => k + 1);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="auth-page">
      <DotGrid
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#2B4CFF"
        proximity={140}
        shockRadius={240}
        shockStrength={4}
        swell={1.4}
        opacity={0.7}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />

      <section className="auth-card" aria-labelledby="auth-heading">
        <div className="auth-brand">
          intraview<span>.</span>
        </div>

        <div>
          <h1
            id="auth-heading"
            style={{
              margin: '0 0 6px',
              fontSize: '28px',
              fontWeight: 800,
              letterSpacing: '-0.03em',
            }}
          >
            {mode === 'login' ? 'welcome back.' : 'create your account.'}
          </h1>
          <p style={{ margin: 0, fontSize: '15px', color: 'var(--intraview-ink-muted)' }}>
            {mode === 'login'
              ? 'Sign in to roast, rewrite, or practice your interview.'
              : 'New accounts start with free credits to try every flow.'}
          </p>
        </div>

        <div className="auth-tabs" role="group" aria-label="Authentication mode">
          <button
            type="button"
            aria-pressed={mode === 'login'}
            onClick={() => {
              setMode('login');
              setError('');
            }}
          >
            Log in
          </button>
          <button
            type="button"
            aria-pressed={mode === 'register'}
            onClick={() => {
              setMode('register');
              setError('');
            }}
          >
            Create account
          </button>
        </div>

        <form className="auth-form" onSubmit={handleSubmit}>
          <div className="auth-field">
            <label htmlFor="auth-email">Email</label>
            <input
              id="auth-email"
              type="email"
              required
              autoComplete="email"
              value={email}
              disabled={busy}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="you@example.com"
            />
          </div>

          <div className="auth-field">
            <label htmlFor="auth-password">Password (min 10 characters)</label>
            <div className="auth-password-wrap">
              <input
                id="auth-password"
                type={showPassword ? 'text' : 'password'}
                required
                minLength={10}
                maxLength={128}
                autoComplete={mode === 'register' ? 'new-password' : 'current-password'}
                value={password}
                disabled={busy}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="At least 10 characters"
              />
              <button
                type="button"
                className="auth-password-toggle"
                aria-label={showPassword ? 'Hide password' : 'Show password'}
                aria-pressed={showPassword}
                onClick={() => setShowPassword((v) => !v)}
              >
                {showPassword ? 'Hide' : 'Show'}
              </button>
            </div>
          </div>

          <TurnstileWidget resetKey={turnstileResetKey} onToken={setTurnstileToken} />

          {error && (
            <p className="intraview-error" role="alert" style={{ margin: 0, fontSize: '14px' }}>
              {error}
            </p>
          )}

          <button className="auth-submit" type="submit" disabled={busy || !turnstileToken}>
            {busy ? 'Signing in…' : mode === 'login' ? 'Log in' : 'Create account'}
          </button>
        </form>

        <p className="auth-disclosure">
          <strong>Third-party AI disclosure:</strong> Resume text is processed by{' '}
          <strong>OpenRouter</strong> for feedback and rewrites. Live voice interviews use{' '}
          <strong>LiveKit</strong>, <strong>OpenRouter</strong>, and <strong>Groq</strong>.
        </p>
      </section>
    </main>
  );
}
