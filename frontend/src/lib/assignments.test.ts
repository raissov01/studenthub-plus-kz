import { test } from "node:test";
import assert from "node:assert/strict";
import { cleanDeadlines, type OwnDeadline } from "./calendar";
import {
  applyStatus, compareUpcoming, dueMs, guessSubject, isOverdue, matchesFilter, nextStatus, parseGrade, reminderDiff, reminderOf,
  reminderSig, reminderTimes, statusCounts, upcoming,
} from "./assignments";
import { subjectId, subjectsFrom } from "./subjects";

/** an Almaty wall-clock instant */
const at = (ymd: string, hm: string, s = 0) => Date.parse(`${ymd}T${hm}:${String(s).padStart(2, "0")}+05:00`);

const D = (p: Partial<OwnDeadline> & { id: string }): OwnDeadline => ({
  title: p.id, date: "", time: "", note: "", created: 1, prio: "mid", done: 0, end: "", place: "", color: 0,
  status: "todo", subject: "", grade: null, link: "", remind: true, ...p,
});

const timetable = [
  { id: "1", t: "09:00", end: "10:20", name: "Экология", room: "214", kind: "Дәріс", wd: 0 },
  { id: "2", t: "10:30", end: "11:50", name: "Философия", room: "301", kind: "", wd: 1 },
];
const subjects = subjectsFrom(timetable, []);
const eco = subjectId("Экология");

test("old to-do items migrate without data loss: done → submitted, open → todo, subject from the title", () => {
  const old = [
    { id: "dl1", title: "Экология СӨЖ 3", date: "2026-11-20", time: "18:00", note: "эссе", created: 5, prio: "high", done: 0, end: "", place: "", color: 0 },
    { id: "dl2", title: "Курстық жұмыс", date: "", time: "", note: "", created: 6, prio: "low", done: 1700000000000 },
    { id: "dl3", title: "Философия: реферат", date: "2026-11-01", time: "", note: "", created: 7, done: 99 },
    { id: "ev1", title: "Экология клубы", date: "2026-11-21", time: "17:00", note: "", created: 8, color: 3 },
  ];
  const list = cleanDeadlines(old, t => guessSubject(t, subjects));
  assert.equal(list.length, 4);
  const [a, b, c, ev] = list;
  assert.deepEqual(
    { title: a.title, date: a.date, time: a.time, note: a.note, created: a.created, prio: a.prio, done: a.done },
    { title: "Экология СӨЖ 3", date: "2026-11-20", time: "18:00", note: "эссе", created: 5, prio: "high", done: 0 },
  );
  assert.equal(a.status, "todo");
  assert.equal(a.subject, eco);
  assert.equal(b.status, "submitted");
  assert.equal(b.done, 1700000000000);
  assert.equal(b.subject, "", "no subject named: none");
  assert.equal(c.status, "submitted");
  assert.equal(c.subject, subjectId("Философия"));
  assert.equal(ev.subject, "", "own events are not assignments");
  assert.equal(a.remind, true);
  assert.equal(a.grade, null);
  assert.equal(a.link, "");
  // a second load keeps what the student chose (no guessing over an explicit «no subject»)
  const again = cleanDeadlines(JSON.parse(JSON.stringify(list.map(x => x.id === "dl1" ? { ...x, subject: "" } : x))), t => guessSubject(t, subjects));
  assert.equal(again[0].subject, "");
  // no subjects known: none
  assert.equal(cleanDeadlines(old)[0].subject, "");
});

test("stored assignment fields are validated; `done` keeps the status in step", () => {
  const [x, y, z] = cleanDeadlines([
    { id: "a", title: "A", date: "2026-11-20", time: "", status: "graded", done: 5, grade: 87.46, link: "https://lms.kz/t/1", remind: false, subject: eco },
    { id: "b", title: "B", date: "2026-11-20", time: "", status: "graded", done: 0, grade: 150, link: "javascript:alert(1)" },
    { id: "c", title: "C", date: "2026-11-20", time: "", status: "doing", done: 7, subject: "../x" },
  ]);
  assert.equal(x.status, "graded");
  assert.equal(x.grade, 87.5);
  assert.equal(x.link, "https://lms.kz/t/1");
  assert.equal(x.remind, false);
  assert.equal(y.status, "todo", "closed status without done → reopened");
  assert.equal(y.grade, null);
  assert.equal(y.link, "");
  assert.equal(z.status, "submitted", "done without a closed status → submitted");
  assert.equal(z.subject, "");
});

test("one tap moves the status on; done follows; a grade stays only when graded", () => {
  assert.deepEqual(["todo", "doing", "submitted", "graded"].map(s => nextStatus(s as OwnDeadline["status"])), ["doing", "submitted", "graded", "todo"]);
  const d = D({ id: "x" });
  applyStatus(d, "doing", 10); assert.equal(d.done, 0);
  applyStatus(d, "submitted", 20); assert.equal(d.done, 20);
  applyStatus(d, "graded", 30); assert.equal(d.done, 20, "submitted moment kept");
  d.grade = 90;
  applyStatus(d, "todo", 40); assert.equal(d.done, 0); assert.equal(d.grade, null);
  assert.equal(parseGrade(""), null);
  assert.equal(parseGrade("87,5"), 87.5);
  assert.equal(parseGrade("101"), "invalid");
  assert.equal(parseGrade("abc"), "invalid");
});

test("overdue edge at midnight Asia/Almaty, whatever the device zone", () => {
  const allDay = D({ id: "a", date: "2026-11-14" });
  assert.equal(isOverdue(allDay, at("2026-11-14", "23:59", 59)), false);
  assert.equal(isOverdue(allDay, at("2026-11-15", "00:00")), true);
  // 2026-11-14T19:00Z is already 15 Nov 00:00 in Almaty
  assert.equal(isOverdue(allDay, Date.parse("2026-11-14T19:00:00Z")), true);
  assert.equal(isOverdue(allDay, Date.parse("2026-11-14T18:59:59Z")), false);
  const timed = D({ id: "t", date: "2026-11-14", time: "18:00" });
  assert.equal(isOverdue(timed, at("2026-11-14", "18:00", 59)), false);
  assert.equal(isOverdue(timed, at("2026-11-14", "18:01")), true);
  assert.equal(isOverdue({ ...timed, done: 5 }, at("2026-11-20", "00:00")), false, "done is never overdue");
  assert.equal(isOverdue(D({ id: "u" }), at("2030-01-01", "00:00")), false, "undated is never overdue");
  assert.equal(dueMs(allDay), at("2026-11-14", "23:59"));
});

test("«Upcoming» order: overdue first (oldest on top), then by due moment, undated last; done ones left out", () => {
  const now = at("2026-11-14", "12:00");
  const list = [
    D({ id: "later", date: "2026-11-20" }),
    D({ id: "undated" }),
    D({ id: "today-eve", date: "2026-11-14", time: "18:00" }),
    D({ id: "late-1", date: "2026-11-14", time: "09:00" }),
    D({ id: "late-2", date: "2026-11-10" }),
    D({ id: "today-allday", date: "2026-11-14" }),
    D({ id: "today-high", date: "2026-11-14", time: "18:00", prio: "high" }),
    D({ id: "done", date: "2026-11-01", done: 3, status: "submitted" }),
  ];
  assert.deepEqual(upcoming(list, now).map(d => d.id), ["late-2", "late-1", "today-high", "today-eve", "today-allday", "later", "undated"]);
  assert.equal([...list].sort(compareUpcoming(now))[0].id, "late-2");
});

test("filters by subject and status; board counts skip own events", () => {
  const list = [D({ id: "a", subject: eco }), D({ id: "b", status: "doing" }), D({ id: "e", color: 2 })];
  assert.deepEqual(list.filter(d => matchesFilter(d, { subject: eco, status: "" })).map(d => d.id), ["a"]);
  assert.deepEqual(list.filter(d => matchesFilter(d, { subject: "-", status: "doing" })).map(d => d.id), ["b"]);
  assert.deepEqual(list.filter(d => matchesFilter(d, { subject: "", status: "" })).length, 3);
  assert.deepEqual(statusCounts(list), { todo: 1, doing: 1, submitted: 0, graded: 0 });
});

test("reminder scheduling: open future assignments with reminders on; evening before at 19:00 and 2 h before", () => {
  const now = at("2026-11-14", "12:00");
  const r = reminderOf(D({ id: "dl1", title: " СӨЖ 3 ", date: "2026-11-20", time: "18:00" }), now);
  assert.deepEqual(r, { key: "dl1", title: "СӨЖ 3", dueAt: "2026-11-20T18:00:00+05:00", allDay: false });
  assert.deepEqual(reminderTimes(r!), { eve: at("2026-11-19", "19:00"), h2: at("2026-11-20", "16:00") });
  const allDay = reminderOf(D({ id: "dl2", date: "2026-11-20" }), now)!;
  assert.equal(allDay.dueAt, "2026-11-20T23:59:00+05:00");
  assert.equal(allDay.allDay, true);
  assert.deepEqual(reminderTimes(allDay), { eve: at("2026-11-19", "19:00"), h2: at("2026-11-20", "21:59") });
  // just after midnight: the evening reminder is two days' evenings back on the calendar, still the day before
  assert.equal(reminderTimes({ dueAt: "2026-11-20T00:30:00+05:00" }).eve, at("2026-11-19", "19:00"));
  for (const d of [
    D({ id: "past", date: "2026-11-14", time: "11:00" }),
    D({ id: "off", date: "2026-11-20", remind: false }),
    D({ id: "done", date: "2026-11-20", status: "submitted", done: 1 }),
    D({ id: "nodate" }),
    D({ id: "event", date: "2026-11-20", color: 2 }),
    D({ id: "bad id!", date: "2026-11-20" }),
  ]) assert.equal(reminderOf(d, now), null, d.id);
  // doing still reminds
  assert.ok(reminderOf(D({ id: "doing", date: "2026-11-20", status: "doing" }), now));
});

test("reminder sync diff: new and changed copies are sent, removed ones deleted, unchanged ones left alone", () => {
  const now = at("2026-11-14", "12:00");
  const a = reminderOf(D({ id: "a", date: "2026-11-20" }), now)!;
  const b = reminderOf(D({ id: "b", date: "2026-11-21", time: "10:00" }), now)!;
  const synced = { a: reminderSig(a), b: "old", gone: "x" };
  const diff = reminderDiff([a, b], synced);
  assert.deepEqual(diff.put.map(r => r.key), ["b"]);
  assert.deepEqual(diff.del, ["gone"]);
  assert.deepEqual(reminderDiff([], {}), { put: [], del: [] });
});
