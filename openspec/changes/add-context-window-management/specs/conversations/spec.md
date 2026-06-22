## MODIFIED Requirements

### Requirement: Conversation metadata storage
The system SHALL store session-level metadata on the conversation row: id, notebook_id, metadata, created_at, and an optional derived conversation summary. The summary SHALL consist of a nullable `summary` text and a nullable `summary_through_seq` integer identifying the highest message sequence number the summary covers. The system SHALL NOT store message content in the conversations table; raw message content remains in the messages table at full fidelity.

#### Scenario: Create conversation session
- **WHEN** user initiates a fresh chat
- **THEN** system SHALL create a new conversation session with unique `id`
- **AND** system SHALL link conversation to a `notebook_id`
- **AND** system SHALL set `created_at` timestamp
- **AND** system SHALL leave `summary` and `summary_through_seq` null

#### Scenario: Conversation metadata excludes message content
- **WHEN** storing conversation session information
- **THEN** system SHALL store only session-level metadata fields
- **AND** system SHALL NOT store message content in the conversations table

#### Scenario: Summary persisted on conversation row
- **WHEN** a summary worker computes a summary for older turns
- **THEN** system SHALL store the summary text in the `summary` column
- **AND** system SHALL store the highest covered sequence number in `summary_through_seq`
- **AND** system SHALL leave the messages table unchanged

#### Scenario: Summary left null when disabled or below threshold
- **WHEN** summarization is disabled or the turn threshold is not met
- **THEN** system SHALL leave `summary` and `summary_through_seq` null

## ADDED Requirements

### Requirement: Conversation summary update
The system SHALL provide a conversation repository operation that updates the `summary` and `summary_through_seq` columns for a given conversation id without modifying any other conversation fields or any message rows.

#### Scenario: Update summary only
- **WHEN** a summary is computed through sequence number N
- **THEN** the repository SHALL update only `summary` and `summary_through_seq` for the conversation
- **AND** the repository SHALL NOT alter notebook_id, metadata, created_at, or any message row
