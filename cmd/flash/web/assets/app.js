// Enter submits the answer, Shift+Enter inserts a newline.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Enter") return;
  // A held key must not submit and then skip past the verdict.
  if (e.repeat) return e.preventDefault();
  if (e.target.id !== "answer" || e.shiftKey || e.isComposing) return;
  e.preventDefault();
  if (e.target.value.trim()) e.target.form.requestSubmit();
});

// htmx does not swap error responses: say that something went wrong.
function failed() {
  const box = document.getElementById("answer-error");
  if (box) box.textContent = "Request failed. Reload the page and try again.";
}
document.addEventListener("htmx:responseError", failed);
document.addEventListener("htmx:sendError", failed);

// Destructive forms ask first.
document.addEventListener("submit", (e) => {
  const question = e.target.dataset.confirm;
  if (question && !confirm(question)) e.preventDefault();
});

// Settings and the deck upload apply as soon as they change.
document.addEventListener("change", (e) => {
  if ("autosubmit" in e.target.dataset) e.target.form.requestSubmit();
});

// The threshold slider snaps to the default, 0.70.
document.addEventListener("input", (e) => {
  if (e.target.id !== "threshold") return;
  if (Math.abs(e.target.value - 0.7) < 0.03) e.target.value = 0.7;
  e.target.style.setProperty("--value", e.target.value * 100 + "%");
  document.getElementById("threshold-value").textContent = Number(e.target.value).toFixed(2);
});

// Escape closes an open menu, otherwise it goes back.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const open = document.querySelector("details[data-menu][open]");
  if (open) open.open = false;
  else document.querySelector("a[data-back]")?.click();
});

// Only one menu at a time, and a click elsewhere closes it.
document.addEventListener("click", (e) => {
  for (const menu of document.querySelectorAll("details[data-menu][open]")) {
    if (!menu.contains(e.target)) menu.open = false;
  }
});
