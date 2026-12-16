// The diagnostics of cb check, as the editor shows them. cb writes one JSON object a
// line; this module turns them into plain objects with the editor's positions, so that
// it can be tested without VS Code. The extension makes VS Code's objects of them.

'use strict';

const crypto = require('node:crypto');
const path = require('node:path');

// parseLines reads what cb check --diagnostics=json wrote: one JSON object a line. It
// returns the diagnostics, and the lines that are not one, which mean cb did not do what
// it should. A line is a diagnostic only if it has every part cb writes, of the right
// kind: anything else is a defect of cb, and nothing of it is shown as a diagnostic.
function parseLines(output) {
  const records = [];
  const rejected = [];
  for (const line of output.split(/\r?\n/)) {
    if (line.trim() === '') {
      continue;
    }
    let record;
    try {
      record = JSON.parse(line);
    } catch {
      rejected.push(line);
      continue;
    }
    if (!isRecord(record)) {
      rejected.push(line);
      continue;
    }
    records.push(record);
  }
  return { records, rejected };
}

// isRecord says whether a value is a diagnostic as cb writes it: a severity, a code and
// a message; a file and a primary place, unless the diagnostic is at no place; and lists
// of related places, notes, help and fixes, each fix a place with its replacement. Each
// place names its file with the size and the SHA-256 of the bytes cb read.
function isRecord(r) {
  if (!isObject(r) || (r.severity !== 'error' && r.severity !== 'warning')) {
    return false;
  }
  if (!nonEmpty(r.code) || !nonEmpty(r.message)) {
    return false;
  }
  if (r.primary !== undefined && (!isSpan(r.primary) || typeof r.file !== 'string')) {
    return false;
  }
  if (!Array.isArray(r.related) || !r.related.every(isSpan)) {
    return false;
  }
  if (!isStrings(r.notes) || !isStrings(r.help)) {
    return false;
  }
  return Array.isArray(r.fixes) && r.fixes.every((f) => isSpan(f) && typeof f.replacement === 'string');
}

function isSpan(s) {
  return (
    isObject(s) &&
    nonEmpty(s.file) &&
    Number.isSafeInteger(s.size) &&
    s.size >= 0 &&
    typeof s.sha256 === 'string' &&
    /^[0-9a-f]{64}$/.test(s.sha256) &&
    typeof s.label === 'string' &&
    isPosition(s.start) &&
    isPosition(s.end) &&
    s.end.offset >= s.start.offset
  );
}

function isPosition(p) {
  return isObject(p) && [p.line, p.column, p.offset].every((n) => Number.isSafeInteger(n) && n >= 0);
}

function isStrings(list) {
  return Array.isArray(list) && list.every((s) => typeof s === 'string');
}

function isObject(v) {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

function nonEmpty(s) {
  return typeof s === 'string' && s !== '';
}

// isHeld says whether a file is one that comes with cb, as `cb:runtime/error.cb`: cb holds
// it itself, and no file of that name is on the disk.
function isHeld(file) {
  return file.startsWith('cb:');
}

// digestsOf returns, for the full path of every file on the disk the records name a place
// in, the size and the SHA-256 of the bytes cb read, as cb gave them. cwd is the directory
// cb ran in, which the paths in the records are relative to.
function digestsOf(records, cwd) {
  const digests = new Map();
  for (const record of records) {
    for (const span of [record.primary, ...record.related, ...record.fixes]) {
      if (span !== undefined && !isHeld(span.file)) {
        digests.set(path.resolve(cwd, span.file), { size: span.size, sha256: span.sha256 });
      }
    }
  }
  return digests;
}

// isText says whether a FileText holds the bytes a digest describes: the very bytes cb
// read, so that its places fit them.
function isText(text, digest) {
  return text.bytes.length === digest.size && crypto.createHash('sha256').update(text.bytes).digest('hex') === digest.sha256;
}

// mapDiagnostics turns the records of one run into diagnostics. cwd is the directory cb
// ran in, which the paths in the records are relative to; read returns the FileText of a
// path, as cb read it, or null when the text cb read cannot be had. The result lists the
// files the diagnostics are in, each with its text and its diagnostics, and the
// diagnostics that are at no place in a file.
function mapDiagnostics(records, cwd, read) {
  const files = new Map();
  const unlocated = [];
  const texts = new Map();
  const textOf = (file) => {
    const full = path.resolve(cwd, file);
    if (!texts.has(full)) {
      texts.set(full, read(full));
    }
    return { full, text: texts.get(full) };
  };
  const place = (span) => {
    if (isHeld(span.file)) {
      return null;
    }
    const { full, text } = textOf(span.file);
    if (text === null) {
      return null;
    }
    return { path: full, text, range: text.range(span.start.offset, span.end.offset) };
  };
  for (const record of records) {
    const primary = record.primary !== undefined ? place(record.primary) : null;
    const related = [];
    const elsewhere = [];
    for (const label of record.related) {
      const at = place(label);
      if (at !== null) {
        related.push({ path: at.path, range: at.range, label: label.label || '' });
      } else {
        elsewhere.push(label);
      }
    }
    const fixes = [];
    for (const fix of record.fixes) {
      const at = place(fix);
      if (at !== null) {
        // The text the fix was made for goes with it: the fix is offered only while
        // the file still holds that text.
        fixes.push({ path: at.path, range: at.range, replacement: fix.replacement, label: fix.label || '', snapshot: at.text.text });
      }
    }
    const diagnostic = {
      severity: record.severity === 'warning' ? 'warning' : 'error',
      code: record.code,
      headline: record.message,
      label: primary !== null ? record.primary.label : '',
      // A place in a file that cannot be read now, or that comes with cb, is named in the
      // text, as cb names it.
      message: message(record, record.primary !== undefined && primary === null, elsewhere),
      range: primary !== null ? primary.range : null,
      related,
      notes: record.notes,
      help: record.help,
      fixes,
    };
    if (primary === null) {
      unlocated.push(diagnostic);
      continue;
    }
    if (!files.has(primary.path)) {
      files.set(primary.path, { text: primary.text, diagnostics: [] });
    }
    files.get(primary.path).diagnostics.push(diagnostic);
  }
  return { files, unlocated, texts };
}

// message returns the text of a diagnostic as the editor shows it: the headline, the
// label of the primary place, then the notes and the help as cb prints them, and a help
// line for each fix, which the editor also offers as a Quick Fix. With named, the
// primary place is named after the headline, for a diagnostic the editor cannot show at
// its place; elsewhere holds the related places the editor cannot show.
function message(record, named, elsewhere = []) {
  const lines = [record.message];
  if (named) {
    const at = record.primary;
    lines.push('at ' + at.file + ':' + at.start.line + ':' + at.start.column);
  }
  if (record.primary !== undefined && record.primary.label !== '') {
    lines.push(record.primary.label);
  }
  for (const label of elsewhere) {
    const at = 'at ' + label.file + ':' + label.start.line + ':' + label.start.column;
    lines.push(label.label ? at + ': ' + label.label : at);
  }
  for (const note of record.notes) {
    lines.push('note: ' + note);
  }
  for (const help of record.help) {
    lines.push('help: ' + help);
  }
  for (const fix of record.fixes) {
    if (fix.label) {
      lines.push('help: ' + fix.label);
    }
  }
  return lines.join('\n');
}

// fixesToOffer returns the fixes of a diagnostic that can still be applied. current
// returns the text a file holds in the editor now, or null when it is not open. A fix is
// offered only in an open file whose text is the text cb checked: after any change, its
// place may hold other text, and a fix is never applied to the wrong text.
function fixesToOffer(diagnostic, current) {
  return diagnostic.fixes.filter((fix) => current(fix.path) === fix.snapshot);
}

module.exports = { parseLines, isHeld, digestsOf, isText, mapDiagnostics, message, fixesToOffer };
