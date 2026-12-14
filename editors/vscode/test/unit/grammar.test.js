// Tests of the TextMate grammar on forms that the compiler does not read yet, so that the
// corpus test in tests/editors_test.go, whose oracle is the compiler, cannot hold the
// grammar to them. Today that is the closed enum: enum is a keyword where it starts one,
// and a name everywhere else. Once the parser reads closed enums, the corpus test covers
// them too.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const oniguruma = require('vscode-oniguruma');
const textmate = require('vscode-textmate');

const grammarPath = path.join(__dirname, '..', '..', '..', 'textmate', 'comeback.tmLanguage.json');

let grammar;
test.before(async () => {
  const wasm = fs.readFileSync(path.join(path.dirname(require.resolve('vscode-oniguruma')), 'onig.wasm'));
  await oniguruma.loadWASM(wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength));
  const registry = new textmate.Registry({
    onigLib: Promise.resolve({
      createOnigScanner: (patterns) => new oniguruma.OnigScanner(patterns),
      createOnigString: (text) => new oniguruma.OnigString(text),
    }),
    loadGrammar: async (scopeName) =>
      scopeName === 'source.comeback' ? textmate.parseRawGrammar(fs.readFileSync(grammarPath, 'utf8'), grammarPath) : null,
  });
  grammar = await registry.loadGrammar('source.comeback');
});

// wordScopes returns the innermost scope of each whole occurrence of a word in a text,
// in order, the text read line by line as VS Code reads it.
function wordScopes(text, word) {
  const scopes = [];
  let stack = textmate.INITIAL;
  for (const line of text.split('\n')) {
    const result = grammar.tokenizeLine(line, stack);
    for (const t of result.tokens) {
      if (line.slice(t.startIndex, t.endIndex).trim() === word) {
        scopes.push(t.scopes[t.scopes.length - 1]);
      }
    }
    stack = result.ruleStack;
  }
  return scopes;
}

const keyword = 'keyword.enum.comeback';

test('enum is a keyword where it starts a closed enum', () => {
  const text = [
    'package main',
    'type State enum {',
    '\tIdle = iota',
    '}',
    'type Opcode enum uint8 {',
    '}',
    'type Errno enum c.int {}',
    'type (',
    '\tLevel enum { Low; High }',
    ')',
  ].join('\n');
  assert.deepEqual(wordScopes(text, 'enum'), [keyword, keyword, keyword, keyword]);
});

test('enum is a name everywhere else', () => {
  const text = [
    'package main',
    'type T enum',
    'type enum int',
    'type (',
    '\tenum int',
    ')',
    'func pick(enum []int) []int from enum {',
    '\tswitch enum {',
    '\t}',
    '\tif ok && enum {',
    '\t}',
    '\tvar e enum',
    '\treturn enum',
    '}',
    'func f() enum {',
    '}',
  ].join('\n');
  const scopes = wordScopes(text, 'enum');
  assert.equal(scopes.length, 10);
  for (const scope of scopes) {
    assert.notEqual(scope, keyword);
    assert.ok(!scope.startsWith('keyword.'), `enum as a name has the scope ${scope}`);
  }
});
