'use strict';
// Stage an existing Builder Wasm with its source or bytecode project.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const {runnerFiles, engineFiles, previewFiles, sha, scanProject} = require('./project.cjs');
const args = process.argv.slice(2);
assert(args.length === 3, 'Usage: SPX_ROOT=/path/to/spx node prepare.cjs ispx.wasm project new-site-directory');
const [logic, source, site] = args.map(item => path.resolve(item));
const spxRoot = path.resolve(process.env.SPX_ROOT || '.');
const runner = path.join(spxRoot, 'cmd/ispx/web');
const version = JSON.parse(fs.readFileSync(path.join(spxRoot, 'internal/release/runtime.lock.json'))).runtime_version;
const bin = process.env.SPX_BIN || path.join(spxRoot, '.spx', 'bin');
const runtime = process.env.IXGO2_WEB_RUNTIME || path.join(bin, 'gdspxrt' + version + '_webnormal');
const execFile = [process.env.WASM_EXEC, path.join(path.dirname(logic), 'wasm_exec.js'),
  path.join(path.dirname(logic), 'go.wasm.exec.js'),
  path.join(path.dirname(logic), 'ispx', 'go.wasm.exec.js'), process.env.GOROOT && path.join(process.env.GOROOT, 'lib/wasm/wasm_exec.js')]
  .find(p => p && fs.existsSync(p));
assert(execFile, 'set WASM_EXEC to the wasm_exec.js used to build ispx.wasm');
const empty = args[1] === '-';
const entries = empty ? [] : scanProject(source);
assert(!site.startsWith(source + path.sep) && site !== source, 'site must be outside the project');
assert(!fs.existsSync(site) || (!fs.lstatSync(site).isSymbolicLink() && fs.readdirSync(site).length === 0), 'site directory must be empty');
fs.mkdirSync(site, {recursive: true});
function copy(src, name) {
  const out = path.join(site, name);
  fs.mkdirSync(path.dirname(out), {recursive: true});
  fs.copyFileSync(src, out, fs.constants.COPYFILE_EXCL);
}
for (const name of runnerFiles) copy(path.join(runner, name), name);
for (const name of engineFiles) copy(path.join(runtime, name), name);
for (const name of previewFiles) copy(path.join(__dirname, name), name);
copy(execFile, 'go.wasm.exec.js');
copy(logic, 'ispx.wasm');
const manifest = {
  name: empty ? '' : path.basename(source),
  runtimeVersion: version,
  wasmSHA256: sha(fs.readFileSync(logic)),
  files: entries
};
for (const {name} of entries) copy(path.join(source, name), 'project/' + name);
fs.writeFileSync(path.join(site, 'manifest.json'), JSON.stringify(manifest, null, 2) + '\n');
console.log(site, manifest.name, manifest.files.length + ' files', manifest.wasmSHA256);
