package defaults

import "embed"

// FS holds the product defaults compiled into the dispatcher.
//
//go:embed SDLC.md process.json project.json ingress.json service.json harness.json instance-ingress.json prompts/base-agents.md
var FS embed.FS
