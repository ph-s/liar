// Package plugin holds no code. Its folder is the plugin for Claude Code and
// Codex that runs liar's commands for an agent: a manifest for each agent, a
// logo, and a skill for each step from installing liar to serving a mock. Each
// agent reads the folder from git. This package exists so that its tests, which
// hold those files to the formats the agents read and to the docs that show
// them, run in go test ./...
package plugin
