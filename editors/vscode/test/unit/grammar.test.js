// Tests of the TextMate grammar on the words that are keywords only in some places: enum,
// a keyword where it starts a closed enum, unsafe, a keyword before a block and before
// func, and mutating and once, keywords before the func of a function type; each is a
// name everywhere else. The corpus test in tests/editors_test.go,
// whose oracle is the compiler, holds the grammar to the cases its programs contain;
// these add the ones no program of the corpus can, such as enum after a from clause,
// which is not compiled yet, and the ones it happens not to hold.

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

const unsafeKeyword = 'storage.modifier.unsafe.comeback';

test('unsafe is a keyword before a block and before func', () => {
  const text = [
    'package main',
    'unsafe func poke(p *int, v int) {',
    '\tunsafe {',
    '\t\t*p = v',
    '\t}',
    '\tunsafe{}',
    '\tif ok { unsafe { free(p) } } else { unsafe { free(q) } }',
    '\tswitch {',
    '\tcase ok: unsafe { free(p) }',
    '\tdefault:',
    '\t\tunsafe /* why */ { free(q) }',
    '\t}',
    'again: unsafe { step() }',
    '}',
    'unsafe func (v inout Vec) setLen(n int) {',
    '}',
  ].join('\n');
  assert.deepEqual(wordScopes(text, 'unsafe'), new Array(9).fill(unsafeKeyword));
});

test('unsafe is a name everywhere else', () => {
  const text = [
    'package main',
    'import unsafe "lib/raw"',
    'func unsafe() {}',
    'var x = unsafe',
    'extern func free(p sink unsafe.Pointer)',
    'func f(unsafe int, p unsafe.Ptr[unsafe.Ptr[byte]]) unsafe.Pointer {',
    '\tunsafe.Write(p, v)',
    '\tn := unsafe.Sizeof(x)',
    '\tunsafe := 3',
    '\tunsafe++',
    '\tif unsafe := risky(); unsafe {',
    '\t}',
    '\tfor unsafe {',
    '\t}',
    '\tswitch unsafe {',
    '\t}',
    '\tq := unsafe.Ptr[int](p)',
    '\treturn x.unsafe',
    '}',
  ].join('\n');
  const scopes = wordScopes(text, 'unsafe');
  assert.equal(scopes.length, 18);
  for (const scope of scopes) {
    assert.notEqual(scope, unsafeKeyword);
    assert.ok(!scope.startsWith('keyword.') && !scope.startsWith('storage.'), `unsafe as a name has the scope ${scope}`);
  }
});

const ownership = 'storage.modifier.ownership.comeback';

test('mutating is a keyword before the func of a function type', () => {
  const text = [
    'package main',
    'type Next mutating func() int',
    'type Bank struct {',
    '\tnext mutating func() int',
    '\tall  []mutating func(by int)',
    '\tbyName map[string]mutating func()',
    '}',
    'func each(xs []int, f mutating func(int)) {}',
    'func named(mutating func(int)) {}',
    'func counter() mutating func() int? {',
    '\tvar c mutating /* why */ func() int = one',
    '\treturn (mutating func() int)(c)',
    '}',
  ].join('\n');
  assert.deepEqual(wordScopes(text, 'mutating'), new Array(9).fill(ownership));
});

test('mutating is a name everywhere else', () => {
  const text = [
    'package main',
    'import mutating "lib/mutating"',
    'func mutating() {}',
    'var x = mutating',
    'func f(mutating int, g func(mutating) mutating) mutating.T {',
    '\tmutating := 3',
    '\tmutating++',
    '\tmutating.Run(func() {})',
    '\treturn x.mutating',
    '}',
  ].join('\n');
  const scopes = wordScopes(text, 'mutating');
  assert.equal(scopes.length, 11);
  for (const scope of scopes) {
    assert.ok(!scope.startsWith('keyword.') && !scope.startsWith('storage.'), `mutating as a name has the scope ${scope}`);
  }
});

test('once is a keyword before the func of a function type, and a name everywhere else', () => {
  const marked = [
    'package main',
    'type Doer interface {',
    '\tinout Do(f once func(n int))',
    '}',
    'func run(f once func()) {}',
    'func keep(f sink once func()) {}',
    'func named(once func(int)) {}',
    'func set(dst inout var once func()) {}',
    'func lines(',
    '\tonce func(),',
    '\tonce func(int), // the last one',
    ') {}',
  ].join('\n');
  assert.deepEqual(wordScopes(marked, 'once'), new Array(7).fill(ownership));
  const names = [
    'package main',
    'type once struct {',
    '\tonce int',
    '}',
    'type Task struct {',
    '\tonce func() int',
    '}',
    'func count(once once, more once) int {',
    '\tonce := func(n int) int { return n }',
    '\treturn once(1) + more.once',
    '}',
    'var once func() = one',
    'func called(once mutating func()) {}',
  ].join('\n');
  const scopes = wordScopes(names, 'once');
  assert.equal(scopes.length, 11);
  for (const scope of scopes) {
    assert.ok(!scope.startsWith('keyword.') && !scope.startsWith('storage.'), `once as a name has the scope ${scope}`);
  }
});

test('the condition of a build line is named part by part', () => {
  const line = '//cb:build linux && !(arm64 || unix)';
  const { tokens } = grammar.tokenizeLine(line, textmate.INITIAL);
  const withScope = (scope) => tokens.filter((t) => t.scopes.includes(scope)).map((t) => line.slice(t.startIndex, t.endIndex));
  assert.deepEqual(withScope('keyword.other.directive.comeback'), ['cb:build']);
  assert.deepEqual(withScope('keyword.other.directive.target.comeback'), ['linux', 'arm64', 'unix']);
  assert.deepEqual(withScope('keyword.other.directive.operator.comeback'), ['&&', '!', '||']);
  for (const t of tokens) {
    assert.ok(t.scopes.includes('comment.line.double-slash.comeback'));
  }
  // The line after it starts outside the comment.
  const next = grammar.tokenizeLine('package net', grammar.tokenizeLine(line, textmate.INITIAL).ruleStack).tokens;
  for (const t of next) {
    assert.ok(!t.scopes.includes('comment.line.double-slash.comeback'));
  }
});

test('a directive is a comment, and its name stands out in it', () => {
  const directive = grammar.tokenizeLine('//cb:nopreempt', textmate.INITIAL).tokens;
  const named = directive.filter((t) => t.scopes.includes('keyword.other.directive.comeback'));
  assert.equal(named.length, 1);
  assert.deepEqual([named[0].startIndex, named[0].endIndex], [2, 14]);
  for (const t of directive) {
    assert.ok(t.scopes.includes('comment.line.double-slash.comeback'));
  }
  const plain = grammar.tokenizeLine('// cb:nopreempt is written above a function.', textmate.INITIAL).tokens;
  for (const t of plain) {
    assert.ok(t.scopes.includes('comment.line.double-slash.comeback'));
    assert.ok(!t.scopes.includes('keyword.other.directive.comeback'));
  }
});
