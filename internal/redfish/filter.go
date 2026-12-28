package redfish

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var durationRe = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)([smhdw])$`)

// ClockTime represents a local wall-clock time filter.
type ClockTime struct {
	Hour       int
	Minute     int
	Second     int
	HasSeconds bool
}

// LogFilter filters log entries strictly in local time.
type LogFilter struct {
	Start        *time.Time
	End          *time.Time
	EndExclusive bool
	ExactDate    *time.Time
	Clock        *ClockTime
}

// IsActive reports whether any time filter constraint is set.
func (f LogFilter) IsActive() bool {
	return f.Start != nil || f.End != nil || f.ExactDate != nil || f.Clock != nil
}

// Matches checks whether a raw log timestamp matches the filter in local time.
func (f LogFilter) Matches(timestamp string) bool {
	if !f.IsActive() {
		return true
	}
	moment, ok := ParseLogTime(timestamp)
	if !ok {
		return false
	}
	local := moment.Local()
	if f.ExactDate != nil {
		ey, em, ed := f.ExactDate.Local().Date()
		ly, lm, ld := local.Date()
		if ly != ey || lm != em || ld != ed {
			return false
		}
	}
	if f.Clock != nil {
		if local.Hour() != f.Clock.Hour || local.Minute() != f.Clock.Minute {
			return false
		}
		if f.Clock.HasSeconds && local.Second() != f.Clock.Second {
			return false
		}
	}
	if f.Start != nil && local.Before(f.Start.Local()) {
		return false
	}
	if f.End != nil {
		endLocal := f.End.Local()
		if f.EndExclusive {
			if !local.Before(endLocal) {
				return false
			}
		} else {
			if local.After(endLocal) {
				return false
			}
		}
	}
	return true
}

// FilterInput holds raw string inputs from the Log Center filter panel.
type FilterInput struct {
	ExactDate string // YYYY-MM-DD
	ExactTime string // H:mm, HH:mm, H:mm:ss, HH:mm:ss
	StartDate string // YYYY-MM-DD
	StartTime string // optional
	EndDate   string // YYYY-MM-DD
	EndTime   string // optional
	Duration  string // e.g. 30s, 10m, 2h, 7d, 1w
}

// BuildFilter validates and parses user filter inputs in local time.
func BuildFilter(in FilterInput, now time.Time) (LogFilter, error) {
	exactDateStr := strings.TrimSpace(in.ExactDate)
	exactTimeStr := strings.TrimSpace(in.ExactTime)
	startDateStr := strings.TrimSpace(in.StartDate)
	startTimeStr := strings.TrimSpace(in.StartTime)
	endDateStr := strings.TrimSpace(in.EndDate)
	endTimeStr := strings.TrimSpace(in.EndTime)
	durStr := strings.TrimSpace(in.Duration)

	hasExact := exactDateStr != "" || exactTimeStr != ""
	hasRange := startDateStr != "" || startTimeStr != "" || endDateStr != "" || endTimeStr != "" || durStr != ""
	if hasExact && hasRange {
		return LogFilter{}, fmt.Errorf("exact date/time cannot be combined with start, end, or duration")
	}
	if (startDateStr == "" && startTimeStr != "") || (endDateStr == "" && endTimeStr != "") {
		return LogFilter{}, fmt.Errorf("start/end times require their corresponding dates (YYYY-MM-DD)")
	}

	if hasExact {
		var exactDate *time.Time
		if exactDateStr != "" {
			d, err := parseDate(exactDateStr)
			if err != nil {
				return LogFilter{}, fmt.Errorf("invalid exact date (use YYYY-MM-DD): %s", exactDateStr)
			}
			exactDate = &d
		}
		if exactTimeStr == "" && exactDate != nil {
			start := *exactDate
			end := start.AddDate(0, 0, 1)
			return LogFilter{Start: &start, End: &end, EndExclusive: true}, nil
		}
		clock, err := parseClock(exactTimeStr)
		if err != nil {
			return LogFilter{}, fmt.Errorf("time must use H:mm, HH:mm, H:mm:ss, or HH:mm:ss")
		}
		return LogFilter{ExactDate: exactDate, Clock: &clock}, nil
	}

	var start, end *time.Time
	endExclusive := false
	if startDateStr != "" {
		d, err := parseDate(startDateStr)
		if err != nil {
			return LogFilter{}, fmt.Errorf("invalid start date (use YYYY-MM-DD): %s", startDateStr)
		}
		if startTimeStr != "" {
			c, err := parseClock(startTimeStr)
			if err != nil {
				return LogFilter{}, fmt.Errorf("start time must use H:mm or HH:mm[:ss]")
			}
			d = time.Date(d.Year(), d.Month(), d.Day(), c.Hour, c.Minute, c.Second, 0, time.Local)
		}
		start = &d
	}
	if endDateStr != "" {
		d, err := parseDate(endDateStr)
		if err != nil {
			return LogFilter{}, fmt.Errorf("invalid end date (use YYYY-MM-DD): %s", endDateStr)
		}
		if endTimeStr != "" {
			c, err := parseClock(endTimeStr)
			if err != nil {
				return LogFilter{}, fmt.Errorf("end time must use H:mm or HH:mm[:ss]")
			}
			d = time.Date(d.Year(), d.Month(), d.Day(), c.Hour, c.Minute, c.Second, 0, time.Local)
		} else {
			d = d.AddDate(0, 0, 1)
			endExclusive = true
		}
		end = &d
	}
	if durStr != "" {
		if start != nil && end != nil {
			return LogFilter{}, fmt.Errorf("specify duration with either start or end, not both")
		}
		dur, err := parseDuration(durStr)
		if err != nil {
			return LogFilter{}, err
		}
		switch {
		case start != nil:
			e := start.Add(dur)
			end = &e
		case end != nil:
			s := end.Add(-dur)
			start = &s
		default:
			e := now.Local()
			s := e.Add(-dur)
			start = &s
			end = &e
		}
		endExclusive = false
	}
	if start != nil && end != nil && start.After(*end) {
		return LogFilter{}, fmt.Errorf("start time cannot be later than end time")
	}
	return LogFilter{Start: start, End: end, EndExclusive: endExclusive}, nil
}

func parseDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", s, time.Local)
}

// parseClock accepts flexible 1- or 2-digit hours (e.g., "9:30", "09:30", "9:30:05", "23:59:59").
func parseClock(s string) (ClockTime, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 && len(parts) != 3 {
		return ClockTime{}, fmt.Errorf("invalid clock format")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return ClockTime{}, fmt.Errorf("invalid hour")
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return ClockTime{}, fmt.Errorf("invalid minute")
	}
	sec := 0
	hasSec := false
	if len(parts) == 3 {
		sec, err = strconv.Atoi(parts[2])
		if err != nil || sec < 0 || sec > 59 {
			return ClockTime{}, fmt.Errorf("invalid second")
		}
		hasSec = true
	}
	return ClockTime{Hour: h, Minute: m, Second: sec, HasSeconds: hasSec}, nil
}

func parseDuration(s string) (time.Duration, error) {
	m := durationRe.FindStringSubmatch(s)
	if len(m) != 3 {
		return 0, fmt.Errorf("duration must be 30s, 10m, 2h, 7d, or 1w and greater than zero")
	}
	amount, err := strconv.ParseFloat(m[1], 64)
	if err != nil || amount <= 0 {
		return 0, fmt.Errorf("duration must be greater than zero")
	}
	var mult float64
	switch strings.ToLower(m[2]) {
	case "s":
		mult = 1
	case "m":
		mult = 60
	case "h":
		mult = 3600
	case "d":
		mult = 86400
	case "w":
		mult = 604800
	default:
		return 0, fmt.Errorf("invalid duration unit")
	}
	return time.Duration(amount * mult * float64(time.Second)), nil
}
