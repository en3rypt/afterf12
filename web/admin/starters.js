// The starter templates. build() returns what one of them adds: what its key
// looks like and does, and the macro or prompt that the key needs.

const EDITORS = ['com.todesktop.230313mzl4w4u92', 'com.microsoft.VSCode', 'dev.zed.Zed', 'com.apple.dt.Xcode'];
const TERMINALS = ['com.googlecode.iterm2', 'com.mitchellh.ghostty', 'com.apple.Terminal'];
const SLACK = 'com.tinyspeck.slackmacgap';
const CALENDAR = 'com.apple.iCal';
const MAIL = 'com.apple.mail';
const ZOOM = 'us.zoom.xos';

const installed = (apps, ids) => ids.filter((id) => apps.some((app) => app.id === id));
const editor = (apps) => installed(apps, EDITORS)[0];
const terminal = (apps) => installed(apps, TERMINALS)[0];

const openIn = (app) => ({ type: 'path.open', path: '${project.path}', ...(app && { app }) });
const openApps = (apps, ids) => installed(apps, ids).map((app) => ({ type: 'app.open', app }));
const shell = (script) => ({ type: 'shell', script });

// A starter that makes a macro and the key that runs it.
function macro(id, name, note, icon, { needsProject = false, hold = false, label = name }, steps) {
  return {
    id,
    name,
    note,
    icon,
    needsProject,
    build({ projectId, apps, newId }) {
      const made = {
        id: newId('m'),
        name,
        ...(needsProject && { project: projectId }),
        icon: { type: 'symbol', value: icon },
        steps: steps(apps),
      };
      return { label, hold, action: { type: 'macro', macro: made.id }, macro: made };
    },
  };
}

export const STARTERS = [
  macro('start', 'Start project',
    'Opens the project in your editor and terminal, runs npm run dev, then opens localhost:3000',
    'run', { needsProject: true, hold: true }, (apps) => [
      openIn(editor(apps)),
      openIn(terminal(apps)),
      { ...shell('npm run dev'), detach: true, unlessPort: 3000 },
      { type: 'wait.port', port: 3000, timeoutMs: 60000 },
      { type: 'url.open', url: 'http://localhost:3000' },
    ]),
  macro('tests', 'Run tests', 'Runs npm test in the project folder',
    'test', { needsProject: true }, () => [shell('npm test')]),
  macro('build', 'Build', 'Runs npm run build in the project folder',
    'terminal', { needsProject: true }, () => [shell('npm run build')]),
  // The output of a run that ends well is not shown on the phone, so changes end it red.
  macro('gitstatus', 'Show git status',
    'Green when everything is committed, red when there are changes. Tap a red key to see them.',
    'branch', { needsProject: true, label: 'Git status' },
    () => [shell('git status --short --branch && test -z "$(git status --porcelain)"')]),
  macro('gitpull', 'Git pull', 'Pulls new commits. Stops if a merge would be needed.',
    'branch', { needsProject: true, hold: true }, () => [shell('git pull --ff-only')]),
  macro('gitpush', 'Commit and push', 'Commits all changes as "Work in progress" and pushes them',
    'branch', { needsProject: true, hold: true }, () => [
      shell('git add -A && git commit -m "Work in progress" && git push'),
    ]),
  macro('day', 'Start of day', 'Opens Slack, Calendar and Mail, if installed',
    'day', {}, (apps) => openApps(apps, [SLACK, CALENDAR, MAIL])),
  macro('meeting', 'Meeting mode', 'Mutes the microphone and opens Zoom, if installed',
    'meet', {}, (apps) => [
      { type: 'system', op: 'mic.mute', value: true },
      ...openApps(apps, [ZOOM]),
    ]),
  {
    id: 'snippet',
    name: 'Snippet',
    note: 'Copies a text you choose to the clipboard',
    icon: 'clip',
    needsProject: false,
    build: () => ({ label: 'Snippet', hold: false, action: { type: 'clipboard', text: 'Your text' } }),
  },
  {
    id: 'newclaude',
    name: 'New Claude session',
    note: 'Opens Claude in the project folder, in a new terminal window',
    icon: 'plus',
    needsProject: true,
    build: ({ projectId }) => ({
      label: 'New Claude session',
      hold: false,
      action: { type: 'claude.new', project: projectId, mode: 'terminal' },
    }),
  },
  {
    id: 'prompt',
    name: 'Send a prompt',
    note: 'Copies a prompt and brings the chosen session to the front',
    icon: 'terminal',
    needsProject: false,
    build({ newId }) {
      const prompt = { id: newId('pr'), name: 'Run tests', text: 'Run the test suite and fix failures.' };
      return { label: prompt.name, hold: false, action: { type: 'claude.prompt', prompt: prompt.id }, prompt };
    },
  },
];
