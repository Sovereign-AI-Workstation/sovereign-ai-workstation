// Smoke test for roles/rocm: compiled by hipcc under the rocm-toolchain
// AppArmor profile, then run on the GPU. Prints PASS or FAIL.
#include <hip/hip_runtime.h>
#include <cstdio>

__global__ void add_index(int *a) { a[threadIdx.x] += static_cast<int>(threadIdx.x); }

int main() {
  int h[64] = {0};
  int *d = nullptr;
  if (hipMalloc(&d, sizeof h) != hipSuccess) { std::puts("FAIL: hipMalloc"); return 2; }
  if (hipMemcpy(d, h, sizeof h, hipMemcpyHostToDevice) != hipSuccess) { std::puts("FAIL: H2D"); return 2; }
  add_index<<<1, 64>>>(d);
  if (hipMemcpy(h, d, sizeof h, hipMemcpyDeviceToHost) != hipSuccess) { std::puts("FAIL: D2H"); return 2; }
  (void)hipFree(d);
  for (int i = 0; i < 64; ++i) if (h[i] != i) { std::puts("FAIL: wrong result"); return 1; }
  std::puts("PASS");
  return 0;
}
