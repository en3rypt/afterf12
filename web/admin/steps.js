// The steps of a macro, at the right of the Macros page: the fields of the chosen
// step, and the list "Add a step". The fields that the panel of the macro has
// too are made here, so that all of them look and behave alike.

import { el, clamp } from '/s/shared/dom.js';
import { icon } from './icons.js';
import { iconButton, sect, note, toggle, option, search, fold } from './parts.js';

// The kinds of step that the program gives no time limit: a pause is its own
// length, and the other two are done at once.
const NO_LIMIT = ['delay', 'clipboard.set', 'system'];
// The kinds that have a field in which the program puts the words of the
// macro's project: a path or a folder, an address, a text.
const WORDS = ['path.open', 'url.open', 'wait.http', 'shell', 'clipboard.set', 'claude.new'];

// The list "Add a step": the groups, and a line about each kind.
const GROUPS = [
  ['Open', ['app.open', 'path.open', 'url.open']],
  ['Run', ['shell', 'shortcut.run', 'claude.new']],
  ['Wait', ['wait.port', 'wait.http', 'wait.app', 'delay']],
  ['This computer', ['system', 'clipboard.set']],
];
const ABOUT = {
  'app.open': 'And wait until it runs or is in front',
  'path.open': 'With its usual app, or one you choose',
  'url.open': 'In the browser',
  shell: 'In the project folder. Asks for a hold',
  'shortcut.run': 'One from the Shortcuts app',
  'claude.new': 'Claude Code, with a prompt you wrote',
  'wait.port': 'Until something answers on it',
  'wait.http': 'Until an address answers',
  'wait.app': 'Until it runs',
  delay: 'Up to 60 seconds',
  system: 'Sound, microphone, lock, media',
  'clipboard.set': 'Onto the clipboard',
};

// What the key shows while a step runs that has no words of its own.
const SHOWN = {
  'app.open': 'Opening app',
  'path.open': 'Opening file',
  'url.open': 'Opening page',
  shell: 'Running command',
  'wait.port': 'Waiting for port',
  'wait.http': 'Waiting for page',
  'wait.app': 'Waiting for app',
  delay: 'Waiting',
  'clipboard.set': 'Copying',
  'shortcut.run': 'Running shortcut',
  system: 'System',
  'claude.new': 'Starting Claude',
};

const firstLine = (text) => String(text ?? '').split('\n')[0];
const counted = (value, max) => `${Array.from(value).length} of ${max}`;

// What a number field holds, as the whole number that is saved. 0 is "not set".
function whole(text, scale = 1) {
  const n = Math.round(Number(text) * scale);
  return Number.isNaN(n) ? 0 : clamp(n, -Number.MAX_SAFE_INTEGER, Number.MAX_SAFE_INTEGER);
}

// An optional field that is empty is left out.
export function set(item, name, value) {
  if (value) item[name] = value;
  else delete item[name];
}

function duration(ms) {
  const [n, word] = ms >= 60000 && ms % 60000 === 0 ? [ms / 60000, 'minute'] : [ms / 1000, 'second'];
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

// ma holds what the page knows and does: config, apps, types, pictures, system,
// uid, change, render, markInvalid, showStep, closePanel, moveStep, removeStep,
// addStep and travelled.
export function createSteps(ma) {
  const { types, pictures, system, uid, change, render, markInvalid } = ma;

  const errorFor = (item, field) => el('p', { class: 'error', role: 'alert', 'data-mark': `${uid(item)}:${field}` });

  // --- Controls ---

  // A labelled control with room for the message of a refused save. aside stands
  // at the right of the label and describes the control; about are the sentences
  // under it; box is what is put in the page when the control is inside it.
  function field(item, name, label, control, { aside, about, box = control, unit } = {}) {
    const id = `${uid(item)}.${name}`;
    control.id = `m-${id}`;
    control.dataset.focus = id;
    const right = aside !== undefined
      && el('span', { class: 'm-aside', id: `${control.id}-aside`, 'aria-hidden': 'true' }, aside);
    const by = [right && right.id, unit?.id].filter(Boolean).join(' ');
    if (by) control.setAttribute('aria-describedby', by);
    return el('div', { class: 'field' }, el('label', { for: control.id }, label, right), box,
      about && el('p', {}, about), errorFor(item, name));
  }

  const line = (attrs = {}) => el('input', { type: 'text', autocomplete: 'off', spellcheck: 'false', ...attrs });
  const area = (attrs = {}) => el('textarea', { rows: 3, ...attrs });
  const number = (attrs = {}) => el('input', { type: 'number', min: 0, ...attrs });

  // A control that is typed in. then() shows the change elsewhere. With max the
  // label counts the letters.
  function typed(item, name, label, control, value, apply, { then, max, ...more } = {}) {
    control.value = value;
    const node = field(item, name, label, control, max ? { ...more, aside: counted(control.value, max) } : more);
    control.addEventListener('input', () => {
      change(() => apply(control.value), control.dataset.focus);
      markInvalid();
      if (max) node.querySelector('.m-aside').textContent = counted(control.value, max);
      then?.();
    });
    control.addEventListener('blur', () => ma.typed());
    return node;
  }

  // A number with its unit inside the field. While the field is empty, its
  // placeholder says what holds then, unit and all.
  function amount(item, name, label, value, apply, { unit, placeholder, ...more }) {
    const control = number({ step: 'any', placeholder });
    const word = el('span', { id: `m-${uid(item)}.${name}-unit` }, unit);
    return typed(item, name, label, control, value, apply,
      { ...more, unit: word, box: el('div', { class: 'm-unit' }, control, word) });
  }

  // list holds [value, text] pairs.
  function choice(item, name, label, value, list, apply, more) {
    const control = el('select', {}, list.map(([v, text]) => el('option', { value: v }, text)));
    if (value && !list.some(([v]) => v === value)) control.append(el('option', { value }, value));
    control.value = value;
    control.addEventListener('change', () => {
      change(() => apply(control.value));
      render();
    });
    return field(item, name, label, control, more);
  }

  // One of a few, all in sight. heading: a word over the row, where the section
  // has no title that says it.
  function seg(item, name, label, value, list, apply, { heading = true, about } = {}) {
    const id = `${uid(item)}.${name}`;
    const row = el('div', { class: 'seg wide', role: 'group', 'aria-label': label }, list.map(([v, text]) => el('button', {
      type: 'button',
      'aria-pressed': String(v === value),
      'data-focus': `${id}.${v}`,
      onClick: () => {
        if (v === value) return;
        change(() => apply(v));
        render();
      },
    }, text)));
    return el('div', { class: 'field' }, heading && el('span', { class: 'm-label', 'aria-hidden': 'true' }, label), row,
      about && el('p', {}, about), errorFor(item, name));
  }

  // --- The summary on a step's row ---

  function summary(step, macro) {
    const value = step[types[step.type]?.[1]];
    const appName = (id) => ma.apps?.find((a) => a.id === id)?.name ?? id;
    const limit = step.timeoutMs && !NO_LIMIT.includes(step.type) ? `give up after ${duration(step.timeoutMs)}` : '';
    const join = (...parts) => parts.filter(Boolean).join(', ');
    switch (step.type) {
      case 'app.open':
        return value ? join(appName(value), step.wait === 'front' && 'wait until it is in front',
          step.wait === 'running' && 'wait until it runs', limit) : '';
      case 'path.open':
        return value ? join(value, step.app && `with ${appName(step.app)}`, limit) : '';
      case 'wait.app':
        return value ? join(appName(value), limit) : '';
      case 'wait.port':
        return value ? join(`Port ${value}`, limit) : '';
      case 'delay':
        return value ? duration(value) : '';
      case 'system':
        return value ? join(system[value] ?? value,
          value === 'mic.mute' && step.value !== undefined && (step.value ? 'mute' : 'unmute')) : '';
      case 'shell': {
        const own = step.cwd && step.cwd !== '${project.path}';
        const where = own ? `in ${step.cwd}` : macro.project && 'in the project folder';
        const rest = join(where, step.detach && 'left running', limit);
        return value ? [firstLine(value), rest].filter(Boolean).join(' · ') : '';
      }
      case 'claude.new': {
        const project = ma.config.projects.find((p) => p.id === step.project);
        const prompt = firstLine(step.prompt);
        return project ? `Claude Code in ${project.name}${prompt ? `: ${prompt}` : ''}` : prompt;
      }
      default:
        return value ? join(firstLine(value), limit) : '';
    }
  }

  // --- The chosen step ---

  // The fields that only this kind of step has.
  function mainFields(macro, step) {
    const then = () => ma.showStep(step);
    const text = (name, label, control, more) => typed(step, name, label, control, step[name] ?? '',
      (value) => set(step, name, value), { then, ...more });
    const appList = () => (ma.apps ?? []).map((a) => [a.id, a.name]);
    const appChoice = (more) => choice(step, 'app', 'App', step.app ?? '', appList(),
      (value) => set(step, 'app', value), more);

    switch (step.type) {
      case 'app.open': {
        const wait = step.wait === 'running' || step.wait === 'front' ? step.wait : '';
        const next = { '': 'at once', running: 'once the app is running', front: 'once the app is in front' }[wait];
        return [
          appChoice(),
          seg(step, 'wait', 'What to wait for', wait, [['', 'Nothing'], ['running', 'Running'], ['front', 'In front']],
            (value) => set(step, 'wait', value), { about: `The next step starts ${next}.` }),
        ];
      }
      case 'path.open':
        return [
          text('path', 'Path', line(), { about: 'A full path. It can start with ~/.' }),
          choice(step, 'app', 'Open with', step.app ?? '', [['', 'None'], ...appList()],
            (value) => set(step, 'app', value), { about: 'Choose None to let the system pick the app.' }),
        ];
      case 'url.open':
        return [text('url', 'Address', line(),
          { about: 'Opens on this computer. Start it with http://, https:// or similar.' })];
      case 'wait.http':
        return [text('url', 'Address', line(),
          { about: 'Goes on once the page answers without a server error. Only http:// and https:// work.' })];
      case 'shell':
        return [
          text('script', 'Command',
            area({ rows: 5, class: 'm-script', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' })),
          text('cwd', 'Folder', line({ placeholder: macro.project ? 'The project\'s folder' : 'Your home folder' }), {
            about: macro.project ? 'Left empty, the command runs in the folder of the macro\'s project.'
              : 'Left empty, the command runs in your home folder.',
          }),
        ];
      case 'wait.port':
        return [typed(step, 'port', 'Port', number(), step.port ?? '', (value) => set(step, 'port', whole(value)),
          { then, about: 'Goes on as soon as something answers on this port of this computer.' })];
      case 'wait.app':
        return [appChoice({ about: 'Goes on once this app is running. It doesn’t open it.' })];
      case 'delay':
        return [amount(step, 'ms', 'Wait for', step.ms ? step.ms / 1000 : '',
          (value) => set(step, 'ms', whole(value, 1000)),
          { then, unit: 'seconds', aside: 'at most 60 seconds', about: 'Parts of a second work too, such as 0.5.' })];
      case 'clipboard.set':
        return [text('text', 'Text', area(),
          { about: 'Puts the text on this computer’s clipboard. It doesn’t paste it.' })];
      case 'shortcut.run':
        return [text('name', 'Shortcut name', line({ maxlength: 200 }), {
          max: 200, about: 'The name of a shortcut you made in the Shortcuts app. Not a keyboard shortcut.',
        })];
      case 'system':
        return [
          choice(step, 'op', 'Control', step.op ?? '', Object.entries(system), (value) => {
            step.op = value;
            if (value !== 'mic.mute') delete step.value;
          }),
          step.op === 'mic.mute' && seg(step, 'value', 'Microphone', String(step.value ?? ''),
            [['', 'Toggle'], ['true', 'Mute'], ['false', 'Unmute']], (value) => {
              if (value) step.value = value === 'true';
              else delete step.value;
            }, { about: 'Toggle switches between muted and not muted.' }),
        ];
      case 'claude.new':
        return [
          choice(step, 'project', 'Project', step.project ?? '', ma.config.projects.map((p) => [p.id, p.name]),
            (value) => set(step, 'project', value), { about: 'The session starts in this project’s folder.' }),
          text('prompt', 'Prompt', area()),
          seg(step, 'mode', 'Open in', step.mode ?? '', [['terminal', 'Terminal'], ['background', 'Background']],
            (value) => set(step, 'mode', value),
            { about: 'Terminal fills in the prompt for you to send. Background needs a prompt.' }),
        ];
      default:
        return [];
    }
  }

  // What only a command has: what goes on while it runs.
  function running(step) {
    const sw = toggle({ checked: !!step.detach, 'data-focus': `${uid(step)}.detach` });
    sw.addEventListener('change', () => {
      change(() => set(step, 'detach', sw.checked));
      render();
    });
    return sect('While it runs',
      option(`m-${uid(step)}.detach`, sw, 'Leave it running',
        el('p', {}, 'The macro goes on at once. The command keeps running after the macro ends.')),
      errorFor(step, 'detach'),
      typed(step, 'unlessPort', 'Skip this step if this port answers', number(), step.unlessPort ?? '',
        (value) => set(step, 'unlessPort', whole(value)), { about: 'So a second press doesn’t start it twice.' }));
  }

  // "If it takes too long". A kind without a limit has it only for a value that
  // is stored already, which can then be cleared.
  function tooLong(step) {
    const without = NO_LIMIT.includes(step.type);
    if (without && !step.timeoutMs) return false;
    return sect('If it takes too long',
      without && note('warn', 'This step can\'t take too long. The value has no effect.'),
      amount(step, 'timeoutMs', 'Give up after', step.timeoutMs ? step.timeoutMs / 1000 : '',
        (value) => set(step, 'timeoutMs', whole(value, 1000)), {
          then: () => ma.showStep(step),
          unit: 'seconds',
          aside: 'at most 1 hour',
          placeholder: without ? null : step.type === 'shell' ? '10 minutes' : '30 seconds',
          about: !without && 'Left empty, a step gives up after 30 seconds and a command after 10 minutes.',
        }));
  }

  function words(macro) {
    const project = ma.config.projects.find((p) => p.id === macro.project);
    const word = (name, value) => el('div', { class: 'm-word' },
      el('span', { class: 'tag' }, name), el('span', { class: 'dim', title: value }, value));
    return sect('Words you can use',
      project && word('${project.path}', project.path),
      project && word('${project.name}', project.name),
      el('p', {}, project ? 'In paths, addresses and texts. In a command, write $DECK_PROJECT_PATH.'
        : 'They stand for the folder and the name of the macro’s project. This macro has no project.'));
  }

  function panel(macro, step, index) {
    const name = types[step.type]?.[0] ?? step.type;
    const count = macro.steps.length;
    const shown = `${SHOWN[step.type] ?? ''}${step.type === 'wait.port' && step.port ? ` ${step.port}` : ''}`;
    const move = (focus, text, to) => el('button', {
      type: 'button',
      class: 'btn',
      'data-focus': focus,
      'aria-disabled': to < 0 || to >= count ? 'true' : null,
      onClick: () => ma.moveStep(macro, index, to),
    }, text);
    return {
      label: `Step ${index + 1}: ${name}`,
      head: [
        el('span', { class: 'tag lit' }, String(index + 1)),
        el('h2', { title: name }, name),
        el('div', { class: 'right' }, iconButton('close', 'Close', () => ma.closePanel(), { 'data-focus': 'close-panel' })),
      ],
      body: [
        sect(null, errorFor(step, '*'), mainFields(macro, step)),
        step.type === 'shell' && running(step),
        tooLong(step),
        sect('If this step fails',
          seg(step, 'onError', 'If this step fails', step.onError === 'continue' ? 'continue' : '',
            [['', 'Stop the macro'], ['continue', 'Keep going']], (value) => set(step, 'onError', value), {
              heading: false,
              about: step.onError === 'continue' ? 'The steps after it run all the same.'
                : 'Stopping is the safe choice. The steps after it don’t run.',
            })),
        sect('On the phone',
          typed(step, 'label', 'Shown while this step runs', line({ maxlength: 40, placeholder: shown }),
            step.label ?? '', (value) => set(step, 'label', value),
            { max: 40, about: `The key shows this text and “step ${index + 1} of ${count}”.` })),
        WORDS.includes(step.type) && words(macro),
      ],
      foot: [
        move('move-up', 'Move up', index - 1),
        move('move-down', 'Move down', index + 1),
        el('button', {
          type: 'button', class: 'btn m-delete', 'data-danger': true, 'data-focus': 'delete-step',
          onClick: () => ma.removeStep(macro, step),
        }, 'Delete step'),
      ],
    };
  }

  // --- Add a step ---

  const choose = el('div', { class: 'm-choose' });
  let wanted = '';
  let target = null; // the macro that the list adds to
  const finder = search({
    label: 'Search steps',
    onInput: (value) => {
      wanted = value;
      list();
    },
    onDown: () => choose.querySelector('.item')?.focus(),
  });
  const finderField = finder.querySelector('input');
  finderField.dataset.focus = 'step-search';
  finder.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' || e.target !== finderField || e.isComposing) return;
    e.preventDefault();
    choose.querySelector('.item')?.click();
  });
  choose.addEventListener('keydown', (e) => {
    const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!by || e.altKey || e.metaKey || e.ctrlKey) return;
    e.preventDefault();
    const items = [...choose.querySelectorAll('.item')];
    const at = items.indexOf(document.activeElement) + by;
    if (at < 0) finderField.focus();
    else items[at]?.focus();
  });

  function list() {
    const want = fold(wanted.trim());
    const hit = (type) => fold(`${types[type][0]} ${ABOUT[type]}`).includes(want);
    const groups = GROUPS.map(([title, kinds]) => [title, kinds.filter(hit)]).filter(([, kinds]) => kinds.length);
    const entry = (type) => el('li', {}, el('button', {
      type: 'button', class: 'item tall', 'data-focus': `add-${type}`, onClick: () => ma.addStep(target, type),
    }, el('span', { class: 'glyph' }, icon(pictures[type])),
    el('span', { class: 'two' }, el('b', {}, types[type][0]), el('small', { title: ABOUT[type] }, ABOUT[type]))));
    choose.replaceChildren(...groups.map(([title, kinds]) => el('div', { class: 'group' },
      el('h3', {}, title), el('ul', {}, kinds.map(entry)))));
    if (!groups.length) {
      choose.append(el('p', { class: 'hint m-nothing', role: 'status' }, 'No step is called “',
        el('span', {}, wanted.trim()), '”.'));
    }
    choose.querySelector('.item')?.setAttribute('data-first', '');
  }

  // Empties the search, for the next time that the list is opened.
  function reset() {
    finderField.value = '';
    finderField.dispatchEvent(new Event('input'));
  }

  // after: how many steps stand before the new one.
  function adding(macro, after) {
    target = macro;
    list();
    const where = after ? `after step ${after}` : 'as the first step';
    return {
      label: 'Add a step',
      head: [
        el('h2', {}, 'Add a step'),
        el('span', { class: 'tag' }, String(Object.keys(types).length)),
        el('div', { class: 'right' }, iconButton('close', 'Close', () => ma.closePanel(), { 'data-focus': 'close-panel' })),
      ],
      find: finder,
      body: [choose],
      foot: [el('p', { class: 'hint' }, 'Press ', el('kbd', { class: 'kbd' }, 'Enter'),
        ` to add the chosen step ${where}.`)],
    };
  }

  return { errorFor, line, typed, choice, summary, panel, adding, reset, finder: finderField };
}
