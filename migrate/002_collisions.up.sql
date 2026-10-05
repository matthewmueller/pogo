-- names that collide with identifiers in the generated code
create table inputs (
  id serial primary key not null,
  "in" text,
  "columns" text,
  "values" text,
  "set" text,
  "row" text,
  "value" text
);
