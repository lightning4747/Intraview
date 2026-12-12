import type { ActionType, ImproveResult, ResumeDTO, RoastResult } from '../api/types';

export function getStoredResumeResult(resume: ResumeDTO, kind: 'roast'): RoastResult | null;
export function getStoredResumeResult(resume: ResumeDTO, kind: 'improve'): ImproveResult | null;
export function getStoredResumeResult(
  resume: ResumeDTO,
  kind: ActionType,
): RoastResult | ImproveResult | null;
export function getStoredResumeResult(
  resume: ResumeDTO,
  kind: ActionType,
): RoastResult | ImproveResult | null {
  if (kind === 'roast') {
    return resume.latestRoast ?? null;
  }
  return resume.latestImprove ?? null;
}

export function mergeResumeResult(
  resume: ResumeDTO,
  kind: ActionType,
  payload: RoastResult | ImproveResult,
): ResumeDTO {
  if (kind === 'roast') {
    return {
      ...resume,
      latestRoast: payload as RoastResult,
    };
  }
  return {
    ...resume,
    latestImprove: payload as ImproveResult,
  };
}

export function syncResumeInList(
  list: ResumeDTO[] | undefined,
  updated: ResumeDTO,
): ResumeDTO[] | undefined {
  if (!list) {
    return undefined;
  }
  let found = false;
  const next = list.map((item) => {
    if (item.id === updated.id) {
      found = true;
      return updated;
    }
    return item;
  });
  return found ? next : [updated, ...next];
}
