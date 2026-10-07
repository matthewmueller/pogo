-- a foreign key with more than one column
create table variable_notes (
  id serial primary key not null,
  variable_name text not null,
  variable_key text not null,
  note text not null,
  foreign key (variable_name, variable_key) references variables (name, key) on delete cascade
);
