// The explanation of a diagnostic code, which cb explain prints: a read only document, a
// command that opens it, and a Quick Fix that does for the message under the cursor.

'use strict';

const os = require('node:os');
const messages = require('./messages');
const program = require('./program');
const runner = require('./runner');

const scheme = 'comeback-explain';

// codePattern is the form of a diagnostic code: E for an error, W for a warning or a hint.
const codePattern = /^[EeWw][0-9]{4}$/;

const form = 'a code is a letter E or W and four digits, as E0401';

function uriOf(vs, code) {
  return vs.Uri.from({ scheme, path: code });
}

// Explanations gives the editor the text of an explanation.
class Explanations {
  constructor(vs, options) {
    const opts = options || {};
    this.vs = vs;
    this.runner = opts.runner || runner;
    this.resolve = opts.resolve || ((value) => program.resolve(value));
  }

  async provideTextDocumentContent(uri) {
    const code = uri.path.replace(/^\//, '').toUpperCase();
    if (!codePattern.test(code)) {
      return 'There is no diagnostic code `' + code + '`: ' + form + '.\n';
    }
    const found = this.resolve(program.setting(this.vs.workspace.getConfiguration('comeback')).value);
    if (found.problem) {
      return 'cb cannot be run, so the explanation of ' + code + ' cannot be shown.\n\n' + messages.problem({ ...found, kind: found.problem }).detail + '\n';
    }
    const result = await this.runner.explain(found.path, code, { cwd: os.homedir() });
    if (result.problem) {
      return 'cb explain ' + code + ' did not give an explanation.\n\n' + result.problem + '\n';
    }
    return result.text;
  }
}

// open shows the explanation of a code beside the program, and asks for the code where
// none is given.
async function open(vs, given) {
  let code = given;
  if (typeof code !== 'string') {
    code = await vs.window.showInputBox({
      prompt: 'The code of a compiler message, as E0401',
      validateInput: (value) => (codePattern.test(value.trim()) ? null : form[0].toUpperCase() + form.slice(1)),
    });
    if (code === undefined) {
      return;
    }
  }
  const document = await vs.workspace.openTextDocument(uriOf(vs, code.trim().toUpperCase()));
  await vs.window.showTextDocument(document, { preview: true, viewColumn: vs.ViewColumn.Beside });
}

// codeOf returns the code of a message of cb, or '' for a message of anything else.
function codeOf(diagnostic) {
  if (diagnostic.source !== 'cb' || diagnostic.code === undefined || diagnostic.code === null) {
    return '';
  }
  return String(typeof diagnostic.code === 'object' ? diagnostic.code.value : diagnostic.code);
}

// link makes the code of each message of cb a link to its explanation.
function link(vs, diagnostics) {
  for (const diagnostic of diagnostics) {
    const code = codeOf(diagnostic);
    if (codePattern.test(code)) {
      diagnostic.code = { value: code, target: uriOf(vs, code) };
    }
  }
  return diagnostics;
}

// actions offers the explanation of each code among the messages under the cursor, once.
function actions(vs, diagnostics) {
  const made = new Map();
  for (const diagnostic of diagnostics) {
    const code = codeOf(diagnostic);
    if (!codePattern.test(code) || made.has(code)) {
      continue;
    }
    const action = new vs.CodeAction('Explain ' + code, vs.CodeActionKind.QuickFix);
    action.diagnostics = [diagnostic];
    action.command = { command: 'comeback.explain', title: action.title, arguments: [code] };
    made.set(code, action);
  }
  return [...made.values()];
}

module.exports = { Explanations, open, link, actions, scheme };
