-- Opportunity notifications are opt-in only.
--  * Deadline reminders already live in `reminders` (one row per student and opportunity, created only when the
--    student asks: «Дедлайнды еске сал» on the site, the reminder link or the «Еске салу» button in the bot).
--    Nothing here changes that table; it keeps its RLS, ON DELETE CASCADE and the data export.
--  * The «new opportunities» digest (weekly digest, alerts of saved searches) is a mass mailing: off by default.
--    Students who turned an alert on for a saved search keep it; everyone else is switched off.
alter table notify_prefs alter column digest set default false;
update notify_prefs p set digest = false
where digest and not exists (select 1 from saved_searches s where s.user_id = p.user_id and s.alerts);
