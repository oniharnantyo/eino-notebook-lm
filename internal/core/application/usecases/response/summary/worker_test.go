package summary

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/oniharnantyo/eino-notebook/internal/core/domain/entities"
	"github.com/oniharnantyo/eino-notebook/internal/core/domain/repositories"
	"github.com/oniharnantyo/eino-notebook/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type mockConversationRepo struct {
	mock.Mock
}

func (m *mockConversationRepo) FindByID(ctx context.Context, id string) (*entities.Conversation, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*entities.Conversation), args.Error(1)
}

func (m *mockConversationRepo) UpdateSummary(ctx context.Context, id, summary string, throughSeq int) error {
	args := m.Called(ctx, id, summary, throughSeq)
	return args.Error(0)
}

func (m *mockConversationRepo) GetMessages(ctx context.Context, conversationID string, limit int, beforeSequence *int, isConversationHistory *bool) ([]*entities.Message, error) {
	args := m.Called(ctx, conversationID, limit, beforeSequence, isConversationHistory)
	return args.Get(0).([]*entities.Message), args.Error(1)
}

func (m *mockConversationRepo) GetProjection(ctx context.Context, conversationID string, limit int, beforeSequence *int, afterSequence *int) ([]*entities.MessageProjection, error) {
	args := m.Called(ctx, conversationID, limit, beforeSequence, afterSequence)
	return args.Get(0).([]*entities.MessageProjection), args.Error(1)
}

func (m *mockConversationRepo) Save(ctx context.Context, c *entities.Conversation, ms []*entities.Message) error { return nil }
func (m *mockConversationRepo) List(ctx context.Context, filter repositories.ConversationFilter) ([]*entities.Conversation, int, error) { return nil, 0, nil }
func (m *mockConversationRepo) FindByResponseID(ctx context.Context, id string) (*entities.Conversation, error) { return nil, nil }
func (m *mockConversationRepo) Delete(ctx context.Context, responseID string) error { return nil }
func (m *mockConversationRepo) Exists(ctx context.Context, responseID string) (bool, error) { return false, nil }
func (m *mockConversationRepo) GetLatestConversationID(ctx context.Context, notebookID string) (string, error) { return "", nil }

type mockSummarizer struct {
	mock.Mock
}

func (m *mockSummarizer) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	args := m.Called(ctx, input)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*schema.Message), args.Error(1)
}

func (m *mockSummarizer) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, nil
}

func TestSummaryWorker_MaybeSummarize(t *testing.T) {
	t.Run("threshold not met, skip", func(t *testing.T) {
		repo := new(mockConversationRepo)
		worker := NewSummaryWorker(repo, nil, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5})
		
		worker.MaybeSummarize(context.Background(), "conv1", 5)
		
		repo.AssertNotCalled(t, "FindByID")
	})

	t.Run("successful summarize and persist", func(t *testing.T) {
		repo := new(mockConversationRepo)
		summarizer := new(mockSummarizer)
		seq := 0
		repo.On("FindByID", mock.Anything, "conv1").Return(&entities.Conversation{SummaryThroughSeq: &seq}, nil)
		repo.On("GetProjection", mock.Anything, "conv1", 10, mock.Anything, mock.Anything).Return([]*entities.MessageProjection{
			{Question: "Hello", Answer: "Hi"},
		}, nil)
		
		summarizer.On("Generate", mock.Anything, mock.Anything).Return(&schema.Message{Content: "Summary"}, nil)
		repo.On("UpdateSummary", mock.Anything, "conv1", "Summary", 10).Return(nil)
		
		worker := NewSummaryWorker(repo, summarizer, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5})
		
		worker.MaybeSummarize(context.Background(), "conv1", 10)
		
		repo.AssertExpectations(t)
		summarizer.AssertExpectations(t)
	})

	t.Run("worker failure isolation", func(t *testing.T) {
		repo := new(mockConversationRepo)
		summarizer := new(mockSummarizer)
		seq := 0
		repo.On("FindByID", mock.Anything, "conv1").Return(&entities.Conversation{SummaryThroughSeq: &seq}, nil)
		repo.On("GetProjection", mock.Anything, "conv1", 10, mock.Anything, mock.Anything).Return([]*entities.MessageProjection{
			{Question: "Hello", Answer: "Hi"},
		}, nil)

		summarizer.On("Generate", mock.Anything, mock.Anything).Return(nil, assert.AnError)

		worker := NewSummaryWorker(repo, summarizer, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5})

		worker.MaybeSummarize(context.Background(), "conv1", 10)

		repo.AssertNotCalled(t, "UpdateSummary")
	})

	t.Run("attaches langfuse trace context from request-scoped values", func(t *testing.T) {
		// The Langfuse callback key is unexported, so this test cannot assert
		// the trace contents directly. It guards the metadata-present path of
		// buildTraceContext: with notebook_id/user_id/session_id in the context,
		// the summarizer is still invoked and the summary is persisted, proving
		// the trace-context construction does not short-circuit or panic.
		repo := new(mockConversationRepo)
		summarizer := new(mockSummarizer)
		seq := 0
		repo.On("FindByID", mock.Anything, "conv1").Return(&entities.Conversation{SummaryThroughSeq: &seq}, nil)
		repo.On("GetProjection", mock.Anything, "conv1", 10, mock.Anything, mock.Anything).Return([]*entities.MessageProjection{
			{Question: "Hello", Answer: "Hi"},
		}, nil)
		summarizer.On("Generate", mock.Anything, mock.Anything).Return(&schema.Message{Content: "Summary"}, nil)
		repo.On("UpdateSummary", mock.Anything, "conv1", "Summary", 10).Return(nil)

		ctx := context.Background()
		ctx = context.WithValue(ctx, "notebook_id", "nb-1")
		ctx = context.WithValue(ctx, "user_id", "user-1")
		ctx = context.WithValue(ctx, "session_id", "sess-1")

		worker := NewSummaryWorker(repo, summarizer, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5})
		worker.MaybeSummarize(ctx, "conv1", 10)

		summarizer.AssertNumberOfCalls(t, "Generate", 1)
		repo.AssertCalled(t, "UpdateSummary", mock.Anything, "conv1", "Summary", 10)
	})

	t.Run("loads only turns since the last summary", func(t *testing.T) {
		// Rolling summary must request only turns with sequence_num >
		// SummaryThroughSeq, not the whole conversation. Regression guard for
		// the unbounded-input bug where every batch re-summarized all history.
		repo := new(mockConversationRepo)
		summarizer := new(mockSummarizer)
		priorSeq := 5
		priorSummary := "prior summary text"
		repo.On("FindByID", mock.Anything, "conv1").Return(&entities.Conversation{
			SummaryThroughSeq: &priorSeq,
			Summary:           &priorSummary,
		}, nil)
		// throughSeq=10, SummaryThroughSeq=5 => delta 5 >= BatchSize 5 (triggers).
		// Assert afterSequence == prior SummaryThroughSeq via a value matcher.
		repo.On("GetProjection",
			mock.Anything, "conv1",
			mock.Anything, // limit
			mock.Anything, // beforeSequence
			mock.MatchedBy(func(p *int) bool { return p != nil && *p == 5 }), // afterSequence
		).Return([]*entities.MessageProjection{
			{SequenceNum: 6, Question: "q6", Answer: "a6"},
		}, nil)
		summarizer.On("Generate", mock.Anything, mock.Anything).Return(&schema.Message{Content: "new summary"}, nil)
		repo.On("UpdateSummary", mock.Anything, "conv1", "new summary", 10).Return(nil)

		worker := NewSummaryWorker(repo, summarizer, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5})
		worker.MaybeSummarize(context.Background(), "conv1", 10)

		repo.AssertExpectations(t)
		summarizer.AssertNumberOfCalls(t, "Generate", 1)
	})

	t.Run("leaves KeepRecent turns for verbatim replay", func(t *testing.T) {
		// With KeepRecent=3 and throughSeq=10, the worker must condense only up to
		// summarizeThroughSeq=7, persisting SummaryThroughSeq=7 (not 10). The window
		// (7, 10] is left for the memory middleware to replay verbatim.
		repo := new(mockConversationRepo)
		summarizer := new(mockSummarizer)
		repo.On("FindByID", mock.Anything, "conv1").Return(&entities.Conversation{}, nil)
		// beforeSeq = summarizeThroughSeq+1 = 8; afterSeq = currentSummaryThroughSeq = 0.
		repo.On("GetProjection",
			mock.Anything, "conv1",
			mock.Anything, // limit = newTurns = 7
			mock.MatchedBy(func(p *int) bool { return p != nil && *p == 8 }), // beforeSequence
			mock.MatchedBy(func(p *int) bool { return p != nil && *p == 0 }), // afterSequence
		).Return([]*entities.MessageProjection{
			{SequenceNum: 1, Question: "q1", Answer: "a1"},
		}, nil)
		summarizer.On("Generate", mock.Anything, mock.Anything).Return(&schema.Message{Content: "summary"}, nil)
		// Persisted throughSeq is the margin-adjusted value (7), NOT throughSeq (10).
		repo.On("UpdateSummary", mock.Anything, "conv1", "summary", 7).Return(nil)

		worker := NewSummaryWorker(repo, summarizer, logger.New(logger.LevelInfo, "text"), SummaryWorkerConfig{MinSeq: 10, BatchSize: 5, KeepRecent: 3})
		worker.MaybeSummarize(context.Background(), "conv1", 10)

		repo.AssertExpectations(t)
	})
}

// TestSummaryWorker_buildTraceContext_SeedsFreshContext is a regression guard for
// the Langfuse trace attribution bug.
//
// The summary worker runs on the chat request's (detached) context, which already
// carries the request's Langfuse trace state (langfuseStateKey, written by the
// graph-run callback span). The Langfuse callback handler reuses an existing
// trace state and silently ignores SetTrace options when one is present, so
// seeding SetTrace on the request context folds the summary into the chat trace
// instead of creating a dedicated "conversation-summary" trace.
//
// buildTraceContext must therefore seed SetTrace on a clean context. Because the
// langfuse state/option context keys are unexported, we assert the proxy
// property: the returned context must NOT carry arbitrary values from the input
// request context (i.e. it is built from context.Background).
func TestSummaryWorker_buildTraceContext_SeedsFreshContext(t *testing.T) {
	type sentinelKey struct{}

	worker := &summaryWorker{}
	parent := context.WithValue(context.Background(), sentinelKey{}, "leaked-from-request")

	traceCtx := worker.buildTraceContext(parent, "conv-1")

	assert.Nil(t, traceCtx.Value(sentinelKey{}),
		"trace context must be independent of the request context so SetTrace options are honored")
}
