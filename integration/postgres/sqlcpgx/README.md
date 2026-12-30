# sqlc + pgx batch fixture

`db` is checked-in output from sqlc v1.30.0 for `queries.sql` and the integration schema, and `blueprints` is seedling-gen's `--pgx-batch --preset-uuid-keys` output for it. The integration tests run the blueprints against PostgreSQL, and a seedling-gen test fails when `blueprints` is out of date. Regenerate both from the repository root:

```sh
sqlc generate -f integration/postgres/sqlcpgx/sqlc.yaml
go run ./cmd/seedling-gen sqlc --pgx-batch --preset-uuid-keys \
  --config integration/postgres/sqlcpgx/sqlc.yaml \
  --pkg blueprints \
  --out integration/postgres/sqlcpgx/blueprints/blueprints.gen.go
```
