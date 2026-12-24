package history

import (
	"errors"
	"fmt"
	"math"
)

// NVMe log page 06h lists the most recent operations first. Results are
// discrete codes, not ATA status nibbles. Power-on hours do not wrap at 16 bits.
func parseNVMe(r report) (history, error) {
	if r.Serial == "" || r.Power.Hours == nil || r.NVMe.Operation.Value == nil {
		return history{}, errors.New("incomplete NVMe self-test report")
	}
	h := history{r.Serial, outcome{missing, -1}, outcome{missing, -1}}
	for _, e := range r.NVMe.Table {
		if e.Code.Value == nil {
			return history{}, errors.New("missing NVMe test code")
		}
		var dst *outcome
		switch *e.Code.Value {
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
		if e.Result.Value == nil {
			return history{}, errors.New("missing NVMe result")
		}
		switch *e.Result.Value {
		case 0:
			dst.result = passed
		case 1, 2, 3, 4, 8, 9:
			dst.result = interrupted
		case 5, 6, 7:
			dst.result = failed
		case 15:
			continue // unused slot
		default:
			return history{}, fmt.Errorf("reserved NVMe result %d", *e.Result.Value)
		}
		if e.Hours == nil || *e.Hours > *r.Power.Hours || *r.Power.Hours-*e.Hours > math.MaxInt/3600 {
			return history{}, errors.New("invalid NVMe test lifetime")
		}
		dst.ageSeconds = int(*r.Power.Hours-*e.Hours) * 3600
	}
	return h, nil
}
