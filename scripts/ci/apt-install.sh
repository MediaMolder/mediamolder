#!/usr/bin/env bash
# Install apt packages on a GitHub-hosted Ubuntu runner.
#
# The runner image comes with package sources for packages.microsoft.com. Nothing CI
# installs is from them, yet when that host answers 403, as it does from time to time,
# `apt-get update` exits 100 and the job fails before it has built anything. They are
# removed first, so the update reads Ubuntu's archive only.
#
# Usage:  scripts/ci/apt-install.sh PACKAGE...
set -euo pipefail

if [ "$#" -eq 0 ]; then
  echo "usage: $0 PACKAGE..." >&2
  exit 2
fi

for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do
  if [ -f "$f" ] && sudo grep -q 'packages\.microsoft\.com' "$f"; then
    echo "apt-install: dropping unused package source $f"
    sudo rm -f "$f"
  fi
done

sudo apt-get update -y
sudo apt-get install -y "$@"
