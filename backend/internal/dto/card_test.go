package dto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCardCreateRequestKeepsPublicSnakeCaseContract(t *testing.T) {
	payload, err := json.Marshal(CardCreateRequest{ResearchTypeID: 2, WaterBodyID: 3, Title: "Card", CatchDateStart: "2026-01-02"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, field := range []string{`"research_type_id":2`, `"water_body_id":3`, `"catch_date_start":"2026-01-02"`} {
		if !strings.Contains(text, field) {
			t.Fatalf("payload=%s missing %s", text, field)
		}
	}
}

func TestCardUpdateRequestSupportsPartialValues(t *testing.T) {
	title := "Updated"
	input := CardUpdateRequest{Title: &title}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != `{"title":"Updated","catch_period_text":null,"catch_date_start":null,"catch_date_end":null,"analysis_date_start":null,"analysis_date_end":null,"conclusion":null}` {
		t.Fatalf("payload=%s", payload)
	}
}

func TestCardListResponseMapsTransportRowsWithoutSQLTypes(t *testing.T) {
	updated := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	payload, err := json.Marshal(CardListResponse{Items: []CardListItem{{ID: 7, CardNumber: "C-7", UpdatedAt: updated}}, Page: 2, PageSize: 20, Total: 21})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"updated_at":"2026-01-02T03:04:05Z"`) || !strings.Contains(string(payload), `"total":21`) {
		t.Fatalf("payload=%s", payload)
	}
}
