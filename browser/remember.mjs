import {checkAccessLayout} from './access_layout.mjs';
import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base = process.argv[2];
const browser = await chromium.launch();
try {
  async function signIn(remember) {
    const page = await browser.newPage({ignoreHTTPSErrors:true});
    page.setDefaultTimeout(5000);
    await page.goto(base+'/login');
    assert.equal(await page.isChecked('#remember'), false);
    if (remember) await page.check('#remember');
    await page.fill('#username','wizard');
    await page.fill('#password','wizardpass123');
    await page.click('#btn-login');
    await page.waitForURL(base+'/dashboard');
    const cookies = await page.context().cookies();
    assert.equal(cookies.some(c => c.name==='__Host-balaka-remember'), remember);
    return page;
  }
  const first = await signIn(true);
  const second = await signIn(false);
  await second.click('#nav-group-pengaturan');
  await second.click('#nav-sessions');
  const rows = second.getByTestId('web-session');
  assert.equal(await rows.count(),2);
  await checkAccessLayout(second);
  const other = rows.filter({hasText:'Diingat'});
  const device = await other.locator('[name=device]').inputValue();
  const response = await second.request.post(base+'/settings/sessions',{form:{device}});
  assert.equal(response.status(),403);
  await other.getByRole('button',{name:'Cabut akses'}).click();
  const dialog = second.getByRole("dialog");
  await dialog.getByText("Batal").click();
  assert.equal(await rows.count(),2);
  await other.getByRole("button",{name:"Cabut akses"}).click();
  await dialog.getByText("Ya, lanjutkan").click();
  await rows.nth(1).waitFor({state:"detached"});
  assert.equal(await rows.count(),1);
  await first.goto(base+'/dashboard');
  assert.equal(new URL(first.url()).pathname,'/login');
  await first.goto(base+'/dashboard');
  assert.equal(new URL(first.url()).pathname,'/login');
  await second.getByRole('button',{name:'Keluar dari perangkat ini'}).click();
  await second.waitForURL(base+'/login?logout');
} finally {
  await browser.close();
}
