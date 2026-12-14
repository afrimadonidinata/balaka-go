import assert from 'node:assert/strict';
import { chromium } from 'playwright';
const base = process.argv[2];
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  const login = async (p,user,password) => {
    await p.goto(base+'/login');
    await p.fill('#username',user);
    await p.fill('#password',password);
    await p.click('#btn-login');
    await p.waitForURL(base+'/dashboard');
  };
  const old = await browser.newPage();
  await login(old,'worker','Recovered!2345');
  await page.goto(base+'/login');
  await page.click('#link-forgot-password');
  await page.fill('#email','WORKER@example.test');
  await page.click('#btn-request-reset');
  await page.waitForURL(base+'/forgot-password?sent');
  assert.match(await page.textContent('#message-sent'),/Jika alamat tersebut terdaftar/);
  const inbox = async () => base+'/reset-password?token='+await (await page.request.get(base+'/_test_mailbox')).text();
  const first = await inbox();
  await page.goto(first);
  const change = async password => {
    await page.fill('#newPassword',password);
    await page.fill('#confirmPassword',password);
    await page.click('#btn-reset-password');
  };
  await change('weak');
  assert.match(await page.textContent('#message-errors'), /minimal 12/);
  await change('Replaced!23456');
  await page.waitForURL(base+'/login?reset');
  await page.locator('#message-reset').waitFor();
  await old.goto(base+'/dashboard');
  assert.equal(old.url(),base+'/login?expired');
  await page.goto(first);
  assert.match(await page.textContent('#message-link-error'), /sudah dipakai/);
  await login(page,'wizard','wizardpass123');
  await page.goto(base+'/users?search=worker');
  await page.getByText('New Worker').click();
  await page.click('#btn-send-password-reset');
  const second=await inbox();
  assert.notEqual(first,second);
  await page.goto(second);
  await page.locator('#btn-reset-password').waitFor();
} finally { await browser.close(); }
