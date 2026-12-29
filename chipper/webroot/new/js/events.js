import { status } from "./ui.js";

const maxRequests = 50;
const maxFull = 1000;
const retryDelay = 3000;

export const live = { log: { requests: [], full: [] } };

const listeners = { log: new Set(), robots: new Set(), server: new Set(), tasks: new Set(), stim: new Set() };
let source = null;
let stimESN = "";
let lost = false;

export function listen(type, fn, signal) {
  listeners[type].add(fn);
  signal?.addEventListener("abort", () => listeners[type].delete(fn));
  if (live[type]) {
    fn(live[type]);
  }
}

function addLines(old, lines, max) {
  return [...old, ...lines].slice(-max);
}

function receive(type, data) {
  if (type === "log") {
    const old = data.replace ? { requests: [], full: [] } : live.log;
    live.log = { requests: addLines(old.requests, data.requests, maxRequests), full: addLines(old.full, data.full, maxFull) };
  } else if (type !== "stim") {
    live[type] = data;
  }
  listeners[type].forEach((fn) => fn(type === "stim" ? data : live[type]));
}

function connect() {
  source?.close();
  const current = new EventSource("/api/v1/events" + (stimESN ? "?" + new URLSearchParams({ stim: stimESN }) : ""));
  source = current;
  for (const type of Object.keys(listeners)) {
    current.addEventListener(type, (e) => {
      if (source === current) {
        receive(type, JSON.parse(e.data));
      }
    });
  }
  current.onopen = () => {
    if (lost) {
      lost = false;
      status("Connected to wire-pod again");
    }
  };
  current.onerror = () => {
    if (source !== current) {
      return;
    }
    lost = true;
    status("Can't reach wire-pod, trying again...", true);
    if (current.readyState === EventSource.CLOSED) {
      setTimeout(() => source === current && connect(), retryDelay);
    }
  };
}

function disconnect() {
  source?.close();
  source = null;
}

export function watchStim(esn) {
  if (stimESN !== esn) {
    stimESN = esn;
    if (source) {
      connect();
    }
  }
}

export function startEvents() {
  const update = () => {
    if (document.hidden) {
      disconnect();
    } else if (!source) {
      connect();
    }
  };
  document.addEventListener("visibilitychange", update);
  window.addEventListener("pagehide", disconnect);
  window.addEventListener("pageshow", update);
  update();
}

export function waitForTask(name, task, onupdate, signal) {
  if (task.state === "done") {
    return Promise.resolve(task);
  }
  return new Promise((resolve, reject) => {
    const done = new AbortController();
    const stop = (settle, value) => {
      done.abort();
      settle(value);
    };
    signal.addEventListener("abort", () => stop(reject, new DOMException("Left the page", "AbortError")));
    listen("tasks", (tasks) => {
      const now = tasks[name];
      if (!now || now.id < task.id || done.signal.aborted) {
        return;
      }
      if (now.state === "running") {
        onupdate(now.message);
      } else if (now.state === "done") {
        stop(resolve, now);
      } else {
        stop(reject, Object.assign(new Error(now.message), { code: now.code }));
      }
    }, done.signal);
  });
}
