import com.microsoft.playwright.*;
import java.nio.file.Path;
import static com.microsoft.playwright.assertions.PlaywrightAssertions.assertThat;

// Exercise trace capture on a synthetic page so no session or credential enters the artifact.
class TraceProbe {
    public static void main(String[] args) {
        try (Playwright pw = Playwright.create();
             Browser browser = pw.chromium().launch();
             BrowserContext context = browser.newContext()) {
            context.tracing().start(new Tracing.StartOptions().setSnapshots(true).setScreenshots(true));
            Page page = context.newPage();
            page.setContent("<h1>Balaka</h1>");
            Locator heading = page.locator("h1");
            assertThat(heading).hasText("Balaka");
            try {
                assertThat(heading).hasText("forced failure",
                    new com.microsoft.playwright.assertions.LocatorAssertions.HasTextOptions().setTimeout(500));
            } catch (AssertionError expected) {
                if (!expected.getMessage().contains("forced failure")) throw expected;
                context.tracing().stop(new Tracing.StopOptions().setPath(Path.of(args[0])));
                return;
            }
            throw new AssertionError("Trace probe unexpectedly matched");
        }
    }
}
