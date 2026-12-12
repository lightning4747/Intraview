import { useEffect, useRef, useState } from 'react';
import { apiClient, ApiError, newIdempotencyKey } from '../api/client';
import type { ResumeDTO, UserDTO } from '../api/types';
import DotGrid from '../components/DotGrid';
import { CREDIT_COSTS, gateInterviewStart, hasSufficientCredits } from '../shared/credits';
import intraviewAvatarIdle from '../assets/intraview-avatar-idle.gif';
import './InterviewSetupScreen.css';

export interface ActiveInterviewSession {
  interviewId: string;
  roomToken: string;
  wsUrl: string;
  style: 'friendly' | 'realistic' | 'tough';
  questionCount: number;
  minutes: number;
  deviceId: string;
}

export interface InterviewSetupScreenProps {
  user: UserDTO;
  resume: ResumeDTO;
  onRefreshUser: () => void;
  start: (session: ActiveInterviewSession) => void;
  onInsufficientCredits: (requiredCredits: number) => void;
}

const lengths = [
  { label: '15 min', minutes: 15, questionCount: 5 },
  { label: '30 min', minutes: 30, questionCount: 8 },
  { label: '45 min', minutes: 45, questionCount: 10 },
] as const;

const styles = [
  { label: 'Friendly', value: 'friendly' },
  { label: 'Realistic', value: 'realistic' },
  { label: 'Tough', value: 'tough' },
] as const;

export default function InterviewSetupScreen({
  user,
  resume,
  onRefreshUser,
  start,
  onInsufficientCredits,
}: InterviewSetupScreenProps) {
  const [mic, setMic] = useState(false);
  const [micPending, setMicPending] = useState(false);
  const [sound, setSound] = useState(false);
  const [lenIdx, setLenIdx] = useState(1);
  const [styleIdx, setStyleIdx] = useState(1);
  const [level, setLevel] = useState(0);
  const [devices, setDevices] = useState<MediaDeviceInfo[]>([]);
  const [deviceId, setDeviceId] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const mountedRef = useRef(true);
  const meterTimerRef = useRef<number | undefined>(undefined);
  const micStreamRef = useRef<MediaStream | null>(null);
  const micContextRef = useRef<AudioContext | null>(null);
  const micSourceRef = useRef<MediaStreamAudioSourceNode | null>(null);
  const chimeContextRef = useRef<AudioContext | null>(null);
  const idempotencyKeyRef = useRef<string>(newIdempotencyKey());

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      window.clearInterval(meterTimerRef.current);
      micStreamRef.current?.getTracks().forEach((track) => track.stop());
      micContextRef.current?.close().catch(() => {});
      chimeContextRef.current?.close().catch(() => {});
    };
  }, []);

  // Rotate idempotency key when user intentionally changes interview parameters.
  useEffect(() => {
    idempotencyKeyRef.current = newIdempotencyKey();
  }, [resume.id, lenIdx, styleIdx]);

  async function allowMic(selectedDeviceId = '') {
    if (micPending || busy) return;
    setError('');
    setMicPending(true);
    try {
      const mediaDevices = navigator.mediaDevices;
      if (!mediaDevices) {
        throw new Error('Open Intraview over HTTPS or localhost to use your microphone.');
      }
      const stream = await mediaDevices.getUserMedia({
        audio: selectedDeviceId ? { deviceId: { exact: selectedDeviceId } } : true,
      });
      if (!mountedRef.current) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }

      window.clearInterval(meterTimerRef.current);
      micStreamRef.current?.getTracks().forEach((t) => t.stop());
      micStreamRef.current = stream;

      const ctx = (micContextRef.current ??= new AudioContext());
      await ctx.resume();
      if (!mountedRef.current) return;

      const analyser = ctx.createAnalyser();
      const source = ctx.createMediaStreamSource(stream);
      source.connect(analyser);
      micSourceRef.current?.disconnect();
      micSourceRef.current = source;

      const samples = new Float32Array(analyser.fftSize);
      meterTimerRef.current = window.setInterval(() => {
        analyser.getFloatTimeDomainData(samples);
        let sum = 0;
        for (let i = 0; i < samples.length; i += 1) {
          const s = samples[i] ?? 0;
          sum += s * s;
        }
        const energy = sum / samples.length;
        setLevel(Math.min(1, Math.sqrt(energy) * 8));
      }, 100);

      const track = stream.getAudioTracks()[0];
      if (track) {
        track.addEventListener('ended', () => {
          if (mountedRef.current && micStreamRef.current === stream) {
            window.clearInterval(meterTimerRef.current);
            setMic(false);
            setError('Your microphone disconnected. Reconnect it and try again.');
          }
        });
      }

      const inputs = (await mediaDevices.enumerateDevices()).filter(
        (d) => d.kind === 'audioinput',
      );
      if (mountedRef.current) {
        setMic(true);
        setDevices(inputs);
        setDeviceId(track?.getSettings().deviceId || selectedDeviceId);
      }
    } catch (err: unknown) {
      if (!mountedRef.current) return;
      const hasLive = Boolean(
        micStreamRef.current?.getAudioTracks().some((t) => t.readyState === 'live') &&
          micSourceRef.current,
      );
      setMic(hasLive);
      if (err instanceof DOMException && err.name === 'NotAllowedError') {
        setError('Allow microphone access in your browser and try again.');
      } else if (err instanceof DOMException && err.name === 'NotFoundError') {
        setError('Connect a microphone, then try again.');
      } else {
        setError(err instanceof Error ? err.message : 'Could not access microphone.');
      }
    } finally {
      if (mountedRef.current) setMicPending(false);
    }
  }

  async function playSound() {
    try {
      const ctx = (chimeContextRef.current ??= new AudioContext());
      await ctx.resume();
      const oscillator = ctx.createOscillator();
      const gain = ctx.createGain();
      const now = ctx.currentTime;
      oscillator.frequency.value = 660;
      gain.gain.setValueAtTime(0.001, now);
      gain.gain.exponentialRampToValueAtTime(0.2, now + 0.04);
      gain.gain.exponentialRampToValueAtTime(0.001, now + 0.32);
      oscillator.connect(gain).connect(ctx.destination);
      oscillator.start(now);
      oscillator.stop(now + 0.33);
      setSound(true);
      setError('');
    } catch {
      setError('The test sound could not play. Check your audio output.');
    }
  }

  async function begin() {
    if (!mic || micPending || busy) return;
    if (!gateInterviewStart(user.creditBalance, onInsufficientCredits)) return;
    setBusy(true);
    setError('');

    const chosenLen = lengths[lenIdx] ?? lengths[1];
    const chosenStyle = styles[styleIdx] ?? styles[1];

    try {
      // Best-effort warmup to wake the voice worker before creating the room.
      await apiClient.warmupInterview().catch(() => undefined);

      const res = await apiClient.startInterview(
        {
          resumeId: resume.id,
          style: chosenStyle.value,
          questionCount: chosenLen.questionCount,
        },
        idempotencyKeyRef.current,
      );

      if (!mountedRef.current) return;
      idempotencyKeyRef.current = newIdempotencyKey();
      onRefreshUser();
      start({
        interviewId: res.interviewId,
        roomToken: res.roomToken,
        wsUrl: res.wsUrl,
        style: chosenStyle.value,
        questionCount: chosenLen.questionCount,
        minutes: chosenLen.minutes,
        deviceId,
      });
    } catch (err: unknown) {
      if (!mountedRef.current) return;
      if (err instanceof ApiError) {
        setError(err.detail);
        if (err.status === 402) {
          onRefreshUser();
          onInsufficientCredits(CREDIT_COSTS.interview);
        }
      } else {
        setError(err instanceof Error ? err.message : 'Could not start interview.');
      }
    } finally {
      if (mountedRef.current) setBusy(false);
    }
  }

  const chosenLen = lengths[lenIdx] ?? lengths[1];
  const chosenStyle = styles[styleIdx] ?? styles[1];
  const canStart = hasSufficientCredits(user.creditBalance, CREDIT_COSTS.interview);
  const levelBars = Array.from({ length: 40 }, (_, i) => ({
    h: i < level * 40 ? 70 : 15,
    bg: i < level * 40 ? '#2B4CFF' : '#CFCFC7',
  }));

  return (
    <div
      style={{
        position: 'relative',
        minHeight: '100vh',
        overflow: 'hidden',
        fontFamily: "'Archivo', system-ui, sans-serif",
        color: '#111111',
        background:
          'radial-gradient(ellipse 60% 45% at 80% 10%, rgba(143,124,255,0.16), rgba(143,124,255,0) 70%), radial-gradient(ellipse 50% 40% at 0% 100%, rgba(43,76,255,0.08), rgba(43,76,255,0) 70%), #FAFAF7',
      }}
    >
      <DotGrid
        className="setup-dots"
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#7B5CFF"
        proximity={130}
        shockRadius={220}
        shockStrength={4}
        swell={1.4}
        opacity={0.7}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />

      <div
        style={{
          position: 'relative',
          zIndex: 2,
          maxWidth: '1180px',
          margin: '0 auto',
          padding: '28px 24px 64px',
          boxSizing: 'border-box',
          display: 'flex',
          flexDirection: 'column',
          gap: '32px',
        }}
      >
        <header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: '12px',
            flexWrap: 'wrap',
          }}
        >
          <a
            href="#/"
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '8px',
              height: '44px',
              padding: '0 16px',
              borderRadius: '12px',
              background: '#FFFFFF',
              border: '1px solid #111111',
              textDecoration: 'none',
              fontSize: '16px',
              color: '#111111',
            }}
          >
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
              strokeLinejoin="round"
              aria-hidden="true"
            >
              <path d="M15 18 9 12l6-6" />
            </svg>
            Back
          </a>
          <span
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '8px',
              height: '36px',
              padding: '0 14px',
              borderRadius: '999px',
              background: '#7B5CFF',
              color: '#FFFFFF',
              font: "700 12px 'JetBrains Mono', monospace",
              letterSpacing: '0.06em',
            }}
          >
            VOICE PRACTICE
          </span>
        </header>

        <section
          style={{ display: 'flex', flexDirection: 'column', gap: '12px', maxWidth: '720px' }}
        >
          <span
            style={{
              font: "700 12px 'JetBrains Mono', monospace",
              letterSpacing: '0.12em',
              color: '#7B5CFF',
            }}
          >
            AI INTERVIEW · SETUP
          </span>
          <h1
            style={{
              margin: '0',
              fontWeight: 800,
              fontSize: 'clamp(40px, 5vw, 68px)',
              letterSpacing: '-0.04em',
              lineHeight: 1,
            }}
          >
            quick check before we start.
          </h1>
          <p style={{ margin: '0', fontSize: '18px', lineHeight: 1.5, color: '#55554F' }}>
            Intraview will speak with you out loud and ask questions based on {resume.title}. Make
            sure it can hear you.
          </p>
        </section>

        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '20px', alignItems: 'flex-start' }}>
          <div
            style={{
              flex: '999 1 560px',
              minWidth: '0',
              display: 'flex',
              flexDirection: 'column',
              gap: '14px',
            }}
          >
            <article
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: '16px',
                padding: '22px',
                borderRadius: '18px',
                background: '#FFFFFF',
                border: `1.5px solid ${mic ? 'rgba(43,76,255,0.6)' : 'rgba(255,90,54,0.5)'}`,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: '14px', flexWrap: 'wrap' }}>
                <span
                  aria-hidden="true"
                  style={{
                    width: '44px',
                    height: '44px',
                    borderRadius: '12px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: '#111111',
                    color: '#FFFFFF',
                    flex: 'none',
                  }}
                >
                  <svg
                    width="20"
                    height="20"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  >
                    <rect x="9" y="3" width="6" height="11" rx="3" />
                    <path d="M5 11a7 7 0 0 0 14 0" />
                    <path d="M12 18v3" />
                  </svg>
                </span>
                <div
                  style={{
                    flex: '1 1 220px',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: '2px',
                  }}
                >
                  <span style={{ fontSize: '19px', fontWeight: 500 }}>
                    Microphone{' '}
                    <span
                      style={{
                        font: "700 11px 'JetBrains Mono', monospace",
                        color: '#D93A0E',
                        marginLeft: '6px',
                      }}
                    >
                      REQUIRED
                    </span>
                  </span>
                  <span style={{ fontSize: '15px', color: '#55554F' }}>
                    {mic
                      ? 'Connected. Speak normally to test your level.'
                      : 'Intraview needs to hear your answers. Your browser will ask for permission.'}
                  </span>
                </div>
                {!mic ? (
                  <button
                    type="button"
                    disabled={micPending}
                    onClick={() => allowMic()}
                    style={{
                      height: '44px',
                      padding: '0 18px',
                      borderRadius: '10px',
                      border: '0',
                      background: '#111111',
                      color: '#FFFFFF',
                      font: "500 16px 'Archivo', sans-serif",
                      cursor: 'pointer',
                    }}
                  >
                    {micPending ? 'Waiting for microphone…' : 'Allow microphone'}
                  </button>
                ) : (
                  <span
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      gap: '6px',
                      font: "700 12px 'JetBrains Mono', monospace",
                      color: '#111111',
                    }}
                  >
                    <svg
                      width="14"
                      height="14"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2.6"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M20 6 9 17l-5-5" />
                    </svg>
                    ALLOWED
                  </span>
                )}
              </div>

              {mic && (
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    gap: '10px',
                    padding: '14px',
                    borderRadius: '12px',
                    background: '#FFFFFF',
                  }}
                >
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '10px',
                      flexWrap: 'wrap',
                    }}
                  >
                    <label
                      htmlFor="mic-select"
                      style={{
                        font: "700 11px 'JetBrains Mono', monospace",
                        letterSpacing: '0.08em',
                        color: '#55554F',
                      }}
                    >
                      INPUT
                    </label>
                    <select
                      id="mic-select"
                      value={deviceId}
                      disabled={busy}
                      onChange={(e) => allowMic(e.target.value)}
                      style={{
                        height: '36px',
                        padding: '0 10px',
                        borderRadius: '8px',
                        border: '1px solid #111111',
                        background: '#FFFFFF',
                        color: '#111111',
                        font: "400 14px 'Archivo', sans-serif",
                      }}
                    >
                      {devices.map((device, i) => (
                        <option key={device.deviceId} value={device.deviceId}>
                          {device.label || `Microphone ${i + 1}`}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div
                    role="img"
                    aria-label="Microphone level"
                    style={{ display: 'flex', alignItems: 'flex-end', gap: '3px', height: '40px' }}
                  >
                    {levelBars.map((bar, idx) => (
                      <span
                        key={idx}
                        style={{
                          flex: 1,
                          height: `${bar.h}%`,
                          minHeight: '3px',
                          borderRadius: '2px',
                          background: bar.bg,
                          transition: 'height .12s',
                        }}
                      />
                    ))}
                  </div>
                  <span style={{ fontSize: '14px', color: '#55554F' }}>
                    Say “hi Intraview” — the bars should move.
                  </span>
                </div>
              )}
            </article>

            <article
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: '14px',
                flexWrap: 'wrap',
                padding: '22px',
                borderRadius: '18px',
                background: '#FFFFFF',
                border: '2px solid #111111',
                boxShadow: '4px 4px 0 #111111',
              }}
            >
              <span
                aria-hidden="true"
                style={{
                  width: '44px',
                  height: '44px',
                  borderRadius: '12px',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  background: '#EDEDE7',
                  color: '#111111',
                  flex: 'none',
                }}
              >
                <svg
                  width="20"
                  height="20"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="2"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                >
                  <path d="M11 5 6 9H3v6h3l5 4V5Z" />
                  <path d="M15.5 8.5a5 5 0 0 1 0 7" />
                  <path d="M18.5 5.5a9 9 0 0 1 0 13" />
                </svg>
              </span>
              <div
                style={{
                  flex: '1 1 220px',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '2px',
                }}
              >
                <span style={{ fontSize: '19px', fontWeight: 500 }}>Speakers or headphones</span>
                <span style={{ fontSize: '15px', color: '#55554F' }}>
                  {sound
                    ? 'Played a short chime — if you heard it, you’re set.'
                    : 'Play a quick sound to check your volume.'}
                </span>
              </div>
              <button
                type="button"
                onClick={playSound}
                style={{
                  height: '44px',
                  padding: '0 18px',
                  borderRadius: '10px',
                  border: '1.5px solid #111111',
                  background: 'transparent',
                  color: '#111111',
                  font: "500 16px 'Archivo', sans-serif",
                  cursor: 'pointer',
                }}
              >
                {sound ? 'Play again' : 'Play test sound'}
              </button>
            </article>

            <article
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: '18px',
                padding: '22px',
                borderRadius: '18px',
                background: '#FFFFFF',
                border: '2px solid #111111',
                boxShadow: '4px 4px 0 #111111',
              }}
            >
              <span
                style={{
                  font: "700 12px 'JetBrains Mono', monospace",
                  letterSpacing: '0.1em',
                  color: '#55554F',
                }}
              >
                INTERVIEW SETTINGS
              </span>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))',
                  gap: '18px',
                }}
              >
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  <span style={{ fontSize: '15px', color: '#55554F' }}>Length</span>
                  <div role="radiogroup" aria-label="Interview length" style={{ display: 'flex', gap: '6px' }}>
                    {lengths.map((item, idx) => {
                      const on = lenIdx === idx;
                      return (
                        <button
                          key={item.label}
                          type="button"
                          role="radio"
                          aria-checked={on}
                          onClick={() => {
                            if (!busy) setLenIdx(idx);
                          }}
                          style={{
                            flex: 1,
                            height: '44px',
                            borderRadius: '10px',
                            border: '0',
                            cursor: 'pointer',
                            font: "500 15px 'Archivo', sans-serif",
                            background: on ? '#111111' : '#EDEDE7',
                            color: on ? '#FFFFFF' : '#111111',
                          }}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  <span style={{ fontSize: '15px', color: '#55554F' }}>Interviewer style</span>
                  <div role="radiogroup" aria-label="Interviewer style" style={{ display: 'flex', gap: '6px' }}>
                    {styles.map((item, idx) => {
                      const on = styleIdx === idx;
                      return (
                        <button
                          key={item.value}
                          type="button"
                          role="radio"
                          aria-checked={on}
                          onClick={() => {
                            if (!busy) setStyleIdx(idx);
                          }}
                          style={{
                            flex: 1,
                            height: '44px',
                            borderRadius: '10px',
                            border: '0',
                            cursor: 'pointer',
                            font: "500 15px 'Archivo', sans-serif",
                            background: on ? '#111111' : '#EDEDE7',
                            color: on ? '#FFFFFF' : '#111111',
                          }}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>
              </div>
            </article>
          </div>

          <aside
            style={{
              flex: '1 1 340px',
              display: 'flex',
              flexDirection: 'column',
              gap: '18px',
              padding: '24px',
              borderRadius: '22px',
              background: '#FFFFFF',
              border: '2px solid #111111',
              boxShadow: '6px 6px 0 #7B5CFF',
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'center', padding: '18px 0 6px' }}>
              <img
                src={intraviewAvatarIdle}
                alt="Intraview, your AI interviewer"
                style={{
                  width: '168px',
                  height: '168px',
                  borderRadius: '22px',
                  border: '2px solid #111111',
                  boxShadow: '5px 5px 0 #111111',
                  objectFit: 'cover',
                  background: '#FFFFFF',
                }}
              />
            </div>

            <div style={{ textAlign: 'center', display: 'flex', flexDirection: 'column', gap: '4px' }}>
              <span style={{ fontSize: '24px', fontWeight: 500, letterSpacing: '-0.02em' }}>
                Intraview
              </span>
              <span style={{ fontSize: '15px', color: '#55554F' }}>
                your interviewer · {chosenStyle.value}
              </span>
            </div>

            <ul
              style={{
                margin: '0',
                padding: '0',
                listStyle: 'none',
                display: 'flex',
                flexDirection: 'column',
                gap: '10px',
                fontSize: '15px',
                lineHeight: 1.45,
                color: '#3A3A35',
              }}
            >
              <li style={{ display: 'flex', gap: '10px' }}>
                <span
                  style={{
                    font: "700 12px 'JetBrains Mono', monospace",
                    color: '#7B5CFF',
                    paddingTop: '2px',
                  }}
                >
                  01
                </span>
                About {chosenLen.questionCount} questions over {chosenLen.label}, drawn from your
                resume
              </li>
              <li style={{ display: 'flex', gap: '10px' }}>
                <span
                  style={{
                    font: "700 12px 'JetBrains Mono', monospace",
                    color: '#7B5CFF',
                    paddingTop: '2px',
                  }}
                >
                  02
                </span>
                Speak naturally. Your words appear in the live transcript as you answer.
              </li>
              <li style={{ display: 'flex', gap: '10px' }}>
                <span
                  style={{
                    font: "700 12px 'JetBrains Mono', monospace",
                    color: '#7B5CFF',
                    paddingTop: '2px',
                  }}
                >
                  03
                </span>
                If no worker joins or the call drops before your first answer, your credit is
                refunded automatically.
              </li>
            </ul>

            <section className="setup-credits" aria-labelledby="setup-credits-heading">
              <div className="setup-credits__header">
                <h2 id="setup-credits-heading">Interview credits</h2>
                <span>{user.creditBalance} available</span>
              </div>
              <p>Starting an interview reserves {CREDIT_COSTS.interview} credits.</p>
            </section>

            {error && (
              <p className="intraview-error" role="alert">
                {error}
              </p>
            )}

            <button
              type="button"
              className="intraview-inline-button setup-start"
              disabled={busy || micPending || !mic}
              onClick={begin}
            >
              {busy
                ? 'Preparing your interview…'
                : !mic
                  ? 'Allow your microphone to start'
                  : !canStart
                    ? '3 credits required to start'
                    : 'Start interview'}
            </button>

            <span style={{ textAlign: 'center', fontSize: '13px', color: '#55554F' }}>
              LiveKit carries the call. Groq and OpenRouter power transcription and feedback.
            </span>
          </aside>
        </div>
      </div>
    </div>
  );
}
