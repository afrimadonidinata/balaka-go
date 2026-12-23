import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const [base, mode] = process.argv.slice(2);
const browser = await chromium.launch();
const page = await browser.newPage({timezoneId:'Asia/Jakarta', locale:'id-ID'});
page.setDefaultTimeout(6000);
const visible = async selector => page.locator(selector).waitFor({state:'visible'});

async function controller() {
  const root = base+'/journals';
  await page.goto(root);
  assert.equal(page.url(),root);
  for (const id of ['page-title','start-date','end-date','account-filter']) await visible('#'+id);
  const now = new Date();
  const previous = new Date(now);
  previous.setUTCDate(1);
  previous.setUTCMonth(now.getUTCMonth()-1);
  previous.setUTCDate(Math.min(now.getUTCDate(),new Date(Date.UTC(now.getUTCFullYear(),now.getUTCMonth(),0)).getUTCDate()));
  const start = previous.toISOString().slice(0,10), end = now.toISOString().slice(0,10);
  await page.goto(root+'?startDate='+start+'&endDate='+end);
  await visible('#page-title');
  assert.equal(await page.inputValue('#start-date'), start);
  assert.equal(await page.inputValue('#end-date'), end);
  const url = root+'/api?startDate=2024-01-01&endDate=2024-01-15&size=';
  const result = await page.request.get(url+'500');
  assert.equal(result.status(),200);
  const {content,size} = await result.json();
  assert.equal(size,500);
  assert.deepEqual(content.map(j=>[j.journalNumber,j.debitAmount,j.creditAmount]),[
    ['JRN-SVC-001-D',500000000,0],['JRN-SVC-001-C',0,500000000],
    ['JRN-SVC-002-D',196200000,0],['JRN-SVC-002-C',0,196200000],
    ['JRN-SVC-003-D',3330000,0],['JRN-SVC-003-C',0,3330000],
  ]);
  assert.equal((await page.request.get(url+'501')).status(),400);
}

const form = base+'/transactions/journal-entry/new';
const rows = page.locator('.journal-line');
async function line(index,code,debit,credit) {
  const row = rows.nth(index);
  const option = row.locator('option').filter({hasText:code+' - '});
  await row.locator('select').selectOption(await option.getAttribute('value'));
  if (debit) await row.locator('[name=debit]').fill(debit);
  if (credit) await row.locator('[name=credit]').fill(credit);
}
async function header(day,description,category) {
  await page.fill('#transactionDate','2095-01-'+day);
  await page.fill('#description',description);
  await page.selectOption('#category',category);
}
async function refuse(message) {
  await page.click('#btn-save-draft');
  assert.equal(await page.innerText('#manual-journal [role=alert]'),message);
  assert.equal(page.url(),form);
}
async function save(post=false) {
  await page.click(post?'#btn-save-post':'#btn-save-draft');
  await page.waitForURL(/\/transactions\/[0-9a-f-]{36}$/);
  await page.getByTestId(post?'status-posted':'status-draft').waitFor();
}
async function manual() {
  await page.goto(base+'/transactions');
  await page.getByTestId('btn-journal-entry').click();
  await page.waitForURL(form);
  assert.equal(await page.innerText('#page-title'),'Jurnal Manual');
  assert.equal(await page.inputValue('#transactionDate'),await page.evaluate(()=>new Date().toLocaleDateString('sv-SE')));
  for (const name of ['description','category']) assert.equal(await page.inputValue('#'+name),'');
  assert.equal(await rows.count(),2);
  for (const side of ['debit','credit']) assert.equal(await page.innerText('#total-'+side),'0');
  await page.clock.setFixedTime(new Date('2026-01-14T17:30:00Z'));
  await page.goto(form);
  assert.equal(await page.inputValue('#transactionDate'),'2026-01-15');
  await refuse('Deskripsi wajib diisi');
  await page.fill('#description','Validasi');
  await refuse('Baris 1: pilih akun');
  await line(0,'5.1.07');
  await line(1,'1.1.02');
  await refuse('Baris 1: isi debit atau kredit');
  await header('10','Tidak seimbang','');
  await line(0,'5.1.07','100000');
  await line(1,'1.1.02','','50000');
  assert.equal(await page.innerText('#difference'),'Selisih: 50.000');
  await refuse('Jurnal tidak seimbang. Total debit harus sama dengan total kredit.');
  await header('15','Penyesuaian listrik','ADJUSTING');
  await line(0,'5.1.07','500000');
  await line(1,'1.1.02','','500000');
  for (const side of ['debit','credit']) assert.equal(await page.innerText('#total-'+side),'500.000');
  await save();
  await page.goto(form);
  await header('31','Penutup pendapatan','CLOSING');
  await line(0,'4.1.01','750000');
  await line(1,'3.2.02','','750000');
  assert.ok(await page.isHidden('#difference'));
  await save(true);
  await page.goto(form);
  assert.ok(await page.getByTestId('remove-line-0').isHidden());
  await page.click('#add-line');
  await page.click('#add-line');
  assert.equal(await rows.count(),4);
  await page.getByTestId('remove-line-3').click();
  assert.equal(await rows.count(),3);
  await header('20','Tiga baris','CORRECTION');
  await line(0,'5.1.07','300000');
  await line(1,'5.1.05','200000');
  await line(2,'1.1.02','','500000');
  await save();
}
try {
  await page.goto(base+'/login');
  await page.fill('#username','wizard');
  await page.fill('#password','wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base+'/dashboard');
  if (mode==='controller') await controller();
  else await manual();
} finally {
  await browser.close();
}
