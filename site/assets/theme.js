const systemTheme = matchMedia("(prefers-color-scheme: dark)");
const root = document.documentElement;
try {
  root.dataset.theme = localStorage.getItem("kansi-theme") || "";
} catch { /* Storage is optional. */ }
if (!root.dataset.theme) root.dataset.theme = systemTheme.matches ? "dark" : "light";
