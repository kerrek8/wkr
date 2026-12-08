package integration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestLocalAIMigrationRejectsIncompatibleStoredVectors(t *testing.T) {
	h := newIntegrationHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin legacy migration fixture: %v", err)
	}
	defer tx.Rollback(context.Background())

	// A connection-local legacy table shadows the migrated table. The forward
	// migration must reject its data before touching any persistent schema object.
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE document_embeddings (
    id bigint PRIMARY KEY,
    source_text text NOT NULL,
    embedding vector(1536) NOT NULL
) ON COMMIT DROP`)
	if err != nil {
		t.Fatalf("create legacy vector table: %v", err)
	}
	vector := make([]float64, 1536)
	vector[0], vector[1535] = 0.25, 0.75
	encoded, err := json.Marshal(vector)
	if err != nil {
		t.Fatalf("encode legacy vector: %v", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO document_embeddings (id,source_text,embedding) VALUES (1,'legacy source retained',$1::vector)`, string(encoded))
	if err != nil {
		t.Fatalf("insert legacy vector: %v", err)
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT before_forward_migration`); err != nil {
		t.Fatalf("protect legacy fixture: %v", err)
	}
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate integration migration fixture")
	}
	contents, err := os.ReadFile(filepath.Join(filepath.Dir(sourceFile), "..", "..", "migrations", "0003_local_ai_index.up.sql"))
	if err != nil {
		t.Fatalf("read local AI migration: %v", err)
	}
	_, migrationErr := tx.Exec(ctx, string(contents))
	var postgresErr *pgconn.PgError
	if !errors.As(migrationErr, &postgresErr) || postgresErr.Code != "22023" || !strings.Contains(postgresErr.Message, "embedding_dimension_mismatch") {
		t.Fatalf("incompatible legacy vector was not explicitly rejected: %v", migrationErr)
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT before_forward_migration`); err != nil {
		t.Fatalf("recover rejected migration: %v", err)
	}
	var count, dimensions int
	var text, stored string
	err = tx.QueryRow(ctx, `SELECT count(*) OVER ()::int,vector_dims(embedding),source_text,embedding::text FROM document_embeddings WHERE id=1`).Scan(&count, &dimensions, &text, &stored)
	if err != nil {
		t.Fatalf("read preserved legacy vector: %v", err)
	}
	if count != 1 || dimensions != 1536 || text != "legacy source retained" || stored != string(encoded) {
		t.Fatalf("rejected migration changed legacy data: count=%d dimensions=%d text=%q vector unchanged=%v", count, dimensions, text, stored == string(encoded))
	}
}
