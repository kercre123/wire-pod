import { get, post } from "./api.js";
import { listen, live } from "./events.js";
import { languages } from "./data.js";
import { logPanel } from "./log.js";
import { providers } from "./knowledge.js";
import { attempt, button, duration, h, panel } from "./ui.js";

const refreshInterval = 30000;

function findProblems(running, config, bots) {
  const problems = [];
  const kg = config.knowledge;
  const add = (text, href, action) => problems.push([text, href, action]);
  if (!running) {
    add("The robot server isn't running, so robots can't reach wire-pod.", "#/settings", "Check settings");
  }
  if (bots && !bots.length) {
    add("No robots have been added yet.", "#/setup", "Add a robot");
  }
  if (kg.provider && !kg.has_key && kg.provider !== "custom") {
    add("Knowledge is on, but has no API key.", "#/knowledge", "Fix");
  }
  if (kg.provider === "custom" && !kg.model) {
    add("Knowledge is on, but has no model.", "#/knowledge", "Fix");
  }
  if (config.weather.provider && !config.weather.has_key) {
    add("Weather is on, but has no API key.", "#/settings", "Fix");
  }
  return problems;
}

export async function overviewPage(root, signal) {
  let data = null;
  const drawn = new Map();
  const problems = h("tbody");
  const problemPanel = panel("Needs attention", h("table", {}, problems));
  const facts = h("tbody");
  const services = h("tbody");
  const robots = h("tbody");
  problemPanel.hidden = true;

  function fill(body, rows) {
    const key = JSON.stringify(rows.map((r) => r.key));
    if (drawn.get(body) !== key) {
      drawn.set(body, key);
      body.replaceChildren(...rows.map((r) => r.draw()));
    }
  }

  const fact = (name, value) => ({ key: [name, value], draw: () => h("tr", {}, h("td.dim", {}, name), h("td", {}, value)) });
  const linked = (name, value, href, action) => ({ key: [name, value], draw: () => h("tr", {}, h("td.dim", {}, name), h("td", {}, value), h("td.num", {}, h("a", { href }, action))) });

  function drawBots() {
    const bots = live.robots;
    fill(robots, [
      fact("Paired", String(bots.length)),
      fact("Online", String(bots.filter((b) => b.active).length)),
    ]);
  }

  function draw() {
    if (!data) {
      return;
    }
    const { status, config, commands, loadedAt } = data;
    const bots = live.robots;
    const running = live.server ? live.server.running : status.running;
    const kg = config.knowledge;
    const label = (options, value) => options.find(([v]) => v === value)?.[1] || value;
    const found = findProblems(running, config, bots);
    problemPanel.hidden = !found.length;
    fill(problems, found.map(([text, href, action]) => ({ key: text, draw: () => h("tr", {}, h("td", {}, text), h("td.num", {}, h("a", { href }, action))) })));
    fill(facts, [
      fact("Robot server", running ? "Running" : "Stopped"),
      fact("Up for", duration(status.uptime + (Date.now() - loadedAt) / 1000)),
      fact("Robots use", config.connection.mode === "escape_pod" ? "escapepod.local" : `${status.address}:${config.connection.port}`),
      fact("Web address", `http://${status.address}:${status.web_port}`),
      fact("Version", status.version || "unknown"),
      fact("System", status.platform),
    ]);
    fill(services, [
      linked("Speech", [config.speech.engine || "none", config.speech.language && label(languages, config.speech.language)].filter(Boolean).join(", "), "#/settings", "Change"),
      linked("Knowledge", kg.provider ? label(providers, kg.provider) + (kg.provider === "houndify" ? "" : ", " + (kg.model || "default model")) : "Off", "#/knowledge", "Change"),
      linked("Weather", config.weather.provider || "Off", "#/settings", "Change"),
      linked("Commands", String(commands.length), "#/commands", "Edit"),
    ]);
  }

  async function load() {
    const [status, config, commands] = await Promise.all([get("/status", signal), get("/config", signal), get("/commands", signal)]);
    data = { status, config, commands, loadedAt: Date.now() };
    draw();
  }

  root.append(
    h("div.head", {}, h("h1", {}, "Overview")),
    problemPanel,
    h("div.duo.three", {},
      panel("Status", h("table.plain", {}, facts), h("div.line", {}, button("Restart robot server", (e) => attempt("Restarting robot server", () => post("/server/restart"), e.target)))),
      panel("Services", h("table.plain", {}, services)),
      panel("Robots", h("table.plain", {}, robots), h("div.line", {}, h("a", { href: "#/robots" }, "See all"), h("a", { href: "#/setup" }, "Add a robot")))),
    logPanel(signal),
  );
  listen("robots", () => {
    drawBots();
    draw();
  }, signal);
  listen("server", draw, signal);
  const timer = setInterval(draw, refreshInterval);
  signal.addEventListener("abort", () => clearInterval(timer));
  await load();
}
