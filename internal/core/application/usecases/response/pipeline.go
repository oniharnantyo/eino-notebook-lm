package response

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"github.com/oniharnantyo/eino-notebook/internal/core/application/dtos"
	"github.com/oniharnantyo/eino-notebook/internal/core/application/usecases/response/stages"
	"github.com/oniharnantyo/eino-notebook/pkg/uuid"
)

type AgentStage interface {
	Execute(ctx context.Context, input *schema.Message, sourceIDs []uuid.UUID) (stages.GenerationOutput, error)
}

type ResponsePipeline struct {
	agentStage AgentStage
}

func NewResponsePipeline(
	agentStage AgentStage,
) *ResponsePipeline {
	return &ResponsePipeline{
		agentStage: agentStage,
	}
}

func (p *ResponsePipeline) Execute(ctx context.Context, req *dtos.ResponseRequest, systemPrompt, modelName string) (stages.GenerationOutput, error) {
	var userInput string
	if req.Input != nil {
		if str, ok := req.Input.(string); ok {
			userInput = str
		} else {
			userInput = fmt.Sprintf("%v", req.Input)
		}
	}

	sourceUUIDs := make([]uuid.UUID, 0, len(req.SourceIDs))
	for _, idStr := range req.SourceIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			return stages.GenerationOutput{}, fmt.Errorf("invalid source ID in pipeline: %s", idStr)
		}
		sourceUUIDs = append(sourceUUIDs, id)
	}

	msg := &schema.Message{Role: schema.User, Content: userInput}
	out, err := p.agentStage.Execute(ctx, msg, sourceUUIDs)
	if err != nil {
		return stages.GenerationOutput{}, fmt.Errorf("agent stage failed: %w", err)
	}

	return out, nil
}
