import {chromium} from 'playwright';
import assert from 'node:assert/strict';

const base = process.argv[2];
const browser = await chromium.launch();
try {
  const p = await browser.newPage();
  p.setDefaultTimeout(6000);
  const logo = base + '/settings/company/logo';
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  await p.goto(base + '/login');
  await p.fill('#username', 'wizard');
  await p.fill('#password', 'wizardpass123');
  await p.click('#btn-login');
  await p.waitForURL(base + '/dashboard');
  const csrf = (await p.context().cookies()).find(c => c.name === 'csrf').value;
  for (let i = 0; i < 2; i++) {
    const result = await p.request.post(logo, {maxRedirects: 0, multipart: {
      _csrf: csrf, logo: {name: 'company.png', mimeType: 'image/png', buffer: png}
    }});
    assert.equal(result.status(), 303);
    assert.deepEqual(await (await p.request.get(logo)).body(), png);
  }
  const removed = await p.request.post(logo + '/delete', {maxRedirects: 0, form: {_csrf: csrf}});
  assert.equal(removed.status(), 303);
  assert.equal((await p.request.get(logo)).status(), 404);
} finally {
  await browser.close();
}
