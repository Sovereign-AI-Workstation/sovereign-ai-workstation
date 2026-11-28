#!/bin/bash
# ==============================================================================
# Register every GGUF file under a directory as an Ollama model.
#
# Usage: bash auto_register_ollama.sh [MODELS_DIR]
#   MODELS_DIR defaults to $MODELS_DIR, then /srv/projects/models.
#
# The vault is mounted noexec, so run the copy there with `bash`, not `./`.
# Note that `ollama create` imports the GGUF into Ollama's own model store: the
# file is stored twice. See the Operator Reference for where that store lives.
#
# Status: shellcheck-clean, `bash -n` checked; not yet run on quantum.
# ==============================================================================

set -euo pipefail

MODELS_DIR="${1:-${MODELS_DIR:-/srv/projects/models}}"

if [[ ! -d "$MODELS_DIR" ]]; then
    echo "Error: '$MODELS_DIR' does not exist or is not mounted." >&2
    exit 1
fi

# Fail now if the daemon is down, rather than once per model below.
if ! existing="$(ollama list)"; then
    echo "Error: 'ollama list' failed. Is the Ollama service running?" >&2
    exit 1
fi
# `ollama list` prints NAME with its tag (e.g. "qwen3-8b:latest"). Keep the
# full name; the comparison below adds the implicit :latest tag.
existing_names="$(awk 'NR > 1 {print $1}' <<<"$existing")"

echo "Scanning '$MODELS_DIR' for GGUF files..."

tmp_modelfile="$(mktemp)"
trap 'rm -f "$tmp_modelfile"' EXIT

registered=0
skipped=0
failed=0

while IFS= read -r -d '' gguf_path; do
    filename="$(basename "$gguf_path")"

    # A split model (name-00001-of-00003.gguf) is loaded from its first shard;
    # registering every shard as its own model would produce broken entries.
    if [[ "$filename" =~ -([0-9]{5})-of-[0-9]{5}\.[gG][gG][uU][fF]$ && "${BASH_REMATCH[1]}" != "00001" ]]; then
        continue
    fi

    # Ollama model names allow [a-z0-9._-]. Lower-case, turn anything else into
    # a hyphen, collapse runs, and trim hyphens and dots from the ends.
    model_name="$(printf '%s' "${filename%.[gG][gG][uU][fF]}" \
        | tr '[:upper:]' '[:lower:]' \
        | sed -e 's/[^a-z0-9._-]/-/g' -e 's/-\{2,\}/-/g' -e 's/^[-.]*//' -e 's/[-.]*$//')"

    if [[ -z "$model_name" ]]; then
        echo "[SKIP] '$filename': no usable model name"
        skipped=$((skipped + 1))
        continue
    fi

    # Compare against both spellings: without the :latest tag the check never
    # matched, and every run re-imported every model.
    if grep -qxF -e "$model_name" -e "$model_name:latest" <<<"$existing_names"; then
        echo "[SKIP] '$model_name' is already registered."
        skipped=$((skipped + 1))
        continue
    fi

    echo "[REGISTER] '$model_name' from $filename"
    printf 'FROM "%s"\n' "$gguf_path" > "$tmp_modelfile"
    if ollama create "$model_name" -f "$tmp_modelfile"; then
        registered=$((registered + 1))
    else
        echo "[ERROR] Failed to register '$model_name'." >&2
        failed=$((failed + 1))
    fi
done < <(find "$MODELS_DIR" -type f -iname '*.gguf' -print0 | sort -z)

echo "Done: $registered registered, $skipped skipped, $failed failed."
[[ $failed -eq 0 ]]
