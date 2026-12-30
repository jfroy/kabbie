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

func longSlot(serial string) int {
	h := fnv.New64a()
	h.Write([]byte(serial))
	return int(h.Sum64() % 18)
}

// Six slots per month: the second and third Sundays and the next
// Tuesday and Thursday. The weekday remains stable across upgrades.
func slotAt(t time.Time) int {
	day := slices.Index(longDays[:], t.Weekday())
	sunday := t.Day() - int(t.Weekday())
	if day < 0 || sunday < 8 || sunday > 21 || t.Hour() != 0 {
		return -1
	}
	return int(t.Month()-1)%3*6 + (sunday-8)/7*3 + day
}

// Preserve the old quarterly window for disks that would otherwise be
// overdue during migration. A normal slot is never more than 98 days away.
func extendedDue(at time.Time, slot, age int, known bool) bool {
	candidate := slotAt(at)
	if candidate == slot {
		return true
	}
	// Never add a second start in the same month. Only bridge drives
	// moving to month two or three, and only with recorded history.
	return slot >= 6 && candidate == slot%3 && known && age >= 98*86400
}

// SMART runs in UTC. The caller supplies local civil time for ZFS.
func due(mode string, now time.Time) string {
	t := now.UTC()
	switch {
	case mode == "zfs" && now.Hour() == 2:
		return "scrub"
	case mode == "smart" && slotAt(t) >= 0:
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
	aware := flag.Bool("zfs-aware", false, "coordinate extended SMART tests and scrubs via read-only /host")
	check := flag.Bool("check", false, "inspect targets once without starting tasks, writing markers or publishing metrics")
	flag.Parse()
	if (*mode != "smart" && *mode != "zfs") || flag.NArg() != 0 {
		log.Fatal("specify -mode=smart or -mode=zfs")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if *aware {
		if _, err := os.Stat("/host/dev"); err != nil {
			log.Fatal("ZFS awareness requires host root mounted at /host: ", err)
		}
	}
	run := runner(ctx)
	perform := func(task string, now time.Time) error {
		if *mode == "zfs" {
			return scrub(run, *check, scrubPlanner(ctx, now, *dir, run, *aware))
		}
		disks, err := history.Devices()
		if err != nil {
			return err
		}
		var d dispatch
		if *aware && (task == "long" || *check) {
			d.dir = *dir
			if _, err := os.Stat("/host/dev/zfs"); err == nil {
				d.members, d.unavailable = discover(run)
			} else if !errors.Is(err, os.ErrNotExist) {
				d.unavailable = err
			}
			if *check {
				log.Printf("discovered %d ZFS member devices", len(d.members))
			}
		}
		return d.testDisks(run, disks, task, now.UTC(), *check)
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
		if task == "" && *mode == "smart" && *aware && retryTime(now) {
			if pendingFiles, err := filepath.Glob(filepath.Join(*dir, "pending-*")); err != nil {
				log.Fatal(err)
			} else if len(pendingFiles) > 0 {
				task = "long"
			}
		}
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
			} else if err := history.ReportWithSchedule(nil, *instance, *url, logs.smart(now, *instance, *dir)); err != nil {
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
