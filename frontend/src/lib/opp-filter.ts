/* Grants and internships lists (components/views/search.tsx): the extra filters («Қазақстан», «Магистратура», «Мерзімі ≥ 7 күн»),
   the default order, and the page size. Pure, so it is unit-tested. */
import { CITIES } from '@/lib/data/static';
import { oppLeft } from '@/lib/domain';
import type { Opportunity } from '@/lib/types';

/** cards shown at first, and added by each «Көбірек көрсету» */
export const PAGE_SIZE = 20;
/** «Мерзімі ≥ 7 күн»: enough time left to prepare an application */
export const MIN_DAYS = 7;

const KZ = /казахстан|қазақстан|kazakhstan|^kz$/i;
const MASTER = /магистр|master|мастер/i;

/** in Kazakhstan: the feed names the country; a hand-made record has a city of ours */
export function oppInKz(o: Opportunity): boolean {
  if (o.feed) return KZ.test(o.feed.country ?? '');
  return !!o.city && o.city in CITIES;
}

/** the master's level is named in the title, the text or the audience */
export function oppMaster(o: Opportunity, text: string): boolean {
  const f = o.feed;
  return MASTER.test([text, f?.eligibility, f?.audience?.kk, f?.audience?.ru].filter(Boolean).join(' '));
}

export interface OppFilter { kz: boolean; ma: boolean; soon: boolean }

export function oppPasses(o: Opportunity, f: OppFilter, text: string): boolean {
  if (f.kz && !oppInKz(o)) return false;
  if (f.ma && !oppMaster(o, text)) return false;
  if (f.soon && oppLeft(o) < MIN_DAYS) return false;
  return true;
}

/** default order: a deadline you can still meet, soonest first; then those ending today or tomorrow (too late to prepare
    for most); then the ones without a deadline */
const rank = (o: Opportunity) => { const n = oppLeft(o); return !Number.isFinite(n) ? 2 : n < 2 ? 1 : 0; };
export function oppOrder(a: Opportunity, b: Opportunity): number {
  const ra = rank(a), rb = rank(b);
  if (ra !== rb) return ra - rb;
  const la = oppLeft(a), lb = oppLeft(b);
  return la === lb ? 0 : la - lb;
}
