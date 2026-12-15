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
		t.Run("timeout_"+value, func(t *testing.T) {
			t.Setenv("LLM_TIMEOUT_SECONDS", value)
			if timeout := Load().LLMTimeout; timeout < time.Second || timeout > 120*time.Second {
				t.Fatalf("unbounded LLM timeout: %s", timeout)
			}
		})
	}

	t.Setenv("LLM_TIMEOUT_SECONDS", "121")
	if timeout := Load().LLMTimeout; timeout > 120*time.Second {
		t.Fatalf("over-limit AI timeout accepted: %s", timeout)
	}
}

func TestLoadUsesAvailableGigaChatDefaultModel(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "gigachat")
	t.Setenv("LLM_MODEL", "default")
	if got := Load().LLMModel; got != "GigaChat-3-Ultra" {
		t.Fatalf("GigaChat model = %q, want GigaChat-3-Ultra", got)
	}

	t.Setenv("LLM_PROVIDER", "openai_compatible")
	if got := Load().LLMModel; got != "default" {
		t.Fatalf("openai-compatible model = %q, want default", got)
	}
}

func TestLoadAllowsBoundedLocalModelConfiguration(t *testing.T) {
	t.Setenv("NER_MODEL", " local/ner ")
	t.Setenv("EMBEDDING_MODEL", "local/embedding")
	t.Setenv("EMBEDDING_DIMENSIONS", "384")
	t.Setenv("AI_DEVICE", "cpu")
	t.Setenv("HF_HOME", "/cache/models")
	t.Setenv("LLM_TIMEOUT_SECONDS", "120")
	cfg := Load()
	if cfg.NERModel != "local/ner" || cfg.EmbeddingModel != "local/embedding" || cfg.HFHome != "/cache/models" || cfg.AIDevice != "cpu" {
		t.Fatalf("local model configuration not preserved: ner=%q embedding=%q cache=%q device=%q", cfg.NERModel, cfg.EmbeddingModel, cfg.HFHome, cfg.AIDevice)
	}
	if cfg.LLMTimeout != 120*time.Second {
		t.Fatalf("valid upper timeout rejected: %s", cfg.LLMTimeout)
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
