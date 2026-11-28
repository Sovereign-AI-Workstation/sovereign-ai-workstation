Here is an automated Bash script that will scan your **`D:\models`** directory (mounted in Linux at `/srv/projects/models` or `/media/windows/D/models`), locate every `.gguf` file, and automatically register any missing models into **Ollama** without duplicating file storage.

---

### **1. The Registration Script (`auto_register_ollama.sh`)**

Save this script as `auto_register_ollama.sh` in your Linux environment:

```bash
#!/bin/bash
# ==============================================================================
# Auto-Register GGUF Models from D:\models into Ollama
# ==============================================================================

# Path where D:\models is mounted in Linux (adjust if using /media/windows/D/models)
MODELS_DIR="/srv/projects/models"

if [ ! -d "$MODELS_DIR" ]; then
    echo "❌ Error: Directory '$MODELS_DIR' does not exist or is not mounted."
    exit 1
fi

echo "🔍 Scanning '$MODELS_DIR' for GGUF model files..."

# Fetch list of models currently registered in Ollama
EXISTING_MODELS=$(ollama list | awk 'NR>1 {print $1}')

# Find all .gguf files recursively
find "$MODELS_DIR" -type f -name "*.gguf" | while read -r gguf_path; do
    filename=$(basename "$gguf_path")

    # Generate a clean Ollama model name (lowercase, replace spaces/underscores with hyphens, strip extension)
    model_name=$(echo "$filename" | sed 's/\.gguf$//I' | tr '[:upper:]' '[:lower:]' | tr ' _' '-')

    # Check if model is already registered in Ollama
    if echo "$EXISTING_MODELS" | grep -qx "$model_name"; then
        echo "✅ [SKIP] '$model_name' is already registered."
    else
        echo "⚡ [REGISTERING] Creating '$model_name' from $filename..."

        # Create temporary Modelfile pointing directly to the GGUF file
        tmp_modelfile=$(mktemp)
        echo "FROM \"$gguf_path\"" > "$tmp_modelfile"

        # Register the model with Ollama
        if ollama create "$model_name" -f "$tmp_modelfile"; then
            echo "🎉 [SUCCESS] Registered '$model_name'!"
        else
            echo "❌ [ERROR] Failed to register '$model_name'."
        fi

        # Clean up temporary file
        rm -f "$tmp_modelfile"
    fi
done

echo "✨ Done scanning and registering GGUF models!"
```

---

### **2. How to Set It Up and Run**

1. **Make the script executable:**

   ```bash
   # /srv/projects is mounted noexec: run it with bash rather than ./
   ```

2. **Run it manually whenever you download a new GGUF file:**

   ```bash
   bash auto_register_ollama.sh
   ```

3. **(Optional) Run it automatically on Linux boot or via terminal alias:**
   Add an alias to your `~/.bashrc` or `~/.zshrc` so you can trigger a sync anytime with one word:
   ```bash
   alias sync-models='~/auto_register_ollama.sh'
   ```

---

### **How It Works Under the Hood**

- **Instant Creation:** Because `FROM "/path/to/file.gguf"` references the GGUF directly on your shared drive, Ollama creates the model manifest in seconds **without copying the multi-gigabyte weight file**.
- **Clean Naming:** A file named `DeepSeek-R1-Distill-Qwen-14B-Q4_K_M.gguf` automatically registers in Ollama as `deepseek-r1-distill-qwen-14b-q4_k_m`, ready to run via `ollama run deepseek-r1-distill-qwen-14b-q4_k_m`.

---

💡 _Would you like me to set up a systemd watcher script that triggers this automatically whenever a new `.gguf` file is added to `D:\models`?_
