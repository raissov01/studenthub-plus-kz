import { test } from "node:test";
import assert from "node:assert/strict";
import { cardKey, cleanState, dueQueue, isDue, isLegacyState, MAX_DAYS, migrateLegacy, RETENTIONS, type SrState } from "./srs";
import { previewIntervals, review } from "./srs-engine";
import { daysBetween } from "./calendar";

const T = "2026-11-04";
const K = { key: "d:abc" };

/** a card reviewed `good` n times on the days it came due */
function grown(n: number, grade: "good" | "easy" = "good", opts: { key?: string; retention?: number } = K) {
  let s: SrState | undefined;
  let day = T;
  for (let i = 0; i < n; i++) { s = review(s, grade, day, opts); day = s.due; }
  return { s: s as SrState, day };
}

test("a new card: hard < good < easy, all at least a day; again stays due today", () => {
  const p = previewIntervals(undefined, T, K);
  assert.equal(p.again, 0);
  assert.ok(p.hard >= 1 && p.hard < p.good && p.good < p.easy, JSON.stringify(p));
  const good = review(undefined, "good", T, K);
  assert.equal(good.v, 2);
  assert.equal(good.interval, p.good);
  assert.equal(daysBetween(T, good.due), p.good);
  assert.equal(good.phase, 2);
  const again = review(undefined, "again", T, K);
  assert.equal(again.due, T);
  assert.equal(again.phase, 1);
  assert.ok(isDue(again, T));
  assert.ok(!isDue(good, T));
});

test("the interval under a button is exactly the one the button gives (fuzz is seeded)", () => {
  let s: SrState | undefined;
  let day = T;
  for (let i = 0; i < 8; i++) {
    const p = previewIntervals(s, day, K);
    for (const g of ["hard", "good", "easy"] as const) assert.equal(review(s, g, day, K).interval, p[g]);
    assert.deepEqual(previewIntervals(s, day, K), p);
    s = review(s, "good", day, K);
    day = s.due;
  }
});

test("fuzz differs per card: two cards in the same state can get different gaps, each preview still equals its answer", () => {
  const { s, day } = grown(3, "good", { key: "base" });
  assert.ok(previewIntervals(s, day, { key: "base" }).good >= 3);
  const goods = new Set<number>();
  for (const key of ["a", "b", "c", "d", "e", "f", "g", "h"]) {
    const p = previewIntervals(s, day, { key });
    for (const g of ["hard", "good", "easy"] as const) assert.equal(review(s, g, day, { key }).interval, p[g]);
    goods.add(p.good);
  }
  assert.ok(goods.size > 1, `all keys gave ${[...goods]}`);
});

test("again keeps a learning card in the learning phase, a review card goes to relearning", () => {
  const learning = review(undefined, "again", T, K);
  assert.equal(learning.phase, 1);
  assert.equal(review(learning, "again", T, K).phase, 1);
  const g = grown(3);
  assert.equal(review(g.s, "again", g.day, K).phase, 3);
});

test("rows of another version are neither read nor rewritten", () => {
  const future = { v: 3, due: T, stability: 4, difficulty: 5, ease: 2.5 };
  assert.equal(isLegacyState(future), false);
  assert.equal(cleanState(future), undefined);
  assert.equal(isLegacyState({ v: 2, due: T }), false);
  assert.equal(isLegacyState({ reps: 1, interval: 2, ease: 2.5, due: T }), true);
});

test("intervals grow with every good answer and keep hard < good < easy", () => {
  let s: SrState | undefined;
  let day = T;
  let prev = 0;
  for (let i = 0; i < 5; i++) {
    const p = previewIntervals(s, day, K);
    assert.ok(p.hard < p.good && p.good < p.easy, JSON.stringify(p));
    s = review(s, "good", day, K);
    assert.ok(s.interval > prev, `${s.interval} after ${prev}`);
    prev = s.interval;
    day = s.due;
  }
});

test("forgetting: again is due today as relearning, counts a lapse, lowers stability; the next good is short", () => {
  const { s, day } = grown(4);
  const a = review(s, "again", day, K);
  assert.equal(a.due, day);
  assert.equal(a.interval, 0);
  assert.equal(a.phase, 3);
  assert.equal(a.lapses, s.lapses + 1);
  assert.ok(a.stability < s.stability);
  assert.ok(a.difficulty >= s.difficulty);
  const back = review(a, "good", day, K);
  assert.ok(back.interval < s.interval, `${back.interval} should be shorter than ${s.interval}`);
  assert.equal(back.phase, 2);
});

test("easy gives a longer gap than good and lowers difficulty; again/hard never do", () => {
  const { s, day } = grown(3);
  const g = review(s, "good", day, K), e = review(s, "easy", day, K), h = review(s, "hard", day, K), a = review(s, "again", day, K);
  assert.ok(e.interval > g.interval && g.interval > h.interval);
  assert.ok(e.difficulty <= g.difficulty && g.difficulty <= h.difficulty && h.difficulty <= a.difficulty);
});

test("desired retention: a higher value gives shorter gaps", () => {
  const { s, day } = grown(3, "good", { key: "x" });
  const at = (r: number) => previewIntervals(s, day, { key: "x", retention: r });
  const [lo, mid, hi] = RETENTIONS.map(at);
  assert.ok(lo.good > mid.good && mid.good > hi.good, JSON.stringify([lo, mid, hi]));
  assert.deepEqual(previewIntervals(s, day, { key: "x" }), mid); // the default is 0.9
  assert.deepEqual(previewIntervals(s, day, { key: "x", retention: NaN }), mid); // junk falls back to the default
  for (const p of [lo, mid, hi]) assert.ok(p.hard < p.good && p.good < p.easy);
});

test("no interval passes the cap, however well the card is known", () => {
  const { s, day } = grown(14, "easy");
  assert.ok(s.interval <= MAX_DAYS);
  const p = previewIntervals(s, day, K);
  assert.ok(p.hard <= MAX_DAYS && p.good <= MAX_DAYS && p.easy <= MAX_DAYS);
  assert.ok(p.hard >= 1);
  const long: SrState = { v: 2, stability: 5000, difficulty: 3, phase: 2, reps: 12, interval: 365, due: T, lapses: 0, last: T };
  const q = previewIntervals(long, T, K);
  assert.ok(q.easy <= MAX_DAYS && q.good <= MAX_DAYS);
});

/* ---------- migration from the SM-2 shape ---------- */

const sm2 = (o: Partial<Record<string, unknown>> = {}) => ({ reps: 3, interval: 13, ease: 2.5, due: "2026-11-20", lapses: 0, last: "2026-11-07", ...o });

test("migration keeps the due day: a card is not due earlier than SM-2 planned", () => {
  const m = cleanState(sm2())!;
  assert.equal(m.v, 2);
  assert.equal(m.due, "2026-11-20");
  assert.ok(!isDue(m, "2026-11-19"));
  assert.ok(isDue(m, "2026-11-20"));
  assert.equal(m.phase, 2);
  assert.equal(m.stability, 13);
  assert.equal(m.interval, 13);
  assert.equal(m.last, "2026-11-07"); // due − interval
  assert.equal(m.difficulty, 5); // the SM-2 start ease 2.5 is the middle
  assert.equal(m.lapses, 0);
});

test("migration maps ease to difficulty monotonically within 1..10", () => {
  const d = (ease: number) => cleanState(sm2({ ease }))!.difficulty;
  assert.equal(d(1.3), 10);
  assert.ok(d(1.3) > d(1.8) && d(1.8) > d(2.5) && d(2.5) > d(3.1));
  assert.equal(d(9), 1);
});

test("a migrated card keeps going: the next review grows from its interval", () => {
  const m = cleanState(sm2())!;
  const next = review(m, "good", "2026-11-20", K);
  assert.ok(next.interval > 13, `${next.interval}`);
  assert.equal(next.v, 2);
  assert.equal(next.reps, 4);
});

test("an SM-2 «again» row migrates to a learning card due the same day", () => {
  const forgotten = cleanState(sm2({ reps: 0, interval: 0, ease: 2.3, due: T, lapses: 2, last: T }))!;
  assert.equal(forgotten.phase, 3);
  assert.equal(forgotten.due, T);
  assert.equal(forgotten.interval, 0);
  assert.equal(forgotten.lapses, 2);
  assert.ok(isDue(forgotten, T));
  const learning = cleanState(sm2({ reps: 0, interval: 0, lapses: 0, due: T, last: T }))!;
  assert.equal(learning.phase, 1);
});

test("migration is idempotent and versioned", () => {
  const raw = sm2({ lapses: 1, ease: 2.1 });
  assert.ok(isLegacyState(raw));
  const once = cleanState(raw)!;
  assert.ok(!isLegacyState(once));
  assert.deepEqual(cleanState(once), once);
  assert.deepEqual(cleanState(JSON.parse(JSON.stringify(once))), once);
  assert.deepEqual(cleanState({ key: "d:1", ...once }), once); // an IndexedDB row carries its key
  assert.deepEqual(migrateLegacy(raw, "2026-11-20"), once);
});

test("both shapes are accepted side by side (old and new devices)", () => {
  const rows = [sm2(), cleanState(sm2({ interval: 30, due: "2026-12-07" })), { key: "k", ...review(undefined, "good", T, K) }];
  const out = rows.map(cleanState);
  assert.ok(out.every(s => s && s.v === 2));
  // new rows keep an SM-2 ease so a cached old bundle still reads a sensible state
  const fresh = review(undefined, "good", T, K);
  assert.ok(typeof fresh.ease === "number" && fresh.ease >= 1.3 && fresh.ease <= 3.7);
  assert.equal(fresh.reps, 1);
});

test("stored states are validated", () => {
  assert.equal(cleanState(null), undefined);
  assert.equal(cleanState("x"), undefined);
  assert.equal(cleanState({ due: "soon" }), undefined);
  assert.equal(cleanState({ v: 2, due: T, stability: 0, difficulty: 5 }), undefined);
  assert.equal(cleanState({ v: 2, due: T, stability: "a", difficulty: 5 }), undefined);
  const old = cleanState({ due: T, ease: 0.2, reps: -1, interval: 9999 })!;
  assert.equal(old.interval, 0);
  assert.equal(old.difficulty, 10);
  assert.equal(old.last, T);
  const v2 = cleanState({ v: 2, due: T, stability: 5, difficulty: 99, phase: 7, interval: 9999 })!;
  assert.equal(v2.difficulty, 10);
  assert.equal(v2.phase, 2);
  assert.equal(v2.interval, MAX_DAYS);
});

/* ---------- keys and queue ---------- */

test("card keys are stable, differ by deck and text, ignore surrounding spaces", () => {
  assert.equal(cardKey("d1", "Медиана", "орта"), cardKey("d1", " Медиана ", "орта "));
  assert.notEqual(cardKey("d1", "Медиана", "орта"), cardKey("d2", "Медиана", "орта"));
  assert.notEqual(cardKey("d1", "Медиана", "орта"), cardKey("d1", "Медиана", "ортасы"));
  assert.match(cardKey("d1", "q", "a"), /^d1:[0-9a-z]+$/);
});

test("today's queue: overdue first, then new cards up to the limit, duplicates and empty cards skipped", () => {
  const deck = { id: "d", cards: [{ q: "a", a: "1" }, { q: "b", a: "2" }, { q: "c", a: "3" }, { q: "a", a: "1" }, { q: "", a: "x" }, { q: "e", a: "5" }] };
  const st: Record<string, SrState> = {
    [cardKey("d", "b", "2")]: cleanState(sm2({ reps: 1, interval: 2, due: "2026-11-03", last: "2026-11-01" }))!,
    [cardKey("d", "c", "3")]: cleanState(sm2({ reps: 1, interval: 2, due: "2026-11-09", last: T }))!,
    [cardKey("d", "e", "5")]: review(undefined, "good", "2026-10-29", K),
  };
  assert.ok(st[cardKey("d", "e", "5")].due <= T);
  const q = dueQueue([deck], st, T, 1);
  assert.deepEqual(q.map(c => c.q), ["e", "b", "a"]);
  assert.deepEqual(q.map(c => c.isNew), [false, false, true]);
  assert.equal(dueQueue([deck], st, T, 0).length, 2);
});
