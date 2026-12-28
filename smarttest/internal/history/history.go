package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type entry struct {
	Type     struct{ Value *uint8 } `json:"type"`
	Status   struct{ Value *uint8 } `json:"status"`
	Lifetime *uint16                `json:"lifetime_hours"`
}

type report struct {
	NVMe   *nvmeLog                `json:"nvme_self_test_log"`
	Serial string                  `json:"serial_number"`
	Power  struct{ Hours *uint64 } `json:"power_on_time"`
	Tests  struct {
		Standard struct {
			Count *int    `json:"count"`
			Table []entry `json:"table"`
		} `json:"standard"`
	} `json:"ata_smart_self_test_log"`
}

type result int

const (
	passed result = iota
	interrupted
	failed
	missing
)

type outcome struct {
	result     result
	ageSeconds int
}

type history struct {
	serial          string
	short, extended outcome
	running         uint8 // Both protocols use 1 for short and 2 for extended.
}

func newHistory(serial string) history {
	return history{serial: serial, short: outcome{missing, -1}, extended: outcome{missing, -1}}
}

func parse(data []byte) (history, error) {
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return history{}, err
	}
	if r.NVMe != nil {
		return parseNVMe(r)
	}
	log := r.Tests.Standard
	if r.Serial == "" || r.Power.Hours == nil || log.Count == nil || *log.Count != len(log.Table) {
		return history{}, errors.New("missing identity, power-on hours or complete ATA self-test log")
	}
	h := newHistory(r.Serial)
	// ATA entries are newest first. Captive tests have bit 7 set.
	for i, e := range log.Table {
		if e.Type.Value == nil {
			return history{}, errors.New("missing self-test type")
		}
		var dst *outcome
		kind := *e.Type.Value & 0x7f
		switch kind {
		case 1:
			dst = &h.short
		case 2:
			dst = &h.extended
		default:
			continue
		}
		if dst.result != missing {
			continue
		}
		if e.Status.Value == nil {
			return history{}, errors.New("missing self-test status")
		}
		// The high nibble is the execution status. The low nibble is progress.
		status := *e.Status.Value >> 4
		if status == 15 {
			// Only the newest entry can identify the current operation.
			if i == 0 {
				h.running = kind
			}
			continue
		}
		if e.Lifetime == nil {
			return history{}, errors.New("missing self-test lifetime")
		}
		switch status {
		case 0:
			dst.result = passed
		case 1, 2:
			dst.result = interrupted
		case 3, 4, 5, 6, 7, 8:
			dst.result = failed
		default:
			return history{}, fmt.Errorf("reserved ATA status %d", status)
		}
		// The ATA log stores lifetime modulo 65536 hours.
		dst.ageSeconds = int(uint16(*r.Power.Hours)-*e.Lifetime) * 3600
	}
	return h, nil
}

func (h history) writeMetrics(w io.Writer, instance string) {
	write := func(code uint8, kind string, test outcome) {
		labels := fmt.Sprintf(`{instance=%q,serial_number=%q,test_type=%q}`, instance, h.serial, kind)
		running := 0
		if h.running == code {
			running = 1
		}
		fmt.Fprintf(w, "smart_selftest_running%s %d\n", labels, running)
		fmt.Fprintf(w, "smart_selftest_result%s %d\nsmart_selftest_age_seconds%s %d\n", labels, test.result, labels, test.ageSeconds)
	}
	write(1, "short", h.short)
	write(2, "extended", h.extended)
}
