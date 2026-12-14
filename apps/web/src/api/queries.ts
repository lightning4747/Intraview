import { useQuery } from '@tanstack/react-query';
import { apiClient, ApiError } from './client';
import type { InterviewDTO, JobDTO, ResumeDTO, UserDTO } from './types';

export const queryKeys = {
  me: ['me'] as const,
  resumes: ['resumes'] as const,
  resume: (id: string) => ['resumes', id] as const,
  job: (id: string) => ['jobs', id] as const,
  interview: (id: string) => ['interviews', id] as const,
};

export function useMeQuery() {
  return useQuery<UserDTO | null, ApiError>({
    queryKey: queryKeys.me,
    queryFn: async ({ signal }) => {
      try {
        const res = await apiClient.getMe(signal);
        return res.user;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          return null;
        }
        throw err;
      }
    },
    retry: false,
    staleTime: 30_000,
  });
}

export function useResumesQuery(enabled: boolean) {
  return useQuery<ResumeDTO[], ApiError>({
    queryKey: queryKeys.resumes,
    queryFn: async ({ signal }) => {
      const res = await apiClient.listResumes(signal);
      return res.resumes;
    },
    enabled,
    staleTime: 30_000,
  });
}

export function useResumeQuery(resumeId: string | undefined) {
  return useQuery<ResumeDTO, ApiError>({
    queryKey: queryKeys.resume(resumeId ?? ''),
    queryFn: async ({ signal }) => {
      const res = await apiClient.getResume(resumeId!, signal);
      return res.resume;
    },
    enabled: Boolean(resumeId),
    staleTime: 60_000,
  });
}

export function useJobQuery(jobId: string | null) {
  return useQuery<JobDTO, ApiError>({
    queryKey: queryKeys.job(jobId ?? ''),
    queryFn: async ({ signal }) => {
      const res = await apiClient.getJob(jobId!, signal);
      return res.job;
    },
    enabled: Boolean(jobId),
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      if (status === 'COMPLETED' || status === 'FAILED') {
        return false;
      }
      return 1_500;
    },
  });
}

export function useInterviewQuery(interviewId: string | null, enabled = true) {
  return useQuery<InterviewDTO, ApiError>({
    queryKey: queryKeys.interview(interviewId ?? ''),
    queryFn: async ({ signal }) => {
      const res = await apiClient.getInterview(interviewId!, signal);
      return res.interview;
    },
    enabled: Boolean(interviewId) && enabled,
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      if (
        status === 'COMPLETED' ||
        status === 'REFUNDED' ||
        status === 'FAILED_NO_WORKER' ||
        status === 'ABANDONED_DISCONNECT'
      ) {
        return false;
      }
      return 2_000;
    },
  });
}
