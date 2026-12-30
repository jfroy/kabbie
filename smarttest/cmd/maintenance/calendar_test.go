package main

import (
	"context"

	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestCalendarWindow(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	for _, tc := range []struct {
		title, dates string
		school, want bool
	}{
		{"New Year's Day Holiday", "DTSTART;VALUE=DATE:20270104\nDTEND;VALUE=DATE:20270104", false, true},
		{"Assembly", "DTSTART;VALUE=DATE:20270104", true, false},
		{"Winter Break", "DTSTART;VALUE=DATE:20261221\nDTEND;VALUE=DATE:20270105", true, true},
		{"Winter Break", "DTSTART;VALUE=DATE:20261221\nDTEND;VALUE=DATE:20270104", true, false},
		{"School Closed", "DTSTART;VALUE=DATE:20270105", true, true},
		{"School Closed", "DTSTART;VALUE=DATE:20270106", true, false},
		{"NO SCHOOL - staff", "DTSTART:20270105T030000Z", true, true},
		{"No School", "DTSTART;VALUE=DATE:20270104\nSTATUS:CANCELLED", true, false},
		{"Spring Break", "DTSTART;VALUE=DATE:20260104\nRRULE:FREQ=YEARLY", true, true},
		{"School Closed", "DTSTART;VALUE=DATE:20260104\nRRULE:FREQ=YEARLY\nEXDATE;VALUE=DATE:20270104", true, false},
	} {
		data := "BEGIN:VCALENDAR\nBEGIN:VEVENT\nSUMMARY:" + tc.title + "\n" + tc.dates + "\nEND:VEVENT\nEND:VCALENDAR\n"
		cal, err := ical.NewDecoder(strings.NewReader(data)).Decode()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := blocked(cal, day, tc.school); err != nil || got != tc.want {
			t.Errorf("%v: got %v,%v", tc, got, err)
		}
	}
}

func TestCalendarErrorRedaction(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, url := range []string{"", "http://example.org/private", "https://example.org/private", "https://%/private"} {
		if _, err := fetchCalendar(ctx, url); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe error handling")
		}
	}
}

func TestScrubCalendar(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	date := func(s string) time.Time {
		d, err := time.ParseInLocation("2006-01-02", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, tc := range []struct {
		name, last, day, blocks string
		want                    bool
	}{
		{"first Monday", "2026-12-23", "2027-01-04", "", true},
		{"prior weekend", "2026-12-23", "2027-01-03", "", false},
		{"first blocked", "2026-12-23", "2027-01-04", "2027-01-04", false},
		{"single cancellation", "2026-12-23", "2027-01-05", "2027-01-04", false},
		{"second Monday not a retry", "2026-12-23", "2027-01-11", "2027-01-04", false},
		{"two blocks", "2026-12-23", "2027-01-05", "2027-01-04 2027-02-01", true},
		{"still blocked", "2026-12-23", "2027-01-05", "2027-01-04 2027-01-05 2027-02-01", false},
		{"no duplicate", "2027-01-05", "2027-01-06", "2027-02-01", false},
		{"next first", "2026-12-23", "2027-02-01", "2027-01-04", true},
		{"next first too late", "2027-03-01", "2027-04-06", "2027-04-05", true},
		{"on deadline", "2027-03-03", "2027-04-06", "2027-04-05", false},
		{"overdue blackout", "2026-12-23", "2027-02-24", "2027-02-24", false},
		{"overdue clear", "2026-12-23", "2027-02-25", "", true},
		{"due before Monday", "2027-03-01", "2027-05-01", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := shouldScrub(date(tc.day), date(tc.last), func(d time.Time) (bool, error) {
				return strings.Contains(tc.blocks, d.Format("2006-01-02")), nil
			})
			if err != nil || got != tc.want {
				t.Fatal(got, err)
			}
		})
	}
	if !deadline(date("2026-12-31")).Equal(date("2027-02-28")) {
		t.Fatal("end of month")
	}
}
