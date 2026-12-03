'use client';
import { useApp } from '@/components/app';
import { Empty } from '@/components/ui';

/* A screen threw while rendering: the frame (header, tab bar) stays, only the screen is replaced by this notice.
   The error itself reaches the server through ClientErrorReporter (React reports a caught render error to window). */
export default function ScreenError({ reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const { tt, go } = useApp();
  return (
    <Empty icon="info" action={
      <>
        <button className="btn" type="button" onClick={reset}>{tt('Қайта көру', 'Попробовать снова')}</button>
        <button className="btn secondary" type="button" onClick={() => { go('home'); reset(); }}>{tt('Бүгінге өту', 'Перейти к «Сегодня»')}</button>
      </>
    }>
      <span role="heading" aria-level={1}>{tt('Бұл бет ашылмады.', 'Эта страница не открылась.')}</span>
      <br />{tt('Бір нәрсе дұрыс жұмыс істемеді. Қайта көріңіз, болмаса басты бетке өтіңіз.', 'Что-то пошло не так. Попробуйте снова или вернитесь на главную.')}
    </Empty>
  );
}
