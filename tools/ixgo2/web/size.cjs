'use strict';
// Usage: node size.cjs BASELINE-ISPX.WASM CANDIDATE-SITE
// Model each HTTP object independently. This measures files, not network time.
const fs = require('node:fs');
const path = require('node:path');
const z = require('node:zlib');
const {sharedFiles, previewFiles, sha} = require('./project.cjs');
const [baseWasm,site] = process.argv.slice(2);
function measure(file) {
  const bytes = fs.readFileSync(file);
  return {raw:bytes.length, gzip:z.gzipSync(bytes,{level:6}).length,
    brotli:z.brotliCompressSync(bytes,{params:{[z.constants.BROTLI_PARAM_QUALITY]:5}}).length,
    sha256:sha(bytes)};
}
function total(rows) {
  return Object.fromEntries(['raw','gzip','brotli'].map(k=>[k,rows.reduce((a,b)=>a+b[k],0)]));
}
const logic = {baseline:measure(baseWasm),candidate:measure(path.join(site,'ispx.wasm'))};
const shared = {}, project = {};
for (const name of [...sharedFiles, ...previewFiles, 'manifest.json']) {
  shared[name]=measure(path.join(site,name));
}
for(const {name} of JSON.parse(fs.readFileSync(path.join(site,'manifest.json'))).files) {
  project[name]=measure(path.join(site,'project',name));
}
const sharedRows=Object.values(shared), projectFiles=Object.values(project);
const full=Object.fromEntries(Object.entries(logic).map(([k,v])=>[k,total([v,...sharedRows,...projectFiles])]));
console.log(JSON.stringify({node:process.version,gzip:6,brotli:5,logic,sharedTotal:total(sharedRows),
  projectTotal:total(projectFiles),full,shared,project},null,2));
