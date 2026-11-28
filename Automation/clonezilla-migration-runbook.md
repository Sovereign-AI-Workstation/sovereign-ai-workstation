# Sovereign AI Workstation: 1TB to 2TB NVMe Clonezilla Migration Runbook

**A High-Performance, Zero-Data-Loss Disk-to-Disk Cloning Guide for the ASUS Prime X470-PRO Platform**

_Prepared by: Gemini Notebook_
_Target Hardware:_ Source: Samsung 970 EVO Plus 1TB | Target: WD_BLACK SN7100 2TB

---

## 1. Introduction & Storage Topology

Because your new **2TB WD_BLACK SN7100** and your existing **Samsung 970 EVO Plus 1TB** will both be physically connected to your workstation simultaneously, you can perform a **direct Device-to-Device (Disk-to-Disk) clone**. This completely bypasses the slow backup-and-restore image loop, writing raw sectors directly across your motherboard's PCIe bus.

### The Physical Setup for Cloning:

- **Source Drive (`/dev/nvmeXn1`):** **Samsung 970 EVO Plus 1TB** seated on your **GRAUGEAR PCIe Adapter** in physical slot **`PCIEX16_3`** (negotiating PCIe 2.0 x4 via the X470 chipset).
- **Target Drive (`/dev/nvmeYn1`):** **WD_BLACK SN7100 2TB** seated in the native motherboard slot **`M.2_1`** (negotiating PCIe 3.0 x4 directly linked to your Ryzen 5900X CPU).
- **Cloning Interface:** **Clonezilla Live USB** booted in pure UEFI mode.

---

## 2. Phase 1: Physical Configuration & BIOS Checkpoints

1.  **Safety First:** Shutdown the system, switch off the PSU, and ground yourself.
2.  **Move the 1TB 970 EVO Plus:** Carefully unscrew the 1TB drive from the motherboard's native `M.2_1` slot and mount it onto the **GRAUGEAR PCIe Adapter** card. Insert the adapter card firmly into the bottom physical PCIe slot (**`PCIEX16_3`**).
3.  **Install the New 2TB WD_BLACK:** Insert your fresh 2TB WD_BLACK SN7100 directly into the motherboard's native **`M.2_1`** slot (beneath the CPU socket).
4.  **Disconnect Secondary SATA Drives:**
    - _Sysadmin Safety Protocol:_ Temporarily unplug the SATA power or data cables from your **Samsung 860 EVO (Kubuntu OS)** and all other mechanical storage drives.
    - _Why:_ This physically isolates your active Windows 11 cloning pipeline. It completely eliminates the risk of accidentally targeting your Linux system or backup pools with a raw block write.
5.  **UEFI Checkpoints:** Power on, tap `F2` or `Del` to enter BIOS, and verify:
    - Both NVMe SSDs are recognized under the storage status screen.
    - **Above 4G Decoding:** Enabled
    - **Re-Size BAR Support:** Enabled
    - **CSM (Compatibility Support Module):** Disabled (enforces modern UEFI-only boot partitions).

---

## 3. Phase 2: Preparing & Booting Clonezilla

1.  **Download and Write Clonezilla:**
    - Grab the latest **Clonezilla Live stable ISO** (choose `amd64` architecture, `zip` or `iso` file).
    - Use **Rufus** (in Windows) or **Ventoy** to write the ISO to a spare USB flash drive. If using Rufus, select **Partition Scheme: GPT** and **Target System: UEFI (non-CSM)**.
2.  **Boot the Live USB:**
    - Insert the Clonezilla USB.
    - Power on the workstation and tap **`F8`** to trigger the ASUS BBS Boot Menu.
    - Select the USB drive prefixed with **`UEFI:`**.

---

## 4. Phase 3: Step-by-Step UI Cloning Sequence

Once the Clonezilla boot menu appears, select **Clonezilla Live (Default settings, VGA 800x600)**. Follow these explicit keyboard prompts:

### **Step 1: Language & Keyboard**

- Choose your preferred language (e.g., `en_US.UTF-8 English`).
- Select `Keep default keyboard layout` (or configure your Swedish/preferred layout if typing CLI commands).

### **Step 2: Start Clonezilla**

- Select **`Start_Clonezilla`** (Start Clonezilla).

### **Step 3: Mode Selection**

- Select **`device-device`** (work directly from disk to disk or partition to partition).

### **Step 4: Expertise Level**

- Select **`Expert`** (Expert mode).
  - _Why:_ Windows 11 GPT disk layouts place a hidden **600MB Windows Recovery Partition** directly at the very end of the drive. If we clone in "Beginner" mode, it copies the exact partition boundaries, leaving 1TB of "Unallocated Space" sandwiched in the middle. Expert mode allows us to configure partition scaling.

### **Step 5: Cloning Option**

- Select **`disk_to_local_disk`** (Clone local disk to local disk).

### **Step 6: SELECT SOURCE DISK (CRITICAL STEP)**

Read the screen extremely carefully. Look for the model strings and capacity sizes:

- Identify your **Samsung 970 EVO Plus 1TB**. It will show up as approximately **`1000.2 GB`** or **`931.5 GiB`** (labeled with model strings containing `Samsung SSD 970 EVO Plus`).
- Select this drive as your **Source**.
- ⚠️ **Warning:** Selecting the empty 2TB WD_BLACK as the source will overwrite your existing Windows 11 installation with blank sectors. Triple-check this step.

### **Step 7: SELECT TARGET DISK**

- Identify your **WD_BLACK SN7100 2TB**. It will show up as approximately **`2000.3 GB`** or **`1863.0 GiB`** (labeled with model strings containing `WD_BLACK SN7100`).
- Select this drive as your **Target**.

### **Step 8: Expert Parameters**

Keep the default flags selected on the screen, but ensure the following are set:

- `-g-auto`: Reinstall grub bootloader if needed (safe to leave on).
- `-sfsck`: Skip checking/repairing source file system (only run if you are confident your source Windows filesystem is clean).
- **`-k1` (Create partition table proportionally):** **Crucial Selection.** This flag instructs Clonezilla to dynamically scale your primary NTFS Windows OS partition to fill the extra space of the new 2TB drive proportionally, preventing you from being blocked by the end-of-disk recovery partition!

### **Step 9: Action on Completion**

- Select **`choose`** (Choose what to do when the clone finishes: poweroff/reboot/etc.).

### **Step 10: Confirmation Prompts**

- Clonezilla will print out your selections and display a bright red warning.
- Type **`y`** (Yes) and press **Enter** to confirm the partition layout mapping.
- It will ask a second time: _"Are you sure you want to continue? All data on the target disk (WD_BLACK) will be overwritten!"_
- Type **`y`** (Yes) and press **Enter** to initialize the raw block copy.

_At this point, Partclone will launch. Because both drives are running over high-speed PCIe lanes, the clone should stream at over 15–20 GB/min. The process will complete in less than 10 minutes._

---

## 5. Phase 4: First Boot & Windows Volume Verification

1.  **Shutdown and Power Down:** Once Clonezilla reports completion, shut down.
2.  **Remove the Clonezilla USB.**
3.  **Perform the First Boot:** Turn on the workstation and tap **`F2`/`Del`** to enter UEFI BIOS.
4.  **Set Boot Priorities:** Verify that **`Windows Boot Manager (WD_BLACK SN7100 2TB)`** is selected as your primary boot override. Save changes and exit.
5.  **Log into Windows 11:** Verify your apps, files, and OneDrive function cleanly.
6.  **Verify Volume Sizes:**
    - Right-click the Start Menu and select **Disk Management** (`diskmgmt.msc`).
    - Verify that your `C:\` drive partition now displays approximately **~1.8 TB (1800+ GB)** of total space.
    - If Clonezilla's proportional scaling left a sliver of unallocated space or if you did not select `-k1`, simply right-click your `C:\` partition in Disk Management and select **Extend Volume** to absorb any remaining unallocated space.

---

## 6. Phase 5: Reconnecting SATA & Re-Partitioning the 1TB Drive

Once you have verified that your Windows 11 installation is running flawlessly off the new 2TB WD_BLACK:

1.  **Shutdown and Reconnect SATA Cables:** Plug your **Samsung 860 EVO (Kubuntu OS SATA SSD)** and mechanical drives back into their power and SATA ports.
2.  **Boot into Kubuntu:** Select Kubuntu from your GRUB boot menu.
3.  **Prepare the 1TB 970 EVO Plus for FHS Mounts:**
    - Your old 1TB Samsung 970 EVO Plus (now residing on the GRAUGEAR card in `PCIEX16_3`) still contains the old cloned Windows partitions. We must wipe it to make it your unified development drive.
    - Open **KDE Partition Manager** (or use `gparted`/`fdisk` in terminal).
    - Identify the 1TB Samsung 970 EVO Plus (ensure you do not target your new 2TB WD_BLACK!).
    - Create a new GPT Partition Table on the 1TB drive.
    - Create a single, large **NTFS** partition on it. Format it and label it **`projects_vault`**.
4.  **UUID Extraction & Mount Configuration:**
    - Extract the new partition's UUID:
      ```bash
      sudo blkid /dev/nvmeXn1p1
      ```
    - Open `/etc/fstab` with root privileges:
      ```bash
      sudo nano /etc/fstab
      ```
    - Map the drive to your clean FHS-compliant mount point (**`/srv/projects`**):
      ```text
      UUID=YOUR_NEWLY_EXTRACTED_UUID   /srv/projects   ntfs3   defaults,noatime,uid=1000,gid=1000,fmask=0113,dmask=0002,nofail   0   2
      ```
    - Create the directories for your codebases and Obsidian notes:
      ```bash
      sudo mkdir -p /srv/projects/workspace
      sudo mkdir -p /srv/projects/second-brain
      sudo chown -R 1000:1000 /srv/projects
      ```
    - Drop your clean terminal symlinks into your home folder:
      ```bash
      ln -s /srv/projects/workspace ~/workspace
      ln -s /srv/projects/second-brain ~/second-brain
      ```

You are now operating inside the absolute pinnacle of high-performance, bare-metal local development. Your boot OS runs uncompromised, your databases are physically segregated, and your entire Git codebase and personal Markdown Second Brain sit on a dedicated 1TB NVMe fast-lane accessible instantly from both worlds!
