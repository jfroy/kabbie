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
	Vdevs map[string]vdev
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
		if name == "" || strings.HasPrefix(name, "-") || !p.idle() {
			log.Printf("skip pool %q: state %q or scan in progress", name, p.State)
			continue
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

func (d dispatch) testDisks(run command, disks []string, kind string, at time.Time, check bool) error {
	type target struct {
		info history.Device
		age  int
	}
	targets := map[string]target{}
	var errs []error
	if d.unavailable != nil {
		errs = append(errs, d.unavailable)
	}
	for _, disk := range disks {
		info, age, err := probe(run, disk)
		if err != nil {
			errs = append(errs, fmt.Errorf("probe %s: %w", disk, err))
			continue
		}
		targets[disk] = target{info, age}
	}
	// Include peers discovered after the due disk and missing or unreadable members.
	for path, groups := range d.members {
		t, ok := targets[path]
		if !ok || t.info.Busy {
			for _, g := range groups {
				g.blocked = true
			}
		}
	}
	seen := map[string]bool{}
	for _, disk := range disks {
		t, ok := targets[disk]
		if !ok {
			continue
		}
		info := t.info
		if !info.Supported {
			log.Printf("skip %s: no supported ATA or NVMe self-test", disk)
			continue
		}
		if seen[info.Serial] {
			continue
		}
		seen[info.Serial] = true
		if kind == "long" {
			due := extendedDue(at, longSlot(info.Serial), t.age, t.age >= 0)
			ok, err := d.reserve(disk, info.Serial, due, info.Busy)
			if err != nil {
				errs = append(errs, err)
			}
			if !ok {
				continue
			}
		}
		if info.Busy {
			log.Printf("skip %s: self-test in progress", disk)
			continue
		}
		if check {
			_, next := nextSMART(at, info.Serial, t.age)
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
