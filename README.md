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
  `/host`. Mount the host root read-only on ZFS nodes. On the first of each
  month at 02:00 UTC it starts asynchronous scrubs of online imported pools
  with no active or paused scan. Requires JSON support in zpool status.
- `-mode=smart -instance=NODE -url=IMPORT_URL` needs privileged access to
  local disks and a VictoriaMetrics Prometheus import URL. It reports ATA and NVMe
  history at startup and every 15 minutes. It requests short tests on
  Saturdays at 04:00 UTC. In January, April, July and October it starts long
  tests at 00:00 UTC on the second Sunday and the following Tuesday and
  Thursday. Each disk gets one of these three slots by serial number
  (64-bit FNV-1a modulo three), independent of node and device path. Use
  `-mode=smart -check` to see the weekday for each eligible disk.
  The 48-hour spacing reduces overlap without imposing a concurrency limit.
  Groups may be uneven, and a slow test can run into the next batch.
  It tests each supported serial once, skipping busy drives. NVMe commands
  target controllers, never individual namespaces. No forced tests or
  aborts are issued. Linux nodes without eligible drives need no opt-out.

Mount a persistent, node-local directory at `/var/lib/kabbie` (or use
`-state-dir`). Each mode claims its dated batch once during the scheduled
UTC hour. Restarts outside the hour do not catch up. A crash, skipped target
or command failure leaves the claim in place to avoid repeating work.
Inspect logs for errors and manually retry affected targets when safe.
The agent never imports pools, clears errors or resumes paused scrubs.
