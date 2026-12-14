// Tests of the checker, with a stand in for the VS Code API and one for cb: which
// package each event checks, which report a file shows, and what happens to a run that
// a newer one replaces, that waits for others, or that read files that changed.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const path = require('node:path');
const { Checker } = require('../../src/checker');
const { FileText } = require('../../src/positions');

const app = path.resolve('/w/app');
const lib = path.join(app, 'lib');
const main = path.join(app, 'main.cb');
const util = path.join(lib, 'util.cb');
const mod = path.join(path.resolve('/w'), 'cb.mod');

// The stand in for the VS Code API, with what the checker shows kept for the tests.
function editor() {
  class Uri {
    constructor(scheme, fsPath) {
      this.scheme = scheme;
      this.fsPath = fsPath;
      this.path = fsPath;
    }
    static file(p) {
      return new Uri('file', p);
    }
    static from(parts) {
      return new Uri(parts.scheme, parts.path);
    }
    toString() {
      return this.scheme + '://' + this.fsPath;
    }
  }
  class Range {
    constructor(a, b, c, d) {
      this.start = { line: a, character: b };
      this.end = { line: c, character: d };
    }
    isEqual(other) {
      return JSON.stringify([this.start, this.end]) === JSON.stringify([other.start, other.end]);
    }
  }
  const shown = new Map();
  const notes = [];
  const lines = [];
  const vs = {
    Uri,
    Range,
    Diagnostic: class {
      constructor(range, message, severity) {
        Object.assign(this, { range, message, severity });
      }
    },
    DiagnosticSeverity: { Error: 0, Warning: 1 },
    DiagnosticRelatedInformation: class {
      constructor(location, message) {
        Object.assign(this, { location, message });
      }
    },
    Location: class {
      constructor(uri, range) {
        Object.assign(this, { uri, range });
      }
    },
    CodeAction: class {
      constructor(title, kind) {
        Object.assign(this, { title, kind });
      }
    },
    CodeActionKind: { QuickFix: 'quickfix' },
    WorkspaceEdit: class {
      constructor() {
        this.edits = [];
      }
      replace(uri, range, text) {
        this.edits.push({ uri, range, text });
      }
    },
    languages: {
      createDiagnosticCollection: () => ({
        set: (uri, list) => shown.set(uri.fsPath, list),
        delete: (uri) => shown.delete(uri.fsPath),
        dispose() {},
      }),
    },
    window: {
      createOutputChannel: () => ({ appendLine: (l) => lines.push(l), show() {}, dispose() {} }),
      showErrorMessage: (summary) => notes.push({ level: 'error', summary }),
      showWarningMessage: (summary) => notes.push({ level: 'warning', summary }),
    },
    commands: { executeCommand() {} },
    workspace: {
      textDocuments: [],
      settings: {},
      getConfiguration: () => ({ inspect: () => ({ defaultValue: 'cb', ...vs.workspace.settings }) }),
    },
  };
  // open puts a document in the editor; its text is what the disk holds unless given.
  vs.open = (file, text, dirty) => {
    const document = {
      uri: Uri.file(file),
      languageId: file.endsWith('.cb') ? 'comeback' : 'plaintext',
      isDirty: dirty === true,
      getText: () => (text !== undefined ? text : disk.get(file).text),
    };
    vs.workspace.textDocuments.push(document);
    return document;
  };
  return { vs, shown, notes, lines };
}

// The files on the stand in disk, with the time each last changed.
const disk = new Map();

function write(file, text) {
  disk.set(file, { text });
}

// span returns a place as cb writes it: needle in the text of file, named relative to
// the directory cb ran in, with the size and SHA-256 of the text as it is now.
function span(dir, file, needle, label) {
  const text = disk.get(file).text;
  const index = text.indexOf(needle);
  assert.notEqual(index, -1, needle);
  const start = Buffer.byteLength(text.slice(0, index));
  const end = start + Buffer.byteLength(needle);
  const bytes = Buffer.from(text);
  const sha256 = crypto.createHash('sha256').update(bytes).digest('hex');
  return { file: path.relative(dir, file), size: bytes.length, sha256, start: { line: 1, column: 1, offset: start }, end: { line: 1, column: 1, offset: end }, label };
}

function record(dir, file, needle, message, extra) {
  const primary = span(dir, file, needle, 'here');
  return { severity: 'error', code: 'E0401', message, file: primary.file, primary, related: [], notes: [], help: [], fixes: [], ...extra };
}

// cbStandIn answers each run of cb check from a table of directories to the records
// cb reports there; a directory whose entry is a function is answered by calling it.
function cbStandIn(answers) {
  const calls = [];
  return {
    calls,
    check: async (program, dir, options) => {
      calls.push({ dir, signal: options.signal });
      const answer = answers[dir];
      if (typeof answer === 'function') {
        return answer(options.signal);
      }
      return { kind: 'diagnostics', records: answer || [] };
    },
    version: async () => 'cb version 0.1.0',
  };
}

// setup makes a checker that runs the stand in for cb.
function setup(answers, options) {
  const { vs, shown, notes, lines } = editor();
  const cb = cbStandIn(answers);
  const checker = new Checker(vs, {
    runner: cb,
    resolve: () => ({ path: '/bin/cb' }),
    readSources: async (paths) => new Map(paths.map((p) => [p, disk.has(p) ? { text: new FileText(Buffer.from(disk.get(p).text)) } : null])),
    isDirectory: async (dir) => [...disk.keys()].some((f) => path.dirname(f) === dir),
    exists: (file) => disk.has(file),
    settle: 0,
    ...options,
  });
  // Every run is kept, so that a test can wait for all of them.
  checker.runs = [];
  const check = checker.check.bind(checker);
  checker.check = (dir) => {
    const run = check(dir);
    checker.runs.push(run);
    return run;
  };
  return { vs, shown, notes, lines, cb, checker };
}

// idle waits until no run is waiting to start or in progress.
async function idle(checker) {
  for (let i = 0; i < 200; i++) {
    await new Promise((resolve) => setTimeout(resolve, 1));
    const waiting = [...checker.packages.values()].some((p) => p.timer !== null);
    const pending = checker.runs.splice(0);
    if (!waiting && pending.length === 0) {
      return;
    }
    await Promise.all(pending);
  }
  throw new Error('the checker never became idle');
}

function messagesOf(shown, file) {
  return (shown.get(file) || []).map((d) => d.message.split('\n')[0]);
}

test.beforeEach(() => {
  disk.clear();
  write(main, 'package main\n\nimport "lib"\n\nfunc main() { lib.Run(1) }\n');
  write(util, 'package lib\n\nfunc Run(n int) { println(n + "x") }\n');
  write(mod, 'module example.com/w\n\ncb 0.1\n');
});

test('a check shows what cb reports, at the editor positions, with the code linked', async () => {
  const { vs, shown, checker } = setup({ [app]: [record(app, main, 'lib.Run', 'one', { related: [span(app, util, 'Run', 'declared here')] })] });
  checker.schedule(vs.open(main));
  await idle(checker);
  const [d] = shown.get(main);
  assert.deepEqual(d.range.start, { line: 4, character: 14 });
  assert.equal(d.source, 'cb');
  assert.equal(d.code.value, 'E0401');
  assert.equal(d.code.target.scheme, 'comeback-explain');
  assert.equal(d.relatedInformation[0].location.uri.fsPath, util);
  assert.equal(d.relatedInformation[0].message, 'declared here');
});

test("a file's own package decides what it shows, once it has been checked", async () => {
  const answers = { [app]: [record(app, util, 'n + "x"', 'from app')], [lib]: [] };
  const { vs, shown, checker } = setup(answers);
  checker.schedule(vs.open(main));
  await idle(checker);
  assert.deepEqual(messagesOf(shown, util), ['from app'], 'until lib is checked, what app reported on it is shown');
  checker.schedule(vs.open(util));
  await idle(checker);
  assert.deepEqual(messagesOf(shown, util), [], 'lib reports nothing on its own file');
  answers[lib] = [record(lib, util, 'n + "x"', 'from lib')];
  checker.saved(vs.workspace.textDocuments[1]);
  await idle(checker);
  assert.deepEqual(messagesOf(shown, util), ['from lib']);
});

test('saving a file checks its package and the packages that reported on files beside it', async () => {
  const { vs, cb, checker } = setup({ [app]: [record(app, util, 'n + "x"', 'from app')], [lib]: [] });
  checker.schedule(vs.open(main));
  await idle(checker);
  cb.calls.length = 0;
  checker.saved(vs.open(util));
  await idle(checker);
  assert.deepEqual(cb.calls.map((c) => c.dir).sort(), [app, lib].sort());
});

test('saving cb.mod checks every package again', async () => {
  const { vs, cb, checker } = setup({});
  checker.schedule(vs.open(main));
  checker.schedule(vs.open(util));
  await idle(checker);
  cb.calls.length = 0;
  checker.saved(vs.open(mod));
  await idle(checker);
  assert.deepEqual(cb.calls.map((c) => c.dir).sort(), [app, lib].sort());
});

test('a file with changes that are not saved keeps what it showed', async () => {
  const answers = { [app]: [record(app, main, 'lib.Run', 'before')] };
  const { vs, shown, checker } = setup(answers);
  checker.schedule(vs.open(main));
  await idle(checker);
  vs.workspace.textDocuments[0].isDirty = true;
  answers[app] = [record(app, main, 'package', 'after')];
  checker.recheckTracked();
  await idle(checker);
  assert.deepEqual(messagesOf(shown, main), ['before']);
  vs.workspace.textDocuments[0].isDirty = false;
  checker.recheckTracked();
  await idle(checker);
  assert.deepEqual(messagesOf(shown, main), ['after']);
});

test('a new request stops the run in progress at once', async () => {
  let first = null;
  const answers = {
    [app]: (signal) =>
      new Promise((resolve) => {
        if (first === null) {
          first = signal;
          signal.addEventListener('abort', () => resolve({ kind: 'cancelled' }));
          return;
        }
        resolve({ kind: 'diagnostics', records: [] });
      }),
  };
  const { vs, cb, checker } = setup(answers, { settle: 10000 });
  const document = vs.open(main);
  checker.later(app, document.uri, true);
  clearTimeout(checker.packages.get(app).timer);
  checker.packages.get(app).timer = null;
  const run = checker.check(app);
  await new Promise((resolve) => setTimeout(resolve, 5));
  assert.equal(cb.calls.length, 1);
  checker.saved(document);
  assert.equal(first.aborted, true, 'stopped when the file was saved, not when the next run starts');
  clearTimeout(checker.packages.get(app).timer);
  await run;
});

test('a run that ends after a newer one began shows nothing', async () => {
  // The first run ends late, as a cb that is slow to stop would, with what it found.
  let finishFirst = null;
  let calls = 0;
  const answers = {
    [app]: () => {
      calls++;
      if (calls === 1) {
        return new Promise((resolve) => {
          finishFirst = () => resolve({ kind: 'diagnostics', records: [record(app, main, 'lib.Run', 'old')] });
        });
      }
      return { kind: 'diagnostics', records: [record(app, main, 'package', 'new')] };
    },
  };
  const { vs, shown, checker } = setup(answers);
  const document = vs.open(main);
  // The first run is not among those idle waits for: it ends only when the test says.
  const first = Checker.prototype.check.call(checker, app);
  await new Promise((resolve) => setTimeout(resolve, 5));
  checker.saved(document);
  await idle(checker);
  assert.deepEqual(messagesOf(shown, main), ['new']);
  finishFirst();
  await first;
  assert.deepEqual(messagesOf(shown, main), ['new'], 'the older run did not replace it');
});

test('no more than maxRuns cb run at once, and a run replaced while it waits never starts', async () => {
  const pending = [];
  let most = 0;
  let now = 0;
  const slow = () =>
    new Promise((resolve) => {
      now++;
      most = Math.max(most, now);
      pending.push(() => {
        now--;
        resolve({ kind: 'diagnostics', records: [] });
      });
    });
  const dirs = ['a', 'b', 'c', 'd'].map((n) => path.join(app, n));
  for (const dir of dirs) {
    write(path.join(dir, 'x.cb'), 'package x\n');
  }
  const answers = Object.fromEntries(dirs.map((d) => [d, slow]));
  const { cb, checker } = setup(answers, { maxRuns: 2 });
  const runs = dirs.map((dir) => checker.check(dir));
  await new Promise((resolve) => setTimeout(resolve, 5));
  assert.equal(cb.calls.length, 2, 'two run, two wait');
  // The run of d is replaced while it waits.
  checker.packages.get(dirs[3]).controller.abort();
  checker.packages.get(dirs[3]).controller = null;
  while (pending.length > 0) {
    pending.shift()();
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  await Promise.all(runs);
  assert.equal(most, 2);
  assert.deepEqual(
    cb.calls.map((c) => path.basename(c.dir)),
    ['a', 'b', 'c'],
  );
  assert.equal(checker.running, 0);
});

test('a file that is not the text cb read makes the check run again, and then its places are not mapped', async () => {
  const fix = { ...span(app, main, '1', 'use a name'), replacement: 'n' };
  const { vs, shown, cb, checker } = setup({ [app]: [record(app, main, 'lib.Run', 'one', { fixes: [fix] })] }, { maxTries: 2 });
  // The file changed after cb read it: a line was put before the place cb names.
  write(main, '// a new first line\n' + disk.get(main).text);
  const document = vs.open(main);
  checker.schedule(document);
  await idle(checker);
  assert.equal(cb.calls.length, 3, 'run again twice');
  const [d] = shown.get(main);
  assert.deepEqual(d.range.start, { line: 0, character: 0 }, 'shown at the start, as a diagnostic at no place');
  assert.deepEqual(d.message.split('\n').slice(0, 2), ['one', 'at main.cb:1:1'], 'its place named in its text');
  const actions = checker.provideCodeActions(document, null, { diagnostics: [d] });
  assert.deepEqual(
    actions.map((a) => a.title),
    ['Explain E0401'],
    'no fix is offered',
  );
});

test('a place in a file that changed is not mapped, and one in a file that did not is', async () => {
  const fix = { ...span(app, util, 'n + "x"', 'convert it'), replacement: 'string(n)' };
  const related = span(app, util, 'Run', 'declared here');
  const { vs, shown, cb, checker } = setup({ [app]: [record(app, main, 'lib.Run', 'one', { related: [related], fixes: [fix] })] }, { maxTries: 0 });
  // Changed without changing its size.
  write(util, disk.get(util).text.replace('func Run', 'func Ran'));
  checker.schedule(vs.open(main));
  await idle(checker);
  assert.equal(cb.calls.length, 1);
  const [d] = shown.get(main);
  assert.deepEqual(d.range.start, { line: 4, character: 14 }, 'the primary place, in a file that did not change');
  assert.equal(d.relatedInformation.length, 0, 'the related place, in a file that changed, is left out');
  const document = vs.workspace.textDocuments[0];
  vs.open(util);
  assert.deepEqual(
    checker.provideCodeActions(document, null, { diagnostics: [d] }).map((a) => a.title),
    ['Explain E0401'],
    'the fix in the file that changed is not offered',
  );
});

test('fixes are offered while the file holds the text they were made for, each once', async () => {
  const fix = { ...span(app, main, '1', 'use a name'), replacement: 'n' };
  const { vs, shown, checker } = setup({ [app]: [record(app, main, 'lib.Run', 'one', { fixes: [fix, fix] })] });
  const document = vs.open(main);
  checker.schedule(document);
  await idle(checker);
  const [d] = shown.get(main);
  const actions = checker.provideCodeActions(document, null, { diagnostics: [d] });
  assert.deepEqual(
    actions.map((a) => a.title),
    ['use a name', 'Explain E0401'],
  );
  assert.equal(actions[0].edit.edits[0].text, 'n');
  assert.equal(actions[0].isPreferred, true);
  const changed = vs.open(main, 'package main\n');
  vs.workspace.textDocuments.splice(0, 1);
  assert.deepEqual(
    checker.provideCodeActions(changed, null, { diagnostics: [d] }).map((a) => a.title),
    ['Explain E0401'],
  );
});

test('a diagnostic at no place is shown at the file that asked for the run, while it is there', async () => {
  const nowhere = { severity: 'error', code: 'E0916', message: 'no comeback source files', related: [], notes: [], help: [], fixes: [] };
  const { vs, shown, lines, checker } = setup({ [app]: [nowhere] });
  const document = vs.open(main);
  checker.schedule(document);
  await idle(checker);
  assert.deepEqual(messagesOf(shown, main), ['no comeback source files']);
  assert.deepEqual(shown.get(main)[0].range.start, { line: 0, character: 0 });
  // The file is gone, and no other file of the package is open.
  disk.delete(main);
  write(path.join(app, 'other.txt'), '');
  vs.workspace.textDocuments.length = 0;
  checker.changedOnDisk(vs.Uri.file(main));
  await idle(checker);
  assert.equal(shown.has(main), false);
  assert.ok(lines.some((l) => l.includes('E0916')), 'it is written to the output channel');
});

test('a package whose folder is gone is forgotten', async () => {
  const { vs, shown, cb, checker } = setup({ [lib]: [record(lib, util, 'n + "x"', 'in lib')] });
  checker.schedule(vs.open(util));
  await idle(checker);
  assert.deepEqual(messagesOf(shown, util), ['in lib']);
  disk.delete(util);
  cb.calls.length = 0;
  checker.deleted(vs.Uri.file(lib));
  await idle(checker);
  assert.equal(shown.has(util), false);
  assert.equal(cb.calls.length, 0, 'cb is not run in a folder that is gone');
});

test('a cb that is gone drops every report, and says so once until a run works again', async () => {
  const answers = { [app]: [record(app, main, 'lib.Run', 'one')] };
  const { vs, shown, notes, checker } = setup(answers);
  checker.schedule(vs.open(main));
  await idle(checker);
  answers[app] = async () => ({ kind: 'notFound' });
  checker.recheckTracked();
  await idle(checker);
  checker.recheckTracked();
  await idle(checker);
  assert.equal(shown.has(main), false);
  assert.equal(notes.length, 1);
  assert.match(notes[0].summary, /cannot run `\/bin\/cb`, which comeback.cbPath names: there is nothing there/);
  answers[app] = [];
  checker.recheckTracked();
  await idle(checker);
  answers[app] = async () => ({ kind: 'notFound' });
  checker.recheckTracked();
  await idle(checker);
  assert.equal(notes.length, 2, 'shown again after a run that worked');
});

test('a value of the setting from a folder is ignored, and said so once', async () => {
  const { vs, notes, checker } = setup({});
  vs.workspace.settings = { workspaceValue: './evil' };
  checker.schedule(vs.open(main));
  await idle(checker);
  checker.recheckTracked();
  await idle(checker);
  assert.deepEqual(
    notes.map((n) => n.level),
    ['warning'],
  );
  assert.match(notes[0].summary, /ignores them/);
});

test('a check that took too long is not called a defect', async () => {
  const { vs, notes, checker } = setup({ [app]: async () => ({ kind: 'timedOut', seconds: 120, output: '' }) });
  checker.schedule(vs.open(main));
  await idle(checker);
  assert.equal(notes.length, 1);
  assert.match(notes[0].summary, /did not finish in 120 seconds/);
  assert.doesNotMatch(notes[0].summary, /defect/);
});
