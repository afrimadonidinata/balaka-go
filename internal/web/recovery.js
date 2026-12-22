(() => {
  const button = document.querySelector('#download-recovery-codes');
  button.addEventListener('click', () => {
    const codes = document.querySelectorAll('[data-testid="mfa-recovery-codes"] code');
    const text = Array.from(codes, code => code.textContent).join('\n') + '\n';
    const file = new Blob([text], {type: 'text/plain;charset=utf-8'});
    const link = document.createElement('a');
    link.download = 'balaka-kode-pemulihan.txt';
    link.href = URL.createObjectURL(file);
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  });
  button.hidden = false;
})();
