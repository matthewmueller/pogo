-- arrays of enums, which pgx can't encode or decode as is
create table report_histories (
  id serial primary key not null,
  statuses report_status[] not null,
  previous report_status[]
);
