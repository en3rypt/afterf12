// The panels of the Deck view that are not of a key: the page, the profile, and
// the project that a starter asks for.

import { el, newId } from '/s/shared/dom.js';
import { STARTERS } from './starters.js';
import { appList } from './kinds.js';
import { part } from './keypanel.js';

export function createPages(ed) {
  const { api, field, errorLine, textField, button, clearInvalid, change, select } = ed;

  // --- The panels of a page and of a profile ---

  function pagePanel() {
    const { pages } = ed.profile;
    const current = ed.page;
    const at = pages.indexOf(current);
    return {
      title: current.name,
      kind: 'page',
      body: [
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        part('Where it sits', el('div', { class: 'row' },
          button('left', 'Move left', () => ed.movePage(-1), { disabled: at === 0 }),
          button('right', 'Move right', () => ed.movePage(1), { disabled: at === pages.length - 1 }))),
      ],
      foot: [button('delete', 'Delete page', ed.deletePage,
        { class: 'btn end', 'data-danger': true, disabled: pages.length === 1 })],
    };
  }

  function profilePanel() {
    const current = ed.profile;
    const listed = [
      ...appList(ed.apps),
      ...current.apps.filter((id) => !ed.apps?.some((a) => a.id === id)).map((id) => [id, id]),
    ];
    const rows = listed.map(([id, name]) => {
      const input = el('input', { type: 'checkbox', checked: current.apps.includes(id), 'data-focus': `app:${id}` });
      input.addEventListener('change', () => {
        change(() => {
          current.apps = input.checked ? [...current.apps, id] : current.apps.filter((a) => a !== id);
        });
        clearInvalid('apps');
      });
      return el('li', {}, el('label', { class: 'row' }, input, el('span', {}, name)));
    });
    const error = errorLine('apps');
    return {
      title: current.name,
      kind: 'profile',
      body: [
        part(null, textField('name', 'Name', current.name, (value) => { current.name = value; }, { max: 40 })),
        part('When these apps are in front',
          el('ul', { class: 'list l-apps' }, rows),
          el('p', { class: 'error', role: 'alert' }, ed.appsError),
          error),
      ],
      foot: [button('delete', 'Delete profile', ed.deleteProfile,
        { class: 'btn end', 'data-danger': true, disabled: ed.config.profiles.length === 1 })],
    };
  }

  // Asks which project a starter works in, or for the folder of the first one.
  function projectForm() {
    const asked = ed.selection;
    const starter = STARTERS.find((s) => s.id === asked.starter);
    const panelOf = (form) => ({ title: starter.name, kind: 'starter', body: [part(null, form)] });
    const add = el('button', { type: 'submit', class: 'btn', 'data-main': true, 'data-focus': 'add' }, 'Add');
    const buttons = el('div', { class: 'row' }, add, button('cancel', 'Cancel', () => select(null)));
    const formOf = (...kids) => el('form', { class: 'l-form', novalidate: true }, ...kids, buttons);
    if (ed.config.projects.length) {
      const list = el('select', { 'data-local': true },
        ed.config.projects.map((p) => el('option', { value: p.id }, p.name)));
      list.value = asked.project;
      list.addEventListener('change', () => { asked.project = list.value; });
      const form = formOf(field('project', 'Project', list));
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        ed.addStarter(starter, asked.slot, asked.project);
      });
      return panelOf(form);
    }
    const input = (name) => {
      const node = el('input', { type: 'text', autocomplete: 'off', 'data-local': true });
      node.value = asked[name];
      node.addEventListener('input', () => { asked[name] = node.value; });
      return node;
    };
    const name = input('name');
    name.setAttribute('maxlength', 40);
    const folder = input('path');
    const nameField = field('project.name', 'Name', name);
    const folderField = field('project.path', 'Folder', folder);
    const [nameError, folderError] = [nameField, folderField].map((f) => f.querySelector('.error'));
    const form = formOf(nameField, folderField);
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const project = { id: newId('pj'), name: asked.name.trim(), path: asked.path.trim() };
      nameError.textContent = project.name ? '' : 'Enter a name';
      folderError.textContent = '';
      if (!project.name) return;
      if (!/^~?\//.test(project.path)) {
        folderError.textContent = 'Enter a full path';
        return;
      }
      add.disabled = true;
      let info;
      try {
        info = await api.get(`/admin/path?p=${encodeURIComponent(project.path)}`);
      } catch (err) {
        folderError.textContent = err.message;
        add.disabled = false;
        return;
      }
      if (!ed.alive || ed.selection !== asked) return;
      add.disabled = false;
      if (!info.exists || !info.dir) {
        folderError.textContent = 'Folder not found';
        return;
      }
      ed.addStarter(starter, asked.slot, project.id, project);
    });
    return panelOf(form);
  }

  return { pagePanel, profilePanel, projectForm };
}
