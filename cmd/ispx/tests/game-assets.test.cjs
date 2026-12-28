const assert = require('node:assert/strict')
const { createHash, webcrypto } = require('node:crypto')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const root = path.join(__dirname, '../../..')
const source = name => readFileSync(path.join(root, name), 'utf8')
const engineSource = source('godot_modules/spx/web/js/engine/engine.js')
const bridgeSource = source('godot_modules/spx/web/js/libs/library_godot_gdspx.js')
const gameSource = source('cmd/ispx/web/game.js')

function file(lastModified, text) {
    return { lastModified, content: Uint8Array.from(Buffer.from(text)).buffer }
}

function newRunner() {
    const files = new Map()
    const writes = []
    const deleted = []
    const fs = {
        stat(name) {
            if (!files.has(name)) throw Object.assign(new Error('missing file'), { errno: 44 })
            return { mode: 'file' }
        },
        isDir: mode => mode === 'directory',
        unlink(name) {
            files.delete(name)
            deleted.push(name)
        },
    }
    const context = vm.createContext({
        console: { error() {} },
        TextDecoder,
        crypto: webcrypto,
        Preloader: class {},
        InternalConfig: class {},
        Features: {},
        EnginePackMode: 'normal',
        LOG_LEVEL_VERBOSE: 1,
        FS: fs,
        GodotFS: { ENOENT: 44 },
        GodotRuntime: { error() {} },
        autoAddDeps() {},
        mergeInto: Object.assign,
        LibraryManager: { library: {} },
    })
    context.window = context
    vm.runInContext(bridgeSource, context)
    vm.runInContext('Object.assign(GodotGdspx, GodotGdspx.$GodotGdspx)', context)
    vm.runInContext(engineSource, context)
    vm.runInContext(gameSource, context)

    const runtime = {
        copyToFS(name, data) {
            files.set(name, Buffer.from(data).toString())
            writes.push(name)
        },
        deleteDirRecursive: vm.runInContext('GodotGdspx.removeDirRecursive', context),
        updateGameDatas: vm.runInContext('GodotGdspx.updateGameDatas', context),
    }
    const runner = new context.GameRunner()
    runner.engine = new context.Engine()
    runner.engine.rtenv = runtime
    return { runner, files, writes, deleted, fs, runtime, context }
}

test('syncs changed files, removes old files, and skips unchanged files and directories', () => {
    const { runner, files, writes, deleted } = newRunner()
    const keep = file(1, 'keep')
    runner.updateEngineFiles({ keep, old: file(1, 'old') })
    writes.length = 0

    const next = { keep, added: file(2, 'new'), 'directory/': file(2, '') }
    runner.updateEngineFiles(next)
    runner.updateEngineFiles(next)

    assert.deepEqual([...files], [['engine/keep', 'keep'], ['engine/added', 'new']])
    assert.deepEqual(writes, ['engine/added'])
    assert.deepEqual(deleted, ['engine/old'])
    assert.deepEqual(Object.keys(runner.projectFilesMeta).sort(), ['added', 'keep'])
})

for (const method of ['copyToFS', 'updateGameDatas']) {
    test(`${method} failure rejects InitGame and retries the same timestamp`, async () => {
        const { runner, files, writes, runtime } = newRunner()
        const original = runtime[method]
        const error = new Error('asset sync failed')
        runtime[method] = (...args) => {
            original(...args)
            throw error
        }
        let builds = 0
        runner.buildGame = () => { builds++ }
        const next = { sprite: file(1, 'new') }

        await assert.rejects(runner.InitGame(next), error)
        assert.equal(builds, 0)
        const attempts = writes.length
        runtime[method] = original
        await runner.InitGame(next)

        assert.equal(files.get('engine/sprite'), 'new')
        assert.equal(writes.length, attempts + 1)
        assert.equal(builds, 1)
        assert.equal(runner.projectFilesMeta.sprite.lastModified, 1)
    })
}

test('retrying an older version after partial writes restores files and removes new paths', () => {
    const { runner, files, runtime } = newRunner()
    const previous = { sprite: file(1, 'old') }
    runner.updateEngineFiles(previous)
    const copy = runtime.copyToFS
    const error = new Error('write failed')
    runtime.copyToFS = (name, data) => {
        copy(name, data)
        if (name === 'engine/broken') throw error
    }

    assert.throws(() => runner.updateEngineFiles({
        sprite: file(2, 'changed'),
        added: file(2, 'new'),
        broken: file(2, 'partial'),
    }), error)
    runtime.copyToFS = copy
    runner.updateEngineFiles(previous)

    assert.deepEqual([...files], [['engine/sprite', 'old']])
    assert.equal(runner.projectFilesMeta.sprite.lastModified, 1)
})

test('retrying after partial deletion restores files with unchanged timestamps', () => {
    const { runner, files, fs } = newRunner()
    const previous = { first: file(1, 'first'), second: file(1, 'second') }
    runner.updateEngineFiles(previous)
    const unlink = fs.unlink
    const error = Object.assign(new Error('delete failed'), { errno: 29 })
    fs.unlink = name => {
        unlink(name)
        if (name === 'engine/second') throw error
    }

    assert.throws(() => runner.updateEngineFiles({}), error)
    fs.unlink = unlink
    runner.updateEngineFiles(previous)

    assert.deepEqual([...files], [['engine/first', 'first'], ['engine/second', 'second']])
})

test('deleting an already missing file succeeds', () => {
    const { runner, files } = newRunner()
    runner.updateEngineFiles({ sprite: file(1, 'old') })
    files.clear()
    runner.updateEngineFiles({})
    assert.deepEqual(Object.keys(runner.projectFilesMeta), [])
})

test('recursive deletion propagates child errors', () => {
    const { runner, fs } = newRunner()
    const error = Object.assign(new Error('permission denied'), { errno: 2 })
    fs.stat = name => ({ mode: name === 'engine/tree' ? 'directory' : 'file' })
    fs.readdir = () => ['.', '..', 'child']
    fs.unlink = () => { throw error }
    fs.rmdir = () => assert.fail('must stop after the child fails')

    assert.throws(() => runner.engine.deleteAssetsData('engine', ['tree']), error)
})

test('Builder InitGame preserves literal POSIX names across preview updates', async () => {
    const { runner, files, deleted, context } = newRunner()
    const dir = 'assets/sprites/Text\\Engine/'
    const name = 'costume-\\_.png'
    const image = dir + name
    const index = dir + 'index.json'
    const siblings = {
        [dir + 'costume-%5C_.png']: file(1, 'percent'),
        [dir + 'costume-/_.png']: file(1, 'nested'),
    }
    const config = file(1, JSON.stringify({ costumes: [{ path: name }] }))
    let source
    context.ispx_build = files => { source = files }

    await runner.InitGame({ ...siblings, [index]: config, [image]: file(1, 'first') })
    assert.deepEqual(Object.keys(source), [index])
    assert.equal(JSON.parse(Buffer.from(source[index]).toString()).costumes[0].path, name)
    assert.equal(files.get('engine/' + image), 'first')

    await runner.InitGame({ ...siblings, [index]: config, [image]: file(2, 'second') })
    assert.equal(files.get('engine/' + image), 'second')
    await runner.InitGame({ ...siblings, [index]: file(2, '{}') })
    assert.deepEqual(deleted, ['engine/' + image])
    assert.equal(files.get('engine/' + dir + 'costume-%5C_.png'), 'percent')
    assert.equal(files.get('engine/' + dir + 'costume-/_.png'), 'nested')
})

function published(text = 'hero') {
    const files = {
        'assets/hero.png': file(1, text),
        'assets/index.json': file(1, '{}'),
        'assets/costume-\\_.png': file(1, 'literal'),
    }
    const assets = {}
    for (const [name, { content }] of Object.entries(files)) {
        assets[name] = createHash('sha256').update(new Uint8Array(content)).digest('hex')
    }
    files['program.ixb'] = file(1, [0, 255, 42])
    files['program.ixb.json'] = file(1, JSON.stringify({ assets }))
    return files
}

test('rejects invalid published assets before changing the engine or building', async () => {
    const { runner, context, writes, deleted } = newRunner()
    const builds = []
    context.ispx_build = inputs => { builds.push(inputs) }
    await runner.InitGame(published())
    const previous = runner.projectFilesMeta
    writes.length = 0
    const missing = published()
    delete missing['assets/hero.png']
    await assert.rejects(runner.InitGame(missing), /Missing.*hero.png/)
    await assert.rejects(runner.InitGame({ ...published(), 'assets/hero.png': file(1, 'changed') }), /SHA-256.*hero.png/)
    await assert.rejects(runner.InitGame({ ...published(), 'assets/extra.json': file(1, '{}') }), /Unexpected.*extra.json/)
    await assert.rejects(runner.InitGame({ ...published(), '/assets/hero.png': file(1, 'alias') }), /Invalid published path/)
    await assert.rejects(runner.InitGame({ ...published(), 'program.ixb.json': file(1, '{"assets":[]}') }), /Invalid assets/)
    assert.equal(runner.projectFilesMeta, previous)
    assert.deepEqual(writes, [])
    assert.deepEqual(deleted, [])
    assert.equal(builds.length, 1)
    assert.deepEqual(Object.keys(builds[0]).sort(), ['assets/index.json', 'program.ixb', 'program.ixb.json'])
})

test('refreshes equal timestamps and checks raw bytes before handing files to the interpreter', async () => {
    const { runner, files, writes, context } = newRunner()
    let inputs
    context.ispx_build = files => { inputs = files }
    await runner.InitGame(published([0, 255, 42]))
    await runner.InitGame({
        ...published('fresh'),
        'assets/folder/': file(1, ''),
        'assets/.editor/log.json': file(1, '{}'),
        'assets/sub/.log': file(1, 'private'),
    })
    assert.equal(files.get('engine/assets/hero.png'), 'fresh')
    assert.equal(files.get('engine/assets/costume-\\_.png'), 'literal')
    writes.length = 0
    await runner.InitGame(published('fresh'))
    assert.equal(writes.includes('engine/assets/hero.png'), false)
    assert.deepEqual(Object.keys(inputs).sort(), ['assets/index.json', 'program.ixb', 'program.ixb.json'])
    const staged = inputs
    await assert.rejects(runner.InitGame({ ...published(), 'assets/other.png': file(1, 'extra') }), /Unexpected/)
    assert.equal(inputs, staged)
})

test('requires Web Crypto only for published assets', async () => {
    const { runner, files, context } = newRunner()
    context.crypto = undefined
    context.ispx_build = () => {}
    await assert.rejects(runner.InitGame(published()), /Web Crypto/)
    assert.equal(files.size, 0)
    await runner.InitGame({ 'program.ixb': file(1, 'empty'), 'program.ixb.json': file(1, '{"assets":{}}') })
    await runner.InitGame({ 'program.ixb': file(1, 'standalone'), 'assets/loose.png': file(1, 'loose') })
    assert.equal(files.get('engine/program.ixb'), 'standalone')
    assert.equal(files.get('engine/assets/loose.png'), 'loose')
    await runner.InitGame({ 'main.spx': file(1, 'preview'), 'program.ixb.json': file(1, '{}') })
    assert.equal(files.get('engine/main.spx'), 'preview')
})

test('uses the verified bytes even when the caller mutates a view during a digest', async () => {
    const { runner, context, files } = newRunner()
    const input = published()
    const view = Buffer.from('!hero!').subarray(1, 5)
    input['assets/hero.png'].content = view
    context.ispx_build = () => {}
    context.crypto = { subtle: { digest(algorithm, content) {
        const digest = webcrypto.subtle.digest(algorithm, content)
        view.fill(0)
        return digest
    } } }
    await runner.InitGame(input)
    assert.equal(files.get('engine/assets/hero.png'), 'hero')
})
