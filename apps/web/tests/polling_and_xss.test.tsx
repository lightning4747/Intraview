import { createElement, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { http, HttpResponse } from 'msw';
import { server } from './mocks/handlers';
import { useInterviewQuery, useJobQuery } from '../src/api/queries';
import { apiClient, ApiError, newIdempotencyKey } from '../src/api/client';
import InterviewSetupScreen from '../src/screens/InterviewSetupScreen';
import RoastScreen from '../src/screens/RoastScreen';
import type { ResumeDTO, RoastResult, UserDTO } from '../src/api/types';

function createWrapper() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
    },
  });
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children);
  };
}

function JobProbe({ jobId }: { jobId: string }) {
  const query = useJobQuery(jobId);
  const text = query.error ? `ERR:${query.error.message}` : (query.data?.status ?? 'LOADING');
  return createElement('div', { 'data-testid': 'job-status' }, text);
}

function InterviewProbe({ interviewId }: { interviewId: string }) {
  const query = useInterviewQuery(interviewId);
  return createElement('div', { 'data-testid': 'iv-status' }, query.data?.status ?? 'LOADING');
}

describe('Frontend polling, API errors, and untrusted output rendering', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('stops polling once job transitions from PROCESSING to COMPLETED', async () => {
    vi.useFakeTimers({
      toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'],
    });
    let calls = 0;

    server.use(
      http.get('/api/v1/jobs/job-123', () => {
        calls += 1;
        const status = calls === 1 ? 'PROCESSING' : 'COMPLETED';
        return HttpResponse.json({
          job: {
            id: 'job-123',
            resumeId: 'res-1',
            actionType: 'roast',
            status,
            createdAt: '2026-01-01T00:00:00Z',
          },
        });
      }),
    );

    render(createElement(JobProbe, { jobId: 'job-123' }), { wrapper: createWrapper() });

    await vi.advanceTimersByTimeAsync(50);
    expect(screen.getByTestId('job-status')).toHaveTextContent('PROCESSING');
    expect(calls).toBe(1);

    await vi.advanceTimersByTimeAsync(1_600);
    expect(screen.getByTestId('job-status')).toHaveTextContent('COMPLETED');
    expect(calls).toBe(2);

    await vi.advanceTimersByTimeAsync(4_500);
    expect(calls).toBe(2);
  });

  it('parses RFC 7807 API errors and generates UUID v4 idempotency keys', async () => {
    server.use(
      http.post('/api/v1/auth/login', () =>
        HttpResponse.json(
          { status: 429, title: 'Too Many Requests', detail: 'Rate limit active' },
          { status: 429 },
        ),
      ),
    );

    await expect(apiClient.login('a@example.com', 'pass123456', 'tok')).rejects.toMatchObject({
      name: 'ApiError',
      status: 429,
      detail: 'Rate limit active',
    } satisfies Partial<ApiError>);

    const key = newIdempotencyKey();
    expect(key).toMatch(/^[0-9a-f-]{36}$/i);
  });

  it('renders untrusted LLM strings as inert text without script injection', async () => {
    const resume: ResumeDTO = {
      id: 'res-xss',
      title: 'candidate.pdf',
      extractedText: 'Worked on backend APIs',
      contentSha256: 'abc123',
      createdAt: '2026-01-01T00:00:00Z',
      expiresAt: '2026-01-08T00:00:00Z',
    };
    const maliciousResult: RoastResult = {
      verdict: '<script>window.__xss=true</script>Generic summary',
      burnScore: 8,
      roasts: [
        {
          section: 'Experience',
          quote: 'Built things',
          critique: '<img src=x onerror="window.__xss=true"> Needs measurable metrics.',
        },
      ],
      closingNote: 'Rewrite bullets cleanly.',
    };

    const { container } = render(
      createElement(RoastScreen, {
        resume,
        result: maliciousResult,
        creditBalance: 2,
        onInsufficientCredits: vi.fn(),
      }),
    );

    await waitFor(() => {
      expect(screen.getByText(/Generic summary/)).toBeInTheDocument();
    });
    expect(screen.getByText(/Needs measurable metrics/)).toBeInTheDocument();
    expect(container.querySelectorAll('script')).toHaveLength(0);
    expect(container.querySelectorAll('img[onerror]')).toHaveLength(0);
  });

  it('stops interview polling on terminal FAILED_NO_WORKER and caps setup lengths at 10 min', async () => {
    vi.useFakeTimers({
      toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'],
    });
    let calls = 0;

    server.use(
      http.get('/api/v1/interviews/iv-term', () => {
        calls += 1;
        return HttpResponse.json({
          interview: {
            id: 'iv-term',
            resumeId: 'res-1',
            status: 'FAILED_NO_WORKER',
            answerCount: 0,
            durationSeconds: 0,
            createdAt: '2026-01-01T00:00:00Z',
          },
        });
      }),
    );

    render(createElement(InterviewProbe, { interviewId: 'iv-term' }), { wrapper: createWrapper() });

    await vi.advanceTimersByTimeAsync(50);
    expect(screen.getByTestId('iv-status')).toHaveTextContent('FAILED_NO_WORKER');
    expect(calls).toBe(1);

    await vi.advanceTimersByTimeAsync(5_000);
    expect(calls).toBe(1);

    vi.useRealTimers();

    const user: UserDTO = {
      id: 'user-1',
      email: 'a@example.com',
      creditBalance: 5,
      createdAt: '2026-01-01T00:00:00Z',
    };
    const resume: ResumeDTO = {
      id: 'res-1',
      title: 'cv.pdf',
      extractedText: 'Backend engineer',
      contentSha256: 'abc',
      createdAt: '2026-01-01T00:00:00Z',
      expiresAt: '2026-01-08T00:00:00Z',
    };
    render(
      createElement(InterviewSetupScreen, {
        user,
        resume,
        onRefreshUser: vi.fn(),
        start: vi.fn(),
        onInsufficientCredits: vi.fn(),
      }),
    );
    expect(screen.getByText('10 min')).toBeInTheDocument();
    expect(screen.queryByText('15 min')).not.toBeInTheDocument();
    expect(screen.queryByText('30 min')).not.toBeInTheDocument();
    expect(screen.queryByText('45 min')).not.toBeInTheDocument();
  });
});
