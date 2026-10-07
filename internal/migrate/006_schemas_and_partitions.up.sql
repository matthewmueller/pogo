-- a mixed-case enum, whose name format_type quotes
create type "TaskState" as enum ('todo', 'done');

-- a schema that isn't on the search path
create schema if not exists hidden;
create type hidden.color as enum ('red', 'blue');
create table hidden.users (
  id serial primary key not null
);

create table tasks (
  id serial primary key not null,
  state "TaskState" not null default 'todo',
  color hidden.color,
  owner_id integer references hidden.users (id)
);

-- a partitioned table and a foreign key that references it
create table logs (
  id integer not null,
  logged_on date not null,
  primary key (id, logged_on)
) partition by range (logged_on);

create table logs_2026 partition of logs for values from ('2026-01-01') to ('2027-01-01');

create table log_notes (
  id serial primary key not null,
  log_id integer not null,
  logged_on date not null,
  foreign key (log_id, logged_on) references logs (id, logged_on)
);
