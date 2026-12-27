import {checkAccessLayout} from './access_layout.mjs';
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
    assert.equal(await page.locator("#sidebar, #topbar").count(), 0);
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
    await page.locator(".balance-empty").waitFor();
    await page.goto(base + '/about');
    await checkAccessLayout(page);
    assert.equal(await page.textContent('#page-title'), 'Tentang Aplikasi');
    assert.equal(await page.textContent('#commit-id'), 'test123');
    assert.equal(await page.locator('#git-tag').count(), 0);
    assert.equal(await page.getByText('Kembali ke Pengaturan').getAttribute('href'), '/settings');
    const missing = await page.goto(base + '/this-page-does-not-exist-anywhere');
    assert.equal(missing.status(), 404);
    assert.match(await page.textContent('#error-404-page'), /404.*Kembali ke Beranda/s);
    await page.goto(base + '/dashboard');
    await page.getByText('Keluar').click();
    await page.waitForURL(base + '/login?logout');
    await page.goto(base + '/dashboard');
    assert.equal(page.url(), base + '/login');
  } else if (mode === 'accounts') {
    await page.goto(base + '/users');
    await page.fill('[name=search]','no-matching-account');
    await page.click('.user-search button');
    await page.getByText('Pengguna tidak ditemukan',{exact:false}).waitFor();
    await page.getByText('Reset',{exact:true}).click();
    await page.click('#btn-new-user');
    assert.equal(await page.locator('[name=selectedRoles]:checked').count(),0);
    await page.fill('#username','worker');
    await page.fill('#fullName','New Worker');
    await page.fill('#email','worker@example.test');
    await page.fill('#password','Start@Secret123');
    await page.check('[value=ACCOUNTANT]');
    for (const id of ['password','confirmPassword']) {
      const toggle=page.locator('button[aria-controls="'+id+'"]');
      await toggle.click();
      assert.equal(await page.getAttribute('#'+id,'type'),'text');
      await toggle.click();
      assert.equal(await page.getAttribute('#'+id,'type'),'password');
    }
    await page.fill('#confirmPassword','different');
    await page.click('#btn-save');
    await page.locator('#password-error').waitFor();
    const fields=await page.locator('#user-editor').evaluate(form=>Object.fromEntries(new FormData(form)));
    const rejected=await page.request.post(base+'/users',{form:fields});
    assert.equal(rejected.status(),400);
    assert.match(await rejected.text(),/Password tidak cocok/);
    await page.fill('#confirmPassword','Start@Secret123');
    await page.click('#btn-save');
    await page.waitForURL(base+'/users');
    await page.locator('#badge-password-change-required-worker').waitFor();
    await page.fill('[name=search]','worker@example.test');
    await page.click('.user-search button');
    assert.equal(await page.locator('#user-directory tbody tr').count(),1);
    await page.setViewportSize({width:375,height:812});
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await page.getByText('New Worker').click();
    const detail = page.url();
    const fits=async()=>assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await fits();
    await page.locator('#user-detail .user-role',{hasText:'ACCOUNTANT'}).waitFor();
    await page.getByText('Edit',{exact:true}).click();
    assert.equal(await page.inputValue('#username'),'worker');
    assert.equal(await page.locator('[value=ACCOUNTANT]').isChecked(),true);
    await fits();
    await page.fill('#fullName','Updated Worker');
    await page.click('#btn-save');
    await page.waitForURL(base+'/users');
    await page.getByText('Updated Worker').click();
    assert.equal(page.url(),detail);
    await page.click('#link-change-password');
    await fits();
    await page.setViewportSize({width:1280,height:840});
    await page.click('#btn-cancel');
    assert.equal(page.url(),detail);
    await page.click('#link-change-password');
    await page.fill('#newPassword','Initial@Secret123');
    await page.fill('#confirmPassword','Initial@Secret123');
    await page.click('button[aria-controls=newPassword]');
    assert.equal(await page.getAttribute('#newPassword','type'),'text');
    await page.click('#btn-save-password');
    await page.waitForURL(detail);
    const login = async (who,pass) => {
      const p=await browser.newPage();
      p.setDefaultTimeout(5000);
      await p.goto(base+'/login');
      await p.fill('#username',who);
      await p.fill('#password',pass);
      await p.click('#btn-login');
      return p;
    };
    const worker = await login('worker','Initial@Secret123');
    await worker.goto(base+'/users');
    assert.equal(worker.url(),base+'/account/password');
    await worker.locator('#notice-password-change-required').waitFor();
    await worker.click('button[aria-controls=currentPassword]');
    assert.equal(await worker.getAttribute('#currentPassword','type'),'text');
    await worker.click('button[aria-controls=currentPassword]');
    assert.equal((await worker.request.get(base+'/api/test')).status(),403);
    const change=async(p,current,next,confirm=next)=>{
      await p.fill('#currentPassword',current);
      await p.fill('#newPassword',next);
      await p.fill('#confirmPassword',confirm);
      await p.click('#btn-change-password');
    };
    await change(worker,'Initial@Secret123','Another@Secret123');
    await worker.waitForURL(base+'/dashboard');
    assert.equal((await worker.goto(base+'/users')).status(),403);
    await page.goto(detail);
    assert.equal(await page.locator('#badge-password-change-required').count(),0);
    const second=await login('worker','Another@Secret123');
    await worker.goto(base+'/account/password');
    await change(worker,'wrong','Current@Secret123');
    assert.equal(await worker.textContent('#message-errors'),'Password saat ini salah');
    await change(worker,'Another@Secret123','Current@Secret123','wrong');
    await worker.locator('#password-error').waitFor();
    const invalid=await worker.locator('#user-editor').evaluate(form=>Object.fromEntries(new FormData(form)));
    const mismatch=await worker.request.post(base+'/account/password',{form:invalid});
    assert.ok((await mismatch.text()).includes('id="message-errors" role="alert">Password tidak cocok<'));
    await change(worker,'Another@Secret123','weak');
    assert.match(await worker.textContent('#message-errors'),/minimal 12/);
    await change(worker,'Another@Secret123','Current@Secret123');
    await worker.locator('#message-success').waitFor();
    await worker.goto(base+'/dashboard');
    assert.equal(worker.url(),base+'/dashboard');
    await second.goto(base+'/dashboard');
    assert.equal(second.url(),base+'/login?expired');
    assert.equal((await second.goto(base+'/forgot-password')).status(),503);
    await second.locator('#message-unavailable').waitFor();
  } else if (mode === 'denied') {
    assert.equal((await page.request.get(base+"/settings/data-subjects")).status(),403);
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
