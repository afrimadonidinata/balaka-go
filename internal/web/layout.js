(() => {
  const sidebar = document.querySelector('#sidebar');
  const open = document.querySelector('#menu-open');
  const close = document.querySelector('#menu-close');
  const backdrop = document.querySelector('#backdrop');
  const mobile = matchMedia('(max-width: 900px)');
  function toggle(visible) {
    sidebar.classList.toggle('expanded', visible);
    open.setAttribute('aria-expanded', String(visible));
    backdrop.hidden = !visible;
    document.querySelector('#content').inert = visible;
    document.querySelector('#topbar').inert = visible;
    if (visible) close.focus();
    else if (mobile.matches) open.focus();
  }
  open.addEventListener('click', () => toggle(true));
  close.addEventListener('click', () => toggle(false));
  backdrop.addEventListener('click', () => toggle(false));
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape' && !backdrop.hidden) toggle(false);
  });
  mobile.addEventListener('change', () => toggle(false));
})();
