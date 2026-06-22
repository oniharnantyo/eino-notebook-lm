## 1. Measure (Phase 0)

- [x] 1.1 Add token-usage logging to `doSave` (PromptTokens/CompletionTokens/TotalTokens already captured) emitting per-turn estimates and tool_result presence
- [x] 1.2 Collect session data for ~2 weeks; confirm a real cost or quality symptom before proceeding to later phases

## 2. Remove dead HistoryStage graph (Phase 1 — shippable, behavior-neutral)

- [x] 2.1 Delete `internal/core/application/usecases/response/stages/history_stage.go`
- [x] 2.2 Delete `internal/core/application/usecases/response/stages/history_stage_test.go`
- [x] 2.3 Delete `internal/core/application/usecases/response/history/manager.go` and remove the `history/` directory
- [x] 2.4 Remove `HistoryInput` and `HistoryOutput` from `internal/core/application/usecases/response/stages/types.go` (keep `GenerationOutput`)
- [x] 2.5 In `pipeline.go`: remove `HistoryStage` interface, `historyStage` field, constructor param, the `histStage.Execute()` block, and the second `[]*schema.Message` return from `Execute`
- [x] 2.6 In `response_usecase.go`: remove `history` import, the `historyManager` field, the `historyConfig` constructor param, the `histStage`/`historyManager` creation, and change `out, _, err` to `out, err`
- [x] 2.7 In `cmd/serve.go`: remove the `history` import, the `historyConfig` block, and drop `historyConfig` from the `NewResponseUseCase` call
- [x] 2.8 Update `pipeline_test.go` (4 `Execute` call sites: `_, _, err` → `_, err`) and `response_usecase_test.go` (remove history fixtures/param)
- [x] 2.9 Run `make build && make test && make lint`; commit as its own PR

## 3. SummaryConfig + conversations schema (Phase 2 — additive, disabled by default)

- [x] 3.1 Add `SummaryConfig` struct to `internal/infrastructure/config/config.go` (Enabled, Provider, Model, APIKey, BaseURL, Timeout, MinSeq, BatchSize, KeepRecent, MaxOutputTokens, PromptTemplate) with `required_with=Enabled` validation on Provider/Model
- [x] 3.2 Add `Summary` field to top-level `Config`; add viper `BindEnv` calls for `SUMMARY_*` and defaults in `setDefaults()`
- [x] 3.3 Add nullable `summary` (TEXT) and `summary_through_seq` (INT) columns to `Conversation` entity (`internal/core/domain/entities/conversation.go`)
- [x] 3.4 Add `UpdateSummary(ctx, conversationID, summary, throughSeq)` to the `ConversationRepository` interface
- [x] 3.5 Implement `UpdateSummary` in the postgres conversation repository (UPDATE only the two columns WHERE id = ?)
- [x] 3.6 Write a DB migration adding `summary`/`summary_through_seq` to the `conversations` table
- [x] 3.7 Update `FindByID`/`FindByResponseID` to read the two new columns; ensure `Save` leaves them null (unchanged writes)

## 4. Question/answer projection (Phase 3 — supersedes the read-path strip)

> Replaces the earlier strip filter (drop `tool`, clear `ToolCalls`/`ReasoningContent`). The projection is written once at save; the read path never touches the `messages` array.

- [x] 4.1 Add `Question` and `Answer` fields to the message entity (`entities.Message`) and a DB migration adding `question`/`answer` columns to the `messages` table
- [x] 4.2 Migration backfills `question`/`answer` from the existing `messages` array for currentRows; leaves `messages` unchanged
- [x] 4.3 Populate the projection at save time in `buildConversation`: `question` from the turn's user input; `answer` from the final assistant response via `ExtractResponseText`, scrubbed of `ReasoningContent` and inline `<think>` tags by a single `stripThinkTags` helper
- [x] 4.4 Repository `Save` writes `question`/`answer`; `messages` array write is unchanged
- [ ] 4.5 Unit tests: `stripThinkTags` removes complete and unterminated `<think>` blocks; `answer` excludes reasoning; `question` captures user input

## 5. Replay reads the projection (Phase 4 — replaces the strip filter)

- [x] 5.1 Add a projection read to the conversation repository: select `question`, `answer` for turns with `sequence_num > summaryThroughSeq`, ordered by `sequence_num` DESC, `LIMIT keepRecent`
- [x] 5.2 Rewrite `BeforeModelRewriteState` to synthesize one user + one assistant message per turn from the projection; remove the `messages`-array iteration, tool-drop, `ToolCalls`/`ReasoningContent` clearing, and in-memory window slice
- [x] 5.3 Remove the now-dead full-array load + strip code path
- [ ] 5.4 Unit tests: replay emits exactly user+assistant per turn; window limits rows in SQL; summary predicate excludes covered turns; storage mutation-free (array unchanged)

## 6. Summary worker (Phase 5 — additive side channel)

- [x] 6.1 Create `internal/core/application/usecases/response/summary/worker.go` with a `SummaryWorker` (interface + impl) taking conversationRepo, summarizer chat model, logger, and `SummaryWorkerConfig`
- [x] 6.2 Implement `MaybeSummarize(ctx, conversationID, throughSeq)`: threshold check (`MinSeq`, `BatchSize`), read covered turns' `question`/`answer` projections, call summarizer (default prompt: 3-5 bullets on goals/facts/decisions/open questions, capped at `MaxOutputTokens`), then `UpdateSummary`
- [x] 6.3 Make failures non-fatal: log on error, leave prior summary and raw data intact
- [x] 6.4 Add an optional `summaryWorker` field to the middleware; append the post-commit trigger (`if m.summaryWorker != nil { go m.summaryWorker.MaybeSummarize(...) }`) at the tail of `doSave` after `conversationRepo.Save` succeeds
- [x] 6.5 Update `NewConversationMemory` signature to accept the worker (nil-safe per DI convention)
- [x] 6.6 Wire in `cmd/serve.go`: when `cfg.Summary.Enabled`, build a `*config.ChatConfig` view from summary env vars, instantiate summarizer via `model.CreateToolCallingChatModel`, build the worker, pass to `NewConversationMemory`
- [x] 6.7 Update worker tests to assert it reads the `question`/`answer` projection (not the `messages` array); threshold-skip, successful summarize+persist, worker failure isolation; integration test that disabled-by-default leaves columns null

## 7. Verify

- [ ] 7.1 `make build && make test && make lint` all green
- [ ] 7.2 Manual: multi-turn session with `SUMMARY_ENABLED=false` replays only user + final assistant per turn; intermediate/tool/reasoning content absent from the model input; answers consistent
- [ ] 7.3 Manual: with `SUMMARY_ENABLED=true`, long session retains early-turn facts via summary; token usage drops vs naive replay
- [ ] 7.4 Verify storage mutation-free: inspect the `messages` array after replay/summarize — full fidelity intact (projection columns hold the reduced form)
