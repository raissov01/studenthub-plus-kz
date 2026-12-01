'use client';
/* The service tile of the grids («Барлық қызметтер», «Оқу», «Бүгін» pins): an icon over a 1–2 word name (lib/nav.ts
   tileLabel; the full name is the tooltip and the screen's own title). A long press (or right click) pins / unpins it;
   in edit mode a tap does that instead of opening, and the tile says whether it is pinned (aria-pressed). No count badges
   for catalogue sizes (owner rule): a badge is only for unread personal notifications. */
import { useRef, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { usePins } from '@/components/pins';
import { openModule } from '@/components/views/hub';
import { tileLabel, type NavModule } from '@/lib/nav';
import { PIN_MAX } from '@/lib/pins';

const LONG_MS = 550;

/** pin / unpin with a toast that can undo it */
export function usePinToggle(): (x: NavModule) => void {
  const { tt, toast } = useApp();
  const { pins, toggle } = usePins();
  return (x: NavModule) => {
    const was = pins.includes(x.id);
    const name = tt(...x.label);
    if (!toggle(x.id)) { toast(tt(`Ең көбі ${PIN_MAX} бекітуге болады`, `Можно закрепить не больше ${PIN_MAX}`)); return; }
    toast(was ? tt(`«${name}» босатылды`, `«${name}» откреплено`) : tt(`«${name}» бекітілді`, `«${name}» закреплено`),
      { label: tt('Қайтару', 'Отменить'), run: () => { toggle(x.id); } });
  };
}

export function Tile({ x, editing = false, pinned = false, mark = false, onPin }: { x: NavModule; editing?: boolean; pinned?: boolean; mark?: boolean; onPin?: (x: NavModule) => void }) {
  const app = useApp();
  const { tt } = app;
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const fired = useRef(false);
  const full = tt(...x.label);
  const stop = () => { if (timer.current) { clearTimeout(timer.current); timer.current = null; } };
  return (
    <button type="button" className={`svc${editing ? ' svc-edit' : ''}`} data-mod={x.id} data-name={full} title={full}
      aria-pressed={editing ? pinned : undefined}
      onClick={() => {
        if (fired.current) { fired.current = false; return; }
        if (editing) { onPin?.(x); return; }
        openModule(app, x);
      }}
      onPointerDown={e => {
        if (!onPin || editing || e.button !== 0) return;
        fired.current = false;
        stop();
        timer.current = setTimeout(() => { fired.current = true; onPin(x); }, LONG_MS);
      }}
      onPointerUp={stop} onPointerLeave={stop} onPointerCancel={stop}
      onContextMenu={e => { if (!onPin || editing) return; e.preventDefault(); stop(); fired.current = false; onPin(x); }}>
      <span className="svc-ico" aria-hidden="true"><Icon n={x.icon} s={22} />
        {editing ? <span className={`svc-pin${pinned ? ' on' : ''}`}><Icon n={pinned ? 'check' : 'plus'} s={12} /></span>
          : mark ? <span className="svc-pin on" data-pinned><Icon n="check" s={12} /></span> : null}
      </span>
      <span className="svc-label">{tt(...tileLabel(x))}</span>
    </button>
  );
}

export function TileGrid({ children, label, id }: { children: ReactNode; label?: string; id?: string }) {
  return <div className="svc-grid" role="group" aria-label={label} id={id}>{children}</div>;
}
