const calculator = document.querySelector('#calculator');
const salary = calculator.querySelector('#salary');
const selection = calculator.querySelector('select');
const preview = calculator.querySelector('#salary-preview');
const hint = preview.textContent;
const amount = calculator.querySelector('output');
const original = selection.querySelector('option[selected]')?.value;

function updateCalculator() {
  calculator.querySelector("#calc-selection").textContent = selection.selectedOptions[0].text;
  preview.textContent = salary.value && salary.validity.valid
    ? 'Rp ' + BigInt(salary.value).toLocaleString('id-ID')
    : hint;
  if (!amount) return;
  const changed = salary.value !== salary.defaultValue || selection.value !== original;
  amount.hidden = changed;
  calculator.querySelector('dl').hidden = changed;
  calculator.querySelector('#calc-details').hidden = changed;
  calculator.querySelector('#calc-changed').hidden = !changed;
}

calculator.addEventListener('input', updateCalculator);
window.addEventListener('pageshow', updateCalculator);
