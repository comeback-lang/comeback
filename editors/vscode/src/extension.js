// The VS Code extension for comeback. It starts the language server of the compiler,
// cb lsp, which checks the programs that are open and answers what the editor asks about
// them, and it shows the long explanation of a code with cb explain. It runs nothing but
// cb, and only the cb the user's settings name. This file connects the parts to the
// editor.

'use strict';

const vscode = require('vscode');
const { LanguageClient } = require('vscode-languageclient/node');
const explain = require('./explain');
const { Server, language, selector } = require('./server');

let server = null;

function activate(context) {
  server = new Server(vscode, (run, options) => new LanguageClient(language, 'comeback', run, options));
  context.subscriptions.push(
    vscode.workspace.registerTextDocumentContentProvider(explain.scheme, new explain.Explanations(vscode)),
    vscode.languages.registerCodeActionsProvider(
      selector,
      { provideCodeActions: (_document, _range, asked) => explain.actions(vscode, asked.diagnostics) },
      { providedCodeActionKinds: [vscode.CodeActionKind.QuickFix] },
    ),
    vscode.commands.registerCommand('comeback.explain', (code) => explain.open(vscode, code)),
    vscode.commands.registerCommand('comeback.restartServer', () => server.start()),
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration('comeback.cbPath')) {
        server.start();
      }
    }),
  );
  return server.start();
}

function deactivate() {
  return server === null ? undefined : server.stop().then(() => server.output.dispose());
}

module.exports = { activate, deactivate };
