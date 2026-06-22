package stages

import (
	"github.com/cloudwego/eino/schema"
)

// Generation
type GenerationOutput struct {
	Stream *schema.StreamReader[*schema.Message]
}
