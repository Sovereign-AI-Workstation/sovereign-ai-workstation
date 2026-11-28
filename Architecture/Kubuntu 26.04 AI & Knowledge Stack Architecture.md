# Kubuntu 26.04 AI & Knowledge Stack Architecture

An integrated, privacy-focused productivity and knowledge management system built on **Kubuntu 26.04 LTS**, linking **Obsidian**, **Rclone**, **Google Drive**, **Claude**, and **Google Gemini / NotebookLM**.

---

## 1. System Architecture Diagram

```mermaid
graph TD
    subgraph Local Environment [Kubuntu 26.04 Workstation]
        A[Obsidian Vault] -->|Local Disk Writes| B[Local Directory /home/user/GoogleDrive]
        B -->|VFS Read/Write Cache| C[Rclone Mount Daemon]
    end

    subgraph Sync Layer [Virtual File System]
        C <-->|Encrypted FUSE Drive Sync| D[Google Drive Cloud Storage]
    end

    subgraph AI Processing Layer [Cloud & SaaS Engines]
        D <-->|Direct GDrive Integration| E[Claude Projects / Claude.ai]
        D <-->|Import Docs, PDFs, Notes| F[Gemini NotebookLM]
        A .->|Direct API Extensions| G[Gemini & Claude API via Plugins]
    end

    style Local Environment fill:#1e1e2e,stroke:#cba6f7,color:#cdd6f4
    style Sync Layer fill:#181825,stroke:#89b4fa,color:#cdd6f4
    style AI Processing Layer fill:#11111b,stroke:#a6e3a1,color:#cdd6f4
```

## 2. Complete Component Breakdown

### A. Local Layer (Kubuntu 26.04 & Obsidian)

- **Obsidian:** Serves as the primary local markdown interface for atomic note-taking, daily logs, and knowledge graphs.

- **Storage Location:** All notes reside inside a designated directory (`/home/user/GoogleDrive/ObsidianVault`).

- **Local Plugins:**
  - _Smart Connections / Text Generator:_ Connects Obsidian directly to Anthropic (Claude) and Google (Gemini) API keys for inline completions and semantic note queries without uploading whole vaults manually.

### B. Virtual File System Layer (Rclone Mount)

- **Rclone Daemon:** Runs as a background `systemd` user service (`rclone-mount.service`).

- **FUSE Integration:** Mounts remote Google Drive cloud storage to a local path (`~/GoogleDrive`) using `fuse3`.

- **VFS Cache Mode (`--vfs-cache-mode full`):**
  - Staging local changes instantly so Obsidian suffers no network write delays.

  - Synchronizes file edits to Google Drive in background bursts.

  - Caches remote directory metadata (`--dir-cache-time 168h`) to keep Dolphin file navigation fast.

### C. Cloud Storage Layer (Google Drive)

- **Central Repository:** Acts as the single source of truth for raw markdown notes, attached images, research PDFs, and exported documents.

- **Cloud Sync:** Bridges the local Linux environment with external SaaS web platforms.

### D. AI & Synthesis Engines (Claude & NotebookLM)

- **Claude (claude.ai & Projects):**
  - Reads files directly from Google Drive via native Google Drive authorization.

  - Analyzes synced Obsidian notes, strategic drafts, and source materials inside Claude Projects.

- **Google Gemini / NotebookLM:**
  - Pulls Google Docs, PDFs, and Obsidian markdown exports from Google Drive.

  - Pre-indexes documents into grounded knowledge notebooks to generate audio summaries, citations, and multi-document synthesis.

## 3. Operations & Maintenance Quick Sheet

| **Action**              | **Command / Procedure**                         |
| ----------------------- | ----------------------------------------------- |
| **Check Mount Status**  | `systemctl --user status rclone-mount.service`  |
| **Restart Sync Engine** | `systemctl --user restart rclone-mount.service` |
| **View Sync Logs**      | `tail -f ~/.config/rclone/rclone-mount.log`     |
| **Unmount Safely**      | `fusermount3 -u ~/GoogleDrive`                  |
