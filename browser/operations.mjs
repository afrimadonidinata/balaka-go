import {chromium} from 'playwright';
import assert from 'node:assert/strict';
const base=process.argv[2];
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const go=async path=>{
 const res=await p.goto(base+'/'+path);
 assert.equal(res.status(),200,path);
};
const records=()=>p.innerText('#records');
async function submit(action,fields,status=303){
 const form=p.locator('#'+action);
 const section=form.locator('..');
 if(!await form.isVisible())await section.locator('summary').click();
 for(const [key,value] of Object.entries(fields)){
  const field=form.locator('[name="'+key+'"]');
  if(await field.evaluate(e=>e.tagName==='SELECT'))await field.selectOption({label:value});
  else await field.fill(value);
 }
 const url=await form.getAttribute('action');
 const res=p.waitForResponse(r=>r.url()===base+url&&r.request().method()==='POST');
 await form.locator('button').click();
 assert.equal((await res).status(),status,url);
 if(status===303)await p.waitForSelector('[role=status]');
 else await go(url.split('/')[1]);
}
try {
 await go('login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 const date='2026-02-10';
 await go('clients');
 await submit('new',{code:'C01',name:'Pelanggan A'});
 await go('vendors');
 await submit('new',{code:'V01',name:'Vendor A'});
 await go('projects');
 await submit('new',{code:'P01',name:'Proyek A',amount:'10000000',client:'C01 · Pelanggan A'});
 await submit('milestone',{project:'P01 · Proyek A',name:'Tahap A',weight:'100',date});
 await submit('complete',{milestone:'Tahap A',date});
 assert.match(await records(),/COMPLETED 100%/);
 for(const invoice of [true,false]){
  await go(invoice?'invoices':'bills');
  const id=invoice?'INV-1':'BILL-1';
  await submit('new',{number:id,party:invoice?'C01 · Pelanggan A':'V01 · Vendor A',...(invoice?{project:'P01 · Proyek A'}:{}),date,due:'2026-03-05',description:'Test',amount:invoice?'10000000':'5000000',rate:'11'});
  const pay=(amount,method,ref,status)=>submit('pay',{id,date,amount,method,ref},status);
  await pay('500000','CASH','draft',409);
  await submit('approve',{id});
  await pay(invoice?'3000000':'2000000','TRANSFER','TRF-1');
  assert.match(await records(),invoice?/8100000.00/:/3550000.00/);
  assert.match(await records(),/PARTIAL/);
  await pay(invoice?'8100001':'3550001','CASH','excess',409);
  await pay(invoice?'8100000':'3550000','CHECK','TRF-2');
  assert.match(await records(),/Sisa Rp 0.00/);
  assert.match(await records(),/PAID/);
 }
 // next
}finally{await browser.close()}
