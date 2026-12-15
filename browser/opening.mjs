import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [, , base, pack] = process.argv;
const expectedIncome = {
  campus: 900000000,
  'coffee-shop': 0,
  'online-seller': 0,
  'it-service': 150000000,
}[pack];
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  await page.goto(base + '/login');
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base + '/dashboard');
  const range = '?startDate=2025-01-01&endDate=2025-01-31';
  await page.goto(base + '/reports/income-statement' + range);
  assert.equal(await page.getByTestId('net-income').textContent(), expectedIncome.toLocaleString('id-ID'));
  const trial = await (await page.request.get(base + '/reports/api/trial-balance' + range)).json();
  assert.ok(trial.totalDebit > 0);
  assert.equal(trial.totalDebit, trial.totalCredit);
} finally {
  await browser.close();
}
