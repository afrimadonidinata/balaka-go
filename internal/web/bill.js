const lines=document.querySelector('#lines');
function picker(root,name,key,options,testid){
 const input=root.querySelector('[name="'+name+'"]');
 const id=root.querySelector('[name="'+key+'"]');
 const results=root.querySelector('.results');
 input.addEventListener('input',()=>{
  id.value='';
  results.replaceChildren();
  const q=input.value.trim().toLowerCase();
  if(!q)return;
  for(const option of [...document.querySelector(options).options].filter(o=>o.text.toLowerCase().includes(q)).slice(0,20)){
   const b=document.createElement('button');
   b.type='button';
   b.dataset.testid=testid;
   b.textContent=option.text;
   b.onclick=()=>{input.value=option.text;id.value=option.value;results.replaceChildren()};
   results.append(b);
  }
 });
}
function totals(){
 let subtotal=0,tax=0;
 for(const row of lines.children){
  const value=name=>Number(row.querySelector('[name='+name+']').value);
  const cents=Math.round(value('quantity')*value('price')*100);
  subtotal+=cents;
  tax+=Math.round(cents*value('rate')/100);
 }
 for(const [id,value] of Object.entries({subtotal,tax,total:subtotal+tax}))
  document.getElementById(id).value='Rp '+(value/100).toLocaleString('id-ID');
}
function bind(row){
 picker(row,'accountLabel','account','#accounts','line-account-picker-result');
 row.querySelector('[title=Hapus]').onclick=()=>{row.remove();totals()};
}
picker(document.querySelector('#bill-form'),'vendorLabel','vendor.id','#vendors','vendor-picker-result');
for(const row of lines.children)bind(row);
lines.oninput=totals;
document.querySelector('#add-line').onclick=()=>{
 lines.append(document.querySelector('#blank').content.cloneNode(true));
 bind(lines.lastElementChild);
 totals();
};
totals();
