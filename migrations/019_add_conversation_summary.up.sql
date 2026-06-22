-- Migration: 019_add_conversation_summary
-- Description: Add summary and summary_through_seq columns to conversations table for context window management.

BEGIN;

-- 1. Add summary column to store precomputed summary of older turns
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS summary TEXT;

-- 2. Add summary_through_seq column to track which messages are covered by the summary
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS summary_through_seq INTEGER;

-- 3. Add comments for documentation
COMMENT ON COLUMN conversations.summary IS 'Precomputed summary of older conversation turns used for context management';
COMMENT ON COLUMN conversations.summary_through_seq IS 'The sequence number of the last message included in the summary';

COMMIT;
