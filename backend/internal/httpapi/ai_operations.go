package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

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

func ragInputSources(sources []aiSource) []map[string]any {
	result := make([]map[string]any, 0, len(sources))
	for i := range sources {
		source := &sources[i]
		result = append(result, map[string]any{"id": source.ID, "text": source.Text, "title": fmt.Sprintf("Карточка %d, фрагмент %d", source.ResearchCardID, source.ChunkNumber), "provenance": source.Provenance})
	}
	return result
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
	card, err := s.store.GetCardJSON(r.Context(), input.ResearchCardID)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	if len(card) > 128<<10 || !json.Valid(card) {
		s.failAI(w, r, run, invalidAI())
		return
	}
	rows, err := s.store.ListVisibleCardEmbeddingSources(r.Context(), store.ListVisibleCardEmbeddingSourcesParams{CardID: input.ResearchCardID, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID), ModelName: s.embeddingModelName(), PipelineVersion: "embedding-v1", ResultLimit: 10})
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	sources := make([]aiSource, 0, len(rows))
	textBytes := 0
	for i := range rows {
		row := &rows[i]
		if len(row.SourceText) > 16000 || textBytes+len(row.SourceText) > 40000 {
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

