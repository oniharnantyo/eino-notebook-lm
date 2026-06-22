package config

import (
	"testing"
)

func TestSummaryConfigValidation(t *testing.T) {
	baseConfig := Config{
		Server: ServerConfig{
			Host: "localhost",
			Port: 8080,
		},
		Database: DatabaseConfig{
			Driver:   "postgres",
			Host:     "localhost",
			Port:     5432,
			User:     "user",
			Password: "pass",
			Database: "testdb",
		},
		Chat: ChatConfig{
			Provider: "gemini",
			Model:    "test-model",
		},
		Embedding: EmbeddingConfig{
			Provider:  "gemini",
			Model:     "embedding-model",
			Dimension: 768,
		},
		Model: ModelConfig{
			ChatModel:          "gemini/test",
			EmbeddingModel:     "gemini/embedding",
			EmbeddingDimension: 768,
		},
		Kreuzberg: KreuzbergConfig{
			ServiceURL: "http://localhost:8000",
		},
		Docling: DoclingConfig{
			ServiceURL: "http://localhost:8000",
		},
		S3: S3Config{
			Endpoint:  "localhost:9000",
			AccessKey: "key",
			SecretKey: "secret",
			Bucket:    "test",
		},
	}

	tests := []struct {
		name        string
		summary     SummaryConfig
		expectError bool
		errorMsg    string
	}{
		{
			name:        "Summary disabled - should validate",
			summary:     SummaryConfig{Enabled: false},
			expectError: false,
		},
		{
			name: "Summary enabled without provider - should fail",
			summary: SummaryConfig{
				Enabled: true,
				Model:   "test-model",
			},
			expectError: true,
			errorMsg:    "Provider",
		},
		{
			name: "Summary enabled without model - should fail",
			summary: SummaryConfig{
				Enabled:  true,
				Provider: "test-provider",
			},
			expectError: true,
			errorMsg:    "Model",
		},
		{
			name: "Summary enabled with both provider and model - should validate",
			summary: SummaryConfig{
				Enabled:  true,
				Provider: "test-provider",
				Model:    "test-model",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := baseConfig
			config.Summary = tt.summary

			err := config.Validate()
			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
				}
				if tt.errorMsg != "" && err != nil {
					if !contains(err.Error(), tt.errorMsg) {
						t.Errorf("Expected error containing %q, got %q", tt.errorMsg, err.Error())
					}
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error but got: %v", err)
				}
			}
		})
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && containsIn(s, substr))
}

func containsIn(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
