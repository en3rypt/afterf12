// The showcase only simulates actions. It does not pair with the Mac app.
const tour = document.querySelector("#tour");
const views = tour.querySelectorAll("button");
const panels = [".mac img", ".phone img", "figcaption span"].map(selector =>
  tour.querySelectorAll(selector)
);

views.forEach((button, index) => {
  button.addEventListener("click", () => {
    tour.dataset.view = button.dataset.view;
    views.forEach(view => view.setAttribute("aria-pressed", view === button));
    for (const panel of panels) {
      panel.forEach((item, i) => { item.hidden = i !== index; });
    }
  });
});
tour.querySelector(".switch").hidden = false;

const lab = document.querySelector(".lab");
const moments = document.querySelectorAll("[data-moment]");
const keys = lab.querySelectorAll("[data-key]");
const tests = lab.querySelector('[data-key="tests"]');
const mic = lab.querySelector('[data-key="mic"]');
const testLabel = document.querySelector("#test-label");
const hints = {
  project: ["Try “Run tests”.", "Tap a key to see what it does."],
  session: ["One session is waiting.", "Tap Sessions to see what Claude Code wants to run."],
  meeting: ["Your slides are on screen.", "Try the mic and volume controls without leaving the presentation."],
};
let volume = 48;
let testTimer;

function report(title, body) {
  document.querySelector("#result-title").textContent = title;
  document.querySelector("#result-body").textContent = body;
}

function selectMoment(scene, selected) {
  lab.dataset.scene = scene;
  moments.forEach(button => button.setAttribute("aria-pressed", button.dataset.moment === scene));
  keys.forEach(key => {
    key.classList.toggle("suggested", key.dataset.scene === scene);
    key.classList.toggle("chosen", key === selected);
  });
  if (!selected) report(...hints[scene]);
}

function setMuted(muted) {
  mic.setAttribute("aria-pressed", muted);
  document.querySelector("#mic-label").textContent = muted ? "Mic muted" : "Mic on";
}

function setTestLabel(text) {
  testLabel.textContent = text;
  tests.setAttribute("aria-busy", Boolean(testTimer));
  tests.setAttribute("aria-label", text === "Run tests" ? text : `Run tests: ${text}`);
}

function runTests() {
  if (testTimer) {
    report("Running tests…", "The sample suite is still running.");
    return;
  }
  report("Running tests…", "Watch the key for the result.");
  testTimer = setTimeout(() => {
    testTimer = undefined;
    setTestLabel("24 passed");
    // A visitor may already be exploring another part of the workday.
    if (tests.classList.contains("chosen")) {
      report("24 tests passed.", "The result stays on the key. Tap it again to rerun the sample.");
    }
  }, 1100);
  setTestLabel("Running…");
}

const actions = {
  start() {
    report("Your site is ready.", "The Start project macro opened the editor and terminal, started the server and opened the site on port 3000.");
  },
  tests: runTests,
  git() {
    report("feature/db-migration", "Five files changed. Your branch is two commits ahead and one behind.");
  },
  sessions() {
    report("Run npm test?", "Claude Code is waiting in the web project. On a trusted device you can approve, deny, or answer on the Mac.");
  },
  mic() {
    const muted = mic.getAttribute("aria-pressed") !== "true";
    setMuted(muted);
    report(muted ? "Mic muted." : "Mic on.", "Tap the mic again to switch it back.");
  },
  quieter() {
    volume = Math.max(0, volume - 8);
    report(`Volume: ${volume}%`, volume ? "Tap Quieter again to lower the volume." : "At minimum. Reset the demo to start again.");
  },
};

function reset() {
  clearTimeout(testTimer);
  testTimer = undefined;
  volume = 48;
  setTestLabel("Run tests");
  setMuted(false);
  selectMoment("project");
}

moments.forEach(button => {
  button.disabled = false;
  button.addEventListener("click", () => {
    selectMoment(button.dataset.moment);
    if (window.matchMedia("(max-width: 820px)").matches) {
      lab.scrollIntoView({ block: "nearest" });
    }
  });
});
keys.forEach(key => {
  key.addEventListener("click", () => {
    selectMoment(key.dataset.scene, key);
    actions[key.dataset.key]();
  });
});
document.querySelector("#reset").addEventListener("click", reset);
reset();
lab.hidden = false;
