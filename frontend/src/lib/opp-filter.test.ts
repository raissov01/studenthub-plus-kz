import { test } from "node:test";
import assert from "node:assert/strict";
import { oppInKz, oppMaster, oppOrder, oppPasses } from "./opp-filter";
import { isoLocal } from "./format";
import type { Opportunity } from "./types";

const inDays = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return isoLocal(d); };
const opp = (id: string, deadline: string | null, extra: Partial<Opportunity> = {}) => ({ id, deadline, city: "", ...extra }) as unknown as Opportunity;
const feed = (country: string, eligibility = "") => ({ source: "feed", feed: { country, eligibility } }) as Partial<Opportunity>;

test("default order: a deadline you can meet first, today/tomorrow after it, no deadline last", () => {
  const list = [opp("none", null), opp("today", inDays(0)), opp("d30", inDays(30)), opp("d3", inDays(3)), opp("tom", inDays(1))];
  assert.deepEqual(list.sort(oppOrder).map(o => o.id), ["d3", "d30", "today", "tom", "none"]);
});

test("Kazakhstan: the feed names the country, a hand-made record has a city of ours", () => {
  assert.equal(oppInKz(opp("a", null, feed("Казахстан"))), true);
  assert.equal(oppInKz(opp("b", null, feed("Kazakhstan"))), true);
  assert.equal(oppInKz(opp("c", null, feed("Germany"))), false);
  assert.equal(oppInKz(opp("d", null, feed(""))), false);
  assert.equal(oppInKz(opp("e", null, { city: "astana" })), true);
  assert.equal(oppInKz(opp("f", null, { city: "" })), false);
});

test("master's level is read from the text and the audience", () => {
  assert.equal(oppMaster(opp("a", null), "Стипендия для магистрантов"), true);
  assert.equal(oppMaster(opp("b", null), "Master's scholarship"), true);
  assert.equal(oppMaster(opp("c", null, feed("X", "студенты бакалавриата")), "Грант"), false);
  assert.equal(oppMaster(opp("d", null, feed("X", "Master students")), "Грант"), true);
});

test("filters combine; «at least a week left» keeps the no-deadline ones", () => {
  const f = { kz: false, ma: false, soon: true };
  assert.equal(oppPasses(opp("a", inDays(2)), f, ""), false);
  assert.equal(oppPasses(opp("b", inDays(9)), f, ""), true);
  assert.equal(oppPasses(opp("c", null), f, ""), true);
  assert.equal(oppPasses(opp("d", inDays(9), feed("Germany")), { ...f, kz: true }, ""), false);
});
