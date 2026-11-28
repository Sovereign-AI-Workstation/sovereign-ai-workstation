#!/usr/bin/env bash
# moe-offload-bench.sh — Phase 4: cost of moving MoE expert weights from VRAM
# to system RAM (llama.cpp --n-cpu-moe), measured with Ollama's bundled
# llama-server and its bundled ROCm 7.2.1 runtime.
#
# Status: UNTESTED on quantum (written 2026-10-16).
#
# Touches: unloads every Ollama model for the duration (GPU must be free),
# starts a temporary llama-server on 127.0.0.1:$PORT, writes one Markdown
# results file. On exit (normal, error or Ctrl-C) it kills the server and
# re-pins $RESTORE_MODEL with keep_alive -1. No sudo, no unit changes.
#
# Usage: moe-offload-bench.sh [model] [ctx]      default: gemma4:26b 8192
set -euo pipefail
# sv_SE uses a decimal comma; bash printf would reject "82.9". Numbers are C-locale here.
export LC_NUMERIC=C

MODEL="${1:-gemma4:26b}"
CTX="${2:-8192}"
# Re-pin whatever the preload pins, not a hard-coded name: on 2026-10-16 the
# default model became qwen38-27b-text-32k:latest and a hard-coded
# qwen3.8:27b re-pinned the vision original (+1.9 GiB VRAM) instead.
_pre() { grep -E "^$1=" /etc/default/ollama 2>/dev/null | tail -1 | cut -d= -f2-; }
RESTORE_MODEL="${RESTORE_MODEL:-$(_pre OLLAMA_PRELOAD_MODEL)}"
RESTORE_CTX="${RESTORE_CTX:-$(_pre OLLAMA_PRELOAD_NUM_CTX)}"
[[ -n "$RESTORE_MODEL" && "$RESTORE_CTX" =~ ^[0-9]+$ ]] || { echo "moe-bench: cannot read the preload model from /etc/default/ollama" >&2; exit 1; }
PORT="${PORT:-18181}"                  # loopback only
THREADS="${THREADS:-12}"               # physical cores
KV="${KV:-q8_0}"
RUNS="${RUNS:-3}"
N_PREDICT="${N_PREDICT:-128}"
OLLAMA_API="http://127.0.0.1:11434"
OLLAMA_LIB=/usr/local/lib/ollama
SERVER="$OLLAMA_LIB/llama-server"
VAULT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT_DIR="${OUT_DIR:-$VAULT/Review/benchmarks}"
STAMP="$(date +%Y-%m-%d-%H%M)"
OUT="$OUT_DIR/$STAMP-moe-offload-${MODEL//[:\/]/-}.md"
LOG="$(mktemp -t moe-bench.XXXXXX.log)"
mkdir -p "$OUT_DIR" || { echo "moe-bench: cannot create $OUT_DIR" >&2; exit 1; }

export GGML_BACKEND_PATH="$OLLAMA_LIB/rocm_v7_2/libggml-hip.so"
export LD_LIBRARY_PATH="$OLLAMA_LIB:$OLLAMA_LIB/rocm_v7_2"
export ROCR_VISIBLE_DEVICES=0

die() { echo "moe-bench: $*" >&2; exit 1; }
for b in curl jq awk; do command -v "$b" >/dev/null || die "$b missing"; done
[[ -x "$SERVER" ]] || die "$SERVER not found"
[[ "$MODEL" != claude-* ]] || die "claude-* is the cloud namespace"

SPID=""
cleanup() {
  [[ -n "$SPID" ]] && kill "$SPID" 2>/dev/null && wait "$SPID" 2>/dev/null || true
  echo "moe-bench: re-pinning $RESTORE_MODEL" >&2
  curl -s -m 600 "$OLLAMA_API/api/generate" \
    -d "{\"model\":\"$RESTORE_MODEL\",\"keep_alive\":-1,\"options\":{\"num_ctx\":$RESTORE_CTX}}" >/dev/null || true
  ollama ps >&2 || true
}
trap cleanup EXIT

# --- resolve the GGUF blob and layer count from Ollama ----------------------
show="$(curl -fsS "$OLLAMA_API/api/show" -d "{\"model\":\"$MODEL\"}")" || die "$MODEL not in the store"
BLOB="$(ollama show --modelfile "$MODEL" | awk '/^FROM \//{print $2; exit}')"
[[ -f "$BLOB" ]] || die "could not resolve the GGUF blob for $MODEL"
ARCH="$(jq -r '.model_info["general.architecture"]' <<<"$show")"
LAYERS="$(jq -r --arg a "$ARCH" '.model_info[$a+".block_count"]' <<<"$show")"
EXPERTS="$(jq -r --arg a "$ARCH" '.model_info[$a+".expert_count"] // "n/a"' <<<"$show")"
[[ "$LAYERS" =~ ^[0-9]+$ ]] || die "no block_count for $ARCH"
[[ "$EXPERTS" != n/a ]] || echo "moe-bench: WARNING $MODEL reports no experts; --n-cpu-moe will do nothing" >&2

# Sweep: all on GPU, quarter, half, three quarters, all experts in RAM.
SWEEP="${SWEEP:-0 $((LAYERS/4)) $((LAYERS/2)) $((LAYERS*3/4)) $LAYERS}"

# --- free the GPU -----------------------------------------------------------
for m in $(ollama ps | awk 'NR>1{print $1}'); do ollama stop "$m"; done
sleep 3

# Fixed prompt, ~1.5-2k tokens, no sensitive content.
PROMPT="$(for i in $(seq 1 60); do printf 'Section %d. The workstation serves local models on one GPU and keeps cloud calls behind a tokenizing gateway. ' "$i"; done; printf '\nSummarise the text above in three sentences.')"

vram_of() {  # GiB held by one KFD process
  cat /sys/class/kfd/kfd/proc/"$1"/vram_* 2>/dev/null | awk '{s+=$1} END{printf "%.2f", s/2^30}'
}
rss_of() { awk '/VmRSS/{printf "%.2f", $2/2^20}' /proc/"$1"/status 2>/dev/null; }

{
  echo "---"
  echo "type: benchmark"
  echo "subject: MoE expert offload to system RAM"
  echo "status: draft"
  echo "date: $(date +%F)"
  echo "tags: [benchmark, moe, llama.cpp, rocm]"
  echo "---"
  echo
  echo "# MoE offload — $MODEL"
  echo
  echo "| Field | Value |"
  echo "| :--- | :--- |"
  echo "| Date | $(date -Is) |"
  echo "| Kernel | $(uname -r) |"
  echo "| Ollama | $(ollama --version 2>/dev/null | awk '{print $NF}') |"
  echo "| Runtime | Ollama-bundled llama-server, $(ls $OLLAMA_LIB/rocm_v7_2/libamdhip64.so.7.* | sed 's/.*so\.//') HIP |"
  echo "| Model / arch | $MODEL / $ARCH, $LAYERS layers, $EXPERTS experts |"
  echo "| Blob sha256 (first 12) | $(basename "$BLOB" | sed 's/sha256-//' | cut -c1-12) |"
  echo "| Context / KV / FA | $CTX / $KV / on |"
  echo "| Threads | $THREADS |"
  echo "| GPU_MAX_HW_QUEUES | ${GPU_MAX_HW_QUEUES:-runtime default} |"
  echo "| Power profile | $(cat /run/ai-power-profile 2>/dev/null || echo 'record by hand') |"
  echo "| Runs per point | $RUNS (median reported), n_predict $N_PREDICT, prompt cache off |"
  echo
  echo "| --n-cpu-moe | VRAM GiB | RSS GiB | Prefill tok/s | Decode tok/s | Load s |"
  echo "| ---: | ---: | ---: | ---: | ---: | ---: |"
} > "$OUT"

median() { sort -n | awk '{a[NR]=$1} END{ if(NR==0){print "-"} else {print a[int((NR+1)/2)]} }'; }

for N in $SWEEP; do
  echo "moe-bench: --n-cpu-moe $N" >&2
  t0=$(date +%s.%N)
  "$SERVER" -m "$BLOB" --host 127.0.0.1 --port "$PORT" --no-webui --offline \
    -c "$CTX" -np 1 -ngl 999 -fa on -ctk "$KV" -ctv "$KV" -t "$THREADS" \
    --n-cpu-moe "$N" >>"$LOG" 2>&1 &
  SPID=$!
  for _ in $(seq 1 300); do
    curl -fsS -m 2 "http://127.0.0.1:$PORT/health" >/dev/null 2>&1 && break
    kill -0 "$SPID" 2>/dev/null || { echo "| $N | failed to start, see log | | | | |" >> "$OUT"; SPID=""; continue 2; }
    sleep 1
  done
  load=$(awk -v a="$t0" -v b="$(date +%s.%N)" 'BEGIN{printf "%.1f", b-a}')

  # one discarded warm-up, then measured runs
  body="$(jq -nc --arg p "$PROMPT" --argjson n "$N_PREDICT" '{prompt:$p, n_predict:$n, cache_prompt:false, temperature:0}')"
  curl -fsS "http://127.0.0.1:$PORT/completion" -d "$body" >/dev/null
  pp=(); tg=()
  for _ in $(seq 1 "$RUNS"); do
    r="$(curl -fsS "http://127.0.0.1:$PORT/completion" -d "$body")"
    pp+=("$(jq -r '.timings.prompt_per_second' <<<"$r")")
    tg+=("$(jq -r '.timings.predicted_per_second' <<<"$r")")
  done
  vram="$(vram_of "$SPID")"; rss="$(rss_of "$SPID")"
  printf '| %s | %s | %s | %.1f | %.1f | %s |\n' "$N" "$vram" "$rss" \
    "$(printf '%s\n' "${pp[@]}" | median)" "$(printf '%s\n' "${tg[@]}" | median)" "$load" >> "$OUT"

  kill "$SPID"; wait "$SPID" 2>/dev/null || true; SPID=""
  sleep 3
done

echo >> "$OUT"
echo "Server log: \`$LOG\` (not kept in the vault)." >> "$OUT"
echo "moe-bench: results in $OUT" >&2
