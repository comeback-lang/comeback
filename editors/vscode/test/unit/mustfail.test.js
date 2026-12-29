// The mapping over every must-fail case of the compiler's tests: cb check gives the JSON,
// the extension maps it, and every place of every diagnostic must land on the text cb
// meant. Needs cb: CB_BIN names it. Without it the test is skipped, unless CB_EDITORS is
// `required`, as in CI.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { FileText } = require('../../src/positions');
const { parseLines, isHeld, mapDiagnostics } = require('../../src/mapping');
const runner = require('../../src/runner');

const testsDir = path.resolve(__dirname, '../../../../tests');
// The must-fail cases that are libraries: cb build refuses them as not programs, and cb
// check accepts them (tests/check_test.go lists the same).
const libraries = new Set(['not_main_package.cb']);
// What clang, the linker, or a look at what clang made of a C file finds: cb check runs none of
// them, and accepts the package (tests/check_test.go lists the same).
const foundByClang = new Set(['E0308', 'E0309', 'E0312', 'E1115', 'E1116', 'E1117', 'E1118']);
// What a header of C reads is found where the program imports it, by cb check as well.
const foundInHeader = new Set(['E1116']);
const cb = process.env.CB_BIN ? path.resolve(process.env.CB_BIN) : '';

// cases lists the must-fail cases as the golden tests find them: a .cb file, or a
// directory, which may name what to build in its file `target`; and the flags of each.
function cases() {
  const fail = path.join(testsDir, 'fail');
  const found = [];
  for (const entry of fs.readdirSync(fail, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    const source = path.join('fail', entry.name);
    if (entry.isDirectory()) {
      const listed = readOr(path.join(testsDir, source, 'target'));
      const targets = listed === null ? [source] : lines(listed).map((line) => path.join(source, line));
      found.push({ name: entry.name, targets, flags: words(readOr(path.join(testsDir, source, 'expect.flags'))), accepted: onlyByClang(entry.name, path.join(source, 'expect.err')) });
    } else if (entry.name.endsWith('.cb')) {
      found.push({ name: entry.name, targets: [source], flags: words(readOr(path.join(testsDir, source.replace(/\.cb$/, '.flags')))), accepted: onlyByClang(entry.name, source.replace(/\.cb$/, '.err')) });
    }
  }
  return found;
}

// onlyByClang reports whether every error of a case is found after cb check has done its work.
function onlyByClang(name, expected) {
  const text = readOr(path.join(testsDir, expected));
  const codes = text === null ? [] : [...text.matchAll(/^error\[(E[0-9]{4})\]/gm)].map((m) => m[1]);
  return codes.length > 0 && codes.every((code) => foundByClang.has(code) && !(name.startsWith('header') && foundInHeader.has(code)));
}

function readOr(file) {
  try {
    return fs.readFileSync(file, 'utf8');
  } catch {
    return null;
  }
}

function lines(text) {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');
}

function words(text) {
  return text === null ? [] : text.split(/\s+/).filter((w) => w !== '');
}

// indexOf returns the UTF-16 index in text of an editor position, from the text alone.
function indexOf(text, position) {
  const starts = [0];
  const breaks = /\r\n|\r|\n/g;
  let m;
  while ((m = breaks.exec(text)) !== null) {
    starts.push(m.index + m[0].length);
  }
  assert.ok(position.line < starts.length, 'line ' + position.line + ' is past the end');
  return starts[position.line] + position.character;
}

// expectPlace checks that an editor range covers exactly the bytes cb named, and that
// its start is at cb's line and column, which count characters.
function expectPlace(file, range, span, what) {
  const start = indexOf(file.text, range.start);
  const end = indexOf(file.text, range.end);
  const skip = file.bom ? 3 : 0;
  const want = file.bytes.subarray(Math.max(span.start.offset, skip), Math.max(span.end.offset, skip)).toString('utf8');
  assert.equal(file.text.slice(start, end), want, what + ': the text of the range');
  assert.equal(range.start.line + 1, span.start.line, what + ': the line');
  const lineStart = indexOf(file.text, { line: range.start.line, character: 0 });
  assert.equal([...file.text.slice(lineStart, start)].length + 1, span.start.column, what + ': the column in characters');
}

// pool runs work on each item, a few at a time.
async function pool(items, size, work) {
  let next = 0;
  const workers = [];
  for (let i = 0; i < size; i++) {
    workers.push(
      (async () => {
        while (next < items.length) {
          const item = items[next++];
          await work(item);
        }
      })(),
    );
  }
  await Promise.all(workers);
}

test('every must-fail case maps to the places cb meant', { skip: cb === '' && process.env.CB_EDITORS !== 'required' ? 'CB_BIN is not set; run `just editors`' : false, timeout: 3600000 }, async (t) => {
  assert.notEqual(cb, '', 'CB_BIN must name cb when CB_EDITORS is required');
  const all = cases();
  assert.ok(all.length > 500, 'the must-fail cases are found: ' + all.length);
  const read = (file) => {
    try {
      return new FileText(fs.readFileSync(file));
    } catch {
      return null;
    }
  };
  const counts = { cases: 0, diagnostics: 0, related: 0, held: 0, fixes: 0, outsideAscii: 0, accepted: 0 };
  const failures = [];
  await pool(all, 8, async (c) => {
    const result = await runner.run(cb, ['check', '--diagnostics=json', ...c.flags, ...c.targets], { cwd: testsDir });
    try {
      if (libraries.has(c.name)) {
        assert.deepEqual([result.code, result.stderr], [0, ''], 'cb check accepts a library');
        return;
      }
      if (c.accepted) {
        assert.deepEqual([result.code, result.stderr], [0, ''], 'cb check accepts what only clang refuses');
        counts.accepted++;
        return;
      }
      assert.equal(result.code, 1, 'cb check fails');
      const { records, rejected } = parseLines(result.stderr);
      assert.deepEqual(rejected, [], 'every line is a diagnostic');
      assert.ok(records.length > 0, 'a diagnostic');
      counts.cases++;
      for (const record of records) {
        counts.diagnostics++;
        // Every place names the size and SHA-256 of the very bytes of its file.
        for (const span of [record.primary, ...record.related, ...record.fixes].filter((x) => x !== undefined && !isHeld(x.file))) {
          const bytes = fs.readFileSync(path.resolve(testsDir, span.file));
          assert.equal(span.size, bytes.length, record.code + ': the size of ' + span.file);
          assert.equal(span.sha256, crypto.createHash('sha256').update(bytes).digest('hex'), record.code + ': the SHA-256 of ' + span.file);
        }
        const mapped = mapDiagnostics([record], testsDir, read);
        if (!record.primary) {
          assert.equal(mapped.unlocated.length, 1, 'a diagnostic at no place is kept');
          continue;
        }
        const file = read(path.resolve(testsDir, record.primary.file));
        const [d] = mapped.files.get(path.resolve(testsDir, record.primary.file)).diagnostics;
        if (/[^\x00-\x7f]/.test(file.text)) {
          counts.outsideAscii++;
        }
        assert.equal(d.code, record.code);
        expectPlace(file, d.range, record.primary, record.code + ' primary');
        // A place in a file that comes with cb is named in the text.
        for (const span of record.related.filter((x) => isHeld(x.file))) {
          counts.held++;
          const line = 'at ' + span.file + ':' + span.start.line + ':' + span.start.column + ': ' + span.label;
          assert.ok(d.message.split('\n').includes(line), record.code + ': the message holds ' + line);
        }
        const onDisk = record.related.filter((x) => !isHeld(x.file));
        assert.equal(d.related.length, onDisk.length, record.code + ': every related place');
        onDisk.forEach((span, i) => {
          counts.related++;
          assert.equal(d.related[i].label, span.label);
          assert.equal(d.related[i].path, path.resolve(testsDir, span.file));
          expectPlace(read(d.related[i].path), d.related[i].range, span, record.code + ' related ' + i);
        });
        assert.equal(d.fixes.length, record.fixes.length, record.code + ': every fix');
        record.fixes.forEach((span, i) => {
          counts.fixes++;
          const fix = d.fixes[i];
          expectPlace(read(fix.path), fix.range, span, record.code + ' fix ' + i);
          assert.equal(fix.replacement, span.replacement);
        });
        for (const line of [...record.notes.map((n) => 'note: ' + n), ...record.help.map((h) => 'help: ' + h)]) {
          assert.ok(d.message.split('\n').includes(line), record.code + ': the message holds ' + line);
        }
      }
    } catch (error) {
      failures.push(c.name + ': ' + error.message);
    }
  });
  t.diagnostic(JSON.stringify(counts));
  assert.deepEqual(failures.slice(0, 10), [], failures.length + ' cases failed');
  assert.ok(counts.related > 100 && counts.held > 0 && counts.fixes > 50 && counts.outsideAscii > 0, 'the cases cover related places, fixes and text outside ASCII');
});
