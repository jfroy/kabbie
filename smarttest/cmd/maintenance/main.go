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

// Use UTC like the original CronJobs. The scheduled hour is also the
// catch-up window for a node coming back online.
func due(mode string, now time.Time) string {
	t := now.UTC()
	switch {
	case mode == "zfs" && t.Day() == 1 && t.Hour() == 2:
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
	instance := flag.String("instance", "", "node name for SMART history")
	url := flag.String("url", "", "VictoriaMetrics import URL for SMART history")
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
			return scrub(run, *check)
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
	log.Printf("running %s maintenance in UTC", *mode)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var nextReport time.Time
	for ctx.Err() == nil {
		now := time.Now()
		if task := due(*mode, now); task != "" {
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
		if *mode == "smart" && !now.Before(nextReport) && ctx.Err() == nil {
			nextReport = now.Add(15 * time.Minute)
			if err := history.Report(nil, *instance, *url); err != nil {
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
