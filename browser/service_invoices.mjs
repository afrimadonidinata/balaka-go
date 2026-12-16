import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
const p=await browser.newPage();
p.setDefaultTimeout(5000);
const date=days=>{
 const d=new Date();
 d.setUTCDate(d.getUTCDate()+days);
 return d.toISOString().slice(0,10);
};
const url=num=>base+'/invoices/'+num;
const go=async num=>assert.equal((await p.goto(url(num))).status(),200,num);
const test=id=>p.getByTestId(id);
const detail=test('invoice-detail');
const status=async expected=>assert.equal(await test('invoice-status').innerText(),expected);
const flash=async text=>assert.equal(await test('flash-success').innerText(),text);
const input=async (key,value)=>assert.equal(await p.inputValue('#'+key),value,key);
async function select(code){
 await p.fill('#clientLabel',code);
 const result=test('client-picker-result').filter({hasText:code+' - '});
 assert.equal(await result.count(),1);
 await result.click();
 assert.ok(await p.inputValue('[name="client.id"]'));
}
async function start(num,client='PR',amount='2500000'){
 await go('new');
 await p.fill('#invoiceNumber',num);
 if(client)await select(client);
 await p.fill('#invoiceDate',date(0));
 await p.fill('#dueDate',date(30));
 if(amount)await p.fill('#amount',amount);
}
async function create(num){
 await p.click('#btn-simpan');
 assert.equal(p.url(),url(num));
 await flash('Invoice berhasil dibuat');
 assert.equal(await detail.locator('h2').innerText(),num);
}
async function invalid(text){
 await p.click('#btn-simpan');
 assert.equal(p.url(),url('new'));
 assert.equal(await p.innerText('form li'),text);
}
async function add(desc,qty){
 await p.click('#add-item');
 for(const [k,v] of Object.entries({Description:desc,Quantity:qty,UnitPrice:'2000000',TaxRate:'11'}))
  await p.fill('#inv-line'+k+'-0',v);
 assert.ok(await p.isHidden('#amount'));
}
try{
 await p.goto(base+'/login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 await go('new');
 assert.equal(await p.innerText('#page-title'),'Invoice Baru');
 for(const key of ['invoiceNumber','clientLabel','project'])await input(key,'');
 assert.equal(await p.getAttribute('#invoiceNumber','placeholder'),'Auto-generated jika kosong');
 const project=p.locator('#project option').filter({hasText:'PRJ-2024-003 - Digital Transformation Roadmap'});
 assert.equal(await project.count(),1);
 const projectID=await project.getAttribute('value');
 for(const id of ['invoiceDate','dueDate','amount','notes','btn-simpan'])assert.ok(await p.isVisible('#'+id));
 await start('INV-MAN-47','SVC-MAN','5000000');
 await p.fill('#notes','Catatan invoice manual');
 await create('INV-MAN-47');
 assert.match(await detail.innerText(),/Klien Manual/);
 assert.match(await detail.innerText(),/Catatan invoice manual/);
 await start('','SVC-AUTO','7500000');
 await p.click('#btn-simpan');
 await flash('Invoice berhasil dibuat');
 const auto=await detail.locator('h2').innerText();
 assert.match(auto,new RegExp('^INV-'+date(0).slice(0,7).replace('-','')+'-[0-9]{4}$'));
 assert.equal(p.url(),url(auto));
 await start('INV-LINE-47','PR','');
 await p.fill('#dueDate',date(14));
 await add('Konsultasi arsitektur','3');
 await create('INV-LINE-47');
 assert.deepEqual(await detail.locator('tbody td').allInnerTexts(),['Konsultasi arsitektur','3.00','Rp 2,000,000','11.00%','Rp 6,000,000']);
 assert.match(await detail.innerText(),/Rp 6,660,000/);
 // A bad product must not erase the original line during an edit.
 await go('INV-LINE-47/edit');
 await input('inv-lineQuantity-0','3.00');
 const editData=await p.locator('form#new').evaluate(f=>Object.fromEntries(new FormData(f)));
 const failed=await p.request.post(url('INV-LINE-47'),{form:{...editData,product:'00000000-0000-0000-0000-000000000047',quantity:'5'}});
 assert.match(await failed.text(),/Periksa klien, proyek, dan produk/);
 await go('INV-LINE-47/edit');
 await input('inv-lineQuantity-0','3.00');
 await p.click('#add-item');
 await p.fill('#inv-lineDescription-1','Tambahan');
 await p.fill('#inv-lineUnitPrice-1','100000');
 await p.click('#btn-simpan');
 await flash('Invoice berhasil diperbarui');
 assert.equal(await detail.locator('tbody tr').count(),2);
 assert.match(await detail.innerText(),/Rp 6,760,000/);
 await go('INV-LINE-47/edit');
 await p.locator('.remove').last().click();
 await p.click('#btn-simpan');
 await flash('Invoice berhasil diperbarui');
 await start('INV-MAN-47','SVC-MAN','1000000');
 await invalid('Invoice number already exists: INV-MAN-47');
 await start('','','1000000');
 await p.fill('#clientLabel','SVC-MAN');
 await p.click('#invoiceDate');
 await p.fill('#notes','missing-client-47');
 await invalid('Klien wajib diisi');
 await start('','SVC-NONE','');
 await invalid('Jumlah wajib diisi');
 await start('INV-PROJ-47');
 const clientID=await p.inputValue('[name="client.id"]');
 await go('new?clientId='+clientID+'&projectId='+projectID);
 async function selected(){
  await input('clientLabel','PR - Workshop');
  assert.equal(await p.inputValue('input[type=hidden][name="client.id"]'),clientID);
  await input('project',projectID);
 }
 await selected();
 await p.fill('#invoiceNumber','INV-PROJ-47');
 await p.fill('#amount','2500000');
 await p.fill('#notes','Catatan proyek');
 await create('INV-PROJ-47');
 await go('INV-PROJ-47/edit');
 assert.equal(await p.innerText('#page-title'),'Edit Invoice');
 assert.equal(await p.locator('form[action="/invoices/INV-PROJ-47"]').count(),1);
 await selected();
 for(const [key,val] of Object.entries({invoiceNumber:'INV-PROJ-47',invoiceDate:date(0),dueDate:date(30),amount:'2500000.00',notes:'Catatan proyek'}))await input(key,val);
 await start('INV-EDIT-47');
 await create('INV-EDIT-47');
 await go('INV-EDIT-47/edit');
 await p.fill('#amount','3250000');
 await p.fill('#dueDate',date(45));
 await p.fill('#notes','Catatan diperbarui');
 await p.click('#btn-simpan');
 assert.equal(p.url(),url('INV-EDIT-47'));
 await flash('Invoice berhasil diperbarui');
 for(const text of ['Catatan diperbarui','Rp 3,250,000'])assert.ok((await detail.innerText()).includes(text));
 await go('INV-PROJ-47');
 assert.equal(await p.innerText('#page-title'),'Detail Invoice');
 await status('Draf');
 assert.equal(await detail.locator('h2').innerText(),'INV-PROJ-47');
 for(const [href,label] of Object.entries({'/clients/PR':'Workshop','/projects/PRJ-2024-003':'Digital Transformation Roadmap','/invoices/INV-PROJ-47/print':'Cetak','/invoices/INV-PROJ-47/edit':'Edit'}))
  assert.equal(await detail.locator('a[href="'+href+'"]').innerText(),label);
 for(const text of ['Catatan proyek','Rp 2,500,000'])assert.ok((await detail.innerText()).includes(text));
 for(const action of ['send','cancel','delete'])assert.equal(await p.getAttribute('#form-'+action,'action'),'/invoices/INV-PROJ-47/'+action);
 assert.equal(await detail.locator('a[href$="/pay"]').count(),0);
 assert.equal(await test('payment-form-section').count(),0);
 await start('INV-SND-47','PR','');
 await add('Implementasi modul','2');
 await p.locator('#items select').selectOption({label:'SVC-AR · Jasa Konsultasi'});
 await create('INV-SND-47');
 p.on('dialog',d=>d.accept());
 await p.click('#form-send button');
 assert.equal(p.url(),url('INV-SND-47'));
 await flash('Invoice berhasil dikirim');
 await status('Terkirim');
 assert.equal(await p.locator('#form-send').count(),0);
 assert.ok(await test('payment-form-section').isVisible());
 await start('INV-CAN-47');
 await create('INV-CAN-47');
 await p.click('#form-cancel button');
 assert.equal(p.url(),url('INV-CAN-47'));
 await flash('Invoice dibatalkan');
 await status('Dibatalkan');
 assert.equal(await p.locator('#form-cancel,#form-send').count(),0);
 assert.ok(await p.isVisible('#form-delete'));
 await start('INV-DEL-47');
 await create('INV-DEL-47');
 await p.click('#form-delete button');
 assert.equal(p.url(),base+'/invoices');
 await flash('Invoice berhasil dihapus');
}finally{await browser.close()}
