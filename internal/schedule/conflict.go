package schedule

import (
	"regexp"
	"strconv"
	"strings"
)

type Slot struct {
	WeekMask   uint32 `json:"weekMask"`
	DayOfWeek  int    `json:"dayOfWeek"`
	PeriodMask uint16 `json:"periodMask"`
}

type Item struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ScheduleRaw string `json:"scheduleRaw"`
}

type ConflictPair struct {
	AID    string `json:"aId"`
	AName  string `json:"aName"`
	BID    string `json:"bId"`
	BName  string `json:"bName"`
	Reason string `json:"reason"`
}

var (
	weekRangeRe   = regexp.MustCompile(`(\d+)(?:-(\d+))?(单|双)?周`)
	dayRe         = regexp.MustCompile(`(?:星期|周)([一二三四五六日天])`)
	periodRangeRe = regexp.MustCompile(`(\d+)(?:-(\d+))?节`)
)

func parseDay(s string) int {
	m := dayRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0
	}
	switch m[1] {
	case "一":
		return 1
	case "二":
		return 2
	case "三":
		return 3
	case "四":
		return 4
	case "五":
		return 5
	case "六":
		return 6
	case "日", "天":
		return 7
	default:
		return 0
	}
}

func dayLabel(d int) string {
	switch d {
	case 1:
		return "周一"
	case 2:
		return "周二"
	case 3:
		return "周三"
	case 4:
		return "周四"
	case 5:
		return "周五"
	case 6:
		return "周六"
	case 7:
		return "周日"
	default:
		return ""
	}
}

func ParseSlots(raw string) []Slot {
	norm := strings.ReplaceAll(raw, "<br/>", "<br>")
	norm = strings.ReplaceAll(norm, "<br />", "<br>")
	norm = strings.ReplaceAll(norm, "＋", "<br>")
	norm = strings.ReplaceAll(norm, "+", "<br>")
	parts := strings.Split(norm, "<br>")

	var slots []Slot
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		day := parseDay(p)
		if day == 0 {
			continue
		}
		var weekMask uint32
		if wm := weekRangeRe.FindStringSubmatch(p); len(wm) >= 2 {
			start, _ := strconv.Atoi(wm[1])
			end := start
			if wm[2] != "" {
				end, _ = strconv.Atoi(wm[2])
			}
			parity := wm[3]
			for w := start; w <= end && w <= 30; w++ {
				if parity == "单" && w%2 == 0 {
					continue
				}
				if parity == "双" && w%2 == 1 {
					continue
				}
				weekMask |= 1 << uint(w)
			}
		} else {
			// Default to weeks 1..20 when omitted.
			for w := 1; w <= 20; w++ {
				weekMask |= 1 << uint(w)
			}
		}

		var periodMask uint16
		if pm := periodRangeRe.FindStringSubmatch(p); len(pm) >= 2 {
			start, _ := strconv.Atoi(pm[1])
			end := start
			if pm[2] != "" {
				end, _ = strconv.Atoi(pm[2])
			}
			for j := start; j <= end && j <= 15; j++ {
				periodMask |= 1 << uint(j)
			}
		} else {
			// Fallback for shorthand like "周三 7-8"
			shortRe := regexp.MustCompile(`(\d+)-(\d+)$`)
			if sm := shortRe.FindStringSubmatch(p); len(sm) >= 3 {
				start, _ := strconv.Atoi(sm[1])
				end, _ := strconv.Atoi(sm[2])
				for j := start; j <= end && j <= 15; j++ {
					periodMask |= 1 << uint(j)
				}
			}
		}
		if periodMask == 0 || weekMask == 0 {
			continue
		}
		slots = append(slots, Slot{WeekMask: weekMask, DayOfWeek: day, PeriodMask: periodMask})
	}
	return slots
}

func DetectConflicts(items []Item) []ConflictPair {
	parsed := make([][]Slot, len(items))
	for i, it := range items {
		parsed[i] = ParseSlots(it.ScheduleRaw)
	}
	var conflicts []ConflictPair
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if reason := slotsConflict(parsed[i], parsed[j]); reason != "" {
				conflicts = append(conflicts, ConflictPair{
					AID:    items[i].ID,
					AName:  items[i].Name,
					BID:    items[j].ID,
					BName:  items[j].Name,
					Reason: reason,
				})
			}
		}
	}
	return conflicts
}

func slotsConflict(a, b []Slot) string {
	for _, sa := range a {
		for _, sb := range b {
			if sa.DayOfWeek != sb.DayOfWeek {
				continue
			}
			if (sa.WeekMask&sb.WeekMask) != 0 && (sa.PeriodMask&sb.PeriodMask) != 0 {
				return dayLabel(sa.DayOfWeek) + " 时间重叠"
			}
		}
	}
	return ""
}
