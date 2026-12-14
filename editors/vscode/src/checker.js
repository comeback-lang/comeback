// The checker runs cb check on the packages of the .cb files the editor has open, and
// shows what it reports. It is given the VS Code API rather than taking it, so that the
// unit tests can drive it with a stand in, and a stand in for cb.

'use strict';

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { mapDiagnostics, pathsOf, fixesToOffer } = require('./mapping');
const { Reports, isUnder } = require('./reports');
const files = require('./files');
const program = require('./program');
const runner = require('./runner');
const messages = require('./messages');

const language = 'comeback';
const explainScheme = 'comeback-explain';
// How long before a run began a file may have changed and still count as changed during
// the run, in milliseconds. It must stay below the wait before a run, 50 ms, or every
// save would count as a change during the run it starts.
const staleMargin = 20;

class Checker {
  // vs is the VS Code API. options may replace what the checker runs and reads, for the
  // tests: runner, resolve, readSources, isDirectory, exists; and its limits: settle, how
  // long to wait after a file is opened or saved before checking its package, so that
  // files opened together are checked in one run; maxRuns, how many cb may run at once;
  // maxTries, how many times a check is run again when a file changes while it runs.
  constructor(vs, options) {
    const opts = options || {};
    this.vs = vs;
    this.runner = opts.runner || runner;
    this.resolve = opts.resolve || ((value) => program.resolve(value));
    this.readSources = opts.readSources || files.readSources;
    this.isDirectory = opts.isDirectory || isDirectory;
    this.exists = opts.exists || fs.existsSync;
    this.now = opts.now || Date.now;
    this.settle = opts.settle === undefined ? 50 : opts.settle;
    this.maxRuns = opts.maxRuns || 4;
    this.maxTries = opts.maxTries === undefined ? 3 : opts.maxTries;
    this.collection = vs.languages.createDiagnosticCollection(language);
    this.output = vs.window.createOutputChannel('comeback');
    this.reports = new Reports();
    // The packages, by directory: the timer of the next run, the run in progress, how
    // many times it was run again, and the file a diagnostic at no place is shown at.
    this.packages = new Map();
    // The summaries of the problems already shown, each with its scope: '' for a
    // problem of the program, which the next run that works ends; the directory of a
    // package for a problem of its check, which its next run that works ends; and
    // 'setting' for one that only a change of the setting ends.
    this.shown = new Map();
    // The runs of cb in progress, and those waiting for one to end.
    this.running = 0;
    this.waiting = [];
  }

  // schedule checks the package of a document that was opened.
  schedule(document) {
    if (isSource(document)) {
      this.later(path.dirname(document.uri.fsPath), document.uri, true);
    }
  }

  // saved checks again what a saved document may change: its package, and the packages
  // whose last check reported on a file beside it, which import its package; for
  // cb.mod, every package.
  saved(document) {
    if (document.uri.scheme !== 'file') {
      return;
    }
    if (path.basename(document.uri.fsPath) === 'cb.mod') {
      this.recheckTracked();
      return;
    }
    if (!isSource(document)) {
      return;
    }
    const dir = path.dirname(document.uri.fsPath);
    this.later(dir, document.uri, true);
    for (const other of this.reports.reportingIn(dir, false)) {
      this.later(other, undefined, true);
    }
  }

  // changedOnDisk checks again what a file made, changed or deleted outside the editor
  // may change.
  changedOnDisk(uri) {
    if (uri.scheme !== 'file') {
      return;
    }
    const file = uri.fsPath;
    if (path.basename(file) === 'cb.mod') {
      this.recheckTracked();
      return;
    }
    const dir = path.dirname(file);
    if (this.trackedDirs().has(dir)) {
      this.later(dir, undefined, true);
    }
    for (const other of this.reports.reportingIn(dir, false)) {
      this.later(other, undefined, true);
    }
  }

  // deleted checks again what a file or a folder deleted in the editor may change. A
  // package whose folder is gone is forgotten by its next check.
  deleted(uri) {
    if (uri.scheme !== 'file') {
      return;
    }
    const gone = uri.fsPath;
    if (path.basename(gone) === 'cb.mod') {
      this.recheckTracked();
      return;
    }
    for (const dir of this.trackedDirs()) {
      if (isUnder(dir, gone) || dir === path.dirname(gone)) {
        this.later(dir, undefined, true);
      }
    }
    for (const other of this.reports.reportingIn(gone, true)) {
      this.later(other, undefined, true);
    }
  }

  // recheckAll checks every package again, and shows every problem again.
  recheckAll() {
    this.shown.clear();
    this.recheckTracked();
  }

  // recheckTracked checks again every package that has been checked or has a file open.
  recheckTracked() {
    for (const dir of this.trackedDirs()) {
      this.later(dir, undefined, true);
    }
  }

  trackedDirs() {
    const dirs = new Set(this.reports.dirs());
    for (const document of this.vs.workspace.textDocuments) {
      if (isSource(document)) {
        dirs.add(path.dirname(document.uri.fsPath));
      }
    }
    return dirs;
  }

  // later checks the package in dir soon. A run of it in progress is stopped at once:
  // it read the files as they were before. trigger is the file that asked for the run,
  // where a diagnostic at no place is shown; fresh says that a person asked for it, and
  // not the checker itself.
  later(dir, trigger, fresh) {
    const pkg = this.package(dir);
    if (trigger !== undefined) {
      pkg.trigger = trigger;
    }
    if (fresh) {
      pkg.tries = 0;
    }
    if (pkg.controller !== null) {
      pkg.controller.abort();
      pkg.controller = null;
    }
    clearTimeout(pkg.timer);
    pkg.timer = setTimeout(() => {
      pkg.timer = null;
      this.check(dir);
    }, this.settle);
  }

  package(dir) {
    if (!this.packages.has(dir)) {
      this.packages.set(dir, { controller: null, timer: null, tries: 0, trigger: undefined });
    }
    return this.packages.get(dir);
  }

  // check runs cb check on the package in dir, and shows what it reports. It settles
  // when the run is over, or when a newer one took its place.
  async check(dir) {
    const pkg = this.package(dir);
    const controller = new AbortController();
    pkg.controller = controller;
    const current = () => pkg.controller === controller;
    if (!(await this.isDirectory(dir))) {
      if (current()) {
        pkg.controller = null;
        this.forget(dir);
      }
      return;
    }
    if (!current()) {
      return;
    }
    const found = this.findProgram();
    if (found.problem) {
      pkg.controller = null;
      this.unusable(found.problem);
      return;
    }
    const release = await this.slot(controller.signal);
    if (release === null) {
      return;
    }
    let result;
    let read = null;
    let started;
    try {
      started = this.now();
      result = await this.runner.check(found.path, dir, { signal: controller.signal });
      if (result.kind === 'diagnostics' && current()) {
        read = await this.readSources(pathsOf(result.records, dir));
      }
    } finally {
      release();
    }
    if (!current()) {
      return;
    }
    pkg.controller = null;
    switch (result.kind) {
      case 'cancelled':
        return;
      case 'diagnostics': {
        // A file changed after the run began, outside the editor: cb may have read it
        // as it was before, and the places it reports may not fit the text read now.
        // The check runs again; if the files keep changing, what it found is shown
        // without its fixes, which are never applied to text they were not made for.
        // The clock of a file system may run a tick behind, hence the margin, which is
        // well below the wait before a run.
        const changed = [...read.values()].some((r) => r !== null && r.mtimeMs >= started - staleMargin);
        if (changed && pkg.tries < this.maxTries) {
          pkg.tries++;
          this.later(dir, undefined, false);
          return;
        }
        pkg.tries = 0;
        const mapped = mapDiagnostics(result.records, dir, (file) => {
          const r = read.get(file);
          return r ? r.text : null;
        });
        if (changed) {
          for (const d of allOf(mapped)) {
            d.fixes = [];
          }
        }
        this.publish(dir, mapped);
        this.settled(dir);
        this.output.appendLine('cb check ' + dir + ': ' + result.records.length + ' diagnostics, ' + (this.now() - started) + ' ms');
        return;
      }
      case 'dirGone':
        this.forget(dir);
        return;
      case 'notFound':
        this.unusable({ kind: 'missing', path: found.path, fromPath: found.fromPath === true, state: 'none' });
        return;
      case 'cannotRun':
        this.unusable({ kind: 'cannotRun', path: found.path, reason: result.error.message, code: result.error.code });
        return;
      case 'tooOld': {
        const seen = await this.runner.version(found.path, { cwd: os.homedir() });
        this.unusable({ kind: 'tooOld', path: found.path, version: seen });
        return;
      }
      case 'timedOut':
        // What the package was reported to have may no longer hold.
        this.forget(dir);
        this.report({ kind: 'timedOut', path: found.path, dir, seconds: result.seconds, output: result.output }, dir);
        return;
      case 'abnormal':
        this.forget(dir);
        this.report({ kind: 'abnormal', path: found.path, dir, how: result.how, output: result.output }, dir);
        return;
    }
  }

  // slot waits until fewer than maxRuns runs of cb are in progress. It settles with the
  // function that ends the run, or with null when signal is aborted first.
  slot(signal) {
    return new Promise((resolve) => {
      const take = () => {
        this.running++;
        let ended = false;
        resolve(() => {
          if (!ended) {
            ended = true;
            this.running--;
            while (this.running < this.maxRuns && this.waiting.length > 0) {
              this.waiting.shift().take();
            }
          }
        });
      };
      if (this.running < this.maxRuns) {
        take();
        return;
      }
      const waiter = { take };
      this.waiting.push(waiter);
      signal.addEventListener(
        'abort',
        () => {
          const i = this.waiting.indexOf(waiter);
          if (i !== -1) {
            this.waiting.splice(i, 1);
            resolve(null);
          }
        },
        { once: true },
      );
    });
  }

  // findProgram returns the cb to run, with fromPath when it was found on the PATH, or
  // the problem that there is none.
  findProgram() {
    const chosen = program.setting(this.vs.workspace.getConfiguration(language));
    if (chosen.ignored) {
      // VS Code reads a setting of scope machine from the user's settings only. This
      // check holds even if it did not, and tells the user why their value is not used.
      this.report({ kind: 'ignoredSetting' }, 'setting', 'warning');
    }
    const found = this.resolve(chosen.value);
    if (found.problem) {
      return { problem: { ...found, kind: found.problem } };
    }
    return found;
  }

  // publish replaces what the package in dir was reported to have with what its last
  // run found.
  publish(dir, mapped) {
    const previous = this.reports.get(dir) || new Map();
    const next = new Map();
    for (const [file, { diagnostics }] of mapped.files) {
      const uri = this.vs.Uri.file(file);
      next.set(uri.toString(), { path: file, entries: diagnostics.map((d) => this.entry(d, false)) });
    }
    // A file with changes that are not saved keeps what it showed: cb checked the file
    // as saved, and the places it reports may not fit the text in the editor.
    for (const key of new Set([...previous.keys(), ...next.keys()])) {
      if (!this.isDirty(key)) {
        continue;
      }
      const kept = previous.has(key) ? previous.get(key).entries.filter((e) => !e.unlocated) : [];
      if (kept.length > 0) {
        next.set(key, { path: previous.get(key).path, entries: kept });
      } else {
        next.delete(key);
      }
    }
    if (mapped.unlocated.length > 0) {
      const anchor = this.anchor(dir);
      if (anchor === null) {
        for (const d of mapped.unlocated) {
          this.output.appendLine('cb check ' + dir + ': ' + d.code + ' ' + d.message);
        }
      } else {
        const key = anchor.toString();
        const at = next.has(key) ? next.get(key) : { path: anchor.fsPath, entries: [] };
        const start = { line: 0, character: 0 };
        const entries = [...at.entries, ...mapped.unlocated.map((d) => this.entry({ ...d, range: { start, end: start } }, true))];
        next.set(key, { path: at.path, entries });
      }
    }
    this.refresh(this.reports.set(dir, next));
  }

  // anchor returns the file a diagnostic of the package in dir that is at no place is
  // shown at: the file that asked for the run, or else a file of the package that is
  // open, if it is still there; or null.
  anchor(dir) {
    const candidates = [];
    const trigger = this.package(dir).trigger;
    if (trigger !== undefined) {
      candidates.push(trigger);
    }
    for (const document of this.vs.workspace.textDocuments) {
      if (isSource(document) && path.dirname(document.uri.fsPath) === dir) {
        candidates.push(document.uri);
      }
    }
    return candidates.find((uri) => this.exists(uri.fsPath)) || null;
  }

  // forget drops what the package in dir was reported to have.
  forget(dir) {
    this.refresh(this.reports.forget(dir));
  }

  // unusable says that cb cannot be run, and drops every report: none can be checked
  // again until it can.
  unusable(what) {
    this.report(what, '');
    this.refresh(this.reports.forgetAll());
  }

  // refresh shows the diagnostics of files, given as a map from key to path.
  refresh(touched) {
    for (const [key, file] of touched) {
      const shown = this.reports.shown(key, file).map((e) => e.diagnostic);
      const uri = this.vs.Uri.file(file);
      if (shown.length === 0) {
        this.collection.delete(uri);
      } else {
        this.collection.set(uri, shown);
      }
    }
  }

  isDirty(key) {
    return this.vs.workspace.textDocuments.some((d) => d.uri.toString() === key && d.isDirty);
  }

  // textOf returns the text of a file open in the editor, or null when it is not open.
  textOf(file) {
    const key = this.vs.Uri.file(file).toString();
    const document = this.vs.workspace.textDocuments.find((d) => d.uri.toString() === key);
    return document === undefined ? null : document.getText();
  }

  // report says what went wrong with cb: in the output channel every time, and in a
  // notification once until what ends it, as the scope says.
  report(what, scope, level) {
    const text = messages.problem(what);
    this.output.appendLine(text.detail);
    if (this.shown.has(text.summary)) {
      return;
    }
    this.shown.set(text.summary, scope);
    const settings = 'Open Settings';
    const output = 'Show Output';
    const window = this.vs.window;
    const shown = level === 'warning' ? window.showWarningMessage(text.summary, settings, output) : window.showErrorMessage(text.summary, settings, output);
    Promise.resolve(shown).then((choice) => {
      if (choice === settings) {
        this.vs.commands.executeCommand('workbench.action.openSettings', 'comeback.cbPath');
      } else if (choice === output) {
        this.output.show(true);
      }
    });
  }

  // settled ends the problems that a run of the package in dir that worked shows are
  // over: those of the program, and those of the package's checks.
  settled(dir) {
    for (const [summary, scope] of [...this.shown]) {
      if (scope === '' || scope === dir) {
        this.shown.delete(summary);
      }
    }
  }

  // entry makes VS Code's diagnostic of a mapped one.
  entry(d, unlocated) {
    const vs = this.vs;
    const shown = new vs.Diagnostic(range(vs, d.range), d.message, d.severity === 'warning' ? vs.DiagnosticSeverity.Warning : vs.DiagnosticSeverity.Error);
    shown.source = 'cb';
    // The code is a link to its explanation.
    shown.code = { value: d.code, target: explainUri(vs, d.code) };
    shown.relatedInformation = d.related.map(
      (r) => new vs.DiagnosticRelatedInformation(new vs.Location(vs.Uri.file(r.path), range(vs, r.range)), r.label || d.headline),
    );
    const at = d.range;
    const key = d.code + ' ' + at.start.line + ':' + at.start.character + ' ' + at.end.line + ':' + at.end.character + ' ' + d.message;
    return { plain: d, diagnostic: shown, key, unlocated };
  }

  // provideCodeActions offers, for each diagnostic of cb under the cursor, the fixes
  // the compiler offers that still apply, and its explanation.
  provideCodeActions(document, _range, context) {
    const vs = this.vs;
    const actions = [];
    const explained = new Set();
    const entries = this.reports.shown(document.uri.toString(), document.uri.fsPath);
    for (const shown of context.diagnostics) {
      if (shown.source !== 'cb') {
        continue;
      }
      const matching = entries.filter((e) => same(e.diagnostic, shown));
      if (matching.length === 0) {
        continue;
      }
      // Several packages may report one diagnostic: each fix is offered once.
      const offered = new Map();
      for (const e of matching) {
        for (const fix of fixesToOffer(e.plain, (file) => this.textOf(file))) {
          const r = fix.range;
          offered.set([fix.path, r.start.line, r.start.character, r.end.line, r.end.character, fix.replacement].join('\u0000'), fix);
        }
      }
      for (const fix of offered.values()) {
        const action = new vs.CodeAction(fix.label || 'Apply the fix cb offers', vs.CodeActionKind.QuickFix);
        action.diagnostics = [shown];
        action.edit = new vs.WorkspaceEdit();
        action.edit.replace(vs.Uri.file(fix.path), range(vs, fix.range), fix.replacement);
        action.isPreferred = offered.size === 1;
        actions.push(action);
      }
      const code = matching[0].plain.code;
      if (!explained.has(code)) {
        explained.add(code);
        const action = new vs.CodeAction('Explain ' + code, vs.CodeActionKind.QuickFix);
        action.diagnostics = [shown];
        action.command = { command: 'comeback.explain', title: 'Explain ' + code, arguments: [code] };
        actions.push(action);
      }
    }
    return actions;
  }

  dispose() {
    for (const pkg of this.packages.values()) {
      clearTimeout(pkg.timer);
      if (pkg.controller !== null) {
        pkg.controller.abort();
      }
    }
    this.collection.dispose();
    this.output.dispose();
  }
}

// isSource says whether a document is a .cb file on disk.
function isSource(document) {
  return document.languageId === language && document.uri.scheme === 'file';
}

// allOf returns every diagnostic of a mapped run.
function allOf(mapped) {
  const all = [...mapped.unlocated];
  for (const { diagnostics } of mapped.files.values()) {
    all.push(...diagnostics);
  }
  return all;
}

// same says whether a diagnostic VS Code hands back is the one the extension made: it
// hands back a copy.
function same(made, given) {
  const code = given.code !== null && typeof given.code === 'object' ? given.code.value : given.code;
  return code === made.code.value && given.message === made.message && given.range.isEqual(made.range);
}

function range(vs, r) {
  return new vs.Range(r.start.line, r.start.character, r.end.line, r.end.character);
}

function explainUri(vs, code) {
  return vs.Uri.from({ scheme: explainScheme, path: code });
}

async function isDirectory(dir) {
  try {
    return (await fs.promises.stat(dir)).isDirectory();
  } catch {
    return false;
  }
}

module.exports = { Checker, language, explainScheme, explainUri };
