# AK3S

AK3S is an alternative to Azure Kubernetes Service (AKS) for small deployments that need to keep costs low. It configures upstream K3s and bundles essential platform services on an existing Linux VPS. The official K3s installer manages installation, upgrades, and services; its generated scripts manage removal.

A **VPS (virtual private server)** is a virtual machine rented from a hosting provider, with allocated CPU, RAM, disk, networking, and root access. AK3S works inside a VPS that meets its [requirements](docs/vps.md), regardless of provider; Hetzner Cloud is one example.

Support focuses on the **control plane**, which manages the Kubernetes cluster. The default single server also runs your applications, avoiding a separate worker VPS. You manage maintenance, backups, security, and availability.

## What's installed

| Capability | Component | Purpose |
| --- | --- | --- |
| Kubernetes | K3s and containerd | Run and manage containers |
| Networking and DNS | Flannel, kube-proxy, CoreDNS | Connect workloads and discover services |
| Load balancer | K3s ServiceLB | Expose LoadBalancer Services through VPS ports |
| Ingress | NGINX Kubernetes Ingress Controller | Route HTTP/HTTPS to applications |
| Certificates | cert-manager and Let's Encrypt | Issue and renew HTTPS certificates |
| Dashboard | AK3S dashboard | Cluster health, configuration, and upgrade guidance |
| Kubernetes UI | Headlamp | Browse workloads and cluster resources |
| Metrics | VictoriaMetrics | Store and query infrastructure and application metrics |
| Logs | VictoriaLogs and vlagent | Collect and query container logs |
| Resource metrics | metrics-server | Support `kubectl top` and resource-based autoscaling |
| Storage | local-path provisioner | Provide persistent volumes on the VPS's disk |

These components provide Kubernetes capabilities on a single server. ServiceLB does not create a cloud load balancer, and local storage is not replicated. Headlamp, metrics, and logs are private by default; metrics and logs retain data for seven days.

Traefik is disabled. The ingress controller uses [`nginx.org/` annotations](https://github.com/nginx/kubernetes-ingress).

## Install

Use Ubuntu 24.04+ or Debian 12+, systemd, disabled swap, and Linux amd64/arm64. Start with 2 virtual CPUs (vCPUs), 4 GB RAM, and 40 GB SSD. Installation needs root and outbound HTTPS. Configure the [firewall](docs/vps.md#firewall-requirements) first.

To try the full setup locally before renting a VPS, follow the [Windows Subsystem for Linux 2 (WSL2) testing guide](docs/wsl-testing.md). It uses the same installer and runtime checks as a VPS, with local networking and test certificates.

Replace `vX.Y.Z` with a published [release](https://github.com/jgador/ak3s/releases):

```bash
VERSION=vX.Y.Z
curl -fL "https://github.com/jgador/ak3s/releases/download/$VERSION/install.sh" -o install.sh
# Review the script before running it.
sudo bash install.sh "$VERSION"
```

Create `/etc/ak3s/values.yaml`:

```yaml
acme_email: you@example.com
kubernetes_api_endpoint: 203.0.113.10 # replace with your VPS's IPv4 or API DNS name
```

```bash
sudo ak3s install --dry-run
sudo ak3s install
sudo ak3s status
```

The installer downloads the AK3S binary and verifies its checksum; Go and a repository checkout are unnecessary. Its command-line interface (CLI) verifies the pinned official K3s installer and binary, runs that installer, waits for readiness, and uses Helm to install the pinned platform charts. Dry-run previews changes without changing the host or cluster.

For existing AK3S nodes, follow the [migration guide](docs/migration.md). See [the K3s lifecycle](docs/k3s-lifecycle.md) for the underlying workflow and [removal](docs/operations.md#removal) for deliberate cluster deletion.

For [passwordless deployments from GitHub Actions](docs/github-actions-oidc.md),
enable optional OpenID Connect (OIDC) authentication on the servers. Use
`sudo ak3s access` to authorize repositories by ID in existing namespaces.
The reusable workflow applies YAML or Kustomize manifests, then verifies
Deployment rollouts using short-lived credentials.

For an application, download [app.yaml](examples/app.yaml), change its hostname, point DNS to the VPS, and apply it:

```bash
sudo k3s kubectl apply -f app.yaml
```

The example uses Let's Encrypt staging. After testing issuance, select `letsencrypt-production` and enable `nginx.org/ssl-redirect`.

Optional applications use standard Kubernetes manifests independently of the
platform. This repository includes a standalone [PostgreSQL recipe](applications/postgres/README.md)
for the shared `psql-server`, with local persistent storage and TLS access.
The `20Gi` local-path request is not a quota: database files can grow into the
existing disk's free space. Monitor disk use; local-path does not support PVC
expansion. Each application repository provisions its own `psqldb-<application>`
database, roles, and migrations. Follow the [PostgreSQL update guide](applications/postgres/README.md)
to reuse your existing server, set a custom DNS name in a private local copy,
and enable public TLS access with firewall rules restricted to your client IPs.
The YAML files stay on your workstation; PostgreSQL and its data run on the VPS.

## Reference

- [VPS and firewall setup](docs/vps.md)
- [WSL2 testing before a VPS deployment](docs/wsl-testing.md)
- [Runtime testing on WSL2 or a VPS](docs/runtime-testing.md)
- [Configuration](docs/configuration.md)
- [GitHub Actions deployments and repository permissions](docs/github-actions-oidc.md)
- [Optional applications and PostgreSQL](docs/applications.md)
- [Access, upgrades, backups, and troubleshooting](docs/operations.md)
- [Architecture and availability](docs/architecture.md)

## Development

With Go 1.25+, Make, Bash, and jq 1.6+:

```bash
go mod download
make build    # bin/ak3s for your machine
make verify   # tests, vet, formatting, shell syntax
make release  # Linux amd64/arm64 binaries and checksums in dist/
```

Develop on `master` and backport selected fixes to protected `release/<major>.<minor>`
branches. Releases are published manually from a release branch. See
[testing](docs/testing.md) and [releases and backports](docs/releases.md).
Licensed under [MIT](LICENSE).

The third-party skills in `.agents/skills/` are copyright © 2026 Emil Kowalski
and are distributed under the MIT License.
[Upstream source at `82d613b`](https://github.com/emilkowalski/skills/tree/82d613b20ae1ef6e8c1951232d8f8edabf784f95/skills) ·
[Upstream MIT license](.agents/skills/emilkowalski-LICENSE.txt)

For [local secret scanning](docs/secret-scanning.md), use Bash, jq, and
Gitleaks 8.30.1 or newer 8.x, then run `make secrets-setup` and
`make gitleaks`. The pre-commit hook checks staged content before each commit.

The [AK3S dashboard](dashboard/README.md) is deployed with the platform in
namespace `ak3s`. It shows live cluster summaries, sanitized configuration, and
upgrade guidance, with links to Headlamp and the observability tools.
Set `dashboard_hostname` for [shared HTTPS access](docs/operations.md#shared-hostname)
at `/`, `/metrics`, `/logs`, and `/headlamp`.
For the same paths through local port-forwarding, set `dashboard_shared_paths: true`;
see [WSL shared-path testing](docs/wsl-testing.md#test-shared-ui-paths).

For a local AK3S test cluster, `make port-forward` forwards the dashboard and all
three tool Services in the background. Open `http://127.0.0.1:5173` for the
dashboard, including from Windows through WSL. Use `make port-forward-status`
to check them and `make port-forward-stop` when finished. Node.js is only needed
for frontend development. Run `sudo ak3s headlamp-token` to request a `12h` viewer
login token, or `make headlamp-token` from a source checkout.
See [local UI access](docs/operations.md#start-all-uis-for-local-testing)
and [building the dashboard image](dashboard/README.md#build-and-deploy-local-source).

For a fresh local WSL installation test, invoke `$clean-slate` from this repository
to use the [AK3S cleanup skill](.agents/skills/clean-slate/SKILL.md). It removes
verified cluster data and AK3S configuration while preserving source and shared
developer tools. The skill is repository-local and runs only when explicitly
invoked.

The Codex hook in `.codex/hooks.json` runs `gofmt` on changed Go files after edits and shell commands. [AGENTS.md](AGENTS.md#final-wording-review) directs the agent to review wording after implementation and verification, while preserving technical decisions and program behavior.

Review and trust new or changed hooks with `/hooks` in Codex. [Codex skips them until their current definitions are trusted](https://learn.chatgpt.com/docs/hooks#review-and-trust-hooks).

### Coding agent temporary files

Use `.tmp/` for temporary test runs and files, including Playwright scripts, screenshots, traces, and logs. Remove them when finished. Git ignores the contents; keep `.gitkeep`.
