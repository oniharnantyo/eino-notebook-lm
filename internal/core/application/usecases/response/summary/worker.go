package summary

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	langfusecallback "github.com/cloudwego/eino-ext/callbacks/langfuse"
	"github.com/oniharnantyo/eino-notebook/internal/core/domain/repositories"
	"github.com/oniharnantyo/eino-notebook/pkg/logger"
)

// summarySystemPrompt is the system instruction sent to the summarizer model.
//
// It is intentionally hard-coded rather than configurable: the summarization
// contract (concise, fact-preserving, integrates a prior summary when present)
// is an internal implementation detail, not a per-deployment setting. Exposing
// it via SUMMARY_PROMPT_TEMPLATE previously caused a literal "default" to be
// sent as the system prompt when that value was copied from the embedding
// config (where "default" is a sentinel resolved by a template registry).
const summarySystemPrompt = `Summarize the following conversation history concisely while retaining all key facts, decisions, and context. If a prior summary is provided, integrate it into the new summary.`

// SummaryWorkerConfig holds configuration for the summary worker.
type SummaryWorkerConfig struct {
	MinSeq          int
	BatchSize       int
	MaxOutputTokens int
	// KeepRecent is the number of most recent turns to leave un-summarized so the
	// memory middleware can replay them verbatim. The worker only condenses turns
	// up to (throughSeq - KeepRecent). With KeepRecent=0 (default), the worker
	// summarizes the full conversation up to throughSeq — the previous behavior.
	KeepRecent int
}

// SummaryWorker handles asynchronous conversation summarization.
type SummaryWorker interface {
	MaybeSummarize(ctx context.Context, conversationID string, throughSeq int)
}

type summaryWorker struct {
	conversationRepo repositories.ConversationRepository
	summarizer       model.BaseChatModel
	logger           *logger.Logger
	config           SummaryWorkerConfig
}

// NewSummaryWorker creates a new SummaryWorker.
func NewSummaryWorker(
	conversationRepo repositories.ConversationRepository,
	summarizer model.BaseChatModel,
	logger *logger.Logger,
	config SummaryWorkerConfig,
) SummaryWorker {
	if config.MaxOutputTokens <= 0 {
		config.MaxOutputTokens = 500
	}
	return &summaryWorker{
		conversationRepo: conversationRepo,
		summarizer:       summarizer,
		logger:           logger,
		config:           config,
	}
}

func (w *summaryWorker) MaybeSummarize(ctx context.Context, conversationID string, throughSeq int) {
	// Threshold check: don't summarize until MinSeq is reached
	if throughSeq < w.config.MinSeq {
		return
	}

	// Load the conversation to check existing summary
	conversation, err := w.conversationRepo.FindByID(ctx, conversationID)
	if err != nil {
		w.logger.Error("Failed to find conversation for summarization", "conversation_id", conversationID, "error", err)
		return
	}

	if conversation == nil {
		w.logger.Warn("Conversation not found for summarization", "conversation_id", conversationID)
		return
	}

	currentSummaryThroughSeq := 0
	if conversation.SummaryThroughSeq != nil {
		currentSummaryThroughSeq = *conversation.SummaryThroughSeq
	}

	// Leave the most recent KeepRecent turns un-summarized so the memory
	// middleware can replay them verbatim (see conversation_memory). Only condense
	// turns up to summarizeThroughSeq; the window (summarizeThroughSeq, throughSeq]
	// is what gets replayed. With KeepRecent=0, summarizeThroughSeq == throughSeq.
	summarizeThroughSeq := throughSeq - w.config.KeepRecent
	if summarizeThroughSeq < 0 {
		summarizeThroughSeq = 0
	}

	// Batch check: only summarize if there are at least BatchSize turns to condense
	// beyond what's already summarized.
	if summarizeThroughSeq-currentSummaryThroughSeq < w.config.BatchSize {
		return
	}

	w.logger.Info("Triggering conversation summarization",
		"conversation_id", conversationID,
		"current_seq", throughSeq,
		"summarize_through_seq", summarizeThroughSeq,
		"last_summary_seq", currentSummaryThroughSeq)

	// Load only the turns in (currentSummaryThroughSeq, summarizeThroughSeq].
	// The prior summary already captures everything up to currentSummaryThroughSeq,
	// so re-feeding those turns would duplicate work and bloat the summarizer's
	// input unboundedly as the conversation grows.
	newTurns := summarizeThroughSeq - currentSummaryThroughSeq
	beforeSeq := summarizeThroughSeq + 1
	projections, err := w.conversationRepo.GetProjection(ctx, conversationID, newTurns, &beforeSeq, &currentSummaryThroughSeq)
	if err != nil {
		w.logger.Error("Failed to load projections for summarization", "conversation_id", conversationID, "error", err)
		return
	}

	// projections are in DESC order, reverse them to ASC for chronological order
	for i, j := 0, len(projections)-1; i < j; i, j = i+1, j-1 {
		projections[i], projections[j] = projections[j], projections[i]
	}

	var messagesToSummarize []*schema.Message
	for _, p := range projections {
		if p.Question != "" {
			messagesToSummarize = append(messagesToSummarize, schema.UserMessage(p.Question))
		}
		if p.Answer != "" {
			messagesToSummarize = append(messagesToSummarize, schema.AssistantMessage(p.Answer, nil))
		}
	}

	if len(messagesToSummarize) == 0 {
		return
	}

	// Build the summarization prompt: system instruction, optional prior
	// summary, then the turns to summarize.
	var promptMessages []*schema.Message
	promptMessages = append(promptMessages, schema.SystemMessage(summarySystemPrompt))

	if conversation.Summary != nil && *conversation.Summary != "" {
			// Prior summary as USER message for consistency with new approach
			priorSummaryMsg := schema.UserMessage(fmt.Sprintf("PRIOR SUMMARY: %s", *conversation.Summary))
			if priorSummaryMsg.Extra == nil {
				priorSummaryMsg.Extra = make(map[string]any)
			}
			priorSummaryMsg.Extra["_is_history"] = true
			priorSummaryMsg.Extra["_is_summary"] = true
			promptMessages = append(promptMessages, priorSummaryMsg)
	}

	promptMessages = append(promptMessages, messagesToSummarize...)

	// Attach Langfuse trace metadata through the context. The Eino Langfuse
	// callback handler reads trace attributes (name, session, user, metadata)
	// from langfuseTraceOptionKey on the context — NOT from message.Extra — so
	// this is the only way the summary generation shows up as an attributed,
	// session-grouped trace instead of an orphan.
	traceCtx := w.buildTraceContext(ctx, conversationID)

	// Call summarizer
	resp, err := w.summarizer.Generate(traceCtx, promptMessages, model.WithMaxTokens(w.config.MaxOutputTokens))
	if err != nil {
		w.logger.Error("Failed to generate conversation summary", "conversation_id", conversationID, "error", err)
		return
	}

	if resp == nil || resp.Content == "" {
		w.logger.Warn("Summarizer returned empty content", "conversation_id", conversationID)
		return
	}

	// Update summary in repository. Persist summarizeThroughSeq (not throughSeq):
	// the window (summarizeThroughSeq, throughSeq] is intentionally left for the
	// memory middleware to replay verbatim.
	err = w.conversationRepo.UpdateSummary(ctx, conversationID, resp.Content, summarizeThroughSeq)
	if err != nil {
		w.logger.Error("Failed to update conversation summary in repository", "conversation_id", conversationID, "error", err)
		return
	}

	w.logger.Info("Successfully updated conversation summary",
		"conversation_id", conversationID,
		"summarize_through_seq", summarizeThroughSeq)
}

// buildTraceContext returns a fresh context carrying Langfuse trace options
// derived from the request-scoped context values.
//
// It MUST seed the options on a clean context (context.Background), not on the
// incoming ctx. This worker runs on the chat request's (detached) context,
// which already carries the request's Langfuse trace state (langfuseStateKey,
// written by the graph-run callback span). The Langfuse callback handler reuses
// an existing trace state and silently ignores SetTrace options when one is
// present — so seeding SetTrace on the request context would fold the summary
// into the chat trace instead of creating a dedicated "conversation-summary"
// trace. Request-scoped values (notebook_id, etc.) are read from ctx first and
// carried in as trace metadata.
func (w *summaryWorker) buildTraceContext(ctx context.Context, conversationID string) context.Context {
	metadata := map[string]string{"conversation_id": conversationID}
	if notebookID, ok := ctx.Value("notebook_id").(string); ok && notebookID != "" {
		metadata["notebook_id"] = notebookID
	}

	opts := []langfusecallback.TraceOption{
		langfusecallback.WithName("conversation-summary"),
		langfusecallback.WithTags("summary"),
		langfusecallback.WithMetadata(metadata),
	}
	if userID, ok := ctx.Value("user_id").(string); ok && userID != "" {
		opts = append(opts, langfusecallback.WithUserID(userID))
	}
	if sessionID, ok := ctx.Value("session_id").(string); ok && sessionID != "" {
		opts = append(opts, langfusecallback.WithSessionID(sessionID))
	}

	return langfusecallback.SetTrace(context.Background(), opts...)
}
