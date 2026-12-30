package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"smarttest/internal/history"
)

type vdev struct {
	Name     string
	Children map[string]vdev `json:"vdevs"`
}

// Resolve Linux partition names from zpool -LP to smartctl targets.
// A controller may back several namespaces, vdevs or pools.
var memberPath = regexp.MustCompile(`^/dev/(?:(sd[a-z]+)[0-9]*|(nvme[0-9]+)n[0-9]+(?:p[0-9]+)?)$`)

type group struct {
	pool, name string
	blocked    bool
}
type topology map[string][]*group

func (v vdev) add(t topology, g *group) error {
	if len(v.Children) > 0 {
		for _, child := range v.Children {
			if err := child.add(t, g); err != nil {
				return err
			}
		}
		return nil
	}
	m := memberPath.FindStringSubmatch(v.Name)
	if m == nil {
		return fmt.Errorf("unresolved member %q in %s/%s", v.Name, g.pool, g.name)
	}
	path := "/dev/" + m[1] + m[2]
	t[path] = append(t[path], g)
	return nil
}

func discover(run command) (topology, error) {
	data, err := run("chroot", "/host", "/usr/local/sbin/zpool", "status", "-jpLP")
	if err != nil {
		return nil, err
	}
	var status struct{ Pools map[string]pool }
	if err := json.Unmarshal(data, &status); err != nil {
		return nil, err
	}
	if status.Pools == nil {
		return nil, errors.New("missing pools in zpool status")
	}
	t := topology{}
	for name, p := range status.Pools {
		children := p.Vdevs[name].Children
		if len(children) == 0 {
			return nil, fmt.Errorf("missing vdevs for %s", name)
		}
		for key, v := range children {
			if err := v.add(t, &group{name, key, !p.idle()}); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

func (p pool) idle() bool {
	if p.State != "ONLINE" {
		return false
	}
	if p.Scan == nil {
		return true
	}
	switch p.Scan.State {
	case "FINISHED", "CANCELED", "NONE":
		return true
	}
	return false
}

func probe(run command, path string) (history.Device, int, error) {
	data, err := run("smartctl", "-j", "-i", "-c", "-A", "-l", "selftest", path)
	if err = smartError(err); err != nil {
		return history.Device{}, -1, err
	}
	info, err := history.Inspect(data)
	return info, history.ExtendedAge(data), err
}

// Recheck only the selected pool immediately before claiming its scrub.
func checkMembers(run command, name string) error {
	t, err := discover(run)
	if err != nil {
		return err
	}
	found := false
	for path, groups := range t {
		for _, g := range groups {
			if g.pool != name {
				continue
			}
			found = true
			if g.blocked {
				return fmt.Errorf("pool %s no longer idle", name)
			}
			info, _, err := probe(run, path)
			if err != nil {
				return fmt.Errorf("probe %s: %w", path, err)
			}
			if info.Busy {
				return fmt.Errorf("self-test active on %s", path)
			}
			break
		}
	}
	if !found {
		return fmt.Errorf("no members found for %s", name)
	}
	return nil
}

func pending(dir, serial string) string {
	return filepath.Join(dir, fmt.Sprintf("pending-%x", sha256.Sum256([]byte(serial))))
}
func retryTime(at time.Time) bool {
	return at.Hour() == 0 && at.Weekday() <= time.Thursday
}

type dispatch struct {
	dir         string
	members     topology
	unavailable error
}

func (d dispatch) reserve(path, serial string, due, busy bool) (bool, error) {
	if d.dir == "" {
		return due && !busy, nil
	}
	marker := pending(d.dir, serial)
	_, err := os.Stat(marker)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	queued := err == nil
	if !due && !queued {
		return false, nil
	}
	blocked := busy || d.unavailable != nil
	for _, g := range d.members[path] {
		blocked = blocked || g.blocked
	}
	if blocked {
		log.Printf("defer extended test on %s until next retry window", path)
		if !queued {
			return false, os.WriteFile(marker, nil, 0600)
		}
		return false, nil
	}
	// Consume before starting. Never repeat a command after a crash.
	if queued {
		if err := os.Remove(marker); err != nil {
			return false, err
		}
	}
	for _, g := range d.members[path] {
		g.blocked = true
	}
	return true, nil
}
