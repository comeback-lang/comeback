// What each package's last check reported, and which report the editor shows for a file.
// A check of one package reports on files of other packages too: those it imports, and
// cb.mod. The reports of several packages may hold one file, made from the file as it was
// at different times, so a file's own package decides what is shown for it once it has
// been checked; until then, what every package reported on the file is shown.

'use strict';

const path = require('node:path');

class Reports {
  constructor() {
    // The directory of each package that has been checked, to what its last check
    // reported, by file: the key of the file, its path, and its entries.
    this.byPackage = new Map();
  }

  // set replaces what the package in dir reported. files maps the key of each file to
  // { path, entries }. It returns the keys of the files whose shown entries may change,
  // with their paths: those the package reported on before and now, and the files of
  // the package that other packages reported on, which it now decides.
  set(dir, files) {
    const touched = this.keysOf(dir);
    this.byPackage.set(dir, files);
    for (const [key, file] of files) {
      touched.set(key, file.path);
    }
    return touched;
  }

  // forget drops what the package in dir reported, and returns the keys of the files
  // whose shown entries may change, as set does.
  forget(dir) {
    const touched = this.keysOf(dir);
    this.byPackage.delete(dir);
    return touched;
  }

  // forgetAll drops every report, and returns the keys they touched.
  forgetAll() {
    const touched = new Map();
    for (const dir of [...this.byPackage.keys()]) {
      for (const [key, file] of this.forget(dir)) {
        touched.set(key, file);
      }
    }
    return touched;
  }

  // get returns what the package in dir reported, or undefined when it has not been
  // checked.
  get(dir) {
    return this.byPackage.get(dir);
  }

  // dirs returns the directories of the packages that have been checked.
  dirs() {
    return [...this.byPackage.keys()];
  }

  // shown returns the entries to show for a file: its own package's, once that has been
  // checked, or else every package's, each once.
  shown(key, file) {
    const own = this.byPackage.get(path.dirname(file));
    if (own !== undefined) {
      return own.has(key) ? own.get(key).entries : [];
    }
    return unique(this.all(key));
  }

  // all returns what every package reported on a file.
  all(key) {
    const entries = [];
    for (const files of this.byPackage.values()) {
      if (files.has(key)) {
        entries.push(...files.get(key).entries);
      }
    }
    return entries;
  }

  // reportingIn returns the directories of the other packages whose last check reported
  // on a file in dir, or under it with within.
  reportingIn(dir, within) {
    const found = [];
    for (const [pkg, files] of this.byPackage) {
      if (pkg === dir) {
        continue;
      }
      for (const file of files.values()) {
        const at = path.dirname(file.path);
        if (at === dir || (within && isUnder(file.path, dir))) {
          found.push(pkg);
          break;
        }
      }
    }
    return found;
  }

  // keysOf returns the files the package in dir reported on, and the files of the
  // package that any package reported on.
  keysOf(dir) {
    const keys = new Map();
    for (const [key, file] of this.byPackage.get(dir) || []) {
      keys.set(key, file.path);
    }
    for (const files of this.byPackage.values()) {
      for (const [key, file] of files) {
        if (path.dirname(file.path) === dir) {
          keys.set(key, file.path);
        }
      }
    }
    return keys;
  }
}

// unique drops the entries that repeat one already in the list.
function unique(entries) {
  const seen = new Set();
  return entries.filter((e) => {
    if (seen.has(e.key)) {
      return false;
    }
    seen.add(e.key);
    return true;
  });
}

// isUnder says whether file is dir or is inside it.
function isUnder(file, dir) {
  const rel = path.relative(dir, file);
  return rel === '' || (rel !== '..' && !rel.startsWith('..' + path.sep) && !path.isAbsolute(rel));
}

module.exports = { Reports, isUnder };
