# Java browser reference

With Docker, Java 25 and the sibling balaka checkout at f06fd53 available, run the following in the cloud environment.

```bash
. /workspace/.balaka/activate
bash /workspace/balaka-go/scripts/check-browser.sh
```

The script installs the reference version of Chromium through Playwright, then disables implicit downloads of unrelated browsers. Allow cdn.playwright.dev and storage.googleapis.com for Chromium. The Java AboutControllerFunctionalTest signs in and checks the About screen against Git metadata. This tests the Java reference only.

[Recorded trace](evidence/forced-failure.zip) contains a deliberate heading mismatch on an isolated HTML page with no network traffic. Each run writes a new trace under balaka-go/artifacts. To review locally from the Java checkout use the following command with the trace path adjusted as needed.

```bash
./mvnw org.codehaus.mojo:exec-maven-plugin:java -Dexec.mainClass=com.microsoft.playwright.CLI -Dexec.classpathScope=test -Dexec.args="show-trace ../balaka-go/artifacts/forced-failure.zip"
```
