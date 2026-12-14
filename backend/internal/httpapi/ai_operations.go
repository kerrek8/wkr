package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

type aiSource struct {
	ID                  string          `json:"id"`
	Rank                int             `json:"rank"`
	Distance            float64         `json:"distance"`
	ResearchCardID      int32           `json:"research_card_id"`
	GeneratedDocumentID int64           `json:"generated_document_id,omitempty"`
	ChunkNumber         int32           `json:"chunk_number"`
	Text                string          `json:"text"`
	ContentHash         string          `json:"content_hash"`
	Model               string          `json:"model"`
	PipelineVersion     string          `json:"pipeline_version"`
	Provenance          json.RawMessage `json:"provenance"`
}

type aiRetrievalInput struct {
	Query          string `json:"query"`
	ResearchCardID *int32 `json:"research_card_id"`
	Limit          *int   `json:"limit"`
}

type aiRetrievalSource struct {
	ID                  string          `json:"id"`
	Text                string          `json:"text"`
	Title               string          `json:"title"`
	Provenance          json.RawMessage `json:"provenance"`
	Rank                int             `json:"rank"`
	Distance            float64         `json:"distance"`
	ResearchCardID      int32           `json:"research_card_id"`
	GeneratedDocumentID int64           `json:"generated_document_id,omitempty"`
	ChunkNumber         int32           `json:"chunk_number"`
}

const (
	maxRAGSourceBytes  = 16_000
	maxRAGContextBytes = 40_000
)

func ragInputSources(sources []aiSource) []map[string]any {
	result := make([]map[string]any, 0, len(sources))
	for i := range sources {
		source := &sources[i]
		result = append(result, map[string]any{"id": source.ID, "text": source.Text, "title": retrievalTitle(source), "provenance": source.Provenance})
	}
	return result
}

func readAIRetrievalInput(w http.ResponseWriter, r *http.Request) (aiRetrievalInput, bool) {
	var input aiRetrievalInput
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Некорректный запрос поиска")
		return input, false
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Limit == nil {
		defaultLimit := 5
		input.Limit = &defaultLimit
	}
	if input.Query == "" || utf8.RuneCountInString(input.Query) > 10_000 ||
		*input.Limit < 1 || *input.Limit > 20 || (input.ResearchCardID != nil && *input.ResearchCardID < 1) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Укажите query и корректные параметры поиска")
		return input, false
	}
	return input, true
}

func (s *server) authorizedRetrievalInput(w http.ResponseWriter, r *http.Request) (aiRetrievalInput, bool) {
	input, ok := readAIRetrievalInput(w, r)
	if ok && input.ResearchCardID != nil && !s.cardVisible(r.Context(), int(*input.ResearchCardID), userFromContext(r)) {
		writeError(w, http.StatusNotFound, "not_found", "Карточка не найдена")
		return input, false
	}
	return input, ok
}

func retrievalMetadata(input aiRetrievalInput) map[string]any {
	metadata := map[string]any{"query_length": utf8.RuneCountInString(input.Query), "limit": *input.Limit}
	if input.ResearchCardID != nil {
		metadata["research_card_id"] = *input.ResearchCardID
	}
	return metadata
}

func retrievalTitle(source *aiSource) string {
	if source.GeneratedDocumentID > 0 {
		return fmt.Sprintf("Документ %d, фрагмент %d", source.GeneratedDocumentID, source.ChunkNumber)
	}
	return fmt.Sprintf("Карточка %d, фрагмент %d", source.ResearchCardID, source.ChunkNumber)
}

func retrievalResponseSources(sources []aiSource) []aiRetrievalSource {
	result := make([]aiRetrievalSource, 0, len(sources))
	for i := range sources {
		source := &sources[i]
		result = append(result, aiRetrievalSource{
			ID: source.ID, Text: source.Text, Title: retrievalTitle(source), Provenance: source.Provenance,
			Rank: source.Rank, Distance: source.Distance, ResearchCardID: source.ResearchCardID,
			GeneratedDocumentID: source.GeneratedDocumentID, ChunkNumber: source.ChunkNumber,
		})
	}
	return result
}

type retrievalFlags struct {
	truncated bool
	stale     bool
}

func retrievalWarnings(sources []aiSource, flags retrievalFlags) []string {
	warnings := make([]string, 0, 3)
	if flags.stale {
		warnings = append(warnings, "stale_index")
	}
	if flags.truncated {
		warnings = append(warnings, "source_context_limited")
	}
	if len(sources) == 0 {
		warnings = append(warnings, "no_verified_sources")
	}
	return warnings
}

func (s *server) retrieveAIContext(r *http.Request, input aiRetrievalInput, user currentUser) ([]aiSource, retrievalFlags, error) {
	var flags retrievalFlags
	embedding, err := s.aiJSON(r, "/v1/embeddings", map[string]string{"text": input.Query})
	if err != nil {
		return nil, flags, err
	}
	model := s.embeddingModelName()
	if validationErr := validateEmbeddingResult(embedding, model); validationErr != nil {
		return nil, flags, validationErr
	}
	queryVector, err := vectorLiteral(embedding["embedding"])
	if err != nil {
		return nil, flags, err
	}
	cardID := int32(0)
	if input.ResearchCardID != nil {
		cardID = *input.ResearchCardID
	}
	params := store.RetrieveVisibleEmbeddingsParams{
		QueryVector: queryVector, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
		CardID: cardID, ModelName: model, PipelineVersion: "embedding-v1", ResultLimit: 20,
	}
	sources := make([]aiSource, 0, *input.Limit)
	checked := make(map[int32]bool)
	totalBytes := 0
	ctx := r.Context()
	err = s.readIndexSnapshot(ctx, func(ctx context.Context, q *store.Queries) error {
		for {
			rows, queryErr := q.RetrieveVisibleEmbeddings(ctx, params)
			if queryErr != nil {
				return queryErr
			}
			for i := range rows {
				row := &rows[i]
				current, known := checked[row.ResearchCardID]
				if !known {
					index, loadErr := s.loadCardIndex(ctx, q, row.ResearchCardID, user)
					if loadErr != nil && !indexContentError(loadErr) {
						return loadErr
					}
					current = index.current()
					checked[row.ResearchCardID] = current
				}
				if !current {
					flags.stale = true
					if cardID != 0 {
						return nil
					}
					continue
				}
				if len(row.SourceText) > maxRAGSourceBytes || totalBytes+len(row.SourceText) > maxRAGContextBytes {
					flags.truncated = true
					return nil
				}
				if math.IsNaN(row.Distance) || math.IsInf(row.Distance, 0) {
					return classifiedAIError(http.StatusInternalServerError, "ai_persistence_error", "persistence", "invalid_retrieval_distance")
				}
				totalBytes += len(row.SourceText)
				sources = append(sources, aiSource{
					ID: row.SourceID, Rank: len(sources) + 1, Distance: row.Distance, ResearchCardID: row.ResearchCardID,
					ChunkNumber: row.ChunkNumber, Text: row.SourceText, ContentHash: row.ContentHash, Model: row.ModelName,
					PipelineVersion: row.PipelineVersion, Provenance: row.Provenance,
				})
				if len(sources) == *input.Limit {
					return nil
				}
			}
			if len(rows) < int(params.ResultLimit) {
				return nil
			}
			params.ResultOffset += int64(len(rows))
		}
	})
	return sources, flags, err
}

func ragResponseResult(answer string, sources []aiSource, flags retrievalFlags) map[string]any {
	warnings := retrievalWarnings(sources, flags)
	return map[string]any{
		"status": "succeeded", "pipeline_version": "rag-v2", "answer": answer,
		"model": "", "sources": retrievalResponseSources(sources), "warnings": warnings,
		"provenance": map[string]any{"source_ids": sourceIDs(sources)},
	}
}

// Returned references are replaced by database-owned values, never provider text.
func constrainAISources(result map[string]any, allowed []aiSource) error {
	values, ok := result["sources"].([]any)
	if !ok {
		return invalidAI()
	}
	byID := make(map[string]aiSource, len(allowed))
	for i := range allowed {
		byID[allowed[i].ID] = allowed[i]
	}
	selected := make([]aiSource, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		ref, ok := value.(map[string]any)
		if !ok {
			return invalidAI()
		}
		id, ok := ref["id"].(string)
		if !ok || seen[id] {
			return invalidAI()
		}
		source, ok := byID[id]
		if !ok {
			return invalidAI()
		}
		seen[id] = true
		selected = append(selected, source)
	}
	result["sources"] = selected
	return nil
}

func (s *server) aiConclusionDraft(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ResearchCardID int32 `json:"research_card_id"`
	}
	if decodeJSON(r, &input) != nil || input.ResearchCardID < 1 {
		writeError(w, 400, "invalid_request", "Укажите research_card_id")
		return
	}
	user := userFromContext(r)
	if !s.cardVisible(r.Context(), int(input.ResearchCardID), user) {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return
	}
	run, err := s.beginAI(r, "llm_conclusion_draft", "conclusion-draft-v2", s.llmModelName(), map[string]any{"research_card_id": input.ResearchCardID})
	if err != nil {
		writeError(w, 500, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	var index cardIndex
	err = s.readIndexSnapshot(r.Context(), func(snapshotCtx context.Context, q *store.Queries) error {
		var loadErr error
		index, loadErr = s.loadCardIndex(snapshotCtx, q, input.ResearchCardID, user)
		if indexContentError(loadErr) {
			return nil
		}
		return loadErr
	})
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	card := index.card
	if len(card) > 128<<10 || !json.Valid(card) {
		s.failAI(w, r, run, invalidAI())
		return
	}
	rows := index.stored
	stale := len(rows) > 0 && !index.current()
	if stale {
		rows = nil
	} else if len(rows) > 10 {
		rows = rows[:10]
	}
	sources := make([]aiSource, 0, len(rows))
	textBytes := 0
	for i := range rows {
		row := &rows[i]
		if len(row.SourceText) > maxRAGSourceBytes || textBytes+len(row.SourceText) > maxRAGContextBytes {
			break
		}
		textBytes += len(row.SourceText)
		sources = append(sources, aiSource{ID: row.SourceID, Rank: len(sources) + 1, ResearchCardID: row.ResearchCardID, GeneratedDocumentID: row.GeneratedDocumentID.Int64, ChunkNumber: row.ChunkNumber, Text: row.SourceText, ContentHash: row.ContentHash, Model: row.ModelName, PipelineVersion: row.PipelineVersion, Provenance: row.Provenance})
	}
	result, err := s.aiJSON(r, "/v1/conclusion-draft", map[string]any{"research_card_id": input.ResearchCardID, "context": map[string]any{"card": json.RawMessage(card), "sources": ragInputSources(sources)}})
	if err == nil {
		err = validateAIResult(result, run.version)
	}
	if err == nil {
		err = constrainAISources(result, sources)
	}
	if err == nil {
		draft, ok := result["draft"].(string)
		if !ok || strings.TrimSpace(draft) == "" || len(draft) > 100000 {
			err = invalidAI()
		}
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	if stale {
		warnings, _ := result["warnings"].([]any)
		result["warnings"] = append(warnings, "stale_index")
	}
	s.completeAI(w, r, run, result)
}

func validatedAIFilters(value any) (map[string]string, error) {
	values, ok := value.(map[string]any)
	if !ok {
		return nil, invalidAI()
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, invalidAI()
		}
		switch key {
		case "q":
			if len([]rune(text)) > 500 {
				return nil, invalidAI()
			}
			text = strings.TrimSpace(text)
		case "status":
			if text != "draft" && text != "in_review" && text != "approved" && text != "archived" {
				return nil, invalidAI()
			}
		case "date_from", "date_to":
			if parsed, err := time.Parse("2006-01-02", text); err != nil || parsed.Format("2006-01-02") != text {
				return nil, invalidAI()
			}
		default:
			return nil, invalidAI()
		}
		result[key] = text
	}
	if result["date_from"] != "" && result["date_to"] != "" && result["date_from"] > result["date_to"] {
		return nil, invalidAI()
	}
	return result, nil
}
func (s *server) aiNLSearch(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Query    string `json:"query"`
		Page     int    `json:"page"`
		PageSize int    `json:"page_size"`
	}
	if decodeJSON(r, &input) != nil || strings.TrimSpace(input.Query) == "" || len(input.Query) > 1000 || input.Page < 0 || input.Page > 1000000 || input.PageSize < 0 || input.PageSize > 100 {
		writeError(w, 400, "invalid_request", "Укажите query и корректную страницу")
		return
	}
	if input.Page == 0 {
		input.Page = 1
	}
	if input.PageSize == 0 {
		input.PageSize = 20
	}
	run, err := s.beginAI(r, "natural_language_search", "nl-search-v2", s.llmModelName(), map[string]any{"query_length": len(input.Query)})
	if err != nil {
		writeError(w, 500, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	result, err := s.aiJSON(r, "/v1/nl-search", map[string]string{"query": strings.TrimSpace(input.Query)})
	if err == nil {
		err = validateAIResult(result, run.version)
	}
	if err == nil {
		err = validateNLFields(result)
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	filters, err := validatedAIFilters(result["filters"])
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	user := userFromContext(r)
	total, err := s.store.CountCards(r.Context(), store.CountCardsParams{Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID), Status: filters["status"], Search: filters["q"], DateFrom: filters["date_from"], DateTo: filters["date_to"]})
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	rows, err := s.store.ListCards(r.Context(), store.ListCardsParams{Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID), Status: filters["status"], Search: filters["q"], DateFrom: filters["date_from"], DateTo: filters["date_to"], Limit: int32Value(input.PageSize), Offset: int32Value((input.Page - 1) * input.PageSize)})
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	items := make([]dto.CardListItem, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		items = append(items, dto.CardListItem{ID: int(row.ID), CardNumber: row.CardNumber, Title: row.Title, Status: row.Status, StatusName: row.StatusName, ResearchType: row.ResearchType, WaterBody: row.WaterBody, UpdatedAt: row.UpdatedAt.Time})
	}
	result["filters"], result["items"], result["page"], result["page_size"], result["total"] = filters, items, input.Page, input.PageSize, total
	s.completeAI(w, r, run, result)
}

func (s *server) aiRetrieve(w http.ResponseWriter, r *http.Request) {
	input, ok := s.authorizedRetrievalInput(w, r)
	if !ok {
		return
	}
	user := userFromContext(r)
	run, err := s.beginAI(r, "embedding", "embedding-v1", s.embeddingModelName(), retrievalMetadata(input))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	sources, flags, err := s.retrieveAIContext(r, input, user)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	result := map[string]any{
		"status": "succeeded", "pipeline_version": "retrieval-v1", "model": s.embeddingModelName(),
		"dimensions": 384, "sources": retrievalResponseSources(sources),
		"warnings":   retrievalWarnings(sources, flags),
		"provenance": map[string]any{"source_ids": sourceIDs(sources), "retrieval_pipeline_version": "retrieval-v1"},
	}
	s.completeAI(w, r, run, result)
}

func (s *server) aiRAGSearch(w http.ResponseWriter, r *http.Request) {
	input, ok := s.authorizedRetrievalInput(w, r)
	if !ok {
		return
	}
	user := userFromContext(r)
	run, err := s.beginAI(r, "rag", "rag-v2", s.llmModelName(), retrievalMetadata(input))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	sources, flags, err := s.retrieveAIContext(r, input, user)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	if len(sources) == 0 {
		result := ragResponseResult("", nil, flags)
		result["model"] = run.model
		s.completeAI(w, r, run, result)
		return
	}
	answer, err := s.aiJSON(r, "/v1/rag-search", map[string]any{
		"query": input.Query, "sources": ragInputSources(sources), "top_k": *input.Limit,
	})
	if err == nil {
		err = validateAIResult(answer, run.version)
	}
	if err == nil && answer["status"] != "succeeded" {
		err = invalidAI()
	}
	if err == nil {
		model, _ := answer["model"].(string)
		if model != run.model {
			err = classifiedAIError(http.StatusBadGateway, "provider_invalid_response", "response_validation", "rag_model_mismatch")
		}
	}
	if err == nil {
		err = constrainAISources(answer, sources)
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	selected, ok := answer["sources"].([]aiSource)
	if !ok || len(selected) > *input.Limit {
		s.failAI(w, r, run, invalidAI())
		return
	}
	text, ok := answer["answer"].(string)
	if !ok || utf8.RuneCountInString(text) > 100_000 || (len(selected) > 0 && strings.TrimSpace(text) == "") {
		s.failAI(w, r, run, invalidAI())
		return
	}
	if len(selected) == 0 {
		text = ""
	}
	result := ragResponseResult(text, selected, flags)
	result["model"] = run.model
	s.completeAI(w, r, run, result)
}

func sourceIDs(sources []aiSource) []string {
	ids := make([]string, 0, len(sources))
	for i := range sources {
		ids = append(ids, sources[i].ID)
	}
	return ids
}
