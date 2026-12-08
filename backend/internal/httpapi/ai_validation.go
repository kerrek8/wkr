package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"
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

func validDocumentProvenance(value any, cardID int32, attachmentID int64, hash string) bool {
	provenance, ok := value.(map[string]any)
	return ok && provenance["research_card_id"] == float64(cardID) && provenance["attachment_id"] == float64(attachmentID) && provenance["sha256"] == hash
}

func validatedChunkEntities(value any, id, text string) ([]map[string]any, error) {
	values, ok := value.([]any)
	if !ok || len(values) > len([]rune(text)) {
		return nil, invalidAI()
	}
	entities := make([]map[string]any, 0, len(values))
	runes := []rune(text)
	for _, raw := range values {
		entity, ok := raw.(map[string]any)
		if !ok {
			return nil, invalidAI()
		}
		typeName, _ := entity["type"].(string)
		if typeName != "PER" && typeName != "ORG" && typeName != "LOC" && typeName != "MISC" {
			continue
		}
		start, startOK := entity["start"].(float64)
		end, endOK := entity["end"].(float64)
		value, valueOK := entity["value"].(string)
		normalized, normalizedOK := entity["normalized_value"].(string)
		if entity["chunk_id"] != id || !startOK || !endOK || start < 0 || start != math.Trunc(start) || end != math.Trunc(end) || end <= start || end > float64(len(runes)) || !valueOK || !normalizedOK || strings.TrimSpace(normalized) == "" || len(normalized) > 4000 {
			return nil, invalidAI()
		}
		if value != string(runes[int(start):int(end)]) {
			return nil, invalidAI()
		}
		entities = append(entities, map[string]any{"type": typeName, "value": value, "normalized_value": normalized, "chunk_id": id, "start": start, "end": end})
	}
	return entities, nil
}
