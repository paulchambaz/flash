package flash

import "time"

// DayActivity is the work of one day: cards reviewed out of cards due.
type DayActivity struct {
	Date string `json:"date"`
	Done int    `json:"done"`
	Due  int    `json:"due"`
}

func computeActivity(reviews []ReviewEntry, days int) []DayActivity {
	cardMap := make(map[int64][]ReviewEntry)
	for _, r := range reviews {
		cardMap[r.CardID] = append(cardMap[r.CardID], r)
	}

	now := time.Now().UTC()
	jan1 := time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	weekday := int(jan1.Weekday()) // 0=Sun … 6=Sat
	if weekday == 0 {
		weekday = 7 // treat Sunday as 7 so Monday=1 is the anchor
	}
	start := jan1.AddDate(0, 0, 1-weekday) // back to Monday of that week
	out := make([]DayActivity, days)
	for i := range out {
		d := start.AddDate(0, 0, i)
		out[i].Date = d.Format("2006-01-02")
		if d.After(now) {
			continue
		}
		dEnd := d.Add(24 * time.Hour)

		done, missed := 0, 0
		for _, rr := range cardMap {
			reviewedOnD := false
			for _, r := range rr {
				rt := r.ReviewedAt.UTC()
				if !rt.Before(d) && rt.Before(dEnd) {
					reviewedOnD = true
					break
				}
			}
			if reviewedOnD {
				done++
				continue
			}
			var lastBefore *ReviewEntry
			for j := range rr {
				if rr[j].ReviewedAt.UTC().Before(d) {
					lastBefore = &rr[j]
				}
			}
			if lastBefore != nil {
				dueAt := lastBefore.ReviewedAt.UTC().Add(
					time.Duration(float64(24*time.Hour) * lastBefore.IntervalDays))
				if !dueAt.After(dEnd) {
					missed++
				}
			}
		}
		out[i].Done = done
		out[i].Due = done + missed
	}
	return out
}
