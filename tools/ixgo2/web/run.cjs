'use strict';
// node run.cjs SITE-DIRECTORY [SECONDS] [sand|stress|start|idle|drag] [PROJECT-DIRECTORY]
const vm = require('node:vm');
const path = require('node:path');
const assert = require('node:assert/strict');
const {loadRunner, observeBuild, fail} = require('./headless.cjs');
const {readProject, scanProject, sha, entryHashes} = require('./project.cjs');
const base = path.resolve(process.argv[2]);
const seconds = Number(process.argv[3] || 2);
const mode = process.argv[4] || 'start';
const duel = ['idle','drag'].includes(mode);
const sand = ['sand','stress'].includes(mode);
const stress = mode === 'stress';
assert((duel || sand || mode === 'start') && seconds > 0 && Number.isFinite(seconds));
let border = 0, firstBorder = 0, sampleOrigin = 0, sent = 0;
const frameLog = [], samples = [], costs = [];
const log = console.error;
const {ctx, read, getLogic, uploaded, loads, instances, memories, checkReuse} = loadRunner(base, {verbose:true, trackMemory:duel});
vm.runInContext(read('builder.js').toString(), ctx, {filename:'builder.js'});
const manifest = JSON.parse(read('manifest.json'));
const wasmHash = sha(read('ispx.wasm'));
const project = process.argv[5] && path.resolve(process.argv[5]);
if (project) {
  manifest.name = path.basename(project);
  manifest.files = scanProject(project);
}
const files = readProject(project || path.join(base,'project'), manifest.files);
let driving = false;
const pointer = {x:0, y:0, down:false, moves:0, presses:0};
// Clone positions and palette indices come from Sand’s button.spx.
const selected = [7, 5, 8, 9, 4, 7, 5, 8];
const colors = new Set();
if (stress || duel) {
  const bindings = ctx.GdspxFuncs;
  // Substitute only the three mouse lanes on the real per-frame snapshot.
  const original = bindings.arrayOutputs.gdspx_input_write_snapshot;
  bindings.arrayOutputs.gdspx_input_write_snapshot = function() {
    const output = original();
    if (driving && output) {
      const sample = new Float32Array(output.data.buffer, output.data.byteOffset, 3);
      sample[0] = pointer.x;
      sample[1] = pointer.y;
      sample[2] = pointer.down ? 1 : 0;
    }
    return output;
  };
  // Sand ends a frame by tracing the border. Keep state across batches.
  const suffix = [1,2,1,1,1,1,3], x = [-200,0,200,200,-200,-200,0], y = [-100,0,-100,140,140,-100,0];
  const batch = bindings.prototype.gdspx_pen_batch_update_commands;
  bindings.prototype.gdspx_pen_batch_update_commands = function(buffer) {
    // Observe SPX's pass-through PenBatchColor commands in the real pen buffer.
    const f = new Float32Array(buffer.data.buffer, buffer.data.byteOffset, buffer.count);
    for (let i = 1; i < f.length; i += 8) {
      if (duel) {
        sent++;
        const op=f[i];
        if (op === suffix[border] && (op !== 1 || (x[border]===f[i+3] && y[border]===f[i+4]))) {
          if (++border === suffix.length) {
            border=0;
            const time = performance.now();
            if (!firstBorder) {firstBorder=time; log('first completed border',time);}
            frameLog.push(time);
          }
        } else border=0;
      }
      if (f[i] !== 4) continue;
      const code = (Math.round(255*f[i+3])<<16)|(Math.round(255*f[i+4])<<8)|Math.round(255*f[i+5]);
      if (!colors.has(code)) {colors.add(code);log('pen rgb',code.toString(16));}
    }
    return batch.call(this,buffer);
  };
}
function movePointer(milliseconds, dispatch) {
  const t = milliseconds / 1000;
  const index = Math.floor(t / 3.8);
  const tool = selected[index % selected.length];
  const phase = t % 3.8;
  const prev = pointer.down;
  if (phase < 0.55) {
    pointer.x = -183 + tool*28;
    pointer.y = -115;
    pointer.down = phase >= 0.12 && phase < 0.31;
  } else {
    pointer.x = Math.round(165 * Math.sin(2.9*t));
    pointer.y = Math.round(75 + 42 * Math.sin(5.7*t));
    pointer.down = phase >= 0.65 && phase < 3.50;
    if (pointer.down) pointer.moves++;
  }
  if (pointer.down !== prev) {
    dispatch(pointer.down ? 'OnMousePressed' : 'OnMouseReleased', {low:1,high:0});
    if (pointer.down) pointer.presses++;
  }
}

let exitCode;
const driver = ctx.connectBuilder(ctx,manifest,files,{
  waitForSand: sand, fail, getLogic,
  onExit: code => {
    // A startup check can finish before the first frame after warm-up.
    if (mode !== 'start' || code !== 0) fail('unexpected game exit: ' + code);
    exitCode = code;
  },
  input: (elapsed, dispatch) => {if (driving) movePointer(duel ? performance.now()-sampleOrigin : elapsed,dispatch);},
  onFrame: elapsed => {
    if (duel && !sampleOrigin) return;
    if (duel) samples.push(performance.now());
    costs.push(elapsed);
  },
  onReady: () => log('Measurement clock ready')
});
function until(test, label, timeout = 30000) {
  const started = performance.now();
  return new Promise((resolve,reject) => {
    const check = () => {
      if (test()) resolve();
      else if (performance.now()-started > timeout) reject(Error('timeout waiting for ' + label + ': ' + JSON.stringify(driver.all)));
      else setTimeout(check, 20);
    };
    check();
  });
}
function perSecond(seconds) {
  const buckets = Array.from({length: Math.floor(seconds)}, (_, i) => ({second:i+1, updates:0, ticks:0, draws:0}));
  for (const [key, entries] of Object.entries(driver.samples)) {
    for (const time of entries) {
      const bucket = buckets[Math.floor((time-driver.started)/1000)];
      if (bucket) bucket[key]++;
    }
  }
  return buckets;
}
function callbackStats() {
  const sorted = costs.toSorted((a,b) => a-b);
  return {mean:costs.length ? costs.reduce((a,b) => a+b, 0) / costs.length : null,
    p95:sorted[Math.ceil(.95 * costs.length)-1] ?? null, max:sorted.at(-1) ?? null};
}

async function compareGame(initMs, start) {
  const warm=driver.started;
  await until(() => firstBorder, 'first complete Sand border');
  log('ready', true, 'updates', driver.all.updates, 'commands', sent);
  const before=process.cpuUsage(), mem=process.memoryUsage(), cmd=sent;
  sampleOrigin=performance.now();
  driving=mode==='drag';
  await until(()=>performance.now()-sampleOrigin>=seconds*1000,'samples',seconds*1000+45000);
  const elapsed=(performance.now()-sampleOrigin)/1000, cpu=process.cpuUsage(before);
  driving=false;
  const stage=frameLog.filter(t=>t>sampleOrigin);
  const summarize = ts => {
    const gaps = ts.slice(1).map((v,i) => v - ts[i]).sort((a,b) => a-b);
    const percentile = n => gaps[Math.ceil(n * gaps.length)-1] ?? null;
    return {count:ts.length, hz:ts.length/elapsed, median:percentile(.5), p95:percentile(.95), max:gaps.at(-1) ?? null};
  };
  const result={runtime:driver.marker,wasmHash,scenario:mode,maxFPS:JSON.parse(new TextDecoder().decode(files['assets/index.json'].content)).maxFPS,files:Object.keys(files).length,
    ...entryHashes(files),
    initEngineMs:initMs, initGameToFirstUpdateMs:warm-start, firstBorderMs:firstBorder-start,
    waitedMs:sampleOrigin-warm,ready:true, elapsed, engine:summarize(samples),frames:summarize(stage),
    callback:callbackStats(),
    pointer,penCommands:sent-cmd,colors:[...colors],processCpu:cpu,cpuMsPerSecond:(cpu.user+cpu.system)/1000/elapsed,
    memStart:mem,memEnd:process.memoryUsage(),maxRSSKiB:process.resourceUsage().maxRSS,
    linearMemory:memories.logic.buffer.byteLength,history:driver.history,frameOffsets:stage.map(t=>+(t-sampleOrigin).toFixed(2))};
  assert(result.frames.count && result.engine.count);
  log('frames', result.frames);
  return result;
}

async function observeGame(initMs) {
  await until(() => exitCode === 0 || performance.now() >= driver.started + seconds*1000, 'measurement', (seconds+10)*1000);
  const measured = driver.stats(Infinity), latestWindow = driver.stats();
  const callback = callbackStats();
  const result = {mode:'builder-headless', scenario:mode, project:manifest.name, runtime:driver.marker, wasmHash, initMs,
    files:manifest.files.length, exitCode, measuredSeconds: measured.seconds, measured, latestWindow,
    perSecond: perSecond(measured.seconds),
    callbackMeanMs:callback.mean, callbackP95Ms:callback.p95,
    pointer: stress ? pointer : undefined,
    penRGB: stress ? [...colors].map(c=>'#'+c.toString(16).padStart(6,'0')) : undefined};
  log('First run', measured);
  assert(exitCode === 0 || measured.updates.count > 0, 'no updates after warm-up');
  if (sand) assert(measured.ticks.count && measured.draws.count);
  return result;
}

async function main() {
  // Count matching pen commands for both runtimes without VM notifications.
  if (duel) ctx.ixgo2Method = undefined;
  const init = performance.now();
  await driver.init();
  const initMs = performance.now() - init;
  const firstInstance = driver.instance;
  const observer = observeBuild(ctx, files);
  driving = stress;
  const start = performance.now();
  await driver.start();
  assert.equal(driver.marker, 'builder-bytecode', 'expected ixgo2 Web host');
  await until(() => exitCode === 0 || driver.started, sand ? 'Sand method completion markers' : 'engine update');
  const result = duel ? await compareGame(initMs, start) : await observeGame(initMs);
  driving = false;
  await driver.stop();
  log('Stopped');
  observer.verify(1);
  assert.deepEqual(uploaded, [Object.keys(files)]);
  if (stress) assert(pointer.presses >= 2 && pointer.moves > 0, 'no mouse activity');
  if ((stress && seconds >= 10) || (mode === 'drag' && seconds >= 12)) {
    assert(pointer.moves > 0 && pointer.presses > 0);
    assert([0xffff80,0x0000ff,0xc0c0c0].every(c => colors.has(c)), 'missing Sand palette evidence');
  }
  assert.equal(driver.instance,firstInstance);
  checkReuse();
  if (!duel) Object.assign(result,{sameInstance:true, downloads:loads.logic, logicInstantiations:instances.logic, history:driver.history});
  process.stdout.write(JSON.stringify(result)+'\n', () => process.exit(0));
}
setTimeout(() => fail('timeout waiting for Builder lifecycle'), (seconds+100)*1000);
main().catch(fail);
