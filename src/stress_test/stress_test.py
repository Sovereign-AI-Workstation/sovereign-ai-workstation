import multiprocessing
import time
import math
import sys

def stress_core():
    # Continuous high-intensity mathematical workload
    while True:
        _ = math.sqrt(math.sin(1234.5678) * math.cos(8765.4321))

if __name__ == '__main__':
    cores = multiprocessing.cpu_count()
    print("==========================================================")
    print("         SOVEREIGN AI WORKSTATION CPU STRESS TEST         ")
    print("==========================================================")
    print(f"Target Hardware: AMD Ryzen 9 5900X ({cores} Threads Detected)")
    print("Executing full-load stress test for 10 minutes...")
    print("Press CTRL+C to terminate early.")
    print("----------------------------------------------------------")

    processes = []
    try:
        # Spawn processes to saturate every logical core
        for _ in range(cores):
            p = multiprocessing.Process(target=stress_core)
            p.daemon = True
            p.start()
            processes.append(p)

        # Run stress loop for 10 minutes (600 seconds)
        time.sleep(600)
        print("\nTest duration complete.")

    except KeyboardInterrupt:
        print("\nTest interrupted early by user.")
    finally:
        print("Shutting down stress threads... ", end="")
        for p in processes:
            p.terminate()
        print("Done.")
