package repositories

import (
	"context"

	"github.com/oniharnantyo/eino-notebook/internal/core/domain/entities"
)

// ConversationRepository defines the interface for conversation storage
// Follows the Repository pattern from Clean Architecture
type ConversationRepository interface {
	// Save saves a conversation (create or update) with its messages
	Save(ctx context.Context, conversation *entities.Conversation, messages []*entities.Message) error

	// GetMessages retrieves messages for a conversation with pagination and optional chronological order
	GetMessages(ctx context.Context, conversationID string, limit int, beforeSequence *int, isConversationHistory *bool) ([]*entities.Message, error)

	// GetProjection retrieves a simplified projection (Question, Answer) for a conversation's history.
	// Returns at most `limit` rows (limit <= 0 means no cap — return every match), ordered by
	// sequence_num DESC. `beforeSequence` and `afterSequence` are optional exclusive bounds
	// (sequence_num < beforeSequence, sequence_num > afterSequence); pass nil to leave a bound open.
	// Together they select a contiguous range — used by the summary worker to load only the turns
	// added since the last summary, and the memory middleware to replay all turns after the summary.
	GetProjection(ctx context.Context, conversationID string, limit int, beforeSequence *int, afterSequence *int) ([]*entities.MessageProjection, error)

	// GetLatestConversationID retrieves the ID of the latest conversation for a notebook
	GetLatestConversationID(ctx context.Context, notebookID string) (string, error)

	// FindByResponseID finds a conversation by its response ID (without loading messages)
	FindByResponseID(ctx context.Context, responseID string) (*entities.Conversation, error)

	// FindByID finds a conversation by its ID
	FindByID(ctx context.Context, id string) (*entities.Conversation, error)

	// Delete deletes a conversation by response ID
	Delete(ctx context.Context, responseID string) error

	// Exists checks if a conversation exists for a response ID
	Exists(ctx context.Context, responseID string) (bool, error)

	// UpdateSummary updates the precomputed summary for a conversation
	UpdateSummary(ctx context.Context, conversationID string, summary string, throughSeq int) error

	// List retrieves conversations with pagination and optional filters
	List(ctx context.Context, filter ConversationFilter) ([]*entities.Conversation, int, error)
}

// ConversationFilter defines filtering options for listing conversations
type ConversationFilter struct {
	NotebookID *string
	Model      *string
	Limit      int
	Offset     int
	OrderBy    string
}
