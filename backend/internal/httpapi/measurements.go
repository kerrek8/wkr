package httpapi

import (
	"net/http"
	"strconv"

	"github.com/vniro/web-mvp/backend/internal/store"
)

func (s *server) createMeasurement(w http.ResponseWriter, r *http.Request) {
	sampleID, err := strconv.ParseInt(chiParam(r, "sampleID"), 10, 32)
	if err != nil || sampleID < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор пробы")
		return
	}
	user := userFromContext(r)
	cardID, status, ok := s.sampleContext(r)
	if !ok {
		writeError(w, 404, "not_found", "Проба не найдена")
		return
	}
	if status != "draft" || !s.cardEditable(r.Context(), cardID, user) {
		writeError(w, 409, "immutable_card", "Измерение можно добавить только в черновик")
		return
	}
	var input struct {
		IndicatorID      int      `json:"indicator_id"`
		ValueQualifier   string   `json:"value_qualifier"`
		NumericValue     *float64 `json:"numeric_value"`
		TextValue        *string  `json:"text_value"`
		BooleanValue     *bool    `json:"boolean_value"`
		UncertaintyValue *float64 `json:"uncertainty_value"`
		RawDisplayValue  *string  `json:"raw_display_value"`
	}
	if decodeJSON(r, &input) != nil || input.IndicatorID < 1 || input.IndicatorID >= 1<<31 || (input.ValueQualifier != "" && input.ValueQualifier != "exact" && input.ValueQualifier != "less_than" && input.ValueQualifier != "greater_than" && input.ValueQualifier != "not_detected") || (input.UncertaintyValue != nil && *input.UncertaintyValue < 0) || (input.NumericValue == nil && input.TextValue == nil && input.BooleanValue == nil && input.RawDisplayValue == nil) {
		writeError(w, 400, "invalid_measurement", "Некорректные данные измерения")
		return
	}
	id, err := s.store.CreateMeasurement(r.Context(), store.CreateMeasurementParams{
		FishSampleID:     int32(sampleID),
		IndicatorID:      int32(input.IndicatorID),
		Column3:          input.ValueQualifier,
		NumericValue:     nullableNumeric(input.NumericValue),
		TextValue:        nullableText(input.TextValue),
		BooleanValue:     nullableBool(input.BooleanValue),
		UncertaintyValue: nullableNumeric(input.UncertaintyValue),
		RawDisplayValue:  nullableText(input.RawDisplayValue),
	})
	if err != nil {
		writeError(w, 400, "invalid_measurement", "Измерение не прошло проверку")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "create", "indicator_measurements", strconv.Itoa(int(id)), input); auditErr != nil {
		s.logger.Error("failed to record measurement audit", "error", auditErr)
	}
	writeJSON(w, 201, map[string]any{"id": id})
}
