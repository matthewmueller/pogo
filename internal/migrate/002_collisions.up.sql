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

-- type is a keyword, so its package is types, and the key's param can't
-- shadow the table variable
create table types (
  id serial primary key not null,
  "table" text not null unique
);
