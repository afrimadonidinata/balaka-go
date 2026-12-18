import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [base,raw,suite]=process.argv.slice(2);
const ids=JSON.parse(raw);
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(6000);
const path=k=>'/projects/PT-'+k;
const terms=p.getByTestId('payment-terms-section');
const milestones=p.getByTestId('milestone-section');
const row=k=>terms.locator('[data-payment-term-id="'+ids[k]+'"]');
const ms=k=>milestones.locator('[data-milestone-id="'+ids[k]+'"]');
const text=async(s,v)=>assert.equal(await p.innerText(s),v,s);
const count=async(l,n)=>assert.equal(await l.count(),n);
const flash=v=>text('[data-testid=flash-success]',v);
const title=v=>text('#page-title',v);
const go=async(k,suffix='')=>{
  const url=base+path(k)+suffix;
  assert.equal((await p.goto(url)).status(),200);
  assert.equal(p.url(),url);
  if(!suffix)await text('[data-testid=project-detail] h2','Proyek '+k);
};
const contains=async(l,...parts)=>{
  const body=await l.innerText();
  for(const part of parts)assert.ok(body.includes(part),body+' missing '+part);
};
async function fill(fields){
  for(const [k,v] of Object.entries(fields)){
    if(k==='dueTrigger'||k==='milestone')await p.selectOption('#'+k,v);
    else await p.fill('#'+k,v);
  }
}
async function values(fields){
  for(const [k,v] of Object.entries(fields))assert.equal(await p.inputValue('#'+k),v,k);
}
const save=()=>p.click('#btn-simpan');
async function added(k){
  await save();
  assert.equal(p.url(),base+path(k));
  await flash('Termin pembayaran berhasil ditambahkan');
}
async function confirm(term,action,message){
  let actual;
  p.once('dialog',async d=>{actual=d.message();await d.accept()});
  await row(term).locator('form[action$="/'+action+'"] button').click();
  assert.equal(actual,message);
}
async function generate(term,k){
  await confirm(term,'generate-invoice','Buat invoice dari termin ini?');
  await flash('Invoice berhasil dibuat dari termin pembayaran');
  await text('[data-testid=invoice-status]','Draf');
  const number=await p.getByTestId('invoice-detail').locator('h2').innerText();
  assert.equal(p.url(),base+'/invoices/'+number);
  await contains(p.getByTestId('invoice-detail'),number,'PT Bank Mandiri Tbk','Proyek '+k,'Generated from payment term: '+term);
  return number;
}
async function invalid(fields,selector,message){
  await go('Invalid','/payment-terms/new');
  await p.locator('#btn-simpan').evaluate(b=>b.form.noValidate=true);
  await fill(fields);
  await save();
  await title('Termin Pembayaran Baru');
  await text(selector,message);
}

async function controller(){
  // shouldDisplayNewPaymentTermForm
  await go('New');
  await p.click('#btn-new-payment-term');
  const action=()=>p.locator('form:has(#btn-simpan)').getAttribute('action');
  assert.equal(p.url(),base+path('New')+'/payment-terms/new');
  await title('Termin Pembayaran Baru');
  await text('nav a[href="/projects/PT-New"]','Proyek New');
  assert.equal(await action(),path('New')+'/payment-terms/new');
  await values({sequence:'',name:'',dueTrigger:'',milestone:'',dueDate:'',percentage:'',amount:''});
  assert.deepEqual(await p.locator('#dueTrigger option').allTextContents(),['-- Pilih Pemicu --','Saat Penandatanganan','Saat Milestone Selesai','Saat Proyek Selesai','Tanggal Tetap']);
  assert.deepEqual(await p.locator('#milestone option').allTextContents(),['-- Pilih Milestone --','1. Go Live']);

  // shouldCreateFixedAmountTerm
  await fill({sequence:'1',name:'DP',dueTrigger:'FIXED_DATE',dueDate:'2027-03-15',amount:'150000000'});
  await added('New');
  const first=terms.locator('article').first();
  const original=await first.getAttribute('data-payment-term-id');
  assert.equal(await first.locator('p.font-medium').innerText(),'DP');
  await contains(first,'Rp 150,000,000','Tanggal Tetap','15 Mar 2027');

  // shouldCreatePercentageTermWithAutoSequence
  await go('New','/payment-terms/new');
  await fill({name:'Sisa',dueTrigger:'ON_COMPLETION',percentage:'70'});
  await added('New');
  const last=terms.locator('article').last();
  assert.equal(await last.locator('span.rounded-full').innerText(),'2');
  await contains(last,'70.00% dari kontrak','Saat Proyek Selesai');

  // shouldRejectTermWithoutTrigger
  await invalid({name:'No Trigger',percentage:'10'},'#dueTrigger ~ p.text-red-500','Pemicu pembayaran wajib diisi');
  await values({name:'No Trigger'});
  // shouldRejectTermWithoutName
  await invalid({dueTrigger:'ON_SIGNING',percentage:'10'},'#name + p.text-red-500','Nama termin wajib diisi');

  // shouldRejectDuplicateSequence
  await go('New','/payment-terms/new');
  await fill({sequence:'1',name:'Duplicate Sequence',dueTrigger:'ON_COMPLETION',amount:'50000000'});
  await save();
  await title('Termin Pembayaran Baru');
  await text('#sequence ~ p.text-red-500','Payment term with sequence 1 already exists');
  await go('New');
  await count(terms.locator('article'),2);
  assert.equal(await first.getAttribute('data-payment-term-id'),original);

  // shouldDisplayEditFormPrefilled
  await go('Edit');
  const edited=row('Termin desain');
  await edited.locator('a[title=Edit]').click();
  await title('Edit Termin Pembayaran');
  const target=path('Edit')+'/payment-terms/'+ids['Termin desain'];
  assert.equal(p.url(),base+target+'/edit');
  assert.equal(await action(),target);
  await values({sequence:'2',name:'Termin desain',dueTrigger:'ON_MILESTONE',milestone:ids.Desain,dueDate:'2027-06-30',percentage:'40.00',amount:''});

  // shouldUpdatePaymentTerm
  await fill({sequence:'5',name:'Revisi',dueTrigger:'FIXED_DATE',milestone:'',dueDate:'2027-06-30',percentage:'',amount:'25000000'});
  await save();
  assert.equal(p.url(),base+path('Edit'));
  await flash('Termin pembayaran berhasil diperbarui');
  assert.equal(await edited.locator('p.font-medium').innerText(),'Revisi');
  await contains(edited,'Rp 25,000,000','Tanggal Tetap');
  assert.doesNotMatch(await edited.innerText(),/Milestone:/);

  // shouldDeletePaymentTerm
  await go('Delete');
  await confirm('Hapus','delete','Hapus termin pembayaran ini?');
  assert.equal(p.url(),base+path('Delete'));
  await flash('Termin pembayaran berhasil dihapus');
  await count(row('Hapus'),0);
  await contains(terms,'Belum ada termin pembayaran');

  // shouldGenerateInvoiceFromPaymentTerm
  await go('Invoice');
  const number=await generate('Tetap','Invoice');

  // shouldRejectInvoiceGenerationWithoutClient
  await go('None');
  await contains(terms,'Pilih klien terlebih dahulu untuk membuat termin pembayaran');
  await count(p.locator('form[action$="/generate-invoice"]'),0);
  const csrf=await p.getAttribute('meta[name=_csrf]','content');
  const header=await p.getAttribute('meta[name=_csrf_header]','content');
  const endpoint=p.url()+'/payment-terms/'+ids['Tanpa Klien']+'/generate-invoice';
  assert.equal((await p.request.post(endpoint)).status(),403);
  const res=await p.request.post(endpoint,{headers:{[header]:csrf},maxRedirects:0});
  assert.equal(res.status(),302);
  assert.equal(new URL(res.headers().location,base).href,p.url());
  await go('None');
  await text('[data-testid=flash-error]','Project must have a client to create invoice');
  return number;
}

async function service(){
  const progress=v=>text('[data-testid=project-progress]',v+'%');
  const click=(name,verb)=>ms(name).locator('form[action$="/'+verb+'"] button').click();
  // shouldShowEmptySectionsForNewProject
  await go('Empty');
  await progress(0);
  await contains(milestones,'Belum ada milestone');
  await contains(terms,'Belum ada termin pembayaran');
  await count(milestones.locator('[data-milestone-id]'),0);
  await count(terms.locator('[data-payment-term-id]'),0);
  assert.equal(await p.getAttribute('#btn-new-milestone','href'),path('Empty')+'/milestones/new');
  assert.equal(await p.getAttribute('#btn-new-payment-term','href'),path('Empty')+'/payment-terms/new');

  // shouldRequireClientForPaymentTerms
  await go('None');
  await contains(terms,'Pilih klien terlebih dahulu untuk membuat termin pembayaran');
  assert.doesNotMatch(await terms.innerText(),/Belum ada termin pembayaran/);
  await count(p.locator('#btn-new-payment-term'),0);
  await count(p.locator('#btn-new-milestone'),1);

  // shouldTrackWeightedProgress
  await go('Progress');
  assert.deepEqual(await milestones.locator('article').evaluateAll(rows=>rows.map(r=>r.dataset.milestoneId)),[ids.Plan,ids.Implementasi]);
  await progress(0);
  await click('Plan','start');await progress(0);
  await click('Plan','complete');await progress(30);
  await click('Implementasi','start');await click('Implementasi','complete');await progress(100);
  await click('Plan','reset');await progress(70);

  // shouldFlagOverdueMilestone
  await go('Late');
  for(const [name,badge] of Object.entries({Pending:'Terlambat',Started:'Terlambat',Done:'Selesai',Future:'Pending'})){
    assert.deepEqual(await ms(name).locator('span.text-xs.rounded-full').allInnerTexts(),[badge]);
  }

  // shouldLinkPaymentTermToMilestone
  await go('Link','/payment-terms/new');
  await fill({name:'Termin pilot',dueTrigger:'ON_MILESTONE',milestone:ids.Pilot,percentage:'25'});
  await added('Link');
  await contains(terms.locator('article'),'25.00% dari kontrak','Saat Milestone Selesai','Milestone: Pilot');

  // shouldInvoiceMilestoneTermDueAfterCompletion
  await go('UAT');
  await click('UAT','start');
  await click('UAT','complete');
  await flash('Milestone selesai');
  const number=await generate('Termin UAT','UAT');

  // shouldHideActionsOnCompletedProject
  await go('Closed');
  await contains(ms('Final'),'Final');
  await contains(row('Pelunasan'),'Pelunasan');
  await count(p.locator('#btn-new-milestone,#btn-new-payment-term'),0);
  for(const section of [terms,milestones])await count(section.locator('form,a[title=Edit]'),0);
  return number;
}

try{
  await p.goto(base+'/login');
  await fill({username:'wizard',password:'wizardpass123'});
  await p.click('#btn-login');
  await p.waitForURL(base+'/dashboard');
  const number=await (suite==='PaymentTermControllerFunctionalTest'?controller():service());
  console.log(JSON.stringify(number));
}finally{await browser.close()}
