'use strict';

(() => {
  const el = id => document.getElementById(id);
  const frame = el('runner');
  let driver, summary, busy = false, error = false, starts = 0;
  function status(text) {el('state').textContent = text;}
  function fail(message) {
    error = true;
    el('warning').hidden = false;
    el('warning').textContent = String(message?.message || message);
    status('运行失败');
    console.error(message);
  }
  function refresh() {
    if (!driver || busy || error || !driver.active) return;
    const stats = driver.stats();
    window.ixgo2Stats = stats;
    if (summary) {
      const first = summary.drawsFirstMs ?? summary.updatesFirstMs;
      const label = summary.drawsFirstMs == null ? '首个更新' : '首次绘制回调';
      el('details').textContent = '同一实例 · 第 ' + starts + ' 次 · 载入及构建 ' +
        summary.buildMs.toFixed(0) + ' ms' + (first == null ? '' : ' · ' + label + ' ' + first.toFixed(0) + ' ms') + ' · 最近 10 秒';
    }
    for (const key of ['updates','ticks','draws']) {
      const sample = stats[key];
      el(key).textContent = stats.seconds >= .4 && driver.all[key] ? sample.hz.toFixed(1) : '—';
    }
    el('p95').textContent = stats.draws.p95ms == null ? '—' : stats.draws.p95ms.toFixed(1) + ' ms';
    el('duration').textContent = stats.seconds.toFixed(1) + ' s';
    status(driver.started ? '运行中' : driver.waitForSand ? '等待模拟和绘制方法返回…' : '等待引擎回调…');
  }
  function controls() {
    const published = driver?.manifest.files.some(file => file.name === 'program.ixb');
    el('load').disabled = busy || !driver || published;
    el('stop').disabled = busy || !driver?.active;
    el('restart').disabled = busy || !driver?.manifest.name;
    el('open').disabled = el('restart').disabled || published;
  }
  function showProject(manifest, files) {
    document.title = 'SPX Builder' + (manifest.name ? ' · ' + manifest.name : '');
    el('name').textContent = manifest.name;
    const select = el('filename');
    select.replaceChildren();
    for (const name of Object.keys(files).filter(connectBuilder.isScript).sort()) {
      select.add(new Option(name,name));
    }
    select.value = 'main.spx';
  }
  async function openFolder() {
    const selected = Array.from(el('folder').files);
    el('folder').value = '';
    if (!selected.length) return;
    try {
      const name = selected[0].webkitRelativePath.split('/')[0];
      if (!name) throw Error('浏览器无法读取目录路径，请使用支持目录选择的浏览器。');
      const files = Object.create(null);
      for (const file of selected) {
        const parts = file.webkitRelativePath.split('/');
        if (parts.shift() !== name || parts.some(p => !p || p.startsWith('.'))) continue;
        const key = parts.join('/');
        if (!key.startsWith('assets/') && !(parts.length === 1 && connectBuilder.isSourceInput(key))) continue;
        files[key] = {content: await file.arrayBuffer(), lastModified:file.lastModified};
      }
      if (!files['main.spx'] || !(files['assets/index.json'] || files['assets/index_pack.json'])) {
        throw Error('请直接选择同时包含 main.spx 和 assets 目录的 SPX 项目根目录。');
      }
      const manifest = {...driver.manifest, name, files:Object.keys(files).map(key => ({name:key}))};
      await run('switch', {manifest,files});
    } catch (e) {fail(e);}
  }
  async function run(action, next) {
    if (!driver || busy) return;
    busy = true;
    controls();
    error = false;
    el('warning').hidden = true;
    try {
      status('正在停止当前项目…');
      await driver.stop();
      if (action === 'stop') {
        status('已停止');
        return;
      }
      if (action === 'switch') {
        driver.loadProject(next.manifest, next.files);
        showProject(next.manifest, next.files);
      }
      if (action === 'apply') driver.edit(el('filename').value, el('source').value);
      status('正在载入项目…');
      for (const id of ['updates','ticks','draws','p95','duration']) el(id).textContent = '—';
      summary = await driver.start();
      starts++;
      el('digest').textContent = (driver.marker || 'ispx.wasm') + ' · ' + driver.manifest.wasmSHA256.slice(0,12);
      frame.contentDocument.getElementById('game-canvas').focus();
    } catch (e) {fail(e);}
    finally {busy = false;controls();refresh();}
  }
  async function load(name) {
    const res = await fetch(name, {cache: 'no-store'});
    if (!res.ok) throw Error(name + ' · HTTP ' + res.status);
    return res;
  }
  async function init() {
    if (location.protocol === 'file:') throw Error('请通过本机 HTTP 服务打开。');
    const ready = new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error('等待 SPX 运行环境超时')), 30000);
      frame.onload = () => {
        try {
          const doc = frame.contentDocument;
          if (!doc) throw Error('无法访问同源 SPX 运行页');
          if (doc.URL === 'about:blank') return;
          if (typeof frame.contentWindow.initEngine !== 'function') throw Error('SPX 运行页初始化失败');
          const script = doc.createElement('script');
          script.src = 'instance.js';
          script.onload = () => {clearTimeout(timer); resolve();};
          script.onerror = () => reject(Error('无法读取 Builder 实例'));
          doc.body.appendChild(script);
        } catch (e) {clearTimeout(timer); reject(e);}
      };
      frame.src = 'runner.html';
    });
    const manifest = await (await load('manifest.json')).json();
    el('digest').textContent = 'ispx.wasm · ' + manifest.wasmSHA256.slice(0,12);
    const files = Object.create(null);
    await Promise.all([ready, ...manifest.files.map(async ({name,lastModified}) => {
      const url = 'project/' + name.split('/').map(encodeURIComponent).join('/');
      const content = await (await load(url)).arrayBuffer();
      files[name] = {content, lastModified};
    })]);
    const w = frame.contentWindow;
    const candidate = connectBuilder(w, manifest, files, {
      versioned:true,
      onExit: code => {status('游戏已退出 (' + code + ')'); controls();},
      getLogic: () => w.ixgo2LogicInstance(), fail, retainMs:15000
    });
    status('正在启动 Godot 和解释器…');
    await candidate.init();
    if (candidate.marker !== 'builder-bytecode') throw Error('当前加载的解释器未启用 ixgo2。');
    driver = candidate;
    window.ixgo2Builder = driver;
    const select = el('filename');
    showProject(manifest, files);
    el('load').onclick = () => el('folder').click();
    el('folder').onchange = openFolder;
    select.onchange = () => {el('source').value = driver.read(select.value);};
    el('open').onclick = () => {select.onchange();el('editor').showModal();};
    el('apply').onclick = () => {el('editor').close();run('apply');};
    el('restart').onclick = () => run('restart');
    el('stop').onclick = () => run('stop');
    document.addEventListener('visibilitychange', () => {if (!document.hidden && driver.active) driver.reset();});
    setInterval(refresh, 250);
    if (manifest.name) await run('start');
    else {
      el('details').textContent = '项目在本机运行，所选目录的文件不会上传。';
      status('请选择本地项目目录');
      controls();
    }
  }
  init().catch(fail);
})();
