package main

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

const layout = `{"pools":{"tank":{"state":"ONLINE","vdevs":{"tank":{"vdevs":{
 "mirror-0":{"vdevs":{"a":{"name":"/dev/sda1"},"b":{"name":"/dev/sdb"}}},
 "raidz2-1":{"vdevs":{"replacing":{"vdevs":{"n":{"name":"/dev/nvme12n1p1"}}}}}
}}}}}}`

func TestTopologyRetry(t *testing.T) {
	at := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	disks := []string{"/dev/sda", "/dev/sdb", "/dev/nvme12", "/dev/sdc"}
	serials := map[string]string{}
	for _, disk := range disks {
		for i := 0; ; i++ {
			s := fmt.Sprintf("%s-%d", disk, i)
			if longSlot(s) == 0 {
				serials[disk] = s
				break
			}
		}
	}
	var started []string
	busy := ""
	status := layout
	run := func(name string, args ...string) ([]byte, error) {
		if name == "chroot" {
			if strings.Join(args, " ") != "/host /usr/local/sbin/zpool status -jpLP" {
				t.Fatal(args)
			}
			return []byte(status), nil
		}
		disk := args[len(args)-1]
		if args[1] == "-t" {
			started = append(started, disk)
			return nil, nil
		}
		op := 0
		if disk == busy {
			op = 2
		}
		return []byte(fmt.Sprintf(`{"serial_number":%q,"device":{"protocol":"NVMe"},"nvme_optional_admin_commands":{"self_test":true},"nvme_self_test_log":{"current_self_test_operation":{"value":%d}}}`, serials[disk], op)), nil
	}
	batch := func(day int, want ...string) {
		t.Helper()
		started = nil
		members, err := discover(run)
		if err != nil {
			t.Fatal(err)
		}
		d := dispatch{dir: dir, members: members}
		if err := d.testDisks(run, disks, "long", at.AddDate(0, 0, day), false); err != nil || !reflect.DeepEqual(started, want) {
			t.Fatal(day, started, err)
		}
	}
	batch(0, disks[0], disks[2], disks[3])
	var buf bytes.Buffer
	scheduleLog{}.smart(at, "node", dir)(&buf, serials[disks[1]], -1)
	if !strings.Contains(buf.String(), fmt.Sprintf(" %d\n", at.AddDate(0, 0, 1).Unix())) {
		t.Fatal(buf.String())
	}
	busy = disks[0]
	disks[0], disks[1] = disks[1], disks[0]
	batch(1)
	if checkMembers(run, "tank") == nil {
		t.Fatal("scrub during self-test")
	}
	busy = ""
	status = strings.Replace(layout, `"ONLINE"`, `"ONLINE","scan_stats":{"state":"SCANNING","function":"RESILVER"}`, 1)
	batch(2)
	status = layout
	batch(3, "/dev/sdb")
	batch(4)
	if err := checkMembers(run, "tank"); err != nil {
		t.Fatal(err)
	}
	if retryTime(at.AddDate(0, 0, 5)) || retryTime(at.AddDate(0, 0, 6)) {
		t.Fatal("retry too close to short tests")
	}
}
func TestUnsafeTopology(t *testing.T) {
	for _, status := range []string{"{}", "bad", strings.Replace(layout, "/dev/sda1", "/dev/mapper/foo", 1)} {
		if _, err := discover(func(string, ...string) ([]byte, error) { return []byte(status), nil }); err == nil {
			t.Fatal(status)
		}
	}
}
