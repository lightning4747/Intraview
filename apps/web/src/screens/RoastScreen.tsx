import { type MouseEvent, useState } from 'react';
import type { ResumeDTO, RoastResult, SpiceLevel } from '../api/types';
import DotGrid from '../components/DotGrid';
import { gateImproveCtaClick, gateRoastSpiceChange } from '../shared/credits';
import landingRoastAccent from '../assets/landing-roast-accent.png';
import pendingRoastImg from '../assets/pending-roast.png';
import './RoastScreen.css';

export interface RoastScreenProps {
  resume: ResumeDTO;
  result: RoastResult;
  spiceLevel: SpiceLevel;
  onChangeSpice: (spice: SpiceLevel) => void;
  creditBalance: number;
  onInsufficientCredits: (requiredCredits: number) => void;
}

const spiceOptions: { id: SpiceLevel; label: string }[] = [
  { id: 'mild', label: 'Mild' },
  { id: 'medium', label: 'Medium' },
  { id: 'extra', label: 'Extra' },
];

export default function RoastScreen({
  resume,
  result,
  spiceLevel,
  onChangeSpice,
  creditBalance,
  onInsufficientCredits,
}: RoastScreenProps) {
  const [copyStatus, setCopyStatus] = useState('');

  const burnScore = Math.max(1, Math.min(10, result.burnScore || 1));
  const meter = Array.from({ length: 10 }, (_, i) => ({
    bg: i < burnScore ? (i > 6 ? '#B8300F' : '#FF4A1C') : 'rgba(14,14,12,0.15)',
  }));
  const ext = (resume.title.split('.').pop() || 'PDF').toUpperCase();

  async function copyRoast() {
    const text = [
      result.verdict,
      ...result.roasts.map((item) => `${item.section}: ${item.critique}`),
      result.closingNote,
    ]
      .filter(Boolean)
      .join('\n\n');
    try {
      await navigator.clipboard.writeText(text);
      setCopyStatus('Copied feedback to your clipboard.');
    } catch {
      setCopyStatus('Clipboard access is unavailable. Select the feedback to copy it.');
    }
  }

  return (
    <div
      style={{
        position: 'relative',
        minHeight: '100vh',
        overflow: 'hidden',
        fontFamily: "'Archivo', system-ui, sans-serif",
        color: '#111111',
        background:
          'radial-gradient(ellipse 70% 45% at 50% 0%, rgba(43,76,255,0.10), rgba(43,76,255,0) 70%), radial-gradient(ellipse 50% 40% at 100% 100%, rgba(255,90,54,0.10), rgba(255,90,54,0) 70%), #FAFAF7',
      }}
    >
      <DotGrid
        className="roast-dots"
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#FF4A1C"
        proximity={130}
        shockRadius={220}
        shockStrength={4}
        swell={1.4}
        opacity={0.7}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />

      <img
        className="roast-art roast-art--left"
        src={landingRoastAccent}
        alt=""
        aria-hidden="true"
      />
      <img
        className="roast-art roast-art--right"
        src={pendingRoastImg}
        alt=""
        aria-hidden="true"
      />

      <div
        style={{
          position: 'relative',
          zIndex: 2,
          maxWidth: '1120px',
          margin: '0 auto',
          padding: '28px 24px 72px',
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
            New upload
          </a>
          <span
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '10px',
              height: '44px',
              padding: '0 14px',
              borderRadius: '12px',
              background: '#FFFFFF',
              font: "500 13px 'JetBrains Mono', monospace",
              color: '#55554F',
            }}
          >
            <span
              style={{
                width: '22px',
                height: '26px',
                borderRadius: '4px',
                background: '#FF4A1C',
                color: '#fff',
                fontSize: '7px',
                display: 'flex',
                alignItems: 'flex-end',
                justifyContent: 'center',
                paddingBottom: '3px',
                boxSizing: 'border-box',
              }}
            >
              {ext}
            </span>
            {resume.title}
          </span>
        </header>

        <section
          style={{
            display: 'flex',
            alignItems: 'flex-end',
            justifyContent: 'space-between',
            gap: '28px',
            flexWrap: 'wrap',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', flex: '1 1 480px' }}>
            <span
              style={{
                font: "700 12px 'JetBrains Mono', monospace",
                letterSpacing: '0.12em',
                color: '#D93A0E',
              }}
            >
              ROAST MY RESUME
            </span>
            <h1
              style={{
                margin: '0',
                fontWeight: 800,
                fontSize: 'clamp(40px, 5vw, 68px)',
                letterSpacing: '-0.045em',
                lineHeight: 1,
              }}
            >
              the roast is served.
            </h1>
            <p
              style={{
                margin: '0',
                fontSize: '18px',
                lineHeight: 1.5,
                color: '#55554F',
                maxWidth: '560px',
              }}
            >
              Honest, a little mean, and entirely about the page — not you.
            </p>
          </div>

          <div
            role="group"
            aria-label="Spice level"
            style={{ display: 'flex', gap: '6px', background: '#EDEDE7', padding: '4px', borderRadius: '12px', border: '2px solid #111111' }}
          >
            {spiceOptions.map((opt) => {
              const active = spiceLevel === opt.id;
              return (
                <button
                  key={opt.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => {
                    gateRoastSpiceChange(
                      spiceLevel,
                      opt.id,
                      creditBalance,
                      onChangeSpice,
                      onInsufficientCredits,
                    );
                  }}
                  style={{
                    height: '40px',
                    padding: '0 14px',
                    borderRadius: '8px',
                    border: '0',
                    cursor: 'pointer',
                    font: "600 14px 'Archivo', sans-serif",
                    background: active ? '#FF4A1C' : 'transparent',
                    color: active ? '#FFFFFF' : '#111111',
                  }}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>
        </section>

        <section
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(min(300px, 100%), 1fr))',
            gap: '16px',
          }}
        >
          <div
            style={{
              gridColumn: '1 / -1',
              display: 'flex',
              gap: '24px',
              alignItems: 'center',
              flexWrap: 'wrap',
              padding: '28px',
              borderRadius: '22px',
              background: '#FFD23F',
              color: '#111111',
              border: '2px solid #111111',
              boxShadow: '4px 4px 0 #111111',
            }}
          >
            <div style={{ display: 'flex', flexDirection: 'column', gap: '10px', flex: 'none' }}>
              <span
                style={{
                  font: "700 12px 'JetBrains Mono', monospace",
                  letterSpacing: '0.1em',
                  color: '#6B5200',
                }}
              >
                BURN METER
              </span>
              <div
                aria-label={`Burn level ${burnScore} out of 10`}
                role="img"
                style={{ display: 'flex', gap: '4px' }}
              >
                {meter.map((m, idx) => (
                  <span
                    key={idx}
                    style={{
                      width: '18px',
                      height: '30px',
                      borderRadius: '3px',
                      background: m.bg,
                    }}
                  />
                ))}
              </div>
              <span
                style={{
                  font: "700 22px 'JetBrains Mono', monospace",
                  color: '#111111',
                }}
              >
                {burnScore}/10
              </span>
            </div>
            <p
              style={{
                margin: '0',
                flex: '1 1 380px',
                fontSize: 'clamp(22px, 2.4vw, 30px)',
                fontWeight: 300,
                lineHeight: 1.3,
                letterSpacing: '-0.02em',
              }}
            >
              {result.verdict}
            </p>
          </div>

          {result.roasts.map((b, idx) => (
            <article
              key={idx}
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: '14px',
                padding: '22px',
                borderRadius: '18px',
                background: '#FFFFFF',
                border: '2px solid #111111',
                boxShadow: '4px 4px 0 #111111',
              }}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: '8px',
                }}
              >
                <span
                  style={{
                    font: "700 12px 'JetBrains Mono', monospace",
                    letterSpacing: '0.08em',
                    color: '#111111',
                  }}
                >
                  {b.section}
                </span>
                <span
                  style={{
                    font: "700 12px 'JetBrains Mono', monospace",
                    color: '#D93A0E',
                    textTransform: 'uppercase',
                  }}
                >
                  {result.spiceLevel || spiceLevel}
                </span>
              </div>
              {b.quote && (
                <blockquote
                  style={{
                    margin: '0',
                    padding: '12px 14px',
                    borderRadius: '10px',
                    background: '#FAFAF7',
                    border: '1px solid #e0ded7',
                    font: "500 14px/1.5 'JetBrains Mono', monospace",
                    color: '#55554F',
                  }}
                >
                  “{b.quote}”
                </blockquote>
              )}
              <p
                style={{
                  margin: '0',
                  fontSize: '18px',
                  lineHeight: 1.45,
                  fontWeight: 500,
                  letterSpacing: '-0.01em',
                }}
              >
                {b.critique}
              </p>
            </article>
          ))}
        </section>

        {result.closingNote && (
          <section
            style={{
              padding: '20px 24px',
              borderRadius: '18px',
              background: '#FFFFFF',
              border: '2px solid #111111',
              boxShadow: '4px 4px 0 #111111',
            }}
          >
            <span
              style={{
                display: 'block',
                marginBottom: '6px',
                font: "700 11px 'JetBrains Mono', monospace",
                letterSpacing: '0.1em',
                color: '#55554F',
              }}
            >
              CLOSING NOTE
            </span>
            <p style={{ margin: 0, fontSize: '17px', lineHeight: 1.5 }}>{result.closingNote}</p>
          </section>
        )}

        <section
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: '20px',
            flexWrap: 'wrap',
            padding: '26px 28px',
            borderRadius: '22px',
            background: '#FFFFFF',
            border: '2px solid #111111',
            boxShadow: '4px 4px 0 #111111',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
            <h2 style={{ margin: '0', fontSize: '28px', fontWeight: 700, letterSpacing: '-0.03em' }}>
              Ready to rewrite?
            </h2>
            <p style={{ margin: '0', fontSize: '16px', color: '#55554F' }}>
              Review suggested edits alongside your resume.
            </p>
          </div>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap' }}>
            <button
              type="button"
              style={{
                height: '48px',
                padding: '0 20px',
                borderRadius: '12px',
                border: '1.5px solid #111111',
                background: 'transparent',
                font: "500 16px 'Archivo', sans-serif",
                color: '#111111',
                cursor: 'pointer',
              }}
              onClick={copyRoast}
            >
              Copy feedback
            </button>
            <a
              href="#/improve"
              onClick={(event: MouseEvent<HTMLAnchorElement>) => {
                gateImproveCtaClick(event, resume, creditBalance, onInsufficientCredits);
              }}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: '8px',
                height: '48px',
                padding: '0 22px',
                borderRadius: '12px',
                background: '#111111',
                color: '#FFFFFF',
                textDecoration: 'none',
                fontSize: '16px',
                fontWeight: 500,
              }}
            >
              Improve my resume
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
                <path d="M5 12h14" />
                <path d="m13 6 6 6-6 6" />
              </svg>
            </a>
          </div>
          {copyStatus && <p role="status">{copyStatus}</p>}
        </section>
      </div>
    </div>
  );
}
