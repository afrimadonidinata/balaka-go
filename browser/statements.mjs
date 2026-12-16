import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const client='/statements/client/SC';
const vendor='/statements/vendor/SV';
const feb='?dateFrom=2089-02-01&dateTo=2089-02-28';
const money=n=>'Rp '+n.toLocaleString('en-US');
const boundary=(date,label,n)=>[date,'Saldo '+label,'-','-',money(n)];
const clientRows=[
 boundary('01 Feb 2089','Awal',3000000),
 ['05 Feb 2089','Invoice','I-FEB','Invoice I-FEB',money(8880000),'-',money(11880000)],
 ['10 Feb 2089','Invoice','I-SAME','Invoice I-SAME',money(2000000),'-',money(13880000)],
 ['10 Feb 2089','Pembayaran','TRF-FEB-1','Pembayaran I-FEB','-',money(3000000),money(10880000)],
 ['20 Feb 2089','Pembayaran','TRF-FEB-2','Pembayaran I-JAN','-',money(1000000),money(9880000)],
 boundary('28 Feb 2089','Akhir',9880000)
];
const vendorRows=[
 boundary('01 Feb 2089','Awal',2500000),
 ['12 Feb 2089','Tagihan','B-FEB','Tagihan B-FEB',money(2220000),'-',money(4720000)],
 ['20 Feb 2089','Pembayaran','TRF-V-FEB','Pembayaran B-FEB','-',money(2220000),money(2500000)],
 boundary('28 Feb 2089','Akhir',2500000)
];
async function rows(expected){
 assert.deepEqual(await p.locator('tbody tr').evaluateAll(rs=>rs.map(r=>Array.from(r.cells,c=>c.innerText))),expected);
}
async function go(path){
 assert.equal((await p.goto(base+path)).status(),200,path);
}
try{
 await go('/login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 for(const [path,kind,title,name,doc,print,expected] of [
  [client,'client','Klien','Klien Laporan','Invoice','Piutang',clientRows],
  [vendor,'vendor','Vendor','Vendor Laporan','Tagihan','Hutang',vendorRows]
 ]){
  const code=path.split('/').pop();
  await go('/'+kind+'s');
  assert.equal(await p.locator('a[href="'+path+'"]').count(),1);
  await go(path+feb);
  assert.equal(await p.innerText('#page-title'),'Laporan '+title);
  const section=p.getByTestId(kind+'-statement');
  assert.equal(await section.locator('h2').innerText(),name);
  assert.equal(await section.locator('nav a').getAttribute('href'),'/'+kind+'s/'+code);
  assert.equal(await p.innerText(".period"),"Periode: 01 Feb 2089 - 28 Feb 2089");
  assert.equal((await p.request.get(base+"/"+kind+"s/"+code)).status(),200);
  assert.equal(await p.inputValue('#dateFrom'),'2089-02-01');
  assert.equal(await p.inputValue('#dateTo'),'2089-02-28');
  assert.equal(await p.getByTestId('no-data').count(),0);
  await rows(expected);
  const link=p.getByText('Cetak',{exact:true});
  assert.equal(await link.getAttribute('href'),path+'/print'+feb);
  await link.click();
  await p.waitForURL(base+path+'/print'+feb);
  assert.equal(await p.innerText('h1'),'Laporan '+print+' — '+name);
  assert.equal(await p.innerText('.header p.mono'),code);
  assert.equal(await p.innerText('.period'),'Periode: 01 Feb 2089 - 28 Feb 2089');
  assert.equal(await p.locator('thead th').nth(4).innerText(),doc);
  await rows(expected);
  assert.ok((await p.pdf({format:'A4'})).length>0);
 }
 await go(client+feb);
 await p.fill('#dateFrom','2089-01-01');
 await p.fill('#dateTo','2089-01-31');
 await p.click('button:text-is("Tampilkan")');
 await p.waitForURL(base+client+'?dateFrom=2089-01-01&dateTo=2089-01-31');
 await rows([
  boundary('01 Jan 2089','Awal',0),
  ['10 Jan 2089','Invoice','I-JAN','Invoice I-JAN',money(5000000),'-',money(5000000)],
  ['20 Jan 2089','Pembayaran','TRF-JAN','Pembayaran I-JAN','-',money(2000000),money(3000000)],
  boundary('31 Jan 2089','Akhir',3000000)
 ]);
 await go(client+'?dateFrom=2089-03-01&dateTo=2089-03-31');
 await rows([boundary('01 Mar 2089','Awal',9880000),
  ['05 Mar 2089','Invoice','I-MAR','Invoice I-MAR',money(500000),'-',money(10380000)],
  boundary('31 Mar 2089','Akhir',10380000)]);
 await go(client+'?dateFrom=2090-01-01&dateTo=2090-01-31');
 await rows([boundary('01 Jan 2090','Awal',10380000),['Tidak ada transaksi pada periode ini'],boundary('31 Jan 2090','Akhir',10380000)]);
 await go('/statements/client/SD');
 const today=new Date().toISOString().slice(0,10);
 assert.equal(await p.inputValue('#dateFrom'),today.slice(0,8)+'01');
 assert.equal(await p.inputValue('#dateTo'),today);
 assert.equal(await p.getByTestId('no-data').count(),1);
 assert.equal((await p.request.get(base+'/statements/client/unknown')).status(),404);
}finally{await browser.close()}
