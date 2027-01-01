// Running cb for what the language server is not asked for: whether this cb has one, its
// version, and the explanation of a code.

'use strict';

const childProcess = require('node:child_process');
const fs = require('node:fs');

// The most output a run may write before it is stopped, and the longest it may take. Each
// of these takes some milliseconds.
const outputLimit = 4 * 1024 * 1024;
const timeLimit = 30 * 1000;

// run starts a program, which reads nothing, and gathers what it writes. It settles with
// the exit code or the signal and both streams; with stopped when it ran too long or wrote
// too much, which says what; with error when it could not be started.
function run(program, args, options) {
  const opts = options || {};
  const limit = opts.timeLimit || timeLimit;
  return new Promise((resolve) => {
    const streams = { stdout: [], stderr: [] };
    const text = (name) => Buffer.concat(streams[name]).toString('utf8');
    let child;
    try {
      child = childProcess.spawn(program, args, {
        cwd: opts.cwd,
        env: opts.env || process.env,
        stdio: ['ignore', 'pipe', 'pipe'],
        shell: false,
        windowsHide: true,
      });
    } catch (error) {
      resolve({ error });
      return;
    }
    // A run that is stopped settles at once: a program the stopped one started could
    // keep the streams open after it ends.
    const stop = (why) => {
      clearTimeout(timer);
      child.kill();
      child.stdout.destroy();
      child.stderr.destroy();
      resolve({ stopped: why, stdout: text('stdout'), stderr: text('stderr') });
    };
    const timer = setTimeout(() => stop('it did not end in ' + limit / 1000 + ' seconds, and was stopped'), limit);
    let size = 0;
    for (const name of ['stdout', 'stderr']) {
      child[name].on('data', (chunk) => {
        size += chunk.length;
        if (size > outputLimit) {
          stop('it wrote more than ' + outputLimit / (1024 * 1024) + ' MiB, and was stopped');
          return;
        }
        streams[name].push(chunk);
      });
    }
    child.on('error', (error) => {
      clearTimeout(timer);
      resolve({ error });
    });
    child.on('close', (code, signal) => {
      clearTimeout(timer);
      resolve({ code, signal, stdout: text('stdout'), stderr: text('stderr') });
    });
  });
}

// probe starts the language server of cb with nothing to read, which ends it at once, and
// says what came of it:
//   'ready'      this cb has a language server
//   'tooOld'     it has no command lsp
//   'notFound'   the program is gone
//   'cannotRun'  it is there but could not be started; error says why
//   'abnormal'   it did something else; how says what, and output what it wrote
async function probe(program, options) {
  const result = await run(program, ['lsp'], options);
  if (result.error) {
    if (result.error.code === 'ENOENT' && !fs.existsSync(program)) {
      return { kind: 'notFound' };
    }
    return { kind: 'cannotRun', error: result.error };
  }
  const output = result.stderr;
  if (result.stopped) {
    return { kind: 'abnormal', how: result.stopped, output };
  }
  if (result.signal) {
    return { kind: 'abnormal', how: 'it was ended by the signal ' + result.signal, output };
  }
  if (result.code === 2 && /unknown command "lsp"/.test(output)) {
    return { kind: 'tooOld' };
  }
  // The server ends with status 1 when the editor goes without saying so.
  if (result.code !== 1 || output !== '' || result.stdout !== '') {
    return { kind: 'abnormal', how: 'it ended with status ' + result.code, output: output || result.stdout };
  }
  return { kind: 'ready' };
}

// version returns what cb version prints, or '' when it prints nothing usable.
async function version(program, options) {
  const result = await run(program, ['version'], options);
  if (result.code !== 0) {
    return '';
  }
  return result.stdout.trim().split('\n')[0];
}

// debugs says whether this cb can debug a program.
async function debugs(program, options) {
  const result = await run(program, ['debug', '-h'], options);
  return result.code === 0 && result.stdout.includes('--dap');
}

// explain returns the long explanation of a diagnostic code, or why there is none.
async function explain(program, code, options) {
  const result = await run(program, ['explain', code], options);
  if (result.error) {
    return { problem: result.error.message };
  }
  if (result.code !== 0) {
    return { problem: result.stopped || result.stderr.trim() || 'it ended with status ' + result.code };
  }
  return { text: result.stdout };
}

module.exports = { run, probe, version, debugs, explain };
