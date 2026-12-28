import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
const page=await browser.newPage();
page.setDefaultTimeout(5000);
const money=n=>'Rp '+n.toLocaleString('en-US');
const test=id=>page.getByTestId(id);
async function row(code,name,values){
 const cells=test('aging-row-'+code).locator('td');
 assert.deepEqual(await cells.first().locator('div').allInnerTexts(),[name,code]);
 assert.deepEqual((await cells.allInnerTexts()).slice(1),values.map(money));
}
async function totals(values){
 for(const locator of [test('aging-summary').locator('p.font-mono'),test('aging-table').locator('tfoot td:not(:first-child)')]){
  assert.deepEqual(await locator.allInnerTexts(),values.map(money));
 }
}
try{
 await page.goto(base+'/login');
 await page.fill('#username','wizard');
 await page.fill('#password','wizardpass123');
 await page.click('#btn-login');
 await page.waitForURL(base+'/dashboard');
 for(const [kind,title] of [['receivables','Umur Piutang'],['payables','Umur Hutang']]){
  await page.goto(base+'/dashboard');
  await page.click('#nav-group-laporan');
  await page.click('#nav-aging-'+kind);
  const url=base+'/reports/aging/'+kind;
  assert.equal(page.url(),url);
  assert.equal(await page.innerText('#page-title'),title);
  const today=new Date();
  assert.equal(await page.inputValue('#asOfDate'),today.toISOString().slice(0,10));
  if(process.argv[3]==="history"){
   const date="?asOfDate=2025-01-31";
   await page.goto(url+date);
   await totals([0,0,600000,0,0,600000]);
   assert.deepEqual(await page.locator("#aging-items tbody td").allInnerTexts(),["HIST","DEC","2024-12-20","2024-12-31","1000000.00","600000.00"]);
   const csv=await page.request.get(base+await page.getByText("Unduh CSV").getAttribute("href"));
   assert.equal(csv.status(),200);
   assert.match(await csv.text(),/HIST,Historical,DEC,2024-12-20,2024-12-31,31,1000000.00,600000.00/);
   await page.getByText("Versi cetak").click();
   await page.waitForURL(url+"/print"+date);
   await totals([0,0,600000,0,0,600000]);
   continue;
  }
  const heading=test('aging-'+kind).locator('h2 + p');
  assert.equal(await heading.innerText(),'Per tanggal '+today.toLocaleDateString('id-ID',{dateStyle:'long'}));
  assert.equal((await page.request.get(url+'?asOfDate=2088-02-31')).status(),400);
  await page.goto(url+'?asOfDate=2088-06-30');
  await page.setViewportSize({width:375,height:812});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),page.url());
  await page.setViewportSize({width:1280,height:720});
  assert.equal(await page.inputValue('#asOfDate'),'2088-06-30');
  assert.equal(await heading.innerText(),'Per tanggal 30 Juni 2088');
  if(kind==='payables'){
   const vendor=[1110000,1500000,2500000,0,3000000,8110000];
   await row('AP','Vendor Umur',vendor);
   await totals(vendor);
   continue;
  }
  await row('AR','Klien Umur',[1110000,1500000,3000000,4000000,5000000,14610000]);
  assert.equal(await test('aging-row-AL').count(),0);
  await row('AB','Klien Batas',[100000,200000,700000,1100000,700000,2800000]);
  await row('AG','Klien Geser',[1000000,2000000,0,4000000,0,7000000]);
  await totals([2210000,3700000,3700000,9100000,5700000,24410000]);
  await page.fill('#asOfDate','2088-07-30');
  await page.click('#btn-generate');
  await page.waitForURL(url+'?asOfDate=2088-07-30');
  assert.equal(await page.inputValue('#asOfDate'),'2088-07-30');
  await row('AG','Klien Geser',[0,1000000,2000000,0,4000000,7000000]);
  await totals([0,2210000,3700000,3700000,14800000,24410000]);
 }
}finally{await browser.close()}
