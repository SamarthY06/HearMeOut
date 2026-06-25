// Dev-only single-origin server for UI e2e testing.
// Serves the exported web app (dist/) and proxies API calls to the Go backend,
// so the browser makes same-origin requests (no CORS needed on the server).
const http = require('http');
const fs = require('fs');
const path = require('path');

const PORT = Number(process.env.PORT || 8088);
const BACKEND = process.env.BACKEND || 'http://127.0.0.1:8080';
const DIST = path.join(__dirname, '..', 'dist');
const backendURL = new URL(BACKEND);

const API_PREFIXES = ['/v1', '/internal', '/healthz', '/metrics'];
const MIME = {
  '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css',
  '.json': 'application/json', '.png': 'image/png', '.jpg': 'image/jpeg',
  '.svg': 'image/svg+xml', '.ico': 'image/x-icon', '.ttf': 'font/ttf',
  '.woff': 'font/woff', '.woff2': 'font/woff2', '.map': 'application/json',
};

function isApi(url) {
  return API_PREFIXES.some((p) => url === p || url.startsWith(p + '/') || url.startsWith(p + '?'));
}

function proxy(req, res) {
  const opts = {
    hostname: backendURL.hostname,
    port: backendURL.port || 80,
    path: req.url,
    method: req.method,
    headers: { ...req.headers, host: backendURL.host },
  };
  const up = http.request(opts, (ur) => {
    res.writeHead(ur.statusCode || 502, ur.headers);
    ur.pipe(res);
  });
  up.on('error', (e) => {
    res.writeHead(502, { 'content-type': 'application/json' });
    res.end(JSON.stringify({ error: { code: 'proxy_error', message: String(e) } }));
  });
  req.pipe(up);
}

function serveStatic(req, res) {
  let rel = decodeURIComponent(req.url.split('?')[0]);
  if (rel === '/') rel = '/index.html';
  let file = path.join(DIST, rel);
  if (!file.startsWith(DIST)) {
    res.writeHead(403);
    return res.end('forbidden');
  }
  fs.stat(file, (err, st) => {
    if (err || !st.isFile()) {
      // SPA fallback to index.html for client-side routes.
      file = path.join(DIST, 'index.html');
    }
    fs.readFile(file, (e, buf) => {
      if (e) {
        res.writeHead(404);
        return res.end('not found');
      }
      res.writeHead(200, { 'content-type': MIME[path.extname(file)] || 'application/octet-stream' });
      res.end(buf);
    });
  });
}

http
  .createServer((req, res) => {
    if (isApi(req.url)) return proxy(req, res);
    return serveStatic(req, res);
  })
  .listen(PORT, () => {
    console.log(`ui-proxy: serving ${DIST} and proxying ${API_PREFIXES.join(',')} -> ${BACKEND} on http://localhost:${PORT}`);
  });
