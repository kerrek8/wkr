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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/vniro/web-mvp/backend/internal/store"
)

const docxContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

const (
	maxImportFiles          = 10
	maxImportBodySize int64 = 64 * 1024 * 1024
)

func (s *server) uploadTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+64*1024)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			writeError(w, 413, "request_too_large", "Размер запроса превышает допустимый")
		} else {
			writeError(w, 400, "invalid_file", "Некорректный запрос загрузки")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, 400, "file_required", "Передайте поле file")
		return
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil || len(content) < 1 || int64(len(content)) > maxFileSize {
		writeError(w, 400, "invalid_file", "Размер файла должен быть от 1 байта до 20 МБ")
		return
	}
	if header.Header.Get("Content-Type") != docxContentType {
		writeError(w, 400, "invalid_type", "Шаблон должен быть DOCX")
		return
	}
	templateType := r.FormValue("template_type")
	if strings.TrimSpace(templateType) == "" {
		templateType = "protocol"
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	user := userFromContext(r)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer tx.Rollback(r.Context())
	txStore := s.store.WithTx(tx)
	version, err := txStore.NextTemplateVersion(r.Context(), templateType)
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось определить версию шаблона")
		return
	}
	_ = txStore.DeactivateTemplates(r.Context(), templateType)
	id, err := txStore.CreateTemplate(r.Context(), store.CreateTemplateParams{
		TemplateType: templateType, VersionNumber: version, FileName: header.Filename,
		ContentType: docxContentType, Content: content, Sha256Hash: hash, CreatedBy: int32(user.ID),
	})
	if err != nil {
		writeError(w, 400, "template_error", "Не удалось сохранить шаблон")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить загрузку")
		return
	}
	_ = s.audit(r.Context(), user.ID, "create", "document_templates", strconv.FormatInt(id, 10), nil, map[string]any{"template_type": templateType, "version": version})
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
	user := userFromContext(r)
	if !s.cardVisible(r.Context(), cardID, user) {
		writeError(w, 404, "not_found", "Карточка не найдена")
		return
	}
	templateType := r.URL.Query().Get("template_type")
	if templateType == "" {
		templateType = "protocol"
	}
	template, err := s.store.GetActiveTemplate(r.Context(), templateType)
	if err != nil {
		writeError(w, 409, "template_missing", "Нет активного шаблона для типа документа")
		return
	}
	values, err := s.documentValues(r.Context(), cardID)
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось получить данные карточки")
		return
	}
	content, err := renderDocx(template.Content, values)
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось обработать DOCX-шаблон")
		return
	}
	number := fmt.Sprintf("DOC-%s-%d", time.Now().UTC().Format("20060102"), time.Now().UnixNano()%1000000)
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	metadata, _ := json.Marshal(map[string]any{"template_type": templateType, "card_id": cardID, "generated_at": time.Now().UTC()})
	id, err := s.store.CreateGeneratedDocument(r.Context(), store.CreateGeneratedDocumentParams{
		ResearchCardID: pgtype.Int4{Int32: int32(cardID), Valid: true}, TemplateID: template.ID, DocumentNumber: number,
		ContentType: template.ContentType, Content: content, Sha256Hash: hash, GeneratedBy: int32(user.ID), GenerationMetadata: metadata,
	})
	if err != nil {
		writeError(w, 500, "document_error", "Не удалось сохранить документ")
		return
	}
	_ = s.audit(r.Context(), user.ID, "generate", "generated_documents", strconv.FormatInt(id, 10), nil, map[string]any{"research_card_id": cardID, "template_id": template.ID})
	writeJSON(w, 201, map[string]any{"id": id, "document_number": number, "download_url": "/api/v1/documents/" + strconv.FormatInt(id, 10)})
}

func (s *server) downloadGeneratedDocument(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chiParam(r, "documentID"), 10, 64)
	if err != nil {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	doc, err := s.store.GetGeneratedDocument(r.Context(), store.GetGeneratedDocumentParams{ID: id, Role: user.Role, UserID: int32(user.ID), DepartmentID: int32(user.DepartmentID)})
	if err != nil {
		writeError(w, 404, "not_found", "Документ не найден")
		return
	}
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s.docx", doc.DocumentNumber))
	w.WriteHeader(200)
	_, _ = w.Write(doc.Content)
}

type documentSample struct {
	id          int
	fishSpecies string
	fishCode    string
	fishAge     string
	examined    int
	weight      string
	note        string
	sanitary    string
}

func setDocumentValue(values map[string]string, prefix, key, value string) {
	key = strings.ToLower(strings.TrimSpace(key))
	values[prefix+"."+key] = value
	if prefix == "card" || prefix == "sample" || prefix == "measurement" {
		values[key] = value
	}
}

func (s *server) documentValues(ctx context.Context, cardID int) (map[string]string, error) {
	values := make(map[string]string)
	card, err := s.store.GetDocumentCard(ctx, int32(cardID))
	if err != nil {
		return nil, err
	}
	cardValues := map[string]string{
		"card_number": card.CardNumber, "title": card.Title, "catch_period_text": card.CatchPeriodText,
		"catch_date_start": card.CatchDateStart, "catch_date_end": card.CatchDateEnd,
		"analysis_date_start": card.AnalysisDateStart, "analysis_date_end": card.AnalysisDateEnd,
		"conclusion": card.Conclusion, "research_type": card.ResearchType, "water_body": card.WaterBody, "status": card.Status,
	}
	for key, value := range cardValues {
		setDocumentValue(values, "card", key, value)
	}
	samples, err := s.store.ListDocumentSamples(ctx, int32(cardID))
	if err != nil {
		return nil, err
	}
	for sampleIndex, row := range samples {
		sample := documentSample{id: int(row.ID), fishSpecies: row.FishSpecies, fishCode: row.FishCode, fishAge: row.FishAge, examined: int(row.ExaminedCount), weight: row.Weight, note: row.Note, sanitary: row.Sanitary}
		prefix := fmt.Sprintf("samples.%d", sampleIndex)
		fields := map[string]string{"id": strconv.Itoa(sample.id), "fish_species": sample.fishSpecies, "fish_species_code": sample.fishCode, "fish_age": sample.fishAge, "examined_count": strconv.Itoa(sample.examined), "sample_weight_or_size": sample.weight, "note": sample.note, "sanitary_status": sample.sanitary}
		for key, value := range fields {
			setDocumentValue(values, prefix, key, value)
		}
		if sampleIndex == 0 {
			for key, value := range fields {
				setDocumentValue(values, "sample", key, value)
			}
		}
		measurements, err := s.store.ListDocumentMeasurements(ctx, int32(sample.id))
		if err != nil {
			return nil, err
		}
		for measurementIndex, row := range measurements {
			value := row.RawDisplayValue
			if value == "" {
				value = row.NumericValue
			}
			if value == "" {
				value = row.TextValue
			}
			if value == "" {
				value = row.BooleanValue
			}
			measurement := map[string]string{"id": strconv.Itoa(int(row.ID)), "indicator_code": row.Code, "indicator": row.Name, "value_qualifier": row.Qualifier, "numeric_value": row.NumericValue, "text_value": row.TextValue, "boolean_value": row.BooleanValue, "raw_display_value": row.RawDisplayValue, "value": value}
			measurementPrefix := fmt.Sprintf("measurements.%d", measurementIndex)
			for key, item := range measurement {
				setDocumentValue(values, measurementPrefix, key, item)
			}
			if measurementIndex == 0 {
				for key, item := range measurement {
					setDocumentValue(values, "measurement", key, item)
				}
			}
			if row.Code != "" {
				setDocumentValue(values, "measurement", row.Code, value)
				setDocumentValue(values, "measurements.0", row.Code, value)
			}
		}
	}
	return values, nil
}

func renderDocx(content []byte, values map[string]string) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for _, file := range reader.File {
		header := file.FileHeader
		header.CRC32 = 0
		header.CompressedSize = 0
		header.CompressedSize64 = 0
		header.UncompressedSize = 0
		header.UncompressedSize64 = 0
		part, err := writer.CreateHeader(&header)
		if err != nil {
			_ = writer.Close()
			return nil, err
		}
		stream, err := file.Open()
		if err != nil {
			_ = writer.Close()
			return nil, err
		}
		data, readErr := io.ReadAll(stream)
		_ = stream.Close()
		if readErr != nil {
			_ = writer.Close()
			return nil, readErr
		}
		if strings.HasPrefix(file.Name, "word/") && strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			data = replaceDocxPlaceholders(data, values)
		}
		if _, err := part.Write(data); err != nil {
			_ = writer.Close()
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func replaceDocxPlaceholders(data []byte, values map[string]string) []byte {
	text := string(data)
	var output strings.Builder
	output.Grow(len(text))
	for pos := 0; pos < len(text); {
		opener, closer := "", ""
		switch {
		case strings.HasPrefix(text[pos:], "{{"):
			opener, closer = "{{", "}}"
		case strings.HasPrefix(text[pos:], "${"):
			opener, closer = "${", "}"
		case strings.HasPrefix(text[pos:], "<<"):
			opener, closer = "<<", ">>"
		}
		if opener == "" {
			output.WriteByte(text[pos])
			pos++
			continue
		}
		end := strings.Index(text[pos+len(opener):], closer)
		if end < 0 {
			output.WriteString(text[pos:])
			break
		}
		end += pos + len(opener)
		key := strings.ToLower(strings.TrimSpace(text[pos+len(opener) : end]))
		value, found := values[key]
		if !found {
			output.WriteString(text[pos : end+len(closer)])
		} else {
			output.WriteString(xmlEscape(value))
		}
		pos = end + len(closer)
	}
	return []byte(output.String())
}

func xmlEscape(value string) string {
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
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

func importDocumentData(content []byte, profile importProfile) (map[string]string, error) {
	text, err := extractDocxText(content)
	if err != nil {
		return nil, err
	}
	title := strings.Join(strings.Fields(text), " ")
	if title == "" {
		return nil, fmt.Errorf("в DOCX не найден текст карточки")
	}
	fields := extractImportFields(text)
	data := map[string]string{"title": title, "card.title": title}
	keys := []string{
		"card_number", "catch_period_text", "catch_date_start", "catch_date_end",
		"analysis_date_start", "analysis_date_end", "conclusion",
		"sample.fish_species", "sample.fish_age", "sample.examined_count",
		"sample.sample_weight_or_size", "sample.note", "measurement.indicator_code",
		"measurement.numeric_value", "measurement.text_value", "measurement.raw_display_value",
	}
	for _, key := range keys {
		value := resolveImportValue(key, title, fields, profile)
		if value != "" {
			data[key] = value
		}
	}
	return data, nil
}

func (s *server) createImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBodySize)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			writeError(w, 413, "request_too_large", "Размер пакета превышает 64 МиБ")
		} else {
			writeError(w, 400, "invalid_batch", "Некорректный пакет")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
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
	batchID, err := s.store.CreateImportBatch(r.Context(), store.CreateImportBatchParams{StartedBy: int32(user.ID), Mode: mode})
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
			_ = file.Close()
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
			if err := s.recordRejectedImportFile(r.Context(), batchID, header.Filename, header.Size, failureCode, failureMessage); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить отчёт об ошибке файла")
				return
			}
			failed++
			continue
		}
		sum := sha256.Sum256(content)
		hash := hex.EncodeToString(sum[:])
		duplicate, err := s.store.ImportFileExists(r.Context(), store.ImportFileExistsParams{ImportBatchID: batchID, Sha256Hash: pgtype.Text{String: hash, Valid: true}})
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось проверить файл")
			return
		}
		if duplicate {
			result, _ := json.Marshal(map[string]any{"code": "duplicate", "message": "Файл с таким SHA-256 уже есть в пакете", "sha256_hash": hash})
			if err := s.store.CreateSkippedImportFile(r.Context(), store.CreateSkippedImportFileParams{ImportBatchID: batchID, FileName: header.Filename, FileSizeBytes: int64(len(content)), Sha256Hash: pgtype.Text{String: hash, Valid: true}, Content: content, Result: result}); err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить отчёт о дубликате")
				return
			}
			skipped++
			continue
		}
		tx, err := s.db.Begin(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось начать импорт файла")
			return
		}
		txStore := s.store.WithTx(tx)
		fileID, err := txStore.CreateProcessingImportFile(r.Context(), store.CreateProcessingImportFileParams{ImportBatchID: batchID, FileName: header.Filename, FileSizeBytes: int64(len(content)), Sha256Hash: pgtype.Text{String: hash, Valid: true}, Content: content})
		if err != nil {
			_ = tx.Rollback(r.Context())
			writeError(w, 500, "database_error", "Не удалось сохранить файл импорта")
			return
		}
		data, parseErr := importDocumentData(content, profile)
		if parseErr != nil {
			result, _ := json.Marshal(map[string]string{"code": "parse_error", "message": parseErr.Error()})
			err = txStore.MarkImportFileError(r.Context(), store.MarkImportFileErrorParams{ID: fileID, Result: result})
			if err == nil {
				err = txStore.CreateImportError(r.Context(), store.CreateImportErrorParams{ImportFileID: fileID, ErrorCode: "parse_error", Message: parseErr.Error(), Details: result})
			}
			if err == nil {
				err = tx.Commit(r.Context())
			} else {
				_ = tx.Rollback(r.Context())
			}
			if err != nil {
				writeError(w, 500, "database_error", "Не удалось сохранить ошибку разбора")
				return
			}
			failed++
			continue
		}
		resultData := map[string]any{"title": data["title"], "validated": mode == "validate_only", "profile": profile.name}
		resultData["card"] = map[string]string{"card_number": data["card_number"], "catch_period_text": data["catch_period_text"], "conclusion": data["conclusion"]}
		resultData["sample"] = map[string]string{"fish_species": data["sample.fish_species"], "fish_age": data["sample.fish_age"], "examined_count": data["sample.examined_count"], "sample_weight_or_size": data["sample.sample_weight_or_size"], "note": data["sample.note"]}
		if mode == "validate_only" {
			result, _ := json.Marshal(resultData)
			err = txStore.MarkValidatedImportFile(r.Context(), store.MarkValidatedImportFileParams{ID: fileID, Result: result})
		} else {
			hasSample := data["sample.fish_species"] != "" || data["sample.fish_age"] != "" || data["sample.examined_count"] != "" || data["sample.sample_weight_or_size"] != "" || data["sample.note"] != ""
			var speciesID int32
			var examined int64
			var validationErr error
			if hasSample {
				speciesID, err = txStore.FindFishSpecies(r.Context(), data["sample.fish_species"])
				if errors.Is(err, pgx.ErrNoRows) {
					validationErr = fmt.Errorf("неизвестный вид рыбы: %s", data["sample.fish_species"])
				} else if err != nil {
					_ = tx.Rollback(r.Context())
					writeError(w, 500, "database_error", "Не удалось проверить вид рыбы")
					return
				}
				if data["sample.examined_count"] != "" {
					examined, err = strconv.ParseInt(data["sample.examined_count"], 10, 32)
					if err != nil || examined < 0 {
						validationErr = fmt.Errorf("некорректное количество исследованных рыб: %s", data["sample.examined_count"])
					}
				}
			}
			if validationErr != nil {
				result, _ := json.Marshal(map[string]string{"code": "validation_error", "message": validationErr.Error()})
				if err = txStore.MarkImportFileError(r.Context(), store.MarkImportFileErrorParams{ID: fileID, Result: result}); err == nil {
					err = txStore.CreateImportError(r.Context(), store.CreateImportErrorParams{ImportFileID: fileID, ErrorCode: "validation_error", Message: validationErr.Error(), Details: result})
				}
				if err == nil {
					err = tx.Commit(r.Context())
				} else {
					_ = tx.Rollback(r.Context())
				}
				if err != nil {
					writeError(w, 500, "database_error", "Не удалось сохранить ошибку проверки")
					return
				}
				failed++
				continue
			}
			cardTitle := data["card.title"]
			if cardTitle == "" {
				cardTitle = data["title"]
			}
			cardNumber := data["card_number"]
			if cardNumber == "" {
				cardNumber = fmt.Sprintf("IMP-%d-%d", batchID, time.Now().UnixNano()%1000000)
			}
			cardID, cardErr := txStore.CreateImportedCard(r.Context(), store.CreateImportedCardParams{
				CardNumber: cardNumber, CreatedBy: int32(user.ID), Title: cardTitle,
				Column4: data["catch_period_text"], Column5: data["catch_date_start"], Column6: data["catch_date_end"],
				Column7: data["analysis_date_start"], Column8: data["analysis_date_end"], Column9: data["conclusion"],
			})
			err = cardErr
			if err == nil && hasSample {
				sampleID, sampleErr := txStore.CreateImportedSample(r.Context(), store.CreateImportedSampleParams{ResearchCardID: cardID, FishSpeciesID: speciesID, Column3: data["sample.fish_age"], ExaminedCount: int32(examined), Column5: data["sample.sample_weight_or_size"], Column6: data["sample.note"]})
				err = sampleErr
				resultData["sample_id"] = sampleID
			}
			if err == nil {
				resultData["card_id"] = cardID
				result, _ := json.Marshal(resultData)
				err = txStore.MarkCreatedImportFile(r.Context(), store.MarkCreatedImportFileParams{ID: fileID, ResearchCardID: pgtype.Int4{Int32: cardID, Valid: true}, Result: result})
			}
		}
		if err != nil {
			_ = tx.Rollback(r.Context())
			if err := s.recordRejectedImportFile(r.Context(), batchID, header.Filename, header.Size, "import_error", "Не удалось записать данные файла"); err != nil {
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
	summary, _ := json.Marshal(map[string]int{"created": created, "validated": validated, "skipped": skipped, "error": failed})
	if err := s.store.FinishImportBatch(r.Context(), store.FinishImportBatchParams{ID: batchID, Status: status, Summary: summary}); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить пакет импорта")
		return
	}
	_ = s.audit(r.Context(), user.ID, "import", "import_batches", strconv.FormatInt(batchID, 10), nil, map[string]any{"status": status, "mode": mode, "profile": profile.name})
	writeJSON(w, 202, map[string]any{"id": batchID, "status": status, "created": created, "validated": validated, "skipped": skipped, "error": failed})
}

func (s *server) recordRejectedImportFile(ctx context.Context, batchID int64, name string, size int64, code, message string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	queries := s.store.WithTx(tx)
	result, _ := json.Marshal(map[string]string{"code": code, "message": message})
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
			if tokenErr == io.EOF {
				break
			}
			if tokenErr != nil {
				_ = stream.Close()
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
		_ = stream.Close()
		return text.String(), nil
	}
	return "", fmt.Errorf("в DOCX отсутствует word/document.xml")
}

func extractDocxTitle(content []byte) (string, error) {
	text, err := extractDocxText(content)
	if err != nil {
		return "", err
	}
	title := strings.Join(strings.Fields(text), " ")
	if title == "" {
		return "", fmt.Errorf("в DOCX не найден текст карточки")
	}
	runes := []rune(title)
	if len(runes) > 300 {
		title = string(runes[:300])
	}
	return title, nil
}

func (s *server) getImport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chiParam(r, "batchID"), 10, 64)
	if err != nil {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	batch, err := s.store.GetImportBatch(r.Context(), id)
	if err != nil || batch.StartedBy != int32(user.ID) && !s.hasRole(r, "admin") {
		writeError(w, 404, "not_found", "Импорт не найден")
		return
	}
	files := make([]map[string]any, 0)
	rows, rowsErr := s.store.ListImportFiles(r.Context(), id)
	if rowsErr == nil {
		for _, row := range rows {
			file := map[string]any{"id": row.ID, "file_name": row.FileName, "file_size_bytes": row.FileSizeBytes, "sha256_hash": row.Sha256Hash, "status": row.Status, "research_card_id": row.ResearchCardID, "error_count": row.ErrorCount, "result": json.RawMessage(row.Result), "errors": []map[string]any{}}
			errorRows, errorErr := s.store.ListImportErrors(r.Context(), row.ID)
			if errorErr == nil {
				errors := make([]map[string]any, 0, len(errorRows))
				for _, errorRow := range errorRows {
					errors = append(errors, map[string]any{"id": errorRow.ID, "code": errorRow.ErrorCode, "message": errorRow.Message, "document_path": errorRow.DocumentPath, "details": json.RawMessage(errorRow.Details)})
				}
				file["errors"] = errors
			}
			files = append(files, file)
		}
	}
	writeJSON(w, 200, map[string]any{"id": id, "status": batch.Status, "mode": batch.Mode, "summary": json.RawMessage(batch.Summary), "files": files})
}

func (s *server) auditList(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if user.Role != "admin" && user.Role != "lab_manager" {
		writeError(w, 403, "forbidden", "Недостаточно прав")
		return
	}
	rows, err := s.store.ListAuditLogs(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить аудит")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{"id": row.ID, "actor_user_id": row.ActorUserID, "action": row.Action, "entity_name": row.EntityName, "entity_id": row.EntityID, "occurred_at": row.OccurredAt, "correlation_id": row.RequestCorrelationID})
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
	if err := os.MkdirAll(dir, 0700); err != nil {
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
		_ = os.Remove(target)
		writeError(w, 500, "backup_error", "Не удалось подготовить файл backup")
		return
	}
	name := filepath.Base(target)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, envOr("DATABASE_URL", ""), "--format=custom", "--file", target)
	if err := cmd.Run(); err != nil {
		_ = os.Remove(target)
		writeError(w, 503, "backup_unavailable", "pg_dump недоступен в API-контейнере; подключите backup job")
		return
	}
	user := userFromContext(r)
	_ = s.audit(r.Context(), user.ID, "backup", "database", name, nil, map[string]any{"path": target})
	writeJSON(w, 202, map[string]string{"status": "completed", "file": name})
}
