const dialog = document.querySelector("#quick-dialog");
const content = dialog.querySelector("#quick-transaction-content");
let request;
async function loadQuick(path) {
  request?.abort();
  request = new AbortController();
  const { signal } = request;
  content.setAttribute("aria-busy", "true");
  content.textContent = "Memuat…";
  try {
    const response = await fetch("/transactions/quick/" + path, { signal });
    if (!response.ok || response.redirected) throw Error();
    const html = await response.text();
    if (signal.aborted) return;
    const doc = new DOMParser().parseFromString(html, "text/html");
    content.replaceChildren(...doc.body.children);
    content.querySelector("#quick-amount-display, button")?.focus();
  } catch {
    if (signal.aborted) return;
    const retry = document.createElement("button");
    retry.type = "button";
    retry.textContent = "Coba lagi";
    retry.onclick = () => loadQuick(path);
    content.replaceChildren("Gagal memuat transaksi cepat.", retry);
    retry.focus();
  } finally {
    if (!signal.aborted) content.removeAttribute("aria-busy");
  }
}
document.querySelector('[data-testid="quick-transaction-fab"]').onclick = () => {
  dialog.showModal();
  loadQuick("templates");
};
dialog.querySelector('[data-testid="quick-cancel-button"]').onclick = () => dialog.close();
dialog.addEventListener("close", () => {
  request?.abort();
  content.removeAttribute("aria-busy");
  content.replaceChildren();
});
content.addEventListener("click", (event) => {
  const id = event.target.closest("[data-template]")?.dataset.template;
  if (id) loadQuick("form?templateId=" + encodeURIComponent(id));
});
content.addEventListener("beforeinput", event => {
  if (event.target.id === "quick-amount-display") regionalNumbers.prepareIntegerEdit(event);
});
content.addEventListener("input", ({ target }) => {
  if (target.id !== "quick-amount-display") return;
  const digits = (regionalNumbers.parse(target.value) ?? "").replace(/^0+/, "");
  const valid = /^[0-9]{1,17}$/.test(digits);
  target.setCustomValidity(valid ? "" : "Masukkan jumlah rupiah bulat yang positif.");
  content.querySelector("#quick-amount").value = valid ? digits : "0";
  if (valid) target.value = regionalNumbers.integer(digits);
});
