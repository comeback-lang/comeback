// Tests of the explanations: the document, the command, and the Quick Fix.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const explain = require('../../src/explain');
const { standIn } = require('./stand');

function explanations(runs, found) {
  const asked = [];
  const made = new explain.Explanations(standIn({}), {
    resolve: () => found || { path: '/bin/cb' },
    runner: {
      explain: async (path, code) => {
        asked.push(path + ' ' + code);
        return runs;
      },
    },
  });
  return { made, asked };
}

test('the document holds what cb explain prints', async () => {
  const { made, asked } = explanations({ text: 'E0401: mixed types\n' });
  assert.equal(await made.provideTextDocumentContent({ path: '/e0401' }), 'E0401: mixed types\n');
  assert.deepEqual(asked, ['/bin/cb E0401']);
});

test('what is no code is not given to cb', async () => {
  const { made, asked } = explanations({ text: 'x' });
  for (const path of ['--help', 'E040', 'E04011', 'X0401', '']) {
    assert.match(await made.provideTextDocumentContent({ path }), /^There is no diagnostic code/);
  }
  assert.deepEqual(asked, []);
});

test('an explanation that cannot be had says why', async () => {
  assert.match(await explanations({ problem: 'cb: no diagnostic has the code E9999' }).made.provideTextDocumentContent({ path: 'E9999' }), /no diagnostic has the code E9999/);
  const lost = explanations({}, { problem: 'notOnPath', path: 'cb', looked: ['/usr/bin'], skipped: [] });
  assert.match(await lost.made.provideTextDocumentContent({ path: 'E0401' }), /cannot find the comeback compiler[^]*directories searched: \/usr\/bin/);
});

test('the command opens the code it is given, or asks for one', async () => {
  const vs = standIn({});
  await explain.open(vs, 'w0310');
  assert.equal(vs.opened[0].document.uri.toString(), 'comeback-explain:W0310');
  vs.typed = (asked) => {
    assert.equal(asked.validateInput(' e0401 '), null);
    assert.match(asked.validateInput('0401'), /^A code is a letter/);
    return ' e0401 ';
  };
  await explain.open(vs);
  assert.equal(vs.opened[1].document.uri.toString(), 'comeback-explain:E0401');
  vs.typed = undefined;
  await explain.open(vs);
  assert.equal(vs.opened.length, 2, 'nothing was typed');
});

test('each code under the cursor is offered once', () => {
  const vs = standIn({});
  const linked = { value: 'E0401', target: 'x' };
  const offered = explain.actions(vs, [{ source: 'cb', code: linked }, { source: 'cb', code: 'E0401' }, { source: 'cb', code: 'W0310' }, { source: 'eslint', code: 'E0402' }, { source: 'cb' }]);
  assert.deepEqual(offered.map((a) => a.title), ['Explain E0401', 'Explain W0310']);
  assert.deepEqual(offered[0].command.arguments, ['E0401']);
});
