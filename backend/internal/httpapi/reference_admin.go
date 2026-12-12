package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

type referenceField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}
type referenceTable struct {
	Label  string           `json:"label"`
	Fields []referenceField `json:"fields"`
}

// These allowlists are the only source of SQL identifiers used by admin handlers.
var referenceTables = map[string]referenceTable{
	"organizations":       {"Организации", []referenceField{{"name", "string", true}, {"short_name", "string", true}, {"address", "string", true}}},
	"departments":         {"Подразделения", []referenceField{{"organization_id", "integer", true}, {"name", "string", true}, {"description", "string", false}}},
	"water_basins":        {"Рыбохозяйственные бассейны", []referenceField{{"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
	"zones":               {"Зоны", []referenceField{{"basin_id", "integer", true}, {"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
	"water_bodies":        {"Водоёмы", []referenceField{{"basin_id", "integer", true}, {"zone_id", "integer", false}, {"name", "string", true}, {"district", "string", true}, {"description", "string", false}}},
	"fish_species":        {"Виды рыб", []referenceField{{"code", "string", true}, {"common_name", "string", true}, {"latin_name", "string", false}, {"ecological_group", "string", true}, {"description", "string", false}}},
	"fishing_gears":       {"Орудия лова", []referenceField{{"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
	"research_types":      {"Типы исследований", []referenceField{{"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
	"research_methods":    {"Методы исследований", []referenceField{{"code", "string", true}, {"name", "string", true}, {"reference_document", "string", false}, {"description", "string", false}}},
	"units":               {"Единицы измерения", []referenceField{{"code", "string", true}, {"name", "string", true}, {"symbol", "string", false}, {"description", "string", false}}},
	"indicators":          {"Показатели", []referenceField{{"category", "string", true}, {"code", "string", true}, {"name", "string", true}, {"unit_id", "integer", true}, {"value_kind", "enum:numeric,text,boolean", true}, {"description", "string", false}}},
	"parasites":           {"Паразиты", []referenceField{{"code", "string", true}, {"name", "string", true}, {"group_name", "string", false}, {"description", "string", false}}},
	"organ_localizations": {"Локализации органов", []referenceField{{"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
	"sanitary_statuses":   {"Санитарные статусы", []referenceField{{"code", "string", true}, {"name", "string", true}, {"description", "string", false}}},
}
var referenceSQLTables = map[string]string{
	"organizations": "organizations", "departments": "departments", "water_basins": "water_basins",
	"zones": "zones", "water_bodies": "water_bodies", "fish_species": "fish_species",
	"fishing_gears": "fishing_gears", "research_types": "research_types", "research_methods": "research_methods",
	"units": "units", "indicators": "indicator_definitions", "parasites": "parasites",
	"organ_localizations": "organ_localizations", "sanitary_statuses": "sanitary_statuses",
}

func (s *server) adminReferences(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"tables": referenceTables})
}
func (s *server) listAdminReferences(w http.ResponseWriter, r *http.Request) {
	if !s.adminReferenceTable(w, r) {
		return
	}
	table := referenceSQLTables[chi.URLParam(r, "table")]
	rows, err := s.db.Query(r.Context(), `SELECT to_jsonb(t) FROM `+table+` t ORDER BY id`)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить справочник")
		return
	}
	defer rows.Close()
	items := make([]json.RawMessage, 0)
	for rows.Next() {
		var item json.RawMessage
		if err := rows.Scan(&item); err != nil {
			writeError(w, 500, "database_error", "Не удалось получить справочник")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, 500, "database_error", "Не удалось получить справочник")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (s *server) createAdminReference(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	if !s.adminReferenceTable(w, r) {
		return
	}
	key := chi.URLParam(r, "table")
	fields, values, ok := referenceInput(r, referenceTables[key], true)
	if !ok {
		writeError(w, 400, "invalid_reference", "Некорректные поля справочника")
		return
	}
	columns, marks := make([]string, len(fields)), make([]string, len(fields))
	for i, field := range fields {
		columns[i], marks[i] = field, "$"+strconv.Itoa(i+1)
	}
	table := referenceSQLTables[key]
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING id", table, strings.Join(columns, ","), strings.Join(marks, ","))
	var id int32
	if err := s.db.QueryRow(r.Context(), query, values...).Scan(&id); err != nil {
		writeError(w, 400, "invalid_reference", "Запись справочника не создана")
		return
	}
	if err := s.audit(r.Context(), userFromContext(r).ID, "create", key, strconv.Itoa(int(id)), map[string]any{"fields": fields, "values": values}); err != nil {
		s.logger.Error("failed to audit reference creation", "error", err)
	}
	writeJSON(w, 201, map[string]int{"id": int(id)})
}
func (s *server) updateAdminReference(w http.ResponseWriter, r *http.Request) {
	if !s.adminReferenceTable(w, r) {
		return
	}
	key := chi.URLParam(r, "table")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	fields, values, ok := referenceInput(r, referenceTables[key], false)
	if !ok || len(fields) == 0 {
		writeError(w, 400, "invalid_reference", "Некорректные поля справочника")
		return
	}
	for _, field := range fields {
		if field == "is_active" && !s.hasRole(r, "admin") {
			writeError(w, 403, "forbidden", "Требуется роль администратора")
			return
		}
	}
	sets := make([]string, len(fields))
	for i, field := range fields {
		sets[i] = field + " = $" + strconv.Itoa(i+1)
	}
	values = append(values, int32(id))
	table := referenceSQLTables[key]
	tag, err := s.db.Exec(r.Context(), fmt.Sprintf("UPDATE %s SET %s, updated_at = CURRENT_TIMESTAMP WHERE id = $%d", table, strings.Join(sets, ","), len(values)), values...)
	if err != nil {
		writeError(w, 400, "invalid_reference", "Запись справочника не изменена")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "not_found", "Запись справочника не найдена")
		return
	}
	if err := s.audit(r.Context(), userFromContext(r).ID, "update", key, strconv.FormatInt(id, 10), map[string]any{"fields": fields, "values": values[:len(values)-1]}); err != nil {
		s.logger.Error("failed to audit reference update", "error", err)
	}
	writeJSON(w, 200, map[string]string{"status": "updated"})
}
func (s *server) deactivateAdminReference(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	if !s.adminReferenceTable(w, r) {
		return
	}
	key := chi.URLParam(r, "table")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	table := referenceSQLTables[key]
	tag, err := s.db.Exec(r.Context(), "UPDATE "+table+" SET is_active = false, updated_at = CURRENT_TIMESTAMP WHERE id = $1", int32(id))
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось отключить запись справочника")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "not_found", "Запись справочника не найдена")
		return
	}
	if err := s.audit(r.Context(), userFromContext(r).ID, "deactivate", key, strconv.FormatInt(id, 10), nil); err != nil {
		s.logger.Error("failed to audit reference deactivation", "error", err)
	}
	writeJSON(w, 200, map[string]string{"status": "deactivated"})
}
func (s *server) adminReferenceTable(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := referenceSQLTables[chi.URLParam(r, "table")]; !ok {
		writeError(w, 404, "not_found", "Справочник не найден")
		return false
	}
	return true
}
func referenceInput(r *http.Request, table referenceTable, creating bool) (fields []string, values []any, ok bool) {
	var input map[string]json.RawMessage
	if err := decodeJSON(r, &input); err != nil || input == nil {
		return nil, nil, false
	}
	allowed := make(map[string]referenceField, len(table.Fields)+1)
	for _, field := range table.Fields {
		allowed[field.Name] = field
	}
	if !creating {
		allowed["is_active"] = referenceField{Name: "is_active", Type: "boolean"}
	}
	for name := range input {
		if _, ok := allowed[name]; !ok {
			return nil, nil, false
		}
	}
	fields, values = make([]string, 0, len(input)), make([]any, 0, len(input))
	for _, field := range table.Fields {
		raw, present := input[field.Name]
		if !present {
			if creating && field.Required {
				return nil, nil, false
			}
			continue
		}
		if string(raw) == "null" {
			if field.Required {
				return nil, nil, false
			}
			fields, values = append(fields, field.Name), append(values, nil)
			continue
		}
		var value any
		switch {
		case strings.HasPrefix(field.Type, "enum:"):
			var text string
			if json.Unmarshal(raw, &text) != nil {
				return nil, nil, false
			}
			valid := false
			for _, option := range strings.Split(strings.TrimPrefix(field.Type, "enum:"), ",") {
				if text == option {
					valid = true
				}
			}
			if !valid {
				return nil, nil, false
			}
			value = text
		case field.Type == "integer":
			var n int32
			if json.Unmarshal(raw, &n) != nil || n < 1 {
				return nil, nil, false
			}
			value = n
		default:
			var text string
			if json.Unmarshal(raw, &text) != nil || (field.Required && strings.TrimSpace(text) == "") {
				return nil, nil, false
			}
			value = text
		}
		fields, values = append(fields, field.Name), append(values, value)
	}
	if raw, present := input["is_active"]; present {
		var active bool
		if creating || string(raw) == "null" || json.Unmarshal(raw, &active) != nil {
			return nil, nil, false
		}
		fields, values = append(fields, "is_active"), append(values, active)
	}
	return fields, values, true
}
