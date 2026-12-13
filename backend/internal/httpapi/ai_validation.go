package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
)

func validateNLFields(result map[string]any) error {
	for key := range result {
		switch key {
		case "status", "pipeline_version", "model", "provenance", "filters", "fallback", "warnings":
		default:
			return invalidAI()
		}
	}
	return nil
}

// Keep the interactive filter response, but never archive query text (including
// deterministic-fallback q) in the AI result or audit trail.
func persistedAIResult(operation string, result map[string]any) map[string]any {
	if operation != "natural_language_search" {
		return result
	}
	filters, ok := result["filters"].(map[string]string)
	if !ok || filters["q"] == "" {
		return result
	}
	copyResult := make(map[string]any, len(result)+1)
	for key, value := range result {
		copyResult[key] = value
	}
	copyFilters := make(map[string]string, len(filters)-1)
	for key, value := range filters {
		if key != "q" {
			copyFilters[key] = value
		}
	}
	sum := sha256.Sum256([]byte(filters["q"]))
	copyResult["filters"] = copyFilters
	copyResult["filter_metadata"] = map[string]any{"q_length": len(filters["q"]), "q_sha256": hex.EncodeToString(sum[:])}
	return copyResult
}

