// The original decimal string stays in inputs and API payloads.
const regionalNumbers = (() => {
  const config = document.getElementById('regional-config').dataset;
  function format(value, currency = false, settings = config, compact = false) {
    const places = compact ? 1 : Number(settings.places);
    const formatter = new Intl.NumberFormat(settings.locale, {
      minimumFractionDigits: places, maximumFractionDigits: places,
      useGrouping: 'always', signDisplay: 'negative',
      numberingSystem: settings.locale === 'ar-EG' ? 'arab' : 'latn'
    });
    const parts = formatter.formatToParts(value);
    const negative = parts.some(p => p.type === 'minusSign');
    const trim = !compact && settings.trim === 'true' && !parts.some(p => p.type === 'fraction' && /[^0٠]/.test(p.value));
    let result = '';
    for (const part of parts) {
      if (part.type === 'integer') result += part.value;
      if (part.type === 'group') result += settings.group;
      if (part.type === 'fraction' && !trim) result += settings.point + part.value;
    }
    if (settings.zero === 'dash' && !/[1-9١-٩]/.test(result)) return '—';
    if (negative) {
      if (settings.negative === 'leading') result = '-' + result;
      else if (settings.negative === 'trailing') result += '-';
      else result = '(' + result + ')';
    }
    if (compact) result += ' jt';
    if (!currency) return result;
    return settings.currency === 'after' ? result + ' Rp' : 'Rp ' + result;
  }
  const form = document.getElementById('regional');
  if (form) {
    const fields = form.elements;
    const preview = () => {
      const settings = {};
      for (const field of fields) {
        if (field.name) settings[field.name] = field.type === 'checkbox' ? String(field.checked) : field.value;
      }
      fields.point.setCustomValidity(settings.group === settings.point ? 'Pemisah ribuan dan desimal harus berbeda.' : '');
      if (!fields.places.value || !fields.places.validity.valid) return;
      const compact = fields.compact.checked;
      document.getElementById('positive-example').textContent = format('1234567.89',true,settings);
      const negative = document.getElementById('negative-example');
      negative.textContent = format('-1234567.89',true,settings);
      negative.classList.toggle('negative-amount',fields.red.checked);
      document.getElementById('zero-example').textContent = format('0',true,settings);
      document.getElementById('kpi-example').textContent = format(compact ? '1234.56' : '1234560000',true,settings,compact);
    };
    fields.locale.addEventListener('input', () => {
      const preset = fields.locale.selectedOptions[0].dataset;
      fields.group.value = preset.group;
      fields.point.value = preset.point;
    });
    form.addEventListener('input',preview);
    form.addEventListener('reset',()=>queueMicrotask(preview));
    preview();
  }
  // Editors always preserve the stored precision. Reject malformed grouping
  // rather than guessing whether a separator represents cents or thousands.
  function integer(digits) {
    return format(digits, false, {...config, places: '0', zero: 'number'});
  }
  const latin = value => value.replace(/[٠-٩]/g, digit => String(digit.charCodeAt(0) - 1632));
  function parse(value, cents = false) {
    const parts = latin(value).split(config.point);
    if (parts.length > 1 && (!cents || parts.length !== 2 || !/^[0-9]{1,2}$/.test(parts[1]))) return null;
    const whole = parts[0];
    const digits = config.group ? whole.replaceAll(config.group, '') : whole;
    if (!/^[0-9]{1,17}$/.test(digits)) return null;
    if (whole !== digits && latin(integer(digits)) !== whole) return null;
    return parts.length === 2 ? digits + '.' + parts[1] : digits;
  }
  // Remove display grouping before a keystroke changes digit positions.
  // Pasted and replacement values still pass through strict parsing.
  function prepareIntegerEdit(event) {
    const field = event.target;
    if (event.isComposing || !config.group || !field.value.includes(config.group)) return;
    if (event.inputType !== 'deleteContentBackward' && event.inputType !== 'deleteContentForward' &&
        !(event.inputType === 'insertText' && /^[0-9٠-٩]$/.test(event.data))) return;
    const digits = parse(field.value);
    if (digits === null) return;
    const offsets = [field.selectionStart, field.selectionEnd].map(i =>
      field.value.slice(0, i).replaceAll(config.group, '').length);
    field.value = digits;
    field.setSelectionRange(...offsets);
  }
  function journal(value) {
    return format(value, false, {...config, places: Math.max(2, Number(config.places))});
  }
  return {format,integer,parse,prepareIntegerEdit,journal};
})();
