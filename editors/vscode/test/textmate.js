// Prints the tokens that vscode-textmate, the engine of VS Code, gives each file of a
// list with the TextMate grammar of comeback. The corpus test in tests/editors_test.go
// compares them with the classes the compiler gives the same tokens.
//
// Usage: node textmate.js grammar.json paths.txt
//
// It prints one JSON line a file: {"path": p, "tokens": [[start, end, scope...], ...]},
// where start and end are offsets in bytes from the start of the file and the scopes go
// from the outermost to the innermost. Lines end at "\n" or "\r\n", as in VS Code, and
// the last token of a line takes in its ending.

'use strict';

const fs = require('node:fs');
const path = require('node:path');
const oniguruma = require('vscode-oniguruma');
const textmate = require('vscode-textmate');

async function main() {
  const [grammarPath, listPath] = process.argv.slice(2);
  if (!grammarPath || !listPath) {
    process.stderr.write('usage: node textmate.js grammar.json paths.txt\n');
    process.exit(2);
  }
  const wasm = fs.readFileSync(path.join(path.dirname(require.resolve('vscode-oniguruma')), 'onig.wasm'));
  await oniguruma.loadWASM(wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength));
  const registry = new textmate.Registry({
    onigLib: Promise.resolve({
      createOnigScanner: (patterns) => new oniguruma.OnigScanner(patterns),
      createOnigString: (text) => new oniguruma.OnigString(text),
    }),
    loadGrammar: async (scopeName) => {
      if (scopeName !== 'source.comeback') {
        return null;
      }
      return textmate.parseRawGrammar(fs.readFileSync(grammarPath, 'utf8'), grammarPath);
    },
  });
  const grammar = await registry.loadGrammar('source.comeback');
  const paths = fs.readFileSync(listPath, 'utf8').split('\n').filter((p) => p !== '');
  for (const file of paths) {
    process.stdout.write(JSON.stringify({ path: file, tokens: tokenize(grammar, fs.readFileSync(file, 'utf8')) }) + '\n');
  }
}

// tokenize returns the tokens of a text, line by line, with offsets in bytes.
function tokenize(grammar, text) {
  const tokens = [];
  let stack = textmate.INITIAL;
  let lineStart = 0;
  const lines = /([^\n]*?)(\r?\n|$)/g;
  for (;;) {
    const m = lines.exec(text);
    if (m === null || (m[0] === '' && m.index >= text.length && tokens.length > 0)) {
      break;
    }
    const line = m[1];
    const bytes = byteOffsets(line);
    const result = grammar.tokenizeLine(line, stack);
    // The last token of a line takes in the line ending, as the engine does when it
    // adds a newline to the line, so that a comment or a raw string that spans lines
    // is one stretch of text.
    const eol = Buffer.byteLength(m[2]);
    for (const t of result.tokens) {
      const start = bytes[Math.min(t.startIndex, line.length)];
      const end = t.endIndex >= line.length ? bytes[line.length] + eol : bytes[t.endIndex];
      if (end > start) {
        tokens.push([lineStart + start, lineStart + end, ...t.scopes]);
      }
    }
    stack = result.ruleStack;
    lineStart += bytes[line.length] + eol;
    if (m[2] === '') {
      break;
    }
  }
  return tokens;
}

// byteOffsets returns, for each index of a string in UTF-16 code units, the offset in
// bytes of UTF-8 at which it starts, and the length in bytes at the end.
function byteOffsets(line) {
  const offsets = new Array(line.length + 1);
  let bytes = 0;
  for (let i = 0; i < line.length; i++) {
    offsets[i] = bytes;
    const c = line.charCodeAt(i);
    if (c < 0x80) {
      bytes += 1;
    } else if (c < 0x800) {
      bytes += 2;
    } else if (c >= 0xd800 && c < 0xdc00) {
      // The first half of a pair: the code point takes four bytes, counted here.
      bytes += 4;
      offsets[++i] = bytes;
    } else {
      bytes += 3;
    }
  }
  offsets[line.length] = bytes;
  return offsets;
}

main().catch((err) => {
  process.stderr.write(String(err && err.stack ? err.stack : err) + '\n');
  process.exit(1);
});
