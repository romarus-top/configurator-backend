import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';

function stripTrailingSlash(url) {
  return url.replace(/\/+$/, '');
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export async function waitForHttpReady(url, timeoutMs = 5000, { signal } = {}) {
  const deadline = Date.now() + timeoutMs;
  let lastErr = '';

  while (Date.now() <= deadline) {
    if (signal?.aborted) {
      throw new Error(`Aborted waiting for ${url}`);
    }
    try {
      const res = await fetch(url, { signal });
      if (res.ok) {
        return;
      }
      lastErr = `HTTP ${res.status}`;
    } catch (err) {
      if (signal?.aborted) {
        throw new Error(`Aborted waiting for ${url}`);
      }
      lastErr = err?.message || String(err);
    }
    if (Date.now() >= deadline) {
      break;
    }
    await sleep(250);
  }

  throw new Error(
    `Endpoint ${url} is not ready after ${timeoutMs}ms (${lastErr}). ` +
    `Start the stand first (docs/dev-notes/работа/demo_С_stand.sh for stand, scripts/run2.sh for fake) ` +
    `or pass --manage-stand.`,
  );
}

export async function resetStand(backendUrl, options = {}) {
  const base = stripTrailingSlash(backendUrl);
  const payload = {
    fixture: 'one-domain',
    freezeClock: false,
  };
  if (options.actAs !== undefined) {
    payload.actAs = options.actAs;
  }
  if (options.network !== undefined) {
    payload.fixturePatch = { network: options.network };
  }

  const res = await fetch(`${base}/test/reset`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new Error(`POST ${base}/test/reset failed with HTTP ${res.status}: ${text}`);
  }
}

export async function configureFakeControl(controlUrl, payload, endpoint = '/control/discovery') {
  const base = stripTrailingSlash(controlUrl);
  const pathPart = endpoint.startsWith('/') ? endpoint : `/${endpoint}`;
  const res = await fetch(`${base}${pathPart}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new Error(`POST ${base}${pathPart} failed with HTTP ${res.status}: ${text}`);
  }
}

export async function restoreDomainName(backendUrl, expectedName) {
  const base = stripTrailingSlash(backendUrl);
  const listRes = await fetch(`${base}/units?kind=domain&limit=1`);
  if (!listRes.ok) {
    const text = await listRes.text().catch(() => '');
    throw new Error(`GET ${base}/units?kind=domain&limit=1 failed with HTTP ${listRes.status}: ${text}`);
  }
  const data = await listRes.json();
  const domain = data?.items?.[0];
  if (!domain) {
    throw new Error(`No domain unit found at ${base}/units?kind=domain&limit=1`);
  }
  if (domain.name === expectedName) {
    return false;
  }

  const etag = typeof domain.version === 'string' && domain.version.startsWith('"')
    ? domain.version
    : `"${domain.version}"`;

  const patchRes = await fetch(`${base}/units/${encodeURIComponent(domain.uid)}`, {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
      'If-Match': etag,
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({ name: expectedName }),
  });
  if (!patchRes.ok) {
    const text = await patchRes.text().catch(() => '');
    throw new Error(`PATCH ${base}/units/${domain.uid} failed with HTTP ${patchRes.status}: ${text}`);
  }
  return true;
}

export async function findFreeCameraAddress(backendUrl, target) {
  const base = stripTrailingSlash(backendUrl);
  const res = await fetch(`${base}/units?kind=camera&limit=1000`);
  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new Error(`GET ${base}/units?kind=camera&limit=1000 failed with HTTP ${res.status}: ${text}`);
  }
  const data = await res.json();
  const items = Array.isArray(data?.items) ? data.items : [];

  if (target === 'stand') {
    const usedPorts = new Set();
    for (const item of items) {
      const ip = item?.properties?.ip;
      const port = Number(item?.properties?.port);
      if (ip === '127.0.0.1' && Number.isFinite(port)) {
        usedPorts.add(port);
      }
    }
    for (let port = 8081; port <= 8099; port += 1) {
      if (!usedPorts.has(port)) {
        return { ip: '127.0.0.1', port };
      }
    }
    throw new Error('No free camera port found in range 8081..8099 on 127.0.0.1');
  }

  if (target === 'fake') {
    const usedIps = new Set();
    for (const item of items) {
      const ip = item?.properties?.ip;
      if (typeof ip === 'string') {
        usedIps.add(ip);
      }
    }
    for (let octet = 150; octet <= 254; octet += 1) {
      const ip = `192.0.2.${octet}`;
      if (!usedIps.has(ip)) {
        return { ip, port: 80 };
      }
    }
    throw new Error('No free camera IP found in range 192.0.2.150..254');
  }

  throw new Error(`Unsupported target "${target}": expected "stand" or "fake"`);
}

function readWebuiPin(repoRoot) {
  const pinPath = path.join(repoRoot, 'api', 'PIN');
  const content = fs.readFileSync(pinPath, 'utf8');
  const match = content.match(/^commit=([^\s#]+)/m);
  if (!match) {
    throw new Error(`Could not find commit=... in ${pinPath}`);
  }
  return match[1];
}

export async function startManagedStand(repoRoot, target, { baseUrl, backendUrl, signal } = {}) {
  if (signal?.aborted) {
    throw new Error('Stand startup aborted');
  }
  const pin = readWebuiPin(repoRoot);
  const webuiIndex = path.join(repoRoot, '.run', 'webui', pin, 'index.html');
  if (!fs.existsSync(webuiIndex)) {
    throw new Error(
      `WebUI build is missing at ${webuiIndex}. Run "make webui-build" in ${repoRoot} first.`,
    );
  }

  const scriptRel = target === 'stand'
    ? path.join('docs', 'dev-notes', 'работа', 'demo_С_stand.sh')
    : path.join('scripts', 'run2.sh');
  const scriptPath = path.join(repoRoot, scriptRel);
  if (!fs.existsSync(scriptPath)) {
    throw new Error(`Stand script not found: ${scriptPath}`);
  }

  const child = spawn('bash', [scriptPath], {
    cwd: repoRoot,
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  });

  const tailChunks = [];
  const appendTail = (chunk) => {
    tailChunks.push(chunk.toString('utf8'));
    while (tailChunks.join('').length > 4096) {
      tailChunks.shift();
    }
  };
  child.stdout?.on('data', appendTail);
  child.stderr?.on('data', appendTail);

  let exited = false;
  let exitResolve;
  const exitPromise = new Promise((resolve) => {
    exitResolve = resolve;
  });
  child.once('exit', (code, signal) => {
    exited = true;
    exitResolve({ code, signal });
  });

  const stop = async () => {
    if (exited || !child.pid) {
      return;
    }
    try {
      process.kill(-child.pid, 'SIGTERM');
    } catch {
      // process group may already be gone
    }
    const done = await Promise.race([
      exitPromise.then(() => true),
      sleep(5000).then(() => false),
    ]);
    if (!done && !exited) {
      try {
        process.kill(-child.pid, 'SIGKILL');
      } catch {
        // ignore
      }
      await Promise.race([exitPromise, sleep(2000)]);
    }
  };

  const timeoutMs = target === 'stand' ? 300_000 : 60_000;
  const abortController = new AbortController();
  const onExternalAbort = () => {
    abortController.abort();
  };
  if (signal) {
    if (signal.aborted) {
      await stop();
      throw new Error('Stand startup aborted');
    }
    signal.addEventListener('abort', onExternalAbort, { once: true });
  }

  const earlyExitError = exitPromise.then(({ code, signal: exitSig }) => {
    abortController.abort();
    const tail = tailChunks.join('').trim();
    throw new Error(
      `Stand script ${scriptRel} exited early (code=${code}, signal=${exitSig}).\n${tail}`,
    );
  });

  const readyCheck = (async () => {
    const readyUrl = `${stripTrailingSlash(backendUrl)}/ready`;
    await waitForHttpReady(readyUrl, timeoutMs, { signal: abortController.signal });
    await waitForHttpReady(baseUrl, timeoutMs, { signal: abortController.signal });
  })();

  try {
    await Promise.race([readyCheck, earlyExitError]);
  } catch (err) {
    abortController.abort();
    await stop();
    throw err;
  } finally {
    if (signal) {
      signal.removeEventListener('abort', onExternalAbort);
    }
  }

  return { stop };
}
