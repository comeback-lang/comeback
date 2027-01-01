// Tests of what is debugged and with which program, with a stand in for the editor and for
// cb.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const os = require('node:os');
const { Debugger, opened } = require('../../src/debugger');
const { standIn } = require('./stand');

function make(vs, options) {
  const opts = options || {};
  return new Debugger(vs, {
    resolve: opts.resolve || ((value) => ({ path: '/bin/' + value, fromPath: true })),
    runner: { debugs: async () => opts.debugs !== false, version: async () => 'cb version 0.0.9' },
  });
}

const inFile = (path, languageId) => ({ document: { languageId, uri: { fsPath: path } } });

test('without a launch.json the program of the open file is debugged', () => {
  const vs = standIn({});
  vs.window.activeTextEditor = inFile('/work/main.cb', 'comeback');
  assert.deepEqual(make(vs).resolveDebugConfiguration({}, {}), { ...opened, cwd: '${workspaceFolder}' });
  assert.deepEqual(make(vs).resolveDebugConfiguration(undefined, {}), { ...opened, cwd: '${fileDirname}' }, 'a file without a folder');
  assert.equal(make(vs).resolveDebugConfiguration({}, { noDebug: true }).noDebug, true, 'nor is what the editor says lost');
});

test('without a program there is nothing to debug', () => {
  const vs = standIn({});
  assert.equal(make(vs).resolveDebugConfiguration({}, {}), null);
  vs.window.activeTextEditor = inFile('/work/main.go', 'go');
  assert.equal(make(vs).resolveDebugConfiguration({}, {}), null);
});

test('what a launch.json says stays, and what it leaves out is filled in', () => {
  const given = { type: 'comeback', request: 'launch', name: 'mine', program: '${workspaceFolder}/app', cwd: '/data', args: ['a'] };
  assert.deepEqual(make(standIn({})).resolveDebugConfiguration({}, given), given);
  assert.deepEqual(make(standIn({})).resolveDebugConfiguration({}, { type: 'comeback', request: 'launch', name: 'mine' }), {
    type: 'comeback',
    request: 'launch',
    name: 'mine',
    program: '${file}',
    cwd: '${workspaceFolder}',
  });
});

test('a new launch.json has what F5 does without one', () => {
  const [contributed] = require('../../package.json').contributes.debuggers;
  assert.deepEqual(contributed.initialConfigurations, [opened]);
  assert.equal(contributed.type, opened.type);
});

test('the adapter is the cb of the user settings, away from the folder', async () => {
  const vs = standIn({ cbPath: 'mine' }, { cbPath: './evil' });
  assert.deepEqual({ ...(await make(vs).createDebugAdapterDescriptor()) }, { command: '/bin/mine', args: ['debug', '--dap'], options: { cwd: os.homedir() } });
});

test('a cb that cannot debug is told of', async () => {
  await assert.rejects(make(standIn({}), { debugs: false }).createDebugAdapterDescriptor(), /\(cb version 0\.0\.9\) is too old to debug a program/);
  const resolve = () => ({ problem: 'notOnPath', path: 'cb', looked: [], skipped: [] });
  await assert.rejects(make(standIn({}), { resolve }).createDebugAdapterDescriptor(), /cannot find `cb` on the PATH/);
});

test('the button debugs the file it stands above', async () => {
  const vs = standIn({});
  vs.folders = ['/work'];
  vs.window.activeTextEditor = inFile('/work/other.cb', 'comeback');
  await make(vs).debug({ fsPath: '/work/main.cb' });
  await make(vs).debug();
  await make(vs).debug({ fsPath: '/elsewhere/main.cb' });
  assert.deepEqual(vs.ran, [
    { folder: '/work', configuration: { ...opened, program: '/work/main.cb' } },
    { folder: '/work', configuration: { ...opened, program: '/work/other.cb' } },
    { folder: undefined, configuration: { ...opened, program: '/elsewhere/main.cb' } },
  ]);
});
