// Runs a WebAssembly module for WASI preview 1 under Node's own WASI, as `just wasi`
// does for every run case. The module gets its name as its only argument, an empty
// environment and no directories; its standard output and standard error are those of
// this process, and so is its exit status. A trap, which a program of comeback meets
// only when its stack runs out, is reported on standard error with the status 3.
//
// Usage: node --no-warnings --no-turbo-fast-api-calls run.mjs module.wasm
//
// The second flag is for Node 22, whose WASI can crash a module that has grown its
// memory; see wasiTools in wasi_test.go.

import { readFileSync } from "node:fs";
import { basename } from "node:path";
import { WASI } from "node:wasi";

const path = process.argv[2];
const wasi = new WASI({ version: "preview1", args: [basename(path)], env: {}, returnOnExit: true });
try {
  const module = await WebAssembly.compile(readFileSync(path));
  const instance = await WebAssembly.instantiate(module, wasi.getImportObject());
  process.exitCode = wasi.start(instance);
} catch (error) {
  process.stderr.write("trap: " + String(error && error.message ? error.message : error) + "\n");
  process.exitCode = 3;
}
