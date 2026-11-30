-- Settings captures this revision before calling Platonus. A disconnect advances it even with no stored link.
alter table users add column platonus_connection_revision bigint not null default 0;
