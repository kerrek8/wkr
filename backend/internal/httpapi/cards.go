package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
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
	if page-1 > (1<<31-1)/pageSize {
		writeError(w, http.StatusBadRequest, "invalid_request", "Некорректная страница")
		return
	}
	filters, ok := parseRegistryFilters(w, r)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	dateFrom := strings.TrimSpace(r.URL.Query().Get("date_from"))
	dateTo := strings.TrimSpace(r.URL.Query().Get("date_to"))
	params := store.CountCardsParams{
		Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
		Status: status, Search: q, DateFrom: dateFrom, DateTo: dateTo,
		WaterBodyID: filters.WaterBodyID, ZoneID: filters.ZoneID, FishSpeciesID: filters.FishSpeciesID,
		FilterDepartmentID: filters.DepartmentID, ExecutorID: filters.ExecutorID,
	}
	total, err := s.store.CountCards(r.Context(), params)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить реестр")
		return
	}
	rows, err := s.store.ListCards(r.Context(), store.ListCardsParams{
		Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
		Status: status, Search: q, DateFrom: dateFrom, DateTo: dateTo,
		WaterBodyID: filters.WaterBodyID, ZoneID: filters.ZoneID, FishSpeciesID: filters.FishSpeciesID,
		FilterDepartmentID: filters.DepartmentID, ExecutorID: filters.ExecutorID,
		Limit: int32Value(pageSize), Offset: int32Value((page - 1) * pageSize),
	})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить карточки")
		return
	}
	cards := make([]dto.CardListItem, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		cards = append(cards, dto.CardListItem{ID: int(row.ID), CardNumber: row.CardNumber, Title: row.Title, Status: row.Status, StatusName: row.StatusName, ResearchType: row.ResearchType, WaterBody: row.WaterBody, UpdatedAt: row.UpdatedAt.Time})
	}
	writeJSON(w, http.StatusOK, dto.CardListResponse{Items: cards, Page: page, PageSize: pageSize, Total: int(total)})
}

func (s *server) createCard(w http.ResponseWriter, r *http.Request) {
	input := dto.CardCreateRequest{}
	if err := decodeJSON(r, &input); err != nil || input.ResearchTypeID < 1 || input.ResearchTypeID >= 1<<31 || input.WaterBodyID < 1 || input.WaterBodyID >= 1<<31 || (input.FishingGearID != nil && (*input.FishingGearID < -1<<31 || *input.FishingGearID >= 1<<31)) || strings.TrimSpace(input.Title) == "" {
		writeError(w, 400, "invalid_request", "Не заполнены обязательные поля карточки")
		return
	}
	if !validDateRange(input.CatchDateStart, input.CatchDateEnd) || !validDateRange(input.AnalysisDateStart, input.AnalysisDateEnd) {
		writeError(w, http.StatusBadRequest, "invalid_dates", "Проверьте даты: формат ГГГГ-ММ-ДД, начало не позже окончания")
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
	defer s.rollbackAI(r.Context(), tx)
	txStore := s.store.WithTx(tx)
	number := fmt.Sprintf("НИР-%s-%d", time.Now().UTC().Format("20060102"), time.Now().UnixNano()%1000000)
	id, err := txStore.CreateCard(r.Context(), store.CreateCardParams{CardNumber: number, ResearchTypeID: int32Value(input.ResearchTypeID), WaterBodyID: int32Value(input.WaterBodyID), FishingGearID: nullableInt4(input.FishingGearID), CreatedBy: int32Value(user.ID), Title: input.Title, CatchPeriodText: input.CatchPeriodText, CatchDateStart: input.CatchDateStart, CatchDateEnd: input.CatchDateEnd, AnalysisDateStart: input.AnalysisDateStart, AnalysisDateEnd: input.AnalysisDateEnd, Conclusion: input.Conclusion})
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

func (s *server) findPossibleCardDuplicates(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title         string `json:"title"`
		WaterBodyID   int    `json:"water_body_id"`
		CatchDateFrom string `json:"catch_date_start"`
		CatchDateTo   string `json:"catch_date_end"`
	}
	if decodeJSON(r, &input) != nil || strings.TrimSpace(input.Title) == "" || input.WaterBodyID < 1 || input.WaterBodyID >= 1<<31 ||
		!validDuplicateDate(input.CatchDateFrom) || !validDuplicateDate(input.CatchDateTo) ||
		(input.CatchDateFrom != "" && input.CatchDateTo != "" && input.CatchDateFrom > input.CatchDateTo) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Укажите название, водоём и корректный период отбора")
		return
	}
	user := userFromContext(r)
	rows, err := s.db.Query(r.Context(), `
		SELECT c.id, c.card_number, c.title
		FROM research_cards c
		JOIN water_bodies candidate_body ON candidate_body.id = c.water_body_id
		JOIN water_bodies requested_body ON requested_body.id = $2
		JOIN users owner ON owner.id = c.created_by
		WHERE lower(btrim(c.title)) = lower(btrim($1))
		  AND candidate_body.basin_id = requested_body.basin_id
		  AND c.catch_date_start IS NOT DISTINCT FROM NULLIF($3::text, '')::date
		  AND c.catch_date_end IS NOT DISTINCT FROM NULLIF($4::text, '')::date
		  AND ($5::text = 'admin'
		    OR ($5::text = 'researcher' AND c.created_by = $6)
		    OR ($5::text = 'lab_manager' AND owner.department_id = $7))
		ORDER BY c.id DESC
		LIMIT 10`,
		input.Title, input.WaterBodyID, input.CatchDateFrom, input.CatchDateTo,
		user.Role, user.ID, user.DepartmentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Не удалось проверить возможные дубликаты")
		return
	}
	defer rows.Close()
	matches := make([]map[string]any, 0)
	for rows.Next() {
		var id int32
		var cardNumber, title string
		if err := rows.Scan(&id, &cardNumber, &title); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Не удалось проверить возможные дубликаты")
			return
		}
		matches = append(matches, map[string]any{"id": id, "card_number": cardNumber, "title": title})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Не удалось проверить возможные дубликаты")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

func validDuplicateDate(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validDateRange(start, end string) bool {
	return validDuplicateDate(start) && validDuplicateDate(end) && (start == "" || end == "" || start <= end)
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
	payload, err := s.store.GetCardJSON(r.Context(), int32Value(id))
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
	if input.CatchDateStart != nil || input.CatchDateEnd != nil || input.AnalysisDateStart != nil || input.AnalysisDateEnd != nil {
		var catchStart, catchEnd, analysisStart, analysisEnd string
		err := s.db.QueryRow(r.Context(), `
			SELECT COALESCE(catch_date_start::text, ''), COALESCE(catch_date_end::text, ''),
			       COALESCE(analysis_date_start::text, ''), COALESCE(analysis_date_end::text, '')
			FROM research_cards WHERE id = $1`, int32Value(id)).Scan(&catchStart, &catchEnd, &analysisStart, &analysisEnd)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusConflict, "immutable_card", "Карточка недоступна для изменения")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Не удалось проверить даты карточки")
			}
			return
		}
		if input.CatchDateStart != nil {
			catchStart = *input.CatchDateStart
		}
		if input.CatchDateEnd != nil {
			catchEnd = *input.CatchDateEnd
		}
		if input.AnalysisDateStart != nil {
			analysisStart = *input.AnalysisDateStart
		}
		if input.AnalysisDateEnd != nil {
			analysisEnd = *input.AnalysisDateEnd
		}
		if !validDateRange(catchStart, catchEnd) || !validDateRange(analysisStart, analysisEnd) {
			writeError(w, http.StatusBadRequest, "invalid_dates", "Проверьте даты: формат ГГГГ-ММ-ДД, начало не позже окончания")
			return
		}
	}
	result, err := s.store.UpdateCard(r.Context(), store.UpdateCardParams{ID: int32Value(id), Title: nullableText(input.Title), CatchPeriodText: nullableText(input.CatchPeriodText), CatchDateStart: nullableText(input.CatchDateStart), CatchDateEnd: nullableText(input.CatchDateEnd), AnalysisDateStart: nullableText(input.AnalysisDateStart), AnalysisDateEnd: nullableText(input.AnalysisDateEnd), Conclusion: nullableText(input.Conclusion)})
	if err != nil || result.RowsAffected() != 1 {
		writeError(w, 409, "immutable_card", "Карточка не может быть изменена")
		return
	}
	if err := s.audit(r.Context(), user.ID, "update", "research_cards", strconv.Itoa(id), input); err != nil {
		s.logger.Error("auditing card update", "error", err)
	}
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
		if err := decodeJSON(r, &body); err != nil {
			s.logger.Debug("decoding optional transition body", "error", err)
		}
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
	defer s.rollbackAI(r.Context(), tx)
	txStore := s.store.WithTx(tx)
	oldJSON, err := txStore.TransitionCardOld(r.Context(), store.TransitionCardOldParams{ID: int32Value(id), Code: from, Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID)})
	if err != nil {
		writeError(w, 409, "invalid_transition", "Недопустимый переход карточки")
		return
	}
	err = txStore.TransitionCard(r.Context(), store.TransitionCardParams{ID: int32Value(id), Code: to, ReviewComment: nullableComment(body.Comment)})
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
	defer s.rollbackAI(r.Context(), tx)
	txStore := s.store.WithTx(tx)
	row, err := txStore.GetRevisionSource(r.Context(), store.GetRevisionSourceParams{ID: int32Value(id), CreatedBy: int32Value(user.ID), Column3: user.Role})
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
	newID, err := txStore.CreateRevisionCard(r.Context(), store.CreateRevisionCardParams{ID: int32Value(id), CardNumber: newNumber, CreatedBy: int32Value(user.ID)})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось сохранить ревизию")
		return
	}
	if err = txStore.InsertRevision(r.Context(), store.InsertRevisionParams{ResearchCardID: newID, RevisionNumber: revision, CreatedBy: int32Value(user.ID), Snapshot: snapshot}); err != nil {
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
	if err := decodeJSON(r, &input); err != nil || input.FishSpeciesID < 1 || input.FishSpeciesID >= 1<<31 || input.ExaminedCount < 0 || input.ExaminedCount >= 1<<31 || (input.SanitaryStatusID != nil && (*input.SanitaryStatusID < -1<<31 || *input.SanitaryStatusID >= 1<<31)) {
		writeError(w, 400, "invalid_sample", "Некорректные данные пробы")
		return
	}
	sampleID, err := s.store.CreateSample(r.Context(), store.CreateSampleParams{ResearchCardID: int32Value(id), FishSpeciesID: int32Value(input.FishSpeciesID), SanitaryStatusID: nullableInt4(input.SanitaryStatusID), FishAge: nullableText(&input.FishAge), ExaminedCount: int32Value(input.ExaminedCount), SampleWeightOrSize: nullableText(&input.SampleWeightOrSize), ParasitesInMusclesAbsent: input.ParasitesInMusclesAbsent, Note: nullableText(&input.Note)})
	if err != nil {
		writeError(w, 400, "invalid_sample", "Проба не прошла проверку")
		return
	}
	if err := s.audit(r.Context(), user.ID, "create", "fish_samples", strconv.Itoa(int(sampleID)), input); err != nil {
		s.logger.Error("auditing sample creation", "error", err)
	}
	writeJSON(w, 201, map[string]any{"id": sampleID})
}

func (s *server) dictionaries(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	result := map[string]any{}
	{
		rows, err := s.store.ListResearchTypes(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["research_types"] = v
	}
	{
		rows, err := s.db.Query(r.Context(), `SELECT id, code, name FROM fishing_gears WHERE is_active = true ORDER BY name`)
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		defer rows.Close()
		v := []map[string]any{}
		for rows.Next() {
			var id int32
			var code, name string
			if err := rows.Scan(&id, &code, &name); err != nil {
				writeError(w, 500, "database_error", "Не удалось получить справочники")
				return
			}
			v = append(v, map[string]any{"id": id, "code": code, "name": name})
		}
		if err := rows.Err(); err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		result["fishing_gears"] = v
	}
	{
		rows, err := s.store.ListWaterBodies(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "name": x.Name, "district": x.District})
		}
		result["water_bodies"] = v
	}
	{
		rows, err := s.store.ListFishSpecies(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["fish_species"] = v
	}
	{
		rows, err := s.store.ListIndicators(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "category": x.Category, "code": x.Code, "name": x.Name, "value_kind": x.ValueKind})
		}
		result["indicators"] = v
	}
	{
		rows, err := s.store.ListResearchMethods(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["research_methods"] = v
	}
	{
		rows, err := s.store.ListParasites(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["parasites"] = v
	}
	{
		rows, err := s.store.ListOrganLocalizations(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["organ_localizations"] = v
	}
	{
		rows, err := s.store.ListSanitaryStatuses(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		v := []map[string]any{}
		for _, x := range rows {
			v = append(v, map[string]any{"id": x.ID, "code": x.Code, "name": x.Name})
		}
		result["sanitary_statuses"] = v
	}
	for key, query := range map[string]string{
		"zones":       `SELECT id, name FROM zones ORDER BY name`,
		"departments": `SELECT id, name FROM departments ORDER BY name`,
	} {
		rows, err := s.db.Query(r.Context(), query)
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		options := []map[string]any{}
		for rows.Next() {
			var id int32
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				writeError(w, 500, "database_error", "Не удалось получить справочники")
				return
			}
			options = append(options, map[string]any{"id": id, "name": name})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		rows.Close()
		result[key] = options
	}
	rows, err := s.db.Query(r.Context(), `SELECT id, full_name FROM users WHERE is_active AND ($1::text = 'admin' OR ($1::text = 'lab_manager' AND department_id = $2::int) OR ($1::text = 'researcher' AND id = $3::int)) ORDER BY full_name`, user.Role, int32Value(user.DepartmentID), int32Value(user.ID))
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	users := []map[string]any{}
	for rows.Next() {
		var id int32
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			writeError(w, 500, "database_error", "Не удалось получить справочники")
			return
		}
		users = append(users, map[string]any{"id": id, "name": name})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "database_error", "Не удалось получить справочники")
		return
	}
	rows.Close()
	result["users"] = users
	writeJSON(w, 200, result)
}

func (s *server) cardVisible(ctx context.Context, id int, user currentUser) bool {
	exists, err := s.store.CardVisible(ctx, store.CardVisibleParams{ID: int32Value(id), Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID)})
	return err == nil && exists
}
func (s *server) cardEditable(ctx context.Context, id int, user currentUser) bool {
	exists, err := s.store.CardEditable(ctx, store.CardEditableParams{ID: int32Value(id), Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID)})
	return err == nil && exists && (user.Role == "admin" || user.Role == "researcher")
}
func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(chi.URLParam(r, "cardID"))
	return id, err == nil && id > 0 && id < 1<<31
}
func positiveInt(value string, fallback int) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

type registryFilters struct {
	WaterBodyID   int32
	ZoneID        int32
	FishSpeciesID int32
	DepartmentID  int32
	ExecutorID    int32
}

func parseRegistryFilters(w http.ResponseWriter, r *http.Request) (registryFilters, bool) {
	var filters registryFilters
	fields := []struct {
		name  string
		value *int32
	}{
		{"water_body_id", &filters.WaterBodyID},
		{"zone_id", &filters.ZoneID},
		{"fish_species_id", &filters.FishSpeciesID},
		{"filter_department_id", &filters.DepartmentID},
		{"executor_id", &filters.ExecutorID},
	}
	for _, field := range fields {
		value := strings.TrimSpace(r.URL.Query().Get(field.name))
		if value == "" {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 32)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "Некорректное значение фильтра: "+field.name)
			return registryFilters{}, false
		}
		*field.value = int32(parsed)
	}
	return filters, true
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

func (s *server) audit(ctx context.Context, actor int, action, entity, entityID string, after any) error {
	return auditTx(ctx, s.store, actor, action, entity, entityID, nil, after, correlationIDFromContext(ctx))
}
func correlationIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(correlationContextKey).(string)
	return value
}
func auditTx(ctx context.Context, q *store.Queries, actor int, action, entity, entityID string, before, after any, correlation string) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		beforeJSON, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	if after != nil {
		afterJSON, err = json.Marshal(after)
		if err != nil {
			return err
		}
	}
	return q.InsertAudit(ctx, store.InsertAuditParams{ActorUserID: pgtype.Int4{Int32: int32Value(actor), Valid: true}, Action: action, EntityName: entity, EntityID: entityID, BeforeJson: beforeJSON, AfterJson: afterJSON, RequestCorrelationID: pgtype.Text{String: correlation, Valid: correlation != ""}})
}

const maxExportCards = 10000

func (s *server) exportRows(w http.ResponseWriter, r *http.Request, user currentUser) ([]store.ExportCardsRow, store.ExportCardsParams, bool) {
	filters := r.URL.Query()
	ids, ok := parseRegistryFilters(w, r)
	if !ok {
		return nil, store.ExportCardsParams{}, false
	}
	params := store.ExportCardsParams{
		Role: user.Role, UserID: int32Value(user.ID), DepartmentID: int32Value(user.DepartmentID),
		Status: strings.TrimSpace(filters.Get("status")), Search: strings.TrimSpace(filters.Get("q")),
		DateFrom: strings.TrimSpace(filters.Get("date_from")), DateTo: strings.TrimSpace(filters.Get("date_to")),
		WaterBodyID: ids.WaterBodyID, ZoneID: ids.ZoneID, FishSpeciesID: ids.FishSpeciesID,
		FilterDepartmentID: ids.DepartmentID, ExecutorID: ids.ExecutorID, RowLimit: maxExportCards + 1,
	}
	rows, err := s.store.ExportCards(r.Context(), params)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось экспортировать данные")
		return nil, params, false
	}
	if len(rows) > maxExportCards {
		writeError(w, http.StatusRequestEntityTooLarge, "export_too_large", "Слишком много записей для выгрузки; уточните фильтры")
		return nil, params, false
	}
	return rows, params, true
}

func (s *server) auditExport(r *http.Request, user currentUser, params store.ExportCardsParams, format string) {
	if err := s.audit(r.Context(), user.ID, "export", "research_cards", format, map[string]any{"format": format, "filters": map[string]any{"q": params.Search, "status": params.Status, "date_from": params.DateFrom, "date_to": params.DateTo, "water_body_id": params.WaterBodyID, "zone_id": params.ZoneID, "fish_species_id": params.FishSpeciesID, "filter_department_id": params.FilterDepartmentID, "executor_id": params.ExecutorID}}); err != nil {
		s.logger.Error("auditing card export", "error", err)
	}
}
func (s *server) exportCardsCSV(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	rows, params, ok := s.exportRows(w, r, user)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=research-cards.csv")
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return
	}
	writer := csv.NewWriter(w)
	if err := writer.Write([]string{"Номер", "Название", "Статус", "Тип", "Водоём", "Изменено"}); err != nil {
		return
	}
	for _, row := range rows {
		if err := writer.Write([]string{row.CardNumber, row.Title, row.Status, row.ResearchType, row.WaterBody, row.UpdatedAt.Time.Format(time.RFC3339)}); err != nil {
			return
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return
	}
	s.auditExport(r, user, params, "csv")
}
