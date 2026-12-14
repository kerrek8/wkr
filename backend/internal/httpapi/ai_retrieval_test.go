package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadAIRetrievalInputBounds(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantOK    bool
		wantLimit int
	}{
		{name: "default limit", body: `{"query":" salmon "}`, wantOK: true, wantLimit: 5},
		{name: "maximum limit", body: `{"query":"salmon","limit":20,"research_card_id":12}`, wantOK: true, wantLimit: 20},
		{name: "zero limit", body: `{"query":"salmon","limit":0}`},
		{name: "limit too large", body: `{"query":"salmon","limit":21}`},
		{name: "invalid card id", body: `{"query":"salmon","research_card_id":0}`},
		{name: "empty query", body: `{"query":"  "}`},
		{name: "query too long", body: `{"query":"` + strings.Repeat("x", 10_001) + `"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(context.Background(), "POST", "/", strings.NewReader(test.body))
			input, ok := readAIRetrievalInput(recorder, request)
			if ok != test.wantOK {
				t.Fatalf("valid=%v, want %v; status=%d", ok, test.wantOK, recorder.Code)
			}
			if ok && input.Limit == nil || ok && *input.Limit != test.wantLimit {
				t.Fatalf("limit=%v, want %d", input.Limit, test.wantLimit)
			}
			if !ok && recorder.Code != 400 {
				t.Fatalf("invalid request status=%d, want 400", recorder.Code)
			}
		})
	}
}
