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

// facts are the profile fields a sync found.
type facts struct {
	course    int    // 1..6
	group     string // academic group name
	institute string // institute key
	programme string // programme code (users.speciality), e.g. B057
	name      string // the student's own name from the Platonus student card (users.name)
}

// fillProfile writes what Platonus knows into the profile:
//   - course: the transcript's current course, else the application wrapper's student.course (the student card
//     answers 0 at KATU);
//   - study_group: the wrapper's student.groupName (verified live), else the exam rows' group when they agree;
//   - faculty (the institute key): the student's own certificate applications (72-78, one per institute), else the
//     programme's institute (professionID -> KATU programme list), else the learned facultyID map;
//   - speciality: the programme code (professionID -> KATU programme list);
//   - name: the student card's studentName.
//
// A field is written only when it is empty or still holds the value SIVA wrote last time (platonus_profile_fill):
// a field the student edited by hand after a sync is never overwritten. Errors are logged, never fatal to a sync.
func fillProfile(ctx context.Context, link syncLink, f facts) error {
	userID := link.userID
	want := map[string]string{}
	if f.course >= 1 && f.course <= 6 {
		want["course"] = strconv.Itoa(f.course)
	}
	if g := strings.TrimSpace(f.group); g != "" && len([]rune(g)) <= 80 {
		want["study_group"] = g
	}
	if InstituteService[f.institute] != 0 {
		want["faculty"] = f.institute
	}
	if f.programme != "" {
		want["speciality"] = f.programme
	}
	if n := strings.Join(strings.Fields(f.name), " "); n != "" && len([]rune(n)) <= 80 {
		want["name"] = n
	}
	if len(want) == 0 {
		return nil
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var course *int16
		var faculty, group, spec, name *string
		if err := tx.QueryRow(ctx, `select course, faculty, study_group, speciality, name from users where id = $1 for update`, userID).Scan(&course, &faculty, &group, &spec, &name); err != nil {
			return err
		}
		// Disconnect and explicit linking lock the user before changing the link.
		if err := link.lock(ctx, tx); err != nil {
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
		if spec != nil {
			cur["speciality"] = *spec
		}
		if name != nil && strings.TrimSpace(*name) != "" {
			cur["name"] = *name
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
		for _, field := range []string{"course", "faculty", "study_group", "speciality", "name"} {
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
			case "name":
				q = `update users set name = $2 where id = $1`
			case "speciality":
				q = `update users set speciality = $2, profile_source = 'platonus', profile_imported_at = now() where id = $1`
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
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, errSyncSuperseded) {
		log.Printf("platonus live: user %d: profile fill: %v", userID, err)
	}
	return err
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

// certInstituteOf: the institute of the student's newest certificate application (services 72-78).
func certInstituteOf(apps []ssc.Application) string {
	best, id := "", 0
	for _, a := range apps {
		if k := instituteOfService(a.ServiceID); k != "" && a.ID > id {
			best, id = k, a.ID
		}
	}
	return best
}

// learnFaculty remembers which institute a Platonus facultyID is (from a student who has both), and looks one up.
func learnFaculty(ctx context.Context, link syncLink, host string, facultyID int, institute string) error {
	if facultyID <= 0 || InstituteService[institute] == 0 {
		return nil
	}
	err := link.tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into platonus_faculty_institutes (host, faculty_id, institute) values ($1, $2, $3)
			on conflict (host, faculty_id) do update set
				students = case when platonus_faculty_institutes.institute = excluded.institute then platonus_faculty_institutes.students + 1 else 1 end,
				institute = excluded.institute, updated_at = now()`, host, facultyID, institute)
		return err
	})
	if err != nil && !errors.Is(err, errSyncSuperseded) {
		log.Printf("platonus live: learn faculty %d: %s", facultyID, errClass(err))
	}
	return err
}

func facultyInstitute(ctx context.Context, host string, facultyID int) string {
	if facultyID <= 0 {
		return ""
	}
	var k string
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select institute from platonus_faculty_institutes where host = $1 and faculty_id = $2`, host, facultyID).Scan(&k)
	})
	return k
}
