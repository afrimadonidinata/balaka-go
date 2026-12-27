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

  const nav = document.querySelector('#sidebar-nav');
  const switcher = document.querySelector('#sidebar-toggle');
  const tip = document.querySelector('#menu-tip');
  const groups = [...nav.querySelectorAll('details')];
  let expandedGroups;
  let compact = false;
  let preference = false;
  try {
    preference = localStorage.getItem('balaka.sidebar') === 'compact';
  } catch { /* Storage may be disabled. */ }

  function updateMode() {
    switcher.hidden = mobile.matches;
    const next = preference && !mobile.matches;
    if (next === compact) return;
    compact = next;
    tip.hidden = true;
    if (compact) expandedGroups = groups.filter(group => group.open);
    for (const group of groups) group.open = !compact && expandedGroups.includes(group);
    document.body.classList.toggle('compact', compact);
    switcher.setAttribute('aria-expanded', String(!compact));
    switcher.setAttribute('aria-label', compact ? 'Perluas sidebar' : 'Ciutkan sidebar');
  }
  switcher.addEventListener('click', () => {
    preference = !preference;
    updateMode();
    try {
      localStorage.setItem('balaka.sidebar', compact ? 'compact' : 'expanded');
    } catch { /* Keep the current page usable without storage. */ }
  });
  mobile.addEventListener('change', updateMode);
  updateMode();

  function position(panel, icon) {
    const rect = icon.getBoundingClientRect();
    const top = Math.min(rect.top, innerHeight - panel.offsetHeight - 8);
    panel.style.top = Math.max(8, top) + 'px';
  }
  function dismiss() {
    tip.hidden = true;
    if (compact) for (const group of groups) group.open = false;
  }
  for (const group of groups) {
    const icon = group.querySelector('summary');
    icon.addEventListener('click', event => {
      if (!compact) return;
      event.preventDefault();
      const show = !group.open;
      dismiss();
      if (show) {
        group.open = true;
        position(group.querySelector('.submenu'), icon);
      }
    });
  }
  for (const label of sidebar.querySelectorAll('.menu-label')) {
    const icon = label.parentElement;
    function hint() {
      if (!compact || icon.closest('details[open]')) return;
      tip.textContent = label.textContent;
      tip.hidden = false;
      position(tip, icon);
    }
    icon.addEventListener('mouseenter', hint);
    icon.addEventListener('focus', hint);
    icon.addEventListener('mouseleave', () => { tip.hidden = true; });
    icon.addEventListener('blur', () => { tip.hidden = true; });
  }
  function outside(event) {
    if (compact && !nav.contains(event.target)) dismiss();
  }
  document.addEventListener('click', outside);
  document.addEventListener('focusin', outside);
  document.addEventListener('keydown', event => {
    if (compact && event.key === 'Escape') {
      nav.querySelector('details[open] summary')?.focus();
      dismiss();
    }
  });
  function reposition() {
    tip.hidden = true;
    const group = compact && nav.querySelector('details[open]');
    if (group) position(group.querySelector('.submenu'), group.querySelector('summary'));
  }
  nav.addEventListener('scroll', reposition);
  window.addEventListener('resize', reposition);
})();

(() => {
  const rows = document.querySelectorAll('.balance-row');
  if (!rows.length) return;
  let largest = 0;
  for (const row of rows) largest = Math.max(largest, Math.abs(Number(row.dataset.balance)));
  if (!largest) return;
  for (const row of rows) {
    const bar = row.querySelector('progress');
    bar.max = largest;
    bar.value = Math.abs(Number(row.dataset.balance));
    bar.hidden = false;
  }
  document.querySelector('#section-saldo-kas small').hidden = false;
})();

for (const form of document.querySelectorAll('form[data-access-confirm]')) {
  let approved = false;
  form.addEventListener('submit', event => {
    if (approved) return;
    event.preventDefault();
    const dialog = document.createElement('dialog');
    dialog.className = 'action-confirm';
    dialog.setAttribute('aria-labelledby', 'confirm-title');
    dialog.setAttribute('aria-describedby', 'confirm-detail');
    dialog.innerHTML = `<h2 id="confirm-title"></h2><p id="confirm-detail"></p>
      <form method="dialog"><button autofocus>Batal</button>
      <button value="approve">Ya, lanjutkan</button></form>`;
    dialog.querySelector('h2').textContent = (event.submitter?.textContent.trim() || 'Lanjutkan') + '?';
    dialog.querySelector('p').textContent = form.dataset.accessConfirm;
    dialog.onclose = () => {
      dialog.remove();
      if (dialog.returnValue !== 'approve') return;
      approved = true;
      try { form.requestSubmit(event.submitter); }
      finally { approved = false; }
    };
    document.body.append(dialog);
    dialog.showModal();
  });
}
