package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/vniro/web-mvp/backend/internal/store"
)

const docxContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
const (
	templateTypeProtocol  = "protocol"
	templateTypeAppendixA = "appendix_a"
)

func isSupportedDocumentTemplateType(templateType string) bool {
	return templateType == templateTypeProtocol || templateType == templateTypeAppendixA
}

const (
	maxImportFiles            = 10
	maxImportBodySize   int64 = 64 * 1024 * 1024
	maxImportTitleRunes       = 300
)

func (s *server) uploadTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+64*1024)
	if err := r.ParseMultipartForm(8 << 20); err != nil { //nolint:gosec // MaxBytesReader bounds the entire request body above.
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			writeError(w, 413, "request_too_large", "Размер запроса превышает допустимый")
		} else {
			writeError(w, 400, "invalid_file", "Некорректный запрос загрузки")
		}
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			slog.Error("failed to remove multipart files", "error", err)
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, 400, "file_required", "Передайте поле file")
		return
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			slog.Error("failed to close template file", "error", closeErr)
		}
	}()
	content, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil || len(content) < 1 || int64(len(content)) > maxFileSize {
		writeError(w, 400, "invalid_file", "Размер файла должен быть от 1 байта до 20 МБ")
		return
	}
	if header.Header.Get("Content-Type") != docxContentType {
		writeError(w, 400, "invalid_type", "Шаблон должен быть DOCX")
		return
	}
	templateType := strings.TrimSpace(r.FormValue("template_type"))
	if templateType == "" {
		templateType = templateTypeProtocol
	}
	if !isSupportedDocumentTemplateType(templateType) {
		writeError(w, 400, "unsupported_template_type", "Поддерживаются только шаблоны «Протокол» и «Приложение А»")
		return
	}
	if validationErr := validateDocumentTemplate(content, templateType); validationErr != nil {
		writeError(w, 400, "invalid_template", "Шаблон DOCX содержит некорректные поля или структуру")
		return
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	user := userFromContext(r)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer rollbackOperation(r.Context(), tx)
	txStore := s.store.WithTx(tx)
	version, err := txStore.NextTemplateVersion(r.Context(), templateType)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось определить версию шаблона")
		return
	}
	if err = txStore.DeactivateTemplates(r.Context(), templateType); err != nil {
		writeError(w, 500, "database_error", "Не удалось деактивировать шаблоны")
		return
	}
	id, err := txStore.CreateTemplate(r.Context(), store.CreateTemplateParams{
		TemplateType: templateType, VersionNumber: version, FileName: header.Filename,
		ContentType: docxContentType, Content: content, Sha256Hash: hash, CreatedBy: int32(user.ID), //nolint:gosec // User IDs originate from int32 database columns.
	})
	if err != nil {
		writeError(w, 400, "template_error", "Не удалось сохранить шаблон")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить загрузку")
		return
	}
	if err := s.audit(r.Context(), user.ID, "create", "document_templates", strconv.FormatInt(id, 10), map[string]any{"template_type": templateType, "version": version}); err != nil {
		slog.Error("failed to audit template creation", "error", err)
	}
	writeJSON(w, 201, map[string]any{"id": id, "template_type": templateType, "version_number": version})
}

func (s *server) listTemplates(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin", "lab_manager") {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	rows, err := s.store.ListTemplates(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить шаблоны")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !isSupportedDocumentTemplateType(row.TemplateType) {
			continue
		}
		items = append(items, map[string]any{"id": row.ID, "template_type": row.TemplateType, "version_number": row.VersionNumber, "file_name": row.FileName, "sha256_hash": row.Sha256Hash, "is_active": row.IsActive, "created_at": row.CreatedAt})
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *server) generateDocument(w http.ResponseWriter, r *http.Request) {
	cardID, ok := pathID(r)
	if !ok {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	templateType := strings.TrimSpace(r.URL.Query().Get("template_type"))
	if templateType == "" {
		templateType = templateTypeProtocol
	}
	if !isSupportedDocumentTemplateType(templateType) {
		writeError(w, 400, "unsupported_template_type", "Поддерживаются только шаблоны «Протокол» и «Приложение А»")
		return
	}
	user := userFromContext(r)
	if !s.cardVisible(r.Context(), cardID, user) {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return
	}
	template, err := s.store.GetActiveTemplate(r.Context(), templateType)
	if err != nil {
		writeError(w, 409, "template_missing", "Нет активного шаблона для типа документа")
		return
	}
	if validationErr := validateDocumentTemplate(template.Content, templateType); validationErr != nil {
		writeError(w, 500, "document_error", "Шаблон DOCX не прошёл проверку")
		return
	}
	projection, err := s.documentProjection(r.Context(), cardID)
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось получить данные карточки")
		return
	}
	content, err := renderDocxWithRows(template.Content, projection.values(), projection.templateRows())
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось обработать DOCX-шаблон")
		return
	}
	number := fmt.Sprintf("DOC-%s-%d", time.Now().UTC().Format("20060102"), time.Now().UnixNano()%1000000)
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	metadata, err := json.Marshal(map[string]any{"template_type": templateType, "card_id": cardID, "card_ids": []int{cardID}, "generated_at": time.Now().UTC()})
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось сформировать метаданные документа")
		return
	}
	id, err := s.store.CreateGeneratedDocument(r.Context(), store.CreateGeneratedDocumentParams{
		ResearchCardID: int32(cardID), CardIds: []byte(fmt.Sprintf("[%d]", cardID)), TemplateID: template.ID, DocumentNumber: number, //nolint:gosec // pathID validates the database ID range.
		ContentType: template.ContentType, Content: content, Sha256Hash: hash, GeneratedBy: int32Value(user.ID), GenerationMetadata: metadata,
	})
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось сохранить документ")
		return
	}
	if err := s.audit(r.Context(), user.ID, "generate", "generated_documents", strconv.FormatInt(id, 10), map[string]any{"research_card_id": cardID, "template_id": template.ID}); err != nil {
		slog.Error("failed to audit document generation", "error", err)
	}
	writeJSON(w, 201, map[string]any{"id": id, "document_number": number, "download_url": "/api/v1/documents/" + strconv.FormatInt(id, 10)})
}

const maxMultiCardDocumentCount = 50

type generateMultiCardDocumentRequest struct {
	CardIDs      []int             `json:"card_ids"`
	TemplateType string            `json:"template_type"`
	PrintFields  map[string]string `json:"print_fields"`
}

type missingDocumentPrintField struct {
	Field  string `json:"field"`
	CardID int    `json:"card_id,omitempty"`
}

var appendixAPrintFields = map[string]struct{}{
	"card.year": {}, "card.quarter": {}, "organization.name": {}, "organization.city": {}, "region.name": {},
	"sample.zone": {}, "sample.subzone": {}, "sample.catch_area": {}, "sample.catch_period": {},
}

var requiredAppendixAFields = []string{
	"card.year", "card.quarter", "organization.name", "organization.city", "region.name",
	"sample.fish_species", "sample.zone", "sample.subzone", "sample.catch_area", "sample.catch_period",
}

func (s *server) generateMultiCardDocument(w http.ResponseWriter, r *http.Request) {
	var input generateMultiCardDocumentRequest
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Некорректные данные документа")
		return
	}
	if len(input.CardIDs) == 0 || len(input.CardIDs) > maxMultiCardDocumentCount {
		writeError(w, http.StatusBadRequest, "invalid_card_ids", "Выберите от 1 до 50 карточек")
		return
	}
	templateType := strings.TrimSpace(input.TemplateType)
	if templateType == "" {
		templateType = templateTypeAppendixA
	}
	if templateType != templateTypeAppendixA {
		writeError(w, http.StatusBadRequest, "unsupported_template_type", "Для нескольких карточек поддерживается только приложение А")
		return
	}
	seen := make(map[int]struct{}, len(input.CardIDs))
	for _, id := range input.CardIDs {
		if id <= 0 || id >= 1<<31 {
			writeError(w, http.StatusBadRequest, "invalid_card_ids", "Идентификаторы карточек некорректны")
			return
		}
		if _, exists := seen[id]; exists {
			writeError(w, http.StatusBadRequest, "duplicate_card_ids", "Список карточек содержит повтор")
			return
		}
		seen[id] = struct{}{}
	}
	printFields := make(map[string]string, len(input.PrintFields))
	for key, value := range input.PrintFields {
		if _, allowed := appendixAPrintFields[key]; !allowed || utf8.RuneCountInString(value) > 500 {
			writeError(w, http.StatusBadRequest, "invalid_print_fields", "Поля печатной формы некорректны")
			return
		}
		printFields[key] = strings.TrimSpace(value)
	}

	user := userFromContext(r)
	for _, id := range input.CardIDs {
		if !s.cardVisible(r.Context(), id, user) {
			writeError(w, http.StatusNotFound, "not_found", "Одна или несколько карточек не найдены")
			return
		}
	}
	template, err := s.store.GetActiveTemplate(r.Context(), templateType)
	if err != nil {
		writeError(w, http.StatusConflict, "template_missing", "Нет активного шаблона для типа документа")
		return
	}
	if validationErr := validateDocumentTemplate(template.Content, templateType); validationErr != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Шаблон DOCX не прошёл проверку")
		return
	}
	templateFields, templateSections, err := documentTemplateContract(template.Content)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Не удалось прочитать поля шаблона")
		return
	}
	if _, ok := templateSections["samples"]; !ok {
		writeError(w, http.StatusConflict, "template_missing_samples_section", "Шаблон приложения А должен содержать повторяемую строку проб")
		return
	}

	projections := make([]documentProjection, len(input.CardIDs))
	for index, id := range input.CardIDs {
		projections[index], err = s.documentProjection(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "document_error", "Не удалось получить данные карточек")
			return
		}
	}
	values, rows, rowCardIDs := multiCardDocumentData(projections, input.CardIDs, printFields)
	missing := missingAppendixAPrintFields(templateFields, values, rows["samples"], rowCardIDs, input.CardIDs, printFields)
	if len(missing) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": "missing_print_fields", "message": "Заполните отсутствующие поля печатной формы", "missing_fields": missing,
		})
		return
	}
	content, err := renderDocxWithRows(template.Content, values, rows)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Не удалось обработать DOCX-шаблон")
		return
	}
	number := fmt.Sprintf("DOC-%s-%d", time.Now().UTC().Format("20060102"), time.Now().UnixNano()%1000000)
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	metadata, err := json.Marshal(map[string]any{
		"template_type": templateType, "card_id": input.CardIDs[0], "card_ids": input.CardIDs, "generated_at": time.Now().UTC(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Не удалось сформировать метаданные документа")
		return
	}
	cardIDsJSON, err := json.Marshal(input.CardIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Не удалось сформировать список карточек")
		return
	}
	id, err := s.store.CreateGeneratedDocument(r.Context(), store.CreateGeneratedDocumentParams{
		ResearchCardID: int32(input.CardIDs[0]), CardIds: cardIDsJSON, TemplateID: template.ID, DocumentNumber: number, //nolint:gosec // Card IDs were validated above.
		ContentType: template.ContentType, Content: content, Sha256Hash: hash, GeneratedBy: int32Value(user.ID), GenerationMetadata: metadata,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_error", "Не удалось сохранить документ")
		return
	}
	if err := s.audit(r.Context(), user.ID, "generate", "generated_documents", strconv.FormatInt(id, 10), map[string]any{
		"research_card_ids": input.CardIDs, "template_id": template.ID,
	}); err != nil {
		slog.Error("failed to audit document generation", "error", err)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "document_number": number, "download_url": "/api/v1/documents/" + strconv.FormatInt(id, 10), "card_ids": input.CardIDs,
	})
}

func multiCardDocumentData(projections []documentProjection, cardIDs []int, printFields map[string]string) (documentValues map[string]string, resultRows docxTemplateRows, resultCardIDs []int) {
	values := projections[0].values()
	for key, value := range printFields {
		if !strings.HasPrefix(key, "sample.") && isMissingDocumentPrintField(values[key]) {
			values[key] = value
		}
	}
	rows := docxTemplateRows{"samples": make([]map[string]string, 0)}
	rowCardIDs := make([]int, 0)
	for index := range projections {
		projection := &projections[index]
		cardValues := projection.values()
		for sampleIndex := range projection.Samples {
			sample := &projection.Samples[sampleIndex]
			rowValues := sample.templateValues(len(rowCardIDs) + 1)
			for key, value := range cardValues {
				if strings.HasPrefix(key, "card.") && value != "" {
					rowValues[key] = value
				}
			}
			for key, value := range printFields {
				if isMissingDocumentPrintField(rowValues[key]) {
					rowValues[key] = value
				}
			}
			rows["samples"] = append(rows["samples"], rowValues)
			rowCardIDs = append(rowCardIDs, cardIDs[index])
		}
	}
	return values, rows, rowCardIDs
}

func missingAppendixAPrintFields(templateFields map[string]struct{}, values map[string]string, rows []map[string]string, rowCardIDs, cardIDs []int, printFields map[string]string) []missingDocumentPrintField {
	var missing []missingDocumentPrintField
	seen := make(map[string]struct{})
	add := func(field string, cardID int) {
		key := field + ":" + strconv.Itoa(cardID)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		missing = append(missing, missingDocumentPrintField{Field: field, CardID: cardID})
	}
	for _, field := range requiredAppendixAFields {
		if _, used := templateFields[field]; !used {
			continue
		}
		if strings.HasPrefix(field, "sample.") {
			if len(rows) == 0 {
				for _, cardID := range cardIDs {
					add("samples", cardID)
				}
				continue
			}
			for index, row := range rows {
				missingValue := isMissingDocumentPrintField(row[field])
				if (field == "sample.zone" || field == "sample.subzone") && printFields[field] == "—" {
					missingValue = false
				}
				if missingValue {
					add(field, rowCardIDs[index])
				}
			}
			continue
		}
		if isMissingDocumentPrintField(values[field]) {
			add(field, 0)
		}
	}
	return missing
}

func isMissingDocumentPrintField(value string) bool {
	value = strings.TrimSpace(value)
	return value == "" || value == "—"
}

func (s *server) downloadGeneratedDocument(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chiParam(r, "documentID"), 10, 64)
	if err != nil {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	doc, err := s.store.GetGeneratedDocument(r.Context(), store.GetGeneratedDocumentParams{ID: id, Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID)}) //nolint:gosec // User and department IDs originate from int32 database columns.
	if err != nil {
		writeError(w, 404, "not_found", "Документ не найден")
		return
	}
	if err := s.audit(r.Context(), user.ID, "download", "generated_documents", strconv.FormatInt(id, 10), nil); err != nil {
		slog.Error("failed to audit document download", "error", err)
	}
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s.docx", doc.DocumentNumber))
	w.WriteHeader(200)
	if _, err := w.Write(doc.Content); err != nil {
		slog.Error("failed to write document", "error", err)
	}
}

func documentExaminedCount(value pgtype.Int4) string {
	if !value.Valid {
		return ""
	}
	return strconv.FormatInt(int64(value.Int32), 10)
}

func setDocumentValue(values map[string]string, prefix, key, value string) {
	key = strings.ToLower(strings.TrimSpace(key))
	values[prefix+"."+key] = value
	if prefix == "card" || prefix == "sample" || prefix == "measurement" {
		values[key] = value
	}
}

type documentProjection struct {
	Card       documentCardProjection
	ImportCard *importCard
	Samples    []documentSampleProjection
}

type documentCardProjection struct {
	CardNumber        string
	Title             string
	CatchPeriodText   string
	CatchDateStart    string
	CatchDateEnd      string
	AnalysisDateStart string
	AnalysisDateEnd   string
	Conclusion        string
	ResearchType      string
	WaterBody         string
	Status            string
	Zone              string
	ClinicalSummary   string
	Methods           string
}

type documentSampleProjection struct {
	ID            int32
	Date          string
	CatchArea     string
	CatchPeriod   string
	Zone          string
	FishSpecies   string
	FishCode      string
	FishAge       string
	ExaminedCount string
	Weight        string
	Note          string
	Sanitary      string
	Measurements  []documentMeasurementProjection
	Findings      []documentFindingProjection
}

type documentMeasurementProjection struct {
	ID              int32
	Code            string
	Name            string
	Qualifier       string
	NumericValue    string
	TextValue       string
	BooleanValue    string
	RawDisplayValue string
}

type documentFindingProjection struct {
	ID               int32
	Code             string
	Name             string
	LocalizationID   string
	Localization     string
	InfectedCount    string
	ExtensityPercent string
	IntensityMean    string
	AmplitudeMin     string
	AmplitudeMax     string
	AmplitudeSingle  string
	AbundanceIndex   string
	AverageNumber    string
}

func documentProjectionFromRows(
	card store.GetDocumentCardRow,
	samples []store.ListDocumentSamplesRow,
	measurements []store.ListDocumentMeasurementsForCardRow,
	findings []store.ListDocumentFindingsForCardRow,
) (documentProjection, error) {
	projection := documentProjection{
		Card: documentCardProjection{
			CardNumber: card.CardNumber, Title: card.Title, CatchPeriodText: card.CatchPeriodText,
			CatchDateStart: card.CatchDateStart, CatchDateEnd: card.CatchDateEnd,
			AnalysisDateStart: card.AnalysisDateStart, AnalysisDateEnd: card.AnalysisDateEnd,
			Conclusion: card.Conclusion, ResearchType: card.ResearchType, WaterBody: card.WaterBody, Status: card.Status,
			Zone: card.Zone, ClinicalSummary: card.ClinicalSummary, Methods: card.Methods,
		},
		Samples: make([]documentSampleProjection, len(samples)),
	}
	if card.ImportCard != nil {
		var rawReport []byte
		switch report := card.ImportCard.(type) {
		case []byte:
			rawReport = report
		case string:
			rawReport = []byte(report)
		default:
			var err error
			rawReport, err = json.Marshal(report)
			if err != nil {
				return documentProjection{}, fmt.Errorf("encode saved document import report: %w", err)
			}
		}
		if len(rawReport) > 0 && string(rawReport) != "{}" && string(rawReport) != "null" {
			var report importCard
			if err := json.Unmarshal(rawReport, &report); err != nil {
				return documentProjection{}, fmt.Errorf("decode saved document import report: %w", err)
			}
			projection.ImportCard = &report
		}
	}
	sampleIndexes := make(map[int32]int, len(samples))
	for index := range samples {
		row := &samples[index]
		projection.Samples[index] = documentSampleProjection{
			ID: row.ID, FishSpecies: row.FishSpecies, FishCode: row.FishCode, FishAge: row.FishAge,
			ExaminedCount: documentExaminedCount(row.ExaminedCount), Weight: row.Weight, Note: row.Note, Sanitary: row.Sanitary,
			CatchArea: card.WaterBody, CatchPeriod: card.CatchPeriodText, Zone: card.Zone,
		}
		sampleIndexes[row.ID] = index
	}
	reportSamples := make(map[int32]importSample)
	if projection.ImportCard != nil {
		for index := range projection.ImportCard.Samples {
			sample := &projection.ImportCard.Samples[index]
			reportSamples[sample.ID] = *sample
		}
		for index := range projection.Samples {
			reportSample, ok := reportSamples[projection.Samples[index].ID]
			if ok {
				projection.Samples[index].Date = reportSample.Date
			}
		}
	}
	for index := range measurements {
		row := &measurements[index]
		sampleIndex, ok := sampleIndexes[row.FishSampleID]
		if !ok {
			return documentProjection{}, fmt.Errorf("document measurement %d references unknown sample %d", row.ID, row.FishSampleID)
		}
		projection.Samples[sampleIndex].Measurements = append(projection.Samples[sampleIndex].Measurements, documentMeasurementProjection{
			ID: row.ID, Code: row.Code, Name: row.Name, Qualifier: row.Qualifier,
			NumericValue: row.NumericValue, TextValue: row.TextValue, BooleanValue: row.BooleanValue, RawDisplayValue: row.RawDisplayValue,
		})
	}
	for index := range findings {
		row := &findings[index]
		sampleIndex, ok := sampleIndexes[row.FishSampleID]
		if !ok {
			return documentProjection{}, fmt.Errorf("document finding %d references unknown sample %d", row.ID, row.FishSampleID)
		}
		finding := documentFindingProjection{
			ID: row.ID, Code: row.Code, Name: row.Name, LocalizationID: row.LocalizationID, Localization: row.Localization,
			InfectedCount: row.InfectedCount, ExtensityPercent: row.ExtensityPercent, IntensityMean: row.IntensityMean,
			AmplitudeMin: row.AmplitudeMin, AmplitudeMax: row.AmplitudeMax, AbundanceIndex: row.AbundanceIndex, AverageNumber: row.AverageNumber,
		}
		if imported, ok := reportSamples[row.FishSampleID]; ok {
			matches := make([]importFinding, 0, 1)
			for findingIndex := range imported.Findings {
				candidate := &imported.Findings[findingIndex]
				if sameDocumentText(candidate.Parasite, finding.Name) && sameDocumentText(candidate.Localization, finding.Localization) {
					matches = append(matches, *candidate)
				}
			}
			if len(matches) == 1 && matches[0].AmplitudeSingle != nil {
				finding.AmplitudeSingle = strconv.FormatFloat(*matches[0].AmplitudeSingle, 'f', -1, 64)
			}
		}
		projection.Samples[sampleIndex].Findings = append(projection.Samples[sampleIndex].Findings, finding)
	}
	return projection, nil
}

func sameDocumentText(left, right string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(left), " "), strings.Join(strings.Fields(right), " "))
}

func (s *server) documentProjection(ctx context.Context, cardID int) (documentProjection, error) {
	card, err := s.store.GetDocumentCard(ctx, int32(cardID)) //nolint:gosec // cardID is validated by pathID.
	if err != nil {
		return documentProjection{}, err
	}
	samples, err := s.store.ListDocumentSamples(ctx, int32(cardID)) //nolint:gosec // cardID is validated by pathID.
	if err != nil {
		return documentProjection{}, err
	}
	measurements, err := s.store.ListDocumentMeasurementsForCard(ctx, int32(cardID)) //nolint:gosec // cardID is validated by pathID.
	if err != nil {
		return documentProjection{}, err
	}
	findings, err := s.store.ListDocumentFindingsForCard(ctx, int32(cardID)) //nolint:gosec // cardID is validated by pathID.
	if err != nil {
		return documentProjection{}, err
	}
	return documentProjectionFromRows(card, samples, measurements, findings)
}

func (projection documentProjection) values() map[string]string {
	values := make(map[string]string, 32+len(projection.Samples)*10)
	for field := range documentTemplateFields[templateTypeProtocol] {
		values[field] = "—"
	}
	cardFields := map[string]string{
		"card_number": projection.Card.CardNumber, "title": projection.Card.Title, "report_title": projection.Card.Title,
		"catch_period_text": projection.Card.CatchPeriodText, "catch_date_start": projection.Card.CatchDateStart,
		"catch_date_end": projection.Card.CatchDateEnd, "analysis_date_start": projection.Card.AnalysisDateStart,
		"analysis_date_end": projection.Card.AnalysisDateEnd, "conclusion": projection.Card.Conclusion,
		"research_type": projection.Card.ResearchType, "water_body": projection.Card.WaterBody, "status": projection.Card.Status,
		"methods": projection.Card.Methods, "findings": projection.Card.ClinicalSummary,
	}
	if projection.ImportCard != nil {
		cardFields["protocol_date"] = projection.ImportCard.ProtocolDate
		if projection.ImportCard.Organization != "" {
			values["organization.name"] = projection.ImportCard.Organization
			values["organization.full_name"] = projection.ImportCard.Organization
		}
		if cardFields["methods"] == "" {
			cardFields["methods"] = strings.Join(importMethodNames(projection.ImportCard.Methods), ", ")
		}
		if cardFields["findings"] == "" {
			cardFields["findings"] = projection.ImportCard.ClinicalSummary
		}
	}
	for key, value := range cardFields {
		if value != "" {
			setDocumentValue(values, "card", key, value)
		}
	}

	var species, counts, allParasites []string
	for sampleIndex := range projection.Samples {
		sample := &projection.Samples[sampleIndex]
		samplePrefix := fmt.Sprintf("samples.%d", sampleIndex)
		sampleFields := map[string]string{
			"id": strconv.Itoa(int(sample.ID)), "fish_species": sample.FishSpecies, "fish_species_code": sample.FishCode,
			"fish_age": sample.FishAge, "age": sample.FishAge, "examined_count": sample.ExaminedCount,
			"sample_weight_or_size": sample.Weight, "note": sample.Note, "sanitary_status": sample.Sanitary,
			"date": sample.Date, "catch_area": sample.CatchArea, "catch_period": sample.CatchPeriod, "zone": sample.Zone,
		}
		for key, value := range sampleFields {
			if value == "" {
				continue
			}
			setDocumentValue(values, samplePrefix, key, value)
			if sampleIndex == 0 {
				setDocumentValue(values, "sample", key, value)
				setDocumentValue(values, "samples", key, value)
			}
		}
		if sample.FishSpecies != "" {
			species = append(species, sample.FishSpecies)
		}
		if sample.ExaminedCount != "" {
			counts = append(counts, sample.ExaminedCount)
		}

		parasites := make([]string, 0, len(sample.Findings))
		for findingIndex := range sample.Findings {
			finding := &sample.Findings[findingIndex]
			if finding.Name != "" {
				parasites = append(parasites, finding.Name)
				allParasites = append(allParasites, finding.Name)
			}
			findingFields := map[string]string{
				"id": strconv.Itoa(int(finding.ID)), "code": finding.Code, "parasite": finding.Name,
				"localization_id": finding.LocalizationID, "localization": finding.Localization, "infected_count": finding.InfectedCount,
				"extensity_percent": finding.ExtensityPercent, "intensity_mean": finding.IntensityMean,
				"amplitude_min": finding.AmplitudeMin, "amplitude_max": finding.AmplitudeMax,
				"amplitude": findingAmplitude(*finding), "abundance_index": finding.AbundanceIndex, "average_number": finding.AverageNumber,
			}
			findingPrefix := fmt.Sprintf("%s.findings.%d", samplePrefix, findingIndex)
			for key, value := range findingFields {
				setDocumentValue(values, findingPrefix, key, value)
				if sampleIndex == 0 {
					setDocumentValue(values, fmt.Sprintf("sample.findings.%d", findingIndex), key, value)
				}
			}
			if findingIndex == 0 {
				for key, value := range map[string]string{
					"parasite": finding.Name, "prevalence": findingPrevalence(*finding, sample.ExaminedCount),
					"intensity": finding.IntensityMean, "abundance": finding.AbundanceIndex,
					"amplitude": findingAmplitude(*finding),
				} {
					setDocumentValue(values, samplePrefix+".finding", key, value)
					if sampleIndex == 0 {
						setDocumentValue(values, "sample.finding", key, value)
						setDocumentValue(values, "samples.finding", key, value)
					}
				}
			}
		}
		if len(parasites) > 0 {
			setDocumentValue(values, samplePrefix, "parasitology", strings.Join(parasites, ", "))
			if sampleIndex == 0 {
				setDocumentValue(values, "sample", "parasitology", strings.Join(parasites, ", "))
			}
		}

		for measurementIndex, measurement := range sample.Measurements {
			value := measurement.RawDisplayValue
			if value == "" {
				value = measurement.NumericValue
			}
			if value == "" {
				value = measurement.TextValue
			}
			if value == "" {
				value = measurement.BooleanValue
			}
			measurementFields := map[string]string{
				"id": strconv.Itoa(int(measurement.ID)), "indicator_code": measurement.Code, "indicator": measurement.Name,
				"value_qualifier": measurement.Qualifier, "numeric_value": measurement.NumericValue,
				"text_value": measurement.TextValue, "boolean_value": measurement.BooleanValue,
				"raw_display_value": measurement.RawDisplayValue, "value": value,
			}
			measurementPrefix := fmt.Sprintf("%s.measurements.%d", samplePrefix, measurementIndex)
			for key, item := range measurementFields {
				setDocumentValue(values, measurementPrefix, key, item)
				if sampleIndex == 0 {
					setDocumentValue(values, fmt.Sprintf("measurements.%d", measurementIndex), key, item)
					if measurementIndex == 0 {
						setDocumentValue(values, "measurement", key, item)
					}
				}
			}
			if measurement.Code != "" {
				setDocumentValue(values, samplePrefix+".measurements", measurement.Code, value)
				if sampleIndex == 0 {
					setDocumentValue(values, "sample.measurements", measurement.Code, value)
					setDocumentValue(values, "measurement", measurement.Code, value)
				}
			}
		}
	}

	if projection.ImportCard != nil {
		if len(species) == 0 {
			species = append(species, projection.ImportCard.Material)
		}
		if len(counts) == 0 {
			counts = append(counts, projection.ImportCard.ExaminedText)
		}
	}
	if value := strings.Join(nonEmpty(species), ", "); value != "" {
		values["samples.fish_species"] = value
	}
	if value := strings.Join(nonEmpty(counts), ", "); value != "" {
		values["samples.examined_count"] = value
	}
	if len(allParasites) > 0 {
		summary := strings.Join(allParasites, ", ")
		values["samples.parasitology"] = summary
		values["samples.parasitology_summary"] = summary
	}
	return values
}

func importMethodNames(methods []importMethod) []string {
	names := make([]string, 0, len(methods))
	for _, method := range methods {
		if name := strings.TrimSpace(method.Name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func nonEmpty(values []string) []string {
	filtered := values[:0]
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

func findingPrevalence(finding documentFindingProjection, examinedCount string) string {
	if finding.InfectedCount != "" && examinedCount != "" {
		if _, err := strconv.Atoi(finding.InfectedCount); err == nil {
			if _, err := strconv.Atoi(examinedCount); err == nil {
				return finding.InfectedCount + " из " + examinedCount
			}
		}
	}
	if finding.ExtensityPercent != "" {
		return finding.ExtensityPercent
	}
	return "—"
}

func findingAmplitude(finding documentFindingProjection) string {
	if finding.AmplitudeMin != "" && finding.AmplitudeMax != "" {
		return finding.AmplitudeMin + "-" + finding.AmplitudeMax
	}
	if finding.AmplitudeSingle != "" {
		return finding.AmplitudeSingle
	}
	return "—"
}

func renderDocx(content []byte, values map[string]string) ([]byte, error) {
	return renderDocxWithRows(content, values, nil)
}

type importProfile struct {
	name    string
	mapping map[string]string
}

func normalizeImportField(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var out strings.Builder
	underscore := false
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char >= 0x400 {
			out.WriteRune(char)
			underscore = false
		} else if !underscore {
			out.WriteByte('_')
			underscore = true
		}
	}
	return strings.Trim(out.String(), "_")
}

func flattenImportMapping(value any, prefix string, result map[string]string) {
	object, ok := value.(map[string]any)
	if !ok {
		if text, ok := value.(string); ok && prefix != "" {
			result[normalizeImportField(prefix)] = strings.TrimSpace(text)
		}
		return
	}
	for key, child := range object {
		next := key
		if prefix != "" && prefix != "fields" && prefix != "mapping" && key != "card" && key != "sample" && key != "measurement" {
			next = prefix + "." + key
		}
		flattenImportMapping(child, next, result)
	}
}

func importProfileMapping(value any, result map[string]string) string {
	object, ok := value.(map[string]any)
	if !ok {
		flattenImportMapping(value, "", result)
		return ""
	}
	name, _ := object["name"].(string)
	if mapping, ok := object["mapping"]; ok {
		flattenImportMapping(mapping, "", result)
		return name
	}
	flattenImportMapping(object, "", result)
	return name
}

func importProfileFromRequest(r *http.Request) (importProfile, error) {
	profileName := strings.TrimSpace(r.FormValue("profile"))
	rawMapping := strings.TrimSpace(r.FormValue("mapping"))
	if rawMapping == "" && strings.HasPrefix(profileName, "{") {
		rawMapping = profileName
		profileName = "custom"
	}
	profile := importProfile{name: profileName, mapping: make(map[string]string)}
	if profile.name == "" {
		profile.name = "vniro-default"
	}
	if profile.name != "vniro-default" && profile.name != "vniro_default" && profile.name != "vniro" && profile.name != "default" && profile.name != "custom" && rawMapping == "" {
		return importProfile{}, fmt.Errorf("неизвестный профиль импорта")
	}
	if rawMapping != "" {
		var decoded any
		if err := json.Unmarshal([]byte(rawMapping), &decoded); err != nil {
			return importProfile{}, fmt.Errorf("mapping должен быть JSON-объектом")
		}
		if name := importProfileMapping(decoded, profile.mapping); name != "" && profile.name == "custom" {
			profile.name = name
		}
	}
	return profile, nil
}

func extractImportFields(text string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		separator := strings.IndexAny(line, ":=\t")
		if separator < 1 {
			continue
		}
		key := normalizeImportField(line[:separator])
		value := strings.TrimSpace(line[separator+1:])
		if key != "" && value != "" {
			fields[key] = value
		}
	}
	return fields
}

func resolveImportValue(key, title string, fields map[string]string, profile importProfile) string {
	key = normalizeImportField(key)
	source := profile.mapping[key]
	if source == "" {
		source = key
	}
	source = normalizeImportField(source)
	if source == "title" || source == "card_title" || source == "название" || source == "наименование" {
		return title
	}
	if value := fields[source]; value != "" {
		return value
	}
	if strings.HasPrefix(source, "card_") {
		return fields[strings.TrimPrefix(source, "card_")]
	}
	if strings.HasPrefix(source, "sample_") {
		return fields[strings.TrimPrefix(source, "sample_")]
	}
	return ""
}

func normalizeImportedReferenceName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func importedReferenceCode(kind, name string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + normalizeImportedReferenceName(name)))
	return "imp-" + hex.EncodeToString(sum[:20])
}

func lockImportedReference(ctx context.Context, tx pgx.Tx, kind, name string) error {
	key := kind + ":" + normalizeImportedReferenceName(name)
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key)
	return err
}
func findUniqueImportedReference(ctx context.Context, tx pgx.Tx, query string, args ...any) (id int32, found bool, err error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if rowsErr := rows.Err(); rowsErr != nil {
			return 0, false, rowsErr
		}
		return 0, false, nil
	}
	if scanErr := rows.Scan(&id); scanErr != nil {
		return 0, false, scanErr
	}
	if rows.Next() {
		return 0, false, fmt.Errorf("неоднозначное совпадение в справочнике")
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return 0, false, rowsErr
	}
	return id, true, nil
}

func findOrCreateImportedFish(ctx context.Context, tx pgx.Tx, name string) (id int32, created bool, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 150 {
		return 0, false, fmt.Errorf("некорректное название вида рыбы")
	}
	if lockErr := lockImportedReference(ctx, tx, "fish_species", name); lockErr != nil {
		return 0, false, lockErr
	}
	normalized := normalizeImportedReferenceName(name)
	id, found, err := findUniqueImportedReference(ctx, tx,
		`SELECT id FROM fish_species WHERE regexp_replace(lower(btrim(common_name)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(code)) = $1 ORDER BY id LIMIT 2`,
		normalized,
	)
	if err != nil || found {
		return id, false, err
	}
	code := importedReferenceCode("fish_species", name)
	err = tx.QueryRow(ctx, `INSERT INTO fish_species (code, common_name, ecological_group, is_active) VALUES ($1, $2, 'Не определена', TRUE) ON CONFLICT DO NOTHING RETURNING id`, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		id, _, err = findUniqueImportedReference(ctx, tx,
			`SELECT id FROM fish_species WHERE regexp_replace(lower(btrim(common_name)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(code)) = $1 ORDER BY id LIMIT 2`,
			normalized,
		)
		return id, false, err
	}
	return id, err == nil, err
}

func findOrCreateImportedResearchType(ctx context.Context, tx pgx.Tx, name string) (id int32, created bool, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 150 {
		return 0, false, fmt.Errorf("некорректное название типа исследования")
	}
	if lockErr := lockImportedReference(ctx, tx, "research_types", name); lockErr != nil {
		return 0, false, lockErr
	}
	normalized := normalizeImportedReferenceName(name)
	id, found, err := findUniqueImportedReference(ctx, tx,
		`SELECT id FROM research_types WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(code)) = $1 ORDER BY id LIMIT 2`,
		normalized,
	)
	if err != nil || found {
		return id, false, err
	}
	code := importedReferenceCode("research_types", name)
	err = tx.QueryRow(ctx, `INSERT INTO research_types (code, name, is_active) VALUES ($1, $2, TRUE) ON CONFLICT DO NOTHING RETURNING id`, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		id, _, err = findUniqueImportedReference(ctx, tx,
			`SELECT id FROM research_types WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(code)) = $1 ORDER BY id LIMIT 2`,
			normalized,
		)
		return id, false, err
	}
	return id, err == nil, err
}

type importedWaterBody struct {
	id       int32
	basinID  int32
	zoneID   int32
	district string
}

func importedWaterBodyByName(ctx context.Context, tx pgx.Tx, name string) (importedWaterBody, bool, error) {
	rows, err := tx.Query(ctx,
		`SELECT id, basin_id, COALESCE(zone_id, 0), district FROM water_bodies WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 ORDER BY id LIMIT 2`,
		normalizeImportedReferenceName(name),
	)
	if err != nil {
		return importedWaterBody{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return importedWaterBody{}, false, err
		}
		return importedWaterBody{}, false, nil
	}
	var body importedWaterBody
	if err := rows.Scan(&body.id, &body.basinID, &body.zoneID, &body.district); err != nil {
		return importedWaterBody{}, false, err
	}
	if rows.Next() {
		return importedWaterBody{}, false, fmt.Errorf("неоднозначное совпадение водоёма")
	}
	if err := rows.Err(); err != nil {
		return importedWaterBody{}, false, err
	}
	return body, true, nil
}

func findOrCreateImportedBasin(ctx context.Context, tx pgx.Tx) (id int32, created bool, err error) {
	const code, name = "import-unassigned", "Не указан (автоимпорт)"
	err = tx.QueryRow(ctx, `INSERT INTO water_basins (code, name, is_active) VALUES ($1, $2, TRUE) ON CONFLICT (code) DO NOTHING RETURNING id`, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM water_basins WHERE code = $1`, code).Scan(&id)
		return id, false, err
	}
	created = err == nil
	return id, created, err
}

func findOrCreateImportedZone(ctx context.Context, tx pgx.Tx, basinID int32, code string) (id int32, created bool, err error) {
	code = strings.Join(strings.Fields(code), " ")
	if code == "" || utf8.RuneCountInString(code) > 50 {
		return 0, false, fmt.Errorf("некорректный код зоны")
	}
	if lockErr := lockImportedReference(ctx, tx, "zones", fmt.Sprintf("%d:%s", basinID, code)); lockErr != nil {
		return 0, false, lockErr
	}
	normalized := normalizeImportedReferenceName(code)
	id, found, err := findUniqueImportedReference(ctx, tx,
		`SELECT id FROM zones WHERE basin_id = $1 AND regexp_replace(lower(btrim(code)), '[[:space:]]+', ' ', 'g') = $2 ORDER BY id LIMIT 2`,
		basinID, normalized,
	)
	if err != nil || found {
		return id, false, err
	}
	name := "Зона " + code
	err = tx.QueryRow(ctx, `INSERT INTO zones (basin_id, code, name, is_active) VALUES ($1, $2, $3, TRUE) ON CONFLICT (basin_id, code) DO NOTHING RETURNING id`, basinID, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		id, _, err = findUniqueImportedReference(ctx, tx,
			`SELECT id FROM zones WHERE basin_id = $1 AND regexp_replace(lower(btrim(code)), '[[:space:]]+', ' ', 'g') = $2 ORDER BY id LIMIT 2`,
			basinID, normalized,
		)
		return id, false, err
	}
	return id, err == nil, err
}

var importedDistrictPattern = regexp.MustCompile(`(?i)[\p{L}-]+\s+район(?:а|е|у|ом|ы|ов)?`)

func importedDistrict(area string) string {
	area = strings.Join(strings.Fields(area), " ")
	if match := importedDistrictPattern.FindString(area); match != "" {
		return match
	}
	return "Не указан"
}

func findOrCreateImportedWaterBody(ctx context.Context, tx pgx.Tx, name, zone string, createdRefs *[]map[string]any) (id int32, created bool, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 250 {
		return 0, false, fmt.Errorf("некорректное название водоёма")
	}
	zone = strings.Join(strings.Fields(zone), " ")
	if strings.EqualFold(zone, "нет данных") || zone == "-" || zone == "–" || zone == "—" {
		zone = ""
	}
	if lockErr := lockImportedReference(ctx, tx, "water_bodies", name); lockErr != nil {
		return 0, false, lockErr
	}
	body, found, err := importedWaterBodyByName(ctx, tx, name)
	if err != nil {
		return 0, false, err
	}
	if found {
		if zone != "" {
			if body.zoneID != 0 {
				var existingCode string
				var existingBasinID int32
				if lookupErr := tx.QueryRow(ctx, `SELECT code, basin_id FROM zones WHERE id = $1`, body.zoneID).Scan(&existingCode, &existingBasinID); lookupErr != nil {
					return 0, false, lookupErr
				}
				if existingBasinID != body.basinID || normalizeImportedReferenceName(existingCode) != normalizeImportedReferenceName(zone) {
					return 0, false, fmt.Errorf("конфликт зоны существующего водоёма")
				}
			} else {
				zoneID, zoneCreated, zoneErr := findOrCreateImportedZone(ctx, tx, body.basinID, zone)
				if zoneErr != nil {
					return 0, false, zoneErr
				}
				if zoneCreated {
					appendImportedReference(createdRefs, "zones", "Зона "+zone, zoneID, true)
				}
				command, updateErr := tx.Exec(ctx, `UPDATE water_bodies SET zone_id = $1 WHERE id = $2 AND zone_id IS NULL`, zoneID, body.id)
				if updateErr != nil {
					return 0, false, updateErr
				}
				if command.RowsAffected() != 1 {
					return 0, false, fmt.Errorf("конфликт зоны существующего водоёма")
				}
			}
		}
		if body.district == "Не указан" {
			district := importedDistrict(name)
			if district != "Не указан" {
				if _, updateErr := tx.Exec(ctx, `UPDATE water_bodies SET district = $1 WHERE id = $2 AND district = 'Не указан'`, district, body.id); updateErr != nil {
					return 0, false, updateErr
				}
			}
		}
		return body.id, false, nil
	}
	basinID, basinCreated, err := findOrCreateImportedBasin(ctx, tx)
	if err != nil {
		return 0, false, err
	}
	if basinCreated {
		appendImportedReference(createdRefs, "water_basins", "Не указан (автоимпорт)", basinID, true)
	}
	var zoneID pgtype.Int4
	if zone != "" {
		zoneReferenceID, zoneCreated, zoneErr := findOrCreateImportedZone(ctx, tx, basinID, zone)
		if zoneErr != nil {
			return 0, false, zoneErr
		}
		zoneID = pgtype.Int4{Int32: zoneReferenceID, Valid: true}
		if zoneCreated {
			appendImportedReference(createdRefs, "zones", "Зона "+zone, zoneReferenceID, true)
		}
	}
	err = tx.QueryRow(ctx, `INSERT INTO water_bodies (basin_id, zone_id, name, district, is_active) VALUES ($1, $2, $3, $4, TRUE) ON CONFLICT (basin_id, name) DO NOTHING RETURNING id`, basinID, zoneID, name, importedDistrict(name)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		body, found, err = importedWaterBodyByName(ctx, tx, name)
		if err != nil {
			return 0, false, err
		}
		if !found {
			return 0, false, fmt.Errorf("водоём не найден после конфликта вставки")
		}
		return findOrCreateImportedWaterBody(ctx, tx, name, zone, createdRefs)
	}
	created = err == nil
	return id, created, err
}

func findImportedOrganizationByShortName(ctx context.Context, tx pgx.Tx, shortName, fullName string) (id int32, found bool, err error) {
	rows, err := tx.Query(ctx, `SELECT id, name FROM organizations WHERE regexp_replace(lower(btrim(short_name)), '[[:space:]]+', ' ', 'g') = $1 ORDER BY id LIMIT 2`, normalizeImportedReferenceName(shortName))
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if rowsErr := rows.Err(); rowsErr != nil {
			return 0, false, rowsErr
		}
		return 0, false, nil
	}
	var existingName string
	if scanErr := rows.Scan(&id, &existingName); scanErr != nil {
		return 0, false, scanErr
	}
	if rows.Next() {
		return 0, false, fmt.Errorf("неоднозначное краткое название организации")
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return 0, false, rowsErr
	}
	if normalizeImportedReferenceName(existingName) != normalizeImportedReferenceName(fullName) {
		return 0, false, fmt.Errorf("краткое название организации уже занято")
	}
	return id, true, nil
}

func findOrCreateImportedOrganization(ctx context.Context, tx pgx.Tx, name string) (id int32, created bool, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 300 {
		return 0, false, fmt.Errorf("некорректное название организации")
	}
	if lockErr := lockImportedReference(ctx, tx, "organizations", name); lockErr != nil {
		return 0, false, lockErr
	}
	normalized := normalizeImportedReferenceName(name)
	id, found, err := findUniqueImportedReference(ctx, tx,
		`SELECT id FROM organizations WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 ORDER BY id LIMIT 2`,
		normalized,
	)
	if err != nil || found {
		return id, false, err
	}
	shortName := ""
	if strings.HasSuffix(name, ")") {
		if open := strings.LastIndex(name, "("); open >= 0 {
			shortName = strings.Trim(name[open+1:len(name)-1], " \t\r\n«»\"“”'")
		}
	}
	if shortName == "" {
		if utf8.RuneCountInString(name) <= 100 {
			shortName = name
		} else {
			shortName = importedReferenceCode("organizations", name)
		}
	}
	if utf8.RuneCountInString(shortName) > 100 {
		if utf8.RuneCountInString(name) <= 100 {
			shortName = name
		} else {
			shortName = importedReferenceCode("organizations", name)
		}
	}
	if lockErr := lockImportedReference(ctx, tx, "organizations_short_name", shortName); lockErr != nil {
		return 0, false, lockErr
	}
	id, found, err = findImportedOrganizationByShortName(ctx, tx, shortName, name)
	if err != nil || found {
		return id, false, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO organizations (name, short_name, address, is_active) VALUES ($1, $2, 'Не указан', TRUE) ON CONFLICT DO NOTHING RETURNING id`, name, shortName).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		id, found, err = findImportedOrganizationByShortName(ctx, tx, shortName, name)
		if err == nil && !found {
			err = fmt.Errorf("конфликт краткого названия организации")
		}
		return id, false, err
	}
	created = err == nil
	return id, created, err
}

func appendImportedReference(created *[]map[string]any, table, name string, id int32, isNew bool) {
	if isNew {
		name = strings.Join(strings.Fields(name), " ")
		*created = append(*created, map[string]any{"table": table, "name": name, "id": id, "is_active": true})
	}
}

func findOrCreateImportedNamedReference(ctx context.Context, tx pgx.Tx, kind, name string) (id int32, created bool, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 150 {
		return 0, false, fmt.Errorf("некорректное название справочной записи")
	}
	table, codeColumn, nameColumn := "", "", ""
	switch kind {
	case "research_methods":
		table, codeColumn, nameColumn = "research_methods", "code", "name"
	case "parasites":
		table, codeColumn, nameColumn = "parasites", "code", "name"
	case "organ_localizations":
		table, codeColumn, nameColumn = "organ_localizations", "code", "name"
	default:
		return 0, false, fmt.Errorf("неизвестный тип справочника")
	}
	if lockErr := lockImportedReference(ctx, tx, kind, name); lockErr != nil {
		return 0, false, lockErr
	}
	normalized := normalizeImportedReferenceName(name)
	query := fmt.Sprintf(
		`SELECT id FROM %s WHERE regexp_replace(lower(btrim(%s)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(%s)) = $1 ORDER BY id LIMIT 2`,
		table, nameColumn, codeColumn,
	)
	var found bool
	id, found, err = findUniqueImportedReference(ctx, tx, query, normalized)
	if err != nil || found {
		return id, false, err
	}
	code := importedReferenceCode(kind, name)
	query = fmt.Sprintf(`INSERT INTO %s (%s, %s, is_active) VALUES ($1, $2, TRUE) ON CONFLICT DO NOTHING RETURNING id`, table, codeColumn, nameColumn)
	err = tx.QueryRow(ctx, query, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		id, _, err = findUniqueImportedReference(ctx, tx, fmt.Sprintf(
			`SELECT id FROM %s WHERE regexp_replace(lower(btrim(%s)), '[[:space:]]+', ' ', 'g') = $1 OR lower(btrim(%s)) = $1 ORDER BY id LIMIT 2`,
			table, nameColumn, codeColumn,
		), normalized)
		return id, false, err
	}
	return id, err == nil, err
}

func findOrCreateImportedIndicator(ctx context.Context, tx pgx.Tx, measurement importMeasurement) (indicatorID, unitID int32, unitCreated, definitionCreated bool, err error) {
	var indicatorName string
	switch measurement.IndicatorCode {
	case "pb":
		indicatorName = "Свинец"
	case "cd":
		indicatorName = "Кадмий"
	case "hg":
		indicatorName = "Ртуть"
	case "as":
		indicatorName = "Мышьяк"
	case "nitrosamines":
		indicatorName = "Нитрозамины"
	case "hch":
		indicatorName = "ГХЦГ"
	case "ddt":
		indicatorName = "ДДТ"
	case "pcb":
		indicatorName = "ПХБ"
	case "cs137_134":
		indicatorName = "Цезий-137/134"
	case "sr90":
		indicatorName = "Стронций-90"
	default:
		return 0, 0, false, false, fmt.Errorf("неизвестный показатель импорта")
	}
	unitName := strings.TrimSpace(measurement.Unit)
	switch strings.ToLower(unitName) {
	case "мг/кг":
		unitName = "мг/кг"
	case "бк/кг":
		unitName = "Бк/кг"
	default:
		return 0, 0, false, false, fmt.Errorf("неизвестная единица измерения")
	}
	if lockErr := lockImportedReference(ctx, tx, "units", unitName); lockErr != nil {
		return 0, 0, false, false, lockErr
	}
	unitID, found, err := findUniqueImportedReference(ctx, tx,
		`SELECT id FROM units WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 OR regexp_replace(lower(btrim(COALESCE(symbol, ''))), '[[:space:]]+', ' ', 'g') = $1 ORDER BY id LIMIT 2`,
		normalizeImportedReferenceName(unitName),
	)
	if err != nil {
		return 0, 0, false, false, err
	}
	if !found {
		unitCode := importedReferenceCode("units", unitName)
		err = tx.QueryRow(ctx, `INSERT INTO units (code, name, symbol, is_active) VALUES ($1, $2, $2, TRUE) ON CONFLICT DO NOTHING RETURNING id`, unitCode, unitName).Scan(&unitID)
		if errors.Is(err, pgx.ErrNoRows) {
			unitID, _, err = findUniqueImportedReference(ctx, tx,
				`SELECT id FROM units WHERE regexp_replace(lower(btrim(name)), '[[:space:]]+', ' ', 'g') = $1 OR regexp_replace(lower(btrim(COALESCE(symbol, ''))), '[[:space:]]+', ' ', 'g') = $1 ORDER BY id LIMIT 2`,
				normalizeImportedReferenceName(unitName),
			)
		} else {
			unitCreated = err == nil
		}
		if err != nil {
			return 0, 0, false, false, err
		}
	}
	if lockErr := lockImportedReference(ctx, tx, "indicator_definitions", measurement.IndicatorCode); lockErr != nil {
		return 0, 0, false, false, lockErr
	}
	var existingUnitID int32
	err = tx.QueryRow(ctx, `SELECT id, unit_id FROM indicator_definitions WHERE category = 'Общее' AND code = $1`, measurement.IndicatorCode).Scan(&indicatorID, &existingUnitID)
	if err == nil {
		if existingUnitID != unitID {
			return 0, 0, false, false, fmt.Errorf("показатель связан с несовместимой единицей")
		}
		return indicatorID, unitID, unitCreated, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, false, false, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO indicator_definitions (category, code, name, unit_id, value_kind, is_active) VALUES ('Общее', $1, $2, $3, 'numeric', TRUE) ON CONFLICT (category, code) DO NOTHING RETURNING id`, measurement.IndicatorCode, indicatorName, unitID).Scan(&indicatorID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id, unit_id FROM indicator_definitions WHERE category = 'Общее' AND code = $1`, measurement.IndicatorCode).Scan(&indicatorID, &existingUnitID)
		if err == nil && existingUnitID != unitID {
			err = fmt.Errorf("показатель связан с несовместимой единицей")
		}
		return indicatorID, unitID, unitCreated, false, err
	}
	if err != nil {
		return 0, 0, false, false, err
	}
	return indicatorID, unitID, unitCreated, true, nil
}

func numericImportValue(value *float64) (pgtype.Numeric, error) {
	if value == nil {
		return pgtype.Numeric{}, nil
	}
	var result pgtype.Numeric
	err := result.Scan(strconv.FormatFloat(*value, 'g', -1, 64))
	return result, err
}

func nullableImportInt(value *int32) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *value, Valid: true}
}
func validateImportPlan(plan importPlan) error {
	for cardIndex := range plan.Cards {
		card := &plan.Cards[cardIndex]
		if !validDateRange(card.CatchDateStart, card.CatchDateEnd) || !validDateRange(card.AnalysisDateStart, card.AnalysisDateEnd) {
			return fmt.Errorf("некорректный диапазон дат")
		}
		for sampleIndex := range card.Samples {
			sample := &card.Samples[sampleIndex]
			if strings.TrimSpace(sample.FishSpecies) == "" {
				return fmt.Errorf("не указан вид рыбы")
			}
			if utf8.RuneCountInString(strings.TrimSpace(sample.FishSpecies)) > 150 {
				return fmt.Errorf("название вида рыбы слишком длинное")
			}
			if sample.ExaminedCount != nil && *sample.ExaminedCount < 0 {
				return fmt.Errorf("некорректное количество исследованных рыб: %d", *sample.ExaminedCount)
			}
		}
		if card.ResearchType != "" && utf8.RuneCountInString(strings.TrimSpace(card.ResearchType)) > 150 {
			return fmt.Errorf("название типа исследования слишком длинное")
		}
		if card.WaterBody != "" && utf8.RuneCountInString(strings.TrimSpace(card.WaterBody)) > 250 {
			return fmt.Errorf("название водоёма слишком длинное")
		}
	}
	for issueIndex := range plan.Issues {
		issue := &plan.Issues[issueIndex]
		if issue.Severity == "error" {
			return fmt.Errorf("%s", issue.Message)
		}
	}
	return nil
}

func (s *server) createImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBodySize)
	if err := r.ParseMultipartForm(8 << 20); err != nil { //nolint:gosec // MaxBytesReader bounds the entire request body above.
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			writeError(w, 413, "request_too_large", "Размер пакета превышает 64 МиБ")
		} else {
			writeError(w, 400, "invalid_batch", "Некорректный пакет")
		}
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			slog.Error("failed to remove multipart files", "error", err)
		}
	}()
	fileCount := 0
	for _, group := range r.MultipartForm.File {
		fileCount += len(group)
	}
	if fileCount > maxImportFiles {
		writeError(w, 413, "too_many_files", "Пакет может содержать не более 10 файлов")
		return
	}
	user := userFromContext(r)
	mode := r.FormValue("mode")
	if mode == "" {
		mode = "validate_only"
	}
	if mode != "validate_only" && mode != "direct_write" {
		writeError(w, 400, "invalid_mode", "Недопустимый режим импорта")
		return
	}
	if mode == "direct_write" && !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Прямая запись доступна только администратору")
		return
	}
	profile, err := importProfileFromRequest(r)
	if err != nil {
		writeError(w, 400, "invalid_profile", err.Error())
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeError(w, 400, "files_required", "Передайте files")
		return
	}
	batchID, err := s.store.CreateImportBatch(r.Context(), store.CreateImportBatchParams{StartedBy: int32(user.ID), Mode: mode}) //nolint:gosec // User IDs originate from int32 database columns.
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось создать пакет")
		return
	}
	created, validated, skipped, failed := 0, 0, 0, 0
	for _, header := range files {
		var content []byte
		var failureCode, failureMessage string
		file, openErr := header.Open()
		if openErr != nil {
			failureCode, failureMessage = "read_error", "Не удалось открыть файл"
		} else {
			var readErr error
			content, readErr = io.ReadAll(io.LimitReader(file, maxFileSize+1))
			if closeErr := file.Close(); closeErr != nil {
				slog.Error("failed to close import file", "error", closeErr)
			}
			switch {
			case readErr != nil:
				failureCode, failureMessage = "read_error", "Не удалось прочитать файл"
			case len(content) == 0:
				failureCode, failureMessage = "invalid_size", "Файл пуст"
			case int64(len(content)) > maxFileSize:
				failureCode, failureMessage = "invalid_size", "Файл превышает лимит 20 МБ"
			}
		}
		if failureCode != "" {
			if err = s.recordRejectedImportFile(r.Context(), batchID, header.Filename, header.Size, failureCode, failureMessage); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить отчёт об ошибке файла")
				return
			}
			failed++
			continue
		}
		sum := sha256.Sum256(content)
		hash := hex.EncodeToString(sum[:])
		var duplicate bool
		var tx pgx.Tx
		tx, err = s.db.Begin(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось начать импорт файла")
			return
		}
		txStore := s.store.WithTx(tx)
		duplicate, err = txStore.ImportFileExists(r.Context(), store.ImportFileExistsParams{
			ImportBatchID: batchID, Sha256Hash: pgtype.Text{String: hash, Valid: true}, Mode: mode,
		})
		if err != nil {
			rollbackOperation(r.Context(), tx)
			writeError(w, 500, "database_error", "Не удалось проверить файл")
			return
		}
		if duplicate {
			result, marshalErr := json.Marshal(map[string]any{
				"code": "duplicate", "message": "Файл с таким SHA-256 уже импортирован или присутствует в пакете", "sha256_hash": hash,
			})
			if marshalErr != nil {
				rollbackOperation(r.Context(), tx)
				writeError(w, 500, "serialization_error", "Не удалось сформировать отчёт")
				return
			}
			if err = txStore.CreateSkippedImportFile(r.Context(), store.CreateSkippedImportFileParams{
				ImportBatchID: batchID, FileName: header.Filename, FileSizeBytes: int64(len(content)),
				Sha256Hash: pgtype.Text{String: hash, Valid: true}, Content: content, Result: result,
			}); err != nil {
				rollbackOperation(r.Context(), tx)
				writeError(w, 500, "database_error", "Не удалось сохранить отчёт о дубликате")
				return
			}
			if err = tx.Commit(r.Context()); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить отчёт о дубликате")
				return
			}
			skipped++
			continue
		}
		var fileID int64
		fileID, err = txStore.CreateProcessingImportFile(r.Context(), store.CreateProcessingImportFileParams{
			ImportBatchID: batchID, FileName: header.Filename, FileSizeBytes: int64(len(content)),
			Sha256Hash: pgtype.Text{String: hash, Valid: true}, Content: content,
		})
		if err != nil {
			rollbackOperation(r.Context(), tx)
			writeError(w, 500, "database_error", "Не удалось сохранить файл импорта")
			return
		}
		if err = tx.Commit(r.Context()); err != nil {
			writeError(w, 500, "database_error", "Не удалось сохранить файл импорта")
			return
		}
		plan, parseErr := importDocumentData(content, profile)
		if parseErr == nil && len(plan.Cards) == 0 {
			parseErr = fmt.Errorf("в документе нет карточек")
		}
		if parseErr != nil {
			if err = s.recordImportFileError(r.Context(), fileID, "parse_error", parseErr.Error()); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить ошибку разбора")
				return
			}
			failed++
			continue
		}
		cardData := &plan.Cards[0]
		sampleData := importSample{}
		if len(cardData.Samples) > 0 {
			sampleData = cardData.Samples[0]
		}
		referencesCreated := make([]map[string]any, 0, 3)
		resultData := map[string]any{
			"title": cardData.Title, "validated": mode == "validate_only", "profile": plan.Profile,
			"cards": plan.Cards, "issues": plan.Issues, "candidates": plan.Candidates,
		}
		resultData["card"] = *cardData
		resultData["sample"] = sampleData
		nerResult, nerErr := s.extractImportEntities(r, fileID, header.Filename, content, hash)
		if nerErr != nil {
			slog.Warn("import entity extraction unavailable", "import_file_id", fileID, "error", nerErr)
			resultData["entity_extraction"] = map[string]string{
				"status": "unavailable", "warning": "entity_extraction_unavailable",
			}
		} else {
			resultData["entity_extraction"] = nerResult
		}
		if validationErr := validateImportPlan(plan); validationErr != nil {
			resultData["validated"] = false
			resultData["validation_error"] = validationErr.Error()
			if err = s.recordImportFileError(r.Context(), fileID, "validation_error", validationErr.Error(), resultData); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить ошибку проверки")
				return
			}
			failed++
			continue
		}
		if mode == "validate_only" {
			tx, err = s.db.Begin(r.Context())
			if err != nil {
				writeError(w, 500, "database_error", "Не удалось начать проверку файла импорта")
				return
			}
			txStore = s.store.WithTx(tx)
			var result []byte
			result, err = json.Marshal(resultData)
			if err == nil {
				err = txStore.MarkValidatedImportFile(r.Context(), store.MarkValidatedImportFileParams{ID: fileID, Result: result})
			}
		} else {
			tx, err = s.db.Begin(r.Context())
			if err != nil {
				writeError(w, 500, "database_error", "Не удалось начать запись файла импорта")
				return
			}
			txStore = s.store.WithTx(tx)
			if err = txStore.LockImportFileHash(r.Context(), pgtype.Text{String: hash, Valid: true}); err != nil {
				rollbackOperation(r.Context(), tx)
				writeError(w, 500, "database_error", "Не удалось заблокировать файл для записи")
				return
			}
			duplicate, err = txStore.ImportFileExists(r.Context(), store.ImportFileExistsParams{
				ImportBatchID: batchID, Sha256Hash: pgtype.Text{String: hash, Valid: true},
				Mode: mode, ExcludeFileID: fileID,
			})
			if err != nil {
				rollbackOperation(r.Context(), tx)
				writeError(w, 500, "database_error", "Не удалось проверить повтор файла")
				return
			}
			if duplicate {
				resultData["code"] = "duplicate"
				resultData["message"] = "Файл с таким SHA-256 уже импортирован или присутствует в пакете"
				var result []byte
				result, err = json.Marshal(resultData)
				if err == nil {
					err = txStore.MarkSkippedImportFile(r.Context(), store.MarkSkippedImportFileParams{ID: fileID, Result: result})
				}
				if err != nil {
					rollbackOperation(r.Context(), tx)
					writeError(w, 500, "database_error", "Не удалось сохранить отчёт о дубликате")
					return
				}
				if err = tx.Commit(r.Context()); err != nil {
					writeError(w, 500, "database_error", "Не удалось сохранить отчёт о дубликате")
					return
				}
				skipped++
				continue
			}
			cardIDs := make([]int32, 0, len(plan.Cards))
			for cardIndex := range plan.Cards {
				cardData = &plan.Cards[cardIndex]
				hasSample := len(cardData.Samples) > 0
				speciesIDs := make([]int32, len(cardData.Samples))
				var researchTypeID, waterBodyID, organizationID int32
				for index := range cardData.Samples {
					sample := &cardData.Samples[index]
					speciesID, created, fishErr := findOrCreateImportedFish(r.Context(), tx, sample.FishSpecies)
					if fishErr != nil {
						err = fishErr
						break
					}
					speciesIDs[index] = speciesID
					appendImportedReference(&referencesCreated, "fish_species", sample.FishSpecies, speciesID, created)
				}
				if err != nil {
					break
				}
				var created bool
				if cardData.ResearchType == "" {
					err = tx.QueryRow(r.Context(), `SELECT id FROM research_types WHERE code='general'`).Scan(&researchTypeID)
					if err != nil {
						break
					}
				}
				if cardData.ResearchType != "" {
					researchTypeID, created, err = findOrCreateImportedResearchType(r.Context(), tx, cardData.ResearchType)
					if err != nil {
						break
					}
					appendImportedReference(&referencesCreated, "research_types", cardData.ResearchType, researchTypeID, created)
				}
				if cardData.Organization != "" {
					organizationID, created, err = findOrCreateImportedOrganization(r.Context(), tx, cardData.Organization)
					if err != nil {
						break
					}
					cardData.OrganizationID = organizationID
					appendImportedReference(&referencesCreated, "organizations", strings.Join(strings.Fields(cardData.Organization), " "), organizationID, created)
				}
				if cardData.WaterBody != "" {
					waterBodyID, created, err = findOrCreateImportedWaterBody(r.Context(), tx, cardData.WaterBody, cardData.Zone, &referencesCreated)
					if err != nil {
						break
					}
					appendImportedReference(&referencesCreated, "water_bodies", strings.Join(strings.Fields(cardData.WaterBody), " "), waterBodyID, created)
				}
				if waterBodyID == 0 {
					waterBodyID, created, err = findOrCreateImportedWaterBody(r.Context(), tx, "Не указан", "", &referencesCreated)
					if err != nil {
						break
					}
					appendImportedReference(&referencesCreated, "water_bodies", "Не указан", waterBodyID, created)
				}
				resultData["references_created"] = referencesCreated
				cardNumber := cardData.CardNumber
				if cardNumber == "" {
					cardNumber = fmt.Sprintf("IMP-%d-%d-%d", batchID, fileID, cardIndex+1)
				}
				cardID, cardErr := txStore.CreateImportedCard(r.Context(), store.CreateImportedCardParams{
					CardNumber: cardNumber, CreatedBy: int32(user.ID), Title: cardData.Title, ResearchTypeID: researchTypeID, WaterBodyID: waterBodyID, //nolint:gosec // User IDs originate from int32 database columns.
					CatchPeriodText: cardData.CatchPeriodText, CatchDateStart: cardData.CatchDateStart,
					CatchDateEnd: cardData.CatchDateEnd, AnalysisDateStart: cardData.AnalysisDateStart,
					AnalysisDateEnd: cardData.AnalysisDateEnd, ClinicalSummary: cardData.ClinicalSummary, Conclusion: cardData.Conclusion,
				})
				err = cardErr
				if err == nil {
					cardData.ID = cardID
					cardIDs = append(cardIDs, cardID)
					err = txStore.LinkImportedCard(r.Context(), store.LinkImportedCardParams{ImportFileID: fileID, ResearchCardID: cardID, Position: int32(cardIndex + 1)}) //nolint:gosec // Batch size bounds the number of cards.
				}
				if err == nil {
					seenMethods := make(map[string]struct{}, len(cardData.Methods))
					for _, method := range cardData.Methods {
						name := strings.TrimSpace(method.Name)
						key := normalizeImportedReferenceName(name)
						if key == "" {
							continue
						}
						if _, exists := seenMethods[key]; exists {
							continue
						}
						seenMethods[key] = struct{}{}
						methodID, created, methodErr := findOrCreateImportedNamedReference(r.Context(), tx, "research_methods", name)
						if methodErr == nil {
							appendImportedReference(&referencesCreated, "research_methods", name, methodID, created)
							_, methodErr = txStore.CreateCardMethod(r.Context(), store.CreateCardMethodParams{ResearchCardID: cardID, MethodID: methodID, Note: method.Note})
						}
						if methodErr != nil {
							err = methodErr
							break
						}
					}
				}
				if err == nil && hasSample {
					sampleIDs := make([]int32, 0, len(cardData.Samples))
					for index := range cardData.Samples {
						sample := &cardData.Samples[index]
						var examinedCount pgtype.Int4
						if sample.ExaminedCount != nil {
							examinedCount = pgtype.Int4{Int32: *sample.ExaminedCount, Valid: true}
						}
						sampleID, sampleErr := txStore.CreateImportedSample(r.Context(), store.CreateImportedSampleParams{
							ResearchCardID: cardID, FishSpeciesID: speciesIDs[index], FishAge: sample.FishAge,
							ExaminedCount: examinedCount, SampleWeightOrSize: sample.SampleWeightOrSize,
							ParasitesInMusclesAbsent: sample.ParasitesInMusclesAbsent != nil && *sample.ParasitesInMusclesAbsent,
							Note:                     sample.Note,
						})
						if sampleErr != nil {
							err = sampleErr
							break
						}
						sampleIDs = append(sampleIDs, sampleID)
						sample.ID = sampleID
						for measurementIndex := range sample.Measurements {
							measurement := &sample.Measurements[measurementIndex]
							indicatorID, unitID, unitCreated, indicatorCreated, indicatorErr := findOrCreateImportedIndicator(r.Context(), tx, *measurement)
							if indicatorErr != nil {
								err = indicatorErr
								break
							}
							if unitCreated {
								var unitName string
								if err = tx.QueryRow(r.Context(), `SELECT name FROM units WHERE id = $1`, unitID).Scan(&unitName); err != nil {
									break
								}
								appendImportedReference(&referencesCreated, "units", unitName, unitID, true)
							}
							if indicatorCreated {
								var indicatorName string
								if err = tx.QueryRow(r.Context(), `SELECT name FROM indicator_definitions WHERE id = $1`, indicatorID).Scan(&indicatorName); err != nil {
									break
								}
								appendImportedReference(&referencesCreated, "indicator_definitions", indicatorName, indicatorID, true)
							}
							numericValue, numericErr := numericImportValue(measurement.NumericValue)
							if numericErr != nil {
								err = numericErr
								break
							}
							uncertaintyValue, numericErr := numericImportValue(measurement.UncertaintyValue)
							if numericErr != nil {
								err = numericErr
								break
							}
							_, err = txStore.CreateMeasurement(r.Context(), store.CreateMeasurementParams{
								FishSampleID: sampleID, IndicatorID: indicatorID, ValueQualifier: measurement.Qualifier,
								NumericValue: numericValue, UncertaintyValue: uncertaintyValue,
								RawDisplayValue: pgtype.Text{String: measurement.RawDisplayValue, Valid: measurement.RawDisplayValue != ""},
							})
							if err != nil {
								break
							}
						}
						if err != nil {
							break
						}
						for findingIndex := range sample.Findings {
							finding := &sample.Findings[findingIndex]
							parasiteID, created, findingErr := findOrCreateImportedNamedReference(r.Context(), tx, "parasites", finding.Parasite)
							if findingErr != nil {
								err = findingErr
								break
							}
							appendImportedReference(&referencesCreated, "parasites", finding.Parasite, parasiteID, created)
							localizationID := pgtype.Int4{}
							if strings.TrimSpace(finding.Localization) != "" {
								id, created, localizationErr := findOrCreateImportedNamedReference(r.Context(), tx, "organ_localizations", finding.Localization)
								if localizationErr != nil {
									err = localizationErr
									break
								}
								appendImportedReference(&referencesCreated, "organ_localizations", finding.Localization, id, created)
								localizationID = pgtype.Int4{Int32: id, Valid: true}
							}
							extensity, e1 := numericImportValue(finding.ExtensityPercent)
							intensity, e2 := numericImportValue(finding.IntensityMean)
							abundance, e3 := numericImportValue(finding.AbundanceIndex)
							average, e4 := numericImportValue(finding.AverageNumber)
							if numericErr := errors.Join(e1, e2, e3, e4); numericErr != nil {
								err = numericErr
								break
							}
							_, err = txStore.CreateParasitologyFinding(r.Context(), store.CreateParasitologyFindingParams{
								FishSampleID: sampleID, ParasiteID: parasiteID, LocalizationID: localizationID,
								InfectedCount: nullableImportInt(finding.InfectedCount), ExtensityPercent: extensity, IntensityMean: intensity,
								AmplitudeMin: nullableImportInt(finding.AmplitudeMin), AmplitudeMax: nullableImportInt(finding.AmplitudeMax),
								AbundanceIndex: abundance, AverageNumber: average,
							})
							if err != nil {
								break
							}
						}
						if err != nil {
							break
						}
					}
					if err == nil && len(sampleIDs) > 0 && cardIndex == 0 {
						resultData["sample_id"] = sampleIDs[0]
						resultData["sample_ids"] = sampleIDs
					}
				}
				if err != nil {
					break
				}
			}
			if err == nil {
				resultData["cards"] = plan.Cards
				resultData["card"] = plan.Cards[0]
				resultData["card_id"] = cardIDs[0]
				resultData["card_ids"] = cardIDs
				resultData["references_created"] = referencesCreated
				var result []byte
				result, err = json.Marshal(resultData)
				if err == nil {
					single := pgtype.Int4{}
					if len(cardIDs) == 1 {
						single = pgtype.Int4{Int32: cardIDs[0], Valid: true}
					}
					err = txStore.MarkCreatedImportFile(r.Context(), store.MarkCreatedImportFileParams{ID: fileID, ResearchCardID: single, Result: result})
				}
			}
		}
		if err != nil {
			rollbackOperation(r.Context(), tx)
			if mode == "direct_write" {
				for cardIndex := range plan.Cards {
					plan.Cards[cardIndex].ID = 0
					plan.Cards[cardIndex].OrganizationID = 0
					for sampleIndex := range plan.Cards[cardIndex].Samples {
						plan.Cards[cardIndex].Samples[sampleIndex].ID = 0
					}
				}
			}
			for _, key := range []string{"card_id", "card_ids", "sample_id", "sample_ids", "references_created"} {
				delete(resultData, key)
			}
			resultData["cards"] = plan.Cards
			if err = s.recordImportFileError(r.Context(), fileID, "import_error", "Не удалось записать данные файла", resultData); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить ошибку импорта")
				return
			}
			failed++
			continue
		}
		if err = tx.Commit(r.Context()); err != nil {
			writeError(w, 500, "database_error", "Не удалось завершить импорт файла")
			return
		}
		if mode == "validate_only" {
			validated++
		} else {
			created++
		}
	}
	status := "completed"
	if failed > 0 {
		status = "completed_with_errors"
	}
	summary, err := json.Marshal(map[string]int{"created": created, "validated": validated, "skipped": skipped, "error": failed})
	if err != nil {
		writeError(w, 500, "serialization_error", "Не удалось сформировать отчёт")
		return
	}
	if err := s.store.FinishImportBatch(r.Context(), store.FinishImportBatchParams{ID: batchID, Status: status, Summary: summary}); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить пакет импорта")
		return
	}
	if err := s.audit(r.Context(), user.ID, "import", "import_batches", strconv.FormatInt(batchID, 10), map[string]any{"status": status, "mode": mode, "profile": profile.name}); err != nil {
		slog.Error("failed to audit import", "error", err)
	}
	writeJSON(w, 202, map[string]any{"id": batchID, "status": status, "created": created, "validated": validated, "skipped": skipped, "error": failed})
}

func (s *server) recordRejectedImportFile(ctx context.Context, batchID int64, name string, size int64, code, message string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackOperation(ctx, tx)
	queries := s.store.WithTx(tx)
	result, err := json.Marshal(map[string]string{"code": code, "message": message})
	if err != nil {
		return err
	}
	id, err := queries.CreateRejectedImportFile(ctx, store.CreateRejectedImportFileParams{
		ImportBatchID: batchID, FileName: name, FileSizeBytes: size, Result: result,
	})
	if err != nil {
		return err
	}
	if err := queries.CreateFileImportError(ctx, store.CreateFileImportErrorParams{
		ImportFileID: id, ErrorCode: code, Message: message, Details: result,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *server) recordImportFileError(ctx context.Context, fileID int64, code, message string, resultExtras ...map[string]any) error {
	resultData := make(map[string]any)
	if len(resultExtras) > 0 {
		for key, value := range resultExtras[0] {
			resultData[key] = value
		}
	}
	resultData["code"] = code
	resultData["message"] = message
	result, err := json.Marshal(resultData)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	queries := s.store.WithTx(tx)
	if err = queries.MarkImportFileError(ctx, store.MarkImportFileErrorParams{ID: fileID, Result: result}); err != nil {
		rollbackOperation(ctx, tx)
		return err
	}
	if err = queries.CreateImportError(ctx, store.CreateImportErrorParams{
		ImportFileID: fileID, ErrorCode: code, Message: message, Details: result,
	}); err != nil {
		rollbackOperation(ctx, tx)
		return err
	}
	return tx.Commit(ctx)
}

func extractDocxText(content []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", fmt.Errorf("файл не является корректным DOCX")
	}
	for _, file := range reader.File {
		if file.Name != "word/document.xml" {
			continue
		}
		stream, err := file.Open()
		if err != nil {
			return "", fmt.Errorf("не удалось открыть document.xml")
		}
		var text strings.Builder
		decoder := xml.NewDecoder(stream)
		inText := false
		for {
			token, tokenErr := decoder.Token()
			if errors.Is(tokenErr, io.EOF) {
				break
			}
			if tokenErr != nil {
				if closeErr := stream.Close(); closeErr != nil {
					slog.Error("failed to close document stream", "error", closeErr)
				}
				return "", fmt.Errorf("не удалось разобрать document.xml")
			}
			switch value := token.(type) {
			case xml.StartElement:
				inText = value.Name.Local == "t"
			case xml.CharData:
				if inText {
					text.Write([]byte(value))
				}
			case xml.EndElement:
				if value.Name.Local == "p" {
					text.WriteByte('\n')
				}
				inText = false
			}
		}
		if err := stream.Close(); err != nil {
			return "", fmt.Errorf("не удалось закрыть document.xml: %w", err)
		}
		return text.String(), nil
	}
	return "", fmt.Errorf("в DOCX отсутствует word/document.xml")
}

func (s *server) getImport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chiParam(r, "batchID"), 10, 64)
	if err != nil {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	batch, err := s.store.GetImportBatch(r.Context(), id)
	if err != nil || batch.StartedBy != int32(user.ID) && !s.hasRole(r, "admin") { //nolint:gosec // User IDs originate from int32 database columns.
		writeError(w, 404, "not_found", "Импорт не найден")
		return
	}
	files := make([]map[string]any, 0)
	rows, rowsErr := s.store.ListImportFiles(r.Context(), id)
	if rowsErr != nil {
		writeError(w, 500, "database_error", "Не удалось получить отчёт импорта")
		return
	}
	for _, row := range rows {
		file := map[string]any{"id": row.ID, "file_name": row.FileName, "file_size_bytes": row.FileSizeBytes, "sha256_hash": row.Sha256Hash, "status": row.Status, "research_card_id": row.ResearchCardID, "error_count": row.ErrorCount, "result": json.RawMessage(row.Result), "errors": []map[string]any{}}
		errorRows, errorErr := s.store.ListImportErrors(r.Context(), row.ID)
		if errorErr != nil {
			writeError(w, 500, "database_error", "Не удалось получить отчёт импорта")
			return
		}
		errors := make([]map[string]any, 0, len(errorRows))
		for _, errorRow := range errorRows {
			errors = append(errors, map[string]any{"id": errorRow.ID, "code": errorRow.ErrorCode, "message": errorRow.Message, "document_path": errorRow.DocumentPath, "details": json.RawMessage(errorRow.Details)})
		}
		file["errors"] = errors
		files = append(files, file)
	}
	writeJSON(w, 200, map[string]any{"id": id, "status": batch.Status, "mode": batch.Mode, "summary": json.RawMessage(batch.Summary), "files": files})
}

func (s *server) auditList(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if user.Role != "admin" {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	page, pageSize := positiveInt(r.URL.Query().Get("page"), 1), positiveInt(r.URL.Query().Get("page_size"), 50)
	if pageSize > 100 {
		pageSize = 100
	}
	if page-1 > (1<<31-1)/pageSize {
		writeError(w, 400, "invalid_request", "Некорректная страница")
		return
	}
	total, err := s.store.CountAuditLogs(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить аудит")
		return
	}
	lastPage := (int(total) + pageSize - 1) / pageSize
	if lastPage < 1 {
		lastPage = 1
	}
	if page > lastPage {
		page = lastPage
	}
	rows, err := s.store.ListAuditLogs(r.Context(), store.ListAuditLogsParams{Limit: int32Value(pageSize), Offset: int32Value((page - 1) * pageSize)})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить аудит")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		items = append(items, map[string]any{"id": row.ID, "actor_user_id": row.ActorUserID, "actor_name": row.ActorName, "action": row.Action, "entity_name": row.EntityName, "entity_id": row.EntityID, "occurred_at": row.OccurredAt, "correlation_id": row.RequestCorrelationID})
	}
	writeJSON(w, 200, map[string]any{"items": items, "page": page, "page_size": pageSize, "total": int(total)})
}
func (s *server) auditDetail(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	id, err := strconv.ParseInt(chiParam(r, "auditID"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	row, err := s.store.GetAuditLog(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "not_found", "Запись аудита не найдена")
		return
	}
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить запись аудита")
		return
	}
	writeJSON(w, 200, map[string]any{"before": json.RawMessage(row.BeforeJson), "after": json.RawMessage(row.AfterJson)})
}

func (s *server) listBackups(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	entries, err := os.ReadDir(envOr("BACKUP_DIR", "/backups"))
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, 200, map[string]any{"items": []any{}})
		return
	}
	if err != nil {
		writeError(w, 500, "backup_error", "Не удалось получить список резервных копий")
		return
	}
	type backupFile struct {
		File       string    `json:"file"`
		SizeBytes  int64     `json:"size_bytes"`
		ModifiedAt time.Time `json:"modified_at"`
	}
	items := make([]backupFile, 0, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "vniro-") || !strings.HasSuffix(entry.Name(), ".dump") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			writeError(w, 500, "backup_error", "Не удалось получить сведения о резервной копии")
			return
		}
		items = append(items, backupFile{File: entry.Name(), SizeBytes: info.Size(), ModifiedAt: info.ModTime().UTC()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ModifiedAt.After(items[j].ModifiedAt) })
	if len(items) > 7 {
		items = items[:7]
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *server) runBackup(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	bin := envOr("PG_DUMP_BIN", "pg_dump")
	dir := envOr("BACKUP_DIR", "/backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeError(w, 500, "backup_error", "Не удалось подготовить каталог backup")
		return
	}
	file, err := os.CreateTemp(dir, "vniro-"+time.Now().UTC().Format("20060102T150405Z")+"-*.dump")
	if err != nil {
		writeError(w, 500, "backup_error", "Не удалось создать файл backup")
		return
	}
	target := file.Name()
	if err := file.Close(); err != nil {
		if removeErr := os.Remove(target); removeErr != nil {
			slog.Error("failed to remove backup file", "error", removeErr)
		}
		writeError(w, 500, "backup_error", "Не удалось подготовить файл backup")
		return
	}
	name := filepath.Base(target)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, envOr("DATABASE_URL", ""), "--format=custom", "--file", target) //nolint:gosec // The executable is administrator-configured and arguments are not interpreted by a shell.
	if err := cmd.Run(); err != nil {
		if removeErr := os.Remove(target); removeErr != nil {
			slog.Error("failed to remove backup file", "error", removeErr)
		}
		writeError(w, 503, "backup_unavailable", "pg_dump недоступен в API-контейнере; подключите backup job")
		return
	}
	user := userFromContext(r)
	if err := s.audit(r.Context(), user.ID, "backup", "database", name, map[string]any{"path": target}); err != nil {
		slog.Error("failed to audit backup", "error", err)
	}
	writeJSON(w, 202, map[string]string{"status": "completed", "file": name})
}

func rollbackOperation(ctx context.Context, tx pgx.Tx) {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		slog.Error("failed to roll back transaction", "error", err)
	}
}
