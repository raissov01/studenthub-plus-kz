alter table feed_items
  add column channel_delivery_state text not null default 'ready'
    check (channel_delivery_state in ('ready', 'sending', 'retry', 'sent', 'dropped', 'uncertain', 'legacy')),
  add column channel_attempts integer not null default 0 check (channel_attempts >= 0),
  add column channel_attempted_at timestamptz,
  add column channel_next_attempt_at timestamptz,
  add column channel_last_error text;

-- The previous collector committed channel_posted_at before calling Telegram.
-- Keep those markers as a replay fence with a separate, unverified status.
update feed_items set channel_delivery_state = 'legacy' where channel_posted_at is not null;

comment on column feed_items.channel_posted_at is
  'Confirmed Telegram acceptance when channel_delivery_state is sent. Legacy values were written before sending.';
