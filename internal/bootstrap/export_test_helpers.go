package bootstrap

import "github.com/treatment-plus/treatment-plus-be/internal/platform/config"

// MCPPublicURLForTest exposes URL selection to the external test package.
func MCPPublicURLForTest(cfg config.Config) string { return mcpPublicURL(cfg) }
