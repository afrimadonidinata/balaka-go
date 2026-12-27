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
  const mailbox = 'http://127.0.0.1:' + process.env.MAILDEV_WEB_PORT + '/email';
  const inbox = async count => {
    for (let attempt = 0; attempt < 50; attempt++) {
      const response = await page.request.get(mailbox);
      assert.equal(response.status(), 200);
      const messages = await response.json();
      if (messages.length < count) {
        await new Promise(resolve => setTimeout(resolve, 100));
        continue;
      }
      assert.equal(messages.length, count);
      const message = messages.find(m => m.id !== previous);
      assert.ok(message);
      previous = message.id;
      assert.equal(message.subject, 'Balaka - Reset password');
      assert.deepEqual(message.to.map(m => m.address), ['worker@example.test']);
      assert.equal(message.from[0].address, 'reset@example.test');
      const link = message.text.split(/\s+/).find(line => line.startsWith(base+'/reset-password?token='));
      assert.ok(link && new URL(link).searchParams.get('token'), 'Missing local reset URL');
      return link;
    }
    assert.fail('MailDev did not receive reset email');
  };
  let previous;
  const first = await inbox(1);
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
  const recovered = await browser.newPage();
  await login(recovered,'worker','Replaced!23456');
  await login(page,'wizard','wizardpass123');
  await page.goto(base+'/users?search=worker');
  await page.locator('#user-directory tbody tr').filter({hasText:'@worker ·'}).getByRole('link',{name:/Detail/}).click();
  await page.click('#btn-send-password-reset');
  const second=await inbox(2);
  assert.ok(first !== second);
  await page.goto(second);
  await page.locator('#btn-reset-password').waitFor();
} finally { await browser.close(); }
