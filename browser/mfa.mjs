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
  await login();
  await p.waitForURL(base+'/settings/mfa?required=true');
  await p.getByTestId('mfa-required-notice').waitFor();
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
  await p.getByTestId('mfa-enable-code').fill(otp(0));
  await p.getByTestId('mfa-enable-submit').click();
  await p.getByTestId('mfa-recovery-codes').waitFor();
  const codes=await p.locator('[data-testid=mfa-recovery-codes] code').allTextContents();
  assert.equal(codes.length,10);
  await logout();
  await login();
  await p.goto(base+'/dashboard');
  assert.equal(p.url(),base+'/mfa-verify');
  await p.fill('#code','invalid'.slice(0,6));
  await p.getByTestId('mfa-verify-submit').click();
  await p.getByTestId('mfa-error').waitFor();
  await logout();
  await login();
  const valid=otp(1);
  await p.fill('#code',valid);
  await p.getByTestId('mfa-verify-submit').click();
  await p.waitForURL(base+'/dashboard');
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
  await logout();
  await login();
  await recover();
  await p.getByTestId('mfa-error').waitFor();
  await p.goto(base+'/users');
  assert.equal(p.url(),base+'/mfa-verify');
} finally { await browser.close(); }
