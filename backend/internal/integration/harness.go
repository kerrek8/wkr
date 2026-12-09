// Package integration contains opt-in PostgreSQL-backed HTTP integration tests.
//
// Run with a disposable PostgreSQL database using:
//
// VNIRO_INTEGRATION=1 VNIRO_TEST_DATABASE_URL=postgres://... go test ./internal/integration
//
// DATABASE_URL is accepted as a fallback. The harness creates a unique schema
// for every test run and only drops it when VNIRO_ALLOW_DATABASE_RESET=1.
package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/httpapi"
)

type integrationHarness struct {
	pool   *pgxpool.Pool
	schema string
}

func newIntegrationHarness(t *testing.T) *integrationHarness {
	t.Helper()
	h := newEmptyIntegrationHarness(t)
	_, err := h.pool.Exec(context.Background(), `
INSERT INTO users (department_id, role_id, full_name, login, password_hash)
SELECT d.id, r.id, seed.full_name, seed.login, crypt(seed.password, gen_salt('bf'))
FROM departments d CROSS JOIN roles r
JOIN (VALUES
    ('admin', 'admin', 'Integration admin', 'ChangeMe123!'),
    ('researcher', 'researcher', 'Integration researcher', 'Researcher123!'),
    ('lab_manager', 'manager', 'Integration manager', 'Manager123!')
) AS seed(role, login, full_name, password) ON seed.role = r.code
WHERE d.name = 'Лаборатория НИР'`)
	if err != nil {
		t.Fatalf("seed integration users: %v", err)
	}
	return h
}

func newEmptyIntegrationHarness(t *testing.T) *integrationHarness {
	t.Helper()
	if os.Getenv("VNIRO_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration tests disabled; set VNIRO_INTEGRATION=1")
	}
	databaseURL := strings.TrimSpace(os.Getenv("VNIRO_TEST_DATABASE_URL"))
	if databaseURL == "" {
		databaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if databaseURL == "" {
		t.Skip("PostgreSQL integration tests require VNIRO_TEST_DATABASE_URL or DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adminConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse PostgreSQL URL: %v", err)
	}
	adminPool, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Skipf("PostgreSQL integration database unavailable: %v", err)
	}
	if err = adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Skipf("PostgreSQL integration database unavailable: %v", err)
	}

	schema := uniqueSchemaName()
	if _, err = adminPool.Exec(ctx, `CREATE SCHEMA `+quoteIdentifier(schema)); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated schema %q: %v", schema, err)
	}

	targetConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		adminPool.Close()
		t.Fatalf("parse target PostgreSQL URL: %v", err)
	}
	targetConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, connectErr := conn.Exec(ctx, `SET search_path TO `+quoteIdentifier(schema)+`, public`)
		return connectErr
	}
	pool, err := pgxpool.NewWithConfig(ctx, targetConfig)
	if err != nil {
		adminPool.Close()
		t.Fatalf("open isolated PostgreSQL pool: %v", err)
	}
	h := &integrationHarness{pool: pool, schema: schema}
	t.Cleanup(func() {
		pool.Close()
		if os.Getenv("VNIRO_ALLOW_DATABASE_RESET") == "1" {
			resetCtx, resetCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer resetCancel()
			if _, resetErr := adminPool.Exec(resetCtx, `DROP SCHEMA `+quoteIdentifier(schema)+` CASCADE`); resetErr != nil {
				t.Errorf("drop isolated schema %q: %v", schema, resetErr)
			}
		}
		adminPool.Close()
	})

	if err := applyMigrations(ctx, pool); err != nil {
		t.Fatalf("apply PostgreSQL migrations in schema %q: %v", schema, err)
	}
	return h
}

func applyMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		return fmt.Errorf("locate integration package")
	}
	migrationDir := filepath.Join(filepath.Dir(sourceFile), "..", "..", "migrations")
	// ReadDir returns entries sorted by name, matching numbered forward migrations.
	entries, err := os.ReadDir(migrationDir)
	if err != nil {
		return fmt.Errorf("list PostgreSQL migrations: %w", err)
	}
	root, err := os.OpenRoot(migrationDir)
	if err != nil {
		return fmt.Errorf("open PostgreSQL migrations: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			slog.Warn("close migration directory", "error", closeErr)
		}
	}()
	applied := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		name := entry.Name()
		path := filepath.Join(migrationDir, name)
		contents, err := root.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if _, err := pool.Exec(ctx, string(contents)); err != nil {
			return fmt.Errorf("execute %s: %w", name, err)
		}
		applied++
	}
	if applied == 0 {
		return fmt.Errorf("no PostgreSQL migrations found in %s", migrationDir)
	}
	return nil
}

func uniqueSchemaName() string {
	var bytes [8]byte
	_, _ = rand.Read(bytes[:])
	return fmt.Sprintf("vniro_it_%d_%x", time.Now().UTC().UnixNano(), bytes)
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

type apiClient struct {
	base   string
	client *http.Client
}

func newAPIClient(t *testing.T, base string) *apiClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	return &apiClient{base: strings.TrimRight(base, "/"), client: &http.Client{Jar: jar}}
}

func (c *apiClient) request(t *testing.T, method, path string, payload any) (status int, headers http.Header, contents []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("encode %s %s payload: %v", method, path, err)
		}
		body = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+path, body)
	if err != nil {
		t.Fatalf("build %s %s request: %v", method, path, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatalf("send %s %s request: %v", method, path, err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close response body: %v", closeErr)
		}
	}()
	contents, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, resp.Header, contents
}

func decodeObject(t *testing.T, contents []byte) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(contents, &value); err != nil {
		t.Fatalf("decode JSON response %q: %v", string(contents), err)
	}
	return value
}

func responseID(t *testing.T, contents []byte) int {
	t.Helper()
	value := decodeObject(t, contents)
	number, ok := value["id"].(float64)
	if !ok || number < 1 {
		t.Fatalf("response did not contain a positive id: %s", contents)
	}
	return int(number)
}

func firstDictionaryID(t *testing.T, dictionaries map[string]any, key string) int {
	t.Helper()
	items, ok := dictionaries[key].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("dictionary %q is empty: %s", key, mustJSON(dictionaries))
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("dictionary %q item has unexpected shape", key)
	}
	number, ok := item["id"].(float64)
	if !ok || number < 1 {
		t.Fatalf("dictionary %q item has no id", key)
	}
	return int(number)
}

func mustJSON(value any) []byte {
	contents, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return contents
}

func integrationHandler(pool *pgxpool.Pool) http.Handler {
	return httpapi.NewHandler(pool, config.Config{SessionTTL: 2 * time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}
