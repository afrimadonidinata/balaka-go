import assert from 'node:assert/strict';
export async function books(p,base,api,options){
 const path='/api/accounts';
 const create=data=>api.post(path,{...options,data});
 const detail=async id=>(await api.get(path+'/'+id,options)).json();
 const input={accountCode:'2.1.98',accountName:'Hutang API Test',accountType:'LIABILITY',normalBalance:'CREDIT',isHeader:false,permanent:true,description:'Created via API test'};
 const result=await create(input);
 assert.equal(result.status(),201);
 const created=await result.json();
 const {id}=created;
 assert.ok(id);
 for(const key of Object.keys(input))assert.equal(created[key],input[key]);
 assert.equal(created.active,true);
 const all=await api.get(path+'?page=0&size=100',options);
 assert.equal(all.status(),200);
 assert.ok((await all.json()).content.some(a=>a.id===id));
 const account=await detail(id);
 for(const key of Object.keys(input))assert.equal(account[key],input[key]);
 assert.equal(account.active,true);
 assert.equal((await create(input)).status(),400);
 const invalid=await create({accountCode:'',accountName:''});
 assert.equal(invalid.status(),400);
 const validation=await invalid.json();
 assert.equal(validation.error,'VALIDATION_ERROR');
 assert.ok(validation.fieldErrors.accountCode&&validation.fieldErrors.accountName);
 async function failure(response,status,error,message){
   assert.equal(response.status(),status);
   const data=await response.json();
   assert.equal(data.error,error);
   assert.equal(data.message,message);
 }
 await failure(await create({accountCode:'1.1.01',accountName:'Duplicate Test',accountType:'ASSET',normalBalance:'DEBIT'}),400,'INVALID_REQUEST','Account code already exists: 1.1.01');
 const missing='00000000-0000-0000-0000-000000000000';
 await failure(await api.get(path+'/'+missing,options),404,'NOT_FOUND','Account not found with id: '+missing);
 const roots=await api.get(path+'?search=ASET&page=0&size=10',options);
 const root=(await roots.json()).content.find(a=>a.accountCode==='1');
 await failure(await api.delete(path+'/'+root.id,options),409,'CONFLICT','Cannot delete account with child accounts');
 const edit={...input,accountName:'Hutang API Test (Updated)',description:'Updated via API test'};
 const saved=await api.put(path+'/'+id,{...options,data:edit});
 assert.equal(saved.status(),200);
 const changed=await saved.json();
 assert.equal(changed.accountName,edit.accountName);
 assert.equal(changed.description,edit.description);
 const rows=(await (await api.get(path+'?type=LIABILITY&size=100',options)).json()).content;
 assert.ok(rows.every(a=>a.accountType==='LIABILITY')&&rows.some(a=>a.id===id));
 const parent=rows.find(a=>a.accountCode==='2.1');
 assert.equal((await api.delete(path+'/'+parent.id,options)).status(),409);
 const response=await create({accountCode:'2.1.97',accountName:'Hutang Child API Test',accountType:'LIABILITY',parentId:parent.id,permanent:true});
 assert.equal(response.status(),201);
 const child=await response.json();
 assert.equal(child.parentId,parent.id);
 assert.equal(child.accountType,'LIABILITY');
 assert.equal(child.normalBalance,'CREDIT');
 assert.equal(child.level,parent.level+1);
 assert.equal(child.parentCode,'2.1');
 assert.equal((await api.delete(path+'/'+child.id,options)).status(),204);
 await p.goto(base+'/accounts/'+id+'/edit');
 await p.fill('[name=accountName]','Hutang baru');
 await p.click('#save-account');
 await p.waitForURL(base+'/accounts');
 assert.equal((await detail(id)).accountName,'Hutang baru');
 assert.equal((await api.delete(path+'/'+id,options)).status(),204);
 assert.equal((await api.get(path+'/'+id,options)).status(),404);
 await p.goto(base+'/accounts/new');
 await p.fill('[name=accountCode]','1.9.97');
 await p.fill('[name=accountName]','Bank Lokal');
 await p.selectOption('#accountType','ASSET');
 await p.check('[name=isCashBank]');
 await p.click('#save-account');
 await p.waitForURL(base+'/accounts');
 const bank=(await (await api.get(path+'?search=Bank%20Lokal',options)).json()).content[0];
 assert.equal(bank.isCashBank,true);
 const {isCashBank,...rest}=bank;
 const updated=await api.put(path+'/'+bank.id,{...options,data:{...rest,accountName:'Bank Utama'}});
 assert.equal(updated.status(),200);
 assert.equal((await updated.json()).isCashBank,true);
 assert.equal((await create({...input,isCashBank:true,accountCode:'2.1.96'})).status(),400);
 await p.goto(base+'/settings');
 await p.fill('#companyName','PT Balaka');
 await p.click('#save-company');
 await p.waitForURL(base+'/settings');
 assert.equal(await p.inputValue('#companyName'),'PT Balaka');
}

export async function journal(p,base,api,options){
 const path='/api/transactions';
 const accounts=await (await api.get('/api/drafts/accounts',options)).json();
 const account=code=>accounts.find(a=>a.code===code).id;
 const bank=account('1.1.02'),revenue=account('4.1.02');
 const post=(suffix,data)=>api.post(path+suffix,{...options,data});
 const data={transactionDate:'2026-02-10',description:'Year-end closing entry',lines:[
 {accountId:bank,debit:500000,credit:0},{accountId:revenue,debit:0,credit:700000},
 {accountId:bank,debit:500000,credit:0},{accountId:revenue,debit:0,credit:300000}]};
 assert.equal((await post('/journal-entry',{...data,lines:data.lines.slice(0,3)})).status(),400);
 const draft=await post('/journal-entry',data);
 assert.equal(draft.status(),201);
 const body=await draft.json();
 assert.equal(body.status,'DRAFT');
 assert.equal(body.amount,1000000);
 const suffix='/'+body.transactionId;
 const draftView=await api.get("/api/analysis/transactions"+suffix,options);
 assert.equal(draftView.status(),200);
 assert.ok((await draftView.json()).data.journalEntries.length>=2);
 const preview=await (await api.get(path+suffix+'/journal-preview',options)).json();
 assert.deepEqual(preview.entries.map(e=>[e.debitAmount,e.creditAmount]),data.lines.map(e=>[e.debit,e.credit]));
 const result=await post(suffix+'/post',{});
 assert.equal(result.status(),200);
 const posted=await result.json();
 assert.match(posted.transactionNumber,/^TRX-2026-\d{4}$/);
 assert.deepEqual(posted.entries.map(e=>e.journalNumber.slice(-2)),['01','02','03','04']);
 assert.equal((await post(suffix+'/post',{})).status(),409);
 const templates=await (await api.get('/api/drafts/templates',options)).json();
 const templateId=templates.find(a=>a.name==='Pendapatan Jasa + PPN').id;
 const invoice=await post('',{templateId,transactionDate:'2026-02-11',amount:1000000,description:'PPN 11%',userApproved:true,accountSlots:{BANK:bank,PENDAPATAN:revenue}});
 assert.equal(invoice.status(),201);
 assert.deepEqual((await invoice.json()).entries.map(e=>e.debitAmount-e.creditAmount),[1110000,-1000000,-110000]);
 await p.goto(base+'/journal-entries');
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
  await p.setViewportSize({width:1280,height:720});
  const search=p.locator('form[role=search]');
  await search.locator('[name=search]').fill('PPN 11%');
  await search.getByRole('button').click();
  assert.ok(await p.locator('.book-lines tbody tr').count()>0);
  assert.equal(await p.locator('.book-lines tbody tr').filter({hasNotText:'PPN 11%'}).count(),0);
  await search.getByText('Reset').click();
 assert.match(await p.innerText('main'),/PPN 11%/);
}

export async function activity(p,base,api,options,draftID){
 const path='/api/transactions';
 const templates=await (await api.get('/api/drafts/templates',options)).json();
 const templateId=templates.find(t=>t.name==='Pendapatan Jasa Training').id;
 const accounts=await (await api.get('/api/drafts/accounts',options)).json();
 const bank=accounts.find(a=>a.code==='1.1.02').id;
 const draft='/api/drafts/'+draftID;
 const data={templateId,description:'Pelatihan',accountSlots:{BANK:bank}};
 assert.equal((await api.patch(draft,{...options,data:{merchantName:'Training',amount:75000}})).status(),200);
 const approve=()=>api.post(draft+'/approve',{...options,data});
 const approval=await approve();
 assert.equal(approval.status(),200);
 assert.equal((await approve()).status(),409);
 const id=(await approval.json()).transactionId;
 const edit=()=>api.put(path+'/'+id,{...options,data:{amount:99000,description:'Koreksi'}});
 const changed=await edit();
 assert.equal(changed.status(),200);
 assert.equal((await changed.json()).amount,99000);
 assert.equal((await api.post(path+'/'+id+'/post',options)).status(),200);
 assert.equal((await edit()).status(),409);
 const cancel=await api.post(path+'/'+id+'/void',{...options,data:{reason:'INPUT_ERROR',notes:'Wrong account used'}});
 assert.equal((await cancel.json()).status,'VOID');
 const create=key=>api.post(path,{headers:{...options.headers,...(key?{'Idempotency-Key':key}:{})},data:{...data,transactionDate:'2026-02-10',amount:12000,userApproved:true}});
 const retries=await Promise.all([create('retry'),create('retry')]);
 assert.deepEqual(retries.map(r=>r.status()).sort(),[200,201]);
 const [a,b]=await Promise.all(retries.map(r=>r.json()));
 assert.equal(a.transactionId,b.transactionId);
 assert.equal(a.transactionNumber,b.transactionNumber);
 assert.equal(a.journalEntries.length,b.journalEntries.length);
 const unique=new Set([a.transactionId]);
 for(const key of ['different',null,null]){
   const response=await create(key);
   assert.equal(response.status(),201);
   unique.add((await response.json()).transactionId);
 }
 assert.equal(unique.size,4);
 const mobile=async()=>{
  const original=p.viewportSize();
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
  await p.setViewportSize(original);
 };
 await p.goto(base+'/transactions');
 await mobile();
 const entry=p.locator('article').filter({hasText:'PPN 11%'});
 await entry.locator('[name=tag]').fill('Pajak');
 await entry.getByRole('button').click();
 await p.goto(base+'/transactions?tag=PAJAK');
 assert.equal(await p.locator('article').count(),1);
 assert.match(await p.innerText('article'),/PPN 11%/);
 await p.locator('.activity-filter').getByText('Reset').click();
 assert.equal(await p.inputValue('.activity-filter [name=tag]'),'');
 await p.goto(base+'/recurring');
 await mobile();
 await p.fill('[name=name]','Jadwal kelas');
 await p.selectOption('[name=template]',templateId);
 await p.selectOption('[name=bank]',bank);
 await p.fill('[name=amount]','125000');
 await p.fill('[name=start]','2026-01-15');
 await p.check('[name=auto]');
 await p.click('button:has-text("Simpan jadwal")');
 await p.click('button:has-text("Proses jatuh tempo")');
 assert.match(await p.innerText('article'),/1 kali · SUCCESS · Berikutnya 2026-02-15/);
}

export async function periods(p,base,api,options){
 const accounts=await (await api.get('/api/drafts/accounts',options)).json();
 const id=code=>accounts.find(a=>a.code===code).id;
 const path='/api/transactions';
 const date='2024-01-15';
 const create=(debit,credit,amount)=>api.post(path+'/journal-entry',{...options,data:{transactionDate:date,description:'Closing fixture',lines:[
   {accountId:id(debit),debit:amount},{accountId:id(credit),credit:amount}]}});
 const book=async(...args)=>{
   const draft=await create(...args);
   assert.equal(draft.status(),201);
   const result=await api.post(path+'/'+(await draft.json()).transactionId+'/post',options);
   assert.equal(result.status(),200);
 };
 await book('1.1.02','4.1.01',50000000);
 await book('5.1.07','1.1.02',12000000);
 await p.goto(base+'/bank-reconciliation');
 await p.selectOption('[name=account]',id('1.1.02'));
 await p.fill('[name=number]','000123');
 await p.fill('[name=opening]','0');
 await p.fill("[name=closing]","1");
 await p.fill("[name=csv]",date+",Training,0,50000000");
 const bad=p.waitForResponse(r=>r.url()===base+"/bank-reconciliation");
 await p.click("button:has-text('Impor dan cocokkan')");
 assert.equal((await bad).status(),400);
 await p.goto(base+"/bank-reconciliation");
 await p.selectOption("[name=account]",id("1.1.02"));
 await p.fill("[name=number]","000123");
 await p.fill("[name=opening]","0");
 await p.fill('[name=closing]','38000000');
 await p.fill('[name=csv]',date+',Training,0,50000000\n'+date+',Electricity,12000000,0');
 await p.click('button:has-text("Impor dan cocokkan")');
 assert.match(await p.innerText('article'),/Cocok 2 · Hanya bank 0 · Hanya buku 0/);
 assert.match(await p.innerText('article'),/Bank 38000000.00 · Buku 38000000.00/);
 assert.match(await p.innerText('article'),/Selisih bank − buku .Rp. 0.00/);
 await p.setViewportSize({width:375,height:812});
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await p.goto(base+'/fiscal-periods?year=2024');
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await p.setViewportSize({width:1280,height:720});
 p.once('dialog',d=>d.dismiss());
 await p.click('#month-1 button');
 assert.match(await p.innerText('#month-1'),/OPEN/);
 p.once('dialog',d=>d.accept());
 await p.click('#month-1 button');
 assert.match(await p.innerText('#month-1'),/MONTH_CLOSED/);
 assert.equal((await create('1.1.02','4.1.01',1000)).status(),409);
 p.once('dialog',d=>d.accept());
 await p.click('#month-1 button:has-text("Buka kembali")');
 assert.match(await p.innerText('#card-net-income'),/38000000/);
 await p.check('[name=confirm]');
 await p.click('#btn-execute');
 await p.waitForSelector('#status-closed');
 assert.equal((await create('1.1.02','4.1.01',1000)).status(),409);
 await p.check('[name=confirm]');
 await p.click('#btn-reverse');
 await p.waitForSelector('#status-open');
 await p.check('[name=confirm]');
 await p.click('#btn-execute');
 await p.waitForSelector('#status-closed');
}

export async function reports(p,base,api,options){
 const accounts=await (await api.get('/api/drafts/accounts',options)).json();
 const id=code=>accounts.find(a=>a.code===code).id;
 const path='/api/transactions';
 for(const [date,debit,credit,amount] of [
  ['01-10','1.1.02','4.1.01',40000000],['01-20','5.1.07','1.1.02',3000000],
  ['02-15','5.1.05','1.1.02',5000000],['04-05','1.1.02','4.1.01',10000000],
  ['12-31','4.1.01','3.2.02',50000000]]){
   const draft=await api.post(path+'/journal-entry',{...options,data:{transactionDate:'2063-'+date,description:'Period fixture',category:date==='12-31'?'CLOSING':'',lines:[{accountId:id(debit),debit:amount},{accountId:id(credit),credit:amount}]}});
   assert.equal(draft.status(),201);
   assert.equal((await api.post(path+'/'+(await draft.json()).transactionId+'/post',options)).status(),200);
 }
 await p.goto(base+'/reports/period');
 await p.click('#year-2063 a:has-text("Tahun")');
 const text=key=>p.getByTestId(key).textContent();
 assert.equal(await text('total-revenue'),'50.000.000');
 assert.equal(await text('total-expense'),'(8.000.000)');
 assert.equal(await text('net-income'),'42.000.000');
 assert.equal(await text('total-assets'),await text('total-liabilities-equity'));
 await p.click('#year-2063 a:has-text("Q1")');
 assert.equal(await text('net-income'),'32.000.000');
 await p.click('#btn-print');
 assert.equal(await text('net-income'),'32.000.000');
 const range='?startDate=2063-01-01&endDate=2063-01-31';
 const report=async route=>(await p.request.get(base+'/reports/api/'+route+range)).json();
 assert.equal((await report('income-statement')).netIncome,37000000);
 const trial=await report('trial-balance');
 assert.ok(trial.totalDebit>0);
 assert.equal(trial.totalDebit,trial.totalCredit);
 for(const [type,magic] of [['excel','PK'],['pdf','%PDF']]){
  const download=await p.request.get(base+'/reports/income-statement/export/'+type+range);
  assert.equal(download.status(),200);
  const filename='income-statement-2063-01-31.'+(type==='excel'?'xlsx':'pdf');
  assert.equal(download.headers()['content-disposition'],"attachment; filename=\""+filename+"\"; filename*=UTF-8''"+filename);
  assert.equal((await download.body()).subarray(0,magic.length).toString(),magic);
 }
 await p.goto(base+'/alerts');
 await p.fill('[name=threshold]','999999999');
 await p.check('[name=enabled]');
 await p.click('button:has-text("Simpan dan evaluasi")');
 await p.click('button:has-text("Simpan dan evaluasi")');
 assert.equal(await p.locator("article").count(),1);
 assert.match(await p.innerText('article'),/Saldo kas/);
 await p.click('button:has-text("Tandai ditinjau")');
 assert.match(await p.innerText('article'),/Ditinjau/);
 await p.goto(base+'/dashboard');
 await p.waitForSelector('#cash-low');
 assert.match(await p.innerText('#section-saldo-kas'),/40283000/);
}
