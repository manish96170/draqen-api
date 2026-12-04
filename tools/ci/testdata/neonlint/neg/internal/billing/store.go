package billing

import db "github.com/manish96170/draqen-api/internal/platform/db"

func run(d db.DB) { d.Exec("SET LOCAL search_path = x") }
