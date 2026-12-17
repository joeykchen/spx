'use strict';
// node wide.cjs OLD-SITE NEW-SITE SAND-DIRECTORY (--smoke | --pairs N)
const assert = require('node:assert/strict');
const {compareSamples, runPairs, runChild, fail} = require('./benchmark.cjs');

function summarize(samples) {
  const compare = compareSamples(samples, true);
  const timing = {initEngineMs:compare(s => s.initEngineMs)};
  for (const phase of ['first', 'unchanged']) {
    const rows = s => s.stages.filter(row => row.phase === phase);
    timing[phase] = {};
    for (const field of ['initGameMs', 'ispxBuildMs']) {
      timing[phase][field] = compare(s => rows(s).map(row => row[field]));
      if (phase === 'unchanged') {
        timing[phase]['total' + field[0].toUpperCase() + field.slice(1)] =
          compare(s => rows(s).reduce((sum, row) => sum + row[field], 0));
      }
    }
  }
  const memory = {};
  for (const phase of ['beforeEngine', 'engine', 'first', 'unchanged']) {
    memory[phase] = {};
    for (const field of ['logicMiB', 'engineMiB', 'rssMiB', 'peakRssMiB']) {
      memory[phase][field] = compare(s => s.stages.findLast(row => row.phase === phase).memory[field], false);
    }
  }
  return {timing, memoryAtEndOfPhase:memory};
}

function main() {
  assert(smoke || process.argv[5] === '--pairs', 'expected --smoke or --pairs N');
  const result = runPairs(__filename, smoke ? 1 : Number(process.argv[6]), row => {
    console.error('pair', row.pair, row.runtime, 'OK', row.initGameCalls, 'unchanged builds, instances', row.instances);
  });
  console.log(JSON.stringify({...result, mode:smoke ? 'smoke' : 'rebuild', gameStarted:false, roundsPerPhase:smoke ? 1 : 10,
    notes:['Each child initializes the engine once, builds once, and repeats initGame with unchanged input.',
      'No forced GC. MiB = 2^20 bytes. Linear memory measures Wasm capacity. RSS covers the entire Node process.',
      'peakRssMiB is the process high-water mark since launch at that stage.',
      'Unchanged distributions pool individual calls. Their totals and other distributions use one value per process.'],
    summary:smoke ? undefined : summarize(result.samples)}, null, 2));
}

function memorySnapshot(memories) {
  const MiB = 1024*1024;
  const row = {logicMiB:(memories.logic?.buffer.byteLength || 0)/MiB,
    engineMiB:(memories.engine?.buffer.byteLength || 0)/MiB,
    rssMiB:process.memoryUsage.rss()/MiB, peakRssMiB:process.resourceUsage().maxRSS/1024};
  assert(Number.isFinite(row.rssMiB) && row.rssMiB > 0 && row.peakRssMiB > 0);
  if (memories.logic) assert(row.logicMiB > 0 && row.engineMiB > 0);
  return row;
}

const smoke = process.argv.includes('--smoke');
async function sample({runner:{instances, loads, memories}, initEngineMs, beforeEngine, build, verify}) {
  const rounds = smoke ? 1 : 10;
  const memory = () => smoke ? undefined : memorySnapshot(memories);
  const stages = [{phase:'beforeEngine', memory:beforeEngine}, {phase:'engine', memory:memory()}];
  for (let i = 0; i <= rounds; i++) {
    const {initGameMs, ispxBuildMs} = await build();
    const timing = smoke ? {} : {initGameMs, ispxBuildMs};
    stages.push({phase:i ? 'unchanged' : 'first', round:i || undefined, ...timing, memory:memory(), uploadedFiles:verify(i+1)});
    await new Promise(resolve => setImmediate(resolve));
  }
  return {initEngineMs:smoke ? undefined : initEngineMs, initGameCalls:rounds+1, instances,
    logicFetches:loads.logic, engineFetches:loads.engine, stages};
}

if (process.argv[2] === '--child') runChild(sample, smoke ? undefined : memorySnapshot).catch(fail);
else main();
