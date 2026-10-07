-- enums
create type public.TaskState as enum ('todo', 'done');
create type public.report_status as enum ('ASKED', 'SKIP', 'COMPLETE');
create type public.standup_teammate_status as enum ('INVITED', 'ACTIVE', 'INACTIVE');

-- composite types
create type public.pair as (a int32, b text);

-- functions
create function public.citext(bool) returns text language internal;
create function public.citext(char(1)) returns text language internal;
-- unresolved: public.citext;
create function public.citext_cmp(text, text) returns int32 language c;
create function public.citext_eq(text, text) returns bool language c;
create function public.citext_ge(text, text) returns bool language c;
create function public.citext_gt(text, text) returns bool language c;
create function public.citext_hash(text) returns int32 language c;
create function public.citext_hash_extended(text, int64) returns int64 language c;
create function public.citext_larger(text, text) returns text language c;
create function public.citext_le(text, text) returns bool language c;
create function public.citext_lt(text, text) returns bool language c;
create function public.citext_ne(text, text) returns bool language c;
create function public.citext_pattern_cmp(text, text) returns int32 language c;
create function public.citext_pattern_ge(text, text) returns bool language c;
create function public.citext_pattern_gt(text, text) returns bool language c;
create function public.citext_pattern_le(text, text) returns bool language c;
create function public.citext_pattern_lt(text, text) returns bool language c;
create function public.citext_smaller(text, text) returns text language c;
-- unresolved: public.citextin;
-- unresolved: public.citextout;
-- unresolved: public.citextrecv;
create function public.citextsend(text) returns bytes language internal;
create function public.regexp_match(string text, pattern text) returns text[] language sql;
create function public.regexp_match(string text, pattern text, flags text) returns text[] language sql;
create function public.regexp_matches(string text, pattern text) returns text[] setof language sql;
create function public.regexp_matches(string text, pattern text, flags text) returns text[] setof language sql;
create function public.regexp_replace(string text, pattern text, replacement text) returns text language sql;
create function public.regexp_replace(string text, pattern text, replacement text, flags text) returns text language sql;
create function public.regexp_split_to_array(string text, pattern text) returns text[] language sql;
create function public.regexp_split_to_array(string text, pattern text, flags text) returns text[] language sql;
create function public.regexp_split_to_table(string text, pattern text) returns text setof language sql;
create function public.regexp_split_to_table(string text, pattern text, flags text) returns text setof language sql;
create function public.replace(text, text, text) returns text language sql;
create function public.split_part(text, text, int32) returns text language sql;
create function public.strpos(text, text) returns int32 language sql;
create function public.texticlike(text, text) returns bool language internal;
create function public.texticlike(text, text) returns bool language internal;
create function public.texticnlike(text, text) returns bool language internal;
create function public.texticnlike(text, text) returns bool language internal;
create function public.texticregexeq(text, text) returns bool language internal;
create function public.texticregexeq(text, text) returns bool language internal;
create function public.texticregexne(text, text) returns bool language internal;
create function public.texticregexne(text, text) returns bool language internal;
create function public.translate(text, text, text) returns text language sql;

-- tables
create table public.agents (
  id int32 not null,
  model text not null,
  constraint agents_pkey primary key(id),
  constraint agents_id_fkey foreign key(id) references public.members(id) on delete cascade on update no action not deferrable
);

create table public.backgrounds (
  id int32 not null default nextval('backgrounds_id_seq'::regclass),
  background_id text not null,
  constraint backgrounds_pkey primary key(id),
  constraint backgrounds_background_id_key unique(background_id)
);

create table public.big (
  id int32 not null default nextval('big_id_seq'::regclass),
  large int64 not null,
  constraint big_pkey primary key(id)
);

create table public.blogs (
  name text not null
);

create table public.cards (
  id int32 not null default nextval('cards_id_seq'::regclass),
  lane_id int32 not null,
  parent_id int32,
  title text not null,
  constraint cards_pkey primary key(id),
  constraint cards_lane_id_fkey foreign key(lane_id) references public.lanes(id) on delete cascade on update no action not deferrable,
  constraint cards_parent_id_fkey foreign key(parent_id) references public.cards(id) on delete cascade on update no action not deferrable
);

create table public.cards_labels (
  card_id int32 not null,
  label_id int32 not null,
  constraint cards_labels_pkey primary key(card_id, label_id),
  constraint cards_labels_card_id_fkey foreign key(card_id) references public.cards(id) on delete cascade on update no action not deferrable,
  constraint cards_labels_label_id_fkey foreign key(label_id) references public.labels(id) on delete cascade on update no action not deferrable
);

create table public.convos (
  user text not null,
  intent text,
  slot text,
  state jsonb not null default '{}'::jsonb,
  ttl int32,
  constraint convos_pkey primary key(user)
);

create table public.crons (
  id int32 not null default nextval('crons_id_seq'::regclass),
  job text not null,
  frequency text,
  constraint crons_pkey primary key(id),
  constraint crons_job_key unique(job)
);

create table public.events (
  id int32 not null default nextval('events_id_seq'::regclass),
  time timestamptz,
  constraint events_pkey primary key(id)
);

create table public.exercises (
  id int32 not null default nextval('exercises_id_seq'::regclass),
  distance decimal(5,3) not null,
  constraint exercises_pkey primary key(id)
);

create table public.frame_gotos (
  id int32 not null default nextval('frame_gotos_id_seq'::regclass),
  constraint frame_gotos_pkey primary key(id)
);

create table public.hosts (
  id int64 not null default nextval('hosts_id_seq'::regclass),
  name text not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  crawl_key text,
  crawled_at timestamptz,
  constraint hosts_pkey primary key(id),
  constraint hosts_crawl_key_crawled_at_key unique(crawl_key, crawled_at),
  constraint hosts_name_key unique(name)
);

create table public.inputs (
  id int32 not null default nextval('inputs_id_seq'::regclass),
  in text,
  columns text,
  values text,
  set text,
  row text,
  value text,
  constraint inputs_pkey primary key(id)
);

create table public.intabbrev (
  id int32 not null default nextval('intabbrev_id_seq'::regclass),
  n int32 not null,
  constraint intabbrev_pkey primary key(id)
);

create table public.labels (
  id int32 not null default nextval('labels_id_seq'::regclass),
  name text not null,
  constraint labels_pkey primary key(id)
);

create table public.lanes (
  id int32 not null default nextval('lanes_id_seq'::regclass),
  project_id int32 not null,
  manager_id int32,
  reviewer_id int32,
  name text not null,
  constraint lanes_pkey primary key(id),
  constraint lanes_manager_id_fkey foreign key(manager_id) references public.members(id) on delete set null on update no action not deferrable,
  constraint lanes_project_id_fkey foreign key(project_id) references public.projects(id) on delete cascade on update no action not deferrable,
  constraint lanes_reviewer_id_fkey foreign key(reviewer_id) references public.members(id) on delete set null on update no action not deferrable
);

create table public.log_notes (
  id int32 not null default nextval('log_notes_id_seq'::regclass),
  log_id int32 not null,
  logged_on date not null,
  constraint log_notes_pkey primary key(id),
  constraint log_notes_log_id_logged_on_fkey foreign key(log_id, logged_on) references public.logs(id, logged_on) on delete no action on update no action not deferrable
);

create table public.logs (
  id int32 not null,
  logged_on date not null,
  constraint logs_pkey primary key(id, logged_on)
);
-- unresolved: public.measurements;

create table public.members (
  id int32 not null default nextval('members_id_seq'::regclass),
  org_id int32 not null,
  name text not null,
  constraint members_pkey primary key(id),
  constraint members_org_id_fkey foreign key(org_id) references public.orgs(id) on delete cascade on update no action not deferrable
);

create table public.members_projects (
  member_id int32 not null,
  project_id int32 not null,
  role text not null,
  constraint members_projects_pkey primary key(member_id, project_id),
  constraint members_projects_member_id_fkey foreign key(member_id) references public.members(id) on delete cascade on update no action not deferrable,
  constraint members_projects_project_id_fkey foreign key(project_id) references public.projects(id) on delete cascade on update no action not deferrable
);

create table public.migrate (
  version int64 not null,
  constraint migrate_pkey primary key(version)
);

create table public.orders (
  id int32 not null default nextval('orders_id_seq'::regclass),
  n int32 not null,
  constraint orders_pkey primary key(id)
);

-- Organizations own projects and have members.
create table public.orgs (
  id int32 not null default nextval('orgs_id_seq'::regclass),
  name text not null,
  constraint orgs_pkey primary key(id)
);

create table public.posts (
  id int32 not null default nextval('posts_id_seq'::regclass),
  standup_id int32 not null,
  created_at timestamptz default (now() AT TIME ZONE 'utc'::text),
  constraint posts_pkey primary key(id),
  constraint posts_standup_id_fkey foreign key(standup_id) references public.standups(id) on delete cascade on update cascade not deferrable
);

create table public.profiles (
  id int32 not null default nextval('profiles_id_seq'::regclass),
  member_id int32 not null,
  bio text not null,
  constraint profiles_pkey primary key(id),
  constraint profiles_member_id_key unique(member_id),
  constraint profiles_member_id_fkey foreign key(member_id) references public.members(id) on delete cascade on update no action not deferrable
);

create table public.projects (
  id int32 not null default nextval('projects_id_seq'::regclass),
  org_id int32 not null,
  -- Short name used in URLs.
  slug text not null,
  constraint projects_pkey primary key(id),
  constraint projects_org_id_fkey foreign key(org_id) references public.orgs(id) on delete cascade on update no action not deferrable
);

create table public.questions (
  id int32 not null default nextval('questions_id_seq'::regclass),
  standup_id int32 not null,
  order int16 not null,
  question text not null,
  constraint questions_pkey primary key(id),
  constraint questions_standup_id_order_key unique(standup_id, order),
  constraint questions_standup_id_fkey foreign key(standup_id) references public.standups(id) on delete cascade on update no action not deferrable
);

create table public.rankings (
  id int64 not null default nextval('rankings_id_seq'::regclass),
  host int64,
  harmonic_rank int64 not null,
  harmonic_value float64 not null,
  pagerank_rank int64 not null,
  pagerank_value float64 not null,
  crawled_at timestamptz not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  crawl_key text,
  constraint rankings_pkey primary key(id),
  constraint rankings_crawl_key_crawled_at_key unique(crawl_key, crawled_at),
  constraint rankings_crawled_at_host_key unique(crawled_at, host),
  constraint rankings_host_fkey foreign key(host) references public.hosts(id) on delete cascade on update cascade not deferrable
);

create table public.report_histories (
  id int32 not null default nextval('report_histories_id_seq'::regclass),
  statuses create type public.report_status as enum ('ASKED', 'SKIP', 'COMPLETE')[] not null,
  previous create type public.report_status as enum ('ASKED', 'SKIP', 'COMPLETE')[],
  constraint report_histories_pkey primary key(id)
);

create table public.reports (
  id int32 not null default nextval('reports_id_seq'::regclass),
  teammate_id int32 not null,
  standup_id int32 not null,
  post_id int32,
  status create type public.report_status as enum ('ASKED', 'SKIP', 'COMPLETE') not null default 'ASKED'::report_status,
  timestamp int32 not null default nextval('reports_timestamp_seq'::regclass),
  constraint reports_pkey primary key(id),
  constraint reports_teammate_id_post_id_key unique(teammate_id, post_id),
  constraint reports_post_id_fkey foreign key(post_id) references public.posts(id) on delete cascade on update cascade not deferrable,
  constraint reports_standup_id_fkey foreign key(standup_id) references public.standups(id) on delete cascade on update no action not deferrable,
  constraint reports_teammate_id_fkey foreign key(teammate_id) references public.teammates(id) on delete cascade on update no action not deferrable
);

create table public.sessions (
  id text not null,
  data bytes not null,
  expiry int64 not null,
  constraint sessions_pkey primary key(id)
);

create table public.standups (
  id int32 not null default nextval('standups_id_seq'::regclass),
  team_id int32 not null,
  name text not null,
  channel text not null,
  time text not null,
  timezone text not null,
  constraint standups_pkey primary key(id),
  constraint standups_channel_key unique(channel),
  constraint standups_team_id_name_key unique(team_id, name),
  constraint standups_team_id_fkey foreign key(team_id) references public.teams(id) on delete cascade on update no action not deferrable
);

create table public.standups_teammates (
  id int32 not null default nextval('standups_teammates_id_seq'::regclass),
  standup_id int32 not null,
  teammate_id int32 not null,
  status create type public.standup_teammate_status as enum ('INVITED', 'ACTIVE', 'INACTIVE') not null,
  time time not null,
  owner bool not null default false,
  constraint standups_teammates_pkey primary key(id),
  constraint standups_teammates_standup_id_teammate_id_key unique(standup_id, teammate_id),
  constraint standups_teammates_standup_id_fkey foreign key(standup_id) references public.standups(id) on delete no action on update no action not deferrable,
  constraint standups_teammates_teammate_id_fkey foreign key(teammate_id) references public.teammates(id) on delete no action on update no action not deferrable
);
-- unresolved: public.tasks;

create table public.teammates (
  id int32 not null default nextval('teammates_id_seq'::regclass),
  team_id int32 not null,
  slack_id text not null,
  username text not null,
  first_name text,
  last_name text,
  email text,
  avatar text,
  timezone text not null,
  constraint teammates_pkey primary key(id),
  constraint teammates_slack_id_key unique(slack_id),
  constraint teammates_team_id_fkey foreign key(team_id) references public.teams(id) on delete cascade on update no action not deferrable
);

create table public.teams (
  id int32 not null default nextval('teams_id_seq'::regclass),
  token int32 not null,
  team_name text not null,
  scope text[] not null default '{}'::text[],
  email text,
  stripe_id text,
  active bool not null default true,
  free_teammates int32 not null default 4,
  cost_per_user int32 not null default 1,
  constraint teams_pkey primary key(id),
  constraint teams_token_key unique(token)
);

create table public.types (
  id int32 not null default nextval('types_id_seq'::regclass),
  table text not null,
  constraint types_pkey primary key(id),
  constraint types_table_key unique(table)
);

create table public.variable_notes (
  id int32 not null default nextval('variable_notes_id_seq'::regclass),
  variable_name text not null,
  variable_key text not null,
  note text not null,
  constraint variable_notes_pkey primary key(id),
  constraint variable_notes_variable_name_variable_key_fkey foreign key(variable_name, variable_key) references public.variables(name, key) on delete cascade on update no action not deferrable
);

create table public.variables (
  name text not null,
  key text not null,
  value text not null,
  email text not null,
  count int32 not null,
  constraint variables_pkey primary key(name, key),
  constraint variables_value_email_key unique(value, email)
);

create table public.wd_topics (
  id text not null,
  aliases text[] not null default '{}'::text[],
  constraint wd_topics_pkey primary key(id)
);
