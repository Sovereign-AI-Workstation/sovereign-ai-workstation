---
title: "09 Mobile Edge Client Intel NPU Integration"
type: workstation-handbook
tags: [npu, intel, meteor-lake, openvino, windows11, lenovo, edge]
---

# Chapter 9: Mobile Edge Client & Intel NPU Integration

## 1. Lenovo ThinkPad X12 Gen 2 (Intel Core Ultra 5 134U) Role
The Lenovo ThinkPad X12 Gen 2 serves as a highly portable edge client. Equipped with the **Intel AI Boost NPU**, the laptop offloads continuous low-power tasks (~1-3W) such as real-time audio transcription and local vector embeddings, while delegating heavy 30B+ LLM inference to the desktop **`sovereign-ai-gateway`** (`127.0.0.1:8080` / local network).

## 2. Linux Setup (Level Zero & OpenVINO Drivers)
```bash
# Add Intel package repository for Level Zero and NPU drivers
wget -qO - https://repositories.intel.com/gpu/intel-graphics.key | sudo gpg --dearmor -o /etc/apt/keyrings/intel-graphics.gpg
echo "deb [arch=amd64,arm64 signed-by=/etc/apt/keyrings/intel-graphics.gpg] https://repositories.intel.com/gpu/ubuntu noble unified" | sudo tee /etc/apt/sources.list.d/intel-gpu-noble.list

sudo apt update
sudo apt install -y intel-opencl-icd intel-level-zero-gpu level-zero intel-driver-compiler-npu intel-fw-npu
sudo usermod -aG render,video $USER
```

## 3. Windows 11 Setup & Python Virtual Environment
On Windows 11, the Intel AI Boost driver is delivered via Windows Update (verify in Task Manager ➔ Performance ➔ NPU 0).

```powershell
python -m venv $env:USERPROFILE
pu_env
& "$env:USERPROFILE
pu_env\Scripts\Activate.ps1"
pip install --upgrade pip
pip install openvino openvino-genai optimum-intel onnxruntime-directml transformers
```

## 4. Intel NPU Python Code Examples

### A. Local Audio Transcription (`Whisper` on NPU via OpenVINO)
```python
import openvino_genai as ov_genai

pipe = ov_genai.WhisperPipeline("openai/whisper-base-openvino", device="NPU")
result = pipe.generate("meeting_audio.wav")
print("Transcription:", result.texts)
```

### B. Local Vector Embeddings (ONNX Runtime on NPU)
```python
import onnxruntime as ort
import numpy as np

providers = [('OpenVINOExecutionProvider', {'device_type': 'NPU', 'precision': 'FP16'})]
session = ort.InferenceSession("bge-small-en-v1.5.onnx", providers=providers)
inputs = {"input_ids": np.ones((1, 512), dtype=np.int64)}
outputs = session.run(None, inputs)
print("NPU Embedding Output Shape:", outputs.shape)
```

## 5. Mobile VS Code (`Continue.dev`) Integration
In `%USERPROFILE%\.continue\config.json` on the ThinkPad, route completions back to the workstation gateway:

```json
{
  "models": [
    {
      "title": "Sovereign Workstation (DeepSeek-R1-32B)",
      "provider": "openai",
      "model": "DeepSeek-R1-Distill-Qwen-32B",
      "apiBase": "http://192.168.1.XXX:8080/v1"
    }
  ]
}
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU]()
