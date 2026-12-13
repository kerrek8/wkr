package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	importNERPipelineVersion = "import-entity-ner-v1"
	importNERMIMEType        = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	importNERMaxEntities     = 2048
)

// ImportEntityResult is the validated response from the internal import NER service.
type ImportEntityResult struct {
	Status          string                 `json:"status"`
	PipelineVersion string                 `json:"pipeline_version"`
	Model           string                 `json:"model"`
	NERModel        string                 `json:"ner_model"`
	FileName        string                 `json:"file_name"`
	MIMEType        string                 `json:"mime_type"`
	SHA256          string                 `json:"sha256"`
	ImportFileID    int64                  `json:"import_file_id"`
	Entities        []ImportEntity         `json:"entities"`
	Warnings        []string               `json:"warnings"`
	Provenance      ImportEntityProvenance `json:"provenance"`
}

// ImportEntity is an entity span in the extracted document text.
type ImportEntity struct {
	Type            string `json:"type"`
	Value           string `json:"value"`
	NormalizedValue string `json:"normalized_value"`
	Start           int64  `json:"start"`
	End             int64  `json:"end"`
}

// ImportEntityProvenance identifies the uploaded import file used for NER.
type ImportEntityProvenance struct {
	ImportFileID int64  `json:"import_file_id"`
	SHA256       string `json:"sha256"`
	FileName     string `json:"file_name"`
	MIMEType     string `json:"mime_type"`
	ChunkCount   int64  `json:"chunk_count"`
	EntityCount  int64  `json:"entity_count"`
}

func (s *server) extractImportEntities(r *http.Request, importFileID int64, fileName string, content []byte, sha256 string) (ImportEntityResult, error) {
	var result ImportEntityResult
	if importFileID <= 0 || len(content) == 0 || int64(len(content)) > maxFileSize || len(sha256) != 64 || strings.ToLower(path.Ext(fileName)) != ".docx" {
		return result, invalidAI()
	}

	fileName = path.Base(strings.ReplaceAll(fileName, "\\", "/"))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("import_file_id", strconv.FormatInt(importFileID, 10)); err != nil {
		return result, fmt.Errorf("write import NER file id: %w", err)
	}
	if err := writer.WriteField("sha256", sha256); err != nil {
		return result, fmt.Errorf("write import NER content hash: %w", err)
	}
	disposition := mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": fileName})
	if disposition == "" {
		return result, invalidAI()
	}
	fileHeader := make(textproto.MIMEHeader)
	fileHeader.Set("Content-Disposition", disposition)
	fileHeader.Set("Content-Type", importNERMIMEType)
	filePart, err := writer.CreatePart(fileHeader)
	if err != nil {
		return result, fmt.Errorf("create import NER file part: %w", err)
	}
	if _, copyErr := io.Copy(filePart, bytes.NewReader(content)); copyErr != nil {
		return result, fmt.Errorf("write import NER file part: %w", copyErr)
	}
	if err = writer.Close(); err != nil {
		return result, fmt.Errorf("close import NER multipart body: %w", err)
	}

	response, err := s.aiCall(r, "/v1/import-entities", writer.FormDataContentType(), &body)
	if err != nil {
		return result, err
	}
	if validationErr := validateAIResult(response, importNERPipelineVersion); validationErr != nil {
		return result, validationErr
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return result, invalidAI()
	}
	if err := json.Unmarshal(encoded, &result); err != nil {
		return result, invalidAI()
	}
	if !validImportNERResult(result, importFileID, fileName, sha256) {
		return ImportEntityResult{}, invalidAI()
	}
	return result, nil
}

func validImportNERResult(result ImportEntityResult, importFileID int64, fileName, sha256 string) bool {
	if result.PipelineVersion != importNERPipelineVersion ||
		(result.Status != "succeeded" && result.Status != "partial") ||
		!validNERModel(result.Model) || !validNERModel(result.NERModel) ||
		result.FileName != fileName || result.MIMEType != importNERMIMEType ||
		!strings.EqualFold(result.SHA256, sha256) || result.ImportFileID != importFileID ||
		result.Entities == nil || len(result.Entities) > importNERMaxEntities || result.Warnings == nil {
		return false
	}
	if result.Provenance.ImportFileID != importFileID ||
		!strings.EqualFold(result.Provenance.SHA256, sha256) ||
		result.Provenance.FileName != fileName || result.Provenance.MIMEType != importNERMIMEType ||
		result.Provenance.ChunkCount < 0 || result.Provenance.EntityCount != int64(len(result.Entities)) {
		return false
	}
	partialWarning := false
	for _, entity := range result.Entities {
		if !validImportNEREntity(entity) {
			return false
		}
	}
	for _, warning := range result.Warnings {
		if strings.TrimSpace(warning) == "" || utf8.RuneCountInString(warning) > 160 {
			return false
		}
		if warning == "entity_limit_reached" || warning == "chunk_limit_reached" {
			partialWarning = true
		}
	}
	return (result.Status == "partial") == partialWarning
}

func validNERModel(model string) bool {
	return strings.TrimSpace(model) != "" && utf8.RuneCountInString(model) <= 150
}

func validImportNEREntity(entity ImportEntity) bool {
	if entity.Start < 0 || entity.End <= entity.Start ||
		strings.TrimSpace(entity.Value) == "" || strings.TrimSpace(entity.NormalizedValue) == "" ||
		utf8.RuneCountInString(entity.Value) > 600 || utf8.RuneCountInString(entity.NormalizedValue) > 600 {
		return false
	}
	switch entity.Type {
	case "PER", "ORG", "LOC", "MISC":
		return true
	default:
		return false
	}
}
