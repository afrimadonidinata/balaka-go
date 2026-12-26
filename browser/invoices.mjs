import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [base,...counts]=process.argv.slice(2);
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const go=async path=>assert.equal((await p.goto(base+path)).status(),200,path);
const table=p.getByTestId('invoice-table');
const rows=table.locator('tbody tr:has(a)');
const cells=()=>rows.first().locator('td').allInnerTexts();
const png=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
async function login(user){
 await p.context().clearCookies();
 await go('/login');
 await p.fill('#username',user);
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 return {[await p.getAttribute('meta[name=_csrf_header]','content')]:await p.getAttribute('meta[name=_csrf]','content')};
}
async function logo(){
 const img=p.locator('img.company-logo');
 assert.equal(await img.count(),1);
 assert.equal(await img.getAttribute('src'),'/settings/company/logo');
 assert.ok(await img.evaluate(i=>i.complete&&i.naturalWidth>0));
 const response=await p.request.get(base+'/settings/company/logo');
 assert.equal(response.status(),200);
 assert.equal(response.headers()['content-type'],'image/png');
 assert.deepEqual(await response.body(),png);
}
async function mobile(){
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
 await p.setViewportSize({width:1280,height:720});
}
try{
 const headers=await login('wizard');
 await go('/invoices');
 assert.equal(await p.innerText('#page-title'),'Daftar Invoice');
 const cards=p.getByTestId('invoice-list').locator(':scope > div').first();
 for(const [i,label] of ['Draf','Terkirim','Jatuh Tempo','Lunas'].entries())
  assert.equal(await cards.locator('div:has(> p:text-is("'+label+'")) > p').nth(1).innerText(),counts[i]);
 assert.equal(await p.getAttribute('#btn-new-invoice','href'),'/invoices/new');
 assert.equal((await p.request.post(base+'/invoices/MK-SENT/mark-paid')).status(),403);
 await p.click('#btn-new-invoice');
 await mobile();
 assert.ok(await p.locator('form#new').isVisible());
 await go('/invoices');
 const client=code=>p.locator('#client-filter option').filter({hasText:code+' - '}).getAttribute('value');
 const ct=await client('CT'),pg=await client('PG'),pr=await client('PR'),empty=await client('EMPTY');
 const project=await p.locator('#project-filter option').filter({hasText:'Transformasi'}).getAttribute('value');
 await p.selectOption('#status-filter','SENT');
 await p.fill('#client-picker-input','CT');
 await p.getByTestId('client-picker-result').filter({hasText:'CT - PT Klien Filter'}).click();
 const apply=()=>p.click('form[action="/invoices"] button[type=submit]');
 await apply();
 assert.equal(p.url(),base+'/invoices?status=SENT&clientId='+ct+'&projectId=');
 assert.equal(await p.inputValue('#client-picker-input'),'CT - PT Klien Filter');
 assert.equal(await rows.count(),1);
 assert.equal((await cells())[0],'CT-SENT');
 assert.equal((await cells())[6],'Terkirim');
 await mobile();
 await p.locator('.record-filter').getByText('Reset').click();
 assert.equal(await p.inputValue('#client-picker-input'),'');
 assert.equal(await p.inputValue('#status-filter'),'');
 for(const [key,label] of Object.entries({DRAFT:'Draf',SENT:'Terkirim',PARTIAL:'Sebagian',PAID:'Lunas',CANCELLED:'Dibatalkan'})){
  await go('/invoices?status='+key+'&clientId='+ct);
  assert.equal(await rows.count(),1);
  const row=await cells();
  assert.deepEqual([row[0],row[1],row[5],row[6]],['CT-'+key,'PT Klien Filter','Rp 2,500,000',label]);
  assert.equal(await rows.locator('a').first().getAttribute('href'),'/invoices/CT-'+key);
  assert.equal(await p.inputValue('#status-filter'),key);
 }
 for(const query of ['clientId='+empty,'status=OVERDUE&clientId='+ct]){
  await go('/invoices?'+query);
  assert.deepEqual(await table.locator('tbody td').allInnerTexts(),['Belum ada invoice']);
 }
 await go('/invoices?clientId='+pr);
 assert.equal(await rows.count(),2);
 await p.selectOption('#project-filter',project);
 await apply();
 assert.equal(p.url(),base+'/invoices?status=&clientId='+pr+'&projectId='+project);
 assert.equal(await rows.count(),1);
 assert.equal((await cells())[0],'PR-PRINT');
 assert.equal((await cells())[2],'Transformasi');
 assert.equal(await p.inputValue('#project-filter'),project);
 await go('/invoices?clientId='+pg);
 assert.equal(await rows.count(),20);
 assert.equal((await cells())[0],'PG-0');
 assert.ok(!(await table.innerText()).includes('PG-20'));
 assert.equal(await p.getByText('Menampilkan 1 - 20 dari 21 invoice',{exact:true}).count(),1);
 const prev=p.getByText('Sebelumnya',{exact:true}),next=p.getByText('Berikutnya',{exact:true});
 assert.equal(await prev.count(),0);
 await next.click();
 const query='&status=&clientId='+pg+'&projectId=';
 assert.equal(p.url(),base+'/invoices?page=1'+query);
 assert.equal(await rows.count(),1);
 assert.equal((await cells())[0],'PG-20');
 assert.equal(await p.getByText('Menampilkan 21 - 21 dari 21 invoice',{exact:true}).count(),1);
 assert.equal(await next.count(),0);
 assert.equal(await prev.getAttribute('href'),'/invoices?page=0'+query);
 assert.equal((await p.goto(base+'/invoices/NO-SUCH')).status(),404);
 assert.match(await p.innerText('body'),/Halaman Tidak Ditemukan/);
 for(const state of ['SENT','PAID','CANCELLED']){
  await go('/invoices/CT-'+state+'/edit');
  assert.equal(p.url(),base+'/invoices/CT-'+state);
  assert.equal(await p.innerText('#page-title'),'Detail Invoice');
  assert.equal(await p.locator('#btn-simpan').count(),0);
 }
 for(const state of ['DRAFT','CANCELLED','PAID']){
  await go('/invoices/CT-'+state+'/pay');
  assert.equal(p.url(),base+'/invoices/CT-'+state);
  assert.equal(await p.getByTestId('flash-error').innerText(),'Hanya invoice terkirim, jatuh tempo, atau sebagian yang dapat dibayar');
 }
 for(const [num,action,message] of [
  ['CT-SENT','send','Only draft invoices can be sent'],
  ['CT-SENT','delete','Only draft or cancelled invoices can be deleted'],
  ['CT-PAID','cancel','Paid invoices cannot be cancelled'],
  ['CT-DRAFT','mark-paid','Only sent, overdue, or partial invoices can be marked as paid'],
  ['MK-SENT','mark-paid','Invoice ditandai sudah dibayar']
 ]){
  const url=base+'/invoices/'+num;
  const response=await p.request.post(url+'/'+action,{headers});
  assert.equal(response.status(),200);
  assert.equal(response.url(),url);
  await p.setContent(await response.text());
  assert.equal(await p.getByTestId(num==='MK-SENT'?'flash-success':'flash-error').innerText(),message);
  if(num==='MK-SENT')assert.equal(await p.getByTestId('invoice-status').innerText(),'Lunas');
 }
 const upload=await p.request.post(base+'/settings/company/logo',{headers,multipart:{logoFile:{name:'logo.png',mimeType:'image/png',buffer:png}}});
 assert.equal(upload.status(),200);
 await go('/invoices/PR-PRINT/print');
 assert.equal(await p.title(),'Invoice PR-PRINT');
 for(const [cls,text] of Object.entries({'company-name':'PT Laporan','company-details':'NPWP: 123456789012345','invoice-number':'PR-PRINT','status-badge':'Draf','client-name':'Workshop','project-name':'PRJ-2024-003 - Transformasi','amount-value':'Rp 11,100,000','amount-words':'Sebelas juta seratus ribu rupiah','notes-content':'Transfer ke rekening perusahaan','signature-name':'Rina'}))
  assert.equal(await p.innerText('.'+cls),text);
 assert.deepEqual((await p.locator('.line-items-section tbody td').allInnerTexts()).slice(1),['Workshop transformasi digital','2.00','Rp 5,000,000','11.00%','Rp 10,000,000']);
 assert.deepEqual(await p.locator('tfoot td:last-child').allInnerTexts(),['Rp 10,000,000','Rp 1,100,000','Rp 11,100,000']);
 assert.equal(await p.getAttribute('a.btn-back','href'),'/invoices/PR-PRINT');
 await logo();
 const auditor=await login('audit-inv');
 await go('/invoices/PR-PRINT/print');
 assert.equal(await p.innerText('.invoice-number'),'PR-PRINT');
 await logo();
 assert.equal((await p.request.get(base+'/settings')).status(),403);
 assert.equal((await p.request.post(base+'/invoices/CT-SENT/mark-paid',{headers:auditor})).status(),403);
}finally{await browser.close()}
