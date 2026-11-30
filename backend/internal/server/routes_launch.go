package server

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/launch"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/lessonremind"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
)

// The admin report draws its cron endpoints from the same registrations as the route inventory.
func cronJobs(routes []Route) []launch.CronJob {
	var jobs []launch.CronJob
	for _, route := range routes {
		path, get := strings.CutPrefix(route.Pattern, "GET ")
		if !get || (path != "/api/cron" && !strings.HasPrefix(path, "/api/cron/")) {
			continue
		}
		feature := route.Policy.Feature
		job := launch.CronJob{
			Endpoint: path,
			MaxAge:   cronMaxAge(path),
			Availability: func() string {
				return cronAvailability(path, feature)
			},
		}
		if path == "/api/cron/katu-timetable" {
			job.History = timetableCronHistory
		}
		jobs = append(jobs, job)
	}
	slices.SortFunc(jobs, func(a, b launch.CronJob) int {
		return strings.Compare(a.Endpoint, b.Endpoint)
	})
	return jobs
}

func cronAvailability(path, feature string) string {
	switch path {
	case "/api/cron/fairs":
		if !features.Enabled("events") || !features.Enabled(feature) {
			return launch.CronDisabled
		}
	case "/api/cron/streak":
		if !features.Enabled("points") || !features.Enabled(feature) {
			return launch.CronDisabled
		}
	case "/api/cron/lessons":
		if !config.Bool("FEATURE_WEBPUSH", false) {
			return launch.CronDisabled
		}
		if lessonremind.Sender() == nil {
			return launch.CronMisconfigured
		}
	case "/api/cron/platonus":
		if !live.On() {
			return launch.CronDisabled
		}
		if auth.PlatonusSessionKey() == nil {
			return launch.CronMisconfigured
		}
	default:
		if feature == "" {
			return launch.CronUnknown
		}
		if feature != "—" && !features.Enabled(feature) {
			return launch.CronDisabled
		}
	}
	if config.Str("CRON_SECRET", "") == "" {
		return launch.CronMisconfigured
	}
	return launch.CronEnabled
}

// Grace periods reflect the checked-in timers, including their intentional gaps.
func cronMaxAge(path string) time.Duration {
	switch path {
	case "/api/cron", "/api/cron/ambassador", "/api/cron/b2b", "/api/cron/events",
		"/api/cron/fairs", "/api/cron/katu-timetable", "/api/cron/market", "/api/cron/mentors":
		return 26 * time.Hour
	case "/api/cron/feedback", "/api/cron/notify":
		return 2 * time.Hour
	case "/api/cron/platonus":
		return 10 * time.Hour // eight hours between the last and first runs of adjacent days
	case "/api/cron/lessons":
		return 5 * time.Minute
	case "/api/cron/tasks":
		return 30 * time.Minute
	case "/api/cron/streak":
		return 3 * time.Hour // the worker stops checking at 22:00 Almaty
	default:
		return 0 // no checked-in exam timer, and no assumed cadence for future routes
	}
}

func timetableCronHistory(ctx context.Context, tx pgx.Tx) (launch.CronHistory, error) {
	var history launch.CronHistory
	var state *string
	var at *time.Time
	err := tx.QueryRow(ctx, `select
		(select max(finished_at) from katu_tt_runs where trigger = 'timer' and status = 'ok'),
		latest.status, coalesce(latest.finished_at, latest.started_at)
		from (select 1) anchor
		left join lateral (
			select status, finished_at, started_at from katu_tt_runs where trigger = 'timer'
				order by started_at desc, id desc limit 1
		) latest on true`).Scan(&history.LastSuccessAt, &state, &at)
	if err != nil {
		return launch.CronHistory{}, err
	}
	if state != nil && at != nil {
		history.LastAttempt = &launch.CronAttempt{State: *state, At: *at}
	}
	return history, nil
}
