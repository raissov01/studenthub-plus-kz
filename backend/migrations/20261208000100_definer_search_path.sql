-- Audit 2026-12-04 L18: the two Kaspi readiness helpers were the only SECURITY DEFINER functions whose search_path
-- did not end with pg_temp, so a temporary object could shadow a name they use. Same body, safer path.
alter function cafe_kaspi_ready(bigint) set search_path = public, pg_temp;
alter function print_kaspi_ready(bigint) set search_path = public, pg_temp;
