package chat

import "time"

// Date belongs after the static cacheable prefix, never in it. Fixed UTC+5 is Asia/Almaty's civil time.
func currentDateContext(now time.Time) string {
	return " Бүгін: " + now.In(time.FixedZone("Asia/Almaty", 5*60*60)).Format("2006-01-02") + " (Asia/Almaty). Use this as today's date for calendar calculations."
}
