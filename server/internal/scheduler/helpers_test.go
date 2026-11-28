package scheduler

import (
	"io/fs"

	"github.com/LakshyaBagani/One-Prompt/server/migrations"
)

func migrationsFS() fs.FS { return migrations.FS }
