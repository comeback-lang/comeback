// The language server of cb as the extension runs it: cb lsp is found, started, watched
// and stopped here. Everything that is said of a program comes from it. The VS Code API
// and the client of the protocol are given, so that the unit tests can drive this with a
// stand in for each.

'use strict';

const os = require('node:os');
const explain = require('./explain');
const messages = require('./messages');
const program = require('./program');
const runner = require('./runner');

const language = 'comeback';

// A server that ends by itself is started again, but for one that ends this often within
// this many milliseconds.
const crashes = 5;
const crashTime = 3 * 60 * 1000;

// What the editor asks the server about: the files of a program, and the file that names
// its module, where cb may find something wrong and offer a fix.
const selector = [
  { scheme: 'file', language },
  { scheme: 'file', pattern: '**/cb.mod' },
];

class Server {
  // vs is the VS Code API, and makeClient returns a client of the protocol for a program
  // and the options of vscode-languageclient. options may replace what is run and read,
  // for the tests: runner, resolve, now.
  constructor(vs, makeClient, options) {
    const opts = options || {};
    this.vs = vs;
    this.makeClient = makeClient;
    this.runner = opts.runner || runner;
    this.resolve = opts.resolve || ((value) => program.resolve(value));
    this.now = opts.now || Date.now;
    this.output = vs.window.createOutputChannel('comeback', { log: true });
    this.client = null;
    this.path = '';
    this.ended = []; // when the server ended by itself
    this.last = Promise.resolve();
  }

  // start starts the server that the settings name, in place of the one that runs. What
  // is asked for meanwhile is done after it, so that two never run side by side.
  start() {
    return this.then(async () => {
      await this.end();
      this.ended = [];
      await this.begin();
    });
  }

  stop() {
    return this.then(() => this.end());
  }

  then(work) {
    this.last = this.last.then(work).catch((error) => this.output.error(String((error && error.stack) || error)));
    return this.last;
  }

  async begin() {
    const set = program.setting(this.vs.workspace.getConfiguration('comeback'));
    if (set.ignored) {
      this.tell({ kind: 'ignoredSetting' }, 'warning');
    }
    const found = this.resolve(set.value);
    if (found.problem) {
      this.tell({ ...found, kind: found.problem });
      return;
    }
    this.path = found.path;
    // The server is not started in the folder of a program, and is told of it by the editor.
    const cwd = os.homedir();
    const probed = await this.runner.probe(found.path, { cwd });
    switch (probed.kind) {
      case 'ready':
        break;
      case 'notFound':
        this.tell({ kind: 'missing', path: found.path, state: 'none', fromPath: found.fromPath });
        return;
      case 'cannotRun':
        this.tell({ kind: 'cannotRun', path: found.path, reason: probed.error.message, code: probed.error.code });
        return;
      case 'tooOld':
        this.tell({ kind: 'tooOld', path: found.path, version: await this.runner.version(found.path, { cwd }) });
        return;
      default:
        this.tell({ kind: 'abnormal', path: found.path, how: probed.how, output: probed.output });
        return;
    }
    const client = this.makeClient({ command: found.path, args: ['lsp'], options: { cwd } }, this.options());
    this.client = client;
    try {
      await client.start();
    } catch (error) {
      this.client = null;
      this.tell({ kind: 'abnormal', path: found.path, how: 'it did not answer the first message of the editor', output: String((error && error.message) || error) });
    }
  }

  async end() {
    const client = this.client;
    this.client = null;
    if (client !== null && client.needsStop()) {
      await client.stop();
    }
  }

  // options returns what the client of the protocol is told.
  options() {
    const vs = this.vs;
    return {
      documentSelector: selector,
      diagnosticCollectionName: language,
      outputChannel: this.output,
      // The settings are read when the server starts, and sent again when they change.
      initializationOptions: () => settings(vs),
      synchronize: { configurationSection: language },
      initializationFailedHandler: () => false,
      markdown: { isTrusted: false, supportHtml: false },
      errorHandler: { error: (error, message, count) => this.failed(count), closed: () => this.closed() },
      middleware: { handleDiagnostics: (uri, diagnostics, next) => next(uri, explain.link(vs, diagnostics)) },
    };
  }

  // failed says what to do when a message could not be read or written: 1 goes on, and 2
  // ends the server, as ErrorAction of the client counts them.
  failed(count) {
    return { action: count !== undefined && count <= 3 ? 1 : 2, handled: true };
  }

  // closed says what to do when the server ended by itself: 1 leaves it so, and 2 starts
  // it again, as CloseAction of the client counts them.
  closed() {
    const now = this.now();
    this.ended = [...this.ended.filter((at) => now - at < crashTime), now];
    if (this.ended.length < crashes) {
      this.output.warn('cb lsp ended by itself, and is started again');
      return { action: 2, handled: true };
    }
    this.tell({ kind: 'crashed', path: this.path, times: this.ended.length, minutes: crashTime / 60000 });
    return { action: 1, handled: true };
  }

  // tell says what went wrong: in the output in full, and in a notification.
  tell(what, level) {
    const text = messages.problem(what);
    const window = this.vs.window;
    const [settingsButton, outputButton] = ['Open Settings', 'Show Output'];
    let shown;
    if (level === 'warning') {
      this.output.warn(text.detail);
      shown = window.showWarningMessage(text.summary, settingsButton, outputButton);
    } else {
      this.output.error(text.detail);
      shown = window.showErrorMessage(text.summary, settingsButton, outputButton);
    }
    Promise.resolve(shown).then((choice) => {
      if (choice === settingsButton) {
        this.vs.commands.executeCommand('workbench.action.openSettings', 'comeback.cbPath');
      } else if (choice === outputButton) {
        this.output.show(true);
      }
    });
  }
}

// settings returns what the server is told at its start.
function settings(vs) {
  const configuration = vs.workspace.getConfiguration(language);
  return {
    hints: configuration.get('hints'),
    inlayHints: { moved: configuration.get('inlayHints.moved'), freed: configuration.get('inlayHints.freed') },
  };
}

module.exports = { Server, language, selector };
