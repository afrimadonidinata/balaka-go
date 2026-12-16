import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
const page=await browser.newPage();
page.setDefaultTimeout(5000);
const test=id=>page.getByTestId(id);
const text=async(id,value)=>assert.equal(await test(id).innerText(),value,id);
const absent=async id=>assert.equal(await test(id).count(),0,id);
const toggle=test('toggle-payment-form');
const cap=async amount=>assert.equal(await page.getAttribute('#amount','max'),amount+'.00');
async function go(path){
 assert.equal((await page.goto(base+path)).status(),200,path);
}
async function history(...rows){
 const tr=test('payment-history').locator('tbody tr');
 assert.equal(await tr.count(),rows.length);
 for(const [i,row] of rows.entries())assert.deepEqual(await tr.nth(i).locator('td').allInnerTexts(),row);
}
async function pay(day,amount,method,ref,notes=''){
 const url=page.url();
 if(!await page.isVisible('#paymentDate'))await toggle.click();
 await page.fill('#paymentDate','2087-'+day);
 await page.fill('#amount',String(amount));
 await page.selectOption('#paymentMethod',method);
 await page.fill('#referenceNumber',ref);
 await page.fill('[name=notes]',notes);
 await test('submit-payment').click();
 await text('flash-success','Pembayaran berhasil dicatat');
 assert.equal(page.url(),url);
}
async function refuse(doc,amount,reason){
 const form={
  _csrf:await page.locator('[name=_csrf]').first().inputValue(),
  id:await page.locator('[name=id]').first().inputValue(),
  detail:'1',date:'2087-03-01',amount:String(amount),method:'TRANSFER',ref:'INVALID'
 };
 const res=await page.request.post(base+'/'+doc+'s/pay',{form,maxRedirects:0});
 assert.equal(res.status(),303);
 assert.equal(new URL(res.headers().location,base).href,page.url());
 await page.reload();
 await text('flash-error',reason);
}
async function settled(doc){
 await text(doc+'-status','Lunas');
 await absent('balance-due');
 await absent('payment-form-section');
}
try{
 await go('/login');
 await page.fill('#username','wizard');
 await page.fill('#password','wizardpass123');
 await page.click('#btn-login');
 await page.waitForURL(base+'/dashboard');

 await go('/invoices/PT-P');
 await text('invoice-status','Terkirim');
 await text('total','Rp 11,100,000');
 await text('balance-due','Rp 11,100,000');
 await absent('paid-amount');
 await absent('payment-history');
 await text('toggle-payment-form','Catat Pembayaran');
 assert.ok(await page.isHidden('#paymentDate'));
 await toggle.click();
 await text('toggle-payment-form','Tutup');
 assert.ok(await page.isVisible('#paymentDate'));
 await cap(11100000);
 assert.deepEqual(await page.locator('#paymentMethod option').allTextContents(),
  ['Transfer Bank','Tunai','Cek/Giro','Kartu Kredit','E-Wallet','Lainnya']);
 assert.ok(await test('submit-payment').isVisible());

 await pay('02-15',3000000,'CASH','KW-001','Termin pertama');
 await text('invoice-status','Sebagian');
 await text('paid-amount','Rp 3,000,000');
 await text('balance-due','Rp 8,100,000');
 await cap(8100000);
 await history(['15 Feb 2087','Tunai','KW-001','Rp 3,000,000','Rp 0']);

 await go('/invoices/PT-S');
 await pay('02-10',4000000,'TRANSFER','TRF-1');
 await text('balance-due','Rp 7,100,000');
 await pay('02-20',7100000,'TRANSFER','TRF-2');
 await settled('invoice');
 await text('paid-amount','Rp 11,100,000');
 await history(['10 Feb 2087','Transfer Bank','TRF-1','Rp 4,000,000','Rp 0'],
  ['20 Feb 2087','Transfer Bank','TRF-2','Rp 7,100,000','Rp 0']);

 await go('/invoices/PT-X');
 await pay('02-10',10000000,'TRANSFER','TRF-1');
 await refuse('invoice',1100001,'Total pembayaran (Rp 11100001.00) melebihi total invoice (Rp 11100000.00)');
 await text('invoice-status','Sebagian');
 await text('balance-due','Rp 1,100,000');
 await go('/invoices/PT-D');
 await absent('payment-form-section');
 await refuse('invoice',500000,'Pembayaran hanya bisa dicatat untuk invoice berstatus Terkirim, Jatuh Tempo, atau Sebagian');

 await go('/bills/PT-B');
 await text('balance-due','Rp 5,550,000');
 assert.ok(await page.isHidden('#paymentDate'));
 await toggle.click();
 await cap(5550000);
 await pay('02-25',2000000,'TRANSFER','TRF-BILL-1','DP');
 await text('bill-status','Sebagian');
 await text('paid-amount','Rp 2,000,000');
 await text('balance-due','Rp 3,550,000');
 const first=['25 Feb 2087','Transfer Bank','TRF-BILL-1','Rp 2,000,000'];
 await history(first);
 await pay('03-05',3550000,'CHECK','GIRO-7');
 await settled('bill');
 await history(first,['05 Mar 2087','Cek/Giro','GIRO-7','Rp 3,550,000']);

 await go('/bills/PT-X');
 await refuse('bill',1000001,'Total pembayaran (Rp 1000001) melebihi total tagihan (Rp 1000000.00)');
 await text('bill-status','Disetujui');
 await go('/bills/PT-D');
 await absent('payment-form-section');
 await refuse('bill',200000,'Pembayaran hanya bisa dicatat untuk tagihan berstatus Disetujui, Jatuh Tempo, atau Sebagian');
}finally{await browser.close()}
