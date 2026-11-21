#!/usr/bin/env python3
"""Text mode («Мәтін режимі») for the library's books: PDF -> structured blocks, on the laptop (never on the server).

    python tools/reflow-books.py [--src DIR] [--out DIR] [--index frontend/src/features/reader/reflow-index.ts] FILE.pdf ...

For each PDF it writes OUT/<fileId>.json (fileId = the number before the first "_" of the served name, the same id
the reader uses) and OUT/<fileId>/fig-<n>.webp for figures. OUT is uploaded next to the books and served under
/files/swr-text/ (docs/READER.md). The JSON:

    {"v": 1, "fileId": "148", "pages": 20, "tool": "docling 2.x", "quality": {"verdict": "ok", ...},
     "toc": [{"id": "p3-2", "level": 1, "text": "Unit 1"}],
     "blocks": [{"id": "p3-2", "t": "h1", "page": 3, "text": "Unit 1"},
                {"id": "p3-3", "t": "p", "page": 3, "text": "..."},
                {"id": "p4-1", "t": "li", "page": 4, "text": "...", "marker": "1."},
                {"id": "p5-1", "t": "table", "page": 5, "rows": [["Word", "Meaning"], ...], "head": 1},
                {"id": "p6-1", "t": "img", "page": 6, "src": "148/fig-1.webp", "w": 640, "h": 410, "alt": "caption"}]}

Block ids are "p<page>-<n>" (n counts the blocks of that page), so they stay the same when the same book is converted
again with the same tool: highlights made in text mode are anchored to (block id, character offsets), see
frontend/src/features/reader/anchor.ts.

Converter: Docling (MIT; models MIT / CDLA-Permissive) with its layout + table-structure models, without OCR: scanned
books are OCR'd first with tools/ocr-books.sh, so their text layer is used. Marker is NOT used (GPL-3.0 code and model
weights with commercial restrictions). Fallback `--engine poppler` uses pdftotext (poppler, GPL, run as a separate
program only on the laptop; its output is plain paragraphs, no tables or figures).

The verdict (ok | poor | none) comes from a heuristic over the result (share of pages with text, share of letters,
share of very short fragments, replacement characters) and can be overridden in tools/reflow-manual.json
({"<fileId>": "ok" | "poor" | "none"}). --index writes the verdicts of every OUT/*.json into the TS map the reader
bundles, so the «Мәтін режимі» toggle is offered only for "ok" books.

Setup (once, ~2 GB): uv venv ~/.venvs/docling && VIRTUAL_ENV=~/.venvs/docling uv pip install \
    --index-strategy unsafe-best-match --extra-index-url https://download.pytorch.org/whl/cpu torch torchvision docling
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import time
import unicodedata
from pathlib import Path

HERE = Path(__file__).resolve().parent
MANUAL = HERE / "reflow-manual.json"

HEAD_LEVEL = {"title": 1}


def file_id(name: str) -> str | None:
    m = re.match(r"^(\d{1,12})_", name)
    return m.group(1) if m else None


def norm(s: str) -> str:
    s = unicodedata.normalize("NFC", s or "")
    s = s.replace("­", "")  # soft hyphens
    s = re.sub(r"[ \t\r\f\v]+", " ", s)
    return s.strip()


# ---------- quality ----------

def quality(blocks: list[dict], pages: int) -> dict:
    texts = [b.get("text", "") for b in blocks if b["t"] not in ("img", "table")]
    for b in blocks:
        if b["t"] == "table":
            texts.extend(c for r in b["rows"] for c in r)
    joined = "".join(texts)
    chars = len(re.sub(r"\s", "", joined))
    letters = sum(1 for ch in joined if ch.isalpha())
    bad = joined.count("�") + len(re.findall(r"[\x00-\x08\x0b\x0c\x0e-\x1f]", joined))
    text_pages = {b["page"] for b in blocks if b["t"] != "img" and len(b.get("text", "")) + len(b.get("rows", [])) > 0}
    paras = [b for b in blocks if b["t"] in ("p", "li")]
    short = sum(1 for b in paras if len(b["text"].split()) < 3)
    words = sum(len(b["text"].split()) for b in paras)
    q = {
        "pagesWithText": round(len(text_pages) / max(pages, 1), 3),
        "letterShare": round(letters / max(chars, 1), 3),
        "shortShare": round(short / max(len(paras), 1), 3),
        "wordsPerPara": round(words / max(len(paras), 1), 1),
        "badChars": bad,
        "blocks": len(blocks),
        "chars": chars,
    }
    if chars < 200 or q["pagesWithText"] < 0.3:
        verdict = "none"
    elif (q["pagesWithText"] >= 0.7 and q["letterShare"] >= 0.6 and bad <= chars * 0.002
          # prose must read as paragraphs, not a scatter of fragments; a book that is mostly tables (word lists, answer
          # keys) is judged by the share of letters only
          and (len(paras) < 10 or (q["shortShare"] <= 0.45 and q["wordsPerPara"] >= 6))):
        verdict = "ok"
    else:
        verdict = "poor"
    q["verdict"] = verdict
    return q


# ---------- engines ----------

def convert_docling(pdf: Path, fid: str, out: Path, scale: float, fast: bool = True) -> tuple[list[dict], int, str]:
    from docling.datamodel.base_models import InputFormat
    from docling.datamodel.pipeline_options import PdfPipelineOptions
    from docling.document_converter import DocumentConverter, PdfFormatOption
    from docling_core.types.doc import PictureItem, SectionHeaderItem, TableItem
    import importlib.metadata as md

    opts = PdfPipelineOptions()
    opts.do_ocr = False  # scanned books get their text layer from tools/ocr-books.sh first
    opts.do_table_structure = True
    opts.generate_picture_images = True
    opts.images_scale = scale
    if fast:
        from docling.datamodel.pipeline_options import TableFormerMode
        opts.table_structure_options.mode = TableFormerMode.FAST
    try:
        from docling.datamodel.accelerator_options import AcceleratorOptions
        opts.accelerator_options = AcceleratorOptions(num_threads=os.cpu_count() or 4, device="cpu")
    except ImportError:
        pass
    conv = DocumentConverter(format_options={InputFormat.PDF: PdfFormatOption(pipeline_options=opts)})
    doc = conv.convert(str(pdf)).document
    pages = len(doc.pages)
    blocks: list[dict] = []
    per_page: dict[int, int] = {}
    figs = 0

    def add(page: int, b: dict) -> dict:
        per_page[page] = per_page.get(page, 0) + 1
        b = {"id": f"p{page}-{per_page[page]}", **b, "page": page}
        blocks.append(b)
        return b

    for item, _level in doc.iterate_items():
        label = getattr(item, "label", None)
        label = label.value if label is not None else ""
        if label in ("page_header", "page_footer"):
            continue
        page = item.prov[0].page_no if getattr(item, "prov", None) else (blocks[-1]["page"] if blocks else 1)
        if isinstance(item, TableItem):
            grid = item.data.grid if item.data else []
            rows = [[norm(c.text) for c in row] for row in grid]
            rows = [r for r in rows if any(r)]
            if rows:
                head = 1 if any(c.column_header for c in (grid[0] if grid else [])) else 0
                add(page, {"t": "table", "rows": rows, "head": head})
            continue
        if isinstance(item, PictureItem):
            img = item.get_image(doc)
            if img is None or img.width < 48 or img.height < 48:
                continue
            figs += 1
            rel = f"{fid}/fig-{figs}.webp"
            (out / fid).mkdir(parents=True, exist_ok=True)
            if img.width > 1200:
                img = img.resize((1200, round(img.height * 1200 / img.width)))
            img.convert("RGB").save(out / rel, "WEBP", quality=72, method=6)
            cap = norm(item.caption_text(doc)) if hasattr(item, "caption_text") else ""
            add(page, {"t": "img", "src": rel, "w": img.width, "h": img.height, "alt": cap[:300]})
            continue
        text = norm(getattr(item, "text", ""))
        if not text:
            continue
        if isinstance(item, SectionHeaderItem) or label == "title":
            lvl = HEAD_LEVEL.get(label) or min(3, max(1, int(getattr(item, "level", 1) or 1)))
            add(page, {"t": f"h{lvl}", "text": text})
        elif label == "list_item":
            b = {"t": "li", "text": text}
            marker = norm(getattr(item, "marker", "") or "")
            if marker and marker not in ("-", "•", "·"):
                b["marker"] = marker[:8]
            add(page, b)
        elif label == "code":
            add(page, {"t": "code", "text": text})
        elif label == "caption":
            add(page, {"t": "caption", "text": text})
        elif label == "formula":
            add(page, {"t": "p", "text": text})
        else:
            add(page, {"t": "p", "text": text})
    return blocks, pages, f"docling {md.version('docling')}"


def convert_poppler(pdf: Path, fid: str, out: Path, scale: float, fast: bool = True) -> tuple[list[dict], int, str]:
    info = subprocess.run(["pdfinfo", str(pdf)], capture_output=True, text=True).stdout
    pages = int(re.search(r"^Pages:\s+(\d+)", info, re.M).group(1))
    blocks: list[dict] = []
    for page in range(1, pages + 1):
        txt = subprocess.run(["pdftotext", "-f", str(page), "-l", str(page), str(pdf), "-"], capture_output=True, text=True).stdout
        n = 0
        for para in re.split(r"\n\s*\n", txt):
            # join wrapped lines, undo end-of-line hyphenation
            para = re.sub(r"-\n(?=[a-zа-яё])", "", para)
            para = norm(para.replace("\n", " "))
            if not para:
                continue
            n += 1
            blocks.append({"id": f"p{page}-{n}", "t": "p", "page": page, "text": para})
    return blocks, pages, "pdftotext " + subprocess.run(["pdftotext", "-v"], capture_output=True, text=True).stderr.split("\n")[0].split()[-1]


def toc_of(blocks: list[dict]) -> list[dict]:
    return [{"id": b["id"], "level": int(b["t"][1]), "text": b["text"][:160]} for b in blocks if b["t"] in ("h1", "h2", "h3")][:400]


def write_index(out: Path, index: Path, manual: dict) -> None:
    verdicts = {}
    for f in sorted(out.glob("*.json"), key=lambda p: int(p.stem) if p.stem.isdigit() else 0):
        if not f.stem.isdigit():
            continue
        v = json.loads(f.read_text()).get("quality", {}).get("verdict", "none")
        verdicts[f.stem] = manual.get(f.stem, v)
    for k, v in manual.items():
        verdicts.setdefault(k, v)
    lines = [
        "/* Generated by tools/reflow-books.py --index (docs/READER.md «Мәтін режимі»): which library books have a text-mode",
        "   version under /files/swr-text/<fileId>.json and how good it is. Only «ok» books offer the toggle. Do not edit by",
        "   hand: change tools/reflow-manual.json and re-run. */",
        "export const REFLOW: Record<string, 'ok' | 'poor' | 'none'> = {",
    ]
    lines += [f"  '{k}': '{v}'," for k, v in verdicts.items()]
    lines.append("};")
    index.write_text("\n".join(lines) + "\n")
    print(f"index: {index} ({sum(1 for v in verdicts.values() if v == 'ok')} ok of {len(verdicts)})")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("files", nargs="*")
    ap.add_argument("--src", default=os.path.expanduser("~/my-new_project/backend/telegram-media"))
    ap.add_argument("--out", default=os.path.expanduser("~/my-new_project/backend/telegram-media-text"))
    ap.add_argument("--engine", choices=["docling", "poppler"], default="docling")
    ap.add_argument("--scale", type=float, default=1.5, help="figure render scale (1 = 72 dpi)")
    ap.add_argument("--accurate", action="store_true", help="TableFormer ACCURATE mode (slower; default FAST)")
    ap.add_argument("--index", help="write the verdict map (frontend/src/features/reader/reflow-index.ts)")
    a = ap.parse_args()
    out = Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    manual = json.loads(MANUAL.read_text()) if MANUAL.exists() else {}
    engine = convert_docling if a.engine == "docling" else convert_poppler
    report = out / "reflow-report.tsv"
    if not report.exists():
        report.write_text("file\tfileId\tpages\tseconds\tjson_bytes\tfigures\tfigure_bytes\tverdict\tquality\n")
    for name in a.files:
        pdf = Path(name) if os.path.isabs(name) else Path(a.src) / name
        fid = file_id(pdf.name)
        if not fid:
            print(f"skip   {pdf.name}: no numeric id prefix", file=sys.stderr)
            continue
        start = time.time()
        try:
            blocks, pages, tool = engine(pdf, fid, out, a.scale, not a.accurate)
        except Exception as e:  # one bad book must not stop the batch
            print(f"failed {pdf.name}: {e}", file=sys.stderr)
            continue
        q = quality(blocks, pages)
        if fid in manual:
            q["manual"] = manual[fid]
            q["verdict"] = manual[fid]
        sample = "".join(b.get("text", "") for b in blocks[:400])
        cyr, lat = len(re.findall(r"[\u0400-\u04ff]", sample)), len(re.findall(r"[A-Za-z]", sample))
        data = {"v": 1, "fileId": fid, "name": pdf.name, "pages": pages, "lang": "ru" if cyr > lat else "en", "tool": tool, "quality": q, "toc": toc_of(blocks), "blocks": blocks}
        dest = out / f"{fid}.json"
        dest.write_text(json.dumps(data, ensure_ascii=False, separators=(",", ":")))
        secs = time.time() - start
        figs = list((out / fid).glob("*.webp")) if (out / fid).exists() else []
        fig_bytes = sum(f.stat().st_size for f in figs)
        with report.open("a") as r:
            r.write(f"{pdf.name}\t{fid}\t{pages}\t{secs:.1f}\t{dest.stat().st_size}\t{len(figs)}\t{fig_bytes}\t{q['verdict']}\t{json.dumps(q)}\n")
        print(f"{q['verdict']:5}  {pdf.name}: {pages} pages, {len(blocks)} blocks, {secs:.1f}s, {dest.stat().st_size} B json, {len(figs)} figures")
    if a.index:
        write_index(out, Path(a.index), manual)
    return 0


if __name__ == "__main__":
    sys.exit(main())
