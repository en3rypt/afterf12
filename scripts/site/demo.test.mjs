import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const site = new URL("../../site/", import.meta.url);
const html = readFileSync(new URL("index.html", site), "utf8");
const script = new vm.Script(readFileSync(new URL("demo.js", site), "utf8"), {
  filename: "site/demo.js",
});

// Only model the selectors and events demo.js uses. Read the real controls
// from the page so renaming a key or dropping a panel breaks the test.
function demo(mobile = false) {
  const nodes = [];
  const parents = [];
  function matches(node, selector) {
    if (selector.startsWith("#")) return node.attrs.id === selector.slice(1);
    if (selector.startsWith(".")) return node.classes.has(selector.slice(1));
    if (selector.startsWith("[")) {
      const [name, value] = selector.slice(1, -1).replaceAll('"', "").split("=");
      return name in node.attrs && (!value || node.attrs[name] === value);
    }
    return node.tag === selector;
  }
  function querySelectorAll(selector) {
    const parts = selector.split(" ");
    const last = parts.pop();
    return nodes.filter(node => (!this.tag || node.parents.includes(this)) &&
      matches(node, last) && parts.every(part => node.parents.some(p => matches(p, part))));
  }
  function querySelector(selector) {
    return this.querySelectorAll(selector)[0];
  }
  const document = { querySelector, querySelectorAll };
  for (const [, end, tag, raw] of html.matchAll(/<(\/?)([\w-]+)\b([^>]*)>/g)) {
    if (end) {
      assert.equal(parents.pop().tag, tag);
      continue;
    }
    const attrs = Object.fromEntries([...raw.matchAll(/([\w-]+)="([^"]*)"/g)]
      .map(([, key, value]) => [key, value]));
    const classes = new Set(attrs.class?.split(" "));
    const node = {
      tag, attrs, classes, parents: [...parents], querySelector, querySelectorAll,
      hidden: /\bhidden\b/.test(raw), disabled: /\bdisabled\b/.test(raw),
      dataset: Object.fromEntries(Object.entries(attrs)
        .filter(([k]) => k.startsWith("data-")).map(([k, v]) => [k.slice(5), v])),
      addEventListener(event, handler) { this[event] = handler; },
      getAttribute(key) { return attrs[key]; },
      setAttribute(key, value) { attrs[key] = String(value); },
      scrollIntoView() { this.scrolled = true; },
      classList: {
        toggle(key, enabled) { if (enabled) classes.add(key); else classes.delete(key); },
        contains(key) { return classes.has(key); },
      },
    };
    nodes.push(node);
    if (!["link", "meta", "img", "br", "hr", "input", "source"].includes(tag) &&
        !raw.endsWith("/")) parents.push(node);
  }
  let timer;
  script.runInNewContext({
    document,
    window: { matchMedia: () => ({ matches: mobile }) },
    setTimeout(callback) { assert.equal(timer, undefined); timer = callback; return 1; },
    clearTimeout(id) { if (id === 1) timer = undefined; },
  }, { timeout: 1000 });
  const $ = selector => document.querySelector(selector);
  return {
    $, all: selector => document.querySelectorAll(selector),
    press: key => $(`[data-key="${key}"]`).click(),
    title: () => $("#result-title").textContent,
    finish() { const callback = timer; timer = undefined; callback?.(); },
  };
}

test("tour switches both screenshots and the caption together", () => {
  const { $, all } = demo();
  assert.equal($(".switch").hidden, false);
  const views = all("#tour button");
  assert.deepEqual(views.map(v => v.dataset.view), ["deck", "editor", "request"]);
  for (const [i, view] of views.entries()) {
    view.click();
    assert.equal($("#tour").dataset.view, view.dataset.view);
    views.forEach(v => assert.equal(v.attrs["aria-pressed"], String(v === view)));
    for (const selector of [".phone img", ".mac img", "figcaption span"]) {
      const panels = all(selector);
      assert.equal(panels.length, views.length);
      panels.forEach((panel, j) => assert.equal(panel.hidden, j !== i));
    }
  }
});

for (const mobile of [true, false]) {
  test(`workday highlights the right keys and scrolls only on mobile (mobile=${mobile})`, () => {
    const { $, all } = demo(mobile);
    assert.equal($(".lab").hidden, false);
    const moments = all("[data-moment]");
    assert.deepEqual(moments.map(m => m.dataset.moment), ["project", "session", "meeting"]);
    for (const button of moments) {
      assert.equal(button.disabled, false);
      button.click();
      assert.equal($(".lab").dataset.scene, button.dataset.moment);
      assert.equal(Boolean($(".lab").scrolled), mobile);
      for (const key of all("[data-key]")) {
        assert.equal(key.classes.has("suggested"), key.dataset.scene === button.dataset.moment);
      }
    }
  });
}

test("key feedback survives a pending test run and rapid switching", () => {
  const { $, press, title, finish } = demo();
  press("start");
  assert.match(title(), /site is ready/);
  press("git");
  assert.match(title(), /db-migration/);
  press("sessions");
  assert.match(title(), /npm test/);
  press("tests");
  press("tests");
  const tests = $('[data-key="tests"]');
  assert.equal(tests.attrs["aria-busy"], "true");
  press("mic");
  finish();
  assert.match(title(), /muted/);
  assert.equal(tests.attrs["aria-busy"], "false");
  assert.equal($("#test-label").textContent, "24 passed");
  press("mic");
  assert.match(title(), /Mic on/);
  press("tests");
  finish();
  assert.match(title(), /24 tests passed/);
});

test("volume bottoms out and reset cancels pending feedback", () => {
  const { $, press, title, finish } = demo();
  for (let i = 0; i < 10; i++) press("quieter");
  assert.equal(title(), "Volume: 0%");
  press("mic");
  press("tests");
  $("#reset").click();
  finish();
  assert.equal($("#test-label").textContent, "Run tests");
  assert.equal($("#mic-label").textContent, "Mic on");
  assert.equal($(".lab").dataset.scene, "project");
  press("quieter");
  assert.equal(title(), "Volume: 40%");
});
