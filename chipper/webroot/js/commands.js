import { del, get, post, put } from "./api.js";
import { commandArgs, intentGroups, intentParams, luaSnippets } from "./data.js";
import { ask, attempt, button, check, h, listEditor, panel, row, select, status } from "./ui.js";

export async function commandsPage(root, signal) {
  let commands = [];
  let selected = null;
  let dirty = false;
  const body = h("tbody");
  const editor = h("div");
  root.append(
    h("div.head", {}, h("h1", {}, "Commands"), h("span.dim", {}, "Things you can say that make Vector or your computer do something."),
      h("a", { href: "https://github.com/kercre123/wire-pod/wiki/Custom-Intents", target: "_blank", rel: "noopener" }, "Guide")),
    h("div.split", {},
      h("div", {}, h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, "Name"), h("th", {}, "Say"))), body), h("div.line", {}, button("New command", () => choose(null)))),
      editor),
  );

  async function load() {
    commands = await get("/commands", signal);
  }

  function drawList() {
    const rows = commands.map((c) => h("tr.pick" + (c.id === selected ? ".on" : ""), { onclick: () => choose(c.id) },
      h("td", {}, h("a", {
        href: "#/commands",
        "aria-current": c.id === selected && "true",
        onclick: (e) => e.preventDefault(),
      }, c.name)), h("td.dim", {}, c.phrases.join(", "))));
    body.replaceChildren(...rows.length ? rows : [h("tr", {}, h("td", { colspan: 2 }, "No commands yet. Fill in the form to make one."))]);
  }

  async function choose(id) {
    if (dirty && !await ask("Throw away the changes to this command?", "Throw away")) {
      return;
    }
    selected = id;
    drawList();
    drawEditor();
  }

  function drawEditor() {
    dirty = false;
    const c = commands.find((command) => command.id === selected) || { phrases: [], arguments: [], parameter: {} };
    const input = (value, props) => h("input", { type: "text", value: value || "", ...props });
    const name = input(c.name, { required: true });
    const description = input(c.description, { required: true });
    const phrases = listEditor(c.phrases, "Phrase", { placeholder: "turn on the lights" });
    const intent = select(intentGroups, c.intent || "intent_greeting_hello", () => drawParam(""));
    const paramName = input(c.parameter.name);
    const paramValue = input(c.parameter.value);
    const paramRow = h("div");
    const manualRows = h("div", {}, row("Parameter", paramName), row("Value", paramValue));
    const manual = check("Set the parameter by hand", Boolean(c.parameter.name) && c.parameter.name !== intentParams[c.intent]?.[0], () => drawParam(""));
    let param = null;
    const drawParam = (value) => {
      const known = intentParams[intent.value];
      param = null;
      paramRow.replaceChildren();
      manualRows.hidden = !manual.box.checked;
      if (known && !manual.box.checked) {
        const [, label, kind] = known;
        param = Array.isArray(kind) ? select(kind, value || kind[0][0]) : h("input", { type: kind, min: kind === "number" && 1, value });
        paramRow.append(row(label, param));
      }
    };
    const params = () => {
      if (manual.box.checked) {
        return { name: paramName.value.trim(), value: paramValue.value.trim() };
      }
      const value = param ? param.value.trim() : "";
      return { name: value && intentParams[intent.value][0], value };
    };
    const exec = input(c.program, { placeholder: "/path/to/program" });
    const args = listEditor(c.arguments, "Argument");
    const picker = (label, options, pick) => {
      const el = select([["", label], ...options], "", () => {
        pick(el.value);
        el.value = "";
      });
      el.setAttribute("aria-label", label);
      return el;
    };
    const lua = h("textarea.mono", { rows: 7, spellcheck: "false", "aria-label": "Lua script", value: c.lua || "", placeholder: "assumeBehaviorControl(10)\nsayText(\"hello!\")" });

    const save = async (e) => {
      e.preventDefault();
      if (!phrases.values().length) {
        status("Add at least one phrase to say", true);
        phrases.el.querySelector("input").focus();
        return;
      }
      const data = {
        name: name.value.trim(),
        description: description.value.trim(),
        phrases: phrases.values(),
        intent: intent.value,
        parameter: params(),
        program: exec.value.trim(),
        arguments: args.values(),
        lua: lua.value,
      };
      const { ok, result } = await attempt("Saving command", () => selected ? put("/commands/" + selected, data) : post("/commands", data), e.submitter);
      if (ok) {
        selected = result.id;
        await load();
        drawList();
        drawEditor();
      }
    };
    const remove = async () => {
      if (!await ask(`Delete the command "${c.name}"?`, "Delete")) {
        return;
      }
      const { ok } = await attempt("Deleting command", () => del("/commands/" + selected));
      if (ok) {
        selected = null;
        await load();
        drawList();
        drawEditor();
      }
    };
    editor.replaceChildren(h("form", {
      onsubmit: save,
      oninput: () => {
        dirty = true;
      },
    },
      panel(selected ? c.name : "New command",
        row("Name", name),
        row("Description", description),
        row("When I say", phrases.el, button("Add a phrase", () => phrases.more())),
        row("Vector does", intent),
        paramRow),
      panel("Optional",
        row("Run program", exec),
        row("Arguments", args.el, h("div.line", {}, button("Add an argument", () => args.more()), picker("Insert a value...", commandArgs, (v) => args.add(v)))),
        row("Lua script", lua, picker("Insert a function...", luaSnippets, (v) => {
          lua.setRangeText(v, lua.selectionStart, lua.selectionEnd, "end");
          lua.focus();
        })),
        manual.el,
        manualRows),
      h("div.line", {}, h("button.main", { type: "submit" }, selected ? "Save changes" : "Add command"), selected && button("Delete", remove)),
    ));
    drawParam(c.parameter.value || "");
  }

  await load();
  drawList();
  drawEditor();
}
