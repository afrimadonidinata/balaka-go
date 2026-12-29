import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
try {
  const p=await browser.newPage();
  p.setDefaultTimeout(5000);
  await p.goto(base+'/login');
  await p.fill('#username','wizard');
  await p.fill('#password','wizardpass123');
  await p.click('#btn-login');
  await p.waitForURL(base+'/dashboard');
  assert.equal(await p.locator("#section-saldo-kas > p").innerText(), "Rp 1.550.020,10");
  const bank = p.locator('.balance-row[data-balance="1400020.10"]');
  assert.equal(await bank.locator("strong").innerText(), "Rp 1.400.020,10");
  assert.equal(await bank.locator("progress").evaluate(bar => bar.value), 1400020.10);
  await p.goto(base+'/reports/cash-flow?startDate=2024-01-01&endDate=2024-12-31');
  await p.getByText('Bandingkan tahun sebelumnya').click();
  assert.equal(await p.inputValue('[name=compareStart]'),'2023-01-01');
  assert.deepEqual(await p.locator('.ending-balance td').allInnerTexts(),['Saldo akhir kas','1.550.000','1.000.000']);
  assert.equal(await p.getByTestId('operating-receipts').innerText(),'500.000');
  await p.getByText('Perubahan ekuitas',{exact:true}).click();
  assert.equal(await p.getByTestId('total-equity').innerText(),'1.650.000');
  await p.locator('#report-sources summary').click();
  const href=await p.locator('#report-sources a').first().getAttribute('href');
  assert.match(href,/^\/transactions\//);
  assert.equal((await p.request.get(base+href)).status(),200);
  await p.click('#btn-print');
  assert.equal(await p.getByTestId('opening-equity').innerText(),'1.000.000');
  assert.match(await p.innerText('#report-period'),/2023-12-31/);
} finally { await browser.close(); }
