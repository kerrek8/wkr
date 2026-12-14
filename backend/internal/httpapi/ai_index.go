package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/vniro/web-mvp/backend/internal/store"
)

const (
	cardIndexChunkCharacters = 600
	cardIndexChunkOverlap    = 80
	maxCardIndexChunks       = 64
	maxCardIndexTextRunes    = cardIndexChunkCharacters * maxCardIndexChunks
)

type cardIndex struct {
	card   []byte
	chunks []string
	stored []store.ListVisibleCardEmbeddingSourcesRow
}

func chunkHash(chunk string) string {
	hash := sha256.Sum256([]byte(chunk))
	return hex.EncodeToString(hash[:])
}

func (index *cardIndex) current() bool {
	if len(index.chunks) == 0 || len(index.stored) != len(index.chunks) {
		return false
	}
	for i, chunk := range index.chunks {
		row := &index.stored[i]
		if int(row.ChunkNumber) != i || row.SourceText != chunk || row.ContentHash != chunkHash(chunk) {
			return false
		}
	}
	return true
}

// Load the whole ordered set, including one extra row to detect an obsolete tail.
// The caller supplies one snapshot for the projection and all its fragments.
func (s *server) loadCardIndex(ctx context.Context, q *store.Queries, id int32, user currentUser) (cardIndex, error) {
	var index cardIndex
	var err error
	index.stored, err = q.ListVisibleCardEmbeddingSources(ctx, store.ListVisibleCardEmbeddingSourcesParams{
		CardID: id, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
		ModelName: s.embeddingModelName(), PipelineVersion: "embedding-v1", ResultLimit: maxCardIndexChunks + 1,
	})
	if err != nil {
		return index, err
	}
	index.card, err = q.GetCardJSON(ctx, id)
	if err != nil {
		return index, err
	}
	var card indexCard
	if unmarshalErr := json.Unmarshal(index.card, &card); unmarshalErr != nil {
		return index, unmarshalErr
	}
	if len(card.Samples) > 0 {
		labels, labelErr := q.GetCardIndexLabels(ctx, id)
		if labelErr != nil {
			return index, labelErr
		}
		if unmarshalErr := json.Unmarshal(labels, &card.labels); unmarshalErr != nil {
			return index, unmarshalErr
		}
	}
	text, err := cardIndexText(&card)
	if err != nil {
		return index, err
	}
	index.chunks, err = splitCardIndexText(text)
	return index, err
}

func (s *server) readIndexSnapshot(ctx context.Context, read func(context.Context, *store.Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return read(ctx, s.store.WithTx(tx))
	})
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
	id := int32Value(cardID)
	var index cardIndex
	err = s.readIndexSnapshot(r.Context(), func(ctx context.Context, q *store.Queries) error {
		var loadErr error
		index, loadErr = s.loadCardIndex(ctx, q, id, user)
		return loadErr
	})
	var vectors []string
	if err == nil && !index.current() {
		vectors, err = s.embedCardChunks(r, run, index.chunks)
	}
	result := map[string]any{
		"status": "succeeded", "pipeline_version": run.version, "model": run.model,
		"indexed_chunks": len(index.chunks), "sources": []any{},
	}
	if err == nil {
		err = s.finishAI(r, run, result, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
			_, lockErr := q.LockCardForAIIndex(ctx, store.LockCardForAIIndexParams{
				CardID: id, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
			})
			if errors.Is(lockErr, pgx.ErrNoRows) {
				return classifiedAIError(http.StatusNotFound, "not_found", "request_validation", "card_not_visible")
			}
			if lockErr != nil {
				return lockErr
			}
			latest, loadErr := s.loadCardIndex(ctx, q, id, user)
			if loadErr != nil && !indexContentError(loadErr) {
				return loadErr
			}
			current := latest.current()
			if !slices.Equal(index.chunks, latest.chunks) || (vectors == nil && !current) {
				return classifiedAIError(http.StatusConflict, "card_changed", "request_validation", "card_changed")
			}
			if current {
				return nil
			}
			if deleteErr := q.DeleteResearchCardEmbeddings(ctx, id); deleteErr != nil {
				return deleteErr
			}
			for i, chunk := range index.chunks {
				if insertErr := q.CreateResearchCardEmbedding(ctx, store.CreateResearchCardEmbeddingParams{
					ResearchCardID: id, ChunkNumber: int32Value(i), ContentHash: chunkHash(chunk),
					SourceText: chunk, Embedding: vectors[i], ModelName: run.model, PipelineVersion: run.version,
				}); insertErr != nil {
					return insertErr
				}
			}
			return nil
		})
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	result["request_id"] = run.id
	writeJSON(w, http.StatusOK, result)
}

func indexContentError(err error) bool {
	var failure *aiError
	return errors.As(err, &failure) && (failure.code == "ai_input_too_large" || failure.code == "ai_index_empty")
}

func validateEmbeddingResult(result map[string]any, model string) error {
	if err := validateAIResult(result, "embedding-v1"); err != nil {
		return err
	}
	if result["status"] != "succeeded" {
		return invalidAI()
	}
	if result["model"] != model {
		return classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_model_mismatch")
	}
	if result["dimensions"] != float64(384) {
		return classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_dimension_mismatch")
	}
	return nil
}

func (s *server) embedCardChunks(r *http.Request, run aiRun, chunks []string) ([]string, error) {
	batch, err := s.aiJSON(r, "/v1/embeddings/batch", map[string][]string{"texts": chunks})
	if err == nil {
		err = validateEmbeddingResult(batch, run.model)
	}
	if err != nil {
		return nil, err
	}
	embeddings, ok := batch["embeddings"].([]any)
	if !ok || len(embeddings) != len(chunks) {
		return nil, classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "embedding_count_mismatch")
	}
	vectors := make([]string, len(chunks))
	for i, embedding := range embeddings {
		vectors[i], err = vectorLiteral(embedding)
		if err != nil {
			return nil, err
		}
	}
	return vectors, nil
}

type indexCard struct {
	CardNumber        string `json:"card_number"`
	Title             string `json:"title"`
	ResearchType      string `json:"research_type"`
	WaterBody         string `json:"water_body"`
	Status            string `json:"status"`
	CatchPeriodText   string `json:"catch_period_text"`
	CatchDateStart    string `json:"catch_date_start"`
	CatchDateEnd      string `json:"catch_date_end"`
	AnalysisDateStart string `json:"analysis_date_start"`
	AnalysisDateEnd   string `json:"analysis_date_end"`
	Clinical          string `json:"clinical_summary"`
	Conclusion        string `json:"conclusion"`
	Methods           []struct {
		Name      string `json:"method"`
		Reference string `json:"reference_document"`
		Note      string `json:"note"`
	} `json:"methods"`
	Samples []struct {
		ID            int         `json:"id"`
		FishSpecies   string      `json:"fish_species"`
		FishAge       string      `json:"fish_age"`
		ExaminedCount json.Number `json:"examined_count"`
		Weight        string      `json:"sample_weight_or_size"`
		Note          string      `json:"note"`
		Absent        bool        `json:"parasites_in_muscles_absent"`
		Measurements  []struct {
			ID          int         `json:"id"`
			Name        string      `json:"indicator"`
			Qualifier   string      `json:"value_qualifier"`
			Numeric     json.Number `json:"numeric_value"`
			Uncertainty json.Number `json:"uncertainty_value"`
			Text        string      `json:"text_value"`
			Boolean     *bool       `json:"boolean_value"`
			Raw         string      `json:"raw_display_value"`
		} `json:"measurements"`
		Findings []struct {
			ID               int         `json:"id"`
			Name             string      `json:"parasite"`
			InfectedCount    json.Number `json:"infected_count"`
			ExtensityPercent json.Number `json:"extensity_percent"`
			IntensityMean    json.Number `json:"intensity_mean"`
			AmplitudeMin     json.Number `json:"amplitude_min"`
			AmplitudeMax     json.Number `json:"amplitude_max"`
			AbundanceIndex   json.Number `json:"abundance_index"`
			AverageNumber    json.Number `json:"average_number"`
		} `json:"parasitology_findings"`
	} `json:"samples"`
	labels struct {
		FishCodes     map[int]string `json:"fish_codes"`
		Statuses      map[int]string `json:"statuses"`
		Localizations map[int]string `json:"localizations"`
		Units         map[int]string `json:"units"`
	}
}

func cardIndexText(card *indexCard) (string, error) {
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
	type field struct{ label, value string }
	appendFields := func(fields ...field) bool {
		for _, field := range fields {
			if !appendField(field.label, field.value) {
				return false
			}
		}
		return true
	}
	if !appendFields(
		field{"Номер карточки", card.CardNumber}, field{"Название", card.Title},
		field{"Тип исследования", card.ResearchType}, field{"Водоём", card.WaterBody},
		field{"Статус", card.Status}, field{"Период отбора", card.CatchPeriodText},
		field{"Дата отбора с", card.CatchDateStart}, field{"Дата отбора по", card.CatchDateEnd},
		field{"Дата анализа с", card.AnalysisDateStart}, field{"Дата анализа по", card.AnalysisDateEnd},
		field{"Клиническое описание", card.Clinical}, field{"Заключение", card.Conclusion},
	) {
		return "", cardIndexTooLarge()
	}
	for _, method := range card.Methods {
		if !appendFields(field{"Метод", method.Name}, field{"Источник", method.Reference}, field{"Примечание к методу", method.Note}) {
			return "", cardIndexTooLarge()
		}
	}
	for i := range card.Samples {
		sample := &card.Samples[i]
		prefix := fmt.Sprintf("Проба %d", i+1)
		if !appendFields(
			field{prefix + ", вид рыбы", sample.FishSpecies}, field{prefix + ", код рыбы", card.labels.FishCodes[sample.ID]},
			field{prefix + ", возраст", sample.FishAge}, field{prefix + ", количество исследованных", sample.ExaminedCount.String()},
			field{prefix + ", вес или размер", sample.Weight}, field{prefix + ", примечание", sample.Note},
			field{prefix + ", санитарный статус", card.labels.Statuses[sample.ID]},
		) || (sample.Absent && !appendField(prefix+", паразиты в мышцах", "не обнаружены")) {
			return "", cardIndexTooLarge()
		}
		for j := range sample.Measurements {
			m := &sample.Measurements[j]
			value := m.Numeric.String()
			if m.Uncertainty != "" {
				value += " ± " + m.Uncertainty.String()
			}
			if m.Boolean != nil {
				value = strconv.FormatBool(*m.Boolean)
			}
			if m.Text != "" {
				value = m.Text
			}
			switch m.Qualifier {
			case "less_than":
				value = "< " + value
			case "greater_than":
				value = "> " + value
			case "not_detected":
				value = "не обнаружено"
			}
			if strings.TrimSpace(value) == "" {
				value = m.Raw
			}
			if unit := card.labels.Units[m.ID]; unit != "" {
				value += " " + unit
			}
			if !appendField(prefix+", показатель "+m.Name, value) {
				return "", cardIndexTooLarge()
			}
		}
		for j := range sample.Findings {
			f := &sample.Findings[j]
			label := prefix + ", паразит " + f.Name
			localization := card.labels.Localizations[f.ID]
			if localization == "" {
				localization = "локализация не указана"
			}
			if !appendFields(
				field{label, localization}, field{label + ", заражённых", f.InfectedCount.String()},
				field{label + ", экстенсивность", f.ExtensityPercent.String()}, field{label + ", интенсивность", f.IntensityMean.String()},
				field{label + ", диапазон минимум", f.AmplitudeMin.String()}, field{label + ", диапазон максимум", f.AmplitudeMax.String()},
				field{label + ", индекс обилия", f.AbundanceIndex.String()}, field{label + ", среднее количество", f.AverageNumber.String()},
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
			floor := start + cardIndexChunkCharacters/2
			for boundary > floor && runes[boundary-1] != '\n' {
				boundary--
			}
			if boundary == floor {
				boundary = end
				for boundary > floor && !unicode.IsSpace(runes[boundary-1]) {
					boundary--
				}
			}
			if boundary > floor {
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
		// Avoid starting with a word fragment when the overlap contains a boundary.
		for i := start; i < end; i++ {
			if unicode.IsSpace(runes[i-1]) {
				start = i
				break
			}
		}
	}
	if len(chunks) == 0 {
		return nil, classifiedAIError(http.StatusUnprocessableEntity, "ai_index_empty", "request_validation", "empty_card_content")
	}
	return chunks, nil
}

func cardIndexTooLarge() error {
	return classifiedAIError(http.StatusRequestEntityTooLarge, "ai_input_too_large", "request_validation", "chunk_limit_exceeded")
}
