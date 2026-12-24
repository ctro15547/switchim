// Minimal zero-dependency HTTP client for switchd (Node http, works on the
// VSCode extension host regardless of global fetch availability).

import * as http from 'http';

export function postJson(base: string, path: string, body: unknown, timeoutMs = 1500): Promise<any> {
  return request(base, path, 'POST', body, timeoutMs);
}

export function getJson(base: string, path: string, timeoutMs = 1500): Promise<any> {
  return request(base, path, 'GET', undefined, timeoutMs);
}

function request(base: string, path: string, method: string, body: unknown, timeoutMs: number): Promise<any> {
  return new Promise((resolve, reject) => {
    const url = new URL(base + path);
    const data = body === undefined ? undefined : Buffer.from(JSON.stringify(body));
    const req = http.request(
      {
        hostname: url.hostname,
        port: Number(url.port) || 80,
        path: url.pathname,
        method,
        headers: data
          ? { 'Content-Type': 'application/json', 'Content-Length': data.length }
          : undefined,
        timeout: timeoutMs,
      },
      (res) => {
        let buf = '';
        res.on('data', (d) => (buf += d));
        res.on('end', () => {
          try {
            resolve(JSON.parse(buf));
          } catch {
            reject(new Error(`switchd: bad JSON from ${path}: ${buf.slice(0, 120)}`));
          }
        });
      }
    );
    req.on('error', reject);
    req.on('timeout', () => req.destroy(new Error(`switchd: request to ${path} timed out`)));
    if (data) {
      req.write(data);
    }
    req.end();
  });
}
