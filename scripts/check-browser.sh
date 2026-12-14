#!/usr/bin/env bash
# Run from a shell with Java 25 and the reference checkout's Maven settings.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "${BALAKA_JAVA:-$root/../balaka}"
cpfile=$(mktemp)
trap 'rm -f "$cpfile"' EXIT
./mvnw -B -ntp org.codehaus.mojo:exec-maven-plugin:java -Dexec.mainClass=com.microsoft.playwright.CLI -Dexec.classpathScope=test -Dexec.args="install chromium"
./mvnw -B -ntp dependency:build-classpath -Dmdep.outputFile="$cpfile"
export PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
trace="$root/artifacts/forced-failure.zip"
mkdir -p "$root/artifacts"
java -cp "$(cat "$cpfile")" "$root/scripts/reference/TraceProbe.java" "$trace"
unzip -t "$trace"
./mvnw -B -ntp test -Dtest=AboutControllerFunctionalTest -Dsurefire.failIfNoSpecifiedTests=true
