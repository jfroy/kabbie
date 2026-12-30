// Command maintenance runs one kind of host maintenance per DaemonSet.
package main

import (
	"context"
	"errors"
	"flag"
	"hash/fnv"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"smarttest/internal/history"
)

// Space extended tests 48 hours apart between Saturday short tests.
// Serial-based assignment survives reordering, hotplug and probe failures.
var longDays = [...]time.Weekday{time.Sunday, time.Tuesday, time.Thursday}

func longDay(serial string) time.Weekday {
	h := fnv.New64a()
	h.Write([]byte(serial))
	return longDays[h.Sum64()%uint64(len(longDays))]
}

func longHour(t time.Time) bool {
	if (t.Month()-1)%3 != 0 || t.Hour() != 0 {
		return false
	}
	// The second Sunday and the following Tuesday and Thursday.
	sunday := t.Day() - int(t.Weekday())
	return sunday >= 8 && sunday <= 14 && slices.Contains(longDays[:], t.Weekday())
}

// SMART runs in UTC. The caller supplies local civil time for ZFS.
func due(mode string, now time.Time) string {
	t := now.UTC()
	switch {
	case mode == "zfs" && now.Hour() == 2:
		return "scrub"
	case mode == "smart" && longHour(t):
		return "long"
	case mode == "smart" && t.Weekday() == time.Saturday && t.Hour() == 4:
		return "short"
	}
	return ""
}

// Claim before starting a batch. Losing an attempt after a crash is safer
// than restarting a test or resuming a scrub an operator paused.
func claim(dir, task string, now time.Time) (bool, error) {
	name := filepath.Join(dir, task+"-"+now.UTC().Format("2006-01-02"))
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

type command func(name string, args ...string) ([]byte, error)

func runner(ctx context.Context) command {
	return func(name string, args ...string) ([]byte, error) {
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(c, name, args...)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if c.Err() != nil {
			return nil, c.Err()
		}
		return out, err
	}
}

func main() {
	mode := flag.String("mode", "", "required: smart or zfs")
	dir := flag.String("state-dir", "/var/lib/kabbie", "persistent local run markers")
	instance := flag.String("instance", "", "node name for maintenance metrics")
	url := flag.String("url", "", "VictoriaMetrics import URL for maintenance metrics")
	check := flag.Bool("check", false, "inspect targets once without starting tasks, writing markers or publishing metrics")
	flag.Parse()
	if (*mode != "smart" && *mode != "zfs") || flag.NArg() != 0 {
		log.Fatal("specify -mode=smart or -mode=zfs")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	run := runner(ctx)
	perform := func(task string, now time.Time) error {
		if *mode == "zfs" {
			return scrub(run, *check, scrubPlanner(ctx, now, *dir))
		}
		disks, err := history.Devices()
		if err != nil {
			return err
		}
		return testDisks(run, disks, task, now.UTC().Weekday(), *check)
	}
	if *check {
		if err := perform("", time.Now()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *mode == "smart" && (*instance == "" || *url == "") {
		log.Fatal("SMART requires -instance and -url")
	}
	if err := os.MkdirAll(*dir, 0700); err != nil {
		log.Fatal(err)
	}
	loc := time.UTC
	if *mode == "zfs" {
		var err error
		loc, err = time.LoadLocation("America/Los_Angeles")
		if err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("running %s maintenance in %s", *mode, loc)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var nextReport, nextCheck time.Time
	logs := scheduleLog{}
	monitor := calendarMonitor{logs: logs}
	for ctx.Err() == nil {
		now := time.Now().In(loc)
		task := due(*mode, now)
		if task == "scrub" {
			// Re-evaluate the two-month deadline daily. Failed feed reads
			// are retried within the hour, without consuming a claim.
			if !now.Before(nextCheck) {
				nextCheck = now.Add(time.Hour)
				if err := perform(task, now); err != nil {
					log.Printf("scrub: %v", err)
					nextCheck = now.Add(5 * time.Minute)
				}
			}
		} else if task != "" {
			ok, err := claim(*dir, task, now)
			if err != nil {
				log.Fatalf("claim %s: %v", task, err)
			}
			if ok {
				if err := perform(task, now); err != nil {
					log.Printf("%s: %v", task, err)
				}
			}
		}
		if !now.Before(nextReport) && ctx.Err() == nil {
			nextReport = now.Add(15 * time.Minute)
			if *mode == "zfs" {
				if err := monitor.report(ctx, now, run, *instance, *url); err != nil {
					log.Printf("calendar preview: %v", err)
				}
			} else if err := history.ReportWithSchedule(nil, *instance, *url, logs.smart(now, *instance)); err != nil {
				log.Printf("SMART history: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
