import {checkAccessLayout} from './access_layout.mjs';
import assert from 'node:assert/strict';
import {chromium} from 'playwright';
const base=process.argv[2];
const browser=await chromium.launch();
try {
  const p=await browser.newPage();
  p.setDefaultTimeout(5000);
  const response=await p.goto(base+'/login');
  const headers=response.headers();
  assert.match(headers['content-security-policy'],/frame-ancestors 'none'/);
  assert.match(headers['content-security-policy'],/default-src 'none'/);
  assert.equal(headers['x-content-type-options'],'nosniff');
  assert.equal(headers['cache-control'],'no-store');
  assert.equal(headers['x-frame-options'],'DENY');
  await p.fill('#username','wizard');
  await p.fill('#password','wizardpass123');
  await p.click('#btn-login');
  await p.click('#nav-group-pengaturan');
  await p.click('#nav-data-subjects');
  await p.fill('#search-input','Subject');
  await p.press('#search-input','Enter');
  await p.click('#employee-table a');
  assert.match(await p.textContent("main"),/10 tahun/);
  await p.click('#btn-export');
  await checkAccessLayout(p);
  assert.equal(await p.textContent('#masked-nik'),'32****10');
  assert.equal(await p.textContent('#masked-npwp'),'01****00');
  assert.equal(await p.textContent('#masked-bank'),'55****99');
  assert.doesNotMatch(await p.content(),/3212345678901210|01123456789000|551234599|ENC:/);
  await p.goBack();
  await p.click('#btn-anonymize');
  const form={_csrf:await p.inputValue("[name=_csrf] >> nth=0"),stamp:await p.inputValue("[name=stamp]"),reason:"   ",confirm:"yes"};
  assert.equal((await p.request.post(p.url(),{form})).status(),400);
  assert.equal((await p.request.post(p.url(),{form:{...form,reason:"Test",stamp:"stale"}})).status(),409);
  await p.fill('#reason','Request 42');
  await p.check('#confirm');
  await p.click('#btn-confirm-anonymize');
  assert.match(await p.textContent('#employee-name'),/^ANONYMIZED-/);
  assert.equal(await p.locator('#btn-anonymize').count(),0);
  const logo=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
  await p.goto(base+'/settings');
  const marks=p.locator('#company-details .required-mark');
  assert.deepEqual(await marks.allTextContents(),['*','*']);
  assert.deepEqual(await marks.evaluateAll(nodes=>nodes.map(node=>node.closest('label').control.name)),['companyName','month']);
  assert.equal(await p.locator('#company-details label:has(:required) .required-mark:visible').count(),2);
  const panel=await p.locator('#logo-panel').boundingBox();
  const details=await p.locator('#company-details').boundingBox();
  assert.ok(panel.x>=details.x+details.width);
  const name=await p.inputValue('#companyName');
  await p.fill('#companyName','Nama sementara');
  const upload=async (buffer,code,text)=>{
    const result=p.waitForResponse(r=>r.url()===base+'/settings/company/logo' && r.request().method()==='POST');
    await p.setInputFiles('[name=logo]',{name:'test.png',mimeType:'image/png',buffer});
    assert.equal((await result).status(),code);
    await p.locator('#logo-status',{hasText:text}).waitFor();
  };
  await upload(logo.subarray(0,12),400,'tidak valid');
  await upload(logo,200,'diunggah');
  await p.waitForFunction(()=>document.querySelector('.logo-frame img').naturalWidth===1);
  const stale=await p.request.post(base+'/settings/company/logo/delete',{
    headers:{Accept:'application/json'},
    form:{_csrf:await p.inputValue('#remove-logo [name=_csrf]'),version:'-1'}
  });
  assert.equal(stale.status(),409);
  const other=await p.evaluate(()=>document.createElement('canvas').toDataURL().split(',')[1]);
  await upload(Buffer.from(other,'base64'),200,'diganti');
  await p.waitForFunction(()=>document.querySelector('.logo-frame img').naturalWidth===300);
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  p.once('dialog',d=>d.dismiss());
  await p.click('#remove-logo button');
  assert.ok(await p.isVisible('.logo-frame img'));
  p.once('dialog',d=>d.accept());
  await p.click('#remove-logo button');
  await p.locator('#logo-empty').waitFor();
  assert.equal((await p.request.get(base+'/settings/company/logo')).status(),404);
  await upload(logo,200,'diunggah');
  assert.equal(await p.inputValue('#companyName'),'Nama sementara');
  await p.fill('#companyName',name);
  const chosen={};
  for (const field of ['ar','ap']) {
    const search=p.locator('#accounts-'+field+'-search');
    const select=p.locator('select[name='+field+']');
    const original=await select.inputValue();
    const account=await select.evaluate(el=>{
      const option=Array.from(el.options).find(o=>o.value && !o.selected);
      return {text:option.text,id:option.value};
    });
    await search.click();
    await search.fill('zz-no-account');
    await p.getByText('Akun tidak ditemukan').waitFor();
    await search.press('Escape');
    assert.equal(await select.inputValue(),original);
    const [code,title]=account.text.split(' · ');
    await search.fill(title.toUpperCase());
    const row=p.getByRole('option',{name:account.text,exact:true});
    await row.waitFor();
    if (field==='ar') await row.click();
    else {
      await search.fill(code);
      await search.press('Enter');
    }
    assert.equal(await select.inputValue(),account.id);
    chosen[field]=account.id;
  }
  const saved=p.waitForResponse(r=>r.url()===base+'/settings/company');
  await p.click('#save-company');
  assert.equal((await saved).status(),303);
  await p.goto(base+'/settings');
  for (const [field,id] of Object.entries(chosen)) {
    assert.equal(await p.inputValue('select[name='+field+']'),id);
  }
  const logoFile=await p.request.get(base+'/settings/company/logo');
  assert.equal(logoFile.headers()['content-disposition'],"inline; filename=\"logo.png\"; filename*=UTF-8''logo.png");
  assert.deepEqual(await logoFile.body(),logo);
} finally {
  await browser.close();
}
