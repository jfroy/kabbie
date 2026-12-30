package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	for _, tc := range []struct{ at, smart, zfs string }{
		{"2027-01-01T02:00:00Z", "", "scrub"},
		{"2027-01-04T02:00:00-08:00", "", "scrub"},
		{"2027-01-11T02:00:00-08:00", "", "scrub"},
		{"2027-07-05T02:00:00-07:00", "", "scrub"},
		{"2027-02-01T02:59:59Z", "", "scrub"},
		{"2027-02-01T03:00:00Z", "", ""},
		{"2027-01-03T00:00:00Z", "", ""},
		{"2027-01-10T00:00:00Z", "long", ""},
		{"2027-01-11T19:30:00-05:00", "long", ""},
		{"2027-01-14T00:59:59Z", "long", ""},
		{"2027-01-14T01:00:00Z", "", ""},
		{"2027-01-15T00:00:00Z", "", ""},
		{"2027-01-17T00:00:00Z", "long", ""},
		{"2027-02-14T00:00:00Z", "long", ""},
		{"2027-01-02T04:30:00Z", "short", ""},
		{"2027-01-03T04:30:00Z", "", ""},
	} {
		at, err := time.Parse(time.RFC3339, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		if due("smart", at) != tc.smart || due("zfs", at) != tc.zfs {
			t.Errorf("bad schedule at %s", tc.at)
		}
	}
}

func slotTime(serial string) time.Time {
	_, at := nextSMART(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), serial, -1)
	return at
}

func TestQuarterlySpacing(t *testing.T) {
	// Cover every weekday alignment, including leap years.
	last := map[int]time.Time{}
	count := 0
	for at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); at.Year() < 2055; at = at.AddDate(0, 0, 1) {
		if due("smart", at) != "long" {
			continue
		}
		day := slotAt(at)
		if day < 0 || day >= 18 || at.Day() < 8 || at.Day() > 25 {
			t.Fatalf("unexpected long test at %v", at)
		}
		if prev := last[day]; !prev.IsZero() {
			gap := at.Sub(prev)
			if gap != 91*24*time.Hour && gap != 98*24*time.Hour && gap != 84*24*time.Hour {
				t.Fatalf("unexpected gap between %v and %v", prev, at)
			}
		}
		last[day] = at
		count++
	}
	if count != 28*4*18 || len(last) != 18 {
		t.Fatalf("got %d batches", count)
	}
}

func TestClaim(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		task string
		at   time.Time
		want bool
	}{
		{"scrub", now, true}, {"scrub", now.Add(time.Minute), false}, {"short", now, true}, {"scrub", now.AddDate(0, 1, 0), true},
	} {
		ok, err := claim(dir, tc.task, tc.at)
		if err != nil || ok != tc.want {
			t.Fatalf("%v: %v %v", tc, ok, err)
		}
	}
}

func TestScrub(t *testing.T) {
	const pools = `{"pools":{
 "a":{"state":"ONLINE"},
 "b":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"FINISHED","start_time":"1798010227"}},
 "c":{"state":"ONLINE","scan_stats":{"function":"RESILVER","state":"SCANNING"}},
 "d":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"SCANNING","scrub_pause":"123"}},
 "e":{"state":"ONLINE","scan_stats":{"state":"PAUSED"}},
 "f":{"state":"DEGRADED"},
 "g":{"state":"ONLINE","scan_stats":{"state":"UNKNOWN"}}
 }}`
	var started []string
	run := func(name string, args ...string) ([]byte, error) {
		if name != "chroot" || len(args) != 4 || args[0] != "/host" || args[1] != "/usr/local/sbin/zpool" {
			t.Fatalf("unexpected %s %v", name, args)
		}
		if args[2] == "status" && args[3] == "-jp" {
			return []byte(pools), nil
		}
		if args[2] != "scrub" {
			t.Fatalf("unexpected %v", args)
		}
		started = append(started, args[3])
		if args[3] == "a" {
			return nil, errors.New("read-only pool")
		}
		return nil, nil
	}
	if err := scrub(run, true, nil); err != nil || len(started) != 0 {
		t.Fatal("check started work", err, started)
	}
	if err := scrub(run, false, func(name string, last time.Time) (bool, error) {
		if name == "b" && last.Unix() != 1798010227 {
			t.Fatal(last)
		}
		return true, nil
	}); err == nil || !reflect.DeepEqual(started, []string{"a", "b"}) {
		t.Fatal(err, started)
	}
	for _, bad := range []string{"{}", "invalid"} {
		if err := scrub(func(string, ...string) ([]byte, error) { return []byte(bad), nil }, false, nil); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestSmart(t *testing.T) {
	disks := []string{"broken", "active", "unsupported", "unknown", "other", "first", "alias", "last"}
	var started []string
	run := func(name string, args ...string) ([]byte, error) {
		disk := args[len(args)-1]
		if name != "smartctl" {
			t.Fatal(name)
		}
		if args[1] == "-t" {
			started = append(started, strings.Join(args, " "))
			if disk == "first" {
				return nil, errors.New("failed to start")
			}
			return nil, nil
		}
		if strings.Join(args[:3], " ") != "-j -i -c" {
			t.Fatal(args)
		}
		if disk == "broken" {
			return nil, errors.New("device removed")
		}
		serial, protocol, status := disk, "ATA", "0"
		switch disk {
		case "active":
			status = "249"
		case "unknown":
			status = "null"
		case "alias":
			serial = "first"
		case "other":
			protocol = "SCSI"
		}
		return []byte(fmt.Sprintf(`{"serial_number":%q,"device":{"protocol":%q},"ata_smart_data":{"self_test":{"status":{"value":%s}},"capabilities":{"self_tests_supported":%t}}}`, serial, protocol, status, disk != "unsupported")), nil
	}
	if err := (dispatch{}).testDisks(run, disks, "", time.Time{}, true); err == nil || len(started) != 0 {
		t.Fatal("check", started, err)
	}
	err := (dispatch{}).testDisks(run, disks, "short", time.Time{}, false)
	if err == nil || !strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), "failed to start") || !reflect.DeepEqual(started, []string{"-j -t short first", "-j -t short last"}) {
		t.Fatal(started, err)
	}
	for day, want := range map[time.Time][]string{
		slotTime("first"): {"-j -t long first"},
		slotTime("three"): {"-j -t long three"},
		slotTime("one"):   {"-j -t long one"},
	} {
		started = nil
		// One failed probe must not move other drives to a different batch.
		err := (dispatch{}).testDisks(run, []string{"one", "first", "broken", "alias", "three"}, "long", day, false)
		if err == nil || !reflect.DeepEqual(started, want) {
			t.Fatalf("%s: %v %v", day, started, err)
		}
	}
}

func TestNVMeStart(t *testing.T) {
	for _, kind := range []string{"short", "long"} {
		var starts []string
		run := func(name string, args ...string) ([]byte, error) {
			disk := args[len(args)-1]
			if args[1] == "-t" {
				starts = append(starts, strings.Join(args, " "))
				return nil, nil
			}
			if strings.Join(args[:len(args)-1], " ") != "-j -i -c -A -l selftest" {
				t.Fatal(args)
			}
			op := 0
			if disk == "busy" {
				op = 2
			}
			return []byte(fmt.Sprintf(`{"serial_number":%q,"device":{"protocol":"NVMe"},"nvme_optional_admin_commands":{"self_test":%t},"nvme_self_test_log":{"current_self_test_operation":{"value":%d}}}`, disk, disk != "unsupported", op)), nil
		}
		for _, disks := range [][]string{nil, {"busy", "unsupported", "nvme0", "nvme0"}} {
			if err := (dispatch{}).testDisks(run, disks, kind, slotTime("nvme0"), false); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(starts, []string{"-j -t " + kind + " nvme0"}) {
			t.Fatal(starts)
		}
	}
}

func TestBridge(t *testing.T) {
	at := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		slot, days  int
		known, want bool
	}{
		{0, 0, false, true}, {3, 101, true, false}, {6, 99, true, true}, {12, 99, true, true},
		{7, 99, true, false}, {6, 98, false, false}, {6, 97, true, false},
	} {
		if extendedDue(at, tc.slot, tc.days*86400, tc.known) != tc.want {
			t.Error(tc)
		}
	}
}

func TestOneRegularSlotPerQuarter(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for slot := 0; slot < 18; slot++ {
		last := time.Time{}
		for q := 0; q < 40; q++ {
			runs := 0
			for d := start.AddDate(0, 3*q, 0); d.Before(start.AddDate(0, 3*(q+1), 0)); d = d.AddDate(0, 0, 1) {
				if extendedDue(d, slot, int(d.Sub(last).Seconds()), !last.IsZero()) {
					runs++
					last = d
				}
			}
			if runs != 1 {
				t.Fatalf("slot %d quarter %d got %d", slot, q, runs)
			}
		}
	}
}
