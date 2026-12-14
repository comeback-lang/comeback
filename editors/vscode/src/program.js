// Which program the extension runs as cb. The setting comeback.cbPath names it, and only
// the user can set it: a folder opened from a stranger must never choose a program the
// extension runs. A bare name is looked up on the PATH here, in absolute directories
// only, so that no directory of the folder is ever searched, as Windows would search the
// current directory first.

'use strict';

const fs = require('node:fs');
const nodePath = require('node:path');

// setting returns the path of cb as the settings give it: the user's value, or the
// default. A value from the settings of a workspace or a folder is never used; ignored
// says that one was set.
function setting(configuration) {
  const seen = (configuration && configuration.inspect('cbPath')) || {};
  const user = typeof seen.globalValue === 'string' ? seen.globalValue.trim() : '';
  const ignored = [seen.workspaceValue, seen.workspaceFolderValue, seen.workspaceLanguageValue, seen.workspaceFolderLanguageValue].some(
    (v) => v !== undefined,
  );
  if (user !== '') {
    return { value: user, fromUser: true, ignored };
  }
  const fallback = typeof seen.defaultValue === 'string' && seen.defaultValue.trim() !== '' ? seen.defaultValue.trim() : 'cb';
  return { value: fallback, fromUser: false, ignored };
}

// resolve finds the program a setting names. The result has the absolute path of the
// program, with fromPath when it was found on the PATH; or the problem: 'relative' for a
// path that is not fully qualified, which would be looked for from the folder of each
// package or from the current drive; 'missing' for a full path with no program there,
// where state says what is there instead; 'notOnPath' for a name that no directory of
// the PATH holds. looked lists the directories of the PATH that were searched, and
// skipped those that were not, being relative.
function resolve(value, options) {
  const opts = options || {};
  const platform = opts.platform || process.platform;
  const env = opts.env || process.env;
  const home = opts.home || require('node:os').homedir();
  const kindOf = opts.kindOf || ((p) => fileKind(p, platform));
  const path = platform === 'win32' ? nodePath.win32 : nodePath.posix;

  let name = value;
  if (name === '~' || name.startsWith('~/') || (platform === 'win32' && name.startsWith('~\\'))) {
    name = path.join(home, name.slice(1));
  }
  if (isFull(name, platform)) {
    // On Windows a program is an .exe or a .com file: a batch file would need the shell.
    if (platform === 'win32' && !/\.(exe|com)$/i.test(name)) {
      return { problem: 'missing', path: name, state: 'notExe' };
    }
    const state = kindOf(name);
    return state === 'program' ? { path: name } : { problem: 'missing', path: name, state };
  }
  if (name.includes('/') || (platform === 'win32' && (name.includes('\\') || /^[A-Za-z]:/.test(name)))) {
    return { problem: 'relative', path: name };
  }
  const looked = [];
  const skipped = [];
  for (const dir of searchPath(env, platform)) {
    if (!isFull(dir, platform)) {
      // An empty entry, or a relative one, is looked for from the current directory,
      // which is the folder of the package; on Windows, a path from the root or a drive
      // with no root is looked for on the current drive or in its current directory.
      skipped.push(dir === '' ? '(empty)' : dir);
      continue;
    }
    looked.push(dir);
    for (const candidate of candidates(name, platform)) {
      const full = path.join(dir, candidate);
      if (kindOf(full) === 'program') {
        return { path: full, fromPath: true, looked, skipped };
      }
    }
  }
  return { problem: 'notOnPath', path: name, looked, skipped };
}

// isFull says whether a path names one file wherever it is used from: on Windows a path
// with a drive and a root, as C:\bin, or a UNC path, as \\server\share.
function isFull(p, platform) {
  if (platform === 'win32') {
    return /^[A-Za-z]:[\\/]/.test(p) || /^[\\/]{2}[^\\/]/.test(p);
  }
  return nodePath.posix.isAbsolute(p);
}

// searchPath returns the directories of the PATH, in order.
function searchPath(env, platform) {
  let value = env.PATH;
  if (platform === 'win32') {
    // Windows does not tell Path from PATH.
    const key = Object.keys(env).find((k) => k.toUpperCase() === 'PATH');
    value = key === undefined ? undefined : env[key];
  }
  if (typeof value !== 'string') {
    return [];
  }
  return value.split(platform === 'win32' ? ';' : ':').map((dir) => dir.trim());
}

// candidates returns the file names a program name may have. On Windows a program is an
// .exe or a .com file; a batch file is not run, since running one needs the shell.
function candidates(name, platform) {
  if (platform !== 'win32') {
    return [name];
  }
  const lower = name.toLowerCase();
  if (lower.endsWith('.exe') || lower.endsWith('.com')) {
    return [name];
  }
  return [name + '.exe', name + '.com'];
}

// fileKind says what is at a path: 'program' for a file that can be run, 'none' for
// nothing, 'directory', or 'notExecutable' for a file this user may not run.
function fileKind(file, platform) {
  let stat;
  try {
    stat = fs.statSync(file);
  } catch {
    return 'none';
  }
  if (stat.isDirectory()) {
    return 'directory';
  }
  if (!stat.isFile()) {
    return 'notExecutable';
  }
  if (platform !== 'win32') {
    try {
      fs.accessSync(file, fs.constants.X_OK);
    } catch {
      return 'notExecutable';
    }
  }
  return 'program';
}

module.exports = { setting, resolve, fileKind };
