import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {chromium} from 'playwright';

const base = process.argv[2];
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ignoreHTTPSErrors:true});
  page.setDefaultTimeout(6000);
  await page.goto(base+'/login');
  await page.check('#remember');
  await page.fill('#username','wizard');
  await page.fill('#password','wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base+'/mfa-verify');
  const remembered = async () => (await page.context().cookies()).filter(c => c.name === '__Host-balaka-remember');
  assert.equal((await remembered()).length,0);
  await page.fill('#code',readFileSync(0,'utf8'));
  await page.getByTestId('mfa-verify-submit').click();
  await page.waitForURL(base+'/dashboard');
  const cookies = await remembered();
  assert.equal(cookies.length,1);
  await page.context().close();

  // Reopen with only the persistent device cookie, without the session.
  const reopened = await browser.newPage({ignoreHTTPSErrors:true});
  await reopened.context().addCookies(cookies);
  const response = await reopened.goto(base+'/');
  assert.equal(response.status(),200);
  assert.equal(reopened.url(),base+'/dashboard');
  await reopened.goto(base+'/settings/mfa');
  assert.equal(reopened.url(),base+'/login?reauth');
  await reopened.goto(base+'/logout');
  await reopened.locator('form[action="/logout"] button').first().click();
  await reopened.goto(base+'/dashboard');
  assert.equal(reopened.url(),base+'/login');
} finally {
  await browser.close();
}
