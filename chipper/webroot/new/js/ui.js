export function h(spec, props = {}, ...kids) {
  const [tag, ...classes] = spec.split(".");
  const el = document.createElement(tag);
  if (classes.length) {
    el.className = classes.join(" ");
  }
  for (const [key, value] of Object.entries(props)) {
    if (value === undefined || value === null || value === false) {
      continue;
    }
    if (key.startsWith("on")) {
      el.addEventListener(key.slice(2), value);
    } else if (key === "value" || key === "checked" || key === "disabled") {
      el[key] = value;
    } else {
      el.setAttribute(key, value === true ? "" : value);
    }
  }
  el.append(...kids.flat(Infinity).filter((k) => k !== null && k !== undefined && k !== false));
  return el;
}

export function status(message, bad = false) {
  const el = document.getElementById("status-msg");
  el.textContent = message;
  el.title = message;
  el.classList.toggle("bad", bad);
}

export async function attempt(label, fn, el) {
  status(label + "...");
  if (el) {
    el.disabled = true;
  }
  try {
    const result = await fn();
    status(label + ": done");
    return { ok: true, result };
  } catch (e) {
    if (e.name !== "AbortError") {
      status(label + " failed: " + e.message, true);
    }
    return { ok: false };
  } finally {
    if (el) {
      el.disabled = false;
    }
  }
}

export function button(text, onclick, kind) {
  return h(kind ? "button." + kind : "button", { type: "button", onclick }, text);
}

export function panel(title, ...kids) {
  return h("fieldset", {}, h("legend", {}, title), kids);
}

let rowId = 0;

export function row(label, control, note) {
  control.id ||= "f" + ++rowId;
  return h("div.row", {}, h("label", { for: control.id }, label), control, note && h("div.note", {}, note));
}

export function setOptions(el, options, value) {
  const option = ([v, text]) => h("option", { value: v }, text);
  const flat = options.flatMap((o) => Array.isArray(o[1]) ? o[1] : [o]);
  el.replaceChildren(...options.map((o) => Array.isArray(o[1]) ? h("optgroup", { label: o[0] }, o[1].map(option)) : option(o)));
  if (value !== undefined && value !== null && !flat.some(([v]) => String(v) === String(value))) {
    el.append(h("option", { value }, value || "(not set)"));
  }
  el.value = String(value ?? "");
}

export function select(options, value, onchange) {
  const el = h("select", { onchange });
  setOptions(el, options, value);
  return el;
}

export function listEditor(values, label, props = {}) {
  const rows = h("div.list");
  const changed = () => rows.dispatchEvent(new Event("input", { bubbles: true }));
  const add = (value = "") => {
    const input = h("input.grow", {
      type: "text",
      value,
      "aria-label": label,
      ...props,
      onkeydown: (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          add().focus();
        }
      },
    });
    const line = h("div.line", {}, input, button("Remove", () => {
      line.remove();
      if (!rows.children.length) {
        add();
      }
      changed();
    }));
    rows.append(line);
    return input;
  };
  (values.length ? values : [""]).forEach((v) => add(v));
  return {
    el: rows,
    add: (value) => {
      const blank = [...rows.querySelectorAll("input")].find((i) => !i.value);
      if (blank) {
        blank.value = value;
      } else {
        add(value);
      }
      changed();
    },
    more: () => add().focus(),
    values: () => [...rows.querySelectorAll("input")].map((i) => i.value.trim()).filter(Boolean),
  };
}

export function check(label, checked, onchange) {
  const box = h("input", { type: "checkbox", checked, onchange });
  return { box, el: h("label.check", {}, box, h("span", {}, label)) };
}

export function eyes(color, awake, big) {
  const el = h("span.eyes" + (big ? ".big" : "") + (awake ? "" : ".asleep"), { "aria-hidden": "true" });
  if (color) {
    el.style.setProperty("--eye", color);
  }
  return el;
}

function dialog(message, build) {
  return new Promise((resolve) => {
    const box = h("dialog", {});
    box.addEventListener("close", () => {
      box.remove();
      resolve(box.result ?? null);
    });
    const finish = (value) => {
      box.result = value;
      box.close();
    };
    box.append(h("p", {}, message), build(finish));
    document.body.append(box);
    box.showModal();
  });
}

export function ask(message, action) {
  return dialog(message, (finish) => h("div.line", {}, button("Cancel", () => finish(null)), button(action, () => finish(true), "main")));
}

export function askText(message, value, action) {
  return dialog(message, (finish) => {
    const input = h("input.wide", { type: "text", value, "aria-label": message });
    return h("form", {
      onsubmit: (e) => {
        e.preventDefault();
        finish(input.value.trim());
      },
    }, input, h("div.line", {}, button("Cancel", () => finish(null)), h("button.main", { type: "submit" }, action)));
  });
}

export async function copy(text) {
  if (navigator.clipboard && window.isSecureContext) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const area = h("textarea", { value: text });
  document.body.append(area);
  area.select();
  const ok = document.execCommand("copy");
  area.remove();
  if (!ok) {
    throw new Error("the browser didn't allow it");
  }
}

export function ago(secs) {
  if (secs < 0) {
    return "not seen yet";
  }
  for (const [size, unit] of [[86400, "d"], [3600, "h"], [60, "m"]]) {
    if (secs >= size) {
      return Math.floor(secs / size) + unit + " ago";
    }
  }
  return secs + "s ago";
}

export function duration(secs) {
  const units = [["d", Math.floor(secs / 86400)], ["h", Math.floor(secs / 3600) % 24], ["m", Math.floor(secs / 60) % 60]].filter(([, n]) => n);
  return units.slice(0, 2).map(([unit, n]) => n + unit).join(" ") || "under a minute";
}
