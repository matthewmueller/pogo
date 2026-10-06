-- each kind of association that includes are derived from
create table orgs (
  id serial primary key not null,
  name text not null
);

create table members (
  id serial primary key not null,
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
  id serial primary key not null,
  member_id integer not null unique references members (id) on delete cascade,
  bio text not null
);

create table projects (
  id serial primary key not null,
  org_id integer not null references orgs (id) on delete cascade,
  slug text not null
);

-- foreign keys named for a role, two of them to the same table
create table lanes (
  id serial primary key not null,
  project_id integer not null references projects (id) on delete cascade,
  manager_id integer references members (id) on delete set null,
  reviewer_id integer references members (id) on delete set null,
  name text not null
);

-- a foreign key to its own table
create table cards (
  id serial primary key not null,
  lane_id integer not null references lanes (id) on delete cascade,
  parent_id integer references cards (id) on delete cascade,
  title text not null
);

create table labels (
  id serial primary key not null,
  name text not null
);

-- a join table
create table cards_labels (
  card_id integer not null references cards (id) on delete cascade,
  label_id integer not null references labels (id) on delete cascade,
  primary key (card_id, label_id)
);

-- a join table with extra columns
create table members_projects (
  member_id integer not null references members (id) on delete cascade,
  project_id integer not null references projects (id) on delete cascade,
  role text not null,
  primary key (member_id, project_id)
);

-- comments are copied into the generated docs
comment on table orgs is 'Organizations own projects and have members.';
comment on column projects.slug is 'Short name used in URLs.';
