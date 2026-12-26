'use strict';
// Trusted local sites only. This vm context supplies browser APIs, never HTTP.
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const assert = require('node:assert/strict');
const {isBuildInput} = require('./project.cjs');

const fail = error => {console.error('FAIL', error); process.exit(1);};
function checkLog(...items) {
  const line = items.map(String).join(' ');
  if (/(?:\[ERROR\]|ERROR:|panic:|fatal error:|[Cc]rash detected|^FAIL\b)/.test(line)) fail(line);
}

function loadRunner(base, {verbose = false, trackMemory = false} = {}) {
  const read = name => fs.readFileSync(path.join(base, path.basename(name)));
  const log = verbose ? console.error : checkLog;
  const loads = {logic:0, engine:0}, instances = {logic:0, engine:0};
  const memories = {};
  function track(result, imports, key) {
    instances[key]++;
    if (trackMemory) {
      const instance = result.instance || result;
      assert(instance instanceof WebAssembly.Instance);
      const isMemory = v => v instanceof WebAssembly.Memory;
      memories[key] = Object.values(instance.exports).find(isMemory) ||
        Object.values(imports).flatMap(group => Object.values(group)).find(isMemory);
      assert(memories[key], 'no exposed Wasm memory for ' + key);
    }
    return result;
  }
  process.on('uncaughtException', fail);
  process.on('unhandledRejection', fail);
  const element = {
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {}, style: {},
    parentElement: {style: {}, appendChild() {}, removeChild() {}},
    focus() {}, blur() {}, getBoundingClientRect() {return {left: 0, top: 0, width: 800, height: 600};},
    width: 800, height: 600, clientWidth: 800, clientHeight: 600,
    appendChild() {}, removeChild() {}, getContext() {return null;}, querySelector() {return null;}
  };
  const canvas = {...element, id: 'game-canvas'};
  const elements = {'game-canvas': canvas, 'editor-canvas': {...element}, 'tab-editor': {...element}, 'tab-loader': {...element}, 'tab-game': {...element}};
  const document = {
    currentScript: {src: 'http://localhost/engine.js'}, ...element,
    body: element, documentElement: element,
    querySelector() {return canvas;}, getElementById(id) {return elements[id] || null;},
    createElement() {return {...element};}, hasFocus() {return true;},
    getElementsByTagName() {return [canvas];}
  };
  // The SPX extension unconditionally sets an audio pan, even for a dummy
  // audio driver. Disable that one browser audio import for this process.
  const wasm = Object.create(WebAssembly);
  wasm.instantiate = (bytes, imports) => {
    if (imports.env?.spx_audio_sample_bus_set_pan) imports.env.spx_audio_sample_bus_set_pan = () => {};
    return WebAssembly.instantiate(bytes, imports).then(result => track(result, imports, 'engine'));
  };
  // A single 60 Hz clock with missed deadlines skipped. Sleeping an extra
  // 16 ms *after* each update would incorrectly add CPU cost to every period.
  const animationQueue = new Map();
  let nextAnimation = 0, refreshScheduled = false, lastSlot = 0;
  function requestAnimationFrame(fn) {
    const id = ++nextAnimation;
    animationQueue.set(id, fn);
    if (!refreshScheduled) {
      refreshScheduled = true;
      const now = performance.now();
      lastSlot = Math.max(lastSlot + 1, Math.floor(now * .06) + 1);
      const due = lastSlot / .06;
      setTimeout(() => {
        refreshScheduled = false;
        const group = [...animationQueue.values()];
        animationQueue.clear();
        const time = performance.now();
        group.forEach(callback => callback(time));
      }, Math.ceil(due - now));
    }
    return id;
  }
  function cancelAnimationFrame(id) {animationQueue.delete(id);}

  const ctx = vm.createContext({
    ...element, document, performance, crypto, WebAssembly: wasm,
    console: {...console, log, info:log, warn:log, error:verbose ? log : fail}, alert: fail, TextDecoder, TextEncoder,
    URL, URLSearchParams, clearTimeout, setTimeout, setInterval, clearInterval,
    navigator: {language: 'en', languages: ['en'], platform: 'Macintosh', userAgent: 'Node', getGamepads() {return [];}},
    location: new URL('http://localhost'), innerWidth: 800, innerHeight: 600,
    devicePixelRatio: 1, CustomEvent, Event, ArrayBuffer, Uint8Array, Uint32Array,
    Int32Array, Uint16Array, Float32Array, Blob, Response, HTMLCanvasElement: Object,
    requestAnimationFrame, cancelAnimationFrame, fetch: async name => {
      assert(['ispx.wasm','engine.wasm','engine.zip'].includes(name), 'unexpected fetch ' + name);
      if (name === 'ispx.wasm') loads.logic++;
      if (name === 'engine.wasm') loads.engine++;
      return new Response(read(name), {headers:{'Content-Type': name.endsWith('.wasm') ? 'application/wasm' : 'application/octet-stream'}});
    },
    queueMicrotask, structuredClone, MessageChannel
  });
  ctx.window = ctx.self = ctx;
  document.defaultView = ctx;
  ctx.parent = ctx;
  wasm.instantiateStreaming = function(source, imports) {
    return WebAssembly.instantiateStreaming(source, imports).then(result => track(result, imports, 'logic'));
  };
  const uploaded = [];
  const html = read('runner.html').toString('utf8');
  for (const tag of html.matchAll(/<script(?: src="([^"]+)")?>([\s\S]*?)<\/script>/g)) {
    const filename = tag[1] || 'runner.html';
    const source = tag[1] ? read(tag[1]).toString() : tag[2];
    if (filename === 'game.js') {
      // Keep the actual GameRunner unchanged and supply a headless constructor.
      const Engine = vm.runInContext('Engine',ctx);
      vm.runInContext('(function(Engine){' + source + '})',ctx,{filename})(function(options) {
        const e = new Engine({...options,persistentPaths:[]});
        const oldStart = e.start, oldUpload = e.updateAssetsData;
        e.start = function(options) {
          options.args.unshift('--headless', '--audio-driver', 'Dummy');
          return oldStart.call(this,options);
        };
        e.updateAssetsData = function(dir, files) {
          uploaded.push(Array.from(files, file => file.name));
          return oldUpload.call(this,dir,files);
        };
        return e;
      });
    } else vm.runInContext(source, ctx, {filename});
  }

  function checkReuse() {
    assert.deepEqual(loads, {logic:1, engine:1});
    assert.deepEqual(instances, {logic:1, engine:1});
  }
  vm.runInContext(read('instance.js').toString(), ctx, {filename:'instance.js'});
  return {ctx, read, getLogic:ctx.ixgo2LogicInstance, uploaded, instances, loads, memories, checkReuse};
}

// Capture the actual payload. Verify every submitted file outside the timer.
function observeBuild(ctx, files) {
  const inputs = Object.keys(files).filter(isBuildInput);
  const timestamps = Object.values(files).map(file => file.lastModified);
  const api = ctx.ispx_build;
  assert.equal(typeof api, 'function');
  let calls = 0, payload, elapsed;
  ctx.ispx_build = function(input) {
    const t = performance.now();
    const result = api.call(this, input);
    elapsed = performance.now() - t;
    calls++;
    payload = input;
    return result;
  };
  function verify(expectedCalls) {
    assert.equal(calls, expectedCalls);
    assert.deepEqual(Object.values(files).map(file => file.lastModified), timestamps);
    assert.equal(Object.keys(payload).length, inputs.length);
    for (const name of inputs) assert.deepEqual(Buffer.from(payload[name]), Buffer.from(files[name].content), name);
    payload = undefined;
  }
  return {verify, get elapsed() {return elapsed;}};
}

module.exports = {loadRunner, observeBuild, fail};
