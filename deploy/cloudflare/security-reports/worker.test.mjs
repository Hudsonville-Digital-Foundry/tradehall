import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import worker from './worker.js';

const env = { TRADEHALL_URL: 'https://portal.test', TRADEHALL_TOKEN: 'secret', FORWARD_TO: 'inbox@example.test' };
const realFetch = globalThis.fetch;
afterEach(() => (globalThis.fetch = realFetch));

function email({ forwardFails = false } = {}) {
    const forwarded = [];

    return {
        forwarded,
        to: 'security+slate@example.test',
        raw: new Response('Subject: Hole\r\n\r\nHello').body,
        async forward(to, headers) {
            if (forwardFails) throw new Error('forwarding is down');
            forwarded.push([to, headers.get('X-Tradehall-Filed')]);
        },
    };
}

test('files the raw message and forwards a copy', async () => {
    let request;
    globalThis.fetch = async (url, init) => {
        request = new Request(url, init);
        return new Response('{}');
    };
    const message = email();
    await worker.email(message, env);

    assert.equal(request.url, 'https://portal.test/security/inbound-email');
    assert.equal(request.headers.get('Authorization'), 'Bearer secret');
    assert.equal(request.headers.get('X-Envelope-To'), 'security+slate@example.test');
    assert.equal(await request.text(), 'Subject: Hole\r\n\r\nHello');
    assert.deepEqual(message.forwarded, [['inbox@example.test', 'yes']]);
});

test('still forwards when Tradehall is down or refuses, and says it was not filed', async () => {
    for (const fetch of [
        async () => new Response('', { status: 500 }),
        async () => {
            throw new Error('unreachable');
        },
    ]) {
        globalThis.fetch = fetch;
        const message = email();
        await worker.email(message, env);
        assert.deepEqual(message.forwarded, [['inbox@example.test', 'no']]);
    }
});

test('accepts the message when only forwarding fails', async () => {
    globalThis.fetch = async () => new Response('{}');
    await worker.email(email({ forwardFails: true }), env);
});

test('asks the sender to retry when neither copy got through', async () => {
    globalThis.fetch = async () => new Response('', { status: 503 });
    await assert.rejects(worker.email(email({ forwardFails: true }), env));
});
