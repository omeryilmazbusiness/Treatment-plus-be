package migrations

import "embed"

// FS embeds all SQL migration files so API and migrate binaries work regardless of working directory.
//
//go:embed *.sql
var FS embed.FS

