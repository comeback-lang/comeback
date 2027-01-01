// The extension's own messages, held to the standard of the compiler's: each says what
// happened, why, and what to do. summary is the line of the notification; detail is the
// full text, for the output channel.

'use strict';

const issues = 'https://github.com/comeback-lang/comeback/issues';
const build = 'build cb with `just build` in a clone of comeback and put its directory `_OUT` on the PATH';

// problem returns the message for a cb that cannot be run, or that did not do what it
// should. what is the problem as program.resolve or runner.probe gives it.
function problem(what) {
  switch (what.kind) {
    case 'notOnPath': {
      const looked = what.looked && what.looked.length > 0 ? what.looked.join(', ') : 'none';
      const lines = [
        'cannot find the comeback compiler, so .cb files are not checked',
        'the setting comeback.cbPath is `' + what.path + '`, and no directory of the PATH holds a program by that name',
        'directories searched: ' + looked,
      ];
      if (what.skipped && what.skipped.length > 0) {
        lines.push(
          'directories not searched, being relative: ' + what.skipped.join(', '),
          'note: a relative directory of the PATH would be looked for in whatever folder is open, and a folder from anyone could put a program there',
        );
      }
      lines.push('help: set comeback.cbPath in your user settings to the absolute path of cb', 'help: or ' + build);
      return {
        summary: 'comeback: cannot find `' + what.path + '` on the PATH, so .cb files are not checked. Set comeback.cbPath in your user settings to the path of cb.',
        detail: lines.join('\n'),
      };
    }
    case 'missing': {
      const there = {
        none: 'there is nothing there',
        directory: 'it is a directory',
        notExecutable: 'it is a file that you may not run',
        notExe: 'on Windows the extension runs only an .exe or a .com file, since running any other file needs the shell',
      }[what.state || 'none'];
      const named = what.fromPath ? 'which was found on the PATH' : 'which comeback.cbPath names';
      return {
        summary: 'comeback: cannot run `' + what.path + '`, ' + named + ': ' + there + '. .cb files are not checked.',
        detail: [
          'cannot run the comeback compiler, so .cb files are not checked',
          (what.fromPath ? 'cb was found on the PATH at `' : 'the setting comeback.cbPath names `') + what.path + '`, and ' + there,
          what.state === 'notExecutable' ? 'help: make it a program you may run, as with `chmod +x`, or correct comeback.cbPath in your user settings' : 'help: correct comeback.cbPath in your user settings, or ' + build,
        ].join('\n'),
      };
    }
    case 'relative':
      return {
        summary: 'comeback: comeback.cbPath is the relative path `' + what.path + '`, which the extension does not run. Give the absolute path of cb.',
        detail: [
          'the setting comeback.cbPath is `' + what.path + '`, a relative path, and the extension does not run it',
          'a relative path would be looked for from whatever folder is open, and a folder from anyone could put a program there',
          'help: give the full path of cb, as /usr/local/bin/cb or C:\\tools\\cb.exe, or a name without a directory to look it up on the PATH',
        ].join('\n'),
      };
    case 'cannotRun': {
      const code = what.code || '';
      const why = {
        EACCES: 'help: check that you may run the file, as with `chmod +x`, and that its file system lets programs run',
        ENOEXEC: 'help: check that the file is cb, built for this system and this processor',
        ENOENT: 'note: the file is there, so it is most likely a script that names an interpreter that is not there\nhelp: give the path of cb itself',
      }[code];
      return {
        summary: 'comeback: the cb at `' + what.path + '` could not be started, so .cb files are not checked. The output channel comeback says why.',
        detail: [
          'the comeback compiler at `' + what.path + '` could not be started, so .cb files are not checked',
          'the system said: ' + what.reason,
          why || 'help: check that the file is cb, built for this machine, and that you may run it; or ' + build,
        ].join('\n'),
      };
    }
    case 'tooOld': {
      const found = what.version ? ' (' + what.version + ')' : '';
      return {
        summary: 'comeback: the cb at `' + what.path + '`' + found + ' is too old for this extension: it has no command `lsp`, so .cb files are not checked. Update cb.',
        detail: [
          'the cb at `' + what.path + '`' + found + ' has no command `lsp`, the language server that the extension runs, so .cb files are not checked',
          'cb lsp came in a later build of comeback 0.1.0 than this one',
          'help: update cb: ' + build + '; or set comeback.cbPath in your user settings to a newer cb',
        ].join('\n'),
      };
    }
    case 'noDebugger': {
      const found = what.version ? ' (' + what.version + ')' : '';
      return {
        summary: 'The cb at `' + what.path + '`' + found + ' is too old to debug a program: it has no command `cb debug --dap`. Update cb, or set comeback.cbPath in your user settings to a newer one.',
        detail: 'the cb at `' + what.path + '`' + found + ' has no command `cb debug --dap`, which the extension runs to debug a program',
      };
    }
    case 'abnormal': {
      const lines = firstLines(what.output, 10);
      return {
        summary: 'comeback: the language server of cb did not start: ' + what.how + '. This is a defect of cb; please report it.',
        detail: [
          'cb lsp, the language server, did not start, so .cb files are not checked: ' + what.how,
          'cb at `' + what.path + '`',
          lines === '' ? 'it wrote nothing' : 'it wrote:\n' + indent(lines),
          'this is a defect of cb: please report it at ' + issues,
          'help: to try again, run the command "comeback: Start the language server again"',
        ].join('\n'),
      };
    }
    case 'crashed':
      return {
        summary: 'comeback: the language server of cb ended by itself ' + what.times + ' times within ' + what.minutes + ' minutes, and is not started again. This is a defect of cb; please report it.',
        detail: [
          'cb lsp, the language server, ended by itself ' + what.times + ' times within ' + what.minutes + ' minutes, and is not started again, so .cb files are not checked',
          'cb at `' + what.path + '`',
          'what it wrote before it ended stands above',
          'this is a defect of cb, never of the program: please report it at ' + issues + ', with the files that were open if you can share them',
          'help: to start it again, run the command "comeback: Start the language server again"',
        ].join('\n'),
      };
    case 'ignoredSetting':
      return {
        summary: 'comeback: the settings of this folder set comeback.cbPath, and the extension ignores them. Only your user settings choose cb.',
        detail: [
          'the settings of this workspace or folder set comeback.cbPath, and the extension ignores that value',
          'only your user settings choose the program the extension runs, so that a folder from anyone cannot make it run another one',
          'help: set comeback.cbPath in your user settings instead',
        ].join('\n'),
      };
  }
  return { summary: 'comeback: ' + what.kind, detail: what.kind };
}

function firstLines(text, count) {
  const lines = (text || '').replace(/\s+$/, '').split('\n');
  const shown = lines.slice(0, count).join('\n');
  return lines.length > count ? shown + '\n...' : shown;
}

function indent(text) {
  return text
    .split('\n')
    .map((line) => '    ' + line)
    .join('\n');
}

module.exports = { problem };
