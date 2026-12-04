-- Social feed: the admin's note to the student on an appeal decision (docs/SOCIAL.md → «Модерация түбіртегі»).
--
-- * social_appeals.decision_note: optional, at most 500 characters, sent in the author's receipt and listed in the
--   student's «My data» export; the admins' appeals list shows it on decided appeals.
-- * an index for the decided appeals, newest decision first (GET /api/admin/social/appeals?status=decided).

alter table social_appeals add column decision_note text check (decision_note is null or char_length(decision_note) <= 500);
create index social_appeals_decided on social_appeals (decided_at desc, id desc) where status <> 'open';
