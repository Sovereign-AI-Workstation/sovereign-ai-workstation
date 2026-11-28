---
type: note
scope: Reframe
subject: "AI Workflow Operating Model"
initiative:
domain:
artifact: process-definition
status: draft
owner: Valdemar Lemche
concepts:
  - ai-workflow
  - knowledge-management
  - tooling
  - value-stream
tags: [tooling, local-ai, ai-workflow, process-definition, mermaid]
knowledge_tier: REFERENCE
source_type: methodology
semantic_weight: 3
capabilities: []
technologies: []
adrs: []
sources:
  - "Structuring AI Workflow Brain Dump"
date: 2026-08-30
aliases:
  [AI Workflow Operating Model, Personal AI Operating Model, How I Work With AI]
title: AI Workflow Operating Model
linter-yaml-title-alias: AI Workflow Operating Model
date created: Sunday, August 30th 2026, 8:40:00 am
date modified: Sunday, August 30th 2026, 8:40:00 am
---

# AI Workflow Operating Model

_How research becomes a shareable outcome: a four-stage value stream run across five AI partners, with an Obsidian vault as the system of record and Markdown + Mermaid as the exchange contract._

> [!NOTE]
> **What this note is**
> A structured account of a working method that already exists and runs daily. It is descriptive, not aspirational — every stage below is something currently done, captured from a dictated brain dump on 30 August 2026. Where the source is ambiguous, that is flagged in [Open Points](#open-points) rather than smoothed over.

---

## 1. The Shape of It

The method is a **value stream, not a toolchain**. The tools change; the four stages have not.

| #   | Stage        | Question it answers                                 | Primary partner  | Exit condition                                                                    |
| :-- | :----------- | :-------------------------------------------------- | :--------------- | :-------------------------------------------------------------------------------- |
| ①   | **Discover** | What is true about this subject, and who says so?   | NotebookLM       | A grounded source set and a knowledge scaffold I trust                            |
| ②   | **Capture**  | How do I make this durable and portable?            | — (mechanical)   | Sources, transcript and studio outputs are in the vault as Markdown + attachments |
| ③   | **Refine**   | What does this actually mean, and at what altitude? | Claude · Fable 5 | An argument, not a pile of notes                                                  |
| ④   | **Produce**  | What do I hand to other people?                     | Claude · Fable 5 | Deck, document, diagram — audience-appropriate                                    |

Two properties matter more than the stage list:

- **The vault is the boundary.** Stage ② exists purely to move knowledge out of a vendor's session state and into plain text on disk. Everything after ② operates on files, not on chat history.
- **The loop runs backwards.** Stage ③ routinely reaches back into ① for regenerated visual aids, and ④ into ① when synthesis exposes a gap. This is not rework; it is the method working.

---

## 2. End-to-End Pipeline

```mermaid
---
config:
  theme: 'neo'
---
flowchart LR

%% =========================================================
%% STAGE 1 - DISCOVER
%% =========================================================
subgraph S1["① DISCOVER — Research"]
direction TB
A1["Frame the subject"]
A2["NotebookLM<br/>deep research"]
A3["Expand the source set"]
A4["Investigative chat<br/>build the scaffolding"]
A5["Studio outputs<br/>report · data table · slides<br/>debate audio · video"]
A1 --> A2 --> A3 --> A4 --> A5
A4 -.->|"widen sources"| A2
end

%% =========================================================
%% STAGE 2 - CAPTURE
%% =========================================================
subgraph S2["② CAPTURE — Archive"]
direction TB
B1["Source list + URLs<br/>→ single Markdown file"]
B2["Full chat log<br/>→ single Markdown file"]
B3["Studio binaries<br/>audio · video · decks"]
B4["Obsidian vault"]
B1 --> B4
B2 --> B4
B3 --> B4
end

%% =========================================================
%% STAGE 3 - REFINE
%% =========================================================
subgraph S3["③ REFINE — Synthesise"]
direction TB
C1["Claude Cowork<br/>operating on the vault"]
C2["Restructure · dedupe<br/>link · challenge"]
C3["Fable 5<br/>find the non-obvious<br/>set the altitude"]
C1 --> C2 --> C3
end

%% =========================================================
%% STAGE 4 - PRODUCE
%% =========================================================
subgraph S4["④ PRODUCE — Publish"]
direction TB
D1["PowerPoint"]
D2["Word · PDF"]
D3["Diagrams<br/>Mermaid · SVG"]
end

S1 --> S2 --> S3 --> S4
S3 -.->|"regenerate visual aids"| S1
S4 -.->|"gap exposed → new question"| S1
```

> [!NOTE]
> **Why the handoff at ② is the load-bearing step**
> NotebookLM is excellent at building a grounded source set and poor at being a permanent home. Copying the source list, the entire chat log and the studio outputs into the vault converts a session into an asset. Skip it and the research evaporates when the notebook is archived.

---

## 3. The Partner Model

Each tool is hired for a role, not for a feature list. The roles are stable even as the models are replaced.

| Role                     | Partner                  | What it is genuinely best at                                                                                                              | Where it is used       |
| :----------------------- | :----------------------- | :---------------------------------------------------------------------------------------------------------------------------------------- | :--------------------- |
| **Research partner**     | NotebookLM               | Deep research, source expansion, grounded answering, and generating visual/audio aids better than anything else in the set                | ① and on demand from ③ |
| **Intellectual partner** | Fable 5                  | Drawing connections I cannot see myself; compressing complex matter to the altitude a senior management team finds worth their time       | ③ and ④                |
| **Writing partner**      | Claude (Sonnet / Opus)   | Going deep into the material as a collaborator — expanding the horizon rather than confirming it; refinement and deliverable construction | ③ and ④                |
| **Technical partner**    | Gemini                   | Technical reasoning and lookup alongside the notebook                                                                                     | ① and ③                |
| **Technical assistance** | M365 Copilot             | Quick queries: a glossary entry, a quote, a definition, a fast fact                                                                       | Any stage, out-of-band |
| **Technical assistance** | GitHub Copilot + VS Code | Scripts, CSS, vault automation, post-processing code                                                                                      | ② and ③                |

```mermaid
---
config:
  theme: 'neo'
---
flowchart TB

ME(["Architect<br/>editor-in-chief · sole decision-maker"])

subgraph RP["Research partner"]
NB["NotebookLM<br/>sources · grounding · visual aids"]
end

subgraph IP["Intellectual partner"]
FB["Fable 5<br/>connections I can't see<br/>senior-management altitude"]
end

subgraph WP["Writing partner"]
CL["Claude Sonnet / Opus<br/>deep collaboration<br/>refinement · deliverables"]
end

subgraph TP["Technical partner &amp; assistance"]
GM["Gemini<br/>technical reasoning"]
MS["M365 Copilot<br/>quick queries · glossary · quotes"]
GH["GitHub Copilot + VS Code<br/>scripts · CSS · automation"]
end

ME --> NB
ME --> FB
ME --> CL
ME --> GM
ME --> MS
ME --> GH

NB -.->|"sources + transcript"| CL
CL <-.->|"challenge · expand"| FB
GH -.->|"tooling that maintains the vault"| CL
```

> [!IMPORTANT]
> **The two roles that are not interchangeable**
> **Claude** is retained for collaboration that expands the horizon — criticism in the useful sense, going deeper into material rather than summarising it. **Fable 5** is retained because it reliably produces structure at a level a smart senior audience does not already know. These are different jobs. Substituting one for the other degrades a different thing each way.

---

## 4. Artefact and Format Flow

The vault is the system of record. **Markdown and Mermaid are the exchange contract** — the reason the method survives a tool being replaced.

- **Markdown** buys platform independence: readable and editable anywhere, diffable in git, parseable by every model and agent in the set without a converter.
- **Mermaid** buys diagrams that are _text_: versioned with the note, reviewable in a diff, regenerable by a model, and never orphaned from the argument they illustrate.
- **Binaries** (audio, video, decks, images) are attachments with catalogue notes — referenced from Markdown, never the carrier of meaning.

```mermaid
---
config:
  theme: 'neo'
---
flowchart LR

subgraph SRC["Outside the vault"]
direction TB
X1["Web sources<br/>papers · PDFs · pages"]
X2["NotebookLM chat"]
X3["Studio outputs<br/>audio · video · decks"]
end

subgraph BOUND["Exchange contract"]
direction TB
F1["Markdown<br/>platform-independent text"]
F2["Mermaid<br/>diagrams as text"]
F3["Binaries + catalogue notes"]
end

subgraph VAULT["Obsidian vault — system of record"]
direction TB
V1["Sources.md<br/>list + URLs"]
V2["Chat transcript"]
V3["Curated notes<br/>frontmatter · wikilinks"]
V4["Attachments/"]
end

subgraph OUT["Deliverables"]
direction TB
O1["PowerPoint"]
O2["Word · PDF"]
O3["Rendered diagrams"]
end

X1 --> F1
X2 --> F1
X3 --> F3
F1 --> V1
F1 --> V2
F1 --> V3
F2 --> V3
F3 --> V4
V3 --> O1
V3 --> O2
V3 --> O3
F2 --> O3
```

Related: [Ch 7 — Obsidian Knowledge Management](../Handbook/07_Obsidian_Knowledge_Management_and_Git_Sync.md) covers the physical and sync layer beneath this — shared NVMe, cross-OS mount, git audit loop.

---

## 5. Decision Logic — Which Partner, When

The routing is not by tool preference. It is by **what kind of answer is needed** and **who will read it**.

```mermaid
---
config:
  theme: 'neo'
---
flowchart TB

Q{"What do I need<br/>right now?"}

Q -->|"A body of knowledge<br/>I don't have yet"| G1{"Do I have<br/>trustworthy sources?"}
G1 -->|No| NB["NotebookLM<br/>deep research → build the source set"]
G1 -->|Yes| CL["Claude<br/>work the material"]

Q -->|"One fact, quote<br/>or glossary entry"| MS["M365 Copilot<br/>quick lookup"]

Q -->|"Code, script, CSS<br/>or vault automation"| GH["GitHub Copilot in VS Code"]

Q -->|"Sense from what<br/>I already have"| G2{"Who reads<br/>the output?"}
G2 -->|"Me — go deeper"| CL
G2 -->|"Senior management"| FB["Fable 5<br/>strip the obvious<br/>keep the insight"]

Q -->|"A visual aid"| G3{"Must it live<br/>in the vault?"}
G3 -->|Yes| MM["Mermaid in Markdown<br/>versioned · diffable"]
G3 -->|"No — polish matters more"| NBV["NotebookLM visual aids<br/>regenerate on demand"]

NB --> CL
CL --> FB
```

Three rules fall out of the diagram:

1. **A quick query never enters the pipeline.** Glossary entries and quote lookups go to M365 Copilot and come straight back. Routing them through NotebookLM is overhead.
2. **Audience selects the synthesis partner.** Deeper-for-me is Claude. Sharper-for-them is Fable 5.
3. **Vault-resident diagrams are Mermaid, full stop.** Polish is a reason to use NotebookLM's generator — but the output is then an attachment, not the source of truth.

---

## 6. Stage Detail

### ① Discover — NotebookLM as research partner

Every project starts here, regardless of domain — enterprise architecture, legal and compliance, or how a car performs. The sequence is: ask for research or deep research on the subject, expand the source list from what comes back, then run a long, thorough investigative chat against those sources until the scaffolding of knowledge is built.

On exit, ask the notebook for the full output set:

- **Sources list** — with URLs
- **Data table** — the structured extract
- **Report** — the prose synthesis
- **Slides, two kinds** — visually pleasing for illustration, and technical for PowerPoint
- **Audio / podcast** — preferring critiques and debates over summaries, on one subject or across the project
- **Video** — to make the subject accessible to people who want a lighter way in

> [!TIP]
> **Debate over summary**
> Asking for critique and debate rather than a summary is the highest-yield instruction in the stage. A summary tells you what the sources say; a debate tells you where they disagree — which is where the architecture question usually is.

### ② Capture — into the vault

Mechanical, and deliberately so:

1. Generate the complete source list **with URLs** → one Markdown file.
2. Copy the **entire chat log** → one Markdown file.
3. Copy **all relevant studio outputs** — audio, video, decks — into the vault as attachments.

### ③ Refine — Claude Cowork over the vault

Claude Cowork is given access to the vault and takes over. It refines the data, restructures notes, and builds better slides than the notebook does. The jump to **Fable 5** often happens directly here rather than after Claude — when what is needed is a model that draws connections not visible from inside the material.

NotebookLM stays reachable throughout: it remains the better generator of visual aids, so ③ loops back to ① for those rather than forcing Claude to produce them.

### ④ Produce — deliverables for a broader audience

Claude and Fable 5 produce the PowerPoints, Word documents and diagrams that leave the vault. The test applied to senior-management material: **they do not want to hear the obvious** — they are typically quite smart themselves, and the value is in what they do not already know.

---

## 7. Architectural Observations

> [!WARNING]
> **This is a SaaS-resident workflow with local-drive access**
> Every partner in the model is a hosted service. What keeps it sovereign-adjacent is stage ②: the vault, in plain text, on local disk, under git. That is the only part of the method that would survive every vendor in the list disappearing — which is precisely the argument developed in [the Sovereign AI Workstation Handbook](../Handbook/00_Overview_and_Architecture.md) and [the Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) sitting alongside this note. The two are not in conflict; the handbook describes where this pipeline could run if the SaaS layer had to be replaced.

- **Single point of dependency:** stage ① is entirely NotebookLM. There is no described fallback for source discovery if it degrades.
- **Stage ② is manual.** Copying source lists, transcripts and binaries by hand is the highest-friction, most-skippable step in a method whose durability depends on it. It is the obvious candidate for GitHub Copilot automation.
- **The exchange contract is the real asset.** Markdown + Mermaid is what makes the partners swappable. Any future tool that cannot read or emit both should be treated as a downgrade regardless of its capabilities.

---

## Open Points

- [ ] **Confirm the canonical product name for "Fable 5."** The source is a dictated transcript that garbled several other terms ("co-work", "co-pilot people 5"); the name should be verified before this note is shared.
- [ ] **Resolve the Claude / Fable 5 role overlap.** The source describes Claude as an intellectual partner in one place and as the writing partner in the final analogy, with Fable 5 as the intellectual partner. This note carries both readings; the split above is an interpretation, not a quotation.
- [ ] **Decide whether stage ② should be automated**, and if so whether the automation lives in the vault's `scripts/` folder.
- [ ] **Name a fallback research partner** for stage ①.

---

## Provenance

Derived from Structuring AI Workflow Brain Dump — a dictated Gemini session captured 30 August 2026. That note is retained verbatim as the raw source; this note is the structured reading of it.

**Related:** [00_Sovereign_AI_Workstation_Handbook_Overview](../Handbook/00_Overview_and_Architecture.md) ∙ [07_Obsidian_Knowledge_Management](../Handbook/07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) ∙ [Platform Specification](Platform%20Specification.md)
