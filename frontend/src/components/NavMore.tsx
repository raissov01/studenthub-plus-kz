'use client';
/* The collapsed «Тағы» group at the end of a hub's list (sidebar, phone menu, hub page) and the collapsed groups of
   the admin list: a button with aria-expanded / aria-controls and the list it opens. The choice is remembered per
   device (lib/stored-open.ts); the group that holds the current page opens by itself without being remembered. */
import { useId, useState, type ReactNode } from 'react';
import { Icon } from '@/components/ui';
import { useStoredOpen } from '@/lib/stored-open';

export function NavMore({ id, label, current = false, className = '', listClass = '', children }: {
  /** storage key, unique per group */
  id: string;
  label: string;
  /** the current page is in this group: open it */
  current?: boolean;
  className?: string;
  listClass?: string;
  children: ReactNode;
}) {
  const [saved, setSaved] = useStoredOpen(id, false);
  // a click on the group that holds the current page folds it for as long as that page is open (not remembered)
  const [fold, setFold] = useState<{ cur: boolean; open?: boolean }>({ cur: current });
  if (fold.cur !== current) setFold({ cur: current });
  const open = fold.open ?? (saved || current);
  const toggle = () => { if (current) setFold({ cur: current, open: !open }); else setSaved(!open); };
  const listId = `more-${useId().replace(/:/g, '')}`;
  return (
    <div className={`nav-more ${className}`.trim()}>
      <button type="button" className="nav-more-btn" aria-expanded={open} aria-controls={listId} onClick={toggle}>
        <Icon n="chev" s={16} /><span>{label}</span>
      </button>
      {open ? <div className={`nav-more-list ${listClass}`.trim()} id={listId}>{children}</div> : null}
    </div>
  );
}
