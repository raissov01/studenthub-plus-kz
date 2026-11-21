-- In-app book reader (internal/reader, FEATURE_READER, docs/READER.md): a student's own marks on the library's
-- books and where they stopped. Nothing is written into the PDF; the files stay as they are under /files/swr/.
-- All additive: new tables only.
--
-- * reader_annotations: one mark (highlight, ink stroke group, sticky note, bookmark) on one page of one book.
--   `id` is made on the device (a random id), so a batch sent twice from the offline queue changes nothing;
--   `rev` is the device's edit time (ms) and an older rev never overwrites a newer one. A deletion keeps a
--   tombstone (`deleted`) for other devices to see, and is purged by the next write after 30 days.
-- * reader_progress: the last page, zoom and mode per student and book («Менің кітаптарым»).
-- `file_id` is the library file's id: the Telegram message id that prefixes its served name ("374" for
-- /files/swr/374_IELTS-Trainer.pdf).

create table reader_annotations (
  user_id    bigint not null references users(id) on delete cascade,
  file_id    text not null check (file_id ~ '^[0-9]{1,12}$'),
  id         text not null check (id ~ '^[A-Za-z0-9_-]{8,40}$'),
  page       int not null check (page between 1 and 20000),
  kind       text not null check (kind in ('highlight', 'ink', 'note', 'bookmark')),
  color      text check (color is null or color in ('yellow', 'green', 'blue', 'pink', 'red', 'black', 'violet')),
  data       jsonb not null default '{}' check (jsonb_typeof(data) = 'object' and octet_length(data::text) <= 65536),
  rev        bigint not null check (rev > 0),
  deleted    boolean not null default false,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  primary key (user_id, file_id, id)
);
create index reader_annotations_live on reader_annotations (user_id, file_id) where not deleted;

create table reader_progress (
  user_id    bigint not null references users(id) on delete cascade,
  file_id    text not null check (file_id ~ '^[0-9]{1,12}$'),
  page       int not null check (page between 1 and 20000),
  pages      int check (pages is null or pages between 1 and 20000),
  zoom       real not null default 1 check (zoom between 0.25 and 6),
  mode       text not null default 'page' check (mode in ('page', 'text')),
  updated_at timestamptz not null default now(),
  primary key (user_id, file_id)
);
create index reader_progress_recent on reader_progress (user_id, updated_at desc);

alter table reader_annotations enable row level security;
alter table reader_progress enable row level security;
revoke all on reader_annotations, reader_progress from app_user;
grant select, insert, update, delete on reader_annotations, reader_progress to app_user;
create policy reader_annotations_own on reader_annotations for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
create policy reader_progress_own on reader_progress for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
