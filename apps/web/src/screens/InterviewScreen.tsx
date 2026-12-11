import { useCallback, useEffect, useRef, useState } from 'react';
import {
  type RemoteParticipant,
  type RemoteTrack,
  Room,
  RoomEvent,
  Track,
} from 'livekit-client';
import { useInterviewQuery } from '../api/queries';
import type { InterviewDTO, InterviewStatus, ResumeDTO } from '../api/types';
import type { ActiveInterviewSession } from './InterviewSetupScreen';
import intraviewAvatarIdle from '../assets/intraview-avatar-idle.gif';
import intraviewAvatarSpeaking from '../assets/intraview-avatar-speaking.gif';
import intraviewAvatarThinking from '../assets/intraview-avatar-thinking.gif';
import pendingInterviewGif from '../assets/pending-interview.gif';
import './InterviewScreen.css';

interface TurnItem {
  who: 'INTRAVIEW' | 'YOU';
  text: string;
  index: number;
}

interface QuestionState {
  index: number;
  text: string;
  quote?: string;
}

type ConnectionStatus =
  | 'connecting'
  | 'waiting'
  | 'live'
  | 'reconnecting'
  | 'disconnected'
  | 'ending'
  | 'finished';

interface DataMessage {
  kind: string;
  index?: number;
  text?: string;
  quote?: string;
  sequence?: number;
  reviewing?: boolean;
  question?: string;
  state?: string;
}

function isRefundStatus(status: InterviewStatus | undefined): boolean {
  return (
    status === 'REFUNDED' ||
    status === 'FAILED_NO_WORKER' ||
    status === 'ABANDONED_DISCONNECT'
  );
}

function refundDescription(status: InterviewStatus): string {
  if (status === 'FAILED_NO_WORKER') {
    return 'No voice interviewer joined in time (FAILED_NO_WORKER). Your interview credit is being refunded.';
  }
  if (status === 'ABANDONED_DISCONNECT') {
    return 'The call disconnected before an answer was saved (ABANDONED_DISCONNECT). Your interview credit is being refunded.';
  }
  return 'Your interview credit has been refunded (REFUNDED).';
}

export interface InterviewScreenProps {
  resume: ResumeDTO;
  interview: ActiveInterviewSession;
  onFinish: (record: InterviewDTO) => void;
  onRefreshUser: () => void;
}

export default function InterviewScreen({
  resume,
  interview,
  onFinish,
  onRefreshUser,
}: InterviewScreenProps) {
  const [elapsed, setElapsed] = useState(0);
  const [muted, setMuted] = useState(false);
  const [captions, setCaptions] = useState(true);
  const [tab, setTab] = useState<'T' | 'R'>('T');
  const [turns, setTurns] = useState<TurnItem[]>([]);
  const [question, setQuestion] = useState<QuestionState | null>(null);
  const [draftAnswer, setDraftAnswer] = useState('');
  const [reviewing, setReviewing] = useState(false);
  const [finishPending, setFinishPending] = useState(false);
  const [repeatPending, setRepeatPending] = useState(false);
  const [finishError, setFinishError] = useState('');
  const [agentState, setAgentState] = useState('');
  const [userState, setUserState] = useState('');
  const [status, setStatus] = useState<ConnectionStatus>('connecting');
  const [error, setError] = useState('');
  const [audioBlocked, setAudioBlocked] = useState(false);

  const roomRef = useRef<Room | null>(null);
  const workerRef = useRef<string>('');
  const endingRef = useRef(false);
  const startedAtRef = useRef<number>(0);
  const timerRef = useRef<number | undefined>(undefined);
  const draftSequenceRef = useRef(-1);
  const questionRef = useRef<QuestionState | null>(null);
  questionRef.current = question;

  const audioMapRef = useRef<Map<RemoteTrack, HTMLMediaElement>>(new Map());
  const exitDialogRef = useRef<HTMLDialogElement | null>(null);
  const transcriptRef = useRef<HTMLOListElement | null>(null);
  const followTranscriptRef = useRef(true);
  const finishedDeliveredRef = useRef(false);

  const interviewQuery = useInterviewQuery(interview.interviewId, true);
  const backendStatus = interviewQuery.data?.status;
  const refetchInterviewRef = useRef(interviewQuery.refetch);
  refetchInterviewRef.current = interviewQuery.refetch;

  const detachAudio = useCallback((targetTrack?: RemoteTrack) => {
    const tracks = targetTrack ? [targetTrack] : [...audioMapRef.current.keys()];
    for (const track of tracks) {
      track.detach();
      audioMapRef.current.get(track)?.remove();
      audioMapRef.current.delete(track);
    }
  }, []);

  const receiveMessage = useCallback((message: DataMessage, identity: string) => {
    if (message.kind === 'complete') {
      endingRef.current = true;
      setStatus('ending');
      window.clearInterval(timerRef.current);
      roomRef.current?.disconnect().catch(() => {});
      detachAudio();
      void refetchInterviewRef.current();
      return;
    }

    if (message.kind === 'question' && typeof message.index === 'number' && message.text) {
      const idx = message.index;
      const text = message.text;
      const quote = message.quote;
      workerRef.current = identity;
      if (!startedAtRef.current) {
        startedAtRef.current = Date.now();
        timerRef.current = window.setInterval(() => {
          setElapsed(Math.floor((Date.now() - startedAtRef.current) / 1000));
        }, 1000);
      }
      setStatus('live');
      setError('');
      setFinishError('');
      setReviewing(false);
      setQuestion((prev) => {
        if (prev && prev.index > idx) return prev;
        if (prev?.index !== idx) {
          setDraftAnswer('');
          draftSequenceRef.current = -1;
        }
        return { index: idx, text, quote };
      });
      setTurns((prev) =>
        prev.some((turn) => turn.who === 'INTRAVIEW' && turn.index === idx)
          ? prev
          : [...prev, { who: 'INTRAVIEW', text, index: idx }],
      );
      return;
    }

    if (message.kind === 'draft' && typeof message.index === 'number' && typeof message.text === 'string') {
      const seq = message.sequence ?? draftSequenceRef.current + 1;
      if (questionRef.current?.index !== message.index || seq <= draftSequenceRef.current) return;
      draftSequenceRef.current = seq;
      setDraftAnswer(message.text);
      setReviewing(Boolean(message.reviewing));
      return;
    }

    if (
      (message.kind === 'answer' || message.kind === 'history') &&
      typeof message.index === 'number' &&
      typeof message.text === 'string'
    ) {
      const idx = message.index;
      const text = message.text;
      setTurns((prev) => {
        if (prev.some((turn) => turn.who === 'YOU' && turn.index === idx)) return prev;
        const nextIdx = prev.findIndex((turn) => turn.index > idx);
        const insertAt = nextIdx < 0 ? prev.length : nextIdx;
        const additions: TurnItem[] = [];
        if (
          message.kind === 'history' &&
          message.question &&
          !prev.some((turn) => turn.index === idx && turn.who === 'INTRAVIEW')
        ) {
          additions.push({ who: 'INTRAVIEW', text: message.question, index: idx });
        }
        additions.push({ who: 'YOU', text, index: idx });
        return [...prev.slice(0, insertAt), ...additions, ...prev.slice(insertAt)];
      });
      if (questionRef.current?.index === idx) {
        setDraftAnswer('');
        setFinishError('');
        setReviewing(false);
      }
      return;
    }

    if (message.kind === 'state' && typeof message.state === 'string') {
      setAgentState(message.state);
    } else if (message.kind === 'user' && typeof message.state === 'string') {
      setUserState(message.state);
    } else if (message.kind === 'save-error' && typeof message.text === 'string') {
      if (questionRef.current?.index === message.index) {
        setFinishError(message.text);
      }
    } else if (message.kind === 'error' && typeof message.text === 'string') {
      setStatus('disconnected');
      setError(message.text);
    }
  }, [detachAudio]);

  // React to authoritative backend interview status updates.
  useEffect(() => {
    const data = interviewQuery.data;
    if (!data || finishedDeliveredRef.current) return;

    if (data.status === 'COMPLETED') {
      finishedDeliveredRef.current = true;
      endingRef.current = true;
      window.clearInterval(timerRef.current);
      roomRef.current?.disconnect().catch(() => {});
      detachAudio();
      onRefreshUser();
      onFinish(data);
    } else if (isRefundStatus(data.status)) {
      endingRef.current = true;
      window.clearInterval(timerRef.current);
      roomRef.current?.disconnect().catch(() => {});
      detachAudio();
      setStatus('finished');
      onRefreshUser();
    } else if (data.status === 'FINALIZING') {
      setStatus('ending');
    }
  }, [interviewQuery.data, detachAudio, onFinish, onRefreshUser]);

  useEffect(() => {
    const el = transcriptRef.current;
    if (!el || !followTranscriptRef.current) return;
    el.scrollTop = el.scrollHeight;
  }, [turns, draftAnswer, tab]);

  useEffect(() => {
    const warnOnLeave = (event: BeforeUnloadEvent) => {
      if (roomRef.current && !endingRef.current && status === 'live') {
        event.preventDefault();
      }
    };
    window.addEventListener('beforeunload', warnOnLeave);
    return () => window.removeEventListener('beforeunload', warnOnLeave);
  }, [status]);

  useEffect(() => {
    let active = true;
    const room = new Room({
      audioCaptureDefaults: interview.deviceId ? { deviceId: interview.deviceId } : {},
    });
    roomRef.current = room;

    room.on(RoomEvent.TrackSubscribed, (track: RemoteTrack) => {
      if (!active || track.kind !== Track.Kind.Audio || endingRef.current) return;
      const element = track.attach();
      audioMapRef.current.set(track, element);
      document.body.append(element);
    });

    room.on(RoomEvent.TrackUnsubscribed, (track: RemoteTrack) => {
      detachAudio(track);
    });

    room.on(RoomEvent.AudioPlaybackStatusChanged, () => {
      if (active) setAudioBlocked(!room.canPlaybackAudio);
    });

    room.on(
      RoomEvent.DataReceived,
      (bytes: Uint8Array, participant?: RemoteParticipant, _kind?: unknown, topic?: string) => {
        if (!active || endingRef.current || !participant || topic !== 'intraview.interview') return;
        try {
          const parsed = JSON.parse(new TextDecoder().decode(bytes)) as DataMessage;
          receiveMessage(parsed, participant.identity);
        } catch {
          setError('An interview update could not be read.');
        }
      },
    );

    room.on(RoomEvent.Reconnecting, () => {
      if (active && !endingRef.current) setStatus('reconnecting');
    });

    room.on(RoomEvent.Reconnected, () => {
      if (active && !endingRef.current) {
        setStatus(questionRef.current ? 'live' : 'waiting');
        setError('');
        void refetchInterviewRef.current();
      }
    });

    room.on(RoomEvent.ParticipantDisconnected, (participant: RemoteParticipant) => {
      if (active && participant.identity === workerRef.current && !endingRef.current) {
        setStatus('disconnected');
        setError('Intraview left the room. Checking saved answers and credit status…');
        void refetchInterviewRef.current();
      }
    });

    room.on(RoomEvent.Disconnected, () => {
      if (active && !endingRef.current) {
        setStatus('disconnected');
        setError('The audio connection closed. Checking saved answers and credit status…');
        void refetchInterviewRef.current();
      }
    });

    (async () => {
      try {
        await room.connect(interview.wsUrl, interview.roomToken);
        if (!active || endingRef.current) {
          await room.disconnect();
          return;
        }
        await room.localParticipant.setMicrophoneEnabled(true);
        if (!active || endingRef.current) {
          await room.disconnect();
          return;
        }
        setAudioBlocked(!room.canPlaybackAudio);
        setStatus((prev) => (prev === 'live' ? prev : 'waiting'));
      } catch (err: unknown) {
        if (!active || endingRef.current) return;
        await room.disconnect().catch(() => {});
        setStatus('disconnected');
        if (err instanceof DOMException && err.name === 'NotAllowedError') {
          setError(
            'Microphone access was denied. Allow it in your browser, then return to setup.',
          );
        } else {
          setError('The interview connection failed. Return to setup to try again.');
        }
        void refetchInterviewRef.current();
      }
    })();

    return () => {
      active = false;
      window.clearInterval(timerRef.current);
      room.disconnect().catch(() => {});
      detachAudio();
    };
  }, [interview.wsUrl, interview.roomToken, interview.deviceId, detachAudio, receiveMessage]);

  async function toggleMute() {
    const room = roomRef.current;
    if (!room || endingRef.current || status !== 'live') return;
    const nextMuted = !muted;
    try {
      await room.localParticipant.setMicrophoneEnabled(!nextMuted);
      setMuted(nextMuted);
    } catch {
      setError('The microphone could not be changed.');
    }
  }

  async function repeatQuestion() {
    const room = roomRef.current;
    if (!room || !workerRef.current || endingRef.current || repeatPending || !question) return;
    setRepeatPending(true);
    setError('');
    try {
      await room.localParticipant.performRpc({
        destinationIdentity: workerRef.current,
        method: 'intraview.repeat-question',
        payload: String(question.index),
        responseTimeout: 10_000,
      });
    } catch {
      setError('The question could not be replayed. Try again.');
    } finally {
      setRepeatPending(false);
    }
  }

  async function finishAnswer(): Promise<boolean> {
    const room = roomRef.current;
    if (!room || !workerRef.current || endingRef.current || !question || !draftAnswer || finishPending) {
      return false;
    }
    setFinishPending(true);
    setFinishError('');
    try {
      const receipt = await room.localParticipant.performRpc({
        destinationIdentity: workerRef.current,
        method: 'intraview.finish-answer',
        payload: String(question.index),
        responseTimeout: 20_000,
      });
      const parsed = JSON.parse(receipt) as { index?: number; text?: string };
      if (parsed.index !== question.index || typeof parsed.text !== 'string') {
        throw new Error('Invalid answer receipt');
      }
      receiveMessage({ kind: 'answer', index: parsed.index, text: parsed.text }, workerRef.current);
      return true;
    } catch {
      setFinishError('Intraview did not confirm your answer. Try again.');
      return false;
    } finally {
      setFinishPending(false);
    }
  }

  function endInterview() {
    if (endingRef.current) return;
    exitDialogRef.current?.close();
    endingRef.current = true;
    window.clearInterval(timerRef.current);
    setStatus('ending');
    setError('');
    roomRef.current?.disconnect().catch(() => {});
    detachAudio();
    void interviewQuery.refetch().then((res) => {
      if (res.data && (res.data.status === 'COMPLETED' || isRefundStatus(res.data.status))) {
        if (!finishedDeliveredRef.current) {
          finishedDeliveredRef.current = true;
          onRefreshUser();
          onFinish(res.data);
        }
      }
    });
  }

  const phase =
    status !== 'live'
      ? status
      : agentState === 'speaking'
        ? 'speaking'
        : muted
          ? 'muted'
          : userState === 'speaking'
            ? 'you'
            : reviewing || agentState === 'thinking'
              ? 'thinking'
              : 'listening';

  const phaseLabels: Record<string, string> = {
    speaking: 'Intraview is speaking',
    listening: 'Listening to you',
    you: 'You’re speaking',
    thinking: 'Reviewing your answer',
    muted: 'Microphone muted',
    connecting: 'Connecting…',
    waiting: 'Waiting for Intraview',
    reconnecting: 'Reconnecting…',
    disconnected: 'Connection interrupted',
    ending: 'Preparing feedback…',
    finished: 'Interview ended',
  };

  const phaseInk =
    phase === 'speaking'
      ? '#243bbc'
      : phase === 'disconnected' || phase === 'muted'
        ? '#993415'
        : '#4c368c';

  const clock = `${String(Math.floor(elapsed / 60)).padStart(2, '0')}:${String(elapsed % 60).padStart(2, '0')}`;
  const isPendingState = status === 'connecting' || status === 'waiting' || status === 'ending';
  const canRepeat =
    status === 'live' &&
    agentState !== 'speaking' &&
    agentState !== 'thinking' &&
    Boolean(question) &&
    !finishPending &&
    !repeatPending;

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        flexDirection: 'column',
        fontFamily: "'Archivo', system-ui, sans-serif",
        color: '#111111',
        background: '#FAFAF7',
      }}
    >
      <header
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: '12px',
          flexWrap: 'wrap',
          padding: '14px 24px',
          borderBottom: '1px solid #EDEDE7',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: '14px', flexWrap: 'wrap' }}>
          <span style={{ fontSize: '22px', fontWeight: 600, letterSpacing: '-0.03em' }}>
            intraview
          </span>
          <span
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '6px',
              height: '28px',
              padding: '0 10px',
              borderRadius: '999px',
              background: 'rgba(255,90,54,0.14)',
              color: '#D93A0E',
              font: "700 11px 'JetBrains Mono', monospace",
              letterSpacing: '0.08em',
            }}
          >
            <span
              style={{
                width: '8px',
                height: '8px',
                borderRadius: '50%',
                background: '#FF4A1C',
              }}
            />
            {clock}
          </span>
          <span style={{ font: "500 13px 'JetBrains Mono', monospace", color: '#55554F' }}>
            {interview.style} · {interview.minutes} min
          </span>
        </div>

        <button
          type="button"
          disabled={status === 'ending' || finishPending}
          onClick={() => (status === 'live' ? exitDialogRef.current?.showModal() : endInterview())}
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
            height: '44px',
            padding: '0 16px',
            borderRadius: '12px',
            border: '1.5px solid rgba(255,90,54,0.6)',
            color: '#D93A0E',
            textDecoration: 'none',
            fontSize: '15px',
            fontWeight: 500,
            cursor: 'pointer',
            background: '#fff',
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
            <path d="M18 6 6 18" />
            <path d="m6 6 12 12" />
          </svg>
          {status === 'ending' ? 'Preparing feedback…' : 'End interview'}
        </button>
      </header>

      {isRefundStatus(backendStatus) && backendStatus && (
        <div className="interview-refund-banner" role="status">
          <div>
            <strong style={{ display: 'block', marginBottom: '4px' }}>
              Credit refund status: {backendStatus}
            </strong>
            <span>{refundDescription(backendStatus)}</span>
          </div>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap' }}>
            <a
              href="#/setup"
              style={{
                padding: '9px 14px',
                borderRadius: '10px',
                background: '#111111',
                color: '#FFFFFF',
                textDecoration: 'none',
                fontWeight: 600,
              }}
            >
              Back to setup
            </a>
            {interviewQuery.data && (
              <button
                type="button"
                onClick={() => onFinish(interviewQuery.data!)}
                style={{
                  padding: '9px 14px',
                  borderRadius: '10px',
                  border: '2px solid #111111',
                  background: '#FFFFFF',
                  color: '#111111',
                  fontWeight: 600,
                  cursor: 'pointer',
                }}
              >
                View details
              </button>
            )}
          </div>
        </div>
      )}

      {error && (
        <p className="intraview-error interview-notice" role="alert">
          {error}
        </p>
      )}

      {audioBlocked && (
        <div className="interview-notice">
          <button
            type="button"
            onClick={() =>
              roomRef.current?.startAudio().catch(() => {
                setError('Audio playback is still blocked. Check your browser settings.');
              })
            }
          >
            Enable interview audio
          </button>
        </div>
      )}

      <div
        style={{
          flex: 1,
          display: 'flex',
          flexWrap: 'wrap',
          gap: '16px',
          padding: '16px',
          boxSizing: 'border-box',
        }}
      >
        <section aria-label="Interview stage" className="interview-stage" data-phase={phase}>
          <div className="interview-stage__meta">
            <span>
              {question
                ? `Question ${question.index + 1} of ${interview.questionCount}`
                : 'Interview room'}
            </span>
            <span role="status" className="interview-phase" style={{ color: phaseInk }}>
              {phaseLabels[phase] ?? phase}
            </span>
          </div>

          <div className="interview-prompt">
            {isPendingState ? (
              <div className="interview-pending-frame" aria-hidden="true">
                <img src={pendingInterviewGif} alt="" className="interview-pending-frame__gif" />
              </div>
            ) : (
              <div className="interview-avatar">
                <img
                  src={
                    phase === 'speaking'
                      ? intraviewAvatarSpeaking
                      : phase === 'thinking'
                        ? intraviewAvatarThinking
                        : intraviewAvatarIdle
                  }
                  alt="Intraview"
                  className="interview-avatar__img"
                />
              </div>
            )}

            <h1>
              {status === 'ending'
                ? 'Preparing your feedback…'
                : isRefundStatus(backendStatus) || status === 'finished'
                  ? 'Interview ended — credit refunded'
                  : question?.text ||
                    (status === 'disconnected'
                      ? 'Interview interrupted'
                      : 'Joining your interview…')}
            </h1>

            {captions && draftAnswer && (
              <p className="interview-caption" dir="auto">
                {draftAnswer.length > 180 ? `…${draftAnswer.slice(-180)}` : draftAnswer}
              </p>
            )}
          </div>

          <div className="interview-controls">
            {status === 'live' && (
              <div className="interview-answer-action">
                <p>
                  {muted
                    ? 'Unmute to continue answering.'
                    : 'Intraview advances after your answer. You can also finish it here.'}
                </p>
                <button
                  type="button"
                  className="interview-primary"
                  disabled={!draftAnswer || finishPending}
                  onClick={() => void finishAnswer()}
                >
                  {finishPending ? 'Finishing…' : 'Finish answer'}
                </button>
              </div>
            )}

            {finishError && (
              <p role="alert" className="intraview-error">
                {finishError}
              </p>
            )}

            <div className="interview-toolbar" role="group" aria-label="Call controls">
              <button
                type="button"
                aria-pressed={muted}
                disabled={status !== 'live'}
                onClick={() => void toggleMute()}
              >
                {muted ? 'Unmute mic' : 'Mute mic'}
              </button>
              <button
                type="button"
                aria-pressed={captions}
                onClick={() => setCaptions((c) => !c)}
              >
                Live captions
              </button>
              <button
                type="button"
                disabled={!canRepeat}
                onClick={() => void repeatQuestion()}
              >
                {repeatPending ? 'Replaying…' : 'Repeat question'}
              </button>
            </div>
          </div>
        </section>

        <aside
          style={{
            flex: '1 1 360px',
            minWidth: '0',
            display: 'flex',
            flexDirection: 'column',
            gap: '14px',
          }}
        >
          {question?.quote && (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: '10px',
                padding: '18px',
                borderRadius: '18px',
                background: 'rgba(143,124,255,0.1)',
                border: '2px solid #111111',
                boxShadow: '6px 6px 0 #7B5CFF',
              }}
            >
              <span
                style={{
                  font: "700 11px 'JetBrains Mono', monospace",
                  letterSpacing: '0.1em',
                  color: '#5B3CE6',
                }}
              >
                FROM YOUR RESUME
              </span>
              <span
                style={{
                  font: "500 14px/1.5 'JetBrains Mono', monospace",
                  color: '#111111',
                }}
              >
                “{question.quote}”
              </span>
            </div>
          )}

          <div
            style={{
              flex: 1,
              minHeight: '420px',
              display: 'flex',
              flexDirection: 'column',
              borderRadius: '18px',
              background: '#FFFFFF',
              border: '2px solid #111111',
              overflow: 'hidden',
            }}
          >
            <div
              role="tablist"
              aria-label="Side panel"
              style={{
                display: 'flex',
                gap: '6px',
                padding: '10px',
                borderBottom: '1px solid #EDEDE7',
              }}
            >
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'T'}
                onClick={() => {
                  followTranscriptRef.current = true;
                  setTab('T');
                }}
                style={{
                  flex: 1,
                  height: '40px',
                  borderRadius: '10px',
                  border: '0',
                  cursor: 'pointer',
                  font: "500 15px 'Archivo', sans-serif",
                  background: tab === 'T' ? '#111111' : 'transparent',
                  color: tab === 'T' ? '#FFFFFF' : '#55554F',
                }}
              >
                Transcript
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'R'}
                onClick={() => setTab('R')}
                style={{
                  flex: 1,
                  height: '40px',
                  borderRadius: '10px',
                  border: '0',
                  cursor: 'pointer',
                  font: "500 15px 'Archivo', sans-serif",
                  background: tab === 'R' ? '#111111' : 'transparent',
                  color: tab === 'R' ? '#FFFFFF' : '#55554F',
                }}
              >
                Your resume
              </button>
            </div>

            {tab === 'T' ? (
              <ol
                ref={transcriptRef}
                onScroll={(e) => {
                  const list = e.currentTarget;
                  followTranscriptRef.current =
                    list.scrollHeight - list.scrollTop - list.clientHeight < 40;
                }}
                style={{
                  margin: '0',
                  padding: '16px',
                  listStyle: 'none',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '16px',
                  overflowY: 'auto',
                  maxHeight: '560px',
                }}
              >
                {turns.length === 0 && (
                  <li className="interview-empty">
                    The questions and your spoken answers will appear here.
                  </li>
                )}
                {turns.map((m, idx) => (
                  <li
                    key={idx}
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '4px',
                      opacity: idx === turns.length - 1 ? 1 : 0.7,
                    }}
                  >
                    <span
                      style={{
                        font: "700 11px 'JetBrains Mono', monospace",
                        letterSpacing: '0.08em',
                        color: m.who === 'INTRAVIEW' ? '#2B4CFF' : '#5B3CE6',
                      }}
                    >
                      {m.who}
                    </span>
                    <span style={{ fontSize: '15px', lineHeight: 1.5, color: '#222222' }}>
                      {m.text}
                    </span>
                  </li>
                ))}
                {draftAnswer && (
                  <li className="interview-draft">
                    <span>You · live transcript</span>
                    <p>{draftAnswer}</p>
                  </li>
                )}
              </ol>
            ) : (
              <div className="interview-resume">
                <strong>{resume.title}</strong>
                <p>{resume.extractedText}</p>
              </div>
            )}
          </div>
        </aside>
      </div>

      <dialog ref={exitDialogRef} className="interview-exit" aria-labelledby="interview-exit-title">
        <h2 id="interview-exit-title">End this interview?</h2>
        <p>
          {draftAnswer
            ? 'Your current answer is still a draft. Finish it to include it in your feedback.'
            : 'Your feedback will cover the answers you’ve saved so far.'}
        </p>
        <div className="interview-toolbar">
          <button type="button" autoFocus onClick={() => exitDialogRef.current?.close()}>
            Keep practicing
          </button>
          {draftAnswer && (
            <button
              type="button"
              onClick={async () => {
                exitDialogRef.current?.close();
                if (await finishAnswer()) endInterview();
              }}
            >
              Save answer and end
            </button>
          )}
          <button type="button" onClick={endInterview}>
            {draftAnswer ? 'End without draft' : 'End interview'}
          </button>
        </div>
      </dialog>
    </div>
  );
}
