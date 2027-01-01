// The end to end test, run inside VS Code by run.js, in a folder that is not trusted. A
// must-fail program shows its message, whose fix is made and undone, and nothing is saved
// for it. Then a program of two files is asked about, and a name in it is changed.

'use strict';

const vscode = require('vscode');
const assert = require('node:assert/strict');
const path = require('node:path');

// waitFor calls get until done says its value is ready, for at most limit milliseconds.
async function waitFor(what, get, done, limit) {
  const until = Date.now() + (limit || 30000);
  for (;;) {
    const value = await get();
    if (done(value)) {
      return value;
    }
    if (Date.now() > until) {
      throw new Error('gave up waiting for ' + what + '; last seen: ' + JSON.stringify(value));
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

function ofCb(uri) {
  return vscode.languages.getDiagnostics(uri).filter((d) => d.source === 'cb');
}

// position returns the editor position of a place of cb's JSON. The program is ASCII,
// so lines and columns convert directly; the tests of cb lsp cover the rest.
function position(at) {
  return new vscode.Position(at.line - 1, at.column - 1);
}

function expectRange(range, span, what) {
  assert.ok(range.start.isEqual(position(span.start)), what + ': starts at ' + JSON.stringify(span.start) + ', not ' + JSON.stringify(range.start));
  assert.ok(range.end.isEqual(position(span.end)), what + ': ends at ' + JSON.stringify(span.end) + ', not ' + JSON.stringify(range.end));
}

// at returns the position of the first place in a document where text stands, and goes on
// by some characters.
function at(document, text, on) {
  const offset = document.getText().indexOf(text);
  assert.ok(offset >= 0, '`' + text + '` is in the document');
  return document.positionAt(offset + (on || 0));
}

async function show(...names) {
  const document = await vscode.workspace.openTextDocument(vscode.Uri.file(path.join(process.env.CB_E2E_FOLDER, ...names)));
  await vscode.window.showTextDocument(document);
  return document;
}

async function message() {
  const [want] = process.env.CB_E2E_EXPECTED.trim().split('\n').map((line) => JSON.parse(line));
  const document = await show('wrong', 'main.cb');
  const uri = document.uri;
  assert.equal(document.languageId, 'comeback');

  const found = await waitFor('the message of the opened file', () => ofCb(uri), (d) => d.length > 0);
  assert.equal(found.length, 1);
  const [shown] = found;
  assert.equal(shown.code.value, want.code);
  assert.equal(shown.code.target.toString(), 'comeback-explain:' + want.code);
  assert.equal(shown.severity, vscode.DiagnosticSeverity.Error);
  expectRange(shown.range, want.primary, 'the primary place');
  const lines = shown.message.split('\n');
  assert.equal(lines[0], want.message);
  assert.ok(lines.includes(want.primary.label), 'the message holds the label of the primary place');
  for (const note of want.notes) {
    assert.ok(lines.includes('note: ' + note), 'the message holds the note ' + note);
  }
  assert.equal(shown.relatedInformation.length, want.related.length, 'every related place');
  want.related.forEach((related, i) => {
    const info = shown.relatedInformation[i];
    assert.equal(info.message, related.label);
    assert.equal(info.location.uri.toString(), uri.toString());
    expectRange(info.location.range, related, 'related place ' + i);
  });

  // The fix, as a Quick Fix, and the explanation.
  const actions = await vscode.commands.executeCommand('vscode.executeCodeActionProvider', uri, shown.range);
  const titles = actions.map((a) => a.title);
  const [fix] = want.fixes;
  const quick = actions.find((a) => a.title.startsWith(fix.label));
  assert.ok(quick, 'the fix is offered; offered: ' + JSON.stringify(titles));
  assert.equal(quick.isPreferred, true, 'the only fix is the preferred one');
  assert.ok(titles.includes('Explain ' + want.code), 'the explanation is offered; offered: ' + JSON.stringify(titles));
  const all = await vscode.commands.executeCommand('vscode.executeCodeActionProvider', uri, shown.range, 'source.fixAll');
  assert.equal(all.length, 1, 'what `cb fix` does is offered when it is asked for');
  const before = document.getText();
  assert.ok(await vscode.workspace.applyEdit(quick.edit));
  assert.equal(document.getText(), before.slice(0, fix.start.offset) + fix.replacement + before.slice(fix.end.offset), 'the fix replaced the text cb named');

  // What counts is the text in the editor: nothing is saved.
  await waitFor('the message to go after the fix', () => ofCb(uri), (d) => d.length === 0);
  await vscode.commands.executeCommand('undo');
  assert.equal(document.getText(), before);
  await waitFor('the message to come back', () => ofCb(uri), (d) => d.length === 1);

  // The explanation opens in a read only editor.
  await vscode.commands.executeCommand('comeback.explain', want.code);
  const explanation = await waitFor(
    'the explanation',
    () => vscode.window.activeTextEditor && vscode.window.activeTextEditor.document,
    (d) => d !== undefined && d.uri.scheme === 'comeback-explain',
  );
  assert.match(explanation.getText(), new RegExp('^' + want.code + ': '));
  return want;
}

async function answers() {
  const main = await show('right', 'main.cb');
  const pages = await vscode.workspace.openTextDocument(vscode.Uri.file(path.join(process.env.CB_E2E_FOLDER, 'right', 'pages.cb')));
  const call = at(main, 'keep(', 1);

  const [hover] = await waitFor('a hover', () => vscode.commands.executeCommand('vscode.executeHoverProvider', main.uri, call), (h) => h.length > 0);
  assert.match(hover.contents[0].value, /func keep\(p sink Page\) int/);

  const [definition] = await vscode.commands.executeCommand('vscode.executeDefinitionProvider', main.uri, call);
  assert.equal((definition.uri || definition.targetUri).toString(), pages.uri.toString());
  assert.ok((definition.range || definition.targetRange).contains(at(pages, 'keep(', 1)));

  const references = await vscode.commands.executeCommand('vscode.executeReferenceProvider', main.uri, call);
  assert.equal(references.length, 2);

  const whole = new vscode.Range(0, 0, main.lineCount, 0);
  const hints = await vscode.commands.executeCommand('vscode.executeInlayHintProvider', main.uri, whole);
  const labels = hints.map((h) => (typeof h.label === 'string' ? h.label : h.label.map((part) => part.value).join('')));
  assert.ok(labels.includes('moved'), 'the hint `moved` is shown; shown: ' + JSON.stringify(labels));
  assert.ok(labels.some((l) => l.includes('freed') || l.includes('frees')), 'a hint says what is freed; shown: ' + JSON.stringify(labels));

  const symbols = await vscode.commands.executeCommand('vscode.executeDocumentSymbolProvider', pages.uri);
  assert.deepEqual(symbols.map((s) => s.name), ['Page', 'keep']);

  const legend = await vscode.commands.executeCommand('vscode.provideDocumentSemanticTokensLegend', main.uri);
  assert.ok(legend.tokenModifiers.includes('owner'));
  const tokens = await vscode.commands.executeCommand('vscode.provideDocumentSemanticTokens', main.uri);
  assert.ok(tokens.data.length > 0);

  const edit = await vscode.commands.executeCommand('vscode.executeDocumentRenameProvider', main.uri, call, 'store');
  assert.equal(edit.entries().length, 2, 'a rename changes both files');
  assert.ok(await vscode.workspace.applyEdit(edit));
  assert.match(main.getText(), /store\(p\)/);
  assert.match(pages.getText(), /func store\(/);

  // What one file says of the other, with neither saved.
  const change = new vscode.WorkspaceEdit();
  change.replace(pages.uri, new vscode.Range(at(pages, 'store'), at(pages, 'store', 5)), 'lay');
  assert.ok(await vscode.workspace.applyEdit(change));
  const [lost] = await waitFor('the message of the other file', () => ofCb(main.uri), (d) => d.length > 0);
  assert.equal(lost.code.value, 'E0201');

  // The server is started again, and says it again.
  await vscode.commands.executeCommand('comeback.restartServer');
  await waitFor('the message after another start', () => ofCb(main.uri), (d) => d.length === 1);

  // cb.mod is checked with the program, and has fixes too.
  const mod = await show('right', 'cb.mod');
  const wrong = new vscode.WorkspaceEdit();
  wrong.replace(mod.uri, new vscode.Range(at(mod, 'cb 0.1'), at(mod, 'cb 0.1', 2)), 'go');
  assert.ok(await vscode.workspace.applyEdit(wrong));
  const [line] = await waitFor('the message of cb.mod', () => ofCb(mod.uri), (d) => d.length > 0);
  const offered = await vscode.commands.executeCommand('vscode.executeCodeActionProvider', mod.uri, line.range);
  assert.ok(offered.some((a) => a.title.startsWith('name the version of comeback')), 'the fix of cb.mod is offered; offered: ' + JSON.stringify(offered.map((a) => a.title)));
}

async function run() {
  assert.equal(vscode.workspace.isTrusted, false, 'the folder is not trusted');
  const want = await message();
  await answers();
  console.log('end to end: ' + want.code + ' with its places, its fix and its explanation, and a program of two files asked about and changed, in a folder that is not trusted');
}

module.exports = { run };
