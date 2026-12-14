// Running cb. check runs cb check on one package and says what came of it: the
// diagnostics, or why there are none to show. explain runs cb explain on one code.

'use strict';

const childProcess = require('node:child_process');
const fs = require('node:fs');
const { parseLines } = require('./mapping');

// The most output a run may write before it counts as abnormal, and the longest it may
// take. A check of a package takes a fraction of a second.
const outputLimit = 32 * 1024 * 1024;
const timeLimit = 120 * 1000;

// run starts a program and gathers what it writes. It settles with the exit code or the
// signal and both streams; with cancelled when signal was aborted first; with timedOut
// when it ran too long, tooLong when it wrote too much; with error when it could not be
// started.
function run(program, args, options) {
  const opts = options || {};
  const spawn = opts.spawn || childProcess.spawn;
  const limit = opts.timeLimit || timeLimit;
  return new Promise((resolve) => {
    let settled = false;
    let timer = null;
    let abort = null;
    const settle = (result) => {
      if (!settled) {
        settled = true;
        clearTimeout(timer);
        if (opts.signal && abort !== null) {
          opts.signal.removeEventListener('abort', abort);
        }
        resolve(result);
      }
    };
    let child;
    try {
      child = spawn(program, args, {
        cwd: opts.cwd,
        env: opts.env || process.env,
        stdio: ['ignore', 'pipe', 'pipe'],
        shell: false,
        windowsHide: true,
      });
    } catch (error) {
      settle({ error });
      return;
    }
    const streams = { stdout: [], stderr: [] };
    let size = 0;
    // A run that is stopped settles at once: a program the stopped one started could
    // keep the streams open after it ends.
    const stop = (result) => {
      child.kill();
      child.stdout.destroy();
      child.stderr.destroy();
      settle({ ...result, stdout: Buffer.concat(streams.stdout).toString('utf8'), stderr: Buffer.concat(streams.stderr).toString('utf8') });
    };
    for (const name of ['stdout', 'stderr']) {
      child[name].on('data', (chunk) => {
        size += chunk.length;
        if (size > outputLimit) {
          stop({ tooLong: true });
          return;
        }
        streams[name].push(chunk);
      });
    }
    timer = setTimeout(() => stop({ timedOut: true }), limit);
    abort = () => stop({ cancelled: true });
    if (opts.signal) {
      if (opts.signal.aborted) {
        abort();
      } else {
        opts.signal.addEventListener('abort', abort, { once: true });
      }
    }
    child.on('error', (error) => settle({ error }));
    child.on('close', (code, signal) => {
      settle({
        code,
        signal,
        stdout: Buffer.concat(streams.stdout).toString('utf8'),
        stderr: Buffer.concat(streams.stderr).toString('utf8'),
      });
    });
  });
}

// check runs cb check --diagnostics=json on the package in dir. The result has a kind:
//   'cancelled'    a newer run took its place
//   'diagnostics'  cb checked the package; records holds what it reported, if anything
//   'dirGone'      the directory of the package is gone
//   'notFound'     the program is gone
//   'cannotRun'    the program is there but could not be started; error says why
//   'tooOld'       this cb has no command check
//   'timedOut'     cb did not finish in time and was stopped; seconds says how long
//   'abnormal'     cb stopped in a way it never should; how says how, output what it wrote
async function check(program, dir, options) {
  const opts = options || {};
  const result = await run(program, ['check', '--diagnostics=json', '.'], { ...opts, cwd: dir });
  if (result.cancelled) {
    return { kind: 'cancelled' };
  }
  if (result.error) {
    if (result.error.code === 'ENOENT') {
      // The system says the same when the directory to run in is gone, and when a
      // script names an interpreter that is not there.
      if (!isDirectory(dir)) {
        return { kind: 'dirGone' };
      }
      if (fs.existsSync(program)) {
        return { kind: 'cannotRun', error: result.error };
      }
      return { kind: 'notFound' };
    }
    return { kind: 'cannotRun', error: result.error };
  }
  const output = result.stderr;
  if (result.timedOut) {
    return { kind: 'timedOut', seconds: (opts.timeLimit || timeLimit) / 1000, output };
  }
  if (result.tooLong) {
    return { kind: 'abnormal', how: 'it wrote more than ' + outputLimit / (1024 * 1024) + ' MiB and was stopped', output: output.slice(0, 4096) };
  }
  if (result.signal) {
    return { kind: 'abnormal', how: 'it was ended by the signal ' + result.signal, output };
  }
  if (result.code === 2 && /unknown command "check"/.test(output)) {
    return { kind: 'tooOld' };
  }
  if (result.code !== 0 && result.code !== 1) {
    return { kind: 'abnormal', how: 'it exited with status ' + result.code, output };
  }
  const { records, rejected } = parseLines(output);
  if (rejected.length > 0) {
    return { kind: 'abnormal', how: 'it wrote text that is not a diagnostic in JSON', output };
  }
  if (result.code === 1 && records.length === 0) {
    return { kind: 'abnormal', how: 'it exited with status 1 but reported no diagnostic', output };
  }
  return { kind: 'diagnostics', records };
}

function isDirectory(dir) {
  try {
    return fs.statSync(dir).isDirectory();
  } catch {
    return false;
  }
}

// version returns what cb version prints, or '' when it prints nothing usable.
async function version(program, options) {
  const result = await run(program, ['version'], options);
  if (result.error || result.code !== 0) {
    return '';
  }
  return result.stdout.trim().split('\n')[0];
}

// explain returns the long explanation of a diagnostic code, or the reason there is none.
async function explain(program, code, options) {
  const result = await run(program, ['explain', code], options);
  if (result.error) {
    return { error: result.error.code === 'ENOENT' ? 'notFound' : 'cannotRun', detail: result.error.message };
  }
  if (result.code !== 0) {
    return { error: 'refused', detail: result.stderr.trim() };
  }
  return { text: result.stdout };
}

module.exports = { run, check, version, explain };
