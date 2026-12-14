// The VS Code extension for comeback. It checks the package of a .cb file with cb check
// when the file is opened and when it is saved, shows every diagnostic with its related
// places, its notes and its help, offers the compiler's fixes as Quick Fixes, and shows
// the long explanation of a code with cb explain. It runs nothing but cb, and only the
// cb the user's settings name. The checker does the work; this file connects it to the
// editor.

'use strict';

const vscode = require('vscode');
const os = require('node:os');
const { Checker, language, explainScheme, explainUri } = require('./checker');
const runner = require('./runner');
const messages = require('./messages');

// codePattern is the form of a diagnostic code.
const codePattern = /^[Ee][0-9]{4}$/;

// Explanations is the read only document of an explanation: cb explain prints it.
class Explanations {
  constructor(checker) {
    this.checker = checker;
  }

  async provideTextDocumentContent(uri) {
    const code = uri.path.replace(/^\//, '');
    if (!codePattern.test(code)) {
      return 'There is no diagnostic code `' + code + '`: a code is a letter E and four digits, as E0401.\n';
    }
    const found = this.checker.findProgram();
    if (found.problem) {
      return 'cb cannot be run, so the explanation of ' + code + ' cannot be shown.\n\n' + messages.problem(found.problem).detail + '\n';
    }
    const result = await runner.explain(found.path, code.toUpperCase(), { cwd: os.homedir() });
    if (result.error) {
      return 'cb explain ' + code.toUpperCase() + ' did not give an explanation.\n\n' + result.detail + '\n';
    }
    return result.text;
  }
}

function activate(context) {
  const checker = new Checker(vscode);
  context.subscriptions.push(checker);
  context.subscriptions.push(vscode.workspace.registerTextDocumentContentProvider(explainScheme, new Explanations(checker)));
  context.subscriptions.push(
    // cb reports on cb.mod too, and may offer fixes there.
    vscode.languages.registerCodeActionsProvider([{ language, scheme: 'file' }, { scheme: 'file', pattern: '**/cb.mod' }], checker, {
      providedCodeActionKinds: [vscode.CodeActionKind.QuickFix],
    }),
  );
  context.subscriptions.push(
    vscode.commands.registerCommand('comeback.explain', async (code) => {
      let chosen = typeof code === 'string' ? code : undefined;
      if (chosen === undefined) {
        chosen = await vscode.window.showInputBox({
          prompt: 'The code of a compiler message, as E0401',
          validateInput: (value) => (codePattern.test(value.trim()) ? null : 'A code is a letter E and four digits, as E0401'),
        });
        if (chosen === undefined) {
          return;
        }
      }
      const document = await vscode.workspace.openTextDocument(explainUri(vscode, chosen.trim().toUpperCase()));
      await vscode.window.showTextDocument(document, { preview: true, viewColumn: vscode.ViewColumn.Beside });
    }),
  );
  context.subscriptions.push(
    vscode.commands.registerCommand('comeback.checkPackage', () => {
      const editor = vscode.window.activeTextEditor;
      if (editor === undefined || editor.document.languageId !== language) {
        vscode.window.showInformationMessage('comeback: open a .cb file to check its package.');
        return;
      }
      checker.schedule(editor.document);
    }),
  );
  context.subscriptions.push(vscode.workspace.onDidOpenTextDocument((document) => checker.schedule(document)));
  context.subscriptions.push(vscode.workspace.onDidSaveTextDocument((document) => checker.saved(document)));
  // Files made, changed or deleted outside the editor, as by git, change what a package
  // holds; folders deleted in the editor too.
  const watcher = vscode.workspace.createFileSystemWatcher('**/{*.cb,cb.mod}');
  context.subscriptions.push(
    watcher,
    watcher.onDidCreate((uri) => checker.changedOnDisk(uri)),
    watcher.onDidChange((uri) => checker.changedOnDisk(uri)),
    watcher.onDidDelete((uri) => checker.changedOnDisk(uri)),
    vscode.workspace.onDidDeleteFiles((event) => {
      for (const uri of event.files) {
        checker.deleted(uri);
      }
    }),
  );
  context.subscriptions.push(
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration('comeback.cbPath')) {
        checker.recheckAll();
      }
    }),
  );
  for (const document of vscode.workspace.textDocuments) {
    checker.schedule(document);
  }
}

function deactivate() {}

module.exports = { activate, deactivate };
