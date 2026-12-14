// Tests of the conversion from the compiler's byte offsets to the editor's positions.

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { FileText } = require('../../src/positions');

// at returns the byte offset of the first occurrence of needle in text, as cb counts.
function at(text, needle) {
  const index = text.indexOf(needle);
  assert.notEqual(index, -1, needle + ' is not in the text');
  return Buffer.byteLength(text.slice(0, index), 'utf8');
}

// position converts the offset of needle and checks it against what the editor would
// compute from the text itself.
function check(text, needle, bytes) {
  const file = new FileText(bytes || Buffer.from(text, 'utf8'));
  const got = file.position(at(text, needle) + (bytes && file.bom ? 3 : 0));
  const index = file.text.indexOf(needle);
  const before = file.text.slice(0, index).split(/\r\n|\r|\n/);
  assert.deepEqual(got, { line: before.length - 1, character: before[before.length - 1].length }, 'the position of ' + needle);
  return got;
}

test('ASCII text', () => {
  const text = 'package main\n\nfunc main() {\n\tprintln(x)\n}\n';
  assert.deepEqual(check(text, 'x)'), { line: 3, character: 9 });
  assert.deepEqual(check(text, 'package'), { line: 0, character: 0 });
});

test('characters of two and three bytes count one unit each', () => {
  const text = 'var café = "naïve" + "日本語" + x\n';
  const got = check(text, 'x\n');
  // 4 + 5 + 2 + 7 + 3 + 5 + 3 = 29 characters before x, each one unit.
  assert.deepEqual(got, { line: 0, character: 29 });
  assert.notEqual(Buffer.byteLength(text.slice(0, text.indexOf('x\n'))), 29, 'the line must hold text outside ASCII');
});

test('a character outside the basic plane counts two units', () => {
  // U+1D400, MATHEMATICAL BOLD CAPITAL A, takes four bytes and two UTF-16 units.
  const text = 's := "\u{1D400}\u{1D400}" + y\n';
  // Six units, two characters of two units each, then four more.
  assert.deepEqual(check(text, 'y\n'), { line: 0, character: 14 });
});

test('lines end at a line feed, a carriage return and line feed, or a carriage return', () => {
  const text = 'a\r\nb\rc\néd\r\n  z';
  assert.deepEqual(check(text, 'b'), { line: 1, character: 0 });
  assert.deepEqual(check(text, 'c'), { line: 2, character: 0 });
  assert.deepEqual(check(text, 'd'), { line: 3, character: 1 });
  assert.deepEqual(check(text, 'z'), { line: 4, character: 2 });
});

test('an offset in a line break is the end of its line', () => {
  const file = new FileText(Buffer.from('ab\r\ncd', 'utf8'));
  assert.deepEqual(file.position(3), { line: 0, character: 2 });
  assert.deepEqual(file.position(4), { line: 1, character: 0 });
});

test('a byte order mark is not part of the text', () => {
  const text = 'package main // é w\n';
  const bytes = Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from(text, 'utf8')]);
  const file = new FileText(bytes);
  assert.equal(file.text, text);
  assert.deepEqual(check(text, 'w', bytes), { line: 0, character: 18 });
  assert.deepEqual(file.position(0), { line: 0, character: 0 });
});

test('an offset inside a character is the start of the character', () => {
  const file = new FileText(Buffer.from('aéb', 'utf8'));
  assert.deepEqual(file.position(2), { line: 0, character: 1 });
  assert.deepEqual(file.position(3), { line: 0, character: 2 });
});

test('an offset past the end is the end', () => {
  const file = new FileText(Buffer.from('ab\ncd', 'utf8'));
  assert.deepEqual(file.position(99), { line: 1, character: 2 });
});

test('a byte that starts no character counts as one, as the replacement character', () => {
  const bytes = Buffer.from([0x61, 0xff, 0x62, 0x63]);
  const file = new FileText(bytes);
  assert.equal(file.text, 'a�bc');
  assert.deepEqual(file.position(3), { line: 0, character: 3 });
});

test('a range', () => {
  const text = 'x := "é" + y\n';
  const file = new FileText(Buffer.from(text, 'utf8'));
  const start = at(text, 'y');
  assert.deepEqual(file.range(start, start + 1), { start: { line: 0, character: 11 }, end: { line: 0, character: 12 } });
});

// The tests below hold the conversion to the decoder itself. The editor decodes a file
// with the UTF-8 decoder of the WHATWG Encoding standard, so the position of a byte is
// the number of UTF-16 units that decoder makes of the bytes before the character that
// holds it. A character boundary is found without the conversion's own rules: an offset
// is a boundary when decoding the bytes on each side of it alone gives the same text as
// decoding them together.

const oracle = new TextDecoder('utf-8', { ignoreBOM: true });

function decode(bytes) {
  return oracle.decode(bytes);
}

// expected returns the character of every offset of a line of bytes with no line break,
// from 0 to its length.
function expected(bytes) {
  const whole = decode(bytes);
  const out = [];
  let last = 0;
  for (let k = 0; k <= bytes.length; k++) {
    const before = decode(bytes.subarray(0, k));
    if (before + decode(bytes.subarray(k)) === whole) {
      last = before.length;
    }
    out.push(last);
  }
  return out;
}

function checkEveryOffset(bytes) {
  const want = expected(bytes);
  // The line is the second of the file, so that the walk starts at a line start that
  // is not the start of the file.
  const file = new FileText(Buffer.concat([Buffer.from('x\n'), bytes]));
  for (let k = 0; k <= bytes.length; k++) {
    const got = file.position(k + 2);
    assert.deepEqual(got, { line: 1, character: want[k] }, 'offset ' + k + ' of ' + Buffer.from(bytes).toString('hex'));
  }
  assert.equal(file.text, 'x\n' + decode(bytes));
}

test('bad sequences count as the decoder shows them', () => {
  const cases = [
    [0xe2, 0x82], // a sequence cut short at the end of the line
    [0xe2, 0x82, 0x41], // a sequence cut short by a byte that starts another
    [0xed, 0xa0, 0x80], // a surrogate, which UTF-8 may not hold
    [0xe0, 0x80, 0x80], // a character in more bytes than it needs
    [0xf0, 0x80, 0x80, 0x80],
    [0xf4, 0x90, 0x80, 0x80], // past the last code point
    [0xc0, 0xaf], // a lead byte that never starts a character
    [0xf5, 0x80],
    [0x80, 0x80, 0x41], // continuation bytes with no lead
    [0xf0, 0x9d, 0x90, 0x80, 0xf0, 0x9d, 0x90], // a whole character, then a cut one
    [0x61, 0xf0, 0x9d, 0x41, 0xe2, 0x82, 0xac], // a cut character, then a whole one
    [0xef, 0xbb, 0xbf, 0x61], // a byte order mark that does not start the file
  ];
  for (const bytes of cases) {
    checkEveryOffset(Buffer.from(bytes));
  }
});

test('random bytes count as the decoder shows them', () => {
  // Bytes chosen near every edge of the decoder's ranges, and some text.
  const alphabet = [0x00, 0x41, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc1, 0xc2, 0xdf,
    0xe0, 0xe1, 0xec, 0xed, 0xee, 0xef, 0xf0, 0xf1, 0xf3, 0xf4, 0xf5, 0xf8, 0xfe, 0xff];
  // A small generator with a fixed seed, so that a failure can be run again.
  let seed = 0x5eed;
  const next = () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  for (let n = 0; n < 3000; n++) {
    const length = Math.floor(next() * 10);
    const bytes = Buffer.alloc(length);
    for (let i = 0; i < length; i++) {
      bytes[i] = alphabet[Math.floor(next() * alphabet.length)];
    }
    checkEveryOffset(bytes);
  }
});

test('a cut character at the end of a line ends before the line break', () => {
  const file = new FileText(Buffer.from([0x61, 0xe2, 0x82, 0x0a, 0x62]));
  assert.equal(file.text, 'a�\nb');
  assert.deepEqual(file.position(1), { line: 0, character: 1 });
  assert.deepEqual(file.position(2), { line: 0, character: 1 });
  assert.deepEqual(file.position(3), { line: 0, character: 2 });
  assert.deepEqual(file.position(4), { line: 1, character: 0 });
});

test('a second byte order mark is a character of the text', () => {
  const file = new FileText(Buffer.from([0xef, 0xbb, 0xbf, 0xef, 0xbb, 0xbf, 0x61]));
  assert.equal(file.text, '﻿a');
  assert.deepEqual(file.position(6), { line: 0, character: 1 });
});
