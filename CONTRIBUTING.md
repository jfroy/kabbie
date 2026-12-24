# Changes and releases

Use conventional commit titles for squash merges. Use `fix:` for runtime
updates, `feat:` for new features, and `chore:` for CI-only maintenance.
The `go` and `build` checks run on pull requests and main. They verify Go
code and build the smarttest image for linux/amd64 and linux/arm64.

Renovate opens pull requests. Minor, patch and digest updates can squash
automatically once the required checks pass. Major updates require review.
Keep both GitHub Actions checks required on main when renaming jobs.

## Releases

Release Please maintains a release PR on pushes to main. On Mondays at
15:43 UTC or manual dispatch of release-please on main, the workflow requests
a squash merge once the required checks pass. After merge, Release Please
creates the GitHub release and v-prefixed tag. The tag starts release.yaml,
which signs and publishes ghcr.io/jfroy/smarttest for both architectures.
Rerun the failed tag workflow if publishing fails.

Install daddy-ro on this repository with Contents, Pull requests and Issues
read/write access. In Actions settings, provide the app client ID as the
DADDY_RO_CLIENT_ID variable and its PEM private key as the DADDY_RO_PRIVATE_KEY
secret. The app token lets release PRs run CI and tag pushes start publishing.
The publishing job uses its own GITHUB_TOKEN for GHCR.
