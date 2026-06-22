package response

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/cloudwego/eino/schema"
	"github.com/oniharnantyo/eino-notebook/internal/core/application/dtos"
	"github.com/oniharnantyo/eino-notebook/internal/core/application/usecases/response/stages"
	"github.com/oniharnantyo/eino-notebook/pkg/uuid"
)

type mockAgentStage struct {
	mock.Mock
}

func (m *mockAgentStage) Execute(ctx context.Context, input *schema.Message, sourceIDs []uuid.UUID) (stages.GenerationOutput, error) {
	args := m.Called(ctx, input, sourceIDs)
	return args.Get(0).(stages.GenerationOutput), args.Error(1)
}

func TestResponsePipeline_Execute_Success(t *testing.T) {
	mockAgent := new(mockAgentStage)

	pipeline := NewResponsePipeline(mockAgent)

	ctx := context.Background()
	notebookID := "nb1"
	req := &dtos.ResponseRequest{
		NotebookID: &notebookID,
		Input:      "hello",
	}

	mockAgent.On("Execute", mock.Anything, mock.Anything, mock.Anything).Return(stages.GenerationOutput{
		Stream: nil,
	}, nil)

	_, err := pipeline.Execute(ctx, req, "system", "model")

	assert.NoError(t, err)
	mockAgent.AssertExpectations(t)
}

func TestResponsePipeline_Execute_AgentFailure(t *testing.T) {
	mockAgent := new(mockAgentStage)

	pipeline := NewResponsePipeline(mockAgent)

	ctx := context.Background()
	req := &dtos.ResponseRequest{Input: "hello"}

	mockAgent.On("Execute", mock.Anything, mock.Anything, mock.Anything).Return(stages.GenerationOutput{}, errors.New("agent error"))

	_, err := pipeline.Execute(ctx, req, "system", "model")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "agent stage failed")
}

func TestResponsePipeline_Execute_InvalidSourceID(t *testing.T) {
	mockAgent := new(mockAgentStage)

	pipeline := NewResponsePipeline(mockAgent)

	ctx := context.Background()
	notebookID := "nb1"
	req := &dtos.ResponseRequest{
		NotebookID: &notebookID,
		Input:      "hello",
		SourceIDs:  []string{"invalid-uuid"},
	}

	_, err := pipeline.Execute(ctx, req, "system", "model")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid source ID")
}
