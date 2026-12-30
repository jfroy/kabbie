package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func fixture(t *testing.T, events ...string) *ical.Calendar {
	t.Helper()
	var s strings.Builder
	s.WriteString("BEGIN:VCALENDAR\n")
	for _, event := range events {
		s.WriteString("BEGIN:VEVENT\n" + event + "\nEND:VEVENT\n")
	}
	s.WriteString("END:VCALENDAR\n")
	cal, err := ical.NewDecoder(strings.NewReader(s.String())).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return cal
}

func TestSchedulePreview(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 6, 12, 0, 0, 0, loc)
	last := time.Date(2027, 1, 4, 2, 0, 0, 0, loc)
	feeds := calendars{fixture(t, "DTSTART;VALUE=DATE:20270101"), fixture(t,
		"SUMMARY:Center CLOSED - staff day\nDTSTART;VALUE=DATE:20270202",
		"SUMMARY:Holiday concert\nDTSTART;VALUE=DATE:20270301",
		"SUMMARY:Closed\nSTATUS:CANCELLED\nDTSTART;VALUE=DATE:20270301")}
	if n, err := feeds.validate(now); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	at, why, err := nextScrub(feeds, now, last)
	if err != nil || at.Format(time.RFC3339) != "2027-03-01T02:00:00-08:00" || !strings.Contains(why, "school closure") || strings.Contains(why, "staff") {
		t.Fatal(at, why, err)
	}
	feeds.school = fixture(t, "SUMMARY:Closed\nDTSTART;VALUE=DATE:20270201", "SUMMARY:Closed\nDTSTART;VALUE=DATE:20270301")
	at, _, err = nextScrub(feeds, time.Date(2027, 2, 1, 10, 0, 0, 0, loc), last)
	if err != nil || at.Day() != 2 || at.Month() != 2 {
		t.Fatal(at, err)
	}
}

func TestSMARTPreview(t *testing.T) {
	now := time.Date(2027, 1, 2, 4, 0, 0, 0, time.UTC)
	for _, serial := range []string{"one", "three", "first"} {
		short, long := nextSMART(now, serial, -1)
		if short.Day() != 9 || short.Hour() != 4 || slotAt(long) != longSlot(serial) || long.Month() > 3 {
			t.Fatal(short, long)
		}
		_, following := nextSMART(long, serial, 0)
		if following.Month() != long.Month()+3 {
			t.Fatal(following)
		}
		var buf bytes.Buffer
		scheduleLog{}.smart(now, "node", t.TempDir())(&buf, serial, -1)
		if strings.Count(buf.String(), "smart_selftest_next_timestamp_seconds{") != 2 {
			t.Fatal(buf.String())
		}
	}
}

func TestMonitor(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	reports := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { b, _ := io.ReadAll(r.Body); reports <- string(b) }))
	defer srv.Close()
	m := calendarMonitor{healthy: true, logs: scheduleLog{}, closures: 1, lastSuccess: now, nextRefresh: now.Add(time.Hour),
		feeds: calendars{fixture(t, "DTSTART;VALUE=DATE:20270101"), fixture(t, "SUMMARY:Closed\nDTSTART;VALUE=DATE:20270115")}}
	run := func(name string, args ...string) ([]byte, error) {
		if name != "chroot" || len(args) != 4 || args[2] != "status" {
			t.Fatal("unexpected command", name, args)
		}
		return []byte(`{"pools":{"test":{"state":"ONLINE"}}}`), nil
	}
	if err := m.report(t.Context(), now, run, "node", srv.URL); err != nil {
		t.Fatal(err)
	}
	body := <-reports
	for _, line := range []string{`zfs_calendar_refresh_success{instance="node"} 1`, `zfs_school_closure_events{instance="node"} 1`, `zfs_scrub_next_timestamp_seconds{instance="node",pool="test"} 1799028000`} {
		if !strings.Contains(body, line) {
			t.Fatal(body)
		}
	}
	t.Setenv("SCHOOL_CALENDAR_URL", "")
	if err := m.report(t.Context(), now.Add(time.Hour), run, "node", srv.URL); err == nil {
		t.Fatal("accepted missing secret")
	}
	body = <-reports
	if !strings.Contains(body, `zfs_calendar_refresh_success{instance="node"} 0`) || strings.Contains(body, "next_timestamp") || !m.lastSuccess.Equal(now) {
		t.Fatal(body)
	}
}
