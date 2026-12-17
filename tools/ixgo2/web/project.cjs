'use strict';
// Shared file lists keep site preparation, benchmarking and size estimates in sync.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const {createHash} = require('node:crypto');
const {isSourceInput} = require('./builder.js');
const isBuildInput = name => name === 'program.ixb' || isSourceInput(name);

const runnerFiles = ['runner.html', 'game.js', 'capture.js', 'input-session.js', 'worker.message.manager.js'];
const engineFiles = ['engine.js', 'engine.wasm', 'engine.zip', 'engine.audio.worklet.js', 'engine.audio.position.worklet.js'];
const previewFiles = ['index.html', 'instance.js', 'preview.js', 'builder.js'];
const sharedFiles = [...runnerFiles, 'go.wasm.exec.js', ...engineFiles];
const sha = bytes => createHash('sha256').update(bytes instanceof ArrayBuffer ? new Uint8Array(bytes) : bytes).digest('hex');

function entryHashes(files) {
  const hashes = {};
  if (files['main.spx']) hashes.mainSHA = sha(files['main.spx'].content);
  if (files['program.ixb']) hashes.bytecodeSHA = sha(files['program.ixb'].content);
  return hashes;
}

function scanProject(root) {
  const entries = [];
  function visit(prefix) {
    const children = fs.readdirSync(path.join(root, prefix), {withFileTypes:true});
    for (const entry of children.sort((a,b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0)) {
      if (entry.isSymbolicLink() || entry.name.startsWith('.')) continue;
      if (!prefix && entry.name !== 'assets' && !isBuildInput(entry.name)) continue;
      const name = prefix + entry.name;
      if (entry.isDirectory()) visit(name + '/');
      else if (entry.isFile()) entries.push({name, lastModified:Math.floor(fs.statSync(path.join(root,name)).mtimeMs)});
    }
  }
  visit('');
  assert(entries.some(({name}) => name === 'main.spx' || name === 'program.ixb'), 'missing main.spx or program.ixb');
  return entries;
}

function readProject(root, entries = scanProject(root)) {
  const files = Object.create(null);
  for (const {name, lastModified} of entries) {
    assert(!path.isAbsolute(name) && !name.split(/[\\/]/).includes('..'), 'invalid project path');
    const content = new Uint8Array(fs.readFileSync(path.join(root, name))).buffer;
    files[name] = {content, lastModified};
  }
  assert(files['main.spx'] || files['program.ixb'], 'supply a project directory after the test mode');
  return files;
}

module.exports = {isBuildInput, runnerFiles, engineFiles, previewFiles, sharedFiles, sha, entryHashes, scanProject, readProject};
