#!/usr/bin/env bash
# llama-moe-idle-test.sh — why does an IDLE llama-server with all MoE experts
# in RAM hold the GPU at 100 % busy / ~197 W (2026-10-16: 92 W with it stopped)?
# Runs the same binary, model and flags as llama-moe.service, one variant at a
# time, waits until it is idle, samples GPU busy % and power, kills it.
#
# Status: UNTESTED on quantum (written 2026-10-16).
# Touches: stops llama-moe.service for the duration (sudo), starts a temporary
# llama-server on 127.0.0.1:18182 as the calling user, restarts llama-moe on
# exit. No other change. Ollama's chat model stays loaded.
set -euo pipefail
export LC_NUMERIC=C

OLLAMA_LIB=/usr/local/lib/ollama
export GGML_BACKEND_PATH="$OLLAMA_LIB/rocm_v7_2/libggml-hip.so"
export LD_LIBRARY_PATH="$OLLAMA_LIB:$OLLAMA_LIB/rocm_v7_2"
export ROCR_VISIBLE_DEVICES=0
PORT=18182
IDLE_WAIT="${IDLE_WAIT:-20}"

# Same model and flags as the unit (read from it, so they cannot drift).
EXEC="$(systemctl show llama-moe -p ExecStart --value | sed -E 's/.*argv\[\]=([^;]*);.*/\1/')"
[[ "$EXEC" == *llama-server* ]] || { echo "cannot read llama-moe's ExecStart" >&2; exit 1; }
BASE_ARGS="$(sed -E "s#^[^ ]*llama-server ##; s#--port [0-9]+#--port $PORT#" <<<"$EXEC")"

SPID=""
OLLAMA_UNLOADED=""
cleanup() {
  [[ -n "$SPID" ]] && kill "$SPID" 2>/dev/null && wait "$SPID" 2>/dev/null || true
  if [[ -n "$OLLAMA_UNLOADED" ]]; then
    echo "reloading the chat model (ollama-preload)" >&2; sudo systemctl restart ollama-preload
  fi
  echo "restarting llama-moe" >&2; sudo systemctl start llama-moe
}
trap cleanup EXIT

sample() {  # median of 3: busy % and power W
  local b=() w=()
  for _ in 1 2 3; do
    # Lines look like "GPU[0]          : GPU use (%): 100": the value is the
    # LAST ': '-separated field, not the second (first run, 2026-10-16).
    b+=("$(rocm-smi --showuse   | awk -F': ' '/GPU use/{print $NF+0}')")
    w+=("$(rocm-smi --showpower | awk -F': ' '/Power \(W\)/{print $NF+0}')")
    sleep 2
  done
  printf '%s %s' "$(printf '%s\n' "${b[@]}" | sort -n | sed -n 2p)" "$(printf '%s\n' "${w[@]}" | sort -n | sed -n 2p)"
}

sudo systemctl stop llama-moe; sleep 5
echo "| Variant | GPU busy % | Power W |"
echo "| :--- | ---: | ---: |"
read -r b w <<<"$(sample)"; echo "| llama-moe stopped (baseline) | $b | $w |"

run_variant() {  # $1 label, $2 extra args, $3 extra env (VAR=val ...), $4 base args (default BASE_ARGS)
  local base="${4:-$BASE_ARGS}"
  # shellcheck disable=SC2086
  env $3 "$OLLAMA_LIB/llama-server" $base $2 >/tmp/moe-idle-$$.log 2>&1 &
  SPID=$!
  for _ in $(seq 1 120); do curl -fsS -m 2 "http://127.0.0.1:$PORT/health" >/dev/null 2>&1 && break; sleep 1; done
  # An unknown flag makes llama-server exit; measuring then would show the
  # baseline and look like a fix.
  if ! kill -0 "$SPID" 2>/dev/null; then
    echo "| $1 | did not start: $(grep -m1 -iE 'error|invalid|unknown' /tmp/moe-idle-$$.log | cut -c1-80) | |"
    SPID=""; return
  fi
  sleep "$IDLE_WAIT"
  read -r b w <<<"$(sample)"; echo "| $1 | $b | $w |"
  kill "$SPID"; wait "$SPID" 2>/dev/null || true; SPID=""; sleep 5
}

# Round 3. Round 2 (2026-10-16): a small dense model fully on the GPU was ALSO
# 100 % / 188 W, and GGML_CUDA_NO_PINNED changed nothing: not the expert
# offload. Yet Ollama's own runner, same binary and runtime, idles at ~90 W.
# Hypothesis: it is TWO processes with ROCm compute queues at once. The
# hardware scheduler then time-slices between them and never idles. Test:
# llama-server alone (chat model unloaded), and fewer HW queues per process.
echo
echo "Ollama's runner, for comparison:"
ps -ww -o args= -C llama-server | grep -v -- "--port $PORT" | sed -E 's#(sha256-[0-9a-f]{12})[0-9a-f]+#\1…#g' | cut -c1-400
echo
echo "| Variant | GPU busy % | Power W |"
echo "| :--- | ---: | ---: |"
run_variant "as deployed, chat model resident"            ""  ""
run_variant "GPU_MAX_HW_QUEUES=1"                          ""  "GPU_MAX_HW_QUEUES=1"
M="$(ollama ps | awk 'NR==2{print $1}')"
if [[ -n "$M" ]]; then ollama stop "$M"; OLLAMA_UNLOADED=1; sleep 5; fi
read -r b w <<<"$(sample)"; echo "| nothing on the GPU (chat model unloaded too) | $b | $w |"
run_variant "as deployed, ALONE on the GPU"                ""  ""
