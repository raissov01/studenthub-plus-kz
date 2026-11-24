import { test } from "node:test";
import assert from "node:assert/strict";
import { catalogueVisible, isReminded, remindable, remindedIds, reminderOf, reminderPuts, reminderSig } from "./oppremind";

const opp = (id: string, deadline: string | null) => ({ id, deadline, title: { kk: "Грант " + id, ru: "Грант " + id } });

test("only an opportunity the student switched on shows up in the calendar; saving does not", () => {
  // nothing chosen: the catalogue is not the calendar
  assert.equal(catalogueVisible("opp:a", {}, false), false);
  assert.equal(catalogueVisible("opp:a", undefined, false), false);
  // «Дедлайнды еске сал» on
  assert.equal(catalogueVisible("opp:a", { a: true }, false), true);
  // switched off again (false or removed)
  assert.equal(catalogueVisible("opp:a", { a: false }, false), false);
  // another opportunity's switch does not leak
  assert.equal(catalogueVisible("opp:b", { a: true }, false), false);
  // a vacancy or an event needs the explicit pin («Күнтізбеге қосу»); a reminder switch on an id does not count for them
  assert.equal(catalogueVisible("job:a", { a: true }, false), false);
  assert.equal(catalogueVisible("event:a", { a: true }, false), false);
  assert.equal(catalogueVisible("job:a", {}, true), true);
  assert.equal(catalogueVisible("opp:z", {}, true), true);
});

test("remind switches: ids, deadline checks", () => {
  assert.deepEqual(remindedIds({ a: true, b: false, c: true }), ["a", "c"]);
  assert.deepEqual(remindedIds(undefined), []);
  assert.equal(isReminded({ a: true }, "a"), true);
  assert.equal(isReminded({ a: true }, "b"), false);
  assert.equal(remindable({ deadline: "2026-12-01" }, "2026-11-23"), true);
  assert.equal(remindable({ deadline: "2026-11-23" }, "2026-11-23"), true);
  assert.equal(remindable({ deadline: "2026-11-22" }, "2026-11-23"), false);
  assert.equal(remindable({ deadline: null }, "2026-11-23"), false);
  assert.equal(remindable({ deadline: "someday" }, "2026-11-23"), false);
  assert.equal(reminderOf(opp("a", null), "2026-11-23"), null);
  assert.deepEqual(reminderOf(opp("a", "2026-12-01T00:00:00Z"), "2026-11-23")?.deadline, "2026-12-01");
});

test("the server copy: only switched-on opportunities are sent, once, and again when the deadline moves", () => {
  const opps = [opp("a", "2026-12-01"), opp("b", "2026-12-05"), opp("old", "2026-11-01"), opp("none", null)];
  const remind = { a: true, old: true, none: true, gone: true }; // b is not switched on; «gone» is not in the feed
  const puts = reminderPuts(remind, opps, {}, "2026-11-23");
  assert.deepEqual(puts.map(r => r.id), ["a"]);
  // already held: nothing to send
  assert.deepEqual(reminderPuts(remind, opps, { a: reminderSig(puts[0]) }, "2026-11-23"), []);
  // the site moved the deadline: sent again
  assert.deepEqual(reminderPuts(remind, [opp("a", "2026-12-09")], { a: reminderSig(puts[0]) }, "2026-11-23").map(r => r.deadline), ["2026-12-09"]);
  // no switches: never anything
  assert.deepEqual(reminderPuts({}, opps, {}, "2026-11-23"), []);
});
