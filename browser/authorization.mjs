import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [base, schedule, draft, report, transaction, pay, period] = process.argv.slice(2);
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(6000);
  await page.goto(base + '/login');
  await page.fill('#username', 'auth-AUDITOR');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base + '/dashboard');

  for (const [path, text, controls] of [
    ['/amortization/' + schedule, 'Auth Schedule', 'form[action^="/amortization/"],[hx-post^="/amortization/"]'],
    ['/drafts/' + draft, 'Auth', 'form[action^="/drafts/"]'],
    ['/analysis-reports/' + report, 'Auth Analysis', '[data-testid="btn-delete"]'],
    ['/reports/rekonsiliasi-fiskal?year=2041', 'Auth UI', 'form[action^="/reports/rekonsiliasi-fiskal/"]'],
    ['/transactions/' + transaction, 'auth.pdf', '[data-testid="document-upload-form"],[hx-delete^="/documents/"]'],
    ['/payroll/' + pay, 'Detail Payroll', 'form[action^="/payroll/"]'],
    ['/fiscal-periods/' + period, '2041', 'form[action^="/fiscal-periods/"]'],
    ['/fiscal-periods', 'Periode', 'form[action="/fiscal-periods/generate-year"]'],
    ['/clients/AUTH', 'Auth Client', 'form[action^="/clients/"]'],
    ['/projects/AUTH', 'Auth Milestone', 'form[action^="/projects/"]'],
    ['/invoices/AUTH-INV', 'AUTH-INV', '#form-send,#form-cancel,#form-delete,[data-testid="payment-form-section"]'],
    ['/invoices', 'AUTH-INV', '#btn-new-invoice'],
    ['/bills/AUTH-BILL', 'AUTH-BILL', 'form[action^="/bills/"]'],
    ['/payroll', 'Penggajian', 'form[action^="/payroll/"]'],
    ['/amortization', 'Amortisasi', 'form[action^="/amortization/"]'],
    ['/fiscal-periods?year=2041', 'OPEN', 'form[action^="/fiscal-periods/"],[formaction^="/fiscal-periods/"]'],
    ['/reports/fiscal-closing?year=2041', '2041', '#btn-execute,#btn-reverse'],
    ['/tax', 'Auth UI', 'form[method="post"][action^="/tax/"]'],
  ]) {
    assert.equal((await page.goto(base + path)).status(), 200, path);
    const body = await page.innerText('main');
    assert.ok(body.includes(text), path + ' missing ' + text);
    if (path.startsWith('/transactions/')) assert.ok(await page.getByTestId('document-list').isVisible());
    if (path.startsWith('/projects/')) assert.ok(body.includes('Auth Term'));
    assert.equal(await page.locator(controls + ',a[href$="/edit"],a[href$="/new"]').count(), 0, path);
  }
} finally {
  await browser.close();
}
