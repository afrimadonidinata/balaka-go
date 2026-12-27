import assert from 'node:assert/strict';
import {mkdir} from 'node:fs/promises';
import {chromium} from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const el=s=>p.locator(s);
const test=id=>p.getByTestId(id);
const rows=test('client-table').locator('tbody tr');
const url=path=>assert.equal(p.url(),base+'/clients'+path);
const text=async(s,v)=>assert.equal(await el(s).innerText(),v,s);
const value=async(key,v)=>assert.equal(await p.inputValue('#'+key),v,key);
const attr=async(s,k,v)=>assert.equal(await el(s).getAttribute(k),v,s);
const status=v=>text('[data-testid=client-status]',v);
const flash=v=>text('[data-testid=flash-success]',v);
const save=()=>p.click('#btn-simpan');
async function mobile(){
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
 await p.setViewportSize({width:1280,height:720});
}
async function go(path=''){
 const res=await p.goto(base+'/clients'+path);
 assert.equal(res.status(),200,path);
}
async function fill(fields){
 for(const [k,v] of Object.entries(fields))await p.fill('#'+k,v);
}
async function filter(key,v,...codes){
 const old=await el('#client-table').elementHandle();
 if(key==='search'){
  await p.fill('#search-input',v);
  await p.press('#search-input','End');
 }else await p.selectOption('#filter-active',v);
 await old.waitForElementState('hidden');
 assert.deepEqual(await rows.locator('td:first-child').allInnerTexts(),codes);
}
const search=(q,...codes)=>filter('search',q,...codes);
async function binding(code){
 await attr('form:has(#btn-simpan)','action','/clients/'+(code||'new'));
 await attr('form:has(#btn-simpan) a','href','/clients'+(code?'/'+code:''));
}
async function info(label,v){
 assert.equal(await el('dt').and(p.getByText(label,{exact:true})).locator('+ dd').innerText(),v,label);
}
async function deactivate(accept){
 const dialogs=[];
 p.once('dialog',async d=>{dialogs.push(d.message());await (accept?d.accept():d.dismiss())});
 await p.click('#form-deactivate button');
 assert.deepEqual(dialogs,['Nonaktifkan klien ini?']);
}
try{
 await p.goto(base+'/login');
 await fill({username:'wizard',password:'wizardpass123'});
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 await go();
 await text('#page-title','Daftar Klien');
 await attr('#btn-new-client','href','/clients/new');
 await value('filter-active','');
 const dir=new URL('../artifacts/previews/service/',import.meta.url);
 await mkdir(dir,{recursive:true});
 await p.screenshot({path:new URL('clients-list.png',dir).pathname,fullPage:true});
 await search('CC-LIST','CC-LIST');
 await text('.party-count','1 klien ditemukan');
 await mobile();
 assert.deepEqual((await rows.locator('td').allInnerTexts()).slice(0,5),['CC-LIST','Daftar 47','Kontak LIST','kontak-list@example.com','Aktif']);
 for(const label of ['Daftar 47','Detail'])assert.equal(await rows.getByText(label,{exact:true}).getAttribute('href'),'/clients/CC-LIST');

 await search('status47','CC-ON','CC-OFF');
 await filter('active','false','CC-OFF');
 await text('tbody td:nth-child(5)','Nonaktif');
 await filter('active','true','CC-ON');
 await text('tbody td:nth-child(5)','Aktif');
 await filter('active','','CC-ON','CC-OFF');
 await search('CARI47','CC-ALPHA','CC-BETA');
 await search('cc-beta','CC-BETA');
 await search('Kontak ALPHA','CC-ALPHA');
 await search('no-such-client-47','Tidak ada klien');
 await el('#client-filter').getByText('Reset').click();
 await value('search-input','');
 await go('?active=false&search=Status47');
 await value('filter-active','false');
 await value('search-input','Status47');
 assert.deepEqual(await rows.locator('td:first-child').allInnerTexts(),['CC-OFF']);
 const res=await p.request.get(base+'/clients?search=CC-LIST',{headers:{'HX-Request':'true'}});
 assert.equal(res.status(),200);
 const fragment=(await res.text()).trim();
 assert.ok(fragment.startsWith('<div id="client-table">'));
 assert.doesNotMatch(fragment,/<html|page-title/);
 assert.match(fragment,/data-testid="client-row-CC-LIST"/);

 await p.click('#btn-new-client');
 url('/new');
 await text('#page-title','Klien Baru');
 await binding('');
 await mobile();
 assert.equal(await el('#new .required-mark').count(),2);
 for(const key of ['code','name','contactPerson','email','phone','address','notes','npwp','nitku','nik'])await value(key,'');
 await value('idType','TIN');
 const fields={code:'CC-NEW',name:'PT Klien Baru CC-NEW',contactPerson:'Siti Rahma',email:'siti@cc-new.example.com',
 phone:'021-5550123',address:'Jl. Sudirman No. 1 Jakarta',notes:'Catatan CC-NEW',npwp:'01.234.567.8-901.000',nitku:'0123456789010000000000'};
 await fill(fields);
 await save();
 url('/CC-NEW');
 await flash('Klien berhasil ditambahkan');
 await text('[data-testid=client-detail] h2',fields.name);
 await text('[data-testid=client-code]',fields.code);
 await status('Aktif');
 for(const [label,v] of Object.entries({Kontak:fields.contactPerson,Telepon:fields.phone,Alamat:fields.address,Catatan:fields.notes,NPWP:fields.npwp,NITKU:fields.nitku}))await info(label,v);

 await go('/new');
 await el('#btn-simpan').evaluate(b=>b.form.noValidate=true);
 await fill({code:'CC-EMPTY'});
 await save();
 await text('#page-title','Klien Baru');
 await text('#name + p','Nama klien wajib diisi');
 await value('code','CC-EMPTY');
 await go('/new');
 await fill({code:'CC-BAD',name:'Klien NPWP CC-BAD',npwp:'12345-invalid'});
 await save();
 await text('#page-title','Klien Baru');
 await text('#npwp + p','Format NPWP tidak valid (XX.XXX.XXX.X-XXX.XXX atau 16 digit)');
 await value('npwp','12345-invalid');
 await go('/new');
 await fill({code:'CC-ORIG',name:'Duplikat 47'});
 await save();
 await text('#page-title','Klien Baru');
 await text('#code + p','Client code already exists: CC-ORIG');
 await value('name','Duplikat 47');

 await go();
 await search('CC-DETAIL','CC-DETAIL');
 await rows.getByText('Detail',{exact:true}).click();
 url('/CC-DETAIL');
 await text('#page-title','Detail Klien');
 await text('[data-testid=client-detail] h2','Detail 47');
 await text('[data-testid=client-code]','CC-DETAIL');
 await status('Aktif');
 for(const [label,v] of Object.entries({Kontak:'Kontak DETAIL',Email:'kontak-detail@example.com',Telepon:'021-5550123','Tipe Identitas':'NPWP (PKP)',NPWP:'02.345.678.9-012.003'}))await info(label,v);
 assert.match(await test('client-detail').innerText(),/Belum ada proyek/);
 assert.match(await test('invoices-section').innerText(),/Belum ada invoice/);
 assert.match(await test('tax-summary-section').innerText(),/Belum ada transaksi pajak/);
 await attr('[data-testid=client-detail] a:text-is("Edit")','href','/clients/CC-DETAIL/edit');
 await attr('[data-testid=view-statement]','href','/statements/client/CC-DETAIL');
 assert.equal(await el('#form-deactivate').count(),1);
 assert.equal(await el('#form-activate').count(),0);
 await go('/CC-INV');
 await mobile();
 const invoices=test('invoices-section').locator('tbody tr');
 assert.equal(await invoices.count(),1);
 assert.equal(await invoices.locator('a').getAttribute('href'),'/invoices/INV-CC-INV');
 const cells=await invoices.locator('td').allInnerTexts();
 assert.deepEqual([cells[0],cells[3],cells[4]],['INV-CC-INV','11,100,000','Draf']);

 await go('/CC-EDIT');
 await test('client-detail').getByText('Edit',{exact:true}).click();
 url('/CC-EDIT/edit');
 await text('#page-title','Edit Klien');
 await binding('CC-EDIT');
 for(const [k,v] of Object.entries({code:'CC-EDIT',name:'Edit 47',contactPerson:'Kontak EDIT',email:'kontak-edit@example.com',phone:'021-5550123',address:'Jl. Uji EDIT',idType:'TIN',npwp:'02.345.678.9-012.005'}))await value(k,v);
 await go('/CC-RENAME/edit');
 await fill({code:'CC-UPDATED',name:'PT Diperbarui CC-UPDATED',email:'baru@cc-updated.example.com',npwp:'1234567890123456'});
 await save();
 url('/CC-UPDATED');
 await flash('Klien berhasil diperbarui');
 await text('[data-testid=client-detail] h2','PT Diperbarui CC-UPDATED');
 await go('/CC-DUP/edit');
 await fill({code:'CC-ORIG'});
 await save();
 await text('#page-title','Edit Klien');
 await text('#code + p','Client code already exists: CC-ORIG');
 await value('code','CC-ORIG');
 await binding('CC-DUP');
 await fill({code:'CC-FIXED'});
 await save();
 url('/CC-FIXED');

 await go('/CC-KEEP');
 await deactivate(false);
 url('/CC-KEEP');
 await status('Aktif');
 await go('/CC-STOP');
 await deactivate(true);
 url('/CC-STOP');
 await flash('Klien berhasil dinonaktifkan');
 await status('Nonaktif');
 assert.equal(await el('#form-deactivate').count(),0);
 assert.equal(await el('#form-activate').count(),1);
 await go('/CC-START');
 await status('Nonaktif');
 await p.click('#form-activate button');
 url('/CC-START');
 await flash('Klien berhasil diaktifkan');
 await status('Aktif');
 assert.equal(await el('#form-deactivate').count(),1);
}finally{await browser.close()}
