import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base = process.argv[2], ids = JSON.parse(process.argv[3]);
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const root = base + '/projects';
async function mobile(){
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
  await p.setViewportSize({width:1280,height:720});
}
const go = async (path = '') => assert.equal((await p.goto(root + path)).status(), 200, path);
const url = path => assert.equal(p.url(), root + path);
const text = async (s,v) => assert.equal(await p.innerText(s),v,s);
const attr = async (s,k,v) => assert.equal(await p.getAttribute(s,k),v,s);
const values = async fields => {
  for (const [k,v] of Object.entries(fields)) assert.equal(await p.inputValue('#'+k), v, k);
};
const fill = async fields => {
  for (const [k,v] of Object.entries(fields)) await p.fill('#'+k,v);
};
const table = '[data-testid=project-table]';
const rows = p.locator(table+' tbody tr');
const detail = '[data-testid=project-detail]';
const badge = v => text('[data-testid=project-status] span',v);
const flash = v => text('[data-testid=flash-success]', 'Proyek berhasil '+v);
const hidden = 'input[type=hidden][name=clientId]';
const mandiri = 'MANDIRI - PT Bank Mandiri Tbk';
const telkom = 'TELKOM - PT Telkom Indonesia Tbk';
async function pick(code) {
  const input = p.locator('#project-picker input:not([type=hidden])');
  await input.fill(code);
  await p.getByTestId('client-picker-result').filter({hasText:code}).click();
  assert.equal(await input.inputValue(),code==='MANDIRI'?mandiri:telkom);
  assert.equal(await p.inputValue(hidden),ids[code]);
}
async function filter(action,...codes) {
  const old = await p.locator(table).elementHandle();
  await action();
  await old.waitForElementState('hidden');
  if (!codes.length) return assert.deepEqual(await rows.allInnerTexts(),['Tidak ada proyek']);
  assert.deepEqual(await rows.locator('td:first-child').allInnerTexts(),codes);
  for (const code of codes) if (ids[code]) assert.equal(await rows.locator('td:first-child').filter({hasText:code}).locator('..').getAttribute('data-id'),ids[code]);
}
const search = (v,...codes) => filter(()=>p.fill('#search-input',v),...codes);
const status = (v,...codes) => filter(()=>p.selectOption('#status-filter',v),...codes);
const submit = () => p.click('#btn-simpan');
async function binding(path,cancel) {
  await attr('form:has(#btn-simpan)','action','/projects'+path);
  await attr('form:has(#btn-simpan) a:text-is("Batal")','href','/projects'+cancel);
}
async function contains(...parts) {
  const body = await p.innerText(detail);
  for (const part of parts) assert.ok(body.includes(part),body+' missing '+part);
}
async function actions(active) {
  for (const s of ['#form-complete','#form-archive']) assert.equal(await p.locator(s).count(),Number(active));
  assert.equal(await p.locator('form[action$="/reactivate"]').count(),Number(!active));
}
async function confirmAction(action,accept) {
  let message;
  p.once('dialog',async d => {
    message=d.message();
    await (accept ? d.accept() : d.dismiss());
  });
  await p.click('#form-'+action+' button');
  assert.equal(message,action==='complete'?'Tandai proyek ini selesai?':'Arsipkan proyek ini?');
}
try {
  await p.goto(base+'/login');
  await fill({username:'wizard',password:'wizardpass123'});
  await p.click('#btn-login');
  await p.waitForURL(base+'/dashboard');

  // shouldDisplayProjectListPage
  const seed = 'PRJ-2024-001';
  await go('?search='+seed);
  await text('#page-title','Daftar Proyek');
  await attr('#btn-new-project','href','/projects/new');
  await values({'search-input':seed});
  assert.equal(await rows.count(),1);
  assert.deepEqual((await rows.locator('td').allInnerTexts()).slice(0,5),[seed,'Core Banking System Consultation','PT Bank Mandiri Tbk','600,000,000','Aktif']);
  assert.equal(await rows.locator('td:nth-child(2) a').getAttribute('href'),'/projects/'+seed);

  await mobile();
  await text('#records .party-count','1 proyek ditampilkan');
  await p.locator('#project-filter').getByText('Reset').click();
  await values({'search-input':'','status-filter':'','client-picker-input':''});

  // shouldSearchProjectsByKeyword
  await search('PAIRTEST','PC-Alpha','PC-Beta');
  await search('pc-alpha','PC-Alpha');
  await search('no-such-project-pairtest');

  // shouldFilterProjectsByStatus
  await search('pairtest','PC-Alpha','PC-Beta');
  await status('COMPLETED','PC-Beta');
  assert.equal(await rows.locator('td').nth(4).innerText(),'Selesai');
  await status('ACTIVE','PC-Alpha');
  assert.equal(await rows.locator('td').nth(4).innerText(),'Aktif');
  await status('ARCHIVED');

  // shouldFilterProjectsByClient
  await status('','PC-Alpha','PC-Beta');
  await filter(()=>pick('TELKOM'),'PC-Beta');
  await values({'client-picker-input':telkom});
  assert.equal(await rows.locator('td').nth(2).innerText(),'PT Telkom Indonesia Tbk');

  // shouldDisplayNewProjectForm
  await p.click('#btn-new-project');
  url('/new');
  await text('#page-title','Proyek Baru');
  await mobile();
  await binding('/new','');
  await values({code:'',name:'',clientId:'',contractValue:'',budgetAmount:'',startDate:'',endDate:'',description:''});
  assert.equal(await p.inputValue(hidden),'');

  // shouldCreateNewProject
  await fill({code:'PC-New',name:'Proyek Baru PC-New',contractValue:'250000000',budgetAmount:'180000000',startDate:'2027-01-10',endDate:'2027-06-30',description:'Deskripsi PC-New'});
  await pick('MANDIRI');
  await submit();
  url('/PC-New');
  await flash('ditambahkan');
  await text(detail+' h2','Proyek Baru PC-New');
  await contains('Klien: PT Bank Mandiri Tbk','Rp 250,000,000','Rp 180,000,000','10 Jan 2027','30 Jun 2027','Deskripsi PC-New');

  // shouldShowValidationErrorForDuplicateCode
  await go('/new');
  await fill({code:'PC-Beta',name:'Duplicate PC-Beta',startDate:'2027-02-01'});
  await pick('MANDIRI');
  await submit();
  url('/new');
  await text('#page-title','Proyek Baru');
  await text('#code + p.text-red-500','Project code already exists: PC-Beta');
  await values({name:'Duplicate PC-Beta',startDate:'2027-02-01',clientId:mandiri});
  assert.equal(await p.inputValue(hidden),ids.MANDIRI);

  // shouldRejectBlankName
  await go('/new');
  await p.locator('#btn-simpan').evaluate(b=>b.form.noValidate=true);
  await fill({code:'PC-Blank'});
  await submit();
  await text('#page-title','Proyek Baru');
  await text('#name + p.text-red-500','Nama proyek wajib diisi');
  await values({code:'PC-Blank'});

  // shouldDisplayProjectDetailPage
  await go();
  await search(seed,seed);
  await rows.getByText('Detail',{exact:true}).click();
  url('/'+seed);
  await text('#page-title','Detail Proyek');
  await mobile();
  await text(detail+' h2','Core Banking System Consultation');
  await text(detail+' p.font-mono',seed);
  await text(detail+' a[href="/clients/MANDIRI"]','PT Bank Mandiri Tbk');
  await badge('Aktif');
  await contains('Rp 600,000,000','01 Jan 2024','30 Jun 2024','Konsultasi arsitektur sistem core banking');
  await attr(detail+' a:text-is("Edit")','href','/projects/'+seed+'/edit');
  await actions(true);

  // shouldDisplayProjectEditForm
  await go('/PC-Edit');
  await p.click(detail+' a:text-is("Edit")');
  url('/PC-Edit/edit');
  await text('#page-title','Edit Proyek');
  await binding('/PC-Edit','/PC-Edit');
  await values({code:'PC-Edit',name:'Edit test',clientId:mandiri,contractValue:'100000000.00',budgetAmount:'80000000.00',startDate:'2027-01-15',endDate:'2027-12-31',description:'Deskripsi PC-Edit'});
  assert.equal(await p.inputValue(hidden),ids.MANDIRI);

  // shouldUpdateProject
  await fill({name:'Updated',clientId:'',endDate:'2028-03-31'});
  await pick('TELKOM');
  await submit();
  url('/PC-Edit');
  await flash('diperbarui');
  await text(detail+' h2','Updated');
  await contains('Klien: PT Telkom Indonesia Tbk');

  // shouldRejectUpdateToDuplicateCode
  await go('/PC-Rename/edit');
  await fill({code:'PC-Beta'});
  await submit();
  await text('#page-title','Edit Proyek');
  await text('#code + p.text-red-500','Project code already exists: PC-Beta');
  await values({code:'PC-Beta'});
  await binding('/PC-Rename','/PC-Rename');
  await fill({code:'PC-Fixed',name:'Diperbaiki'});
  await submit();
  url('/PC-Fixed');

  // shouldKeepProjectActiveWhenCompleteDismissed
  await go('/PC-Dismiss');
  await confirmAction('complete',false);
  assert.equal(await p.getByTestId('flash-success').count(),0);
  await actions(true);
  await badge('Aktif');

  // shouldCompleteProject
  await go('/PC-Complete');
  await confirmAction('complete',true);
  url('/PC-Complete');
  await flash('diselesaikan');
  await badge('Selesai');
  await actions(false);
  assert.equal(await p.locator('#btn-new-milestone').count(),0);

  // shouldArchiveProject
  await go('/PC-Archive');
  await confirmAction('archive',true);
  url('/PC-Archive');
  await flash('diarsipkan');
  await badge('Diarsipkan');
  await actions(false);

  // shouldReactivateProject
  await go('/PC-Reactivate');
  await badge('Selesai');
  await p.click('form[action$="/reactivate"] button');
  url('/PC-Reactivate');
  await flash('diaktifkan kembali');
  await badge('Aktif');
  await actions(true);
} finally {
  await browser.close();
}
