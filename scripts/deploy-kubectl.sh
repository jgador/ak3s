#!/usr/bin/env bash
# Match the Kubernetes version in platform/versions.yaml on hosted Linux x64 runners.
set -euo pipefail

directory=$(mktemp -d "$RUNNER_TEMP/kubectl.XXXXXXXX")
cd "$directory"
curl -q --fail --silent --show-error --location --proto '=https' --retry 3 \
  https://dl.k8s.io/release/v1.37.1/bin/linux/amd64/kubectl -o kubectl
echo '65691ff77eb6fa44c908b77a1082c9f092c3b9733b5cefabec0d1104890e21a8  kubectl' | sha256sum --check
chmod 700 kubectl
echo "$directory" >> "$GITHUB_PATH"
