package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"smarttest/internal/history"
)

// Use the same UTC slots and stable serial assignment as the dispatcher.
func nextSMART(now time.Time, serial string, age int) (short, extended time.Time) {
	day := now.UTC().Truncate(24 * time.Hour)
	slot := longSlot(serial)
	for short.IsZero() || extended.IsZero() {
		if at := day.Add(4 * time.Hour); short.IsZero() && at.After(now) && due("smart", at) == "short" {
			short = at
		}
		if extended.IsZero() && day.After(now) && extendedDue(day, slot, age+int(day.Sub(now).Seconds()), age >= 0) {
			extended = day
		}
		day = day.AddDate(0, 0, 1)
	}
	return
}

type scheduleLog map[string]string

func (l scheduleLog) changed(key, msg string) {
	if l[key] != msg {
		log.Printf("%s: %s", key, msg)
		l[key] = msg
	}
}

func (l scheduleLog) smart(now time.Time, instance, dir string) history.Schedule {
	return func(buf *bytes.Buffer, serial string, age int) {
		short, long := nextSMART(now, serial, age)
		if _, err := os.Stat(pending(dir, serial)); err == nil {
			long = now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
			for !retryTime(long) {
				long = long.Add(24 * time.Hour)
			}
		}
		l.changed("SMART "+serial, fmt.Sprintf("next short %s, next extended %s", short.Format(time.RFC3339), long.Format(time.RFC3339)))
		for _, slot := range []struct {
			kind string
			at   time.Time
		}{{"short", short}, {"extended", long}} {
			fmt.Fprintf(buf, "smart_selftest_next_timestamp_seconds{instance=%q,serial_number=%q,test_type=%q} %d\n", instance, serial, slot.kind, slot.at.Unix())
		}
	}
}

// Forecast only. Never invoke a claim or a maintenance command.
func nextScrub(c calendars, now, last time.Time) (time.Time, string, error) {
	loc := now.Location()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if !last.IsZero() {
		last = last.In(loc)
	}
	skipped := ""
	for i := 0; i < 100; i++ {
		at := time.Date(day.Year(), day.Month(), day.Day(), 2, 0, 0, 0, loc)
		if at.After(now) && at.Hour() == 2 {
			ok, err := shouldScrub(day, last, c.busy)
			if err != nil {
				return time.Time{}, skipped, err
			}
			if ok {
				return at, skipped, nil
			}
			if day.Equal(firstMonday(day)) && (last.IsZero() || last.Before(day)) {
				reason, err := c.reason(day)
				if err != nil {
					return time.Time{}, skipped, err
				}
				if reason != "" {
					skipped += fmt.Sprintf("skip %s (%s scheduled or following day); ", day.Format(time.DateOnly), reason)
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, skipped, nil
}

func (c calendars) validate(now time.Time) (int, error) {
	count := 0
	for _, e := range c.school.Events() {
		if cancelled(e) {
			continue
		}
		match, err := closure(e)
		if err != nil {
			return 0, err
		}
		if match {
			count++
		}
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, school := range []bool{false, true} {
		cal := c.holiday
		if school {
			cal = c.school
		}
		if _, err := blocked(cal, today, school); err != nil {
			return 0, err
		}
	}
	return count, nil
}

type calendarMonitor struct {
	nextRefresh, lastSuccess time.Time
	feeds                    calendars
	closures                 int
	healthy                  bool
	logs                     scheduleLog
}

func (m *calendarMonitor) report(ctx context.Context, now time.Time, run command, instance, url string) error {
	var buf bytes.Buffer
	var errs []error
	if !now.Before(m.nextRefresh) {
		feeds, err := loadCalendars(ctx)
		if err == nil {
			m.closures, err = feeds.validate(now)
		}
		m.healthy = err == nil
		m.nextRefresh = now.Add(15 * time.Minute)
		if err != nil {
			errs = append(errs, err)
		} else {
			m.feeds = feeds
			m.lastSuccess = now
			m.nextRefresh = now.Add(time.Hour)
			log.Printf("calendar refresh succeeded: %d school closure events", m.closures)
		}
	}
	success := 0
	if m.healthy {
		success = 1
		fmt.Fprintf(&buf, "zfs_school_closure_events{instance=%q} %d\n", instance, m.closures)
		err := visitPools(run, func(name string, last time.Time) error {
			at, skips, err := nextScrub(m.feeds, now, last)
			if err != nil {
				return err
			}
			message := "no clear scrub window within 100 days"
			var stamp int64
			if !at.IsZero() {
				message = "next scrub " + at.Format(time.RFC3339)
				stamp = at.Unix()
			}
			m.logs.changed("pool "+name, skips+message)
			fmt.Fprintf(&buf, "zfs_scrub_next_timestamp_seconds{instance=%q,pool=%q} %d\n", instance, name, stamp)
			return nil
		})
		errs = append(errs, err)
	}
	fmt.Fprintf(&buf, "zfs_calendar_refresh_success{instance=%q} %d\n", instance, success)
	var stamp int64
	if !m.lastSuccess.IsZero() {
		stamp = m.lastSuccess.Unix()
	}
	fmt.Fprintf(&buf, "zfs_calendar_last_success_timestamp_seconds{instance=%q} %d\n", instance, stamp)
	if url != "" {
		errs = append(errs, history.Publish(url, &buf))
	}
	return errors.Join(errs...)
}
