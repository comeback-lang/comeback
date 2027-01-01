// A stand in for the part of the VS Code API that the extension uses. What it is asked to
// show is kept, for the tests to look at.

'use strict';

// standIn returns the API with these settings of the user, and of the folder if any.
function standIn(user, folder) {
  const vs = {
    told: [],
    written: [],
    opened: [],
    ran: [],
    answer: undefined, // the button that is pressed on each notification
    typed: undefined, // what is given in an input box
    settings: { ...user },
    ViewColumn: { Beside: -2 },
    CodeActionKind: { QuickFix: 'quickfix' },
    CodeAction: class {
      constructor(title, kind) {
        this.title = title;
        this.kind = kind;
      }
    },
    DebugAdapterExecutable: class {
      constructor(command, args, options) {
        Object.assign(this, { command, args, options });
      }
    },
    Uri: { from: (parts) => ({ ...parts, toString: () => parts.scheme + ':' + parts.path }) },
  };
  const shows = (level) => (text, ...buttons) => {
    vs.told.push({ level, text, buttons });
    return Promise.resolve(vs.answer);
  };
  const writes = (level) => (text) => vs.written.push({ level, text });
  vs.window = {
    createOutputChannel: () => ({ error: writes('error'), warn: writes('warning'), info: writes('info'), show: () => vs.ran.push('show output'), dispose: () => vs.ran.push('dispose output') }),
    showErrorMessage: shows('error'),
    showWarningMessage: shows('warning'),
    showInputBox: (asked) => Promise.resolve(typeof vs.typed === 'function' ? vs.typed(asked) : vs.typed),
    showTextDocument: (document, how) => vs.opened.push({ document, how }),
  };
  vs.commands = { executeCommand: (...all) => vs.ran.push(all.join(' ')) };
  vs.debug = { startDebugging: (given, configuration) => Promise.resolve(vs.ran.push({ folder: given, configuration })) };
  vs.workspace = {
    getWorkspaceFolder: (uri) => vs.folders && vs.folders.find((f) => uri.fsPath.startsWith(f + '/')),
    openTextDocument: (uri) => Promise.resolve({ uri }),
    getConfiguration: () => ({
      get: (key) => vs.settings[key],
      inspect: (key) => ({ defaultValue: 'cb', globalValue: vs.settings[key], workspaceValue: folder && folder[key] }),
    }),
  };
  return vs;
}

module.exports = { standIn };
