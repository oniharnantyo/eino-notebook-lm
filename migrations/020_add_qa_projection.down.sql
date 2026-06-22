-- Migration: Remove question and answer columns from messages table
-- Description: Reverts 020_add_qa_projection.up.sql
-- Version: 020_add_qa_projection.down.sql

ALTER TABLE messages DROP COLUMN IF EXISTS question;
ALTER TABLE messages DROP COLUMN IF EXISTS answer;
