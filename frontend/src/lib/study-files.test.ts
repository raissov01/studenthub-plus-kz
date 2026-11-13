import { test } from "node:test";
import assert from "node:assert/strict";
import { checkFiles, citeLabel, citeOf, newDeck, studyCards, summaryNote, type StudyFile } from "./study-files";
import { cardKey, dueQueue } from "./srs";
import { cleanNote, noteToMarkdown } from "./notes";

const one: StudyFile[] = [{ name: "lecture.pdf", kind: "pdf", pages: 12, chars: 9000 }];
const two: StudyFile[] = [...one, { name: "notes.docx", kind: "docx", pages: 1, chars: 800 }];

test("citation format: «б. 3» per language, the file name when there are several files or no page", () => {
  assert.equal(citeLabel(3, "lecture.pdf", false, "kk"), "б. 3");
  assert.equal(citeLabel(3, "lecture.pdf", false, "ru"), "с. 3");
  assert.equal(citeLabel(3, "lecture.pdf", false, "en"), "p. 3");
  assert.equal(citeLabel(3, "lecture.pdf", true, "kk"), "lecture.pdf, б. 3");
  assert.equal(citeLabel(0, "notes.docx", false, "kk"), "notes.docx");
  assert.equal(citeLabel(undefined, "", false, "kk"), "");
  assert.equal(citeOf({ file: 1, page: 3 }, one, "kk"), "б. 3");
  assert.equal(citeOf({ file: 2, page: 0 }, two, "kk"), "notes.docx");
  assert.equal(citeOf({ file: 1, page: 2 }, two, "ru"), "lecture.pdf, с. 2");
  // not located / out of range: no label rather than a wrong one
  assert.equal(citeOf({ file: 0, page: 4 }, one, "kk"), "");
  assert.equal(citeOf({ file: 5, page: 1 }, one, "kk"), "");
  assert.equal(citeOf({}, one, "kk"), "");
});

test("cards for the SRS deck keep the citation outside the review key", () => {
  const cs = studyCards([{ q: " Calvin? ", a: " Stroma ", src: "б. 2" }, { q: "", a: "x" }, { q: "Q", a: "  " }, { q: "No src", a: "A", src: " " }]);
  assert.deepEqual(cs, [{ q: "Calvin?", a: "Stroma", src: "б. 2" }, { q: "No src", a: "A" }]);
  const deck = newDeck("Биология: Фотосинтез", cs, "s1", 1700000000000);
  assert.equal(deck.subject, "s1");
  assert.ok(deck.id.startsWith("dk"));
  const q = dueQueue([deck], {}, "2026-11-14");
  assert.equal(q.length, 2);
  assert.equal(q[0].src, "б. 2");
  // the key does not depend on the citation: re-generated cards keep their review history
  assert.equal(q[0].key, cardKey(deck.id, "Calvin?", "Stroma"));
  assert.equal(q[1].src, undefined);
  assert.equal(newDeck("  ", cs, "", 1).name, "Deck");
});

test("summary note: one list item per point with its citation, sources listed, valid stored note", () => {
  const n = summaryNote({ title: "Фотосинтез", points: [{ text: "Жарық энергиясы химиялық энергияға айналады.", cite: "б. 1" }, { text: "  ", cite: "б. 2" }, { text: "материалда жоқ", cite: "" }] },
    one, "s1", "kk", 1000, "2026-11-14");
  assert.equal(n.title, "Фотосинтез");
  assert.equal(n.subject, "s1");
  const items = n.blocks.filter(b => b.t === "li").map(b => b.text);
  assert.deepEqual(items, ["Жарық энергиясы химиялық энергияға айналады. (б. 1)", "материалда жоқ", "lecture.pdf"]);
  assert.deepEqual(n.blocks.filter(b => b.t === "h").map(b => b.text), ["Қысқаша мазмұны", "Дереккөз"]);
  assert.deepEqual(cleanNote(JSON.parse(JSON.stringify(n))), n);
  assert.match(noteToMarkdown(n, { subjectName: "Биология", lang: "kk" }), /- Жарық энергиясы .* \(б\. 1\)/);
  assert.equal(summaryNote({ title: "", points: [] }, [], "s1", "en", 1, "").blocks[0].text, "Summary");
});

test("file checks mirror the server limits", () => {
  const f = (name: string, size = 1000, type = "") => ({ name, size, type });
  assert.equal(checkFiles([]), "none");
  assert.equal(checkFiles([f("a.pdf", 1000, "application/pdf"), f("p.JPG"), f("s.pptx"), f("n.docx"), f("t.txt")]), "");
  assert.equal(checkFiles(Array.from({ length: 6 }, (_, i) => f(i + ".pdf"))), "many");
  assert.equal(checkFiles([f("big.pdf", 11 * 1024 * 1024)]), "big");
  assert.equal(checkFiles([f("virus.exe", 10, "application/x-msdownload")]), "type");
  assert.equal(checkFiles([f("IMG.HEIC", 10, "image/heic")]), "type");
});
