package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectImportGoldenDocumentDatabaseValues(t *testing.T) {
	dir := os.Getenv("VNIRO_GOLDEN_DIR")
	if dir == "" {
		t.Skip("VNIRO_GOLDEN_DIR is not set")
	}
	fixtures := []struct {
		name                string
		directWriteSucceeds bool
		expectedFailureCode string
		samples             int
		fish                string
		parasite            string
		measurement         string
		value               float64
		uncertainty         float64
	}{
		{"Протокол исследований.docx", true, "", 5, "Тугун", "Trichodina", "", 0, 0},
		{"Приложение А  Форма 4  1 кв. 2022 г.docx", true, "", 10, "Ряпушка", "Triaenophorus", "0,057+0,019", 0.057, 0.019},
		{"Приложение А.docx", true, "", 16, "окунь пресноводный", "Proteocephalus", "0,066+0,022", 0.066, 0.022},
		{"Приложение 4 кв 2022.docx", false, "validation_error", 16, "плотва", "yticola", "0,13+0,04", 0.13, 0.04},
	}
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(dir, fixture.name))
			if err != nil {
				t.Fatal(err)
			}
			var cardsBefore int
			if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cardsBefore); err != nil {
				t.Fatal(err)
			}
			var requestBody bytes.Buffer
			writer := multipart.NewWriter(&requestBody)
			if err = writer.WriteField("mode", "direct_write"); err != nil {
				t.Fatal(err)
			}
			file, err := writer.CreateFormFile("files", fixture.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = file.Write(content); err != nil {
				t.Fatal(err)
			}
			if err = writer.Close(); err != nil {
				t.Fatal(err)
			}
			request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &requestBody)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", writer.FormDataContentType())
			response, err := client.client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			responseBody, err := io.ReadAll(response.Body)
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("close import response: %v", closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusAccepted {
				t.Fatalf("import: %d %s", response.StatusCode, responseBody)
			}
			var result map[string]any
			if err = json.Unmarshal(responseBody, &result); err != nil {
				t.Fatal(err)
			}
			expectedCreated, expectedErrors := float64(0), float64(1)
			if fixture.directWriteSucceeds {
				expectedCreated, expectedErrors = 1, 0
			}
			if result["created"] != expectedCreated || result["error"] != expectedErrors {
				t.Fatalf("import summary: %s", responseBody)
			}
			if !fixture.directWriteSucceeds {
				var cardsAfter int
				if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cardsAfter); err != nil {
					t.Fatal(err)
				}
				if cardsAfter != cardsBefore {
					t.Fatalf("failed import persisted %d partial cards", cardsAfter-cardsBefore)
				}
				var errorCode string
				var errorDetails []byte
				batchID := responseID(t, responseBody)
				if err = h.pool.QueryRow(context.Background(), `SELECT error.error_code, error.details FROM import_errors error JOIN import_files file ON file.id = error.import_file_id WHERE file.import_batch_id = $1`, batchID).Scan(&errorCode, &errorDetails); err != nil {
					t.Fatal(err)
				}
				if errorCode != fixture.expectedFailureCode {
					t.Fatalf("failure code = %q, want %q", errorCode, fixture.expectedFailureCode)
				}
				if fixture.expectedFailureCode == "validation_error" {
					var details struct {
						Issues []struct {
							Code   string `json:"code"`
							Source struct {
								Table  int `json:"table"`
								Row    int `json:"row"`
								Column int `json:"column"`
							} `json:"source"`
						} `json:"issues"`
					}
					if err = json.Unmarshal(errorDetails, &details); err != nil {
						t.Fatal(err)
					}
					found := false
					for _, issue := range details.Issues {
						if issue.Code == "needs_review" && issue.Source.Table == 1 && issue.Source.Row == 4 && issue.Source.Column == 18 {
							found = true
							break
						}
					}
					if !found {
						t.Fatal("validation error is missing source coordinates for the unresolved parasite value")
					}
				}
				return
			}
			var cardID int32
			if err = h.pool.QueryRow(context.Background(), `SELECT id FROM research_cards ORDER BY id DESC LIMIT 1`).Scan(&cardID); err != nil {
				t.Fatal(err)
			}
			var sampleCount int
			if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples WHERE research_card_id = $1`, cardID).Scan(&sampleCount); err != nil {
				t.Fatal(err)
			}
			if sampleCount != fixture.samples {
				t.Fatalf("persisted samples = %d, want %d", sampleCount, fixture.samples)
			}
			var sampleID int32
			var fish string
			if err = h.pool.QueryRow(context.Background(), `SELECT fs.id, species.common_name FROM fish_samples fs JOIN fish_species species ON species.id = fs.fish_species_id WHERE fs.research_card_id = $1 ORDER BY fs.id LIMIT 1`, cardID).Scan(&sampleID, &fish); err != nil {
				t.Fatal(err)
			}
			if fish != fixture.fish {
				t.Errorf("database fish species = %q, want %q", fish, fixture.fish)
			}
			var parasite string
			if err = h.pool.QueryRow(context.Background(), `SELECT parasite.name FROM parasitology_findings finding JOIN parasites parasite ON parasite.id = finding.parasite_id WHERE finding.fish_sample_id = $1 ORDER BY finding.id LIMIT 1`, sampleID).Scan(&parasite); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.ToLower(parasite), strings.ToLower(fixture.parasite)) {
				t.Errorf("database parasite = %q, want text containing %q", parasite, fixture.parasite)
			}
			if fixture.measurement != "" {
				var raw string
				var value, uncertainty float64
				if err = h.pool.QueryRow(context.Background(), `SELECT measurement.raw_display_value, measurement.numeric_value::float8, measurement.uncertainty_value::float8 FROM indicator_measurements measurement JOIN indicator_definitions indicator ON indicator.id = measurement.indicator_id WHERE measurement.fish_sample_id = $1 AND indicator.code = 'pb'`, sampleID).Scan(&raw, &value, &uncertainty); err != nil {
					t.Fatal(err)
				}
				if raw != fixture.measurement || value != fixture.value || uncertainty != fixture.uncertainty {
					t.Errorf("database Pb = raw %q value %v uncertainty %v, want %q %v %v", raw, value, uncertainty, fixture.measurement, fixture.value, fixture.uncertainty)
				}
			}
		})
	}
}
