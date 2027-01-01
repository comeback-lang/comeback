// The end to end test of the debugger, run inside VS Code by run.js, in a folder that is
// trusted: no program runs in another one. The program of two files stops at a breakpoint,
// its variables are read, and it goes on to its end.

'use strict';

const vscode = require('vscode');
const assert = require('node:assert/strict');
const path = require('node:path');

const limit = 60000;

// Seen keeps what the adapter tells the editor, and hands out each event once.
class Seen {
  constructor() {
    this.events = [];
    this.wrote = '';
  }

  onDidSendMessage(m) {
    if (m.type !== 'event') {
      return;
    }
    if (m.event === 'output' && m.body.category === 'stdout') {
      this.wrote += m.body.output;
      return;
    }
    this.events.push(m);
  }

  async next(name) {
    const until = Date.now() + limit;
    for (;;) {
      const i = this.events.findIndex((e) => e.event === name);
      if (i >= 0) {
        return this.events.splice(i, 1)[0].body || {};
      }
      if (Date.now() > until) {
        throw new Error('gave up waiting for the event ' + name + '; seen: ' + JSON.stringify(this.events));
      }
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
  }
}

async function run() {
  assert.equal(vscode.workspace.isTrusted, true, 'the folder is trusted');
  const seen = new Seen();
  vscode.debug.registerDebugAdapterTrackerFactory('comeback', { createDebugAdapterTracker: () => seen });

  const pages = await vscode.workspace.openTextDocument(vscode.Uri.file(path.join(process.env.CB_E2E_FOLDER, 'right', 'pages.cb')));
  await vscode.window.showTextDocument(pages);
  const line = pages.positionAt(pages.getText().indexOf('return len(p.text)')).line;
  vscode.debug.addBreakpoints([new vscode.SourceBreakpoint(new vscode.Location(pages.uri, new vscode.Position(line, 0)))]);
  await vscode.commands.executeCommand('comeback.debug');

  const stopped = await seen.next('stopped');
  assert.equal(stopped.reason, 'breakpoint');
  const session = vscode.debug.activeDebugSession;
  const { stackFrames } = await session.customRequest('stackTrace', { threadId: stopped.threadId, startFrame: 0, levels: 20 });
  assert.equal(stackFrames[0].name, 'main.keep');
  assert.equal(stackFrames[0].line, line + 1);
  assert.equal(stackFrames[0].source.path, pages.uri.fsPath);
  const { scopes } = await session.customRequest('scopes', { frameId: stackFrames[0].id });
  const { variables } = await session.customRequest('variables', { variablesReference: scopes[0].variablesReference });
  assert.deepEqual(
    variables.map((v) => [v.name, v.type, v.value]),
    [['p', 'Page', '{text: [1, 2]}']],
  );

  await session.customRequest('continue', { threadId: stopped.threadId });
  assert.equal((await seen.next('exited')).exitCode, 0);
  await seen.next('terminated');
  assert.equal(seen.wrote.replace(/\r/g, ''), '2 1\n');
  console.log('end to end: a program of two files stopped at a breakpoint, with its variables, and went on to its end');
}

module.exports = { run };
