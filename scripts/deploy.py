"""Deploy local manifests with a short-lived GitHub identity. Python standard library only."""

import base64
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
import urllib.parse
import urllib.request


class DeploymentError(Exception):
    """A diagnostic that is safe to include in the workflow log."""


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        raise DeploymentError("The identity endpoint unexpectedly redirected the request")


def request_token(audience):
    """Use the runner's request credential only with its own HTTPS identity endpoint."""
    url = os.environ["ACTIONS_ID_TOKEN_REQUEST_URL"]
    if urllib.parse.urlsplit(url).scheme != "https":
        raise DeploymentError("An HTTPS Actions identity endpoint is required")
    url += ("&" if "?" in url else "?") + urllib.parse.urlencode({"audience": audience})
    request = urllib.request.Request(url, headers={
        "Authorization": "Bearer " + os.environ["ACTIONS_ID_TOKEN_REQUEST_TOKEN"]
    })
    try:
        with urllib.request.build_opener(NoRedirect).open(request, timeout=15) as response:
            token = json.load(response)["value"]
        # Only use exp for refresh scheduling. The API server authenticates the token.
        payload = token.split(".")[1]
        expires = int(json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))["exp"])
    except (OSError, ValueError, KeyError, IndexError, TypeError) as exc:
        raise DeploymentError("GitHub ID token request failed. Check id-token: write") from exc
    if expires <= time.time() + 90:
        raise DeploymentError("GitHub returned a token too close to expiry")
    return token, expires


def write_config(directory, server, ca, namespace):
    url = urllib.parse.urlsplit(server)
    if (url.scheme != "https" or not url.hostname or url.username is not None or
            url.path not in ("", "/") or url.query or url.fragment or url.port == 0):
        raise DeploymentError("KUBE_SERVER must be an HTTPS API endpoint")
    if b"-----BEGIN CERTIFICATE-----" not in base64.b64decode(ca, validate=True):
        raise DeploymentError("KUBE_CA_B64 must contain the public API CA certificate")
    path = directory / "config"
    config = {
        "apiVersion": "v1", "kind": "Config", "current-context": "deploy",
        "clusters": [{"name": "target", "cluster": {"server": server, "certificate-authority-data": ca}}],
        "users": [{"name": "github", "user": {"tokenFile": str(directory / "token")}}],
        "contexts": [{"name": "deploy", "context": {
            "cluster": "target", "user": "github", "namespace": namespace
        }}],
    }
    path.write_text(json.dumps(config))
    return path


def refresh(directory, audience):
    token, expires = request_token(audience)
    if os.environ.get("GITHUB_ACTIONS") == "true":
        print("::add-mask::" + token, flush=True)
    pending = directory / "pending"
    pending.write_text(token)
    pending.replace(directory / "token")
    # client-go can cache the contents of a tokenFile for a minute.
    return expires - 90


def kubectl(config, namespace, audience, args, timeout):
    directory = config.parent
    command = ["kubectl", "--kubeconfig", str(config), "--namespace", namespace, *args]
    # Do not forward the Actions request credential to kubectl or its subprocesses.
    env = {"PATH": os.environ["PATH"], "HOME": str(directory)}
    deadline = time.monotonic() + timeout
    renew = refresh(directory, audience)
    with subprocess.Popen(command, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
        try:
            while True:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise DeploymentError("Timed out waiting for " + " ".join(args[:2]))
                try:
                    out, err = proc.communicate(timeout=min(remaining, max(0, renew - time.time())))
                    break
                except subprocess.TimeoutExpired:
                    if time.time() >= renew:
                        renew = refresh(directory, audience)
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.communicate()
    if proc.returncode:
        # Validation errors can include complete manifests. Never echo raw stderr.
        for pattern, message in (
            (b"x509", "Check the API hostname and CA certificate"),
            (b"unauthorized", "Check the OIDC issuer, audience and required claims"),
            (b"credentials", "Check the OIDC configuration and token expiry"),
            (b"forbidden", "Check the repository grant and target namespace"),
            (b"timed out", "Deployment timed out"),
            (b"progress deadline", "Deployment exceeded its progress deadline"),
        ):
            if pattern in err.lower():
                raise DeploymentError(message)
        raise DeploymentError("kubectl failed. Check connectivity, manifests and workload status")
    return out.decode().splitlines()


def deploy():
    namespace = os.environ["DEPLOY_NAMESPACE"]
    audience = os.environ["KUBE_AUDIENCE"]
    timeout = int(os.environ["ROLLOUT_TIMEOUT"])
    method = os.environ["DEPLOY_METHOD"]
    root = Path("application").resolve(strict=True)
    path = (root / os.environ["MANIFEST_PATH"]).resolve(strict=True)
    if not path.is_relative_to(root) or not path.is_dir() or method not in ("yaml", "kustomize"):
        raise DeploymentError("Specify a local manifest directory and method yaml or kustomize")
    if not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", namespace):
        raise DeploymentError("Invalid target namespace")
    if not audience.strip() or timeout < 1:
        raise DeploymentError("KUBE_AUDIENCE and a positive rollout timeout in seconds are required")

    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir=os.environ["RUNNER_TEMP"]) as tmp:
        config = write_config(Path(tmp), os.environ["KUBE_SERVER"], os.environ["KUBE_CA_B64"], namespace)
        flag = "-k" if method == "kustomize" else "-f"
        print(f"Applying {method} manifests in {namespace}", flush=True)
        resources = kubectl(config, namespace, audience, ["apply", flag, str(path), "-o", "name"], 300)
        if not resources:
            raise DeploymentError("No resources were applied")
        deployments = sorted({r for r in resources if re.fullmatch(r"deployment(?:\.apps)?/[a-z0-9.-]+", r)})
        for name in deployments:
            print(f"Checking {name}", flush=True)
            kubectl(config, namespace, audience,
                    ["rollout", "status", name, f"--timeout={timeout}s"], timeout + 15)
        print(f"Applied {len(resources)} resources and verified {len(deployments)} Deployment rollouts")


if __name__ == "__main__":
    try:
        deploy()
    except DeploymentError as error:
        sys.exit(str(error))
    except (OSError, KeyError, ValueError):
        sys.exit("Check the deployment inputs, GitHub permissions, kubectl and repository variables")
