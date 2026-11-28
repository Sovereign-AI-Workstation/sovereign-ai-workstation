# Ollama Modelfiles for the local serving set

Status: UNTESTED. None of these has been imported on `quantum`.

Context is baked into each derived model because the gateway reaches Ollama
over its OpenAI-compatible `/v1` endpoint, which cannot set `num_ctx` per
request. The server default is small and version-dependent, so a FROM-only
import serves a truncated context silently.

Naming is `\<family>-<size>-<quant>-<ctx>`. **Never give a local model a name
beginning `claude-`.** The gateway routes on `CLOUD_MODEL_PREFIXES`, so a local
model in that namespace would be tokenized and sent to Anthropic. Model naming
is a security control.

## Import

`ollama create` copies the GGUF into the blob store under `OLLAMA_MODELS`. The
store is `/srv/projects/models`, the same volume the GGUFs are on, so each
import costs a second copy of the weights. The five models below total ~59.8
GiB of copies. There is no supported way to reference a GGUF in place.

Because that store is shared with Ollama on Windows (`D:\\models`), an import
done here appears in Windows Ollama too. One import serves both boots.

```bash
cd src/ollama-modelfiles
for f in *.Modelfile; do ollama create "${f%.Modelfile}" -f "$f"; done
```
## Server settings these Modelfiles assume

**Import order matters.** `r1-qwen-32b-q4km-8k` must not be imported and run
before the drop-in below is applied. Verified live on 2026-09-27, the server
runs with none of these set, so KV is `f16`: 8k on that model is 2 GiB of KV on
top of 18.49 GiB of weights, which is 20.5 GiB against ~20.6 GiB usable before
a single compute buffer. It will spill to the CPU.

KV cache type is server-wide, not per model. `r1-qwen-32b-q4km-8k` and `
qwen25-14b-q4km-64k` depend on `q8_0`, so the whole server runs `q8_0` KV. The
others fit either way and lose little by it.

Settings live in `src/ollama-service/10-sovereign.conf`. Verified against `
ollama/envconfig/config.go` and `docs.ollama.com/faq` on 2026-09-27 against
installed version 0.34.0:


|Variable                |Default                                              |Set to  |Why                                                                                                                                 |
|------------------------|-----------------------------------------------------|--------|------------------------------------------------------------------------------------------------------------------------------------|
|`OLLAMA_FLASH_ATTENTION`|`false` in envconfig; the FAQ says auto where supported|`1`     |KV quantization does nothing without it. The tension between those two sources is unresolved for `gfx1100` — confirm in the server log|
|`OLLAMA_KV_CACHE_TYPE`  |`f16`                                                |`q8_0`  |The 32B and the 64k 14B depend on it                                                                                                |
|`OLLAMA_MAX_LOADED_MODELS`|`0` (Ollama decides)                                 |`1`     |Two resident models on 24 GiB means one spills                                                                                      |
|`OLLAMA_NUM_PARALLEL`   |`1`                                                  |unset   |Already correct. Setting it would be noise                                                                                          |
|`OLLAMA_HOST`           |`127.0.0.1:11434`                                    |explicit|The deployed unit sets `OLLAMA_PORT`, which Ollama does not read. The port is right by default, not by configuration                |

## Verification, per model

```bash
ollama show <name>                       # template, capabilities, parameters
ollama run <name> --verbose < prompt.txt  # prompt eval and eval rates
ollama ps                                 # must read 100% GPU
rocm-smi --showmemuse --showpids
```
Budget against **~20.6 GiB**, not 24: the three HDR heads hold ~3.4 GiB at idle
and the 5900X has no iGPU to fall back on.

If `ollama show` reports no template, or a model runs past its stop token, the
GGUF carries no `tokenizer.chat_template` and the import needs explicit `TEMPLATE`
and `PARAMETER stop` lines added here.

## Not imported, and why


|File                                  |Reason                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
|--------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
|`Qwen3.8-27B-Q4_K_M.gguf`             |`general.architecture` is `qwen35`, `general.name` is `Qwen_Qwen3.8 27B` — a genuine Qwen, confirmed from the GGUF header. Upstream coverage treats the architecture as functional by 0.34.3; 0.34.4's Qwen 3.8 change was Apple-Silicon MLX only and does not apply to ROCm. Whether 0.34.0 handles it is not documented either way — test it, the test is cheap. Its `mmproj` companion makes it multimodal, which the gateway refuses by design: vision is local-engine-only.|
|`Donnyed/…DeepSeek-R1-Distill-Qwen-32B…`|Same byte length as the `lmstudio-community` copy, different sha256. Not a duplicate: a different quantization run, a different fine-tune, or altered weights — indistinguishable without provenance. No published hash, unknown publisher. Retire once the `lmstudio-community` copy is verified against its upstream hash.                                                                                                                                          |
|`lainlives/…nl2sqlpp-16bit-v4.0-cw-4K…`|Unverified third-party fine-tune, no recorded source URL, hash or licence. Record provenance or retire.                                                                                                                                                                                                                                                                                                                                                               |

