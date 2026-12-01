#!/usr/bin/env bash
# Run the WhatsApp evaluation set against one model profile (billable). See docs/WA_EVAL.md.
#
#   SIVA_EVAL_ENV_FILE=/path/to/.env scripts/wa-eval.sh gpt-4.1-mini [agent|legacy|v2]
#
# Profiles: gpt-4.1-mini, gpt-5.4-mini (OpenAI), claude-haiku-5-5 (Anthropic's OpenAI-compatible endpoint).
# The env file (or the environment) must hold OPENAI_API_KEY, and ANTHROPIC_API_KEY for the Claude profile. Keys are
# read by name and never printed. Extra filters: SIVA_WA_EVAL_CASES (id regexp), SIVA_WA_EVAL_CATEGORIES (comma list).
set -euo pipefail
profile="${1:?profile: gpt-4.1-mini | gpt-5.4-mini | claude-haiku-5-5}"
mode="${2:-agent}"
root="$(cd "$(dirname "$0")/.." && pwd)"

read_key() { # read_key NAME: the environment wins, then the env file
  local name="$1" value="${!1:-}"
  if [ -z "$value" ] && [ -n "${SIVA_EVAL_ENV_FILE:-}" ] && [ -f "$SIVA_EVAL_ENV_FILE" ]; then
    value="$(grep -m1 "^${name}=" "$SIVA_EVAL_ENV_FILE" | cut -d= -f2- | tr -d "\"'")"
  fi
  printf '%s' "$value"
}

openai_key="$(read_key OPENAI_API_KEY)"
[ -n "$openai_key" ] || { echo "OPENAI_API_KEY is not set (also used by the judge)" >&2; exit 1; }
export SIVA_EVAL_JUDGE_API_KEY="${SIVA_EVAL_JUDGE_API_KEY:-$openai_key}"

if [ "$mode" = "v2" ]; then
  # the llm layer (docs/LLM_LAYER.md): provider and model by LLM_PRIMARY, keys by name, no fallback
  export OPENAI_API_KEY="$openai_key" LLM_FALLBACK=off
  case "$profile" in
    gpt-4.1-mini | gpt-5.4-mini) export LLM_PRIMARY="openai:$profile" ;;
    claude-haiku-5-5)
      anthropic_key="$(read_key ANTHROPIC_API_KEY)"
      [ -n "$anthropic_key" ] || { echo "ANTHROPIC_API_KEY is not set" >&2; exit 1; }
      export ANTHROPIC_API_KEY="$anthropic_key" LLM_PRIMARY="anthropic:$profile" ;;
    *) echo "unknown profile $profile" >&2; exit 1 ;;
  esac
else
  case "$profile" in
    gpt-4.1-mini | gpt-5.4-mini)
      export SIVA_WA_EVAL_MODEL="$profile" SIVA_WA_EVAL_BASE_URL="https://api.openai.com/v1" SIVA_WA_EVAL_API_KEY="$openai_key" ;;
    claude-haiku-5-5)
      anthropic_key="$(read_key ANTHROPIC_API_KEY)"
      [ -n "$anthropic_key" ] || { echo "ANTHROPIC_API_KEY is not set" >&2; exit 1; }
      export SIVA_WA_EVAL_MODEL="$profile" SIVA_WA_EVAL_BASE_URL="https://api.anthropic.com/v1" SIVA_WA_EVAL_API_KEY="$anthropic_key" ;;
    *) echo "unknown profile $profile" >&2; exit 1 ;;
  esac

fi

export SIVA_WA_EVAL=1 SIVA_WA_EVAL_MODE="$mode"
export SIVA_WA_EVAL_LABEL="${SIVA_WA_EVAL_LABEL:-$profile-$mode}"
export SIVA_WA_EVAL_OUT="${SIVA_WA_EVAL_OUT:-$root/docs/research/wa-eval}"
# Compile under the shared heavy lock (16 GB laptop), then run the test binary without it: the live run waits on
# the network and uses little CPU or memory, so it must not hold the lock for minutes.
cd "$root/backend"
bin="${TMPDIR:-/tmp}/wa-eval-$$.test"
flock /tmp/claude-1000/heavy.lock env GOTOOLCHAIN=go1.25.0 go test -c -o "$bin" ./internal/wabot
trap 'rm -f "$bin"' EXIT
cd internal/wabot
"$bin" -test.run 'TestWAEval$' -test.count=1 -test.timeout 60m -test.v
