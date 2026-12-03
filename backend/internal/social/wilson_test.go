package social

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// TestWilsonOrder: the «Best» comment order beats raw up - down where it matters.
func TestWilsonOrder(t *testing.T) {
	testdb.Need(t)
	order := strings.ReplaceAll(wilsonOrder, "c.id", "c.name")
	var got []string
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx(), `select c.name from (values
			('early1', 1, 0, 0, '2026-01-01'::timestamptz),
			('solid', 40, 10, 0, '2026-01-02'),
			('liked', 0, 0, 12, '2026-01-03'),
			('hated', 2, 9, 0, '2026-01-04'),
			('none', 0, 0, 0, '2026-01-05')
		) as c(name, up, down, likes, created_at) order by `+order)
		if err != nil {
			return err
		}
		got, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "liked solid early1 hated none"
	if strings.Join(got, " ") != want {
		t.Fatalf("order = %v, want %s", got, want)
	}
}
