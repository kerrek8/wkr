package integration

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestXLSXExportRespectsFiltersAndVisibility(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	owner := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
	status, _, body := owner.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries: %d %s", status, body)
	}
	dict := decodeObject(t, body)
	payload := map[string]any{"research_type_id": firstDictionaryID(t, dict, "research_types"), "water_body_id": firstDictionaryID(t, dict, "water_bodies"), "title": "=1+1"}
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/research-cards/", payload)
	if status != http.StatusOK {
		t.Fatalf("create visible card: %d %s", status, body)
	}
	payload["title"] = "Foreign card"
	status, _, body = admin.request(t, http.MethodPost, "/api/v1/research-cards/", payload)
	if status != http.StatusOK {
		t.Fatalf("create foreign card: %d %s", status, body)
	}
	path := "/api/v1/research-cards/export.xlsx?q=" + url.QueryEscape("=1+1") + "&status=draft"
	status, headers, body := owner.request(t, http.MethodGet, path, nil)
	if status != http.StatusOK || headers.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("export: %d content-type=%q", status, headers.Get("Content-Type"))
	}
	book, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := book.Close(); err != nil {
			t.Errorf("close workbook: %v", err)
		}
	}()
	dimension, err := book.GetSheetDimension("Sheet1")
	if err != nil || dimension != "A1:F2" {
		t.Fatalf("incorrect worksheet dimension: %q, %v", dimension, err)
	}
	values, err := book.GetRows("Sheet1")
	if err != nil || len(values) != 2 || len(values[1]) != 6 || values[0][1] != "Название" || values[1][1] != "=1+1" {
		t.Fatalf("unexpected workbook: rows=%v error=%v", values, err)
	}
	formula, err := book.GetCellFormula("Sheet1", "B2")
	if err != nil || formula != "" {
		t.Fatalf("title interpreted as formula: %q, %v", formula, err)
	}
	var count int
	err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE action='export' AND entity_id='xlsx' AND after_json->'filters'->>'q'='=1+1'`).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("XLSX audit: count=%d error=%v", count, err)
	}
	status, _, body = owner.request(t, http.MethodGet, "/api/v1/research-cards/export.xlsx?q=Foreign", nil)
	if status != http.StatusOK {
		t.Fatalf("foreign export: %d", status)
	}
	empty, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	emptyRows, rowsErr := empty.GetRows("Sheet1")
	closeErr := empty.Close()
	if rowsErr != nil || closeErr != nil || len(emptyRows) != 1 {
		t.Fatalf("foreign rows leaked: rows=%v errors=%v,%v", emptyRows, rowsErr, closeErr)
	}
}
