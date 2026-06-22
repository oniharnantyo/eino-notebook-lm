## ADDED Requirements

### Requirement: Question/answer projection columns
The `messages` table SHALL store a per-turn conversation projection in two columns: `question` (the user input text for the turn) and `answer` (the final assistant response text, with reasoning content and inline reasoning tags removed). The full-fidelity `messages` array SHALL remain unchanged and SHALL continue to store every role message, tool call, tool result, and reasoning content produced during the turn.

#### Scenario: Projection written at save time
- **WHEN** a turn is committed to the `messages` table
- **THEN** the system SHALL populate `question` from the turn's user input
- **AND** the system SHALL populate `answer` from the turn's final assistant response with reasoning content and inline `<think>` tags removed
- **AND** the system SHALL leave the `messages` array unchanged at full fidelity

#### Scenario: Projection is the conversation; array is the trace
- **WHEN** history is read for model replay
- **THEN** the system SHALL read `question` and `answer`
- **AND** the system SHALL NOT hydrate the `messages` array for replay

#### Scenario: Existing rows backfilled
- **WHEN** the migration runs against rows written before this change
- **THEN** the migration SHALL backfill `question` and `answer` from each row's `messages` array
- **AND** the migration SHALL leave the `messages` array unchanged
