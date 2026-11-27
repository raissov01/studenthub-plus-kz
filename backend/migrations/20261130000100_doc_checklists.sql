-- «Құжаттарды дайындау» (internal/doccheck, docs/DOCCHECK.md): the server copy of a signed-in student's document
-- checklists. The device keeps the working copy (frontend AppState.docChecks); this table lets the lists follow the
-- account to another device. It holds only what the student ticked: the list key ('prog-<programme>' or
-- 'opp-<opportunity id>'), a title copy, the ticked item keys, the item count, an optional own target date and the
-- moment of the last change (the device's clock, for merging). No document contents, no files.
-- Nothing here sends anything: reminders stay the opt-in `reminders` rows («Дедлайнды еске сал»).
-- Additive: a new table only. Deleting the account deletes the rows (cascade).

create table doc_checklists (
  user_id    bigint not null references users(id) on delete cascade,
  list_key   text not null check (list_key ~ '^(prog|opp)-[A-Za-z0-9_.-]{1,80}$'),
  title      text not null check (char_length(title) between 1 and 200),
  title_ru   text not null check (char_length(title_ru) between 1 and 200),
  done       text[] not null default '{}' check (cardinality(done) <= 60),
  total      smallint not null default 0 check (total between 0 and 60),
  deadline   date,
  changed_at timestamptz not null,
  updated_at timestamptz not null default now(),
  primary key (user_id, list_key)
);

alter table doc_checklists enable row level security;
-- the student reads, writes and deletes only their own rows
grant select, insert, delete on doc_checklists to app_user;
grant update (title, title_ru, done, total, deadline, changed_at, updated_at) on doc_checklists to app_user;
create policy doc_checklists_own on doc_checklists for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
