import { test } from "node:test";
import assert from "node:assert/strict";
import {
  addDays, almatyDate, bookingDays, daySchedule, effectiveDate, hm, minutesLeft, planMinWidth, seatState, seatStates, seatUrl, selectableHours, slotIso, slotStartMs,
  spaceName, splitMine,
} from "./coworking";
import type { Booking, BusyInterval } from "./coworking-api";

const SPACE = { open_hour: 9, close_hour: 21 };
const busy = (from: string, to: string, state: BusyInterval["state"] = "booked", mine = false): BusyInterval =>
  ({ starts_at: from, ends_at: to, state, mine });
const at = (date: string, h: number, m = 0) => `${date}T${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:00+05:00`;
const ms = (iso: string) => Date.parse(iso);

test("Almaty date and hour are fixed UTC+5 whatever the device zone", () => {
  // 20:30 UTC on Dec 3 is already 01:30 on Dec 4 in Almaty
  assert.equal(almatyDate(Date.parse("2026-12-03T20:30:00Z")), "2026-12-04");
  assert.equal(hm(Date.parse("2026-12-03T20:30:00Z")), "01:30");
  assert.equal(hm("2026-12-04T14:00:00+05:00"), "14:00");
  assert.equal(slotIso("2026-12-04", 9), "2026-12-04T09:00:00+05:00");
  assert.equal(slotStartMs("2026-12-04", 9), Date.parse("2026-12-04T04:00:00Z"));
  assert.equal(slotIso("2026-12-04", 24), "2026-12-05T00:00:00+05:00");
});

test("7-day window: today plus six, by the server's now, across a month and year end", () => {
  assert.deepEqual(bookingDays("2026-12-04T10:00:00+05:00"), ["2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10"]);
  assert.equal(addDays("2026-12-30", 3), "2027-01-02");
  // just after local midnight the window already starts on the new day
  assert.equal(bookingDays("2026-12-03T19:30:00Z")[0], "2026-12-04");
  assert.equal(bookingDays("2026-12-31T23:59:00+05:00").at(-1), "2027-01-06");
});

test("selectable hours: open hours and duration bound the start", () => {
  const now = "2026-12-04T06:00:00+05:00";
  assert.deepEqual(selectableHours(SPACE, "2026-12-05", now, 1), [9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]);
  // two hours cannot start at 20:00 when the space closes at 21:00
  assert.deepEqual(selectableHours(SPACE, "2026-12-05", now, 2), [9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19]);
});

test("selectable hours: the running hour stays bookable until it ends, earlier ones drop out by the server clock", () => {
  const h = (now: string, hours = 1) => selectableHours(SPACE, "2026-12-04", now, hours);
  assert.deepEqual(h("2026-12-04T14:10:00+05:00").slice(0, 3), [14, 15, 16]);
  assert.deepEqual(h("2026-12-04T14:15:00+05:00").slice(0, 2), [14, 15], "past the old 15-minute mark: still bookable");
  assert.deepEqual(h("2026-12-04T14:59:59+05:00").slice(0, 2), [14, 15]);
  assert.deepEqual(h("2026-12-04T15:00:00+05:00").slice(0, 2), [15, 16], "the hour is over at 15:00");
  assert.deepEqual(h("2026-12-04T20:30:00+05:00"), [20]);
  assert.deepEqual(h("2026-12-04T21:00:00+05:00"), []);
  assert.deepEqual(h("2026-12-04T19:30:00+05:00", 2), [19], "two hours from the running 19:00 slot fit before closing");
  assert.deepEqual(h("2026-12-04T20:30:00+05:00", 2), [], "20:00 + 2h passes closing");
});

test("selected date moves to the server's today once the pick is in the past (page open over midnight)", () => {
  assert.equal(effectiveDate(null, "2026-12-04T10:00:00+05:00"), null);
  assert.equal(effectiveDate("2026-12-05", "2026-12-04T10:00:00+05:00"), "2026-12-05");
  assert.equal(effectiveDate("2026-12-04", "2026-12-04T23:59:00+05:00"), "2026-12-04");
  assert.equal(effectiveDate("2026-12-04", "2026-12-05T00:01:00+05:00"), null);
  assert.equal(effectiveDate("2026-12-04", null), "2026-12-04", "no server answer yet: keep the pick");
});

test("selectable hours: nothing outside the window", () => {
  const now = "2026-12-04T10:00:00+05:00";
  assert.deepEqual(selectableHours(SPACE, "2026-12-03", now, 1), []);
  assert.deepEqual(selectableHours(SPACE, "2026-12-11", now, 1), []);
  assert.equal(selectableHours(SPACE, "2026-12-10", now, 1).length, 12);
  assert.deepEqual(selectableHours({ open_hour: 9, close_hour: 9 }, "2026-12-05", now, 1), []);
});

test("seat state for an interval: free, booked, occupied, mine, with half-open overlap", () => {
  const d = "2026-12-05";
  const from = ms(at(d, 14)), to = ms(at(d, 16));
  assert.equal(seatState([], from, to), "free");
  assert.equal(seatState([busy(at(d, 15), at(d, 17))], from, to), "booked");
  assert.equal(seatState([busy(at(d, 10), at(d, 14))], from, to), "free", "ends exactly at the start: no overlap");
  assert.equal(seatState([busy(at(d, 16), at(d, 18))], from, to), "free", "starts exactly at the end: no overlap");
  assert.equal(seatState([busy(at(d, 14), at(d, 15), "checked_in")], from, to), "occupied");
  assert.equal(seatState([busy(at(d, 14), at(d, 15), "checked_in"), busy(at(d, 15), at(d, 16))], from, to), "occupied");
  assert.equal(seatState([busy(at(d, 14), at(d, 15), "checked_in", true)], from, to), "mine");
  assert.equal(seatState([busy(at(d, 15), at(d, 16), "booked", true), busy(at(d, 14), at(d, 15), "checked_in")], from, to), "mine");
});

test("seatStates maps every seat of the plan", () => {
  const d = "2026-12-05";
  const seat = (id: number, b: BusyInterval[]) => ({ id, label: "A" + id, capacity: 1 as const, x: 0, y: 0, w: 1, h: 1, has_socket: false, busy: b });
  const out = seatStates([seat(1, []), seat(2, [busy(at(d, 14), at(d, 15))])], ms(at(d, 14)), ms(at(d, 15)));
  assert.deepEqual(out, { 1: "free", 2: "booked" });
});

test("day schedule merges neighbours and says when the seat is free again", () => {
  const d = "2026-12-05";
  const s = daySchedule([busy(at(d, 16), at(d, 17)), busy(at(d, 14), at(d, 16)), busy(at(d, 19), at(d, 20), "checked_in")], d, 21);
  assert.deepEqual(s.ranges.map(r => `${r.from}-${r.to}`), ["14:00-17:00", "19:00-20:00"]);
  assert.equal(s.freeFrom, "20:00");
  assert.equal(s.ranges[1].state, "checked_in");
  assert.deepEqual(daySchedule([], d, 21), { ranges: [], freeFrom: null });
  assert.equal(daySchedule([busy(at(d, 19), at(d, 21))], d, 21).freeFrom, null, "busy to closing: no free-from");
  assert.equal(daySchedule([busy(at(d, 9), at(d, 11))], d, 21).freeFrom, "11:00");
});

test("plan width keeps the smallest seat at 44px", () => {
  const seats = [{ w: 2, h: 2 }, { w: 4, h: 1 }];
  assert.equal(planMinWidth(20, seats), 880);
  assert.equal(planMinWidth(20, []), 0);
  assert.equal(planMinWidth(10, [{ w: 3, h: 3 }]), 147);
});

const booking = (id: number, status: Booking["status"], from: string, to: string): Booking => ({
  id, seat_id: 1, seat_label: "A1", space_slug: "s", space_name_kk: "Үлгі коворкинг", space_name_ru: "Образец коворкинг", space_name_en: "Sample coworking",
  starts_at: from, ends_at: to, party_size: 1, status, checkin_deadline: null, checked_in_at: null,
});

test("my bookings: running and upcoming first, last few past ones after", () => {
  const d = "2026-12-04";
  const now = ms(at(d, 14, 5));
  const list = [
    booking(1, "cancelled", at(d, 10), at(d, 11)),
    booking(2, "booked", at(d, 16), at(d, 17)),
    booking(3, "checked_in", at(d, 14), at(d, 15)),
    booking(4, "checked_in", at(d, 9), at(d, 10)),
    booking(5, "no_show", at(d, 11), at(d, 12)),
  ];
  const { active, past } = splitMine(list, now);
  assert.deepEqual(active.map(b => b.id), [3, 2]);
  assert.deepEqual(past.map(b => b.id), [5, 1, 4]);
  assert.equal(splitMine(list, now, 1).past.length, 1);
});

test("minutes to the check-in deadline never go negative", () => {
  const now = ms(at("2026-12-04", 14, 5));
  assert.equal(minutesLeft(at("2026-12-04", 14, 15), now), 10);
  assert.equal(minutesLeft(at("2026-12-04", 14, 0), now), 0);
});

test("names fall back kk -> ru -> en and the seat URL is absolute and encoded", () => {
  const n = { name_kk: "Үлгі", name_ru: "Образец", name_en: "" };
  assert.equal(spaceName(n, "kk"), "Үлгі");
  assert.equal(spaceName(n, "ru"), "Образец");
  assert.equal(spaceName(n, "en"), "Образец");
  assert.equal(seatUrl("https://example.test/", "a b/c"), "https://example.test/coworking/seat?t=a%20b%2Fc");
});
