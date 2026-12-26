"use strict";
const chartForm = document.querySelector("#chart-form");
if (chartForm) {
  const parent = chartForm.querySelector("select[name=parentId]");
  const type = chartForm.querySelector("#accountType");
  const balance = chartForm.querySelector("select[name=normalBalance]");
  function suggest() {
    chartForm.elements.permanent.checked = ["ASSET", "LIABILITY", "EQUITY"].includes(type.value);
    balance.value = ["LIABILITY", "EQUITY", "REVENUE"].includes(type.value) ? "CREDIT" : "DEBIT";
  }
  type.addEventListener("change", suggest);
  parent.addEventListener("change", () => {
    const selected = parent.selectedOptions[0];
    type.disabled = balance.disabled = Boolean(parent.value);
    document.querySelector("#inherit-type").hidden = !parent.value;
    if (parent.value) {
      type.value = selected.dataset.kind;
      suggest();
      balance.value = selected.dataset.balance;
    }
  });
}

const chartTree = document.querySelector("#chart-tree");
if (chartTree) {
  const children = new Map();
  for (const row of chartTree.tBodies[0].rows) {
    const key = row.dataset.parent;
    if (!children.has(key)) children.set(key, []);
    children.get(key).push(row);
  }
  function expand(button, open) {
    button.setAttribute("aria-expanded", String(open));
    button.textContent = open ? "▾" : "▸";
    for (const row of children.get(button.closest("tr").dataset.id) || []) {
      row.hidden = !open;
      const nested = row.querySelector("[aria-expanded=true]");
      if (nested && !open) expand(nested, false);
    }
  }
  const toggles = chartTree.querySelectorAll("[aria-expanded]");
  const all = document.querySelector("#chart-toggle");
  function syncToggle() {
    if (all) all.textContent = chartTree.querySelector('[aria-expanded="false"]') ? "Buka semua" : "Tutup semua";
  }
  if (all && toggles.length) {
    all.hidden = false;
    all.addEventListener("click", () => {
      const open = Boolean(chartTree.querySelector('[aria-expanded="false"]'));
      for (const button of toggles) {
        if (open || button.getAttribute("aria-expanded") === "true") expand(button, open);
      }
      syncToggle();
    });
  }
  for (const button of toggles) {
    expand(button, false);
    button.addEventListener("click", () => {
      expand(button, button.getAttribute("aria-expanded") !== "true");
      syncToggle();
    });
  }
  chartTree.addEventListener("submit", event => {
    const prompt = event.submitter?.dataset.confirm;
    if (prompt && !window.confirm(prompt)) event.preventDefault();
  });
}
