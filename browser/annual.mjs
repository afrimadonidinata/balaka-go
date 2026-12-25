import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [, , base, pack, stock] = process.argv;
// Rounded net income from the revenue and expense rows of expected-balances.csv.
const income = {
  campus: '5.953.965.133',
  'coffee-shop': '(179.805.000)',
  'online-seller': '314.949.733',
  'it-service': '793.679.140',
};
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  const go = async path => assert.equal((await page.goto(base + path)).status(), 200, path);
  await go('/login');
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base + '/dashboard');
  const range = '?startDate=2025-01-01&endDate=2025-12-31';
  await go('/reports/income-statement' + range);
  assert.equal(await page.getByTestId('net-income').textContent(), income[pack]);
  await go('/reports/trial-balance' + range);
  const total = await page.locator('tr.trial td').allTextContents();
  assert.ok(total[1] && total[1] !== '0');
  assert.equal(total[1], total[2]);
  await go('/payroll');
  assert.equal(await page.locator('#records article[data-status="POSTED"]').count(),12);
  const article = key => page.locator('#records article').filter({hasText:key}).innerText();
  if (pack === 'online-seller' || pack === 'coffee-shop') {
    await go('/inventory');
    const local=(value,digits)=>Number(value).toLocaleString('id-ID',{minimumFractionDigits:digits,maximumFractionDigits:digits});
    for (const [code,name,qty,avg,method] of JSON.parse(stock)) {
      const row = await article(code + ' · ' + name);
      assert.ok(row.includes(local(qty,4)+' '),row);
      assert.ok(row.includes('Rp '+local(qty*avg,2)) && row.includes('Rp '+local(avg,4)),row);
      if (pack === 'online-seller') assert.ok(row.includes(method==='WEIGHTED_AVERAGE'?'Rata-rata tertimbang':method),row);
    }
  }
  if (pack === 'coffee-shop') {
    await go('/production-orders');
    assert.match(await article('PROD-001'),/24.0000 unit · Total Rp 106920.00 · Biaya satuan 4455.0000\s+COMPLETED/);
    assert.match(await article('PROD-002'),/20.0000 unit · Total Rp 87760.00 · Biaya satuan 4388.0000\s+COMPLETED/);
    // The historical demo output price differs from today's component valuation.
    const form=page.locator('#produce');
    await form.locator('..').locator('summary').click();
    await form.locator('[name=bom]').selectOption({label:'BOM-CRS'});
    await form.locator('[name=ref]').fill('REPLAY-003');
    await form.locator('[name=qty]').fill('24');
    await form.locator('[name=date]').fill('2025-12-31');
    await form.locator('button').click();
    await page.waitForSelector('[role=status]');
    assert.match(await article('REPLAY-003'),/Total Rp 207300.00 · Biaya satuan 8637.5000/);
    await go('/inventory');
    assert.match(await article('CROISSANT · Croissant'),/33,0000 pcs.*Rp 247\.395,00/s);
    assert.match(await article('TEPUNG-TERIGU · Tepung Terigu'),/31,5000 kg.*Rp 378\.000,00/s);
  }
} finally {
  await browser.close();
}
