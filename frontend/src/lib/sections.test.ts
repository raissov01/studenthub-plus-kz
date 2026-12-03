import { test } from "node:test";
import assert from "node:assert/strict";
import { MOVED_TABS, eventInTab, jobTab, liveTabs, oppPlace, pickTab, sectionCount, sectionOfView, sectionShown, sectionView, tabCount, viewOfSearchCat, visibleTabs, SECTIONS } from "./sections";
import type { SectionData } from "./sections";
import type { OppType } from "./types";
import { pathOf, staticSlugs, viewOfLegacyHash, viewOfPath } from "./routes";

test("old URLs land on their section; the sub-tab rides in ?t= and the default tab has no query", () => {
  assert.equal(viewOfPath("/jobs"), "opps:jobs");
  assert.equal(viewOfPath("/internships"), "opps:intern");
  assert.equal(viewOfPath("/events"), "opps:events");
  assert.equal(viewOfPath("/courses"), "opps:courses");
  assert.equal(viewOfPath("/discounts"), "bonus");
  assert.equal(sectionOfView("opps", "intern"), "intern");
  assert.equal(sectionOfView("opps", "intern?t=wat"), "intern");
  assert.equal(sectionOfView("bonus", ""), "deals");
  assert.equal(sectionOfView("opps", ""), "jobs");
  assert.equal(pathOf(sectionView("jobs", "parttime")), "/jobs");
  assert.equal(pathOf(sectionView("jobs", "youth")), "/jobs?t=youth");
  assert.equal(pathOf(sectionView("intern", "wat")), "/internships?t=wat");
  assert.equal(pathOf(sectionView("deals", "free")), "/discounts?t=free");
  // «Гранттар мен стипендиялар» is a section of its own; the old tabs of /internships resolve to it
  assert.equal(viewOfPath("/grants"), "opps:grants");
  assert.equal(sectionOfView("opps", "grants"), "grants");
  assert.equal(sectionOfView("opps", "grants?t=mobility"), "grants");
  assert.equal(pathOf(sectionView("grants")), "/grants");
  assert.equal(pathOf(sectionView("grants", "mobility")), "/grants?t=mobility");
  assert.equal(pathOf("opps:grants?t=exchange"), "/grants?t=exchange");
  assert.equal(viewOfLegacyHash("#/grants"), "opps:grants");
  // an in-page anchor (the reader's citation link /read/147#page=12) is not an old screen link
  assert.equal(viewOfLegacyHash("#page=12"), null);
  assert.equal(viewOfLegacyHash("#c-0b5c3a52-1f7e-4b8e-9c1a-2d3e4f5a6b7c"), null);
  assert.equal(viewOfLegacyHash("#/unknown"), "home");
});

test("old /internships?t=grants|mobility|exchange links resolve to /grants; the other tabs stay", () => {
  assert.equal(pathOf("opps:intern?t=grants"), "/grants");
  assert.equal(pathOf("opps:intern?t=mobility"), "/grants?t=mobility");
  assert.equal(pathOf("opps:intern?t=exchange"), "/grants?t=exchange");
  assert.equal(pathOf("opps:intern?t=wat"), "/internships?t=wat");
  assert.equal(pathOf("opps:intern?t=practice"), "/internships?t=practice");
  assert.equal(pathOf("opps:intern"), "/internships");
  assert.deepEqual(MOVED_TABS, ["grants", "mobility", "exchange"]);
  for (const t of MOVED_TABS) assert.ok(SECTIONS.grants.tabs.some(x => x.id === t), t);
  for (const t of MOVED_TABS) assert.ok(!SECTIONS.intern.tabs.some(x => x.id === t), t);
});

test("/search?k=<old category> maps to the section that now holds it", () => {
  assert.equal(viewOfSearchCat("jobs"), "opps:jobs");
  assert.equal(viewOfSearchCat("mobility"), "opps:grants?t=mobility");
  assert.equal(viewOfSearchCat("grant"), "opps:grants");
  assert.equal(viewOfSearchCat("market"), "bonus?t=free");
  assert.equal(viewOfSearchCat("deals"), "bonus");
  assert.equal(viewOfSearchCat("all"), null);
  assert.equal(viewOfSearchCat(null), null);
  assert.equal(pathOf("search:grant"), "/grants");
  assert.equal(pathOf("search:mobility"), "/grants?t=mobility");
  assert.equal(pathOf("search:all"), "/search");
  assert.equal(pathOf("search"), "/search");
});

test("the section pages stay in the static list (no query in a prerendered path)", () => {
  const paths = staticSlugs().map(s => "/" + s.join("/"));
  for (const p of ["/jobs", "/internships", "/grants", "/events", "/courses", "/discounts", "/search"]) assert.ok(paths.includes(p), p);
  assert.ok(paths.every(p => !p.includes("?")));
});

test("items go to their sub-tab; absent subtype falls back to the default", () => {
  assert.equal(jobTab({}), "parttime");
  assert.equal(jobTab({ subtype: "youthpractice" }), "youth");
  assert.equal(jobTab({ subtype: "fulltime" }), "fulltime");
  assert.equal(jobTab({ subtype: "unknown" }), "parttime");
  assert.deepEqual(oppPlace({ type: "company" }), { section: "intern", tab: "company" });
  assert.deepEqual(oppPlace({ type: "mobility" }), { section: "grants", tab: "mobility" });
  assert.deepEqual(oppPlace({ type: "intl" }), { section: "grants", tab: "exchange" });
  assert.deepEqual(oppPlace({ type: "intl", subtype: "workandtravel" }), { section: "intern", tab: "wat" });
  assert.deepEqual(oppPlace({ type: "grant" }), { section: "grants", tab: "grants" });
  assert.deepEqual(oppPlace({ type: "grant", subtype: "scholarship" }), { section: "grants", tab: "grants" });
  assert.deepEqual(oppPlace({ type: "grant", subtype: "competition" }), { section: "events", tab: "contests" });
  assert.ok(eventInTab("hackathon", "hackathons"));
  assert.ok(eventInTab("conf", "conf") && eventInTab("career", "conf"));
  assert.ok(!eventInTab("sport", "conf") && eventInTab("sport", "all"));
});

test("optional sub-tabs: full-time only with data, clubs and market behind their switches", () => {
  const off = { jobs: [{}], clubs: false, market: false };
  assert.deepEqual(visibleTabs("jobs", off).map(t => t.id), ["parttime", "youth"]);
  assert.deepEqual(visibleTabs("jobs", { ...off, jobs: [{ subtype: "fulltime" }] }).map(t => t.id), ["parttime", "youth", "fulltime"]);
  assert.deepEqual(visibleTabs("events", off).map(t => t.id), ["all", "contests", "hackathons", "conf"]);
  assert.deepEqual(visibleTabs("events", { ...off, clubs: true }).map(t => t.id), ["all", "contests", "hackathons", "clubs", "conf"]);
  assert.deepEqual(visibleTabs("deals", off).map(t => t.id), ["deals"]);
  assert.deepEqual(visibleTabs("deals", { ...off, market: true }).map(t => t.id), ["deals", "free"]);
  assert.deepEqual(visibleTabs("courses", off), []);
  assert.equal(pickTab(visibleTabs("deals", off), "free"), "deals");
  assert.equal(pickTab(visibleTabs("intern", off), "wat"), "wat");
  assert.equal(pickTab(visibleTabs("intern", off), null), "company");
});

test("hackathons stored as opportunities go to Іс-шаралар › Хакатондар", () => {
  assert.deepEqual(oppPlace({ type: "grant", subtype: "hackathon" }), { section: "events", tab: "hackathons" });
  assert.deepEqual(oppPlace({ type: "intl", subtype: "hackathon" }), { section: "events", tab: "hackathons" });
});

// prod on 2026-11-14: jobs 0, discounts 0, events 0, opportunities 49 (hackathons among them once classified)
const prod: SectionData = {
  jobs: [], discounts: [], events: [], clubs: false, market: false,
  opportunities: [
    { type: "company" }, { type: "company" }, { type: "grant" }, { type: "grant" }, { type: "grant", subtype: "scholarship" },
    { type: "grant", subtype: "hackathon" }, { type: "grant", subtype: "competition" }, { type: "mobility" },
  ],
};

test("counts per section and sub-tab", () => {
  assert.equal(sectionCount("jobs", prod), 0);
  assert.equal(sectionCount("intern", prod), 2);
  assert.equal(sectionCount("grants", prod), 4);
  assert.equal(sectionCount("events", prod), 2);
  assert.equal(sectionCount("deals", prod), 0);
  assert.equal(sectionCount("courses", prod), null);
  assert.equal(tabCount("grants", "grants", prod), 3);
  assert.equal(tabCount("grants", "mobility", prod), 1);
  assert.equal(tabCount("grants", "exchange", prod), 0);
  assert.equal(tabCount("intern", "wat", prod), 0);
  assert.equal(tabCount("events", "hackathons", prod), 1);
  assert.equal(tabCount("events", "contests", { ...prod, events: [{ cat: "contest" }, { cat: "sport" }] }), 2);
  assert.equal(tabCount("events", "clubs", prod), null);
});

test("empty sub-tabs and sections are not offered; one tab stays for a direct link; nothing hides while loading", () => {
  assert.deepEqual(liveTabs("intern", prod).map(t => t.id), ["company"]);
  assert.deepEqual(liveTabs("grants", prod).map(t => t.id), ["grants", "mobility"]);
  assert.deepEqual(liveTabs("events", prod).map(t => t.id), ["all", "contests", "hackathons"]);
  assert.deepEqual(liveTabs("events", { ...prod, opportunities: [], clubs: true }).map(t => t.id), ["clubs"]);
  assert.deepEqual(liveTabs("jobs", prod).map(t => t.id), ["parttime"]);
  assert.deepEqual(liveTabs("jobs", { ...prod, loading: true }).map(t => t.id), ["parttime", "youth"]);
  assert.equal(sectionShown("jobs", prod), false);
  assert.equal(sectionShown("deals", prod), false);
  assert.equal(sectionShown("deals", { ...prod, market: true }), true);
  assert.equal(sectionShown("events", { ...prod, opportunities: [] }), false);
  assert.equal(sectionShown("events", { ...prod, opportunities: [], clubs: true }), true);
  assert.equal(sectionShown("intern", prod), true);
  assert.equal(sectionShown("grants", prod), true);
  assert.equal(sectionShown("grants", { ...prod, opportunities: [{ type: "company" }] }), false);
  assert.equal(sectionShown("intern", { ...prod, opportunities: [{ type: "grant" }] }), false);
  assert.equal(sectionShown("courses", prod), true);
  assert.equal(sectionShown("jobs", { ...prod, loading: true }), true);
});

test("feed jobs and summer programs land in their tabs", () => {
  assert.equal(jobTab({ subtype: "parttime" }), "parttime");
  assert.equal(jobTab({ subtype: "youthpractice" }), "youth");
  // summer school (type intl, subtype exchange) -> Гранттар мен стипендиялар / Алмасу бағдарламалары; Work & Travel keeps its tab
  assert.deepEqual(oppPlace({ type: "intl", subtype: "exchange" }), { section: "grants", tab: "exchange" });
  assert.deepEqual(oppPlace({ type: "mobility", subtype: "workandtravel" }), { section: "intern", tab: "wat" });
});

test("camps, summits and research programs have their own Тағылымдама tabs; academic tabs come first", () => {
  assert.deepEqual(oppPlace({ type: "intl", subtype: "camp" }), { section: "intern", tab: "camps" });
  assert.deepEqual(oppPlace({ type: "intl", subtype: "summit" }), { section: "intern", tab: "camps" });
  assert.deepEqual(oppPlace({ type: "intl", subtype: "research" }), { section: "intern", tab: "research" });
  // an olympiad is stored as a competition: Іс-шаралар › Байқаулар
  assert.deepEqual(oppPlace({ type: "grant", subtype: "competition" }), { section: "events", tab: "contests" });
  const off = { jobs: [], clubs: false, market: false };
  const ids = visibleTabs("intern", off).map(t => t.id);
  assert.deepEqual(ids, ["company", "practice", "research", "camps", "wat"]);
  assert.deepEqual(visibleTabs("grants", off).map(t => t.id), ["grants", "mobility", "exchange"]);
  assert.equal(tabCount("intern", "camps", { ...prod, opportunities: [{ type: "intl", subtype: "camp" }, { type: "intl", subtype: "summit" }] }), 2);
  assert.equal(tabCount("intern", "research", { ...prod, opportunities: [{ type: "intl", subtype: "research" }] }), 1);
});

// Strict lists: every opportunity sits in exactly one tab, and a tab lists only what is placed there.
test("an opportunity is listed in exactly one place; «Практика» and conferences have their own", () => {
  const all: { type: OppType; subtype?: string }[] = [
    { type: "company" }, { type: "company", subtype: "practice" }, { type: "mobility" }, { type: "mobility", subtype: "workandtravel" },
    { type: "intl" }, { type: "intl", subtype: "exchange" }, { type: "intl", subtype: "camp" }, { type: "intl", subtype: "summit" },
    { type: "intl", subtype: "conference" }, { type: "grant" }, { type: "grant", subtype: "scholarship" }, { type: "grant", subtype: "competition" },
    { type: "grant", subtype: "hackathon" }, { type: "company", subtype: "research" },
  ];
  const tabs = [...SECTIONS.intern.tabs.map(t => ["intern", t.id]), ...SECTIONS.grants.tabs.map(t => ["grants", t.id]), ...SECTIONS.events.tabs.filter(t => t.id !== "all" && t.id !== "clubs").map(t => ["events", t.id])];
  for (const o of all) {
    const holders = tabs.filter(([section, tab]) => { const p = oppPlace(o); return p.section === section && p.tab === tab; });
    assert.equal(holders.length, 1, JSON.stringify(o) + " is in " + holders.length + " tabs");
  }
  assert.deepEqual(oppPlace({ type: "company", subtype: "practice" }), { section: "intern", tab: "practice" });
  assert.deepEqual(oppPlace({ type: "company" }), { section: "intern", tab: "company" });
  assert.deepEqual(oppPlace({ type: "intl", subtype: "conference" }), { section: "events", tab: "conf" });
  // «Практика» does not leak into «Компаниядағы тағылымдама», a scholarship stays out of both
  const list = [{ type: "company" }, { type: "company", subtype: "practice" }, { type: "grant", subtype: "scholarship" }] as { type: "company" | "grant"; subtype?: string }[];
  const inTab = (tab: string) => list.filter(o => oppPlace(o as never).tab === tab).length;
  assert.equal(inTab("company"), 1);
  assert.equal(inTab("practice"), 1);
  assert.equal(inTab("grants"), 1);
});

// the two menu items open two pages: a grant is never in «Тағылымдама», an internship never in «Гранттар мен стипендиялар»
test("a grant never lands in Тағылымдама and an internship never in Гранттар мен стипендиялар", () => {
  const grantish = [{ type: "grant" }, { type: "grant", subtype: "scholarship" }, { type: "mobility" }, { type: "intl" }, { type: "intl", subtype: "exchange" }] as const;
  const internish = [{ type: "company" }, { type: "company", subtype: "practice" }, { type: "company", subtype: "research" }, { type: "intl", subtype: "camp" }, { type: "intl", subtype: "summit" }, { type: "mobility", subtype: "workandtravel" }] as const;
  for (const o of grantish) assert.equal(oppPlace(o as never).section, "grants", JSON.stringify(o));
  for (const o of internish) assert.equal(oppPlace(o as never).section, "intern", JSON.stringify(o));
  const d: SectionData = { ...prod, opportunities: [...grantish, ...internish] as never };
  assert.equal(sectionCount("grants", d), grantish.length);
  assert.equal(sectionCount("intern", d), internish.length);
  // each page lists only its own tabs
  const internTabs = SECTIONS.intern.tabs.map(t => t.id), grantTabs = SECTIONS.grants.tabs.map(t => t.id);
  for (const o of grantish) assert.ok(grantTabs.includes(oppPlace(o as never).tab) && !internTabs.includes(oppPlace(o as never).tab), JSON.stringify(o));
  for (const o of internish) assert.ok(internTabs.includes(oppPlace(o as never).tab) && !grantTabs.includes(oppPlace(o as never).tab), JSON.stringify(o));
  assert.notEqual(SECTIONS.intern.view, SECTIONS.grants.view);
});
