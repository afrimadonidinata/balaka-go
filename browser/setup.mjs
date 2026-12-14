import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const [base, pack, mode] = process.argv.slice(2);
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  await page.goto(base);
  if (mode === 'setup') {
    assert.equal(page.url(), base + '/setup');
    assert.match(await page.title(), /Setup Awal/);
    await page.fill('#username', 'wizard');
    await page.fill('#fullName', 'Wizard Admin');
    await page.fill('#email', 'wizard@example.test');
    await page.fill('#password', 'wizardpass123');
    await page.selectOption('#industryPack', pack);
    await page.click('#btn-setup');
    await page.waitForURL(base + '/login');
    await page.goto(base + '/setup');
    assert.equal(page.url(), base + '/login');
    assert.equal(await page.locator('select[name=industryPack]').count(), 0);
  }
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base + '/dashboard');
  if (mode === 'setup') {
    assert.deepEqual(await page.locator('#dashboard-kpis p').allTextContents(),
      ['Piutang Usaha','Rp 0,0jt','Hutang Usaha','Rp 0,0jt']);
    assert.equal(await page.getByTestId('kpi-config-error').count(), 0);
    await page.goto(base + '/about');
    assert.equal(await page.textContent('#page-title'), 'Tentang Aplikasi');
    assert.equal(await page.textContent('#commit-id'), 'test123');
    assert.equal(await page.locator('#git-tag').count(), 0);
    assert.equal(await page.getByText('Kembali ke Pengaturan').getAttribute('href'), '/settings');
    const missing = await page.goto(base + '/this-page-does-not-exist-anywhere');
    assert.equal(missing.status(), 404);
    assert.match(await page.textContent('#error-404-page'), /404.*Kembali ke Beranda/s);
    await page.goto(base + '/dashboard');
    await page.getByText('Keluar').click();
    await page.waitForURL(base + '/login');
    await page.goto(base + '/dashboard');
    assert.equal(page.url(), base + '/login');
  } else if (mode === 'denied') {
    const response = await page.goto(base + '/users');
    assert.equal(response.status(), 403);
    assert.match(await page.textContent('#access-denied-page'), /403.*Akses Ditolak.*Kembali ke Beranda/s);
  } else {
    const account = mode === 'missing' ? 'Piutang' : 'Hutang';
    assert.equal(await page.getByTestId('kpi-config-message').textContent(),
      'Akun ' + account + ' Usaha belum dikonfigurasi di Pengaturan Perusahaan');
    assert.equal(await page.locator('#dashboard-kpis').count(), 0);
    assert.equal(await page.textContent('#section-saldo-kas h2'), 'Saldo Kas & Bank');
    await page.getByTestId('kpi-config-link').click();
    await page.waitForURL(base + '/settings');
    await page.locator('#payableAccountId').waitFor();
  }
} finally {
  await browser.close();
}
