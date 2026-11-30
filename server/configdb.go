package main

import (
	"fmt"
	"strings"
)

func configDSN(dsn string) (driver, dataSource, table string, err error) {
	parts := strings.SplitN(dsn, "://", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", "", "", fmt.Errorf("MM_CONFIG is not a database DSN")
	}
	switch parts[0] {
	case "postgres", "postgresql":
		// lib/pq accepts the URL form, including the scheme.
		return "postgres", dsn, "configurations", nil
	case "mysql":
		// The MySQL driver does not accept a mysql:// scheme.
		return "mysql", parts[1], "Configurations", nil
	default:
		return "", "", "", fmt.Errorf("MM_CONFIG database scheme %q is not supported", parts[0])
	}
}
