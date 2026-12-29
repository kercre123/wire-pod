export const themes = [["wire", "Wire"], ["black", "Black"], ["beige", "Beige"], ["paper", "Paper"], ["amber", "Amber"]];

export const accents = [
  ["", "Theme default"],
  ["#00ff80", "Teal"],
  ["#ff5a2b", "Orange"],
  ["#ffeb00", "Yellow"],
  ["#8cff1a", "Lime"],
  ["#2ea6ff", "Sapphire"],
  ["#e45bdc", "Purple"],
  ["#00e000", "Green"],
];

export const fonts = [["plex", "IBM Plex"], ["vga", "IBM VGA"]];

const defaults = { theme: "wire", accent: "", font: "plex" };

function load() {
  try {
    const saved = { ...defaults, ...JSON.parse(localStorage.getItem("wirepod-ui")) };
    if (!fonts.some(([name]) => name === saved.font)) {
      saved.font = defaults.font;
    }
    return saved;
  } catch {
    return { ...defaults };
  }
}

export const prefs = load();

export function applyPrefs() {
  const root = document.documentElement;
  root.dataset.theme = prefs.theme;
  root.dataset.font = prefs.font;
  if (prefs.accent) {
    root.style.setProperty("--accent", prefs.accent);
    root.style.setProperty("--accent-ink", "#000");
    root.style.setProperty("--eye", prefs.accent);
  } else {
    root.style.removeProperty("--accent");
    root.style.removeProperty("--accent-ink");
    root.style.removeProperty("--eye");
  }
  document.querySelector("meta[name=theme-color]").content = getComputedStyle(root).getPropertyValue("--panel").trim();
}

export function setPref(key, value) {
  prefs[key] = value;
  localStorage.setItem("wirepod-ui", JSON.stringify(prefs));
  applyPrefs();
}
