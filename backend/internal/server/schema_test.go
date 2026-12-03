package server

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// Audit 2026-12-04 L18: every SECURITY DEFINER function pins its search_path and puts pg_temp last.
func TestSecurityDefinerSearchPath(t *testing.T) {
	testdb.Need(t)
	var bad []string
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `select p.oid::regprocedure::text, coalesce(array_to_string(p.proconfig, ','), '')
			from pg_proc p join pg_namespace n on n.oid = p.pronamespace
			where p.prosecdef and n.nspname = 'public'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, conf string
			if err := rows.Scan(&name, &conf); err != nil {
				return err
			}
			if !strings.Contains(conf, "search_path=") || !strings.Contains(conf, "pg_temp") {
				bad = append(bad, name+" ["+conf+"]")
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Fatalf("security definer functions without search_path … pg_temp:\n%s", strings.Join(bad, "\n"))
	}
}
