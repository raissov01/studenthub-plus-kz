#!/usr/bin/env python3
"""Schema check of text-mode JSON files against what the reader needs (frontend TextView.tsx ReflowDoc / RBlock).

    python3 tools/validate-reflow.py OUT/148.json ...      # exit 1 when any file is invalid
"""
import json
import re
import sys

KINDS = {"h1", "h2", "h3", "p", "li", "table", "img", "caption", "code"}


def check(d: dict, fname: str = "") -> list[str]:
    err = []
    if d.get("v") != 1:
        err.append("v != 1")
    if not re.fullmatch(r"\d{1,12}", str(d.get("fileId", ""))):
        err.append("bad fileId")
    elif fname and not fname.endswith(f"{d['fileId']}.json"):
        err.append("fileId does not match the file name")
    pages = d.get("pages")
    if not isinstance(pages, int) or pages < 1:
        err.append("bad pages")
    blocks = d.get("blocks")
    if not isinstance(blocks, list) or not blocks:
        return err + ["no blocks"]
    ids, last = set(), 0
    for b in blocks:
        i = b.get("id")
        if not isinstance(i, str) or not re.fullmatch(r"p\d+-\d+", i) or i in ids:
            err.append(f"bad or duplicate id {i}")
        ids.add(i)
        if b.get("t") not in KINDS:
            err.append(f"{i}: kind {b.get('t')}")
        pg = b.get("page")
        if not isinstance(pg, int) or not 1 <= pg <= (pages or 0):
            err.append(f"{i}: page {pg}")
        elif pg < last:
            err.append(f"{i}: page order")
        else:
            last = pg
        if b.get("t") in ("h1", "h2", "h3", "p", "li", "caption", "code") and not (isinstance(b.get("text"), str) and b["text"].strip()):
            err.append(f"{i}: empty text")
        if b.get("t") == "table" and not (isinstance(b.get("rows"), list) and b["rows"]):
            err.append(f"{i}: empty table")
    for t in d.get("toc", []):
        if t.get("id") not in ids:
            err.append(f"toc id {t.get('id')} not in blocks")
    if d.get("quality", {}).get("verdict") not in ("ok", "poor", "none"):
        err.append("verdict")
    return err[:20]


if __name__ == "__main__":
    bad = 0
    for f in sys.argv[1:]:
        e = check(json.load(open(f)), f)
        print(("FAIL " if e else "ok   ") + f + ("" if not e else ": " + "; ".join(e)))
        bad += bool(e)
    sys.exit(1 if bad else 0)
