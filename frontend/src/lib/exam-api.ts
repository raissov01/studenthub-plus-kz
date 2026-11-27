/* Exam simulator HTTP contract (FEATURE_EXAMSIM). Every path, wire type and header of /api/exam/* lives here, so a
   backend change touches one file. Source of truth: backend/internal/exam (routes.go, attempt.go, run.go, sync.go,
   review.go, content.go) and docs/exam-sim.md. JSON is snake_case as the Go structs send it. */
import { api, ApiError } from '@/lib/account';
import type { Lang } from '@/lib/types';

export { ApiError };

/** the tab session header every attempt-scoped write carries (single active tab) */
export const SESSION_HEADER = 'X-Exam-Session';

export type ExamCode = 'sat' | 'ielts_academic';
export type SectionKind = 'rw' | 'math' | 'listening' | 'reading' | 'writing' | 'speaking';
export type ItemType = 'mcq' | 'mcq_multi' | 'tfng' | 'ynng' | 'gap' | 'gap_choice' | 'match' | 'spr' | 'essay' | 'speaking';
export type RunStatus = 'pending' | 'active' | 'submitted' | 'expired' | 'skipped';
export type AttemptStatus = 'in_progress' | 'scoring' | 'scored' | 'abandoned';
/** API values of the display settings (S27); the CSS names are in lib/sim/settings.ts */
export type ApiTextSize = 'regular' | 'large' | 'xlarge';
export type ApiContrast = 'bw' | 'wb' | 'yb';
export interface ApiSettings { text_size?: ApiTextSize; contrast?: ApiContrast }
/** an answer: one option id / text (mcq, tfng, gap, spr, …), several ids (mcq_multi) */
export type AnswerValue = string | string[] | null;

export interface SectionOverview {
  id: number;
  position: number;
  kind: SectionKind;
  title: string;
  directions: Record<string, string> | null;
  break_after_sec: number;
  tools: Record<string, unknown> | null;
  minutes: number;
  questions: number;
  modules?: { id: number; stage: number; variant: string; duration_sec: number | null; questions: number }[];
}
export interface CatalogForm {
  id: number;
  slug: string;
  title: string;
  kind: 'full' | 'section' | 'preview';
  access: 'free' | 'premium';
  description: Record<string, string> | null;
  sections: SectionOverview[];
  open_attempt: number | null;
  best: number | null;
}
export interface CatalogExam { code: ExamCode; name: string; tools: Record<string, unknown> | null; forms: CatalogForm[] }
export interface FormOverview {
  form: {
    id: number; exam: ExamCode; exam_name: string; slug: string; title: string; kind: string; status: string;
    access: string; source: string; version: number; description: Record<string, string> | null; tools: Record<string, unknown> | null;
  };
  sections: SectionOverview[];
  rules: Record<'en' | 'kk' | 'ru', string>;
  attempts: { id: number; status: AttemptStatus; mode: string; started_at: string; score: number | null }[];
}
export interface PlanRun { run_id: number; section_kind: SectionKind; section_id: number; stage: number; minutes: number; questions: number; status: RunStatus }

export interface Run {
  id: number;
  position: number;
  module_id: number;
  section_id: number;
  section_kind: SectionKind;
  section_title: string;
  stage: number;
  status: RunStatus;
  duration_sec: number | null;
  review_sec: number;
  questions: number;
  started_at: string | null;
  deadline_at: string | null;
  writable_until: string | null;
  submitted_at: string | null;
}
export interface ItemOption { id: string; text: string }
export interface ItemData { options?: ItemOption[]; choose_n?: number; max_words?: number; min_words?: number; prep_sec?: number; speak_sec?: number }
export interface Item {
  id: number; group_id: number; position: number; number: number; number_span: number; type: ItemType;
  stem: string; data: ItemData; stimulus_id: number | null; points: number;
}
export interface Group {
  id: number; position: number; part_no: number; stimulus_id: number | null; layout: 'single' | 'split' | 'audio' | 'essay' | 'speaking';
  instructions: string; template_html: string; shared_options: ItemOption[] | null; options_reuse: boolean;
}
export interface Stimulus { id: number; kind: string; title: string; body_html: string; audio_parts: unknown }
export interface Content { module_id: number; groups: Group[]; stimuli: Stimulus[]; items: Item[]; assets: Record<string, string> }
export interface ResponseView { item_id: number; run_id: number; value: AnswerValue; marked: boolean; eliminated: string[] | null; time_spent_ms: number }
export interface AttemptState {
  attempt: {
    id: number; form_id: number; form_title: string; exam: ExamCode; mode: string; status: AttemptStatus;
    started_at: string; finished_at: string | null; break_ends_at: string | null;
  };
  runs: Run[];
  current?: { run: Run; content: Content };
  responses: ResponseView[];
  settings: ApiSettings | null;
  last_seq: number;
  /** this tab (X-Exam-Session) is the attempt's writer */
  session_ok: boolean;
  server_now: string;
}
export interface StartResp { run: Run; content: Content; server_now: string }

export type OpType = 'answer' | 'mark' | 'eliminate' | 'time' | 'event';
export interface Op {
  seq: number;
  run_id: number;
  type: OpType;
  payload: Record<string, unknown>;
  /** required, > 0, non-decreasing per module: ms since run.started_at on the server-offset clock
      (Date.now() + offset − started_at); the server refuses an op made after the deadline or before its last contact */
  elapsed_ms: number;
  client_at: string;
}
/** why a sync refused one op: every refused op is final (applied_seq covers it, the client drops it) */
export type RejectCode = 'stale' | 'bad_elapsed' | 'deadline_passed' | 'offline_grace_over' | 'run_not_active' | 'bad_op' | 'bad_item' | 'bad_value' | 'too_large' | 'unsupported_op' | string;
export interface SyncResp {
  applied_seq: number;
  rejected: { seq: number; code: RejectCode }[];
  runs: { id: number; status: RunStatus; deadline_at: string | null }[];
  server_now: string;
}
export type NextStep =
  | { kind: 'module' | 'section_intro'; run_id: number }
  | { kind: 'break'; run_id: number; break_ends_at: string }
  | { kind: 'finished'; attempt_status: AttemptStatus };
export interface SubmitResp { run: { id: number; status: RunStatus; submitted_at: string | null }; next: NextStep; server_now: string }

export interface DomainScore { domain: string; correct: number; total: number }
export interface Score {
  section: string; source: string; status: string;
  raw: number | null; raw_max: number | null; scaled: number | null; scaled_low: number | null; scaled_high: number | null;
  criteria: unknown; domains: DomainScore[] | null; estimate: boolean;
}
export interface ResultResp {
  attempt: {
    id: number; form_id: number; form_title: string; mode: string; status: AttemptStatus; started_at: string; finished_at: string | null;
    /** ops accepted after a module's deadline (made offline in time, synced late) */
    late_sync_accepted?: number;
  };
  exam: ExamCode; scoring_kind: string; scores: Score[]; overall: Score | null; pending: string[]; disclaimer: string;
}
export interface ReviewRow {
  item_id: number; number: number; section: SectionKind; type: ItemType; your: AnswerValue; correct: AnswerValue;
  ok: boolean | null; credit: number | null; marked: boolean; ms: number; domain: string; skipped: boolean;
}
export interface ReviewItemResp {
  item: Item; section: SectionKind; instructions: string; stimulus: Stimulus | null;
  response: { value: AnswerValue; marked: boolean; eliminated: string[] | null; time_spent_ms: number; credit: number | null; ok: boolean | null } | null;
  key: AnswerValue;
  explanation: { lang: string; text: string; en: string; options?: Record<string, string> };
  location: unknown;
}

/** ops per sync request (the server's MaxOps); a longer outbox goes as consecutive requests marked `more` */
export const SYNC_BATCH = 500;
/** serialized size of one sync request's ops; a 413 body_too_large halves the batch and resends */
export const SYNC_MAX_BYTES = 800_000;

const root = '/api/exam';
const sess = (session: string) => ({ [SESSION_HEADER]: session });

export const examApi = {
  catalog: (lang: Lang) => api<{ exams: CatalogExam[] }>(`${root}/catalog`, { lang, cache: 'no-store' }),
  form: (id: number, lang: Lang) => api<FormOverview>(`${root}/forms/${id}`, { lang, cache: 'no-store' }),
  /** 201 {attempt_id, plan}; 409 attempt_in_progress carries attempt_id in ApiError.data */
  createAttempt: (formId: number, session: string, lang: Lang) =>
    api<{ attempt_id: number; plan: PlanRun[]; server_now: string }>(`${root}/forms/${formId}/attempts`, {
      method: 'POST', lang, headers: sess(session), body: { mode: 'full', agreed: true, session_id: session },
    }),
  state: (attemptId: number, session: string, lang: Lang) =>
    api<AttemptState>(`${root}/attempts/${attemptId}`, { lang, cache: 'no-store', headers: sess(session) }),
  takeover: (attemptId: number, session: string, lang: Lang) =>
    api<{ ok: boolean; server_now: string }>(`${root}/attempts/${attemptId}/takeover`, {
      method: 'POST', lang, headers: sess(session), body: { session_id: session },
    }),
  settings: (attemptId: number, session: string, patch: ApiSettings, lang: Lang) =>
    api<{ settings: ApiSettings }>(`${root}/attempts/${attemptId}/settings`, { method: 'PATCH', lang, headers: sess(session), body: patch }),
  start: (runId: number, session: string, lang: Lang) =>
    api<StartResp>(`${root}/runs/${runId}/start`, { method: 'POST', lang, headers: sess(session), body: {} }),
  content: (runId: number, lang: Lang) => api<StartResp>(`${root}/runs/${runId}/content`, { lang, cache: 'no-store' }),
  /** one request in flight at a time (the runner's flush); `more` = further outbox batches follow right after this one */
  sync: (attemptId: number, session: string, ops: Op[], more: boolean, lang: Lang) =>
    api<SyncResp>(`${root}/attempts/${attemptId}/sync`, { method: 'POST', lang, headers: sess(session), body: { session_id: session, ops, ...(more ? { more: true } : {}) } }),
  /** 409 sync_pending while ops the client made are not on the server yet */
  submit: (runId: number, session: string, lastSeq: number, lang: Lang) =>
    api<SubmitResp>(`${root}/runs/${runId}/submit`, { method: 'POST', lang, headers: sess(session), body: { session_id: session, last_seq: lastSeq } }),
  finish: (attemptId: number, session: string, lang: Lang) =>
    api<{ status: AttemptStatus; result_url: string }>(`${root}/attempts/${attemptId}/finish`, { method: 'POST', lang, headers: sess(session), body: {} }),
  result: (attemptId: number, lang: Lang) => api<ResultResp>(`${root}/attempts/${attemptId}/result`, { lang, cache: 'no-store' }),
  review: (attemptId: number, lang: Lang, filter = '') =>
    api<{ rows: ReviewRow[] }>(`${root}/attempts/${attemptId}/review${filter ? `?filter=${encodeURIComponent(filter)}` : ''}`, { lang, cache: 'no-store' }),
  reviewItem: (attemptId: number, itemId: number, lang: Lang) =>
    api<ReviewItemResp>(`${root}/attempts/${attemptId}/review/items/${itemId}?lang=${lang === 'en' ? 'en' : lang}`, { lang, cache: 'no-store' }),
};

/** the id of the open attempt a 409 attempt_in_progress points at */
export function openAttemptOf(e: unknown): number | null {
  if (!(e instanceof ApiError) || e.code !== 'attempt_in_progress') return null;
  const id = (e.data as { attempt_id?: unknown } | undefined)?.attempt_id;
  return typeof id === 'number' ? id : null;
}
