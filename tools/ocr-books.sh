#!/usr/bin/env bash
# OCR the library's scanned PDFs on the laptop (never on the server), docs/READER.md «OCR».
#
#   tools/ocr-books.sh [SRC_DIR] [OUT_DIR] [file.pdf ...]
#
# SRC_DIR  defaults to ~/my-new_project/backend/telegram-media (the files served under /files/swr/)
# OUT_DIR  defaults to ~/my-new_project/backend/telegram-media-ocr; file names are kept, so an OCR'd file can be
#          re-uploaded over the original as is.
# With file names after the two dirs only those files are processed (relative to SRC_DIR); otherwise every *.pdf.
#
# Each file first gets a quick text-layer check (pdftotext over the first 10 pages). Files that already have text
# are skipped (ocrmypdf --skip-text would keep them unchanged anyway; skipping saves the copy). The rest go through
#   ocrmypdf --skip-text --rotate-pages --deskew -l eng+rus
# and a report goes to OUT_DIR/ocr-report.tsv: file, pages, size before/after, seconds, status.
#
# Needs: ocrmypdf (>= 16), tesseract with eng + rus data, ghostscript, poppler-utils (pdftotext, pdfinfo).
#   sudo apt install ocrmypdf tesseract-ocr-rus        # system packages, or:
#   uv tool install ocrmypdf                            # user-level ocrmypdf; tesseract/ghostscript still from apt
#   # rus data without root: put rus.traineddata (tessdata_fast) next to eng/osd in a dir and export TESSDATA_PREFIX
# Env: JOBS (ocrmypdf --jobs, default: 2; all cores OOM-killed the laptop on 2026-11-21), MIN_CHARS (text-layer threshold, default 200), FORCE=1 (OCR even
#      files with text: --skip-text still keeps their text pages untouched).
set -euo pipefail

SRC=${1:-$HOME/my-new_project/backend/telegram-media}
OUT=${2:-$HOME/my-new_project/backend/telegram-media-ocr}
shift $(( $# > 2 ? 2 : $# )) || true
MIN_CHARS=${MIN_CHARS:-200}
JOBS=${JOBS:-2}
# One tesseract thread per page job, otherwise each job spawns OpenMP threads on every core.
export OMP_THREAD_LIMIT=${OMP_THREAD_LIMIT:-1}
# Only one OCR run at a time on this machine: parallel agents each starting ocrmypdf ate all RAM.
exec 9>"${XDG_RUNTIME_DIR:-/tmp}/ocr-books.lock"
flock -n 9 || { echo "another ocr-books.sh run is active; waiting..." >&2; flock 9; }

missing=()
for bin in ocrmypdf tesseract pdftotext pdfinfo gs; do command -v "$bin" >/dev/null || missing+=("$bin"); done
if ((${#missing[@]})); then
  echo "missing: ${missing[*]}" >&2
  echo "install: sudo apt install ocrmypdf tesseract-ocr-rus poppler-utils ghostscript  (or: uv tool install ocrmypdf)" >&2
  exit 2
fi
langs=$(tesseract --list-langs 2>/dev/null | tail -n +2 | tr '\n' ' ')
for l in eng rus; do
  if ! grep -qw "$l" <<<"$langs"; then
    echo "tesseract has no '$l' data (have: $langs). sudo apt install tesseract-ocr-$l, or set TESSDATA_PREFIX" >&2
    exit 2
  fi
done

mkdir -p "$OUT"
REPORT="$OUT/ocr-report.tsv"
[[ -f $REPORT ]] || printf 'file\tpages\ttext_chars_before\tsize_before\tsize_after\tseconds\tstatus\n' >"$REPORT"

files=()
if (($#)); then for f in "$@"; do files+=("$SRC/$f"); done
else while IFS= read -r -d '' f; do files+=("$f"); done < <(find "$SRC" -maxdepth 1 -type f -iname '*.pdf' -print0 | sort -z)
fi

no_text=0
for f in "${files[@]}"; do
  name=$(basename "$f")
  pages=$(pdfinfo "$f" 2>/dev/null | awk '/^Pages:/{print $2}')
  chars=$(pdftotext -l 10 "$f" - 2>/dev/null | tr -d '[:space:]' | wc -c || echo 0)
  before=$(stat -c %s "$f")
  if ((chars >= MIN_CHARS)) && [[ ${FORCE:-} != 1 ]]; then
    printf '%s\t%s\t%s\t%s\t-\t0\thas-text\n' "$name" "${pages:-?}" "$chars" "$before" >>"$REPORT"
    echo "text   $name ($chars chars in the first pages)"
    continue
  fi
  no_text=$((no_text + 1))
  echo "ocr    $name (${pages:-?} pages, $chars chars of text)"
  start=$(date +%s)
  status=ok
  ocrmypdf --skip-text --rotate-pages --deskew -l eng+rus --jobs "$JOBS" --output-type pdf --optimize 1 \
    "$f" "$OUT/$name" >"$OUT/.log-$name.txt" 2>&1 || status="failed($?)"
  secs=$(( $(date +%s) - start ))
  after=$( [[ -f "$OUT/$name" ]] && stat -c %s "$OUT/$name" || echo - )
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$name" "${pages:-?}" "$chars" "$before" "$after" "$secs" "$status" >>"$REPORT"
  echo "       $status in ${secs}s, $before -> $after bytes"
done
echo "files without a text layer: $no_text; report: $REPORT"
