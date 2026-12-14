package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vniro/web-mvp/backend/internal/store"
)

const (
	cardIndexChunkCharacters = 600
	cardIndexChunkOverlap    = 80
	maxCardIndexChunks       = 64
	maxCardIndexTextRunes    = cardIndexChunkCharacters * maxCardIndexChunks
)

type cardIndexEmbedding struct {
	text        string
	contentHash string
	vector      string
}

func (s *server) indexResearchCard(w http.ResponseWriter, r *http.Request) {
	cardID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if !s.cardVisible(r.Context(), cardID, user) {
		writeError(w, http.StatusNotFound, "not_found", "Карточка не найдена")
		return
	}
	run, err := s.beginAI(r, "embedding", "embedding-v1", s.embeddingModelName(), map[string]any{"research_card_id": cardID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	projection, err := s.documentProjection(r.Context(), cardID)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	text, err := cardIndexText(projection)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	chunks, err := splitCardIndexText(text)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	batch, err := s.aiJSON(r, "/v1/embeddings/batch", map[string]any{"texts": chunks})
	if err == nil {
		err = validateAIResult(batch, run.version)
	}
	if err == nil {
		model, _ := batch["model"].(string)
		if model != run.model {
			err = classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_model_mismatch")
		}
	}
	if err == nil {
		dimensions, ok := batch["dimensions"].(float64)
		if !ok || dimensions != 384 {
			err = classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_dimension_mismatch")
		}
	}
	var embeddings []any
	if err == nil {
		var ok bool
		embeddings, ok = batch["embeddings"].([]any)
		if !ok || len(embeddings) != len(chunks) {
			err = classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_count_mismatch")
		}
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	replacements := make([]cardIndexEmbedding, len(chunks))
	for i, chunk := range chunks {
		vector, vectorErr := vectorLiteral(embeddings[i])
		if vectorErr != nil {
			s.failAI(w, r, run, vectorErr)
			return
		}
		hash := sha256.Sum256([]byte(chunk))
		replacements[i] = cardIndexEmbedding{text: chunk, contentHash: hex.EncodeToString(hash[:]), vector: vector}
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	defer s.rollbackAI(ctx, tx)
	q := s.store.WithTx(tx)
	if err := q.DeleteResearchCardEmbeddings(ctx, int32Value(cardID)); err != nil {
		s.rollbackAI(ctx, tx)
		s.failAI(w, r, run, err)
		return
	}
	for i, replacement := range replacements {
		err := q.CreateResearchCardEmbedding(ctx, store.CreateResearchCardEmbeddingParams{
			ResearchCardID: int32Value(cardID), ChunkNumber: int32Value(i), ContentHash: replacement.contentHash,
			SourceText: replacement.text, Embedding: replacement.vector, ModelName: run.model, PipelineVersion: run.version,
		})
		if err != nil {
			s.rollbackAI(ctx, tx)
			s.failAI(w, r, run, err)
			return
		}
	}
	result := map[string]any{
		"status": "succeeded", "pipeline_version": run.version, "model": run.model,
		"indexed_chunks": len(replacements), "sources": []any{},
	}
	if err := s.finishAITx(ctx, q, r, run, result, aiFailure{}); err != nil {
		s.rollbackAI(ctx, tx)
		s.failAI(w, r, run, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.rollbackAI(ctx, tx)
		s.failAI(w, r, run, err)
		return
	}
	result["request_id"] = run.id
	writeJSON(w, http.StatusOK, result)
}

func cardIndexText(projection documentProjection) (string, error) {
	var text strings.Builder
	characters := 0
	appendField := func(label, value string) bool {
		value = strings.TrimSpace(value)
		if value == "" {
			return true
		}
		length := utf8.RuneCountInString(label) + utf8.RuneCountInString(value) + 3
		if characters+length > maxCardIndexTextRunes {
			return false
		}
		text.WriteString(label)
		text.WriteString(": ")
		text.WriteString(value)
		text.WriteByte('\n')
		characters += length
		return true
	}
	appendFields := func(fields ...struct{ label, value string }) bool {
		for _, field := range fields {
			if !appendField(field.label, field.value) {
				return false
			}
		}
		return true
	}
	card := projection.Card
	if !appendFields(
		struct{ label, value string }{"Номер карточки", card.CardNumber},
		struct{ label, value string }{"Название", card.Title},
		struct{ label, value string }{"Тип исследования", card.ResearchType},
		struct{ label, value string }{"Водоём", card.WaterBody},
		struct{ label, value string }{"Статус", card.Status},
		struct{ label, value string }{"Период отбора", card.CatchPeriodText},
		struct{ label, value string }{"Дата отбора с", card.CatchDateStart},
		struct{ label, value string }{"Дата отбора по", card.CatchDateEnd},
		struct{ label, value string }{"Дата анализа с", card.AnalysisDateStart},
		struct{ label, value string }{"Дата анализа по", card.AnalysisDateEnd},
		struct{ label, value string }{"Заключение", card.Conclusion},
	) {
		return "", cardIndexTooLarge()
	}
	for sampleNumber, sample := range projection.Samples {
		prefix := fmt.Sprintf("Проба %d", sampleNumber+1)
		if !appendFields(
			struct{ label, value string }{prefix + ", вид рыбы", sample.FishSpecies},
			struct{ label, value string }{prefix + ", код рыбы", sample.FishCode},
			struct{ label, value string }{prefix + ", возраст", sample.FishAge},
			struct{ label, value string }{prefix + ", количество исследованных", sample.ExaminedCount},
			struct{ label, value string }{prefix + ", вес или размер", sample.Weight},
			struct{ label, value string }{prefix + ", примечание", sample.Note},
			struct{ label, value string }{prefix + ", санитарный статус", sample.Sanitary},
		) {
			return "", cardIndexTooLarge()
		}
		for _, measurement := range sample.Measurements {
			label := prefix + ", показатель " + strings.TrimSpace(measurement.Name)
			if strings.TrimSpace(measurement.Name) == "" {
				label += strings.TrimSpace(measurement.Code)
			}
			value := measurement.RawDisplayValue
			if strings.TrimSpace(value) == "" {
				value = strings.Join([]string{measurement.Qualifier, measurement.NumericValue, measurement.TextValue, measurement.BooleanValue}, " ")
			}
			if !appendField(label, value) {
				return "", cardIndexTooLarge()
			}
		}
		for _, finding := range sample.Findings {
			label := prefix + ", паразит " + strings.TrimSpace(finding.Name)
			if strings.TrimSpace(finding.Name) == "" {
				label += strings.TrimSpace(finding.Code)
			}
			if !appendFields(
				struct{ label, value string }{label, finding.Localization},
				struct{ label, value string }{label + ", заражённых", finding.InfectedCount},
				struct{ label, value string }{label + ", экстенсивность", finding.ExtensityPercent},
				struct{ label, value string }{label + ", интенсивность", finding.IntensityMean},
				struct{ label, value string }{label + ", диапазон минимум", finding.AmplitudeMin},
				struct{ label, value string }{label + ", диапазон максимум", finding.AmplitudeMax},
				struct{ label, value string }{label + ", индекс обилия", finding.AbundanceIndex},
				struct{ label, value string }{label + ", среднее количество", finding.AverageNumber},
			) {
				return "", cardIndexTooLarge()
			}
		}
	}
	return strings.TrimSpace(text.String()), nil
}

func splitCardIndexText(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, classifiedAIError(http.StatusUnprocessableEntity, "ai_index_empty", "request_validation", "empty_card_content")
	}
	if utf8.RuneCountInString(value) > maxCardIndexTextRunes {
		return nil, cardIndexTooLarge()
	}
	runes := []rune(value)
	capacity := (len(runes) + cardIndexChunkCharacters - 1) / (cardIndexChunkCharacters - cardIndexChunkOverlap)
	if capacity > maxCardIndexChunks {
		capacity = maxCardIndexChunks
	}
	chunks := make([]string, 0, capacity)
	for start := 0; start < len(runes); {
		end := min(start+cardIndexChunkCharacters, len(runes))
		if end < len(runes) {
			boundary := end
			for boundary > start+cardIndexChunkCharacters/2 && !unicode.IsSpace(runes[boundary-1]) {
				boundary--
			}
			if boundary > start+cardIndexChunkCharacters/2 {
				end = boundary
			}
		}
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			if len(chunks) == maxCardIndexChunks {
				return nil, cardIndexTooLarge()
			}
			chunks = append(chunks, chunk)
		}
		if end == len(runes) {
			break
		}
		start = end - cardIndexChunkOverlap
	}
	if len(chunks) == 0 {
		return nil, classifiedAIError(http.StatusUnprocessableEntity, "ai_index_empty", "request_validation", "empty_card_content")
	}
	return chunks, nil
}

func cardIndexTooLarge() error {
	return classifiedAIError(http.StatusRequestEntityTooLarge, "ai_input_too_large", "request_validation", "chunk_limit_exceeded")
}
