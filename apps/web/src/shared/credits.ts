import type { ActionType, ResumeDTO, SpiceLevel } from '../api/types';

export type LandingMode = ActionType | 'interview';

export const MIN_UPLOAD_CREDITS = 1;

export const CREDIT_COSTS: Record<LandingMode, number> = {
  roast: 1,
  improve: 1,
  interview: 3,
};

export function requiredCreditsForAction(mode: LandingMode): number {
  return CREDIT_COSTS[mode];
}

export function hasSufficientCredits(
  creditBalance: number | null | undefined,
  requiredCredits: number,
): boolean {
  return (
    typeof creditBalance === 'number' &&
    Number.isFinite(creditBalance) &&
    creditBalance >= requiredCredits
  );
}

export type HistoryActionResolution =
  | { kind: 'restore'; mode: LandingMode }
  | { kind: 'run'; mode: LandingMode; requiredCredits: number }
  | { kind: 'blocked'; mode: LandingMode; requiredCredits: number };

export function resolveHistoryAction(
  resume: ResumeDTO,
  mode: LandingMode,
  creditBalance: number | null | undefined,
): HistoryActionResolution {
  if (mode === 'roast' && resume.latestRoast) {
    return { kind: 'restore', mode };
  }
  if (mode === 'improve' && resume.latestImprove) {
    return { kind: 'restore', mode };
  }
  const req = requiredCreditsForAction(mode);
  if (hasSufficientCredits(creditBalance, req)) {
    return { kind: 'run', mode, requiredCredits: req };
  }
  return { kind: 'blocked', mode, requiredCredits: req };
}

export interface GateEvent {
  preventDefault?: () => void;
  stopPropagation?: () => void;
  key?: string;
}

export function gateUploadInteraction(
  event: GateEvent | undefined,
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
): boolean {
  if (!hasSufficientCredits(creditBalance, MIN_UPLOAD_CREDITS)) {
    event?.preventDefault?.();
    event?.stopPropagation?.();
    onInsufficientCredits(MIN_UPLOAD_CREDITS);
    return false;
  }
  return true;
}

export function gateUploadDrop(
  event: GateEvent | undefined,
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
  onResetDrag?: () => void,
): boolean {
  if (!hasSufficientCredits(creditBalance, MIN_UPLOAD_CREDITS)) {
    event?.preventDefault?.();
    onResetDrag?.();
    onInsufficientCredits(MIN_UPLOAD_CREDITS);
    return false;
  }
  return true;
}

export function gateLandingSubmit(
  mode: LandingMode | null,
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
): boolean {
  if (!mode) {
    return false;
  }
  const req = requiredCreditsForAction(mode);
  if (!hasSufficientCredits(creditBalance, req)) {
    onInsufficientCredits(req);
    return false;
  }
  return true;
}

export function gateHistoryAction(
  resume: ResumeDTO,
  mode: LandingMode,
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
): HistoryActionResolution {
  const resolution = resolveHistoryAction(resume, mode, creditBalance);
  if (resolution.kind === 'blocked') {
    onInsufficientCredits(resolution.requiredCredits);
  }
  return resolution;
}

export function gateRoastSpiceChange(
  currentSpice: SpiceLevel,
  nextSpice: SpiceLevel,
  creditBalance: number | null | undefined,
  onChangeSpice: (spice: SpiceLevel) => void,
  onInsufficientCredits: (requiredCredits: number) => void,
): boolean {
  if (currentSpice === nextSpice) {
    return false;
  }
  if (!hasSufficientCredits(creditBalance, CREDIT_COSTS.roast)) {
    onInsufficientCredits(CREDIT_COSTS.roast);
    return false;
  }
  onChangeSpice(nextSpice);
  return true;
}

export function gateImproveCtaClick(
  event: GateEvent | undefined,
  resume: ResumeDTO,
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
): boolean {
  if (!resume.latestImprove && !hasSufficientCredits(creditBalance, CREDIT_COSTS.improve)) {
    event?.preventDefault?.();
    onInsufficientCredits(CREDIT_COSTS.improve);
    return false;
  }
  return true;
}

export function gateInterviewStart(
  creditBalance: number | null | undefined,
  onInsufficientCredits: (requiredCredits: number) => void,
): boolean {
  if (!hasSufficientCredits(creditBalance, CREDIT_COSTS.interview)) {
    onInsufficientCredits(CREDIT_COSTS.interview);
    return false;
  }
  return true;
}

export function handleCreditModalKeyDown(
  event: { key?: string; preventDefault?: () => void },
  open: boolean,
  onDismiss: () => void,
): boolean {
  if (open && event.key === 'Escape') {
    event.preventDefault?.();
    onDismiss();
    return true;
  }
  return false;
}
