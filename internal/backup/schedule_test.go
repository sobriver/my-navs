package backup

import (
	"encoding/json"
	"testing"
	"time"
)

func TestScheduleUsesSystemTimezoneForExistingTask(t *testing.T) {
	original := time.Local
	time.Local = time.FixedZone("system", 8*60*60)
	t.Cleanup(func() { time.Local = original })

	var task backupTask
	if err := json.Unmarshal([]byte(`{"Cron":"0 3 * * *","Zone":"UTC"}`), &task); err != nil {
		t.Fatal(err)
	}
	schedule, err := task.schedule()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.December, 9, 1, 0, 0, 0, time.Local)
	want := time.Date(2026, time.December, 9, 3, 0, 0, 0, time.Local)
	if got := schedule.Next(start); !got.Equal(want) {
		t.Fatalf("next run = %v, want %v", got, want)
	}
}
