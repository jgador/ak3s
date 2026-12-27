"""Opt-in test for a fresh GitHub-hosted VM. Never use an external cluster."""

import base64
import os
from pathlib import Path
import re
import shutil
import ssl
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

from deploy import deploy, request_token

SERVER = "https://127.0.0.1:6443"
ADMIN = "/etc/rancher/k3s/k3s.yaml"
NAMESPACE = "oidc-demo"
AK3S = Path("bin/ak3s").resolve()
EXAMPLE = Path("examples/github-actions").resolve()


def run(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE).stdout.strip()


def admin(*args):
    return run("sudo", "k3s", "kubectl", "--kubeconfig", ADMIN, *args)


def verify_target():
    address = admin("config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")
    if address != SERVER or admin("get", "nodes", "-o", "name") != "node/oidc-test":
        raise SystemExit("Expected only the newly installed local test server")


def check_status(ca, token, expected, namespace=NAMESPACE, wait=False):
    url = f"{SERVER}/apis/apps/v1/namespaces/{namespace}/deployments"
    req = urllib.request.Request(url, headers={"Authorization": "Bearer " + token})
    deadline = time.monotonic() + (90 if wait else 0)
    while True:
        try:
            with urllib.request.urlopen(req, context=ca, timeout=10) as result:
                code = result.status
        except urllib.error.HTTPError as error:
            code = error.code
        if code == expected:
            print(f"Verified HTTP {code} for {namespace}", flush=True)
            return
        if time.monotonic() >= deadline:
            raise SystemExit(f"Expected HTTP {expected}, got {code}")
        time.sleep(2)


def main():
    if (os.getenv("GITHUB_ACTIONS") != "true" or os.getenv("RUNNER_ENVIRONMENT") != "github-hosted"
            or os.getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" or os.getenv("GITHUB_RUN_ATTEMPT") != "1"
            or subprocess.run(["sudo", "test", "-e", "/etc/rancher/k3s"]).returncode != 1):
        raise SystemExit("Start a new manual run on a fresh GitHub-hosted runner")
    owner = os.environ["TEST_OWNER_ID"]
    actor = os.environ["GITHUB_ACTOR_ID"]
    repo = os.environ["TEST_REPO_ID"]
    audience = "ak3s-test-" + os.environ["GITHUB_RUN_ID"]
    if not all(re.fullmatch(r"[0-9]+", value) for value in (owner, actor, repo, os.environ["GITHUB_RUN_ID"])):
        raise SystemExit("Invalid Actions metadata")
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir=os.environ["RUNNER_TEMP"]) as tmp:
        os.chdir(tmp)
        shutil.copytree(EXAMPLE, "application")
        values = Path(tmp) / "values.yaml"
        base = "platform: false\nnode:\n  name: oidc-test\n"
        enabled = base + f"""oidc:
  issuer_url: https://token.actions.githubusercontent.com
  client_id: {audience}
  username_claim: repository_id
  username_prefix: "github:"
  required_claims:
    repository_owner_id: "{owner}"
    actor_id: "{actor}"
    run_attempt: "1"
"""
        values.write_text(base)
        run("sudo", "swapoff", "-a")
        run("sudo", AK3S, "install", "--config", values)
        verify_target()
        values.write_text(enabled)
        run("sudo", AK3S, "apply", "--config", values)
        verify_target()
        admin("create", "namespace", NAMESPACE)
        pem = run("sudo", "cat", "/var/lib/rancher/k3s/server/tls/server-ca.crt")
        ca = ssl.create_default_context(cadata=pem)
        os.environ.update(KUBE_SERVER=SERVER, KUBE_CA_B64=base64.b64encode(pem.encode()).decode(),
                          KUBE_AUDIENCE=audience, DEPLOY_NAMESPACE=NAMESPACE, ROLLOUT_TIMEOUT="300")
        token, expiry = request_token(audience)
        check_status(ca, token, 403, wait=True)  # Authenticated but not yet authorized.
        access = ["sudo", AK3S, "access"]
        run(*access, "grant", repo, "--namespace", NAMESPACE)
        check_status(ca, token, 200, wait=True)
        check_status(ca, token, 403, namespace="default")
        check_status(ca, request_token(audience + "-wrong")[0], 401)
        for verb, resource in (("delete", "deployments"), ("get", "secrets"),
                               ("create", "rolebindings"), ("create", "namespaces")):
            result = subprocess.run(
                ["sudo", "k3s", "kubectl", "--kubeconfig", ADMIN, "auth", "can-i",
                 verb, resource, "--as=github:" + repo, "--namespace", NAMESPACE],
                text=True, stdout=subprocess.PIPE)
            if result.returncode != 1 or result.stdout.strip() != "no":
                raise SystemExit(f"Unexpected permission to {verb} {resource}")

        for method, path in (("yaml", "yaml"), ("kustomize", ".")):
            os.environ.update(DEPLOY_METHOD=method, MANIFEST_PATH=path)
            deploy()
        if admin("-n", NAMESPACE, "get", "deployment/web", "-o",
                 "jsonpath={.spec.template.metadata.annotations.example\\.org/variant}") != "kustomize":
            raise SystemExit("Kustomize patch missing")
        print("Waiting for the original GitHub token to expire", flush=True)
        time.sleep(max(0, expiry - time.time() + 10))
        check_status(ca, token, 401)
        token, _ = request_token(audience)
        check_status(ca, token, 200)
        run(*access, "revoke", repo, "--namespace", NAMESPACE)
        check_status(ca, token, 403, wait=True)
        values.write_text(enabled.replace('run_attempt: "1"', 'run_attempt: "2"'))
        run("sudo", AK3S, "apply", "--config", values)
        verify_target()
        check_status(ca, token, 401)
        values.write_text(base)
        run("sudo", AK3S, "apply", "--config", values)
        verify_target()
        check_status(ca, token, 401)
        admin("-n", NAMESPACE, "rollout", "status", "deployment/web", "--timeout=60s")
        print("Verified administrator access and the surviving application after removal")


if __name__ == "__main__":
    main()
