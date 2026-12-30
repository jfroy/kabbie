package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"smarttest/internal/history"
)

type pool struct {
	State string
	Scan  *struct {
		State, Function string
		Start           string `json:"start_time"`
	} `json:"scan_stats"`
}

func scrub(run command, check bool, eligible func(string, time.Time) (bool, error)) error {
	return visitPools(run, func(name string, last time.Time) error {
		if check {
			log.Printf("eligible pool %s", name)
			return nil
		}
		ok, err := eligible(name, last)
		if err != nil || !ok {
			return err
		}
		if _, err := run("chroot", "/host", "/usr/local/sbin/zpool", "scrub", name); err != nil {
			return fmt.Errorf("start scrub: %w", err)
		}
		log.Printf("started scrub on %s", name)
		return nil
	})
}

func visitPools(run command, visit func(string, time.Time) error) error {
	zpool := func(args ...string) ([]byte, error) {
		return run("chroot", append([]string{"/host", "/usr/local/sbin/zpool"}, args...)...)
	}
	data, err := zpool("status", "-jp")
	if err != nil {
		return fmt.Errorf("list imported pools: %w", err)
	}
	var status struct{ Pools map[string]pool }
	if err := json.Unmarshal(data, &status); err != nil {
		return fmt.Errorf("decode zpool status: %w", err)
	}
	if status.Pools == nil {
		return errors.New("missing pools in zpool status")
	}
	var names []string
	for name := range status.Pools {
		names = append(names, name)
	}
	sort.Strings(names)
	var errs []error
	for _, name := range names {
		p := status.Pools[name]
		if name == "" || strings.HasPrefix(name, "-") || p.State != "ONLINE" {
			log.Printf("skip pool %q: state %q", name, p.State)
			continue
		}
		// Active resilvers, paused scrubs and unknown states must never be resumed.
		if p.Scan != nil {
			switch p.Scan.State {
			case "FINISHED", "CANCELED", "NONE":
			default:
				log.Printf("skip pool %s: scan state %q", name, p.Scan.State)
				continue
			}
		}
		var last time.Time
		if p.Scan != nil && p.Scan.Function == "SCRUB" && p.Scan.State == "FINISHED" {
			sec, err := strconv.ParseInt(p.Scan.Start, 10, 64)
			if err != nil || sec <= 0 {
				errs = append(errs, fmt.Errorf("invalid scrub start for %s", name))
				continue
			}
			last = time.Unix(sec, 0)
		}
		if err := visit(name, last); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// Health and history flags (bits 3–7) can accompany a successful command.
func smartError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode()&7 == 0 {
		return nil
	}
	return err
}

func testDisks(run command, disks []string, kind string, at time.Time, check bool) error {
	seen := map[string]bool{}
	var errs []error
	for _, disk := range disks {
		data, err := run("smartctl", "-j", "-i", "-c", "-A", "-l", "selftest", disk)
		if err = smartError(err); err != nil {
			errs = append(errs, fmt.Errorf("probe %s: %w", disk, err))
			continue
		}
		info, err := history.Inspect(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("inspect %s: %w", disk, err))
			continue
		}
		if !info.Supported {
			log.Printf("skip %s: no supported ATA or NVMe self-test", disk)
			continue
		}
		if seen[info.Serial] {
			continue
		}
		seen[info.Serial] = true
		if kind == "long" {
			age := history.ExtendedAge(data)
			if !extendedDue(at, longSlot(info.Serial), age, age >= 0) {
				continue
			}
		}
		if info.Busy {
			log.Printf("skip %s: self-test in progress", disk)
			continue
		}
		if check {
			_, next := nextSMART(at, info.Serial, history.ExtendedAge(data))
			log.Printf("eligible disk %s (next extended: %s)", disk, next.Format(time.RFC3339))
			continue
		}
		// Never force or abort an existing test, including one started after the probe.
		if _, err := run("smartctl", "-j", "-t", kind, disk); smartError(err) != nil {
			errs = append(errs, fmt.Errorf("start %s test on %s: %w", kind, disk, err))
		} else {
			log.Printf("started %s test on %s", kind, disk)
		}
	}
	return errors.Join(errs...)
}
