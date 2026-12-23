# Sprint 05 test and security review

[Issue #24](https://github.com/afrimadonidinata/balaka-go/issues/24) covers inventory reconciliation, skipped cases, security checks and manual verification. [Issue #47](https://github.com/afrimadonidinata/balaka-go/issues/47) tracks outstanding scenario work. The inventory review alone cannot establish release readiness.

## Reproduce the reconciliation

```sh
python3 scripts/parity.py
python3 scripts/parity.py --java ../balaka
python3 scripts/parity.py --require-complete
```

The first command compares each [inventory row](../PARITY.md) with the [source manifest](java-baseline.csv) and checks that its linked test files exist. The second also reads the Java checkout at f06fd53032ec0b2cbab43089ee973b5fbba15d14. Each source has a SHA-256 digest, test annotation count, explicit tags and original GitHub issue number. The manifest includes files named *Test.java plus other files with JUnit test annotations. Annotation counts do not expand parameters, inherited methods or dynamic cases.

The strict command fails until all rows have complete mappings. At this review 18 of 295 files were checked, 145 had partial evidence and 132 had no destination. These are source-file counts. An existing check mark reflects the recorded mapping, not independent revalidation of every assertion. Normal CI checks inventory integrity while the strict result remains available for the release decision.

## Skips and test selection

- No explicit JUnit Disabled or assumption guards were found in the baseline inventory. Eight demo classes use the demo tag. The four loaders have no Test suffix and may be missed by default Java class discovery. Go runs the four industry replays explicitly. The Java ZAP base class supplies security and dast tags by inheritance. The scanner suite remains unmapped.
- Go has three conditional database skips. TestSetup requires WEB_TEST_URL, TestPostgresBaseline requires TEST_DATABASE_URL and TestRestoredDatabase requires RESTORED_TEST_URL. The integration script supplies all three, fails on skipped tests and checks the opening, annual and interactive runs for each pack in browser mode.
- The fast race job runs the non-database tests. The PostgreSQL job runs without Chromium first and repeats with BROWSER_TESTS=1, MailDev and Chromium. Optional Java Flyway validation requires REFERENCE_CLASSPATH and is separate from the Go restore check.
- CI does not send messages to live mail or Telegram accounts. The credential recovery flow uses a disposable inbox. Webhook tests use local fixtures.

## Security and application checks

The first govulncheck run reported Excel library calls. Excelize was updated from v2.10.1 to v2.11.1. CI runs the pinned scanner, go vet, go mod verify, npm audit with a high severity failure threshold, and the Go race detector. The scanner uses the public Go vulnerability database on the runner. These checks do not replace a penetration test or certify production configuration.

The review added checks for absent and limited bearer scopes, CSRF, MIME sniffing, framing, no-store headers, rejected operations, and error responses that hide internal causes. Form submissions now check allowed options server-side, including database-backed selectors. The financial API exposes company metadata without a tax identifier. Pending drafts in analysis are restricted to the requesting user. Self-test explanations require fiscal-period management permission.

## Guide and reference scope

[The Indonesian guide](manual.md) is checked by browser/manual.mjs. The signed-in administrator visits all 24 links, checks headings and verifies A4 PDF and full-page PNG previews under artifacts/previews. These files use local fixtures. They are excluded from version control.

The Java references attached to #24 have destinations in PARITY.md. The browser suite exercises journal previews, scoped analysis, self-test report lines and trace, account role changes, saved and deleted explanations, rejected inputs and printable views. Unit tests cover Go error wrapping, status calculations, merchant matching and request fields. The Java DTO, entity, exception, localized validation and manual suites include additional implementation-specific assertions. Their partial mappings remain open under #47.

## PostgreSQL migration cases (#47)

Run `bash scripts/test-postgres.sh`. TestPostgresBaseline applies the ordered
SQL files on PostgreSQL 18. Before each selected migration a savepoint isolates
the preceding schema and its Java fixtures. The test rolls back the fixture
and reapplies the migration on the empty baseline. Nested savepoints isolate
expected constraint violations. This exercises SQL behavior independently of
Flyway orchestration.

| Java case | PostgreSQL assertions |
| --- | --- |
| V006 | Both scope widths, exact grants for four tokens and three clients |
| V007 | Contiguous journal order for numbered, draft and letter suffix lines, null, zero and duplicate rejection |
| V008 | Fiscal roles, hierarchy, retained accounts, adjustment, tag, four conflicts and empty chart |
| LegacySeedPack | Four V007 packs through the last script, ordered migration history, disposal and payroll accounts, three rejected variants and one preserved bonus account |
| V009 | Vendor identifiers, nullable defaults, PPh 26 deadlines, journal lines, scopes, reserved template and empty database |
| V010 | Invoice withholding, PPh 23 accounts and journal lines, token scopes, payment constraint, conflicts and empty database |
| V012 | Existing asset metadata, disposal journals and constraints, account allocation, five conflicts and empty database |
| V017 | Twenty Coretax mappings, nulls, ambiguous codes, rollback and retained V016 history |
| V014 | Close roles, alert threshold, role constraints, reserved code and empty chart |
| V023 | Eight selector cases, linked bank provenance, two invalid flag changes and empty chart |
| EncryptedColumnWidth | All ten declared minimum widths in the final schema |

The Go width test pins the ten fields marked with EncryptedStringConverter
at f06fd530. It checks PostgreSQL metadata directly. When updating the Java
baseline, rescan the entity annotations for additions and length changes.


The historical CSV files in `schema/testdata/seed-packs-27b8d868` come from
`src/test/resources/migration` in the pinned Java checkout. The legacy tests
derive account headers from parent references and load the templates and
lines before V008. They run the same SQL execution and history recording
functions as Go initialization. Compare the fixture directories with
`diff -r ../balaka/src/test/resources/migration/seed-packs-27b8d868 schema/testdata/seed-packs-27b8d868`.

## Privacy utilities (#47)

- DataMaskingUtil covers the display rules for NIK, NPWP, bank, BPJS, phone
  and email, including nulls and boundary lengths. These helpers preserve
  short inputs. Employee exports continue using the stricter MaskID function.
- HttpSecurityUtil covers filename cleanup, length and extension preservation,
  inline responses and attachments. Missing filenames use the empty Go string
  and produce the same download fallback. Playwright checks response headers
  alongside the PDF, spreadsheet, logo and evidence bytes.
- LogSanitizer covers message, username, IP and filename fields. The command
  applies message cleanup to fatal errors. Avoid logging secrets even after
  cleanup. The length limits count Unicode code points in Go so truncation
  preserves complete characters. Java counts UTF-16 code units.

## Authenticator and recovery tests (#47)

- TotpService uses the RFC vectors, the pinned time window, malformed input,
  random 160-bit secrets, Base32 round trips and the authenticator URI.
  Missing form values are empty strings in Go.
- QrCodeService decodes the SVG modules at four pixels per module with
  gozxing, a test-only decoder independent of the QR encoder. The expected
  URI includes the issuer, account, secret, algorithm, digits and period.
- MfaService exercises the campus PostgreSQL fixture in browser mode.
  It checks encrypted enrollment, replay, recovery hashes and consumption,
  rotation, mandatory roles, optional disable and administrator reset.
  The test sets Config.MFAMaxAttempts to three as in the Java fixture.
  The application default remains five. Service errors use Go values and
  HTTP status codes. Invalid and replayed codes have the same public message.
- MfaEnforcementFilter covers both redirects, verified and unenrolled
  sessions, CSS, logout, MFA pages, bearer-only transaction API routing,
  HTMX denials and the exact company logo GET exception. The disabled
  case uses an unenrolled staff account with an empty mandatory role list.
  Enrolled users always need verification in Go.
- MfaVerifyController covers anonymous GET and CSRF-valid POST, the staff
  redirect, the username on the challenge, invalid factors and the default
  five-attempt limit. A valid recovery code submitted while locked remains
  unused. A rejected verification renders the form with HTTP 200 and an
  error, matching the Java page. It never grants a verified session.
- MfaController covers unavailable enrollment (optional user with no key),
  the enrollment form and its QR parameters, a missing pending secret and
  invalid codes during enable, disable and recovery rotation. Go uses
  enrollment policy and key availability in place of a global off switch.
  The QR decoder checks the URI in the rendered SVG.

## Payroll calculation tests (#47)

The pinned service tests cover twelve PTKP statuses, 42 TER bracket edges,
monthly withholding, progressive rates, annual pension deductions and four
December settlements. The salary-change and low-income fixtures expect
refunds of Rp462,250 and Rp50,000. The December calculation uses posted
January–November totals plus December income.

BPJS tests check both sides of each contribution, JKK risk classes and the
March JP ceiling changes. The standalone calculation charges no JP before
July 2015. The first supported payroll period is March 2024. The latest
ceiling in the reference remains effective until the table is updated.
Playwright checks that a February 2024 run leaves no record, then checks
the March calculation and a later payroll with additions.

The two calculator pages reuse payroll calculations without writing payroll
records. Playwright checks the five JKK rates, rounding, contribution totals,
ceiling notes, all twelve PTKP selections and the last zero-rate rupiah and
first taxable rupiah for each TER category. Invalid selections return 400
and invalid CSRF tokens return 403. The manual test captures both forms.

## Invoice and bill lifecycle

The IT service browser fixture creates a service with a revenue account,
sends a Rp15 million invoice, collects Rp5 million and Rp10 million, and
settles a Rp6 million vendor bill. It checks balances in aging and statements,
retries approval, and captures the intermediate pages. The PostgreSQL test
checks one balanced draft per fixture document, its source, date, amount and
the paid status. These drafts require separate accounting approval.

## Invoice controller

The IT service suite checks the four summary counts against PostgreSQL,
all six status filters, combined client and project filters, and a 21-row
pagination fixture. It checks invalid transitions against persisted states
and verifies the timestamp after marking a sent invoice paid. This action
does not create a payment, matching the Java controller. The print fixture
checks tax, notes, signature and the uploaded PNG as admin and auditor.

## Service invoices

The IT service browser suite covers all fourteen ServiceInvoiceTest scenarios.
It checks manual and monthly numbering, client selection, project defaults,
item amounts and tax, validation errors, editing and document actions.
PostgreSQL checks the persisted amounts, dates, missing and duplicate inputs,
cancellation, deletion, and one linked revenue draft for Rp4,440,000.

## Invoice service

The PostgreSQL suite runs all 45 InvoiceServiceTest methods as named Go
subtests under TestSetup/it-service/InvoiceServiceTest, even when Playwright
is disabled. Each case uses its own transaction and rolls it back. The
revenue case posts the linked draft and checks Rp11,100,000 on each side.
Paid totals sum pre-tax invoice amounts by client or project. Overdue updates
apply only to sent invoices strictly past the reference date. This service
operation has no automatic schedule.

### Payment tracking (#47)

The online-seller browser run exercises the six PaymentTrackingTest scenarios
using February and March 2087 payments. The sent invoice form and initial
partial payment share a document. Chromium submits both installments for
settlement and bypasses the form limits for rejected requests. The Go test
checks the resulting PostgreSQL histories, statuses and paid timestamps for
seven documents, including drafts and rejected overpayments.

### Vendor bill controller (#47)

TestSetup/it-service/BillControllerFunctionalTest runs the 12 Java scenarios
through browser/bills.mjs and internal/web/bill_controller_test.go. Chromium
uses the seeded wizard administrator and a vendor select for the list filter.
Creation and editing use search pickers. The database checks preserve IDs
across renames, verify stored line values and verify rollback on failed approval.
For the August 2085 bill, the test posts both expense drafts and checks
the cloud, software, input VAT and accounts payable entries by account code.

The existing online-seller payment exercise uses a free-text bill without
expense mappings. That pack has no Tagihan Vendor template. Its legacy
settlement flow does not create an expense journal.

### Vendor bill API (#47)

TestSetup/it-service/BillApiTest runs all nine Java scenarios in
browser/bill_api.mjs with one device authorization for the seeded wizard
administrator. The Playwright request context uses a bearer token separately
from the login session. PostgreSQL checks the ten bills, seven vendors,
approval identity, single Rp555,000 expense draft and paid timestamp.
The suite also checks missing expense mappings and empty pages. The existing
client credentials test verifies that accounts:read alone cannot list bills.

### Vendor controller (#47)

TestSetup/it-service/VendorControllerFunctionalTest covers the 13 Java scenarios
using browser/vendors.mjs with fixed vendor codes and the wizard administrator.
PostgreSQL assertions verify that rejected submissions leave existing records
intact, renaming preserves identity, and the default expense account can be
cleared. The test decrypts the stored NPWP and checks the original value.
Chromium checks the active-only search endpoint and the new bill picker.

### Client controller (#47)

TestSetup/it-service/ClientControllerFunctionalTest covers the 18 Java
scenarios using the wizard administrator and fixed client codes. Playwright
checks live filtering, URL parameters, a table-only HX-Request response,
contact and tax fields, invoice totals, validation and status changes.
The list screenshot is written to artifacts/previews/service/clients-list.png.
PostgreSQL checks client identity, retained contacts, rejected writes and
the invoice relationship after a client code changes. Client NPWP uses
the existing Java-compatible clients.npwp column.

### Client service (#47)

TestSetup/it-service/ClientServiceTest runs the 20 Java scenarios as named
PostgreSQL subtests even when browser tests are disabled. Each subtest rolls
back its transaction. Duplicate-code tests use savepoints so they can inspect
the existing clients after a rejected write. Pagination checks use 12 clients
and a page size of 10 to exercise the second page.

TestSetup/it-service/ServiceClientProjectTest signs in as wizard in Chromium.
It checks client search results, compares each client's project links with
PostgreSQL, verifies status labels and follows the Telkom project link in
both directions. The three clients and four projects mirror the Java service
CSV fixtures. Cleanup releases PRJ-2024-003 before the invoice tests reuse it.

TestSetup/it-service/ProjectMilestoneServiceTest runs 25 named PostgreSQL
subtests without a browser. Each creates a project in a transaction and rolls
it back. Tests check exact ordering, status filters, weights, duplicate
sequences, dates and deletion. Completion uses milestones without linked
payment terms, so these cases do not verify revenue recognition.

TestSetup/it-service/ProjectServiceTest runs 28 named PostgreSQL subtests
without a browser. Each rolls back its own transaction. Duplicate-code
checks use savepoints to verify unchanged records. The tests cover two
pages, client reassignment and removal, exact monetary values, dates and
status counts relative to the initial database contents.

TestSetup/it-service/ProjectProfitabilityServiceTest runs 12 PostgreSQL
scenarios in a rolled-back transaction. Balanced journal fixtures exercise
date boundaries, draft exclusion, returns, expense-only projects, inactive
clients, ranking shares before limiting, and weighted milestone progress.
A line's project takes precedence over the transaction project. The latter
supports Go journals that only carry a transaction-level project.

TestSetup/it-service/ProjectControllerFunctionalTest runs all 16 scenarios
in Chromium as wizard. It reuses the service clients and projects, adds
separate records for status changes, and checks persisted data in PostgreSQL
after the browser exits. The duplicate edit retry must preserve the original
project ID and leave the conflicting project unchanged. The existing
operations browser test still covers quick creation and milestone forms.

TestSetup/it-service/MilestoneControllerFunctionalTest runs 17 Java
scenarios in Chromium as wizard. Separate projects preserve the final state
of each lifecycle action for PostgreSQL checks. Validation tests bypass
browser constraints to exercise server errors. Both unknown milestone IDs
and IDs belonging to another project must return 404 on the edit route.

TestSetup/it-service/PaymentTerms runs PaymentTermControllerFunctionalTest
(11 scenarios) and ServiceMilestonePaymentTermTest (7 scenarios) in
Chromium. Each suite checks its own PostgreSQL rows and matches the invoice
number shown in the browser to the stored draft. The fixed amount case uses
12,500,000 due in 45 days. The milestone case uses 25% of 200,000,000 due
14 days after completion. A request without CSRF must fail even before the
missing-client error is handled.

TestFormulaEvaluatorTest maps all 68 Java cases by method name. Go uses
an empty string for a null formula. Validation parses both conditional
branches without resolving variables. Evaluation resolves only the selected
branch and rounds arithmetic results to whole rupiah with HALF_UP. Direct
variable references preserve decimal precision. Preview returns nil for
invalid input. Run these cases with go test ./internal/web -run TestFormula.

TestSetup/it-service/JournalTemplateServiceTest runs 34 named Java scenarios
and one additional history regression. Each uses a separate PostgreSQL
transaction and rolls back. System-template tests insert the Java fixture
ID for Pembelian Persediaan without changing the industry packs. The
history check creates a journal, edits its template, and verifies that
the original transaction still references the original version.

### Journal template controller (#47)

Run BROWSER_TESTS=1 bash scripts/test-postgres.sh for the it-service
JournalTemplateControllerFunctionalTest. The Chromium flow groups the
22 Java scenarios, sharing fixtures for creation with metadata and
editing tags and metadata. It covers list filters and HTMX, detail,
formula validation, journal simulation, edits before and after use,
draft execution, duplication, deletion, system protection, favorites,
JSON responses and auditor access. PostgreSQL assertions check rounded
entry amounts, historical references, metadata and rejected writes.

### User template preferences (#47)

TestSetup/it-service/UserTemplatePreferenceServiceTest runs all 12 Java
scenarios in separate PostgreSQL transactions. An additional regression
checks user isolation, active templates, ranking and result limits.
Executing a template records personal usage in the draft transaction.
The template page shows the signed-in user's recent templates, while
/templates/api/recent still returns the shared template usage history.

### HTTP authorization (#47, audit rows 24 and 113)

TestSetup/Authorization uses the it-service pack and PostgreSQL. Each role
logs in through the web handler. Device credentials come from the code,
authorization and token endpoints. Service credentials go through OAuth.
The tests require HTTP 403 with valid CSRF on denied web writes and compare
business tables before and after requests. Device token usage timestamps
and session state are intentionally outside those comparisons.

The two inventories in internal/web/testdata follow the Java write cases
in source order. They are independent of the Go router. STAFF can create
transactions, so the fixtures identify the four web and eight API cases
that this role may perform. AUDITOR and EMPLOYEE must be denied every write.

- WriteEndpointAuthorizationTest exercises 93 web writes with session and
  CSRF credentials, plus the existing Go form aliases. It checks database
  state after each denial. Playwright opens 18 pages as AUDITOR, checks
  seeded records and looks for write controls, including document actions.
- ApiAuthorizationTest exercises 91 writes with no credentials (401) and
  with role-specific device tokens (403 for denied writes), compares
  business tables and requires 200 for all 38 auditor reads. A second
  handler uses the same token for reads to stay within the request limit.
  It checks role changes, account deactivation, service token scopes,
  bearer precedence, session isolation and web JSON CSRF. Positive
  controls include bank statement matching, asset verification, payroll,
  encrypted document storage, analysis reports and a client ZIP round trip.

These mappings cover authorization. Denied requests use representative
Go form and JSON bodies because permission checks precede validation.
Separate business suites must verify each payload, calculation and response.
The ZIP exchange covers clients.csv, the withholding journal handles PPh 23,
and depreciation generation uses straight-line categories. The reporting
queries cover the read paths and still need comparison against Java figures.
Run BROWSER_TESTS=1 bash scripts/test-postgres.sh to include Chromium.

### Purge voided transactions (#47)

TestSetup/Authorization/PurgeVoidedTransactionsApiTest uses a device token
for auth-ADMIN and the IT service pack. It creates the 2001 electricity
expense transactions through HTTP with the BANK slot set to account 1.1.02.
The four Java cases cover an empty result, the purge receipt and physical
journal deletion, the exclusive date filter, and preservation of posted
and draft transactions. The cutoff case also checks equality with the date.
POST /api/drafts creates an unposted journal transaction. Receipt capture
continues to use /api/drafts/from-receipt and /api/drafts/from-text.

### Draft transaction API controller (#47)

TestSetup/Authorization/DraftTransactionApiControllerTest covers the eleven
controller scenarios through a device token and the IT service PostgreSQL
fixture. It checks receipt and text responses, validation failures without
writes, readback, an unknown UUID (HTTP 400), approval, rejection, templates
and accounts. Approval uses the fixed-account Accrual Gaji Bulan Berjalan
template to avoid depending on seed order. It verifies that the linked
transaction is still DRAFT. Two extra cases check clarification at 0.84
and 0.85. The authorization fixture uses a past date for valid capture
because both input routes reject future dates.

### Draft and transaction corrections (#47)

TestSetup/Authorization/DraftAndTransactionCorrectionApiTest ports all 28
Java scenarios with an administrator device token and the IT service pack.
The tests use the 2007 ledger dates, including a correction across months.
They check HTTP error codes and messages, receipt fields, transaction links,
account mappings, variables, balances, journal counts and persisted states.
An extra regression checks that editing a manual draft description preserves
its explicit lines. The browser flow in browser/books.mjs still exercises
approval, correction, posting and voiding through Playwright.

Template drafts created by POST /api/drafts or receipt approval store the
template inputs. Preview expands those inputs without writing entries.
Posting requires all referenced account slots and saves balanced entries
inside the posting transaction. API deletion of a draft clears the receipt
link and removes the transaction. Posted transactions must be voided.

### Draft transaction service (#47)

The Go suite covers all 21 DraftTransactionServiceTest scenarios against
PostgreSQL. Each case loads the six Java V910 drafts in a transaction and
rolls it back. Assertions cover lookup, capture, status and creator filters,
counts, rejection and deletion, including receipts with missing fields.

Only pending receipts can be deleted. Approval, rejection and deletion lock
the receipt before checking its state. An HTTP regression checks that a
rejected receipt survives a deletion attempt and that both pages and totals
on the analysis endpoint exclude other users' receipts.

### Draft transaction service integration (#47)

The it-service setup suite groups the 16 Java scenarios around four manual
receipts in PostgreSQL. It checks saved and missing IDs, exact status and
owner selections, counts, rejection, deletion and protection of approved
receipts. Each subtest rolls back to the same four rows using a savepoint.

Java and Go seed different template UUIDs. The test resolves the current
Pendapatan Jasa Konsultasi template in the Go pack, saves its ID through
the same update function as the API and reloads the relationship with a
join to verify both ID and name.

### Transaction API service (#47)

The authenticated HTTP suite groups the 17 Java service scenarios against
PostgreSQL. It uses the seeded electricity template and bank account so
posting exercises both journal lines. The API reports a missing receipt as
HTTP 400 with not_found. The service lookup error is also covered in
draft_service_test.go.

Receipt creation and retrieval now include the Indonesian clarification
question below 85% confidence. A partial update preserves the category and
description across subsequent template changes. Direct transaction creation
rejects future dates before posting. The tests compare database snapshots
on rejected updates and future dates for receipt, text, draft and direct
transaction requests.

### Draft transaction controller (#47)

Playwright exercises the six Java scenarios with a dedicated it-service
setup and the wizard administrator. The list supports status filters and
paging. Review covers form approval with overrides, rejection with a reason,
pending-only deletion and the session JSON API with CSRF checks. Repeating
a decision returns 409. PostgreSQL assertions check the linked transactions,
reviewer, original references and dates, and the absence of duplicate writes.

The Java fixture uses 2060-02-03. Session review takes the date from the
locked receipt and creates a DRAFT in an open period. It does not post the
transaction. Bearer API validation still rejects future dates. The edit
destination supports description changes on draft transactions.

### Transaction controller (#47)

The 31 Java MockMvc scenarios run through the Go session handler and a
disposable it-service database. The test checks full pages and HTMX fragments,
filtered results, the draft count, redirects, template selection and preview,
journal totals, transaction lifecycle JSON and both draft deletion routes.
Unknown project codes leave the list unfiltered. Search covers transaction
numbers, descriptions and references.

The Java quick-entry tests expect HTTP 400 because their form parser attempts
to interpret ordinary field names as UUIDs. Go reads only template line IDs
as account mappings. Both original requests lack the required BANK mapping
and return 400 without writes. A positive case supplies the mapping and
checks the reference and notes. The API can save an incomplete draft.
Posting still requires all necessary accounts and a balanced journal.

### Transaction service (#47)

The PostgreSQL service suite groups the 44 Java TransactionServiceTest cases
by behavior. It loads the Java V904 fixture in a rollback transaction and
resolves the equivalent it-service template and account IDs. The consulting
template in this pack requires an explicit BANK mapping for posting.
Each group runs in its own savepoint.

Draft creation, editing, deletion, receipt conversion and reconciliation
are checked independently of posting. The reconciliation endpoint still
posts and matches the draft in its surrounding transaction. Posting assigns
a sequential number and copies the project to the journal. Voiding retains
the original lines with their void timestamps and appends linked reversals
under a new journal number. Tests check offsets per account, reviewer
metadata and rollback when the transaction rejects an invalid void reason.
The change applies to new voids and leaves historical data unchanged.

### Transaction persistence (#47)

Playwright and PostgreSQL cover the ten Java scenarios on a fresh it-service
ledger. Separate browser sessions allow database checks between saving and
posting, and ledger reads before and after voiding. The wizard administrator
uses the same 2058 dates, template formulas, account codes and amounts as
Java. The Go forms use native account selectors and HTTP 303 after form
submissions. The auditor phase compares business tables before and after
all nine denied writes.

The web transaction form saves the selected accounts and previews the journal
without writing entries. An unposted session draft may be dated in a future
or month-closed period. The closed month still blocks posting and preserves
the unnumbered draft until reopening. Tax-filed and year-closed periods keep
their locks. Bearer API date checks remain in effect.

### Transaction labels (#47)

Playwright covers the three assignment and two filtering scenarios with the
it-service administrator. The electricity draft uses the native BANK selector
for account 1.1.02. PostgreSQL checks the bank mapping and label set after
creation, after editing and for an unlabelled draft. The assignment fixture
uses January 15–16, 2094 because the Go fiscal period constraint ends in 2100
and Java reserves 2104 for test isolation. The filter retains January 2062
across selection, clearing and direct navigation by tag ID.

The existing code filter remains available. Omitted tagIds preserve assignments.
An explicit empty array clears selectable labels. Inactive labels remain on
historical records and cannot be newly assigned. An invalid edit rolls back
the draft and label changes together.

### Tag report (#47)

Playwright creates five it-service drafts through the session API and posts
four. March 2094 replaces the Java isolation month of March 2104 to respect
the fiscal year limit of 2100. The report shows three posted transactions,
excluding a draft and the April posting. The test verifies both label rows,
the negative net amount, group subtotal, empty year 2000 and reports link.

Both REPORT_VIEW and TAG_VIEW are required. As in Java, INCOME and RECEIPT
count as income. Other categories count as expenses. Each label receives
the full transaction amount. Subtotals add the label rows, so a transaction
with multiple labels can contribute more than once.

### Label management (#47)

Playwright covers nine TagTypeCrudTest and seven TagCrudTest scenarios on
the it-service ledger. The dashboard uses a Data Master menu. Type searches
filter the displayed rows immediately and support a server-side search URL.
Type codes are unique and label codes are unique within a type. Soft deletion
retains the database uniqueness constraints. A type with labels and a label
used by a draft cannot be deleted. The electricity draft uses 10 January
2094 in place of the Java isolation year 2104 to respect the fiscal limit.

The wizard administrator and a STAFF account exercise both pages. All six
direct STAFF writes with valid CSRF tokens return 403. Cross-type edits and
deletes return 404. PostgreSQL checks the final records and the draft link.

### Quick transaction (#47)

Playwright covers the eight QuickTransactionTest scenarios. The dashboard
uses a native dialog and the existing session routes. Eight seeded templates
exercise the distinct top-six frequent and top-five recent rankings. An input
listener is in place before the form appears. Typing immediately and checking
the raw and formatted amounts after repaint covers the Java HTMX settle race
without an HTMX dependency. The BANK control uses the native account select.

PostgreSQL checks both detail IDs, draft dates, templates, amounts, descriptions,
the Mandiri mapping and absence of cancelled writes. February 2098 replaces
the Java fixture year 2108 because the fiscal schema ends at 2100. The full
form preview uses server-side formulas and shows both sides of the journal.

### Journal entries and general ledger (#47)

JournalEntryApiTest uses the Go HTTP handler with an authorized device token
and PostgreSQL for all eleven Java scenarios. The six-line draft rewrites
the first three rows before preview and posting. Tests check stable ordering,
number assignment, duplicate posting, closing metadata and rollback for
six invalid requests.

JournalEntryPersistenceTest recreates the SVC-TRX-002 seed on an isolated
it-service ledger. Go lookups return pgx.ErrNoRows for missing entries.
Playwright exercises session writes, posted and draft lines, the ledger
API and /journals. Full-period balances are computed before filtering or
paging. The persistence test still saves a two-line draft using the new controls.

JournalEntryControllerFunctionalTest covers all five scenarios. Chromium checks
the title, account selector, date inputs and a one-month query. PostgreSQL
recreates both sides of the first four SVC entries from the pinned service CSV.
The session API accepts size 500, includes January 1 and 15 with exact amounts
and excludes both January 31 lines. A request for 501 rows is rejected.

JournalEntryUiTest covers all seven scenarios with native account selectors.
January 2095 replaces the isolated Java month of January 2105 because the
fiscal schema ends at 2100. The Jakarta clock test retains the original
2026-01-14 17:30 UTC instant. Browser totals use integer hundredths. Tests
verify field errors, imbalance, row removal, draft and posted status, then
check dates, categories, accounts, line order, numbers and amounts in
PostgreSQL. Save and post uses one transaction and requires both create
and post permissions. STAFF can save a draft but cannot post it directly.

### Journal entry services (#47)

JournalEntryServiceTest (22 cases) and JournalEntryServiceIntegrationTest
(16 cases) share PostgreSQL scenarios across two TestSetup subtests. They
exercise missing lookups, date and account filters, pagination, ledger search,
running balances, manual draft validation, posting and voids. A missing
single journal number returns pgx.ErrNoRows with zero rows. Ledger pages
accept a zero-based index and expose a one-based display number.

The fixture recreates V904's 15,000,000 debit to 1.1.02 and credit to 4.1.01.
Each normal balance rises from 20 to 15,000,020 including an earlier day
and a same-day posting. The internal impact query excludes the entire
target transaction since Go numbers each journal line separately.

Go keeps the existing unnumbered draft convention in place of Java's MJ-
prefix. Posting assigns TRX and journal numbers. Voids use the transaction
ID, reason code OTHER and free text in void_notes. Both original lines
retain the reason code and timestamp. Empty and whitespace reasons fail.

### Fiscal seed accounts (#47)

SeedPackFiscalAccountsTest runs after setup for it-service, online-seller,
coffee-shop and campus. Each pack passed the four Java scenario groups on
PostgreSQL 18. The Go importer reads embedded COPY blocks, so PostgreSQL
validates row shape in place of the Java 12-column CSV check. Tests resolve
parent IDs, check leaf expense classifications, cash membership, closing
and tax roles, and distinguish campus dividends and marketplace balances.
They verify withholding line counts and the exact ordered account hints,
sides, formulas and descriptions for customer PPh 23, asset disposal and
write-off templates. No seed data or schema changes were required.

### Chart of accounts service (#47)

ChartOfAccountServiceTest covers 15 Java scenarios in an isolated PostgreSQL
setup. Lookup by ID or exact code returns pgx.ErrNoRows for missing accounts.
The active, inclusive and root lists are checked in account code order with
1.1.01 inactive. The test follows the parent chain to the root and verifies
both sides of the journal usage check by posting a real transaction.

Admin writes exercise the Go chart handler. They create 9.9.99, reject a
duplicate 1.1.01, rename the cash account while retaining its parent and
cash flag, deactivate it and reactivate it. Go also rejects deactivation
after journal use with HTTP 409 and keeps the account active. The new
filters are internal. The existing public list still includes inactive rows.

### Chart of accounts API and UI (#47)

ChartOfAccountApiTest covers six scenarios through a device bearer token.
The browser checks paginated and filtered lists, creation, detail, updates,
deletion, parent-derived credit balance and level, required field errors,
duplicate code, missing ID and child conflicts.

ChartOfAccountsTest runs eleven scenarios against a fresh it-service database.
Chromium expands the seeded expense hierarchy, checks type and permanence
suggestions, creates a revenue parent and child, edits both kinds of accounts
and retries duplicate submissions against the original ID. It verifies
active picker membership through the Go drafts account API, deletes an
unused leaf and checks refusal for a parent and a leaf used by a 125,000
posting. Go uses localized form messages and HTTP 303 after form actions.
The auditor receives 403 on both forms and all five writes. Independent
admin reads verify the account stayed unchanged.

A 1,750,000 posting to an explicitly flagged cash account appears on the
dashboard and in cash flow. Removing the flag removes the account from
both views and reduces the ending balance by exactly 1,750,000. The report
uses cumulative posted balances through the end date, separately from
period movements. The test voids the posting with INPUT_ERROR.
