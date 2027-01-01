// Tests of the extension's own messages: each says what happened, why, and what to do,
// and tells apart the problems a user would fix in different ways.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { problem } = require('../../src/messages');

test('every problem has a summary for the notification and a detail with help', () => {
  const kinds = [
    { kind: 'notOnPath', path: 'cb', looked: ['/usr/bin'], skipped: [] },
    { kind: 'missing', path: '/opt/cb', state: 'none' },
    { kind: 'relative', path: './cb' },
    { kind: 'cannotRun', path: '/opt/cb', reason: 'spawn EACCES', code: 'EACCES' },
    { kind: 'tooOld', path: '/opt/cb', version: 'cb version 0.1.0' },
    { kind: 'abnormal', path: '/opt/cb', how: 'it ended with status 3', output: 'panic: x' },
    { kind: 'crashed', path: '/opt/cb', times: 5, minutes: 3 },
    { kind: 'ignoredSetting' },
  ];
  for (const what of kinds) {
    const text = problem(what);
    assert.match(text.summary, /^comeback: /, what.kind);
    assert.match(text.detail, /\nhelp: /, what.kind);
  }
});

test('the directories of the PATH that were not searched are named', () => {
  const text = problem({ kind: 'notOnPath', path: 'cb', looked: ['/usr/bin'], skipped: ['(empty)', 'bin'] });
  assert.match(text.detail, /directories searched: \/usr\/bin\n/);
  assert.match(text.detail, /directories not searched, being relative: \(empty\), bin\n/);
});

test('what is at a path that is not a program is said', () => {
  const at = (state, fromPath) => problem({ kind: 'missing', path: '/opt/cb', state, fromPath }).summary;
  assert.match(at('none'), /which comeback.cbPath names: there is nothing there/);
  assert.match(at('directory'), /it is a directory/);
  assert.match(at('notExecutable'), /a file that you may not run/);
  assert.match(at('notExe'), /only an .exe or a .com file/);
  assert.match(at('none', true), /which was found on the PATH: there is nothing there/);
  assert.doesNotMatch(at('none', true), /comeback.cbPath names/);
});

test('a program that cannot be started says why, by what the system said', () => {
  const detail = (code) => problem({ kind: 'cannotRun', path: '/opt/cb', reason: 'spawn /opt/cb ' + code, code }).detail;
  assert.match(detail('EACCES'), /chmod \+x/);
  assert.match(detail('ENOEXEC'), /built for this system/);
  assert.match(detail('ENOENT'), /names an interpreter that is not there/);
  assert.match(problem({ kind: 'cannotRun', path: '/opt/cb', reason: 'x', code: 'EACCES' }).summary, /could not be started, so .cb files are not checked/);
});

test('a server that crashed is a defect of cb, and never of the program', () => {
  const crashed = problem({ kind: 'crashed', path: '/opt/cb', times: 5, minutes: 3 });
  assert.match(crashed.summary, /ended by itself 5 times within 3 minutes, and is not started again. This is a defect of cb/);
  assert.match(crashed.detail, /never of the program/);
  const silent = problem({ kind: 'abnormal', path: '/opt/cb', how: 'it ended with status 3', output: '' });
  assert.match(silent.detail, /\nit wrote nothing\n/);
});
