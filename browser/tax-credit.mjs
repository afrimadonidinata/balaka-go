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
  await p.waitForURL(base+"/dashboard");
  await p.goto(base+'/tax/spt?year=2025');
  assert.equal(await p.locator('tr').filter({hasText:'Kredit PPh 23'}).locator('td').innerText(),'20000.00');
  assert.match(await p.locator('.report-ui').innerText(),/BP-144.*VERIFIED/);
} finally { await browser.close(); }
