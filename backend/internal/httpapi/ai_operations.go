package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

type aiSearchInput struct {
	Query          string `json:"query"`
	ResearchCardID int32  `json:"research_card_id"`
	Limit          int32  `json:"limit"`
}
type aiSource struct {
	ID                  string          `json:"id"`
	Rank                int             `json:"rank"`
	Distance            float64         `json:"distance"`
	ResearchCardID      int32           `json:"research_card_id"`
	AttachmentID        int64           `json:"attachment_id,omitempty"`
	GeneratedDocumentID int64           `json:"generated_document_id,omitempty"`
	ChunkNumber         int32           `json:"chunk_number"`
	Text                string          `json:"text"`
	ContentHash         string          `json:"content_hash"`
	Model               string          `json:"model"`
	PipelineVersion     string          `json:"pipeline_version"`
	Provenance          json.RawMessage `json:"provenance"`
}

func (s *server) parseAISearch(w http.ResponseWriter, r *http.Request) (aiSearchInput, bool) {
	var input aiSearchInput
	if decodeJSON(r, &input) != nil || len(input.Query) > 1000 || strings.TrimSpace(input.Query) == "" || input.ResearchCardID < 0 || input.Limit < 0 || input.Limit > 20 {
		writeError(w, 400, "invalid_request", "Укажите query, research_card_id и limit от 1 до 20")
		return input, false
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Limit == 0 {
		input.Limit = 5
	}
	if input.ResearchCardID > 0 && !s.cardVisible(r.Context(), int(input.ResearchCardID), userFromContext(r)) {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return input, false
	}
	return input, true
}
func (s *server) retrieveAISources(r *http.Request, input aiSearchInput) ([]aiSource, error) {
	embedding, err := s.aiJSON(r, "/v1/embeddings", map[string]any{"text": input.Query})
	if err != nil {
		return nil, err
	}
	if validationErr := validateAIResult(embedding, "embedding-v1"); validationErr != nil {
		return nil, validationErr
	}
	if embedding["status"] != "succeeded" || embedding["model"] != s.embeddingModelName() {
		return nil, invalidAI()
	}
	if embedding["dimensions"] != float64(384) {
		return nil, &aiError{502, "embedding_dimension_mismatch"}
	}
	vector, err := vectorLiteral(embedding["embedding"])
	if err != nil {
		return nil, err
	}
	user := userFromContext(r)
	rows, err := s.store.RetrieveVisibleEmbeddings(r.Context(), store.RetrieveVisibleEmbeddingsParams{QueryVector: vector, CardID: input.ResearchCardID, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID), ModelName: s.embeddingModelName(), PipelineVersion: "embedding-v1", ResultLimit: input.Limit})
	if err != nil {
		return nil, err
	}
	sources := make([]aiSource, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if math.IsNaN(row.Distance) || math.IsInf(row.Distance, 0) || len(row.SourceText) > 16000 {
			return nil, invalidAI()
		}
		sources = append(sources, aiSource{ID: row.SourceID, Rank: len(sources) + 1, Distance: row.Distance, ResearchCardID: row.ResearchCardID, AttachmentID: row.AttachmentID.Int64, GeneratedDocumentID: row.GeneratedDocumentID.Int64, ChunkNumber: row.ChunkNumber, Text: row.SourceText, ContentHash: row.ContentHash, Model: row.ModelName, PipelineVersion: row.PipelineVersion, Provenance: row.Provenance})
	}
	return sources, nil
}
func (s *server) aiRetrieval(w http.ResponseWriter, r *http.Request) {
	input, ok := s.parseAISearch(w, r)
	if !ok {
		return
	}
	run, err := s.beginAI(r, "embedding", "retrieval-v1", s.embeddingModelName(), map[string]any{"query_length": len(input.Query), "research_card_id": input.ResearchCardID, "limit": input.Limit})
	if err != nil {
		writeError(w, 500, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	sources, err := s.retrieveAISources(r, input)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	warnings := []string{}
	if len(sources) == 0 {
		warnings = append(warnings, "no_verified_sources")
	}
	s.completeAI(w, r, run, map[string]any{"status": "succeeded", "pipeline_version": run.version, "model": run.model, "dimensions": 384, "sources": sources, "warnings": warnings})
}
func (s *server) aiRAGSearch(w http.ResponseWriter, r *http.Request) {
	input, ok := s.parseAISearch(w, r)
	if !ok {
		return
	}
	run, err := s.beginAI(r, "rag", "rag-v2", s.llmModelName(), map[string]any{"query_length": len(input.Query), "research_card_id": input.ResearchCardID, "limit": input.Limit})
	if err != nil {
		writeError(w, 500, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	sources, err := s.retrieveAISources(r, input)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	if len(sources) == 0 {
		s.completeAI(w, r, run, map[string]any{"status": "succeeded", "pipeline_version": run.version, "model": run.model, "answer": "", "sources": sources, "warnings": []string{"no_verified_sources"}})
		return
	}
	result, err := s.aiJSON(r, "/v1/rag-search", map[string]any{"query": input.Query, "sources": ragInputSources(sources), "top_k": input.Limit})
	if err == nil {
		err = validateAIResult(result, run.version)
	}
	if err == nil {
		err = constrainAISources(result, sources)
	}
	if err == nil {
		answer, ok := result["answer"].(string)
		if !ok || len(answer) > 100000 {
			err = invalidAI()
		}
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	s.completeAI(w, r, run, result)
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
		sources = append(sources, aiSource{ID: row.SourceID, Rank: len(sources) + 1, ResearchCardID: row.ResearchCardID, AttachmentID: row.AttachmentID.Int64, GeneratedDocumentID: row.GeneratedDocumentID.Int64, ChunkNumber: row.ChunkNumber, Text: row.SourceText, ContentHash: row.ContentHash, Model: row.ModelName, PipelineVersion: row.PipelineVersion, Provenance: row.Provenance})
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

type processedChunk struct {
	number             int32
	text, hash, vector string
}

func (s *server) validateDocumentResult(result map[string]any, cardID int32, attachmentID int64, hash string) ([]processedChunk, error) {
	if err := validateAIResult(result, "document-ner-v1"); err != nil {
		return nil, err
	}
	if result["status"] != "succeeded" {
		return nil, invalidAI()
	}
	if result["dimensions"] != float64(384) {
		return nil, &aiError{502, "embedding_dimension_mismatch"}
	}
	if result["model"] != s.nerModelName() || result["ner_model"] != s.nerModelName() || result["embedding_model"] != s.embeddingModelName() || result["sha256"] != hash {
		return nil, invalidAI()
	}
	if result["content_hash"] != hash || !validDocumentProvenance(result["provenance"], cardID, attachmentID, hash) {
		return nil, invalidAI()
	}
	values, ok := result["chunks"].([]any)
	if !ok || len(values) == 0 || len(values) > s.chunkLimit() {
		return nil, invalidAI()
	}
	chunks := make([]processedChunk, 0, len(values))
	ids := make(map[string]bool, len(values))
	allEntities := make([]map[string]any, 0)
	textBytes := 0
	for i, value := range values {
		chunk, ok := value.(map[string]any)
		if !ok {
			return nil, invalidAI()
		}
		text, ok := chunk["text"].(string)
		if !ok || strings.TrimSpace(text) == "" || len(text) > 16000 {
			return nil, invalidAI()
		}
		textBytes += len(text)
		if textBytes > 2*s.textLimit() {
			return nil, invalidAI()
		}
		id, ok := chunk["id"].(string)
		if !ok || id == "" || len(id) > 200 || ids[id] || chunk["chunk_number"] != float64(i) {
			return nil, invalidAI()
		}
		ids[id] = true
		start, startOK := chunk["char_start"].(float64)
		end, endOK := chunk["char_end"].(float64)
		if !startOK || !endOK || start < 0 || start != math.Trunc(start) || end-start != float64(len([]rune(text))) || end > float64(s.textLimit()) {
			return nil, invalidAI()
		}
		sum := sha256.Sum256([]byte(text))
		contentHash := hex.EncodeToString(sum[:])
		if chunk["content_hash"] != contentHash {
			return nil, invalidAI()
		}
		vector, err := vectorLiteral(chunk["embedding"])
		if err != nil {
			return nil, err
		}
		provenance, ok := chunk["provenance"].(map[string]any)
		if !ok || !validDocumentProvenance(provenance, cardID, attachmentID, hash) {
			return nil, invalidAI()
		}
		if provenance["chunk_id"] != id || provenance["chunk_number"] != float64(i) || provenance["char_start"] != start || provenance["char_end"] != end {
			return nil, invalidAI()
		}
		entities, err := validatedChunkEntities(chunk["entities"], id, text)
		if err != nil {
			return nil, err
		}
		chunk["entities"] = entities
		allEntities = append(allEntities, entities...)
		chunk["provenance"] = map[string]any{"research_card_id": cardID, "attachment_id": attachmentID, "sha256": hash, "chunk_id": id, "chunk_number": i, "char_start": start, "char_end": end}
		chunks = append(chunks, processedChunk{int32(i), text, contentHash, vector})
	}
	result["entities"] = allEntities
	result["provenance"] = map[string]any{"research_card_id": cardID, "attachment_id": attachmentID, "sha256": hash}
	return chunks, nil
}
func documentMultipart(fileName, contentType string, content []byte, cardID int, attachmentID int64, hash string) (io.Reader, string, error) {
	var framing bytes.Buffer
	writer := multipart.NewWriter(&framing)
	for _, field := range []struct{ name, value string }{{"research_card_id", strconv.Itoa(cardID)}, {"attachment_id", strconv.FormatInt(attachmentID, 10)}, {"sha256", hash}} {
		if err := writer.WriteField(field.name, field.value); err != nil {
			return nil, "", err
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": fileName}))
	header.Set("Content-Type", contentType)
	if _, err := writer.CreatePart(header); err != nil {
		return nil, "", err
	}
	prefixLength := framing.Len()
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	frame := framing.Bytes()
	return io.MultiReader(bytes.NewReader(frame[:prefixLength]), bytes.NewReader(content), bytes.NewReader(frame[prefixLength:])), writer.FormDataContentType(), nil
}
func (s *server) aiProcessAttachment(w http.ResponseWriter, r *http.Request) {
	cardID, ok := pathID(r)
	attachmentID, err := strconv.ParseInt(chiParam(r, "attachmentID"), 10, 64)
	if !ok || cardID >= 1<<31 || err != nil || attachmentID < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	attachment, err := s.store.GetVisibleAttachment(r.Context(), store.GetVisibleAttachmentParams{ID: attachmentID, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID)})
	if err != nil || attachment.ResearchCardID != int32Value(cardID) {
		writeError(w, 404, "not_found", "Вложение не найдено")
		return
	}
	run, err := s.beginAI(r, "ner", "document-ner-v1", s.nerModelName(), map[string]any{"research_card_id": cardID, "attachment_id": attachmentID})
	if err != nil {
		writeError(w, 500, "ai_persistence_error", "Не удалось зарегистрировать AI-запрос")
		return
	}
	if attachment.ContentType == "image/jpeg" || attachment.ContentType == "image/png" {
		s.failAI(w, r, run, &aiError{415, "unsupported_text_source"})
		return
	}
	if len(attachment.Content) == 0 || int64(len(attachment.Content)) > maxFileSize {
		s.failAI(w, r, run, invalidAI())
		return
	}
	sum := sha256.Sum256(attachment.Content)
	hash := hex.EncodeToString(sum[:])
	body, contentType, err := documentMultipart(attachment.FileName, attachment.ContentType, attachment.Content, cardID, attachmentID, hash)
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	result, err := s.aiCall(r, "/v1/document-process", contentType, body)
	var chunks []processedChunk
	if err == nil {
		chunks, err = s.validateDocumentResult(result, int32Value(cardID), attachmentID, hash)
	}
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	err = s.finishAI(r, run, result, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		current, queryErr := q.GetVisibleAttachmentForProcessing(ctx, store.GetVisibleAttachmentForProcessingParams{ID: attachmentID, ResearchCardID: int32Value(cardID), Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID)})
		if queryErr != nil {
			return queryErr
		}
		if current.Sha256Hash != hash {
			return &aiError{409, "attachment_changed"}
		}
		if deleteErr := q.DeleteAttachmentEmbeddings(ctx, attachmentID); deleteErr != nil {
			return deleteErr
		}
		for _, chunk := range chunks {
			if upsertErr := q.UpsertAttachmentEmbedding(ctx, store.UpsertAttachmentEmbeddingParams{AttachmentID: attachmentID, ChunkNumber: chunk.number, ContentHash: chunk.hash, SourceText: chunk.text, Embedding: chunk.vector, ModelName: s.embeddingModelName(), PipelineVersion: "embedding-v1"}); upsertErr != nil {
				return upsertErr
			}
		}
		return nil
	})
	if err != nil {
		s.failAI(w, r, run, err)
		return
	}
	result["request_id"] = run.id
	writeJSON(w, 200, result)
}
