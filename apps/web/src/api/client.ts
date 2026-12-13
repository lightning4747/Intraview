import type {
  AuthCredentialsRequest,
  InterviewDTO,
  JobDTO,
  ProblemDetails,
  ResumeDTO,
  StartInterviewRequest,
  StartInterviewResponse,
  UserDTO,
} from './types';

export class ApiError extends Error {
  readonly status: number;
  readonly title: string;
  readonly detail: string;
  readonly retryAfterSeconds: number | null;

  constructor(
    status: number,
    title: string,
    detail: string,
    retryAfterSeconds: number | null = null,
  ) {
    super(detail || title || `Request failed (${status})`);
    this.name = 'ApiError';
    this.status = status;
    this.title = title;
    this.detail = detail;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

let unauthorizedHandler: (() => void) | null = null;

export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

function defaultMessageForStatus(status: number, retryAfter: number | null): string {
  switch (status) {
    case 401:
      return 'Your session has expired. Please log in again.';
    case 402:
      return 'You do not have enough credits for this action.';
    case 429:
      return retryAfter
        ? `Too many requests. Please wait ${retryAfter} seconds and try again.`
        : 'Too many requests or daily limit reached. Please try again later.';
    case 503:
      return 'Service is temporarily unavailable. Please try again in a moment.';
    default:
      return `Request failed with status ${status}.`;
  }
}

async function parseError(response: Response): Promise<ApiError> {
  const retryHeader = response.headers.get('Retry-After');
  const parsedRetry = retryHeader ? Number.parseInt(retryHeader, 10) : Number.NaN;
  const retryAfterSeconds = Number.isFinite(parsedRetry) && parsedRetry > 0 ? parsedRetry : null;

  let problem: ProblemDetails | null = null;
  try {
    const text = await response.text();
    if (text) {
      problem = JSON.parse(text) as ProblemDetails;
    }
  } catch {
    problem = null;
  }

  const title = problem?.title || response.statusText || 'Error';
  const detail =
    problem?.detail?.trim() || defaultMessageForStatus(response.status, retryAfterSeconds);

  return new ApiError(response.status, title, detail, retryAfterSeconds);
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  formData?: FormData;
  idempotencyKey?: string;
  signal?: AbortSignal;
  suppressUnauthorizedHook?: boolean;
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers = new Headers();
  headers.set('Accept', 'application/json');

  if (options.idempotencyKey) {
    headers.set('Idempotency-Key', options.idempotencyKey);
  }

  let body: BodyInit | undefined;
  if (options.formData) {
    body = options.formData;
  } else if (options.body !== undefined) {
    headers.set('Content-Type', 'application/json');
    body = JSON.stringify(options.body);
  }

  const init: RequestInit = {
    method: options.method ?? (body !== undefined ? 'POST' : 'GET'),
    credentials: 'include',
    headers,
    body,
  };

  if (options.signal !== undefined) {
    const signal: unknown = options.signal;
    if (typeof signal !== 'object' || signal === null || !('aborted' in signal)) {
      throw new TypeError("Window.fetch: 'signal' member of RequestInit is not an object.");
    }
    init.signal = options.signal;
  }

  const response = await fetch(path, init);

  if (!response.ok) {
    if (response.status === 401 && !options.suppressUnauthorizedHook) {
      unauthorizedHandler?.();
    }
    throw await parseError(response);
  }

  if (response.status === 204) {
    return undefined as T;
  }

  return (await response.json()) as T;
}

export const apiClient = {
  register(payload: AuthCredentialsRequest): Promise<{ user: UserDTO }> {
    return request('/api/v1/auth/register', {
      method: 'POST',
      body: payload,
      suppressUnauthorizedHook: true,
    });
  },

  login(payload: AuthCredentialsRequest): Promise<{ user: UserDTO }> {
    return request('/api/v1/auth/login', {
      method: 'POST',
      body: payload,
      suppressUnauthorizedHook: true,
    });
  },

  logout(): Promise<{ ok: boolean }> {
    return request('/api/v1/auth/logout', {
      method: 'POST',
      body: {},
      suppressUnauthorizedHook: true,
    });
  },

  getMe(signal?: AbortSignal): Promise<{ user: UserDTO }> {
    return request('/api/v1/me', {
      method: 'GET',
      signal,
      suppressUnauthorizedHook: true,
    });
  },

  deleteMe(): Promise<{ deleted: boolean }> {
    return request('/api/v1/me', {
      method: 'DELETE',
    });
  },

  uploadResume(file: File, signal?: AbortSignal): Promise<{ resume: ResumeDTO }> {
    const formData = new FormData();
    formData.append('file', file);
    return request('/api/v1/resumes', {
      method: 'POST',
      formData,
      signal,
    });
  },

  listResumes(signal?: AbortSignal): Promise<{ resumes: ResumeDTO[] }> {
    return request('/api/v1/resumes', {
      method: 'GET',
      signal,
    });
  },

  getResume(id: string, signal?: AbortSignal): Promise<{ resume: ResumeDTO }> {
    return request(`/api/v1/resumes/${encodeURIComponent(id)}`, {
      method: 'GET',
      signal,
    });
  },

  enqueueRoast(
    resumeId: string,
    idempotencyKey: string,
    signal?: AbortSignal,
  ): Promise<{ jobId: string }> {
    return request(`/api/v1/resumes/${encodeURIComponent(resumeId)}/roast`, {
      method: 'POST',
      body: {},
      idempotencyKey,
      signal,
    });
  },

  enqueueImprove(
    resumeId: string,
    idempotencyKey: string,
    signal?: AbortSignal,
  ): Promise<{ jobId: string }> {
    return request(`/api/v1/resumes/${encodeURIComponent(resumeId)}/improve`, {
      method: 'POST',
      body: {},
      idempotencyKey,
      signal,
    });
  },

  getJob(jobId: string, signal?: AbortSignal): Promise<{ job: JobDTO }> {
    return request(`/api/v1/jobs/${encodeURIComponent(jobId)}`, {
      method: 'GET',
      signal,
    });
  },

  warmupInterview(signal?: AbortSignal): Promise<{ ok: boolean }> {
    return request('/api/v1/interviews/warmup', {
      method: 'POST',
      body: {},
      signal,
    });
  },

  startInterview(
    payload: StartInterviewRequest,
    idempotencyKey: string,
    signal?: AbortSignal,
  ): Promise<StartInterviewResponse> {
    return request('/api/v1/interviews', {
      method: 'POST',
      body: payload,
      idempotencyKey,
      signal,
    });
  },

  getInterview(id: string, signal?: AbortSignal): Promise<{ interview: InterviewDTO }> {
    return request(`/api/v1/interviews/${encodeURIComponent(id)}`, {
      method: 'GET',
      signal,
    });
  },
};
