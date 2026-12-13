package integration

import (
	"context"
	"testing"
	"time"
)

func TestCurrentSchemaShape(t *testing.T) {
	h := newIntegrationHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for _, table := range []string{"attachments", "normative_values", "research_sampling_dates", "research_executors"} {
		var exists bool
		if err := h.pool.QueryRow(ctx, `SELECT to_regclass(current_schema() || '.' || $1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatalf("check removed table %q: %v", table, err)
		}
		if exists {
			t.Errorf("current schema still contains removed table %q", table)
		}
	}

	var attachmentColumn bool
	if err := h.pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'document_embeddings' AND column_name = 'attachment_id'
)`).Scan(&attachmentColumn); err != nil {
		t.Fatalf("check removed embedding source column: %v", err)
	}
	if attachmentColumn {
		t.Error("document_embeddings still contains attachment_id")
	}

	var examinedNullable bool
	if err := h.pool.QueryRow(ctx, `
SELECT is_nullable = 'YES' FROM information_schema.columns
WHERE table_schema = current_schema() AND table_name = 'fish_samples' AND column_name = 'examined_count'
`).Scan(&examinedNullable); err != nil {
		t.Fatalf("check examined_count nullability: %v", err)
	}
	if !examinedNullable {
		t.Error("fish_samples.examined_count must be nullable")
	}

	var validatedAllowed bool
	if err := h.pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_constraint c
    JOIN pg_class t ON t.oid = c.conrelid
    WHERE t.relnamespace = current_schema()::regnamespace
      AND t.relname = 'import_files'
      AND c.contype = 'c'
      AND pg_get_constraintdef(c.oid) LIKE '%validated%'
)`).Scan(&validatedAllowed); err != nil {
		t.Fatalf("check validated import status: %v", err)
	}
	if !validatedAllowed {
		t.Error("import_files.status check must allow validated")
	}

	for _, relation := range []struct{ table, column string }{
		{"import_files", "import_batch_id"},
		{"import_files", "research_card_id"},
		{"import_errors", "import_file_id"},
		{"generated_documents", "research_card_id"},
		{"generated_documents", "template_id"},
		{"generated_documents", "generated_by"},
	} {
		var restrictFK bool
		if err := h.pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_constraint c
    JOIN pg_class t ON t.oid = c.conrelid
    JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(c.conkey)
    WHERE t.relnamespace = current_schema()::regnamespace
      AND t.relname = $1 AND a.attname = $2
      AND c.contype = 'f' AND c.confdeltype = 'r'
)`, relation.table, relation.column).Scan(&restrictFK); err != nil {
			t.Fatalf("check RESTRICT foreign key %s.%s: %v", relation.table, relation.column, err)
		}
		if !restrictFK {
			t.Errorf("%s.%s must retain an ON DELETE RESTRICT foreign key", relation.table, relation.column)
		}
	}
}
