// Tests of the mapping from what cb check writes to what the editor shows, on made up
// diagnostics. mustfail.test.js runs the same mapping over every must-fail case.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const path = require('node:path');
const { FileText } = require('../../src/positions');
const { parseLines, digestsOf, isText, mapDiagnostics, fixesToOffer } = require('../../src/mapping');

const cwd = path.resolve('/work/app');
const main = 'package main\n\n// Grüße, 世界, \u{1D400}\nfunc main() {\n\tvar n int = 3\n\tvar f float64 = 1.5\n\tprintln("é", n * f)\n}\n';
const other = 'package main\n\nvar été = 1\n';

// span returns the JSON of a span of text as cb writes it: part, inside the first
// occurrence of needle, or the whole needle.
function span(file, text, needle, label, part) {
  const index = text.indexOf(needle);
  assert.notEqual(index, -1);
  const within = part === undefined ? 0 : needle.indexOf(part);
  const start = Buffer.byteLength(text.slice(0, index + within), 'utf8');
  const end = start + Buffer.byteLength(part === undefined ? needle : part, 'utf8');
  // Lines and columns as cb writes them; the mapping must not use them.
  return { file, ...digest(text), start: { line: 99, column: 99, offset: start }, end: { line: 99, column: 99, offset: end }, label };
}

// digest returns the size and SHA-256 of a text, as cb gives them for each place.
function digest(text) {
  const bytes = Buffer.from(text, 'utf8');
  return { size: bytes.length, sha256: crypto.createHash('sha256').update(bytes).digest('hex') };
}

function reader(files) {
  return (full) => (files[full] === undefined ? null : new FileText(Buffer.from(files[full], 'utf8')));
}

const files = { [path.join(cwd, 'main.cb')]: main, [path.join(cwd, 'sub', 'other.cb')]: other };

const record = {
  severity: 'error',
  code: 'E0401',
  message: '`n * f` mixes two types: `int` and `float64`',
  file: 'main.cb',
  primary: span('main.cb', main, 'n * f', '`*` needs both sides to be of one type', '*'),
  related: [span('main.cb', main, 'n * f', 'this is `int`', 'n'), span('sub/other.cb', other, 'été', 'declared here')],
  notes: ['comeback, like Go, never converts between types by itself'],
  help: ['or convert the other side'],
  fixes: [{ ...span('main.cb', main, 'n * f', 'convert one side to the type of the other', 'n'), replacement: 'float64(n)' }],
};

test('parseLines takes one JSON object a line and rejects the rest', () => {
  const { records, rejected } = parseLines(JSON.stringify(record) + '\n\n' + 'panic: oops\n' + '{"code":1}\n' + JSON.stringify(record) + '\r\n');
  assert.equal(records.length, 2);
  assert.deepEqual(rejected, ['panic: oops', '{"code":1}']);
});

test('every part of a diagnostic is mapped, at the editor positions', () => {
  const mapped = mapDiagnostics([record], cwd, reader(files));
  assert.deepEqual([...mapped.files.keys()], [path.join(cwd, 'main.cb')]);
  assert.equal(mapped.unlocated.length, 0);
  const [d] = mapped.files.get(path.join(cwd, 'main.cb')).diagnostics;
  assert.equal(d.code, 'E0401');
  assert.equal(d.severity, 'error');
  // Line 7 holds an e with an accent before the operator: one unit, two bytes.
  assert.deepEqual(d.range, { start: { line: 6, character: 16 }, end: { line: 6, character: 17 } });
  assert.equal(d.related.length, 2, 'every related place is kept');
  assert.deepEqual(d.related[0], { path: path.join(cwd, 'main.cb'), range: { start: { line: 6, character: 14 }, end: { line: 6, character: 15 } }, label: 'this is `int`' });
  assert.deepEqual(d.related[1], {
    path: path.join(cwd, 'sub', 'other.cb'),
    range: { start: { line: 2, character: 4 }, end: { line: 2, character: 7 } },
    label: 'declared here',
  });
  assert.deepEqual(d.notes, record.notes);
  assert.deepEqual(d.help, record.help);
  assert.equal(d.fixes.length, 1);
  assert.deepEqual(d.fixes[0].range, d.related[0].range);
  assert.equal(d.fixes[0].replacement, 'float64(n)');
  assert.equal(d.fixes[0].snapshot, main);
  assert.equal(
    d.message,
    [
      '`n * f` mixes two types: `int` and `float64`',
      '`*` needs both sides to be of one type',
      'note: comeback, like Go, never converts between types by itself',
      'help: or convert the other side',
      'help: convert one side to the type of the other',
    ].join('\n'),
  );
});

test('a position on a line after characters outside the basic plane', () => {
  const r = { ...record, related: [], fixes: [] };
  const text = '// x \u{1D400}\u{1D400} y\n';
  const at = { ...r, primary: span('t.cb', text, 'y', 'here') };
  const mapped = mapDiagnostics([at], cwd, reader({ [path.join(cwd, 't.cb')]: text }));
  const [d] = mapped.files.get(path.join(cwd, 't.cb')).diagnostics;
  // Five units, two characters of two units each, then a space: not the 14 bytes.
  assert.deepEqual(d.range.start, { line: 0, character: 10 });
});

test('a related place in a file that comes with cb is named in the text', () => {
  const held = { ...span('sub/other.cb', other, 'été', 'the interface asks for this'), file: 'cb:runtime/error.cb' };
  const mapped = mapDiagnostics([{ ...record, related: [held] }], cwd, reader(files));
  const [d] = mapped.files.get(path.join(cwd, 'main.cb')).diagnostics;
  assert.deepEqual(d.related, []);
  const line = 'at cb:runtime/error.cb:' + held.start.line + ':' + held.start.column + ': the interface asks for this';
  assert.ok(d.message.split('\n').includes(line), d.message);
  // The checker compares what it reads with what cb read: there is nothing to read here.
  assert.deepEqual([...digestsOf([{ ...record, related: [held], fixes: [] }], cwd).keys()], [path.join(cwd, 'main.cb')]);
});

test('a diagnostic at no place, or in a file that cannot be read, is kept apart', () => {
  const nowhere = { severity: 'error', code: 'E0916', message: 'no comeback source files in `.`', related: [], notes: [], help: ['name a directory'], fixes: [] };
  const lost = { ...record, primary: span('gone.cb', main, 'n * f', 'here', '*'), file: 'gone.cb' };
  const mapped = mapDiagnostics([nowhere, lost], cwd, reader(files));
  assert.equal(mapped.files.size, 0);
  assert.deepEqual(
    mapped.unlocated.map((d) => d.code),
    ['E0916', 'E0401'],
  );
  assert.equal(mapped.unlocated[0].message, 'no comeback source files in `.`\nhelp: name a directory');
  assert.equal(mapped.unlocated[1].message.split('\n').slice(0, 3).join('\n'), record.message + '\nat gone.cb:99:99\nhere', 'the place is named in the text');
});

test('parseLines takes only what cb writes, every part of the right kind', () => {
  const good = JSON.parse(JSON.stringify(record));
  const variants = {
    'no severity': { ...good, severity: undefined },
    'another severity': { ...good, severity: 'fatal' },
    'an empty message': { ...good, message: '' },
    'an empty code': { ...good, code: '' },
    'related is not a list': { ...good, related: {} },
    'notes are not strings': { ...good, notes: [1] },
    'no help': { ...good, help: undefined },
    'no fixes': { ...good, fixes: undefined },
    'a fix with no replacement': { ...good, fixes: [{ ...good.fixes[0], replacement: undefined }] },
    'a primary that is a list': { ...good, primary: [] },
    'a primary with no file': { ...good, primary: { ...good.primary, file: '' } },
    'a primary but no file of the diagnostic': { ...good, file: undefined },
    'an offset that is not a whole number': { ...good, primary: { ...good.primary, start: { ...good.primary.start, offset: 1.5 } } },
    'a negative offset': { ...good, primary: { ...good.primary, start: { ...good.primary.start, offset: -1 } } },
    'an end before the start': { ...good, primary: { ...good.primary, end: { ...good.primary.end, offset: 0 } } },
    'a related place with no label': { ...good, related: [{ ...good.related[0], label: undefined }] },
    'a place with no size': { ...good, primary: { ...good.primary, size: undefined } },
    'a negative size': { ...good, primary: { ...good.primary, size: -1 } },
    'a place with no digest': { ...good, related: [{ ...good.related[0], sha256: undefined }] },
    'a digest in capitals': { ...good, fixes: [{ ...good.fixes[0], sha256: good.fixes[0].sha256.toUpperCase() }] },
    'a digest too short': { ...good, primary: { ...good.primary, sha256: good.primary.sha256.slice(1) } },
    'an array': [good],
  };
  for (const [what, value] of Object.entries(variants)) {
    const { records, rejected } = parseLines(JSON.stringify(value));
    assert.equal(records.length, 0, what);
    assert.equal(rejected.length, 1, what);
  }
  const nowhere = { severity: 'error', code: 'E0916', message: 'no files', related: [], notes: [], help: [], fixes: [] };
  assert.equal(parseLines(JSON.stringify(good) + '\n' + JSON.stringify(nowhere)).records.length, 2);
});

test('digestsOf names every file a place is in, once, with what cb read of it', () => {
  const digests = digestsOf([record, record], cwd);
  assert.deepEqual([...digests.keys()].sort(), [path.join(cwd, 'main.cb'), path.join(cwd, 'sub', 'other.cb')].sort());
  assert.deepEqual(digests.get(path.join(cwd, 'sub', 'other.cb')), digest(other));
});

test('isText tells the bytes cb read from any other', () => {
  const read = new FileText(Buffer.from(main, 'utf8'));
  assert.equal(isText(read, digest(main)), true);
  assert.equal(isText(read, digest(main.replace('3', '4'))), false, 'the same size, other bytes');
  assert.equal(isText(read, { ...digest(main), size: digest(main).size + 1 }), false, 'another size');
});

test('a fix is offered only while the file holds the text it was made for', () => {
  const mapped = mapDiagnostics([record], cwd, reader(files));
  const [d] = mapped.files.get(path.join(cwd, 'main.cb')).diagnostics;
  const open = (texts) => (file) => (texts[file] === undefined ? null : texts[file]);
  assert.equal(fixesToOffer(d, open({ [path.join(cwd, 'main.cb')]: main })).length, 1);
  assert.equal(fixesToOffer(d, open({ [path.join(cwd, 'main.cb')]: main.replace('3', '4') })).length, 0, 'a changed file');
  assert.equal(fixesToOffer(d, open({})).length, 0, 'a file that is not open');
});
