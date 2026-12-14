-- Runs once when the Docker Postgres volume is first created.
-- A separate database for `make test`, which wipes it on every run.
CREATE DATABASE kantemba360_test;
