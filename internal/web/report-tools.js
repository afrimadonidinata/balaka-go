const checks = document.querySelector('#check-filter');
if (checks) {
  checks.hidden = false;
  checks.onclick = event => {
    const selected = event.target.closest('[data-check]');
    if (!selected) return;
    for (const button of checks.children) button.setAttribute('aria-pressed', button === selected);
    for (const row of document.querySelectorAll('.tax-checks tbody tr')) {
      row.hidden = !!selected.dataset.check && row.dataset.state !== selected.dataset.check;
    }
  };
}

const calendar = document.querySelector('#tax-month');
if (calendar) {
  const date = calendar.querySelector('input');
  const grid = calendar.querySelector('.tax-days');
  const deadlines = [...document.querySelectorAll('[data-due]')];
  const now = new Date();
  date.value = now.getFullYear() + '-' + String(now.getMonth()+1).padStart(2,'0');
  function render() {
    grid.replaceChildren();
    for (const item of deadlines) item.removeAttribute("id");
    if (!date.value) return;
    const [year,month] = date.value.split('-').map(Number);
    const last = new Date(year,month,0).getDate();
    for (const label of ['Sen','Sel','Rab','Kam','Jum','Sab','Min']) {
      const header = document.createElement('strong');
      header.textContent = label;
      grid.append(header);
    }
    const offset = (new Date(year,month-1,1).getDay()+6)%7;
    for (let i=0;i<offset;i++) grid.append(document.createElement('span'));
    for (let day=1;day<=last;day++) {
      const cell = document.createElement('div');
      cell.textContent = day;
      const due = deadlines.filter(item => (Number(item.dataset.due)||last) === day);
      if (due.length) {
        const link = document.createElement('a');
        link.href = '#due-' + day;
        link.textContent = day;
        link.title = due.map(item => item.querySelector('h3').textContent).join(', ');
        link.setAttribute('aria-label',day+' · '+link.title);
        due[0].id = 'due-' + day;
        cell.replaceChildren(link);
      }
      grid.append(cell);
    }
  }
  date.onchange = render;
  calendar.hidden = false;
  render();
}
