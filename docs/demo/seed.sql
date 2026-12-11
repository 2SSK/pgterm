-- Sample data for the README demo (docs/demo/demo.tape).
create table customers (
  id serial primary key,
  name text not null,
  country text,
  plan text not null default 'free',
  created_at timestamptz not null default now()
);
create table orders (
  id serial primary key,
  customer_id int not null references customers,
  total numeric(10,2) not null,
  status text not null default 'paid',
  placed_at timestamptz not null default now()
);
insert into customers (name, country, plan, created_at) values
  ('Ada Lovelace', 'GB', 'pro', now() - interval '320 days'),
  ('Grace Hopper', 'US', 'team', now() - interval '290 days'),
  ('Linus Torvalds', 'FI', 'free', now() - interval '250 days'),
  ('Margaret Hamilton', 'US', 'pro', now() - interval '200 days'),
  ('Ken Thompson', 'US', 'team', now() - interval '180 days'),
  ('Barbara Liskov', 'US', 'pro', now() - interval '150 days'),
  ('Edsger Dijkstra', 'NL', 'free', now() - interval '120 days'),
  ('Radia Perlman', null, 'team', now() - interval '90 days'),
  ('Donald Knuth', 'US', 'pro', now() - interval '60 days'),
  ('Frances Allen', null, 'free', now() - interval '30 days');
insert into orders (customer_id, total, status, placed_at)
select 1 + (i % 10), round((20 + random() * 480)::numeric, 2),
       (array['paid','paid','paid','refunded','pending'])[1 + i % 5],
       now() - (i || ' hours')::interval
from generate_series(1, 200) i;
