import { attempt, button, check, h, panel, status } from "./ui.js";

const resendInterval = 300;
const wheels = {
  "": [0, 0],
  w: [140, 140],
  s: [-150, -150],
  a: [-150, 150],
  d: [150, -150],
  wa: [100, 190],
  wd: [190, 100],
  as: [-100, -190],
  sd: [-190, -100],
};

export async function driveTab(body, signal, api) {
  await api.get("battery", signal);
  const held = new Set();
  let control = false;
  let keyboard = false;
  let camera = false;
  let sending = false;

  function motion() {
    const y = held.has("w") === held.has("s") ? "" : held.has("w") ? "w" : "s";
    const x = held.has("a") === held.has("d") ? "" : held.has("a") ? "a" : "d";
    const key = x + y === "aw" ? "wa" : x + y === "dw" ? "wd" : x + y === "ds" ? "sd" : x + y;
    const [left, right] = wheels[key];
    return { left, right, lift: (held.has("r") - held.has("f")) * 2, head: (held.has("t") - held.has("g")) * 2 };
  }

  async function update() {
    if (sending) {
      return;
    }
    sending = true;
    try {
      let sent = "";
      while (sent !== JSON.stringify(motion())) {
        const next = motion();
        await api.post("drive", next);
        sent = JSON.stringify(next);
      }
    } catch (e) {
      status("Motors: " + e.message, true);
      held.clear();
    } finally {
      sending = false;
    }
  }

  const resend = setInterval(() => held.size && update(), resendInterval);
  signal.addEventListener("abort", () => clearInterval(resend));

  function press(key, down) {
    if (down && !control) {
      return;
    }
    if (down !== held.has(key)) {
      down ? held.add(key) : held.delete(key);
      update();
    }
  }

  function release() {
    if (held.size) {
      held.clear();
      update();
    }
  }

  const padButton = (key, label, name) => h("button", {
    type: "button",
    title: name,
    "aria-label": name,
    onpointerdown: (e) => {
      e.target.setPointerCapture(e.pointerId);
      press(key, true);
    },
    onlostpointercapture: () => press(key, false),
    oncontextmenu: (e) => e.preventDefault(),
  }, label);

  const mirror = check("Mirror mode (show his camera on his face)", false, async () => {
    const { ok } = await attempt("Mirror mode", () => api.put("mirror", { enabled: mirror.box.checked }));
    if (!ok) {
      mirror.box.checked = !mirror.box.checked;
    }
  });
  const keys = check("Use the keyboard", false, () => {
    keyboard = keys.box.checked;
    release();
    keys.box.blur();
  });
  const text = h("input.grow", { type: "text", maxlength: 599, placeholder: "Something to say", "aria-label": "Text to say", required: true });
  const file = h("input.grow", { type: "file", accept: "audio/*", "aria-label": "Audio file", required: true });

  const locked = h("div", {},
    panel("Motors",
      h("div.pads", {},
        h("div.pad", {}, h("span"), padButton("w", "W", "Forward"), h("span"), padButton("a", "A", "Turn left"), padButton("s", "S", "Backward"), padButton("d", "D", "Turn right")),
        h("div.pad.one", {}, padButton("r", "Lift + R", "Lift up"), padButton("f", "Lift - F", "Lift down")),
        h("div.pad.one", {}, padButton("t", "Head + T", "Head up"), padButton("g", "Head - G", "Head down"))),
      keys.el, mirror.el),
    panel("Speech and audio",
      h("form.line", {
        onsubmit: (e) => {
          e.preventDefault();
          attempt("Speaking", () => api.post("say", { text: text.value }));
        },
      }, text, h("button", { type: "submit" }, "Say it")),
      h("form.line", {
        onsubmit: (e) => {
          e.preventDefault();
          attempt("Playing audio", async () => api.postFile("audio", await toWav(file.files[0])), e.submitter);
        },
      }, file, h("button", { type: "submit" }, "Play it"))));

  const controlButton = button("Take control", async () => {
    if (control) {
      await letGo();
      return;
    }
    const { ok } = await attempt("Taking control", () => api.put("control"), controlButton);
    if (signal.aborted) {
      api.del("control").catch(() => {});
      return;
    }
    setControl(ok);
  }, "main");

  function setControl(on) {
    control = on;
    controlButton.textContent = on ? "Release control" : "Take control";
    controlButton.setAttribute("aria-pressed", on);
    locked.querySelectorAll("button, input").forEach((el) => {
      el.disabled = !on;
    });
  }

  async function letGo() {
    release();
    if (mirror.box.checked) {
      mirror.box.checked = false;
      api.put("mirror", { enabled: false }).catch(() => {});
    }
    setControl(false);
    await attempt("Releasing control", () => api.del("control"));
  }

  const view = h("div.cam", {}, "Camera is off");
  const cameraButton = button("Start camera", () => setCamera(!camera));

  function setCamera(on) {
    camera = on;
    view.querySelector("img")?.setAttribute("src", "");
    cameraButton.textContent = on ? "Stop camera" : "Start camera";
    view.replaceChildren(on ? h("img", {
      src: api.url("camera"),
      alt: "Robot camera",
      onerror: () => {
        if (camera) {
          setCamera(false);
          status("Camera: no picture from the robot", true);
        }
      },
    }) : "Camera is off");
  }

  const onKey = (down) => (e) => {
    const key = e.key.toLowerCase();
    if (!keyboard || !/^[wasdrftg]$/.test(key) || e.ctrlKey || e.metaKey || e.altKey || (down && e.target.matches("input[type=text], textarea, select"))) {
      return;
    }
    e.preventDefault();
    press(key, down);
  };
  window.addEventListener("keydown", onKey(true), { signal });
  window.addEventListener("keyup", onKey(false), { signal });
  window.addEventListener("blur", release, { signal });
  document.addEventListener("visibilitychange", release, { signal });
  signal.addEventListener("abort", () => {
    if (camera) {
      setCamera(false);
    }
    if (control) {
      letGo();
    }
  });

  setControl(false);
  body.replaceChildren(h("div.cols", {},
    panel("Camera", view, h("div.line", {}, cameraButton)),
    panel("Control", h("div.line", {}, controlButton), h("p.note", {}, "Vector stops doing his own thing while you have control. Leaving this page gives it back.")),
    locked));
}

async function toWav(file) {
  const rate = 8000;
  const context = new AudioContext();
  const source = await context.decodeAudioData(await file.arrayBuffer()).finally(() => context.close());
  const offline = new OfflineAudioContext(1, Math.ceil(source.duration * rate), rate);
  const node = offline.createBufferSource();
  node.buffer = source;
  node.connect(offline.destination);
  node.start();
  const samples = (await offline.startRendering()).getChannelData(0);
  const view = new DataView(new ArrayBuffer(44 + samples.length * 2));
  const text = (at, s) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  text(0, "RIFF");
  view.setUint32(4, view.byteLength - 8, true);
  text(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  text(36, "data");
  view.setUint32(40, samples.length * 2, true);
  samples.forEach((s, i) => view.setInt16(44 + i * 2, Math.max(-1, Math.min(1, s)) * 0x7fff, true));
  return new Blob([view], { type: "audio/wav" });
}
