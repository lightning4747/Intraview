export interface UserDTO {
  id: string;
  email: string;
  creditBalance: number;
  createdAt: string;
}

export interface ResumeDTO {
  id: string;
  title: string;
  extractedText: string;
  contentSha256: string;
  createdAt: string;
  expiresAt: string;
  latestRoast?: RoastResult;
  latestImprove?: ImproveResult;
}

export type SpiceLevel = 'mild' | 'medium' | 'extra';
export type ActionType = 'roast' | 'improve';
export type JobStatus = 'PENDING' | 'PROCESSING' | 'COMPLETED' | 'FAILED';

export interface RoastPoint {
  section: string;
  quote: string;
  critique: string;
}

export interface RoastResult {
  spiceLevel: string;
  verdict: string;
  burnScore: number;
  roasts: RoastPoint[];
  closingNote: string;
}

export interface ImproveSuggestion {
  section: string;
  reason: string;
  before: string;
  after: string;
}

export interface ImproveResult {
  summary: string;
  suggestions: ImproveSuggestion[];
}

export interface JobDTO<TResult = RoastResult | ImproveResult> {
  id: string;
  resumeId: string;
  actionType: ActionType;
  status: JobStatus;
  modelUsed?: string;
  resultPayload?: TResult;
  errorMessage?: string;
  createdAt: string;
  completedAt?: string;
}

export type InterviewStatus =
  | 'CREATED'
  | 'WAITING_FOR_WORKER'
  | 'LIVE'
  | 'FAILED_NO_WORKER'
  | 'FINALIZING'
  | 'COMPLETED'
  | 'ABANDONED_DISCONNECT'
  | 'REFUNDED';

export interface TranscriptTurn {
  questionIndex: number;
  question: string;
  answer: string;
}

export interface InterviewScoreNote {
  questionIndex: number;
  score: number;
  feedback: string;
}

export interface InterviewEvaluation {
  overallScore: number;
  summary: string;
  strengths: string[];
  improvements: string[];
  questionNotes: InterviewScoreNote[];
}

export interface InterviewDTO {
  id: string;
  resumeId: string;
  livekitRoomName: string;
  status: InterviewStatus;
  transcript?: TranscriptTurn[];
  evaluationScores?: InterviewEvaluation;
  answerCount: number;
  durationSeconds: number;
  liveAt?: string;
  createdAt: string;
  endedAt?: string;
}

export interface AuthCredentialsRequest {
  email: string;
  password: string;
  turnstileToken: string;
}

export interface StartInterviewRequest {
  resumeId: string;
  style?: 'friendly' | 'realistic' | 'tough';
  questionCount?: number;
}

export interface StartInterviewResponse {
  interviewId: string;
  roomToken: string;
  wsUrl: string;
}

export interface ProblemDetails {
  status?: number;
  title?: string;
  detail?: string;
}
