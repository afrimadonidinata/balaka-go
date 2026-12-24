import assert from 'node:assert/strict';
import {chromium,request} from 'playwright';
import {books} from './books.mjs';

const base=process.argv[2];
const browser=await chromium.launch();
const api=await request.newContext({baseURL:base});
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const goto=path=>p.goto(base+path);
const row=code=>p.locator('[data-code="'+code+'"]');
const expand=code=>row(code).locator('[aria-expanded]').click();
const field=name=>p.locator('#chart-form [name="'+name+'"]').first();
const fill=(key,value)=>field(key).fill(value);
const choose=kind=>field('accountType').selectOption(kind);
const edit=a=>goto('/accounts/'+a.id+'/edit');
let headers;
async function login(user){
 await goto('/login');
 await p.fill('#username',user);
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
}
async function call(path,data,status=200){
 const res=await api.fetch('/api/'+path,{headers,method:data?'POST':'GET',data});
 assert.equal(res.status(),status,path+' '+(res.ok()?'':await res.text()));
 return res.json();
}
async function lookup(code){
 const {content}=await call('accounts?search='+code);
 return content.find(a=>a.accountCode===code);
}
async function save(message='ditambahkan'){
 await Promise.all([p.waitForNavigation(),p.click('#save-account')]);
 if(message){
  assert.equal(p.url(),base+'/accounts');
  assert.equal(await p.locator('main [role=status]').textContent(),'Akun berhasil '+message);
 }else await p.getByTestId('validation-errors').waitFor();
}
async function create(code,name,kind,parent,header=false,cash=false){
 await goto('/accounts/new');
 await fill('accountCode',code);
 await fill('accountName',name);
 if(kind)await choose(kind);
 if(parent)await field('parentId').selectOption(parent.id);
 if(header)await field('isHeader').check();
 if(cash)await field('isCashBank').check();
 await save();
 return lookup(code);
}
async function hierarchy(){
 await goto('/accounts');
 assert.equal(await p.locator('main h1').innerText(),'Bagan Akun');
 assert.match(await row('1').innerText(),/ASET.*Aset.*Debit/s);
 assert.match(await row('2').innerText(),/LIABILITAS.*Kredit/s);
 assert.ok(await row('5.9').isHidden());
 await p.click('#chart-toggle');
 assert.ok(await row('5.9.01').isVisible());
 assert.ok(await row("5.9.01").locator(".chart-actions a").evaluate(a=>a.offsetHeight<50));
 await p.click('#chart-toggle');
 assert.ok(await row('5.9.01').isHidden());
 await p.fill('[name=search]','5.9.01');
 await p.selectOption('select[name=type]','ASSET');
 await p.click('.user-search button');
 await p.getByText(/Akun tidak ditemukan/).waitFor();
 await p.selectOption('select[name=type]','EXPENSE');
 await p.click('.user-search button');
 assert.equal(await p.inputValue('select[name=type]'),'EXPENSE');
 assert.ok(await row('5.9.01').isVisible());
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 assert.ok(await p.locator(".user-search a").evaluate(a=>a.querySelector("svg").getBoundingClientRect().left>=a.getBoundingClientRect().left));
 await p.getByRole('link',{name:'Reset',exact:true}).click();
 await p.setViewportSize({width:1280,height:800});
 await expand('5');
 assert.match(await row('5.9').innerText(),/Beban Pajak/);
 assert.ok(await row('5.9.01').isHidden());
 await expand('5.9');
 assert.match(await row('5.9.01').innerText(),/Beban PPh 21 Ditanggung Perusahaan.*Beban/s);
 assert.equal(await row('5').getByRole('button',{name:'Hapus',exact:true}).count(),0);
 await goto('/accounts/new');
 assert.equal(await p.locator('main h1').innerText(),'Tambah Akun');
 assert.deepEqual(await field('accountType').locator('option').allTextContents(),['Pilih tipe akun','Aset','Liabilitas','Ekuitas','Pendapatan','Beban']);
 const parents=await field('parentId').locator('option').allTextContents();
 assert.equal(parents[0],'Tanpa induk (akun utama)');
 assert.ok(parents.includes('2.1 - Liabilitas Jangka Pendek'));
 assert.equal(await field('active').count(),0);
 for(const kind of ['EXPENSE','ASSET','REVENUE','LIABILITY']){
  await choose(kind);
  assert.equal(await field('permanent').isChecked(),['ASSET','LIABILITY'].includes(kind));
 }
 const root=await create('81','Pendapatan Uji 81','REVENUE',null,true);
 const child=await create('81.01','Pendapatan Anak 81.01','ASSET',root);
 for(const a of [root,child]){
  assert.equal(a.accountType,'REVENUE');
  assert.equal(a.normalBalance,'CREDIT');
  assert.equal(a.active,true);
  assert.equal(a.permanent,false);
  assert.equal(a.isHeader,a===root);
  assert.equal(a.level,a===root?1:2);
 }
 assert.equal(child.parentId,root.id);
 await expand('81');
 assert.match(await row('81.01').innerText(),/Pendapatan Anak 81.01.*Pendapatan/s);
}
async function invalid(){
 await goto('/accounts/new');
 await fill('accountCode','1.1.02');
 await fill('accountName','Duplikat 82');
 await choose('ASSET');
 await save(false);
 assert.match(await p.getByTestId('validation-errors').innerText(),/sudah digunakan: 1.1.02/);
 assert.equal(await field('accountName').inputValue(),'Duplikat 82');
 assert.equal((await lookup('1.1.02')).accountName,'Bank BCA');
 await fill('accountCode','82');
 await fill('accountName','Tanpa Tipe 82');
 await choose('');
 await save(false);
 assert.match(await p.getByTestId('validation-errors').innerText(),/Tipe akun harus diisi untuk akun tanpa induk/);
 assert.equal(await field('accountCode').inputValue(),'82');
 assert.equal(await lookup('82'),undefined);
 const first=await create('83','Kas Uji Satu','ASSET');
 const second=await create('84','Kas Uji Dua','ASSET');
 await edit(first);
 await fill('accountCode','84');
 await save(false);
 assert.match(await p.getByTestId('validation-errors').innerText(),/sudah digunakan: 84/);
 assert.equal(await p.locator('#chart-form').getAttribute('action'),'/accounts/'+first.id+'/edit');
 await fill('accountCode','85');
 await save('diperbarui');
 assert.equal((await lookup('85')).id,first.id);
 assert.deepEqual(await lookup('84'),second);
}
async function edits(){
 const root=await create('86','Beban Uji','EXPENSE',null,true);
 const child=await create('86.01','Beban Anak',null,root);
 await edit(child);
 assert.ok(await field('accountType').isDisabled());
 assert.equal(await field('accountType').inputValue(),'EXPENSE');
 assert.ok(await p.getByText('Tipe akun mengikuti akun induk').isVisible());
 assert.equal(await field('permanent').isChecked(),false);
 await fill('description','Beban uji operasional');
 await field('permanent').check();
 await save('diperbarui');
 const saved=await lookup('86.01');
 assert.equal(saved.description,'Beban uji operasional');
 assert.equal(saved.permanent,true);
 assert.equal(saved.parentId,root.id);
 assert.equal(saved.accountType,'EXPENSE');
 assert.equal(saved.normalBalance,'DEBIT');
 const asset=await create('87','Aset Uji','ASSET',null,true);
 await create('87.01','Aset Anak',null,asset);
 await edit(asset);
 assert.ok(await field('accountType').isDisabled());
 assert.ok(await p.getByText('Tipe akun tidak dapat diubah karena memiliki akun anak').isVisible());
 await fill('accountName','Aset Uji Revisi');
 await save('diperbarui');
 const revised=await lookup('87');
 assert.equal(revised.accountName,'Aset Uji Revisi');
 assert.equal(revised.accountType,'ASSET');
 assert.equal(revised.normalBalance,'DEBIT');
}
async function post(date,description,debit,credit,amount){
 const draft=await call('transactions/journal-entry',{transactionDate:date,description,lines:[
  {accountId:debit.id,debit:amount,credit:0},{accountId:credit.id,debit:0,credit:amount}
 ]},201);
 await call('transactions/'+draft.transactionId+'/post',{});
 return draft.transactionId;
}
async function action(code,button,success){
 await expand(code.split('.')[0]);
 if(button!=='Aktifkan')p.once('dialog',d=>d.accept());
 await Promise.all([p.waitForNavigation(),row(code).getByRole('button',{name:button,exact:true}).click()]);
 assert.equal(p.url(),base+'/accounts');
 if(success)assert.equal(await p.locator('main [role=status]').textContent(),'Akun berhasil '+success);
}
async function lifecycle(){
 const picker=async()=> (await call('drafts/accounts')).filter(a=>a.code==='86.01').map(a=>a.code);
 assert.deepEqual(await picker(),['86.01']);
 await action('86.01','Nonaktifkan','dinonaktifkan');
 assert.equal((await lookup('86.01')).active,false);
 assert.deepEqual(await picker(),[]);
 assert.match(await row('86.01').textContent(),/Non-aktif/);
 await action('86.01','Aktifkan','diaktifkan');
 assert.equal((await lookup('86.01')).active,true);
 assert.deepEqual(await picker(),['86.01']);
 const root=await create('88','Beban Hapus','EXPENSE',null,true);
 await create('88.01','Beban Tak Dipakai',null,root);
 const used=await create('88.02','Beban Dipakai',null,root);
 await post('2061-01-15','Pemakaian akun 88.02',used,await lookup('1.1.02'),125000);
 assert.equal(await row('88').getByRole('button',{name:'Hapus',exact:true}).count(),0);
 await action('88.01','Hapus','dihapus');
 assert.equal(await lookup('88.01'),undefined);
 await action('88.02','Hapus');
 assert.match(await p.locator('main [role=alert]').innerText(),/entri jurnal/);
 assert.deepEqual(await lookup('88.02'),used);
 const csrf=await p.locator('[name=_csrf]').first().inputValue();
 const refused=await p.request.post(base+'/accounts/'+root.id+'/delete',{form:{_csrf:csrf},maxRedirects:0});
 assert.equal(refused.status(),303);
 await goto('/accounts');
 assert.match(await p.locator('main [role=alert]').innerText(),/akun anak/);
 assert.deepEqual(await lookup('88'),root);
}
async function cashReports(){
 const name='Kas Uji 1.1.88';
 const flagged=await create('1.1.88',name,'ASSET',await lookup('1.1'),false,true);
 assert.equal(flagged.isCashBank,true);
 assert.equal(flagged.cashBankSource,'EXPLICIT');
 const today=new Date().toISOString().slice(0,10);
 const id=await post(today,'Saldo kas uji 1.1.88',flagged,await lookup('4.1.01'),1750000);
 async function balances(visible){
  await goto('/dashboard');
  assert.equal((await p.locator('#section-saldo-kas').innerText()).includes(name),visible);
  await goto('/reports/cash-flow?startDate='+today.slice(0,8)+'01&endDate='+today);
  assert.equal((await p.locator('main').innerText()).includes(name),visible);
  return Number((await p.getByTestId('ending-balance').innerText()).replaceAll('.',''));
 }
 const before=await balances(true);
 await edit(flagged);
 assert.ok(await field('isCashBank').isChecked());
 await field('isCashBank').uncheck();
 await save('diperbarui');
 assert.equal((await lookup('1.1.88')).isCashBank,false);
 assert.equal(before-await balances(false),1750000);
 await call('transactions/'+id+'/void',{reason:'INPUT_ERROR',notes:'uji laporan kas'});
}
async function auditor(){
 const root=await create('89','Beban Auditor','EXPENSE',null,true);
 const leaf=await create('89.01','Beban Auditor Anak',null,root);
 await p.context().clearCookies();
 await login('chart-audit');
 const _csrf=await p.locator('meta[name=_csrf]').getAttribute('content');
 const path=base+'/accounts/';
 for(const suffix of ['new',leaf.id+'/edit']){
  assert.equal((await p.request.get(path+suffix)).status(),403);
 }
 const form={_csrf,accountCode:'89.02',accountName:'Ilegal',accountType:'EXPENSE',normalBalance:'DEBIT'};
 assert.equal((await p.request.post(path+'new',{form})).status(),403);
 for(const op of ['edit','deactivate','activate','delete']){
  const data=op==='edit'?{...form,accountCode:leaf.accountCode,parentId:root.id,version:String(leaf.version)}:{_csrf};
  assert.equal((await p.request.post(path+leaf.id+'/'+op,{form:data})).status(),403,op);
  assert.deepEqual(await lookup('89.01'),leaf);
 }
 assert.equal(await lookup('89.02'),undefined);
 await goto('/accounts');
 assert.ok(await row('89').isVisible());
 assert.equal(await p.locator('main a[href^="/accounts/"],#chart-tree form').count(),0);
}
try{
 await login('wizard');
 const code=await (await api.post('/api/device/code',{data:{clientId:'coa-api-test'}})).json();
 await goto('/device?code='+code.userCode);
 await p.click('button:has-text("Otorisasi Perangkat")');
 await p.waitForURL(base+'/device/success');
 const token=await (await api.post('/api/device/token',{data:{deviceCode:code.deviceCode}})).json();
 headers={Authorization:'Bearer '+token.accessToken};
 await books(p,base,api,{headers});
 await hierarchy();
 await invalid();
 await edits();
 await lifecycle();
 await cashReports();
 await auditor();
}finally{
 await api.dispose();
 await browser.close();
}
