// Tests of how the language server is found, started, started again and given up, with a
// stand in for the editor, for cb, and for the client of the protocol.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { Server } = require('../../src/server');
const { standIn } = require('./stand');

// make returns a server with what it did: the clients it made, in order, each with its
// life in log.
function make(vs, options) {
  const opts = options || {};
  const log = [];
  const clients = [];
  const makeClient = (run, told) => {
    const number = clients.length + 1;
    const client = {
      run,
      told,
      runs: false,
      start: async () => {
        log.push('start ' + number);
        await new Promise((resolve) => setTimeout(resolve, 5));
        if (opts.refuses) {
          throw new Error(opts.refuses);
        }
        client.runs = true;
        log.push('started ' + number);
      },
      stop: async () => {
        log.push('stop ' + number);
        await new Promise((resolve) => setTimeout(resolve, 5));
        client.runs = false;
        log.push('stopped ' + number);
      },
      needsStop: () => client.runs,
    };
    clients.push(client);
    return client;
  };
  const server = new Server(vs, makeClient, {
    resolve: opts.resolve || ((value) => ({ path: '/bin/' + value, fromPath: true })),
    runner: { probe: async () => opts.probed || { kind: 'ready' }, version: async () => 'cb version 0.0.9' },
    now: opts.now,
  });
  return { server, clients, log };
}

test('cb lsp is started, away from the folder, with the settings', async () => {
  const vs = standIn({ hints: 'own', 'inlayHints.moved': true, 'inlayHints.freed': false });
  const { server, clients, log } = make(vs);
  await server.start();
  assert.deepEqual(log, ['start 1', 'started 1']);
  assert.equal(clients[0].run.command, '/bin/cb');
  assert.deepEqual(clients[0].run.args, ['lsp']);
  assert.equal(clients[0].run.options.cwd, require('node:os').homedir());
  assert.deepEqual(clients[0].told.initializationOptions(), { hints: 'own', inlayHints: { moved: true, freed: false } });
  assert.deepEqual(vs.told, []);
});

test('a server takes the place of the one before, never beside it', async () => {
  const { server, log } = make(standIn({}));
  await Promise.all([server.start(), server.start(), server.stop()]);
  assert.deepEqual(log, ['start 1', 'started 1', 'stop 1', 'stopped 1', 'start 2', 'started 2', 'stop 2', 'stopped 2']);
  await server.stop();
  assert.equal(log.length, 8, 'what does not run is not stopped');
});

test('a cb that cannot be used is told of, and no server is started', async () => {
  const cases = [
    [{ resolve: () => ({ problem: 'notOnPath', path: 'cb', looked: [], skipped: [] }) }, /cannot find `cb` on the PATH/],
    [{ resolve: () => ({ problem: 'relative', path: './cb' }) }, /relative path/],
    [{ probed: { kind: 'tooOld' } }, /\(cb version 0\.0\.9\) is too old for this extension: it has no command `lsp`/],
    [{ probed: { kind: 'notFound' } }, /there is nothing there/],
    [{ probed: { kind: 'cannotRun', error: Object.assign(new Error('spawn EACCES'), { code: 'EACCES' }) } }, /could not be started/],
    [{ probed: { kind: 'abnormal', how: 'it ended with status 2', output: 'panic: x' } }, /did not start: it ended with status 2/],
  ];
  for (const [options, want] of cases) {
    const vs = standIn({});
    const { server, clients } = make(vs, options);
    await server.start();
    assert.equal(clients.length, 0);
    assert.equal(vs.told.length, 1);
    assert.match(vs.told[0].text, want);
    assert.equal(vs.written.length, 1, 'the output has it in full');
  }
});

test('a server that refuses the first message is told of, and another can be started', async () => {
  const vs = standIn({});
  const { server, clients } = make(vs, { refuses: 'the connection got disposed' });
  await server.start();
  assert.match(vs.told[0].text, /did not answer the first message/);
  assert.match(vs.written[0].text, /the connection got disposed/);
  await server.start();
  assert.equal(clients.length, 2);
});

test('the settings of a folder choose no program', async () => {
  const vs = standIn({ cbPath: '/mine/cb' }, { cbPath: '/theirs/cb' });
  const { server, clients } = make(vs, { resolve: (value) => ({ path: value }) });
  await server.start();
  assert.equal(clients[0].run.command, '/mine/cb');
  assert.equal(vs.told[0].level, 'warning');
  assert.match(vs.told[0].text, /the extension ignores them/);
});

test('a server that ends by itself is started again, and given up when it does nothing else', async () => {
  let now = 0;
  const vs = standIn({});
  const { server, clients } = make(vs, { now: () => now });
  await server.start();
  const handler = clients[0].told.errorHandler;
  for (let i = 0; i < 4; i++) {
    now += 1000;
    assert.equal(handler.closed().action, 2);
  }
  now += 200 * 1000; // what is long ago does not count
  assert.equal(handler.closed().action, 2);
  for (let i = 0; i < 3; i++) {
    now += 1000;
    assert.equal(handler.closed().action, 2);
  }
  assert.deepEqual(vs.told, []);
  now += 1000;
  assert.equal(handler.closed().action, 1);
  assert.match(vs.told[0].text, /ended by itself 5 times within 3 minutes/);
  await server.start();
  assert.equal(clients[1].told.errorHandler.closed().action, 2, 'the command begins anew');
});

test('the buttons of a notification open the settings and the output', async () => {
  for (const [button, want] of [['Open Settings', 'workbench.action.openSettings comeback.cbPath'], ['Show Output', 'show output'], [undefined, undefined]]) {
    const vs = standIn({});
    vs.answer = button;
    await make(vs, { probed: { kind: 'tooOld' } }).server.start();
    await new Promise((resolve) => setImmediate(resolve));
    assert.deepEqual(vs.ran, want === undefined ? [] : [want]);
  }
});

test('the code of a message becomes a link to its explanation', async () => {
  const vs = standIn({});
  const { server, clients } = make(vs);
  await server.start();
  const given = [{ source: 'cb', code: 'E0401' }, { source: 'other', code: 'E0401' }, { source: 'cb' }];
  let shown;
  clients[0].told.middleware.handleDiagnostics('uri', given, (uri, diagnostics) => {
    shown = [uri, diagnostics];
  });
  assert.equal(shown[0], 'uri');
  assert.equal(shown[1][0].code.value, 'E0401');
  assert.equal(shown[1][0].code.target.toString(), 'comeback-explain:E0401');
  assert.equal(shown[1][1].code, 'E0401');
  assert.equal(shown[1][2].code, undefined);
});
