## Context

History is loaded and saved by a single component: `ConversationMemoryMiddleware` (`internal/adk/middleware/conversation_memory.go`). Its `BeforeModelRewriteState` prepends stored messages to the model input on every request, and `doSave`/`buildConversation` persist them — at full fidelity, including `tool_use`/`tool_result` pairs and reasoning content. As sessions grow, this replayed history inflates tokens (cost) and dilutes attention (quality).

A `HistoryManager` + `HistoryStage` exist under `internal/core/application/usecases/response/` with sliding-window/token-limit strategies, but their output is discarded: `response_usecase.go:85` binds `ResponsePipeline.Execute`'s second return value to `_`. So history trimming was scaffolded but never wired in. The middleware is the only active path; this design targets it directly.

Constraints set during exploration:
- The save path's core mechanics stay frozen (full-fidelity storage is the source of truth).
- Summarization is acceptable as an additive, best-effort side channel triggered at save time.
- The summary is persisted on the `conversations` row.

## Goals / Non-Goals

**Goals:**
- Reduce replayed context tokens per query without losing information (storage stays full-fidelity).
- Keep replayed context small via a per-turn question/answer projection, so the read path never hydrates the large full-fidelity `messages` array.
- Provide optional, configurable precomputed summarization for long sessions.
- Remove the misleading dead `HistoryStage`/`history` code so the middleware is the unambiguous home of history logic.

**Non-Goals:**
- No changes to the full-fidelity `messages` array storage (the `question`/`answer` projection columns are additive).
- No reasoning-model-specific handling beyond the save-time `ReasoningContent`/`<think>` scrub applied to the projection.
- No separate `used_chunk_ids` dedup set — the projection excludes old chunk content from replay by construction.
- No six-tier memory; three zones only.
- No retrieval-side dedup (would harm same-question reuse).

## Decisions

### Decision 1: Question/answer projection; replay reads the projection
A per-turn projection (`question` = user input, `answer` = scrubbed final assistant response) is written to new `messages` columns at save time. Replay synthesizes one user + one assistant message per turn from these columns and never loads the `messages` array. The full-fidelity `messages` array is left untouched and remains the execution trace for debugging/observability.
- *Alternative (earlier choice, revised):* transform at read time by stripping the hydrated `messages` array. Rejected — it pays the cost of hydrating and iterating a large array on every request only to discard most of it, and re-strips on every replay.
- *Alternative:* store only the reduced form and drop the array. Rejected — it loses the agent trace irreversibly, including the observability used to debug agent behavior.

### Decision 2: Summary precomputed at save time, persisted on `conversations`
When a turn commits and a threshold is crossed, a detached goroutine reads committed messages and calls a cheap chat model to produce a summary, then `UPDATE conversations SET summary, summary_through_seq`. Read path loads the precomputed summary — no LLM call on the hot path.
- *Trigger point:* the tail of `doSave`, after `conversationRepo.Save` returns nil — guarantees the worker reads committed data. The single appended `if m.summaryWorker != nil { go ... }` is the only edit to the save path body; `buildConversation` and `WrapModel` are unchanged.
- *Alternative:* synchronous summarization in `BeforeModelRewriteState`. Rejected — adds 1–3s latency before first token on every request crossing the threshold.
- *Store location:* two nullable columns on `conversations` (`summary TEXT`, `summary_through_seq INT`), per decision. *Alternative:* a separate `conversation_summaries` table. Rejected for now (simpler; can split later if versioned summaries are needed).

### Decision 3: Separate `SummaryConfig` block, disabled by default
Mirrors the existing `ChatConfig`/`EmbeddingConfig` flat-struct pattern. Builds a `*config.ChatConfig` view and reuses `model.CreateToolCallingChatModel` — no new factory or provider path. `SUMMARY_ENABLED=false` (default) means a nil worker and zero behavior change.
- *Validation:* provider/model `required_with=Enabled`, so an off-by-default config validates without those set.

### Decision 4: Three zones, no six-tier architecture
Zone 1 = precomputed summary (older turns); Zone 2 = recent turns replayed from the question/answer projection with a SQL-pushed sliding window; Zone 3 = current turn untouched at full fidelity. Session-memory extraction and a separate compressed tier are deferred until a measured gap.

### Decision 5: `summary_through_seq` is a sequence number, not a turn count
Makes the read predicate exact (`messages WHERE sequence_num > summary_through_seq`) and immune to batch off-by-one.

### Decision 6: Remove dead `HistoryStage` graph before adding new logic
Leaf-first: delete `history_stage.go`, `history_stage_test.go`, `history/manager.go`; then trim `HistoryStage` interface/field/param and `Execute`'s second return from `pipeline.go`; remove the `historyManager` field + `historyConfig` param from `response_usecase.go`; drop the `historyConfig` wiring in `cmd/serve.go`; fix `pipeline_test.go`/`response_usecase_test.go`.
- *Why before new work:* removes the wrong target (a maintainer might "fix" HistoryStage, which does nothing). Shippable independently; zero behavior change.

### Decision 7: Reasoning scrubbed once, at projection write
`answer` is scrubbed of `ReasoningContent` and inline `<think>` tags at save time by a single `stripThinkTags` helper. This is the only place scrubbing runs, so replay can never carry reasoning forward regardless of whether the producing model routes thinking into a separate channel (DeepSeek-style) or inline within content (Qwen-style).
- *Alternative:* scrub on read. Rejected — it runs per replay and is easy to bypass with a future read-path change; the stored projection is already clean.

### Decision 8: No backward compatibility
Replay assumes `question`/`answer` are populated. A migration backfills both columns from the existing `messages` array for current rows; there is no read-path fallback for missing projections. This keeps the read path a single, simple shape.
- *Alternative:* fall back to array-strip when a projection is null. Rejected — it doubles the read-path surface and resurrects the strip logic we removed.

### Decision 9: Summary worker reads the projection
The worker summarizes covered turns from their `question`/`answer` projection, not the `messages` array. The summary captures "what was discussed" (Q&A), which is the right grain for context compression; the full array is reserved for debug/observability only.
- *Alternative:* summarize from the full array for richer input. Rejected — tool chatter and reasoning re-introduce the noise the summary exists to compress.

## Risks / Trade-offs

- [Summary worker reads stale data on failure] → Triggered post-commit only; on error it logs and leaves `summary` NULL; read path falls back to projection + window. Raw data is always intact (frozen save path).
- [Projection missing on a row] → No read-path fallback by design; the migration backfills existing rows and save always populates new rows. A null projection is a bug, not a supported state.
- [Extra DB column on hot `conversations` row] → Nullable, written only by the worker. Write/read overhead negligible; row already small (session metadata only).
- [Summary model cost/availability] → Separate config + key isolates failures and budget; `Enabled` flag disables entirely.
- [Breaking constructor signature] → `NewResponseUseCase` and `Execute` signatures change; single caller (`cmd/serve.go`) plus tests. No interface break (`chat.ResponseUseCase` unchanged).
- [Threshold defaults are guesses] → Exposed via config (`min_seq`, `batch_size`, `keep_recent`); tune from token logs after measurement phase.

## Migration Plan

1. Ship dead-code removal first (own commit; behavior-neutral).
2. Add `SummaryConfig` + migration adding nullable `conversations` columns (no-op when disabled).
3. Add `question`/`answer` columns to `messages` with a backfill from the existing array.
4. Populate the projection at save; switch replay to read the projection with a SQL-pushed window.
5. Add summary worker + trigger (reads the projection); enable via env.
- *Rollback:* disable `SUMMARY_ENABLED`; summary columns remain nullable. Projection columns are additive and always populated, so disabling summarization does not affect replay.

## Open Questions

- Default `min_seq`/`batch_size`/`keep_recent` values — confirm from Phase 0 token logs.
- Whether to cap `KeepRecent` relative to model context window dynamically — deferred; static config for now.
