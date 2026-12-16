import {chromium,request} from 'playwright';
import assert from 'node:assert/strict';
import {randomUUID} from 'node:crypto';

const base=process.argv[2];
const browser=await chromium.launch();
const api=await request.newContext({baseURL:base});
try{
 const p=await browser.newPage();
 p.setDefaultTimeout(5000);
 const code=await (await api.post('/api/device/code',{data:{clientId:'bill-api-test'}})).json();
 await p.goto(base+'/login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 await p.goto(code.verificationUri+'?code='+code.userCode);
 await p.click('button:has-text("Otorisasi Perangkat")');
 await p.waitForURL(base+'/device/success');
 const docs=await (await p.request.get(base+'/v3/api-docs')).json();
 assert.equal(docs.paths['/api/bills'].get['x-scope'],'bills:read');
 assert.equal(docs.paths['/api/bills'].post['x-scope'],'bills:create');
 assert.equal(docs.paths['/api/bills/{id}/mark-paid'].post['x-scope'],'bills:approve');
 const {accessToken}=await (await api.post('/api/device/token',{data:{deviceCode:code.deviceCode}})).json();
 assert.ok(accessToken);
 const root='/api/bills';
 const headers={Authorization:'Bearer '+accessToken};
 async function call(path,data,status=200){
  const res=await api.fetch(root+path,{method:data?'POST':'GET',headers,data});
  assert.equal(res.status(),status,path+' '+await res.text());
  return res.json();
 }
 const get=path=>call(path);
 const post=(bill,action,status)=>call('/'+bill.id+'/'+action,{},status);
 const create=(vendorName,billDate,dueDate,lines,vendorInvoiceNumber,notes,status=201)=>
  call('',{vendorName,billDate:'2086-'+billDate,dueDate:'2086-'+dueDate,lines,vendorInvoiceNumber,notes},status);
 function expect(actual,fields){
  for(const [key,val] of Object.entries(fields))assert.deepEqual(actual[key],val,key);
 }
 const cloud=(description,unitPrice)=>({description,unitPrice,expenseAccountCode:'5.1.20'});
 const recent=stamp=>{
  assert.ok(stamp);
  assert.ok(Math.abs(Date.now()-Date.parse(stamp+'Z'))<300000,stamp);
 };

 // testCreateBillWithNewVendor
 const atk={description:'Pembelian ATK',unitPrice:250000,quantity:10,taxRate:11,expenseAccountCode:'5.1.09'};
 const first=await create('PT Vendor Baru API','02-10','03-10',[atk],undefined,'Catatan API');
 assert.match(first.vendorCode,/^VND-\d{4,}$/);
 assert.match(first.billNumber,new RegExp('^BILL-'+new Date().toISOString().slice(0,7).replace('-','')+'-[0-9]{4}$'));
 expect(first,{vendorName:'PT Vendor Baru API',billDate:'2086-02-10',dueDate:'2086-03-10',notes:'Catatan API',vendorInvoiceNumber:null,status:'DRAFT',amount:2500000,taxAmount:275000,approvedAt:null});
 assert.equal(first.lines.length,1);
 expect(first.lines[0],{...atk,amount:2500000,taxAmount:275000,expenseAccountName:'Beban ATK'});

 // testCreateBillWithExistingVendor
 const name='PT Vendor Pertama API';
 const one=await create(name,'02-01','03-01',[{description:'Jasa Konsultasi',unitPrice:5000000,quantity:1}],'INV-001');
 const two=await create(name.toUpperCase(),'02-15','03-15',[{description:'Jasa Maintenance',unitPrice:3000000,quantity:2}],'INV-002');
 expect(two,{vendorId:one.vendorId,vendorName:name,vendorInvoiceNumber:'INV-002',amount:6000000,taxAmount:0});
 assert.notEqual(one.billNumber,two.billNumber);
 expect(await post(one,'approve',409),{error:'CONFLICT',message:"Baris tagihan 'Jasa Konsultasi' belum memiliki Akun Beban"});
 assert.equal((await get('/'+one.id)).status,'DRAFT');

 // testCreateBillWithMultipleLines
 const multi=await create('PT Multi Line Vendor API','02-05','03-05',[
  {description:'Item A',unitPrice:1000000},{description:'Item B',unitPrice:500000,quantity:3},
  {description:'Item C',unitPrice:200000,quantity:5,taxRate:11}],'ML-001');
 expect(multi,{amount:3500000,taxAmount:110000});
 assert.deepEqual(multi.lines.map(l=>[l.description,l.quantity,l.amount,l.taxAmount]),
  [['Item A',1,1000000,0],['Item B',3,1500000,0],['Item C',5,1000000,110000]]);

 // testCreateBillRejected
 const reject=(lines,status)=>create('PT Ditolak API','02-01','03-01',lines,undefined,undefined,status);
 const message='Minimal satu baris tagihan wajib diisi';
 expect(await reject([],400),{error:'VALIDATION_ERROR',message,fieldErrors:{lines:message}});
 expect(await reject([{description:'X',unitPrice:1000,expenseAccountCode:'9.9.99'}],404),
  {error:'NOT_FOUND',message:'Akun beban tidak ditemukan: 9.9.99'});

 // testListBills
 const listName='PT List Vendor API';
 const jan=await create(listName,'01-15','02-15',[cloud('Januari',100000)]);
 const feb=await create(listName,'02-15','03-15',[cloud('Februari',200000)]);
 const mar=await create(listName,'03-15','04-15',[cloud('Maret',300000)]);
 await post(feb,'approve');
 async function page(query,expected){
  const data=await get('?vendorId='+jan.vendorId+query);
  assert.deepEqual(data.items.map(b=>b.billNumber),expected.map(b=>b.billNumber));
  return data;
 }
 expect(await page('',[mar,feb,jan]),{totalElements:3,totalPages:1,currentPage:0,pageSize:20});
 await page('&status=draft',[mar,jan]);
 assert.equal((await page('&status=APPROVED',[feb])).items[0].status,'APPROVED');
 await page('&dateFrom=2086-02-01&dateTo=2086-03-15',[mar,feb]);
 expect(await page('&page=1&size=2',[jan]),{totalElements:3,totalPages:2,currentPage:1,pageSize:2});

 expect(await page('&page=2&size=2',[]),{totalElements:3,totalPages:2,currentPage:2,pageSize:2});
 expect(await call('?size=0',undefined,400),{error:'VALIDATION_ERROR'});

 // testGetBillDetail
 const detail=await create('PT Detail Vendor API','02-01','03-01',[{...cloud('Detail item',750000),quantity:2}],'DET-001');
 const saved=await get('/'+detail.id);
 expect(saved,{id:detail.id,billNumber:detail.billNumber,vendorName:'PT Detail Vendor API',vendorInvoiceNumber:'DET-001',billDate:'2086-02-01',amount:1500000,status:'DRAFT'});
 assert.equal(saved.lines.length,1);
 expect(saved.lines[0],{description:'Detail item',expenseAccountName:'Beban Cloud & Server'});
 const missing=randomUUID();
 expect(await call('/'+missing,undefined,404),{error:'NOT_FOUND',message:'Tagihan tidak ditemukan: '+missing});

 // testApproveBill
 const draft=await create('PT Approve Vendor API','04-01','05-01',[{...cloud('Approve item',500000),quantity:1,taxRate:11}]);
 const approved=await post(draft,'approve');
 expect(approved,{status:'APPROVED',approvedBy:'wizard'});
 recent(approved.approvedAt);
 expect(await post(draft,'approve',409),{error:'CONFLICT',message:'Hanya tagihan draf yang dapat disetujui'});

 // testMarkBillPaid
 const pay=await create('PT Paid Vendor API','05-01','06-01',[{...cloud('Paid item',1000000),quantity:1}]);
 expect(await post(pay,'mark-paid',409),{error:'CONFLICT',message:'Hanya tagihan yang disetujui, jatuh tempo, atau sebagian yang dapat ditandai lunas'});
 assert.equal((await get('/'+pay.id)).status,'DRAFT');
 await post(pay,'approve');
 const paid=await post(pay,'mark-paid');
 assert.equal(paid.status,'PAID');
 recent(paid.paidAt);

 // testUnauthenticated
 assert.equal((await api.get(root)).status(),401);
 assert.equal((await api.post(root,{data:{vendorName:'test',billDate:'2086-01-01',dueDate:'2086-02-01',lines:[{description:'x',unitPrice:1}]}})).status(),401);
 const {id,vendorId,vendorCode,billNumber}=first;
 console.log(JSON.stringify({id,vendorId,vendorCode,billNumber,approved:draft.id,paid:pay.id}));
}finally{
 await api.dispose();
 await browser.close();
}
