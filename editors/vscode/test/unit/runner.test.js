// Tests of running cb, with scripts that stand for it and do what a cb might: check a
// package, be too old to have check, crash, or never finish.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const runner = require('../../src/runner');

const diagnostic = JSON.stringify({ severity: 'error', code: 'E0401', message: 'mixes two types', related: [], notes: [], help: [], fixes: [] });

let root;
test.before(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), 'cb-runner-'));
});
test.after(() => fs.rmSync(root, { recursive: true, force: true }));

// fake writes a script that stands for cb and returns its path.
function fake(name, body, mode) {
  const file = path.join(root, name);
  fs.writeFileSync(file, '#!/bin/sh\n' + body + '\n', { mode: mode === undefined ? 0o755 : mode });
  return file;
}

test('cb is run as cb check --diagnostics=json . in the directory of the package', async () => {
  const seen = path.join(root, 'seen.txt');
  const cb = fake('args', 'echo "$*" > ' + JSON.stringify(seen) + '\npwd >> ' + JSON.stringify(seen) + '\nexit 0');
  const dir = fs.mkdtempSync(path.join(root, 'pkg-'));
  const result = await runner.check(cb, dir);
  assert.deepEqual(result, { kind: 'diagnostics', records: [] });
  assert.equal(fs.readFileSync(seen, 'utf8'), 'check --diagnostics=json .\n' + fs.realpathSync(dir) + '\n');
});

test('the diagnostics cb reports', async () => {
  const cb = fake('found', "printf '%s\\n' '" + diagnostic + "' '" + diagnostic + "' >&2\nexit 1");
  const result = await runner.check(cb, root);
  assert.equal(result.kind, 'diagnostics');
  assert.equal(result.records.length, 2);
  assert.equal(result.records[0].code, 'E0401');
});

test('a cb without check is too old', async () => {
  const cb = fake('old', 'if [ "$1" = version ]; then echo "cb version 0.1.0 linux/amd64"; exit 0; fi\necho \'cb: unknown command "check"\' >&2\nexit 2');
  assert.deepEqual(await runner.check(cb, root), { kind: 'tooOld' });
  assert.equal(await runner.version(cb, { cwd: root }), 'cb version 0.1.0 linux/amd64');
});

test('a cb that crashes stopped abnormally, with what it wrote', async () => {
  const cb = fake('panics', 'echo "panic: runtime error: index out of range" >&2\necho "goroutine 1 [running]:" >&2\nexit 2');
  const result = await runner.check(cb, root);
  assert.equal(result.kind, 'abnormal');
  assert.equal(result.how, 'it exited with status 2');
  assert.match(result.output, /^panic: runtime error/);
});

test('a cb ended by a signal stopped abnormally', async () => {
  const cb = fake('killed', 'kill -SEGV $$');
  const result = await runner.check(cb, root);
  assert.equal(result.kind, 'abnormal');
  assert.equal(result.how, 'it was ended by the signal SIGSEGV');
});

test('text that is not a diagnostic is abnormal', async () => {
  const cb = fake('garbage', "printf '%s\\n' '" + diagnostic + "' 'error[E0401]: text, not JSON' >&2\nexit 1");
  const result = await runner.check(cb, root);
  assert.equal(result.kind, 'abnormal');
  assert.equal(result.how, 'it wrote text that is not a diagnostic in JSON');
});

test('a failure without a diagnostic is abnormal', async () => {
  const cb = fake('silent', 'exit 1');
  const result = await runner.check(cb, root);
  assert.equal(result.kind, 'abnormal');
  assert.equal(result.how, 'it exited with status 1 but reported no diagnostic');
});

test('another exit status is abnormal', async () => {
  const result = await runner.check(fake('three', 'exit 3'), root);
  assert.deepEqual([result.kind, result.how], ['abnormal', 'it exited with status 3']);
});

test('a program that is gone is not found, one that cannot be run says why', async () => {
  assert.deepEqual(await runner.check(path.join(root, 'nothing'), root), { kind: 'notFound' });
  const result = await runner.check(fake('plain', 'exit 0', 0o644), root);
  assert.equal(result.kind, 'cannotRun');
  assert.equal(result.error.code, 'EACCES');
});

test('a newer run cancels an older one', async () => {
  const cb = fake('slow', 'sleep 5\nexit 0');
  const controller = new AbortController();
  const started = Date.now();
  const pending = runner.check(cb, root, { signal: controller.signal });
  setTimeout(() => controller.abort(), 100);
  assert.deepEqual(await pending, { kind: 'cancelled' });
  assert.ok(Date.now() - started < 4000, 'the run was stopped, not waited for');
});

test('a run that never finishes is stopped', async () => {
  const cb = fake('stuck', 'sleep 5\nexit 0');
  const result = await runner.check(cb, root, { timeLimit: 200 });
  assert.deepEqual([result.kind, result.seconds], ['timedOut', 0.2]);
});

test('a directory that is gone is not a program that is gone', async () => {
  const cb = fake('fine', 'exit 0');
  assert.deepEqual(await runner.check(cb, path.join(root, 'no-such-dir')), { kind: 'dirGone' });
});

test('a script whose interpreter is gone cannot be run, and is not gone itself', async () => {
  const file = path.join(root, 'orphan');
  fs.writeFileSync(file, '#!/no/such/interpreter\n', { mode: 0o755 });
  const result = await runner.check(file, root);
  assert.equal(result.kind, 'cannotRun');
  assert.equal(result.error.code, 'ENOENT');
});

test('cb explain', async () => {
  const cb = fake('explains', 'if [ "$2" = E0401 ]; then echo "E0401: two types"; exit 0; fi\necho "cb explain: there is no diagnostic code \\"$2\\"" >&2\nexit 2');
  assert.deepEqual(await runner.explain(cb, 'E0401', { cwd: root }), { text: 'E0401: two types\n' });
  assert.deepEqual(await runner.explain(cb, 'E9999', { cwd: root }), { error: 'refused', detail: 'cb explain: there is no diagnostic code "E9999"' });
  assert.equal((await runner.explain(path.join(root, 'nothing'), 'E0401', { cwd: root })).error, 'notFound');
});
