// Reading the files that cb reported on, to find the places of its diagnostics. A file is
// read the way cb reads a source: only a regular file, or a link to one, of at most
// 64 MiB, so that a folder from anyone cannot make the extension wait on a named pipe or
// read a device without end.

'use strict';

const fs = require('node:fs');
const { FileText } = require('./positions');

// The largest file cb reads as a source (MaxSource in internal/host).
const maxSource = 64 * 1024 * 1024;

// readSource reads a file. It settles with the file as a FileText and the time it was
// last changed, or with null when the file is not there, is not a regular file, is too
// large, or cannot be read. The file is opened without waiting, so that opening a named
// pipe does not block; what was opened is checked, not the name, so that the file cannot
// be swapped between the check and the read.
async function readSource(file, options) {
  const opts = options || {};
  const open = opts.open || fs.promises.open;
  const limit = opts.limit || maxSource;
  let handle;
  try {
    handle = await open(file, fs.constants.O_RDONLY | (fs.constants.O_NONBLOCK || 0));
  } catch {
    return null;
  }
  try {
    const stat = await handle.stat();
    if (!stat.isFile() || stat.size > limit) {
      return null;
    }
    // The file may grow while it is read: no more than one byte past the limit is read,
    // which is enough to tell it is too large.
    const chunks = [];
    let total = 0;
    for (;;) {
      const room = limit + 1 - total;
      const buffer = Buffer.alloc(Math.min(Math.max(stat.size - total + 1, 64 * 1024), room));
      const { bytesRead } = await handle.read(buffer, 0, buffer.length, null);
      if (bytesRead === 0) {
        break;
      }
      chunks.push(buffer.subarray(0, bytesRead));
      total += bytesRead;
      if (total > limit) {
        return null;
      }
    }
    return { text: new FileText(Buffer.concat(chunks, total)), mtimeMs: stat.mtimeMs };
  } catch {
    return null;
  } finally {
    await handle.close().catch(() => {});
  }
}

// readSources reads every file of a list, at most a few at once. It settles with a map
// from each path to what readSource gave.
async function readSources(paths, options) {
  const read = new Map();
  const queue = [...paths];
  const worker = async () => {
    while (queue.length > 0) {
      const file = queue.shift();
      read.set(file, await readSource(file, options));
    }
  };
  await Promise.all(Array.from({ length: Math.min(8, queue.length) }, worker));
  return read;
}

module.exports = { readSource, readSources, maxSource };
