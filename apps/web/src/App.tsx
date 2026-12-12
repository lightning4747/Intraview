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
import OutOfCreditsModal from './components/OutOfCreditsModal';
import AuthScreen from './screens/AuthScreen';
import FeedbackScreen from './screens/FeedbackScreen';
import ImproveScreen from './screens/ImproveScreen';
import InterviewScreen from './screens/InterviewScreen';
import InterviewSetupScreen, { type ActiveInterviewSession } from './screens/InterviewSetupScreen';
import LandingScreen, { type LandingMode, type LandingScreenProps } from './screens/LandingScreen';
import PricingScreen from './screens/PricingScreen';
import ResumePendingScreen from './screens/ResumePendingScreen';
import RoastScreen from './screens/RoastScreen';
import { hasSufficientCredits, requiredCreditsForAction } from './shared/credits';
import { getStoredResumeResult, mergeResumeResult, syncResumeInList } from './shared/historyRestore';

type Route =
  | '#/'
  | '#/roast'
  | '#/improve'
  | '#/setup'
  | '#/interview'
  | '#/feedback'
  | '#/pricing'
  | '#/top-up';

const routes = new Set<Route>([
  '#/',
  '#/roast',
  '#/improve',
  '#/setup',
  '#/interview',
  '#/feedback',
  '#/pricing',
  '#/top-up',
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

function initialSpiceLevel(
  stored: RoastResult | ImproveResult | null,
  kind: ActionType,
): SpiceLevel {
  if (kind === 'roast' && stored && 'spiceLevel' in stored) {
    const spice = stored.spiceLevel;
    if (spice === 'mild' || spice === 'medium' || spice === 'extra') {
      return spice;
    }
  }
  return 'medium';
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

function CreditGateRedirect({
  requiredCredits,
  onInsufficientCredits,
  user,
  recent,
  lastInterviewId,
  openResume,
  onLogout,
  onDeleteAccount,
}: LandingScreenProps & {
  requiredCredits: number;
}) {
  useEffect(() => {
    onInsufficientCredits(requiredCredits);
    window.location.hash = '#/';
  }, [requiredCredits, onInsufficientCredits]);

  return (
    <LandingScreen
      user={user}
      recent={recent}
      lastInterviewId={lastInterviewId}
      openResume={openResume}
      onLogout={onLogout}
      onDeleteAccount={onDeleteAccount}
      onInsufficientCredits={onInsufficientCredits}
    />
  );
}

function JobRunner({
  routeKey,
  resume,
  kind,
  creditBalance,
  onRefreshUser,
  onInsufficientCredits,
  onResultLoaded,
  onRunStateChange,
}: {
  routeKey: string;
  resume: ResumeDTO;
  kind: ActionType;
  creditBalance: number;
  onRefreshUser: () => void;
  onInsufficientCredits: (requiredCredits: number) => void;
  onResultLoaded: (
    resumeId: string,
    kind: ActionType,
    payload: RoastResult | ImproveResult,
  ) => void;
  onRunStateChange: (routeKey: string, active: boolean) => void;
}) {
  const storedResult = getStoredResumeResult(resume, kind);
  const [spiceLevel, setSpiceLevel] = useState<SpiceLevel>(() =>
    initialSpiceLevel(storedResult, kind),
  );
  const [forceRun, setForceRun] = useState(false);
  const [enqueuing, setEnqueuing] = useState(false);
  const [jobId, setJobId] = useState<string | null>(null);
  const [enqueueError, setEnqueueError] = useState('');
  const [attempt, setAttempt] = useState(0);

  const creditBalanceRef = useRef(creditBalance);
  creditBalanceRef.current = creditBalance;
  const reportedJobIdRef = useRef<string | null>(null);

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
    if (!forceRun && storedResult) {
      return;
    }

    const required = requiredCreditsForAction(kind);
    if (!hasSufficientCredits(creditBalanceRef.current, required)) {
      onRunStateChange(routeKey, false);
      onInsufficientCredits(required);
      if (forceRun) {
        setForceRun(false);
        setSpiceLevel(initialSpiceLevel(storedResult, kind));
      } else {
        window.location.hash = '#/';
      }
      return;
    }

    const controller = new AbortController();
    onRunStateChange(routeKey, true);
    setEnqueuing(true);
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
          setEnqueuing(false);
          onRefreshUser();
        }
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        setEnqueuing(false);
        if (err instanceof ApiError) {
          if (err.status === 402) {
            onRunStateChange(routeKey, false);
            onRefreshUser();
            onInsufficientCredits(required);
            if (forceRun) {
              setForceRun(false);
              setSpiceLevel(initialSpiceLevel(storedResult, kind));
            } else {
              window.location.hash = '#/';
            }
            return;
          }
          setEnqueueError(err.detail);
        } else if (err instanceof Error && err.name !== 'AbortError') {
          setEnqueueError(err.message);
        }
      });

    return () => controller.abort();
  }, [
    routeKey,
    resume.id,
    kind,
    spiceLevel,
    attempt,
    forceRun,
    storedResult,
    onRefreshUser,
    onInsufficientCredits,
    onRunStateChange,
  ]);

  const jobQuery = useJobQuery(jobId);
  const job = jobQuery.data;

  useEffect(() => {
    if (job?.status === 'COMPLETED' || job?.status === 'FAILED') {
      onRefreshUser();
    }
    if (
      job?.status === 'COMPLETED' &&
      job.resultPayload &&
      reportedJobIdRef.current !== job.id
    ) {
      reportedJobIdRef.current = job.id;
      onResultLoaded(resume.id, kind, job.resultPayload);
      setForceRun(false);
    }
  }, [
    job?.id,
    job?.status,
    job?.resultPayload,
    resume.id,
    kind,
    onRefreshUser,
    onResultLoaded,
  ]);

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

  const activeResult =
    !forceRun && storedResult
      ? storedResult
      : job?.status === 'COMPLETED' && job.resultPayload
        ? job.resultPayload
        : null;

  if (!activeResult) {
    const hasStartedRun = enqueuing || jobId !== null || Boolean(errorMessage);
    if (!hasStartedRun && !hasSufficientCredits(creditBalance, requiredCreditsForAction(kind))) {
      return null;
    }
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
          result={activeResult as RoastResult}
          spiceLevel={spiceLevel}
          onChangeSpice={(nextSpice) => {
            setForceRun(true);
            setSpiceLevel(nextSpice);
          }}
          creditBalance={creditBalance}
          onInsufficientCredits={onInsufficientCredits}
        />
      </div>
    );
  }

  return (
    <div className="intraview-content-enter">
      <ImproveScreen resume={resume} result={activeResult as ImproveResult} />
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
  const [creditModal, setCreditModal] = useState<{ open: boolean; requiredCredits: number }>({
    open: false,
    requiredCredits: 1,
  });
  const [inFlightRouteKey, setInFlightRouteKey] = useState<string | null>(null);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      queryClient.setQueryData(queryKeys.me, null);
      setActiveInterview(null);
      setCreditModal({ open: false, requiredCredits: 1 });
      setInFlightRouteKey(null);
    });
    return () => setUnauthorizedHandler(null);
  }, [queryClient]);

  useEffect(() => {
    setInFlightRouteKey((prev) => {
      const currentKey =
        resume && (route === '#/roast' || route === '#/improve')
          ? `${route}-${resume.id}`
          : null;
      return prev === currentKey ? prev : null;
    });
  }, [route, resume]);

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

  const openInsufficientCredits = useCallback((requiredCredits: number) => {
    setCreditModal({ open: true, requiredCredits });
  }, []);

  const closeCreditModal = useCallback(() => {
    setCreditModal((prev) => ({ ...prev, open: false }));
  }, []);

  const handleTopUpNavigation = useCallback(() => {
    setCreditModal((prev) => ({ ...prev, open: false }));
    window.location.hash = '#/pricing';
  }, []);

  const handleRunStateChange = useCallback((routeKey: string, active: boolean) => {
    setInFlightRouteKey((prev) => {
      const next = active ? routeKey : prev === routeKey ? null : prev;
      return prev === next ? prev : next;
    });
  }, []);

  const handleResultLoaded = useCallback(
    (resumeId: string, kind: ActionType, payload: RoastResult | ImproveResult) => {
      const target =
        resume?.id === resumeId
          ? resume
          : queryClient.getQueryData<ResumeDTO>(queryKeys.resume(resumeId)) ??
            queryClient
              .getQueryData<ResumeDTO[]>(queryKeys.resumes)
              ?.find((item) => item.id === resumeId);
      if (target) {
        const updated = mergeResumeResult(target, kind, payload);
        if (resume?.id === resumeId) {
          setResume(updated);
          try {
            sessionStorage.setItem('intraview-resume', JSON.stringify(updated));
          } catch {
            /* ignore */
          }
        }
        queryClient.setQueryData(queryKeys.resume(resumeId), updated);
        queryClient.setQueryData<ResumeDTO[] | undefined>(queryKeys.resumes, (list) =>
          syncResumeInList(list, updated),
        );
      }
      void queryClient.invalidateQueries({ queryKey: queryKeys.resumes });
    },
    [queryClient, resume],
  );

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
    setCreditModal({ open: false, requiredCredits: 1 });
    setInFlightRouteKey(null);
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
    setInFlightRouteKey(null);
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
          onInsufficientCredits={openInsufficientCredits}
        />
      );
    }

    if (route === '#/pricing' || route === '#/top-up') {
      return <PricingScreen user={user!} />;
    }

    if (route === '#/feedback' && completedInterview) {
      return <FeedbackScreen interview={completedInterview} />;
    }

    if (!resume) {
      return <Notice heading="Upload a resume to get started" />;
    }

    if (route === '#/roast' || route === '#/improve') {
      const kind: ActionType = route === '#/roast' ? 'roast' : 'improve';
      const routeKey = `${route}-${resume.id}`;
      const storedResult = getStoredResumeResult(resume, kind);
      const requiredCredits = requiredCreditsForAction(kind);
      const isJobActive = inFlightRouteKey === routeKey;
      if (
        !storedResult &&
        !isJobActive &&
        !hasSufficientCredits(user!.creditBalance, requiredCredits)
      ) {
        return (
          <CreditGateRedirect
            requiredCredits={requiredCredits}
            user={user!}
            recent={resume}
            lastInterviewId={completedInterview?.id ?? null}
            openResume={openResume}
            onLogout={handleLogout}
            onDeleteAccount={handleDeleteAccount}
            onInsufficientCredits={openInsufficientCredits}
          />
        );
      }

      return (
        <JobRunner
          key={routeKey}
          routeKey={routeKey}
          resume={resume}
          kind={kind}
          creditBalance={user!.creditBalance}
          onRefreshUser={refreshUser}
          onInsufficientCredits={openInsufficientCredits}
          onResultLoaded={handleResultLoaded}
          onRunStateChange={handleRunStateChange}
        />
      );
    }

    if (route === '#/setup') {
      return (
        <InterviewSetupScreen
          user={user!}
          resume={resume}
          onRefreshUser={refreshUser}
          onInsufficientCredits={openInsufficientCredits}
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
    <>
      <div key={route} className={canTransition() ? undefined : 'intraview-content-enter'}>
        {renderRoute()}
      </div>
      <OutOfCreditsModal
        open={creditModal.open}
        creditBalance={user.creditBalance}
        requiredCredits={creditModal.requiredCredits}
        onDismiss={closeCreditModal}
        onTopUp={handleTopUpNavigation}
      />
    </>
  );
}
