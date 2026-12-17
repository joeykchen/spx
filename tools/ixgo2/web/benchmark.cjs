'use strict';
// Common controller and child-process setup for the two Sand benchmarks.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {createHash} = require('node:crypto');
const {spawnSync} = require('node:child_process');
const {loadRunner, observeBuild, fail} = require('./headless.cjs');
const {readProject, sharedFiles, sha, isBuildInput} = require('./project.cjs');

const runtimes = ['baseline', 'candidate'];

function compareSamples(samples, detailed = false) {
  function describe(values) {
    values.sort((a,b) => a-b);
    const n = values.length;
    assert(n > 0 && values.every(Number.isFinite));
    const stats = {median:(values[Math.floor((n-1)/2)] + values[Math.floor(n/2)]) / 2,
      mean:values.reduce((a,b) => a+b,0) / n, min:values[0], max:values[n-1]};
    return detailed ? {...stats, n, p95:values[Math.ceil(n*.95)-1]} : stats;
  }
  return (extract, timing = true) => {
    const [baseline, candidate] = runtimes.map(key => describe(samples.filter(s => s.runtime === key).flatMap(extract)));
    return {baseline, candidate,
      medianSpeedup:timing && candidate.median ? baseline.median / candidate.median : undefined,
      medianReductionPct:baseline.median ? 100*(1 - candidate.median / baseline.median) : null};
  };
}

function runPairs(script, pairs, report) {
  const [baseDir, candidateDir, source, flag] = process.argv.slice(2);
  assert(baseDir && candidateDir && source && Number.isSafeInteger(pairs) && pairs > 0, 'expected OLD-SITE NEW-SITE SAND-DIRECTORY and positive pair count');
  const sites = {baseline:path.resolve(baseDir), candidate:path.resolve(candidateDir)};
  const read = (key, name) => fs.readFileSync(path.join(sites[key], name));
  const shared = {}, wasm = {};
  for (const name of sharedFiles) {
    shared[name] = sha(read('baseline', name));
    assert.equal(shared[name], sha(read('candidate', name)), 'mismatched dependency: ' + name);
  }
  for (const key of runtimes) {
    const bytes = read(key, 'ispx.wasm');
    wasm[key] = {sha256:sha(bytes), bytes:bytes.length};
  }
  assert.notEqual(wasm.baseline.sha256, wasm.candidate.sha256, 'identical ispx.wasm binaries');

  let project;
  const samples = [];
  for (let pair = 1; pair <= pairs; pair++) {
    for (const key of (pair % 2 ? runtimes : runtimes.toReversed())) {
      const child = spawnSync(process.execPath, [script, '--child', key, sites[key], path.resolve(source), flag || ''],
        {encoding:'utf8', timeout:180000, maxBuffer:8*1024*1024, killSignal:'SIGKILL'});
      if (child.error) throw child.error;
      if (child.status !== 0) throw Error(key + ' pair ' + pair + ' failed\n' + child.stderr + child.stdout);
      const {project:input, ...data} = JSON.parse(child.stdout);
      project ??= input;
      assert.deepEqual(input, project, 'project or timestamps changed during benchmark');
      assert.equal(sha(read(key, 'ispx.wasm')), wasm[key].sha256, 'Wasm changed mid-run');
      const row = {pair, runtime:key, ...data};
      samples.push(row);
      report(row);
    }
  }
  return {node:process.version, v8:process.versions.v8, os:os.platform(), arch:os.arch(),
    cpu:os.cpus()[0]?.model, pairs, order:'AB / BA', headless:true, freshProcessPerSample:true,
    shared, wasm, project, samples};
}

function loadSand(source) {
  const files = readProject(source);
  const names = Object.keys(files);
  assert.equal(names.length, 46, 'expected the original 46-file Sand project');
  assert(files['splash.spx'] && files['assets/index.json']);
  const digest = createHash('sha256');
  for (const [name, {content, lastModified}] of Object.entries(files)) {
    digest.update(JSON.stringify([name, lastModified, content.byteLength])).update(new Uint8Array(content));
  }
  const project = {files:names.length, buildInputs:names.filter(isBuildInput).length, projectAndMtimesSHA256:digest.digest('hex'),
    mainSHA256:sha(files['main.spx'].content), originalOnly:true, modifiedDeltaMs:0};
  return {files, project};
}

// Hashes, byte comparisons and instance checks stay outside measured intervals.
async function runChild(measure, memorySnapshot) {
  const [, , , , base, source] = process.argv;
  const {files, project} = loadSand(source);
  const runner = loadRunner(base, {trackMemory:!!memorySnapshot});
  const {ctx, getLogic, uploaded, checkReuse} = runner;
  ctx.onGameError(fail);
  ctx.onEngineCrash(fail);
  const urls = {'engine.wasm':'engine.wasm', 'engine.zip':'engine.zip', 'ispx.wasm':'ispx.wasm'};
  const beforeEngine = memorySnapshot?.(runner.memories);
  const start = performance.now();
  await ctx.initEngine(urls, {logLevel:1});
  const initEngineMs = performance.now() - start;
  const engine = ctx.Module, logic = getLogic();
  assert(engine && logic);
  const marker = ctx.ixgo2Runtime ?? null;
  assert.equal(marker, 'builder-bytecode', 'unexpected runtime');

  const observer = observeBuild(ctx, files);
  async function build() {
    const before = performance.now();
    await ctx.initGame(files);
    return {before, initGameMs:performance.now() - before, ispxBuildMs:observer.elapsed};
  }
  function verify(expectedCalls) {
    assert.equal(ctx.Module, engine);
    assert.equal(getLogic(), logic);
    observer.verify(expectedCalls);
    assert.equal(uploaded.length, expectedCalls);
    assert.deepEqual(uploaded.at(-1), expectedCalls === 1 ? Object.keys(files) : []);
    return uploaded.at(-1).length;
  }
  const data = await measure({runner, initEngineMs, beforeEngine, build, verify});
  const current = sha(files['main.spx'].content);
  assert.equal(current, project.mainSHA256);
  if (data.unchanged) project.secondMainSHA256 = current;
  checkReuse();
  process.stdout.write(JSON.stringify({project, marker, ...data}) + '\n', () => process.exit(0));
}

module.exports = {compareSamples, runPairs, runChild, fail};
