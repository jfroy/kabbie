package history

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func nvme(entries string) []byte {
	return []byte(fmt.Sprintf(`{"device":{"protocol":"NVMe"},"serial_number":"SSD","power_on_time":{"hours":70000},"nvme_optional_admin_commands":{"self_test":true},"nvme_self_test_log":{"current_self_test_operation":{"value":0},"table":[%s]}}`, entries))
}

func TestNVMe(t *testing.T) {
	const entry = `{"self_test_code":{"value":%d},"self_test_result":{"value":%d},"power_on_hours":%d}`
	for code, want := range map[int]result{0: passed, 1: interrupted, 2: interrupted, 3: interrupted, 4: interrupted, 5: failed, 6: failed, 7: failed, 8: interrupted, 9: interrupted} {
		data := nvme(strings.Join([]string{fmt.Sprintf(entry, 1, code, 69999), fmt.Sprintf(entry, 1, 7, 100), fmt.Sprintf(entry, 2, 0, 1)}, ","))
		got, err := parse(data)
		if err != nil || got.short != (outcome{want, 3600}) || got.extended != (outcome{passed, 69999 * 3600}) {
			t.Errorf("%d: %+v %v", code, got, err)
		}
	}
	for _, bad := range []string{fmt.Sprintf(entry, 1, 11, 100), fmt.Sprintf(entry, 2, 1, 70001), `{"self_test_code":{"value":1}}`} {
		if _, err := parse(nvme(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	h, err := parse(nvme(""))
	if err != nil || h.short.result != missing || h.extended.ageSeconds != -1 {
		t.Fatal(h, err)
	}
}

func TestScan(t *testing.T) {
	devices, err := scan([]byte(`{"devices":[{"name":"/dev/sdaa"},{"name":"/dev/sdaa1"},{"name":"/dev/nvme1"},{"name":"/dev/nvme1n1"},{"name":"/dev/nvme1n1p1"},{"name":"/dev/loop0"}]}`))
	if err != nil || !reflect.DeepEqual(devices, []string{"/dev/sdaa", "/dev/nvme1"}) {
		t.Fatal(devices, err)
	}
	devices, err = scan([]byte(`{"smartctl":{"exit_status":0}}`))
	if err != nil || len(devices) != 0 {
		t.Fatal(devices, err)
	}
	buf, err := collect(devices, "empty", nil)
	if err != nil || buf.Len() != 0 {
		t.Fatal(buf, err)
	}
}

func TestUnsupportedAndMissingCapabilities(t *testing.T) {
	data := []byte(`{"device":{"protocol":"NVMe"},"serial_number":"MICRON","nvme_optional_admin_commands":{"self_test":false}}`)
	buf, err := collect([]string{"a", "b"}, "node", func(path string) ([]byte, error) {
		if path == "a" {
			return data, nil
		}
		return nvme(""), nil
	})
	if err != nil || !strings.Contains(buf.String(), `smart_selftest_supported{instance="node",serial_number="MICRON"} 0`) || strings.Count(buf.String(), "MICRON") != 1 || strings.Count(buf.String(), "smart_selftest_result{") != 2 {
		t.Fatal(buf, err)
	}
	for _, bad := range []string{`{}`, `{"device":{"protocol":"NVMe"},"serial_number":"SSD"}`, `{"device":{"protocol":"NVMe"},"serial_number":"SSD","nvme_optional_admin_commands":{"self_test":true}}`} {
		if _, err := Inspect([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}
