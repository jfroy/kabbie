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

var schoolClosure = regexp.MustCompile(`(?i)\b(closed|closures?|no[ -]+school|schools?[ -]+holiday|break|recess|vacation|no[ -]+classes|non[ -]?instructional[ -]+day)\b`)

func closure(e ical.Event) (bool, error) {
	title, err := e.Props.Text(ical.PropSummary)
	if err != nil {
		return false, errors.New("invalid school event title")
	}
	return schoolClosure.MatchString(title), nil
}

func cancelled(e ical.Event) bool {
	status := e.Props.Get("STATUS")
	return status != nil && strings.EqualFold(status.Value, "CANCELLED")
}

func blocked(cal *ical.Calendar, day time.Time, school bool) (bool, error) {
	until := day.AddDate(0, 0, 2)
	covered, overlap := false, false
	for _, e := range cal.Events() {
		if cancelled(e) {
			continue
		}
		if school {
			match, err := closure(e)
			if err != nil {
				return false, err
			}
			if !match {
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
			overlap = true
		}
		set, err := e.RecurrenceSet(day.Location())
		if err != nil {
			return false, errors.New("invalid recurrence")
		}
		if set != nil {
			next := set.After(day.Add(-end.Sub(start)), end.Equal(start))
			if !next.IsZero() && next.Before(until) {
				overlap = true
			}
		}
	}
	if !school && !covered {
		return false, errors.New("no holidays for current year")
	}
	return overlap, nil
}

type calendars struct{ holiday, school *ical.Calendar }

func loadCalendars(ctx context.Context) (calendars, error) {
	url := os.Getenv("SCHOOL_CALENDAR_URL")
	if strings.TrimSpace(url) == "" {
		return calendars{}, errors.New("school calendar secret unavailable")
	}
	holiday, err := fetchCalendar(ctx, os.Getenv("HOLIDAY_CALENDAR_URL"))
	if err != nil {
		return calendars{}, fmt.Errorf("holiday calendar: %w", err)
	}
	school, err := fetchCalendar(ctx, url)
	if err != nil {
		return calendars{}, fmt.Errorf("school calendar: %w", err)
	}
	return calendars{holiday, school}, nil
}

func (c calendars) busy(day time.Time) (bool, error) {
	reason, err := c.reason(day)
	return reason != "", err
}

func (c calendars) reason(day time.Time) (string, error) {
	if stop, err := blocked(c.holiday, day, false); err != nil {
		return "", err
	} else if stop {
		return "holiday", nil
	}
	if stop, err := blocked(c.school, day, true); err != nil {
		return "", err
	} else if stop {
		return "school closure", nil
	}
	return "", nil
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

func scrubPlanner(ctx context.Context, now time.Time, dir string, run command, aware bool) func(string, time.Time) (bool, error) {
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
			reason, err := c.reason(date)
			if reason != "" && date.Equal(day) {
				log.Printf("skip scrub on %s for %s: %s on scheduled or following day", pool, date.Format(time.DateOnly), reason)
			}
			return reason != "", err
		})
		if err != nil || !ok {
			return false, err
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if aware {
			if err := checkMembers(run, pool); err != nil {
				return false, err
			}
		}
		return claim(dir, "scrub-"+pool, now)
	}
}
