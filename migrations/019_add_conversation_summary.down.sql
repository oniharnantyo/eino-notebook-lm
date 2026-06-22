-- Migration: 019_add_conversation_summary (down)
-- Description: Remove summary and summary_through_seq columns from conversations table.

BEGIN;

-- 1. Remove summary_through_seq column
ALTER TABLE conversations
    DROP COLUMN IF EXISTS summary_through_seq;

-- 2. Remove summary column
ALTER TABLE conversations
    DROP COLUMN IF EXISTS summary;

COMMIT;
