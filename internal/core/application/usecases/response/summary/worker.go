package summary

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/oniharnantyo/eino-notebook/internal/core/domain/repositories"
	"github.com/oniharnantyo/eino-notebook/pkg/logger"
)

// SummaryWorkerConfig holds configuration for the summary worker.
type SummaryWorkerConfig struct {
	MinSeq          int
	BatchSize       int
	MaxOutputTokens int
	PromptTemplate  string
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

	// Batch check: only summarize if we have at least BatchSize new messages
	if throughSeq-currentSummaryThroughSeq < w.config.BatchSize {
		return
	}

	w.logger.Info("Triggering conversation summarization",
		"conversation_id", conversationID,
		"current_seq", throughSeq,
		"last_summary_seq", currentSummaryThroughSeq)

	// Load projections for all turns up to throughSeq
	beforeSeq := throughSeq + 1
	projections, err := w.conversationRepo.GetProjection(ctx, conversationID, throughSeq, &beforeSeq)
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

	// Prepare prompt for summarization
	// We include the prior summary if it exists
	var promptMessages []*schema.Message
	promptTemplate := w.config.PromptTemplate
	if promptTemplate == "" {
		promptTemplate = "Summarize the following conversation history concisely while retaining all key facts, decisions, and context. If a prior summary is provided, integrate it into the new summary."
	}

	promptMessages = append(promptMessages, schema.SystemMessage(promptTemplate))
	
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

	// Add Langfuse metadata to the system prompt message for tracing
	// Langfuse extracts metadata from message Extra fields with specific keys
	if len(promptMessages) > 0 {
		if promptMessages[0].Extra == nil {
			promptMessages[0].Extra = make(map[string]any)
		}
		// Set metadata keys that Langfuse callbacks recognize
		if conversationID, ok := ctx.Value("conversation_id").(string); ok && conversationID != "" {
			promptMessages[0].Extra["conversation_id"] = conversationID
		}
		if notebookID, ok := ctx.Value("notebook_id").(string); ok && notebookID != "" {
			promptMessages[0].Extra["notebook_id"] = notebookID
		}
		if userID, ok := ctx.Value("user_id").(string); ok && userID != "" {
			promptMessages[0].Extra["user_id"] = userID
		}
		if sessionID, ok := ctx.Value("session_id").(string); ok && sessionID != "" {
			promptMessages[0].Extra["session_id"] = sessionID
		}
	}

	// Call summarizer
	resp, err := w.summarizer.Generate(ctx, promptMessages, model.WithMaxTokens(w.config.MaxOutputTokens))
	if err != nil {
		w.logger.Error("Failed to generate conversation summary", "conversation_id", conversationID, "error", err)
		return
	}

	if resp == nil || resp.Content == "" {
		w.logger.Warn("Summarizer returned empty content", "conversation_id", conversationID)
		return
	}

	// Update summary in repository
	err = w.conversationRepo.UpdateSummary(ctx, conversationID, resp.Content, throughSeq)
	if err != nil {
		w.logger.Error("Failed to update conversation summary in repository", "conversation_id", conversationID, "error", err)
		return
	}

	w.logger.Info("Successfully updated conversation summary",
		"conversation_id", conversationID,
		"through_seq", throughSeq)
}
