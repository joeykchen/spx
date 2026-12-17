'use strict';

// Shared driver for the unmodified cmd/ispx/web/runner.html. The host passes
// the same dictionary of project bytes and per-file timestamps as Builder.
(function(host) {
  const isScript = name => /\.(spx|xgo|gop|gox)$/.test(name);
  const isBuildInput = name => name === 'program.ixb' || isScript(name) || name.endsWith('.json');
  const measurements = new Map([
    ['tick_particles_1a092697', 'ticks'],
    ['render_entire_screen_ae2cb0a6', 'draws']
  ]);

  function connect(w, manifest, files, options = {}) {
    let inRun = false, started = 0, waitForSand = false;
    let samples, all, logic, engine, currentDispatch, run, requested;
    const history = [];
    const now = () => performance.now();
    files = {...files};
    w.ixgo2Watch = [...measurements.keys()];
    function reset() {
      samples = {updates: [], ticks: [], draws: []};
      all = {updates: 0, ticks: 0, draws: 0};
      started = 0;
    }
    reset();
    function mark(kind) {
      all[kind]++;
      const stamp = now();
      // Time to the first observed completion from initGame, including startup.
      if (run && run[kind + 'FirstMs'] == null) run[kind + 'FirstMs'] = stamp - requested;
      // Begin at the end of a warm-up frame so the first counted update
      // includes a complete step and draw whenever the game runs both.
      if (!started && kind === 'updates' && (!waitForSand || (all.ticks && all.draws))) {
        started = stamp;
        options.onReady?.();
      } else if (started && !w.document.hidden) {
        samples[kind].push(stamp);
        const entries = samples[kind];
        if (options.retainMs && entries.length % 256 === 0) {
          let remove = 0;
          while (remove < entries.length && entries[remove] < stamp - options.retainMs) remove++;
          if (remove) entries.splice(0, remove);
        }
      }
    }
    w.ixgo2Method = function(name) {
      if (!inRun || typeof name !== 'string') return;
      const kind = measurements.get(name.slice(name.lastIndexOf('.') + 1));
      if (kind) mark(kind);
    };
    function bindFrameCounter() {
      const dispatch = w.gdspx_dispatch;
      if (typeof dispatch !== 'function') throw Error('Missing SPX event dispatcher');
      if (dispatch === currentDispatch) return;
      currentDispatch = w.gdspx_dispatch = function(event, ...args) {
        if (event !== 'OnEngineUpdate' || !inRun) return dispatch.call(w, event, ...args);
        const before = now();
        if (started) options.input?.(before - started, dispatch);
        const result = dispatch.call(w, event, ...args);
        if (inRun) {
          if (started) options.onFrame?.(now() - before);
          mark('updates');
        }
        return result;
      };
    }
    function checkInstance() {
      if (w.Module !== engine || options.getLogic() !== logic) throw Error('Builder replaced a Wasm instance');
    }
    async function init() {
      w.onGameError(options.fail);
      w.onGameExit(code => {
        if (inRun) {
          inRun = false;
          options.onExit?.(code);
        }
      });
      w.onEngineCrash(options.fail);
      const urls = {'engine.wasm':'engine.wasm','engine.zip':'engine.zip','ispx.wasm':'ispx.wasm'};
      if (options.versioned) urls['ispx.wasm'] += '?v=' + manifest.wasmSHA256;
      await w.initEngine(urls, {logLevel: 1});
      logic = options.getLogic();
      engine = w.Module;
      if (!logic || !engine) throw Error('Builder Wasm instances did not initialize');
      for (const name of ['ispx_build','ispx_start','ispx_stop']) {
        if (typeof w[name] !== 'function') throw Error(name + ' unavailable');
      }
    }
    async function stop() {
      if (!inRun) return;
      inRun = false;
      const result = await w.stopGame();
      // A completed stop does not retire Godot's queued scene notifications
      // immediately. Yield to its main loop before instantiating the next scene.
      await new Promise(resolve => setTimeout(resolve, 120));
      checkInstance();
      history.push({event: 'stop', ...all});
      return result;
    }
    async function start() {
      await stop();
      reset();
      waitForSand = options.waitForSand ?? hasMeasurements();
      requested = now();
      await w.initGame(files);
      checkInstance();
      const built = now();
      if (typeof w.xbuilder_set_username === 'function') w.xbuilder_set_username(options.username ?? '');
      run = {event:'start', buildMs:built - requested};
      inRun = true;
      try {
        if (typeof w.gdspx_dispatch === 'function') bindFrameCounter();
        await w.startGame();
        bindFrameCounter();
        checkInstance();
        run.startMs = now() - built;
        history.push(run);
        return run;
      } catch (e) {inRun = false; throw e;}
    }
    function read(name) {return new TextDecoder().decode(files[name].content);}
    function hasMeasurements() {
      if (!files['main.spx']) return false;
      const source = read('main.spx');
      return [...measurements.keys()].every(name => source.includes(name));
    }
    function loadProject(project, nextFiles) {
      if (inRun) throw Error('Stop the active project before replacing it');
      if (!nextFiles['main.spx']) throw Error('缺少 main.spx');
      // GameRunner caches by path and mtime. Refresh colliding entries on a
      // directory switch without changing the caller's file objects.
      const next = {...nextFiles};
      for (const [name, file] of Object.entries(next)) {
        if (files[name]?.lastModified === file.lastModified) {
          next[name] = {...file, lastModified:file.lastModified + 1};
        }
      }
      manifest = project;
      files = next;
      reset();
    }
    function edit(name, source) {
      if (!Object.hasOwn(files, name) || !isScript(name)) throw Error('Unknown source ' + name);
      if (source === read(name)) return;
      const lastModified = Math.max(Date.now(), files[name].lastModified + 1);
      files[name] = {content:new TextEncoder().encode(source).buffer, lastModified};
    }
    function stats(windowMs = 10000) {
      const end = now(), since = Math.max(started, end - windowMs);
      const seconds = started ? (end - since) / 1000 : 0;
      const result = {seconds};
      for (const [name, ts] of Object.entries(samples)) {
        const active = ts.filter(t => t > since);
        const gaps = active.slice(1).map((t,i) => t - active[i]).sort((a,b) => a-b);
        result[name] = {count: active.length, hz: seconds ? active.length / seconds : 0,
          p95ms: gaps.length ? gaps[Math.ceil(gaps.length*.95)-1] : null};
      }
      return result;
    }
    return {init, start, stop, stats, read, edit, history, loadProject,
      get waitForSand() {return waitForSand;},
      get manifest() {return manifest;}, get marker() {return w.ixgo2Runtime;},
      get active() {return inRun;}, get started() {return started;},
      get samples() {return samples;}, get all() {return all;},
      get instance() {return logic;}, reset};
  }
  // Node packaging and the browser picker accept the same script names.
  if (typeof module !== 'undefined' && module.exports) module.exports = {isScript, isBuildInput};
  else host.connectBuilder = Object.assign(connect, {isScript, isBuildInput});
})(globalThis);
