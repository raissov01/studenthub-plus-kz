// SSR requests run in Node, outside Playwright route(). Serve the public content and quiz metadata config fixtures.
// Browser API calls are intercepted separately in fixtures.ts; there is no test login bypass.
import { createServer } from 'node:http';
import { config, content } from './content';
createServer((req, res) => {
  res.setHeader('Content-Type', 'application/json');
  if (req.url === '/api/content') res.end(JSON.stringify(content));
  else if (req.url === '/api/config' && process.env.E2E_SERVER_CONFIG_UNAVAILABLE === '1') {
    res.statusCode = 503;
    res.end(JSON.stringify({ error: { code: 'fixture_unavailable' } }));
  }
  else if (req.url === '/api/config') res.end(JSON.stringify({ ...config, features: { ...config.features, quiz: true } }));
  else { res.statusCode = 404; res.end(JSON.stringify({ error: { code: 'fixture_not_found' } })); }
}).listen(Number(process.env.E2E_API_PORT || 4311), '127.0.0.1');
