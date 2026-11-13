// SSR requests run in Node, outside Playwright route(). Serve only the public content fixture and, for the quiz
// layout's server-side switch check (app/quiz/layout.tsx → quizServerInfo), a config with the quiz module on.
// Browser API calls are intercepted separately in fixtures.ts; there is no test login bypass.
import { createServer } from 'node:http';
import { config, content } from './content';
createServer((req, res) => {
  res.setHeader('Content-Type', 'application/json');
  if (req.url === '/api/content') res.end(JSON.stringify(content));
  else if (req.url === '/api/config') res.end(JSON.stringify({ ...config, features: { ...config.features, quiz: true } }));
  else { res.statusCode = 404; res.end(JSON.stringify({ error: { code: 'fixture_not_found' } })); }
}).listen(Number(process.env.E2E_API_PORT || 4311), '127.0.0.1');
