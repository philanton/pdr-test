import { createServer } from 'node:http';
import type { Mail } from './learner';
// Out-of-band synthetic delivery only. No API route, CORS, credentials or auth bypass.
export async function openMailbox(messages: Mail[], port: number) {
    const server = createServer((req, res) => {
        const origin = `http://127.0.0.1:${port}`;
        const site = req.headers['sec-fetch-site'];
        res.setHeader('Cache-Control', 'no-store');
        res.setHeader('Content-Security-Policy', "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; style-src 'unsafe-inline'");
        res.setHeader('X-Content-Type-Options', 'nosniff');
        if (req.socket.remoteAddress !== '127.0.0.1' || req.headers.host !== `127.0.0.1:${port}` || (req.headers.origin && req.headers.origin !== origin) || (req.headers.referer && !req.headers.referer.startsWith(origin + '/')) || (site && site !== 'none' && site !== 'same-origin')) {
            res.writeHead(403);
            res.end('Local mailbox only.');
            return;
        }
        if (req.method !== 'GET' || req.url !== '/') {
            res.writeHead(404);
            res.end('Not found');
            return;
        }
        const escape = (s: string) => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]!));
        res.setHeader('Content-Type', 'text/html; charset=utf-8');
        res.end(`<!doctype html><html lang="uk"><meta name="viewport" content="width=device-width"><title>Локальна тестова скринька</title><style>body{font:16px/1.55 system-ui;max-width:720px;margin:40px auto;padding:20px}article{border:1px solid #d6e2ee;padding:16px;margin:12px 0}strong{font-size:24px;letter-spacing:.2em}</style><h1>Локальна тестова скринька</h1><p>Лише синтетичні листи. Оновіть сторінку після запиту коду. Використовуйте найновіший код для своєї адреси.</p>${[...messages].reverse().map(m => `<article><p>${escape(m.email)} · ${escape(m.sent_at)}</p><strong>${m.code}</strong><p>Дійсний до ${escape(m.expires_at)}</p></article>`).join('') || '<p>Поки немає листів.</p>'}</html>`);
    });
    await new Promise<void>((resolve, reject) => { server.once('error', reject); server.listen(port, '127.0.0.1', resolve); });
    return server;
}
