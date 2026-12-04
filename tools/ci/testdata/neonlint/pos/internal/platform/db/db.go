package db

type DB struct{}

func (DB) Exec(q string, a ...any) {}
