import assert from 'node:assert/strict';
import {chromium} from 'playwright';
import {mkdir} from 'node:fs/promises';

const base=process.argv[2];
const browser=await chromium.launch();
const page=await browser.newPage();
page.setDefaultTimeout(5000);
const test=id=>page.getByTestId(id);
const money=v=>'Rp '+v.toLocaleString('en-US');
const dir=new URL('../artifacts/previews/',import.meta.url);
async function capture(name){
 await page.screenshot({path:new URL('10-'+name+'.png',dir).pathname,fullPage:true});
}
async function go(path){
 assert.equal((await page.goto(base+path)).status(),200,path);
}
async function submit(button){
 const response=page.waitForResponse(r=>r.request().method()==='POST');
 await button.click();
 assert.equal((await response).status(),303,page.url());
}
try{
 await mkdir(dir,{recursive:true});
 await go('/login');
 await page.fill('#username','wizard');
 await page.fill('#password','wizardpass123');
 await page.click('#btn-login');
 await page.waitForURL(base+'/dashboard');
 await go('/inventory');
 const service=page.locator('#service');
 await service.locator('..').locator('summary').click();
 for(const [key,value] of Object.entries({code:'SVC-AR',name:'Jasa Konsultasi',unit:'paket'}))
  await service.locator('[name="'+key+'"]').fill(value);
 await service.locator('[name=revenue]').selectOption({label:'4.1.01 · Pendapatan Jasa Training'});
 await submit(service.locator('button'));
 await go("/inventory?filter=service&search=SVC-AR");
 assert.match(await page.innerText("#records"),/SVC-AR · Jasa Konsultasi.*Stok tidak dilacak/s);
 assert.equal(await page.getByTestId("stock-total").innerText(),"Rp 0,00");
 for(const invoice of [true,false]){
  const [doc,code,num,date,due,amount,party,mapping,kind,side]=invoice
   ? ['invoice','LC','INV-LC','2091-02-01','2091-03-01',15000000,'LC · PT Klien Siklus','SVC-AR · Jasa Konsultasi','receivables','client']
   : ['bill','LV','BILL-LC','2091-02-05','2091-03-07',6000000,'LV · PT Cloud Hosting Indonesia','5.1.20 · Beban Cloud & Server','payables','vendor'];
  const path='/'+doc+'s';
  const detail=path+'/'+num;
  async function status(label,balance){
   assert.equal(await test(doc+'-status').innerText(),label);
   if (!balance) return assert.equal(await test('balance-due').count(),0);
   assert.equal(await test('balance-due').innerText(),money(balance));
  }
  async function aging(balance,stage){
   await go('/reports/aging/'+kind+'?asOfDate=2091-03-15');
   const row=test('aging-row-'+code);
   if(balance)assert.deepEqual((await row.locator('td').allInnerTexts()).slice(1),[0,balance,0,0,0,balance].map(money));
   else assert.equal(await row.count(),0);
   await capture('aging-'+kind+'-'+stage);
  }
  async function pay(day,value,ref){
   await go(detail);
   await test('toggle-payment-form').click();
   await page.fill('#paymentDate','2091-02-'+day);
   await page.fill('#amount',String(value));
   await page.selectOption('#paymentMethod','TRANSFER');
   await page.fill('#referenceNumber',ref);
   await submit(test('submit-payment'));
   assert.equal(await test('flash-success').innerText(),'Pembayaran berhasil dicatat');
  }
  await go(path);
  const form=page.locator('#new');
  await form.locator('..').locator('summary').click();
  for(const [key,value] of Object.entries({number:num,date,due,amount:String(amount),rate:'0',description:'Jasa'}))
   await form.locator('[name="'+key+'"]').fill(value);
  for(const [key,label] of Object.entries({party,mapping}))
   await form.locator('[name="'+key+'"]').selectOption({label});
  await submit(form.locator('button'));
  await page.locator('a[href="'+detail+'"]').first().click();
  await status('Draf',amount);
  assert.equal(await test('payment-form-section').count(),0);
  await capture(doc+'-created');
  const approval=page.locator(invoice?'#form-send':'#form-approve');
  const data=await approval.evaluate(f=>Object.fromEntries(new FormData(f)));
  if(!invoice)page.once("dialog",d=>d.accept());
  await submit(approval.locator('button'));
  assert.equal((await page.request.post(base+path+'/approve',{form:data})).status(),409);
  await go(detail);
  await status(invoice?'Terkirim':'Disetujui',amount);
  await capture(invoice?'invoice-sent':'bill-approved');
  await aging(amount,'unpaid');
  if(invoice){
   await pay('15',5000000,'TRF-PARTIAL-001');
   await status('Sebagian',10000000);
   await capture('invoice-partial-payment');
   await aging(10000000,'partial');
   await pay('20',10000000,'TRF-FINAL-001');
  }else await pay('25',6000000,'TRF-BILL-LC-001');
  await status('Lunas',0);
  assert.equal(await test('payment-form-section').count(),0);
  assert.deepEqual(await test('payment-history').locator('tbody td:nth-child(3)').allInnerTexts(),
   invoice?['TRF-PARTIAL-001','TRF-FINAL-001']:['TRF-BILL-LC-001']);
  await capture(invoice?'invoice-paid':'bill-payment');
  await aging(0,'cleared');
  await go('/statements/'+side+'/'+code+'?dateFrom=2091-02-01&dateTo=2091-02-28');
  for(const edge of ['opening','closing'])assert.equal(await test(edge+'-balance').locator('td').last().innerText(),money(0));
  assert.deepEqual(await test('statement-table').locator('tbody tr:not([data-testid]) td:last-child').allInnerTexts(),
   (invoice?[15000000,10000000,0]:[6000000,0]).map(money));
  await capture(side+'-statement');
 }
}finally{await browser.close()}
