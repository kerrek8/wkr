package integration

import (
	"bytes"
	"context"
	"fmt"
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
		name          string
		samples       int
		findings      int
		measurements  int
		methods       int
		firstFish     string
		firstParasite string
		pbRaw         string
		pbValue       float64
		pbUncertainty float64
	}{
		{"Приложение А.docx", 16, 16, 160, 0, "окунь пресноводный", "Proteocephalus", "0,066+0,022", 0.066, 0.022},
		{"Протокол исследований.docx", 5, 3, 0, 2, "Тугун", "Trichodina", "", 0, 0},
		{"Приложение А  Форма 4  1 кв. 2022 г.docx", 10, 19, 100, 0, "Ряпушка", "Triaenophorus", "0,057+0,019", 0.057, 0.019},
		{"Приложение 4 кв 2022.docx", 16, 26, 160, 0, "плотва", "yticola", "0,13+\n0,04", 0.13, 0.04},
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
			validatedID := uploadGoldenImport(t, client, server.URL, fixture.name, content, "validate_only")
			validatedFiles := getGoldenImportFiles(t, client, validatedID)
			assertGoldenReport(t, validatedFiles, fixture, "validated")
			validationFileID, ok := validatedFiles[0]["id"].(float64)
			if !ok {
				t.Fatalf("validated report file has no id: %s", mustJSON(validatedFiles[0]))
			}
			var cards, samples int
			if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_file_cards WHERE import_file_id = $1`, int64(validationFileID)).Scan(&cards); err != nil {
				t.Fatal(err)
			}
			if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples WHERE research_card_id IN (SELECT research_card_id FROM import_file_cards WHERE import_file_id = $1)`, int64(validationFileID)).Scan(&samples); err != nil {
				t.Fatal(err)
			}
			if cards != 0 || samples != 0 {
				t.Fatalf("validate_only persisted %d cards and %d samples", cards, samples)
			}

			batchID := uploadGoldenImport(t, client, server.URL, fixture.name, content, "direct_write")
			files := getGoldenImportFiles(t, client, batchID)
			file := assertGoldenReport(t, files, fixture, "created")
			fileID, ok := file["id"].(float64)
			if !ok {
				t.Fatalf("created report file has no id: %s", mustJSON(file))
			}
			assertGoldenDatabase(t, h, int64(fileID), fixture)
			if fixture.name == "Приложение А.docx" {
				assertGoldenAppendixReferences(t, h, int64(fileID), file)
			}
		})
	}
}

func uploadGoldenImport(t *testing.T, client *apiClient, serverURL, name string, content []byte, mode string) int {
	t.Helper()
	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)
	if err := writer.WriteField("mode", mode); err != nil {
		t.Fatal(err)
	}
	file, createErr := writer.CreateFormFile("files", name)
	if createErr != nil {
		t.Fatal(createErr)
	}
	if _, writeErr := file.Write(content); writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr := writer.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, serverURL+"/api/v1/imports", &requestBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := client.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close import response: %v", closeErr)
		}
	}()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("%s import: %d %s", mode, response.StatusCode, responseBody)
	}
	result := decodeObject(t, responseBody)
	wantCreated, wantValidated, wantErrors := float64(0), float64(1), float64(0)
	if mode == "direct_write" {
		wantCreated, wantValidated = 1, 0
	}
	if result["created"] != wantCreated || result["validated"] != wantValidated || result["error"] != wantErrors {
		t.Fatalf("%s summary: %s", mode, responseBody)
	}
	return responseID(t, responseBody)
}

func getGoldenImportFiles(t *testing.T, client *apiClient, batchID int) []map[string]any {
	t.Helper()
	status, _, body := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", batchID), nil)
	if status != http.StatusOK {
		t.Fatalf("import report: %d %s", status, body)
	}
	files := aiObjects(t, decodeObject(t, body), "files")
	if len(files) != 1 {
		t.Fatalf("report contains %d files, want one: %s", len(files), body)
	}
	return files
}

func assertGoldenReport(t *testing.T, files []map[string]any, fixture struct {
	name          string
	samples       int
	findings      int
	measurements  int
	methods       int
	firstFish     string
	firstParasite string
	pbRaw         string
	pbValue       float64
	pbUncertainty float64
}, wantStatus string) map[string]any {
	t.Helper()
	file := files[0]
	if file["file_name"] != fixture.name || file["status"] != wantStatus {
		t.Fatalf("file report name/status = %v/%v, want %s/%s", file["file_name"], file["status"], fixture.name, wantStatus)
	}
	result, resultOK := file["result"].(map[string]any)
	if !resultOK {
		t.Fatalf("file report lacks result object: %s", mustJSON(file))
	}
	cards, cardsOK := result["cards"].([]any)
	if !cardsOK || len(cards) == 0 {
		t.Fatalf("report lacks parsed cards: %s", mustJSON(result))
	}
	sampleCount, findingCount, measurementCount := 0, 0, 0
	for _, rawCard := range cards {
		card, cardOK := rawCard.(map[string]any)
		if !cardOK {
			t.Fatalf("invalid card report: %s", mustJSON(rawCard))
		}
		samples, samplesOK := card["samples"].([]any)
		if !samplesOK {
			t.Fatalf("card report lacks samples: %s", mustJSON(card))
		}
		sampleCount += len(samples)
		for _, rawSample := range samples {
			sample, sampleOK := rawSample.(map[string]any)
			if !sampleOK {
				t.Fatalf("invalid sample report: %s", mustJSON(rawSample))
			}
			if findings, findingsOK := sample["findings"].([]any); findingsOK {
				findingCount += len(findings)
			}
			if measurements, measurementsOK := sample["measurements"].([]any); measurementsOK {
				measurementCount += len(measurements)
			}
		}
	}
	if sampleCount != fixture.samples || findingCount != fixture.findings || measurementCount != fixture.measurements {
		t.Fatalf("reported counts: samples=%d findings=%d measurements=%d; want %d/%d/%d", sampleCount, findingCount, measurementCount, fixture.samples, fixture.findings, fixture.measurements)
	}
	firstCard, firstCardOK := cards[0].(map[string]any)
	if !firstCardOK {
		t.Fatalf("invalid first card report: %s", mustJSON(cards[0]))
	}
	firstSamples, firstSamplesOK := firstCard["samples"].([]any)
	if !firstSamplesOK || len(firstSamples) == 0 {
		t.Fatalf("first card report lacks samples: %s", mustJSON(firstCard))
	}
	firstSample, firstSampleOK := firstSamples[0].(map[string]any)
	if !firstSampleOK {
		t.Fatalf("invalid first sample report: %s", mustJSON(firstSamples[0]))
	}
	if fish, _ := firstSample["fish_species"].(string); !strings.EqualFold(strings.TrimSpace(fish), strings.TrimSpace(fixture.firstFish)) {
		t.Errorf("reported first fish = %q, want %q", fish, fixture.firstFish)
	}
	return file
}

func assertGoldenDatabase(t *testing.T, h *integrationHarness, fileID int64, fixture struct {
	name          string
	samples       int
	findings      int
	measurements  int
	methods       int
	firstFish     string
	firstParasite string
	pbRaw         string
	pbValue       float64
	pbUncertainty float64
}) {
	t.Helper()
	ctx := context.Background()
	var cardCount, sampleCount, findingCount, measurementCount, methodCount int
	err := h.pool.QueryRow(ctx, `
SELECT count(DISTINCT card.id), count(DISTINCT sample.id),
       count(DISTINCT finding.id), count(DISTINCT measurement.id),
       count(DISTINCT card_method.id)
FROM import_file_cards file_card
JOIN research_cards card ON card.id = file_card.research_card_id
LEFT JOIN fish_samples sample ON sample.research_card_id = card.id
LEFT JOIN parasitology_findings finding ON finding.fish_sample_id = sample.id
LEFT JOIN indicator_measurements measurement ON measurement.fish_sample_id = sample.id
LEFT JOIN research_card_methods card_method ON card_method.research_card_id = card.id
WHERE file_card.import_file_id = $1`, fileID).Scan(&cardCount, &sampleCount, &findingCount, &measurementCount, &methodCount)
	if err != nil {
		t.Fatal(err)
	}
	if cardCount == 0 || sampleCount != fixture.samples || findingCount != fixture.findings ||
		measurementCount != fixture.measurements || methodCount != fixture.methods {
		t.Fatalf("database linked counts: cards=%d samples=%d findings=%d measurements=%d methods=%d; want cards>0 and %d/%d/%d/%d",
			cardCount, sampleCount, findingCount, measurementCount, methodCount,
			fixture.samples, fixture.findings, fixture.measurements, fixture.methods)
	}
	var fish string
	err = h.pool.QueryRow(ctx, `
SELECT species.common_name
FROM import_file_cards file_card
JOIN fish_samples sample ON sample.research_card_id = file_card.research_card_id
JOIN fish_species species ON species.id = sample.fish_species_id
WHERE file_card.import_file_id = $1
ORDER BY file_card.position, sample.id
LIMIT 1`, fileID).Scan(&fish)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(strings.TrimSpace(fish), strings.TrimSpace(fixture.firstFish)) {
		t.Errorf("database first fish = %q, want %q", fish, fixture.firstFish)
	}
	var parasite string
	err = h.pool.QueryRow(ctx, `
SELECT parasite.name
FROM import_file_cards file_card
JOIN fish_samples sample ON sample.research_card_id = file_card.research_card_id
JOIN parasitology_findings finding ON finding.fish_sample_id = sample.id
JOIN parasites parasite ON parasite.id = finding.parasite_id
WHERE file_card.import_file_id = $1
ORDER BY file_card.position, sample.id, finding.id
LIMIT 1`, fileID).Scan(&parasite)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(parasite), strings.ToLower(fixture.firstParasite)) {
		t.Errorf("database first parasite = %q, want text containing %q", parasite, fixture.firstParasite)
	}
	if fixture.pbRaw != "" {
		var raw string
		var value, uncertainty float64
		err = h.pool.QueryRow(ctx, `
SELECT measurement.raw_display_value, measurement.numeric_value::float8,
       measurement.uncertainty_value::float8
FROM import_file_cards file_card
JOIN fish_samples sample ON sample.research_card_id = file_card.research_card_id
JOIN indicator_measurements measurement ON measurement.fish_sample_id = sample.id
JOIN indicator_definitions indicator ON indicator.id = measurement.indicator_id
WHERE file_card.import_file_id = $1 AND indicator.code = 'pb'
ORDER BY file_card.position, sample.id
LIMIT 1`, fileID).Scan(&raw, &value, &uncertainty)
		if err != nil {
			t.Fatal(err)
		}
		if raw != fixture.pbRaw || value != fixture.pbValue || uncertainty != fixture.pbUncertainty {
			t.Errorf("database Pb = raw %q value %v uncertainty %v, want %q %v %v", raw, value, uncertainty, fixture.pbRaw, fixture.pbValue, fixture.pbUncertainty)
		}
	}
}
func assertGoldenAppendixReferences(t *testing.T, h *integrationHarness, fileID int64, file map[string]any) {
	t.Helper()
	result, ok := file["result"].(map[string]any)
	if !ok {
		t.Fatalf("appendix report lacks result object: %s", mustJSON(file))
	}
	cards, ok := result["cards"].([]any)
	if !ok {
		t.Fatalf("appendix report lacks cards: %s", mustJSON(result))
	}
	knownZones := make(map[string]string)
	for _, value := range cards {
		card, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("invalid appendix card: %s", mustJSON(value))
		}
		name, _ := card["water_body"].(string)
		zone, _ := card["zone"].(string)
		if zone != "" {
			knownZones[strings.ToLower(strings.Join(strings.Fields(name), " "))] = zone
		}
	}
	for _, value := range cards {
		card, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("invalid appendix card: %s", mustJSON(value))
		}
		cardID, ok := card["card_id"].(float64)
		if !ok || cardID <= 0 {
			t.Fatalf("appendix card lacks persisted id: %s", mustJSON(card))
		}
		organization, _ := card["organization"].(string)
		organizationID, _ := card["organization_id"].(float64)
		if organization != "" {
			if organizationID <= 0 {
				t.Fatalf("appendix card lacks organization id: %s", mustJSON(card))
			}
			var organizationName string
			if err := h.pool.QueryRow(context.Background(), `SELECT name FROM organizations WHERE id = $1`, int32(organizationID)).Scan(&organizationName); err != nil {
				t.Fatal(err)
			}
			if strings.Join(strings.Fields(organizationName), " ") != strings.Join(strings.Fields(organization), " ") {
				t.Errorf("organization id %d resolves to %q, want %q", int32(organizationID), organizationName, organization)
			}
		}
		var waterBody, district, zoneCode string
		var waterBodyActive, zoneActive bool
		if err := h.pool.QueryRow(context.Background(), `
SELECT wb.name, wb.district, wb.is_active, COALESCE(z.code, ''), COALESCE(z.is_active, false)
FROM research_cards card
JOIN water_bodies wb ON wb.id = card.water_body_id
LEFT JOIN zones z ON z.id = wb.zone_id
WHERE card.id = $1`, int32(cardID)).Scan(&waterBody, &district, &waterBodyActive, &zoneCode, &zoneActive); err != nil {
			t.Fatal(err)
		}
		sourceWaterBody, _ := card["water_body"].(string)
		if strings.Join(strings.Fields(waterBody), " ") != strings.Join(strings.Fields(sourceWaterBody), " ") || !waterBodyActive {
			t.Errorf("imported water body = %q active=%v; want %q active", waterBody, waterBodyActive, sourceWaterBody)
		}
		wantZone := knownZones[strings.ToLower(strings.Join(strings.Fields(sourceWaterBody), " "))]
		if wantZone != "" && !strings.EqualFold(strings.Join(strings.Fields(zoneCode), " "), strings.Join(strings.Fields(wantZone), " ")) {
			t.Errorf("water body %q zone = %q, want %q", waterBody, zoneCode, wantZone)
		}
		if wantZone == "" && zoneCode != "" {
			t.Errorf("water body %q has unexpected zone %q", waterBody, zoneCode)
		}
		if zoneCode != "" && !zoneActive {
			t.Errorf("water body %q uses inactive zone %q", waterBody, zoneCode)
		}
		if strings.Contains(strings.ToLower(sourceWaterBody), "район") && !strings.Contains(strings.ToLower(district), "район") {
			t.Errorf("water body %q lost its district: %q", sourceWaterBody, district)
		}
		if !strings.Contains(strings.ToLower(sourceWaterBody), "район") && district != "Не указан" {
			t.Errorf("water body %q unexpectedly uses district %q", sourceWaterBody, district)
		}
	}
	var species, waterBodies, basins, indicators, units, findings int
	if err := h.pool.QueryRow(context.Background(), `
SELECT count(DISTINCT sample.fish_species_id), count(DISTINCT card.water_body_id),
       count(DISTINCT wb.basin_id), count(DISTINCT measurement.indicator_id),
       count(DISTINCT indicator.unit_id), count(DISTINCT finding.id)
FROM import_file_cards file_card
JOIN research_cards card ON card.id = file_card.research_card_id
JOIN water_bodies wb ON wb.id = card.water_body_id
LEFT JOIN fish_samples sample ON sample.research_card_id = card.id
LEFT JOIN parasitology_findings finding ON finding.fish_sample_id = sample.id
LEFT JOIN indicator_measurements measurement ON measurement.fish_sample_id = sample.id
LEFT JOIN indicator_definitions indicator ON indicator.id = measurement.indicator_id
WHERE file_card.import_file_id = $1`, fileID).Scan(&species, &waterBodies, &basins, &indicators, &units, &findings); err != nil {
		t.Fatal(err)
	}
	if species != 11 || waterBodies != 5 || basins != 1 || indicators != 10 || units != 2 || findings != 16 {
		t.Errorf("appendix references: fish=%d water bodies=%d basins=%d indicators=%d units=%d findings=%d; want 11/5/1/10/2/16",
			species, waterBodies, basins, indicators, units, findings)
	}
	references, _ := result["references_created"].([]any)
	for _, value := range references {
		reference, ok := value.(map[string]any)
		if !ok {
			t.Errorf("invalid created-reference report: %s", mustJSON(value))
			continue
		}
		if active, ok := reference["is_active"].(bool); !ok || !active {
			t.Errorf("created reference is inactive or lacks active status: %s", mustJSON(reference))
		}
		if reference["table"] == "indicator_definitions" {
			id, idOK := reference["id"].(float64)
			name, nameOK := reference["name"].(string)
			var databaseName string
			if !idOK || !nameOK {
				t.Errorf("invalid indicator reference report: %s", mustJSON(reference))
			} else if err := h.pool.QueryRow(context.Background(), `SELECT name FROM indicator_definitions WHERE id = $1`, int32(id)).Scan(&databaseName); err != nil {
				t.Error(err)
			} else if databaseName != name || name == "pb" {
				t.Errorf("indicator report name = %q, database name = %q", name, databaseName)
			}
		}
	}
}

func TestDirectImportRollsBackFailedFileAndContinuesPackage(t *testing.T) {
	dir := os.Getenv("VNIRO_GOLDEN_DIR")
	if dir == "" {
		t.Skip("VNIRO_GOLDEN_DIR is not set")
	}
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	files := []struct {
		name string
		data []byte
	}{
		{name: "Приложение А.docx"},
		{name: "Протокол исследований.docx"},
	}
	for index := range files {
		content, err := os.ReadFile(filepath.Join(dir, files[index].name))
		if err != nil {
			t.Fatal(err)
		}
		files[index].data = content
	}
	const constraint = "test_import_file_cards_reject_second_position"
	if _, err := h.pool.Exec(context.Background(), `ALTER TABLE import_file_cards ADD CONSTRAINT `+constraint+` CHECK (position <> 2)`); err != nil {
		t.Fatal(err)
	}
	const dropConstraint = `ALTER TABLE import_file_cards DROP CONSTRAINT IF EXISTS test_import_file_cards_reject_second_position`
	t.Cleanup(func() {
		if _, err := h.pool.Exec(context.Background(), dropConstraint); err != nil {
			t.Errorf("drop test constraint: %v", err)
		}
	})

	upload := func(items []struct {
		name string
		data []byte
	}) []byte {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", "direct_write"); err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			file, err := writer.CreateFormFile("files", item.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(item.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", writer.FormDataContentType())
		response, err := client.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("close import response: %v", closeErr)
			}
		}()
		result, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("direct import: %d %s", response.StatusCode, result)
		}
		return result
	}

	response := upload(files)
	summary := decodeObject(t, response)
	if summary["status"] != "completed_with_errors" || summary["created"] != float64(1) ||
		summary["error"] != float64(1) || summary["skipped"] != float64(0) {
		t.Fatalf("mixed import summary: %s", response)
	}
	batchID := responseID(t, response)
	reportStatus, _, reportBody := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", batchID), nil)
	if reportStatus != http.StatusOK {
		t.Fatalf("import report: %d %s", reportStatus, reportBody)
	}
	reportFiles := aiObjects(t, decodeObject(t, reportBody), "files")
	if len(reportFiles) != 2 {
		t.Fatalf("import report files: %s", reportBody)
	}
	var failedFile, createdFile map[string]any
	for _, file := range reportFiles {
		switch file["file_name"] {
		case files[0].name:
			failedFile = file
		case files[1].name:
			createdFile = file
		}
	}
	if failedFile == nil || createdFile == nil || failedFile["status"] != "error" || createdFile["status"] != "created" {
		t.Fatalf("mixed import file statuses: %s", reportBody)
	}
	errors := aiObjects(t, failedFile, "errors")
	if len(errors) != 1 || errors[0]["code"] != "import_error" {
		t.Fatalf("failed file errors: %s", mustJSON(failedFile))
	}
	result, ok := failedFile["result"].(map[string]any)
	if !ok || result["profile"] == nil || result["cards"] == nil || result["issues"] == nil ||
		result["candidates"] == nil || result["entity_extraction"] == nil {
		t.Fatalf("failed file lost its parsed report: %s", mustJSON(failedFile))
	}
	if _, exists := result["references_created"]; exists {
		t.Fatalf("rolled-back references were reported: %s", mustJSON(result))
	}
	failedCards := aiObjects(t, result, "cards")
	if len(failedCards) < 2 {
		t.Fatalf("failed multi-card file did not retain parsed groups: %s", mustJSON(result))
	}
	for _, card := range failedCards {
		if id, _ := card["id"].(float64); id != 0 {
			t.Errorf("rolled-back card retained id %v: %s", id, mustJSON(card))
		}
		if id, _ := card["organization_id"].(float64); id != 0 {
			t.Errorf("rolled-back card retained organization id %v: %s", id, mustJSON(card))
		}
		for _, sample := range aiObjects(t, card, "samples") {
			if id, _ := sample["id"].(float64); id != 0 {
				t.Errorf("rolled-back sample retained id %v: %s", id, mustJSON(sample))
			}
		}
	}

	var failedFileID, createdFileID int64
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM import_files WHERE import_batch_id = $1 AND file_name = $2`, batchID, files[0].name).Scan(&failedFileID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM import_files WHERE import_batch_id = $1 AND file_name = $2`, batchID, files[1].name).Scan(&createdFileID); err != nil {
		t.Fatal(err)
	}
	var failedLinks, createdLinks int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_file_cards WHERE import_file_id = $1`, failedFileID).Scan(&failedLinks); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_file_cards WHERE import_file_id = $1`, createdFileID).Scan(&createdLinks); err != nil {
		t.Fatal(err)
	}
	if failedLinks != 0 || createdLinks != 1 {
		t.Fatalf("file-card links: failed=%d created=%d, want 0/1", failedLinks, createdLinks)
	}

	if _, err := h.pool.Exec(context.Background(), dropConstraint); err != nil {
		t.Fatal(err)
	}
	retrySummary := decodeObject(t, upload(files[:1]))
	if retrySummary["created"] != float64(1) || retrySummary["error"] != float64(0) {
		t.Fatalf("retry after failed file: %s", mustJSON(retrySummary))
	}
}
