# Multi-Agent Falsification Framework: System Architecture

This document details the system architecture for an AI reasoning framework designed around Karl Popper’s principle of falsification. The system utilizes local Large Language Models (LLMs) executing distinct roles (Proponent vs. Critic) to ensure that claims, hypotheses, and context scaffolding are rigorously challenged and validated before being accepted.

---

## 1. System Landscape (Mermaid Diagram)

```mermaid
graph TD
    %% User Input & Initialization
    User([User / System Input]) -->|1. Submit Hypothesis / Claim| ContextEngine[Context & Scaffolding Manager]
    
    %% Context Handling
    ContextEngine -->|2. Formulate Prompt & Constraints| Proponent[Proponent Agent<br/><b>Model: Qwen 3.8-27B</b>]
    
    %% Proponent Subsystem
    subgraph Proponent_Subsystem [Proponent Processing]
        Proponent -->|3. Generate Structured Hypothesis & Argument| ReasoningEngine[Reasoning & Evidence Scaffold]
    end
    
    %% Argument Submission to Critic
    ReasoningEngine -->|4. Pass Argument Structure| Critic[Critic Agent / Falsifier<br/><b>Model: Phi-4</b>]
    
    %% Critic Subsystem
    subgraph Critic_Subsystem [Falsification Processing]
        Critic -->|5. Test Counter-Examples & Logical Boundaries| FalsificationTester{Is Claim Testable & Falsifiable?}
        FalsificationTester -->|No| UnfalsifiablePath[Flag as Metaphysical / Unfalsifiable]
        FalsificationTester -->|Yes| RefutationCheck{Counter-Example Found?}
    end
    
    %% Feedback Loop and Resolution
    RefutationCheck -->|Yes: Refuted| FeedbackLoop[Generate Counter-Evidence & Critiques]
    FeedbackLoop -->|6. Revision Request| Proponent
    
    RefutationCheck -->|No: Survived Refutation| ValidatedPath[Validated Provisional Conclusion]
    
    %% Final Outputs
    UnfalsifiablePath -->|7a. Return Refusal / Non-Empirical Label| Output[System Output]
    ValidatedPath -->|7b. Return Corroborated Theory & Scaffold| Output
    
    %% Resource Management Context
    subgraph Hardware_Allocation [Resource Offloading Engine]
        GPU[(24 GB VRAM GPU)] --- Offloader[llama.cpp / vLLM CPU Offloader]
        Offloader --- RAM[(128 GB System RAM)]
    end
```

---

## 2. Architecture Breakdown & Component Roles

### 2.1 Input & Context Scaffolding Manager
* **Role:** Pre-processes user queries, sets epistemological boundaries, and maintains context structures.
* **Function:** Formulates structured prompts that require explicit claims, assumptions, and proposed verification methods.

### 2.2 Proponent Agent
* **Assigned Model:** `Qwen 3.8-27B`
* **Purpose:** Generates comprehensive arguments, forms conjectures, and constructs logical scaffolding.
* **Characteristics:** High generative capacity, broad knowledge base, capable of synthesizing complex multi-step reasoning.
* **Output:** A structured JSON object containing:
  1. Primary Thesis/Claim
  2. Testable Hypotheses
  3. Supporting Evidence & Logical Deductions

### 2.3 Critic Agent (Falsifier)
* **Assigned Model:** `Phi-4`
* **Purpose:** Acts as a strict adversary based on Popperian falsification principles.
* **Characteristics:** High logical precision, strong adherence to constraints, optimized for deduction and edge-case detection.
* **Tasks:**
  1. **Falsifiability Verification:** Determines if the claim can even be tested against empirical boundaries or logical counter-examples.
  2. **Refutation Attempt:** Searches for edge cases, logical contradictions, or counter-examples.
* **Output:** Critiques detailing specific points of failure or corroboration metrics.

### 2.4 Control & Feedback Loop
* **Max Revision Threshold:** Configurable limit (e.g., 3-5 iterations) to prevent infinite loops between Proponent and Critic.
* **Terminal States:**
  * **Corroborated:** The thesis survived rigorous refutation attempts; returned as a provisionally accepted conclusion.
  * **Unfalsifiable:** The proposition cannot be empirically or logically tested; returned with an explicit non-empirical label.
  * **Rejected:** The thesis was directly refuted and the Proponent failed to reconstruct a valid alternative.

---

## 3. Hardware & Offloading Strategy

To run `Qwen 3.8-27B` alongside `Phi-4` on a single 24GB GPU and 128GB System RAM:

1. **VRAM Prioritization:** 
   * Active inferencing model (e.g., `Phi-4` during evaluation or layers of `Qwen 3.8-27B`) resides in the 24GB GPU VRAM.
2. **CPU/RAM Offloading:**
   * Quantized models (e.g., GGUF format via `llama.cpp` or `Ollama`) offload non-active layers to the 128GB system RAM using the 12-core CPU for processing overhead.
3. **Sequential Execution:**
   * Agents execute sequentially rather than concurrently to prevent GPU VRAM thrashing and maximize performance during individual generation phases.