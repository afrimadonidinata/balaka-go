import {verifyCalculators} from "./calculators.mjs";
import {verifyManual,verifyValidation} from './manual.mjs';
import {execFileSync} from "node:child_process";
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
async function mobile(){
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
 await p.setViewportSize({width:1280,height:720});
}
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
 await p.click('#btn-new-client');
 await submit('new',{code:'C01',name:'Pelanggan A'});
 await go('vendors');
 await p.click('#btn-new-vendor');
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
  assert.match(await records(),invoice?/8\.100\.000/:/3\.550\.000/);
  if(invoice)assert.equal(await p.innerText("#records [data-status=PARTIAL]"),"Sebagian");else assert.match(await records(),/Sebagian/);
  await pay(invoice?'8100001':'3550001','CASH','excess',409);
  await pay(invoice?'8100000':'3550000','CHECK','TRF-2');
  assert.match(await records(),/Sisa Rp 0/);
  if(invoice)assert.equal(await p.innerText("#records [data-status=PAID]"),"Lunas");else assert.match(await records(),/Lunas/);
 }
 await verifyValidation(p,base);
 await verifyCalculators(p,base);
 await verifyManual(p,base);
 await go('inventory');
 for(const [code,name,unit,method] of [['F01','Tepung','kg','WEIGHTED_AVERAGE'],['B01','Mentega','kg','FIFO'],['P01','Roti','pcs','WEIGHTED_AVERAGE']]){
  await submit('new',{code,name,unit,method:method==='FIFO'?method:'Rata-rata tertimbang'});
 }
 const flour='F01 · Tepung',butter='B01 · Mentega',bread='P01 · Roti';
 for(const [product,qty,cost] of [[flour,'10','12000'],[butter,'1','7000'],[butter,'4','8000']]){
  await submit('buy',{product,qty,cost,date,ref:'PO-'+cost});
 }
 await go('production-orders');
 await submit('bom',{code:'PRD',product:bread,qty:'4'});
 for(const [product,qty] of [[flour,'2.5'],[butter,'1']])await submit('line',{bom:'PRD',product,qty});
 await submit('produce',{bom:'PRD',qty:'40',ref:'FAIL',date},409);
 await submit('produce',{bom:'PRD',qty:'8',ref:'OK',date});
 assert.match(await records(),/Selesai.*8,0000 pcs.*Rp 9\.375,0000.*Rp 75\.000/s);
 assert.equal(await p.getByTestId('production-total').innerText(),'Rp 75.000');
 await p.click('#recipes summary');
 assert.match(await p.innerText('#recipes'),/Tepung.*2,5000 kg/s);
 const orders=p.locator('.production .user-search');
 await orders.locator('input').fill('roti');
 await orders.locator('select').selectOption('DRAFT');
 await orders.locator('button').click();
 assert.match(await records(),/Tidak ada pesanan/);
 await orders.locator('select').selectOption('COMPLETED');
 await orders.locator('button').click();
 assert.equal(await p.locator('#records article').count(),1);
 await p.setViewportSize({width:375,height:812});
 await p.locator('details:has(#produce) summary').click();
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await orders.locator('a').click();
 assert.equal(p.url(),base+'/production-orders');
 await p.setViewportSize({width:1280,height:800});
 await go('inventory');
 for(const [product,qty,cost] of [[flour,'5','60000'],[butter,'3','24000'],[bread,'8','75000']]){
  const row=await p.locator('article').filter({hasText:product}).innerText();
  assert.ok(row.includes(qty+',0000')&&row.includes('Rp '+Number(cost).toLocaleString('id-ID')),row);
 }
 await submit('sell',{product:bread,qty:'2',date,ref:'SALE'});
 assert.ok((await records()).includes('Rp 56.250'));
 const stockFilter=p.locator('#inventory-directory .user-search');
 await stockFilter.locator('select').selectOption('FIFO');
 await stockFilter.locator('button').click();
 assert.equal(await p.getByTestId('stock-total').innerText(),'Rp 24.000');
 await stockFilter.locator('input').fill('tepung');
 await stockFilter.locator('button').click();
 assert.match(await records(),/Tidak ada hasil/);
 await stockFilter.locator('a').click();
 await p.setViewportSize({width:375,height:812});
 await p.locator('details:has(#adjust-in) summary').click();
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await p.setViewportSize({width:1280,height:800});
 const bank='1.1.02 · Bank BCA';
 await go('fixed-assets');
 await submit('new',{code:'PC1',name:'Laptop',category:'KOMPUTER',date,amount:'48000000',residual:'0',bank});
 await mobile();
 await p.fill('#finance-filter input','missing-asset-xyz');
 assert.ok(await p.isVisible('#finance-empty'));
 await p.click('#finance-filter button');
 await submit('depreciate',{id:'PC1'});
 assert.match(await records(),/Buku 47\.000\.000 · Akumulasi 1\.000\.000/);
 await submit('verify',{id:'PC1',date,result:'FOUND',condition:'GOOD',location:'Jakarta',custodian:'Finance'});
 assert.match(await records(),/FOUND/);
 await submit('dispose',{id:'PC1',ref:'SALE1',date:'2026-03-01',type:'SOLD',amount:'49000000',bank,pnl:'4.2.04 · Laba Penjualan Aset',reason:'Upgrade'});
 assert.match(await records(),/Laba\/rugi 2\.000\.000/);
 assert.match(await records(),/DISPOSED/);
 await go('amortization');
 await submit('new',{code:'Sewa',date:'2026-01-01',amount:'1000000',periods:'3',source:'1.1.10 · Piutang Usaha',target:'5.4.03 · Beban Sewa Gudang'});
 await mobile();
 assert.equal(await p.getAttribute('progress[aria-label="Progres Sewa"]','max'),'3');
 for(const remaining of ['666.666,67','333.333,34','0']){
  await submit('post',{id:'Sewa'});
  assert.ok((await records()).includes('Sisa '+remaining));
 }
 assert.match(await records(),/COMPLETED/);
 await go("journal-entries");
 assert.match(await p.innerText("main"),/Pelepasan SALE1/);
 assert.match(await p.innerText("main"),/Amortisasi/);
 await go('employees');
 await submit('new',{code:'E1',name:'Test Staff',date:'2024-02-01',login:'wizard',ptkp:'TK_0'});
 const filters=p.locator('#employee-directory .user-search');
 await filters.locator('[name=search]').fill('test staff');
 await filters.locator('select').selectOption('K_2');
 await filters.locator('button').click();
 assert.match(await records(),/Tidak ada hasil/);
 await filters.locator('select').selectOption('TK_0');
 await filters.locator('button').click();
 assert.match(await records(),/Test Staff/);
 await filters.locator('a').click();
 assert.equal(p.url(),base+'/employees');
 await p.setViewportSize({width:375,height:812});
 const fits=async()=>assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await fits();
 await p.locator('details:has(#new) summary').click();
 await fits();
 assert.equal(await p.locator('#new [required]').count(),4);
 await p.locator('#records').getByRole('link',{name:'Gaji pokok Test Staff'}).click();
 await p.locator('#salary').waitFor();
 await fits();
 assert.equal(await p.innerText('#salary option:checked'),'E1 · Test Staff');
 await p.setViewportSize({width:1280,height:800});
 await submit('salary',{amount:'10000000',date:'2024-02-01'});
 await go('payroll');
 await p.getByText('Riwayat dan impor payroll').click();
 await p.getByText('Periksa atau tautkan register', {exact:true}).first().click();
 assert.equal(await p.locator('#actual textarea').isVisible(),true);
 await submit('profile',{id:'E1',date:'2025-01-01',ptkp:'TK_0',risk:'1',benefit:'0'});
 const regular={risk:'1',id:'E1',bonus:'0',thr:'0',benefit:'0'};
 await submit('calculate',{...regular,date:'2024-02-01'},409);
 assert.doesNotMatch(await records(),/2024-02/);
 await submit('calculate',{...regular,date:'2024-03-01'});
 const amounts=period=>p.locator('#run-'+period+' dd').allTextContents();
 assert.deepEqual(await amounts('2024-03'),['Rp 10.000.000','Rp 200.000','Rp 9.400.000','Rp 9.400.000']);
 await submit('calculate',{date,risk:'1',id:'E1',bonus:'500000',thr:'1000000',benefit:'100000'});
 assert.deepEqual(await amounts('2026-02'),['Rp 11.500.000','Rp 406.000','Rp 10.694.000','Rp 10.694.000']);
 const payrollFilters=p.locator('#payroll-directory .user-search');
 await payrollFilters.locator('input').fill('2026-02');
 await payrollFilters.locator('select').selectOption('POSTED');
 await payrollFilters.locator('button').click();
 assert.match(await records(),/Tidak ada penggajian/);
 await payrollFilters.locator('select').selectOption('CALCULATED');
 await payrollFilters.locator('button').click();
 assert.equal(await p.locator('#records article').count(),1);
 const run=p.locator('#run-2026-02');
 await run.getByText('Setujui').click();
 await submit('approve',{});
 await run.getByText('Posting gaji').click();
 await submit('post',{});
 await p.setViewportSize({width:375,height:812});
 await fits();
 await run.getByText('Bayar kewajiban').click();
 await fits();
 const pay=amount=>({liability:'Gaji neto',amount,bank,date:'2026-03-01'});
 await submit('pay',pay('10694001'),409);
 await run.getByText('Bayar kewajiban').click();
 await submit('pay',pay('10694000'));
 assert.equal((await amounts('2026-02'))[3],'Rp 0');
 await p.setViewportSize({width:1280,height:800});
 await submit('schedule',{day:'15',amount:'10000000',risk:'1',active:'Aktif'});
 assert.match(await p.innerText('main'),/Jadwal bulanan · Tanggal 15/);
 await go('self-service/payslips');
 assert.match(await p.innerText('article'),/THR 1\.000\.000.*Neto 10\.694\.000/);
 await go('tax-calendar');
 await p.fill('#tax-month input','2028-02');
 await p.locator('#tax-month input').dispatchEvent('change');
 assert.equal(await p.locator('.tax-days div').count(),29);
 await mobile();
 assert.match(await records(),/Setor PPh 21\s+Tanggal 15/);
 await submit('complete',{id:'Setor PPh 21',period:date,date,ref:'REF-21'});
 await submit('file',{kind:'PPH21',period:date,date,ref:'BPE-01',status:'FILED'});
 assert.match(await records(),/BPE-01\s+FILED/);
 await go('invoices');
 await submit('new',{number:'INV-T',party:'C01 · Pelanggan A',date,due:'2026-03-05',description:'Jasa',amount:'10000000',rate:'11'});
 await submit('approve',{id:'INV-T'});
 await go('tax');
 await mobile();
 await submit('sale',{id:'INV-T',bank,date,ref:'FP-01',proof:'BP-01',revenue:'4.1.01 · Penjualan Tokopedia'});
 assert.match(await records(),/PPN 1\.100\.000 · PPh23 200\.000 · Kas 10\.900\.000/);
 await submit('withhold',{vendor:'V01 · Vendor A',bank,date,expense:'5.4.03 · Beban Sewa Gudang',amount:'1000000',code:'24-104-01',ref:'BP-02'});
 assert.match(await records(),/PPh23 40\.000 · Neto 960\.000/);
 for(const [direction,amount] of [['POSITIVE','20000000'],['NEGATIVE','555']]){
 await submit('adjust',{date,name:'Koreksi',kind:'PERMANENT',direction,amount});
 }
 await go('tax/spt?year=2026');
 const parseAmount = value => Number(value.replaceAll('.', '').replace(',', '.').replace('(', '-').replace(')', ''));
 const totals=(await p.locator('td').allTextContents()).map(parseAmount);
 assert.equal(totals[3],totals[0]+20000000-555);
 assert.equal(totals[4],Math.max(0,Math.floor(totals[3]/1000)*1000));
 assert.deepEqual(totals.slice(5),[1100000,200000,40000]);
 const xlsx=await p.request.get(base+'/tax/spt?year=2026&xlsx');
 assert.equal((await xlsx.body()).subarray(0,2).toString(),'PK');
 const exported=execFileSync('python3',['-c',`
import io,sys,zipfile,xml.etree.ElementTree as ET
z=zipfile.ZipFile(io.BytesIO(sys.stdin.buffer.read()))
ss=[''.join(i.itertext()) for i in ET.fromstring(z.read('xl/sharedStrings.xml'))]
for cell in ET.fromstring(z.read('xl/worksheets/sheet1.xml')).iterfind('.//{*}c'):
    if cell.get('r').startswith('B') and int(cell.get('r')[1:])>=3:
        v=cell.findtext('{*}v')
        print(ss[int(v)] if cell.get('t')=='s' else v)
`],{input:await xlsx.body()});
 assert.deepEqual(exported.toString().trim().split('\n').map(parseAmount),totals);
 await go('exchange');
 await mobile();
 const customers=async()=> (await p.request.get(base+'/exchange/customers.json')).json();
 const existing=await customers();
 const copy={code:'C-X',name:'Salinan',email:'customer@example.org'};
 const data=JSON.stringify([...existing,copy]);
 await submit('import',{data});
 await submit('import',{data});
 assert.deepEqual((await customers()).filter(x=>x.code===copy.code),[copy]);
 await submit('import',{data:JSON.stringify([{...copy,code:'ROLLBACK'},{...copy,name:'Conflict'}])},409);
 assert.ok(!(await customers()).some(x=>x.code==='ROLLBACK'));
 await go('evidence');
 const png=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
 const transaction=await p.locator('#upload select[name=id] option').first().innerText();
 for(const buffer of [Buffer.from('invalid'),png]){
 if(buffer===png){
  await p.locator('.proof-drop').evaluate((zone,bytes)=>{
   const dataTransfer=new DataTransfer();
   dataTransfer.items.add(new File([new Uint8Array(bytes)],'proof.png',{type:'image/png'}));
   zone.dispatchEvent(new DragEvent('drop',{dataTransfer,bubbles:true,cancelable:true}));
  },Array.from(buffer));
  await p.waitForSelector('#proof-preview');
 }else await p.setInputFiles('[name=proof]',{name:'proof.png',mimeType:'image/png',buffer});
 await submit('upload',{},buffer===png?303:400);
 }
 assert.match(await records(),/PROOF_OF_PAYMENT/);
 const link=await p.locator('#records a').first().getAttribute('href');
 await mobile();
 await p.locator('.preview-proof').first().click();
 await p.waitForSelector('#proof-dialog img');
 await p.click('#proof-dialog button');
 const proofFile=await p.request.get(base+link);
  assert.equal(proofFile.headers()['content-disposition'],"attachment; filename=\"proof.png\"; filename*=UTF-8''proof.png");
  assert.deepEqual(await proofFile.body(),png);
 await go('decisions');
 await submit('ask',{id:transaction,title:'Tinjau',context:'Apakah sesuai?'});
 assert.equal(await p.locator('#answer').count(),0);
 await p.context().clearCookies();
 await go('login');
 await p.fill('#username','reviewer');
 await p.fill('#password','wizardpass123');
 await Promise.all([p.waitForURL(url=>url.pathname!='/login'),p.click('#btn-login')]);
 await go('payroll');
 assert.equal(await p.locator('#payroll-directory form[method=post],#records a').count(),0);
 await go('production-orders?search=PRD');
 assert.match(await records(),/Roti/);
 assert.equal(await p.locator('.production form[method=post]').count(),0);
 await go('inventory?search=F01');
 assert.match(await records(),/Tepung/);
 assert.equal(await p.locator('#inventory-directory form[method=post]').count(),0);
 await go('employees?search=E1');
 assert.match(await records(),/Test Staff/);
 assert.equal(await p.locator('#new,#salary,#records a').count(),0);
 await go('decisions');
 assert.equal(await p.locator('#ask').count(),0);
 await submit('answer',{id:'Tinjau',text:'Sesuai'});
 await mobile();
 assert.equal(await p.locator('#records article').filter({hasText:'Tinjau'}).first().locator('[data-status=ANSWERED]').innerText(),'Dijawab');
 assert.match(await records(),/Sesuai/);
}finally{await browser.close()}
