## Why

Multi-turn RAG sessions replay full-fidelity history on every request — `tool_result` chunks, reasoning blocks, and entire past turns. This inflates per-query tokens (cost) and dilutes model attention (answer quality) as sessions grow, because the read path hydrates and iterates the large `messages` JSONB array even though only the user input and the final answer are useful to the model. A `HistoryManager` with sliding-window/token-limit strategies existed but was never wired into the execution path, so history trimming was effectively absent.

## What Changes

- Add a per-turn **question/answer projection** (`question`, `answer` columns on the `messages` table), written at save time: `question` = the user input for the turn; `answer` = the final assistant response with reasoning content and inline `<think>` tags scrubbed. The full-fidelity `messages` array stays untouched and remains the execution trace for debugging/observability.
- Switch replay to **read the projection**: synthesize exactly one user message and one assistant message per past turn directly from `question`/`answer`. The read path no longer hydrates, iterates, or strips the `messages` array — tool messages, tool calls, reasoning, and intermediate assistant messages are excluded by construction.
- Push the sliding window into the SQL query (`sequence_num > summary_through_seq ORDER BY sequence_num DESC LIMIT keepRecent`), so only the replayed rows are loaded.
- Keep the additive summary worker, triggered post-commit in `doSave`, that precomputes a compressed summary of older turns **from the projection** and persists it on the conversation (best-effort; failures never affect raw storage).
- Keep `SummaryConfig` (env: `SUMMARY_*`), disabled by default, with its own provider/model/key and worker tuning.
- **BREAKING**: `NewResponseUseCase` drops the `historyConfig` parameter; `ResponsePipeline.Execute` drops its (discarded) second return value.
- **No backward compatibility**: replay assumes `question`/`answer` are populated. The migration backfills projection columns for existing rows; there is no read-path fallback for missing projections.
- Remove dead code: `HistoryStage`, `history/` package, `HistoryManager`, `HistoryConfig`, `HistoryInput`/`HistoryOutput`, and associated tests.

## Capabilities

### New Capabilities
- `context-window-management`: replay reads the question/answer projection (SQL-pushed sliding window) plus precomputed, persisted conversation summarization.

### Modified Capabilities
- `conversations`: conversations table gains nullable `summary` and `summary_through_seq` columns holding a derived summary projection. Message content remains in the `messages` table; raw storage semantics are unchanged.
- `turn-based-message-storage`: the `messages` table gains `question` and `answer` columns storing a per-turn projection of the user input and the scrubbed final assistant response, written at save time alongside the full-fidelity `messages` array.

## Impact

- `internal/adk/middleware/conversation_memory.go` — populate projection at save; replay reads projection (replaces the strip filter); post-commit summary trigger
- `internal/core/domain/entities/conversation.go` — `Question`/`Answer` fields on the message entity; summary fields on the conversation entity
- `internal/core/domain/repositories/conversation.go` + postgres impl — projection read for replay (selects `question`/`answer`, applies window predicate); `Save` writes the projection
- NEW `internal/core/application/usecases/response/summary/` — summary worker
- `internal/core/application/usecases/response/{pipeline.go,response_usecase.go}` — remove dead history wiring, constructor/return changes
- DELETE `internal/core/application/usecases/response/stages/history_stage.go`, `history_stage_test.go`, `history/manager.go`, `history/`
- `internal/infrastructure/config/config.go` — `SummaryConfig`
- conversation repository interface + postgres impl — summary fields + `UpdateSummary`
- DB migration — add `summary`, `summary_through_seq` to `conversations`; add `question`, `answer` to `messages` (with backfill)
- `cmd/serve.go` — wire summary model + worker; drop `historyConfig`
