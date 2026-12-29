import { del, get, patch, post } from "./api.js";
import { ask, attempt, button, check, h, panel, row, select, setOptions } from "./ui.js";

export const providers = [["", "Off"], ["openai", "OpenAI"], ["together", "Together"], ["houndify", "Houndify"], ["custom", "Custom (Ollama, etc.)"]];
const voices = ["cedar", "marin", "alloy", "ash", "ballad", "coral", "echo", "sage", "shimmer", "verse"].map((v) => [v, v[0].toUpperCase() + v.slice(1)]);
const defaults = { openai: "gpt-6-luna", together: "Llama 3 70B" };
const servers = [["http://localhost:11434/v1", "Ollama, next to wire-pod"], ["http://localhost:1234/v1", "LM Studio, next to wire-pod"], ["other", "Another address"]];
const dated = /-(\d{4}|\d{4}-\d{2}-\d{2}|preview)$/;

const hints = {
  "": ["Vector won't answer \"I have a question\"."],
  openai: ["Get a key at ", "https://platform.openai.com/api-keys"],
  together: ["Get a key at ", "https://api.together.ai/settings/api-keys"],
  houndify: ["Make a free client for an ID and key at ", "https://www.houndify.com"],
  custom: ["Works with any OpenAI-compatible server. Ollama and LM Studio don't need a key."],
};

export async function knowledgePage(root, signal) {
  const { knowledge: kg } = await get("/config", signal);
  let start = kg.provider;
  let hasKey = kg.has_key;
  let wanted = kg.model;
  let request = 0;
  const provider = select(providers, start, () => {
    const same = provider.value === start;
    key.value = "";
    wanted = same ? kg.model : "";
    otherModel.value = "";
    draw();
    loadModels();
  });
  const text = (value, props) => h("input", { type: "text", value: value || "", autocomplete: "off", spellcheck: "false", ...props });
  const key = text("", { onchange: () => loadModels() });
  const id = text(kg.client_id);
  const known = servers.some(([url]) => url === kg.endpoint);
  const server = select(servers, known ? kg.endpoint : kg.endpoint ? "other" : servers[0][0], () => {
    draw();
    loadModels();
  });
  const endpoint = text(known ? "" : kg.endpoint, { placeholder: "http://192.168.1.10:11434/v1", onchange: () => {
    draw();
    loadModels();
  } });
  const model = select([], "", () => {
    wanted = model.value === "other" ? "" : model.value;
    drawModel();
    if (model.value === "other") {
      otherModel.focus();
    }
  });
  const otherModel = text("", { placeholder: "Model name", "aria-label": "Model name" });
  const note = h("div.note", { role: "status" });
  const prompt = h("textarea", { rows: 4, value: kg.prompt, placeholder: "You are a helpful, animated robot called Vector. Keep the response concise yet informative." });
  const voice = select(voices, kg.voice || "cedar");
  const fallback = check("Also ask when a normal voice command isn't understood", kg.answer_unmatched);
  const commands = check("Let it play animations and take photos while answering", kg.actions, () => draw());
  const chat = check("Remember the conversation, and let it ask follow-up questions", kg.remember_chats);
  const english = check("Use this voice for English too", kg.voice_with_english);

  const refresh = button("Refresh", () => loadModels());
  const rows = {
    id: row("Client ID", id),
    server: row("Server", server),
    endpoint: row("Address", endpoint),
    key: row("API key", key),
    model: row("Model", h("div.line", {}, model, refresh, otherModel), note),
  };
  rows.model.querySelector("label").htmlFor = model.id = "kg-model";
  model.classList.add("grow");
  const hint = h("p.note");
  const speech = row("OpenAI voice", voice, "Used when the speech-to-text language isn't English.");
  const llm = panel("Behavior", row("Prompt", prompt, "Leave blank for the default."), commands.el, chat.el, speech, english.el);

  const isLLM = () => !["", "houndify"].includes(provider.value);
  const address = () => server.value === "other" ? endpoint.value.trim() : server.value;

  const keySaved = () => hasKey && provider.value === start && (provider.value !== "custom" || address() === kg.endpoint);

  function drawModel() {
    const other = isLLM() && model.value === "other";
    otherModel.hidden = !other;
    otherModel.required = other;
    model.required = provider.value === "custom";
  }

  function showModels(ids) {
    const first = provider.value === "custom" ? ["", "Choose a model"] : ["", `Default (${defaults[provider.value]})`];
    const options = [first];
    const plain = ids.filter((m) => !dated.test(m));
    const old = ids.filter((m) => dated.test(m));
    if (wanted && !ids.includes(wanted)) {
      options.push([wanted, wanted]);
    }
    options.push(...plain.map((m) => [m, m]));
    if (old.length) {
      options.push(["Dated versions and previews", old.map((m) => [m, m])]);
    }
    options.push(["other", "Type a name..."]);
    setOptions(model, options, otherModel.value ? "other" : wanted);
    drawModel();
  }

  async function loadModels() {
    const current = ++request;
    if (!isLLM()) {
      return;
    }
    const custom = provider.value === "custom";
    showModels([]);
    if (custom ? !address() : !key.value.trim() && !keySaved()) {
      note.textContent = custom ? "Enter the address to see its models." : "Enter an API key to see every model.";
      return;
    }
    note.textContent = "Loading models...";
    let ids = [];
    let message = "";
    try {
      ids = await post("/knowledge/models", { provider: provider.value, key: key.value.trim(), endpoint: custom ? address() : "" });
      message = ids.length ? "" : "The server has no models.";
    } catch (e) {
      message = "Couldn't load models: " + e.message;
    }
    if (current === request && !signal.aborted) {
      showModels(ids);
      note.textContent = message;
    }
  }

  function draw() {
    const p = provider.value;
    const custom = p === "custom";
    rows.id.hidden = p !== "houndify";
    rows.key.hidden = p === "";
    rows.server.hidden = !custom;
    rows.endpoint.hidden = !custom || server.value !== "other";
    endpoint.required = !rows.endpoint.hidden;
    key.required = p !== "" && !custom && !keySaved();
    key.placeholder = keySaved() ? "Saved, type to replace it" : custom ? "Optional" : "";
    rows.model.hidden = !isLLM();
    llm.hidden = !isLLM();
    speech.hidden = english.el.hidden = p !== "openai";
    fallback.el.hidden = p === "";
    chat.box.disabled = !commands.box.checked;
    const [words, link] = hints[p];
    hint.replaceChildren(words, ...link ? [h("a", { href: link, target: "_blank", rel: "noopener" }, new URL(link).host.replace("www.", ""))] : []);
    drawModel();
  }

  const save = (e) => {
    e.preventDefault();
    const p = provider.value;
    attempt("Saving", async () => {
      const { knowledge } = await patch("/config", {
        knowledge: {
          provider: p,
          key: key.value.trim(),
          client_id: id.value.trim(),
          endpoint: p === "custom" ? address() : kg.endpoint,
          model: !isLLM() ? "" : model.value === "other" ? otherModel.value.trim() : model.value,
          prompt: prompt.value.trim(),
          voice: voice.value,
          voice_with_english: p === "openai" && english.box.checked,
          answer_unmatched: p !== "" && fallback.box.checked,
          actions: isLLM() && commands.box.checked,
          remember_chats: isLLM() && commands.box.checked && chat.box.checked,
        },
      });
      Object.assign(kg, knowledge);
      start = kg.provider;
      hasKey = kg.has_key;
      key.value = "";
      draw();
    }, e.submitter);
  };

  root.append(
    h("div.head", {}, h("h1", {}, "Knowledge"), h("span.dim", {}, "Who answers when you say \"Hey Vector, I have a question\".")),
    h("form", { onsubmit: save },
      h("div.duo", {}, panel("Provider", row("Provider", provider), rows.id, rows.server, rows.endpoint, rows.key, hint, rows.model, fallback.el), llm),
      h("div.bar", {}, h("button.main", { type: "submit" }, "Save"), button("Forget conversations", async () => {
        if (await ask("Forget every remembered conversation, for all robots?", "Forget")) {
          await attempt("Forgetting conversations", () => del("/knowledge/chats"));
        }
      }))),
  );
  draw();
  loadModels();
}
