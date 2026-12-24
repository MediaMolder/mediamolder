#!/usr/bin/env bash
# Print the path of the motion-reference patch for an FFmpeg release.
#
# A patch file is named for the release it was written against and serves
# the later point releases listed here, each of which CI builds and tests
# with it. The patch changes the H.264 and MPEG decoders for every decode,
# so it is refused for a release it has not been tested on.
#
# Usage: patch -p1 < "$(scripts/ci/motion-ref-patch.sh 8.1.2)"
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

case "${1:?usage: $0 <ffmpeg version>}" in
  8.1 | 8.1.2)
    echo "$root/av/patches/ffmpeg-8.1-motion-ref.patch"
    ;;
  *)
    echo "$0: no motion-reference patch is tested on FFmpeg $1" >&2
    exit 1
    ;;
esac
