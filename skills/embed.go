// Package skills holds the skills of the dispatcher, for its own sessions and
// for the agents of the operator.
package skills

import "embed"

// Files are the skills that an installation gives to the agents of the
// operator, one directory for each.
//
//go:embed */SKILL.md
var Files embed.FS

// BlockedRecovery is the skill that recovers stopped tasks.
//
//go:embed blocked-recovery/SKILL.md
var BlockedRecovery string
