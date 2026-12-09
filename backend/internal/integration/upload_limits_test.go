package integration

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestImportBatchLimits(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
	send := func(count, size int) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for i := range count {
			part, err := writer.CreateFormFile("files", fmt.Sprintf("%d.docx", i))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(bytes.Repeat([]byte{'x'}, size)); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		resp, err := client.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		response, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, response
	}
	status, body := send(11, 1)
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("11 files: %d %s", status, body)
	}
	status, body = send(1, 64*1024*1024+1)
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized batch: %d %s", status, body)
	}
	var batches int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_batches`).Scan(&batches); err != nil || batches != 0 {
		t.Fatalf("rejected batches=%d error=%v", batches, err)
	}
	status, body = send(10, 1)
	if status != http.StatusAccepted {
		t.Fatalf("10 files: %d %s", status, body)
	}
}

func TestTemplateRequestSizeLimit(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "large.docx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(bytes.Repeat([]byte{'x'}, 20*1024*1024+64*1024)); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/templates", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	response, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("template request: %d %s", resp.StatusCode, response)
	}
}
