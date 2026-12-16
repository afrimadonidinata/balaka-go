const select=document.querySelector('#client-filter');
const input=document.querySelector('#client-picker-input');
const results=document.querySelector('#client-results');
const options=Array.from(select.options).slice(1);
select.hidden=true;
input.hidden=false;
input.value=select.value ? select.selectedOptions[0].text : '';
input.addEventListener('input',()=>{
 select.value='';
 results.replaceChildren();
 const query=input.value.trim().toLowerCase();
 if(!query)return;
 for(const option of options.filter(o=>o.text.toLowerCase().includes(query)).slice(0,20)){
  const button=document.createElement('button');
  button.type='button';
  button.dataset.testid='client-picker-result';
  button.textContent=option.text;
  button.onclick=()=>{
   select.value=option.value;
   input.value=option.text;
   results.replaceChildren();
  };
  results.append(button);
 }
});
input.form.addEventListener('submit',event=>{
 if(input.value && !select.value){
  event.preventDefault();
  input.focus();
  input.setCustomValidity('Pilih pelanggan dari hasil pencarian.');
  input.reportValidity();
  input.setCustomValidity('');
 }
});
