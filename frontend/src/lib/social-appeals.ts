/* The admins' appeals screen of «Студент ағыны» (/admin/appeals, docs/api/social.md Deviation 31): the list item of
   GET /api/admin/social/appeals and the pure logic around it. Run: npx tsx --test src/lib/social-appeals.test.ts */
import { REPORT_REASONS, type ReportReason } from './social';

export type AppealFilter = 'open' | 'decided';
export type AppealAction = 'reverse' | 'uphold';

export interface AdminAppeal {
  id: number;
  target: 'post' | 'comment';
  item_id: string;
  post_id: string;
  title: string | null;
  body: string;
  /** the item's status now */
  status: 'pending' | 'removed' | 'published';
  mod_reason: ReportReason | null;
  removed_by_admin: boolean;
  hold_reason: string | null;
  /** a comment its author deleted after the decision (body is empty) */
  deleted: boolean;
  /** the student's appeal text */
  note: string | null;
  author_user_id: number;
  author_name: string;
  reports: number;
  reasons: Partial<Record<ReportReason, number>>;
  notes: string[];
  created_at: string;
  appeal_status: 'open' | 'upheld' | 'reversed';
  decided_at: string | null;
  decided_by_name: string | null;
  decision_note: string | null;
}

export interface AppealDecision { status: 'reversed' | 'upheld'; item_status: 'published' | 'removed' }

/** the note to the student, like the student's own appeal note */
export const APPEAL_NOTE_MAX = 500;

export const appealsPath = (f: AppealFilter) => `/api/admin/social/appeals?status=${f}`;
export const decisionPath = (id: number) => `/api/admin/social/appeals/${id}/decision`;

/** the request body: the note only when there is one, cut to the limit */
export function decisionBody(action: AppealAction, note: string): { action: AppealAction; note?: string } {
  const n = Array.from(note.trim()).slice(0, APPEAL_NOTE_MAX).join('');
  return n ? { action, note: n } : { action };
}

/** where the item is shown in the feed (the post, scrolled to the comment) */
export const appealLink = (a: Pick<AdminAppeal, 'target' | 'post_id' | 'item_id'>) =>
  `/feed?id=${encodeURIComponent(a.post_id)}${a.target === 'comment' ? '#c-' + a.item_id : ''}`;

/** what happened to the item before the appeal: hidden by reports (waiting), removed by a moderator or an admin */
export type ItemState = 'deleted' | 'hidden' | 'removed_admin' | 'removed' | 'published';
export function itemState(a: Pick<AdminAppeal, 'deleted' | 'status' | 'removed_by_admin'>): ItemState {
  if (a.deleted) return 'deleted';
  if (a.status === 'published') return 'published';
  if (a.status === 'pending') return 'hidden';
  return a.removed_by_admin ? 'removed_admin' : 'removed';
}

/** reverse needs the text: a comment its author deleted cannot be published again (the API answers 409 deleted) */
export const canReverse = (a: Pick<AdminAppeal, 'deleted' | 'appeal_status'>) => a.appeal_status === 'open' && !a.deleted;

/** the report reasons, most reports first, then in the report sheet's order */
export function reasonCounts(reasons: Partial<Record<ReportReason, number>>): [ReportReason, number][] {
  return REPORT_REASONS.filter(r => (reasons[r] ?? 0) > 0)
    .map(r => [r, reasons[r] as number] as [ReportReason, number])
    .sort((a, b) => b[1] - a[1]);
}

/** what the decision did, for the success message: published again, removed now, or left removed */
export type DecisionOutcome = 'restored' | 'removed' | 'kept_removed';
export function decisionOutcome(d: AppealDecision, before: AdminAppeal['status']): DecisionOutcome {
  if (d.status === 'reversed') return 'restored';
  return before === 'removed' ? 'kept_removed' : 'removed';
}

/** the open list after a decision: the decided appeal leaves it at once (the reload confirms) */
export const withoutAppeal = (list: AdminAppeal[], id: number) => list.filter(a => a.id !== id);

/** «2026-12-04 13:05» in Kazakhstan time (UTC+5), the clock the admins work by; '' for a missing or bad time */
export function appealTime(iso: string | null): string {
  const t = iso ? Date.parse(iso) : NaN;
  if (Number.isNaN(t)) return '';
  return new Date(t + 5 * 3600_000).toISOString().slice(0, 16).replace('T', ' ');
}
