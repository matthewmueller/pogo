-- core collaboration tables, ported from the Postgres test schema
create table teams (
  id integer primary key not null,
  token integer unique not null,
  team_name text not null,
  scope json not null default '[]',
  email text collate nocase,
  stripe_id text,
  active boolean not null default true,
  free_teammates integer not null default 4,
  cost_per_user integer not null default 1
);

create table teammates (
  id integer primary key not null,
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
  id integer primary key not null,
  team_id integer not null references teams(id) on delete cascade,
  "name" text not null,
  channel text unique not null,
  "time" text not null,
  timezone text not null,
  unique (team_id, "name")
);

create table questions (
  id integer not null primary key,
  standup_id integer not null references standups(id) on delete cascade,
  "order" smallint not null,
  question text not null,
  unique (standup_id, "order")
);

create table reports (
  id integer primary key not null,
  teammate_id integer not null references teammates(id) on delete cascade,
  standup_id integer not null references standups(id) on delete cascade,
  post_id integer references posts(id) on delete cascade on update cascade,
  "status" text not null default 'ASKED' check ("status" in ('ASKED', 'SKIP', 'COMPLETE')),
  unique (teammate_id, post_id)
);

create table standups_teammates (
  id integer not null primary key,
  standup_id integer not null references standups(id),
  teammate_id integer not null references teammates(id),
  "status" text not null check ("status" in ('INVITED', 'ACTIVE', 'INACTIVE')),
  "time" time not null,
  owner boolean not null default false,
  unique (standup_id, teammate_id)
);

-- support tables
create table crons (
  id integer not null primary key,
  "job" text unique not null,
  frequency text
);

create table convos (
  "user" text primary key,
  "intent" text,
  "slot" text,
  "state" json not null default '{}',
  "ttl" int
);

create table events (
  id integer not null primary key,
  "time" datetime
);

create table exercises (
  id integer primary key not null,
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
  id integer primary key not null,
  large bigint not null
);

create table frame_gotos (
  id integer primary key not null
);

create table hosts (
  id integer primary key not null,
  name text not null unique,
  created_at datetime not null default current_timestamp,
  updated_at datetime not null default current_timestamp,
  crawl_key text,
  crawled_at datetime,
  unique (crawl_key, crawled_at)
);

create table rankings (
  id integer primary key not null,
  host integer references hosts(id) on delete cascade on update cascade,
  harmonic_rank bigint not null,
  harmonic_value float not null,
  crawled_at datetime not null,
  unique (crawled_at, host)
);

create table sessions (
  id text primary key not null,
  data blob not null,
  expiry bigint not null
);

-- names that collide with identifiers in the generated code
create table inputs (
  id integer primary key not null,
  "in" text,
  "columns" text,
  "values" text,
  "set" text,
  "row" text,
  "value" text
);

-- types without a Go type, which fall back to string
create table measurements (
  id integer primary key not null,
  ratio real not null,
  location geometry,
  anything
);

-- a foreign key with more than one column
create table variable_notes (
  id integer primary key not null,
  variable_name text not null,
  variable_key text not null,
  note text not null,
  foreign key (variable_name, variable_key) references variables (name, key) on delete cascade
);

-- each kind of association that includes are derived from
create table orgs (
  id integer primary key not null,
  name text not null
);

create table members (
  id integer primary key not null,
  org_id integer not null references orgs (id) on delete cascade,
  name text not null
);

-- has one through a primary key that's also a foreign key
create table agents (
  id integer primary key not null references members (id) on delete cascade,
  model text not null
);

-- has one through a unique foreign key
create table profiles (
  id integer primary key not null,
  member_id integer not null unique references members (id) on delete cascade,
  bio text not null
);

create table projects (
  id integer primary key not null,
  org_id integer not null references orgs (id) on delete cascade,
  slug text not null
);

-- foreign keys named for a role, two of them to the same table
create table lanes (
  id integer primary key not null,
  project_id integer not null references projects (id) on delete cascade,
  manager_id integer references members (id) on delete set null,
  reviewer_id integer references members (id) on delete set null,
  name text not null
);

-- a foreign key to its own table
create table cards (
  id integer primary key not null,
  lane_id integer not null references lanes (id) on delete cascade,
  parent_id integer references cards (id) on delete cascade,
  title text not null
);

create table labels (
  id integer primary key not null,
  name text not null
);

-- a join table
create table cards_labels (
  card_id integer not null references cards (id) on delete cascade,
  label_id integer not null references labels (id) on delete cascade,
  primary key (card_id, label_id)
) without rowid;

-- a join table with extra columns
create table members_projects (
  member_id integer not null references members (id) on delete cascade,
  project_id integer not null references projects (id) on delete cascade,
  role text not null,
  primary key (member_id, project_id)
);

-- tables from pogo v1's SQLite tests
create table blogs (
  id integer primary key not null,
  name text not null,
  url text unique,
  active boolean not null default false
);

create table posts (
  id integer primary key not null,
  blog_id integer not null references blogs on delete cascade on update cascade,
  title text not null,
  slug text not null,
  created_at datetime default current_timestamp,
  unique (blog_id, slug)
);

-- a table without a primary key
create table migrate (
  version integer not null
);

create table documents (
  id integer not null primary key autoincrement,
  title text unique not null,
  -- a generated column
  slug text generated always as (lower(replace(title, ' ', '-'))) stored
);

-- a virtual table, whose shadow tables (e.g. documents_fts_data) are skipped
create virtual table documents_fts using fts5 (
  title,
  content = 'documents',
  content_rowid = 'id'
);

-- a unique index identifies rows like a unique constraint, but not when it's
-- partial or on an expression
create table accounts (
  id integer primary key not null,
  email text not null,
  handle text not null,
  deleted_at datetime,
  uuid uuid,
  balance numeric,
  avatar blob,
  nickname varchar(20),
  born_on date
);
create unique index accounts_email on accounts (email);
create unique index accounts_handle on accounts (handle) where deleted_at is null;
create unique index accounts_lower_email on accounts (lower(email));
