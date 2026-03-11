create extension if not exists citext;

-- enums
create type report_status as enum ('ASKED', 'SKIP', 'COMPLETE');
create type standup_teammate_status as enum ('INVITED', 'ACTIVE', 'INACTIVE');

-- core collaboration tables
create table teams (
  id serial primary key not null,
  token integer unique not null,
  team_name text not null,
  scope text[] not null default '{}',
  email citext,
  stripe_id text,
  active boolean not null default true,
  free_teammates integer not null default 4,
  cost_per_user integer not null default 1
);

create table teammates (
  id serial primary key not null,
  team_id integer not null references teams(id) on delete cascade,
  slack_id text unique not null,
  username text not null,
  first_name text,
  last_name text,
  email text,
  avatar text,
  timezone text not null
);

create table standups (
  id serial primary key not null,
  team_id integer not null references teams(id) on delete cascade,
  "name" text not null,
  channel text unique not null,
  "time" text not null,
  timezone text not null,
  unique (team_id, "name")
);

create table questions (
  id serial not null primary key,
  standup_id integer not null references standups(id) on delete cascade,
  "order" smallint not null,
  question text not null,
  unique (standup_id, "order")
);

create table posts (
  id serial primary key,
  standup_id integer not null references standups(id) on delete cascade on update cascade,
  created_at timestamp with time zone default (now() at time zone 'utc')
);

create table reports (
  id serial primary key not null,
  teammate_id integer not null references teammates(id) on delete cascade,
  standup_id integer not null references standups(id) on delete cascade,
  post_id integer references posts(id) on delete cascade on update cascade,
  unique (teammate_id, post_id),
  "status" report_status not null default 'ASKED',
  "timestamp" serial not null
);

create table standups_teammates (
  id serial not null primary key,
  standup_id integer not null references standups(id),
  teammate_id integer not null references teammates(id),
  unique (standup_id, teammate_id),
  "status" standup_teammate_status not null,
  "time" time without time zone not null,
  owner boolean not null default false
);

-- support tables
create table crons (
  id serial not null primary key,
  "job" text unique not null,
  frequency text
);

create table blogs (
  name text not null
);

create table convos (
  "user" text primary key,
  "intent" text,
  "slot" text,
  "state" jsonb not null default '{}'::jsonb,
  "ttl" int
);

create table events (
  id serial not null primary key,
  "time" timestamp with time zone
);

create table exercises (
  id serial primary key not null,
  distance decimal(5, 3) not null
);

create table variables (
  name text not null,
  key text not null,
  value text not null,
  email text not null,
  count integer not null,
  primary key (name, key),
  unique (value, email)
);

create table big (
  id serial primary key not null,
  large bigint not null
);

create table intabbrev (
  id serial primary key not null,
  n int not null
);

create table orders (
  id serial primary key not null,
  n int not null
);

create table backgrounds (
  id serial primary key not null,
  background_id text not null unique
);

create table frame_gotos (
  id serial primary key not null
);

create table hosts (
  id bigserial primary key not null,
  name text not null unique,
  created_at timestamp with time zone not null default now(),
  updated_at timestamp with time zone not null default now(),
  crawl_key text,
  crawled_at timestamp with time zone,
  unique (crawl_key, crawled_at)
);

create table rankings (
  id bigserial primary key not null,
  host bigint references hosts(id) on delete cascade on update cascade,
  harmonic_rank bigint not null,
  harmonic_value float not null,
  pagerank_rank bigint not null,
  pagerank_value float not null,
  crawled_at timestamp with time zone not null,
  created_at timestamp with time zone not null default now(),
  updated_at timestamp with time zone not null default now(),
  crawl_key text,
  unique (crawled_at, host),
  unique (crawl_key, crawled_at)
);

create table wd_topics (
  id text primary key,
  aliases text[] not null default '{}'
);

create table sessions (
  id text primary key,
  data bytea not null,
  expiry bigint not null
);
