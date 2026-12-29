import { del, patch, robotAPI } from "./api.js";
import { actions, botEye, eyeColors, eyeCSS, locales, settingsEye, timezones, volumes } from "./data.js";
import { driveTab } from "./drive.js";
import { listen, live, watchStim } from "./events.js";
import { ago, ask, askText, attempt, button, copy, eyes, h, panel, row, select, status } from "./ui.js";

const tabs = { overview: ["Overview", overviewTab], settings: ["Settings", settingsTab], drive: ["Drive", driveTab], photos: ["Photos", photosTab] };

let connectedTo = null;

const findBot = (esn) => live.robots?.find((b) => b.esn === esn);

export function robotsPage(root, signal) {
  const body = h("tbody");
  root.append(
    h("div.head", {}, h("h1", {}, "Robots")),
    h("div.scroll", {}, h("table", {}, h("thead", {}, h("tr", {}, ["Name", "ESN", "IP address", "Last seen"].map((t) => h("th", {}, t)))), body)),
    h("div.line", {}, button("Add a robot", () => {
      location.hash = "#/setup";
    })),
  );
  listen("robots", (bots) => {
    const sorted = [...bots].sort((a, b) => b.active - a.active || (a.name || a.esn).localeCompare(b.name || b.esn));
    body.replaceChildren(...sorted.map((b) => h("tr", {},
      h("td", {}, h("span.line", {}, eyes(botEye(b), b.active), h("a", { href: "#/robot/" + b.esn }, b.name || b.esn))),
      h("td.mono", {}, b.esn),
      h("td.mono", {}, b.ip_address),
      h("td", {}, b.active ? "online" : ago(b.seconds_since_seen)),
    )));
    if (!bots.length) {
      body.append(h("tr", {}, h("td", { colspan: 4 }, "No robots yet. Add one to get started.")));
    }
  }, signal);
}

export async function robotPage(root, signal, esn, tab = "overview") {
  const current = tabs[tab] ? tab : "overview";
  const api = robotAPI(esn);
  const title = h("h1", {}, esn);
  const info = h("span.dim.mono");
  const bar = h("div.tabs");
  const body = h("div");

  function drawTabs() {
    const online = connectedTo === esn;
    const shown = Object.entries(tabs).filter(([key]) => online || key === "overview");
    bar.replaceChildren(...shown.map(([key, [text]]) => h("a", { href: `#/robot/${esn}/${key}`, "aria-current": (key === current || !online) && "page" }, text)));
  }

  async function connect() {
    drawTabs();
    body.replaceChildren(h("p", {}, "Connecting to the robot..."));
    try {
      await tabs[current][1](body, signal, api);
      if (signal.aborted) {
        return;
      }
      connectedTo = esn;
    } catch (e) {
      if (signal.aborted) {
        return;
      }
      connectedTo = null;
      body.replaceChildren(panel("No connection", h("p", {}, "wire-pod couldn't talk to this robot. Check that he's on and connected to Wi-Fi."), h("p.note", {}, e.message), h("div.line", {}, button("Try again", connect), button("Remove robot", () => removeBot(esn)))));
    }
    drawTabs();
  }

  signal.addEventListener("abort", () => {
    if (location.hash.split("/")[2] !== esn) {
      connectedTo = null;
    }
  });
  root.append(h("div.head", {}, title, info), bar, body);
  listen("robots", () => {
    const bot = findBot(esn);
    title.textContent = bot ? bot.name || esn : esn;
    info.textContent = bot ? `${esn}  ${bot.ip_address}  ${bot.active ? "online" : ago(bot.seconds_since_seen)}` : "unknown robot";
  }, signal);
  drawTabs();
  await connect();
}

async function removeBot(esn) {
  if (!await ask(`Remove ${esn} from wire-pod?\nYou'll have to set him up again to add him back.`, "Remove")) {
    return;
  }
  const { ok } = await attempt("Removing robot", () => del("/robots/" + esn));
  if (ok) {
    location.hash = "#/";
  }
}

async function overviewTab(body, signal, api) {
  const [settings, stats] = await Promise.all([api.get("settings", signal), api.get("stats", signal)]);
  const bot = findBot(api.esn) || {};
  const action = (label, name, body) => button(label, (e) => attempt(label, () => api.post(name, body), e.target));
  const facts = [
    ["Days alive", Math.round(stats["Alive.seconds"] / 86400)],
    ["Wake words heard", stats["BStat.ReactedToTriggerWord"]],
    ["Features used", stats["FeatureType.Utility"]],
    ["Time petted", Math.round(stats["Pet.ms"] / 1000) + " s"],
    ["Distance moved", Math.round(stats["Stim.CumlPosDelta"] / 100) + " cm"],
  ].map(([k, v]) => h("tr", {}, h("td.dim", {}, k), h("td", {}, /undefined|NaN/.test(String(v)) ? "-" : String(v))));
  body.replaceChildren(h("div.cols", {},
    panel("Robot", h("div.bot", {}, eyes(settingsEye(settings), bot.active !== false, true), h("table", {}, h("tbody", {}, facts)))),
    panel("Actions",
      h("div.line", {}, actions.map(([label, intent]) => action(label, "intent", { intent })), action("Hey Vector", "wake")),
      h("p.note", {}, "Hey Vector needs dev firmware, or 2.0.1.6085ep and up.")),
    facesPanel(api, signal),
    stimPanel(api, signal),
  ));
}

function facesPanel(api, signal) {
  const body = h("tbody");
  const load = async () => {
    const faces = await api.get("faces", signal);
    body.replaceChildren(...faces.map((f) => h("tr", {}, h("td", {}, f.name), h("td.num", {}, h("span.line", {},
        button("Rename", async () => {
          const name = await askText(`New name for ${f.name}`, f.name, "Rename");
          if (name && name !== f.name) {
            await attempt("Renaming face", () => api.patch("faces/" + f.id, { name }));
            await load();
          }
        }),
        button("Delete", async () => {
          if (await ask(`Make Vector forget ${f.name}?`, "Delete")) {
            await attempt("Deleting face", () => api.del("faces/" + f.id));
            await load();
          }
        }))))));
    if (!faces.length) {
      body.append(h("tr", {}, h("td", {}, "He doesn't know anyone yet.")));
    }
  };
  const name = h("input.grow", { type: "text", placeholder: "Name", "aria-label": "Name of the new face", required: true });
  load().catch((e) => signal.aborted || status(e.message, true));
  return panel("Faces", h("table", {}, body), h("form.line", {
    onsubmit: async (e) => {
      e.preventDefault();
      const { ok } = await attempt("Asking Vector to scan a face", () => api.post("faces", { name: name.value.trim() }));
      if (ok) {
        status(`Hold still in front of Vector so he can learn ${name.value.trim()}`);
        name.value = "";
      }
    },
  }, name, h("button", { type: "submit" }, "Add face"), button("Refresh", () => attempt("Loading faces", load))));
}

function stimPanel(api, signal) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  const line = document.createElementNS(ns, "polyline");
  svg.setAttribute("class", "plot");
  svg.setAttribute("viewBox", "0 0 59 100");
  svg.setAttribute("preserveAspectRatio", "none");
  svg.append(line);
  const value = h("span.mono", {}, "-");
  const toggle = button("Stop", () => running ? stop() : start());
  let running = false;
  let points = [];

  function stop() {
    running = false;
    toggle.textContent = "Start";
    watchStim("");
  }

  function start() {
    running = true;
    points = [];
    toggle.textContent = "Stop";
    watchStim(api.esn);
  }

  listen("stim", (stim) => {
    if (!running || stim.esn !== api.esn) {
      return;
    }
    if (stim.error) {
      stop();
      status("Stimulation: " + stim.error, true);
      return;
    }
    points = [...points, stim.value].slice(-60);
    line.setAttribute("points", points.map((p, i) => `${i},${98 - p * 96}`).join(" "));
    value.textContent = stim.value.toFixed(2);
  }, signal);
  signal.addEventListener("abort", stop);
  start();
  return panel("Stimulation", svg, h("div.line", {}, toggle, value));
}

async function settingsTab(body, signal, api) {
  const s = await api.get("settings", signal);
  const bot = findBot(api.esn) || {};

  const setting = (label, options, value, change) => {
    let last = value;
    const el = select(options, value, async () => {
      const next = el.value;
      const { ok } = await attempt("Saving " + label.toLowerCase(), () => api.patch("settings", change(next)), el);
      if (ok) {
        last = next;
      } else {
        el.value = String(last);
      }
    });
    return row(label, el);
  };
  const name = h("input.grow", { type: "text", maxlength: 32, value: bot.display_name || "", placeholder: bot.name || api.esn, "aria-label": "Display name" });
  const place = h("input.grow", { type: "text", value: s.default_location || "", placeholder: "San Francisco, California", "aria-label": "Location", required: true });
  const form = (label, input, save) => h("form.line", {
    onsubmit: (e) => {
      e.preventDefault();
      attempt(label, save);
    },
  }, input, h("button", { type: "submit" }, "Save"));

  body.replaceChildren(h("div.cols", {},
    panel("Name",
      form("Saving name", name, () => patch("/robots/" + api.esn, { display_name: name.value.trim() })),
      h("p.note", {}, "Only changes what wire-pod calls him. Leave it blank for his own name.")),
    eyesPanel(api, s),
    panel("Sound and button",
      setting("Volume", volumes, s.master_volume, (v) => ({ master_volume: Number(v) })),
      setting("Button", [[0, "Hey Vector"], [1, "Alexa"]], Number(s.button_wakeword) ? 1 : 0, (v) => ({ button_wakeword: Number(v) }))),
    panel("Region",
      setting("Locale", locales, s.locale, (v) => ({ locale: v })),
      setting("Time zone", timezones, s.time_zone, (v) => ({ time_zone: v })),
      setting("Clock", [["12", "12 hour"], ["24", "24 hour"]], s.clock_24_hour ? "24" : "12", (v) => ({ clock_24_hour: v === "24" })),
      setting("Temperature", [["f", "Fahrenheit"], ["c", "Celsius"]], s.temp_is_fahrenheit ? "f" : "c", (v) => ({ temp_is_fahrenheit: v === "f" }))),
    panel("Location",
      form("Saving location", place, () => api.patch("settings", { default_location: place.value.trim() })),
      h("p.note", {}, "Used for the weather when you don't name a place.")),
    panel("Alexa",
      h("div.line", {},
        button("Sign in", (e) => attempt("Starting Alexa sign-in", () => api.put("alexa", { signed_in: true }), e.target)),
        button("Sign out", (e) => attempt("Signing out of Alexa", () => api.put("alexa", { signed_in: false }), e.target))),
      h("p.note", {}, "After Sign in, enter the code on his screen at ", h("a", { href: "https://amazon.com/code", target: "_blank", rel: "noopener" }, "amazon.com/code"), ".")),
    panel("This robot",
      h("div.line", {},
        button("Copy ESN", () => attempt("Copying ESN", () => copy(api.esn))),
        button("Copy IP address", () => attempt("Copying IP address", () => copy(bot.ip_address || ""))),
        button("Remove from wire-pod", () => removeBot(api.esn)))),
  ));
}

function eyesPanel(api, settings) {
  const custom = settings.custom_eye_color || {};
  const preset = eyeColors[settings.eye_color] || eyeColors[0];
  let saved = custom.enabled ? -1 : settings.eye_color ?? 0;
  const face = eyes(settingsEye(settings), true, true);
  const hue = h("input", { type: "range", min: 0, max: 1, step: 0.005, value: custom.enabled ? custom.hue || 0 : preset[1] });
  const sat = h("input", { type: "range", min: 0, max: 1, step: 0.01, value: custom.enabled ? custom.saturation || 0 : preset[2] });
  const show = (color) => face.style.setProperty("--eye", color);
  const mark = () => buttons.forEach((b, i) => b.setAttribute("aria-pressed", i === saved));
  const save = async (next, h1, s1, change) => {
    const { ok } = await attempt("Saving eye color", () => api.patch("settings", change));
    if (ok) {
      saved = next;
      hue.value = h1;
      sat.value = s1;
      show(eyeCSS(h1, s1));
      mark();
    }
  };
  const buttons = eyeColors.map(([name, h1, s1], i) => {
    const chip = h("i");
    chip.style.background = eyeCSS(h1, s1);
    return h("button", { type: "button", onclick: () => save(i, h1, s1, { eye_color: i }) }, chip, name);
  });
  for (const slider of [hue, sat]) {
    slider.addEventListener("input", () => show(eyeCSS(hue.value, sat.value)));
  }
  mark();
  return panel("Eyes", face, h("div.swatches", {}, buttons), row("Hue", hue), row("Saturation", sat),
    h("div.line", {}, button("Use custom color", () => save(-1, hue.value, sat.value, { custom_eye_color: { enabled: true, hue: Number(hue.value), saturation: Number(sat.value) } }))));
}

async function photosTab(body, signal, api) {
  const load = () => photosTab(body, signal, api);
  const ids = await api.get("photos", signal);
  body.replaceChildren(
    h("div.head", {}, h("span.dim", {}, ids.length ? `${ids.length} on the robot` : "No photos yet. Say \"Hey Vector, take a photo\"."), button("Refresh", () => attempt("Loading photos", load))),
    h("div.photos", {}, ids.map((id) => h("figure", {},
      h("a", { href: api.url("photos/" + id), target: "_blank" }, h("img", { src: api.url(`photos/${id}/thumbnail`), alt: "Photo " + id, loading: "lazy" })),
      h("figcaption", {}, h("span.mono", {}, "#" + id), button("Delete", async () => {
        if (await ask(`Delete photo #${id} from the robot?`, "Delete")) {
          await attempt("Deleting photo", () => api.del("photos/" + id));
          await load();
        }
      })),
    ))),
  );
}
