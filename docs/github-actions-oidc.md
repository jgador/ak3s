# Deploy from GitHub Actions with OIDC

Configure authentication once on each K3s server. Then grant each application
repository access to an existing namespace. No Kubernetes credentials or SSH
keys belong in GitHub. No GitHub credentials are needed on the server.

## 1. Prepare the API endpoint

The runner needs an HTTPS route to the Kubernetes API, normally on port 6443.
Each server needs outbound HTTPS to the issuer for discovery and signing keys.
GitHub does not call the API to deliver tokens. AK3S does not open ports,
change DNS, or configure a proxy.

Use a DNS name or IP covered by the API serving certificate. For an additional
DNS name, preserve the existing `kubernetes_api_endpoint` and add the name to
`tls_sans` on every server, keeping any existing entries. Verify the certificate
from the runner's network. Dashboard HTTPS and its login are separate from
API authentication. A standard Cloudflare proxy does not forward port 6443.

Prefer restricted network access. Standard hosted runners share large IP
ranges with other customers. If the API is public, keep K3s updated, monitor
failed authentication and restrict traffic where possible. Never disable TLS
verification. Keep a separate working administrator connection during changes.

## 2. Enable authentication on the server

For an existing installation, [back up the node](operations.md#backups) and
[install a release with OIDC support](migration.md) in place. Retain your
existing settings in `/etc/ak3s/values.yaml`. Add this section with real IDs
and an audience unique to this cluster.

```yaml
oidc:
  issuer_url: https://token.actions.githubusercontent.com
  client_id: ak3s-production
  username_claim: repository_id
  username_prefix: "github:"
  required_claims:
    repository_owner_id: "12345678"
    actor_id: "12345678"
    run_attempt: "1"
```

Find your numeric user ID at `https://api.github.com/users/USERNAME` in the
top-level `id` field. For a personal repository, both IDs above identify the
owner. For an organization use its numeric ID for `repository_owner_id` and
the allowed user's ID for `actor_id`. Quote all claim values.

```bash
sudo ak3s apply --dry-run
sudo ak3s apply
sudo ak3s status
```

Use `install` for a new node. If the K3s pin changes, follow the
[upgrade procedure](operations.md#apply-and-upgrade) with `upgrade --dry-run`
and `upgrade`. The initial change restarts K3s and briefly interrupts the API on
a single server. Reapplying unchanged settings needs no additional restart.
Apply identical authentication settings on every server, including joining
servers with `platform: false`, one at a time. Omit `oidc` on agents.

K3s validates the GitHub signature using published keys and checks the issuer,
audience, expiry and every required claim. The audience is public and any
workflow can request it. The owner check prevents a transferred repository
retaining access under another owner. The actor check applies to the original
event actor. The first-attempt check rejects job reruns, including your own.
Start a fresh manual run to retry.

**Protect all workflows in a trusted repository.** These claims do not restrict
events, branches or workflow files. Another workflow satisfying the same
conditions can use the repository's permissions. Review changes to Actions,
deployment inputs and manifests. Avoid privileged runs of untrusted code,
especially pull request code. Protect deployment branches and limit token
issuance to the deployment job. A staging cluster should use its own audience,
endpoint, CA and grants.

## 3. Authorize one repository

As administrator, create the namespace and any application Secrets separately.
For example, after verifying the selected local cluster on the server, run

```bash
sudo k3s kubectl --kubeconfig /etc/rancher/k3s/k3s.yaml create namespace application-a
sudo ak3s access grant example-owner/web --namespace application-a --dry-run
sudo ak3s access grant example-owner/web --namespace application-a
sudo ak3s access list --namespace application-a
```

A public name lookup checks the GitHub owner ID. If lookup fails, the prompt
shows the API URL and a command for an authenticated workstation. For a private
repository, run `gh api repos/example-owner/web --jq '.id'` there, or obtain
`github.repository_id` in a trusted workflow. Verify the ID before entering it.
For an offline grant use `sudo ak3s access grant 100001 --namespace application-a`.
A manual ID cannot be checked against a name. Only the ID authorizes access.

The server command uses the local administrator kubeconfig. It creates a
namespaced Role and RoleBinding called `ak3s-github-deployer`. Repository
`100001` becomes a `User` subject named `github:100001`. Names supplied during
grant are stored as descriptive annotations. The application chooses the
namespace in its workflow. Repeat the grant for each additional namespace or
repository. This does not restart K3s.

| Resources | Allowed verbs |
| --- | --- |
| Deployments | get, list, watch, create, patch, update |
| ConfigMaps, Services, Ingresses | get, create, patch, update |

No delete verbs, direct Secret access, Namespace management or RBAC permissions
are granted. Review existing grants, including those for `system:authenticated`.
Kubernetes permissions are additive.

**Treat the namespace as a shared trust boundary.** A second repository
requires confirmation, defaulting to no. Every authorized repository can
change every supported application resource there. Deployment updates can
replace Pods, reference Secrets or use a privileged service account. Isolate
unrelated applications, keep workload identities minimal, and enforce Pod
Security and network policies appropriate to the workloads. Use admission
policies for stricter controls on images, Pods or exposed Services.

## 4. Configure the application repository

Set these **Actions repository variables** under Settings → Secrets and
variables → Actions → Variables. Set them on the calling repository.

| Variable | Value |
| --- | --- |
| `KUBE_SERVER` | Full HTTPS API URL, for example `https://api.example.com:6443` |
| `KUBE_CA_B64` | Single-line base64 encoding of the public serving CA certificate |
| `KUBE_AUDIENCE` | Exact `oidc.client_id`, for example `ak3s-production` |

For a direct K3s connection, obtain the public CA on the trusted server with

```bash
sudo base64 -w 0 /var/lib/rancher/k3s/server/tls/server-ca.crt
echo
```

Never upload a private key, administrator kubeconfig, join token or service
account token. Update the variable when the CA changes. Restrict changes to
the endpoint and CA because they determine where the runner sends its token.
GitHub does not mask configuration variables in logs.

Copy [the caller workflow](../examples/github-actions/deploy.yaml) into the
application repository at `.github/workflows/deploy.yaml`. Replace the example
workflow owner, repository and revision with the reviewed public AK3S workflow
and its full commit SHA. Choose the deployment branch, namespace and path.
The example supports pushes and manual runs from `main`. The job needs
`contents: read` for checkout and `id-token: write` to request a GitHub ID token.

For a smoke test, copy [the example directory](../examples/github-actions/)
to `kubernetes/` in the application repository. Choose one of these inputs.

| `method` | `path` | Operation |
| --- | --- | --- |
| `yaml` | `kubernetes/yaml` | Apply the files in that directory with `-f` |
| `kustomize` | `kubernetes` | Apply the Kustomization with `-k` |

Keep administrator resources out of both paths. Omit `metadata.namespace` or
match the workflow namespace. Pin application images in your own manifests.
Registry authentication and image builds are separate from cluster access.

The [reusable workflow](../.github/workflows/deploy.yaml) runs on GitHub.com
hosted Ubuntu runners. It uses its own revision for tooling and the caller's
revision for manifests. It requests a short-lived token for the cluster and
uses a private temporary kubeconfig with explicit CA verification. It refreshes
credentials based on token expiry and removes temporary files on exit.

Each applied Deployment must complete its rollout within `timeout_seconds`
(default 300 seconds per Deployment). Services, Ingresses and ConfigMaps do
not have rollout checks. The workflow neither prunes removed manifests nor
rolls back failures. An administrator can inspect the affected resources and
explicitly roll back or delete them. A failed apply can leave partial changes.

## 5. Revoke or disable

```bash
sudo ak3s access list
sudo ak3s access revoke example-owner/web --namespace application-a --dry-run
sudo ak3s access revoke example-owner/web --namespace application-a
```

Use the stored name or numeric ID. Listing and revocation work offline from
GitHub, even after disabling OIDC. Revocation removes one subject, leaving the
Role, other grants, workloads and data intact. Check other bindings and repeat
for any other namespaces. Already issued tokens can still authenticate until
expiry. New requests lose this grant once the binding update propagates.

To disable authentication, remove the entire `oidc` section and repeat the
dry-run and apply on each server. RBAC objects remain. Revoke stale grants
before changing issuers or identity mappings. Use a distinct username prefix
per identity source to avoid inheriting old permissions.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Timeout | Runner DNS, route, firewall and API port. Check server access to GitHub discovery and signing keys. |
| TLS validation failure | Match the hostname to certificate SANs, and check the server CA and its encoding. |
| HTTP 401 | Check issuer, audience, clock, expiry, quoted claims, original actor and run attempt. Allow time for discovery after a restart. |
| HTTP 403 | Check repository ID, username prefix, namespace and `ak3s access list`. Inspect other RBAC bindings as administrator. |
| Unmanaged API arguments | Restore the last managed configuration and checkpoint. AK3S will not adopt external flags or drop-ins. |
| Failed rollout | Inspect the Deployment, Pod events, image pulls and readiness probes as administrator. |

See [runtime testing](runtime-testing.md#github-actions-oidc),
[GitHub's claim reference](https://docs.github.com/en/actions/reference/security/oidc),
[Kubernetes authentication](https://kubernetes.io/docs/reference/access-authn-authz/authentication/#openid-connect-tokens)
and [RBAC security](https://kubernetes.io/docs/concepts/security/rbac-good-practices/).
