package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"sort"
	"strings"
)

type pool struct {
	State string
	Scan  *struct{ State string } `json:"scan_stats"`
}

func scrub(run command, check bool) error {
	zpool := func(args ...string) ([]byte, error) {
		return run("chroot", append([]string{"/host", "/usr/local/sbin/zpool"}, args...)...)
	}
	data, err := zpool("status", "-j")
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
		if check {
			log.Printf("eligible pool %s", name)
			continue
		}
		// Starting a scrub is asynchronous. Do not block other pools for hours.
		if _, err := zpool("scrub", name); err != nil {
			errs = append(errs, fmt.Errorf("scrub %s: %w", name, err))
		} else {
			log.Printf("started scrub on %s", name)
		}
	}
	return errors.Join(errs...)
}

type diskInfo struct {
	Serial string `json:"serial_number"`
	Device struct{ Protocol string }
	SMART  struct {
		Test struct {
			Status struct{ Value *uint8 }
		} `json:"self_test"`
		Capabilities struct {
			Supported bool `json:"self_tests_supported"`
		}
	} `json:"ata_smart_data"`
}

// Health and history flags (bits 3–7) can accompany a successful command.
func smartError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode()&7 == 0 {
		return nil
	}
	return err
}

func testDisks(run command, disks []string, kind string, check bool) error {
	if len(disks) == 0 {
		return errors.New("no sd devices found")
	}
	seen := map[string]bool{}
	var errs []error
	for _, disk := range disks {
		data, err := run("smartctl", "-j", "-i", "-c", disk)
		if err = smartError(err); err != nil {
			errs = append(errs, fmt.Errorf("probe %s: %w", disk, err))
			continue
		}
		var info diskInfo
		if err := json.Unmarshal(data, &info); err != nil {
			errs = append(errs, fmt.Errorf("decode %s: %w", disk, err))
			continue
		}
		if info.Device.Protocol != "ATA" || !info.SMART.Capabilities.Supported {
			log.Printf("skip %s: no ATA self-test support", disk)
			continue
		}
		status := info.SMART.Test.Status.Value
		if info.Serial == "" || status == nil {
			errs = append(errs, fmt.Errorf("%s: missing serial or current self-test status", disk))
			continue
		}
		if seen[info.Serial] {
			continue
		}
		seen[info.Serial] = true
		if *status>>4 == 15 {
			log.Printf("skip %s: self-test in progress", disk)
			continue
		}
		if check {
			log.Printf("eligible disk %s", disk)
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
