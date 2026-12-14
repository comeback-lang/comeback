// The end to end test, run inside VS Code by run.js: open a must-fail program, find its
// diagnostic with its related places and its fix, apply the fix and save, and see the
// diagnostic go; undo it and save, and see it come back; then explain its code.

'use strict';

const vscode = require('vscode');
const assert = require('node:assert/strict');

// waitFor calls get until done says its value is ready, for at most limit milliseconds.
async function waitFor(what, get, done, limit) {
  const until = Date.now() + (limit || 30000);
  for (;;) {
    const value = get();
    if (done(value)) {
      return value;
    }
    if (Date.now() > until) {
      throw new Error('gave up waiting for ' + what + '; last seen: ' + JSON.stringify(value));
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

function ofCb(uri) {
  return vscode.languages.getDiagnostics(uri).filter((d) => d.source === 'cb');
}

// position returns the editor position of a place of cb's JSON. The program is ASCII,
// so lines and columns convert directly; the unit tests cover the rest.
function position(at) {
  return new vscode.Position(at.line - 1, at.column - 1);
}

function expectRange(range, span, what) {
  assert.ok(range.start.isEqual(position(span.start)), what + ': starts at ' + JSON.stringify(span.start) + ', not ' + JSON.stringify(range.start));
  assert.ok(range.end.isEqual(position(span.end)), what + ': ends at ' + JSON.stringify(span.end) + ', not ' + JSON.stringify(range.end));
}

async function run() {
  const expected = process.env.CB_E2E_EXPECTED.trim()
    .split('\n')
    .map((line) => JSON.parse(line));
  assert.equal(expected.length, 1, 'the program has one diagnostic');
  const [want] = expected;
  const uri = vscode.Uri.file(process.env.CB_E2E_FILE);

  assert.equal(vscode.workspace.isTrusted, false, 'the folder is not trusted');
  const document = await vscode.workspace.openTextDocument(uri);
  await vscode.window.showTextDocument(document);
  assert.equal(document.languageId, 'comeback');

  // Opened: checked.
  const [shown] = await waitFor('the diagnostic of the opened file', () => ofCb(uri), (d) => d.length > 0);
  assert.equal(ofCb(uri).length, 1);
  assert.equal(typeof shown.code === 'object' ? shown.code.value : shown.code, want.code);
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
  const quick = actions.find((a) => a.title === fix.label);
  assert.ok(quick, 'the fix is offered; offered: ' + JSON.stringify(titles));
  assert.ok(titles.includes('Explain ' + want.code), 'the explanation is offered; offered: ' + JSON.stringify(titles));
  const before = document.getText();
  assert.ok(await vscode.workspace.applyEdit(quick.edit));
  const bytes = Buffer.from(before, 'utf8');
  const fixed = Buffer.concat([bytes.subarray(0, fix.start.offset), Buffer.from(fix.replacement, 'utf8'), bytes.subarray(fix.end.offset)]).toString('utf8');
  assert.equal(document.getText(), fixed, 'the fix replaced the text cb named');

  // A changed file offers no fix.
  const stale = await vscode.commands.executeCommand('vscode.executeCodeActionProvider', uri, shown.range);
  assert.ok(!stale.some((a) => a.title === fix.label), 'no fix is offered for text that changed');

  // Saved: checked again, and the program is correct.
  assert.ok(await document.save());
  await waitFor('the diagnostic to go after the fix', () => ofCb(uri), (d) => d.length === 0);

  // Undone and saved: the diagnostic is back.
  await vscode.commands.executeCommand('undo');
  assert.equal(document.getText(), before);
  assert.ok(await document.save());
  await waitFor('the diagnostic to come back', () => ofCb(uri), (d) => d.length === 1);

  // The explanation opens in a read only editor.
  await vscode.commands.executeCommand('comeback.explain', want.code);
  const explanation = await waitFor(
    'the explanation',
    () => vscode.window.activeTextEditor && vscode.window.activeTextEditor.document,
    (d) => d !== undefined && d.uri.scheme === 'comeback-explain',
  );
  assert.match(explanation.getText(), new RegExp('^' + want.code + ': '));

  console.log('end to end: the diagnostic, ' + want.related.length + ' related places, the fix and the explanation of ' + want.code + ', in a folder that is not trusted');
}

module.exports = { run };
