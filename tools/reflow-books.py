#!/usr/bin/env python3
"""Text mode («Мәтін режимі») for the library's books: PDF -> structured blocks, run on the laptop, never on the server.

    python3 tools/reflow-books.py [--src DIR] [--out DIR] [--chunk 20] [--model gemini-3-flash-preview] \
        [--figures] [--index frontend/src/features/reader/reflow-index.ts] FILE.pdf ...

Converter: Google Gemini (gemini-3-flash-preview by default; gemini-2.5-flash-lite when that model's daily free quota is
used up) reads the book in chunks of --chunk pages (a small PDF
cut with poppler's pdfseparate + pdfunite) and answers JSON blocks. Nothing heavy runs locally: no torch models
(Docling ran out of memory on this 16 GB laptop and was dropped on 2026-11-21; Marker is GPL-3.0 with restricted
weights and is not used). Gemini reads page images too, so a scanned book converts without OCR; OCR
(tools/ocr-books.sh) is only needed for page mode's text layer (selection, search). The key comes from
GEMINI_API_KEY or ~/.gemini/.env and is never written anywhere.

For each PDF it writes OUT/<fileId>.json (fileId = the number before the first "_" of the served name, the same id
the reader uses) and, with --figures, OUT/<fileId>/fig-<n>.webp: the PDF's own image boxes (class Figures), never a
page region, so a figure never carries the page's text. OUT is uploaded next to the books and served under
/files/swr-text/ (docs/READER.md). The JSON:

    {"v": 1, "fileId": "148", "pages": 20, "lang": "en", "tool": "gemini-3-flash-preview", "quality": {"verdict": "ok", ...},
     "toc": [{"id": "p3-2", "level": 1, "text": "Unit 1"}],
     "blocks": [{"id": "p3-2", "t": "h1", "page": 3, "text": "Unit 1"},
                {"id": "p3-3", "t": "p", "page": 3, "text": "..."},
                {"id": "p4-1", "t": "li", "page": 4, "text": "...", "marker": "1."},
                {"id": "p5-1", "t": "table", "page": 5, "rows": [["Word", "Meaning"], ...], "head": 1},
                {"id": "p6-1", "t": "img", "page": 6, "src": "148/fig-1.webp", "w": 640, "h": 410, "alt": "caption"}]}

Block ids are "p<page>-<n>" (n counts the blocks of that page): converting the same book again keeps the ids of
unchanged pages. Text-mode highlights are anchored to (block id, offsets) plus the quote
(frontend/src/features/reader/anchor.ts), so a re-conversion that shifts ids still finds them by the quote.

The verdict (ok | poor | none) comes from a heuristic over the result (pages with text, share of letters, very
short fragments, replacement characters, pages the model skipped) and can be overridden in
tools/reflow-manual.json ({"<fileId>": "ok" | "poor" | "none"}). --index writes the verdicts of every OUT/*.json
into the TS map the reader bundles; the «Мәтін режимі» toggle is offered only for "ok" books.

Memory: one chunk in memory at a time, a few MB. Requests: one per chunk, retried with back-off on 429 / 5xx; every
answer is cached in OUT/.cache/, so a run stopped by the daily quota continues the next day where it stopped (same
--chunk). An answer cut off at the output limit splits the chunk in two; a refusal (finishReason RECITATION: some
published test books) skips those pages and lowers the verdict.
"""
from __future__ import annotations

import argparse
import base64
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import unicodedata
import urllib.error
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
MANUAL = HERE / "reflow-manual.json"
API = "https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent"

PROMPT = """You convert pages of a study book into structured reading text for an e-reader.
The attached PDF holds pages {first}-{last} of the book (the attached file's page 1 is book page {first}).
Return JSON only: {{"blocks": [...]}} in reading order. Each block is one of
  {{"type": "heading", "level": 1|2|3, "text": "...", "page": N}}
  {{"type": "para", "text": "...", "page": N}}
  {{"type": "list", "marker": "1." or "•", "text": "...", "page": N}}   (one block per list item)
  {{"type": "table", "rows": [["cell", ...], ...], "header": 0|1, "page": N}}
  {{"type": "figure", "caption": "...", "box": [ymin, xmin, ymax, xmax], "page": N}}   (box in 0..1000 of the page)
Rules:
- "page" is the BOOK page number ({first}..{last}).
- Copy the text exactly, in its original language; do not translate, summarise, correct or add anything.
- Join lines of one paragraph into one string; undo end-of-line hyphenation; keep sentence punctuation.
- Leave out running headers, footers, page numbers and decorative elements.
- A paragraph that continues on the next page is one block on the page where it starts.
- Question numbers, answer options and gaps (____) of exercises stay in the text as printed.
- Tables: every row as a list of cell strings; merged cells repeat their text once and leave the others "".
- A page that is blank or only a picture gets a figure block (or nothing if blank).
"""

KIND = {"heading": "h", "para": "p", "list": "li", "table": "table", "figure": "img"}


def file_id(name: str) -> str | None:
    m = re.match(r"^(\d{1,12})_", name)
    return m.group(1) if m else None


def norm(s: str) -> str:
    s = unicodedata.normalize("NFC", s or "").replace("­", "")
    return re.sub(r"[ \t\r\f\v\n]+", " ", s).strip()


def api_key() -> str:
    k = os.environ.get("GEMINI_API_KEY", "").strip()
    if not k:
        env = Path.home() / ".gemini" / ".env"
        if env.exists():
            m = re.search(r"GEMINI_API_KEY=(\S+)", env.read_text())
            k = m.group(1).strip().strip('"\'') if m else ""
    if not k:
        sys.exit("GEMINI_API_KEY is not set (env or ~/.gemini/.env)")
    return k


class QuotaError(RuntimeError):
    pass


class TruncatedError(RuntimeError):
    """an answer that cannot be used; `split`: a smaller chunk may work (output limit), otherwise skip the pages"""
    def __init__(self, msg: str, split: bool = True):
        super().__init__(msg)
        self.split = split


def gemini(model: str, prompt: str, pdf: bytes, key: str, tries: int = 6) -> tuple[dict, dict]:
    body = json.dumps({
        "contents": [{"parts": [{"text": prompt}, {"inline_data": {"mime_type": "application/pdf", "data": base64.b64encode(pdf).decode()}}]}],
        "generationConfig": {"responseMimeType": "application/json", "temperature": 0, "maxOutputTokens": 65536},
    }).encode()
    wait = 5
    for attempt in range(tries):
        req = urllib.request.Request(API.format(model=model), data=body, headers={"Content-Type": "application/json", "x-goog-api-key": key})
        try:
            with urllib.request.urlopen(req, timeout=600) as r:
                res = json.load(r)
            cand = (res.get("candidates") or [{}])[0]
            parts = (cand.get("content") or {}).get("parts") or []
            if not parts:
                # no text at all: RECITATION (the model declines to repeat long copyrighted text), SAFETY, …
                raise TruncatedError(f"no answer (finishReason {cand.get('finishReason', '?')}, "
                                     f"block {(res.get('promptFeedback') or {}).get('blockReason', '-')})", split=False)
            text = parts[0]["text"]
            try:
                return json.loads(text, strict=False), res.get("usageMetadata", {})
            except json.JSONDecodeError:
                # cut off at the output limit, or a runaway repetition: asking again would cost the same request;
                # the caller splits the chunk instead
                raise TruncatedError(f"unreadable answer ({cand.get('finishReason', '?')}, {len(text)} chars)") from None
        except urllib.error.HTTPError as e:
            detail = e.read().decode("utf-8", "replace")
            # the free tier's daily request quota: waiting minutes does not help, stop and say so
            if e.code == 429 and ("PerDay" in detail or "free_tier_requests" in detail):
                raise QuotaError(f"{model}: daily request quota used up ({re.findall(r'limit: (\d+)', detail)[:1] or '?'} requests/day); "
                                 "try tomorrow, another --model, or a bigger --chunk") from None
            if e.code not in (429, 500, 502, 503, 504) or attempt == tries - 1:
                raise RuntimeError(f"gemini {e.code}: {detail[:300]}") from None
        except (urllib.error.URLError, TimeoutError, KeyError) as e:
            if attempt == tries - 1:
                raise RuntimeError(f"gemini: {e}") from None
        time.sleep(wait)
        wait = min(wait * 2, 120)
    raise RuntimeError("gemini: no answer")


def page_count(pdf: Path) -> int:
    info = subprocess.run(["pdfinfo", str(pdf)], capture_output=True, text=True, check=True).stdout
    return int(re.search(r"^Pages:\s+(\d+)", info, re.M).group(1))


def cut(pdf: Path, first: int, last: int, tmp: Path) -> bytes:
    """pages first..last as a small PDF (poppler: pdfseparate + pdfunite)"""
    for f in tmp.glob("*.pdf"):
        f.unlink()
    subprocess.run(["pdfseparate", "-f", str(first), "-l", str(last), str(pdf), str(tmp / "p-%05d.pdf")], check=True)
    parts = sorted(tmp.glob("p-*.pdf"))
    if len(parts) == 1:
        return parts[0].read_bytes()
    subprocess.run(["pdfunite", *map(str, parts), str(tmp / "chunk.pdf")], check=True)
    return (tmp / "chunk.pdf").read_bytes()


class Figures:
    """The book's real pictures: the bounding boxes of the image XObjects drawn on each page (PyMuPDF), never a page
    region guessed by the model. The model only says that a page has a figure (and roughly where, used to pick
    between several pictures of one page); the crop is the image's own box, rendered from the page.

    Dropped: images under MIN_SHARE of the page (icons, bullets, logos); one image drawn on many pages (watermark,
    page decoration); images with the page's text on top of them (a background panel, a scanned page, a handwritten
    overlay: cropping those would put body text into the picture); a scanned page (one image covers the page) has no
    picture boxes at all, so its figure becomes the caption only. Without PyMuPDF (`pip install pymupdf`), every
    figure is its caption."""

    MIN_SHARE = 0.05        # of the page area
    MAX_SHARE = 0.85        # bigger: a page background or a scan
    REPEAT = 0.3            # drawn on this share of the pages (and on 3+): decoration
    MAX_WORDS = 6           # text-layer words on top of the image: labels are fine, paragraphs are not
    MAX_WORD_AREA = 0.08    # share of the image covered by text-layer words

    def __init__(self, pdf: Path):
        try:
            import fitz  # PyMuPDF (AGPL, a local tool only: nothing of it ships with the app)
        except ImportError:
            print("       PyMuPDF is not installed: figures are kept as captions (pip install --user pymupdf)", flush=True)
            self.doc = None
            return
        self.fitz = fitz
        self.doc = fitz.open(str(pdf))
        self.used: set[tuple[int, int]] = set()
        seen: dict[int, set[int]] = {}
        for page in self.doc:
            for info in page.get_image_info(xrefs=True):
                if info.get("xref"):
                    seen.setdefault(info["xref"], set()).add(page.number)
        n = max(1, self.doc.page_count)
        self.repeated = {x for x, pages in seen.items() if len(pages) >= 3 and len(pages) / n >= self.REPEAT}

    def candidates(self, page_no: int) -> list[tuple[int, object]]:
        """(index, rect) of the page's picture boxes that may be cropped"""
        if not self.doc or not 1 <= page_no <= self.doc.page_count:
            return []
        fitz = self.fitz
        page = self.doc[page_no - 1]
        area = page.rect.width * page.rect.height
        words = [fitz.Rect(w[:4]) for w in page.get_text("words")]
        out = []
        for i, info in enumerate(page.get_image_info(xrefs=True)):
            r = fitz.Rect(info["bbox"]) & page.rect
            if r.is_empty or info.get("xref") in self.repeated:
                continue
            share = r.get_area() / area
            if share < self.MIN_SHARE or share > self.MAX_SHARE:
                continue
            on_top = [w for w in words if (w & r).get_area() > 0.6 * max(w.get_area(), 1e-6)]
            if len(on_top) > self.MAX_WORDS or sum(w.get_area() for w in on_top) > self.MAX_WORD_AREA * r.get_area():
                continue
            out.append((i, r))
        return out

    def crop(self, page_no: int, box, dest: Path) -> tuple[int, int] | None:
        """the picture of the page nearest to the model's box (0..1000, [ymin, xmin, ymax, xmax]) as WebP, or None"""
        cands = [(i, r) for i, r in self.candidates(page_no) if (page_no, i) not in self.used]
        if not cands:
            return None
        page = self.doc[page_no - 1]
        W, H = page.rect.width, page.rect.height
        pick = cands[0]
        if len(cands) > 1 and isinstance(box, list) and len(box) == 4 and all(isinstance(v, (int, float)) for v in box):
            y0, x0, y1, x1 = [max(0.0, min(1000.0, float(v))) / 1000 for v in box]
            mb = self.fitz.Rect(x0 * W, y0 * H, x1 * W, y1 * H)

            def score(c):
                r = c[1]
                inter = (r & mb).get_area() if r.intersects(mb) else 0.0
                union = r.get_area() + mb.get_area() - inter
                iou = inter / union if union else 0.0
                dist = abs((r.y0 + r.y1) / 2 - (mb.y0 + mb.y1) / 2) / H + abs((r.x0 + r.x1) / 2 - (mb.x0 + mb.x1) / 2) / W
                return (iou, -dist)
            pick = max(cands, key=score)
        i, r = pick
        self.used.add((page_no, i))
        pix = page.get_pixmap(clip=r, dpi=150, alpha=False)
        try:
            from PIL import Image
        except ImportError:
            return None
        img = Image.frombytes("RGB", (pix.width, pix.height), pix.samples)
        if img.width > 1200:
            img = img.resize((1200, round(img.height * 1200 / img.width)))
        dest.parent.mkdir(parents=True, exist_ok=True)
        img.save(dest, "WEBP", quality=75, method=6)
        return img.size


def convert(pdf: Path, fid: str, out: Path, model: str, chunk: int, figures: bool, key: str) -> tuple[list[dict], int, dict]:
    pages = page_count(pdf)
    blocks: list[dict] = []
    per_page: dict[int, int] = {}
    stats = {"calls": 0, "promptTokens": 0, "outputTokens": 0, "skippedPages": 0, "figures": 0}
    figs = Figures(pdf) if figures else None
    if figs and (out / fid).is_dir():
        for old in (out / fid).glob("fig-*.webp"):  # a re-run numbers the figures afresh
            old.unlink()
    with tempfile.TemporaryDirectory() as t:
        tmp = Path(t)
        todo = [(f, min(pages, f + chunk - 1)) for f in range(1, pages + 1, chunk)]
        while todo:
            first, last = todo.pop(0)
            # every answer is cached, so a run stopped by the daily quota resumes where it stopped
            cache = out / ".cache" / f"{fid}-{first}-{last}.json"
            try:
                if cache.exists():
                    data, usage = json.loads(cache.read_text()), {}
                else:
                    stats["calls"] += 1
                    data, usage = gemini(model, PROMPT.format(first=first, last=last), cut(pdf, first, last, tmp), key)
                    cache.parent.mkdir(parents=True, exist_ok=True)
                    cache.write_text(json.dumps(data, ensure_ascii=False))
            except TruncatedError as e:
                # too much text for one answer: the two halves go separately (a single page that still fails is skipped)
                if e.split and last > first:
                    mid = (first + last) // 2
                    todo[:0] = [(first, mid), (mid + 1, last)]
                    print(f"       pages {first}-{last}: {e}; splitting", flush=True)
                else:
                    stats["skippedPages"] += last - first + 1
                    print(f"       pages {first}-{last}: {e}; skipped", flush=True)
                continue
            stats["promptTokens"] += usage.get("promptTokenCount", 0)
            stats["outputTokens"] += usage.get("candidatesTokenCount", 0)
            items = data.get("blocks", []) if isinstance(data, dict) else data if isinstance(data, list) else []
            seen = set()
            for it in items:
                if not isinstance(it, dict):
                    continue
                kind = KIND.get(str(it.get("type", "")).lower())
                try:
                    page = int(it.get("page") or first)
                except (TypeError, ValueError):
                    page = first
                if not kind or not first <= page <= last:
                    continue
                seen.add(page)
                b: dict = {"t": kind}
                if kind == "h":
                    b["t"] = "h" + str(min(3, max(1, int(it.get("level") or 1))))
                    b["text"] = norm(str(it.get("text", "")))
                elif kind in ("p", "li"):
                    b["text"] = norm(str(it.get("text", "")))
                    mk = norm(str(it.get("marker", "")))[:8]
                    if kind == "li" and mk and mk not in ("-", "•", "·"):
                        b["marker"] = mk
                elif kind == "table":
                    rows = [[norm(str(c)) for c in r] for r in it.get("rows", []) if isinstance(r, list)]
                    rows = [r for r in rows if any(r)]
                    if not rows:
                        continue
                    b["rows"], b["head"] = rows, 1 if it.get("header") else 0
                elif kind == "img":
                    cap = norm(str(it.get("caption", "")))[:300]
                    if not figs:
                        if not cap:
                            continue
                        b = {"t": "caption", "text": cap}
                    else:
                        n = stats["figures"] + 1
                        size = figs.crop(page, it.get("box"), out / fid / f"fig-{n}.webp")
                        if not size:
                            if not cap:
                                continue
                            b = {"t": "caption", "text": cap}
                        else:
                            stats["figures"] = n
                            b.update(src=f"{fid}/fig-{n}.webp", w=size[0], h=size[1], alt=cap)
                if b["t"] not in ("table", "img") and not b.get("text"):
                    continue
                per_page[page] = per_page.get(page, 0) + 1
                blocks.append({"id": f"p{page}-{per_page[page]}", **b, "page": page})
            stats["skippedPages"] += (last - first + 1) - len(seen)
            print(f"       pages {first}-{last}: {len(items)} blocks", flush=True)
    return blocks, pages, stats


# ---------- quality ----------

def quality(blocks: list[dict], pages: int, skipped: int) -> dict:
    texts = [b.get("text", "") for b in blocks if b["t"] not in ("img", "table")]
    for b in blocks:
        if b["t"] == "table":
            texts.extend(c for r in b["rows"] for c in r)
    joined = "".join(texts)
    chars = len(re.sub(r"\s", "", joined))
    letters = sum(1 for ch in joined if ch.isalpha())
    bad = joined.count("�") + len(re.findall(r"[\x00-\x08\x0b\x0c\x0e-\x1f]", joined))
    text_pages = {b["page"] for b in blocks if b["t"] != "img" and (b.get("text") or b.get("rows"))}
    paras = [b for b in blocks if b["t"] in ("p", "li")]
    short = sum(1 for b in paras if len(b["text"].split()) < 3)
    words = sum(len(b["text"].split()) for b in paras)
    q = {
        "pagesWithText": round(len(text_pages) / max(pages, 1), 3),
        "letterShare": round(letters / max(chars, 1), 3),
        "shortShare": round(short / max(len(paras), 1), 3),
        "wordsPerPara": round(words / max(len(paras), 1), 1),
        "badChars": bad, "skippedPages": skipped, "blocks": len(blocks), "chars": chars,
    }
    if chars < 200 or q["pagesWithText"] < 0.3:
        verdict = "none"
    elif (q["pagesWithText"] >= 0.7 and q["letterShare"] >= 0.6 and bad <= chars * 0.002
          # prose must read as paragraphs, not a scatter of fragments; a book that is mostly tables (word lists,
          # answer keys) is judged by its letters only
          and (len(paras) < 10 or (q["shortShare"] <= 0.45 and q["wordsPerPara"] >= 6))):
        verdict = "ok"
    else:
        verdict = "poor"
    q["verdict"] = verdict
    return q


def toc_of(blocks: list[dict]) -> list[dict]:
    return [{"id": b["id"], "level": int(b["t"][1]), "text": b["text"][:160]} for b in blocks if b["t"] in ("h1", "h2", "h3")][:400]


def write_index(out: Path, index: Path, manual: dict) -> None:
    verdicts = {}
    for f in sorted(out.glob("*.json"), key=lambda p: int(p.stem) if p.stem.isdigit() else 0):
        if f.stem.isdigit():
            verdicts[f.stem] = manual.get(f.stem, json.loads(f.read_text()).get("quality", {}).get("verdict", "none"))
    for k, v in manual.items():
        verdicts.setdefault(k, v)
    write_index_map(index, verdicts)


def write_index_map(index: Path, verdicts: dict) -> None:
    lines = [
        "/* Generated by tools/reflow-books.py --index (docs/READER.md «Мәтін режимі»): which library books have a text-mode",
        "   version under /files/swr-text/<fileId>.json and how good it is. Only «ok» books offer the toggle. Do not edit by",
        "   hand: change tools/reflow-manual.json and re-run. */",
        "export const REFLOW: Record<string, 'ok' | 'poor' | 'none'> = {",
        *[f"  '{k}': '{v}'," for k, v in verdicts.items()],
        "};",
    ]
    index.write_text("\n".join(lines) + "\n")
    print(f"index: {index} ({sum(1 for v in verdicts.values() if v == 'ok')} ok of {len(verdicts)})")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("files", nargs="*")
    ap.add_argument("--src", default=os.path.expanduser("~/my-new_project/backend/telegram-media"))
    ap.add_argument("--out", default=os.path.expanduser("~/my-new_project/backend/telegram-media-text"))
    ap.add_argument("--model", default="gemini-3-flash-preview")
    ap.add_argument("--chunk", type=int, default=20, help="pages per request (10-40; the free tier allows ~20 requests a day per model)")
    ap.add_argument("--figures", action="store_true", help="save the book's pictures as WebP files (their real image boxes; PyMuPDF + Pillow)")
    ap.add_argument("--index", help="write the verdict map (frontend/src/features/reader/reflow-index.ts)")
    a = ap.parse_args()
    out = Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    manual = json.loads(MANUAL.read_text()) if MANUAL.exists() else {}
    key = api_key() if a.files else ""
    report = out / "reflow-report.tsv"
    if not report.exists():
        report.write_text("file\tfileId\tpages\tseconds\tjson_bytes\tfigures\tfigure_bytes\tcalls\tprompt_tokens\toutput_tokens\tverdict\tquality\n")
    for name in a.files:
        pdf = Path(name) if os.path.isabs(name) else Path(a.src) / name
        fid = file_id(pdf.name)
        if not fid:
            print(f"skip   {pdf.name}: no numeric id prefix", file=sys.stderr)
            continue
        print(f"book   {pdf.name}", flush=True)
        start = time.time()
        try:
            blocks, pages, stats = convert(pdf, fid, out, a.model, max(1, min(40, a.chunk)), a.figures, key)
        except QuotaError as e:  # the rest of the batch would fail the same way
            print(f"stop   {e}", file=sys.stderr)
            break
        except Exception as e:  # one bad book must not stop the batch
            print(f"failed {pdf.name}: {e}", file=sys.stderr)
            continue
        q = quality(blocks, pages, stats["skippedPages"])
        if fid in manual:
            q["manual"] = q["verdict"] = manual[fid]
        sample = "".join(b.get("text", "") for b in blocks[:400])
        cyr, lat = len(re.findall(r"[Ѐ-ӿ]", sample)), len(re.findall(r"[A-Za-z]", sample))
        data = {"v": 1, "fileId": fid, "name": pdf.name, "pages": pages, "lang": "ru" if cyr > lat else "en", "tool": a.model,
                "quality": q, "toc": toc_of(blocks), "blocks": blocks}
        dest = out / f"{fid}.json"
        dest.write_text(json.dumps(data, ensure_ascii=False, separators=(",", ":")))
        secs = time.time() - start
        figs = list((out / fid).glob("*.webp")) if (out / fid).exists() else []
        fig_bytes = sum(f.stat().st_size for f in figs)
        with report.open("a") as r:
            r.write(f"{pdf.name}\t{fid}\t{pages}\t{secs:.1f}\t{dest.stat().st_size}\t{len(figs)}\t{fig_bytes}\t{stats['calls']}\t"
                    f"{stats['promptTokens']}\t{stats['outputTokens']}\t{q['verdict']}\t{json.dumps(q)}\n")
        print(f"{q['verdict']:5}  {pdf.name}: {pages} pages, {len(blocks)} blocks, {secs:.1f}s, {dest.stat().st_size} B json, {len(figs)} figures")
    if a.index:
        write_index(out, Path(a.index), manual)
    return 0


if __name__ == "__main__":
    sys.exit(main())
