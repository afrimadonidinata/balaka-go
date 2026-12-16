import {mkdir,readFile,stat} from 'node:fs/promises';
import assert from 'node:assert/strict';

async function preview(page,name) {
  const dir=new URL('../artifacts/previews/',import.meta.url);
  await mkdir(dir,{recursive:true});
  const pdf=new URL(name+'.pdf',dir);
  const png=new URL(name+'.png',dir);
  await page.pdf({path:pdf.pathname,format:'A4',printBackground:true});
  await page.screenshot({path:png.pathname,fullPage:true});
  assert.ok((await stat(pdf)).size>0 && (await stat(png)).size>0);
  assert.equal((await readFile(pdf)).subarray(0,4).toString(),'%PDF');
}

export async function verifyManual(page,base) {
  const manual=await readFile(new URL('../docs/manual.md',import.meta.url),'utf8');
  const sections=manual.split(/^## /m).slice(1);
  assert.equal(sections.length,4);
  assert.equal(new Set(sections.map(s=>s.split('\n')[0])).size,sections.length);
  const unique=new Set();
  for (const section of sections) {
    const links=[...section.matchAll(/^- \[([^\]]+)\]\((\/[^)]+)\)/gm)];
    assert.ok(links.length,section);
    for(const [,title,path] of links) {
      assert.ok(!unique.has(path),path);
      unique.add(path);
      const response=await page.goto(base+path);
      if(path.endsWith("-calculator"))await preview(page,path.slice(1));
      assert.equal(response.status(),200,path);
      assert.equal(page.url(),base+path);
      assert.equal((await page.locator('h1').first().innerText()).trim(),title,path);
      assert.equal(response.headers()['x-content-type-options'],'nosniff');
      assert.match(response.headers()['content-security-policy'],/frame-ancestors 'none'/);
      assert.match(response.headers()['cache-control'],/no-store/);
    }
  }
  assert.equal(unique.size,24);
  for (const report of ['income-statement','balance-sheet','trial-balance']) {
    const response=await page.goto(base+'/reports/'+report+'/print?startDate=2026-01-01&endDate=2026-12-31');
    assert.equal(response.status(),200);
    assert.ok(await page.locator('table tbody tr').count()>0);
    await preview(page,report);
  }
  await page.goto(base+'/invoices');
  await page.getByText('Cetak faktur',{exact:true}).first().click();
  await page.waitForURL('**/invoices/print?*');
  assert.match(await page.innerText('main'),/INV-1/);
  assert.equal(await page.innerText("#terbilang"),"Terbilang: Sebelas juta seratus ribu rupiah");
  assert.equal(await page.locator('tfoot td').last().innerText(),'Rp 11,100,000');
  await preview(page,'invoice');
}

export async function verifyValidation(page,base) {
  const invalid=async(path,fields)=>{
    await page.goto(base+'/'+path);
    const form=page.locator('form#new');
    const data=await form.evaluate(el=>Object.fromEntries(new FormData(el)));
    for(const field of await form.locator('select[required]').all()){
      const first=await field.locator('option').nth(1).getAttribute('value');
      data[await field.getAttribute('name')]=first;
    }
    const url=base+'/'+path+'/new';
    const body={...data,date:'2026-02-10',due:'2026-02-11',code:'INVALID24',number:'INVALID24',amount:'100',rate:'11',residual:'0',description:'INVALID24',name:'INVALID24',...fields};
    assert.equal((await page.request.post(url,{form:{...body,_csrf:''}})).status(),403);
    assert.equal((await page.request.post(url,{form:body})).status(),400,path);
    await page.reload();
    assert.doesNotMatch(await page.innerText('#records'),/INVALID24/);
  };
  await invalid('employees',{email:'invalid-email',ptkp:'TK_0'});
  await invalid('projects',{code:'   '});
  await invalid('invoices',{amount:'-1'});
  await invalid('fixed-assets',{name:'  '});
  await invalid('fixed-assets',{amount:'0'});
}
