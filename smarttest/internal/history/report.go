// Package history reads ATA and NVMe self-test logs without initiating tests.
package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"
)

func readDisk(device string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "smartctl", "-j", "-i", "-c", "-A", "-l", "selftest", device).Output()
	var exit *exec.ExitError
	// Bits 3-7 are health and history flags. Retain their reports, especially failures.
	if errors.As(err, &exit) && exit.ExitCode()&7 == 0 {
		err = nil
	}
	return data, err
}

func collect(devices []string, instance string, read func(string) ([]byte, error)) (*bytes.Buffer, error) {
	return collectWithSchedule(devices, instance, read, nil)
}

// ExtendedAge returns the last completed extended attempt age in powered-on
// seconds, or -1 when the log is unavailable.
func ExtendedAge(data []byte) int {
	h, err := parse(data)
	if err != nil {
		return -1
	}
	return h.extended.ageSeconds
}

type Schedule func(*bytes.Buffer, string, int)

func collectWithSchedule(devices []string, instance string, read func(string) ([]byte, error), schedule Schedule) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	var errs []error
	seen := make(map[string]bool)
	headers := false
	for _, device := range devices {
		data, err := read(device)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", device, err))
			continue
		}
		d, err := Inspect(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", device, err))
			continue
		}
		if d.Serial == "" || seen[d.Serial] {
			continue
		}
		if !d.Supported {
			fmt.Fprintf(&buf, "smart_selftest_supported{instance=%q,serial_number=%q} 0\n", instance, d.Serial)
			seen[d.Serial] = true
			continue
		}
		h, err := parse(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", device, err))
			continue
		}
		if !headers {
			headers = true
			buf.WriteString(`# HELP smart_selftest_running Whether this test type is currently running.
# TYPE smart_selftest_running gauge
# HELP smart_selftest_result Latest finished attempt (0 passed, 1 interrupted, 2 failed, 3 no history).
# TYPE smart_selftest_result gauge
# HELP smart_selftest_age_seconds Powered-on seconds since that attempt, or -1 if none was logged.
# TYPE smart_selftest_age_seconds gauge
`)
		}
		seen[h.serial] = true
		fmt.Fprintf(&buf, "smart_selftest_supported{instance=%q,serial_number=%q} 1\n", instance, h.serial)
		// An ATA log can retain an in-progress entry after a reset.
		if !d.Busy {
			h.running = 0
		}
		h.writeMetrics(&buf, instance)
		if schedule != nil {
			schedule(&buf, d.Serial, h.extended.ageSeconds)
		}
	}

	return &buf, errors.Join(errs...)
}

func Publish(url string, data *bytes.Buffer) error {
	if url == "" {
		_, err := data.WriteTo(os.Stdout)
		return err
	}
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(url, "text/plain; version=0.0.4", data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("import: %s", resp.Status)
	}
	return nil
}

// Report publishes the readable disks even when another disk failed.
func Report(devices []string, instance, url string) error {
	return ReportWithSchedule(devices, instance, url, nil)
}

func ReportWithSchedule(devices []string, instance, url string, schedule Schedule) error {
	if len(devices) == 0 {
		var err error
		devices, err = Devices()
		if err != nil {
			return err
		}
	}
	data, err := collectWithSchedule(devices, instance, readDisk, schedule)
	if data.Len() > 0 {
		err = errors.Join(err, Publish(url, data))
	}
	return err
}
