import { get, patch, post, put } from "./api.js";
import { languages } from "./data.js";
import { waitForTask } from "./events.js";
import { accents, fonts, prefs, setPref, themes } from "./prefs.js";
import { ask, attempt, button, h, panel, row, select, status } from "./ui.js";

export async function settingsPage(root, signal) {
  const pref = (label, options, key) => {
    const el = select(options, prefs[key], () => setPref(key, el.value));
    return row(label, el);
  };
  const cols = h("div.cols", {}, panel("Appearance", pref("Theme", themes, "theme"), pref("Accent", accents, "accent"), pref("Text font", fonts, "font"), h("p.note", {}, "Saved in this browser.")));
  root.append(h("div.head", {}, h("h1", {}, "Settings")), cols);
  const [config, info] = await Promise.all([get("/config", signal), get("/status", signal)]);
  cols.append(languagePanel(config, info, signal), weatherPanel(config), connectionPanel(config), versionPanel());
}

function languagePanel(config, info, signal) {
  const usable = ["vosk", "whisper.cpp"].includes(config.speech.engine);
  const ready = languages.filter(([v]) => info.downloaded_languages.includes(v));
  const rest = languages.filter(([v]) => !info.downloaded_languages.includes(v));
  const language = select(config.speech.engine === "vosk" ? [["Downloaded", ready], ["Needs a download", rest]] : languages, config.speech.language || "en-US");
  const save = button("Apply", () => attempt("Changing language", async () => {
    const task = await put("/server/language", { language: language.value });
    await waitForTask("language", task, status, signal);
    document.getElementById("status-lang").textContent = language.value;
  }, save));
  language.disabled = save.disabled = !usable;
  return panel("Speech to text", row("Engine", h("output", {}, config.speech.engine || "none")), row("Language", language, usable ? "" : "Only Vosk and whisper.cpp can change language."), h("div.line", {}, save));
}

function weatherPanel(config) {
  const saved = config.weather;
  let start = saved.provider;
  let hasKey = saved.has_key;
  const key = h("input", { type: "text", autocomplete: "off", spellcheck: "false" });
  const sites = { "openweathermap.org": "https://home.openweathermap.org/api_keys", "weatherapi.com": "https://www.weatherapi.com/my/" };
  const link = h("a", { target: "_blank", rel: "noopener" }, "Get a key");
  const keyRow = row("API key", key, link);
  const provider = select([["", "Off"], ["openweathermap.org", "OpenWeatherMap"], ["weatherapi.com", "WeatherAPI"]], start, () => {
    key.value = "";
    draw();
  });
  const draw = () => {
    keyRow.hidden = !provider.value;
    link.href = sites[provider.value] || "";
    key.placeholder = hasKey && provider.value === start ? "Saved, type to replace it" : "";
  };
  draw();
  return panel("Weather", row("Provider", provider), keyRow, h("div.line", {}, button("Save", (e) => attempt("Saving weather", async () => {
    const { weather } = await patch("/config", { weather: { provider: provider.value, key: key.value.trim() } });
    start = weather.provider;
    hasKey = weather.has_key;
    key.value = "";
    draw();
  }, e.target))));
}

function connectionPanel(config) {
  const port = h("input", { type: "number", min: 1, max: 65535, value: config.connection.port || 443 });
  const portRow = row("Port", port);
  const mode = select([["escape_pod", "Escape Pod (escapepod.local)"], ["ip", "IP address"]], config.connection.mode, () => {
    portRow.hidden = mode.value !== "ip";
  });
  portRow.hidden = mode.value !== "ip";
  return panel("Robot connection", row("Robots use", mode, "Escape Pod for regular robots, IP address for OSKR and dev ones."), portRow, h("div.line", {},
    button("Apply", async () => {
      if (!port.reportValidity() || !await ask("Change how robots find wire-pod?\nThe robot server restarts, and robots already set up may need to be set up again.", "Change")) {
        return;
      }
      await attempt("Changing connection", () => put("/server/connection", { mode: mode.value, port: Number(port.value) }));
    }),
    button("Restart robot server", () => attempt("Restarting robot server", () => post("/server/restart")))));
}

function versionPanel() {
  const out = h("p.note", {}, "Checking asks GitHub for the latest version.");
  return panel("Version", out, h("div.line", {}, button("Check for updates", (e) => attempt("Checking for updates", async () => {
    const v = await get("/updates");
    const installed = v.from_source ? v.installed_commit : v.installed_version;
    const latest = v.from_source ? v.latest_commit : v.latest_version;
    out.textContent = v.available ? `You have ${installed || "an unknown version"}. ${latest} is available.` : `You have ${installed}, the latest.`;
  }, e.target)), h("a", { href: "https://github.com/kercre123/wire-pod/wiki/Things-to-Know#updating-wire-pod", target: "_blank", rel: "noopener" }, "How to update")));
}
