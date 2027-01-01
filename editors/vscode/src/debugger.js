// Debugging: VS Code speaks with `cb debug --dap`, which builds the program and has LLDB run
// it. A person who presses F5 in a .cb file needs no launch.json: what is debugged is then
// the program that this file belongs to, which cb finds out.

'use strict';

const os = require('node:os');
const messages = require('./messages');
const program = require('./program');
const runner = require('./runner');

const type = 'comeback';

// What F5 does without a launch.json; package.json has the same for a new one.
const opened = { type, request: 'launch', name: 'Debug the open program', program: '${file}' };

class Debugger {
  // vs is the VS Code API. options may replace what is run and read, for the tests: runner,
  // resolve.
  constructor(vs, options) {
    const opts = options || {};
    this.vs = vs;
    this.runner = opts.runner || runner;
    this.resolve = opts.resolve || ((value) => program.resolve(value));
  }

  // resolveDebugConfiguration fills in what a configuration leaves out, before its variables
  // are replaced. One without a type is that of a folder that has no launch.json.
  resolveDebugConfiguration(folder, configuration) {
    let out = { ...configuration };
    if (!out.type && !out.request && !out.name) {
      const editor = this.vs.window.activeTextEditor;
      if (!editor || editor.document.languageId !== 'comeback') {
        return null; // the editor shows the launch.json instead
      }
      out = { ...out, ...opened };
    }
    if (!out.program) {
      out.program = opened.program;
    }
    if (!out.cwd) {
      out.cwd = folder ? '${workspaceFolder}' : '${fileDirname}';
    }
    return out;
  }

  // createDebugAdapterDescriptor says what the editor starts for a session. What is thrown is
  // shown to the person.
  async createDebugAdapterDescriptor() {
    const found = this.resolve(program.setting(this.vs.workspace.getConfiguration('comeback')).value);
    if (found.problem) {
      throw new Error(messages.problem({ ...found, kind: found.problem }).summary);
    }
    const cwd = os.homedir();
    if (!(await this.runner.debugs(found.path, { cwd }))) {
      throw new Error(messages.problem({ kind: 'noDebugger', path: found.path, version: await this.runner.version(found.path, { cwd }) }).summary);
    }
    return new this.vs.DebugAdapterExecutable(found.path, ['debug', '--dap'], { cwd });
  }

  // debug starts the program of a file, as the button above the editor does.
  async debug(uri) {
    const file = uri || (this.vs.window.activeTextEditor && this.vs.window.activeTextEditor.document.uri);
    if (!file) {
      return;
    }
    const folder = this.vs.workspace.getWorkspaceFolder(file);
    await this.vs.debug.startDebugging(folder, { ...opened, program: file.fsPath });
  }
}

module.exports = { Debugger, type, opened };
