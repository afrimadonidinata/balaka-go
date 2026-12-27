import {checkAccessLayout} from './access_layout.mjs';
import {readFile} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {createHmac} from 'node:crypto';
import {chromium} from 'playwright';
const base=process.argv[2];
const browser=await chromium.launch();
try {
  const p=await browser.newPage();
  p.setDefaultTimeout(5000);
  const login=async()=>{
    await p.goto(base+'/login');
    await p.fill('#username','wizard');
    await p.fill('#password','wizardpass123');
    await p.click('#btn-login');
  };
  const logout=async()=>{
    await p.getByTestId('mfa-logout').click();
    await p.waitForURL(base+'/login?logout');
  };
  const get=path=>p.request.get(base+path,{maxRedirects:0});
  const token=()=>p.locator('input[name=_csrf]').first().inputValue();
  const logo='/settings/company/logo';
  const png=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
  const upload=async()=>p.request.post(base+logo,{maxRedirects:0,multipart:{
    _csrf:await token(),logo:{name:'test.png',mimeType:'image/png',buffer:png}
  }});
  const checkRedirect=(response,target)=>{
    assert.equal(response.status(),303);
    assert.equal(response.headers().location,target);
  };
  const checkPending=async stage=>{
    const target=stage==='verify'?'/mfa-verify':'/settings/mfa?required=true';
    checkRedirect(await get('/dashboard'),target);
    assert.equal((await get('/css/app.css')).status(),200);
    assert.equal((await get('/logout')).status(),200);
    assert.equal((await get('/settings/mfa')).status(),200);
    const api=await get('/api/transactions');
    assert.equal(api.status(),401);
    assert.equal(api.headers()['www-authenticate'],'Bearer');
    checkRedirect(await upload(),target);
    checkRedirect(await p.request.post(base+logo+'/delete',{maxRedirects:0,form:{_csrf:await token()}}),target);
    const path=stage==='verify'?'/transactions':'/transactions/quick/templates';
    const response=await p.request.get(base+path,{headers:{'HX-Request':'true'},maxRedirects:0});
    assert.equal(response.status(),403);
    assert.equal(response.headers()['x-mfa-required'],stage);
    assert.equal(response.headers()['hx-redirect'],undefined);
    assert.equal(response.headers().location,undefined);
  };
  await p.goto(base+'/login');
  assert.equal((await get('/mfa-verify')).status(),401);
  assert.equal((await p.request.post(base+'/mfa-verify',{form:{_csrf:await token(),code:'123456'},maxRedirects:0})).status(),401);
  checkRedirect(await get(logo),'/login');
  await login();
  await p.waitForURL(base+'/settings/mfa?required=true');
  await p.getByTestId('mfa-required-notice').waitFor();
  await checkAccessLayout(p);
  await checkPending('enroll');
  assert.equal(await p.getByTestId('mfa-qr').evaluate(img=>img.naturalWidth>0),true);
  const secret=await p.getByTestId('mfa-secret').textContent();
  const bits=[...secret].map(c=>'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5,'0')).join('');
  const key=Buffer.from(bits.match(/.{8}/g).map(x=>parseInt(x,2)));
  function otp(offset){
    const time=Buffer.alloc(8);
    time.writeBigUInt64BE(BigInt(Math.floor(Date.now()/30000)+offset));
    const h=createHmac('sha1',key).update(time).digest();
    return String((h.readUInt32BE(h[19]&15)&0x7fffffff)%1000000).padStart(6,'0');
  }
  assert.equal(await p.locator("#sidebar, #topbar").count(), 0);
  assert.equal(await p.getByTestId('mfa-username').textContent(),'wizard');
  assert.match(await p.innerText('main'),/6 digit.*30 detik/);
  await p.getByTestId('mfa-enable-code').fill('bad');
  await p.getByTestId('mfa-enable-submit').click();
  await p.getByTestId('mfa-error').waitFor();
  assert.ok(await p.getByTestId('mfa-secret').textContent()===secret);
  await p.getByTestId('mfa-enable-code').fill(otp(0));
  await p.getByTestId('mfa-enable-submit').click();
  await p.getByTestId('mfa-recovery-codes').waitFor();
  await checkAccessLayout(p);
  assert.equal(await p.locator("#sidebar, #topbar").count(), 0);
  const codes=await p.locator('[data-testid=mfa-recovery-codes] code').allTextContents();
  assert.equal(codes.length,10);
  const [download] = await Promise.all([
    p.waitForEvent('download'),
    p.getByRole('button', {name: 'Unduh kode pemulihan (.txt)'}).click()
  ]);
  assert.equal(download.suggestedFilename(), 'balaka-kode-pemulihan.txt');
  const contents = await readFile(await download.path(), 'utf8');
  await download.delete();
  assert.ok(contents === codes.join('\n') + '\n', 'Downloaded codes must match the displayed list');
  assert.equal(p.url(), base+'/settings/mfa/enable');
  checkRedirect(await upload(),'/settings');
  await logout();
  await login();
  await p.goto(base+'/dashboard');
  assert.equal(p.url(),base+'/mfa-verify');
  await checkPending('verify');
  assert.equal(await p.locator('#download-recovery-codes').count(), 0);
  assert.equal(await p.locator("#sidebar, #topbar").count(), 0);
  assert.equal(await p.getByTestId('mfa-username').textContent(),'wizard');
  const settings=await (await get('/settings/mfa')).text();
  assert.match(settings,/mfa-verify-submit/);
  assert.doesNotMatch(settings,/mfa-remaining-recovery|mfa-secret/);
  const image=await get(logo);
  assert.equal(image.status(),200);
  assert.deepEqual(await image.body(),png);
  checkRedirect(await get(logo+'/delete'),'/mfa-verify');
  await p.fill('#code','invalid'.slice(0,6));
  await p.getByTestId('mfa-verify-submit').click();
  await p.getByTestId('mfa-error').waitFor();
  await logout();
  await login();
  const valid=otp(1);
  await p.fill('#code',valid);
  await p.getByTestId('mfa-verify-submit').click();
  await p.waitForURL(base+'/dashboard');
  assert.equal((await get('/dashboard')).status(),200);
  checkRedirect(await get('/mfa-verify'),'/');
  await logout();
  await login();
  await p.fill('#code',valid);
  await p.getByTestId('mfa-verify-submit').click();
  await p.getByTestId('mfa-error').waitFor();
  const recover=async()=>{
    await p.click('summary');
    await p.fill('#recoveryCode',codes[0].toLowerCase().replaceAll('-',' '));
    await p.getByTestId('mfa-recovery-submit').click();
  };
  await recover();
  await p.waitForURL(base+'/dashboard');
  await p.goto(base+'/settings/mfa');
  assert.equal(await p.getByTestId('mfa-remaining-recovery').textContent(),'9');
  assert.equal(await p.getByTestId('mfa-disable-code').count(),0);
  const csrf=await p.locator('input[name=_csrf]').first().inputValue();
  const denied=await p.request.post(base+'/settings/mfa/disable',{form:{_csrf:csrf,code:otp(0)},maxRedirects:0});
  assert.equal(denied.status(),403);
  await logout();
  await login();
  await recover();
  await p.getByTestId('mfa-error').waitFor();
  await p.goto(base+'/users');
  assert.equal(p.url(),base+'/mfa-verify');
  // The rejected recovery replay above was attempt one. Confirm that
  // the default limit also prevents consuming an unused recovery code.
  const verify=async fields=>{
    const result=await p.request.post(base+'/mfa-verify',{form:{_csrf:await token(),...fields},maxRedirects:0});
    assert.equal(result.status(),200);
    const html=await result.text();
    assert.match(html,/mfa-verify-submit/);
    assert.match(html,/mfa-error/);
    return html;
  };
  assert.match(await verify({recoveryCode:'invalid'}),/Kode tidak valid/);
  for(let i=0;i<3;i++)assert.match(await verify({code:'bad'}),/Kode tidak valid/);
  assert.match(await verify({recoveryCode:codes[1]}),/Terlalu banyak percobaan/);
  checkRedirect(await get('/dashboard'),'/mfa-verify');
} finally { await browser.close(); }
