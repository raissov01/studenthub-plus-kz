import { test } from "node:test";
import assert from "node:assert/strict";
import { notifs, payText, resolveMatchJob, typeLabel, unreadCount } from "./domain";
import type { I18n } from "./format";
import type { AppState, Content, Job } from "./types";

const I = { lang: "ru", tt: (_kk: string, ru: string) => ru } as unknown as I18n;

test("a job match link can resolve only its requested job", () => {
  const first = { id: "first" } as Job;
  const second = { id: "second" } as Job;
  const jobs = [first, second];
  assert.equal(resolveMatchJob(jobs, second.id, first.id), second);
  assert.equal(resolveMatchJob(jobs, "missing", first.id), undefined);
  assert.equal(resolveMatchJob([], second.id, first.id), undefined);
});

test("the general matcher uses a remembered vacancy or the first available job", () => {
  const first = { id: "first" } as Job;
  const second = { id: "second" } as Job;
  const jobs = [first, second];
  assert.equal(resolveMatchJob(jobs, undefined, second.id), second);
  assert.equal(resolveMatchJob(jobs, undefined, "removed"), first);
  assert.equal(resolveMatchJob([], undefined, ""), undefined);
});

test("a job without a stated salary shows «По договорённости», never 0 ₸", () => {
  const t = payText({ pay: 0, per: "month", hours: 0 } as Job, I);
  assert.equal(t.main, "По договорённости");
  assert.equal(t.sub, "");
  assert.notEqual(payText({ pay: 150000, per: "month", hours: 0 } as Job, I).main, "По договорённости");
});

test("a shift pay without hours does not say «0 ч»", () => {
  assert.equal(payText({ pay: 8000, per: "shift", hours: 0 } as Job, I).sub, "за смену");
  assert.equal(payText({ pay: 8000, per: "shift", hours: 6 } as Job, I).sub, "за смену · 6 ч");
});

test("the catalogue never makes a notification or an unread badge; only the student's own actions do", () => {
  const L = (x: { kk: string; ru: string }) => x.ru;
  const I2 = { lang: "ru", tt: (_kk: string, ru: string) => ru, L, daysLeftTxt: (n: number) => n + " д." } as unknown as I18n;
  const soon = new Date(Date.now() + 3 * 86400_000).toISOString().slice(0, 10);
  const C = {
    jobs: [{ id: "j1", spec: ["all"], org: { kk: "o", ru: "o" }, title: { kk: "t", ru: "t" } }],
    discounts: [{ id: "d1", name: { kk: "n", ru: "n" }, what: { kk: "w", ru: "w" }, pct: "10%" }],
    opportunities: [{ id: "o1", deadline: soon, title: { kk: "g", ru: "g" } }],
  } as unknown as Content;
  const S0 = { profile: { spec: "it" }, applied: {}, read: {} } as unknown as AppState;
  assert.deepEqual(notifs(S0, I2, C), []);
  assert.equal(unreadCount(S0, I2, C), 0);
  const S1 = { ...S0, applied: { j1: 1 } } as unknown as AppState;
  assert.equal(unreadCount(S1, I2, C), 1);
  assert.equal(unreadCount({ ...S1, read: { "na-j1": 1 } } as unknown as AppState, I2, C), 0);
});

test("badge labels: practice, conference and scholarship are named by what they are, not «Тағылымдама»", () => {
  assert.equal(typeLabel({ type: "company", subtype: "practice" }, I), "Практика");
  assert.equal(typeLabel({ type: "intl", subtype: "conference" }, I), "Конференция");
  assert.equal(typeLabel({ type: "grant", subtype: "scholarship" }, I), "Стипендия");
});
