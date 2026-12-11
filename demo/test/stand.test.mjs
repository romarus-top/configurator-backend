import test from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import {
  resetStand,
  configureFakeControl,
  restoreDomainName,
  findFreeCameraAddress,
  waitForHttpReady,
  startManagedStand,
} from '../lib/stand.mjs';

test('resetStand sends POST /test/reset with one-domain fixture and optional actAs/network', async () => {
  const received = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => { body += chunk; });
    req.on('end', () => {
      received.push({ method: req.method, url: req.url, body: JSON.parse(body) });
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end('{"ok":true}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    await resetStand(`http://127.0.0.1:${port}`, { actAs: 'guard1' });
    assert.equal(received.length, 1);
    assert.equal(received[0].method, 'POST');
    assert.equal(received[0].url, '/test/reset');
    assert.deepEqual(received[0].body, {
      fixture: 'one-domain',
      freezeClock: false,
      actAs: 'guard1',
    });
  } finally {
    server.close();
  }
});

test('restoreDomainName patches domain name with If-Match only when name differs', async () => {
  const calls = [];
  let currentName = 'Новое имя';
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      calls.push({ method: req.method, url: req.url, headers: req.headers, body });
      if (req.method === 'GET' && req.url === '/units?kind=domain&limit=1') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ items: [{ uid: 'dom-1', name: currentName, version: 'v1' }] }));
        return;
      }
      if (req.method === 'PATCH' && req.url === '/units/dom-1') {
        currentName = JSON.parse(body).name;
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ uid: 'dom-1', name: currentName, version: 'v2' }));
        return;
      }
      res.writeHead(404).end();
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    const changed = await restoreDomainName(`http://127.0.0.1:${port}`, 'Центральный');
    assert.equal(changed, true);
    const patchCall = calls.find((c) => c.method === 'PATCH' && c.url === '/units/dom-1');
    assert.ok(patchCall);
    assert.equal(patchCall.headers['if-match'], '"v1"');
    assert.ok(patchCall.headers['idempotency-key']);
    assert.deepEqual(JSON.parse(patchCall.body), { name: 'Центральный' });

    const noop = await restoreDomainName(`http://127.0.0.1:${port}`, 'Центральный');
    assert.equal(noop, false);
    assert.equal(calls.filter((c) => c.method === 'PATCH').length, 1);
  } finally {
    server.close();
  }
});

test('findFreeCameraAddress skips ports/IPs already used by cameras in domain', async () => {
  const server = http.createServer((req, res) => {
    if (req.method === 'GET' && req.url.startsWith('/units?kind=camera')) {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({
        items: [
          { uid: 'c1', properties: { ip: '127.0.0.1', port: 8081 } },
          { uid: 'c2', properties: { ip: '192.0.2.150', port: 80 } },
        ],
      }));
      return;
    }
    res.writeHead(404).end();
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    const standAddr = await findFreeCameraAddress(`http://127.0.0.1:${port}`, 'stand');
    assert.deepEqual(standAddr, { ip: '127.0.0.1', port: 8082 });

    const fakeAddr = await findFreeCameraAddress(`http://127.0.0.1:${port}`, 'fake');
    assert.deepEqual(fakeAddr, { ip: '192.0.2.151', port: 80 });
  } finally {
    server.close();
  }
});

test('waitForHttpReady throws clear error when endpoint is unreachable', async () => {
  await assert.rejects(
    () => waitForHttpReady('http://127.0.0.1:19999/ready', 200),
    /19999/,
  );
});

test('resetStand wraps network inside fixturePatch', async () => {
  const received = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => { body += chunk; });
    req.on('end', () => {
      received.push(JSON.parse(body));
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end('{"ok":true}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    const net = [{ ip: '192.0.2.21' }];
    await resetStand(`http://127.0.0.1:${port}`, { network: net });
    assert.deepEqual(received[0], {
      fixture: 'one-domain',
      freezeClock: false,
      fixturePatch: { network: net },
    });
  } finally {
    server.close();
  }
});

test('configureFakeControl posts to /control/discovery', async () => {
  const received = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => { body += chunk; });
    req.on('end', () => {
      received.push({ method: req.method, url: req.url, body: JSON.parse(body) });
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end('{"ok":true}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    await configureFakeControl(`http://127.0.0.1:${port}`, { toolMs: 4000 });
    assert.equal(received.length, 1);
    assert.equal(received[0].method, 'POST');
    assert.equal(received[0].url, '/control/discovery');
    assert.deepEqual(received[0].body, { toolMs: 4000 });
  } finally {
    server.close();
  }
});

test('startManagedStand aborts and cleans up when signal fires during startup', async () => {
  const ac = new AbortController();
  ac.abort();
  await assert.rejects(
    () => startManagedStand('/nonexistent-root', 'fake', {
      baseUrl: 'http://127.0.0.1:19998',
      backendUrl: 'http://127.0.0.1:19999',
      signal: ac.signal,
    }),
    /aborted/i,
  );
});
