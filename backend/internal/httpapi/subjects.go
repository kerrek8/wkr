package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/vniro/web-mvp/backend/internal/store"
)

func (s *server) createMethod(w http.ResponseWriter, r *http.Request) {
	cardID, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор карточки")
		return
	}
	user := userFromContext(r)
	if !s.cardEditable(r.Context(), cardID, user) {
		writeError(w, 409, "immutable_card", "Метод можно добавить только в черновик")
		return
	}
	var input struct {
		MethodID int    `json:"method_id"`
		Note     string `json:"note"`
	}
	if decodeJSON(r, &input) != nil || input.MethodID < 1 || input.MethodID >= 1<<31 {
		writeError(w, 400, "invalid_method", "Некорректные данные метода")
		return
	}
	id, err := s.store.CreateCardMethod(r.Context(), store.CreateCardMethodParams{
		ResearchCardID: int32Value(cardID),
		MethodID:       int32(input.MethodID),
		Note:           strings.TrimSpace(input.Note),
	})
	if err != nil {
		writeError(w, 400, "invalid_method", "Метод не прошел проверку")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "create", "research_card_methods", strconv.Itoa(int(id)), input); auditErr != nil {
		s.logger.Error("failed to record method audit", "error", auditErr)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *server) sampleContext(r *http.Request) (cardID int, status string, ok bool) {
	cardID, validCard := pathID(r)
	sampleID, err := strconv.ParseInt(chiParam(r, "sampleID"), 10, 32)
	if !validCard || err != nil || sampleID < 1 {
		return 0, "", false
	}
	row, err := s.store.GetSampleContext(r.Context(), int32(sampleID))
	return cardID, row.Status, err == nil && int(row.ResearchCardID) == cardID
}

func (s *server) createParasitologyFinding(w http.ResponseWriter, r *http.Request) {
	sampleID, err := strconv.ParseInt(chiParam(r, "sampleID"), 10, 32)
	if err != nil || sampleID < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор пробы")
		return
	}
	cardID, status, ok := s.sampleContext(r)
	if !ok {
		writeError(w, 404, "not_found", "Проба не найдена")
		return
	}
	if status != "draft" || !s.cardEditable(r.Context(), cardID, userFromContext(r)) {
		writeError(w, 409, "immutable_card", "Находку можно добавить только в черновик")
		return
	}
	var input struct {
		ParasiteID       int      `json:"parasite_id"`
		LocalizationID   *int     `json:"localization_id"`
		InfectedCount    *int     `json:"infected_count"`
		ExtensityPercent *float64 `json:"extensity_percent"`
		IntensityMean    *float64 `json:"intensity_mean"`
		AmplitudeMin     *int     `json:"amplitude_min"`
		AmplitudeMax     *int     `json:"amplitude_max"`
		AbundanceIndex   *float64 `json:"abundance_index"`
		AverageNumber    *float64 `json:"average_number"`
	}
	if decodeJSON(r, &input) != nil || input.ParasiteID < 1 || input.ParasiteID >= 1<<31 || !validInt4(input.LocalizationID) || !validInt4(input.InfectedCount) || !validInt4(input.AmplitudeMin) || !validInt4(input.AmplitudeMax) || (input.InfectedCount != nil && *input.InfectedCount < 0) || (input.ExtensityPercent != nil && (*input.ExtensityPercent < 0 || *input.ExtensityPercent > 100)) || (input.IntensityMean != nil && *input.IntensityMean < 0) || (input.AmplitudeMin != nil && *input.AmplitudeMin < 0) || (input.AmplitudeMax != nil && *input.AmplitudeMax < 0) || (input.AmplitudeMin != nil && input.AmplitudeMax != nil && *input.AmplitudeMin > *input.AmplitudeMax) || (input.AbundanceIndex != nil && *input.AbundanceIndex < 0) || (input.AverageNumber != nil && *input.AverageNumber < 0) {
		writeError(w, 400, "invalid_finding", "Некорректные данные паразитологической находки")
		return
	}
	id, err := s.store.CreateParasitologyFinding(r.Context(), store.CreateParasitologyFindingParams{
		FishSampleID:     int32(sampleID),
		ParasiteID:       int32(input.ParasiteID),
		LocalizationID:   nullableInt4(input.LocalizationID),
		InfectedCount:    nullableInt4(input.InfectedCount),
		ExtensityPercent: nullableNumeric(input.ExtensityPercent),
		IntensityMean:    nullableNumeric(input.IntensityMean),
		AmplitudeMin:     nullableInt4(input.AmplitudeMin),
		AmplitudeMax:     nullableInt4(input.AmplitudeMax),
		AbundanceIndex:   nullableNumeric(input.AbundanceIndex),
		AverageNumber:    nullableNumeric(input.AverageNumber),
	})
	if err != nil {
		writeError(w, 400, "invalid_finding", "Находка не прошла проверку")
		return
	}
	user := userFromContext(r)
	if auditErr := s.audit(r.Context(), user.ID, "create", "parasitology_findings", strconv.Itoa(int(id)), input); auditErr != nil {
		s.logger.Error("failed to record finding audit", "error", auditErr)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *server) updateSample(w http.ResponseWriter, r *http.Request) {
	sampleID, err := strconv.ParseInt(chiParam(r, "sampleID"), 10, 32)
	if err != nil || sampleID < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор пробы")
		return
	}
	cardID, status, ok := s.sampleContext(r)
	if !ok {
		writeError(w, 404, "not_found", "Проба не найдена")
		return
	}
	user := userFromContext(r)
	if status != "draft" || !s.cardEditable(r.Context(), cardID, user) {
		writeError(w, 409, "immutable_card", "Пробу можно изменить только в черновике")
		return
	}
	var input struct {
		FishAge                  *string `json:"fish_age"`
		SanitaryStatusID         *int    `json:"sanitary_status_id"`
		ExaminedCount            *int    `json:"examined_count"`
		SampleWeightOrSize       *string `json:"sample_weight_or_size"`
		ParasitesInMusclesAbsent *bool   `json:"parasites_in_muscles_absent"`
		Note                     *string `json:"note"`
	}
	if decodeJSON(r, &input) != nil || !validInt4(input.ExaminedCount) || !validInt4(input.SanitaryStatusID) || (input.ExaminedCount != nil && *input.ExaminedCount < 0) || (input.SanitaryStatusID != nil && *input.SanitaryStatusID < 1) || (input.FishAge != nil && utf8.RuneCountInString(*input.FishAge) > 50) {
		writeError(w, 400, "invalid_sample", "Некорректные данные пробы")
		return
	}
	if input.FishAge == nil && input.SanitaryStatusID == nil && input.ExaminedCount == nil && input.SampleWeightOrSize == nil && input.ParasitesInMusclesAbsent == nil && input.Note == nil {
		writeError(w, 400, "empty_update", "Нет полей для изменения")
		return
	}
	result, err := s.store.UpdateSample(r.Context(), store.UpdateSampleParams{
		ID:                       int32(sampleID),
		FishAge:                  nullableText(input.FishAge),
		SanitaryStatusID:         nullableInt4(input.SanitaryStatusID),
		ExaminedCount:            nullableInt4(input.ExaminedCount),
		SampleWeightOrSize:       nullableText(input.SampleWeightOrSize),
		ParasitesInMusclesAbsent: nullableBool(input.ParasitesInMusclesAbsent),
		Note:                     nullableText(input.Note),
	})
	if err != nil || result.RowsAffected() != 1 {
		writeError(w, 400, "invalid_sample", "Проба не прошла проверку")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "update", "fish_samples", strconv.FormatInt(sampleID, 10), input); auditErr != nil {
		s.logger.Error("failed to record sample audit", "error", auditErr)
	}
	s.getCardByID(w, r, cardID)
}

func validInt4(value *int) bool {
	return value == nil || (*value >= -1<<31 && *value < 1<<31)
}

func nullableInt4(value *int) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32Value(*value), Valid: true}
}

func nullableNumeric(value *float64) pgtype.Numeric {
	if value == nil {
		return pgtype.Numeric{}
	}
	var result pgtype.Numeric
	if err := result.Scan(strconv.FormatFloat(*value, 'f', -1, 64)); err != nil {
		return pgtype.Numeric{}
	}
	return result
}

func nullableText(value *string) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *value, Valid: true}
}

func nullableBool(value *bool) pgtype.Bool {
	if value == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *value, Valid: true}
}
