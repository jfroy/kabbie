# kabbie
Clusters have chores.

## SMART self-test history

The smarttest image includes a separate read-only command. Run
`smart-history -instance node /dev/sda /dev/sdb` to print Prometheus samples.
Without device arguments it reads whole /dev/sd devices. Pass `-url` with a VictoriaMetrics
Prometheus import URL to POST the batch. The image entrypoint still starts
tests, so select /usr/local/bin/smart-history explicitly for collection.

Each drive needs a serial, power-on hours and the standard ATA self-test log.
The newest finished short and extended attempts are reported independently.
Age measures powered-on seconds using the 16-bit log lifetime. A missing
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
  local disks and a VictoriaMetrics Prometheus import URL. It reports ATA
  history at startup and every 15 minutes. It requests short tests on
  Saturdays at 04:00 UTC and long tests on Jan/Apr/Jul/Oct 15 at 00:00 UTC.
  It probes whole sd devices, skips unsupported or busy drives, and tests
  each ATA serial once. No forced tests, NVMe tests or aborts are issued.

Mount a persistent, node-local directory at `/var/lib/kabbie` (or use
`-state-dir`). Each mode claims its dated batch once during the scheduled
UTC hour. Restarts outside the hour do not catch up. A crash, skipped target
or command failure leaves the claim in place to avoid repeating work.
Inspect logs for errors and manually retry affected targets when safe.
The agent never imports pools, clears errors or resumes paused scrubs.
