-- Runs whole in each database every-database.sh lists, in one transaction.
-- Try it on one database in a pgterm tab first.
--
-- A check (fine in READ):
select current_database() as database, current_user;

-- A change (WRITE; mode=try first, then mode=apply). Guard it, so a database
-- that already has it changes 0 rows and shows as SKIPPED:
-- update setting
--    set meta = meta || jsonb_build_object('enabled', true)
--  where name = 'example' and not meta ? 'enabled';
