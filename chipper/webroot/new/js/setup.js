import { del, get, post } from "./api.js";
import { live, waitForTask } from "./events.js";
import { button, h, panel, row, select } from "./ui.js";

const phoneSetup = "https://wp.pvic.xyz";
const troubleshooting = "https://github.com/kercre123/wire-pod/wiki/Troubleshooting";
const openNetwork = 0;

const link = (href, text) => h("a", { href, target: "_blank", rel: "noopener" }, text);
const steps = (...lines) => h("ol", {}, lines.map((line) => h("li", {}, line)));

export function setupPage(root, signal) {
  const box = h("div.setup", { "aria-live": "polite" });
  let bluetoothOn = false;

  function show(...content) {
    box.replaceChildren(...content);
  }

  async function work(message, action, next, failed = showError) {
    show(h("p", {}, message));
    let result;
    try {
      result = await action();
    } catch (e) {
      if (!signal.aborted) {
        failed(e);
      }
      return;
    }
    if (!signal.aborted) {
      next(result);
    }
  }

  function showError(e) {
    show(h("p.bad", {}, "That didn't work: " + e.message), h("div.line", {}, button("Start over", startOver, "main")));
  }

  function startOver() {
    work("Restarting Bluetooth...", () => post("/setup/ble/stop"), startBluetooth, startBluetooth);
  }

  function startBluetooth() {
    work("Starting Bluetooth...", () => post("/setup/ble/start"), () => {
      bluetoothOn = true;
      showInstructions();
    }, showNoBluetooth);
  }

  function showNoBluetooth(e) {
    show(
      h("p", {}, "wire-pod can't use Bluetooth on this machine: " + e.message),
      h("p", {}, "You can set Vector up from any phone or computer with Bluetooth at ", link(phoneSetup, phoneSetup.replace("https://", "")), "."),
      h("div.line", {}, button("Try again", startBluetooth)),
    );
  }

  function showInstructions(...before) {
    show(
      ...before,
      steps("Place Vector on the charger.", "Double press his button. A key should appear on his screen.", "Press Find robots."),
      h("div.line", {}, button("Find robots", () => findRobots(), "main")),
    );
  }

  function findRobots(notice) {
    work("Looking for robots...", () => post("/setup/ble/scan"), (robots) => {
      show(
        h("p.bad", {}, notice),
        h("p", {}, robots.length ? "Which one is yours?" : "No robots found. Make sure the key is on his screen, then look again."),
        h("div.line", {}, robots.map((robot) => button(robot.name, () => connect(robot), "main")), button("Look again", () => findRobots())),
      );
    });
  }

  function connect(robot) {
    work(`Connecting to ${robot.name}...`, () => post("/setup/ble/connect", { id: robot.id }), askPin);
  }

  function askPin() {
    const pin = h("input", { type: "text", inputmode: "numeric", autocomplete: "off", maxlength: 6, pattern: "[0-9]{6}", required: true });
    show(h("form", {
      onsubmit: (e) => {
        e.preventDefault();
        work("Checking the PIN...", () => post("/setup/ble/pin", { pin: pin.value }), checkRobot, (error) => {
          if (error.code === "wrong_pin") {
            findRobots("That PIN wasn't right. Double press his button if the key is gone, then pick him again.");
          } else {
            showError(error);
          }
        });
      },
    }, row("PIN", pin, "It's on Vector's screen."), h("div.line", {}, h("button.main", { type: "submit" }, "Continue"))));
    pin.focus();
  }

  function checkRobot() {
    work("Checking the robot...", () => get("/setup/ble/robot"), ({ state, wifi }) => {
      if (!wifi) {
        findNetworks();
      } else if (state === "in_recovery_prod" || state === "in_recovery_dev") {
        update();
      } else if (state === "in_firmware_nonep") {
        showInstructions(
          h("p", {}, "His firmware doesn't work with wire-pod. Put him in recovery mode first:"),
          steps("Place Vector on the charger.", "Hold his button for 15 seconds. He turns off, but keep holding until he turns back on."),
          h("p", {}, "Then pair with him again:"),
        );
      } else if (state === "in_firmware_dev") {
        showDevSetup();
      } else {
        logIn();
      }
    });
  }

  function findNetworks() {
    work("Looking for Wi-Fi networks...", () => post("/setup/ble/wifi/scan"), (found) => {
      const names = new Set();
      const networks = found.filter((n) => {
        const isNew = n.ssid && !names.has(n.ssid);
        names.add(n.ssid);
        return isNew;
      });
      askNetwork(networks);
    });
  }

  function askNetwork(networks, chosen = 0, notice = "") {
    if (!networks.length) {
      show(h("p", {}, "He can't see any Wi-Fi networks."), h("div.line", {}, button("Look again", findNetworks)));
      return;
    }
    const password = h("input", { type: "text", autocomplete: "off", spellcheck: "false" });
    const passwordRow = row("Password", password);
    const network = select(networks.map((n, i) => [i, n.ssid + (n.authtype === openNetwork ? " (open)" : "")]), chosen, () => draw());
    const draw = () => {
      passwordRow.hidden = networks[network.value].authtype === openNetwork;
      password.required = !passwordRow.hidden;
    };
    draw();
    show(h("form", {
      onsubmit: (e) => {
        e.preventDefault();
        const { ssid, authtype } = networks[network.value];
        const body = { ssid, authtype, password: password.required ? password.value : "" };
        work(`Connecting Vector to ${ssid}...`, () => post("/setup/ble/wifi", body), checkRobot, (error) => {
          if (error.code === "wifi_failed") {
            askNetwork(networks, network.value, "He couldn't connect. The password is probably wrong.");
          } else {
            showError(error);
          }
        });
      },
    },
      notice && h("p.bad", {}, notice),
      row("Network", network),
      passwordRow,
      h("div.line", {}, h("button.main", { type: "submit" }, "Connect"), button("Look again", findNetworks)),
    ));
  }

  function update() {
    work("Starting the update...", () => post("/setup/ble/ota"), watchUpdate);
  }

  function watchUpdate(task) {
    const message = h("p", {}, task.message);
    show(
      h("p", {}, "Vector is getting the firmware he needs for wire-pod. This takes a few minutes. Keep him on the charger."),
      message,
      h("div.line", {}, button("Cancel", () => work("Cancelling...", () => del("/setup/ble/ota"), startOver, startOver))),
    );
    waitForTask("ota", task, (text) => {
      message.textContent = text;
    }, signal).then(() => {
      showInstructions(h("p", {}, "The update is done, and he'll restart now. When his face is back, pair with him again to finish:"));
    }).catch((e) => {
      if (!signal.aborted && e.code !== "cancelled") {
        showError(e);
      }
    });
  }

  function showDevSetup() {
    show(
      h("p", {}, "This is a dev robot, so wire-pod has to copy some files to him over SSH first. His screen goes blank for a bit."),
      h("div.line", {}, button("Copy the files", () => work("Starting SSH setup...", () => post("/setup/ble/ssh"), watchSSH), "main"), button("Already done, skip", logIn)),
    );
  }

  function watchSSH({ ip, task }) {
    const message = h("p", {}, task.message);
    show(message);
    waitForTask("ssh", task, (text) => {
      message.textContent = text;
    }, signal).then(() => {
      showInstructions(h("p", {}, "The files are on the robot, and he'll restart now. When his face is back, pair with him to finish:"));
    }).catch((e) => {
      if (signal.aborted) {
        return;
      }
      if (e.code === "ssh_key_rejected") {
        show(h("p", {}, "The usual dev SSH key didn't work on this robot. Choose his own key to continue."), sshForm(ip, true));
      } else {
        showError(e);
      }
    });
  }

  function sshForm(address, needsKey) {
    const ip = h("input", { type: "text", value: address, placeholder: "192.168.1.150", required: true });
    const key = h("input", { type: "file", required: needsKey });
    return h("form", {
      onsubmit: async (e) => {
        e.preventDefault();
        const text = key.files.length ? await key.files[0].text() : "";
        work("Starting SSH setup...", () => post("/setup/ssh", { ip: ip.value.trim(), key: text }), watchSSH);
      },
    }, row("IP address", ip), row("SSH key", key, needsKey ? "" : "Only needed if he doesn't use the usual dev key."), h("div.line", {}, h("button", { type: "submit" }, "Copy the files")));
  }

  function logIn() {
    work("Logging Vector in to wire-pod...", () => post("/setup/ble/authenticate"), finish, (e) => {
      show(
        h("p.bad", {}, `Logging in failed: ${e.message}.`),
        h("p", {}, "Wait about 15 seconds and try again. If it keeps happening, see the ", link(troubleshooting, "troubleshooting guide"), "."),
        h("div.line", {}, button("Try again", logIn, "main"), button("Start over", startOver)),
      );
    });
  }

  function finish() {
    work("He's logged in! Waking him up...", () => post("/setup/ble/finish"), () => {
      bluetoothOn = false;
      show(h("p", {}, "Vector is all set up."), h("div.line", {}, h("a", { href: "#/robots" }, "See your robots"), button("Add another robot", startBluetooth)));
    });
  }

  signal.addEventListener("abort", () => {
    if (bluetoothOn && live.tasks?.ota?.state !== "running") {
      post("/setup/ble/stop").catch(() => {});
    }
  });

  root.append(
    h("div.head", {}, h("h1", {}, "Add a robot")),
    h("div.duo", {},
      panel("Bluetooth setup", box),
      panel("Dev robots without Bluetooth", h("p.note", {}, "For OSKR and dev robots, when wire-pod can't pair with him."), sshForm("", false))),
  );
  if (live.tasks?.ota?.state === "running") {
    bluetoothOn = true;
    watchUpdate(live.tasks.ota);
  } else if (live.tasks?.ssh?.state === "running") {
    watchSSH({ ip: "", task: live.tasks.ssh });
  } else {
    startBluetooth();
  }
}
