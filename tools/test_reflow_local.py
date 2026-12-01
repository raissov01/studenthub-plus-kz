"""python3 -m unittest tools/test_reflow_local.py   (PyMuPDF makes the sample PDFs; nothing else is needed)"""
import importlib.util
import tempfile
import unittest
from pathlib import Path

import fitz

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("reflow_local", HERE / "reflow-local.py")
rl = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rl)

LOREM = ("The committee reviewed the proposal carefully and decided that the results were convincing enough to continue "
         "the project for another year without any changes to the budget.")


def make_pdf(path: Path, pages: list[list[tuple]]) -> Path:
    """pages: list of lists of (x, y, text, size, fontname)"""
    doc = fitz.open()
    for items in pages:
        pg = doc.new_page()
        for x, y, text, size, font in items:
            pg.insert_text((x, y), text, fontsize=size, fontname=font)
    doc.save(str(path))
    return path


class ReflowLocal(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())

    def conv(self, pages, name="7_book.pdf"):
        return rl.build(make_pdf(self.tmp / name, pages))

    def test_heading_paragraph_and_ids(self):
        body = [(72, 140 + 14 * i, s, 11, "helv") for i, s in enumerate([LOREM[:LOREM.index("results")], LOREM[LOREM.index("results"):]])]
        d = self.conv([[(72, 90, "Chapter One", 22, "hebo")] + body])
        self.assertEqual(d["fileId"], "7")
        self.assertEqual([b["t"] for b in d["blocks"]], ["h1", "p"])
        self.assertEqual(d["blocks"][0]["id"], "p1-1")
        self.assertEqual(d["toc"][0]["text"], "Chapter One")
        self.assertEqual(d["blocks"][1]["text"], LOREM.replace("  ", " "))

    def test_dehyphenation(self):
        self.assertEqual(rl.join("a long exam-", "ination paper"), "a long examination paper")
        self.assertEqual(rl.join("well-", "Known"), "well- Known")  # capital: a real hyphen stays

    def test_running_header_and_page_numbers_dropped(self):
        pages = [[(72, 40, "THE BOOK TITLE", 9, "helv"), (72, 300, f"Paragraph {i} of body text that is long enough to count.", 11, "helv"),
                  (300, 800, str(i + 1), 9, "helv")] for i in range(5)]
        d = self.conv(pages)
        texts = " ".join(b["text"] for b in d["blocks"])
        self.assertNotIn("THE BOOK TITLE", texts)
        self.assertEqual(sum(1 for b in d["blocks"] if b["text"].isdigit()), 0)
        self.assertEqual(len(d["blocks"]), 5)

    def test_list_items(self):
        items = [(72, 100 + 20 * i, t, 11, "helv") for i, t in enumerate(["1. First answer goes here", "2. Second answer goes here", "- a bullet item"])]
        d = self.conv([items])
        self.assertEqual([b["t"] for b in d["blocks"]], ["li", "li", "li"])
        self.assertEqual(d["blocks"][0]["marker"], "1.")
        self.assertEqual(d["blocks"][0]["text"], "First answer goes here")
        self.assertNotIn("marker", d["blocks"][2])

    def test_paragraph_continues_over_page_break(self):
        p1 = [(72, 700, "This sentence does not end at the bottom of the first page and", 11, "helv")]
        p2 = [(72, 100, "continues at the top of the next one.", 11, "helv")]
        d = self.conv([p1, p2])
        self.assertEqual(len(d["blocks"]), 1)
        self.assertEqual(d["blocks"][0]["page"], 1)
        self.assertTrue(d["blocks"][0]["text"].endswith("next one."))

    def test_lone_number_heading_dropped_and_list_continuation_merged(self):
        d = self.conv([[(72, 80, "3", 22, "hebo"), (72, 140, "- Absolutely I love reading books and find myself", 11, "helv"),
                        (72, 240, "enjoying different genres of every kind.", 11, "helv")]])
        self.assertEqual([b["t"] for b in d["blocks"]], ["li"])
        self.assertTrue(d["blocks"][0]["text"].endswith("every kind."))

    def test_dot_leaders_collapse(self):
        self.assertEqual(rl.clean("Farming ........................ 64"), "Farming … 64")

    def test_blank_pages_counted_and_verdict_none(self):
        doc = fitz.open()
        doc.new_page()
        doc.save(str(self.tmp / "9_blank.pdf"))
        d = rl.build(self.tmp / "9_blank.pdf")
        self.assertEqual(d["quality"]["verdict"], "none")
        self.assertEqual(d["blocks"], [])

    def test_no_numeric_prefix(self):
        self.assertIsNone(rl.build(make_pdf(self.tmp / "book.pdf", [[(72, 100, "x", 11, "helv")]])))

    def test_schema_fields(self):
        d = self.conv([[(72, 100, LOREM, 11, "helv")]])
        for k in ("v", "fileId", "pages", "lang", "toc", "blocks", "quality", "tool"):
            self.assertIn(k, d)
        for b in d["blocks"]:
            self.assertRegex(b["id"], r"^p\d+-\d+$")
            self.assertIn(b["t"], {"h1", "h2", "h3", "p", "li", "caption"})


if __name__ == "__main__":
    unittest.main()
