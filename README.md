# kabbie
Clusters have chores.

## SMART self-test history

The smarttest image includes a separate read-only command. Run
`smart-history -instance node /dev/sda /dev/sdb` to print Prometheus samples.
Without arguments it scans whole sd devices and NVMe controllers.
Pass `-url` with a VictoriaMetrics
Prometheus import URL to POST the batch. The image entrypoint still starts
tests, so select /usr/local/bin/smart-history explicitly for collection.

Use smartmontools 7.5 or newer. The collector reports
`smart_selftest_supported` by node and serial. Explicitly unsupported
devices report 0 and emit no test results. Empty scans succeed.
Supported devices need a serial, power-on hours and an ATA or NVMe test log.
The newest finished short and extended attempts are reported independently.
`smart_selftest_running` reports 1 for the active test type and 0 otherwise.
ATA requires both a busy drive and a matching newest in-progress log entry.
NVMe uses the controller's current operation. A retry leaves the previous
result and age visible until a new result is available.
Age uses powered-on seconds with 16-bit wrap only for ATA. A missing
attempt reports result 3 and age -1. A disk read error omits that disk and
returns a nonzero exit after publishing any usable reports.

Run `go test ./...` from smarttest. The image build also runs the tests.

## Node maintenance

Run one DaemonSet per mode with the smarttest image and command
`/usr/local/bin/maintenance`. Each mode has its own node selector.
Use `-check` with either mode for one read-only discovery pass without
writing state, sending metrics, or starting maintenance.

- `-mode=zfs` uses the host's `/usr/local/sbin/zpool` via chroot on
  `/host`. Mount the host root read-only on ZFS nodes. The scheduler checks
  online pools at 02:00 America/Los_Angeles using `zpool status -jp`.
  It skips active and paused scans. See the calendar policy below.
- `-mode=smart -instance=NODE -url=IMPORT_URL` needs privileged access to
  local disks and a VictoriaMetrics Prometheus import URL. It reports ATA and NVMe
  history at startup and every 15 minutes. It requests short tests on
  Saturdays at 04:00 UTC. Each disk has one regular extended slot per
  calendar quarter. Each month offers six slots at 00:00 UTC on the second
  and third Sundays and the Tuesday and Thursday after each. The drive
  serial (64-bit FNV-1a modulo 18) selects the slot independently of node,
  device path and discovery order. Use `-mode=smart -check` to see upcoming
  times. Slots are at least 48 hours apart. Multiple disks can share a slot.

  A disk assigned to month two or three also gets a catch-up opportunity
  in its former first-month weekday slot if the last finished extended test
  is at least 98 powered-on days old. This can add one test during migration
  or after a missed quarter. Missing history alone never adds a test.
  Forecasts assume continuous power. The dispatcher reads actual hours.
  It tests each supported serial once, skipping busy drives. NVMe commands
  target controllers, never individual namespaces. No forced tests or
  aborts are issued. Linux nodes without eligible drives need no opt-out.

Enable `-zfs-aware` in both modes with the host root mounted read-only
at `/host`. On nodes with `/host/dev/zfs`, SMART reads the host's
`zpool status -jpLP` at dispatch. It maps sd partitions and NVMe namespaces
to physical test targets and starts at most one extended test per top-level
vdev. Active tests or unreadable peers block their group. Non-online pools
and ongoing or paused scans block all their members. Other disks are
independent. If topology cannot be resolved, extended starts wait.
The scrub scheduler also checks for active member tests before claiming a
scrub and retries within the existing 02:00 window.

Deferred serials persist across restarts. The next extended timestamp
shows the next retry at 00:00 UTC Sunday through Thursday. Friday and
Saturday are excluded to leave room for Saturday short tests. The
scheduler consumes the marker before attempting a start.

Mount a persistent, node-local directory at `/var/lib/kabbie` (or use
`-state-dir`). SMART claims each dated batch once. ZFS claims each pool
before issuing a scrub command. A failed start retains its claim for the day.
Inspect logs for errors and manually retry affected targets when safe.
The agent never imports pools, clears errors or resumes paused scrubs.

### ZFS calendar policy

Set `HOLIDAY_CALENDAR_URL` to a public US holiday iCalendar subscription
and `SCHOOL_CALENDAR_URL` to the private school subscription URL.
Both feeds must use direct HTTPS URLs. The scheduler checks today and
tomorrow for holidays or school events with titles such as No School,
Closed, Closure, Winter Break, Recess or Vacation. A missing or unreadable
calendar defers the decision. Fetch errors retry every five minutes during
the scheduled hour. URLs and event titles stay out of logs.

Normally a scrub starts on the first Monday. A blocked Monday cancels that
month's run if the next first Monday is clear and within two calendar months
of the start of the pool's last completed scrub. Otherwise the scheduler
takes the earliest available clear window, checking each day. If ZFS has
no completed scrub history, the first clear day from the first Monday onward
is eligible. A blackout takes precedence over the deadline. Overdue pools
are logged. The scheduler never stops a running scrub.

### Schedule previews

ZFS loads both calendars at startup and hourly, retrying failed refreshes
after 15 minutes. The preview uses the latest successful snapshot only while
refreshes are healthy. Actual scrub decisions always fetch fresh calendars.
Logs report calendar health, closure counts, changes to upcoming maintenance
times and skipped first Mondays. SMART slots are in UTC and scrub times
include the local offset. Busy drives or pools can still skip a scheduled run.

Supply `-instance` and `-url` to both agents for 15-minute VictoriaMetrics
samples. Use `last_over_time(metric[45m])` between samples.

| Metric | Meaning |
| --- | --- |
| `smart_selftest_next_timestamp_seconds` | Next slot by node, serial and test type |
| `zfs_scrub_next_timestamp_seconds` | Next eligible start by node and pool, zero if no clear window in 100 days |
| `zfs_calendar_refresh_success` | One if the latest refresh validated both feeds, zero on failure |
| `zfs_calendar_last_success_timestamp_seconds` | Last successful refresh, zero until the first success |
| `zfs_school_closure_events` | Matching non-cancelled entries across the school feed, including past entries |

Timestamps are Unix seconds. Check refresh health before using the last
closure count or scrub forecast. Pools with active or paused scans have
no new forecast until they become eligible.
