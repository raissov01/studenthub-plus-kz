'use client';
/* «Жүктеу» for a library file (/files/*, signed-in accounts only; files.ts). A real link (href, download) so it reads
   and focuses as one, but the click is always handled here: signed out → onSignIn, signed in → downloadFile (a plain
   browser download with a cookie session, fetch + blob with the Mini App's Bearer token). */
import { useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { useAccount } from '@/lib/account';
import { downloadFile } from './files';

export function FileLink({ url, className, id, children, onSignIn }: {
  url: string; className?: string; id?: string; children: ReactNode;
  /** no session, or the session ran out (the server answered 401) */
  onSignIn: () => void;
}) {
  const { tt, toast } = useApp();
  const acc = useAccount();
  const [busy, setBusy] = useState(false);
  return (
    <a className={className} id={id} href={url} download aria-busy={busy || undefined} onClick={e => {
      e.preventDefault();
      if (busy) return;
      if (!acc.user) { onSignIn(); return; }
      setBusy(true);
      void downloadFile(url).then(a => {
        if (a === 'signin') onSignIn();
        else if (a === 'restricted') toast(tt('Аккаунтыңыз шектелген: кітапхана файлдары уақытша жабық.', 'Ваш аккаунт ограничен: файлы библиотеки временно недоступны.'));
        else if (a === 'error') toast(tt('Файлды жүктеу мүмкін болмады. Қайталап көріңіз.', 'Не удалось скачать файл. Попробуйте ещё раз.'));
      }).finally(() => setBusy(false));
    }}>{children}</a>
  );
}
