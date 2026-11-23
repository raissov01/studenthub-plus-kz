package live

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/client"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

// InstituteService maps a KATU institute key (users.faculty, frontend/src/lib/data/katu-structure.json) to its
// «СПРАВКА по месту требования» service id. katu_test.go checks it against the JSON.
var InstituteService = map[string]int{
	"energy":     ssc.ServiceEnergy,
	"business":   ssc.ServiceBusinessIT,
	"humanities": ssc.ServiceHumanities,
	"land":       ssc.ServiceLand,
	"agro":       ssc.ServiceAgro,
	"vet":        ssc.ServiceVet,
	"eng":        ssc.ServiceEngineering,
}

// instituteOfService is the reverse of InstituteService ("" when the service is not a certificate one).
func instituteOfService(id int) string {
	for k, v := range InstituteService {
		if v == id {
			return k
		}
	}
	return ""
}

// fillProfile writes what Platonus knows into the profile:
//   - course: the transcript's current course (the student card answers 0 at KATU);
//   - study_group: the group name of the exam schedule rows, when they agree (UNVERIFIED: the sample had no exams;
//     groupID itself is a number the app cannot show);
//   - faculty (the institute key): from the student's own earlier certificate applications (services 72-78 are one
//     per institute); otherwise left to the student.
//
// A field is written only when it is empty or still holds the value SIVA wrote last time (platonus_profile_fill):
// a field the student edited by hand after a sync is never overwritten. Errors are logged, never fatal to a sync.
func fillProfile(ctx context.Context, userID int64, tr *client.Transcript, ex *client.ExamSchedule, apps []ssc.Application) {
	want := map[string]string{}
	if tr != nil && tr.CurrentCourse >= 1 && tr.CurrentCourse <= 6 {
		want["course"] = strconv.Itoa(tr.CurrentCourse)
	}
	if g := examGroup(ex); g != "" {
		want["study_group"] = g
	}
	for _, a := range apps {
		if k := instituteOfService(a.ServiceID); k != "" {
			want["faculty"] = k
			break
		}
	}
	if len(want) == 0 {
		return
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var course *int16
		var faculty, group *string
		if err := tx.QueryRow(ctx, `select course, faculty, study_group from users where id = $1 for update`, userID).Scan(&course, &faculty, &group); err != nil {
			return err
		}
		cur := map[string]string{}
		if course != nil {
			cur["course"] = strconv.Itoa(int(*course))
		}
		if faculty != nil {
			cur["faculty"] = *faculty
		}
		if group != nil {
			cur["study_group"] = *group
		}
		prev := map[string]string{}
		rows, err := tx.Query(ctx, `select field, value from platonus_profile_fill where user_id = $1`, userID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f, v string
			if err := rows.Scan(&f, &v); err != nil {
				rows.Close()
				return err
			}
			prev[f] = v
		}
		rows.Close()
		wrote := false
		for _, field := range []string{"course", "faculty", "study_group"} {
			v, ok := want[field]
			if !ok {
				continue
			}
			now, has := cur[field]
			last, filled := prev[field]
			switch {
			case has && now == v:
				// already right; remember it as ours only if we wrote it before
				if filled && last != v {
					if _, err := tx.Exec(ctx, `update platonus_profile_fill set value = $3, set_at = now() where user_id = $1 and field = $2`, userID, field, v); err != nil {
						return err
					}
				}
				continue
			case has && (!filled || last != now):
				continue // the student's own value
			}
			var q string
			var arg any = v
			switch field {
			case "course":
				q = `update users set course = $2 where id = $1`
				n, _ := strconv.Atoi(v)
				arg = int16(n)
			case "faculty":
				q = `update users set faculty = $2 where id = $1`
			case "study_group":
				q = `update users set study_group = $2, profile_source = 'platonus', profile_imported_at = now() where id = $1`
			}
			if _, err := tx.Exec(ctx, q, userID, arg); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into platonus_profile_fill (user_id, field, value) values ($1, $2, $3)
				on conflict (user_id, field) do update set value = excluded.value, set_at = now()`, userID, field, v); err != nil {
				return err
			}
			wrote = true
		}
		_ = wrote
		return nil
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		log.Printf("platonus live: user %d: profile fill: %v", userID, err)
	}
}

// examGroup: the one group name all exam rows share; "" when there is none or they differ.
func examGroup(ex *client.ExamSchedule) string {
	if ex == nil {
		return ""
	}
	g := ""
	for _, e := range ex.Exams {
		n := strings.TrimSpace(e.Group)
		if n == "" {
			continue
		}
		if g != "" && g != n {
			return ""
		}
		g = n
	}
	if len([]rune(g)) > 80 {
		return ""
	}
	return g
}
