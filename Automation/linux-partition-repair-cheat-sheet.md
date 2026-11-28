# Linux Partition Administration & Repair Cheat Sheet

**Systems-Administrator-Grade Diagnostic & Recovery Reference**

This cheat sheet is designed as a quick-reference companion for your workbench. Keep it on hand during disk migrations, partition scaling, or emergency filesystem repairs under Kubuntu or any live Linux recovery environment (such as a Clonezilla shell or Ubuntu Live USB).

---

## 1. Disk & Partition Discovery

Before running destructive write commands, verify disk identities, partition UUIDs, and sector alignments.

### List Block Devices

```bash
lsblk -o NAME,FSTYPE,SIZE,LABEL,UUID,MODE,OWNER
```

- **`-o`**: Displays clean, custom columns. Identifies partition labels, UUIDs, and physical sizes immediately.

### Inspect Raw Disk Details & Partition Tables

```bash
sudo parted -l
```

- Displays partition table type (GPT or MBR), alignment status, and sector layout for all physical drives.

### Query Block IDs & UUIDs

```bash
sudo blkid
```

- Outputs the exact UUID and filesystem type for all partitions. Critical for verifying `/etc/fstab` mappings.

### Check Smart Health (NVMe Specific)

```bash
sudo smartctl -a /dev/nvme0
```

- Queries active temperature, percentage used (silicon wear), media errors, and unsafe shutdowns.

---

## 2. Partition Table Manipulation (`gdisk`)

Use `gdisk` (GPT fdisk) for modern GUID Partition Table (GPT) disks. Never use legacy `fdisk` on GPT disks.

### Launch Interactive Session

```bash
sudo gdisk /dev/nvme0n1
```

### Essential Interactive Command Keys:

- **`p`**: Print the partition table (displays partition numbers, start/end sectors, and UUIDs).
- **`v`**: Verify disk integrity (checks for overlapping partitions, misaligned sectors, or corrupted GPT headers).
- **`d`**: Delete a partition (releases its sector range; does not erase data blocks).
- **`n`**: Create a new partition (prompts for sector alignment; defaults to optimal 2048-sector alignment).
- **`t`**: Change partition type (e.g., `8300` for Linux filesystem, `0700` for Microsoft basic data, `8200` for Linux swap).
- **`x`**: Enter Expert Mode (required for advanced manipulations like modifying partition UUIDs).
- **`w`**: Write partition table to disk and exit (this commits changes permanently; cannot be undone!).
- **`q`**: Quit without saving changes.

### Backup and Restore Partition Table Headers

- **Backup GPT to file:**
  ```bash
  sudo sgdisk --backup=nvme0_backup.gpt /dev/nvme0n1
  ```
- **Restore GPT from file:**
  ```bash
  sudo sgdisk --restore=nvme0_backup.gpt /dev/nvme0n1
  ```

---

## 3. Filesystem Repairs & Integrity Checks

Always unmount partitions before running physical integrity checks to prevent severe metadata corruption.

### Repair NTFS Partitions (Windows)

If Windows was shut down cleanly (hibernation/Fast Startup disabled) but the Linux kernel still flags the drive as "dirty" or read-only, force a metadata reset:

```bash
sudo ntfsfix -d /dev/nvme1n1p1
```

- **`-d`**: Clears the "dirty" flag from the NTFS metadata, allowing the Linux `ntfs3` driver to mount it with full read/write privileges immediately.

### Check & Repair Ext4 Partitions

```bash
sudo e2fsck -fvy /dev/sda1
```

- **`-f`**: Forces check even if the filesystem is flagged clean.
- **`-v`**: Verbose logging.
- **`-y`**: Automatically answers "yes" to all block repair prompts (ideal for automated headless recovery).

---

## 4. Scaling & Resizing Filesystems

When migrating to a larger physical drive (such as your new 2TB WD_BLACK), you must expand both the physical partition container and the underlying filesystem logical blocks.

### Phase 1: Expand the Physical Partition Container

Use `parted` in non-interactive CLI mode to instantly scale a partition boundary to fill the physical disk:

```bash
sudo parted /dev/nvme0n1 resizepart 1 100%
```

- Expands Partition **1** on `/dev/nvme0n1` to consume all remaining unallocated sectors up to 100% of the drive.

### Phase 2: Scale the Filesystem (Online Resizing)

Once the partition container is expanded, scale the actual data layer.

- **For Ext4 Filesystems (Can be run online while mounted!):**

  ```bash
  sudo resize2fs /dev/sda1
  ```

  _Resizes the Ext4 filesystem to match the full size of its physical partition container automatically._

- **For NTFS Filesystems (Requires raw block expansion in Linux):**
  ```bash
  sudo ntfsresize -x /dev/nvme0n1p1
  ```
  _Executes a high-safety volume expansion to match the container boundary. Windows will perform a quick chkdsk on next boot to re-index._

---

## 5. Mounting & Troubleshooting Filesystem Locks

### Force Mount a Stubborn NTFS Partition (Read-Only Recovery Mode)

If a Windows partition is locked by a dirty hibernation state and you desperately need to pull files out without booting Windows:

```bash
sudo mount -t ntfs3 -o ro,noload /dev/nvme0n1p1 /mnt
```

- **`ro`**: Strictly enforces read-only safety.
- **`noload`**: Prevents the `ntfs3` driver from attempting to replay the NTFS transaction journal, mounting the raw disk as-is.

### Find Which Process is Locking a Mount Path

If you try to unmount a drive and get `target is busy`:

```bash
sudo fuser -vmu /srv/projects
```

- Displays the exact Process ID (PID), user, and command currently locking files inside `/srv/projects`.

### Force Kill All Locks on a Mount Path

```bash
sudo fuser -k -9 /srv/projects
```

- Sends `SIGKILL` (`-9`) to every active process accessing the directory, allowing for an immediate, safe unmount.
