package db

import (
	"fmt"

	"github.com/jackc/pgx/v5"
)

// connConfig parses dsn and turns Postgres's JIT compiler off for the
// connection, unless dsn sets jit itself (jit=on brings it back).
//
// Why: the planner prices some correlated subqueries per row, so an
// ordinary queue count was estimated at ~615,000 -- above jit_above_cost
// -- and spent ~480 ms compiling a query that runs in ~8 ms (production,
// 2026-12-29). The app's queries are short OLTP lookups, where compiling
// never pays off.
func connConfig(dsn string) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db: parse DSN: %w", err)
	}
	if _, set := cfg.RuntimeParams["jit"]; !set {
		cfg.RuntimeParams["jit"] = "off"
	}
	return cfg, nil
}
