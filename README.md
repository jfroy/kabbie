# kabbie
Clusters have chores.

## SMART self-test history

The smarttest image includes a separate read-only command. Run
`smart-history -instance node /dev/sda /dev/sdb` to print Prometheus samples.
Without device arguments it reads /dev/sd[a-z]. Pass `-url` with a VictoriaMetrics
Prometheus import URL to POST the batch. The image entrypoint still starts
tests, so select /usr/local/bin/smart-history explicitly for collection.

Each drive needs a serial, power-on hours and the standard ATA self-test log.
The newest finished short and extended attempts are reported independently.
Age measures powered-on seconds using the 16-bit log lifetime. A missing
attempt reports result 3 and age -1. A disk read error omits that disk and
returns a nonzero exit after publishing any usable reports.

Run `go test ./...` from smarttest. The image build also runs the tests.
