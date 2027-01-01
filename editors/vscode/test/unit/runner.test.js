// Tests of running cb, with scripts that stand for it and do what a cb might: have a
// language server, be too old to have one, crash, or never finish.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const runner = require('../../src/runner');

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

test('the language server is asked for as cb lsp, with nothing to read', async () => {
  const seen = path.join(root, 'seen.txt');
  const cb = fake('args', 'echo "$*" > ' + JSON.stringify(seen) + '\npwd >> ' + JSON.stringify(seen) + '\ncat >> ' + JSON.stringify(seen) + '\nexit 1');
  assert.deepEqual(await runner.probe(cb, { cwd: root }), { kind: 'ready' });
  assert.equal(fs.readFileSync(seen, 'utf8'), 'lsp\n' + fs.realpathSync(root) + '\n');
});

test('the cb of this clone has a language server', { skip: process.env.CB_BIN ? false : 'CB_BIN names no cb' }, async () => {
  assert.deepEqual(await runner.probe(path.resolve(process.env.CB_BIN), { cwd: root }), { kind: 'ready' });
});

test('the cb of this clone has a debugger', { skip: process.env.CB_BIN ? false : 'CB_BIN names no cb' }, async () => {
  assert.equal(await runner.debugs(path.resolve(process.env.CB_BIN), { cwd: root }), true);
});

test('a cb without a debugger says so', async () => {
  assert.equal(await runner.debugs(fake('stub', "echo 'cb debug: not implemented yet' >&2\nexit 2")), false);
  assert.equal(await runner.debugs(path.join(root, 'nothing')), false);
});

test('a cb without lsp is too old', async () => {
  const cb = fake('old', 'if [ "$1" = version ]; then echo "cb version 0.1.0 linux/amd64"; exit 0; fi\necho \'cb: unknown command "lsp"\' >&2\nexit 2');
  assert.deepEqual(await runner.probe(cb), { kind: 'tooOld' });
  assert.equal(await runner.version(cb), 'cb version 0.1.0 linux/amd64');
});

test('a cb that does something else is told of with what it wrote', async () => {
  const panics = await runner.probe(fake('panics', 'echo "panic: runtime error: index out of range" >&2\nexit 2'));
  assert.equal(panics.kind, 'abnormal');
  assert.equal(panics.how, 'it ended with status 2');
  assert.match(panics.output, /^panic: runtime error/);
  const another = await runner.probe(fake('another', 'echo "usage: cb [file]"\nexit 1'));
  assert.equal(another.kind, 'abnormal', 'a program that is not cb at all');
  assert.match(another.output, /^usage/);
  const killed = await runner.probe(fake('killed', 'kill -SEGV $$'));
  assert.equal(killed.how, 'it was ended by the signal SIGSEGV');
});

test('a cb that never ends is stopped, and so is one that never stops writing', async () => {
  const slow = await runner.probe(fake('slow', 'sleep 60 &\nwait'), { timeLimit: 200 });
  assert.equal(slow.kind, 'abnormal');
  assert.match(slow.how, /did not end in 0.2 seconds/);
  const loud = await runner.probe(fake('loud', 'while :; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done'));
  assert.match(loud.how, /wrote more than 4 MiB/);
});

test('a program that is gone, and one that cannot be started', async () => {
  assert.deepEqual(await runner.probe(path.join(root, 'nothing')), { kind: 'notFound' });
  const plain = await runner.probe(fake('plain', 'exit 0', 0o644));
  assert.equal(plain.kind, 'cannotRun');
  assert.equal(plain.error.code, 'EACCES');
  const script = path.join(root, 'script');
  fs.writeFileSync(script, '#!/no/such/interpreter\n', { mode: 0o755 });
  assert.equal((await runner.probe(script)).kind, 'cannotRun', 'the interpreter is not there, and the script is');
});

test('an explanation is what cb explain prints', async () => {
  const cb = fake('explains', 'if [ "$2" = E0401 ]; then echo "E0401: mixed types"; exit 0; fi\necho "cb: no diagnostic has the code $2" >&2\nexit 2');
  assert.deepEqual(await runner.explain(cb, 'E0401'), { text: 'E0401: mixed types\n' });
  assert.deepEqual(await runner.explain(cb, 'E9999'), { problem: 'cb: no diagnostic has the code E9999' });
  assert.match((await runner.explain(path.join(root, 'nothing'), 'E0401')).problem, /ENOENT/);
});
