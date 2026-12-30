package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/emersion/go-ical"
)

// Never propagate request or decoder errors: they can contain private URLs
// and event data. Do not forward a subscription token through redirects.
func fetchCalendar(ctx context.Context, raw string) (*ical.Calendar, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(raw), nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" {
		return nil, errors.New("missing or invalid HTTPS subscription")
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("subscription unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("subscription returned non-200 response")
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("unreadable or oversized calendar")
	}
	cal, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil || len(cal.Events()) == 0 {
		return nil, errors.New("invalid or empty calendar")
	}
	return cal, nil
}

var schoolClosure = regexp.MustCompile(`(?i)\b(no[ -]+school|schools?[ -]+(closed|closure|break|holiday|vacation)|break|recess|vacation|no[ -]+classes|non[ -]?instructional[ -]+day)\b`)

func blocked(cal *ical.Calendar, day time.Time, school bool) (bool, error) {
	until := day.AddDate(0, 0, 2)
	covered := false
	for _, e := range cal.Events() {
		if status := e.Props.Get("STATUS"); status != nil && strings.EqualFold(status.Value, "CANCELLED") {
			continue
		}
		if school {
			title, err := e.Props.Text(ical.PropSummary)
			if err != nil {
				return false, errors.New("invalid school event title")
			}
			if !schoolClosure.MatchString(title) {
				continue
			}
		}
		start, err := e.DateTimeStart(day.Location())
		if err != nil || start.IsZero() {
			return false, errors.New("invalid event start")
		}
		end, err := e.DateTimeEnd(day.Location())
		if err != nil || end.Before(start) {
			return false, errors.New("invalid event end")
		}
		if start.Year() == day.Year() {
			covered = true
		}
		// Some feeds, including CalendarLabs, give all-day holidays
		// identical start and end dates. Always block the start date.
		if start.Before(until) && (!start.Before(day) || end.After(day)) {
			return true, nil
		}
		set, err := e.RecurrenceSet(day.Location())
		if err != nil {
			return false, errors.New("invalid recurrence")
		}
		if set != nil {
			next := set.After(day.Add(-end.Sub(start)), end.Equal(start))
			if !next.IsZero() && next.Before(until) {
				return true, nil
			}
		}
	}
	if !school && !covered {
		return false, errors.New("no holidays for current year")
	}
	return false, nil
}

type calendars struct{ holiday, school *ical.Calendar }

func loadCalendars(ctx context.Context) (calendars, error) {
	url, err := os.ReadFile("/etc/maintenance/school_calendar_url")
	if err != nil {
		return calendars{}, errors.New("school calendar secret unavailable")
	}
	holiday, err := fetchCalendar(ctx, os.Getenv("HOLIDAY_CALENDAR_URL"))
	if err != nil {
		return calendars{}, fmt.Errorf("holiday calendar: %w", err)
	}
	school, err := fetchCalendar(ctx, string(url))
	if err != nil {
		return calendars{}, fmt.Errorf("school calendar: %w", err)
	}
	return calendars{holiday, school}, nil
}

func (c calendars) busy(day time.Time) (bool, error) {
	if stop, err := blocked(c.holiday, day, false); err != nil || stop {
		return stop, err
	}
	return blocked(c.school, day, true)
}

func firstMonday(month time.Time) time.Time {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, month.Location())
	return first.AddDate(0, 0, (8-int(first.Weekday()))%7)
}

// Clamp to the last day of the target month instead of rolling into the next.
func deadline(last time.Time) time.Time {
	end := time.Date(last.Year(), last.Month()+3, 0, 0, 0, 0, 0, last.Location())
	return time.Date(end.Year(), end.Month(), min(last.Day(), end.Day()), 0, 0, 0, 0, end.Location())
}

func shouldScrub(day, last time.Time, busy func(time.Time) (bool, error)) (bool, error) {
	monday := firstMonday(day)
	if !last.IsZero() && last.Year() == day.Year() && last.Month() == day.Month() {
		return false, nil
	}
	previousMonth := time.Date(day.Year(), day.Month()-1, 1, 0, 0, 0, 0, day.Location())
	if day.Before(monday) && (last.IsZero() || !last.Before(previousMonth)) {
		return false, nil
	}
	if stop, err := busy(day); err != nil || stop {
		return false, err
	}
	if day.Equal(monday) || last.IsZero() {
		return true, nil
	}
	next := monday
	if day.After(monday) {
		next = firstMonday(monday.AddDate(0, 1, 0))
	}
	if next.After(deadline(last)) {
		return true, nil
	}
	// A clear next first Monday permits skipping this month. Otherwise
	// take the first safe window before the rolling deadline.
	return busy(next)
}

func scrubPlanner(ctx context.Context, now time.Time, dir string) func(string, time.Time) (bool, error) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	load := sync.OnceValues(func() (calendars, error) { return loadCalendars(ctx) })
	return func(pool string, last time.Time) (bool, error) {
		if !last.IsZero() {
			last = last.In(day.Location())
			if day.After(deadline(last)) {
				log.Printf("pool %s past two-month scrub deadline", pool)
			}
		}
		ok, err := shouldScrub(day, last, func(date time.Time) (bool, error) {
			c, err := load()
			if err != nil {
				return false, err
			}
			return c.busy(date)
		})
		if err != nil || !ok {
			return false, err
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return claim(dir, "scrub-"+pool, now)
	}
}
