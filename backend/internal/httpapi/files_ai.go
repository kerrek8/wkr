package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/vniro/web-mvp/backend/internal/store"
)

const maxFileSize int64 = 20 * 1024 * 1024

var allowedAttachmentTypes = map[string]bool{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
	"application/pdf": true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": true,
	"text/csv":   true,
	"image/jpeg": true,
	"image/png":  true,
}

func (s *server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	cardID, ok := pathID(r)
	if !ok || cardID >= 1<<31 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	if !s.cardEditable(r.Context(), cardID, user) {
		writeError(w, 409, "immutable_card", "Вложение можно добавить только в доступный черновик")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+64*1024)
	//nolint:gosec // MaxBytesReader above bounds the entire multipart request body.
	if err := r.ParseMultipartForm(maxFileSize + 1024); err != nil {
		writeError(w, 400, "invalid_file", "Файл превышает лимит 20 МБ")
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			s.logger.Error("failed to remove upload temporary files", "error", err)
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, 400, "file_required", "Передайте поле file")
		return
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			s.logger.Error("failed to close upload", "error", closeErr)
		}
	}()
	if header.Size < 1 || header.Size > maxFileSize {
		writeError(w, 400, "invalid_file", "Размер файла должен быть от 1 байта до 20 МБ")
		return
	}
	content, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil || int64(len(content)) > maxFileSize {
		writeError(w, 400, "invalid_file", "Файл превышает лимит 20 МБ")
		return
	}
	contentType := header.Header.Get("Content-Type")
	if !allowedAttachmentTypes[contentType] {
		contentType = http.DetectContentType(content)
	}
	if !allowedAttachmentTypes[contentType] {
		writeError(w, 400, "invalid_type", "Тип файла не разрешен")
		return
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	id, err := s.store.CreateAttachment(r.Context(), store.CreateAttachmentParams{
		ResearchCardID: int32Value(cardID),
		FileName:       header.Filename,
		ContentType:    contentType,
		FileSizeBytes:  int64(len(content)),
		Sha256Hash:     hash,
		Content:        content,
		UploadedBy:     int32Value(user.ID),
	})
	if err != nil {
		writeError(w, 400, "attachment_error", "Не удалось сохранить вложение")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "create", "attachments", strconv.FormatInt(id, 10), map[string]any{"research_card_id": cardID, "file_name": header.Filename, "sha256_hash": hash}); auditErr != nil {
		s.logger.Error("failed to record attachment audit", "error", auditErr)
	}
	writeJSON(w, 201, map[string]any{"id": id, "file_name": header.Filename, "content_type": contentType, "file_size_bytes": len(content)})
}

func (s *server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chiParam(r, "attachmentID"), 10, 64)
	if err != nil {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор")
		return
	}
	user := userFromContext(r)
	row, err := s.store.GetVisibleAttachment(r.Context(), store.GetVisibleAttachmentParams{
		ID:           id,
		Role:         user.Role,
		UserID:       int32Value(user.ID),
		DepartmentID: int32Value(user.DepartmentID),
	})
	if err != nil {
		writeError(w, 404, "not_found", "Вложение не найдено")
		return
	}
	name, contentType, content := row.FileName, row.ContentType, row.Content
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", urlEscape(name)))
	w.WriteHeader(200)
	if _, copyErr := io.Copy(w, bytes.NewReader(content)); copyErr != nil {
		s.logger.Error("failed to write attachment", "error", copyErr)
	}
}

func chiParam(r *http.Request, key string) string { return chi.URLParam(r, key) }
func urlEscape(value string) string {
	return strings.NewReplacer("%", "%25", " ", "%20", "\"", "%22", "#", "%23", "?", "%3F").Replace(value)
}
