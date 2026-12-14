// Positions in a file. The compiler counts its offsets in bytes of UTF-8; the editor
// counts its positions in UTF-16 code units, line by line. This module converts one to
// the other from the bytes of the file as cb read them, never by counting columns.

'use strict';

// The byte order mark is left out by hand, so that a second one is kept, as a character.
const decoder = new TextDecoder('utf-8', { ignoreBOM: true });

// A FileText is one file as cb read it: its bytes, and the text the editor shows of
// them. The editor leaves out a byte order mark, so the text does too, and positions
// count from after it.
class FileText {
  constructor(bytes) {
    this.bytes = bytes;
    this.bom = bytes.length >= 3 && bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf;
    this.text = decoder.decode(this.bom ? bytes.subarray(3) : bytes);
    this.lines = null;
  }

  // position returns the line and the character, both from 0 and the character in
  // UTF-16 code units, of the byte offset. An offset inside a character is the start of
  // that character, and so is an offset inside a run of bytes that the decoder turns
  // into one replacement character; an offset in a line break is the end of the line,
  // and one past the end is the end.
  position(offset) {
    const lines = this.lineStarts();
    const at = Math.max(Math.min(offset, this.bytes.length), this.bom ? 3 : 0);
    // The last line that starts at or before the offset.
    let low = 0;
    let high = lines.length - 1;
    while (low < high) {
      const middle = (low + high + 1) >> 1;
      if (lines[middle].byte <= at) {
        low = middle;
      } else {
        high = middle - 1;
      }
    }
    const line = lines[low];
    return { line: low, character: unitsBefore(this.bytes, line.byte, Math.min(at, line.end)) };
  }

  // lineStarts returns where each line starts and where its text ends, in bytes, as the
  // editor splits lines: at a line feed, at a carriage return followed by a line feed,
  // and at a carriage return alone.
  lineStarts() {
    if (this.lines !== null) {
      return this.lines;
    }
    const bytes = this.bytes;
    const lines = [];
    let start = this.bom ? 3 : 0;
    for (let i = start; i < bytes.length; i++) {
      if (bytes[i] === 0x0a || bytes[i] === 0x0d) {
        const end = i;
        if (bytes[i] === 0x0d && i + 1 < bytes.length && bytes[i + 1] === 0x0a) {
          i++;
        }
        lines.push({ byte: start, end });
        start = i + 1;
      }
    }
    lines.push({ byte: start, end: bytes.length });
    this.lines = lines;
    return lines;
  }

  // range returns the editor's range of the bytes from start to end.
  range(start, end) {
    return { start: this.position(start), end: this.position(Math.max(start, end)) };
  }
}

// unitsBefore returns how many UTF-16 code units the decoder makes of the bytes from
// `from` up to the character that holds the byte at `at`. It follows the UTF-8 decoder
// of the WHATWG Encoding standard, which is the one VS Code uses, step by step: a byte
// that cannot continue a sequence ends it as one replacement character and is read
// again, so a run of bad bytes counts exactly as the editor shows it.
function unitsBefore(bytes, from, at) {
  let units = 0; // the units of the characters read so far
  let before = 0; // the units before the character being read
  let needed = 0;
  let seen = 0;
  let lower = 0x80;
  let upper = 0xbf;
  let i = from;
  while (i < at) {
    const b = bytes[i];
    if (needed === 0) {
      before = units;
      if (b <= 0x7f) {
        units += 1;
      } else if (b >= 0xc2 && b <= 0xdf) {
        needed = 1;
      } else if (b >= 0xe0 && b <= 0xef) {
        lower = b === 0xe0 ? 0xa0 : 0x80;
        upper = b === 0xed ? 0x9f : 0xbf;
        needed = 2;
      } else if (b >= 0xf0 && b <= 0xf4) {
        lower = b === 0xf0 ? 0x90 : 0x80;
        upper = b === 0xf4 ? 0x8f : 0xbf;
        needed = 3;
      } else {
        units += 1; // a byte that starts nothing: one replacement character
      }
      i++;
      continue;
    }
    if (b < lower || b > upper) {
      // The sequence ends here as one replacement character, and the byte is read
      // again as the start of the next one.
      units += 1;
      needed = 0;
      seen = 0;
      lower = 0x80;
      upper = 0xbf;
      continue;
    }
    lower = 0x80;
    upper = 0xbf;
    seen++;
    i++;
    if (seen === needed) {
      units += needed === 3 ? 2 : 1;
      needed = 0;
      seen = 0;
    }
  }
  if (needed === 0) {
    return units;
  }
  // A character is being read at the offset. If the byte there goes on with it, the
  // offset is inside that character, whether it ends whole or as a replacement; if not,
  // the character ends before the offset as one replacement, and the offset starts the
  // next one. A line break, and the end of the file, never go on with a character.
  if (at < bytes.length && bytes[at] >= lower && bytes[at] <= upper) {
    return before;
  }
  return units + 1;
}

module.exports = { FileText };
