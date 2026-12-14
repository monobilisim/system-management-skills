package tools

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// timeKeys are Zabbix get parameters that hold a Unix time. The skills write them as "now",
// "now-24h", a date or a Unix time; Zabbix wants a Unix time.
var timeKeys = []string{"time_from", "time_till"}

// ParsePeriod reads "30m", "1h", "24h", "7d", "2w". Plain numbers are seconds.
func ParsePeriod(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty period")
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return time.Duration(n) * time.Second, nil
	}
	unit := s[len(s)-1]
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("period %q: use a number and s, m, h, d or w, such as 24h or 7d", s)
	}
	switch unit {
	case 's':
		return time.Duration(n) * time.Second, nil
	case 'm':
		return time.Duration(n) * time.Minute, nil
	case 'h':
		return time.Duration(n) * time.Hour, nil
	case 'd':
		return time.Duration(n) * 24 * time.Hour, nil
	case 'w':
		return time.Duration(n) * 7 * 24 * time.Hour, nil
	}
	return 0, fmt.Errorf("period %q: use a number and s, m, h, d or w, such as 24h or 7d", s)
}

// ParseTime reads "now", "now-24h", a Unix time, "2006-01-02", "2006-01-02 15:04",
// "2006-01-02T15:04:05" (in loc) or RFC 3339.
func ParseTime(v any, now time.Time, loc *time.Location) (int64, error) {
	switch t := v.(type) {
	case float64:
		return int64(t), nil
	case int64:
		return t, nil
	case int:
		return int64(t), nil
	case string:
		s := strings.TrimSpace(t)
		if strings.HasPrefix(s, "now") {
			return relativeTime(s, now, loc)
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, nil
		}
		if ts, err := time.Parse(time.RFC3339, s); err == nil {
			return ts.Unix(), nil
		}
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
			if ts, err := time.ParseInLocation(layout, s, loc); err == nil {
				return ts.Unix(), nil
			}
		}
		return 0, fmt.Errorf("time %q: use now, now-24h, a date such as 2026-01-31 or 2026-01-31 08:00, or a Unix time", s)
	}
	return 0, fmt.Errorf("time %v: use now, now-24h, a date or a Unix time", v)
}

// resolveTimes rewrites time_from and time_till of params to Unix times.
func resolveTimes(params map[string]any, now time.Time, loc *time.Location) error {
	for _, k := range timeKeys {
		v, ok := params[k]
		if !ok {
			continue
		}
		if _, isString := v.(string); !isString {
			continue
		}
		ts, err := ParseTime(v, now, loc)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		params[k] = strconv.FormatInt(ts, 10)
	}
	return nil
}

// localTime formats a Unix time in ISO 8601 with the zone.
func localTime(unix int64, loc *time.Location) string {
	return time.Unix(unix, 0).In(loc).Format(time.RFC3339)
}

// relativeTime reads "now", "now-24h", "now/d" and "now-3d/d": an optional offset back from now,
// then an optional rounding down to the start of the hour (/h), day (/d) or ISO week (/w) in loc.
func relativeTime(s string, now time.Time, loc *time.Location) (int64, error) {
	rest := strings.TrimPrefix(s, "now")
	round := ""
	if i := strings.LastIndexByte(rest, '/'); i >= 0 {
		rest, round = rest[:i], rest[i+1:]
	}
	t := now.In(loc)
	if rest != "" {
		offset, ok := strings.CutPrefix(rest, "-")
		if !ok {
			return 0, fmt.Errorf("time %q: use now, now-24h or now-3d/d", s)
		}
		d, err := ParsePeriod(offset)
		if err != nil {
			return 0, err
		}
		t = t.Add(-d)
	}
	switch round {
	case "":
	case "h":
		t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
	case "d":
		t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	case "w":
		t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		t = t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
	default:
		return 0, fmt.Errorf("time %q: round with /h, /d or /w", s)
	}
	return t.Unix(), nil
}
