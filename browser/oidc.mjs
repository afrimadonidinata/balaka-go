import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const base = process.argv[2];
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ignoreHTTPSErrors: true});
  page.setDefaultTimeout(6000);
  await page.goto(base + '/login');
  await page.click('#btn-sso');
  const proof = await page.locator('#proof').textContent();
  const replay = page.url();
  await page.goto(base + '/login');
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.click('#nav-group-pengaturan');
  await page.click('text=Identitas SSO');
  await page.fill('[name=username]', 'wizard');
  await page.fill('[name=proof]', proof);
  await page.fill('[name=password]', 'wizardpass123');
  await page.click('text=Setujui');
  await page.waitForSelector('text=Cabut');
  const user = await browser.newPage({ignoreHTTPSErrors: true});
  await user.goto(base + '/login');
  await user.click('#btn-sso');
  await user.waitForURL(base + '/dashboard', {timeout: 6000});
  assert.equal((await user.goto(replay)).status(), 403);
  await user.goto(base + '/logout');
  await user.locator('form[action="/logout"] button').first().click({timeout: 3000});
  await user.goto(base + '/dashboard');
  assert.equal(user.url(), base + '/login');
} finally {
  await browser.close();
}
