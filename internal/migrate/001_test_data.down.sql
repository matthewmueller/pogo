drop table if exists sessions;
drop table if exists wd_topics;
drop table if exists rankings;
drop table if exists hosts;
drop table if exists frame_gotos;
drop table if exists backgrounds;
drop table if exists orders;
drop table if exists intabbrev;
drop table if exists big;
drop table if exists variables;
drop table if exists exercises;
drop table if exists events;
drop table if exists convos;
drop table if exists blogs;
drop table if exists crons;
drop table if exists standups_teammates;
drop table if exists reports;
drop table if exists posts;
drop table if exists questions;
drop table if exists standups;
drop table if exists teammates;
drop table if exists teams;

drop type if exists standup_teammate_status;
drop type if exists report_status;

drop extension if exists citext;
