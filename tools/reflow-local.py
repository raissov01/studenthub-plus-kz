#!/usr/bin/env python3
"""Text mode («Мәтін режимі») for PDFs that already have a text layer: no AI, no network, deterministic.

    python3 tools/reflow-local.py [--src DIR] [--out DIR] [--index frontend/src/features/reader/reflow-index.ts] FILE.pdf ...

Writes the same OUT/<fileId>.json as tools/reflow-books.py (schema v1, see its docstring and docs/READER.md), so the
reader, its quality verdict (ok | poor | none) and `--index` work unchanged. `tool` is "local-pymupdf".

How the text is rebuilt (PyMuPDF `get_text("dict")`, fonts and positions, no OCR):
  * running headers / footers: a line in the page's top or bottom margin whose text (digits ignored) repeats on >=25% of
    the pages (and 3+), and bare page numbers in the margins, are dropped;
  * headings: a text block set in a clearly larger size than the body (the commonest size of the book), or a short
    all-bold block; levels h1-h3 by the heading sizes of the whole book (largest = h1); all-bold body-size = h3;
  * lists: a line that starts with a bullet or "1." / "a)" / "(2)" is one list item with its continuation lines;
  * lone numbers set as headings (decorative step numbers, page numbers) are dropped;
  * paragraphs: lines of one PDF block are joined; a break where the previous line is short and ends a sentence, or the
    next line is indented after a sentence end; end-of-line hyphenation ("exam-" + "ination") is undone; a paragraph
    cut by a column or page break (no sentence end, next starts lowercase) is merged;
  * a picture of >=15% of the page (not repeated on many pages) leaves a `caption` block «[сурет: PDF режимінде, N бет]»
    so the reader knows something is on the page; formulas and tables stay as the text the PDF holds (no table
    detection: a table is read row by row as paragraphs, which the quality verdict may rate «poor»).
Scanned pages have no text layer and give nothing: they belong to the slow path (docs/READER.md, BOOKTEXT_QUEUE).
"""
from __future__ import annotations

import argparse
import importlib.util
import json
import os
import re
import sys
import time
from collections import Counter
from pathlib import Path

import fitz  # PyMuPDF (AGPL, a local tool only: nothing of it ships with the app)

HERE = Path(__file__).resolve().parent
_spec = importlib.util.spec_from_file_location("reflow_books", HERE / "reflow-books.py")
rb = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(rb)  # norm(), file_id(), quality(), toc_of(), write_index(), MANUAL: shared with the Gemini path

MARGIN = 0.09            # top / bottom share of the page that may hold running headers and footers
REPEAT_SHARE = 0.25
HEAD_RATIO = 1.18        # heading block: size >= body * this
MAX_HEAD_CHARS = 140
END = tuple('.!?:;…"”’)]»')
LIST_RE = re.compile(r"^(?:(\d{1,3}[.)])|(\([a-zA-Z0-9]{1,3}\))|([A-Ha-h][.)])|([•●▪■◦·–—‣-]))\s+(?=\S)")
PAGENO_RE = re.compile(r"^(?:page\s*|стр\.?\s*|бет\s*)?[-–—]?\s*\d{1,4}\s*[-–—]?(?:\s*(?:/|of|из)\s*\d{1,4})?$", re.I)
LIGATURES = str.maketrans({"ﬁ": "fi", "ﬂ": "fl", "ﬀ": "ff", "ﬃ": "ffi", "ﬄ": "ffl", "ﬅ": "st", "ﬆ": "st", " ": " ", "​": ""})


LEADERS = re.compile(r"(?:\.\s?){4,}|…{2,}")


def clean(s: str) -> str:
    """NFC + ligatures; dot leaders of a table of contents («Farming ......... 64») collapse to one ellipsis"""
    return rb.norm(LEADERS.sub(" … ", s.translate(LIGATURES)))


def join(prev: str, nxt: str) -> str:
    """append a line to a paragraph, undoing end-of-line hyphenation"""
    if len(prev) > 2 and prev.endswith("-") and prev[-2].isalpha() and nxt[:1].islower():
        return prev[:-1] + nxt
    return prev + " " + nxt


def page_lines(page: "fitz.Page") -> list[dict]:
    """text lines of a page, grouped in PDF blocks, in the PDF's own (reading) order"""
    H = page.rect.height
    out = []
    for bi, b in enumerate(page.get_text("dict").get("blocks", [])):
        if b.get("type") != 0:
            continue
        for l in b.get("lines", []):
            spans = [s for s in l.get("spans", []) if s.get("text", "").strip()]
            text = clean("".join(s["text"] for s in l.get("spans", [])))
            if not spans or not text:
                continue
            n = sum(len(s["text"]) for s in spans)
            size = sum(s["size"] * len(s["text"]) for s in spans) / max(n, 1)
            bold = sum(len(s["text"]) for s in spans if (s["flags"] & 16) or re.search(r"bold|black|heavy|semibold", s.get("font", ""), re.I)) / max(n, 1) > 0.8
            x0, y0, x1, y1 = l["bbox"]
            out.append({"b": bi, "text": text, "size": round(size, 1), "bold": bold, "x0": x0, "x1": x1, "y0": y0, "y1": y1, "H": H})
    return out


def big_images(page: "fitz.Page", repeated: set[int]) -> int:
    area = page.rect.width * page.rect.height
    n = 0
    for info in page.get_image_info(xrefs=True):
        if info.get("xref") in repeated:
            continue
        r = fitz.Rect(info["bbox"]) & page.rect
        if not r.is_empty and r.get_area() / area >= 0.15:
            n += 1
    return n


def convert(pdf: Path, fid: str) -> tuple[list[dict], int, int]:
    """-> (blocks, pages, pages without a text layer)"""
    doc = fitz.open(str(pdf))
    pages = doc.page_count
    lines_by_page = [page_lines(doc[i]) for i in range(pages)]

    # running headers / footers
    seen: Counter = Counter()
    for lines in lines_by_page:
        keys = {re.sub(r"\d+", "#", l["text"].lower()) for l in lines if l["y1"] < MARGIN * l["H"] or l["y0"] > (1 - MARGIN) * l["H"]}
        seen.update(keys)
    need = max(3, REPEAT_SHARE * pages)
    running = {k for k, c in seen.items() if c >= need and len(k) > 1}

    def dropped(l: dict) -> bool:
        if not (l["y1"] < MARGIN * l["H"] or l["y0"] > (1 - MARGIN) * l["H"]):
            return False
        return re.sub(r"\d+", "#", l["text"].lower()) in running or bool(PAGENO_RE.match(l["text"]))

    kept = [[l for l in lines if not dropped(l)] for lines in lines_by_page]
    sizes: Counter = Counter()
    for lines in kept:
        for l in lines:
            sizes[l["size"]] += len(l["text"])
    body = sizes.most_common(1)[0][0] if sizes else 10.0

    # repeated pictures (watermark, page decoration) are not figures
    xref_pages: dict[int, set[int]] = {}
    for i in range(pages):
        for info in doc[i].get_image_info(xrefs=True):
            if info.get("xref"):
                xref_pages.setdefault(info["xref"], set()).add(i)
    repeated = {x for x, ps in xref_pages.items() if len(ps) >= 3 and len(ps) / max(pages, 1) >= 0.3}

    raw: list[dict] = []        # blocks before heading levels and cross-block merging
    textless = 0
    for pno in range(pages):
        lines = kept[pno]
        if not lines:
            textless += 1
        by_block: dict[int, list[dict]] = {}
        for l in lines:
            by_block.setdefault(l["b"], []).append(l)
        for bl in by_block.values():
            text_all = " ".join(l["text"] for l in bl)
            sz = max(l["size"] for l in bl)
            if not re.search(r"\w", text_all):
                continue
            all_bold = all(l["bold"] for l in bl)
            heading = len(text_all) <= MAX_HEAD_CHARS and (sz >= body * HEAD_RATIO or (all_bold and len(bl) <= 3 and not text_all.endswith((",", ";"))
                                                                                       and not LIST_RE.match(text_all)))
            if heading:
                t = ""
                for l in bl:
                    t = join(t, l["text"]) if t else l["text"]
                raw.append({"t": "h", "text": t, "page": pno + 1, "size": sz if sz >= body * HEAD_RATIO else body})
                continue
            width = max(l["x1"] for l in bl) - min(l["x0"] for l in bl)
            left = min(l["x0"] for l in bl)
            cur: dict | None = None
            prev = None
            for l in bl:
                m = LIST_RE.match(l["text"])
                brk = False
                if cur is not None and prev is not None:
                    short = (prev["x1"] - prev["x0"]) < 0.8 * width and prev["text"].endswith(END)
                    indent = l["x0"] - left > 1.0 * l["size"] and prev["text"].endswith(END)
                    brk = short or indent
                if cur is None or m or brk:
                    if cur:
                        raw.append(cur)
                    if m:
                        mk = m.group(1) or m.group(2) or m.group(3) or ""
                        cur = {"t": "li", "text": l["text"][m.end():], "page": pno + 1, **({"marker": mk} if mk else {})}
                    else:
                        cur = {"t": "p", "text": l["text"], "page": pno + 1}
                else:
                    cur["text"] = join(cur["text"], l["text"])
                prev = l
            if cur:
                raw.append(cur)
        for _ in range(big_images(doc[pno], repeated)):
            raw.append({"t": "caption", "text": f"[сурет: PDF режимінде, {pno + 1} бет]", "page": pno + 1})

    # a paragraph cut by a column / page break
    merged: list[dict] = []
    for b in raw:
        p = merged[-1] if merged else None
        if (p and p["t"] in ("p", "li") and b["t"] == "p" and not p["text"].endswith(END) and b["text"][:1].islower()
                and b["page"] - p["page"] <= 1):
            p["text"] = join(p["text"], b["text"])
        else:
            merged.append(b)

    # heading levels from the heading sizes of the whole book
    hs = sorted({round(b["size"], 1) for b in merged if b["t"] == "h" and b["size"] > body}, reverse=True)
    blocks, per_page = [], {}
    for b in merged:
        b = dict(b)
        if b["t"] == "h":
            lvl = hs.index(round(b["size"], 1)) + 1 if b["size"] > body and round(b["size"], 1) in hs else 3
            b["t"] = "h" + str(min(3, lvl))
            del b["size"]
        b["text"] = b["text"].strip()
        if not b["text"] or not re.search(r"\w", b["text"]):
            continue
        if b["t"].startswith("h") and re.fullmatch(r"\d{1,3}", b["text"]):
            continue  # a lone number set big or bold: a page number, a decorative step number
        per_page[b["page"]] = per_page.get(b["page"], 0) + 1
        blocks.append({"id": f"p{b['page']}-{per_page[b['page']]}", **{k: v for k, v in b.items() if k != "page"}, "page": b["page"]})
    doc.close()
    return blocks, pages, textless


def build(pdf: Path) -> dict | None:
    fid = rb.file_id(pdf.name)
    if not fid:
        return None
    blocks, pages, textless = convert(pdf, fid)
    q = rb.quality(blocks, pages, textless)
    manual = json.loads(rb.MANUAL.read_text()) if rb.MANUAL.exists() else {}
    if fid in manual:
        q["manual"] = q["verdict"] = manual[fid]
    sample = "".join(b.get("text", "") for b in blocks[:400])
    cyr, lat = len(re.findall(r"[Ѐ-ӿ]", sample)), len(re.findall(r"[A-Za-z]", sample))
    return {"v": 1, "fileId": fid, "name": pdf.name, "pages": pages, "lang": "ru" if cyr > lat else "en", "tool": "local-pymupdf",
            "quality": q, "toc": rb.toc_of(blocks), "blocks": blocks}


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("files", nargs="*")
    ap.add_argument("--src", default=os.path.expanduser("~/my-new_project/backend/telegram-media"))
    ap.add_argument("--out", default=os.path.expanduser("~/my-new_project/backend/telegram-media-text"))
    ap.add_argument("--index", help="update the verdict map (frontend/src/features/reader/reflow-index.ts) with the verdicts of OUT/*.json; "
                    "entries of other books already in the file are kept (unlike reflow-books.py --index, which rewrites it)")
    a = ap.parse_args()
    out = Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    manual = json.loads(rb.MANUAL.read_text()) if rb.MANUAL.exists() else {}
    report = out / "reflow-local-report.tsv"
    if not report.exists():
        report.write_text("file\tfileId\tpages\tseconds\tjson_bytes\tverdict\tquality\n")
    for name in a.files:
        pdf = Path(name) if os.path.isabs(name) else Path(a.src) / name
        start = time.time()
        try:
            data = build(pdf)
        except Exception as e:  # one bad book must not stop the batch
            print(f"failed {pdf.name}: {e}", file=sys.stderr)
            continue
        if not data:
            print(f"skip   {pdf.name}: no numeric id prefix", file=sys.stderr)
            continue
        dest = out / f"{data['fileId']}.json"
        dest.write_text(json.dumps(data, ensure_ascii=False, separators=(",", ":")))
        q = data["quality"]
        with report.open("a") as r:
            r.write(f"{pdf.name}\t{data['fileId']}\t{data['pages']}\t{time.time() - start:.1f}\t{dest.stat().st_size}\t{q['verdict']}\t{json.dumps(q)}\n")
        print(f"{q['verdict']:5}  {pdf.name}: {data['pages']} pages, {len(data['blocks'])} blocks, {time.time() - start:.1f}s")
    if a.index:
        idx = Path(a.index)
        old = dict(re.findall(r"'(\d+)': '(ok|poor|none)'", idx.read_text())) if idx.exists() else {}
        for f in out.glob("*.json"):
            if f.stem.isdigit():
                old[f.stem] = manual.get(f.stem, json.loads(f.read_text()).get("quality", {}).get("verdict", "none"))
        rb.write_index_map(idx, dict(sorted(old.items(), key=lambda kv: int(kv[0]))))
    return 0


if __name__ == "__main__":
    sys.exit(main())
