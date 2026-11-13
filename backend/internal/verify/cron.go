package verify

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	textRemindKK = "Студент мәртебеңіздің мерзімі %s аяқталады. Профильде қайта растаңыз: университет Google аккаунтымен кіру не университет поштасына код."
	textRemindRU = "Срок подтверждения статуса студента истекает %s. Подтвердите заново в профиле: вход через Google-аккаунт университета или код на университетскую почту."
)

// Remind sends the re-verify reminder once, RemindBefore the expiry (the daily /api/cron run). The reminder
// is marked in tx; notify's key makes a retried run harmless.
func Remind(ctx context.Context, tx pgx.Tx, now time.Time) (int, error) {
	rows, err := tx.Query(ctx, `update student_verifications v set reminded_at = $1
		from users u where u.id = v.user_id and u.deleted_at is null
		and v.status = 'verified' and v.reminded_at is null and v.expires_at > $1 and v.expires_at <= $2
		returning v.id, v.user_id, v.expires_at, u.lang`, now, now.Add(RemindBefore))
	if err != nil {
		return 0, err
	}
	type due struct {
		id, user int64
		exp      time.Time
		lang     string
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.user, &d.exp, &d.lang); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, d := range list {
		day := d.exp.In(almaty()).Format("02.01.2006")
		text := fmt.Sprintf(textRemindKK, day)
		if d.lang == "ru" {
			text = fmt.Sprintf(textRemindRU, day)
		}
		if err := Notify(ctx, d.user, "verify-expiry:"+strconv.FormatInt(d.id, 10), text); err != nil {
			log.Printf("verify: remind %d: %v", d.id, err)
		}
	}
	return len(list), nil
}
