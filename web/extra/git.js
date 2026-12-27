// The session sheet's lines about Git, the pull request, its checks and the last
// test run. Counts are for every phone; the title and the names of checks are
// asked for only with the right to read, over an encrypted connection.

import { el } from '/s/shared/dom.js';
import { SECURE } from '/s/phone/pair.js';

const REVIEW = { approved: 'approved', changes: 'changes requested', required: 'review required' };
const NAMES = 10; // names of checks, at most

const list = (...parts) => parts.filter(Boolean).join(', ');
const count = (n, word) => n > 0 && `${n} ${word}`;

export function mountGit({ get, now = Date.now, can }) {
  const node = el('div', { class: 'head' });
  let session;
  let asked = ''; // the pull request the detail belongs to
  let detail = null;

  function age(at) {
    const s = (now() - at) / 1000;
    if (s < 60) return 'just now';
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    return `${Math.floor(s / 86400)} d ago`;
  }

  function render() {
    const { repo, test } = session;
    const lines = [];
    const add = (text) => text && lines.push(el('p', { class: 'dim' }, text));
    if (repo) {
      const {
        branch, commit, upstream, conflicts, failed, pr,
      } = repo;
      const known = repo.at > 0; // 0: there are no older values
      if (known) {
        add(list(branch || `At commit ${commit}`, branch && !upstream && 'no upstream',
          count(repo.ahead, 'ahead'), count(repo.behind, 'behind'), repo.worktree && 'worktree'));
      }
      if (repo.op) add(`${repo.op[0].toUpperCase()}${repo.op.slice(1)} in progress`);
      if (failed && !known) {
        add('Git status isn\'t available');
      } else {
        const files = list(count(conflicts, conflicts > 1 ? 'conflicts' : 'conflict'),
          count(repo.changed, 'changed'), count(repo.untracked, 'untracked'));
        add(list(files || 'No changes', count(repo.stash, 'stashed'), failed && age(repo.at)));
      }
      if (pr) {
        // It is asked every 10 minutes, so an age shows only when that fails.
        add(list(`Pull request ${pr.number}`, pr.state, REVIEW[pr.review], pr.conflicts && 'has conflicts',
          pr.at > 0 && now() - pr.at > 1200000 && age(pr.at)));
        if (detail) lines.push(el('p', {}, detail.title));
        const checks = list(count(pr.passed, 'passed'), count(pr.failed, 'failed'), count(pr.running, 'running'));
        add(checks ? `Checks: ${checks}` : 'No checks');
        // They come failed first, then running.
        for (const check of (detail?.checks ?? []).filter((c) => c.state !== 'passed').slice(0, NAMES)) {
          lines.push(el('p', {}, `${check.name}: ${check.state}`));
        }
      }
    }
    if (test) {
      add(list(`Last test command ${test.ok ? 'passed' : 'failed'}`, `${age(test.at)}: ${test.name}`,
        test.edited && 'before the latest edits'));
    }
    node.hidden = !lines.length;
    node.replaceChildren(...lines);
  }

  // Asks again when the pull request has changed. Without an answer, the lines
  // stay as they are for every phone.
  async function ask() {
    const { id, repo } = session;
    const want = get && SECURE && repo?.pr && can('read') ? JSON.stringify(repo.pr) : '';
    if (want === asked) return;
    // Nothing of another pull request, or without the right, stays.
    if (!want || JSON.parse(asked || '{}').number !== repo.pr.number) detail = null;
    asked = want;
    if (!want) return;
    let answer = null;
    try {
      answer = await get(`/api/repo?id=${encodeURIComponent(id)}`);
    } catch { /* refused or not reached: no title and no names */ }
    if (asked !== want) return;
    detail = answer;
    render();
  }

  const timer = setInterval(render, 30000); // for the ages

  return {
    node,
    update(value) {
      session = value;
      ask();
      render();
    },
    destroy() {
      clearInterval(timer);
      asked = null; // a late answer is dropped
    },
  };
}
