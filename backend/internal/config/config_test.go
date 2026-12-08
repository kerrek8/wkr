package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadRejectsUnsafeAISettings(t *testing.T) {
	for _, value := range []string{"-1", "0", "385", "1536", "99999999999999999999999999", "invalid"} {
		t.Run("dimensions_"+value, func(t *testing.T) {
			t.Setenv("EMBEDDING_DIMENSIONS", value)
			if got := Load().EmbeddingDimensions; got != 384 {
				t.Fatalf("embedding dimensions = %d, want the fixed 384-dimensional contract", got)
			}
		})
	}

	for _, value := range []string{"-1", "0", "99999999999999999999999999", "invalid"} {
		t.Run("limits_"+value, func(t *testing.T) {
			t.Setenv("LLM_TIMEOUT_SECONDS", value)
			t.Setenv("AI_MAX_CHUNKS", value)
			t.Setenv("AI_MAX_TEXT_BYTES", value)
			cfg := Load()
			if cfg.LLMTimeout < time.Second || cfg.LLMTimeout > 120*time.Second {
				t.Fatalf("unbounded LLM timeout: %s", cfg.LLMTimeout)
			}
			if cfg.AIMaxChunks < 1 || cfg.AIMaxChunks > 256 {
				t.Fatalf("unbounded chunk limit: %d", cfg.AIMaxChunks)
			}
			if cfg.AIMaxTextBytes < 1024 || cfg.AIMaxTextBytes > 4194304 {
				t.Fatalf("unbounded extracted-text limit: %d", cfg.AIMaxTextBytes)
			}
		})
	}

	t.Setenv("LLM_TIMEOUT_SECONDS", "121")
	t.Setenv("AI_MAX_CHUNKS", "257")
	t.Setenv("AI_MAX_TEXT_BYTES", "4194305")
	cfg := Load()
	if cfg.LLMTimeout > 120*time.Second || cfg.AIMaxChunks > 256 || cfg.AIMaxTextBytes > 4194304 {
		t.Fatalf("over-limit AI configuration accepted: timeout=%s chunks=%d text_bytes=%d", cfg.LLMTimeout, cfg.AIMaxChunks, cfg.AIMaxTextBytes)
	}
}

func TestLoadAllowsBoundedLocalModelConfiguration(t *testing.T) {
	t.Setenv("NER_MODEL", " local/ner ")
	t.Setenv("EMBEDDING_MODEL", "local/embedding")
	t.Setenv("EMBEDDING_DIMENSIONS", "384")
	t.Setenv("AI_DEVICE", "cpu")
	t.Setenv("HF_HOME", "/cache/models")
	t.Setenv("LLM_TIMEOUT_SECONDS", "120")
	t.Setenv("AI_MAX_CHUNKS", "256")
	t.Setenv("AI_MAX_TEXT_BYTES", "4194304")
	cfg := Load()
	if cfg.NERModel != "local/ner" || cfg.EmbeddingModel != "local/embedding" || cfg.HFHome != "/cache/models" || cfg.AIDevice != "cpu" {
		t.Fatalf("local model configuration not preserved: ner=%q embedding=%q cache=%q device=%q", cfg.NERModel, cfg.EmbeddingModel, cfg.HFHome, cfg.AIDevice)
	}
	if cfg.LLMTimeout != 120*time.Second || cfg.AIMaxChunks != 256 || cfg.AIMaxTextBytes != 4194304 {
		t.Fatalf("valid upper bounds rejected: timeout=%s chunks=%d text_bytes=%d", cfg.LLMTimeout, cfg.AIMaxChunks, cfg.AIMaxTextBytes)
	}
}

func TestLoadRejectsMalformedModelNames(t *testing.T) {
	for _, value := range []string{"\n", "local/model\rinjected", strings.Repeat("x", 151)} {
		t.Setenv("EMBEDDING_MODEL", value)
		if got := Load().EmbeddingModel; got != "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2" {
			t.Fatalf("malformed embedding model accepted: %q", got)
		}
	}
}
