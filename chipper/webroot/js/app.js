import { get } from "./api.js";
import { botEye } from "./data.js";
import { applyPrefs } from "./prefs.js";
import { listen, live, startEvents } from "./events.js";
import { eyes, h, setOptions, status } from "./ui.js";
import { robotPage, robotsPage } from "./robot.js";
import { overviewPage } from "./overview.js";
import { commandsPage } from "./commands.js";
import { knowledgePage } from "./knowledge.js";
import { settingsPage } from "./settings.js";
import { setupPage } from "./setup.js";

const pages = {
  overview: ["Overview", overviewPage],
  robots: ["Robots", robotsPage],
  commands: ["Commands", commandsPage],
  knowledge: ["Knowledge", knowledgePage],
  settings: ["Settings", settingsPage],
  setup: ["Add a robot", setupPage],
};

const maxListedBots = 5;
let drawnNav = "";
let leaving = new AbortController();

function route() {
  return location.hash.replace(/^#\/?/, "").split("/").map(decodeURIComponent);
}

function botPicker(robots, esn) {
  const current = robots.find((b) => b.esn === esn);
  const names = (list) => list.map((b) => [b.esn, b.name || b.esn]).sort((a, b) => a[1].localeCompare(b[1]));
  const online = robots.filter((b) => b.active);
  const offline = robots.filter((b) => !b.active);
  const picker = h("select", {
    "aria-label": "Robot",
    onchange: () => {
      location.hash = "#/robot/" + picker.value;
    },
  });
  const groups = [[`Online (${online.length})`, names(online)], [`Offline (${offline.length})`, names(offline)]].filter(([, list]) => list.length);
  setOptions(picker, current ? groups : [["", "Choose a robot"], ...groups], current ? esn : "");
  return h("div.picker", {}, current && eyes(botEye(current), current.active), picker);
}

function drawNav() {
  const robots = live.robots || [];
  const [name, esn] = route();
  const wanted = JSON.stringify([name, esn, robots.map((b) => [b.esn, b.name, b.active, b.eyes])]);
  if (wanted === drawnNav) {
    return;
  }
  drawnNav = wanted;
  const link = (href, on, ...kids) => h("a", { href, "aria-current": on && "page" }, kids);
  const nav = document.getElementById("side");
  const active = nav.contains(document.activeElement) && document.activeElement;
  const focused = active && (active.matches("select") ? "select" : `a[href="${active.getAttribute("href")}"]`);
  const bots = robots.length > maxListedBots ? [botPicker(robots, name === "robot" ? esn : "")] : robots.map((b) => {
    const a = link("#/robot/" + b.esn, name === "robot" && esn === b.esn, eyes(botEye(b), b.active), h("span", {}, b.name || b.esn));
    a.className = "bots";
    a.title = b.esn + (b.active ? " (online)" : " (offline)");
    return a;
  });
  const current = name === "robot" ? "robots" : pages[name] ? name : "overview";
  const entry = (key) => link("#/" + key, key === current, pages[key][0]);
  const list = entry("robots");
  list.className = robots.length > maxListedBots ? "" : "phone";
  list.replaceChildren(h("span.bots", {}, "All"), "Robots");
  const add = entry("setup");
  add.className = "bots";
  const pod = ["overview", "commands", "knowledge", "settings"].map(entry);
  nav.replaceChildren(
    h("div.brand", {}, "wire-pod"),
    h("div.group", {}, "Robots"),
    ...bots,
    list,
    add,
    h("div.group", {}, "Pod"),
    ...pod,
    h("a.old", { href: "/old/" }, "Classic UI"),
  );
  if (focused) {
    nav.querySelector(focused)?.focus();
  }
  document.getElementById("status-bots").textContent = `${robots.filter((b) => b.active).length}/${robots.length} online`;
}

function navigate() {
  leaving.abort();
  leaving = new AbortController();
  const [name, ...args] = route();
  const page = name === "robot" ? robotPage : (pages[name] || pages.overview)[1];
  const root = document.createElement("div");
  document.getElementById("page").replaceChildren(root);
  document.getElementById("page").scrollTop = 0;
  status("Ready");
  drawNav();
  Promise.resolve(page(root, leaving.signal, ...args)).catch((e) => {
    if (e.name !== "AbortError") {
      console.error(e);
      status(e.message, true);
    }
  });
}

async function start() {
  applyPrefs();
  window.addEventListener("hashchange", navigate);
  window.addEventListener("pagehide", () => leaving.abort());
  window.addEventListener("pageshow", (e) => e.persisted && navigate());
  navigate();
  listen("robots", drawNav);
  startEvents();
  const config = await get("/config");
  if (!config.setup_done) {
    location.href = "/old/initial.html";
    return;
  }
  document.getElementById("status-lang").textContent = config.speech.language || config.speech.engine;
}

start().catch((e) => status(e.message, true));
