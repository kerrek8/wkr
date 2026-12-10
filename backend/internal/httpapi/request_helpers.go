package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

const maxFileSize int64 = 20 * 1024 * 1024

func chiParam(r *http.Request, key string) string { return chi.URLParam(r, key) }
