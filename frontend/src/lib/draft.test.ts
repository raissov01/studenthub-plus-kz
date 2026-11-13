import { test } from "node:test";
import assert from "node:assert/strict";
import { DRAFT_DAYS, DRAFT_PREFIX, dropDraft, mergeDraft, pruneDrafts, readDraft, writeDraft, type KV } from "./draft";

/** a Map-backed localStorage */
function mem(): KV & { m: Map<string, string> } {
  const m = new Map<string, string>();
  return {
    m,
    getItem: k => (m.has(k) ? m.get(k)! : null),
    setItem: (k, v) => { m.set(k, String(v)); },
    removeItem: k => { m.delete(k); },
    get length() { return m.size; },
    key: i => [...m.keys()][i] ?? null,
  };
}
const DAY = 86_400_000;

test("a typed draft is saved and read back; the untouched form removes it", () => {
  const ls = mem();
  const empty = { title: "", body: "", anonymous: false };
  writeDraft(ls, "qa.ask", { title: "Туынды", body: "Қалай табамыз?", anonymous: true }, empty, 1000);
  assert.deepEqual(readDraft(ls, "qa.ask", 2000), { title: "Туынды", body: "Қалай табамыз?", anonymous: true });
  writeDraft(ls, "qa.ask", empty, empty, 3000);
  assert.equal(readDraft(ls, "qa.ask", 4000), null);
  assert.equal(ls.m.size, 0);
  // strings work too
  writeDraft(ls, "qa.answer.7", "жауап", "", 1);
  assert.equal(readDraft<string>(ls, "qa.answer.7", 2), "жауап");
  dropDraft(ls, "qa.answer.7");
  assert.equal(readDraft(ls, "qa.answer.7", 2), null);
});

test("drafts expire, unreadable ones are ignored, huge ones are not kept", () => {
  const ls = mem();
  writeDraft(ls, "a", "old", "", 0);
  writeDraft(ls, "b", "new", "", DRAFT_DAYS * DAY);
  ls.setItem(DRAFT_PREFIX + "c", "{not json");
  ls.setItem("studenthub.v1", "{}"); // not a draft: never touched
  assert.equal(readDraft(ls, "c", 0), null);
  assert.equal(readDraft(ls, "a", DRAFT_DAYS * DAY + 1), null); // expired and removed
  assert.ok(!ls.m.has(DRAFT_PREFIX + "a"));
  writeDraft(ls, "a", "old", "", 0);
  pruneDrafts(ls, DRAFT_DAYS * DAY + 1);
  assert.deepEqual([...ls.m.keys()].sort(), [DRAFT_PREFIX + "b", "studenthub.v1"]);
  pruneDrafts(ls, 0, true); // «delete all data»
  assert.deepEqual([...ls.m.keys()], ["studenthub.v1"]);
  writeDraft(ls, "big", "я".repeat(60_000), "", 0);
  assert.equal(readDraft(ls, "big", 0), null);
});

test("a full or blocked storage never throws", () => {
  const broken: KV = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("quota"); }, removeItem: () => { throw new Error("blocked"); }, length: 1, key: () => { throw new Error("x"); } };
  assert.doesNotThrow(() => writeDraft(broken, "k", "v", "", 0));
  assert.equal(readDraft(broken, "k", 0), null);
  assert.doesNotThrow(() => pruneDrafts(broken, 0, true));
  assert.doesNotThrow(() => dropDraft(broken, "k"));
});

test("restoring merges only the form's own fields with matching types", () => {
  const base = { title: "", body: "", anonymous: false, options: ["", ""] };
  assert.deepEqual(mergeDraft(base, { title: "T", body: 5, anonymous: true, evil: "<script>", options: ["a", "b", "c"] }),
    { title: "T", body: "", anonymous: true, options: ["a", "b", "c"] });
  assert.equal(mergeDraft("", "text"), "text");
  assert.equal(mergeDraft("", { x: 1 }), "");
  assert.deepEqual(mergeDraft(base, null), base);
  assert.deepEqual(mergeDraft(base, "str"), base);
});
