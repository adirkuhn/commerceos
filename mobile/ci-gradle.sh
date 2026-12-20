#!/usr/bin/env bash
# Runs ./gradlew with the given arguments, and once more after a minute
# only when the first run failed on a download from Maven (GitHub runners
# sometimes get 429 Too Many Requests). Any other failure, such as a test,
# fails at once, so a flaky test is not hidden behind the retry.
set -uo pipefail
log=$(mktemp)
./gradlew "$@" 2>&1 | tee "$log"
status=${PIPESTATUS[0]}
if [ "$status" -ne 0 ] && grep -qE 'status code 429|Too Many Requests|Could not (GET|HEAD) .https?://|Connection reset|Read timed out' "$log"; then
  echo "::warning::Gradle failed on a download; retrying once in 60 s"
  sleep 60
  ./gradlew "$@"
  status=$?
fi
rm -f "$log"
exit "$status"
