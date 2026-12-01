#!/usr/bin/env python3
"""Inventory of the library PDFs for text mode: pages, text-layer density, language. No AI, no network.

    flock /tmp/claude-1000/heavy.lock python3 -I tools/booktext-inventory.py [--src DIR] [--catalog frontend/src/lib/data/files-swr.ts] > inventory.tsv

One book at a time (PyMuPDF text extraction, a few MB of memory). Columns: id, file, MB, pages, textPages (pages with
>=80 chars), chars/page, cyr share, lang, class (text | partial | scan | empty), hosted (in the catalogue's `paths`).
"""
import argparse, os, re, sys
from pathlib import Path
import fitz


def hosted_ids(catalog: Path) -> set[str]:
    ids = set()
    for m in re.finditer(r"paths: '((?:[^'\\]|\\.)*)'", catalog.read_text()):
        for p in m.group(1).split("|"):
            if p.lower().endswith(".pdf") and (mm := re.match(r"(\d+)_", p)):
                ids.add(mm.group(1))
    return ids


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--src", default=os.path.expanduser("~/my-new_project/backend/telegram-media"))
    ap.add_argument("--catalog", default="frontend/src/lib/data/files-swr.ts")
    a = ap.parse_args()
    hosted = hosted_ids(Path(a.catalog))
    print("id\tfile\tMB\tpages\ttextPages\tcharsPerPage\tcyrShare\tlang\tclass\thosted")
    files = sorted((p for p in Path(a.src).iterdir() if p.suffix.lower() == ".pdf"), key=lambda p: int((re.match(r"(\d+)_", p.name) or [0, 0])[1]))
    for p in files:
        m = re.match(r"(\d+)_", p.name)
        if not m:
            continue
        try:
            doc = fitz.open(p)
            n = doc.page_count
            texts = [pg.get_text("text") for pg in doc] if n <= 1500 else []
            doc.close()
        except Exception as e:  # noqa: BLE001
            print(f"{m[1]}\t{p.name}\t{p.stat().st_size/1e6:.1f}\t0\t0\t0\t0\t-\terror:{type(e).__name__}\t{m[1] in hosted}")
            continue
        chars = [len(re.sub(r"\s", "", t)) for t in texts]
        tp = sum(1 for c in chars if c >= 80)
        allt = "".join(texts)
        cyr = len(re.findall(r"[Ѐ-ӿ]", allt)); lat = len(re.findall(r"[A-Za-z]", allt))
        share = cyr / max(cyr + lat, 1)
        lang = "-" if cyr + lat < 50 else "ru/kk" if share > 0.5 else "mixed" if share > 0.1 else "en"
        r = tp / max(n, 1)
        cls = "empty" if not texts or sum(chars) < 200 else "text" if r >= 0.8 else "partial" if r >= 0.3 else "scan"
        print(f"{m[1]}\t{p.name}\t{p.stat().st_size/1e6:.1f}\t{n}\t{tp}\t{sum(chars)/max(n,1):.0f}\t{share:.2f}\t{lang}\t{cls}\t{m[1] in hosted}", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
