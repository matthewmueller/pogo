
-- tables
create table accounts (
  id int32 not null,
  email text not null,
  handle text not null,
  deleted_at timestamp,
  uuid uuid,
  balance decimal,
  avatar bytes,
  nickname varchar(20),
  born_on date,
  constraint accounts_pkey primary key(id),
  constraint accounts_email unique(email)
);

create table agents (
  id int32 not null,
  model text not null,
  constraint agents_pkey primary key(id),
  constraint agents_id_fkey foreign key(id) references members(id) on delete cascade on update no action
);

create table big (
  id int32 not null,
  large int64 not null,
  constraint big_pkey primary key(id)
);

create table blogs (
  id int32 not null,
  name text not null,
  url text,
  active bool not null default false,
  constraint blogs_pkey primary key(id),
  constraint blogs_url_key unique(url)
);

create table cards (
  id int32 not null,
  lane_id int32 not null,
  parent_id int32,
  title text not null,
  constraint cards_pkey primary key(id),
  constraint cards_lane_id_fkey foreign key(lane_id) references lanes(id) on delete cascade on update no action,
  constraint cards_parent_id_fkey foreign key(parent_id) references cards(id) on delete cascade on update no action
);

create table cards_labels (
  card_id int32 not null,
  label_id int32 not null,
  constraint cards_labels_pkey primary key(card_id, label_id),
  constraint cards_labels_card_id_fkey foreign key(card_id) references cards(id) on delete cascade on update no action,
  constraint cards_labels_label_id_fkey foreign key(label_id) references labels(id) on delete cascade on update no action
);

create table convos (
  user text,
  intent text,
  slot text,
  state json not null default '{}',
  ttl int32,
  constraint convos_pkey primary key(user)
);

create table crons (
  id int32 not null,
  job text not null,
  frequency text,
  constraint crons_pkey primary key(id),
  constraint crons_job_key unique(job)
);

create table documents (
  id int32 not null,
  title text not null,
  slug text,
  constraint documents_pkey primary key(id),
  constraint documents_title_key unique(title)
);

create table events (
  id int32 not null,
  time timestamp,
  constraint events_pkey primary key(id)
);

create table exercises (
  id int32 not null,
  distance decimal(5,3) not null,
  constraint exercises_pkey primary key(id)
);

create table frame_gotos (
  id int32 not null,
  constraint frame_gotos_pkey primary key(id)
);

create table hosts (
  id int32 not null,
  name text not null,
  created_at timestamp not null default current_timestamp,
  updated_at timestamp not null default current_timestamp,
  crawl_key text,
  crawled_at timestamp,
  constraint hosts_pkey primary key(id),
  constraint hosts_crawl_key_crawled_at_key unique(crawl_key, crawled_at),
  constraint hosts_name_key unique(name)
);

create table inputs (
  id int32 not null,
  in text,
  columns text,
  values text,
  set text,
  row text,
  value text,
  constraint inputs_pkey primary key(id)
);

create table labels (
  id int32 not null,
  name text not null,
  constraint labels_pkey primary key(id)
);

create table lanes (
  id int32 not null,
  project_id int32 not null,
  manager_id int32,
  reviewer_id int32,
  name text not null,
  constraint lanes_pkey primary key(id),
  constraint lanes_manager_id_fkey foreign key(manager_id) references members(id) on delete set null on update no action,
  constraint lanes_project_id_fkey foreign key(project_id) references projects(id) on delete cascade on update no action,
  constraint lanes_reviewer_id_fkey foreign key(reviewer_id) references members(id) on delete set null on update no action
);
-- unresolved: measurements;

create table members (
  id int32 not null,
  org_id int32 not null,
  name text not null,
  constraint members_pkey primary key(id),
  constraint members_org_id_fkey foreign key(org_id) references orgs(id) on delete cascade on update no action
);

create table members_projects (
  member_id int32 not null,
  project_id int32 not null,
  role text not null,
  constraint members_projects_pkey primary key(member_id, project_id),
  constraint members_projects_member_id_fkey foreign key(member_id) references members(id) on delete cascade on update no action,
  constraint members_projects_project_id_fkey foreign key(project_id) references projects(id) on delete cascade on update no action
);

create table migrate (
  version int32 not null
);

create table orgs (
  id int32 not null,
  name text not null,
  constraint orgs_pkey primary key(id)
);

create table posts (
  id int32 not null,
  blog_id int32 not null,
  title text not null,
  slug text not null,
  created_at timestamp default current_timestamp,
  constraint posts_pkey primary key(id),
  constraint posts_blog_id_slug_key unique(blog_id, slug),
  constraint posts_blog_id_fkey foreign key(blog_id) references blogs(id) on delete cascade on update cascade
);

create table profiles (
  id int32 not null,
  member_id int32 not null,
  bio text not null,
  constraint profiles_pkey primary key(id),
  constraint profiles_member_id_key unique(member_id),
  constraint profiles_member_id_fkey foreign key(member_id) references members(id) on delete cascade on update no action
);

create table projects (
  id int32 not null,
  org_id int32 not null,
  slug text not null,
  constraint projects_pkey primary key(id),
  constraint projects_org_id_fkey foreign key(org_id) references orgs(id) on delete cascade on update no action
);

create table questions (
  id int32 not null,
  standup_id int32 not null,
  order int16 not null,
  question text not null,
  constraint questions_pkey primary key(id),
  constraint questions_standup_id_order_key unique(standup_id, order),
  constraint questions_standup_id_fkey foreign key(standup_id) references standups(id) on delete cascade on update no action
);

create table rankings (
  id int32 not null,
  host int32,
  harmonic_rank int64 not null,
  harmonic_value float64 not null,
  crawled_at timestamp not null,
  constraint rankings_pkey primary key(id),
  constraint rankings_crawled_at_host_key unique(crawled_at, host),
  constraint rankings_host_fkey foreign key(host) references hosts(id) on delete cascade on update cascade
);

create table reports (
  id int32 not null,
  teammate_id int32 not null,
  standup_id int32 not null,
  post_id int32,
  status text not null default 'ASKED',
  constraint reports_pkey primary key(id),
  constraint reports_teammate_id_post_id_key unique(teammate_id, post_id),
  constraint reports_post_id_fkey foreign key(post_id) references posts(id) on delete cascade on update cascade,
  constraint reports_standup_id_fkey foreign key(standup_id) references standups(id) on delete cascade on update no action,
  constraint reports_teammate_id_fkey foreign key(teammate_id) references teammates(id) on delete cascade on update no action
);

create table sessions (
  id text not null,
  data bytes not null,
  expiry int64 not null,
  constraint sessions_pkey primary key(id)
);

create table standups (
  id int32 not null,
  team_id int32 not null,
  name text not null,
  channel text not null,
  time text not null,
  timezone text not null,
  constraint standups_pkey primary key(id),
  constraint standups_channel_key unique(channel),
  constraint standups_team_id_name_key unique(team_id, name),
  constraint standups_team_id_fkey foreign key(team_id) references teams(id) on delete cascade on update no action
);

create table standups_teammates (
  id int32 not null,
  standup_id int32 not null,
  teammate_id int32 not null,
  status text not null,
  time time not null,
  owner bool not null default false,
  constraint standups_teammates_pkey primary key(id),
  constraint standups_teammates_standup_id_teammate_id_key unique(standup_id, teammate_id),
  constraint standups_teammates_standup_id_fkey foreign key(standup_id) references standups(id) on delete no action on update no action,
  constraint standups_teammates_teammate_id_fkey foreign key(teammate_id) references teammates(id) on delete no action on update no action
);

create table teammates (
  id int32 not null,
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
  constraint teammates_team_id_fkey foreign key(team_id) references teams(id) on delete cascade on update no action
);

create table teams (
  id int32 not null,
  token int32 not null,
  team_name text not null,
  scope json not null default '[]',
  email text,
  stripe_id text,
  active bool not null default true,
  free_teammates int32 not null default 4,
  cost_per_user int32 not null default 1,
  constraint teams_pkey primary key(id),
  constraint teams_token_key unique(token)
);

create table variable_notes (
  id int32 not null,
  variable_name text not null,
  variable_key text not null,
  note text not null,
  constraint variable_notes_pkey primary key(id),
  constraint variable_notes_variable_name_variable_key_fkey foreign key(variable_name, variable_key) references variables(name, key) on delete cascade on update no action
);

create table variables (
  name text not null,
  key text not null,
  value text not null,
  email text not null,
  count int32 not null,
  constraint variables_pkey primary key(name, key),
  constraint variables_value_email_key unique(value, email)
);
