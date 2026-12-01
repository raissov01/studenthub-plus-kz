/* Search-engine HTML-file verification, answered at run time from GSC_HTML_FILE / YANDEX_HTML_FILE (lib/seo.ts
   verificationFile). next.config.ts rewrites /google<token>.html and /yandex_<token>.html here, so adding the codes
   takes an env change and a restart, not a rebuild. Any other name is a plain 404. */
import { verificationFile } from '@/lib/seo';

export const dynamic = 'force-dynamic';

export async function GET(_req: Request, { params }: { params: Promise<{ name: string }> }) {
  const { name } = await params;
  const body = verificationFile(name);
  if (body === null) return new Response('Not found', { status: 404, headers: { 'content-type': 'text/plain; charset=utf-8' } });
  return new Response(body, { headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' } });
}
