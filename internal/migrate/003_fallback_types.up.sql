-- types without a Go type, which fall back to string
create type pair as (a integer, b text);

create table measurements (
  id serial primary key not null,
  ratio real not null,
  duration interval,
  location point,
  pair pair
);
