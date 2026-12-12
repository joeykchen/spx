// SPDX-License-Identifier: Apache-2.0
const assert = require('node:assert/strict');
const fs = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');

const source = fs.readFileSync(require.resolve('../native.cjs'), 'utf8');
const loadNative = vm.compileFunction(source, ['module', 'require', 'process']);

function scriptSession(pid, { disconnect = async () => {}, platform = process.platform } = {}) {
    const script = { id: 'game', type: 'spx' };
    const started = [], stopped = [], notices = [];
    let tracker, factory, terminate, attach;
    const vscode = {
        DebugAdapterExecutable: class { constructor(command) { this.command = command; } },
        DebugAdapterNamedPipeServer: class { constructor(path) { this.path = path; } },
        debug: {
            breakpoints: [],
            activeDebugSession: script,
            registerDebugAdapterTrackerFactory(_, provider) { tracker = provider.createDebugAdapterTracker(script); },
            registerDebugAdapterDescriptorFactory(_, provider) { factory = provider; },
            onDidTerminateDebugSession(callback) { terminate = callback; },
            async startDebugging(_, config) {
                const child = {
                    type: 'spx-native', id: String(started.length), parentSession: script, configuration: config,
                    customRequest(command, args) {
                        assert.equal(command, 'disconnect');
                        assert.equal(args.terminateDebuggee, false, 'only the script adapter may terminate Godot');
                        stopped.push(child);
                        return disconnect();
                    }
                };
                child.descriptor = factory.createDebugAdapterDescriptor(child);
                started.push(child);
                return true;
            }
        },
        workspace: { getConfiguration: () => ({ get: () => __filename }) },
        window: { showInformationMessage(message) { notices.push(message); } },
        commands: { registerCommand(_, callback) { attach = callback; } }
    };
    const extension = {};
    loadNative(extension, name => name === 'vscode' ? vscode : require(name), { platform, env: process.env });
    const state = { closing: new Map() };
    extension.exports.registerGoHostDebugger({ subscriptions: [] }, () => state);
    const game = {
        attach, started, stopped, terminate, notices,
        terminated() { tracker.onDidSendMessage({ type: 'event', event: 'terminated' }); },
        process(pid, fields) {
            tracker.onDidSendMessage({ type: 'event', event: 'process', body: { isLocalProcess: true, systemProcessId: pid, ...fields } });
        },
        async assertAttachBlocked(previousStarts, message) {
            await attach();
            assert.equal(started.length, previousStarts, message);
        },
        restart(seq, success) {
            this.request('restart', seq);
            this.response('restart', seq, success);
        },
        request(command, seq) { tracker.onWillReceiveMessage({ type: 'request', command, seq }); },
        response(command, seq, success) { tracker.onDidSendMessage({ type: 'response', command, request_seq: seq, success }); }
    };
    game.process(pid);
    return game;
}

test('configured LLDB attaches directly until a Linux engine provides its Delve socket', async () => {
    const game = scriptSession(101, { platform: 'linux' });
    assert.equal(await game.attach(), true);
    assert.equal(game.started[0].descriptor.command, __filename);
    assert.deepEqual(game.notices, []);

    game.process(202, { spxGoHostSocket: '/tmp/spx-host/dap' });
    assert.equal(await game.attach(), true);
    assert.equal(game.started[1].descriptor.path, '/tmp/spx-host/dap');
    assert.equal(game.started[1].configuration.mode, 'remote');
    assert.match(game.notices[0], /Delve.*LLDB/);
});

test('restarting without debugging detaches the Go host until a debug engine starts', async () => {
    const game = scriptSession(101);
    await game.attach();
    game.restart(1, true);
    game.process(202, { spxGoHostDebuggable: false });
    await game.attach();
    assert.deepEqual(game.stopped, [game.started[0]]);
    assert.equal(game.started.length, 1);

    game.restart(2, true);
    game.process(303, { spxGoHostDebuggable: true });
    assert.equal(await game.attach(), true);
    assert.equal(game.started[1].configuration.pid, 303);
});

test('overlapping restarts release each Go host once and wait for the new process', async () => {
    const game = scriptSession(101);
    // A restart may arrive after the native descriptor was created but before startDebugging resolves.
    const attaching = game.attach();
    game.request('restart', 1);
    game.restart(2, false);
    assert.equal(await attaching, false);
    assert.deepEqual(game.stopped, [game.started[0]]);
    game.terminate(game.started[0]);
    await game.assertAttachBlocked(1);
    game.response('restart', 1, true);
    await game.assertAttachBlocked(1);
    game.process(202);
    assert.equal(await game.attach(), true);
    assert.deepEqual(game.started.map(child => child.configuration.pid), [101, 202]);
});

test('a failed detach can be retried while its engine is still current', async t => {
    const warnings = t.mock.method(console, 'warn', () => {});
    const game = scriptSession(101, { async disconnect() { throw new Error('adapter closed'); } });
    await game.attach();
    game.restart(1, false);
    await Promise.resolve();
    assert.equal(warnings.mock.callCount(), 1);
    game.restart(2, true);
    game.process(202);
    await Promise.resolve();
    assert.equal(game.stopped.length, 2);
    assert.equal(warnings.mock.callCount(), 1, 'the old adapter can close before responding');
});

test('a rejected restart restores the old PID only after all restarts have completed', async () => {
    const game = scriptSession(101);
    game.request('restart', 1);
    game.restart(2, false);
    await game.assertAttachBlocked(0);
    game.response('restart', 1, false);
    assert.equal(await game.attach(), true);
    assert.equal(game.started[0].configuration.pid, 101);
});

test('a pending attach that was already stopped fails even if the original PID returns', async () => {
    const game = scriptSession(101);
    const attaching = game.attach();
    game.request('restart', 1);
    game.terminate(game.started[0]);
    game.response('restart', 1, false);
    const replacement = game.attach();
    assert.equal(await attaching, false);
    assert.deepEqual(game.stopped, [game.started[0]]);
    assert.equal(await replacement, true);
    assert.equal(game.started[1].configuration.pid, 101);
});

test('a newer restart attaches to the replacement PID without a terminated event', async () => {
    const game = scriptSession(101);
    game.request('terminate', 1);
    game.response('terminate', 1, true);

    game.restart(2, false);
    await game.assertAttachBlocked(0, 'a rejected restart keeps the terminating game unavailable');

    game.restart(3, true);
    await game.assertAttachBlocked(0, 'the old PID must not be reused after the restart response');

    game.process(202);
    assert.equal(await game.attach(), true);
    assert.deepEqual(game.started.map(child => child.configuration.pid), [202]);
});

test('the old engine ending does not release a pending terminate for its replacement', async () => {
    const game = scriptSession(101);
    game.request('restart', 1);
    game.request('terminate', 2);
    game.terminated();
    game.response('terminate', 2, true);
    game.response('restart', 1, true);
    game.process(202);
    await game.assertAttachBlocked(0, 'the replacement still has a confirmed terminate');
});

for (const command of ['terminate', 'disconnect']) {
    test(command + ' keeps a late restart response from enabling Go attach', async () => {
        const game = scriptSession(101);
        game.request('restart', 1);
        game.request(command, 2);
        game.response(command, 2, true);
        game.response('restart', 1, true);
        game.process(202);
        await game.assertAttachBlocked(0);
        if (command === 'terminate') game.terminated();
        game.restart(3, true);
        game.process(303);
        const attached = await game.attach();
        if (command === 'terminate') assert.equal(attached, true);
        assert.deepEqual(game.started.map(child => child.configuration.pid), command === 'terminate' ? [303] : []);
    });
}
