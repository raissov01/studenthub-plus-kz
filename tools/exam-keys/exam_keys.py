#!/usr/bin/env python3
"""Exam simulator content from scanned books: page images -> questions + answer keys -> exam-bundle/1 JSON.

Run on the laptop, never on the server. The output is the books' own content (passages, questions, keys): the
repository is PUBLIC, so the work directory lives outside it (default ~/siva-exam-content/<book>) and the bundles are
uploaded through the admin API (POST /api/admin/exam/imports, docs/exam-sim.md «Content import»). Nothing it writes
belongs in git.

    export OPENAI_API_KEY=...            # from the environment only; never written anywhere
    T=tools/exam-keys/exam_keys.py
    python3 $T pages   BOOK.pdf --book c16                   # 1. render pages (PNG + text layer), free
    python3 $T extract --book c16 [--pages 17-29,122-129]     # 2. one vision call per page, cached per page
    python3 $T solve   --book c16 --exam sat                  # 3. (SAT, or any item without a printed key) the model answers
    python3 $T assemble --book c16 --exam ielts_academic --title "Cambridge IELTS 16 Academic" \\
        --rights "Licence: <what covers it>"                  # 4. bundles/<slug>-test<N>-<section>.json + keys.csv + report.md
    python3 $T cost    --book c16                             # tokens (and money with EXAM_KEYS_PRICE=in,out per 1M)

Stages are separate and resumable: every model answer is cached under <work>/pages/<n>.json and
<work>/solve/<test>-<section>-<n>.json; a rerun only asks for what is missing (--force asks again).

Keys and where they come from (keys.csv column `source`, and on every item of a bundle):
  * official — read from the answer key printed in the book (page kind answer_key / sat_answer_key);
  * model    — no printed key: the model solved the question (`solve`). These are UNVERIFIED. In a bundle such an item
    carries qa_flags ["other"] with the reason "key_source: model (unverified, <model>)" and source_ref ends with
    "· key: model", so it imports as `flagged` and cannot be published before a human key check (exam_publish_guard).
    A model key is never presented as official.
Items whose text the model marked noisy get qa_flags ["ocr_noise"]; a question without any key is left out of the
bundle and listed in report.md.

Models (Responses API with a JSON schema): EXAM_KEYS_MODEL (default gpt-5.4-mini) reads pages, EXAM_KEYS_SOLVE_MODEL
(default gpt-5.4) solves. Requests run in parallel (--jobs, default 4) with back-off on 429/5xx.
"""
from __future__ import annotations

import argparse
import base64
import concurrent.futures as cf
import csv
import json
import os
import re
import sys
import time
from pathlib import Path

ROOT = Path(os.environ.get("EXAM_KEYS_HOME", Path.home() / "siva-exam-content"))
EXTRACT_MODEL = os.environ.get("EXAM_KEYS_MODEL", "gpt-5.4-mini")
SOLVE_MODEL = os.environ.get("EXAM_KEYS_SOLVE_MODEL", "gpt-5.4")

# ---------------------------------------------------------------------------------------------------------------
# schema of one page

PAGE_KINDS = ["cover", "front_matter", "listening_questions", "reading_passage", "reading_questions", "writing",
              "speaking", "audioscript", "answer_key", "sample_answers", "sat_rw", "sat_math", "sat_answer_key",
              "sat_explanations", "other"]
SECTIONS = ["listening", "reading", "writing", "speaking", "rw", "math", "none"]
TYPES = ["mcq", "mcq_multi", "tfng", "ynng", "gap", "gap_choice", "match", "spr", "essay", "other"]


def _obj(props: dict) -> dict:
    return {"type": "object", "additionalProperties": False, "properties": props, "required": list(props)}


def _nullable(t: dict) -> dict:
    return {"anyOf": [t, {"type": "null"}]}


OPTION = _obj({"id": {"type": "string"}, "text": {"type": "string"}})
PAGE_SCHEMA = _obj({
    "page_kind": {"type": "string", "enum": PAGE_KINDS},
    "test_no": _nullable({"type": "integer"}),
    "section": {"type": "string", "enum": SECTIONS},
    "module_no": _nullable({"type": "integer"}),
    "text_quality": {"type": "string", "enum": ["clean", "noisy", "unreadable"]},
    "passages": {"type": "array", "items": _obj({
        "passage_no": _nullable({"type": "integer"}),
        "title": {"type": "string"},
        "html": {"type": "string"},
    })},
    "groups": {"type": "array", "items": _obj({
        "first": {"type": "integer"},
        "last": {"type": "integer"},
        "type": {"type": "string", "enum": TYPES},
        "instructions": {"type": "string"},
        "shared_options": {"type": "array", "items": OPTION},
        "needs_figure": {"type": "boolean"},
        "items": {"type": "array", "items": _obj({
            "number": {"type": "integer"},
            "stem": {"type": "string"},
            "options": {"type": "array", "items": OPTION},
        })},
    })},
    "key_entries": {"type": "array", "items": _obj({
        "test_no": _nullable({"type": "integer"}),
        "section": {"type": "string", "enum": SECTIONS},
        "module_no": _nullable({"type": "integer"}),
        "first": {"type": "integer"},
        "last": {"type": "integer"},
        "answers": {"type": "array", "items": {"type": "string"}},
        "any_order": {"type": "boolean"},
    })},
})

EXTRACT_PROMPT = """You transcribe one page of an exam-preparation book (IELTS Academic or Digital SAT) into JSON.
The owner of this content holds a licence to use it; transcribe it faithfully and completely, do not summarise.

- page_kind: what the page is. Answer-key pages of IELTS books are "answer_key" (they list Listening and Reading answers
  per test); SAT score/answer pages are "sat_answer_key". test_no: the practice test number the page belongs to
  (Test 1..4; for SAT the practice test number if printed, else null). section: listening / reading / writing /
  speaking for IELTS, rw / math for SAT, none otherwise. module_no: SAT module number (1 or 2) if printed.
- text_quality: noisy if parts of the scan are hard to read (then still transcribe your best reading).
- passages: reading passages on this page (or the part of a passage that is on this page). passage_no = Reading Passage
  number (1-3) as printed, else null. Digital SAT Reading and Writing: do NOT use passages; put each question's
  short text into that item's stem, before the question. html = the passage as simple HTML: <h3> for its title/subtitle, <p> per paragraph; a
  lettered paragraph starts with <p><strong>A</strong> ... . Keep the exact wording, spelling and punctuation. Footnotes as <p><em>.
- groups: every question group whose questions are on this page ("Questions 1-5 ..."). first/last = question numbers.
  type: tfng (TRUE/FALSE/NOT GIVEN), ynng (YES/NO/NOT GIVEN), mcq (choose one letter), mcq_multi ("choose TWO/THREE
  letters" - list every option once, items = one entry per question number with the same stem), gap (write words or
  numbers: sentence/note/table/summary/flow-chart/diagram-label completion from the text), gap_choice (complete with a
  letter from a box of words), match (match to a list: paragraphs A-H, people, features, headings i-x), spr (SAT
  student-produced response), essay (writing task), other. instructions = the group's instructions verbatim (including
  "Write NO MORE THAN TWO WORDS ..."). shared_options = the list/box of choices for match/gap_choice/headings, as
  {"id","text"} (id = the printed letter or roman numeral). For notes/tables/summaries put the context into each item's
  stem: the sentence or line with the gap shown as "____". items: number, stem (question text; math as $LaTeX$),
  options (A-D etc. for mcq; empty otherwise). needs_figure = true if the question depends on a picture, map, chart or
  diagram that text cannot carry.
- key_entries: only on answer-key pages: one entry per printed answer line. first/last = question number(s) (24-25 for
  "24&25 IN EITHER ORDER" with any_order=true). answers = every accepted answer, expanded: "(the) river" -> ["the
  river","river"], "39/thirty-nine" -> ["39","thirty-nine"], letters as printed ("B"), TRUE / FALSE / NOT GIVEN as
  words; for any_order give the letters (["B","D"]).
Leave arrays empty when the page has none of that content."""

SOLVE_PROMPT = """You are an expert {exam} tutor. Answer the question below exactly as the test expects. The page
images it comes from are attached (use them for figures, tables and the passage). Reply with JSON: answers = the
answer(s) (a single option letter for multiple choice; for a student-produced response the numeric answer and its
equivalent forms, e.g. ["3/4", ".75", "0.75"]; for TRUE/FALSE/NOT GIVEN the word(s)), confidence = high|medium|low,
why = one or two sentences."""

SOLVE_SCHEMA = _obj({"answers": {"type": "array", "items": {"type": "string"}},
                     "confidence": {"type": "string", "enum": ["high", "medium", "low"]},
                     "why": {"type": "string"}})

# ---------------------------------------------------------------------------------------------------------------
# helpers


def work_dir(book: str) -> Path:
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,40}", book):
        sys.exit("--book: lowercase letters, digits and '-' only")
    return ROOT / book


def parse_pages(spec: str | None, n: int) -> list[int]:
    if not spec:
        return list(range(1, n + 1))
    out: list[int] = []
    for part in spec.split(","):
        a, _, b = part.partition("-")
        out += list(range(int(a), int(b or a) + 1))
    return [p for p in out if 1 <= p <= n]


def client():
    if not os.environ.get("OPENAI_API_KEY", "").strip():
        sys.exit("OPENAI_API_KEY is not set (export it from your env file; it is never written anywhere)")
    from openai import OpenAI
    return OpenAI(max_retries=0, timeout=300)


def call(cl, model: str, content: list, schema: dict, name: str, effort: str) -> tuple[dict, dict]:
    """one Responses API call with a strict JSON schema; retries 429/5xx/timeouts with back-off"""
    args = dict(model=model, input=[{"role": "user", "content": content}],
                text={"format": {"type": "json_schema", "name": name, "schema": schema, "strict": True}})
    if model.startswith(("gpt-5", "gpt-6", "o")):
        args["reasoning"] = {"effort": effort}
    delay = 5.0
    for attempt in range(6):
        try:
            r = cl.responses.create(**args)
            if r.status != "completed":
                raise RuntimeError(f"status {r.status}: {getattr(r, 'incomplete_details', None)}")
            u = r.usage
            usage = {"model": model, "in": u.input_tokens, "out": u.output_tokens,
                     "cached": getattr(getattr(u, "input_tokens_details", None), "cached_tokens", 0) or 0,
                     "reasoning": getattr(getattr(u, "output_tokens_details", None), "reasoning_tokens", 0) or 0}
            return json.loads(r.output_text), usage
        except Exception as e:  # noqa: BLE001 - the SDK raises many kinds; only transient ones are retried
            code = getattr(e, "status_code", None)
            transient = code in (408, 409, 429) or (code or 0) >= 500 or code is None and "timed out" in str(e).lower()
            if not transient or attempt == 5:
                raise
            time.sleep(delay)
            delay = min(delay * 2, 120)
    raise RuntimeError("unreachable")


def img_part(path: Path) -> dict:
    return {"type": "input_image", "image_url": "data:image/png;base64," + base64.b64encode(path.read_bytes()).decode()}


def load_pages(w: Path) -> dict[int, dict]:
    out = {}
    for f in sorted((w / "pages").glob("*.json")):
        out[int(f.stem)] = json.loads(f.read_text())
    return out

# ---------------------------------------------------------------------------------------------------------------
# 1. pages


def cmd_pages(a) -> None:
    import fitz  # PyMuPDF
    w = work_dir(a.book)
    (w / "img").mkdir(parents=True, exist_ok=True)
    doc = fitz.open(a.pdf)
    meta = {"pdf": str(Path(a.pdf).resolve()), "pages": doc.page_count, "dpi": a.dpi}
    for i, page in enumerate(doc, 1):
        png = w / "img" / f"{i:04d}.png"
        if not png.exists():
            page.get_pixmap(dpi=a.dpi, colorspace=fitz.csGRAY).save(png)
        txt = w / "img" / f"{i:04d}.txt"
        if not txt.exists():
            txt.write_text(page.get_text("text"))
    (w / "book.json").write_text(json.dumps(meta, indent=1))
    print(f"{doc.page_count} pages -> {w / 'img'}")

# ---------------------------------------------------------------------------------------------------------------
# 2. extract


def cmd_extract(a) -> None:
    w = work_dir(a.book)
    meta = json.loads((w / "book.json").read_text())
    (w / "pages").mkdir(exist_ok=True)
    todo = [p for p in parse_pages(a.pages, meta["pages"]) if a.force or not (w / "pages" / f"{p:04d}.json").exists()]
    if not todo:
        print("nothing to do")
        return
    cl = client()

    def one(p: int) -> str:
        content = [{"type": "input_text", "text": EXTRACT_PROMPT}]
        layer = (w / "img" / f"{p:04d}.txt").read_text().strip()
        if len(layer) > 200:  # a real text layer helps with spelling; the image stays the authority
            content.append({"type": "input_text", "text": "Text layer of the PDF (may be noisy):\n" + layer[:20000]})
        content.append(img_part(w / "img" / f"{p:04d}.png"))
        data, usage = call(cl, a.model, content, PAGE_SCHEMA, "page", a.effort)
        data["_usage"] = usage
        (w / "pages" / f"{p:04d}.json").write_text(json.dumps(data, ensure_ascii=False, indent=1))
        return f"p{p}: {data['page_kind']} t{data['test_no']} {data['section']} " \
               f"groups={len(data['groups'])} keys={len(data['key_entries'])} in={usage['in']} out={usage['out']}"

    with cf.ThreadPoolExecutor(a.jobs) as ex:
        futs = {ex.submit(one, p): p for p in todo}
        for f in cf.as_completed(futs):
            try:
                print(f.result(), flush=True)
            except Exception as e:  # noqa: BLE001
                print(f"p{futs[f]}: FAILED {type(e).__name__}: {str(e)[:300]}", flush=True)

# ---------------------------------------------------------------------------------------------------------------
# model of the book: questions per (test, section), keys per (test, section, number)


def collect(w: Path):
    pages = load_pages(w)
    passages: dict[tuple, list[tuple[int, dict]]] = {}
    questions: dict[tuple, dict[int, dict]] = {}
    keys: dict[tuple, dict] = {}
    last_test = None
    for p in sorted(pages):
        d = pages[p]
        t = d["test_no"] if d["test_no"] is not None else last_test
        last_test = t
        sec = d["section"]
        if d["page_kind"] == "reading_passage" and sec == "reading":
            for ps in d["passages"]:
                passages.setdefault((t, sec, d["module_no"]), []).append([p, "", ps])
        for g in d["groups"]:
            for it in g["items"]:
                q = questions.setdefault((t, sec, d["module_no"]), {})
                q.setdefault(it["number"], {"item": it, "group": g, "page": p, "quality": d["text_quality"]})
        for k in d["key_entries"]:
            kt = k["test_no"] if k["test_no"] is not None else t
            for n in range(k["first"], k["last"] + 1):
                keys[(kt, k["section"], k["module_no"], n)] = {"answers": k["answers"], "any_order": k["any_order"],
                                                               "first": k["first"], "last": k["last"],
                                                               "source": "official", "page": p}
    # Passages: printed passage numbers and page headers are read unreliably, so the order decides. Within a test,
    # a segment with a real title starts the next passage (Reading Passage 1, 2, 3), an untitled one continues the
    # previous; segments after the page of the test's last question are not reading (audioscripts read as passages).
    for k, lst in passages.items():
        qs = questions.get(k, {})
        last_q = max((q["page"] for q in qs.values()), default=0)
        out, n = [], 0
        for seg in lst:
            p, _, ps = seg
            if p > last_q:
                continue
            title = ps["title"].strip()
            if title and not re.match(r"(?i)^(test|reading|part|passage)\b", title) or n == 0:
                n += 1
            seg[1] = f"p{n}"
            out.append(tuple(seg))
        passages[k] = out
    return pages, passages, questions, keys


def solved_keys(w: Path) -> dict[tuple, dict]:
    out = {}
    for f in (w / "solve").glob("*.json") if (w / "solve").exists() else []:
        d = json.loads(f.read_text())
        out[tuple(d["at"])] = {"answers": d["answers"], "any_order": False, "source": "model", "model": d["_usage"]["model"],
                               "confidence": d["confidence"], "why": d["why"]}
    return out

# ---------------------------------------------------------------------------------------------------------------
# 3. solve (questions with no printed key)


def cmd_solve(a) -> None:
    w = work_dir(a.book)
    pages, passages, questions, keys = collect(w)
    # --check N: solve N questions that HAVE a printed key, into solve-check/ (never used as keys), to measure how
    # often the model agrees with the book before trusting it where there is no key
    out_dir = w / ("solve-check" if a.check else "solve")
    out_dir.mkdir(exist_ok=True)
    todo = []
    for (t, sec, mod), qs in sorted(questions.items(), key=lambda x: tuple(str(v) for v in x[0])):
        if sec not in ("reading", "rw", "math"):
            continue
        for n, q in sorted(qs.items()):
            at = [t, sec, mod, n]
            if q["group"]["type"] in ("essay", "other") or ((t, sec, mod, n) in keys) != bool(a.check):
                continue
            f = out_dir / f"{t}-{sec}-{mod}-{n}.json"
            if a.force or not f.exists():
                todo.append((at, q, f))
    if a.check:
        todo = todo[: a.check]
    if not todo:
        print("nothing to solve")
        return
    cl = client()
    exam = "Digital SAT" if a.exam == "sat" else "IELTS Academic"

    def one(job) -> str:
        at, q, f = job
        g, it = q["group"], q["item"]
        text = f"Instructions: {g['instructions']}\nQuestion {it['number']}: {it['stem']}\n"
        if it["options"]:
            text += "Options:\n" + "\n".join(f"{o['id']}) {o['text']}" for o in it["options"]) + "\n"
        if g["shared_options"]:
            text += "Choices:\n" + "\n".join(f"{o['id']}) {o['text']}" for o in g["shared_options"]) + "\n"
        imgs = [q["page"]]
        # the passage pages of the same test/section (reading), at most 4 images
        for p, _, _ in passages.get((at[0], at[1], at[2]), []):
            if p not in imgs:
                imgs.append(p)
        content = [{"type": "input_text", "text": SOLVE_PROMPT.format(exam=exam) + "\n\n" + text}]
        content += [img_part(w / "img" / f"{p:04d}.png") for p in imgs[:4]]
        data, usage = call(cl, a.model, content, SOLVE_SCHEMA, "answer", a.effort)
        data["_usage"], data["at"] = usage, at
        f.write_text(json.dumps(data, ensure_ascii=False, indent=1))
        return f"{at}: {data['answers']} ({data['confidence']}) in={usage['in']} out={usage['out']}"

    with cf.ThreadPoolExecutor(a.jobs) as ex:
        for r in ex.map(lambda j: _safe(one, j), todo):
            print(r, flush=True)


def _safe(fn, job):
    try:
        return fn(job)
    except Exception as e:  # noqa: BLE001
        return f"{job[0]}: FAILED {type(e).__name__}: {str(e)[:300]}"

# ---------------------------------------------------------------------------------------------------------------
# 4. assemble -> exam-bundle/1


ROMAN = ["i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x", "xi", "xii", "xiii", "xiv", "xv"]


def option_ids(opts: list[dict]) -> tuple[list[dict], dict[str, str]]:
    """bundle option ids are single capital letters: roman numerals (headings) become A, B, ... and keep the
    numeral in the text"""
    out, remap = [], {}
    for i, o in enumerate(opts):
        oid = o["id"].strip().rstrip(".)")
        if re.fullmatch(r"[A-Z]", oid):
            out.append({"id": oid, "text": o["text"].strip() or oid})
            remap[oid] = oid
        else:
            nid = chr(ord("A") + i)
            out.append({"id": nid, "text": f"{oid}. {o['text'].strip()}"})
            remap[oid.lower()] = nid
    return out, remap


def letter_options(instructions: str) -> list[dict]:
    """«Which paragraph contains …? Write the correct letter, A–H»: the choices are the letters themselves"""
    m = re.search(r"\b([A-Z])\s*[–—-]\s*([A-Z])\b", instructions)
    if not m or not (0 < ord(m.group(2)) - ord(m.group(1)) < 15):
        return []
    word = "Section" if re.search(r"(?i)\bsections?\b", instructions) else "Paragraph"
    return [{"id": chr(c), "text": f"{word} {chr(c)}"} for c in range(ord(m.group(1)), ord(m.group(2)) + 1)]


def norm_choice(a: str, remap: dict[str, str]) -> str:
    a = a.strip().rstrip(".)")
    return remap.get(a, remap.get(a.lower(), a.upper()))


def build_item(n: int, q: dict, key: dict | None, span: int) -> tuple[dict | None, str]:
    g, it = q["group"], q["item"]
    typ = g["type"]
    item: dict = {"number": n, "type": typ, "stem": it["stem"].strip(), "key_checked": False,
                  "source_ref": f"p.{q['page']}", "source_page": str(q["page"])}
    if span > 1:
        item["number_span"] = span
    flags, reasons = [], {}
    if q["quality"] != "clean":
        flags.append("ocr_noise")
        reasons["ocr_noise"] = f"page text read as {q['quality']}"
    if g["needs_figure"]:
        flags.append("needs_figure")
        reasons["needs_figure"] = "the question depends on a figure that is not imported yet"
    if key is None:
        return None, "no key"
    ans = [x for x in key["answers"] if x.strip()]
    if not ans:
        return None, "empty key"
    up = {x.strip().upper() for x in ans}
    if typ in ("tfng", "ynng"):  # the page reader mixes the two up; the printed key decides
        typ = item["type"] = "ynng" if up & {"YES", "NO", "Y", "N"} else "tfng"
    if typ in ("mcq", "mcq_multi"):
        opts, remap = option_ids(it["options"] or g["shared_options"])
        item["data"] = {"options": opts}
        if typ == "mcq_multi":
            item["data"]["choose_n"] = len(ans)
            item["key"] = {"answers": sorted({norm_choice(x, remap) for x in ans})}
        else:
            item["key"] = {"answer": norm_choice(ans[0], remap)}
    elif typ in ("tfng", "ynng"):
        v = ans[0].strip().upper()
        item["key"] = {"answer": {"T": "TRUE", "F": "FALSE", "NG": "NOT GIVEN", "Y": "YES", "N": "NO"}.get(v, v)}
    elif typ in ("match", "gap_choice"):
        own = it["options"]
        opts, remap = option_ids(own or g["shared_options"] or letter_options(g["instructions"]))
        if own:
            item["data"] = {"options": opts}
        item["key"] = {"answer": norm_choice(ans[0], remap)}
    elif typ in ("gap", "spr"):
        item["key"] = {"accept": ans}
    else:
        return None, f"type {typ} not imported"
    if key["source"] == "model":
        flags.append("other")
        reasons["other"] = f"key_source: model (unverified, {key['model']}, confidence {key['confidence']}): {key['why']}"[:1000]
        item["source_ref"] += " · key: model"
    else:
        item["source_ref"] += f" · key: official p.{key['page']}"
    if flags:
        item["qa_flags"] = flags
        item["qa_reasons"] = reasons
    return item, ""


SECTION_META = {
    "ielts_academic": {"reading": ("Reading", 3600)},
    "sat": {"rw": ("Reading and Writing", 1920), "math": ("Math", 2100)},
}


def cmd_assemble(a) -> None:
    w = work_dir(a.book)
    pages, passages, questions, keys = collect(w)
    model_keys = solved_keys(w)
    (w / "bundles").mkdir(exist_ok=True)
    report = [f"# {a.title}", "", f"pages read: {len(pages)}", ""]
    rows = []
    for (t, sec, mod, n), k in sorted(keys.items(), key=lambda x: tuple(str(v) for v in x[0])):
        rows.append([t, sec, mod or "", n, " | ".join(k["answers"]), "official", f"p.{k['page']}", ""])
    for (t, sec, mod, n), k in sorted(model_keys.items(), key=lambda x: tuple(str(v) for v in x[0])):
        if (t, sec, mod, n) not in keys:
            rows.append([t, sec, mod or "", n, " | ".join(k["answers"]), "model", k["model"], k["confidence"]])
    with open(w / "keys.csv", "w", newline="") as f:
        csv.writer(f).writerows([["test", "section", "module", "number", "answers", "source", "where", "confidence"]] + rows)

    for (t, sec, mod), qs in sorted(questions.items(), key=lambda x: tuple(str(v) for v in x[0])):
        meta = SECTION_META.get(a.exam, {}).get(sec)
        if not meta or t is None:
            continue
        title, dur = meta
        stims, refs = [], {}
        for p, ref, ps in passages.get((t, sec, mod), []):
            html = _html(ps["html"])
            if ref in refs:
                refs[ref]["body_html"] += "\n" + html
            else:
                refs[ref] = {"ref": ref, "kind": "passage", "title": ps["title"][:200], "body_html": html}
                stims.append(refs[ref])
        groups, skipped, flagged = [], [], 0
        nums = sorted(qs)
        i = 0
        cur_group, cur_g = None, None
        expected = nums[0] if nums else 1
        while i < len(nums):
            n = nums[i]
            q = qs[n]
            span = 1
            key = keys.get((t, sec, mod, n)) or model_keys.get((t, sec, mod, n))
            if q["group"]["type"] == "mcq_multi" and key:
                span = max(1, min(3, key.get("last", n) - key.get("first", n) + 1)) if key["source"] == "official" else 1
            item, why = build_item(n, q, key, span)
            if item is None or n != expected:
                # a gap in the numbering breaks the module's contiguous numbering: stop at the first hole
                skipped.append(f"{n}: {why or f'expected {expected}'}")
                if n != expected:
                    break
                i += 1
                expected = n + 1
                continue
            if q["group"] is not cur_g:
                cur_g = q["group"]
                passage = _passage_for(cur_g, q["page"], passages.get((t, sec, mod), []))
                cur_group = {"layout": "split" if passage else "single", "instructions": cur_g["instructions"][:2000],
                             "items": []}
                if passage:
                    cur_group["stimulus"] = passage
                shared = cur_g["shared_options"] or letter_options(cur_g["instructions"])
                if cur_g["type"] in ("match", "gap_choice") and shared and not q["item"]["options"]:
                    cur_group["shared_options"], _ = option_ids(shared)
                groups.append(cur_group)
            cur_group["items"].append(item)
            flagged += bool(item.get("qa_flags"))
            expected = n + span
            i += 1
            while i < len(nums) and nums[i] < expected:
                i += 1
        if not groups:
            report.append(f"- test {t} {sec}: no importable questions ({len(qs)} read)")
            continue
        slug = f"{a.slug or a.book}-t{t}-{sec}{'-m' + str(mod) if mod else ''}"[:63]
        bundle = {"format": "exam-bundle/1", "exam": a.exam,
                  "form": {"slug": slug, "title": f"{a.title} · Test {t} · {title}"[:200], "kind": "section",
                           "source": "licensed", "rights_note": a.rights},
                  "sections": [{"kind": sec, "title": title,
                                "modules": [{"stage": 1, "variant": "base", "duration_sec": dur,
                                             "stimuli": [s for s in stims if any(g.get("stimulus") == s["ref"] for g in groups)],
                                             "groups": groups}]}]}
        out = w / "bundles" / f"{slug}.json"
        out.write_text(json.dumps(bundle, ensure_ascii=False, indent=1))
        n_items = sum(len(g["items"]) for g in groups)
        report.append(f"- {out.name}: {n_items} items ({flagged} flagged), questions read {len(qs)}"
                      + (f"; left out: {', '.join(skipped)}" if skipped else ""))
    off = sum(1 for r in rows if r[5] == "official")
    report += ["", f"keys: {off} official, {len(rows) - off} model (unverified)", "", "keys.csv has every key with its source."]
    (w / "report.md").write_text("\n".join(report) + "\n")
    print("\n".join(report))


def _html(h: str) -> str:
    """the importer keeps p h3 em strong ul ol li table … only (backend/internal/exam/sanitize.go): <b>/<i> become
    <strong>/<em>, so a paragraph letter is not lost"""
    h = re.sub(r"<(/?)b>", r"<\1strong>", h)
    return re.sub(r"<(/?)i>", r"<\1em>", h)


def _passage_for(g: dict, page: int, plist: list[tuple[int, str, dict]]) -> str | None:
    """the passage a question group reads: the last passage printed on or before the group's page (IELTS prints
    each passage before its questions)"""
    best = None
    for p, ref, _ in plist:
        if p <= page:
            best = ref
    return best

# ---------------------------------------------------------------------------------------------------------------
# cost


def cmd_cost(a) -> None:
    w = work_dir(a.book)
    tot: dict[str, dict] = {}
    n_pages = 0
    for kind, files in (("extract", (w / "pages").glob("*.json")), ("solve", (w / "solve").glob("*.json")),
                        ("solve-check", (w / "solve-check").glob("*.json"))):
        for f in files:
            u = json.loads(f.read_text()).get("_usage")
            if not u:
                continue
            n_pages += kind == "extract"
            s = tot.setdefault(f"{kind} {u['model']}", {"calls": 0, "in": 0, "out": 0, "reasoning": 0, "cached": 0})
            s["calls"] += 1
            for k in ("in", "out", "reasoning", "cached"):
                s[k] += u.get(k, 0)
    _, _, _, keys = collect(w)
    agree = total = 0
    for f in (w / "solve-check").glob("*.json") if (w / "solve-check").exists() else []:
        d = json.loads(f.read_text())
        k = keys.get(tuple(d["at"]))
        if not k:
            continue
        total += 1
        norm = lambda xs: {x.strip().lower() for x in xs}
        agree += bool(norm(d["answers"]) & norm(k["answers"]))
    if total:
        print(f"model vs printed key (solve --check): {agree}/{total} agree")
    price = os.environ.get("EXAM_KEYS_PRICE", "")  # "in,out" USD per 1M tokens, applied to every line
    for k, s in tot.items():
        line = f"{k}: {s['calls']} calls, in {s['in']:,} (cached {s['cached']:,}), out {s['out']:,} (reasoning {s['reasoning']:,}), " \
               f"per call in {s['in'] // s['calls']:,} / out {s['out'] // s['calls']:,}"
        if price:
            pi, po = (float(x) for x in price.split(","))
            line += f", ${(s['in'] * pi + s['out'] * po) / 1e6:.2f}"
        print(line)

# ---------------------------------------------------------------------------------------------------------------


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("pages")
    p.add_argument("pdf")
    p.add_argument("--book", required=True)
    p.add_argument("--dpi", type=int, default=150)
    for name, model in (("extract", EXTRACT_MODEL), ("solve", SOLVE_MODEL)):
        p = sub.add_parser(name)
        p.add_argument("--book", required=True)
        p.add_argument("--model", default=model)
        p.add_argument("--effort", default="low" if name == "extract" else "medium")
        p.add_argument("--jobs", type=int, default=4)
        p.add_argument("--force", action="store_true")
        if name == "extract":
            p.add_argument("--pages")
        else:
            p.add_argument("--exam", choices=["sat", "ielts_academic"], required=True)
            p.add_argument("--check", type=int, default=0, help="solve N questions that have a printed key (accuracy check)")
    p = sub.add_parser("assemble")
    p.add_argument("--book", required=True)
    p.add_argument("--exam", choices=["sat", "ielts_academic"], required=True)
    p.add_argument("--title", required=True)
    p.add_argument("--rights", required=True)
    p.add_argument("--slug")
    p = sub.add_parser("cost")
    p.add_argument("--book", required=True)
    a = ap.parse_args()
    {"pages": cmd_pages, "extract": cmd_extract, "solve": cmd_solve, "assemble": cmd_assemble, "cost": cmd_cost}[a.cmd](a)


if __name__ == "__main__":
    main()
