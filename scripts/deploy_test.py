"""Offline tests for the reusable workflow's deployment helper."""

import base64
import contextlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest
from unittest import mock

import deploy


class DeployTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir=Path(__file__).resolve().parents[1] / ".tmp")
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, Path.cwd())
        os.chdir(tmp.name)
        Path("application/kubernetes").mkdir(parents=True)
        Path("runner").mkdir()
        env = mock.patch.dict(os.environ, {
            "RUNNER_TEMP": str(Path("runner").resolve()), "PATH": "/nonexistent",
            "KUBE_SERVER": "https://api.example.com:6443", "KUBE_AUDIENCE": "example+cluster",
            "KUBE_CA_B64": base64.b64encode(b"-----BEGIN CERTIFICATE-----").decode(),
            "MANIFEST_PATH": "kubernetes", "DEPLOY_NAMESPACE": "demo", "DEPLOY_METHOD": "yaml",
            "ROLLOUT_TIMEOUT": "300", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "fixture",
            "ACTIONS_ID_TOKEN_REQUEST_URL": "https://example.com/actions?run=1",
        }, clear=True)
        env.start()
        self.addCleanup(env.stop)
        self.addCleanup(os.umask, os.umask(0o077))

    def test_token_request(self):
        expiry = int(time.time()) + 300
        encoded = base64.urlsafe_b64encode(json.dumps({"exp": expiry}).encode()).decode()
        fake = "test." + encoded + ".test"
        with mock.patch.object(deploy.urllib.request, "build_opener") as opener:
            opener.return_value.open.return_value = io.BytesIO(json.dumps({"value": fake}).encode())
            self.assertEqual(deploy.request_token("example+cluster"), (fake, expiry))
            request = opener.return_value.open.call_args.args[0]
            self.assertEqual(request.full_url, "https://example.com/actions?run=1&audience=example%2Bcluster")
            self.assertEqual(request.get_header("Authorization"), "Bearer fixture")

    def test_deploy(self):
        for method, flag in (("yaml", "-f"), ("kustomize", "-k")):
            os.environ["DEPLOY_METHOD"] = method
            with mock.patch.object(deploy, "kubectl") as run:
                run.return_value = ["deployment.apps/one", "service/web", "deployment.apps/two"]
                deploy.deploy()
                args = [call.args[3] for call in run.call_args_list]
                self.assertEqual(args[0], ["apply", flag, str(Path("application/kubernetes").resolve()), "-o", "name"])
                self.assertEqual(args[1:], [["rollout", "status", "deployment.apps/" + name, "--timeout=300s"]
                                            for name in ("one", "two")])
                self.assertFalse(any(Path("runner").iterdir()))

    def test_reject_invalid_inputs_before_authentication(self):
        for key, value in (("KUBE_SERVER", "http://example.com"), ("KUBE_CA_B64", ""),
                           ("DEPLOY_NAMESPACE", "invalid/name"), ("ROLLOUT_TIMEOUT", "0"),
                           ("MANIFEST_PATH", ".."), ("DEPLOY_METHOD", "helm")):
            with mock.patch.dict(os.environ, {key: value}), mock.patch.object(deploy, "request_token") as auth:
                with self.assertRaises(deploy.DeploymentError):
                    deploy.deploy()
                auth.assert_not_called()

    @mock.patch.object(deploy, "request_token")
    @mock.patch.object(deploy.subprocess, "Popen")
    def test_refresh_during_long_running_command(self, popen, auth):
        auth.side_effect = [("first", time.time() + 90), ("second", time.time() + 300)]
        proc = popen.return_value.__enter__.return_value
        proc.returncode = 0
        seen = []

        def communicate(timeout):
            command = popen.call_args.args[0]
            self.assertEqual(command[:2], ["kubectl", "--kubeconfig"])
            self.assertEqual(command[3:5], ["--namespace", "demo"])
            self.assertNotIn("ACTIONS_ID_TOKEN_REQUEST_TOKEN", popen.call_args.kwargs["env"])
            config = json.loads(Path(command[2]).read_text())
            self.assertEqual(config["clusters"][0]["cluster"]["server"], os.environ["KUBE_SERVER"])
            path = Path(config["users"][0]["user"]["tokenFile"])
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            seen.append(path.read_text())
            if len(seen) == 1:
                raise subprocess.TimeoutExpired("kubectl", timeout)
            return b"service/web\n", b""

        proc.communicate.side_effect = communicate
        deploy.deploy()
        self.assertEqual(seen, ["first", "second"])
        self.assertFalse(any(Path("runner").iterdir()))

    @mock.patch.object(deploy, "request_token", return_value=("test-value", time.time() + 300))
    @mock.patch.object(deploy.subprocess, "Popen")
    def test_rollout_failure_is_sanitized(self, popen, auth):
        proc = popen.return_value.__enter__.return_value
        proc.communicate.side_effect = [(b"deployment.apps/web\n", b""), (b"", b"timed out private-manifest")]
        type(proc).returncode = mock.PropertyMock(side_effect=[0, 1])
        out = io.StringIO()
        with contextlib.redirect_stdout(out), self.assertRaisesRegex(deploy.DeploymentError, "timed out") as error:
            deploy.deploy()
        self.assertNotIn("private-manifest", str(error.exception))
        self.assertNotIn("test-value", out.getvalue())
        self.assertFalse(any(Path("runner").iterdir()))


if __name__ == "__main__":
    unittest.main()
