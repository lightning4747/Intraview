import { useCallback, useEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { useQueryClient } from '@tanstack/react-query';
import { apiClient, ApiError, newIdempotencyKey, setUnauthorizedHandler } from './api/client';
import { queryKeys, useJobQuery, useMeQuery } from './api/queries';
import type {
  ActionType,
  ImproveResult,
  InterviewDTO,
  ResumeDTO,
  RoastResult,
  SpiceLevel,
  UserDTO,
} from './api/types';
import AuthScreen from './screens/AuthScreen';
import FeedbackScreen from './screens/FeedbackScreen';
import ImproveScreen from './screens/ImproveScreen';
import InterviewScreen from './screens/InterviewScreen';
import InterviewSetupScreen, { type ActiveInterviewSession } from './screens/InterviewSetupScreen';
import LandingScreen, { type LandingMode } from './screens/LandingScreen';
import ResumePendingScreen from './screens/ResumePendingScreen';
import RoastScreen from './screens/RoastScreen';

type Route = '#/' | '#/roast' | '#/improve' | '#/setup' | '#/interview' | '#/feedback';

const routes = new Set<Route>([
  '#/',
  '#/roast',
  '#/improve',
  '#/setup',
  '#/interview',
  '#/feedback',
]);

function currentRoute(): Route {
  const hash = window.location.hash as Route;
  return routes.has(hash) ? hash : '#/';
}

function canTransition(): boolean {
  return typeof document !== 'undefined' && typeof document.startViewTransition === 'function';
}

function fromSession<T>(key: string): T | null {
  try {
    const raw = sessionStorage.getItem(key);
    return raw ? (JSON.parse(raw) as T) : null;
  } catch {
    return null;
  }
}

function Notice({
  heading,
  message,
  back = '#/',
}: {
  heading: string;
  message?: string;
  back?: Route;
}) {
  return (
    <main className="intraview-panel">
      <h1>{heading}</h1>
      {message && <p role="status">{message}</p>}
      <div className="intraview-actions">
        <a href={back}>Back</a>
      </div>
    </main>
  );
}

function JobRunner({
  resume,
  kind,
  onRefreshUser,
}: {
  resume: ResumeDTO;
  kind: ActionType;
  onRefreshUser: () => void;
}) {
  const [spiceLevel, setSpiceLevel] = useState<SpiceLevel>('medium');
  const [jobId, setJobId] = useState<string | null>(null);
  const [enqueueError, setEnqueueError] = useState('');
  const [attempt, setAttempt] = useState(0);

  // Preserve the same Idempotency-Key across retries of the same (resume, kind, spiceLevel) action.
  const idempotencyKeyRef = useRef<{ signature: string; key: string }>({
    signature: '',
    key: '',
  });

  const signature = `${resume.id}:${kind}:${kind === 'roast' ? spiceLevel : ''}`;
  if (idempotencyKeyRef.current.signature !== signature) {
    idempotencyKeyRef.current = { signature, key: newIdempotencyKey() };
  }

  useEffect(() => {
    const controller = new AbortController();
    setEnqueueError('');
    setJobId(null);

    const key = idempotencyKeyRef.current.key;
    const promise =
      kind === 'roast'
        ? apiClient.enqueueRoast(resume.id, spiceLevel, key, controller.signal)
        : apiClient.enqueueImprove(resume.id, key, controller.signal);

    promise
      .then((res) => {
        if (!controller.signal.aborted) {
          setJobId(res.jobId);
          onRefreshUser();
        }
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError) {
          setEnqueueError(err.detail);
        } else if (err instanceof Error && err.name !== 'AbortError') {
          setEnqueueError(err.message);
        }
      });

    return () => controller.abort();
  }, [resume.id, kind, spiceLevel, attempt]);

  const jobQuery = useJobQuery(jobId);
  const job = jobQuery.data;

  useEffect(() => {
    if (job?.status === 'COMPLETED' || job?.status === 'FAILED') {
      onRefreshUser();
    }
  }, [job?.status, onRefreshUser]);

  const errorMessage =
    enqueueError ||
    (jobQuery.error ? jobQuery.error.detail : '') ||
    (job?.status === 'FAILED' ? job.errorMessage || 'Analysis failed. Please try again.' : '');

  const handleRetry = useCallback(() => {
    if (job?.status === 'FAILED') {
      // A failed server job is terminal; generate a fresh key to start a new job.
      idempotencyKeyRef.current = { signature, key: newIdempotencyKey() };
    }
    setAttempt((v) => v + 1);
  }, [job?.status, signature]);

  if (!job || job.status !== 'COMPLETED' || !job.resultPayload) {
    return (
      <ResumePendingScreen
        resume={resume}
        kind={kind}
        error={errorMessage}
        retry={handleRetry}
      />
    );
  }

  if (kind === 'roast') {
    return (
      <div className="intraview-content-enter">
        <RoastScreen
          resume={resume}
          result={job.resultPayload as RoastResult}
          spiceLevel={spiceLevel}
          onChangeSpice={(nextSpice) => {
            setSpiceLevel(nextSpice);
          }}
        />
      </div>
    );
  }

  return (
    <div className="intraview-content-enter">
      <ImproveScreen resume={resume} result={job.resultPayload as ImproveResult} />
    </div>
  );
}

export default function App() {
  const queryClient = useQueryClient();
  const meQuery = useMeQuery();
  const [route, setRoute] = useState<Route>(currentRoute);
  const [resume, setResume] = useState<ResumeDTO | null>(() =>
    fromSession<ResumeDTO>('intraview-resume'),
  );
  const [activeInterview, setActiveInterview] = useState<ActiveInterviewSession | null>(null);
  const [completedInterview, setCompletedInterview] = useState<InterviewDTO | null>(() =>
    fromSession<InterviewDTO>('intraview-report'),
  );

  useEffect(() => {
    setUnauthorizedHandler(() => {
      queryClient.setQueryData(queryKeys.me, null);
      setActiveInterview(null);
    });
    return () => setUnauthorizedHandler(null);
  }, [queryClient]);

  useEffect(() => {
    const onHash = (event: HashChangeEvent) => {
      const commit = () => {
        flushSync(() => {
          const oldHash = new URL(event.oldURL).hash;
          const next = currentRoute();
          if (oldHash === '#/interview' && next !== '#/interview') {
            setActiveInterview(null);
          }
          setRoute(next);
        });
        window.scrollTo(0, 0);
      };
      if (!canTransition() || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
        commit();
        return;
      }
      const transition = document.startViewTransition(commit);
      transition.ready.catch(() => {});
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const refreshUser = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.me });
  }, [queryClient]);

  const handleAuthenticated = useCallback(
    (user: UserDTO) => {
      queryClient.setQueryData(queryKeys.me, user);
    },
    [queryClient],
  );

  const handleLogout = useCallback(async () => {
    await apiClient.logout().catch(() => undefined);
    queryClient.setQueryData(queryKeys.me, null);
    queryClient.removeQueries({ queryKey: queryKeys.resumes });
    setResume(null);
    setActiveInterview(null);
    setCompletedInterview(null);
    try {
      sessionStorage.removeItem('intraview-resume');
      sessionStorage.removeItem('intraview-report');
    } catch {
      /* ignore */
    }
    window.location.hash = '#/';
  }, [queryClient]);

  const handleDeleteAccount = useCallback(async () => {
    await apiClient.deleteMe();
    await handleLogout();
  }, [handleLogout]);

  const openResume = useCallback((next: ResumeDTO, mode: LandingMode) => {
    setResume(next);
    setActiveInterview(null);
    try {
      sessionStorage.setItem('intraview-resume', JSON.stringify(next));
    } catch {
      /* In-memory navigation still works. */
    }
    window.location.hash = mode === 'interview' ? '#/setup' : `#/${mode}`;
  }, []);

  const finishInterview = useCallback((record: InterviewDTO) => {
    setCompletedInterview(record);
    setActiveInterview(null);
    try {
      sessionStorage.setItem('intraview-report', JSON.stringify(record));
    } catch {
      /* ignore */
    }
    window.location.hash = '#/feedback';
  }, []);

  if (meQuery.isPending) {
    return (
      <main className="intraview-panel">
        <p className="intraview-kicker">INTRAVIEW</p>
        <h1>Checking your session…</h1>
      </main>
    );
  }

  const user = meQuery.data;
  if (!user) {
    return <AuthScreen onAuthenticated={handleAuthenticated} />;
  }

  function renderRoute() {
    if (route === '#/') {
      return (
        <LandingScreen
          user={user!}
          recent={resume}
          lastInterviewId={completedInterview?.id ?? null}
          openResume={openResume}
          onLogout={handleLogout}
          onDeleteAccount={handleDeleteAccount}
        />
      );
    }

    if (route === '#/feedback' && completedInterview) {
      return <FeedbackScreen interview={completedInterview} />;
    }

    if (!resume) {
      return <Notice heading="Upload a resume to get started" />;
    }

    if (route === '#/roast' || route === '#/improve') {
      return (
        <JobRunner
          key={`${route}-${resume.id}`}
          resume={resume}
          kind={route === '#/roast' ? 'roast' : 'improve'}
          onRefreshUser={refreshUser}
        />
      );
    }

    if (route === '#/setup') {
      return (
        <InterviewSetupScreen
          user={user!}
          resume={resume}
          onRefreshUser={refreshUser}
          start={(session) => {
            setActiveInterview(session);
            window.location.hash = '#/interview';
          }}
        />
      );
    }

    if (route === '#/interview' && activeInterview) {
      return (
        <InterviewScreen
          resume={resume}
          interview={activeInterview}
          onFinish={finishInterview}
          onRefreshUser={refreshUser}
        />
      );
    }

    return <Notice heading="Set up an interview to continue" back="#/setup" />;
  }

  return (
    <div key={route} className={canTransition() ? undefined : 'intraview-content-enter'}>
      {renderRoute()}
    </div>
  );
}
