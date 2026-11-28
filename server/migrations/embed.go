// Package migrations holds the plain-SQL schema migrations, embedded into the
// binary. The files up to 20260909201603 are the Prisma migrations, copied
// verbatim, so their names match the rows Prisma wrote to _prisma_migrations.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
