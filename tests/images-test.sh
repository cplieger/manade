#!/usr/bin/env bash
# Runs the tests that start the images. The CI has built them all from this commit, as
# <repository>:test and <repository>-<folder>:test.
set -euo pipefail
cd "$(dirname "$0")/.."
r=${GITHUB_REPOSITORY#*/}
for name in runner-base runner-build runner-browser runner-docker host; do
  [ "$r" = manade ] || docker tag "$r-$name:test" "manade-$name:test"
  # The pool that runs at home asks for the old names.
  [ "$name" = host ] || docker tag "$r-$name:test" "ghcr.io/cplieger/manade-runner:${name#runner-}-dev"
done
MANADE_APP_IMAGE=$r:test GOWORK=off go test -tags integration -count=1 -timeout 45m ./...
