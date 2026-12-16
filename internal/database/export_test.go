package database

// MigrateFS exposes migrate to the external test package, so a test can run it
// on a hand-made migrations folder.
var MigrateFS = migrate

// MigrateConfig exposes migrateConfig, so a test can dial the migrate
// connections itself and cut them the way a killed pod does.
var MigrateConfig = migrateConfig

// SquashedVersions exposes the versions the squashed migration replaces.
var SquashedVersions = squashedVersions
