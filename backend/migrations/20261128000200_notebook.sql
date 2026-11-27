-- «Кітаптан сұра» (internal/notebook, FEATURE_NOTEBOOK, docs/NOTEBOOK.md): answers only from one book, with page
-- citations. All additive: new tables only.
--
-- * notebook_books: one indexed book. A library book (kind 'library', owner_id null, file_id = the library file's
--   id as in reader_*) is shared by every student and indexed once; a student's own upload (kind 'upload') belongs
--   to its owner only (RLS) and its file lives under UPLOAD_DIR/notebook/<stored_name>.
-- * notebook_pages: the text of each page (the PDF's text layer or the vision OCR of a scanned page): the cache that
--   lets an interrupted indexing resume and never pays for the same OCR twice.
-- * notebook_chunks: ~1000-character passages of one page with their embedding (text-embedding-3-small, 512 dims,
--   real[]). Retrieval is cosine similarity in Go over the chosen book only: the production Postgres
--   (postgres:16-alpine) has no pgvector, and one book is at most a few thousand passages (docs/NOTEBOOK.md).
-- The API writes pages and chunks as the connection owner (indexing is server work); students only read them,
-- through RLS, for the books they can see.

create table notebook_books (
  id             bigint generated always as identity primary key,
  kind           text not null check (kind in ('library', 'upload')),
  owner_id       bigint references users(id) on delete cascade,
  file_id        text check (file_id is null or file_id ~ '^[0-9]{1,12}$'),
  stored_name    text check (stored_name is null or stored_name ~ '^[0-9a-f]{32}\.(pdf|txt)$'),
  title          text not null default '' check (length(title) <= 300),
  bytes          bigint not null default 0 check (bytes >= 0),
  pages          int not null default 0 check (pages between 0 and 5000),
  status         text not null default 'pending' check (status in ('pending', 'indexing', 'ready', 'failed')),
  error          text not null default '' check (length(error) <= 300),
  done_pages     int not null default 0,
  attempts       int not null default 0, -- indexing runs since the last success (an upload stops retrying at 3)
  ocr_pages      int not null default 0,
  chunks         int not null default 0,
  embed_tokens   bigint not null default 0,
  ocr_in_tokens  bigint not null default 0,
  ocr_out_tokens bigint not null default 0,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  check ((kind = 'library' and owner_id is null and file_id is not null and stored_name is null)
      or (kind = 'upload' and owner_id is not null and file_id is null and stored_name is not null))
);
create unique index notebook_books_library on notebook_books (file_id) where kind = 'library';
create index notebook_books_owner on notebook_books (owner_id, created_at desc) where owner_id is not null;

create table notebook_pages (
  book_id bigint not null references notebook_books(id) on delete cascade,
  page    int not null check (page between 1 and 5000),
  source  text not null check (source in ('text', 'ocr', 'empty')),
  text    text not null default '' check (length(text) <= 40000),
  primary key (book_id, page)
);

create table notebook_chunks (
  book_id   bigint not null references notebook_books(id) on delete cascade,
  n         int not null check (n >= 0),
  page      int not null check (page between 1 and 5000),
  text      text not null check (length(text) <= 4000),
  embedding real[] not null check (array_length(embedding, 1) between 64 and 3072),
  primary key (book_id, n)
);

alter table notebook_books enable row level security;
alter table notebook_pages enable row level security;
alter table notebook_chunks enable row level security;
revoke all on notebook_books, notebook_pages, notebook_chunks from app_user;
grant select, insert, delete on notebook_books to app_user;
grant select on notebook_pages, notebook_chunks to app_user;
-- a library book is visible to everyone; an upload only to its owner, who alone may add or delete it
create policy notebook_books_read on notebook_books for select to app_user using (owner_id is null or owner_id = app_user_id());
create policy notebook_books_add on notebook_books for insert to app_user with check (kind = 'upload' and owner_id = app_user_id());
create policy notebook_books_del on notebook_books for delete to app_user using (owner_id = app_user_id());
create policy notebook_pages_read on notebook_pages for select to app_user
  using (exists (select 1 from notebook_books b where b.id = book_id and (b.owner_id is null or b.owner_id = app_user_id())));
create policy notebook_chunks_read on notebook_chunks for select to app_user
  using (exists (select 1 from notebook_books b where b.id = book_id and (b.owner_id is null or b.owner_id = app_user_id())));
