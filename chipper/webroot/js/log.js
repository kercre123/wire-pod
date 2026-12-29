import { live, listen } from "./events.js";
import { attempt, button, check, copy, h, panel, select, setOptions } from "./ui.js";

const problem = /error|fail|unable|couldn't|can't|warn/i;
const colorCodes = /\x1b\[[0-9;]*m/g;
const views = [["full", "Everything"], ["requests", "Voice requests"], ["problems", "Problems"]];

export function logPanel(signal) {
  const out = h("pre.log.mono", { tabindex: 0, "aria-label": "Log", onscroll: () => updateFollow() });
  const view = select(views, "full", () => draw());
  const robot = select([["", "All robots"]], "", () => draw());
  const filter = h("input.grow", { type: "search", placeholder: "Filter", "aria-label": "Filter the log", oninput: () => draw() });
  const follow = check("Follow", true, () => draw());
  view.setAttribute("aria-label", "What to show");
  robot.setAttribute("aria-label", "Robot to show");

  function updateFollow() {
    follow.box.checked = out.scrollHeight - out.scrollTop - out.clientHeight < 20;
  }

  function shownLines() {
    const word = filter.value.toLowerCase();
    const lines = view.value === "requests" ? live.log.requests : live.log.full;
    return lines.map((line) => line.replace(colorCodes, "")).filter((line) =>
      line.toLowerCase().includes(word) && line.includes(robot.value) && (view.value !== "problems" || problem.test(line)));
  }

  function draw() {
    const filtered = filter.value || robot.value || view.value === "problems";
    const text = shownLines().join("\n") || (filtered ? "Nothing matches." : "Nothing yet. Say something to Vector.");
    const following = follow.box.checked;
    if (out.textContent !== text) {
      out.textContent = text;
    }
    if (following) {
      out.scrollTop = out.scrollHeight;
    }
  }

  function save() {
    const url = URL.createObjectURL(new Blob([shownLines().join("\n") + "\n"], { type: "text/plain" }));
    h("a", { href: url, download: "wire-pod-log.txt" }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  let drawnRobots = "";
  listen("robots", (bots) => {
    const options = [["", "All robots"], ...bots.map((b) => [b.esn, b.name || b.esn])];
    if (JSON.stringify(options) !== drawnRobots) {
      drawnRobots = JSON.stringify(options);
      setOptions(robot, options, robot.value);
    }
  }, signal);
  listen("log", draw, signal);
  requestAnimationFrame(draw);
  return panel("Log",
    h("div.line.logbar", {}, view, robot, filter, follow.el,
      button("Copy", () => attempt("Copying log", () => copy(shownLines().join("\n")))),
      button("Download", save)),
    out);
}
