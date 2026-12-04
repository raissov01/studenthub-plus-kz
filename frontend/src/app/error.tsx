'use client';
import { useEffect } from 'react';
import { useApp } from '@/components/app';
import { Empty } from '@/components/ui';
import { isChunkLoadError, renderErrorText, reportClientError } from '@/lib/client-errors';

/* A screen threw while rendering: the frame (header, tab bar) stays, only the screen is replaced by this notice.
   With this boundary in place React does not pass the error on to window (Next only logs it), so it is reported here. */
export default function ScreenError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const { tt, go } = useApp();
  useEffect(() => { reportClientError(renderErrorText(error)); }, [error]);
  // a chunk of a newer deploy (or one that failed to download) cannot be fetched again by re-rendering: load the page anew
  const retry = isChunkLoadError(error) ? () => window.location.reload() : reset;
  return (
    <Empty icon="info" action={
      <>
        <button className="btn" type="button" onClick={retry}>{tt('Қайта көру', 'Попробовать снова')}</button>
        <button className="btn secondary" type="button" onClick={() => { go('home'); reset(); }}>{tt('Бүгінге өту', 'Перейти к «Сегодня»')}</button>
      </>
    }>
      <span role="heading" aria-level={1}>{tt('Бұл бет ашылмады.', 'Эта страница не открылась.')}</span>
      <br />{tt('Бір нәрсе дұрыс жұмыс істемеді. Қайта көріңіз, болмаса басты бетке өтіңіз.', 'Что-то пошло не так. Попробуйте снова или вернитесь на главную.')}
    </Empty>
  );
}
