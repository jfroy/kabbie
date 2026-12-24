# Changes and releases

Use conventional commit titles for squash merges. Use `fix:` for runtime
updates, `feat:` for new features, and `chore:` for CI-only maintenance.
The `go` and `build` checks run on pull requests and main. They verify Go
code and build the smarttest image for linux/amd64 and linux/arm64.

Renovate opens pull requests. Minor, patch and digest updates can squash
automatically once the required checks pass. Major updates require review.
Keep both GitHub Actions checks required on main when renaming jobs.

The release workflow runs on Mondays at 15:43 UTC or by manual dispatch on
main. It reruns both checks before computing the next version from conventional
commits. When a release is due it publishes the GitHub release and a signed
multi-architecture image at ghcr.io/jfroy/smarttest. The full version, minor
version, latest and short SHA tags point to that build. If publishing fails
after tagging, rerun the failed jobs from that workflow run.
