# Journey test of `robotelos dev up`

Status: TARGET. The test exists and fails at step 1 today. Decision: [ADR 0037](../../docs/adr/0037-release-versioning-and-publishing.md), "Amendment 2026-12-27" (decided, not built). Issues: robotelos/robotelos#1018 (parent) and #1019 (this slice).

The test follows the documented journey with a downloaded snapshot of the CLI: start `dev up`, sign in as the administrator, find a second user, take an agent from draft to a dev release and to a prod release with the second user's approval, chat with it. Only step 1 has a check. A later step has none yet and fails with `step N (name): no check written yet`. Step 1 fails today because `dev up` still looks for server binaries; the server images exist as snapshots, but `dev up` does not run them yet.

The test is opt-in. It has the build tag `devupjourney`; `make check` and CI compile and vet it and never run it.

## Before the run

Prerequisites: Go (the toolchain of `go.mod`), `cosign`, and a checkout of this repository to run the test from.

1. Download the snapshot CLI archive, `checksums.txt` and `checksums.txt.sigstore.json` from the `snapshot` pre-release on GitHub. Put them in their own new, empty directory.
2. Verify the signature of `checksums.txt`, then the checksum of the archive against its line in `checksums.txt`. This is your step. The test does not do it. The snapshot's `checksums.txt` is signed by the snapshot workflow on `main` (as in "Verify the signature and the checksums" of `site/content/docs/getting-started/install.md`):

   ```sh
   cosign verify-blob checksums.txt \
     --bundle checksums.txt.sigstore.json \
     --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' \
     --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'
   ```

   For a release or a release candidate, download from `https://github.com/robotelos/robotelos/releases/download/<version>/` (not `latest`) and verify with the release workflow:

   ```sh
   base=https://github.com/robotelos/robotelos/releases/download/<version>
   curl --proto '=https' --tlsv1.2 -fsSLO "$base/checksums.txt" -O "$base/checksums.txt.sigstore.json"
   cosign verify-blob --bundle checksums.txt.sigstore.json \
     --certificate-oidc-issuer https://token.actions.githubusercontent.com \
     --certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$' \
     checksums.txt
   ```

3. Unpack the archive. The test needs only the `robotelos` binary (`robotelos.exe` on Windows).

Passing the checks does not prove that the CLI is a released one: a clean local build also reports a stamped version and `treeState` `clean`. The test refuses only a version of exactly `dev` and a `treeState` other than `clean`. That the file is the released one is what step 2 gives you.

## Run

```
ROBOTELOS_JOURNEY_CLI=/path/to/robotelos go test -tags devupjourney -count=1 -v -run TestTheDocumentedJourney ./cli/journey/
```

On Windows PowerShell: `$env:ROBOTELOS_JOURNEY_CLI = 'C:\path\to\robotelos.exe'` first. Without the variable the test skips and says why. The helper logic has ordinary unit tests: `go test ./cli/journey/`.

## What the test does and does not touch

- It copies the CLI alone into a new temporary directory and runs that copy. `dev up` looks for the server binaries next to its own executable first, so none is found.
- The child gets an environment built from an allowlist: `PATH` is one empty directory (no `docker`, no server binary), `ROBOTELOS_CONFIG`, home and temporary directories are inside a temporary directory, and no other `ROBOTELOS_*` and no `DOCKER_*` variable is passed. The state directory of `dev up` is derived from `ROBOTELOS_CONFIG`.
- It uses free loopback ports. It never runs `dev down` and never cleans a Docker resource. At the end it kills only the process it started.
- It builds no server package from source. `internal/architecture` checks that `cli/journey` imports nothing of this module.

Because Docker is out of reach, the test cannot reach a later step that needs containers. That is deliberate for now.

## Before a later slice gives the test access to Docker

Do not put `docker` on the `PATH` of the child before both of these hold:

1. `dev up` has per-installation names or ownership checks for the data database. Today it uses the fixed names `robotelos-dev-postgres`, `robotelos-dev-pgdata`, `robotelos-dev-control-postgres`, `robotelos-dev-control-pgdata` and `robotelos-dev-keycloak`, and it adopts an existing container or volume of that name (`cli/internal/devstack/devstack.go`, around lines 857 to 893). A run against a machine that holds a person's data volume would use that data.
2. The test refuses to start when any container or volume named `robotelos-dev-*` exists.

## Later steps

The chat step needs `robotelos-chat`, which is in the tools archive (`robotelos-tools_<version>_<os>_<arch>`), not in the CLI archive. That archive is then verified like the CLI archive.
