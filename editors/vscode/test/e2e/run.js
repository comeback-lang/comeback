// Runs the end to end test of the extension in VS Code: it downloads the pinned VS Code
// once into editors/vscode/.vscode-test, opens a must-fail program in a folder VS Code
// does not trust, and runs suite.js inside it.
//
// Usage: node run.js EXTENSION
//
// EXTENSION is the extension as it is packaged (`just vscode-stage` lays it out). CB_BIN
// names the cb to check with; the user settings of the test name it, and the settings
// of the folder name another program, which the extension must ignore.

'use strict';

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const childProcess = require('node:child_process');
const { downloadAndUnzipVSCode } = require('@vscode/test-electron');

// The VS Code the test runs in. The extension asks for 1.90 or later.
const version = '1.150.0';
// The must-fail case the test opens: one diagnostic with two related places and a fix.
const program = path.resolve(__dirname, '../../../../tests/fail/mismatched_types.cb');

async function main() {
  const extension = process.argv[2];
  if (!extension || !process.env.CB_BIN) {
    console.error('usage: CB_BIN=path/to/cb node run.js EXTENSION');
    process.exit(2);
  }
  const cb = path.resolve(process.env.CB_BIN);
  const work = fs.mkdtempSync(path.join(os.tmpdir(), 'cb-vscode-'));
  try {
    const folder = path.join(work, 'program');
    fs.mkdirSync(path.join(folder, '.vscode'), { recursive: true });
    const file = path.join(folder, 'main.cb');
    fs.copyFileSync(program, file);
    // A folder that names another program, as a stranger's might.
    fs.writeFileSync(path.join(folder, '.vscode', 'settings.json'), JSON.stringify({ 'comeback.cbPath': path.join(folder, 'evil') }, null, 2));
    fs.writeFileSync(path.join(folder, 'evil'), '#!/bin/sh\necho ran > "$(dirname "$0")/evil-ran"\nexit 1\n', { mode: 0o755 });

    const user = path.join(work, 'user');
    fs.mkdirSync(path.join(user, 'User'), { recursive: true });
    fs.writeFileSync(
      path.join(user, 'User', 'settings.json'),
      JSON.stringify(
        {
          'comeback.cbPath': cb,
          // The folder opens without the question whether to trust it, and is not
          // trusted.
          'security.workspace.trust.enabled': true,
          'security.workspace.trust.startupPrompt': 'never',
          'security.workspace.trust.untrustedFiles': 'open',
          'workbench.startupEditor': 'none',
          'update.mode': 'none',
          'telemetry.telemetryLevel': 'off',
          'extensions.autoUpdate': false,
          'extensions.autoCheckUpdates': false,
        },
        null,
        2,
      ),
    );

    // What cb reports on the program, which the test finds in the editor.
    const checked = childProcess.spawnSync(cb, ['check', '--diagnostics=json', '.'], { cwd: folder, encoding: 'utf8' });
    if (checked.status !== 1) {
      throw new Error('cb check was expected to fail on ' + program + ', with status 1, and gave ' + checked.status + ':\n' + checked.stderr);
    }

    const code = await downloadAndUnzipVSCode({ version, cachePath: path.resolve(__dirname, '../../.vscode-test') });
    // VS Code is started here rather than through runTests, which would turn workspace
    // trust off: the test needs a folder that is not trusted.
    const status = await launch(
      code,
      [
        folder,
        '--extensionDevelopmentPath=' + path.resolve(extension),
        '--extensionTestsPath=' + path.resolve(__dirname, 'suite.js'),
        '--user-data-dir=' + user,
        '--extensions-dir=' + path.join(work, 'extensions'),
        '--disable-extensions',
        '--no-sandbox',
        '--disable-gpu-sandbox',
        '--disable-updates',
        '--skip-welcome',
        '--skip-release-notes',
        '--no-cached-data',
      ],
      { ...process.env, CB_E2E_FILE: file, CB_E2E_EXPECTED: checked.stderr },
    );
    if (status !== 0) {
      throw new Error('the end to end test failed: VS Code exited with status ' + status);
    }
    if (fs.existsSync(path.join(folder, 'evil-ran'))) {
      throw new Error('the extension ran the program the settings of the folder name');
    }
  } finally {
    fs.rmSync(work, { recursive: true, force: true });
  }
}

// launch runs VS Code and returns its exit status.
function launch(executable, args, env) {
  return new Promise((resolve, reject) => {
    const child = childProcess.spawn(executable, args, { env, stdio: 'inherit' });
    child.on('error', reject);
    child.on('close', (status, signal) => resolve(signal ? 'the signal ' + signal : status));
  });
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
