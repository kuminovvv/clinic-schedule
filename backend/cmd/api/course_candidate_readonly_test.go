package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The preview API must run with a separately authenticated SELECT-only
// PostgreSQL role, not merely a superuser whose transaction is read-only.
// This runs ONLY with the disposable database from benchmark_candidate_http.
func TestCandidatePreviewSelectOnlyDatabase(t *testing.T) {
	if os.Getenv("CLINIC_CP_CANDIDATE_HTTP") != "1" {
		t.Skip("explicit isolated candidate HTTP test required")
	}
	admin := cpDisposablePreviewDatabase(t)
	ctx := context.Background()
	c, err := makeLinkedProtectedCase(6)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, admin, c)
	before := candidateDBFingerprint(t, admin)

	var schema string
	if err := admin.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(schema, "schedule_regression_") {
		t.Fatal("refusing to grant access outside a disposable test schema")
	}
	id, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	suffix := strings.ReplaceAll(id, "-", "")
	role := "clinic_shadow_ro_" + suffix
	password := "disposable_" + suffix
	quotedRole := pgx.Identifier{role}.Sanitize()
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	// Both tokens are generated locally from random hex digits; neither can
	// contain a SQL quote. No credentials from real systems are used.
	if _, err := admin.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '%s'",
		quotedRole, password)); err != nil {
		t.Fatal(err)
	}
	var reader *pgxpool.Pool
	t.Cleanup(func() {
		if reader != nil {
			reader.Close()
		}
		if _, err := admin.Exec(context.Background(), "DROP OWNED BY "+quotedRole); err != nil {
			t.Errorf("disposable role privilege cleanup: %v", err)
		}
		if _, err := admin.Exec(context.Background(), "DROP ROLE "+quotedRole); err != nil {
			t.Errorf("disposable role cleanup: %v", err)
		}
	})
	for _, grant := range []string{
		"GRANT USAGE ON SCHEMA " + quotedSchema + " TO " + quotedRole,
		"GRANT SELECT ON ALL TABLES IN SCHEMA " + quotedSchema + " TO " + quotedRole,
	} {
		if _, err := admin.Exec(ctx, grant); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("CLINIC_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.User = role
	cfg.ConnConfig.Password = password
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 2
	reader, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var currentUser string
	var superuser, createDB, createRole, bypassRLS, canSelect, canInsert, canCreate bool
	if err := reader.QueryRow(ctx, `SELECT current_user, r.rolsuper, r.rolcreatedb, r.rolcreaterole, r.rolbypassrls,
		has_table_privilege(current_user, 'appointments', 'SELECT'),
		has_table_privilege(current_user, 'appointments', 'INSERT'),
		has_schema_privilege(current_user, current_schema(), 'CREATE')
		FROM pg_roles r WHERE r.rolname = current_user`).Scan(
		&currentUser, &superuser, &createDB, &createRole, &bypassRLS,
		&canSelect, &canInsert, &canCreate); err != nil {
		t.Fatal(err)
	}
	if currentUser != role || superuser || createDB || createRole || bypassRLS ||
		!canSelect || canInsert || canCreate {
		t.Fatal("disposable role has unexpected privileges")
	}
	// Do NOT enable default_transaction_read_only for these checks: a write
	// must fail from missing SQL grants, not only the transaction mode.
	for name, sql := range map[string]string{
		"insert": "INSERT INTO appointments(id) VALUES ('must-not-write')",
		"update": "UPDATE day_plans SET schedule_date = schedule_date WHERE false",
		"delete": "DELETE FROM appointments WHERE false",
		"create": "CREATE TABLE shadow_write_forbidden (id bigint)",
	} {
		_, err := reader.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("%s not rejected by PostgreSQL permissions (code=%v)", name, err)
		}
	}
	if candidateDBFingerprint(t, admin) != before {
		t.Fatal("privilege probes changed the disposable database")
	}

	preview := &server{db: reader, previewOnly: true, previewOptimizer: func(
		ctx context.Context, day time.Time, plans []patientPlan,
		cat map[string]procedure, cfg settings, occupied []timeSlot,
		absences map[int]map[string]bool) (scheduleResponse, error) {
		result, _, err := adaptiveCoursePreviewTrial(
			ctx, day, plans, cat, cfg, occupied, absences, adaptivePreviewBudget, true)
		if err == nil {
			err = validateGeneratedCourse(day, plans, cat, cfg, occupied, absences, result)
		}
		return result, err
	}}
	mux := preview.routes()
	for _, route := range []struct{ method, path string }{
		{http.MethodPut, "/v1/day-plans"},
		{http.MethodPut, "/v1/procedures"},
		{http.MethodDelete, "/v1/schedules"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(route.method, route.path, nil))
		if pattern != "" {
			t.Fatalf("write route exposed in preview-only mode: %s %s", route.method, route.path)
		}
	}
	date := c.input.start.Format("2006-01-02")
	body, err := json.Marshal(scheduleRequest{Date: date, Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	resultHTTP := httptest.NewRecorder()
	mux.ServeHTTP(resultHTTP, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
	if resultHTTP.Code != http.StatusOK {
		t.Fatalf("SELECT-only preview failed: HTTP %d (response withheld)", resultHTTP.Code)
	}
	var result scheduleResponse
	if err := json.Unmarshal(resultHTTP.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount < len(c.protected) || result.ScheduledCount > c.fullDemand ||
		result.UnscheduledCount != c.fullDemand-result.ScheduledCount {
		t.Fatalf("SELECT-only preview invalid count scheduled=%d unscheduled=%d demand=%d",
			result.ScheduledCount, result.UnscheduledCount, c.fullDemand)
	}
	placed := result.ScheduledCount
	residual := result
	residual.ScheduledCount -= len(c.protected)
	if err := auditLinkedProtected(c, residual); err != nil {
		t.Fatalf("SELECT-only preview independent audit: %v", err)
	}
	writeBody, _ := json.Marshal(scheduleRequest{Date: date, Preview: false})
	writeHTTP := httptest.NewRecorder()
	mux.ServeHTTP(writeHTTP, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(writeBody)))
	if writeHTTP.Code != http.StatusForbidden {
		t.Fatalf("non-preview generation accepted: HTTP %d", writeHTTP.Code)
	}
	if candidateDBFingerprint(t, admin) != before || reader.Stat().AcquiredConns() != 0 {
		t.Fatal("SELECT-only preview changed data or retained a database connection")
	}
	// Explicit release-image check: unlike httptest, this starts the real
	// entrypoint and Go main() against the same synthetic SELECT-only role.
	if os.Getenv("CLINIC_CP_RC_STANDALONE") == "1" {
		t.Run("StandaloneRC", func(t *testing.T) {
			testCandidateStandaloneRC(t, admin, role, password, schema, c, before)
		})
	}
	t.Logf("SHADOW_SELECT_ONLY_PASS placed=%d/%d clinical_audit=PASS sql_writes_denied=4 preview_write_denied=true unchanged=true",
		placed, c.fullDemand)
}
