// Tests of the choice of the program the extension runs: only the user chooses it, and
// no directory of the folder is ever searched for it.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { setting, resolve } = require('../../src/program');
const manifest = require('../../package.json');

// configuration stands for VS Code's: inspect returns the value of each kind of
// settings.
function configuration(values) {
  return { inspect: (key) => (key === 'cbPath' ? { defaultValue: 'cb', ...values } : undefined) };
}

test('the setting is the default when the user sets nothing', () => {
  assert.deepEqual(setting(configuration({})), { value: 'cb', fromUser: false, ignored: false });
});

test("the setting is the user's", () => {
  assert.deepEqual(setting(configuration({ globalValue: '/opt/cb/cb' })), { value: '/opt/cb/cb', fromUser: true, ignored: false });
});

test('the setting of a workspace or a folder is never used', () => {
  for (const kind of ['workspaceValue', 'workspaceFolderValue', 'workspaceLanguageValue', 'workspaceFolderLanguageValue']) {
    assert.deepEqual(setting(configuration({ [kind]: './evil' })), { value: 'cb', fromUser: false, ignored: true }, kind);
    assert.deepEqual(setting(configuration({ globalValue: '/opt/cb', [kind]: './evil' })), { value: '/opt/cb', fromUser: true, ignored: true }, kind);
  }
});

test('the manifest lets only the user set it', () => {
  const property = manifest.contributes.configuration.properties['comeback.cbPath'];
  // A setting of scope machine is read from the user's settings only.
  assert.equal(property.scope, 'machine');
  assert.equal(property.default, 'cb');
});

// A directory with a program cb in it, and a directory beside it that stands for the
// folder of a package, which also holds a cb.
function layout() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'cb-program-'));
  const bin = path.join(root, 'bin');
  const folder = path.join(root, 'folder');
  fs.mkdirSync(bin);
  fs.mkdirSync(folder);
  for (const dir of [bin, folder]) {
    fs.writeFileSync(path.join(dir, 'cb'), '#!/bin/sh\n', { mode: 0o755 });
  }
  fs.writeFileSync(path.join(bin, 'plain'), 'not a program\n', { mode: 0o644 });
  return { root, bin, folder };
}

test('a name is looked up in the absolute directories of the PATH only', (t) => {
  const { root, bin } = layout();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const found = resolve('cb', { platform: 'linux', env: { PATH: ['', '.', 'folder', bin].join(':') } });
  assert.equal(found.path, path.join(bin, 'cb'));
  assert.equal(found.fromPath, true);
  assert.deepEqual(found.looked, [bin]);
  assert.deepEqual(found.skipped, ['(empty)', '.', 'folder']);
});

test('a name that no directory of the PATH holds is not found', (t) => {
  const { root, bin } = layout();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const found = resolve('cb', { platform: 'linux', env: { PATH: '.:folder' } });
  assert.equal(found.problem, 'notOnPath');
  assert.deepEqual(found.looked, []);
  assert.equal(resolve('plain', { platform: 'linux', env: { PATH: bin } }).problem, 'notOnPath', 'a file that cannot be run');
});

test('a relative path is refused', () => {
  for (const value of ['./cb', 'bin/cb', '../cb']) {
    assert.equal(resolve(value, { platform: 'linux', env: { PATH: '/usr/bin' } }).problem, 'relative', value);
  }
  const any = () => 'program';
  for (const value of ['tools\\cb.exe', '\\tools\\cb.exe', '/tools/cb.exe', 'C:cb.exe', 'C:tools\\cb.exe']) {
    assert.equal(resolve(value, { platform: 'win32', env: { Path: 'C:\\bin' }, kindOf: any }).problem, 'relative', value);
  }
});

test('an absolute path is used as it is', (t) => {
  const { root, bin } = layout();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  assert.deepEqual(resolve(path.join(bin, 'cb'), { platform: 'linux', env: {} }), { path: path.join(bin, 'cb') });
  assert.deepEqual(resolve(path.join(bin, 'nothing'), { platform: 'linux', env: {} }), { problem: 'missing', path: path.join(bin, 'nothing'), state: 'none' });
});

test('a path that holds no program says what it holds', (t) => {
  const { root, bin } = layout();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  assert.equal(resolve(bin, { platform: 'linux', env: {} }).state, 'directory');
  assert.equal(resolve(path.join(bin, 'plain'), { platform: 'linux', env: {} }).state, 'notExecutable');
});

test('a path in the home directory', () => {
  const found = resolve('~/bin/cb', { platform: 'linux', env: {}, home: '/home/someone', kindOf: (p) => (p === '/home/someone/bin/cb' ? 'program' : 'none') });
  assert.deepEqual(found, { path: '/home/someone/bin/cb' });
});

test('on Windows a program is an .exe or a .com file, and Path is PATH', () => {
  const seen = [];
  const kindOf = (p) => {
    seen.push(p);
    return p === 'D:\\tools\\cb.exe' ? 'program' : 'none';
  };
  const found = resolve('cb', { platform: 'win32', env: { Path: 'tools;\\bin;E:bin;C:\\bin;D:\\tools' }, kindOf });
  assert.equal(found.path, 'D:\\tools\\cb.exe');
  assert.deepEqual(seen, ['C:\\bin\\cb.exe', 'C:\\bin\\cb.com', 'D:\\tools\\cb.exe']);
  assert.deepEqual(found.skipped, ['tools', '\\bin', 'E:bin'], 'a path from the root, or from a drive with no root, is not searched');
});

test('on Windows a full path is one with a drive and a root, or a UNC path, and names an .exe or a .com file', () => {
  const kindOf = () => 'program';
  for (const value of ['C:\\tools\\cb.exe', 'c:/tools/cb.COM', '\\\\server\\share\\cb.exe', '//server/share/cb.exe']) {
    assert.deepEqual(resolve(value, { platform: 'win32', env: {}, kindOf }), { path: value }, value);
  }
  for (const value of ['C:\\tools\\cb', 'C:\\tools\\cb.bat', 'C:\\tools\\cb.cmd']) {
    assert.deepEqual(resolve(value, { platform: 'win32', env: {}, kindOf }), { problem: 'missing', path: value, state: 'notExe' }, value);
  }
});
