// Command smart-history reads ATA self-test logs without initiating tests.
package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func readDisk(device string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "smartctl", "-j", "-i", "-A", "-l", "selftest", device).Output()
	var exit *exec.ExitError
	// Bits 3-7 are health and history flags. Retain their reports, especially failures.
	if errors.As(err, &exit) && exit.ExitCode()&7 == 0 {
		err = nil
	}
	return data, err
}

func collect(devices []string, instance string, read func(string) ([]byte, error)) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	var errs []error
	seen := make(map[string]bool)
	for _, device := range devices {
		data, err := read(device)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", device, err))
			continue
		}
		h, err := parse(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", device, err))
			continue
		}
		if seen[h.serial] {
			continue
		}
		if len(seen) == 0 {
			buf.WriteString(`# HELP smart_selftest_result Latest finished attempt (0 passed, 1 interrupted, 2 failed, 3 no history).
# TYPE smart_selftest_result gauge
# HELP smart_selftest_age_seconds Powered-on seconds since that attempt, or -1 if none was logged.
# TYPE smart_selftest_age_seconds gauge
`)
		}
		seen[h.serial] = true
		h.writeMetrics(&buf, instance)
	}
	if len(devices) == 0 {
		return &buf, errors.New("no drives found")
	}
	return &buf, errors.Join(errs...)
}

func publish(url string, data *bytes.Buffer) error {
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

// Devices returns whole sd devices, excluding partitions.
func Devices() ([]string, error) {
	paths, err := filepath.Glob("/dev/sd[a-z]*")
	var disks []string
	for _, path := range paths {
		if strings.Trim(filepath.Base(path)[2:], "abcdefghijklmnopqrstuvwxyz") == "" {
			disks = append(disks, path)
		}
	}
	return disks, err
}

// Report publishes the readable disks even when another disk failed.
func Report(devices []string, instance, url string) error {
	if len(devices) == 0 {
		var err error
		devices, err = Devices()
		if err != nil {
			return err
		}
	}
	data, err := collect(devices, instance, readDisk)
	if data.Len() > 0 {
		err = errors.Join(err, publish(url, data))
	}
	return err
}
