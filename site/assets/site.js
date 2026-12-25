const theme = document.querySelector(".theme");
function labelTheme() {
  const next = root.dataset.theme === "dark" ? "light" : "dark";
  theme.setAttribute("aria-label", "Switch to " + next + " mode");
}
theme.hidden = false;
labelTheme();
theme.addEventListener("click", () => {
  root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
  labelTheme();
  try {
    localStorage.setItem("kansi-theme", root.dataset.theme);
  } catch { /* Keep the choice for this page view. */ }
});

const statusLine = document.querySelector("#status");
function addCopy(button, getCode) {
  let reset;
  const icon = button.querySelector("use");
  const caption = button.querySelector("span");
  function clear() {
    clearTimeout(reset);
    button.classList.remove("done");
    icon.setAttribute("href", "#copy");
    if (caption) caption.textContent = "Copy command";
    button.setAttribute("aria-label", "Copy command");
  }
  clear();
  button.hidden = false;
  button.addEventListener("click", async () => {
    const code = getCode();
    clear();
    statusLine.textContent = "";
    try {
      await navigator.clipboard.writeText(code.textContent);
      if (code !== getCode()) return;
      button.classList.add("done");
      icon.setAttribute("href", "#check");
      if (caption) caption.textContent = "Copied";
      statusLine.textContent = "Command copied";
      reset = setTimeout(clear, 1800);
    } catch {
      if (code !== getCode()) return;
      button.setAttribute("aria-label", "Command selected");
      const selection = getSelection();
      selection.selectAllChildren(code);
      statusLine.textContent = "Command selected. Use your device’s copy shortcut.";
      if (caption) caption.textContent = "Selected";
      reset = setTimeout(clear, 2400);
    }
  });
  return clear;
}

for (const group of document.querySelectorAll("[data-switch]")) {
  const choices = group.querySelector(".choices");
  const buttons = [...choices.querySelectorAll("button")];
  const panel = button => document.getElementById(button.getAttribute("aria-controls"));
  let selected = buttons[0];
  const copy = group.querySelector("[data-copy]");
  const clearCopy = copy && addCopy(copy, () => panel(selected).querySelector("code"));

  function select(button) {
    selected = button;
    clearCopy?.();
    for (const other of buttons) {
      panel(other).hidden = button !== other;
      other.setAttribute("aria-pressed", String(button === other));
    }
  }
  choices.hidden = false;
  for (const button of buttons) {
    button.addEventListener("click", () => select(button));
  }
  select(selected);
}

for (const box of document.querySelectorAll(".snippet")) {
  const button = document.createElement("button");
  button.className = "copy";
  button.innerHTML = '<svg class="icon" aria-hidden="true"><use href="#copy"/></svg>';
  box.append(button);
  addCopy(button, () => box.querySelector("code"));
}
