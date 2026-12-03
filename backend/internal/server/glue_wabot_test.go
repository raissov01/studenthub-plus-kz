package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

// Audit 2026-12-04 M3: with FEATURE_PLATONUS_LOGIN / IMPORT off the bot's grade glue refuses before reading any
// stored snapshot (no database needed for the answer).
func TestWabotGradesRespectPlatonusSwitches(t *testing.T) {
	for _, env := range [][2]string{{"FEATURE_PLATONUS_LOGIN", "false"}, {"FEATURE_PLATONUS_IMPORT", "false"}} {
		t.Run(env[0], func(t *testing.T) {
			t.Setenv("FEATURE_PLATONUS_LOGIN", "true")
			t.Setenv("FEATURE_PLATONUS_IMPORT", "true")
			t.Setenv(env[0], env[1])
			g, err := wabot.Grades(context.Background(), 1)
			if !errors.Is(err, wabot.ErrPlatonusOff) || g.Linked || len(g.Subjects) != 0 {
				t.Fatalf("Grades while off: %+v %v", g, err)
			}
			h, err := wabot.GradesHistory(context.Background(), 1, 2026, 1, time.Now())
			if !errors.Is(err, wabot.ErrPlatonusOff) || len(h.Entries) != 0 {
				t.Fatalf("GradesHistory while off: %+v %v", h, err)
			}
		})
	}
}
