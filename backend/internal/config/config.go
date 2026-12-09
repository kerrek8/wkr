// Package config loads runtime settings from the environment.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config contains runtime settings used by the API composition root.
type Config struct {
	DatabaseURL         string
	AIURL               string
	APIAddr             string
	SessionTTL          time.Duration
	SecureCookie        bool
	LLMModel            string
	LLMTimeout          time.Duration
	NERModel            string
	EmbeddingModel      string
	EmbeddingDimensions int
	AIDevice            string
	HFHome              string
	AIMaxChunks         int
	AIMaxTextBytes      int
}

// Load returns the runtime configuration.
func Load() Config {
	ttlHours, err := strconv.Atoi(envOr("SESSION_TTL_HOURS", "12"))
	if err != nil || ttlHours < 1 {
		ttlHours = 12
	}
	return Config{
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		AIURL:               os.Getenv("AI_URL"),
		APIAddr:             envOr("API_ADDR", ":8080"),
		SessionTTL:          time.Duration(ttlHours) * time.Hour,
		SecureCookie:        strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true"),
		LLMModel:            boundedStringEnv("LLM_MODEL", "default", 150),
		LLMTimeout:          time.Duration(boundedIntEnv("LLM_TIMEOUT_SECONDS", 30, 1, 120)) * time.Second,
		NERModel:            boundedStringEnv("NER_MODEL", "Davlan/xlm-roberta-base-ner-hrl", 150),
		EmbeddingModel:      boundedStringEnv("EMBEDDING_MODEL", "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2", 150),
		EmbeddingDimensions: boundedIntEnv("EMBEDDING_DIMENSIONS", 384, 384, 384),
		AIDevice:            boundedStringEnv("AI_DEVICE", "cpu", 32),
		HFHome:              boundedStringEnv("HF_HOME", "/models/huggingface", 4096),
		AIMaxChunks:         boundedIntEnv("AI_MAX_CHUNKS", 64, 1, 256),
		AIMaxTextBytes:      boundedIntEnv("AI_MAX_TEXT_BYTES", 1048576, 1024, 4194304),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func boundedIntEnv(key string, fallback, minimum, maximum int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value < minimum || value > maximum {
		return fallback
	}
	return value
}

func boundedStringEnv(key, fallback string, maximum int) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" || len(value) > maximum || strings.ContainsAny(value, "\x00\r\n") {
		return fallback
	}
	return value
}
