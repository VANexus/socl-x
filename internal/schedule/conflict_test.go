package schedule

import "testing"

func TestDetectConflicts(t *testing.T) {
	items := []Item{
		{ID: "a", Name: "数理统计", ScheduleRaw: "1-16单周 星期三 7-8节"},
		{ID: "b", Name: "党史(双周)", ScheduleRaw: "1-16双周 星期三 7-8节"},
		{ID: "c", Name: "大学英语", ScheduleRaw: "1-16周 星期三 7-8节"},
	}
	conflicts := DetectConflicts(items)
	if len(conflicts) != 2 {
		t.Fatalf("expected 2 conflicts (a-c, b-c), got %+v", conflicts)
	}
	for _, cp := range conflicts {
		if (cp.AID == "a" && cp.BID == "b") || (cp.AID == "b" && cp.BID == "a") {
			t.Fatalf("odd and even week courses should not conflict: %+v", cp)
		}
	}
}
