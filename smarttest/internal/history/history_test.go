package history

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func sample(entries ...string) []byte {
	return []byte(fmt.Sprintf(`{"device":{"protocol":"ATA"},"ata_smart_data":{"capabilities":{"self_tests_supported":true},"self_test":{"status":{"value":0}}},"serial_number":"EXAMPLE","power_on_time":{"hours":65538},
 "ata_smart_self_test_log":{"standard":{"count":%d,"table":[%s]}}}`, len(entries), strings.Join(entries, ",")))
}

func TestHistory(t *testing.T) {
	data := sample(
		`{"type":{"value":2},"status":{"value":249}}`,
		`{"type":{"value":129},"status":{"value":0},"lifetime_hours":1}`,
		`{"type":{"value":2},"status":{"value":32},"lifetime_hours":65534}`,
		`{"type":{"value":1},"status":{"value":112},"lifetime_hours":65530}`)
	h, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if h.short != (outcome{passed, 3600}) || h.extended != (outcome{interrupted, 14400}) {
		t.Fatalf("%+v", h)
	}
}

func TestStatus(t *testing.T) {
	for status, want := range map[int]result{0: passed, 16: interrupted, 35: interrupted, 48: failed, 64: failed, 80: failed, 96: failed, 112: failed, 128: failed, 245: missing} {
		h, err := parse(sample(fmt.Sprintf(`{"type":{"value":1},"status":{"value":%d},"lifetime_hours":0}`, status)))
		if err != nil || h.short.result != want || h.extended != (outcome{missing, -1}) {
			t.Errorf("status %d: %+v, %v", status, h, err)
		}
	}
}

func TestIncompleteReport(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("{}"), sample(`{"type":{"value":1},"lifetime_hours":0}`), sample(`{"type":{"value":1},"status":{"value":0}}`), sample(`{"type":{"value":1},"status":{"value":144},"lifetime_hours":0}`)} {
		if _, err := parse(data); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

func TestPartialCollection(t *testing.T) {
	read := func(d string) ([]byte, error) {
		if d == "bad" {
			return nil, errors.New("read failed")
		}
		return sample(), nil
	}
	buf, err := collect([]string{"bad", "ok", "alias"}, "node", read)
	if err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("missing disk error: %v", err)
	}
	for _, kind := range []string{"short", "extended"} {
		labels := fmt.Sprintf(`{instance="node",serial_number="EXAMPLE",test_type="%s"}`, kind)
		for _, line := range []string{"smart_selftest_result" + labels + " 3", "smart_selftest_age_seconds" + labels + " -1"} {
			if strings.Count(buf.String(), line) != 1 {
				t.Errorf("expected %q once in %s", line, buf)
			}
		}
	}
	for _, devices := range [][]string{{"bad"}} {
		if data, err := collect(devices, "node", read); err == nil || data.Len() != 0 {
			t.Error("empty batch should fail")
		}
	}
}

func TestPublish(t *testing.T) {
	for _, code := range []int{204, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || string(body) != "sample 1\n" {
				t.Error("invalid import request")
			}
			w.WriteHeader(code)
		}))
		err := Publish(srv.URL, bytes.NewBufferString("sample 1\n"))
		srv.Close()
		if (err != nil) != (code == 503) {
			t.Errorf("status %d: %v", code, err)
		}
	}
}

func TestRunningMetrics(t *testing.T) {
	const active = `{"type":{"value":2},"status":{"value":247}}`
	const interruptedEntry = `{"type":{"value":2},"status":{"value":32},"lifetime_hours":1}`
	busy := func(data []byte) []byte {
		return bytes.Replace(data, []byte(`"value":0`), []byte(`"value":247`), 1)
	}
	for _, tc := range []struct {
		name                    string
		data                    []byte
		short, extended, result string
	}{
		{"ATA retry", busy(sample(active, interruptedEntry)), "0", "1", "1"},
		{"ATA stale after reset", sample(active, interruptedEntry), "0", "0", "1"},
		{"ATA stale older entry", busy(sample(interruptedEntry, active)), "0", "0", "1"},
		{"NVMe short", bytes.Replace(nvme(""), []byte(`"value":0`), []byte(`"value":1`), 1), "1", "0", "3"},
		{"NVMe extended", bytes.Replace(nvme(""), []byte(`"value":0`), []byte(`"value":2`), 1), "0", "1", "3"},
		{"NVMe idle", nvme(""), "0", "0", "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf, err := collect([]string{"disk"}, "node", func(string) ([]byte, error) { return tc.data, nil })
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`smart_selftest_running{.*test_type="short"} ` + tc.short,
				`smart_selftest_running{.*test_type="extended"} ` + tc.extended,
				`smart_selftest_result{.*test_type="extended"} ` + tc.result,
			} {
				if !regexp.MustCompile(want).Match(buf.Bytes()) {
					t.Fatalf("missing %s in %s", want, buf)
				}
			}
		})
	}
}
