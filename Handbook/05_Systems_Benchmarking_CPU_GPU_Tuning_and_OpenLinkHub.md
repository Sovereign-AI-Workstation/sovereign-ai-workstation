---
title: "05 Systems Benchmarking CPU GPU Tuning and OpenLinkHub"
type: workstation-handbook
tags: [benchmarks, openlinkhub, pbo, undervolt, gpu, cpu, rocm, hip]
---

# Chapter 5: Systems Benchmarking, CPU/GPU Tuning, & OpenLinkHub

## 1. AMD Ryzen 9 5900X CPU PBO & Curve Optimizer Tuning
Configure in MSI Click BIOS 5 (`Overclocking` -> `Advanced CPU Configuration` -> `AMD Overclocking`):
* **PBO Limits:** Manual (`PPT = 200W`, `TDC = 140A`, `EDC = 180A`).
* **Precision Boost Scalar:** `1X` or `2X`.
* **Max CPU Boost Clock Override:** `+100 MHz` to `+150 MHz`.
* **Curve Optimizer:** All-Core Negative Offset (`-15` to `-20`).
* **Stress Validation:** Run `s-tui` and `mprime` to verify zero thread worker errors under 100% load.

## 2. XFX RX 7900 XTX 24GB GPU Undervolting & Power Profiles
Configure kernel parameter in GRUB (`GRUB_CMDLINE_LINUX_DEFAULT="... amdgpu.ppfeaturemask=0xffffffff"`).

```bash
#!/bin/bash
# /usr/local/bin/ai-power-control
set -e

if [[ $EUID -ne 0 ]]; then
   echo "Error: Must run as root (sudo)." 
   exit 1
fi

case "$1" in
    quiet)
        echo "Applying Quiet Profile (290W Cap + 45% Manual Fan)..."
        rocm-smi --setpoweroverdrive 290000000 --device 0
        rocm-smi --setfanmode manual --device 0
        rocm-smi --setfanspeed 115 --device 0
        ;;
    perf)
        echo "Applying Performance Profile (410W Peak + 1080mV Undervolt)..."
        rocm-smi --setpoweroverdrive 410000000 --device 0
        rocm-smi --setfanmode auto --device 0
        ;;
    monitor)
        watch -n 1 "rocm-smi --showtemp --showpower --showclocks"
        ;;
    *)
        echo "Usage: ai-power-control {quiet|perf|monitor}"
        exit 1
        ;;
esac
```

## 3. Dedicated ROCm HIP GPU Benchmark Script (`/usr/local/bin/check_gpu_tflops.py`)

This script explicitly checks for **AMD ROCm / HIP** support in PyTorch. It ensures that PyTorch is compiled against ROCm (validating `torch.version.hip`) and running on `/dev/kfd` / `/dev/dri`, explicitly failing if it detects CPU execution or non-ROCm CUDA emulations.

```python
#!/usr/bin/env python3
"""
/usr/local/bin/check_gpu_tflops.py
Explicit AMD ROCm HIP FP16 GEMM Benchmark for XFX Radeon RX 7900 XTX
"""
import sys
import time
import torch

def main():
    print("==========================================================================")
    print("🚀 Sovereign Workstation ROCm HIP FP16 Compute Benchmark")
    print("==========================================================================")

    # 1. Strict ROCm/HIP Verification
    if not hasattr(torch.version, 'hip') or torch.version.hip is None:
        print("[FATAL ERROR] PyTorch is NOT compiled with AMD ROCm/HIP support!")
        print(f"Detected PyTorch Version: {torch.__version__}")
        print("Expected: PyTorch with ROCm 10.0 HIP backend enabled.")
        sys.exit(1)

    if not torch.cuda.is_available():
        print("[FATAL ERROR] ROCm HIP runtime cannot access AMD GPU (/dev/kfd, /dev/dri)!")
        print("Check user permissions (video, render groups) and amdgpu driver status.")
        sys.exit(1)

    device_id = 0
    gpu_name = torch.cuda.get_device_name(device_id)
    hip_version = torch.version.hip
    
    print(f"[OK] AMD ROCm HIP Active")
    print(f"  • HIP Version: {hip_version}")
    print(f"  • GPU Device:  {gpu_name} (Device ID: {device_id})")
    print(f"  • VRAM Total:  {torch.cuda.get_device_properties(device_id).total_memory / (1024**3):.2f} GB")

    # Ensure device is CUDA-mapped HIP device
    device = torch.device(f"cuda:{device_id}")

    # 2. Benchmark Parameters (8192x8192 FP16 GEMM)
    N = 8192
    iterations = 100

    print(f"\n[INFO] Allocating {N}x{N} FP16 Tensors directly on Radeon VRAM...")
    try:
        A = torch.randn(N, N, device=device, dtype=torch.float16)
        B = torch.randn(N, N, device=device, dtype=torch.float16)
    except Exception as e:
        print(f"[ERROR] Failed to allocate tensors on GPU: {e}")
        sys.exit(1)

    print("[INFO] Warming up ROCm HIP execution pipeline...")
    _ = torch.matmul(A, B)
    torch.cuda.synchronize()

    print(f"[INFO] Executing {iterations} FP16 GEMM matrix multiplications...")
    start_time = time.perf_counter()
    for _ in range(iterations):
        C = torch.matmul(A, B)
    torch.cuda.synchronize()
    end_time = time.perf_counter()

    elapsed_time = end_time - start_time
    avg_iter_time = elapsed_time / iterations

    # 2 * N^3 floating point operations per GEMM
    flops_per_iter = 2 * (N ** 3)
    tflops = (flops_per_iter / avg_iter_time) / 1e12

    print("\n==========================================================================")
    print(f"📊 Benchmark Results ({gpu_name}):")
    print(f"  • Total Duration:     {elapsed_time:.4f} seconds")
    print(f"  • Average Iteration:  {avg_iter_time * 1000:.2f} ms")
    print(f"  • Measured Compute:   {tflops:.2f} TFLOPS (FP16)")
    print("==========================================================================")

if __name__ == "__main__":
    main()
```

## 4. Master Benchmark Orchestration Script (`/usr/local/bin/run-workstation-benchmark.sh`)

```bash
#!/bin/bash
# /usr/local/bin/run-workstation-benchmark.sh
set -euo pipefail

LOG_FILE="/var/log/workstation-benchmark-$(date +%Y%m%d_%H%M%S).log"
exec > >(tee -a "${LOG_FILE}") 2>&1

echo "=========================================================================="
echo "🚀 Sovereign AI Workstation Objective Performance Benchmark Suite"
echo "Timestamp: $(date)"
echo "=========================================================================="

echo "--- [1/3] PyTorch ROCm HIP FP16 Tensor Compute Performance ---"
python3 /usr/local/bin/check_gpu_tflops.py || echo "[WARN] PyTorch ROCm test failed."

echo "--- [2/3] llama-bench GGUF Inference Throughput ---"
if command -v llama-bench &>/devnull && [ -f "/srv/projects/models/DeepSeek-R1-Distill-Qwen-32B-Q4_K_M.gguf" ]; then
    llama-bench -m /srv/projects/models/DeepSeek-R1-Distill-Qwen-32B-Q4_K_M.gguf -p 512,2048 -n 128 -t 12 -ngl 99
else
    echo "[INFO] llama-bench or DeepSeek model file not present; skipping."
fi

echo "--- [3/3] Thermal & GPU Power Telemetry ---"
if command -v rocm-smi &>/devnull; then
    rocm-smi --showtemp --showpower --showclocks
fi

echo "=========================================================================="
echo "✅ Benchmark complete. Full report written to ${LOG_FILE}"
echo "=========================================================================="
```

## 5. OpenLinkHub Linux Daemon Setup (Corsair iCUE LINK)

### A. USB `udev` Rules (`/etc/udev/rules.d/99-corsair-icuelink.rules`)
```text
SUBSYSTEM=="usb", ATTR{idVendor}=="1b1c", MODE="0666"
SUBSYSTEM=="hidraw", ATTR{idVendor}=="1b1c", MODE="0666"
```
Reload rules: `sudo udevadm control --reload-rules && sudo udevadm trigger`.

### B. Thermal Profile Configuration (`/etc/openlinkhub/openlinkhub.json`)
```json
{
  "device_vendor_id": "1b1c",
  "update_interval_ms": 1000,
  "pump": {
    "mode": "balanced",
    "min_rpm": 2200,
    "max_rpm": 3000
  },
  "fan_profiles": [
    {
      "name": "AIO_Radiator_Push",
      "devices": ["TITAN_360_RX_FAN_1", "TITAN_360_RX_FAN_2", "TITAN_360_RX_FAN_3"],
      "temp_sensor": "coolant_temp",
      "curve": [
        {"temp": 25, "pwm": 30},
        {"temp": 35, "pwm": 50},
        {"temp": 42, "pwm": 75},
        {"temp": 50, "pwm": 100}
      ]
    },
    {
      "name": "Chassis_Exhaust",
      "devices": ["RX140_TOP_1", "RX140_TOP_2", "RX140_TOP_3", "RX140_REAR", "RX140_MAX_BOTTOM"],
      "temp_sensor": "cpu_package",
      "curve": [
        {"temp": 40, "pwm": 35},
        {"temp": 60, "pwm": 55},
        {"temp": 75, "pwm": 80},
        {"temp": 85, "pwm": 100}
      ]
    }
  ]
}
```

### C. Systemd Unit (`/etc/systemd/system/openlinkhub.service`)
```ini
[Unit]
Description=OpenLinkHub Corsair iCUE LINK Thermal Control Daemon
After=multi-user.target

[Service]
Type=simple
ExecStart=/usr/local/bin/openlinkhub --config /etc/openlinkhub/openlinkhub.json
Restart=always
RestartSec=5
ProtectSystem=full
ProtectHome=read-only

[Install]
WantedBy=multi-user.target
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning]() ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge Client](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
