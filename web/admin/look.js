// The Style view: the looks to start from, a sample deck that wears what is chosen, and the twelve settings of a style
// of one's own. A look is worn with one click; every change is saved at once and can be taken back.

import { el, newId } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { createMaker, SETTINGS } from './maker.js';
import { cannot, drawer, iconButton, limit, menu, said } from './parts.js';
import { createPhone } from './preview.js';
import { fillSample } from './sample.js';

const STEPS = 50; // of Undo
const LONGEST = 40; // letters of a style's name
const MAX_FILE = 16 * 1024; // bytes; the program takes no larger style
const TOO_LARGE = 'This file is too large for a style.';
const NO_STYLE = 'This isn\'t a style.';
const DRAWN = ['tide', 'mono', 'graphite']; // the looks the phone has in files of its own

const settingsOf = (style) => Object.fromEntries(SETTINGS.map((key) => [key, style[key]]));
const keyOf = (style) => JSON.stringify(SETTINGS.map((key) => style[key]));
const copy = (value) => structuredClone(value);
// A name a person or a file gave.
const named = (name) => el('span', { class: 'sy-nm', title: name }, el('bdi', {}, name));
const button = (text, onClick, attrs = {}) => el('button', { type: 'button', class: 'btn', onClick, ...attrs }, text);
const line = (picture, kind, ...kids) => el('div', { class: kind }, icon(picture), el('div', {}, ...kids));
// Off, but still there for the keyboard, which is then told why.
function able(control, on, why) {
  if (on) control.removeAttribute('aria-disabled');
  else control.setAttribute('aria-disabled', 'true');
  if (!on && why) control.setAttribute('aria-describedby', why);
  else control.removeAttribute('aria-describedby');
}
const off = (control) => control.getAttribute('aria-disabled') === 'true';
function swatch(colours) {
  const dot = el('i', { class: 'sy-swatch', 'aria-hidden': 'true' });
  if (colours) {
    dot.style.setProperty('--a', colours[0]);
    dot.style.setProperty('--b', colours[1]);
  }
  return dot;
}

export function mount(root, { api, config: given, save, describe }) {
  let config = given;
  config.styles ??= [];
  let alive = true;
  let looks = null; // the looks of the program, once it has said them
  let most = 12; // styles there can be
  let phones = null; // how many are paired, once known
  let looking = null; // the ID of an added style that is looked at and not worn
  let arrived = []; // what was changed in that file on arrival
  let refused = ''; // why the last file was not added
  let lost = ''; // why the looks could not be loaded
  let notes = []; // what the program changed of what is shown, so that it can be read
  let undrawn = false; // what is worn could not be drawn
  let renaming = null; // {id, field} while a name is changed
  let moved; // the setting that made the last change, if one did
  let epoch = 0; // counts what the preview was pointed at, so that a late answer changes nothing
  let wanted = null; // the newest look to draw
  let drawing = false;
  let swatching = false;
  const past = []; // {look, styles} as they were
  const future = [];
  const fresh = new Set(); // added from a file and not worn since
  const resolved = new Map(); // the settings as text → the program's answer, asked once
  const known = new Map(); // the settings as text → the two dots of the answer

  // --- What is worn, and what is shown ---

  const find = (id) => config.styles.find((style) => style.id === id);
  const full = () => config.styles.length >= most;
  const lookOf = (id) => looks.find((ready) => ready.id === id) ?? looks[0];

  // What the phones wear: a style of one's own, or a look of the program.
  function worn() {
    const { look } = config.settings;
    const own = look.wear ? find(look.wear) : null;
    if (own) return { own, name: own.name, settings: settingsOf(own) };
    const ready = lookOf(look.theme);
    // "Strong outlines" of before is the surface Contrast.
    const strong = look.style === 'contrast';
    return {
      ready,
      strong,
      name: strong ? `${ready.name}, strong outlines` : ready.name,
      settings: { ...settingsOf(ready.style), ...(strong && { surface: 'contrast' }) },
    };
  }

  function shown() {
    const own = looking && find(looking);
    return own ? { own, name: own.name, settings: settingsOf(own), looking: true } : worn();
  }

  // --- Changes ---

  const snap = () => copy({ look: config.settings.look, styles: config.styles });

  // One step of Undo, but for a change that a held key adds to the one before.
  function change(run, { more = false, key } = {}) {
    if (!more || !past.length) past.push(snap());
    if (past.length > STEPS) past.shift();
    future.length = 0;
    refused = '';
    moved = key;
    run();
    save(config);
    showAll();
  }

  function travel(from, to) {
    if (!from.length) return;
    to.push(snap());
    const { look, styles } = from.pop();
    config.settings.look = look;
    config.styles = styles;
    if (looking && !find(looking)) looking = null;
    refused = '';
    moved = undefined;
    done.hush();
    save(config);
    showAll();
  }
  const takeBack = () => travel(past, future);

  // Choosing any look puts the solid keys of before away.
  const wearLook = (theme) => { config.settings.look = { ...config.settings.look, style: 'glass', theme, wear: '' }; };
  const wearStyle = (id) => { config.settings.look = { ...config.settings.look, style: 'glass', wear: id }; };

  const showsNow = (name) => (phones === 0
    ? ['Phones will show ', named(name), '.']
    : ['Your phones show ', named(name), ' now.']);

  function stopLooking() {
    looking = null;
    refused = '';
    showAll();
  }

  function chooseLook(ready) {
    sideDrawer.close();
    const { look } = config.settings;
    if (!look.wear && look.theme === ready.id && look.style !== 'contrast') {
      stopLooking();
      return;
    }
    looking = null;
    change(() => wearLook(ready.id));
    done.say(showsNow(ready.name), takeBack);
  }

  function chooseStyle(style) {
    sideDrawer.close();
    fresh.delete(style.id);
    if (config.settings.look.wear === style.id) {
      stopLooking();
      return;
    }
    looking = null;
    change(() => wearStyle(style.id));
    done.say(showsNow(style.name), takeBack);
  }

  // A name that is there already gets a number.
  function unused(name) {
    const taken = new Set(config.styles.map((style) => style.name));
    let next = name;
    for (let n = 2; taken.has(next); n++) next = `${[...name].slice(0, LONGEST - ` ${n}`.length).join('')} ${n}`;
    return next;
  }

  // A value of the twelve was set. The first on a look of the program makes a style from it.
  function set(settings, key, repeat) {
    const at = shown();
    if (at.looking) return;
    if (keyOf(settings) === keyOf(at.settings)) {
      showAll(); // a slider that came back: the look as it is, not a copy of it
      return;
    }
    if (at.own) {
      done.hush();
      change(() => Object.assign(at.own, settings), { more: repeat, key });
      return;
    }
    if (full()) return;
    const style = { id: newId('st'), name: unused('My style'), from: at.ready.id, ...settings };
    change(() => {
      config.styles.push(style);
      wearStyle(style.id);
    }, { key });
    done.say(['“', named(style.name), `” was made from ${at.ready.name}.`], takeBack);
  }

  function remove(style) {
    const was = config.settings.look.wear === style.id;
    if (looking === style.id) looking = null;
    fresh.delete(style.id);
    change(() => {
      config.styles = config.styles.filter((other) => other.id !== style.id);
      if (was) wearLook('tide');
    });
    const words = phones === 0 ? ' Phones will show Tide.' : ' Your phones show Tide.';
    done.say([named(style.name), ` was removed.${was ? words : ''}`], takeBack);
    done.node.querySelector('button')?.focus(); // what had the keyboard is gone
  }

  function makeCopy(style) {
    if (full()) return;
    const made = { ...copy(style), id: newId('st'), name: unused(style.name) };
    change(() => {
      config.styles.push(made);
      wearStyle(made.id);
    });
    done.say(showsNow(made.name), takeBack);
  }

  // --- Drawing ---

  function resolve(settings) {
    const key = keyOf(settings);
    let answer = resolved.get(key);
    if (!answer) {
      answer = api.post('/admin/style/resolve', { style: settings });
      resolved.set(key, answer);
      answer.then((made) => known.set(key, made.swatch), () => resolved.delete(key));
    }
    return answer;
  }

  // One question at a time: of those that wait, only the newest is asked.
  async function draw() {
    drawing = true;
    while (wanted && alive) {
      const job = wanted;
      wanted = null;
      try {
        const made = await resolve(job.settings);
        if (!alive || job.epoch !== epoch) continue;
        phone.wear({ light: made.light, mark: made.mark, hold: made.hold }, made.values);
        phone.fit();
        notes = made.notes ?? [];
        undrawn = false;
        maker.failed();
        paintNotes();
      } catch {
        if (!alive || job.epoch !== epoch || wanted) continue;
        // The preview stays as it was.
        if (job.key) maker.failed(job.key);
        else undrawn = true;
        paintNotes();
      }
    }
    drawing = false;
  }

  // key: the setting that is being moved, or none.
  function wearMade(settings, key) {
    wanted = { settings, key, epoch };
    if (!drawing) draw();
  }

  function showPreview() {
    const at = shown();
    if (at.ready?.drawn) {
      wanted = null;
      phone.wear({ style: at.strong ? 'contrast' : 'glass', theme: at.ready.id });
      phone.fit();
      notes = [];
      undrawn = false;
    } else wearMade(at.settings, moved);
  }

  // The two dots of a style of one's own are the program's to say.
  async function askSwatches() {
    if (swatching) return;
    swatching = true;
    const failed = new Set();
    for (;;) {
      const next = config.styles.find((style) => !known.has(keyOf(style)) && !failed.has(keyOf(style)));
      if (!next || !alive) break;
      try {
        await resolve(settingsOf(next));
      } catch {
        failed.add(keyOf(next));
      }
      if (alive) paintBar();
    }
    swatching = false;
  }

  const dots = (style) => known.get(keyOf(style));

  // --- The bar ---

  // The looks and the styles. alone: the six looks show their two dots only.
  function choices(alone) {
    const { look } = config.settings;
    const own = look.wear ? find(look.wear) : null;
    return [
      ...looks.map((ready) => ({
        id: ready.id, name: ready.name, colours: ready.swatch, bare: alone,
        pressed: !own && lookOf(look.theme) === ready,
      })),
      ...(config.styles.length ? [{ id: 'sep' }] : []),
      ...config.styles.map((style) => ({
        id: style.id, name: style.name, colours: dots(style), pressed: own === style, isNew: fresh.has(style.id),
      })),
    ];
  }

  function choose(id) {
    const style = find(id);
    if (style) chooseStyle(style);
    else chooseLook(lookOf(id));
  }

  // The part of a button that is its picture and name, drawn anew only when it changes, so that a press that is under
  // way is not lost.
  function inside(node, sig, kids) {
    if (drawn.get(node) === sig) return;
    drawn.set(node, sig);
    node.replaceChildren(...kids.filter(Boolean));
  }

  // One button for each look and style, kept from one drawing to the next.
  function refill(box, kept, items) {
    const nodes = items.map(({ id, name, colours, bare, pressed, isNew }) => {
      let node = kept.get(id);
      if (!node) {
        node = id === 'sep' ? el('div', { class: 'sep' })
          : el('button', { type: 'button', 'data-pick': id, onClick: () => choose(id) });
        kept.set(id, node);
      }
      if (id === 'sep') return node;
      node.className = ['btn', bare && 'sy-only', pressed && 'on'].filter(Boolean).join(' ');
      node.setAttribute('aria-pressed', String(pressed));
      node.toggleAttribute('data-after-undo', pressed);
      node.title = name;
      if (bare) node.setAttribute('aria-label', name);
      else node.removeAttribute('aria-label');
      inside(node, JSON.stringify([name, colours, bare, isNew]),
        [swatch(colours), !bare && el('bdi', {}, name), isNew && el('span', { class: 'tag' }, 'new')]);
      return node;
    });
    for (const [id, node] of kept) {
      if (nodes.includes(node)) continue;
      node.remove();
      kept.delete(id);
    }
    nodes.forEach((node, i) => { if (box.childNodes[i] !== node) box.insertBefore(node, box.childNodes[i] ?? null); });
  }

  // Which edge of the row has more beyond it.
  function fade() {
    const rest = row.scrollWidth - row.clientWidth - row.scrollLeft;
    row.dataset.more = [row.scrollLeft > 1 && 'before', rest > 1 && 'after'].filter(Boolean).join(' ');
  }

  function paintBar() {
    if (!looks) return;
    refill(row, inRow, choices(config.styles.length > 0));
    refill(list, inList, choices(false));
    const pressed = row.querySelector('[aria-pressed="true"]');
    if (pressed && row.clientWidth) {
      const start = pressed.offsetLeft - 4;
      const end = pressed.offsetLeft + pressed.offsetWidth + 4 - row.clientWidth;
      row.scrollLeft = Math.min(start, Math.max(end, row.scrollLeft));
    }
    fade();
    const at = worn();
    const colours = at.own ? dots(at.own) : at.ready.swatch;
    inside(pick, JSON.stringify([at.name, colours]), [swatch(colours), el('bdi', {}, at.name), icon('chev')]);
    pick.setAttribute('aria-label', `Start from: ${at.name}`);
    pick.title = at.name;
  }

  // --- The panel ---

  function startRename(style) {
    const field = el('input', {
      type: 'text', value: style.name, 'aria-label': 'Name', 'data-local': true, 'data-esc': true, autocomplete: 'off',
    });
    const count = el('span', { class: 'tag' });
    const tally = () => { count.textContent = `${[...field.value].length} of ${LONGEST}`; };
    const end = (keep) => {
      if (renaming?.field !== field) return;
      renaming = null;
      const held = document.activeElement === field;
      const name = field.value.trim();
      headWas = '';
      if (keep && name && name !== style.name) rename(style.id, name);
      else paintHead();
      if (held) head.querySelector('[aria-haspopup]')?.focus();
    };
    field.addEventListener('input', () => {
      if ([...field.value].length > LONGEST) field.value = [...field.value].slice(0, LONGEST).join('');
      tally();
    });
    field.addEventListener('keydown', (e) => {
      if (e.isComposing || (e.key !== 'Enter' && e.key !== 'Escape')) return;
      e.preventDefault();
      e.stopPropagation();
      end(e.key === 'Enter');
    });
    field.addEventListener('blur', () => end(true));
    renaming = { id: style.id, field };
    tally();
    head.replaceChildren(field, count);
    nameError.textContent = '';
    field.focus();
    field.select();
  }

  // The program is the judge of a name. It answers before the save goes, so a name that it refuses is taken back.
  function rename(id, name) {
    const was = find(id).name;
    done.hush();
    nameError.textContent = '';
    change(() => { find(id).name = name; });
    const step = past.at(-1);
    api.post('/admin/style/export', { style: { name, ...settingsOf(find(id)) } }).catch((error) => {
      if (error.code !== 'invalid' || find(id)?.name !== name) return;
      find(id).name = was;
      if (past.at(-1) === step) past.pop();
      save(config);
      if (!alive) return;
      nameError.textContent = error.message;
      showAll();
    });
  }

  let headWas = '';
  function paintHead() {
    const at = looks ? shown() : null;
    if (renaming) {
      if (at?.own?.id === renaming.id && !at.looking) return;
      renaming = null;
    }
    const sig = JSON.stringify([!!at?.looking, at?.own?.id, at?.own?.name, full()]);
    if (sig === headWas) return;
    headWas = sig;
    nameError.textContent = '';
    const held = head.contains(document.activeElement);
    const title = at?.own ? el('h2', { title: at.own.name }, el('bdi', {}, at.own.name)) : el('h2', {}, 'Make it yours');
    if (at?.looking) head.replaceChildren(title, el('span', { class: 'tag' }, 'looking'));
    else if (at?.own) {
      const more = iconButton('more', 'More');
      const right = el('div', { class: 'right' }, more);
      const { id } = at.own;
      menu(more, () => [
        { text: 'Rename', run: () => startRename(find(id)) },
        {
          text: 'Make a copy', disabled: full(), why: `${most} styles is the most. Remove one to make another.`,
          run: () => makeCopy(find(id)),
        },
        { text: 'Remove', run: () => remove(find(id)) },
      ], 'More');
      head.replaceChildren(title, right);
    } else head.replaceChildren(title, el('div', { class: 'right' }, el('span', { class: 'tag' }, '12 settings')));
    // A menu that was here had the keyboard: the one that stands here now takes it.
    if (held) head.querySelector('[aria-haspopup]')?.focus();
  }

  function paintPanel() {
    paintHead();
    limitLine.hidden = !full();
    for (const part of maker.node) part.hidden = !looks;
    if (!looks) return;
    const at = shown();
    const why = (at.looking && lookedAt.id) || (!at.own && full() && limitLine.id) || '';
    maker.show(at.settings, why);
    const kids = at.looking ? [lookedAt] : [saveButton, defaultButton, fileError];
    if (foot.firstChild !== kids[0]) foot.replaceChildren(...kids);
    const { look } = config.settings;
    able(saveButton, true);
    able(defaultButton, !!look.wear || look.theme !== 'tide' || look.style === 'contrast');
  }

  // --- Around the preview ---

  let bannerWas = '';
  function paintBanner() {
    const own = looking && find(looking);
    const words = own ? worn().name : '';
    const sig = JSON.stringify([lost, refused, own?.id, own?.name, words, phones === 0]);
    if (sig === bannerWas) return;
    bannerWas = sig;
    if (lost) {
      banner.replaceChildren(cannot({
        kind: 'bad', title: 'The looks couldn\'t be loaded', text: lost, acts: button('Try again', load),
      }));
    } else if (refused) {
      banner.replaceChildren(cannot({
        kind: 'bad', title: 'This style can\'t be added', text: `${refused} Nothing was added.`,
        acts: button('Choose another file', chooseFile),
      }));
    } else if (own) {
      banner.replaceChildren(el('div', { class: 'sy-added' }, icon('check'),
        el('p', { id: 'sy-arrival' }, el('b', {}, named(own.name), ' was added from a file.'), ' It is not worn yet. ',
          phones === 0 ? 'Phones will show ' : 'Your phones still show ', named(words), '.'),
        button('Wear it', () => chooseStyle(find(own.id)), { 'data-main': true, 'aria-describedby': 'sy-arrival' }),
        button('Remove', () => remove(find(own.id)), { class: 'btn quiet' })));
    } else banner.replaceChildren();
  }

  let notesWas = '';
  function paintNotes() {
    const here = !!(looking && find(looking));
    const sig = JSON.stringify([here, arrived, notes, refused !== '', undrawn]);
    if (sig === notesWas) return;
    notesWas = sig;
    const kids = [];
    if (undrawn) {
      kids.push(el('div', { class: 'sy-undrawn', role: 'alert' },
        el('p', { class: 'error' }, 'The preview couldn\'t be drawn. Try again.'), button('Try again', () => showAll())));
    }
    if (here && arrived.length) {
      kids.push(line('warn', 'note warn', el('b', {}, 'Adjusted on arrival.'),
        ` ${arrived.join(' ')} Everything else is as in the file.`));
    } else if (here || refused) {
      kids.push(line('lock', 'note', el('b', {}, 'A style file holds twelve settings and a name.'),
        ' It can\'t hold code, pictures or fonts.'));
    }
    if (!here && notes.length) {
      kids.push(line('check', 'note', el('b', {}, 'Adjusted for you.'), ` ${notes.join(' ')}`));
    }
    kids.push(line('lock', 'note', el('b', {}, 'The same in every style.'),
      ' The request you approve, the words, and orange for what needs you.'));
    noteBox.replaceChildren(...kids);
  }

  function showAll() {
    epoch++;
    sample.clock(config.settings.clock ?? '');
    maker.failed();
    able(undo, past.length > 0);
    able(redo, future.length > 0);
    for (const control of [add, plus, drawerAdd]) able(control, !!looks && !full(), full() && limitLine.id);
    paintPanel();
    paintBar();
    paintBanner();
    if (looks) {
      showPreview();
      const at = worn();
      const from = at.own?.from && looks.find((ready) => ready.id === at.own.from);
      describe(at.own ? (from ? `made from ${from.name}` : '') : at.name);
      askSwatches();
    } else {
      const { look } = config.settings;
      if (!look.wear && DRAWN.includes(look.theme)) phone.wear(look);
    }
    paintNotes();
  }

  // --- Files ---

  function chooseFile(e) {
    if (off(e.currentTarget)) return;
    sideDrawer.close();
    chooser.value = ''; // the same file may be chosen again
    chooser.click();
  }

  function refuse(message) {
    looking = null;
    refused = /[.!?]$/.test(message) ? message : `${message}.`;
    showAll();
    banner.querySelector('button')?.focus();
  }

  async function addFile(chosen) {
    done.hush();
    if (chosen.size > MAX_FILE) {
      refuse(TOO_LARGE);
      return;
    }
    let answer;
    try {
      // The text goes to the program as it is, so bytes that are no text do not pass.
      let text;
      try {
        text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await chosen.arrayBuffer());
      } catch {
        throw { message: NO_STYLE };
      }
      answer = await api.post('/admin/style/read', { text });
    } catch (error) {
      if (alive) refuse(error.message);
      return;
    }
    if (!alive || full()) return;
    // It is not worn: what arrives is looked at first.
    const style = { id: newId('st'), name: unused(answer.style.name), ...settingsOf(answer.style) };
    arrived = answer.notes ?? [];
    fresh.add(style.id);
    change(() => {
      config.styles.push(style);
      looking = style.id;
    });
    banner.querySelector('button')?.focus();
  }

  async function saveFile() {
    const at = shown();
    fileError.textContent = '';
    try {
      const name = at.own ? at.own.name : at.ready.name;
      const file = await api.post('/admin/style/export', { style: { name, ...at.settings } });
      const url = URL.createObjectURL(new Blob([file.text], { type: 'application/json' }));
      el('a', { href: url, download: file.name }).click();
      setTimeout(() => URL.revokeObjectURL(url), 60000);
    } catch (error) {
      if (alive) fileError.textContent = error.message;
    }
  }

  // --- The page ---

  const drawn = new WeakMap(); // button → what stands in it, as text
  const inRow = new Map(); // ID → button of the bar
  const inList = new Map(); // ID → button of the list
  const pick = el('button', { type: 'button', class: 'btn for-narrow sy-pick', 'data-after-undo': true });
  const row = el('div', { class: 'sy-row', role: 'group', 'aria-label': 'Start from' });
  const undo = iconButton('undo', 'Undo', takeBack);
  const redo = iconButton('redo', 'Redo', () => travel(future, past));
  const add = button('Add from a file', chooseFile, { class: 'btn sy-wide' });
  const plus = iconButton('plus', 'Add from a file', chooseFile);
  const chooser = el('input', { type: 'file', accept: '.json,application/json', hidden: true });
  chooser.addEventListener('change', () => {
    const [chosen] = chooser.files;
    if (chosen) addFile(chosen);
  });

  const phone = createPhone({
    name: 'A sample deck in the chosen look',
    onScale: (scale) => { percent.textContent = `shown at ${Math.round(scale * 100)}%`; },
  });
  // A picture with a name: nothing in it can be pressed. inert on the picture itself would take its name away too.
  phone.node.setAttribute('role', 'img');
  phone.node.firstElementChild.inert = true;
  const sample = fillSample(phone);

  const banner = el('div', { class: 'sy-banner' });
  const percent = el('span');
  const noteBox = el('div', { class: 'sy-notes' });
  const done = said();
  row.addEventListener('scroll', fade);
  const watch = new ResizeObserver(fade);
  watch.observe(row);

  const limitLine = limit('12 styles is the most. Remove one to make another.');
  const nameError = el('p', { class: 'error sy-name-error', role: 'alert' });
  const head = el('header');
  const maker = createMaker({
    onInput: (settings, key) => {
      maker.failed();
      if (keyOf(settings) !== keyOf(shown().settings)) {
        wearMade(settings, key);
        return;
      }
      epoch++; // back where it was: an answer that is on its way is not for this any more
      showPreview();
    },
    onChange: set,
  });
  const lookedAt = el('p', { class: 'sy-foot', id: 'sy-looking' }, 'Wear it to change it.');
  const saveButton = button('Save as a file', saveFile);
  const defaultButton = button('Default look', () => {
    if (!off(defaultButton)) chooseLook(lookOf('tide'));
  }, { class: 'btn quiet sy-default' });
  const fileError = el('p', { class: 'error', role: 'alert' });
  const foot = el('div', { class: 'foot' });

  // In a narrow window the looks are a list behind one button.
  const list = el('div', { class: 'scroll sy-looks', role: 'group', 'aria-label': 'Start from' });
  const drawerAdd = button('Add from a file', chooseFile);
  const drawerNode = el('aside', { class: 'panel sy-drawer', 'aria-label': 'Start from' },
    el('header', {}, el('h2', {}, 'Start from'),
      el('div', { class: 'right' }, iconButton('close', 'Close', () => sideDrawer.close()))),
    list,
    el('div', { class: 'foot' }, drawerAdd));
  const sideDrawer = drawer(drawerNode, { name: 'Start from', opener: pick, kind: 'list' });
  pick.addEventListener('click', () => sideDrawer.open());

  const page = el('div', { class: 'sy' },
    el('section', { class: 'stage', 'aria-label': 'Preview' },
      el('div', { class: 'bar' },
        el('span', { class: 'faint', 'aria-hidden': 'true' }, 'Start from'),
        pick,
        row,
        el('div', { class: 'end' }, undo, redo, add, el('span', { class: 'for-narrow' }, plus), chooser)),
      el('div', { class: 'sy-canvas' },
        banner,
        el('p', { class: 'hint sy-size' }, el('span', {}, 'Phone, sideways'), el('span', { class: 'sy-mono' }, '844 × 390'),
          percent),
        el('div', { class: 'sy-hold' }, phone.node),
        el('p', { class: 'hint sy-sample' }, 'A sample deck, not yours.'),
        noteBox),
      done.node),
    el('aside', { class: 'panel sy-side', 'aria-label': 'Make it yours' },
      head,
      el('div', { class: 'scroll' }, limitLine, nameError, maker.node),
      foot),
    drawerNode);

  function onKeydown(e) {
    if (e.isComposing || !(e.metaKey || e.ctrlKey) || e.altKey || e.key.toLowerCase() !== 'z') return;
    // A name that is being typed keeps its own undo.
    if (e.target.matches?.('input[type="text"], textarea') || sideDrawer.isOpen) return;
    e.preventDefault();
    if (e.shiftKey) travel(future, past);
    else takeBack();
  }

  async function load() {
    lost = '';
    paintBanner();
    try {
      const answer = await api.get('/admin/style');
      if (!alive) return;
      looks = answer.looks;
      most = answer.max;
    } catch (error) {
      if (!alive) return;
      lost = error.message;
    }
    showAll();
  }

  document.addEventListener('keydown', onKeydown);
  root.append(page);
  showAll();
  load();
  api.get('/admin/devices').then((paired) => {
    if (!alive) return;
    phones = paired.length;
    paintBanner();
  }, () => {}); // not known: the words are those for phones that are there

  return {
    // A newer version of the deck is shown where the person is. The steps back led to the older one.
    update(next) {
      config = next;
      config.styles ??= [];
      past.length = 0;
      future.length = 0;
      if (looking && !find(looking)) looking = null;
      refused = '';
      done.hush();
      showAll();
    },
    destroy() {
      alive = false;
      document.removeEventListener('keydown', onKeydown);
      sideDrawer.destroy();
      watch.disconnect();
      sample.destroy();
      phone.destroy();
      page.remove();
    },
  };
}
