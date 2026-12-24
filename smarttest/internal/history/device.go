package history

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"time"
)

// Select whole SATA/SAT disks and NVMe controllers. Namespace paths would
// cause duplicate tests for the same controller. Scan may call ATA disks SCSI.
var wholeDevice = regexp.MustCompile(`^/dev/(sd[a-z]+|nvme[0-9]+)$`)

func Devices() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "smartctl", "-j", "--scan").Output()
	if err != nil {
		return nil, err
	}
	return scan(data)
}

func scan(data []byte) ([]string, error) {
	var result struct{ Devices []struct{ Name string } }
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	var paths []string
	for _, d := range result.Devices {
		if wholeDevice.MatchString(d.Name) {
			paths = append(paths, d.Name)
		}
	}
	return paths, nil
}

type Device struct {
	Serial          string
	Supported, Busy bool
}

type value struct{ Value *uint8 }

type nvmeLog struct {
	Operation value `json:"current_self_test_operation"`
	Table     []struct {
		Code   value   `json:"self_test_code"`
		Result value   `json:"self_test_result"`
		Hours  *uint64 `json:"power_on_hours"`
	}
}

// Inspect requires explicit support and a known execution state before any
// start. Unsupported devices still report capability for inventory matching.
func Inspect(data []byte) (Device, error) {
	var r struct {
		Serial string `json:"serial_number"`
		Device struct{ Protocol string }
		ATA    struct {
			Capabilities struct {
				Tests *bool `json:"self_tests_supported"`
			}
			Test struct{ Status value } `json:"self_test"`
		} `json:"ata_smart_data"`
		NVMe struct {
			Tests *bool `json:"self_test"`
		} `json:"nvme_optional_admin_commands"`
		Log nvmeLog `json:"nvme_self_test_log"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Device{}, err
	}
	d := Device{Serial: r.Serial}
	var supported *bool
	var status *uint8
	switch r.Device.Protocol {
	case "":
		return d, errors.New("missing SMART protocol")
	case "ATA":
		supported = r.ATA.Capabilities.Tests
		status = r.ATA.Test.Status.Value
		d.Busy = status != nil && *status>>4 == 15
	case "NVMe":
		supported = r.NVMe.Tests
		status = r.Log.Operation.Value
		d.Busy = status != nil && *status != 0
	default:
		return Device{}, nil
	}
	if d.Serial == "" || supported == nil {
		return d, errors.New("missing serial or self-test capability")
	}
	d.Supported = *supported
	if d.Supported && status == nil {
		return d, errors.New("missing self-test execution status")
	}
	return d, nil
}
