package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

func (s *server) listCards(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	page, pageSize := positiveInt(r.URL.Query().Get("page"), 1), positiveInt(r.URL.Query().Get("page_size"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	dateFrom := strings.TrimSpace(r.URL.Query().Get("date_from"))
	dateTo := strings.TrimSpace(r.URL.Query().Get("date_to"))
	params := store.CountCardsParams{Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID), Status: status, Search: q, DateFrom: dateFrom, DateTo: dateTo}
	total, err := s.store.CountCards(r.Context(), params)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить реестр")
		return
	}
	rows, err := s.store.ListCards(r.Context(), store.ListCardsParams{Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID), Status: status, Search: q, DateFrom: dateFrom, DateTo: dateTo, Limit: int32(pageSize), Offset: int32((page - 1) * pageSize)})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить карточки")
		return
	}
	cards := make([]dto.CardListItem, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, dto.CardListItem{ID: int(row.ID), CardNumber: row.CardNumber, Title: row.Title, Status: row.Status, StatusName: row.StatusName, ResearchType: row.ResearchType, WaterBody: row.WaterBody, UpdatedAt: row.UpdatedAt.Time})
	}
	writeJSON(w, http.StatusOK, dto.CardListResponse{Items: cards, Page: page, PageSize: pageSize, Total: int(total)})
}

func (s *server) createCard(w http.ResponseWriter, r *http.Request) {
	input := dto.CardCreateRequest{}
	if err := decodeJSON(r, &input); err != nil || input.ResearchTypeID < 1 || input.WaterBodyID < 1 || strings.TrimSpace(input.Title) == "" {
		writeError(w, 400, "invalid_request", "Не заполнены обязательные поля карточки")
		return
	}
	user := userFromContext(r)
	if user.Role != "researcher" && user.Role != "admin" {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer tx.Rollback(r.Context())
	txStore := s.store.WithTx(tx)
	number := fmt.Sprintf("НИР-%s-%d", time.Now().UTC().Format("20060102"), time.Now().UnixNano()%1000000)
	id, err := txStore.CreateCard(r.Context(), store.CreateCardParams{CardNumber: number, ResearchTypeID: int32(input.ResearchTypeID), WaterBodyID: int32(input.WaterBodyID), FishingGearID: nullableInt4(input.FishingGearID), CreatedBy: int32(user.ID), Title: input.Title, CatchPeriodText: input.CatchPeriodText, CatchDateStart: input.CatchDateStart, CatchDateEnd: input.CatchDateEnd, AnalysisDateStart: input.AnalysisDateStart, AnalysisDateEnd: input.AnalysisDateEnd, Conclusion: input.Conclusion})
	if err != nil {
		writeError(w, 400, "invalid_card", "Карточка не прошла проверку: "+err.Error())
		return
	}
	if err = auditTx(r.Context(), txStore, user.ID, "create", "research_cards", strconv.Itoa(int(id)), nil, map[string]any{"title": input.Title}, correlationID(r)); err != nil {
		writeError(w, 500, "audit_error", "Не удалось записать аудит")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось сохранить карточку")
		return
	}
	s.getCardByID(w, r, int(id))
}
func (s *server) getCard(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	if !s.cardVisible(r.Context(), id, userFromContext(r)) {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return
	}
	s.getCardByID(w, r, id)
}

func (s *server) getCardByID(w http.ResponseWriter, r *http.Request, id int) {
	payload, err := s.store.GetCardJSON(r.Context(), int32(id))
	if err != nil {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return
	}
	var value any
	if json.Unmarshal(payload, &value) != nil {
		writeError(w, 500, "serialization_error", "Не удалось сформировать карточку")
		return
	}
	writeJSON(w, 200, value)
}

func (s *server) updateCard(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if user.Role != "researcher" && user.Role != "admin" {
		writeError(w, 403, "forbidden", "Редактировать может исследователь или администратор")
		return
	}
	if !s.cardEditable(r.Context(), id, user) {
		writeError(w, 409, "immutable_card", "Карточка не найдена или недоступна для изменения")
		return
	}
	var input dto.CardUpdateRequest
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, 400, "invalid_request", "Некорректные данные")
		return
	}
	if input.Title == nil && input.CatchPeriodText == nil && input.CatchDateStart == nil && input.CatchDateEnd == nil && input.AnalysisDateStart == nil && input.AnalysisDateEnd == nil && input.Conclusion == nil {
		writeError(w, 400, "empty_update", "Нет полей для изменения")
		return
	}
	result, err := s.store.UpdateCard(r.Context(), store.UpdateCardParams{ID: int32(id), Title: nullableText(input.Title), CatchPeriodText: nullableText(input.CatchPeriodText), CatchDateStart: nullableText(input.CatchDateStart), CatchDateEnd: nullableText(input.CatchDateEnd), AnalysisDateStart: nullableText(input.AnalysisDateStart), AnalysisDateEnd: nullableText(input.AnalysisDateEnd), Conclusion: nullableText(input.Conclusion)})
	if err != nil || result.RowsAffected() != 1 {
		writeError(w, 409, "immutable_card", "Карточка не может быть изменена")
		return
	}
	_ = s.audit(r.Context(), user.ID, "update", "research_cards", strconv.Itoa(id), nil, input)
	s.getCardByID(w, r, id)
}

func (s *server) submitCard(w http.ResponseWriter, r *http.Request) {
	s.transitionCard(w, r, "draft", "in_review", "submit", false)
}
func (s *server) returnCard(w http.ResponseWriter, r *http.Request) {
	s.transitionCard(w, r, "in_review", "draft", "return", true)
}
func (s *server) approveCard(w http.ResponseWriter, r *http.Request) {
	s.transitionCard(w, r, "in_review", "approved", "approve", false)
}
func (s *server) archiveCard(w http.ResponseWriter, r *http.Request) {
	s.transitionCard(w, r, "approved", "archived", "archive", false)
}

func (s *server) transitionCard(w http.ResponseWriter, r *http.Request, from, to, action string, needsComment bool) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if action == "submit" {
		if user.Role != "researcher" && user.Role != "admin" {
			writeError(w, 403, "forbidden", "Недостаточно прав")
			return
		}
	} else if user.Role != "lab_manager" && user.Role != "admin" {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	var body struct {
		Comment string `json:"comment"`
	}
	if r.Body != nil {
		_ = decodeJSON(r, &body)
	}
	if needsComment && strings.TrimSpace(body.Comment) == "" {
		writeError(w, 400, "comment_required", "Комментарий возврата обязателен")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer tx.Rollback(r.Context())
	txStore := s.store.WithTx(tx)
	oldJSON, err := txStore.TransitionCardOld(r.Context(), store.TransitionCardOldParams{ID: int32(id), Code: from, Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID)})
	if err != nil {
		writeError(w, 409, "invalid_transition", "Недопустимый переход карточки")
		return
	}
	err = txStore.TransitionCard(r.Context(), store.TransitionCardParams{ID: int32(id), Code: to, ReviewComment: nullableComment(body.Comment)})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось изменить статус")
		return
	}
	after := map[string]any{"status": to, "comment": body.Comment}
	if err = auditTx(r.Context(), txStore, user.ID, action, "research_cards", strconv.Itoa(id), json.RawMessage(oldJSON), after, correlationID(r)); err != nil {
		writeError(w, 500, "audit_error", "Не удалось записать аудит")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить переход")
		return
	}
	s.getCardByID(w, r, id)
}

func (s *server) createRevision(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if user.Role != "researcher" && user.Role != "admin" {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer tx.Rollback(r.Context())
	txStore := s.store.WithTx(tx)
	row, err := txStore.GetRevisionSource(r.Context(), store.GetRevisionSourceParams{ID: int32(id), CreatedBy: int32(user.ID), Column3: user.Role})
	if err != nil {
		writeError(w, 409, "revision_not_allowed", "Новая ревизия доступна только утвержденной карточке")
		return
	}
	var input dto.CardCreateRequest
	snapshot, currentNumber, revision := row.RowToJson, row.CardNumber, row.Column3
	if err = json.Unmarshal(snapshot, &input); err != nil {
		writeError(w, 500, "serialization_error", "Не удалось создать ревизию")
		return
	}
	newNumber := fmt.Sprintf("%s-r%d", currentNumber, revision)
	newID, err := txStore.CreateRevisionCard(r.Context(), store.CreateRevisionCardParams{ID: int32(id), CardNumber: newNumber, CreatedBy: int32(user.ID)})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось сохранить ревизию")
		return
	}
	if err = txStore.InsertRevision(r.Context(), store.InsertRevisionParams{ResearchCardID: newID, RevisionNumber: revision, CreatedBy: int32(user.ID), Snapshot: snapshot}); err != nil {
		writeError(w, 500, "database_error", "Не удалось записать ревизию")
		return
	}
	if err = auditTx(r.Context(), txStore, user.ID, "create_revision", "research_cards", strconv.Itoa(int(newID)), snapshot, map[string]any{"source_card_id": id}, correlationID(r)); err != nil {
		writeError(w, 500, "audit_error", "Не удалось записать аудит")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить ревизию")
		return
	}
	s.getCardByID(w, r, int(newID))
}

func (s *server) createSample(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if !s.cardEditable(r.Context(), id, user) {
		writeError(w, 409, "immutable_card", "Пробу можно добавить только в черновик")
		return
	}
	var input struct {
		FishSpeciesID            int    `json:"fish_species_id"`
		SanitaryStatusID         *int   `json:"sanitary_status_id"`
		FishAge                  string `json:"fish_age"`
		ExaminedCount            int    `json:"examined_count"`
		SampleWeightOrSize       string `json:"sample_weight_or_size"`
		ParasitesInMusclesAbsent bool   `json:"parasites_in_muscles_absent"`
		Note                     string `json:"note"`
	}
	if err := decodeJSON(r, &input); err != nil || input.FishSpeciesID < 1 || input.ExaminedCount < 0 {
		writeError(w, 400, "invalid_sample", "Некорректные данные пробы")
		return
	}
	sampleID, err := s.store.CreateSample(r.Context(), store.CreateSampleParams{ResearchCardID: int32(id), FishSpeciesID: int32(input.FishSpeciesID), SanitaryStatusID: nullableInt4(input.SanitaryStatusID), FishAge: nullableText(&input.FishAge), ExaminedCount: int32(input.ExaminedCount), SampleWeightOrSize: nullableText(&input.SampleWeightOrSize), ParasitesInMusclesAbsent: input.ParasitesInMusclesAbsent, Note: nullableText(&input.Note)})
	if err != nil {
		writeError(w, 400, "invalid_sample", "Проба не прошла проверку")
		return
	}
	_ = s.audit(r.Context(), user.ID, "create", "fish_samples", strconv.Itoa(int(sampleID)), nil, input)
	writeJSON(w, 201, map[string]any{"id": sampleID})
}

func (s *server) dictionaries(w http.ResponseWriter, r *http.Request) {
	result := map[string]any{}
	if rows, err := s.store.ListResearchTypes(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["research_types"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListWaterBodies(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "name": x.Name, "district": x.District})
		}
		result["water_bodies"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListFishSpecies(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["fish_species"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListIndicators(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "category": x.Category, "code": x.Code, "name": x.Name, "value_kind": x.ValueKind})
		}
		result["indicators"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListResearchMethods(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["research_methods"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListParasites(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["parasites"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListOrganLocalizations(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["organ_localizations"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	if rows, err := s.store.ListSanitaryStatuses(r.Context()); err == nil {
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["sanitary_statuses"] = v
	} else {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	writeJSON(w, 200, result)
}

func (s *server) cardVisible(ctx context.Context, id int, user currentUser) bool {
	exists, err := s.store.CardVisible(ctx, store.CardVisibleParams{ID: int32(id), Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID)})
	return err == nil && exists
}
func (s *server) cardEditable(ctx context.Context, id int, user currentUser) bool {
	exists, err := s.store.CardEditable(ctx, store.CardEditableParams{ID: int32(id), Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID)})
	return err == nil && exists && (user.Role == "admin" || user.Role == "researcher")
}
func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(chi.URLParam(r, "cardID"))
	return id, err == nil && id > 0 && id <= 1<<31-1
}
func positiveInt(value string, fallback int) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}
func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func nullableComment(value string) pgtype.Text {
	if strings.TrimSpace(value) == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: value, Valid: true}
}
func correlationID(r *http.Request) string {
	value, _ := r.Context().Value(correlationContextKey).(string)
	return value
}

func (s *server) audit(ctx context.Context, actor int, action, entity, entityID string, before, after any) error {
	return auditTx(ctx, s.store, actor, action, entity, entityID, before, after, correlationIDFromContext(ctx))
}
func correlationIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(correlationContextKey).(string)
	return value
}
func auditTx(ctx context.Context, q *store.Queries, actor int, action, entity, entityID string, before, after any, correlation string) error {
	var beforeJSON, afterJSON []byte
	if before != nil {
		beforeJSON, _ = json.Marshal(before)
	}
	if after != nil {
		afterJSON, _ = json.Marshal(after)
	}
	return q.InsertAudit(ctx, store.InsertAuditParams{ActorUserID: pgtype.Int4{Int32: int32(actor), Valid: true}, Action: action, EntityName: entity, EntityID: entityID, BeforeJson: beforeJSON, AfterJson: afterJSON, RequestCorrelationID: pgtype.Text{String: correlation, Valid: correlation != ""}})
}

func (s *server) exportCardsCSV(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	filters := r.URL.Query()
	rows, err := s.store.ExportCards(r.Context(), store.ExportCardsParams{Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID), Status: strings.TrimSpace(filters.Get("status")), Search: strings.TrimSpace(filters.Get("q")), DateFrom: strings.TrimSpace(filters.Get("date_from")), DateTo: strings.TrimSpace(filters.Get("date_to"))})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось экспортировать данные")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=research-cards.csv")
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"Номер", "Название", "Статус", "Тип", "Водоём", "Изменено"})
	for _, row := range rows {
		_ = writer.Write([]string{row.CardNumber, row.Title, row.Status, row.ResearchType, row.WaterBody, row.UpdatedAt.Time.Format(time.RFC3339)})
	}
	writer.Flush()
	_ = s.audit(r.Context(), user.ID, "export", "research_cards", "csv", nil, map[string]any{"format": "csv"})
}
