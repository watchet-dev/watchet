package hostmetrics

import "time"

type admissionWindow struct {
	floor, ceiling int64
}

func newAdmissionWindow(now time.Time, rawHours int, prunedBefore int64) admissionWindow {
	retention := time.Duration(min(24, rawHours)) * time.Hour
	oldestMinute := now.Add(-retention).Truncate(time.Minute).Unix()
	return admissionWindow{
		floor:   max(oldestMinute+60, prunedBefore),
		ceiling: now.Add(5 * time.Minute).Unix(),
	}
}

func (w admissionWindow) allows(ts int64) bool {
	return ts >= w.floor && ts <= w.ceiling
}
