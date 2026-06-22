-- Migration: Add question and answer columns to messages table for projection
-- Description: Adds question and answer columns to support faster UI rendering and analysis
-- Version: 020_add_qa_projection.up.sql

ALTER TABLE messages ADD COLUMN IF NOT EXISTS question TEXT;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS answer TEXT;

COMMENT ON COLUMN messages.question IS 'The user question/input for this turn, extracted from messages array.';
COMMENT ON COLUMN messages.answer IS 'The assistant response for this turn, extracted from messages array.';

-- Backfill existing data
UPDATE messages 
SET question = (messages->0->>'content'), 
    answer = (messages->1->>'content') 
WHERE sequence_num > 0 AND jsonb_array_length(messages) >= 2;
