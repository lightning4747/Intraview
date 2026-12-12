import { type ChangeEvent, type DragEvent, type KeyboardEvent, type MouseEvent, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { apiClient, ApiError } from '../api/client';
import { useResumesQuery } from '../api/queries';
import type { ActionType, ResumeDTO, UserDTO } from '../api/types';
import {
  gateHistoryAction,
  gateLandingSubmit,
  gateUploadDrop,
  gateUploadInteraction,
  requiredCreditsForAction,
} from '../shared/credits';
import DotGrid from '../components/DotGrid';
import NeoMarquee from '../components/NeoMarquee';
import landingHeroAccent from '../assets/landing-hero-accent.jpg';
import landingInterviewAccent from '../assets/landing-interview-accent.png';
import landingRoastAccent from '../assets/landing-roast-accent.png';
import './LandingScreen.css';

export type LandingMode = ActionType | 'interview';

const marqueeItems = [
  { label: 'Brutal resume roast', color: '#FF4A1C' },
  { label: 'Line-by-line rewrites', color: '#FFD23F' },
  { label: 'Live AI voice interview', color: '#7B5CFF' },
  { label: 'Instant ATS clarity', color: '#2B4CFF' },
  { label: 'PDF · DOCX ready', color: '#FF4A1C' },
  { label: 'Real-time transcript', color: '#7B5CFF' },
];

export interface LandingScreenProps {
  user: UserDTO;
  recent: ResumeDTO | null;
  lastInterviewId: string | null;
  openResume: (resume: ResumeDTO, mode: LandingMode) => void;
  onLogout: () => Promise<void>;
  onDeleteAccount: () => Promise<void>;
  onInsufficientCredits: (requiredCredits: number) => void;
}

export default function LandingScreen({
  user,
  recent,
  lastInterviewId,
  openResume,
  onLogout,
  onDeleteAccount,
  onInsufficientCredits,
}: LandingScreenProps) {
  const [drag, setDrag] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [mode, setMode] = useState<LandingMode | null>(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [accountOpen, setAccountOpen] = useState(false);
  const [accountBusy, setAccountBusy] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const resumesQuery = useResumesQuery(historyOpen);

  function takeFile(next: File | undefined) {
    if (!next || busy) return;
    if (!/\.(pdf|docx)$/i.test(next.name)) {
      setError('That file type isn’t supported. Please upload a PDF or DOCX.');
      setDrag(false);
      return;
    }
    if (!next.size) {
      setError('That file is empty.');
      setDrag(false);
      return;
    }
    if (next.size > 5 * 1024 * 1024) {
      setError('That file is over 5 MB. Please upload a smaller version.');
      setDrag(false);
      return;
    }
    setFile(next);
    setError('');
    setDrag(false);
  }

  async function handleSubmit() {
    if (!file || !mode || busy) return;
    if (!gateLandingSubmit(mode, user.creditBalance, onInsufficientCredits)) {
      return;
    }
    setBusy(true);
    setError('');
    try {
      const res = await apiClient.uploadResume(file);
      openResume(res.resume, mode);
    } catch (err: unknown) {
      if (err instanceof ApiError && err.status === 402) {
        onInsufficientCredits(requiredCreditsForAction(mode));
      }
      setError(
        err instanceof ApiError
          ? err.detail
          : err instanceof Error
            ? err.message
            : 'Upload failed.',
      );
    } finally {
      setBusy(false);
    }
  }

  function handleHistoryClick(item: ResumeDTO, actionMode: LandingMode) {
    setHistoryOpen(false);
    const resolution = gateHistoryAction(
      item,
      actionMode,
      user.creditBalance,
      onInsufficientCredits,
    );
    if (resolution.kind !== 'blocked') {
      openResume(item, actionMode);
    }
  }

  const go = Boolean(file && mode && !busy);
  const labels: Record<LandingMode, string> = {
    roast: 'roast',
    improve: 'polish',
    interview: 'interview',
  };
  const kb = file
    ? file.size < 1_048_576
      ? `${Math.max(1, Math.round(file.size / 1024))} KB`
      : `${(file.size / 1_048_576).toFixed(1)} MB`
    : '';
  const fileExt = file ? (file.name.split('.').pop() || 'PDF').toUpperCase() : '';
  const statusText = !file
    ? 'PDF · DOCX · max 5 MB'
    : busy
      ? 'uploading and reading your resume…'
      : mode
        ? `ready to ${labels[mode]}`
        : 'pick one to continue';

  const optStyle = (id: LandingMode) => ({
    on: mode === id,
    border: mode === id ? '#2B4CFF' : '#111111',
    bg: mode === id ? '#FFFFFF' : 'rgba(17,17,17,0.04)',
    pick: () => {
      if (!busy) setMode(id);
    },
  });

  const roastOpt = optStyle('roast');
  const improveOpt = optStyle('improve');
  const interviewOpt = optStyle('interview');

  const recentList = resumesQuery.data ?? (recent ? [recent] : []);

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
        className="landing-dots"
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#2B4CFF"
        proximity={140}
        shockRadius={240}
        shockStrength={4}
        swell={1.4}
        opacity={0.75}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />

      <img
        className="landing-cluster landing-art landing-art--roast"
        src={landingRoastAccent}
        alt=""
        aria-hidden="true"
      />
      <img
        className="landing-cluster landing-art landing-art--hero"
        src={landingHeroAccent}
        alt=""
        aria-hidden="true"
      />
      <img
        className="landing-cluster landing-art landing-art--interview"
        src={landingInterviewAccent}
        alt=""
        aria-hidden="true"
      />

      <div
        style={{
          position: 'relative',
          zIndex: 3,
          padding: '24px 24px 0',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: '12px',
          flexWrap: 'wrap',
          maxWidth: '1160px',
          margin: '0 auto',
        }}
      >
        <a
          href="#/"
          style={{
            textDecoration: 'none',
            font: "800 28px/1 'Archivo', sans-serif",
            letterSpacing: '-0.04em',
            color: '#111111',
          }}
        >
          intraview<span style={{ color: '#FF4A1C' }}>.</span>
        </a>

        <div style={{ display: 'flex', alignItems: 'center', gap: '10px', position: 'relative' }}>
          <span
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              height: '44px',
              padding: '0 14px',
              borderRadius: '12px',
              border: '2px solid #111111',
              background: '#FFD23F',
              font: "700 12px/1 'JetBrains Mono', monospace",
              letterSpacing: '0.06em',
            }}
          >
            {user.creditBalance} {user.creditBalance === 1 ? 'CREDIT' : 'CREDITS'}
          </span>

          <button
            type="button"
            className="landing-history-btn"
            aria-expanded={historyOpen}
            onClick={() => {
              setHistoryOpen((v) => !v);
              setAccountOpen(false);
              setConfirmDelete(false);
            }}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '10px',
              height: '48px',
              padding: '0 20px',
              borderRadius: '12px',
              border: '2px solid #111111',
              background: '#FFFFFF',
              font: "400 17px 'Archivo', sans-serif",
              color: '#111111',
              cursor: 'pointer',
              boxShadow: '4px 4px 0 #111111',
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
              aria-hidden="true"
            >
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
              <path d="M12 7v5l3 2" />
            </svg>
            History
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
              aria-hidden="true"
            >
              <path d="m6 9 6 6 6-6" />
            </svg>
          </button>

          <button
            type="button"
            className="landing-account-btn"
            aria-expanded={accountOpen}
            onClick={() => {
              setAccountOpen((v) => !v);
              setHistoryOpen(false);
              setConfirmDelete(false);
            }}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '10px',
              height: '48px',
              padding: '0 20px',
              borderRadius: '12px',
              border: '2px solid #111111',
              background: '#FFFFFF',
              font: "400 17px 'Archivo', sans-serif",
              color: '#111111',
              cursor: 'pointer',
              boxShadow: '4px 4px 0 #111111',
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
              aria-hidden="true"
            >
              <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
              <circle cx="12" cy="7" r="4" />
            </svg>
            Account
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
              aria-hidden="true"
            >
              <path d="m6 9 6 6 6-6" />
            </svg>
          </button>

          <AnimatePresence>
            {historyOpen && (
              <motion.div
                className="intraview-history"
                style={{ right: 0 }}
                initial={{ opacity: 0, y: -8, scale: 0.97 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: -6, scale: 0.97 }}
                transition={{ type: 'spring', stiffness: 360, damping: 26 }}
              >
                <p
                  style={{
                    fontSize: '12px',
                    fontFamily: "'JetBrains Mono', monospace",
                    fontWeight: 700,
                    letterSpacing: '0.08em',
                    textTransform: 'uppercase',
                    color: '#55554F',
                  }}
                >
                  Recent resumes
                </p>

                {recentList.length > 0 ? (
                  <div style={{ marginTop: '12px', display: 'grid', gap: '10px' }}>
                    {recentList.slice(0, 5).map((item) => (
                      <div key={item.id} style={{ borderTop: '1px solid #edede7', paddingTop: '10px' }}>
                        <strong style={{ display: 'block', fontSize: '15px' }}>{item.title}</strong>
                        <div className="intraview-actions" style={{ marginTop: '8px' }}>
                          <button
                            type="button"
                            onClick={() => handleHistoryClick(item, 'roast')}
                          >
                            Roast
                          </button>
                          <button
                            type="button"
                            onClick={() => handleHistoryClick(item, 'improve')}
                          >
                            Improve
                          </button>
                          <button
                            type="button"
                            onClick={() => handleHistoryClick(item, 'interview')}
                          >
                            Interview
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <p style={{ marginTop: '10px' }}>Your uploaded resumes will appear here.</p>
                )}

                {lastInterviewId && (
                  <p style={{ marginTop: '12px' }}>
                    <a href="#/feedback" onClick={() => setHistoryOpen(false)}>
                      Review last interview
                    </a>
                  </p>
                )}
              </motion.div>
            )}
          </AnimatePresence>

          <AnimatePresence>
            {accountOpen && (
              <motion.div
                className="intraview-history"
                style={{ right: 0 }}
                initial={{ opacity: 0, y: -8, scale: 0.97 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: -6, scale: 0.97 }}
                transition={{ type: 'spring', stiffness: 360, damping: 26 }}
              >
                <p
                  style={{
                    fontSize: '12px',
                    fontFamily: "'JetBrains Mono', monospace",
                    fontWeight: 700,
                    letterSpacing: '0.08em',
                    textTransform: 'uppercase',
                    color: '#55554F',
                  }}
                >
                  Signed in as
                </p>
                <p
                  style={{
                    marginTop: '6px',
                    fontSize: '14px',
                    fontFamily: "'JetBrains Mono', monospace",
                    color: '#111111',
                    wordBreak: 'break-word',
                  }}
                >
                  {user.email}
                </p>
                <p style={{ marginTop: '6px', fontSize: '14px', color: '#55554F' }}>
                  Balance: <strong>{user.creditBalance}</strong>{' '}
                  {user.creditBalance === 1 ? 'credit' : 'credits'}
                </p>

                <div
                  style={{
                    marginTop: '14px',
                    paddingTop: '12px',
                    borderTop: '1px solid #edede7',
                    display: 'flex',
                    flexWrap: 'wrap',
                    gap: '8px',
                  }}
                >
                  <button
                    type="button"
                    disabled={accountBusy}
                    onClick={async () => {
                      setAccountBusy(true);
                      try {
                        await onLogout();
                      } finally {
                        setAccountBusy(false);
                      }
                    }}
                    style={{
                      padding: '8px 12px',
                      borderRadius: '8px',
                      border: '1.5px solid #111111',
                      background: '#FFFFFF',
                      cursor: 'pointer',
                      fontWeight: 600,
                    }}
                  >
                    Log out
                  </button>

                  {!confirmDelete ? (
                    <button
                      type="button"
                      disabled={accountBusy}
                      onClick={() => setConfirmDelete(true)}
                      style={{
                        padding: '8px 12px',
                        borderRadius: '8px',
                        border: '1.5px solid #D93A0E',
                        background: '#FFFFFF',
                        color: '#D93A0E',
                        cursor: 'pointer',
                        fontWeight: 600,
                      }}
                    >
                      Delete account
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={accountBusy}
                      onClick={async () => {
                        setAccountBusy(true);
                        try {
                          await onDeleteAccount();
                        } finally {
                          setAccountBusy(false);
                        }
                      }}
                      style={{
                        padding: '8px 12px',
                        borderRadius: '8px',
                        border: '1.5px solid #D93A0E',
                        background: '#FF4A1C',
                        color: '#FFFFFF',
                        cursor: 'pointer',
                        fontWeight: 700,
                      }}
                    >
                      Confirm delete all data
                    </button>
                  )}
                </div>
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </div>

      <main
        style={{
          position: 'relative',
          zIndex: 2,
          minHeight: 'calc(100vh - 80px)',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          gap: '30px',
          padding: '24px 20px 48px',
          boxSizing: 'border-box',
        }}
      >
        <motion.div
          className="landing-intro"
          initial={{ opacity: 0, y: 18 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ type: 'spring', stiffness: 260, damping: 24 }}
        >
          <h1
            className="landing-headline"
            style={{
              margin: '0',
              fontWeight: 800,
              fontSize: 'clamp(40px, 5.4vw, 78px)',
              letterSpacing: '-0.045em',
              lineHeight: 1.02,
              textAlign: 'center',
              color: '#111111',
            }}
          >
            what’s your <span className="landing-highlight">story?</span>
          </h1>
          <p>
            Upload your resume for writing feedback, suggested edits, or a voice practice interview.
          </p>
        </motion.div>

        <motion.div
          className="landing-upload"
          initial={{ opacity: 0, y: 24, scale: 0.98 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          transition={{ type: 'spring', stiffness: 240, damping: 22, delay: 0.08 }}
          style={{
            width: '100%',
            maxWidth: '660px',
            boxSizing: 'border-box',
            padding: '14px',
            borderRadius: '22px',
            border: '2px solid #111111',
            background: '#FFFFFF',
            boxShadow: '6px 6px 0 #111111',
          }}
        >
          <label
            htmlFor="resume-input"
            className="landing-dz"
            data-dragging={drag}
            onClick={(e: MouseEvent<HTMLLabelElement>) => {
              gateUploadInteraction(e, user.creditBalance, onInsufficientCredits);
            }}
            onDragOver={(e: DragEvent<HTMLLabelElement>) => {
              e.preventDefault();
              if (!drag) setDrag(true);
            }}
            onDragEnter={(e: DragEvent<HTMLLabelElement>) => {
              e.preventDefault();
              if (!drag) setDrag(true);
            }}
            onDragLeave={(e: DragEvent<HTMLLabelElement>) => {
              if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDrag(false);
            }}
            onDrop={(e: DragEvent<HTMLLabelElement>) => {
              e.preventDefault();
              if (
                !gateUploadDrop(e, user.creditBalance, onInsufficientCredits, () => setDrag(false))
              ) {
                return;
              }
              takeFile(e.dataTransfer?.files[0]);
            }}
            style={{
              position: 'relative',
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              justifyContent: 'center',
              gap: '10px',
              minHeight: '176px',
              padding: '26px 20px',
              boxSizing: 'border-box',
              borderRadius: '14px',
              border: `1.5px dashed ${drag ? '#2B4CFF' : '#111111'}`,
              background: drag ? '#EDEDE7' : 'rgba(17,17,17,0.03)',
              cursor: 'pointer',
              textAlign: 'center',
              transition: 'background .15s, border-color .15s',
            }}
          >
            <input
              id="resume-input"
              className="landing-sr"
              type="file"
              accept=".pdf,.docx"
              onClick={(e: MouseEvent<HTMLInputElement>) => {
                gateUploadInteraction(e, user.creditBalance, onInsufficientCredits);
              }}
              onKeyDown={(e: KeyboardEvent<HTMLInputElement>) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  gateUploadInteraction(e, user.creditBalance, onInsufficientCredits);
                }
              }}
              onChange={(e: ChangeEvent<HTMLInputElement>) => {
                takeFile(e.target.files?.[0]);
                e.target.value = '';
              }}
            />

            {!file ? (
              <>
                <span
                  className="landing-upload-icon"
                  aria-hidden="true"
                  style={{
                    width: '52px',
                    height: '52px',
                    borderRadius: '14px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: '#FFFFFF',
                    color: '#111111',
                    boxShadow: '4px 4px 0 #111111',
                  }}
                >
                  <svg
                    width="24"
                    height="24"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  >
                    <path d="M12 15V4" />
                    <path d="m7 9 5-5 5 5" />
                    <path d="M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3" />
                  </svg>
                </span>
                <span
                  style={{
                    fontSize: '22px',
                    fontWeight: 500,
                    letterSpacing: '-0.02em',
                    color: '#111111',
                  }}
                >
                  {drag ? 'Release to upload' : 'Drag & drop your resume'}
                </span>
                <span style={{ fontSize: '16px', color: '#55554F' }}>
                  or{' '}
                  <span
                    style={{
                      textDecoration: 'underline',
                      textUnderlineOffset: '3px',
                      color: '#111111',
                      fontWeight: 500,
                    }}
                  >
                    browse your files
                  </span>
                </span>
              </>
            ) : (
              <>
                <span
                  className="landing-file-enter"
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: '14px',
                    width: '100%',
                    maxWidth: '460px',
                    padding: '14px 16px',
                    boxSizing: 'border-box',
                    borderRadius: '12px',
                    background: '#FFFFFF',
                    boxShadow: '4px 4px 0 #111111',
                    textAlign: 'left',
                  }}
                >
                  <span
                    aria-hidden="true"
                    style={{
                      flex: 'none',
                      width: '42px',
                      height: '48px',
                      borderRadius: '8px',
                      display: 'flex',
                      alignItems: 'flex-end',
                      justifyContent: 'center',
                      paddingBottom: '7px',
                      boxSizing: 'border-box',
                      background: '#FF4A1C',
                      color: '#111111',
                      font: "700 10px 'JetBrains Mono', monospace",
                    }}
                  >
                    {fileExt}
                  </span>
                  <span
                    style={{
                      flex: 1,
                      minWidth: '0',
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '3px',
                    }}
                  >
                    <span
                      style={{
                        fontSize: '17px',
                        fontWeight: 500,
                        whiteSpace: 'nowrap',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                      }}
                    >
                      {file.name}
                    </span>
                    <span
                      style={{
                        font: "500 12px 'JetBrains Mono', monospace",
                        color: '#55554F',
                      }}
                    >
                      {kb}
                      {busy ? ' · uploading' : ' · ready'}
                    </span>
                  </span>
                  <button
                    type="button"
                    aria-label="Remove file"
                    onClick={(e: MouseEvent<HTMLButtonElement>) => {
                      e.preventDefault();
                      e.stopPropagation();
                      if (!busy) {
                        setFile(null);
                        setError('');
                        setMode(null);
                      }
                    }}
                    style={{
                      flex: 'none',
                      width: '44px',
                      height: '44px',
                      border: '0',
                      borderRadius: '10px',
                      background: '#EDEDE7',
                      color: '#111111',
                      cursor: 'pointer',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                    }}
                  >
                    <svg
                      width="18"
                      height="18"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2.2"
                      strokeLinecap="round"
                      aria-hidden="true"
                    >
                      <path d="M18 6 6 18" />
                      <path d="m6 6 12 12" />
                    </svg>
                  </button>
                </span>
                <span style={{ fontSize: '14px', color: '#55554F' }}>
                  Drop another file to replace it
                </span>
              </>
            )}
          </label>

          {error && (
            <p role="alert" style={{ margin: '10px 6px 0', fontSize: '15px', color: '#D93A0E' }}>
              {error}
            </p>
          )}

          <AnimatePresence>
            {file && (
              <motion.div
                className="landing-options"
                role="group"
                aria-label="What should we do with your resume?"
                initial={{ opacity: 0, y: 10 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -6 }}
                transition={{ type: 'spring', stiffness: 300, damping: 24 }}
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fit, minmax(min(170px, 100%), 1fr))',
                  gap: '10px',
                  marginTop: '12px',
                }}
              >
                <button
                  type="button"
                  aria-pressed={roastOpt.on}
                  onClick={roastOpt.pick}
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'flex-start',
                    gap: '8px',
                    padding: '14px',
                    minHeight: '112px',
                    boxSizing: 'border-box',
                    borderRadius: '14px',
                    border: `2px solid ${roastOpt.border}`,
                    background: roastOpt.bg,
                    textAlign: 'left',
                    cursor: 'pointer',
                    fontFamily: "'Archivo', sans-serif",
                    color: '#111111',
                  }}
                >
                  <span
                    aria-hidden="true"
                    style={{
                      width: '36px',
                      height: '36px',
                      borderRadius: '10px',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      background: '#FF4A1C',
                      color: '#111111',
                    }}
                  >
                    <svg
                      width="18"
                      height="18"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    >
                      <path d="M12 3c1 3.5 5 5.5 5 10a5 5 0 0 1-10 0c0-2.2 1.2-3.6 2.4-4.6.3 1.6 1.1 2.6 2.1 2.6 0-3 .5-5.5.5-8Z" />
                    </svg>
                  </span>
                  <span style={{ fontSize: '18px', fontWeight: 500, letterSpacing: '-0.01em' }}>
                    Roast my resume
                  </span>
                  <span style={{ fontSize: '14px', lineHeight: 1.35, color: '#55554F' }}>
                    Brutally honest feedback, no sugar-coating.
                  </span>
                </button>

                <button
                  type="button"
                  aria-pressed={improveOpt.on}
                  onClick={improveOpt.pick}
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'flex-start',
                    gap: '8px',
                    padding: '14px',
                    minHeight: '112px',
                    boxSizing: 'border-box',
                    borderRadius: '14px',
                    border: `2px solid ${improveOpt.border}`,
                    background: improveOpt.bg,
                    textAlign: 'left',
                    cursor: 'pointer',
                    fontFamily: "'Archivo', sans-serif",
                    color: '#111111',
                  }}
                >
                  <span
                    aria-hidden="true"
                    style={{
                      width: '36px',
                      height: '36px',
                      borderRadius: '10px',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      background: '#FFD23F',
                      color: '#111111',
                    }}
                  >
                    <svg
                      width="18"
                      height="18"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    >
                      <path d="M12 3v4" />
                      <path d="M12 17v4" />
                      <path d="M3 12h4" />
                      <path d="M17 12h4" />
                      <path d="m6 6 2.5 2.5" />
                      <path d="m15.5 15.5 2.5 2.5" />
                      <path d="m18 6-2.5 2.5" />
                      <path d="M8.5 15.5 6 18" />
                    </svg>
                  </span>
                  <span style={{ fontSize: '18px', fontWeight: 500, letterSpacing: '-0.01em' }}>
                    Improve my resume
                  </span>
                  <span style={{ fontSize: '14px', lineHeight: 1.35, color: '#55554F' }}>
                    Sharper bullets, better structure, ready to send.
                  </span>
                </button>

                <button
                  type="button"
                  aria-pressed={interviewOpt.on}
                  onClick={interviewOpt.pick}
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'flex-start',
                    gap: '8px',
                    padding: '14px',
                    minHeight: '112px',
                    boxSizing: 'border-box',
                    borderRadius: '14px',
                    border: `2px solid ${interviewOpt.border}`,
                    background: interviewOpt.bg,
                    textAlign: 'left',
                    cursor: 'pointer',
                    fontFamily: "'Archivo', sans-serif",
                    color: '#111111',
                  }}
                >
                  <span
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      alignSelf: 'stretch',
                    }}
                  >
                    <span
                      aria-hidden="true"
                      style={{
                        width: '36px',
                        height: '36px',
                        borderRadius: '10px',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        background: '#7B5CFF',
                        color: '#111111',
                      }}
                    >
                      <svg
                        width="18"
                        height="18"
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
                    <span
                      style={{
                        font: "700 11px/1 'JetBrains Mono', monospace",
                        padding: '4px 8px',
                        borderRadius: '999px',
                        background: '#7B5CFF',
                        color: '#FFFFFF',
                      }}
                    >
                      3 CREDITS
                    </span>
                  </span>
                  <span style={{ fontSize: '18px', fontWeight: 500, letterSpacing: '-0.01em' }}>
                    AI interview
                  </span>
                  <span style={{ fontSize: '14px', lineHeight: 1.35, color: '#55554F' }}>
                    Practice a mock interview based on your resume.
                  </span>
                </button>
              </motion.div>
            )}
          </AnimatePresence>

          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: '12px',
              flexWrap: 'wrap',
              padding: '14px 6px 2px 8px',
            }}
          >
            <span style={{ font: "500 13px 'JetBrains Mono', monospace", color: '#55554F' }}>
              {statusText}
            </span>
            <button
              type="button"
              className="landing-submit"
              onClick={handleSubmit}
              disabled={!go}
            >
              {busy
                ? 'Reading file…'
                : mode === 'roast' && file
                  ? 'Roast my resume'
                  : mode === 'improve' && file
                    ? 'Review rewrites'
                    : mode === 'interview' && file
                      ? 'Set up interview'
                      : 'Continue'}
            </button>
          </div>
        </motion.div>

        <NeoMarquee items={marqueeItems} />
      </main>
    </div>
  );
}
