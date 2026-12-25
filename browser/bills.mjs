import {chromium} from 'playwright';
import assert from 'node:assert/strict';

const [base,vendor]=process.argv.slice(2);
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
async function mobile(){
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
 await p.setViewportSize({width:1280,height:720});
}
const el=s=>p.locator(s);
const test=id=>p.getByTestId(id);
const text=async(s,v)=>assert.equal(await el(s).innerText(),v,s);
const value=async(s,v)=>assert.equal(await el(s).inputValue(),v,s);
const absent=async s=>assert.equal(await el(s).count(),0,s);
const status=v=>text('[data-testid=bill-status]',v);
const success=v=>text('[data-testid=flash-success]',v);
const cloud='5.1.20 - Beban Cloud & Server',software='5.1.21 - Beban Software & Lisensi';
const url=path=>assert.equal(p.url(),base+'/bills'+path);
async function go(path){
 assert.equal((await p.goto(base+'/bills'+path)).status(),200,path);
}
async function choose(){
 await p.fill('#vendorLabel','BV');
 await test('vendor-picker-result').filter({hasText:'PT Pemasok Tagihan'}).click();
 await value('#vendorLabel','BV - PT Pemasok Tagihan');
 await value('[name="vendor.id"]',vendor);
}
async function dates(day,due){
 await p.fill('#billDate','2085-'+day);
 await p.fill('#dueDate','2085-'+due);
}
async function line(i,desc,account,qty,price,rate=''){
 const row=el('fieldset').nth(i);
 const fill=(k,v)=>row.locator('[name='+k+']').fill(String(v));
 await fill('lineDescription',desc);
 await fill('accountLabel',account.split(' ')[0]);
 await row.getByText(account,{exact:true}).click();
 assert.equal(await row.locator('[name=accountLabel]').inputValue(),account);
 await fill('quantity',qty);
 await fill('price',price);
 await fill('rate',rate);
}
const save=()=>p.click('#bill-form button[type=submit]');
async function errors(...expected){
 assert.deepEqual(await el('#bill-form li').allInnerTexts(),expected);
}
async function confirm(action,msg){
 const dialogs=[];
 p.once('dialog',async d=>{dialogs.push(d.message());await d.accept()});
 await p.click('#form-'+action+' button');
 assert.deepEqual(dialogs,[msg]);
}
const approve=()=>confirm('approve','Setujui tagihan ini?');
try{
 await p.goto(base+'/login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');

 await go('?vendorId='+vendor);
 await text('#page-title','Daftar Tagihan');
 await text('#vendor-picker-input option:checked','BV - PT Pemasok Tagihan');
 const tr=test('bill-table').locator('tbody tr');
 const cells=i=>tr.nth(i).locator('td').allInnerTexts();
 assert.equal(await tr.count(),2);
 assert.deepEqual(await cells(0),['BC-2','PT Pemasok Tagihan','-','20 Jan 2085','19 Feb 2085','Rp 500,000','Disetujui','Detail']);
 assert.deepEqual(await cells(1),['BC-1','PT Pemasok Tagihan','FV-1','10 Jan 2085','09 Feb 2085','Rp 1,000,000','Draf','Detail']);
 assert.equal(await tr.nth(1).locator('a').first().getAttribute('href'),'/bills/BC-1');
 await p.selectOption('#filter-status','APPROVED');
 await test('bill-list').getByText('Filter',{exact:true}).click();
 url('?status=APPROVED&vendorId='+vendor);
 await value('#filter-status','APPROVED');
 assert.equal(await tr.count(),1);
 assert.equal((await cells(0))[0],'BC-2');
 await mobile();
 await test('bill-list').getByRole('link',{name:'Reset'}).click();
 await value('#filter-status','');
 await value('#vendor-picker-input','');
 await go('?status=PAID&vendorId='+vendor);
 await text('[data-testid=bill-table] tbody','Belum ada tagihan');

 await go('');
 await p.click('#btn-new-bill');
 url('/new');
 await text('#page-title','Tagihan Baru');
 const action=async path=>assert.equal(await el('#bill-form').getAttribute('action'),'/bills'+path);
 await action('/new');
 for(const key of ['billNumber','vendorLabel','billDate','dueDate'])await value('#'+key,'');
 assert.equal(await el('#billNumber').getAttribute('placeholder'),'Otomatis jika kosong');
 await value('[name=quantity]','1');
 await value('[name=price]','0');
 await text('#total','Rp 0');
 assert.equal(await el('#bill-form a').getAttribute('href'),'/bills');
 await choose();
 await p.fill('#vendorInvoiceNumber','FV-3');
 await dates('03-01','03-31');
 await line(0,'Sewa server, Maret',cloud,2,1500000,11);
 await p.click('#add-line');
 await line(1,'Lisensi IDE',software,1,2000000);
 await mobile();
 await p.fill('#notes','Tagihan bulanan');
 await text('#subtotal','Rp 5.000.000');
 await text('#tax','Rp 330.000');
 await text('#total','Rp 5.330.000');
 await save();
 const num=p.url().split('/').pop();
 assert.match(num,new RegExp('^BILL-'+new Date().toISOString().slice(0,7).replace('-','')+'-[0-9]{4}$'));
 await success('Tagihan berhasil dibuat');
 await mobile();
 await status('Draf');
 await text('[data-testid=bill-detail] h2',num);
 assert.equal(await test('bill-detail').getByText('PT Pemasok Tagihan').getAttribute('href'),'/vendors/BV');
 for(const label of ['No. Faktur Vendor: FV-3','01 Maret 2085','31 Maret 2085','Tagihan bulanan'])
  assert.ok((await test('bill-detail').innerText()).includes(label));
 await text('[data-testid=total]','Rp 5,330,000');
 const items=el('#bill-items tbody tr');
 assert.equal(await items.count(),2);
 assert.deepEqual(await items.first().locator('td').allInnerTexts(),['1','Sewa server, Maret',cloud,'2.00','Rp 1,500,000','11.00%','Rp 3,000,000']);
 assert.deepEqual(await items.last().locator('td').allInnerTexts(),['2','Lisensi IDE',software,'1.00','Rp 2,000,000','-','Rp 2,000,000']);
 assert.deepEqual(await el('#bill-items tfoot td').allInnerTexts(),['Rp 5,000,000','Rp 330,000','Rp 5,330,000']);
 assert.ok(await el('#form-approve').isVisible());
 await absent('#form-paid,[data-testid=payment-form-section]');

 await go('/new');
 await p.fill('#vendorLabel','Vendor Ketik Saja');
 await dates('04-01','04-30');
 await line(0,'Jasa instalasi',cloud,1,750000);
 await save();
 url('/new');
 await errors('Vendor wajib diisi');
 await value('#vendorLabel','Vendor Ketik Saja');
 await value('#billDate','2085-04-01');
 await value('[name=lineDescription]','Jasa instalasi');
 await value('[name=accountLabel]',cloud);
 await value('[name=price]','750000');
 await go('/new');
 await choose();
 await el('#billDate,#dueDate').evaluateAll(nodes=>nodes.forEach(n=>n.required=false));
 await p.click('[title=Hapus]');
 await absent('[name=lineDescription]');
 await save();
 url('/new');
 await errors('Tanggal tagihan wajib diisi','Tanggal jatuh tempo wajib diisi','Minimal satu item tagihan wajib diisi');
 await value('#vendorLabel','BV - PT Pemasok Tagihan');
 await go('/new');
 await p.fill('#billNumber','BC-5');
 await choose();
 await dates('05-02','06-01');
 await line(0,'Duplikat',cloud,1,999000);
 await save();
 await errors('Nomor tagihan sudah digunakan: BC-5');
 await value('[name=lineDescription]','Duplikat');

 await go('/BC-6');
 await test('bill-detail').getByText('Edit',{exact:true}).click();
 url('/BC-6/edit');
 await text('#page-title','Edit Tagihan');
 await action('/BC-6');
 assert.equal(await el('#bill-form a').getAttribute('href'),'/bills/BC-6');
 for(const [k,v] of Object.entries({billNumber:'BC-6',vendorLabel:'LV - PT Cloud Hosting Indonesia',vendorInvoiceNumber:'FV-6',billDate:'2085-06-01',dueDate:'2085-07-01',lineDescription:'Hosting',accountLabel:cloud,price:'400000'}))
  await value('[name='+k+']',v);
 await p.fill('#billNumber','BILL-UPD-6');
 await p.fill('#dueDate','2085-06-15');
 await line(0,'Hosting Juni',software,3,400000,11);
 await save();
 url('/BILL-UPD-6');
 await success('Tagihan berhasil diperbarui');
 await text('[data-testid=total]','Rp 1,332,000');
 await go('/BC-7/edit');
 await p.fill('#billNumber','');
 await save();
 await errors('Nomor tagihan wajib diisi');
 await action('/BC-7');
 await p.fill('#billNumber','BC-OTHER');
 await line(0,'Edit baru',cloud,1,150000);
 await save();
 await text('#page-title','Edit Tagihan');
 await errors('Nomor tagihan sudah digunakan: BC-OTHER');
 await action('/BC-7');
 await value('[name=lineDescription]','Edit baru');
 await p.fill('#billNumber','BILL-FIX-7');
 await save();
 url('/BILL-FIX-7');

 await go('/BC-8');
 await approve();
 url('/BC-8');
 await success('Tagihan berhasil disetujui');
 await status('Disetujui');
 assert.match(await test('bill-detail').innerText(),/Disetujui oleh wizard/);
 await text('[data-testid=balance-due]','Rp 3,053,000');
 await absent('#form-approve,a[href$="/edit"]');
 assert.equal(await el('#form-paid,[data-testid=payment-form-section]').count(),2);
 await go('/BC-8/edit');
 url('/BC-8');
 await go('/BC-9');
 await approve();
 await text('[data-testid=flash-error]',"Baris tagihan 'Tanpa akun' belum memiliki Akun Beban");
 await absent('[data-testid=flash-success]');
 await status('Draf');
 await go('/BC-10');
 await approve();
 await confirm('paid','Tandai tagihan ini sebagai lunas?');
 await success('Tagihan ditandai sudah dibayar');
 await status('Lunas');
 await absent('[data-testid=balance-due],#form-paid,#form-cancel,[data-testid=payment-form-section]');
 await go('/BC-11');
 await approve();
 await absent('#form-delete');
 const form={_csrf:await el('[name=_csrf]').first().inputValue()};
 assert.equal((await p.request.post(p.url()+'/delete',{form})).status(),409);
 await p.reload();
 await status('Disetujui');
 await confirm('cancel','Batalkan tagihan ini?');
 await success('Tagihan dibatalkan');
 await status('Dibatalkan');
 await absent('#form-cancel,#form-paid');
 await confirm('delete','Hapus tagihan ini secara permanen?');
 url('');
 await success('Tagihan berhasil dihapus');
}finally{await browser.close()}
