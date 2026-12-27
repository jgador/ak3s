# Testing and releases

To try a full installation before deploying to a VPS, start with the [WSL2 testing guide](wsl-testing.md). It provides separate paths for [a published release](wsl-testing.md#a-test-a-published-release) and [local source before release](wsl-testing.md#b-test-local-source-before-release). Both use a disposable Linux environment and run the same [runtime checklist](runtime-testing.md) used on a [VPS](vps.md). The development tests below do not install a cluster.

Use Go 1.25+, Make, Bash, jq 1.6+, and standard Linux utilities:

```bash
go mod download
make build
make verify
make release
```

The normal tests use simulated host operations and process execution and need no root, cluster, or cloud credentials. They run offline after module download. Release builds produce static Linux amd64/arm64 binaries, the installer, and checksums in `dist/`.

Headlamp token tests check local server ownership and readiness, command arguments,
token-only output, rejected responses, and temporary cache cleanup. They do not
request real tokens.

For local credential checks, follow [secret scanning](secret-scanning.md).
`make secrets-test` runs isolated scanner and hook tests with Bash, jq, and
Gitleaks 8.30.1 or newer 8.x. `make gitleaks` checks the index and working
files. `make gitleaks ARGS=history` checks the complete history available locally.

`make test-install-local` tests the local source installation helper with the
real AK3S configuration parser and simulated Docker, K3s, and installation
commands. It checks first installs, reruns, custom image tags, configuration
preservation, temporary file cleanup, and failures or interruptions between
steps. It requires no root, Docker daemon, or cluster and runs in `make verify`.

`make test-port-forward` tests the background UI helper with simulated K3s
commands and real loopback sockets. It needs Python 3.9+, curl, and the
Linux tools listed in the [access guide](operations.md#start-all-uis-for-local-testing),
with ports 5173, 8080, 8428, and 9428 free. Tests cover repeated starts and stops,
dead processes, startup failures and timeouts, interrupted startup, stale process
records, occupied ports, and concurrent commands. All four listeners use the
same Kubernetes port-forward contract.
The tests use no cluster or credentials. Validate
actual service access and Windows-to-WSL forwarding on a running test cluster.

Validate the manual PostgreSQL manifests against a disposable cluster and check
database startup, persistence, and backup restoration using the
[PostgreSQL runtime checks](applications.md#runtime-validation).

`make test-postgres` checks the PostgreSQL update with
`kubectl kustomize` and a disposable local Docker container. It requires Docker,
kubectl, OpenSSL, Python 3 with PyYAML, and ripgrep. The local Docker socket must
be available, and the test user must be able to assign UID/GID `999` to temporary
files. The test pulls the pinned PostgreSQL image if it is not cached and binds
only a random loopback port. It checks TLS enforcement and verification,
authentication failures, certificate rotation, shutdown, and persistence. It
starts with an existing database, verifies the TLS update retains identity and
passwords, and checks the previous launch configuration. It
does not read a kubeconfig or access a cluster. It is a separate target from
`make verify` because it requires Docker.

Run `python3 -B scripts/deploy_test.py` with Python 3.9+ for the offline
deployment helper tests. CI runs them alongside verification. These use
simulated token requests and kubectl processes. The separate
[hosted OIDC test](runtime-testing.md#github-actions-oidc) requires a manual
GitHub Actions run.

## Integration checks

Validate real pinned downloads and Helm rendering without a cluster:

```bash
go test -tags integration -run 'TestPinned(Charts|Installer|K3sArtifacts)' -v ./internal/ak3s
```

The installer contract test downloads the pinned, unmodified upstream script and
runs it with temporary install directories, fictional binaries, and simulated
service/firewall commands. It checks server and agent unit generation, local
artifact checksums, unchanged reruns, configuration restarts, and upgrades. It
syntax-checks the generated removal scripts without executing them. The artifact
test downloads both pinned K3s binaries and verifies their hashes without running
either binary. Normal tests simulate migration, interrupted installation/removal,
ownership, token and version checks, and CLI confirmation and dry-run boundaries.

Before releasing, use disposable supported VPSs or full Linux virtual machines to check installation, reruns, upgrades, interrupted-run recovery, ingress and TLS, dashboard permissions, metrics and log ingestion, and backup restoration. Follow the [runtime checklist](runtime-testing.md) and repeat public networking and certificate checks on a real VPS. WSL2 provides a local test environment, but its kernel, network, and startup behavior differ from a VPS. Check etcd quorum (a majority of servers available) if testing a redundant control plane. Unit and rendering tests do not prove runtime readiness.

## Publishing

Develop on `master`, backport selected fixes to protected `release/<major>.<minor>`
branches, and publish manually from a release branch. See the
[release and backport guide](releases.md) for branch creation, protection,
backport commands, publication, and failed-run handling.

Merging a pull request or pushing a tag does not publish a release. `make release`
only builds local artifacts. `make test-release` checks the release source and
version guards using simulated GitHub responses; it also runs in `make verify`.
