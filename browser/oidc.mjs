import {checkAccessLayout} from './access_layout.mjs';
import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const base = process.argv[2];
const browser = await chromium.launch();
const protectedLogin = process.argv[3] === 'turnstile';
async function newPage() {
  const p = await browser.newPage({ignoreHTTPSErrors: true});
  if (protectedLogin) {
    await p.route('https://challenges.cloudflare.com/turnstile/v0/api.js', route =>
      route.fulfill({contentType:'text/javascript', body:`
        const field = document.createElement('input');
        field.type = 'hidden';
        field.name = 'cf-turnstile-response';
        field.value = 'accepted';
        document.querySelector('.cf-turnstile').append(field);
      `}));
  }
  return p;
}
try {
  const page = await newPage();
  page.setDefaultTimeout(6000);
  await page.goto(base + '/login');
  if (protectedLogin) {
    assert.equal((await page.request.get(base+'/auth/oidc/login', {maxRedirects:0})).status(), 404);
    const csrf = await page.locator('[name=_csrf]').inputValue();
    for (const path of ['/login','/auth/oidc/login']) {
      for (const token of ['', 'bad', 'timeout']) {
        const form = {_csrf:csrf, username:'wizard', password:'wizardpass123', 'cf-turnstile-response':token};
        const response = await page.request.post(base+path, {form, maxRedirects:0});
        assert.equal(response.status(), 403);
        assert.match(await response.text(), /Verifikasi keamanan gagal/);
      }
    }
    assert.equal((await page.request.get(base+'/dashboard', {maxRedirects:0})).status(), 303);
  }
  await page.click('#btn-sso');
  const proof = await page.locator('#proof').textContent();
  const replay = page.url();
  await page.goto(base + '/login');
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.click('#nav-group-pengaturan');
  if (protectedLogin) {
    await page.click('[href="/settings/security"]');
    await checkAccessLayout(page);
    const enabled = page.locator('#login-security [name=enabled]');
    assert.ok(await enabled.isChecked());
    assert.equal(await page.inputValue('[name=secretKey]'), '');
    for (const value of [false, true]) {
      await enabled.setChecked(value);
      await Promise.all([page.waitForNavigation(), page.click('#login-security button')]);
      assert.equal(await enabled.isChecked(), value);
      assert.equal(await page.inputValue('[name=secretKey]'), '');
      const login = await page.request.get(base+'/login');
      assert.equal((await login.text()).includes('class="cf-turnstile"'), value);
      assert.equal(login.headers()['content-security-policy'].includes('challenges.cloudflare.com'), value);
    }
    await page.goto(base+'/dashboard');
    await page.click('#nav-group-pengaturan');
  }
  await page.click('text=Identitas SSO');
  await checkAccessLayout(page);
  await page.fill('[name=username]', 'wizard');
  await page.fill('[name=proof]', proof);
  await page.fill('[name=password]', 'wizardpass123');
  await page.click('text=Setujui');
  await page.waitForSelector('text=Cabut');
  const user = await newPage();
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
