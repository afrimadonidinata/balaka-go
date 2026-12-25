import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [base,expense,pick]=process.argv.slice(2);
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const el=s=>p.locator(s);
const test=id=>p.getByTestId(id);
const url=path=>assert.equal(p.url(),base+'/vendors'+path);
const text=async(s,v)=>assert.equal(await el(s).innerText(),v,s);
const value=async(key,v)=>assert.equal(await p.inputValue('#'+key),v,key);
const attr=async(s,k,v)=>assert.equal(await el(s).getAttribute(k),v,s);
const flash=msg=>text('[data-testid=flash-success]',msg);
const status=label=>text('[data-testid=vendor-status]',label);
const save=()=>p.click('#btn-simpan');
async function go(path=''){
 const res=await p.goto(base+'/vendors'+path);
 assert.equal(res.status(),200,path);
}
async function fill(data){
 for(const [key,v] of Object.entries(data))await p.fill('#'+key,v);
}
const rows=test('vendor-table').locator('tbody tr:has(a)');
async function filter(query,active,...codes){
 await p.fill('#search-vendor',query);
 await p.selectOption('#filter-active',active);
 await test('vendor-list').getByText('Filter',{exact:true}).click();
 await value('search-vendor',query);
 await value('filter-active',active);
 assert.deepEqual(await rows.locator('td:first-child').allTextContents(),codes);
}
const fields={code:'VND-ALL',name:'PT Pemasok VND-ALL',contactPerson:'Andi Wijaya',email:'andi@pemasok.example.com',
 phone:'021-5550123',paymentTermDays:'45',address:'Jl. Sudirman No. 1 Jakarta',npwp:'01.234.567.8-901.000',
 nitku:'0123456789012345000000',bankName:'Bank BCA',bankAccountNumber:'1234567890',bankAccountName:'PT Pemasok VND-ALL',notes:'Pemasok server'};
const expenseName='5.1.20 - Beban Cloud & Server';
async function info(label,v){
 const dt=test('vendor-detail').getByText(label,{exact:true}).and(el('dt'));
 assert.equal(await dt.locator('+ dd').innerText(),v,label);
}
async function binding(code){
 await attr('form:has(#btn-simpan)','action','/vendors/'+(code||'new'));
 await attr('form:has(#btn-simpan) a','href','/vendors'+(code?'/'+code:''));
}
async function deactivate(accept){
 const dialogs=[];
 p.once('dialog',async d=>{dialogs.push(d.message());await (accept?d.accept():d.dismiss())});
 await p.click('#form-deactivate button');
 assert.deepEqual(dialogs,['Nonaktifkan vendor ini?']);
}
try{
 await p.goto(base+'/login');
 await fill({username:'wizard',password:'wizardpass123'});
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');

 await go();
 await text('#page-title','Daftar Vendor');
 await attr('#btn-new-vendor','href','/vendors/new');
 await filter('VND-LIST','','VND-LIST');
 url('?search=VND-LIST&active=');
 assert.deepEqual((await rows.locator('td').allInnerTexts()).slice(0,5),['VND-LIST','Daftar Vendor 47','Kontak LIST','081234567890','Aktif']);
 for(const label of ['VND-LIST','Detail'])assert.equal(await rows.getByText(label,{exact:true}).getAttribute('href'),'/vendors/VND-LIST');

 await filter('CARI VENDOR 47','','VND-FIND');
 await filter('vnd-other','','VND-OTHER');
 await filter('kontak find','','VND-FIND');
 await filter('tidak-ada-47','');
 await text('[data-testid=vendor-table] tbody','Vendor tidak ditemukan. Coba kata kunci atau status lain.');
 await filter('Status 47','true','VND-ON');
 await text('tbody td:nth-child(5)','Aktif');
 await filter('Status 47','false','VND-OFF');
 await text('tbody td:nth-child(5)','Nonaktif');
 await filter('Status 47','','VND-ON','VND-OFF');

 await text('.vendor-count','2 vendor ditemukan');
 const fits=async()=>assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await fits();
 await p.setViewportSize({width:375,height:812});
 await fits();
 await test('vendor-list').getByText('Reset',{exact:true}).click();
 url('');
 await value('search-vendor','');
 await value('filter-active','');
 await p.click('#btn-new-vendor');
 await fits();
 assert.equal(await el('.required-mark').count(),2);
 url('/new');
 await text('#page-title','Vendor Baru');
 await binding('');
 for(const key of [...Object.keys(fields),'defaultExpenseAccount'])await value(key,'');
 await text('#defaultExpenseAccount option[value="'+expense+'"]',expenseName);
 await p.setViewportSize({width:1280,height:840});
 await fill(fields);
 await p.selectOption('#defaultExpenseAccount',expense);
 await save();
 url('/VND-ALL');
 await flash('Vendor berhasil dibuat');
 await text('[data-testid=vendor-detail] h2',fields.name);
 await status('Aktif');
 await p.setViewportSize({width:375,height:812});
 await fits();
 await p.setViewportSize({width:1280,height:840});
 for(const [label,v] of Object.entries({Kontak:fields.contactPerson,Email:fields.email,Telepon:fields.phone,
  'Termin Pembayaran':'45 hari','Akun Beban Default':expenseName,Alamat:fields.address,Catatan:fields.notes,
  NPWP:fields.npwp,NITKU:fields.nitku,Bank:fields.bankName,'Nomor Rekening':fields.bankAccountNumber,'Atas Nama':fields.bankAccountName}))await info(label,v);
 await attr('[data-testid=view-statement]','href','/statements/vendor/VND-ALL');
 await attr('[data-testid=vendor-detail] a:text-is("Edit")','href','/vendors/VND-ALL/edit');
 assert.equal(await el('#form-deactivate').count(),1);
 assert.equal(await el('#form-activate').count(),0);

 await go('/new');
 await el('#code,#name').evaluateAll(ns=>ns.forEach(n=>n.required=false));
 await el('#email').evaluate(n=>n.type='text');
 await fill({email:'bukan-email'});
 await save();
 url('/new');
 await text('#page-title','Vendor Baru');
 await text('#code + p','Kode vendor wajib diisi');
 await text('#name + p','Nama vendor wajib diisi');
 await text('#email + p','Format email tidak valid');
 await el('#code').evaluate(n=>n.required=false);
 await fill({name:'Tanpa Kode 47',email:''});
 await save();
 await text('#code + p','Kode vendor wajib diisi');
 await value('name','Tanpa Kode 47');
 await go('/new');
 await fill({code:'VND-ORIG',name:'Penyusup 47'});
 await save();
 await text('#page-title','Vendor Baru');
 await text('#code + p','Kode vendor sudah digunakan: VND-ORIG');
 await value('code','VND-ORIG');

 await go('/VND-EDIT');
 await test('vendor-detail').getByText('Edit',{exact:true}).click();
 url('/VND-EDIT/edit');
 await text('#page-title','Edit Vendor');
 await binding('VND-EDIT');
 for(const [k,v] of Object.entries({code:'VND-EDIT',name:'Edit 47',contactPerson:'Kontak EDIT',phone:'081234567890',paymentTermDays:'30',defaultExpenseAccount:expense}))await value(k,v);
 await go('/VND-RENAME/edit');
 await fill({code:'VND-UPDATED',name:'PT Diperbarui VND-UPDATED',paymentTermDays:'14',bankName:'Bank Mandiri'});
 await p.selectOption('#defaultExpenseAccount','');
 await save();
 url('/VND-UPDATED');
 await flash('Vendor berhasil diperbarui');
 await text('[data-testid=vendor-detail] h2','PT Diperbarui VND-UPDATED');
 await info('Termin Pembayaran','14 hari');
 await info('Bank','Bank Mandiri');

 await go('/VND-DUP/edit');
 await fill({code:'VND-OTHER',name:'Nama Baru VND-FIXED'});
 await save();
 await text('#page-title','Edit Vendor');
 await text('#code + p','Kode vendor sudah digunakan: VND-OTHER');
 await value('code','VND-OTHER');
 await binding('VND-DUP');
 for(const [code,name] of [['VND-DUP','Ubah Duplikat 47'],['VND-OTHER','Lain Vendor 47']]){
  const detail=await p.request.get(base+'/vendors/'+code);
  assert.ok((await detail.text()).includes('<h2>'+name+'</h2>'));
 }
 await fill({code:'VND-FIXED'});
 await save();
 url('/VND-FIXED');

 await go('/VND-KEEP');
 await deactivate(false);
 url('/VND-KEEP');
 await status('Aktif');
 await go('/VND-TOGGLE');
 await deactivate(true);
 url('/VND-TOGGLE');
 await flash('Vendor berhasil dinonaktifkan');
 await status('Nonaktif');
 assert.equal(await el('#form-deactivate').count(),0);
 await p.reload();
 await status('Nonaktif');
 await p.click('#form-activate button');
 url('/VND-TOGGLE');
 await flash('Vendor berhasil diaktifkan');
 await status('Aktif');
 assert.equal(await el('#form-activate').count(),0);
 const result=await p.request.get(base+'/vendors/search?q=picker%2047');
 assert.equal(result.status(),200);
 assert.deepEqual(await result.json(),[{id:pick,code:'VND-PICK',name:'Picker 47 A'}]);
 await p.goto(base+'/bills/new');
 await p.fill('#vendorLabel','Picker 47');
 assert.deepEqual(await test('vendor-picker-result').allInnerTexts(),['VND-PICK - Picker 47 A']);
}finally{await browser.close()}
