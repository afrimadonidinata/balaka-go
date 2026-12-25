import assert from 'node:assert/strict';

export async function verifyCalculators(p,base){
 const money=n=>'Rp '+n.toLocaleString('id-ID');
 const result=key=>p.getByTestId(key).innerText();
 const rates=['0.24','0.54','0.89','1.27','1.74'];
 const risks=['Sangat Rendah (IT, Jasa)','Rendah (Retail, Perdagangan)','Sedang (Manufaktur Ringan)','Tinggi (Konstruksi)','Sangat Tinggi (Pertambangan)']
   .map((label,i)=>[String(i+1),`Kelas ${i+1} - Risiko ${label} - ${rates[i]}%`]);
 const statuses=['TK','K','K_I'].flatMap((prefix,i)=>['tanpa','1','2','3'].map((count,n)=>[
   prefix+'_'+n,prefix.replace('_','/')+'/'+n+' - '+['Tidak Kawin','Kawin','Kawin penghasilan istri digabung'][i]+' '+count+' tanggungan'
 ]));
 async function form(name,title,field,options,total,bad){
  const url=base+'/'+name+'-calculator';
  await p.goto(url);
  assert.ok((await p.title()).startsWith(title));
  assert.equal(await p.innerText('#page-title'),title);
  assert.equal(await p.inputValue('#salary'),'');
  assert.equal(await p.inputValue('#'+field),options[0][0]);
  assert.deepEqual(await p.locator('#'+field+' option').evaluateAll(os=>os.map(o=>[o.value,o.textContent])),options);
  assert.equal(await p.innerText('#btn-calculate'),'Hitung');
  assert.equal(await p.getByTestId(total).count(),0);
  const csrf=await p.getAttribute('meta[name="_csrf"]','content');
  for(const [salary,value,status] of [['10000000',bad,400],['1e99',options[0][0],400],['10',options[0][0],403]]){
   const response=await p.request.post(url+'/calculate',{headers:{'X-CSRF-TOKEN':status===403?'invalid':csrf},form:{salary,[field]:value}});
   assert.equal(response.status(),status);
   assert.ok(!(await response.text()).includes('data-testid="'+total+'"'));
  }
  return async (salary,value)=>{
   await p.goto(url);
   await p.fill('#salary',String(salary));
   await p.selectOption('#'+field,value);
   await p.click('#btn-calculate');
   await p.waitForURL(url+'/calculate');
   assert.equal(await p.inputValue('#salary'),String(salary));
   assert.equal(await p.inputValue('#'+field),value);
  };
 }
 async function responsive(name,total){
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  assert.ok(await p.getByTestId(total).isVisible());
  const selector=p.locator('#calculator select');
  const selected=await selector.inputValue();
  await selector.selectOption({index:1});
  assert.ok(await p.isVisible('#calc-changed'));
  assert.equal(await p.innerText('#calc-selection'),await selector.locator('option:checked').textContent());
  await selector.selectOption(selected);
  assert.ok(await p.getByTestId(total).isVisible());
  await p.fill('#salary','12345678');
  assert.equal(await p.innerText('#salary-preview'),'Rp 12.345.678');
  assert.ok(await p.isVisible('#calc-changed'));
  assert.ok(await p.getByTestId(total).isHidden());
  await p.click('#calc-reset');
  assert.equal(await p.inputValue('#salary'),'');
  await p.click('#switch-calculator');
  assert.equal(p.url(),base+'/'+(name==='bpjs'?'pph21':'bpjs')+'-calculator');
  await p.setViewportSize({width:1280,height:800});
 }
 const bp=await form('bpjs','Kalkulator BPJS','riskClass',risks,'grand-total','6');
 const keys=['kesehatan-company','kesehatan-employee','jkk','jkm','jht-company','jht-employee','jp-company','jp-employee','total-company','total-employee','grand-total'];
 const jp='BPJS JP: Gaji melebihi batas Rp 11.086.300, iuran dihitung dari batas maksimal.';
 const health='BPJS Kesehatan: Gaji melebihi batas Rp 12.000.000, iuran dihitung dari batas maksimal.';
 const rate=()=>p.locator('tbody tr').filter({hasText:'BPJS JKK'}).locator('td').nth(1).innerText();
 for(const [salary,risk,values,notes] of [
  [10000000,'1',[400000,100000,24000,30000,370000,200000,200000,100000,1024000,400000,1424000],[]],
  [11500000,'2',[460000,115000,62100,34500,425500,230000,221726,110863,1203826,455863,1659689],[jp]],
  [15000000,'3',[480000,120000,133500,45000,555000,300000,221726,110863,1435226,530863,1966089],[health,jp]],
  [5555555,'4',[222222,55556,70556,16667,205556,111111,111111,55556,626112,222223,848335],[]]
 ]){
  await bp(salary,risk);
  assert.equal(await rate(),rates[risk-1]+'%');
  assert.deepEqual(await Promise.all(keys.map(result)),values.map(money));
  assert.deepEqual((await p.locator('tfoot td').allInnerTexts()).slice(1),values.slice(8,10).map(money));
  assert.equal(await p.innerText('#jp-ceiling-info'),'Batas Upah BPJS JP: Rp 11.086.300/bulan, berlaku sejak 2026-03');
  assert.deepEqual(await p.locator("p:text-is('Catatan Batas Upah:') + ul li").allInnerTexts(),notes);
  if(notes.length===2)await responsive('bpjs','grand-total');
  if(!notes.length)assert.equal(await p.getByText('Catatan Batas Upah').count(),0);
 }
 for(const [i,jkk] of [24000,54000,89000,127000,174000].entries()){
  await bp(10000000,String(i+1));
  assert.equal(await rate(),rates[i]+'%');
  assert.deepEqual(await Promise.all(['jkk','jkm','total-company','total-employee'].map(result)),[jkk,30000,1000000+jkk,400000].map(money));
 }
 const tax=await form('pph21','Kalkulator PPh 21 — Metode TER','ptkpStatus',statuses,'monthly-pph21','K_9');
 async function check(gross,status,category,percent,amount){
  await tax(gross,status);
  assert.deepEqual(await Promise.all(['gross-income','ter-category','ter-rate','monthly-pph21'].map(result)),[money(gross),category,percent,money(amount)]);
  assert.deepEqual(await p.locator('tbody td:nth-child(2),tfoot td:nth-child(2)').allInnerTexts(),[money(gross),'Kategori '+category,percent,money(amount)]);
  assert.equal(await p.innerText('tbody tr:nth-child(2) td div:nth-child(2)'),statuses.find(([k])=>k===status)[1]);
 }
 await check(10000000,'TK_0','A','2.00%',200000);
 await responsive('pph21','monthly-pph21');
 await check(11253000,'K_2','B','2.50%',281325);
 for(const k of ['TK_0','TK_1','K_0'])await check(9000000,k,'A','1.75%',157500);
 for(const k of ['TK_2','TK_3','K_1','K_2'])await check(9000000,k,'B','1.00%',90000);
 for(const k of ['K_3','K_I_0','K_I_1','K_I_2','K_I_3'])await check(9000000,k,'C','1.25%',112500);
 for(const [status,category,max,amount] of [['TK_0','A',5400000,13500],['K_1','B',6200000,15500],['K_3','C',6600000,16500]]){
  await check(max,status,category,'0.00%',0);
  await check(max+1,status,category,'0.25%',amount);
 }
}
