package exam

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Grade scores one response against a key. ok=false means the type is not auto-graded (essay, speaking).
// Slice 1 needs mcq; the other objective types get a plain grader here and their full rules in later slices
// (gap normaliser: slice 3, SPR digit rules: slice 2).
func Grade(typ string, points float64, key Key, value json.RawMessage) (credit float64, ok bool) {
	if len(value) == 0 || string(value) == "null" {
		switch typ {
		case "essay", "speaking":
			return 0, false
		}
		return 0, true
	}
	switch typ {
	case "mcq", "gap_choice", "match":
		var s string
		if json.Unmarshal(value, &s) != nil {
			return 0, true
		}
		if s != "" && s == key.Answer {
			return points, true
		}
		return 0, true
	case "tfng", "ynng":
		var s string
		if json.Unmarshal(value, &s) != nil {
			return 0, true
		}
		if strings.EqualFold(strings.TrimSpace(s), key.Answer) {
			return points, true
		}
		return 0, true
	case "mcq_multi":
		var sel []string
		if json.Unmarshal(value, &sel) != nil || len(sel) > len(key.Answers) || len(key.Answers) == 0 {
			return 0, true
		}
		slices.Sort(sel)
		sel = slices.Compact(sel)
		hit := 0
		for _, s := range sel {
			if slices.Contains(key.Answers, s) {
				hit++
			}
		}
		return points * float64(hit) / float64(len(key.Answers)), true
	case "gap":
		var s string
		if json.Unmarshal(value, &s) != nil {
			return 0, true
		}
		got := normGap(s)
		for _, a := range key.Accept {
			if got != "" && got == normGap(a) {
				return points, true
			}
		}
		return 0, true
	case "spr":
		var s string
		if json.Unmarshal(value, &s) != nil {
			return 0, true
		}
		for _, a := range key.Accept {
			if sameNumber(s, a) {
				return points, true
			}
		}
		return 0, true
	}
	return 0, false
}

func normGap(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func sameNumber(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}

// gradeRun grades every response of one run in the owner tx and stores raw_correct (scored items only).
func gradeRun(ctx context.Context, tx pgx.Tx, attemptID, runID int64) (float64, error) {
	rows, err := tx.Query(ctx, `select i.id, i.type, i.points::float8, i.scored, k.key, x.value
		from exam_module_runs r
		join exam_items i on i.module_id = r.module_id
		join exam_item_keys k on k.item_id = i.id
		join exam_responses x on x.attempt_id = r.attempt_id and x.item_id = i.id
		where r.id = $1 and r.attempt_id = $2`, runID, attemptID)
	if err != nil {
		return 0, err
	}
	type graded struct {
		item   int64
		credit *float64
		ok     *bool
	}
	var out []graded
	raw := 0.0
	for rows.Next() {
		var id int64
		var typ string
		var pts float64
		var scored bool
		var keyRaw, value []byte
		if err := rows.Scan(&id, &typ, &pts, &scored, &keyRaw, &value); err != nil {
			rows.Close()
			return 0, err
		}
		var key Key
		_ = json.Unmarshal(keyRaw, &key)
		c, ok := Grade(typ, pts, key, value)
		g := graded{item: id}
		if ok {
			c = math.Round(c*10) / 10
			right := c >= pts && pts > 0
			g.credit, g.ok = &c, &right
			if scored {
				raw += c
			}
		}
		out = append(out, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, g := range out {
		if _, err := tx.Exec(ctx, `update exam_responses set credit = $3, is_correct = $4, graded_at = now()
			where attempt_id = $1 and item_id = $2`, attemptID, g.item, g.credit, g.ok); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, "update exam_module_runs set raw_correct = $2 where id = $1", runID, raw); err != nil {
		return 0, err
	}
	return raw, nil
}

// NUET thresholds shown as "NU admission minimums" (estimate).
const (
	NuetSectionMin = 50
	NuetTotalMin   = 120
)

// computeScores writes the auto exam_scores rows of an attempt: one per section (raw over every run of the plan,
// skipped ones count as 0) plus 'overall'. Re-run safely (errata rescore).
func computeScores(ctx context.Context, tx pgx.Tx, a *attemptRow) error {
	rows, err := tx.Query(ctx, `select s.kind, min(s.position), i.domain,
			coalesce(sum(x.credit) filter (where i.scored), 0)::float8,
			coalesce(sum(i.points) filter (where i.scored), 0)::float8,
			count(*) filter (where i.scored and x.is_correct),
			count(*) filter (where i.scored)
		from exam_module_runs r
		join exam_sections s on s.id = r.section_id
		join exam_items i on i.module_id = r.module_id
		left join exam_responses x on x.attempt_id = r.attempt_id and x.item_id = i.id
		where r.attempt_id = $1
		group by s.kind, i.domain order by 2, 3`, a.ID)
	if err != nil {
		return err
	}
	type domain struct {
		Domain  string `json:"domain"`
		Correct int    `json:"correct"`
		Total   int    `json:"total"`
	}
	type sec struct {
		kind     string
		raw, max float64
		domains  []domain
	}
	var secs []*sec
	for rows.Next() {
		var kind, dom string
		var pos int
		var raw, max float64
		var correct, total int
		if err := rows.Scan(&kind, &pos, &dom, &raw, &max, &correct, &total); err != nil {
			rows.Close()
			return err
		}
		if n := len(secs); n == 0 || secs[n-1].kind != kind {
			secs = append(secs, &sec{kind: kind, domains: []domain{}})
		}
		s := secs[len(secs)-1]
		s.raw += raw
		s.max += max
		if dom == "" {
			dom = "other"
		}
		s.domains = append(s.domains, domain{dom, correct, total})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var totalScaled, totalRaw, totalMax float64
	allScaled, meets := len(secs) > 0, true
	for _, s := range secs {
		var scaled, lo, hi *float64
		err := tx.QueryRow(ctx, `select scaled::float8, scaled_low::float8, scaled_high::float8 from exam_scale_tables
			where exam_id = $1 and section_kind = $2 and route = '-' and version = $3 and raw = $4`,
			a.ExamID, s.kind, a.ScaleVersion, int(math.Floor(s.raw))).Scan(&scaled, &lo, &hi)
		if err != nil && !isNoRows(err) {
			return err
		}
		if scaled == nil {
			allScaled = false
		} else {
			totalScaled += *scaled
			if a.ScoringKind == "nuet_120" && *scaled < NuetSectionMin {
				meets = false
			}
		}
		totalRaw += s.raw
		totalMax += s.max
		doms, _ := json.Marshal(s.domains)
		if _, err := tx.Exec(ctx, `insert into exam_scores (attempt_id, section_kind, source, status, raw, raw_max, scaled,
				scaled_low, scaled_high, domains, scale_version)
			values ($1, $2, 'auto', 'ready', $3, $4, $5, $6, $7, $8, $9)
			on conflict (attempt_id, section_kind, source) do update set raw = excluded.raw, raw_max = excluded.raw_max,
				scaled = excluded.scaled, scaled_low = excluded.scaled_low, scaled_high = excluded.scaled_high,
				domains = excluded.domains, scale_version = excluded.scale_version, status = 'ready'`,
			a.ID, s.kind, s.raw, s.max, scaled, lo, hi, string(doms), a.ScaleVersion); err != nil {
			return err
		}
	}
	var overall *float64
	criteria := map[string]any{}
	if allScaled {
		overall = &totalScaled
	}
	if a.ScoringKind == "nuet_120" {
		criteria["thresholds"] = map[string]int{"section": NuetSectionMin, "total": NuetTotalMin}
		criteria["meets_minimums"] = allScaled && meets && totalScaled >= NuetTotalMin
	} else {
		overall = nil // band / 1600 overall: slices 2 and 3
	}
	crit, _ := json.Marshal(criteria)
	_, err = tx.Exec(ctx, `insert into exam_scores (attempt_id, section_kind, source, status, raw, raw_max, scaled, criteria, scale_version)
		values ($1, 'overall', 'auto', 'ready', $2, $3, $4, $5, $6)
		on conflict (attempt_id, section_kind, source) do update set raw = excluded.raw, raw_max = excluded.raw_max,
			scaled = excluded.scaled, criteria = excluded.criteria, scale_version = excluded.scale_version, status = 'ready'`,
		a.ID, totalRaw, totalMax, overall, string(crit), a.ScaleVersion)
	return err
}
