// Tests of reading the files cb reported on: only regular files, and links to them, of
// at most the size cb reads, and never in a way that waits on a pipe.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const childProcess = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { readSource, readSources, maxSource } = require('../../src/files');

const unix = process.platform !== 'win32';

let root;
test.before(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), 'cb-files-'));
});
test.after(() => fs.rmSync(root, { recursive: true, force: true }));

test('a regular file is read, with the time it last changed', async () => {
  const file = path.join(root, 'a.cb');
  fs.writeFileSync(file, 'package a\n');
  const read = await readSource(file);
  assert.equal(read.text.text, 'package a\n');
  assert.equal(read.mtimeMs, fs.statSync(file).mtimeMs);
});

test('the limit is the one cb has', () => {
  assert.equal(maxSource, 64 << 20);
});

test('a file larger than the limit is not read', async () => {
  const file = path.join(root, 'big.cb');
  fs.writeFileSync(file, 'x'.repeat(101));
  assert.equal(await readSource(file, { limit: 100 }), null);
  fs.writeFileSync(file, 'x'.repeat(100));
  assert.equal((await readSource(file, { limit: 100 })).text.text.length, 100);
});

test('a file that grows past the limit while it is read is not read', async () => {
  // The file says it is small, and holds more.
  const handle = {
    stat: async () => ({ isFile: () => true, size: 10, mtimeMs: 0 }),
    read: async (buffer, offset, length) => {
      buffer.fill(0x78, offset, offset + length);
      return { bytesRead: length };
    },
    close: async () => {},
  };
  assert.equal(await readSource('grows.cb', { limit: 100, open: async () => handle }), null);
});

test('what is not there, or is a directory, is not read', async () => {
  assert.equal(await readSource(path.join(root, 'nothing.cb')), null);
  assert.equal(await readSource(root), null);
});

test('a named pipe is not read, and nothing waits on it', { skip: !unix, timeout: 5000 }, async () => {
  const fifo = path.join(root, 'pipe.cb');
  childProcess.execFileSync('mkfifo', [fifo]);
  const started = Date.now();
  assert.equal(await readSource(fifo), null);
  const link = path.join(root, 'to-pipe.cb');
  fs.symlinkSync(fifo, link);
  assert.equal(await readSource(link), null);
  assert.ok(Date.now() - started < 2000);
});

test('a device is not read', { skip: !unix || !fs.existsSync('/dev/zero') }, async () => {
  assert.equal(await readSource('/dev/zero'), null);
  const link = path.join(root, 'zero.cb');
  fs.symlinkSync('/dev/zero', link);
  assert.equal(await readSource(link), null);
});

test('a link to a regular file is read', { skip: !unix }, async () => {
  const file = path.join(root, 'real.txt');
  fs.writeFileSync(file, 'package b\n');
  const link = path.join(root, 'link.cb');
  fs.symlinkSync(file, link);
  assert.equal((await readSource(link)).text.text, 'package b\n');
});

test('readSources reads every file of a list', async () => {
  const files = [];
  for (let i = 0; i < 20; i++) {
    const file = path.join(root, 'many' + i + '.cb');
    fs.writeFileSync(file, 'package m' + i + '\n');
    files.push(file);
  }
  files.push(path.join(root, 'missing.cb'));
  const read = await readSources(files);
  assert.equal(read.size, 21);
  assert.equal(read.get(files[7]).text.text, 'package m7\n');
  assert.equal(read.get(path.join(root, 'missing.cb')), null);
});
