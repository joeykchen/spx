'use strict';
// node compare.cjs OLD-SITE NEW-SITE ORIGINAL-SAND-DIRECTORY [pairs=6]
const assert = require('node:assert/strict');
const {compareSamples, runPairs, runChild, fail} = require('./benchmark.cjs');

function main() {
  const result = runPairs(__filename, Number(process.argv[5] || 6), row => {
    console.error('pair', row.pair, row.runtime, 'first initGame', row.first.initGameMs.toFixed(1), 'ms',
      'ispx_build', row.first.ispxBuildMs.toFixed(1), 'ms', 'unchanged initGame', row.unchanged.initGameMs.toFixed(1), 'ms');
  });
  const compare = compareSamples(result.samples);
  const summary = {initEngineMs:compare(s => s.initEngineMs)};
  for (const phase of ['first', 'unchanged']) {
    summary[phase] = {};
    for (const field of ['initGameMs', 'ispxBuildMs', 'startGameMs', 'startToFirstUpdateMs',
          'initGameToFirstUpdateMs', 'stopGameMs']) {
      summary[phase][field] = compare(s => s[phase][field]);
    }
  }
  summary.enginePlusFirstGameToFirstUpdateMs = compare(s => s.initEngineMs + s.first.initGameToFirstUpdateMs);
  console.log(JSON.stringify({...result, summary}, null, 2));
}

async function sample({runner:{ctx}, initEngineMs, build, verify}) {
  const username = typeof ctx.xbuilder_set_username === 'function';
  let dispatch, pending;
  function bindFrameCounter() {
    const original = ctx.gdspx_dispatch;
    assert.equal(typeof original, 'function');
    if (original === dispatch) return;
    dispatch = ctx.gdspx_dispatch = function(event, ...params) {
      const result = original.call(this, event, ...params);
      if (pending && event === 'OnEngineUpdate') {
        pending.count++;
        if (pending.count === 1) pending.first = performance.now();
        if (pending.count === 3) pending.done();
      }
      return result;
    };
  }
  async function measure(round) {
    const {before, initGameMs, ispxBuildMs} = await build();
    if (username) ctx.xbuilder_set_username('sand-benchmark');
    const beforeStart = performance.now();
    await ctx.startGame();
    const startGameMs = performance.now() - beforeStart;
    bindFrameCounter();
    const checkpoint = {count:0};
    await new Promise(resolve => {
      checkpoint.done = resolve;
      pending = checkpoint;
    });
    pending = null;
    const beforeStop = performance.now();
    await ctx.stopGame();
    const stopGameMs = performance.now() - beforeStop;
    // Godot's queued scene notifications can outlive the stop promise.
    await new Promise(resolve => setTimeout(resolve, 120));
    return {initGameMs, ispxBuildMs, startGameMs, startToFirstUpdateMs:checkpoint.first - beforeStart,
      initGameToFirstUpdateMs:checkpoint.first - before, updates:checkpoint.count, uploadedFiles:verify(round), stopGameMs};
  }
  const first = await measure(1);
  const unchanged = await measure(2);
  return {username, initEngineMs, first, unchanged};
}

if (process.argv[2] === '--child') runChild(sample).catch(fail);
else main();
