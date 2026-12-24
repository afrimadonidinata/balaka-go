const editor = document.querySelector('#user-editor');
const {confirmPassword} = editor.elements;
const password = editor.elements.newPassword || editor.elements.password;
const warning = document.querySelector('#password-error');

for (const button of editor.querySelectorAll('.user-secret button')) {
  const field = document.getElementById(button.getAttribute('aria-controls'));
  const label = button.getAttribute('aria-label');
  button.hidden = false;
  button.onclick = () => {
    const show = field.type === 'password';
    field.type = show ? 'text' : 'password';
    button.setAttribute('aria-label', show ? label.replace('Tampilkan', 'Sembunyikan') : label);
  };
}

function checkPasswords() {
  const mismatch = confirmPassword.value !== '' && password.value !== confirmPassword.value;
  confirmPassword.setCustomValidity(mismatch ? warning.textContent : '');
  warning.hidden = !mismatch;
}
password.addEventListener('input', checkPasswords);
confirmPassword.addEventListener('input', checkPasswords);
editor.addEventListener('submit', event => {
  checkPasswords();
  if (!confirmPassword.reportValidity()) event.preventDefault();
});
