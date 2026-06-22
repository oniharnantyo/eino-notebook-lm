## ADDED Requirements

### Requirement: Replay reads the question/answer projection
The system SHALL, for each replayed past turn, synthesize exactly one user message from `question` and one assistant message from `answer`. The system SHALL NOT load, iterate, or strip the `messages` array on the replay path. Tool messages, tool calls, reasoning content, and intermediate assistant messages are excluded from replay by construction, because they are absent from the projection.

#### Scenario: Past turn replayed from projection
- **WHEN** a new request loads history for past turns
- **THEN** the system SHALL emit one user message built from the turn's `question`
- **AND** the system SHALL emit one assistant message built from the turn's `answer`
- **AND** the system SHALL NOT read the turn's `messages` array

#### Scenario: Current turn retained in full
- **WHEN** the current request's own in-flight messages exist
- **THEN** the system SHALL preserve those messages in full, including tool messages and intermediate assistant messages

### Requirement: Sliding window pushed into the query
The system SHALL apply a sliding window over replayed turns, keeping at most `KeepRecent` most-recent turns beyond the summary, configurable via `SUMMARY_KEEP_RECENT`. The window predicate (`sequence_num > summary_through_seq`, ordered by `sequence_num` descending, `LIMIT keepRecent`) SHALL be pushed into the repository query so only the replayed rows are loaded.

#### Scenario: History exceeds the window
- **WHEN** more turns exist beyond the summary than `KeepRecent`
- **THEN** the system SHALL load and retain only the `KeepRecent` most-recent turns
- **AND** the system SHALL drop older turns unless a summary covers them

### Requirement: Storage remains full-fidelity
The system SHALL NOT alter the `messages` array when populating the projection, windowing, or summarizing replayed history. The `messages` array SHALL retain all tool calls, tool results, and reasoning content.

#### Scenario: Projection and window do not mutate the array
- **WHEN** the read path loads the projection and applies a sliding window
- **THEN** the `messages` array persisted in the database SHALL remain unchanged
- **AND** a subsequent reload SHALL still contain the original full-fidelity content

### Requirement: Precomputed summary injection
When a conversation has a stored summary, the system SHALL prepend the summary as a single user-context message before the verbatim recent turns, and SHALL load only turns whose sequence number exceeds the summary's `summary_through_seq`.

#### Scenario: Summary present
- **WHEN** a conversation row has a non-null `summary` and `summary_through_seq`
- **AND** the read path loads history
- **THEN** the system SHALL prepend the summary as context
- **AND** the system SHALL load only messages with `sequence_num > summary_through_seq` as replayed turns

#### Scenario: Summary absent
- **WHEN** a conversation row has a null `summary`
- **THEN** the system SHALL NOT prepend any summary
- **AND** the system SHALL load the `KeepRecent` most-recent turns from the projection

### Requirement: Summary worker is optional and disabled by default
The system SHALL provide a `SUMMARY_ENABLED` flag, default `false`. When disabled, the system SHALL NOT perform summarization and SHALL behave identically to the pre-change system except for projection-based replay.

#### Scenario: Disabled by default
- **WHEN** `SUMMARY_ENABLED` is unset or false
- **THEN** the system SHALL run no summary worker
- **AND** the system SHALL leave `summary` and `summary_through_seq` null
- **AND** the system SHALL still apply projection-based replay and the sliding window

### Requirement: Summary worker triggers post-commit at save time
The system SHALL trigger summary computation only after raw messages have committed, and only when the conversation's turn count exceeds `SUMMARY_MIN_SEQ` and at least `SUMMARY_BATCH_SIZE` turns have passed since the last summary. The worker SHALL summarize the covered turns from their `question`/`answer` projection.

#### Scenario: Threshold not met
- **WHEN** a turn commits but the turn count is below `SUMMARY_MIN_SEQ`
- **THEN** the system SHALL NOT compute a summary

#### Scenario: Threshold met
- **WHEN** a turn commits and turn count exceeds `SUMMARY_MIN_SEQ`
- **AND** at least `SUMMARY_BATCH_SIZE` turns passed since the last `summary_through_seq`
- **THEN** the system SHALL compute a summary asynchronously from the covered turns' `question`/`answer` projections
- **AND** the system SHALL persist the summary and the covered sequence number

#### Scenario: Worker failure is non-fatal
- **WHEN** the summary computation or persistence fails
- **THEN** the system SHALL log the error
- **AND** the system SHALL NOT affect the already-committed raw messages
- **AND** the system SHALL leave the prior summary unchanged

### Requirement: Summary uses a separate configurable model
The system SHALL build the summarizer from a dedicated `SummaryConfig` (env `SUMMARY_*`) via the existing chat factory, independent of the main chat model.

#### Scenario: Separate model instance
- **WHEN** summarization is enabled
- **THEN** the system SHALL create a chat model instance from `SUMMARY_PROVIDER`, `SUMMARY_MODEL`, `SUMMARY_API_KEY`
- **AND** the system SHALL keep it separate from the request-serving chat model

#### Scenario: Config validation gated on enabled
- **WHEN** `SUMMARY_ENABLED` is false
- **THEN** the system SHALL NOT require `SUMMARY_PROVIDER` or `SUMMARY_MODEL`
- **WHEN** `SUMMARY_ENABLED` is true
- **THEN** the system SHALL require `SUMMARY_PROVIDER` and `SUMMARY_MODEL`
